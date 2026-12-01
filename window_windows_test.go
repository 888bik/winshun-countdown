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

func TestWindowCardGeometry(t *testing.T) {
	const scale = 1.0
	// Header 40 + 6 rows*52 + 10 gap + 38 all-button + 10 bottom = 410.
	if got := windowClientHeight(6, scale); got != 410 {
		t.Fatalf("client height for 6 rows = %d, want 410", got)
	}
	if got := windowClientHeight(2, scale); got != 202 {
		t.Fatalf("client height for 2 rows = %d, want 202", got)
	}
	// Row 0 spans y=40..92, row 2 starts at 144.
	if got := windowRowTop(0, scale); got != 40 {
		t.Fatalf("row 0 top = %d, want 40", got)
	}
	if got := windowRowTop(2, scale); got != 144 {
		t.Fatalf("row 2 top = %d, want 144", got)
	}
	// Close hot zone: 28x28 at the top-right with 10px inset.
	z := windowCloseZone(340, scale)
	if z.left != 302 || z.top != 6 || z.right != 330 || z.bottom != 34 {
		t.Fatalf("close zone = %+v, want {302 6 330 34}", z)
	}
}

func TestWindowButtonKindByID(t *testing.T) {
	primary := map[int]bool{2000: true, 1000: true, 1003: true}
	for id, want := range primary {
		if got := isPrimaryButton(id); got != want {
			t.Fatalf("isPrimaryButton(%d) = %v, want %v", id, got, want)
		}
	}
	for _, id := range []int{4000, 3000, 3005} {
		if isPrimaryButton(id) {
			t.Fatalf("isPrimaryButton(%d) = true, want false", id)
		}
	}
}

func TestCardPalette(t *testing.T) {
	dark := cardPalette(true)
	wantDark := cardColors{
		bg: 0x00271811, title: 0x00FFFFFF, secondary: 0x00AFA39C,
		divider: 0x0037291F, accent: 0x001673F9, accentHi: 0x000C58EA,
		btnHover: 0x0037291F, btnBorder: 0x0063554B, btnText: 0x00DBD5D1, btnPrimaryText: 0x00FFFFFF,
	}
	if dark != wantDark {
		t.Fatalf("cardPalette(true) = %+v, want %+v", dark, wantDark)
	}
	light := cardPalette(false)
	wantLight := cardColors{
		bg: 0x00FBFAF9, title: 0x00182711, secondary: 0x0080726B,
		divider: 0x00EBE7E5, accent: 0x000C58EA, accentHi: 0x000C58EA,
		btnHover: 0x00EBE7E5, btnBorder: 0x00DBD5D1, btnText: 0x00415137, btnPrimaryText: 0x00FFFFFF,
	}
	if light != wantLight {
		t.Fatalf("cardPalette(false) = %+v, want %+v", light, wantLight)
	}
}
