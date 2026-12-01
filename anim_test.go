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

func TestSpringRetargetPreservesPositionAndVelocity(t *testing.T) {
	s := newSpring(islandExpandSpring.stiffness, islandExpandSpring.damping, islandExpandSpring.mass)
	s.reset(0, 0, 1)
	for i := 0; i < 12; i++ {
		s.step(10 * time.Millisecond)
	}
	wantX, wantV := s.x, s.v
	s.retarget(0)
	if s.x != wantX || s.v != wantV {
		t.Fatalf("retarget changed state: x=%v v=%v, want (%v, %v)", s.x, s.v, wantX, wantV)
	}
	// The very next frame must move continuously from the inherited velocity,
	// not snap to the old target or restart from zero.
	s.step(10 * time.Millisecond)
	if math.IsNaN(s.x) || math.Abs(s.x-wantX) > math.Abs(wantV)*0.011+0.01 {
		t.Fatalf("reverse frame jumped: x=%v from %v, v=%v", s.x, wantX, wantV)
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
