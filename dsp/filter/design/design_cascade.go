package design

import (
	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
	"github.com/cwbudde/algo-dsp/dsp/filter/design/pass"
)

// High-order pass filter wrappers that delegate to the pass package, which
// documents the conventions they share: what freq means per family, the
// section order (ascending Q, first-order section last) and the errors, all
// wrapping [pass.ErrInvalidParams].
//
// Future work: Add Orfanidis-based variants that respect DC and Nyquist gain constraints.
// TODO: Implement OrfanidisLP/HP variants similar to the Peak filter's Orfanidis option.

// ButterworthLP designs a lowpass Butterworth cascade with its −3.01 dB point
// at freq. See [pass.ButterworthLP].
//
// Future: Add optional Orfanidis-based variant that respects Nyquist gain constraint.
func ButterworthLP(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.ButterworthLP(freq, order, sampleRate)
}

// ButterworthHP designs a highpass Butterworth cascade with its −3.01 dB
// point at freq. See [pass.ButterworthHP].
//
// Future: Add optional Orfanidis-based variant that respects DC gain constraint.
func ButterworthHP(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.ButterworthHP(freq, order, sampleRate)
}

// Chebyshev1LP designs a lowpass Chebyshev Type I cascade. freq is the
// passband ripple edge and rippleDB the passband ripple in dB. See
// [pass.Chebyshev1LP].
func Chebyshev1LP(freq float64, order int, rippleDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.Chebyshev1LP(freq, order, rippleDB, sampleRate)
}

// Chebyshev1HP designs a highpass Chebyshev Type I cascade. freq is the
// passband ripple edge and rippleDB the passband ripple in dB. See
// [pass.Chebyshev1HP].
func Chebyshev1HP(freq float64, order int, rippleDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.Chebyshev1HP(freq, order, rippleDB, sampleRate)
}

// BesselLP designs a lowpass Bessel (Thomson) cascade with its −3.01 dB point
// at freq. The analog prototype's maximally flat group delay is only
// approximated after the bilinear transform. See [pass.BesselLP].
func BesselLP(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.BesselLP(freq, order, sampleRate)
}

// BesselHP designs a highpass Bessel cascade with its −3.01 dB point at freq.
// It does not have a flat group delay. See [pass.BesselHP].
func BesselHP(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.BesselHP(freq, order, sampleRate)
}

// Chebyshev2LP designs a lowpass Chebyshev Type II (inverse Chebyshev)
// cascade. freq is the stopband edge and stopbandDB the minimum stopband
// attenuation in dB. See [pass.Chebyshev2LP].
func Chebyshev2LP(freq float64, order int, stopbandDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.Chebyshev2LP(freq, order, stopbandDB, sampleRate)
}

// Chebyshev2HP designs a highpass Chebyshev Type II cascade. freq is the
// stopband edge and stopbandDB the minimum stopband attenuation in dB. See
// [pass.Chebyshev2HP].
func Chebyshev2HP(freq float64, order int, stopbandDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.Chebyshev2HP(freq, order, stopbandDB, sampleRate)
}

// Chebyshev2LP3dB designs a lowpass Chebyshev Type II cascade with its
// −3.01 dB point at freq. See [pass.Chebyshev2LP3dB].
func Chebyshev2LP3dB(freq float64, order int, stopbandDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.Chebyshev2LP3dB(freq, order, stopbandDB, sampleRate)
}

// Chebyshev2HP3dB designs a highpass Chebyshev Type II cascade with its
// −3.01 dB point at freq. See [pass.Chebyshev2HP3dB].
func Chebyshev2HP3dB(freq float64, order int, stopbandDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.Chebyshev2HP3dB(freq, order, stopbandDB, sampleRate)
}

// EllipticLP designs a lowpass elliptic (Cauer) cascade. freq is the passband
// ripple edge; rippleDB is the passband ripple and stopbandDB the minimum
// stopband attenuation, both in dB. See [pass.EllipticLP].
func EllipticLP(freq float64, order int, rippleDB, stopbandDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.EllipticLP(freq, order, rippleDB, stopbandDB, sampleRate)
}

// EllipticHP designs a highpass elliptic (Cauer) cascade. freq is the
// passband ripple edge; rippleDB is the passband ripple and stopbandDB the
// minimum stopband attenuation, both in dB. See [pass.EllipticHP].
func EllipticHP(freq float64, order int, rippleDB, stopbandDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.EllipticHP(freq, order, rippleDB, stopbandDB, sampleRate)
}

// LinkwitzRileyLP designs a lowpass Linkwitz-Riley cascade of the given order.
//
// For even order 2N, the cascade uses two identical Butterworth filters of
// order N. For odd order 2N+1, it uses adjacent Butterworth orders N and N+1.
// In both cases the magnitude at the crossover frequency is -6.02 dB.
//
// The order must lie in [2, [pass.MaxOrder]]; errors wrap
// [pass.ErrInvalidParams].
//
// For orders divisible by 4 (LR4, LR8, …), summing the LP and HP outputs
// directly yields an allpass response. For orders ≡ 2 mod 4 (LR2, LR6, …),
// the HP output must be inverted; use [LinkwitzRileyHPInverted] or the
// crossover package which handles polarity automatically. Odd orders do not
// provide exact allpass summation with a polarity flip alone.
func LinkwitzRileyLP(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.LinkwitzRileyLP(freq, order, sampleRate)
}

// LinkwitzRileyHP designs a highpass Linkwitz-Riley cascade of the given order.
//
// For even order 2N, the cascade uses two identical Butterworth filters of
// order N. For odd order 2N+1, it uses adjacent Butterworth orders N and N+1.
// In both cases the magnitude at the crossover frequency is -6.02 dB.
//
// The order must lie in [2, [pass.MaxOrder]]; errors wrap
// [pass.ErrInvalidParams].
//
// For orders divisible by 4, this output is in-phase with [LinkwitzRileyLP]
// and their sum is allpass. For orders ≡ 2 mod 4, the highpass is 180° out
// of phase; use [LinkwitzRileyHPInverted] for allpass summation. Odd orders
// do not provide exact allpass summation with a polarity flip alone.
func LinkwitzRileyHP(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.LinkwitzRileyHP(freq, order, sampleRate)
}

// LinkwitzRileyHPInverted designs a highpass Linkwitz-Riley cascade with
// inverted polarity for allpass summation with [LinkwitzRileyLP].
//
// For orders ≡ 2 mod 4 (LR2, LR6, LR10, …), the standard HP is 180° out
// of phase with the LP at the crossover. This function returns the HP with
// inverted polarity so that LP + HP_inv = allpass.
//
// For orders divisible by 4, the inversion is unnecessary (the standard HP
// already sums to allpass with LP), but this function still applies it. For
// odd orders, this applies a polarity inversion but does not guarantee exact
// allpass summation with [LinkwitzRileyLP].
func LinkwitzRileyHPInverted(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	return pass.LinkwitzRileyHPInverted(freq, order, sampleRate)
}

// LinkwitzRileyNeedsHPInvert reports whether the given Linkwitz-Riley order
// requires HP polarity inversion for allpass summation. Returns true for
// even orders ≡ 2 mod 4 (LR2, LR6, LR10, …). For odd orders this returns
// false because simple polarity inversion is not sufficient for exact allpass
// summation.
func LinkwitzRileyNeedsHPInvert(order int) bool {
	return pass.LinkwitzRileyNeedsHPInvert(order)
}
