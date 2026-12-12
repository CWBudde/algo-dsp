package spatial

import (
	"fmt"
	"math"
)

// VirtualSurround widens stereo using a band-limited difference signal
// and diffuse early reflections. The effect adds no direct-path latency.
// It preserves the channel sum but can increase peaks. Use one instance
// per stream. Processing and parameter updates allocate no memory.
type VirtualSurround struct {
	bassCoeff, trebleCoeff float64
	bass, band             float64
	diffusers              [3]surroundDiffuser
	mix, target, step      float64
	ramp, remaining        int
	started                bool
}

type surroundDiffuser struct {
	delay []float64
	index int
	gain  float64
}

// Schroeder all-pass section H(z) = (z^-N - g)/(1 - g*z^-N).
func (d *surroundDiffuser) sample(x float64) float64 {
	y := d.delay[d.index] - d.gain*x
	d.delay[d.index] = x + d.gain*y

	d.index++
	if d.index == len(d.delay) {
		d.index = 0
	}

	return y
}

// NewVirtualSurround creates a dry stereo processor for sampleRate Hz.
func NewVirtualSurround(sampleRate float64) (*VirtualSurround, error) {
	if !(sampleRate > 0 && sampleRate <= 1e6) {
		return nil, fmt.Errorf("virtual surround: sample rate must be in (0, 1000000] Hz, got %g", sampleRate)
	}

	s := &VirtualSurround{
		bassCoeff:   -math.Expm1(-2 * math.Pi * 180 / sampleRate),
		trebleCoeff: -math.Expm1(-2 * math.Pi * 7000 / sampleRate),
		ramp:        max(1, int(math.Round(.005*sampleRate))),
	}
	// Stagger the echoes and alternate feedback polarity to avoid
	// reinforcing the same periodicity in successive sections.
	for i, seconds := range [...]float64{.0023, .0037, .0059} {
		s.diffusers[i] = surroundDiffuser{
			delay: make([]float64, max(1, int(math.Round(seconds*sampleRate)))),
			gain:  [3]float64{.55, -.5, .45}[i],
		}
	}

	return s, nil
}

// SetAmount sets the normalized effect depth, clamped to [0, 1].
// The initial setting applies immediately. Subsequent changes ramp over
// 5 ms, including transitions to dry. NaN selects dry.
func (s *VirtualSurround) SetAmount(amount float64) {
	if math.IsNaN(amount) {
		amount = 0
	}

	amount = min(1, max(0, amount))
	if amount == s.target {
		return
	}

	s.target = amount
	if !s.started {
		s.mix = amount
		return
	}

	s.remaining = s.ramp
	s.step = (amount - s.mix) / float64(s.ramp)
}

// Reset clears the audio history and snaps to the last requested amount.
func (s *VirtualSurround) Reset() {
	s.bass, s.band = 0, 0
	for i := range s.diffusers {
		clear(s.diffusers[i].delay)
		s.diffusers[i].index = 0
	}

	s.started = false
	s.remaining = 0
	s.mix = s.target
}

// ProcessSample processes one stereo frame. The filters track input even
// when dry so enabling the effect never replays frozen reflections.
func (s *VirtualSurround) ProcessSample(left, right float64) (float64, float64) {
	s.started = true
	if s.remaining > 0 {
		s.mix += s.step

		s.remaining--
		if s.remaining == 0 {
			s.mix = s.target
		}
	}

	side := .5 * (left - right)
	s.bass += s.bassCoeff * (side - s.bass)
	s.band += s.trebleCoeff * (side - s.bass - s.band)

	diffuse := s.band
	for i := range s.diffusers {
		diffuse = s.diffusers[i].sample(diffuse)
	}

	if s.mix == 0 {
		return left, right
	}

	// Keep the direct widening stronger than the phase-scattered copy.
	extra := s.mix * (.4*s.band + .3*diffuse)

	return left + extra, right - extra
}
