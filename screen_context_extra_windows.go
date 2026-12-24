//go:build windows

package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unsafe"

	"github.com/atotto/clipboard"
)

// --- Tier 1 #4: Safe Clipboard Context Harvesting ---

var secretPrefixMarkers = []string{
	"sk-", "pk_live_", "sk_live_", "pk_test_", "sk_test_",
	"ghp_", "gho_", "ghu_", "ghs_", "github_pat_", "glpat-",
	"xoxb-", "xoxp-", "xoxa-", "aiza", "akia", "eyj",
	"-----begin ", "bearer ", "basic ",
	"password=", "passwd=", "secret=", "api_key=", "apikey=", "token=",
	"postgres://", "postgresql://", "mongodb://", "mongodb+srv://", "mysql://", "redis://",
}

// looksLikeSecret returns true if text appears to contain an API key, password,
// JWT, private key, DB connection string, or high-entropy secret token.
func looksLikeSecret(text string) bool {
	if text == "" {
		return false
	}
	low := strings.ToLower(text)
	for _, m := range secretPrefixMarkers {
		if strings.Contains(low, m) {
			return true
		}
	}
	// Check individual whitespace-separated tokens for high-entropy secrets (e.g. random 24+ char tokens).
	for _, tok := range strings.Fields(text) {
		clean := strings.Trim(tok, "\"'`,;()[]{}")
		if len(clean) >= 24 && isHighEntropyToken(clean) {
			return true
		}
	}
	return false
}

func isHighEntropyToken(s string) bool {
	// Skip normal URLs or file paths (they contain slashes/dots and are handled safely).
	if strings.Contains(s, "://") || strings.Contains(s, "\\") || strings.Count(s, "/") >= 2 {
		return false
	}
	var hasUpper, hasLower, hasDigit, hasSym bool
	uniq := make(map[rune]struct{}, 32)
	for _, r := range s {
		uniq[r] = struct{}{}
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		case r == '-' || r == '_' || r == '+' || r == '/' || r == '=':
			hasSym = true
		}
	}
	classes := 0
	if hasUpper {
		classes++
	}
	if hasLower {
		classes++
	}
	if hasDigit {
		classes++
	}
	if hasSym {
		classes++
	}
	// Random API keys / hex hashes / base64 secrets have >=3 character classes (or pure hex >=32 chars)
	// and high unique character diversity.
	if classes >= 3 && len(uniq) >= 14 {
		return true
	}
	if len(s) >= 32 && isAllHex(s) {
		return true
	}
	return false
}

func isAllHex(s string) bool {
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return len(s) > 0
}

// extractSafeClipboardTerms extracts distinctive proper nouns / identifiers from
// clipboard text while strictly rejecting secrets, passwords, and huge payloads.
func extractSafeClipboardTerms(text string, maxTerms int) []string {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 2048 || maxTerms <= 0 {
		return nil
	}
	if looksLikeSecret(text) {
		return nil
	}
	return extractDistinctiveScreenTerms([]string{text}, maxTerms)
}

// harvestClipboardTerms reads the OS text clipboard and returns safe distinctive
// vocabulary terms (0ms-2ms). Returns nil if empty, non-text, or secret-like.
func harvestClipboardTerms(maxTerms int) []string {
	text, err := clipboard.ReadAll()
	if err != nil {
		return nil
	}
	return extractSafeClipboardTerms(text, maxTerms)
}

// --- Tier 1 #4: Git / IDE Workspace Symbol Harvesting ---

type cachedWorkspaceTerms struct {
	terms     []string
	fetchedAt time.Time
}

var (
	workspaceCacheMu sync.Mutex
	workspaceCache   = make(map[string]cachedWorkspaceTerms)
	winPathRe        = regexp.MustCompile(`[A-Za-z]:\\[^<>:"|?*\r\n]+`)
	codeSymbolRe     = regexp.MustCompile(`(?m)^\s*(?:export\s+)?(?:async\s+)?(?:func|type|class|interface|struct|def|enum|const)\s+(?:\([^)]+\)\s+)?([A-Za-z_][A-Za-z0-9_]{2,})`)
)

// harvestDevWorkspaceTerms extracts distinctive filenames and code symbols from
// the active IDE window title and (when resolvable) the git repo's recently
// modified files. Results are cached per repo for 60s.
func harvestDevWorkspaceTerms(appCtx AppContextInfo, maxTerms int) []string {
	if appCtx.Category != "dev" || maxTerms <= 0 {
		return nil
	}
	var rawSnippets []string
	if appCtx.WindowTitle != "" {
		rawSnippets = append(rawSnippets, appCtx.WindowTitle)
	}

	repoDir, activeFileName := resolveDevRepoFromTitle(appCtx.WindowTitle)
	if repoDir != "" {
		repoTerms := getCachedGitWorkspaceTerms(repoDir, activeFileName, maxTerms)
		rawSnippets = append(rawSnippets, repoTerms...)
	}

	if len(rawSnippets) == 0 {
		return nil
	}
	return extractDistinctiveScreenTerms(rawSnippets, maxTerms)
}

func resolveDevRepoFromTitle(title string) (repoDir string, activeFile string) {
	if title == "" {
		return "", ""
	}
	// 1. Check for an explicit Windows path in the title (e.g. terminal / JetBrains / VS Code).
	if m := winPathRe.FindString(title); m != "" {
		cand := strings.TrimRight(m, " -—|])")
		if info, err := os.Stat(cand); err == nil {
			dir := cand
			if !info.IsDir() {
				activeFile = filepath.Base(cand)
				dir = filepath.Dir(cand)
			}
			if root := findGitRootUpward(dir); root != "" {
				return root, activeFile
			}
		}
	}

	// 2. Parse VS Code / Cursor / Windsurf title format: "file.go - ProjectName - Visual Studio Code"
	sep := " - "
	if strings.Contains(title, " — ") {
		sep = " — "
	}
	parts := strings.Split(title, sep)
	if len(parts) >= 2 {
		first := strings.TrimSpace(strings.TrimPrefix(parts[0], "● "))
		if strings.Contains(first, ".") && !strings.Contains(first, " ") {
			activeFile = first
		}
		projectName := strings.TrimSpace(parts[1])
		if projectName != "" {
			if cwd, err := os.Getwd(); err == nil {
				// Check CWD and sibling directories under parent of CWD.
				if strings.EqualFold(filepath.Base(cwd), projectName) {
					if root := findGitRootUpward(cwd); root != "" {
						return root, activeFile
					}
				}
				sibling := filepath.Join(filepath.Dir(cwd), projectName)
				if root := findGitRootUpward(sibling); root != "" {
					return root, activeFile
				}
			}
		}
	}
	return "", activeFile
}

func findGitRootUpward(dir string) string {
	cur := dir
	for i := 0; i < 6; i++ {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func getCachedGitWorkspaceTerms(repoDir, activeFile string, maxTerms int) []string {
	cacheKey := strings.ToLower(repoDir) + "|" + strings.ToLower(activeFile)
	workspaceCacheMu.Lock()
	if entry, ok := workspaceCache[cacheKey]; ok && time.Since(entry.fetchedAt) < 60*time.Second {
		workspaceCacheMu.Unlock()
		return entry.terms
	}
	workspaceCacheMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "-C", repoDir, "status", "--porcelain", "-uall")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
	out, err := cmd.Output()

	var terms []string
	var activeFileFull string
	if err == nil && len(out) > 0 {
		scanner := bufio.NewScanner(strings.NewReader(string(out)))
		count := 0
		for scanner.Scan() && count < 25 {
			line := scanner.Text()
			if len(line) < 4 {
				continue
			}
			relPath := strings.TrimSpace(line[3:])
			if idx := strings.Index(relPath, " -> "); idx >= 0 {
				relPath = strings.TrimSpace(relPath[idx+4:])
			}
			base := filepath.Base(relPath)
			stem := strings.TrimSuffix(base, filepath.Ext(base))
			if stem != "" {
				terms = append(terms, stem)
			}
			if activeFile != "" && strings.EqualFold(base, activeFile) {
				activeFileFull = filepath.Join(repoDir, filepath.FromSlash(relPath))
			}
			count++
		}
	}

	// If activeFile wasn't in git status, check directly at repo root.
	if activeFileFull == "" && activeFile != "" {
		cand := filepath.Join(repoDir, activeFile)
		if _, statErr := os.Stat(cand); statErr == nil {
			activeFileFull = cand
		}
	}
	if activeFileFull != "" {
		terms = append(terms, extractSymbolsFromSourceFile(activeFileFull, 12)...)
	}

	workspaceCacheMu.Lock()
	workspaceCache[cacheKey] = cachedWorkspaceTerms{
		terms:     terms,
		fetchedAt: time.Now(),
	}
	workspaceCacheMu.Unlock()
	return terms
}

// extractSymbolsFromSourceFile reads up to the first 16 KB of a source file
// and extracts function/type/class/const identifier names.
func extractSymbolsFromSourceFile(path string, maxSymbols int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	buf := make([]byte, 16384)
	n, _ := f.Read(buf)
	if n <= 0 {
		return nil
	}
	matches := codeSymbolRe.FindAllStringSubmatch(string(buf[:n]), maxSymbols*2)
	seen := make(map[string]struct{}, maxSymbols)
	var out []string
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		sym := m[1]
		if _, ok := seen[sym]; ok {
			continue
		}
		seen[sym] = struct{}{}
		out = append(out, sym)
		if len(out) >= maxSymbols {
			break
		}
	}
	return out
}

// --- Tier 1 #3: Offline Windows WinRT OCR Fallback (Canvas / PDF / Non-UIA) ---

var (
	ocrUser32                 = syscall.NewLazyDLL("user32.dll")
	ocrGdi32                  = syscall.NewLazyDLL("gdi32.dll")
	procOCRGetWindowRect      = ocrUser32.NewProc("GetWindowRect")
	procOCRGetWindowDC        = ocrUser32.NewProc("GetWindowDC")
	procOCRReleaseDC          = ocrUser32.NewProc("ReleaseDC")
	procOCRPrintWindow        = ocrUser32.NewProc("PrintWindow")
	procOCRCreateCompatibleDC = ocrGdi32.NewProc("CreateCompatibleDC")
	procOCRDeleteDC           = ocrGdi32.NewProc("DeleteDC")
	procOCRCreateCompatBitmap = ocrGdi32.NewProc("CreateCompatibleBitmap")
	procOCRSelectObject       = ocrGdi32.NewProc("SelectObject")
	procOCRDeleteObject       = ocrGdi32.NewProc("DeleteObject")
	procOCRBitBlt             = ocrGdi32.NewProc("BitBlt")
	procOCRGetDIBits          = ocrGdi32.NewProc("GetDIBits")

	ocrCacheMu sync.Mutex
	ocrCache   = make(map[uintptr]cachedWorkspaceTerms)
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

const (
	pwRenderFullContent = 0x00000002
	srccopyROP          = 0x00CC0020
	biRGB               = 0
	dibRGBColors        = 0
)

// captureWindowOCRTerms captures the target window to a temporary BMP and runs
// Windows 10/11's built-in offline WinRT OcrEngine to harvest distinctive terms
// for non-UIA surfaces (Figma, PDFs, Zoom slides, remote desktop).
// Runs strictly asynchronously with a 1200ms timeout and 5s per-HWND cache.
func captureWindowOCRTerms(hwnd uintptr, maxTerms int) []string {
	if hwnd == 0 || maxTerms <= 0 {
		return nil
	}

	ocrCacheMu.Lock()
	if entry, ok := ocrCache[hwnd]; ok && time.Since(entry.fetchedAt) < 5*time.Second {
		ocrCacheMu.Unlock()
		return entry.terms
	}
	ocrCacheMu.Unlock()

	tmpPath, err := captureWindowToTempBMP(hwnd)
	if err != nil || tmpPath == "" {
		return nil
	}
	defer os.Remove(tmpPath)

	text := runWinRTOCR(tmpPath, 1200*time.Millisecond)
	if strings.TrimSpace(text) == "" {
		return nil
	}
	terms := extractDistinctiveScreenTerms([]string{text}, maxTerms)

	ocrCacheMu.Lock()
	ocrCache[hwnd] = cachedWorkspaceTerms{
		terms:     terms,
		fetchedAt: time.Now(),
	}
	ocrCacheMu.Unlock()
	return terms
}

func captureWindowToTempBMP(hwnd uintptr) (string, error) {
	var rect winRect
	r, _, _ := procOCRGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	if r == 0 {
		return "", fmt.Errorf("GetWindowRect failed")
	}
	w := int(rect.Right - rect.Left)
	h := int(rect.Bottom - rect.Top)
	if w < 100 || h < 80 {
		return "", fmt.Errorf("window too small")
	}
	if w > 1920 {
		w = 1920
	}
	if h > 1200 {
		h = 1200
	}

	winDC, _, _ := procOCRGetWindowDC.Call(hwnd)
	if winDC == 0 {
		return "", fmt.Errorf("GetWindowDC failed")
	}
	defer procOCRReleaseDC.Call(hwnd, winDC)

	memDC, _, _ := procOCRCreateCompatibleDC.Call(winDC)
	if memDC == 0 {
		return "", fmt.Errorf("CreateCompatibleDC failed")
	}
	defer procOCRDeleteDC.Call(memDC)

	bmp, _, _ := procOCRCreateCompatBitmap.Call(winDC, uintptr(w), uintptr(h))
	if bmp == 0 {
		return "", fmt.Errorf("CreateCompatibleBitmap failed")
	}
	defer procOCRDeleteObject.Call(bmp)

	oldObj, _, _ := procOCRSelectObject.Call(memDC, bmp)
	defer procOCRSelectObject.Call(memDC, oldObj)

	// PW_RENDERFULLCONTENT works on hardware-accelerated Chrome/Electron/Figma windows.
	okPrint, _, _ := procOCRPrintWindow.Call(hwnd, memDC, pwRenderFullContent)
	if okPrint == 0 {
		procOCRBitBlt.Call(memDC, 0, 0, uintptr(w), uintptr(h), winDC, 0, 0, srccopyROP)
	}

	stride := ((w*3 + 3) / 4) * 4
	imgSize := stride * h
	pixels := make([]byte, imgSize)

	bih := bitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		BiWidth:       int32(w),
		BiHeight:      int32(h),
		BiPlanes:      1,
		BiBitCount:    24,
		BiCompression: biRGB,
		BiSizeImage:   uint32(imgSize),
	}

	lines, _, _ := procOCRGetDIBits.Call(
		memDC,
		bmp,
		0,
		uintptr(h),
		uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(unsafe.Pointer(&bih)),
		dibRGBColors,
	)
	if lines == 0 {
		return "", fmt.Errorf("GetDIBits failed")
	}

	f, err := os.CreateTemp("", "localflow-ocr-*.bmp")
	if err != nil {
		return "", err
	}
	tmpPath := f.Name()

	// Write 14-byte BITMAPFILEHEADER + 40-byte BITMAPINFOHEADER + pixel data.
	var fh [14]byte
	fh[0] = 'B'
	fh[1] = 'M'
	binary.LittleEndian.PutUint32(fh[2:6], uint32(14+40+imgSize))
	binary.LittleEndian.PutUint32(fh[10:14], 14+40)

	if _, err := f.Write(fh[:]); err != nil {
		f.Close()
		os.Remove(tmpPath)
		return "", err
	}
	if err := binary.Write(f, binary.LittleEndian, &bih); err != nil {
		f.Close()
		os.Remove(tmpPath)
		return "", err
	}
	if _, err := f.Write(pixels); err != nil {
		f.Close()
		os.Remove(tmpPath)
		return "", err
	}
	f.Close()
	return tmpPath, nil
}

func runWinRTOCR(bmpPath string, timeout time.Duration) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// Offline Windows 10/11 WinRT OcrEngine via PowerShell (zero external dependencies, zero network).
	escapedPath := strings.ReplaceAll(bmpPath, "'", "''")
	psScript := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$null = [Windows.Storage.StorageFile,Windows.Storage,ContentType=WindowsRuntime]
$null = [Windows.Graphics.Imaging.BitmapDecoder,Windows.Graphics.Imaging,ContentType=WindowsRuntime]
$null = [Windows.Media.Ocr.OcrEngine,Windows.Media.Ocr,ContentType=WindowsRuntime]
$asTaskGeneric = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`+"`"+`1' })[0]
function Await($WinRtTask, $ResultType) {
  $asTask = $asTaskGeneric.MakeGenericMethod($ResultType)
  $netTask = $asTask.Invoke($null, @($WinRtTask))
  $netTask.Wait(-1) | Out-Null
  $netTask.Result
}
$file = Await ([Windows.Storage.StorageFile]::GetFileFromPathAsync('%s')) ([Windows.Storage.StorageFile])
$stream = Await ($file.OpenAsync([Windows.Storage.FileAccessMode]::Read)) ([Windows.Storage.Streams.IRandomAccessStream])
$decoder = Await ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($stream)) ([Windows.Graphics.Imaging.BitmapDecoder])
$bitmap = Await ($decoder.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])
$engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages()
if ($null -ne $engine) {
  $res = Await ($engine.RecognizeAsync($bitmap)) ([Windows.Media.Ocr.OcrResult])
  Write-Output $res.Text
}
`, escapedPath)

	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(out)
}
