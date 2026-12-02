package main

import (
	"testing"
	"time"
)

func TestIslandHoverTarget(t *testing.T) {
	// Rows start at 58, each 52 high. Action zones start at 165 and 250.
	cases := []struct {
		name      string
		x, y      int
		row, half int
	}{
		{"title", 100, 20, -1, -1},
		{"row text", 100, 70, 0, -1},
		{"row first action", 170, 70, 0, 0},
		{"row second action", 260, 70, 0, 1},
		{"second row", 260, 130, 1, 1},
		{"below rows", 260, 300, -1, -1},
	}
	for _, tc := range cases {
		row, half := islandHoverTarget(tc.x, tc.y, 58, 52, 3, islandActionStartX, islandActionSplitX)
		if row != tc.row || half != tc.half {
			t.Fatalf("%s: got row=%d half=%d, want row=%d half=%d", tc.name, row, half, tc.row, tc.half)
		}
	}
}

func TestIslandLeaveFraction(t *testing.T) {
	start := time.Unix(100, 0)
	if got, done := islandLeaveFraction(start, start); got != 0 || done {
		t.Fatalf("start = %v, %v", got, done)
	}
	if got, done := islandLeaveFraction(start, start.Add(90*time.Millisecond)); got <= 0 || got >= 1 || done {
		t.Fatalf("mid = %v, %v", got, done)
	}
	if got, done := islandLeaveFraction(start, start.Add(islandLeaveDuration)); got != 1 || !done {
		t.Fatalf("end = %v, %v", got, done)
	}
	if got, done := islandLeaveFraction(time.Time{}, start); got != 0 || !done {
		t.Fatalf("zero start = %v, %v", got, done)
	}
}

func TestIslandAlphaMask(t *testing.T) {
	mask := islandAlphaMask(20, 12, 8) // corner ellipse 8 -> radius 4
	if len(mask) != 20*12 {
		t.Fatalf("mask length = %d, want %d", len(mask), 20*12)
	}
	if got := mask[6*20+10]; got != 255 {
		t.Fatalf("centre = %d, want 255", got)
	}
	if got := mask[0]; got != 0 {
		t.Fatalf("far corner (0,0) = %d, want 0", got)
	}
	if got := mask[0*20+10]; got != 255 {
		t.Fatalf("top edge middle = %d, want 255", got)
	}
	if got := mask[6*20+0]; got != 255 {
		t.Fatalf("left edge middle = %d, want 255", got)
	}
	if got := mask[1*20+1]; got <= 0 || got >= 255 {
		t.Fatalf("near-corner (1,1) = %d, want partial coverage", got)
	}
	plain := islandAlphaMask(10, 10, 0)
	for i, v := range plain {
		if v != 255 {
			t.Fatalf("corner 0: mask[%d] = %d, want 255", i, v)
		}
	}
}

func TestIslandPointInRoundedRect(t *testing.T) {
	// 20x12, corner ellipse 8 -> radius 4, corner circle centre (4,4).
	cases := []struct {
		x, y int
		want bool
	}{
		{10, 6, true},  // centre
		{10, 0, true},  // top edge
		{0, 6, true},   // left edge
		{3, 3, true},   // inside the corner circle
		{1, 1, true},   // inside the ellipse (dist 3.54 < 4)
		{0, 1, false},  // outside the ellipse (dist 4.30 > 4)
		{0, 0, false},  // far corner
		{-1, 6, false}, // outside the window
		{20, 6, false}, // outside the window
	}
	for _, tc := range cases {
		if got := islandPointInRoundedRect(tc.x, tc.y, 20, 12, 8); got != tc.want {
			t.Fatalf("(%d,%d) = %v, want %v", tc.x, tc.y, got, tc.want)
		}
	}
}

func TestPremultiplyIslandPixels(t *testing.T) {
	// Pixels as GDI leaves them: RGB set, alpha byte zero.
	red := uint32(0x00FF0000) // R=255
	white := uint32(0x00FFFFFF)
	pixels := []uint32{red, red, white, 0}
	mask := []byte{255, 0, 128, 255}
	premultiplyIslandPixels(pixels, mask)
	if pixels[0] != 0xFFFF0000 {
		t.Fatalf("opaque red = %#x, want 0xFFFF0000", pixels[0])
	}
	if pixels[1] != 0 {
		t.Fatalf("masked-out = %#x, want 0", pixels[1])
	}
	if pixels[2] != 0x80808080 {
		t.Fatalf("half white = %#x, want 0x80808080", pixels[2])
	}
	if pixels[3] != 0xFF000000 {
		t.Fatalf("opaque black = %#x, want 0xFF000000", pixels[3])
	}
	// A mask shorter than the pixels leaves the tail untouched.
	tail := []uint32{red, red}
	premultiplyIslandPixels(tail, []byte{255})
	if tail[1] != red {
		t.Fatalf("tail = %#x, want untouched %#x", tail[1], red)
	}
}

func TestApplyIslandMaskStride(t *testing.T) {
	// Bitmap stride 10, window 6x4 (the 1.8.2 bug: the DIB is
	// allocated at the largest island size, so its stride is wider
	// than the window; applying the mask as if the rows were window
	// wide shears it and leaves the lower rows transparent).
	stride, width, height := 10, 6, 4
	pixels := make([]uint32, stride*height)
	for i := range pixels {
		pixels[i] = 0x00FFFFFF // white, alpha 0 (as GDI leaves it)
	}
	mask := make([]byte, width*height)
	for i := range mask {
		mask[i] = 255
	}
	mask[0] = 0 // top-left corner pixel transparent
	applyIslandMask(pixels, stride, width, height, mask)
	if pixels[0] != 0 {
		t.Fatalf("corner = %#x, want 0", pixels[0])
	}
	if pixels[5] != 0xFFFFFFFF {
		t.Fatalf("row 0 last = %#x, want 0xFFFFFFFF", pixels[5])
	}
	if pixels[6] != 0x00FFFFFF {
		t.Fatalf("row 0 padding = %#x, want untouched 0x00FFFFFF", pixels[6])
	}
	if pixels[10] != 0xFFFFFFFF {
		t.Fatalf("row 1 first = %#x, want 0xFFFFFFFF", pixels[10])
	}
	if pixels[35] != 0xFFFFFFFF {
		t.Fatalf("last row last = %#x, want 0xFFFFFFFF", pixels[35])
	}
	if pixels[39] != 0x00FFFFFF {
		t.Fatalf("last padding = %#x, want untouched 0x00FFFFFF", pixels[39])
	}
}

func TestClassNameFromUTF16ClampsReturnedCount(t *testing.T) {
	buf := []uint16{'C', 'o', 'n', 's', 'o', 'l', 'e', 'W', 'i', 'n', 'd', 'o', 'w', 'C', 'l', 'a', 's', 's'}
	if got := classNameFromUTF16(buf, uintptr(len(buf))); got != "ConsoleWindowClass" {
		t.Fatalf("exact count decoded %q", got)
	}
	if got := classNameFromUTF16(buf, uintptr(len(buf))+1000); got != "ConsoleWindowClass" {
		t.Fatalf("oversized count decoded %q, want clamped", got)
	}
	if got := classNameFromUTF16(buf, 0); got != "" {
		t.Fatalf("zero count decoded %q, want empty", got)
	}
}

func TestIslandCollapsedWidthFor(t *testing.T) {
	pad, gap := 12, 8
	cases := []struct {
		name                  string
		titleW, textW, extraW int
		want                  int
		single                bool
	}{
		// Single timer: time is right-aligned; only the two sides matter.
		{"single", 40, 60, 0, 132, true},
		{"single long title", 300, 60, 0, 392, true},
		{"single no title", 0, 55, 0, 79, true},
		// Multiple timers keep the old centred span with clearance.
		{"running multi", 32, 55, 12, 159, false},
		{"paused multi", 32, 100, 12, 204, false},
		{"with extra", 32, 55, 15, 159, false},
	}
	for _, tc := range cases {
		got := islandCollapsedWidthFor(tc.titleW, tc.textW, tc.extraW, pad, gap)
		if got != tc.want {
			t.Fatalf("%s: width = %d, want %d", tc.name, got, tc.want)
		}
		if tc.single {
			// Title ends at pad+titleW; the right-aligned time starts at
			// got-pad-textW. At least one gap must separate them.
			start := got - pad - tc.textW
			if tc.titleW > 0 && start < pad+tc.titleW+gap {
				t.Fatalf("%s: time starts at %d, inside title (want >= %d)", tc.name, start, pad+tc.titleW+gap)
			}
			continue
		}
		left := (got - tc.textW) / 2
		right := (got + tc.textW) / 2
		if left < pad+tc.titleW+gap {
			t.Fatalf("%s: centred text starts at %d, inside title (want >= %d)", tc.name, left, pad+tc.titleW+gap)
		}
		if right > got-pad-tc.extraW-gap {
			t.Fatalf("%s: centred text ends at %d, inside +N (want <= %d)", tc.name, right, got-pad-tc.extraW-gap)
		}
	}
}

func TestIslandDragAllowed(t *testing.T) {
	// Collapsed pill: anywhere. Expanded: the whole panel except the bottom
	// action bar, so a real mouse can grab the visible pill/rows without
	// having to hit only the first 58px title strip.
	if !islandDragAllowed(18, 36, false, 58, 40) {
		t.Fatal("collapsed pill must be draggable anywhere")
	}
	if !islandDragAllowed(25, 190, true, 58, 40) {
		t.Fatal("expanded title must be draggable")
	}
	if !islandDragAllowed(80, 190, true, 58, 40) {
		t.Fatal("expanded rows must be draggable")
	}
	if islandDragAllowed(160, 190, true, 58, 40) {
		t.Fatal("expanded bottom action bar must stay clickable")
	}
}

func TestIslandDragStarted(t *testing.T) {
	// The drag begins once either axis passes 6px. Horizontal-only movement
	// is the common case (the island is pinned to the top edge), so requiring
	// both axes to pass 6px would make it never start.
	if islandDragStarted(3, 0) {
		t.Fatal("3px horizontal must stay a click")
	}
	if islandDragStarted(0, 3) {
		t.Fatal("3px vertical must stay a click")
	}
	if islandDragStarted(6, 6) {
		t.Fatal("exactly 6px on both axes must stay a click")
	}
	if !islandDragStarted(7, 0) {
		t.Fatal("7px horizontal must start a drag")
	}
	if !islandDragStarted(0, 7) {
		t.Fatal("7px vertical must start a drag")
	}
	if !islandDragStarted(-7, 2) {
		t.Fatal("negative movement past 6px must start a drag")
	}
}

func TestIslandDragXAndOffset(t *testing.T) {
	// x = cursor - grab offset, clamped so the whole pill stays inside
	// the work area with a margin.
	cases := []struct {
		name                                     string
		cursor, grab, left, right, width, margin int
		want                                     int
	}{
		{"free", 500, 20, 0, 1536, 200, 8, 480},
		{"clamp left", 5, 20, 0, 1536, 200, 8, 8},
		{"clamp right", 1530, 20, 0, 1536, 200, 8, 1328},
		{"exact edge", 28, 20, 0, 1536, 200, 8, 8},
	}
	for _, tc := range cases {
		got := islandDragX(tc.cursor, tc.grab, tc.left, tc.right, tc.width, tc.margin)
		if got != tc.want {
			t.Fatalf("%s: x=%d want %d", tc.name, got, tc.want)
		}
	}
	// Offset is simply x minus the centred x (width/2 alignment is
	// handled by the centre point passed in).
	if got := islandOffsetFromX(500, 668, 200); got != -68 {
		t.Fatalf("offset from x = %d, want -68", got)
	}
}

func TestIslandMagnetHysteresis(t *testing.T) {
	center, width := 768, 200
	// Outside 24px: not snapped. Within 24px: snapped to centre.
	if _, snapped := islandMagnetOffset(center+30-width/2, center, width, false); snapped {
		t.Fatal("30px away must not enter magnet")
	}
	offset, snapped := islandMagnetOffset(center+20-width/2, center, width, false)
	if !snapped || offset != 0 {
		t.Fatalf("20px away must snap to centre: offset=%d snapped=%v", offset, snapped)
	}
	// Hysteresis: once snapped, 30px still holds; 40px releases.
	if _, still := islandMagnetOffset(center+30-width/2, center, width, true); !still {
		t.Fatal("30px must keep magnet once snapped")
	}
	off, released := islandMagnetOffset(center+40-width/2, center, width, true)
	if released || off != 40 {
		t.Fatalf("40px must release magnet: offset=%d snapped=%v", off, released)
	}
	// Left side is signed: dragging left must store a negative offset or
	// the pill mirrors to the far right on release.
	off, snapped = islandMagnetOffset(center-40-width/2, center, width, true)
	if snapped || off != -40 {
		t.Fatalf("40px left must release to -40: offset=%d snapped=%v", off, snapped)
	}
	off, snapped = islandMagnetOffset(center-20-width/2, center, width, false)
	if !snapped || off != 0 {
		t.Fatalf("20px left must snap to centre: offset=%d snapped=%v", off, snapped)
	}
}

func TestIslandCollapsedTimeRect(t *testing.T) {
	// Paused single timer: time must start at width-pad-textW = 52, not
	// at the centre split (90), or DrawText clips its left half.
	r := islandCollapsedTimeRect(164, 12, 8, 32, 100)
	if r.Left != 52 || r.Right != 152 {
		t.Fatalf("paused rect = %+v, want Left=52 Right=152", r)
	}
	r = islandCollapsedTimeRect(160, 12, 8, 32, 55)
	if r.Left != 93 || r.Right != 148 {
		t.Fatalf("running rect = %+v, want Left=93 Right=148", r)
	}
}

func islandTestRect(l, t, r, b int) islandLogicRect {
	return islandLogicRect{Left: l, Top: t, Right: r, Bottom: b}
}

func TestHideForFullscreen(t *testing.T) {
	fs := islandTestRect(0, 0, 1920, 1080)
	same := islandTestRect(0, 0, 1920, 1080)
	other := islandTestRect(1920, 0, 3840, 1080)
	if !hideForFullscreen(true, fs, same, true) {
		t.Fatal("same monitor fullscreen must hide")
	}
	if hideForFullscreen(true, fs, other, false) {
		t.Fatal("different monitor must not hide")
	}
	if hideForFullscreen(false, fs, same, true) {
		t.Fatal("disabled must never hide")
	}
	if hideForFullscreen(true, islandLogicRect{}, same, true) {
		t.Fatal("no fullscreen candidate must not hide")
	}
}

func TestIsFullscreenCandidate(t *testing.T) {
	monitor := islandTestRect(0, 0, 1920, 1080)
	full := islandTestRect(0, 0, 1920, 1080)
	if !isFullscreenCandidate(full, full, monitor, true) {
		t.Fatal("full window+client must be a candidate")
	}
	clientWithTitle := islandTestRect(0, 30, 1920, 1080)
	if isFullscreenCandidate(full, clientWithTitle, monitor, true) {
		t.Fatal("maximized with title bar client must not count")
	}
	small := islandTestRect(0, 0, 1900, 1080)
	if isFullscreenCandidate(small, small, monitor, false) {
		t.Fatal("window not covering monitor must not count")
	}
}
