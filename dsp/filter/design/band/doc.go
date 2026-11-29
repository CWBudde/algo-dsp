// Package band designs high-order peaking (band) equalizers.
//
// All four families (Butterworth, Chebyshev I, Chebyshev II, elliptic)
// follow S. J. Orfanidis, "High-Order Digital Parametric Equalizer Design",
// J. Audio Eng. Soc. 53(11), 2005: an analog lowpass-shelf prototype of order N
// (gain G at Ω = 0, G0 at Ω = ∞) is mapped through the bandpass bilinear
// transform s = (1 − 2·cos(w0)·z⁻¹ + z⁻²)/(1 − z⁻²). Every prototype root is
// known in closed form, and each analog root yields its two digital roots from
// a quadratic, so no polynomial is ever factored numerically. A design of
// prototype order N always has exactly N biquad sections.
//
// [DesignPeak] takes the full parameter model in a [PeakSpec]: centre
// frequency, peak and reference gain, one [Width] (Q, octaves or Hz) and the
// level it is measured at, family, order and the plateau/floor ripples. With
// the default midpoint level, |H| = sqrt(G·G0) at the band edges, the width is
// the same for every family and order; order only steepens the skirts, a cut
// is the exact inverse of the boost, and a first-order Butterworth peak with
// Width.Q is the RBJ peaking biquad.
//
// [ButterworthBand], [Chebyshev1Band], [Chebyshev2Band], [EllipticBand] and
// [ButterworthPeak] are the earlier designers, kept as wrappers over
// DesignPeak with their historical width conventions.
//
// The sections are returned as []biquad.Coefficients for use with
// dsp/filter/biquad.Chain at runtime.
package band
