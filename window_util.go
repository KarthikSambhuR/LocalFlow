//go:build windows

package main

import (
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	gwlStyle          = ^uintptr(15) // -16 as uintptr (GWL_STYLE)
	gwlExStyle        = ^uintptr(19) // -20 as uintptr (GWLP_EXSTYLE)
	wsExTopmost       = uintptr(0x00000008) // WS_EX_TOPMOST
	wsExLayered       = uintptr(0x00080000)
	wsExTransparent   = uintptr(0x00000020)
	wsExNoActivate    = uintptr(0x08000000)
	wsExAppWindow     = uintptr(0x00040000) // Forces window onto taskbar
	wsExToolWindow    = uintptr(0x00000080) // Prevents taskbar icon
	swHide            = uintptr(0)          // SW_HIDE
	swShowNoActivate  = uintptr(4)          // SW_SHOWNOACTIVATE — shows without stealing focus

	// Normal Window Styles
	wsCaption         = uintptr(0x00C00000)
	wsSysMenu         = uintptr(0x00080000)
	wsThickFrame      = uintptr(0x00040000)
	wsMinimizeBox     = uintptr(0x00020000)
	wsMaximizeBox     = uintptr(0x00010000)
	wsPopup           = uintptr(0x80000000)

	// SetWindowPos flags & handles
	hwndTopmost       = ^uintptr(0)         // (HWND)-1: HWND_TOPMOST
	swpNoSize         = uintptr(0x0001)
	swpNoMove         = uintptr(0x0002)
	swpNoActivate     = uintptr(0x0010)
	swpShowWindow     = uintptr(0x0040)
	swpFrameChanged   = uintptr(0x0020)     // Forces the window frame and taskbar presence to be updated
	swpFlags          = swpNoSize | swpNoMove | swpNoActivate | swpShowWindow | swpFrameChanged
)

var (
	user32                = syscall.NewLazyDLL("user32.dll")
	procFindWindowW       = user32.NewProc("FindWindowW")
	procIsWindow          = user32.NewProc("IsWindow")
	procGetSystemMetrics  = user32.NewProc("GetSystemMetrics")
	procGetWindowLongPtrW = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW = user32.NewProc("SetWindowLongPtrW")
	procShowWindow        = user32.NewProc("ShowWindow")
	procSetWindowPos      = user32.NewProc("SetWindowPos")

	cachedOverlayHWND    atomic.Uintptr
	overlayStylesApplied atomic.Bool
)

// getHWND finds the Wails window handle by its title, caching the result for fast hotkey shows.
func getHWND() uintptr {
	if cached := cachedOverlayHWND.Load(); cached != 0 {
		if valid, _, _ := procIsWindow.Call(cached); valid != 0 {
			return cached
		}
		cachedOverlayHWND.Store(0)
		overlayStylesApplied.Store(false)
	}
	title, _ := syscall.UTF16PtrFromString("LocalFlow Pill Overlay")
	hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(title)))
	if hwnd != 0 {
		cachedOverlayHWND.Store(hwnd)
	}
	return hwnd
}

// switchToSettingsWindow morphs the window into a standard desktop window with title bar and resizable borders.
func switchToSettingsWindow() {
	hwnd := getHWND()
	if hwnd == 0 {
		return
	}
	overlayStylesApplied.Store(false)

	// 1. Remove transparent/ghost styles (EXSTYLE) and add app window style
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	newExStyle := (exStyle & ^(wsExTransparent | wsExNoActivate | wsExToolWindow)) | wsExAppWindow
	procSetWindowLongPtrW.Call(hwnd, gwlExStyle, newExStyle)

	// 2. Add normal window borders/caption (STYLE)
	style, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
	newStyle := (style & ^wsPopup) | wsCaption | wsSysMenu | wsThickFrame | wsMinimizeBox | wsMaximizeBox
	procSetWindowLongPtrW.Call(hwnd, gwlStyle, newStyle)

	procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoSize|swpNoMove|swpFrameChanged)
}

// switchToOverlayWindow morphs the window back into the invisible, fullscreen, click-through overlay.
func switchToOverlayWindow() {
	hwnd := getHWND()
	if hwnd == 0 {
		return
	}

	// 1. Re-apply transparent/ghost styles (EXSTYLE) and strip WS_EX_APPWINDOW
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	newExStyle := (exStyle & ^wsExAppWindow) | wsExLayered | wsExTransparent | wsExNoActivate | wsExToolWindow | wsExTopmost
	procSetWindowLongPtrW.Call(hwnd, gwlExStyle, newExStyle)

	// 2. Remove title bar/borders (STYLE)
	style, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
	newStyle := (style & ^(wsCaption | wsSysMenu | wsThickFrame | wsMinimizeBox | wsMaximizeBox)) | wsPopup
	procSetWindowLongPtrW.Call(hwnd, gwlStyle, newStyle)

	procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoActivate|swpFrameChanged)
}

// showWindowNoActivate makes the window visible WITHOUT stealing focus or
// deselecting the currently active text field in another application.
// It ALWAYS ensures the window is in overlay (ghost) mode first,
// so opening Settings and then pressing the hotkey never shows settings again.
func showWindowNoActivate() {
	hwnd := getHWND()
	if hwnd == 0 {
		return
	}

	if !overlayStylesApplied.Load() {
		switchToOverlayWindow()
		overlayStylesApplied.Store(true)
	}

	procShowWindow.Call(hwnd, swShowNoActivate)
	// Explicitly bring window to the top of the Z-order with HWND_TOPMOST without activating
	procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpFlags)
}

// hideOverlayWindow hides the pill window using Win32 SW_HIDE to guarantee
// no taskbar phantom entry is retained when the window is hidden.
func hideOverlayWindow() {
	hwnd := getHWND()
	if hwnd != 0 {
		procShowWindow.Call(hwnd, swHide)
	}
}

// applyOverlayStyles finds the window and applies click-through + no-activate + no-taskbar styles.
// It polls rapidly at startup to catch the window handle as soon as Wails registers it.
func applyOverlayStyles() {
	for i := 0; i < 40; i++ {
		hwnd := getHWND()
		if hwnd != 0 {
			// Window found. Temporarily hide, apply styles, and refresh frame
			// This removes any taskbar button created during window initialization.
			procShowWindow.Call(hwnd, swHide)
			applyOverlayStylesHWND(hwnd)
			overlayStylesApplied.Store(true)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// applyOverlayStylesHWND applies:
//   - WS_EX_TOPMOST      → keeps window always on top of all windows
//   - WS_EX_TRANSPARENT  → clicks pass through to windows underneath
//   - WS_EX_NOACTIVATE   → window won't steal keyboard focus
//   - WS_EX_LAYERED      → required for the above two to work correctly
//   - WS_EX_TOOLWINDOW   → avoids showing icon in taskbar
//   - & ^WS_EX_APPWINDOW → explicitly removes taskbar presence
// positionOverlayBottomCenter places the compact 600x240 overlay at the bottom-center
// of the primary screen so .module (bottom: 80px) and .live-preview-pill render in the
// exact same screen coordinates while using 93% less transparent compositor VRAM than 1920x1080.
func positionOverlayBottomCenter(hwnd uintptr) {
	const (
		pillW = 600
		pillH = 240
	)
	screenW, _, _ := procGetSystemMetrics.Call(0) // SM_CXSCREEN
	screenH, _, _ := procGetSystemMetrics.Call(1) // SM_CYSCREEN
	if screenW == 0 || screenH == 0 {
		return
	}
	x := (int(screenW) - pillW) / 2
	y := int(screenH) - pillH
	procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(x), uintptr(y), pillW, pillH, swpNoActivate|swpFrameChanged)
}

func applyOverlayStylesHWND(hwnd uintptr) {
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	newStyle := (exStyle & ^wsExAppWindow) | wsExLayered | wsExTransparent | wsExNoActivate | wsExToolWindow | wsExTopmost
	procSetWindowLongPtrW.Call(hwnd, gwlExStyle, newStyle)
	positionOverlayBottomCenter(hwnd)
}

// makeWindowClickable is now superseded by switchToSettingsWindow, but kept for direct calls
func makeWindowClickable() {
	switchToSettingsWindow()
}

