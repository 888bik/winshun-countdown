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
	}
	if len(procs) != 43 {
		t.Fatalf("island proc list has %d entries, want 43; update the list when procs are added", len(procs))
	}
	for _, p := range procs {
		if err := p.proc.Find(); err != nil {
			t.Fatalf("island proc %s not found: %v", p.name, err)
		}
	}
}
