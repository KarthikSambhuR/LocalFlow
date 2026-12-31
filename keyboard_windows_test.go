package main

import (
	"testing"
	"time"
)

func defaultShortcut() shortcutState {
	var s shortcutState
	s.configure(keyboardShortcutConfig{key1Rawcode: vkLControl, key2Rawcode: vkLWin})
	return s
}

func TestKeyboardModifierOrder(t *testing.T) {
	for _, ctrl := range []uint16{vkLControl, vkRControl} {
		for _, win := range []uint16{vkLWin, vkRWin} {
			for _, press := range [][2]uint16{{ctrl, win}, {win, ctrl}} {
				for _, release := range [][2]uint16{{ctrl, win}, {win, ctrl}} {
					s := defaultShortcut()
					now := time.Now()
					for i, k := range []uint16{press[0], press[1], press[1], release[0], release[1], 'G'} {
						down := i < 3 || i == 5
						d := s.handle(k, down, now)
						wantMask := !down && isWinRawcode(k)
						if d.consume || d.cancel || d.mask != wantMask || d.changed != (i == 1 || i == 3) || d.active != (i == 1 || i == 2) {
							t.Fatalf("press %v release %v step %d: %+v", press, release, i, d)
						}
					}
				}
			}
		}
	}
}

func TestKeyboardNativeShortcuts(t *testing.T) {
	for _, keys := range [][]uint16{{'G'}, {vkLWin}, {vkRWin, 'G'}, {vkLWin, 'E'}, {vkLWin, 'L'}, {vkLWin, 'R'}, {vkLWin, vkLShift, 'S'}, {vkLWin, 0x09}, {vkLControl, 'V'}, {vkLControl, 'C'}, {vkLWin, 'D', vkLControl}} {
		s := defaultShortcut()
		for _, down := range []bool{true, false} {
			for _, k := range keys {
				if d := s.handle(k, down, time.Now()); d != (keyDecision{}) {
					t.Fatalf("native %v: %+v", keys, d)
				}
			}
		}
	}
}

func TestKeyboardDesktopShortcutCancels(t *testing.T) {
	s := defaultShortcut()
	now := time.Now()
	s.handle(vkLControl, true, now)
	s.handle(vkLWin, true, now)
	d := s.handle('D', true, now)
	if !d.cancel || !d.changed || d.consume || d.mask {
		t.Fatal(d)
	}
	for _, k := range []uint16{'D', vkLWin, vkLControl} {
		if d := s.handle(k, false, now); d != (keyDecision{}) {
			t.Fatal(d)
		}
	}
	s.handle(vkLWin, true, now)
	if !s.handle(vkLControl, true, now).active {
		t.Fatal("shortcut did not rearm")
	}
}

func TestKeyboardMissingRelease(t *testing.T) {
	for _, missing := range []uint16{vkLControl, vkLWin} {
		s := defaultShortcut()
		now := time.Now()
		s.handle(vkLControl, true, now)
		s.handle(vkLWin, true, now)
		check := func(k uint16) bool { return k != missing && !isSameHotkeyKey(k, missing) }
		// Fresh press must never be pruned
		if s.reconcile(now.Add(time.Millisecond), check) {
			t.Fatal("pruned fresh press")
		}
		// Transient missed polls (< reconcileMissThreshold) must NOT drop the active chord
		for i := 1; i < reconcileMissThreshold; i++ {
			if s.reconcile(now.Add(time.Second+time.Duration(i)*100*time.Millisecond), check) || !s.active {
				t.Fatalf("dropped chord prematurely on miss %d", i)
			}
		}
		// Confirming on the threshold poll cleanly reconciles a genuinely missed release
		if !s.reconcile(now.Add(2*time.Second), check) || s.active {
			t.Fatal("missed release after threshold")
		}
		if d := s.handle('G', true, now); d != (keyDecision{}) {
			t.Fatal(d)
		}
	}

	// Sibling modifier check: holding Right Ctrl when normalized to vkLControl must NOT drop
	s := defaultShortcut()
	now := time.Now()
	s.handle(vkLControl, true, now)
	s.handle(vkLWin, true, now)
	rightCtrlCheck := func(k uint16) bool { return k == vkRControl || k == vkLWin }
	for i := 0; i < reconcileMissThreshold+2; i++ {
		if s.reconcile(now.Add(time.Second+time.Duration(i)*100*time.Millisecond), rightCtrlCheck) || !s.active {
			t.Fatal("dropped chord while sibling Right Ctrl was still down")
		}
	}
}

func TestKeyboardBothSidesAndCapture(t *testing.T) {
	s := defaultShortcut()
	now := time.Now()
	for _, k := range []uint16{vkLControl, vkRControl, vkLWin, vkRWin} {
		s.handle(k, true, now)
	}
	s.handle(vkLControl, false, now)
	s.handle(vkLWin, false, now)
	if !s.active {
		t.Fatal("right modifiers still held")
	}
	if !s.configure(keyboardShortcutConfig{capture: true}) {
		t.Fatal("capture should cancel")
	}
	for _, k := range []uint16{vkLControl, vkLWin, 'G'} {
		if d := s.handle(k, true, now); d != (keyDecision{}) {
			t.Fatal(d)
		}
	}
	s.configure(keyboardShortcutConfig{key1Rawcode: vkRControl, key2Rawcode: 'K'})
	if s.handle('K', true, now).active || !s.handle(vkLControl, true, now).active {
		t.Fatal("custom shortcut")
	}
}

func TestKeyboardCopilot(t *testing.T) {
	var s shortcutState
	now := time.Now()
	s.configure(keyboardShortcutConfig{key1Rawcode: 255, key2Rawcode: 255})
	for _, k := range []uint16{vkLWin, vkLShift, 'S'} {
		if d := s.handle(k, true, now); d != (keyDecision{}) {
			t.Fatal(d)
		}
	}
	s.handle('S', false, now)
	if d := s.handle(vkF23, true, now); !d.active || !d.consume {
		t.Fatal(d)
	}
	s.configure(keyboardShortcutConfig{capture: true})
	if !s.handle(vkF23, false, now).consume {
		t.Fatal("leaked F23 release")
	}
}

func TestKeyboardPasteSafety(t *testing.T) {
	for _, held := range []uint16{vkLControl, vkRControl, vkLWin, vkRWin, 0x10, 0x12, 'V'} {
		if !pasteKeysHeld(func(k uint16) bool { return k == held }) {
			t.Fatalf("paste with key %d", held)
		}
	}
	if pasteKeysHeld(func(uint16) bool { return false }) {
		t.Fatal("paste blocked while idle")
	}
}
