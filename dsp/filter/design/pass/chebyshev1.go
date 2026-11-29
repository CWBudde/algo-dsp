package pass

import (
	"fmt"
	"math"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// Chebyshev1LP designs a lowpass Chebyshev Type I cascade.
//
// freq is the passband ripple edge: the passband gain stays within
// [−rippleDB, 0] dB from DC up to freq, |H(freq)| = −rippleDB dB for every
// order, and the response falls monotonically above freq. Odd orders reach
// 0 dB at DC, even orders −rippleDB dB.
//
// rippleDB is the peak-to-peak passband ripple in dB and must be finite and
// positive. Sections are ordered by ascending Q; for odd orders the last
// section is first-order. Errors wrap [ErrInvalidParams].
func Chebyshev1LP(freq float64, order int, rippleDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return chebyshev1(freq, order, rippleDB, sampleRate, false)
}

// Chebyshev1HP designs a highpass Chebyshev Type I cascade.
//
// freq is the passband ripple edge: the gain stays within [−rippleDB, 0] dB
// from freq up to Nyquist and |H(freq)| = −rippleDB dB. Odd orders reach 0 dB
// at Nyquist, even orders −rippleDB dB. Everything else is as for
// [Chebyshev1LP].
func Chebyshev1HP(freq float64, order int, rippleDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return chebyshev1(freq, order, rippleDB, sampleRate, true)
}

func chebyshev1(freq float64, order int, rippleDB, sampleRate float64, highpass bool) ([]biquad.Coefficients, error) {
	name := "Chebyshev1LP"
	if highpass {
		name = "Chebyshev1HP"
	}

	if err := validateDesign(freq, order, 1, MaxOrder, sampleRate); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	if err := validatePositiveDB("ripple", rippleDB); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	sections, err := chebyshev1Prototype(order, rippleDB).digital(prewarp(freq, sampleRate), highpass)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	return sections, nil
}

// chebyshev1Prototype returns the normalised Chebyshev I lowpass prototype
// with its ripple edge at ω = 1:
//
//	ε   = sqrt(10^(R/10) − 1)
//	μ   = asinh(1/ε) / N
//	p_k = −sinh μ · sin φ_k + j · cosh μ · cos φ_k,  φ_k = (2k+1)π / (2N)
//
// with the real pole −sinh μ for odd N and DC gain 1/sqrt(1+ε²) for even N.
func chebyshev1Prototype(order int, rippleDB float64) prototype {
	eps := math.Sqrt(dbToMinusOne(rippleDB))
	mu := math.Asinh(1/eps) / float64(order)
	sh, ch := math.Sinh(mu), math.Cosh(mu)

	p := prototype{gain: 1}

	for k := range order / 2 {
		phi := math.Pi * float64(2*k+1) / (2 * float64(order))
		p.sections = append(p.sections, protoSection{pole: complex(-sh*math.Sin(phi), ch*math.Cos(phi))})
	}

	if order%2 != 0 {
		p.sections = append(p.sections, protoSection{pole: complex(-sh, 0)})
	} else {
		p.gain = math.Pow(10, -rippleDB/20)
	}

	return p
}
