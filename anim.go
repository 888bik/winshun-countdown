package main

import (
	"math"
	"time"
)

const (
	animationEnterDuration = 220 * time.Millisecond
	animationExitDuration  = 250 * time.Millisecond
	animationFrameInterval = 10 // milliseconds; paired with a temporary 1ms timer-resolution request on Windows.
)

// animation is the platform-independent part of the window chrome animation.
// The Win32 backend only turns its scalar progress into alpha and Y offset.
type animation struct {
	kind     int
	start    time.Time
	duration time.Duration
	from     float64
	to       float64
}

const (
	animNone = iota
	animEnter
	animExit
)

func easeOutCubic(t float64) float64 {
	t = clamp01(t)
	inv := 1 - t
	return 1 - inv*inv*inv
}

func easeInCubic(t float64) float64 {
	t = clamp01(t)
	return t * t * t
}

func clamp01(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func (a *animation) begin(kind int, now time.Time, duration time.Duration, from, to float64) {
	a.kind = kind
	a.start = now
	a.duration = duration
	a.from = from
	a.to = to
}

// progress returns the eased scalar at now, and whether the animation is done.
func (a *animation) progress(now time.Time) (float64, bool) {
	if a.kind == animNone {
		return a.to, true
	}
	if a.duration <= 0 {
		return a.to, true
	}
	elapsed := now.Sub(a.start)
	if elapsed >= a.duration {
		return a.to, true
	}
	raw := float64(elapsed) / float64(a.duration)
	// Both directions ease out now: the exit fades visibly from the first
	// frame instead of lingering then snapping away. Only the popup uses
	// this animation type; the island has its own spring.
	return a.from + (a.to-a.from)*easeOutCubic(raw), false
}

// rawProgress exposes the un-eased timeline so the Win32 backend can derive
// alpha and Y through animationFrame, keeping the frame math in one place.
func (a *animation) rawProgress(now time.Time) (float64, bool) {
	if a.kind == animNone || a.duration <= 0 {
		return 1, true
	}
	elapsed := now.Sub(a.start)
	if elapsed >= a.duration {
		return 1, true
	}
	return clamp01(float64(elapsed) / float64(a.duration)), false
}

// animationFrame converts a raw timeline position into the popup's alpha and
// screen Y. Enter slides up from baseY+offset into baseY; exit slides back down
// from baseY to baseY+offset, mirrored around the same eased curve.
func animationFrame(kind int, t float64, baseY, offset int) (alpha, y int) {
	eased := easeOutCubic(clamp01(t))
	value := eased
	if kind == animExit {
		value = 1 - eased
	}
	alpha = int(255 * value)
	y = baseY + int(float64(offset)*(1-value))
	return
}

func (a *animation) stop() {
	a.kind = animNone
	a.duration = 0
}

// spring is a damped harmonic oscillator integrated with semi-implicit
// Euler. stiffness/damping/mass map to the usual response and
// dampingFraction as stiffness = (2*pi/response)^2, damping = 2*zeta*sqrt(stiffness*mass).
// Only stdlib is used; no animation library is needed for two tunings.
type spring struct {
	stiffness float64
	damping   float64
	mass      float64
	x         float64
	v         float64
	target    float64
}

// islandExpandSpring: k=170, c=13, m=1 -> zeta~0.50, ~15% overshoot, settles ~600ms.
// islandCollapseSpring: k=300, c=32, m=1 -> zeta~0.92, no visible overshoot, settles ~250ms.
var (
	islandExpandSpring   = springSpec{stiffness: 170, damping: 13, mass: 1}
	islandCollapseSpring = springSpec{stiffness: 300, damping: 32, mass: 1}
)

type springSpec struct {
	stiffness float64
	damping   float64
	mass      float64
}

func newSpring(stiffness, damping, mass float64) spring {
	if mass <= 0 {
		mass = 1
	}
	return spring{stiffness: stiffness, damping: damping, mass: mass}
}

// reset places the spring at x with velocity v, aiming at target.
func (s *spring) reset(x, v, target float64) {
	s.x, s.v, s.target = x, v, target
}

// retarget changes the goal while keeping the current position and velocity,
// so an in-flight reversal never jumps.
func (s *spring) retarget(target float64) {
	s.target = target
}

// step advances the oscillator by dt. It returns true once the spring is at
// rest; on that frame x and v are snapped exactly to the target.
func (s *spring) step(dt time.Duration) bool {
	seconds := dt.Seconds()
	if seconds <= 0 {
		return s.atRest()
	}
	// Clamp long frames (a blocked GUI thread) to keep explicit integration
	// stable; the pulse itself uses a separate timer.
	if seconds > 0.05 {
		seconds = 0.05
	}
	force := -s.stiffness*(s.x-s.target) - s.damping*s.v
	s.v += (force / s.mass) * seconds
	s.x += s.v * seconds
	if s.atRest() {
		s.x, s.v = s.target, 0
		return true
	}
	return false
}

func (s *spring) atRest() bool {
	return math.Abs(s.x-s.target) < 0.002 && math.Abs(s.v) < 0.02
}
