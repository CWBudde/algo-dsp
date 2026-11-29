package shelving

import (
	"math"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
	"github.com/cwbudde/algo-dsp/internal/orfanidis"
)

// EllipticLowShelf designs an M-th order elliptic (Cauer) low-shelving filter
// with the shelf-side ripple fixed at DefaultShelfRippleDB.
//
// It is EllipticLowShelfRipples(sampleRate, freqHz, gainDB,
// DefaultShelfRippleDB, flatRippleDB, order).
func EllipticLowShelf(sampleRate, freqHz, gainDB, flatRippleDB float64, order int) ([]biquad.Coefficients, error) {
	return ellipticShelf(sampleRate, freqHz, gainDB, DefaultShelfRippleDB, flatRippleDB, order, false)
}

// EllipticHighShelf designs an M-th order elliptic (Cauer) high-shelving
// filter with the shelf-side ripple fixed at DefaultShelfRippleDB.
//
// It is EllipticHighShelfRipples(sampleRate, freqHz, gainDB,
// DefaultShelfRippleDB, flatRippleDB, order).
func EllipticHighShelf(sampleRate, freqHz, gainDB, flatRippleDB float64, order int) ([]biquad.Coefficients, error) {
	return ellipticShelf(sampleRate, freqHz, gainDB, DefaultShelfRippleDB, flatRippleDB, order, true)
}

// EllipticLowShelfRipples designs an M-th order elliptic (Cauer)
// low-shelving filter (Orfanidis elliptic prototype) with both ripples
// specified.
//
// freqHz is the cutoff frequency in Hz, where the response passes the
// midpoint gainDB/2. gainDB is the shelf gain in dB (positive for boost,
// negative for cut). Both ripples lie towards the inside of the shelf:
//
//   - shelfRippleDB: below freqHz the response stays between gainDB and
//     gainDB ∓ shelfRippleDB (below the gain for a boost, above it for a cut);
//   - flatRippleDB: above freqHz it stays between 0 dB and ±flatRippleDB
//     (above 0 dB for a boost, below it for a cut). This is a one-sided
//     ripple, not a stopband attenuation.
//
// Both must be finite and > 0; values above RippleGainFraction·|gainDB| are
// reduced to that cap. Above order 8 both are further scaled by a common
// factor when needed to keep the transition band at least 1e-6 wide in
// relative frequency (see the package documentation). order must be in
// [1, MaxOrder].
//
// For odd orders the response is exactly gainDB at DC and 0 dB at Nyquist; for
// even orders it is gainDB ∓ shelfRippleDB at DC and ±flatRippleDB at Nyquist
// (each after the cap and scaling). The design is equiripple on both sides of the
// transition, giving the steepest transition of the four shelving families. A
// cut is the exact reciprocal of the boost with the same |gainDB|.
// gainDB == 0 returns ⌈order/2⌉ identity sections.
func EllipticLowShelfRipples(
	sampleRate, freqHz, gainDB, shelfRippleDB, flatRippleDB float64, order int,
) ([]biquad.Coefficients, error) {
	return ellipticShelf(sampleRate, freqHz, gainDB, shelfRippleDB, flatRippleDB, order, false)
}

// EllipticHighShelfRipples designs an M-th order elliptic (Cauer)
// high-shelving filter with both ripples specified.
//
// Parameters follow EllipticLowShelfRipples with DC and Nyquist exchanged: the
// shelf and its ripple lie above freqHz, the flat-side ripple below it.
func EllipticHighShelfRipples(
	sampleRate, freqHz, gainDB, shelfRippleDB, flatRippleDB float64, order int,
) ([]biquad.Coefficients, error) {
	return ellipticShelf(sampleRate, freqHz, gainDB, shelfRippleDB, flatRippleDB, order, true)
}

func ellipticShelf(
	sampleRate, freqHz, gainDB, shelfRippleDB, flatRippleDB float64, order int, high bool,
) ([]biquad.Coefficients, error) {
	if err := validateParams(sampleRate, freqHz, gainDB, order); err != nil {
		return nil, err
	}

	if !validRipple(shelfRippleDB) || !validRipple(flatRippleDB) {
		return nil, ErrInvalidParams
	}

	if isUnity(gainDB) {
		return unitySections(order), nil
	}

	spec := orfanidis.ShelfSpec{
		Family:        orfanidis.ShelfElliptic,
		Order:         order,
		GainDB:        gainDB,
		ShelfRippleDB: effectiveRipple(shelfRippleDB, gainDB),
		FlatRippleDB:  effectiveRipple(flatRippleDB, gainDB),
	}

	spec, err := limitDiscrimination(spec)
	if err != nil {
		return nil, err
	}

	return buildShelf(spec, sampleRate, freqHz, high)
}

// ellipticMinTransition is the smallest 1 − k (k the elliptic selectivity,
// i.e. the relative width of the analog transition band) the elliptic
// designers produce. Narrower transitions put poles so close to the unit
// circle that float64 biquad coefficients no longer represent the design.
const ellipticMinTransition = 1e-6

// maxDiscrimination returns the largest k1 for which an order-M elliptic
// design keeps 1 − k >= ellipticMinTransition. From the degree equation
// (nome q1 = q^M) and the small-k1, k-near-1 asymptotics
// 1 − k ≈ 8·exp(π²M / (2·ln(k1/4))). For M <= 8 it exceeds the k1 = 1/3 that
// the RippleGainFraction cap can produce, so only higher orders are affected.
func maxDiscrimination(order int) float64 {
	return 4 * math.Exp(math.Pi*math.Pi*float64(order)/(2*math.Log(ellipticMinTransition/8)))
}

// limitDiscrimination scales both ripples by a common factor until the
// discrimination k1 is at most maxDiscrimination(order). The ripples shrink,
// the response stays elliptic and keeps its midpoint at freqHz.
func limitDiscrimination(spec orfanidis.ShelfSpec) (orfanidis.ShelfSpec, error) {
	kMax := maxDiscrimination(spec.Order)

	k1, err := orfanidis.ShelfDiscrimination(spec)
	if err != nil {
		return spec, ErrInvalidParams
	}

	if k1 <= kMax {
		return spec, nil
	}

	scaled := func(c float64) orfanidis.ShelfSpec {
		s := spec
		s.ShelfRippleDB *= c
		s.FlatRippleDB *= c

		return s
	}

	// k1 grows monotonically with the common ripple scale c ∈ (0, 1].
	lo, hi := 0.0, 1.0
	for range 100 {
		mid := 0.5 * (lo + hi)

		k, err := orfanidis.ShelfDiscrimination(scaled(mid))
		if err == nil && k <= kMax {
			lo = mid
		} else {
			hi = mid
		}
	}

	if lo == 0 {
		return spec, ErrInvalidParams
	}

	return scaled(lo), nil
}
