package shelving

import (
	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
	"github.com/cwbudde/algo-dsp/internal/orfanidis"
)

// Chebyshev2LowShelf designs an M-th order Chebyshev Type II low-shelving
// filter (Orfanidis type 2 prototype).
//
// freqHz is the cutoff frequency in Hz, where the response passes the
// midpoint gainDB/2. gainDB is the shelf gain in dB (positive for boost,
// negative for cut). flatRippleDB is the equiripple band on the flat side:
// above freqHz the response stays between 0 dB and ±flatRippleDB, the ripple
// always lying towards the gain (above 0 dB for a boost, below it for a cut).
// It is a one-sided ripple, not a stopband attenuation. flatRippleDB must be
// finite and > 0; values above RippleGainFraction·|gainDB| are reduced to that
// cap. order must be in [1, MaxOrder].
//
// Type II is monotonic across the shelf: the response is exactly gainDB at DC
// for every order. At Nyquist it is exactly 0 dB for odd orders and
// ±flatRippleDB for even orders.
//
// A cut is the exact reciprocal of the boost with the same |gainDB|.
// gainDB == 0 returns ⌈order/2⌉ identity sections.
func Chebyshev2LowShelf(sampleRate, freqHz, gainDB, flatRippleDB float64, order int) ([]biquad.Coefficients, error) {
	return chebyshev2Shelf(sampleRate, freqHz, gainDB, flatRippleDB, order, false)
}

// Chebyshev2HighShelf designs an M-th order Chebyshev Type II high-shelving filter.
//
// Parameters follow Chebyshev2LowShelf with DC and Nyquist exchanged: the
// shelf lies above freqHz and the flat-side ripple below it.
func Chebyshev2HighShelf(sampleRate, freqHz, gainDB, flatRippleDB float64, order int) ([]biquad.Coefficients, error) {
	return chebyshev2Shelf(sampleRate, freqHz, gainDB, flatRippleDB, order, true)
}

func chebyshev2Shelf(sampleRate, freqHz, gainDB, flatRippleDB float64, order int, high bool) ([]biquad.Coefficients, error) {
	if err := validateParams(sampleRate, freqHz, gainDB, order); err != nil {
		return nil, err
	}

	if !validRipple(flatRippleDB) {
		return nil, ErrInvalidParams
	}

	if isUnity(gainDB) {
		return unitySections(order), nil
	}

	spec := orfanidis.ShelfSpec{
		Family:       orfanidis.ShelfChebyshev2,
		Order:        order,
		GainDB:       gainDB,
		FlatRippleDB: effectiveRipple(flatRippleDB, gainDB),
	}

	return buildShelf(spec, sampleRate, freqHz, high)
}
