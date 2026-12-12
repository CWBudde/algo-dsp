// Package design provides digital IIR filter coefficient designers and an FIR
// frequency-sampling designer.
//
// The functions in this package produce biquad coefficients consumable by
// dsp/filter/biquad for runtime processing. It includes both RBJ-style
// designers (Lowpass, Highpass, Peak, etc.) and the Orfanidis peaking EQ
// with prescribed DC, Nyquist and band-edge gains via functional options on
// [Peak] or directly via [PeakRaw].
// [PeakOrfanidisOctaves] designs an octave-bandwidth section with a
// frequency-dependent Nyquist gain.
// [GraphicEQ] designs a complete equalizer with complementary transitions,
// keeping equal neighboring gains flat instead of adding overlapping boosts.
//
// The sub-package design/band provides high-order peaking (band) designers
// (Butterworth, Chebyshev I/II, elliptic) returning cascaded biquad sections;
// band.DesignPeak takes the full parameter model (width level, order, ripples).
//
// The package also has one FIR designer: [Firwin2] designs a linear-phase FIR
// filter from a piecewise-linear magnitude response by the windowed
// frequency-sampling method. It matches scipy.signal.firwin2 (the tests pin
// scipy's taps for selected cases and check the rest against an independent
// frequency-sampling reference) and, unlike the biquad designers below, returns
// an explicit error wrapping [ErrInvalidFirwin2] for parameters it cannot
// design for.
//
// # Undesignable filters are transparent, not silent
//
// The designers that return a single biquad.Coefficients value have no way to
// report an error. When a filter cannot be designed for the requested
// parameters — a non-positive or non-finite sample rate, or a frequency
// outside the open interval (0, Nyquist) — they return [biquad.Identity], the
// pass-through section B0 = 1, B1 = B2 = A1 = A2 = 0, so the offending stage
// passes audio through unchanged.
//
// They previously returned the zero Coefficients value. Because that has
// B0 = 0, its transfer function is H(z) = 0: it output silence, and a single
// out-of-range band muted an entire cascade. Callers that need to know whether
// a design succeeded should validate the parameters themselves, or use the
// designers in design/band and design/shelving, which return an explicit
// error.
//
// This contract is chosen for filters used in series, which is what these
// designers are for: a stage that cannot be designed should get out of the way.
// It is deliberately the opposite of the right answer for a parallel filter
// bank whose bands are summed — there, an undesignable band must contribute
// nothing, and a pass-through section would leak the full-band input into the
// sum. Code building summed banks (see dsp/effects.cpgBandpass) therefore
// keeps returning a zero section on purpose; do not "fix" it to match this
// package.
//
// The high-order lowpass/highpass cascade designers ([ButterworthLP],
// [Chebyshev1LP], [EllipticLP], [BesselLP], [LinkwitzRileyLP] and their
// highpass counterparts, wrapping design/pass) return
// ([]biquad.Coefficients, error) instead: for any undesignable parameter —
// order, frequency, sample rate, ripple or attenuation — they return nil
// sections and an error wrapping pass.ErrInvalidParams, never pass-through
// sections. Callers that want a transparent stage on failure substitute it
// themselves. The design/pass package documentation states what freq means
// for each family and the section order they share.
package design
