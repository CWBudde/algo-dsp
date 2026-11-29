package pass

import (
	"fmt"
	"math"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// ButterworthLP designs a lowpass Butterworth cascade with its -3.01 dB point
// at freq.
//
// Sections are ordered by ascending Q; for odd orders the last section is
// first-order (B2 = A2 = 0). It returns an error wrapping [ErrInvalidParams]
// for an order outside [1, [MaxOrder]], a non-finite or non-positive sample
// rate, or a frequency outside (0, Nyquist).
func ButterworthLP(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	if err := validateDesign(freq, order, 1, MaxOrder, sampleRate); err != nil {
		return nil, fmt.Errorf("ButterworthLP: %w", err)
	}

	sections := make([]biquad.Coefficients, 0, (order+1)/2)

	n2 := order / 2
	for i := n2 - 1; i >= 0; i-- {
		q := butterworthQ(order, i)
		sections = append(sections, LowpassRBJ(freq, q, sampleRate))
	}

	if order%2 != 0 {
		sections = append(sections, butterworthFirstOrderLP(freq, sampleRate))
	}

	if err := checkDesign(sections); err != nil {
		return nil, fmt.Errorf("ButterworthLP: %w", err)
	}

	return sections, nil
}

// ButterworthHP designs a highpass Butterworth cascade with its -3.01 dB
// point at freq.
//
// Sections are ordered by ascending Q; for odd orders the last section is
// first-order (B2 = A2 = 0). Errors are as for [ButterworthLP].
func ButterworthHP(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	if err := validateDesign(freq, order, 1, MaxOrder, sampleRate); err != nil {
		return nil, fmt.Errorf("ButterworthHP: %w", err)
	}

	sections := make([]biquad.Coefficients, 0, (order+1)/2)

	n2 := order / 2
	for i := n2 - 1; i >= 0; i-- {
		q := butterworthQ(order, i)
		sections = append(sections, HighpassRBJ(freq, q, sampleRate))
	}

	if order%2 != 0 {
		sections = append(sections, butterworthFirstOrderHP(freq, sampleRate))
	}

	if err := checkDesign(sections); err != nil {
		return nil, fmt.Errorf("ButterworthHP: %w", err)
	}

	return sections, nil
}

// LowpassRBJ designs a lowpass biquad using the RBJ cookbook formula.
//
// For undesignable parameters (freq outside (0, Nyquist), invalid sample
// rate) it returns [biquad.Identity], a pass-through section.
func LowpassRBJ(freq, q, sampleRate float64) biquad.Coefficients {
	if !validPassband(freq, sampleRate) {
		return biquad.Identity()
	}

	q = normalizedQ(q)

	w0 := 2 * math.Pi * freq / sampleRate
	cw := math.Cos(w0)
	sw := math.Sin(w0)
	alpha := sw / (2 * q)

	b0 := (1 - cw) / 2
	b1 := 1 - cw
	b2 := (1 - cw) / 2
	a0 := 1 + alpha
	a1 := -2 * cw
	a2 := 1 - alpha

	if a0 == 0 {
		return biquad.Identity()
	}

	return biquad.Coefficients{
		B0: b0 / a0,
		B1: b1 / a0,
		B2: b2 / a0,
		A1: a1 / a0,
		A2: a2 / a0,
	}
}

// HighpassRBJ designs a highpass biquad using the RBJ cookbook formula.
//
// For undesignable parameters (freq outside (0, Nyquist), invalid sample
// rate) it returns [biquad.Identity], a pass-through section.
func HighpassRBJ(freq, q, sampleRate float64) biquad.Coefficients {
	if !validPassband(freq, sampleRate) {
		return biquad.Identity()
	}

	q = normalizedQ(q)

	w0 := 2 * math.Pi * freq / sampleRate
	cw := math.Cos(w0)
	sw := math.Sin(w0)
	alpha := sw / (2 * q)

	b0 := (1 + cw) / 2
	b1 := -(1 + cw)
	b2 := (1 + cw) / 2
	a0 := 1 + alpha
	a1 := -2 * cw
	a2 := 1 - alpha

	if a0 == 0 {
		return biquad.Identity()
	}

	return biquad.Coefficients{
		B0: b0 / a0,
		B1: b1 / a0,
		B2: b2 / a0,
		A1: a1 / a0,
		A2: a2 / a0,
	}
}
