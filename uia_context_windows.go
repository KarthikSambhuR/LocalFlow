//go:build windows

package main

import (
	"strings"
	"syscall"
	"time"
	"unicode"
	"unsafe"
)

// ScreenContext holds text and vocabulary harvested from the active Windows UI
// via UI Automation at the start of dictation.
type ScreenContext struct {
	HWND                uintptr  // Foreground window handle at dictation start
	PrecedingText       string   // Up to 300 chars immediately before the caret in the focused control
	CharsBeforeCaret    string   // Last 4 chars immediately before the caret for smart spacing/casing
	SuffixAnchor        string   // Up to 40 chars immediately after the caret for post-paste edit diffing
	SelectedText        string   // Currently selected text, if any
	ScreenTerms         []string // Distinctive names/identifiers harvested from the active window
	IsPrivateOrPassword bool     // True if focused element is a password field or private/incognito window
}

var (
	uiaOle32                = syscall.NewLazyDLL("ole32.dll")
	uiaOleAut32             = syscall.NewLazyDLL("oleaut32.dll")
	procCoInitializeEx      = uiaOle32.NewProc("CoInitializeEx")
	procCoUninitialize      = uiaOle32.NewProc("CoUninitialize")
	procCoCreateInstance    = uiaOle32.NewProc("CoCreateInstance")
	procSysFreeString       = uiaOleAut32.NewProc("SysFreeString")
	procSysStringLen        = uiaOleAut32.NewProc("SysStringLen")
	procSafeArrayDestroy    = uiaOleAut32.NewProc("SafeArrayDestroy")
	procSafeArrayGetLBound  = uiaOleAut32.NewProc("SafeArrayGetLBound")
	procSafeArrayGetUBound  = uiaOleAut32.NewProc("SafeArrayGetUBound")
	procSafeArrayGetElement = uiaOleAut32.NewProc("SafeArrayGetElement")
)

type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// CLSID_CUIAutomation {FF48DBA4-60EF-4201-AA87-54103EEF594E}
var clsidCUIAutomation = comGUID{
	Data1: 0xff48dba4,
	Data2: 0x60ef,
	Data3: 0x4201,
	Data4: [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e},
}

// IID_IUIAutomation {30CBE57D-D9D0-452A-AB13-7AC5AC4825EE}
var iidIUIAutomation = comGUID{
	Data1: 0x30cbe57d,
	Data2: 0xd9d0,
	Data3: 0x452a,
	Data4: [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee},
}

// IID_IUIAutomationValuePattern {A94CD8B1-0844-4CD6-9D2D-640537AB39E9}
var iidUIAValuePattern = comGUID{
	Data1: 0xa94cd8b1,
	Data2: 0x0844,
	Data3: 0x4cd6,
	Data4: [8]byte{0x9d, 0x2d, 0x64, 0x05, 0x37, 0xab, 0x39, 0xe9},
}

// IID_IUIAutomationTextPattern {32EBA289-3583-42C9-9C59-3B6D9A1E9B6A}
var iidUIATextPattern = comGUID{
	Data1: 0x32eba289,
	Data2: 0x3583,
	Data3: 0x42c9,
	Data4: [8]byte{0x9c, 0x59, 0x3b, 0x6d, 0x9a, 0x1e, 0x9b, 0x6a},
}

const (
	clsctxInprocServer   = 1
	coinitMultithreaded  = 0x0
	uiaValuePatternID    = 10002
	uiaTextPatternID     = 10014
	uiaNamePropertyID    = 30005
	uiaTreeScopeSubtree  = 4
	uiaTreeScopeChildren = 2
)

type comVtblObj struct {
	vtbl *[64]uintptr
}

func comRelease(obj *comVtblObj) {
	if obj != nil {
		syscall.SyscallN(obj.vtbl[2], uintptr(unsafe.Pointer(obj)))
	}
}

func bstrToGoString(bstr uintptr) string {
	if bstr == 0 {
		return ""
	}
	defer procSysFreeString.Call(bstr)
	n, _, _ := procSysStringLen.Call(bstr)
	if n == 0 || n > 1<<20 {
		return ""
	}
	u16 := unsafe.Slice((*uint16)(unsafe.Pointer(bstr)), int(n))
	return syscall.UTF16ToString(u16)
}

func isPrivateWindowTitle(title string) bool {
	low := strings.ToLower(title)
	return strings.Contains(low, "incognito") ||
		strings.Contains(low, "inprivate") ||
		strings.Contains(low, "private browsing") ||
		strings.Contains(low, "tor browser") ||
		strings.Contains(low, "1password") ||
		strings.Contains(low, "bitwarden") ||
		strings.Contains(low, "keepass")
}

func isFocusedElementPassword(el *comVtblObj) bool {
	if el == nil {
		return false
	}
	// IUIAutomationElement::get_CurrentIsPassword is vtable slot 35 (returns BOOL* = int32*)
	var isPwd int32
	hr, _, _ := syscall.SyscallN(el.vtbl[35], uintptr(unsafe.Pointer(el)), uintptr(unsafe.Pointer(&isPwd)))
	return hr == 0 && isPwd != 0
}

// CaptureActiveScreenContext uses Windows UI Automation (COM) with a strict 25ms
// budget to read the focused text field (preceding text + caret chars + suffix anchor)
// and harvest distinctive vocabulary from the active foreground window — zero OCR, zero network.
// Strictly skips password fields and private/incognito windows.
func CaptureActiveScreenContext() ScreenContext {
	var out ScreenContext
	deadline := time.Now().Add(25 * time.Millisecond)

	hwnd, _, _ := procCtxGetForegroundWindow.Call()
	out.HWND = hwnd
	if hwnd != 0 {
		titleBuf := make([]uint16, 256)
		if tLen, _, _ := procCtxGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&titleBuf[0])), uintptr(len(titleBuf))); tLen > 0 {
			if isPrivateWindowTitle(syscall.UTF16ToString(titleBuf[:tLen])) {
				out.IsPrivateOrPassword = true
				return out
			}
		}
	}

	// Initialize COM on this goroutine's thread (safe even if already initialized).
	hrInit, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
	if hrInit == 0 || hrInit == 1 { // S_OK or S_FALSE
		defer procCoUninitialize.Call()
	}

	var uia *comVtblObj
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidCUIAutomation)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation)),
		uintptr(unsafe.Pointer(&uia)),
	)
	if hr != 0 || uia == nil {
		return out
	}
	defer comRelease(uia)

	// IUIAutomation::GetFocusedElement is vtable slot 8
	var focused *comVtblObj
	hr, _, _ = syscall.SyscallN(uia.vtbl[8], uintptr(unsafe.Pointer(uia)), uintptr(unsafe.Pointer(&focused)))
	if hr == 0 && focused != nil {
		defer comRelease(focused)
		if isFocusedElementPassword(focused) {
			out.IsPrivateOrPassword = true
			return out
		}
		readFocusedTextPatterns(focused, &out)
	}

	// Walk active foreground window's visible UIA tree for names & identifiers within budget.
	if hwnd != 0 && time.Now().Before(deadline) {
		// IUIAutomation::ElementFromHandle is vtable slot 6
		var rootEl *comVtblObj
		hr, _, _ = syscall.SyscallN(uia.vtbl[6], uintptr(unsafe.Pointer(uia)), hwnd, uintptr(unsafe.Pointer(&rootEl)))
		if hr == 0 && rootEl != nil {
			defer comRelease(rootEl)
			// IUIAutomation::get_ControlViewWalker is vtable slot 14
			var walker *comVtblObj
			hrW, _, _ := syscall.SyscallN(uia.vtbl[14], uintptr(unsafe.Pointer(uia)), uintptr(unsafe.Pointer(&walker)))
			if hrW == 0 && walker != nil {
				defer comRelease(walker)
				var rawSnippets []string
				if out.PrecedingText != "" {
					rawSnippets = append(rawSnippets, out.PrecedingText)
				}
				if out.SelectedText != "" {
					rawSnippets = append(rawSnippets, out.SelectedText)
				}
				walkUIATree(walker, rootEl, 0, 5, deadline, &rawSnippets, 64)
				out.ScreenTerms = extractDistinctiveScreenTerms(rawSnippets, 24)
			}
		}
	}

	return out
}

func readFocusedTextPatterns(el *comVtblObj, out *ScreenContext) {
	// Try IUIAutomationTextPattern first (gives exact selection & caret position in Word, Chrome, VS Code, Notepad)
	// IUIAutomationElement::GetCurrentPatternAs is vtable slot 14
	var textPat *comVtblObj
	hr, _, _ := syscall.SyscallN(
		el.vtbl[14],
		uintptr(unsafe.Pointer(el)),
		uiaTextPatternID,
		uintptr(unsafe.Pointer(&iidUIATextPattern)),
		uintptr(unsafe.Pointer(&textPat)),
	)
	if hr == 0 && textPat != nil {
		defer comRelease(textPat)
		// IUIAutomationTextPattern::GetSelection is vtable slot 5 -> IUIAutomationTextRangeArray
		var selArr *comVtblObj
		if hrS, _, _ := syscall.SyscallN(textPat.vtbl[5], uintptr(unsafe.Pointer(textPat)), uintptr(unsafe.Pointer(&selArr))); hrS == 0 && selArr != nil {
			defer comRelease(selArr)
			// IUIAutomationTextRangeArray::get_Length is vtable slot 3
			var length int32
			syscall.SyscallN(selArr.vtbl[3], uintptr(unsafe.Pointer(selArr)), uintptr(unsafe.Pointer(&length)))
			if length > 0 {
				// IUIAutomationTextRangeArray::GetElement is vtable slot 4
				var selRange *comVtblObj
				if hrE, _, _ := syscall.SyscallN(selArr.vtbl[4], uintptr(unsafe.Pointer(selArr)), 0, uintptr(unsafe.Pointer(&selRange))); hrE == 0 && selRange != nil {
					defer comRelease(selRange)
					// IUIAutomationTextRange::GetText is vtable slot 12 (maxLength int, *BSTR)
					var selBstr uintptr
					if hrT, _, _ := syscall.SyscallN(selRange.vtbl[12], uintptr(unsafe.Pointer(selRange)), 300, uintptr(unsafe.Pointer(&selBstr))); hrT == 0 {
						out.SelectedText = bstrToGoString(selBstr)
					}
					// Clone selection range (slot 3) and expand backward by characters (MoveEndpointByUnit slot 14)
					var beforeRange *comVtblObj
					if hrC, _, _ := syscall.SyscallN(selRange.vtbl[3], uintptr(unsafe.Pointer(selRange)), uintptr(unsafe.Pointer(&beforeRange))); hrC == 0 && beforeRange != nil {
						defer comRelease(beforeRange)
						// TextPatternRangeEndpoint_Start = 0, TextUnit_Character = 0, count = -300
						var moved int32
						syscall.SyscallN(
							beforeRange.vtbl[14],
							uintptr(unsafe.Pointer(beforeRange)),
							0, // Start endpoint
							0, // TextUnit_Character
							uintptr(^uint32(299)), // -300 as int32
							uintptr(unsafe.Pointer(&moved)),
						)
						// Collapse end endpoint to original selection start so we only get text BEFORE caret:
						// MoveEndpointByRange is vtable slot 15 (srcEndpoint=1 End, targetRange=selRange, targetEndpoint=0 Start)
						syscall.SyscallN(
							beforeRange.vtbl[15],
							uintptr(unsafe.Pointer(beforeRange)),
							1,
							uintptr(unsafe.Pointer(selRange)),
							0,
						)
						var preBstr uintptr
						if hrP, _, _ := syscall.SyscallN(beforeRange.vtbl[12], uintptr(unsafe.Pointer(beforeRange)), 320, uintptr(unsafe.Pointer(&preBstr))); hrP == 0 {
							pre := bstrToGoString(preBstr)
							if pre != "" {
								out.PrecedingText = trimTailRunes(pre, 300)
								out.CharsBeforeCaret = trimTailRunes(pre, 4)
							}
						}
					}
					// Also capture up to 40 chars AFTER caret (suffix anchor for post-paste edit diffing)
					var afterRange *comVtblObj
					if hrA, _, _ := syscall.SyscallN(selRange.vtbl[3], uintptr(unsafe.Pointer(selRange)), uintptr(unsafe.Pointer(&afterRange))); hrA == 0 && afterRange != nil {
						defer comRelease(afterRange)
						var movedFwd int32
						// End endpoint = 1, TextUnit_Character = 0, count = +40
						syscall.SyscallN(afterRange.vtbl[14], uintptr(unsafe.Pointer(afterRange)), 1, 0, 40, uintptr(unsafe.Pointer(&movedFwd)))
						// Collapse start endpoint to original selection end (src=0, target=selRange, targetEndpoint=1)
						syscall.SyscallN(afterRange.vtbl[15], uintptr(unsafe.Pointer(afterRange)), 0, uintptr(unsafe.Pointer(selRange)), 1)
						var sufBstr uintptr
						if hrS2, _, _ := syscall.SyscallN(afterRange.vtbl[12], uintptr(unsafe.Pointer(afterRange)), 48, uintptr(unsafe.Pointer(&sufBstr))); hrS2 == 0 {
							out.SuffixAnchor = bstrToGoString(sufBstr)
						}
					}
					if out.PrecedingText != "" || out.SuffixAnchor != "" {
						return
					}
				}
			}
		}
		// Fallback: get_DocumentRange is vtable slot 7
		var docRange *comVtblObj
		if hrD, _, _ := syscall.SyscallN(textPat.vtbl[7], uintptr(unsafe.Pointer(textPat)), uintptr(unsafe.Pointer(&docRange))); hrD == 0 && docRange != nil {
			defer comRelease(docRange)
			var docBstr uintptr
			if hrT, _, _ := syscall.SyscallN(docRange.vtbl[12], uintptr(unsafe.Pointer(docRange)), 600, uintptr(unsafe.Pointer(&docBstr))); hrT == 0 {
				txt := bstrToGoString(docBstr)
				if txt != "" {
					out.PrecedingText = trimTailRunes(txt, 300)
					out.CharsBeforeCaret = trimTailRunes(txt, 4)
					return
				}
			}
		}
	}

	// Fallback: IUIAutomationValuePattern (single-line inputs, search boxes, Electron/Win32 edits)
	var valPat *comVtblObj
	hr, _, _ = syscall.SyscallN(
		el.vtbl[14],
		uintptr(unsafe.Pointer(el)),
		uiaValuePatternID,
		uintptr(unsafe.Pointer(&iidUIAValuePattern)),
		uintptr(unsafe.Pointer(&valPat)),
	)
	if hr == 0 && valPat != nil {
		defer comRelease(valPat)
		// IUIAutomationValuePattern::get_CurrentValue is vtable slot 4
		var valBstr uintptr
		if hrV, _, _ := syscall.SyscallN(valPat.vtbl[4], uintptr(unsafe.Pointer(valPat)), uintptr(unsafe.Pointer(&valBstr))); hrV == 0 {
			txt := bstrToGoString(valBstr)
			if txt != "" {
				out.PrecedingText = trimTailRunes(txt, 300)
				out.CharsBeforeCaret = trimTailRunes(txt, 4)
			}
		}
	}
}

func walkUIATree(walker, node *comVtblObj, depth, maxDepth int, deadline time.Time, snippets *[]string, maxSnippets int) {
	if node == nil || depth > maxDepth || len(*snippets) >= maxSnippets || time.Now().After(deadline) {
		return
	}
	// IUIAutomationElement::get_CurrentName is vtable slot 23
	var nameBstr uintptr
	if hr, _, _ := syscall.SyscallN(node.vtbl[23], uintptr(unsafe.Pointer(node)), uintptr(unsafe.Pointer(&nameBstr))); hr == 0 {
		name := strings.TrimSpace(bstrToGoString(nameBstr))
		if len(name) >= 3 && len(name) <= 180 {
			*snippets = append(*snippets, name)
		}
	}
	if depth == maxDepth || len(*snippets) >= maxSnippets {
		return
	}
	// IUIAutomationTreeWalker::GetFirstChildElement is vtable slot 4
	var child *comVtblObj
	if hr, _, _ := syscall.SyscallN(walker.vtbl[4], uintptr(unsafe.Pointer(walker)), uintptr(unsafe.Pointer(node)), uintptr(unsafe.Pointer(&child))); hr != 0 || child == nil {
		return
	}
	for child != nil && len(*snippets) < maxSnippets && time.Now().Before(deadline) {
		walkUIATree(walker, child, depth+1, maxDepth, deadline, snippets, maxSnippets)
		// IUIAutomationTreeWalker::GetNextSiblingElement is vtable slot 6
		var next *comVtblObj
		syscall.SyscallN(walker.vtbl[6], uintptr(unsafe.Pointer(walker)), uintptr(unsafe.Pointer(child)), uintptr(unsafe.Pointer(&next)))
		comRelease(child)
		child = next
	}
	if child != nil {
		comRelease(child)
	}
}

func trimTailRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[len(runes)-maxRunes:])
}

// extractDistinctiveScreenTerms pulls proper nouns, code identifiers, and rare
// domain terms from harvested UIA snippets while filtering out common English UI chrome.
func extractDistinctiveScreenTerms(snippets []string, maxTerms int) []string {
	if len(snippets) == 0 || maxTerms <= 0 {
		return nil
	}
	uiNoise := map[string]struct{}{
		"file": {}, "edit": {}, "view": {}, "help": {}, "window": {}, "search": {},
		"settings": {}, "close": {}, "minimize": {}, "maximize": {}, "chrome": {},
		"google": {}, "microsoft": {}, "edge": {}, "code": {}, "visual": {}, "studio": {},
		"untitled": {}, "document": {}, "button": {}, "menu": {}, "toolbar": {}, "status": {},
	}
	seen := make(map[string]struct{}, maxTerms*2)
	var out []string

	for _, snip := range snippets {
		for _, tok := range strings.Fields(snip) {
			_, core, _ := splitPunctuation(tok)
			if len(core) < 3 || len(core) > 40 {
				continue
			}
			// Skip pure numbers or URLs
			if strings.HasPrefix(core, "http") || strings.Contains(core, "://") {
				continue
			}
			norm := normalizeAlphaNum(core)
			if len(norm) < 3 {
				continue
			}
			if _, noise := uiNoise[norm]; noise {
				continue
			}
			if _, dup := seen[norm]; dup {
				continue
			}
			// Keep distinctive code identifiers (camelCase, snake_case, acronyms, dots)
			// OR capitalized proper nouns that are not common English words.
			isDistinct := distinctiveTerm.MatchString(core)
			isProper := len(core) >= 3 && unicode.IsUpper(rune(core[0])) && !isCommonEnglishWord(norm)
			isRare := len(norm) >= 5 && !isCommonEnglishWord(norm)
			if isDistinct || isProper || isRare {
				seen[norm] = struct{}{}
				out = append(out, core)
				if len(out) >= maxTerms {
					return out
				}
			}
		}
	}
	return out
}
