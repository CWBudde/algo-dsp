package pass

import (
	"fmt"
	"math"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// minChebyshev23dBStopbandDB is the smallest stopband attenuation for which a
// Chebyshev II filter has a −3.01 dB point: 10·log10(2) dB.
var minChebyshev23dBStopbandDB = 10 * math.Log10(2)

// Chebyshev2LP designs a lowpass Chebyshev Type II (inverse Chebyshev)
// cascade.
//
// freq is the stopband edge: the gain first reaches −stopbandDB dB at freq and
// stays at or below −stopbandDB dB from freq up to Nyquist, touching it at
// every stopband ripple maximum. The passband is monotone with 0 dB at DC.
// Use [Chebyshev2LP3dB] to place the −3.01 dB point at freq instead.
//
// stopbandDB is the minimum stopband attenuation in dB (for example 40 or 60)
// and must be finite and positive. Sections are ordered by ascending Q; for
// odd orders the last section is first-order. Errors wrap [ErrInvalidParams].
func Chebyshev2LP(freq float64, order int, stopbandDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return chebyshev2("Chebyshev2LP", freq, order, stopbandDB, sampleRate, false, false)
}

// Chebyshev2HP designs a highpass Chebyshev Type II cascade.
//
// freq is the stopband edge: the gain stays at or below −stopbandDB dB from DC
// up to freq and the passband above it is monotone with 0 dB at Nyquist. Use
// [Chebyshev2HP3dB] to place the −3.01 dB point at freq instead. Everything
// else is as for [Chebyshev2LP].
func Chebyshev2HP(freq float64, order int, stopbandDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return chebyshev2("Chebyshev2HP", freq, order, stopbandDB, sampleRate, true, false)
}

// Chebyshev2LP3dB designs the same lowpass as [Chebyshev2LP] but with the
// −3.01 dB point, rather than the stopband edge, at freq. The stopband edge
// then lies at freq / ω₃ in the pre-warped domain, where
// ω₃ = 1/cosh(acosh(1/ε_s)/N) and ε_s = 1/sqrt(10^(stopbandDB/10) − 1).
//
// stopbandDB must exceed 10·log10(2) ≈ 3.01 dB, otherwise the response never
// crosses −3.01 dB.
func Chebyshev2LP3dB(freq float64, order int, stopbandDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return chebyshev2("Chebyshev2LP3dB", freq, order, stopbandDB, sampleRate, false, true)
}

// Chebyshev2HP3dB designs the same highpass as [Chebyshev2HP] but with the
// −3.01 dB point at freq. See [Chebyshev2LP3dB].
func Chebyshev2HP3dB(freq float64, order int, stopbandDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return chebyshev2("Chebyshev2HP3dB", freq, order, stopbandDB, sampleRate, true, true)
}

func chebyshev2(name string, freq float64, order int, stopbandDB, sampleRate float64, highpass, at3dB bool) ([]biquad.Coefficients, error) {
	if err := validateDesign(freq, order, 1, MaxOrder, sampleRate); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	if err := validatePositiveDB("stopband attenuation", stopbandDB); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	proto := chebyshev2Prototype(order, stopbandDB)

	if at3dB {
		if !(stopbandDB > minChebyshev23dBStopbandDB) {
			return nil, fmt.Errorf("%s: %w: stopband attenuation %v dB must exceed %.4f dB for a -3 dB cutoff",
				name, ErrInvalidParams, stopbandDB, minChebyshev23dBStopbandDB)
		}

		proto = proto.scale(1 / chebyshev2Omega3dB(order, stopbandDB))
	}

	sections, err := proto.digital(prewarp(freq, sampleRate), highpass)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	return sections, nil
}

// chebyshev2Omega3dB returns the −3.01 dB frequency ω₃ of the normalised
// Chebyshev II prototype whose stopband edge is ω = 1.
func chebyshev2Omega3dB(order int, stopbandDB float64) float64 {
	invEps := math.Sqrt(dbToMinusOne(stopbandDB))
	return 1 / math.Cosh(math.Acosh(invEps)/float64(order))
}

// chebyshev2Prototype returns the normalised Chebyshev II lowpass prototype
// with its stopband edge at ω = 1:
//
//	ε_s = 1/sqrt(10^(As/10) − 1)
//	μ   = asinh(1/ε_s) / N
//	q_k = −sinh μ · sin φ_k + j · cosh μ · cos φ_k,  φ_k = (2k+1)π / (2N)
//	p_k = 1/q̄_k,  zeros ±j / cos φ_k
//
// with the real pole −1/sinh μ for odd N. The DC gain is 1 for every order.
func chebyshev2Prototype(order int, stopbandDB float64) prototype {
	invEps := math.Sqrt(dbToMinusOne(stopbandDB))
	mu := math.Asinh(invEps) / float64(order)
	sh, ch := math.Sinh(mu), math.Cosh(mu)

	poles := make([]complex128, 0, (order+1)/2)
	zeros := make([]float64, 0, order/2)

	for k := range order / 2 {
		phi := math.Pi * float64(2*k+1) / (2 * float64(order))
		q := complex(-sh*math.Sin(phi), ch*math.Cos(phi))
		mag2 := real(q)*real(q) + imag(q)*imag(q)
		poles = append(poles, q/complex(mag2, 0))
		zeros = append(zeros, 1/math.Cos(phi))
	}

	if order%2 != 0 {
		poles = append(poles, complex(-1/sh, 0))
	}

	return prototype{sections: pairZeros(poles, zeros), gain: 1}
}
