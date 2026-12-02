package main

import (
	"math"
	"testing"
	"time"
)

func TestAnimationFrameEnterStartsBelowAndLandsOnBase(t *testing.T) {
	alpha, y := animationFrame(0, 0, 1, 100, 16)
	if alpha != 0 || y != 116 {
		t.Fatalf("enter t=0: alpha=%d y=%d, want (0, 116)", alpha, y)
	}
	alpha, y = animationFrame(1, 0, 1, 100, 16)
	if alpha != 255 || y != 100 {
		t.Fatalf("enter t=1: alpha=%d y=%d, want (255, 100)", alpha, y)
	}
}

func TestAnimationFrameExitStartsAtBaseAndSlidesDown(t *testing.T) {
	alpha, y := animationFrame(0, 1, 0, 100, 16)
	if alpha != 255 || y != 100 {
		t.Fatalf("exit t=0: alpha=%d y=%d, want (255, 100) - no jump on first frame", alpha, y)
	}
	alpha, y = animationFrame(1, 1, 0, 100, 16)
	if alpha != 0 || y != 116 {
		t.Fatalf("exit t=1: alpha=%d y=%d, want (0, 116)", alpha, y)
	}
}

func TestAnimationFrameExitFadesVisiblyByMidpoint(t *testing.T) {
	alpha, _ := animationFrame(0.5, 1, 0, 100, 16)
	if alpha >= 128 {
		t.Fatalf("exit midpoint alpha=%d, want < 128 (easeOutCubic fades early)", alpha)
	}
}

func TestAnimationFrameInterruptedStartsFromCurrentVisibility(t *testing.T) {
	// A new expiry during a fade-out must resume from the current alpha, not
	// snap to fully invisible (old fixed-from behaviour flashed).
	alpha, y := animationFrame(0, 0.5, 0, 100, 16)
	if alpha != 127 || y != 108 {
		t.Fatalf("exit from=0.5 t=0: alpha=%d y=%d, want (127, 108)", alpha, y)
	}
	// Hiding during a half-done fade-in must resume from that alpha too.
	alpha, y = animationFrame(0, 0.4, 1, 100, 16)
	if alpha != 102 || y != 109 {
		t.Fatalf("enter from=0.4 t=0: alpha=%d y=%d, want (102, 109)", alpha, y)
	}
}

// islandExpandSpring / islandCollapseSpring are the two fixed tunings used by
// the island animation. Tests pin the observed behaviour (overshoot on open,
// none on close, ~1s settle) so a tuning change is deliberate.
func TestIslandExpandSpringOvershootsAndSettlesWithinOneSecond(t *testing.T) {
	s := newSpring(islandExpandSpring.stiffness, islandExpandSpring.damping, islandExpandSpring.mass)
	s.reset(0, 0, 1)
	dt := 10 * time.Millisecond
	peak := 0.0
	var settledAt time.Duration
	for elapsed := time.Duration(0); elapsed < time.Second; elapsed += dt {
		done := s.step(dt)
		if s.x > peak {
			peak = s.x
		}
		if done {
			settledAt = elapsed + dt
			break
		}
	}
	if peak <= 1.0 {
		t.Fatalf("expand peak = %v, want > 1 (spring must overshoot)", peak)
	}
	if settledAt == 0 {
		t.Fatalf("expand spring did not settle within 1s; x=%v v=%v", s.x, s.v)
	}
	if settledAt < 300*time.Millisecond {
		t.Fatalf("expand settle time = %v, want >= 300ms", settledAt)
	}
	if s.x != 1 || s.v != 0 {
		t.Fatalf("after settle x=%v v=%v, want exactly (1, 0)", s.x, s.v)
	}
}

func TestIslandCollapseSpringDoesNotOvershoot(t *testing.T) {
	s := newSpring(islandCollapseSpring.stiffness, islandCollapseSpring.damping, islandCollapseSpring.mass)
	s.reset(1, 0, 0)
	dt := 10 * time.Millisecond
	minValue := 1.0
	var settledAt time.Duration
	for elapsed := time.Duration(0); elapsed < time.Second; elapsed += dt {
		done := s.step(dt)
		if s.x < minValue {
			minValue = s.x
		}
		if done {
			settledAt = elapsed + dt
			break
		}
	}
	if minValue < -0.01 {
		t.Fatalf("collapse minimum = %v, want >= -0.01 (no overshoot)", minValue)
	}
	if settledAt == 0 || settledAt > 600*time.Millisecond {
		t.Fatalf("collapse settle time = %v, want <= 600ms", settledAt)
	}
	if s.x != 0 || s.v != 0 {
		t.Fatalf("after settle x=%v v=%v, want exactly (0, 0)", s.x, s.v)
	}
}

func TestSpringReverseStartsAtCurrentSizeAndKeepsPixelVelocity(t *testing.T) {
	cases := []struct {
		name                         string
		oldX, oldV, oldSpan, newSpan float64
		wantV                        float64
	}{
		{"mid expand", 0.5, 2.0, 140, -70, -4.0},
		{"late expand", 0.88, 0.5, 140, -17, -4.11764705882353},
	}
	for _, tc := range cases {
		x, v := springReverse(tc.oldX, tc.oldV, tc.oldSpan, tc.newSpan)
		if x != 0 {
			t.Fatalf("%s: new x=%v, want 0 (current size is the new segment start)", tc.name, x)
		}
		if math.Abs(v-tc.wantV) > 1e-9 {
			t.Fatalf("%s: new v=%v, want %v", tc.name, v, tc.wantV)
		}
		// Pixel-space velocity must be identical: v*span is px/s in both
		// coordinate systems, so the first frame cannot jump.
		before := tc.oldV * tc.oldSpan
		after := v * tc.newSpan
		if math.Abs(before-after) > 1e-9 {
			t.Fatalf("%s: pixel velocity %v -> %v, not continuous", tc.name, before, after)
		}
		// The first rendered frame from the new segment: x += v*dt, so
		// width = animFrom + x*newSpan. Difference from current width is
		// exactly the inherited pixel velocity over one frame.
		dt := 0.01
		firstDelta := (x + v*dt) * tc.newSpan
		wantDelta := tc.oldV * tc.oldSpan * dt
		if math.Abs(firstDelta-wantDelta) > 1e-9 {
			t.Fatalf("%s: first frame delta=%v, want %v", tc.name, firstDelta, wantDelta)
		}
	}
}

func TestSpringReverseZeroSpanHasZeroVelocity(t *testing.T) {
	x, v := springReverse(0.7, 3, 140, 0)
	if x != 0 || v != 0 {
		t.Fatalf("zero span: x=%v v=%v, want (0, 0)", x, v)
	}
}

func TestSpringSettleSnapsExactlyToTarget(t *testing.T) {
	s := newSpring(islandCollapseSpring.stiffness, islandCollapseSpring.damping, islandCollapseSpring.mass)
	s.reset(1, 0, 0)
	for i := 0; i < 200; i++ {
		if s.step(10 * time.Millisecond) {
			break
		}
	}
	if s.x != 0 || s.v != 0 {
		t.Fatalf("settled spring x=%v v=%v, want exact 0", s.x, s.v)
	}
}
