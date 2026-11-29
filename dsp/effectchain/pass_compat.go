package effectchain

import (
	"math"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// passCoeffs adapts the error-returning pass designers to chainFromCoeffs:
// an undesignable cascade becomes nil, which chainFromCoeffs turns into a
// pass-through section, as the designers' former nil result did.
func passCoeffs(sections []biquad.Coefficients, err error) []biquad.Coefficients {
	if err != nil {
		return nil
	}

	return sections
}

// legacyCheby1RippleDB converts the node's Chebyshev I shape value, which the
// designers used to read as 1/ε, into the passband ripple in dB they take
// now, 10·log10(1 + 1/r²), so the node keeps its former ripple depth.
func legacyCheby1RippleDB(r float64) float64 {
	return 10 * math.Log10(1+1/(r*r))
}

// legacyCheby2StopbandDB converts the node's Chebyshev II shape value, which
// the designers used to read as 1/ε_s, into the stopband attenuation in dB
// they take now, 10·log10(1 + r²), so the node keeps its former stopband.
func legacyCheby2StopbandDB(r float64) float64 {
	return 10 * math.Log10(1+r*r)
}
