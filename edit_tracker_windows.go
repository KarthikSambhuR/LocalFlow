//go:build windows

package main

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unsafe"
)

var (
	procGetKeyboardState = user32.NewProc("GetKeyboardState")
	procToUnicode        = user32.NewProc("ToUnicode")
)

type postPasteSession struct {
	id            uint64
	hwnd          uintptr
	prefixAnchor  string
	suffixAnchor  string
	pastedText    string
	appCategory   string
	appliedRules  []AppliedLearnedRule
	startedAt     time.Time
	lastActivity  time.Time
	hadEditKey    bool
	shadowBuf     []rune
	shadowCursor  int
	shadowDirty   bool
	shadowAborted bool
	done          chan struct{}
}

var (
	editTrackerMu      sync.Mutex
	activePasteSession *postPasteSession
	editTrackerGen     atomic.Uint64
	editTrackerActive  atomic.Bool
)

// notifyPostPasteKey is called from the low-level keyboard hook (non-blocking, O(1))
// whenever the user presses a key while a post-paste observation window is active.
func notifyPostPasteKey(vkCode uint32, down bool) {
	if !down || !editTrackerActive.Load() {
		return
	}
	const (
		vkBack   = 0x08
		vkTab    = 0x09
		vkReturn = 0x0D
		vkEscape = 0x1B
		vkEnd    = 0x23
		vkHome   = 0x24
		vkLeft   = 0x25
		vkRight  = 0x27
		vkDelete = 0x2E
	)
	editTrackerMu.Lock()
	sess := activePasteSession
	if sess == nil {
		editTrackerMu.Unlock()
		return
	}
	now := time.Now()
	// Ignore synthetic Ctrl+V right after paste starts (within 150ms)
	if now.Sub(sess.startedAt) < 150*time.Millisecond {
		editTrackerMu.Unlock()
		return
	}
	sess.lastActivity = now
	if vkCode == vkBack || vkCode == vkDelete || vkCode == vkLeft || vkCode == vkRight || (vkCode >= 0x30 && vkCode <= 0x5A) || vkCode == 0x20 || vkCode >= 0xBA {
		sess.hadEditKey = true
	}

	// Update non-UIA shadow buffer fallback (for Windows Terminal, WSL, Figma, RDP, etc.)
	if !sess.shadowAborted && vkCode != vkReturn && vkCode != vkEscape {
		ctrlDown := isVirtualKeyDown(vkLControl) || isVirtualKeyDown(vkRControl)
		altDown := isVirtualKeyDown(0x12)
		if altDown || vkCode == vkTab || (ctrlDown && vkCode != vkBack && vkCode != vkLeft && vkCode != vkRight) {
			sess.shadowAborted = true
		} else {
			applyKeyToShadowBuffer(sess, vkCode, ctrlDown)
		}
	}

	// If user hits Enter (e.g., sending a chat message), finalize immediately before the box clears!
	shouldFinalizeNow := vkCode == vkReturn
	if shouldFinalizeNow {
		activePasteSession = nil
		editTrackerActive.Store(false)
	}
	editTrackerMu.Unlock()

	if shouldFinalizeNow {
		go finalizePostPasteSession(sess)
	}
}

// CancelActivePostPasteTracking finalizes any pending post-paste session before a new dictation starts.
func CancelActivePostPasteTracking() {
	if !editTrackerActive.Load() {
		return
	}
	editTrackerMu.Lock()
	sess := activePasteSession
	activePasteSession = nil
	editTrackerActive.Store(false)
	editTrackerMu.Unlock()
	if sess != nil {
		close(sess.done)
		go finalizePostPasteSession(sess)
	}
}

// StartPostPasteTracking starts an event-driven, privacy-safe UIA anchored snapshot-diffing
// observer right after LocalFlow pastes text into an app.
func StartPostPasteTracking(screen ScreenContext, pastedText string, appCategory string, appliedRules []AppliedLearnedRule) {
	if screen.IsPrivateOrPassword || screen.HWND == 0 || strings.TrimSpace(pastedText) == "" {
		return
	}

	CancelActivePostPasteTracking()

	prefixAnchor := trimTailRunes(screen.PrecedingText, 40)
	suffixAnchor := screen.SuffixAnchor
	if len([]rune(suffixAnchor)) > 40 {
		suffixAnchor = string([]rune(suffixAnchor)[:40])
	}

	pastedRunes := []rune(strings.TrimSpace(pastedText))
	sess := &postPasteSession{
		id:           editTrackerGen.Add(1),
		hwnd:         screen.HWND,
		prefixAnchor: prefixAnchor,
		suffixAnchor: suffixAnchor,
		pastedText:   strings.TrimSpace(pastedText),
		appCategory:  appCategory,
		appliedRules: appliedRules,
		startedAt:    time.Now(),
		lastActivity: time.Now(),
		shadowBuf:    append([]rune(nil), pastedRunes...),
		shadowCursor: len(pastedRunes),
		done:         make(chan struct{}),
	}

	editTrackerMu.Lock()
	activePasteSession = sess
	editTrackerActive.Store(true)
	editTrackerMu.Unlock()

	go watchPostPasteSession(sess)
}

func watchPostPasteSession(sess *postPasteSession) {
	const (
		maxWindow   = 15 * time.Second
		idleSettle  = 1800 * time.Millisecond
		pollCheck   = 250 * time.Millisecond
	)
	ticker := time.NewTicker(pollCheck)
	defer ticker.Stop()

	for {
		select {
		case <-sess.done:
			return
		case <-ticker.C:
			now := time.Now()
			// Check if user switched away from the target window
			fgHWND, _, _ := procCtxGetForegroundWindow.Call()
			switchedWindow := fgHWND != 0 && fgHWND != sess.hwnd

			editTrackerMu.Lock()
			stillActive := activePasteSession == sess
			hadEdit := sess.hadEditKey
			idleDur := now.Sub(sess.lastActivity)
			totalDur := now.Sub(sess.startedAt)
			if !stillActive {
				editTrackerMu.Unlock()
				return
			}
			shouldFinish := switchedWindow || totalDur >= maxWindow || (hadEdit && idleDur >= idleSettle) || (!hadEdit && totalDur >= 6*time.Second)
			if shouldFinish {
				activePasteSession = nil
				editTrackerActive.Store(false)
			}
			editTrackerMu.Unlock()

			if shouldFinish {
				finalizePostPasteSession(sess)
				return
			}
		}
	}
}

func applyKeyToShadowBuffer(sess *postPasteSession, vkCode uint32, ctrlDown bool) {
	switch vkCode {
	case 0x08: // VK_BACK
		if sess.shadowCursor <= 0 {
			return
		}
		if ctrlDown {
			// Delete previous word
			i := sess.shadowCursor
			for i > 0 && unicode.IsSpace(sess.shadowBuf[i-1]) {
				i--
			}
			for i > 0 && !unicode.IsSpace(sess.shadowBuf[i-1]) {
				i--
			}
			sess.shadowBuf = append(sess.shadowBuf[:i], sess.shadowBuf[sess.shadowCursor:]...)
			sess.shadowCursor = i
		} else {
			sess.shadowBuf = append(sess.shadowBuf[:sess.shadowCursor-1], sess.shadowBuf[sess.shadowCursor:]...)
			sess.shadowCursor--
		}
		sess.shadowDirty = true
	case 0x2E: // VK_DELETE
		if sess.shadowCursor < len(sess.shadowBuf) {
			sess.shadowBuf = append(sess.shadowBuf[:sess.shadowCursor], sess.shadowBuf[sess.shadowCursor+1:]...)
			sess.shadowDirty = true
		}
	case 0x25: // VK_LEFT
		if sess.shadowCursor > 0 {
			if ctrlDown {
				i := sess.shadowCursor - 1
				for i > 0 && unicode.IsSpace(sess.shadowBuf[i]) {
					i--
				}
				for i > 0 && !unicode.IsSpace(sess.shadowBuf[i-1]) {
					i--
				}
				sess.shadowCursor = i
			} else {
				sess.shadowCursor--
			}
		}
	case 0x27: // VK_RIGHT
		if sess.shadowCursor < len(sess.shadowBuf) {
			if ctrlDown {
				i := sess.shadowCursor
				for i < len(sess.shadowBuf) && !unicode.IsSpace(sess.shadowBuf[i]) {
					i++
				}
				for i < len(sess.shadowBuf) && unicode.IsSpace(sess.shadowBuf[i]) {
					i++
				}
				sess.shadowCursor = i
			} else {
				sess.shadowCursor++
			}
		}
	case 0x24: // VK_HOME
		sess.shadowCursor = 0
	case 0x23: // VK_END
		sess.shadowCursor = len(sess.shadowBuf)
	default:
		if ctrlDown {
			return
		}
		// Translate printable VK to Unicode rune via Win32 ToUnicode
		var keyState [256]byte
		procGetKeyboardState.Call(uintptr(unsafe.Pointer(&keyState[0])))
		if isVirtualKeyDown(0x10) { // VK_SHIFT
			keyState[0x10] = 0x80
		}
		var outChars [4]uint16
		n, _, _ := procToUnicode.Call(
			uintptr(vkCode),
			0,
			uintptr(unsafe.Pointer(&keyState[0])),
			uintptr(unsafe.Pointer(&outChars[0])),
			uintptr(len(outChars)),
			0,
		)
		if int32(n) > 0 {
			r := rune(outChars[0])
			if unicode.IsPrint(r) {
				sess.shadowBuf = append(sess.shadowBuf, 0)
				copy(sess.shadowBuf[sess.shadowCursor+1:], sess.shadowBuf[sess.shadowCursor:])
				sess.shadowBuf[sess.shadowCursor] = r
				sess.shadowCursor++
				sess.shadowDirty = true
			}
		}
	}
}

func finalizePostPasteSession(sess *postPasteSession) {
	if sess == nil {
		return
	}
	// Primary signal: UI Automation anchored snapshot diff
	fullText := readFocusedTextForEditDiff(sess.hwnd)
	if fullText != "" {
		if editedSpan, ok := extractAnchoredEditedSpan(fullText, sess.prefixAnchor, sess.suffixAnchor, sess.pastedText); ok {
			learned := LearnFromEdit(sess.pastedText, editedSpan, sess.appCategory, "uia", sess.appliedRules)
			if learned > 0 {
				fmt.Printf("[SelfLearning] Learned %d correction(s) from UIA edit (%q -> %q)\n", learned, sess.pastedText, editedSpan)
			}
			return
		}
	}

	// Fallback signal: non-UIA focused-window shadow buffer (Terminals, WSL, Figma, Canvas, RDP)
	if sess.shadowDirty && !sess.shadowAborted && len(sess.shadowBuf) > 0 {
		shadowEdited := strings.TrimSpace(string(sess.shadowBuf))
		if shadowEdited != "" && shadowEdited != sess.pastedText {
			learned := LearnFromEdit(sess.pastedText, shadowEdited, sess.appCategory, "shadow", sess.appliedRules)
			if learned > 0 {
				fmt.Printf("[SelfLearning] Learned %d correction(s) from shadow-buffer edit (%q -> %q)\n", learned, sess.pastedText, shadowEdited)
			}
		}
	}
}

// extractAnchoredEditedSpan locates prefixAnchor and suffixAnchor in fullText to isolate
// the exact span P' that replaced our pasted text P — capturing mouse-click edits,
// double-click replacements, spellcheck clicks, and mid-sentence edits accurately.
func extractAnchoredEditedSpan(fullText, prefixAnchor, suffixAnchor, pastedText string) (string, bool) {
	if fullText == "" || pastedText == "" {
		return "", false
	}

	startIdx := 0
	if prefixAnchor != "" {
		idx := strings.LastIndex(fullText, prefixAnchor)
		if idx < 0 {
			// Try shorter 16-rune suffix of prefixAnchor in case user edited near the edge
			shortPre := trimTailRunes(prefixAnchor, 16)
			if len(shortPre) >= 4 {
				idx = strings.LastIndex(fullText, shortPre)
				if idx >= 0 {
					startIdx = idx + len(shortPre)
				}
			}
			if idx < 0 {
				return "", false
			}
		} else {
			startIdx = idx + len(prefixAnchor)
		}
	}

	endIdx := len(fullText)
	if suffixAnchor != "" {
		rel := strings.Index(fullText[startIdx:], suffixAnchor)
		if rel < 0 && len([]rune(suffixAnchor)) > 16 {
			shortSuf := string([]rune(suffixAnchor)[:16])
			rel = strings.Index(fullText[startIdx:], shortSuf)
		}
		if rel >= 0 {
			endIdx = startIdx + rel
		}
	}

	if endIdx < startIdx {
		return "", false
	}
	span := strings.TrimSpace(fullText[startIdx:endIdx])
	if span == "" {
		return "", false
	}
	// Bound extracted span so an unrelated huge document never gets diffed against a short paste
	maxAllowedLen := len(pastedText)*2 + 120
	if len(span) > maxAllowedLen {
		span = span[:maxAllowedLen]
		if lastSpace := strings.LastIndexByte(span, ' '); lastSpace > len(pastedText)/2 {
			span = span[:lastSpace]
		}
	}
	return span, true
}

func readElementTextPatternOrValue(el *comVtblObj) string {
	if el == nil || isFocusedElementPassword(el) {
		return ""
	}
	// Try IUIAutomationTextPattern (GetCurrentPatternAs = slot 14, get_DocumentRange = slot 7, GetText = slot 12)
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
		var docRange *comVtblObj
		if hrD, _, _ := syscall.SyscallN(textPat.vtbl[7], uintptr(unsafe.Pointer(textPat)), uintptr(unsafe.Pointer(&docRange))); hrD == 0 && docRange != nil {
			defer comRelease(docRange)
			var docBstr uintptr
			if hrT, _, _ := syscall.SyscallN(docRange.vtbl[12], uintptr(unsafe.Pointer(docRange)), 4096, uintptr(unsafe.Pointer(&docBstr))); hrT == 0 {
				if txt := bstrToGoString(docBstr); txt != "" {
					return txt
				}
			}
		}
	}
	// Fallback: IUIAutomationValuePattern (GetCurrentPatternAs = slot 14, get_CurrentValue = slot 4)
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
		var valBstr uintptr
		if hrV, _, _ := syscall.SyscallN(valPat.vtbl[4], uintptr(unsafe.Pointer(valPat)), uintptr(unsafe.Pointer(&valBstr))); hrV == 0 {
			return bstrToGoString(valBstr)
		}
	}
	return ""
}

func findTextInUIATree(walker, node *comVtblObj, depth, maxDepth int, deadline time.Time) string {
	if node == nil || depth > maxDepth || time.Now().After(deadline) {
		return ""
	}
	if txt := readElementTextPatternOrValue(node); txt != "" {
		return txt
	}
	if depth == maxDepth {
		return ""
	}
	var child *comVtblObj
	if hr, _, _ := syscall.SyscallN(walker.vtbl[4], uintptr(unsafe.Pointer(walker)), uintptr(unsafe.Pointer(node)), uintptr(unsafe.Pointer(&child))); hr != 0 || child == nil {
		return ""
	}
	for child != nil && time.Now().Before(deadline) {
		if txt := findTextInUIATree(walker, child, depth+1, maxDepth, deadline); txt != "" {
			comRelease(child)
			return txt
		}
		var next *comVtblObj
		syscall.SyscallN(walker.vtbl[6], uintptr(unsafe.Pointer(walker)), uintptr(unsafe.Pointer(child)), uintptr(unsafe.Pointer(&next)))
		comRelease(child)
		child = next
	}
	if child != nil {
		comRelease(child)
	}
	return ""
}

// readFocusedTextForEditDiff reads the current text of the target window's text control
// via UI Automation — works both while targetHWND is focused AND even after the user
// switches windows (e.g. from Notepad back to LocalFlow).
func readFocusedTextForEditDiff(targetHWND uintptr) string {
	hrInit, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
	if hrInit == 0 || hrInit == 1 {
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
		return ""
	}
	defer comRelease(uia)

	// Fast path: if targetHWND is still foreground, read directly from GetFocusedElement (slot 8)
	fgHWND, _, _ := procCtxGetForegroundWindow.Call()
	if targetHWND == 0 || fgHWND == targetHWND {
		var focused *comVtblObj
		hr, _, _ = syscall.SyscallN(uia.vtbl[8], uintptr(unsafe.Pointer(uia)), uintptr(unsafe.Pointer(&focused)))
		if hr == 0 && focused != nil {
			defer comRelease(focused)
			if txt := readElementTextPatternOrValue(focused); txt != "" {
				return txt
			}
		}
	}

	// Fallback (especially when user switched windows!): read from targetHWND's UIA tree via ElementFromHandle (slot 6)
	if targetHWND != 0 {
		var rootEl *comVtblObj
		hr, _, _ = syscall.SyscallN(uia.vtbl[6], uintptr(unsafe.Pointer(uia)), targetHWND, uintptr(unsafe.Pointer(&rootEl)))
		if hr == 0 && rootEl != nil {
			defer comRelease(rootEl)
			if txt := readElementTextPatternOrValue(rootEl); txt != "" {
				return txt
			}
			var walker *comVtblObj
			if hrW, _, _ := syscall.SyscallN(uia.vtbl[14], uintptr(unsafe.Pointer(uia)), uintptr(unsafe.Pointer(&walker))); hrW == 0 && walker != nil {
				defer comRelease(walker)
				return findTextInUIATree(walker, rootEl, 0, 6, time.Now().Add(40*time.Millisecond))
			}
		}
	}
	return ""
}
