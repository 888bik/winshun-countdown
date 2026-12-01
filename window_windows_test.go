//go:build windows

package main

import "testing"

func TestWindowDestroyGDIRejectsNullAndZeroHandles(t *testing.T) {
	// The loop exit path calls destroyGDI even when ensureWindow failed (no
	// fonts created) or after a font creation returned NULL. Both must be
	// safe and must clear the cached handles.
	b := &winBackend{
		fontTitle:       0,
		fontSmall:       12345,
		fontButton:      0,
		rowButtons:      []uintptr{0, 0},
		snoozeButtons:   []uintptr{0},
		allButton:       0,
		allSnoozeButton: 0,
	}
	b.destroyGDI()
	if b.fontTitle != 0 || b.fontSmall != 0 || b.fontButton != 0 {
		t.Fatalf("fonts not cleared: %d/%d/%d", b.fontTitle, b.fontSmall, b.fontButton)
	}
	if len(b.rowButtons) != 0 || len(b.snoozeButtons) != 0 || b.allButton != 0 || b.allSnoozeButton != 0 {
		t.Fatalf("buttons not cleared: %#v %#v %d %d", b.rowButtons, b.snoozeButtons, b.allButton, b.allSnoozeButton)
	}
}
