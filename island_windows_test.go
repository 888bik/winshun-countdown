//go:build windows

package main

import (
	"syscall"
	"testing"
)

func TestIslandTopCenterUsesMonitorWorkArea(t *testing.T) {
	cases := []struct {
		name         string
		work         rect
		width        int
		wantX, wantY int
	}{
		{
			name:  "primary monitor",
			work:  rect{left: 0, top: 0, right: 1920, bottom: 1040},
			width: 200, wantX: 860, wantY: 0,
		},
		{
			name:  "secondary monitor left of primary",
			work:  rect{left: -1920, top: 0, right: 0, bottom: 1040},
			width: 340, wantX: -1130, wantY: 0,
		},
		{
			name:  "work area below screen top",
			work:  rect{left: 0, top: 48, right: 1366, bottom: 768},
			width: 200, wantX: 583, wantY: 48,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x, y := islandTopCenter(tc.work, tc.width)
			if x != tc.wantX || y != tc.wantY {
				t.Fatalf("islandTopCenter(%+v, %d) = (%d, %d), want (%d, %d)", tc.work, tc.width, x, y, tc.wantX, tc.wantY)
			}
		})
	}
}

func TestIslandTopCenterAddsNewMonitorProcs(t *testing.T) {
	for _, proc := range []*syscall.LazyProc{islandProcMonitorFromWindow, islandProcGetMonitorInfoW} {
		if err := proc.Find(); err != nil {
			t.Fatalf("island monitor proc not found: %v", err)
		}
	}
}

// TestIslandProcsResolve fails loudly if any island Win32 proc is bound to
// the wrong DLL. A wrong binding is invisible on Linux (the island backend
// is a stub there) and crashes the process with an access violation the
// first time the proc is called on Windows.
func TestIslandProcsResolve(t *testing.T) {
	procs := []struct {
		name string
		proc *syscall.LazyProc
	}{
		{"TrackMouseEvent", islandProcTrackMouseEvent},
		{"RoundRect", islandProcRoundRect},
		{"CreatePen", islandProcCreatePen},
		{"GetCursorPos", islandProcGetCursorPos},
		{"GetWindowRect", islandProcGetWindowRect},
		{"SetWindowPos", islandProcSetWindowPos},
		{"GetSystemMetrics", islandProcGetSystemMetrics},
		{"InvalidateRect", islandProcInvalidateRect},
		{"GetStockObject", islandProcGetStockObject},
		{"RegisterClassExW", islandProcRegisterClassEx},
		{"CreateWindowExW", islandProcCreateWindowEx},
		{"DestroyWindow", islandProcDestroyWindow},
		{"ShowWindow", islandProcShowWindow},
		{"SetTimer", islandProcSetTimer},
		{"KillTimer", islandProcKillTimer},
		{"DefWindowProcW", islandProcDefWindowProc},
		{"GetModuleHandleW", islandProcGetModuleHandle},
		{"FillRect", islandProcFillRect},
		{"CreateSolidBrush", islandProcCreateSolidBrush},
		{"DeleteObject", islandProcDeleteObject},
		{"SelectObject", islandProcSelectObject},
		{"SetTextColor", islandProcSetTextColor},
		{"SetBkMode", islandProcSetBkMode},
		{"DrawTextW", islandProcDrawText},
		{"CreateFontW", islandProcCreateFont},
		{"BeginPaint", islandProcBeginPaint},
		{"EndPaint", islandProcEndPaint},
		{"GetClientRect", islandProcGetClientRect},
		{"PostMessageW", islandProcPostMessage},
		{"GetMessageW", islandProcGetMessage},
		{"TranslateMessage", islandProcTranslateMessage},
		{"DispatchMessageW", islandProcDispatchMessage},
		{"PostQuitMessage", islandProcPostQuitMessage},
		{"GetDpiForWindow", islandProcGetDpiForWindow},
		{"GetDC", islandProcGetDC},
		{"ReleaseDC", islandProcReleaseDC},
		{"GetTextExtentPoint32W", islandProcGetTextExtentPoint32},
		{"UpdateLayeredWindow", islandProcUpdateLayeredWindow},
		{"CreateDIBSection", islandProcCreateDIBSection},
		{"CreateCompatibleDC", islandProcCreateCompatibleDC},
		{"DeleteDC", islandProcDeleteDC},
		{"MonitorFromWindow", islandProcMonitorFromWindow},
		{"GetMonitorInfoW", islandProcGetMonitorInfoW},
		{"SetCapture", islandProcSetCapture},
		{"ReleaseCapture", islandProcReleaseCapture},
		{"GetForegroundWindow", islandProcGetForegroundWindow},
		{"IsZoomed", islandProcIsZoomed},
		{"GetWindowThreadProcessId", islandProcGetWindowThreadPID},
		{"GetClassNameW", islandProcGetClassNameW},
		{"ClientToScreen", islandProcClientToScreen},
		{"GetCurrentProcessId", islandProcGetCurrentPID},
	}
	if len(procs) != 51 {
		t.Fatalf("island proc list has %d entries, want 51; update the list when procs are added", len(procs))
	}
	for _, p := range procs {
		if err := p.proc.Find(); err != nil {
			t.Fatalf("island proc %s not found: %v", p.name, err)
		}
	}
}

func TestIslandPalette(t *testing.T) {
	dark := islandPalette(true)
	wantDark := islandColors{
		bg: 0x00271811, title: 0x00FFFFFF, secondary: 0x00AFA39C, div: 0x0037291F,
		orange: 0x001673F9, panelBorder: 0x0063554B, cardBg: 0x0037291F,
		cardBorder: 0x00515137, hoverBorder: 0x0063554B, pillBg: 0x0037291F, pillBorder: 0x00515137,
		pressedBorder: 0x0080726B, pressedCardBg: 0x00515137,
	}
	if dark != wantDark {
		t.Fatalf("islandPalette(true) = %+v, want %+v", dark, wantDark)
	}
	light := islandPalette(false)
	wantLight := islandColors{
		bg: 0x00FBFAF9, title: 0x00182711, secondary: 0x0080726B, div: 0x00EBE7E5,
		orange: 0x000C58EA, panelBorder: 0x00EBE7E5, cardBg: 0x00FFFFFF,
		cardBorder: 0x00EBE7E5, hoverBorder: 0x00DBD5D1, pillBg: 0x00FFFFFF, pillBorder: 0x00EBE7E5,
		pressedBorder: 0x00AFA39C, pressedCardBg: 0x00F6F4F3,
	}
	if light != wantLight {
		t.Fatalf("islandPalette(false) = %+v, want %+v", light, wantLight)
	}
}

func TestIslandDragArmingAndCancel(t *testing.T) {
	b := &islandWinBackend{dpi: 96, offset: 10, pressedRow: -1, pressedHalf: -1}
	b.dragBegin(100, 20)
	if !b.dragArmed || b.dragging || b.dragStartOffset != 10 {
		t.Fatalf("dragBegin: armed=%v dragging=%v start=%d", b.dragArmed, b.dragging, b.dragStartOffset)
	}
	// Within 6px: still armed, no drag, so mouse-up stays a click.
	b.dragMove(104, 22)
	if b.dragging {
		t.Fatal("4px move must not start a drag")
	}
	// Horizontal-only movement must start a drag: the island is pinned to
	// the top edge, so dy stays 0 for a real drag along it.
	b.dragMove(120, 20)
	if !b.dragging {
		t.Fatal("20px horizontal move must start a drag")
	}
	b.dragCancel()
	if b.dragging || b.dragArmed || b.offset != 10 {
		t.Fatalf("Esc must cancel and restore offset: dragging=%v armed=%v offset=%d", b.dragging, b.dragArmed, b.offset)
	}
}

func TestIslandPressedStateSetClearAndLeave(t *testing.T) {
	b := &islandWinBackend{pressedRow: -1, pressedHalf: -1, dpi: 96, items: make([]trayTimerSnapshot, 3)}
	if b.pressed || b.pressedRow != -1 || b.pressedHalf != -1 {
		t.Fatalf("new backend must start unpressed: %+v", b)
	}
	// Expanded row press records the exact row/half for the render feedback.
	b.expanded = true
	b.pressAt(260, 58+2*52+10) // row 2, second action half
	if !b.pressed || b.pressedRow != 2 || b.pressedHalf != 1 {
		t.Fatalf("row press: pressed=%v row=%d half=%d", b.pressed, b.pressedRow, b.pressedHalf)
	}
	// Mouse leave clears press as well as hover.
	b.onPointerLeave()
	if b.pressed || b.pressedRow != -1 || b.pressedHalf != -1 {
		t.Fatalf("leave must clear press: pressed=%v row=%d half=%d", b.pressed, b.pressedRow, b.pressedHalf)
	}
	// Collapsed pill press has no row target.
	b.expanded = false
	b.pressAt(-1, -1)
	if !b.pressed || b.pressedRow != -1 || b.pressedHalf != -1 {
		t.Fatalf("collapsed press must set pressed without a row: %+v", b)
	}
	b.releasePress()
	if b.pressed || b.pressedRow != -1 || b.pressedHalf != -1 {
		t.Fatalf("release must clear press: %+v", b)
	}
}
