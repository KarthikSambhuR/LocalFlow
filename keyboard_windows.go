package main

import (
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const (
	vkF23                  = 0x86
	vkLShift               = 0xa0
	// Unassigned key used to prevent a modifier-only chord opening Start.
	vkMenuMask             = 0xe8
	reconcileMissThreshold = 4
)

type keyEvent struct{ active, cancel bool }

// Only the hook thread touches this state. The recorder receives complete
// transitions, never individual modifier edges it would have to reconstruct.
type shortcutState struct {
	cfg             keyboardShortcutConfig
	held            map[uint16]time.Time
	missCounts      map[uint16]int
	suppressed      map[uint16]bool
	active, blocked bool
	winNeedsMask    bool
}

func (s *shortcutState) configure(cfg keyboardShortcutConfig) bool {
	if s.held != nil && s.cfg == cfg {
		return false
	}
	cancel := s.active
	s.cfg = cfg
	s.active, s.blocked, s.winNeedsMask = false, false, false
	s.held = make(map[uint16]time.Time)
	s.missCounts = make(map[uint16]int)
	// Still consume the matching release if settings changed mid-Copilot.
	if s.suppressed == nil {
		s.suppressed = make(map[uint16]bool)
	}
	return cancel
}

func (s *shortcutState) down(k uint16) bool {
	for key := range s.held {
		if isSameHotkeyKey(key, k) {
			return true
		}
	}
	return false
}

func (s *shortcutState) matches(k uint16) bool {
	if s.cfg.key1Rawcode == 255 {
		return isWinRawcode(k) || k == vkLShift || k == vkF23 || k == vkLaunchApp1 || k == vkLaunchApp2
	}
	return isSameHotkeyKey(k, s.cfg.key1Rawcode) || isSameHotkeyKey(k, s.cfg.key2Rawcode)
}

func (s *shortcutState) chord() bool {
	a, b := s.cfg.key1Rawcode, s.cfg.key2Rawcode
	if a == 255 {
		return s.down(vkLaunchApp1) || s.down(vkLaunchApp2) || (s.down(vkLWin) && s.down(vkLShift) && s.down(vkF23))
	}
	return a != 0 && b != 0 && !isSameHotkeyKey(a, b) && s.down(a) && s.down(b)
}

type keyDecision struct {
	keyEvent
	changed, consume, mask bool
}

func (s *shortcutState) handle(k uint16, down bool, now time.Time) (d keyDecision) {
	d.consume = s.suppressed[k]
	if !down {
		delete(s.suppressed, k)
	}
	if s.cfg.capture {
		return
	}
	if down && s.cfg.key1Rawcode == 255 && (k == vkLaunchApp1 || k == vkLaunchApp2 ||
		(k == vkF23 && s.down(vkLWin) && s.down(vkLShift))) {
		s.suppressed[k] = true
		d.consume = true
	}
	if down {
		if s.missCounts != nil {
			delete(s.missCounts, k)
		}
		if _, repeat := s.held[k]; repeat {
			d.active = s.active
			return
		}
		s.held[k] = now
	} else {
		delete(s.held, k)
		if s.missCounts != nil {
			delete(s.missCounts, k)
		}
	}
	// Ctrl+Win+another key belongs to Windows. Do not resume dictation
	// when only the extra key is released or repeats.
	chord := s.chord()
	if !chord {
		s.blocked = false
	} else {
		for key := range s.held {
			if !s.matches(key) {
				s.blocked = true
				break
			}
		}
	}
	active := chord && !s.blocked
	if s.blocked {
		// Another non-hotkey key was pressed (e.g. Ctrl+Win+D); it already masked Win.
		s.winNeedsMask = false
	}
	if active && s.down(vkLWin) {
		s.winNeedsMask = true
	}
	d.changed = active != s.active
	d.cancel = s.active && s.blocked
	d.active = active
	// Inject the Win-menu mask right before Win UP is passed to Windows so that
	// 0xE8 always lands strictly BETWEEN Win DOWN and Win UP regardless of whether
	// Ctrl or Win was pressed/released first.
	if !down && isWinRawcode(k) && s.winNeedsMask {
		d.mask = true
		s.winNeedsMask = false
	}
	s.active = active
	return
}

// Poll only for missing releases. Never infer a new press from async state.
// Requires reconcileMissThreshold consecutive missed polls before synthesizing
// a release so transient GetAsyncKeyState glitches or brief UIPI/focus shifts
// never cut off an active dictation while the user is still holding the chord.
func (s *shortcutState) reconcile(now time.Time, isDown func(uint16) bool) bool {
	if s.missCounts == nil {
		s.missCounts = make(map[uint16]int)
	}
	isKeyOrSiblingDown := func(k uint16) bool {
		if isDown(k) {
			return true
		}
		if isCtrlRawcode(k) {
			return isDown(vkLControl) || isDown(vkRControl)
		}
		if isWinRawcode(k) {
			return isDown(vkLWin) || isDown(vkRWin)
		}
		return false
	}
	wasActive := s.active
	for k, since := range s.held {
		if s.suppressed[k] || now.Sub(since) < 150*time.Millisecond {
			continue
		}
		if isKeyOrSiblingDown(k) {
			delete(s.missCounts, k)
			continue
		}
		s.missCounts[k]++
		if s.missCounts[k] >= reconcileMissThreshold {
			fmt.Printf("[Keyboard] Reconciled missing release for vk=0x%X after %d missed polls\n", k, s.missCounts[k])
			s.handle(k, false, now)
		}
	}
	return wasActive && !s.active
}

func startKeyboardHook() <-chan keyEvent {
	events := make(chan keyEvent, 64)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		var state shortcutState
		publish := func(ev keyEvent) {
			select {
			case events <- ev:
			default:
				// A stalled recorder must never block the hook or lose the final release.
				for len(events) > 0 {
					select {
					case <-events:
					default:
					}
				}
				events <- keyEvent{cancel: true}
				if ev.active {
					events <- ev
				}
			}
		}
		refresh := func() {
			if state.configure(getCachedKeyboardShortcutConfig()) {
				publish(keyEvent{cancel: true})
			}
		}
		next := user32.NewProc("CallNextHookEx")
		callback := syscall.NewCallback(func(code int, w, l uintptr) uintptr {
			if code >= 0 {
				info := (*kbdLLHookStruct)(unsafe.Pointer(l))
				down := w == wmKeyDown || w == wmSysKeyDown
				if info.flags&llkhfInjected == 0 && (down || w == wmKeyUp || w == wmSysKeyUp) {
					notifyPostPasteKey(info.vkCode, down)
					refresh()
					d := state.handle(normalizeRawcode(info.vkCode), down, time.Now())
					if d.changed {
						publish(d.keyEvent)
					}
					if d.mask {
						sendKeys(keyInput(vkMenuMask, true), keyInput(vkMenuMask, false))
					}
					if d.consume {
						return 1
					}
				}
			}
			ret, _, _ := next.Call(0, uintptr(code), w, l)
			return ret
		})
		hook, _, err := user32.NewProc("SetWindowsHookExW").Call(whKeyboardLL, callback, 0, 0)
		if hook == 0 {
			fmt.Println("Error installing keyboard hook:", err)
			return
		}
		defer user32.NewProc("UnhookWindowsHookEx").Call(hook)
		timer, _, err := user32.NewProc("SetTimer").Call(0, 0, 100, 0)
		if timer == 0 {
			fmt.Println("Error starting keyboard recovery timer:", err)
		} else {
			defer user32.NewProc("KillTimer").Call(0, timer)
		}
		getMessage := user32.NewProc("GetMessageW")
		var msg struct {
			hwnd           uintptr
			message        uint32
			wParam, lParam uintptr
			time           uint32
			x, y           int32
			private        uint32
		}
		fmt.Println("[Keyboard] Global hotkey hook installed")
		for {
			ret, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ret) <= 0 {
				publish(keyEvent{cancel: true})
				return
			}
			if msg.message == 0x0113 && msg.wParam == timer { // WM_TIMER
				refresh()
				if state.reconcile(time.Now(), isVirtualKeyDown) {
					publish(keyEvent{})
				}
			}
		}
	}()
	return events
}

func keyInput(key uint16, down bool) sendInputStruct {
	scan, _, _ := procMapVirtualKey.Call(uintptr(key), mapVKVKToVSC)
	input := sendInputStruct{inputType: inputKeyboard, ki: keyboardInput{wVk: key, wScan: uint16(scan)}}
	if isExtendedKey(key) {
		input.ki.dwFlags |= keyeventfExtendedKey
	}
	if !down {
		input.ki.dwFlags |= keyeventfKeyup
	}
	return input
}

func sendKeys(keys ...sendInputStruct) int {
	n, _, err := procSendInput.Call(uintptr(len(keys)), uintptr(unsafe.Pointer(&keys[0])), unsafe.Sizeof(keys[0]))
	runtime.KeepAlive(keys)
	if int(n) != len(keys) {
		fmt.Printf("[Keyboard] Sent %d/%d inputs: %v\n", n, len(keys), err)
	}
	return int(n)
}

func pasteKeysHeld(check func(uint16) bool) bool {
	for _, k := range []uint16{vkLWin, vkRWin, vkLControl, vkRControl, 0x10, 0x12, 0x56} {
		if check(k) {
			return true
		}
	}
	cfg := getCachedKeyboardShortcutConfig()
	return cfg.capture || (cfg.key1Rawcode != 255 && (check(cfg.key1Rawcode) || check(cfg.key2Rawcode)))
}

func waitForPasteKeys(timeout time.Duration) bool {
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); {
		if !pasteKeysHeld(isVirtualKeyDown) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func pasteCtrlV() {
	const v = 0x56
	// Submit one batch so physical keystrokes cannot interleave. Only undo
	// presses inserted by this batch if Windows accepts a partial sequence.
	keys := []sendInputStruct{keyInput(vkLControl, true), keyInput(v, true), keyInput(v, false), keyInput(vkLControl, false)}
	switch sendKeys(keys...) {
	case 1, 3:
		sendKeys(keys[3])
	case 2:
		sendKeys(keys[2:]...)
	}
}
