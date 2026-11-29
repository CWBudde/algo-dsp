package shelving

import (
	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
	"github.com/cwbudde/algo-dsp/internal/orfanidis"
)

// Chebyshev1LowShelf designs an M-th order Chebyshev Type I low-shelving
// filter (Orfanidis type 1 prototype).
//
// freqHz is the cutoff frequency in Hz, where the response passes the
// midpoint gainDB/2. gainDB is the shelf gain in dB (positive for boost,
// negative for cut). rippleDB is the equiripple band on the shelf side: below
// freqHz the response stays between gainDB and gainDB ∓ rippleDB, the ripple
// always lying towards 0 dB (below the gain for a boost, above it for a cut).
// Above freqHz the response approaches 0 dB monotonically and never crosses
// it. rippleDB must be finite and > 0; values above
// RippleGainFraction·|gainDB| are reduced to that cap. order must be in
// [1, MaxOrder].
//
// At DC the response is exactly gainDB for odd orders and gainDB ∓ ripple for
// even orders; at Nyquist it is exactly 0 dB.
//
// Compared to Butterworth, Chebyshev I provides a steeper transition for
// the same order at the cost of ripple across the shelf. A cut is the exact
// reciprocal of the boost with the same |gainDB|. gainDB == 0 returns
// ⌈order/2⌉ identity sections.
func Chebyshev1LowShelf(sampleRate, freqHz, gainDB, rippleDB float64, order int) ([]biquad.Coefficients, error) {
	return chebyshev1Shelf(sampleRate, freqHz, gainDB, rippleDB, order, false)
}

// Chebyshev1HighShelf designs an M-th order Chebyshev Type I high-shelving filter.
//
// Parameters follow Chebyshev1LowShelf with DC and Nyquist exchanged: the
// equiripple shelf lies above freqHz and the response is exactly 0 dB at DC.
func Chebyshev1HighShelf(sampleRate, freqHz, gainDB, rippleDB float64, order int) ([]biquad.Coefficients, error) {
	return chebyshev1Shelf(sampleRate, freqHz, gainDB, rippleDB, order, true)
}

func chebyshev1Shelf(sampleRate, freqHz, gainDB, rippleDB float64, order int, high bool) ([]biquad.Coefficients, error) {
	if err := validateParams(sampleRate, freqHz, gainDB, order); err != nil {
		return nil, err
	}

	if !validRipple(rippleDB) {
		return nil, ErrInvalidParams
	}

	if isUnity(gainDB) {
		return unitySections(order), nil
	}

	spec := orfanidis.ShelfSpec{
		Family:        orfanidis.ShelfChebyshev1,
		Order:         order,
		GainDB:        gainDB,
		ShelfRippleDB: effectiveRipple(rippleDB, gainDB),
	}

	return buildShelf(spec, sampleRate, freqHz, high)
}
