// Package shelving provides higher-order parametric shelving filter designers.
//
// Four families are available, in increasing order of transition steepness and
// of ripple accepted in exchange:
//
//   - Butterworth: monotonic from DC to Nyquist (Holters & Zölzer).
//   - Chebyshev Type I: equiripple across the shelf, monotonic on the flat
//     side (Orfanidis type 1).
//   - Chebyshev Type II: monotonic across the shelf, equiripple on the flat
//     side (Orfanidis type 2).
//   - Elliptic (Cauer): equiripple on both sides, giving the steepest
//     transition for a given order (Orfanidis elliptic).
//
// The Chebyshev and elliptic families are built on the Orfanidis prototypes in
// internal/orfanidis, shared with the band designers. Every designer returns
// ⌈order/2⌉ cascaded biquad sections (one of them first order when order is
// odd) for use with dsp/filter/biquad.Chain; gainDB == 0 returns that many
// identity sections.
//
// # Cutoff convention
//
// All four families define freqHz identically, as the frequency where the
// response passes the geometric midpoint between 0 dB and the shelf gain:
//
//	|H(freqHz)| = sqrt(G),  i.e. gainDB/2 in dB,  G = 10^(gainDB/20).
//
// This is the alternative cutoff of Holters & Zölzer, eq. (11), applied to
// every family. Switching family keeps the transition centred on freqHz, and
// a cut is the exact reciprocal of the boost with the same |gainDB|, ripples
// and freqHz: cascading the two gives 0 dB at every frequency.
//
// # Ripple parameters
//
// Every ripple is a one-sided band measured towards the inside of the shelf,
// not an attenuation:
//
//   - Chebyshev I rippleDB and elliptic shelfRippleDB: on the shelf side the
//     response stays between gainDB and gainDB ∓ ripple (below the gain for a
//     boost, above it for a cut).
//   - Chebyshev II and elliptic flatRippleDB: on the flat side the response
//     stays between 0 dB and ±ripple (above 0 dB for a boost, below it for a
//     cut).
//
// EllipticLowShelf and EllipticHighShelf use DefaultShelfRippleDB (0.05 dB)
// for the shelf side; EllipticLowShelfRipples and EllipticHighShelfRipples
// take both ripples. Butterworth and Chebyshev I never cross 0 dB on the flat
// side, and Butterworth and Chebyshev II reach gainDB exactly on the shelf
// side.
//
// Each ripple must be finite and positive. A ripple above
// RippleGainFraction·|gainDB| (a quarter of the gain, half of the |gainDB|/2
// that keeps the cutoff level outside the ripple bands) is reduced to that cap,
// so no finite gain is rejected and the response approaches 0 dB smoothly as
// the gain does. For small gains the capped ripple is a fixed fraction of the
// gain, so the shape does not tend to Butterworth; only its deviation from
// 0 dB vanishes.
//
// Above order 8 the elliptic designers additionally scale both ripples by a
// common factor so that the analog transition band is never narrower than
// 1e-6 in relative frequency; narrower designs put poles too close to the unit
// circle for float64 biquad coefficients to represent them.
//
// # Endpoint gains
//
// For a low shelf (a high shelf exchanges DC and Nyquist):
//
//	family        order  DC                   Nyquist
//	Butterworth   any    gainDB               0 dB
//	Chebyshev I   odd    gainDB               0 dB
//	Chebyshev I   even   gainDB ∓ rippleDB    0 dB
//	Chebyshev II  odd    gainDB               0 dB
//	Chebyshev II  even   gainDB               ±flatRippleDB
//	elliptic      odd    gainDB               0 dB
//	elliptic      even   gainDB ∓ shelfRipple ±flatRippleDB
//
// with the ripples after the cap (and, for elliptic above order 8, after the
// common scaling), the sign of each ripple term chosen towards the inside of
// the shelf.
//
// # Parameters
//
// sampleRate must be finite and positive, freqHz finite in (0, sampleRate/2),
// gainDB finite with |gainDB| <= MaxGainDB, and order in [1, MaxOrder]. Any
// violation, including NaN or ±Inf in any float argument, returns
// ErrInvalidParams, as does a design whose coefficients would not be finite.
//
// References:
//   - M. Holters and U. Zölzer, "Parametric Recursive Higher-Order Shelving
//     Filters," 120th AES Convention, Paris, 2006.
//   - S. J. Orfanidis, "High-Order Digital Parametric Equalizer Design,"
//     J. Audio Eng. Soc., vol. 53, no. 11, Nov. 2005.
package shelving
