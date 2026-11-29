// Package pass designs high-order IIR lowpass and highpass filters as
// cascades of biquad sections: Butterworth, Linkwitz-Riley, Chebyshev Type I
// and II, elliptic (Cauer) and Bessel.
//
// Every cascade designer is a bilinear transform of a classical analog
// prototype, with the edge frequency pre-warped by tan(π·freq/sampleRate) so
// that the digital response hits its specification exactly at freq.
//
// # What freq means
//
// The edge that freq specifies differs per family:
//
//	Family            freq is                       |H(freq)|
//	Butterworth       −3 dB point                   −3.01 dB
//	Linkwitz-Riley    crossover point               −6.02 dB
//	Chebyshev I       passband ripple edge          −rippleDB
//	Chebyshev II      stopband edge                 −stopbandDB
//	Chebyshev II 3dB  −3 dB point                   −3.01 dB
//	Elliptic          passband ripple edge          −rippleDB
//	Bessel            −3 dB point                   −3.01 dB
//
// "Chebyshev II 3dB" refers to [Chebyshev2LP3dB] and [Chebyshev2HP3dB]. The
// elliptic stopband edge is returned by [EllipticLPStopbandEdge] and
// [EllipticHPStopbandEdge].
//
// Ripple and attenuation arguments are in dB: rippleDB is the peak-to-peak
// passband ripple, stopbandDB the minimum stopband attenuation. Equiripple
// passbands span [−rippleDB, 0] dB; odd orders reach 0 dB at DC (lowpass) or
// Nyquist (highpass), even orders −rippleDB.
//
// # Section order
//
// All cascade designers return their sections in one order: ascending pole Q,
// with the first-order section of an odd-order design (B2 = A2 = 0) last.
// Families with finite zeros (Chebyshev II, elliptic) pair each zero pair
// with the pole pair nearest to it and give every section unity passband
// gain; the overall passband gain of an even-order equiripple design sits on
// the first section.
//
// # Errors
//
// The cascade designers return ([]biquad.Coefficients, error). They reject
// orders outside the family's range, non-finite or non-positive sample
// rates, frequencies outside (0, Nyquist) and non-finite or non-positive
// ripple and attenuation values with an error wrapping [ErrInvalidParams];
// they never substitute a default for an unusable argument. The single-biquad
// designers [LowpassRBJ] and [HighpassRBJ] return [biquad.Identity] instead,
// as documented on them.
package pass
