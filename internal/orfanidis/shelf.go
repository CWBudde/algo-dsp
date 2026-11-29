package orfanidis

import (
	"math"

	"github.com/cwbudde/algo-dsp/internal/ellipticmath"
)

// ShelfFamily selects the Orfanidis prototype used for a shelving filter.
type ShelfFamily uint8

// Shelving prototype families. Butterworth shelves are built in closed form by
// the shelving package itself and have no entry here.
const (
	ShelfChebyshev1 ShelfFamily = iota + 1
	ShelfChebyshev2
	ShelfElliptic
)

// ShelfSpec describes a low-shelving prototype with reference gain G0 = 1
// (0 dB). Gains are given in dB rather than as linear amplitudes so that the
// design parameters e² = (G² − L²)/(L² − 1) keep full precision for gains
// arbitrarily close to 0 dB, where the linear differences cancel.
//
// All Orfanidis prototypes share the magnitude form
//
//	|H(jΩ)|² = (G² + e²·F_M²(Ω/WB)) / (1 + e²·F_M²(Ω/WB))
//
// with F_M(w) = T_M(w) (Chebyshev I), 1/T_M(1/w) (Chebyshev II) or the
// elliptic rational function (elliptic), and F_M(1) = 1.
type ShelfSpec struct {
	Family ShelfFamily
	// Order is the filter order M (>= 1).
	Order int
	// GainDB is the shelf gain; it must be finite and non-zero.
	GainDB float64
	// ShelfRippleDB is the ripple on the shelf side, measured from GainDB
	// towards 0 dB (Chebyshev I and elliptic). It must lie in (0, |GainDB|/2).
	ShelfRippleDB float64
	// FlatRippleDB is the ripple on the flat side, measured from 0 dB towards
	// GainDB (Chebyshev II and elliptic). It must lie in (0, |GainDB|/2).
	FlatRippleDB float64
}

const ln10Over20 = math.Ln10 / 20

// shelfLevels holds the natural-log amplitudes of a shelf spec.
type shelfLevels struct {
	gain  float64 // ln G
	shelf float64 // ln Gb, ripple bound on the shelf side
	flat  float64 // ln Gs, ripple bound on the flat side
	e2    float64 // e² for the edge level used by the family
	es2   float64 // es² for the flat-side bound (elliptic only)
}

// epsSq returns (G² − L²)/(L² − 1) for natural-log amplitudes a = ln G and
// l = ln L, computed with expm1 so it stays accurate when G and L approach 1.
func epsSq(a, l float64) float64 {
	return math.Exp(2*l) * math.Expm1(2*(a-l)) / math.Expm1(2*l)
}

func (s ShelfSpec) levels() (shelfLevels, error) {
	if s.Order < 1 || !isFinite(s.GainDB) || s.GainDB == 0 {
		return shelfLevels{}, ErrInvalidParams
	}

	half := math.Abs(s.GainDB) / 2
	sign := math.Copysign(1, s.GainDB)
	lv := shelfLevels{gain: s.GainDB * ln10Over20}

	needShelf := s.Family == ShelfChebyshev1 || s.Family == ShelfElliptic
	needFlat := s.Family == ShelfChebyshev2 || s.Family == ShelfElliptic

	if !needShelf && !needFlat {
		return shelfLevels{}, ErrInvalidParams
	}

	if needShelf {
		if !isFinite(s.ShelfRippleDB) || s.ShelfRippleDB <= 0 || s.ShelfRippleDB >= half {
			return shelfLevels{}, ErrInvalidParams
		}

		lv.shelf = sign * (math.Abs(s.GainDB) - s.ShelfRippleDB) * ln10Over20
		lv.e2 = epsSq(lv.gain, lv.shelf)
	}

	if needFlat {
		if !isFinite(s.FlatRippleDB) || s.FlatRippleDB <= 0 || s.FlatRippleDB >= half {
			return shelfLevels{}, ErrInvalidParams
		}

		lv.flat = sign * s.FlatRippleDB * ln10Over20
		lv.es2 = epsSq(lv.gain, lv.flat)

		if s.Family == ShelfChebyshev2 {
			lv.e2 = lv.es2
		}
	}

	if !isFinite(lv.e2) || lv.e2 <= 0 || !isFinite(lv.es2) || lv.es2 < 0 {
		return shelfLevels{}, ErrInvalidParams
	}

	return lv, nil
}

// ShelfDiscrimination returns the elliptic discrimination k1 = e/es of an
// elliptic shelf spec: the ratio of the shelf-side to the flat-side design
// parameters. Together with the order it fixes the selectivity k through the
// degree equation; k approaches 1 (an arbitrarily narrow transition) as k1
// grows or the order rises.
func ShelfDiscrimination(s ShelfSpec) (float64, error) {
	if s.Family != ShelfElliptic {
		return 0, ErrInvalidParams
	}

	lv, err := s.levels()
	if err != nil {
		return 0, err
	}

	return math.Sqrt(lv.e2 / lv.es2), nil
}

// ShelfEdgeOmega returns the normalized frequency w = Ω/WB at which the
// prototype of s reaches |H| = targetDB, in closed form. The target must lie
// strictly inside the monotonic transition: between 0 dB and the shelf-side
// bound (Chebyshev I), between the flat-side bound and GainDB (Chebyshev II),
// or between the two bounds (elliptic). Inside a ripple band the level is
// reached at several frequencies and ErrInvalidParams is returned.
//
// Solving the common magnitude form for F_M gives
//
//	F² = (G² − T²) / (e²·(T² − 1)),
//
// which is inverted per family: w = cosh(acosh(F)/M) (Chebyshev I),
// 1/w = cosh(acosh(1/F)/M) (Chebyshev II) and w = cd(acd(F, k1)/M · K, k)
// (elliptic, k1 = e/es and k from the degree equation).
func ShelfEdgeOmega(s ShelfSpec, targetDB float64) (float64, error) {
	lv, err := s.levels()
	if err != nil {
		return 0, err
	}

	return lv.edgeOmega(s, targetDB)
}

func (lv shelfLevels) edgeOmega(s ShelfSpec, targetDB float64) (float64, error) {
	if !isFinite(targetDB) {
		return 0, ErrInvalidParams
	}

	t := targetDB * ln10Over20

	// Work with magnitudes on the boost side; a cut mirrors every level.
	sign := math.Copysign(1, lv.gain)
	at := sign * t

	var lo, hi float64

	switch s.Family {
	case ShelfChebyshev1:
		lo, hi = 0, sign*lv.shelf
	case ShelfChebyshev2:
		lo, hi = sign*lv.flat, sign*lv.gain
	case ShelfElliptic:
		lo, hi = sign*lv.flat, sign*lv.shelf
	default:
		return 0, ErrInvalidParams
	}

	if at <= lo || at >= hi {
		return 0, ErrInvalidParams
	}

	m := float64(s.Order)
	f := math.Sqrt(epsSq(lv.gain, t) / lv.e2)

	var w float64

	switch s.Family {
	case ShelfChebyshev1:
		w = math.Cosh(math.Acosh(f) / m)
	case ShelfChebyshev2:
		w = 1 / math.Cosh(math.Acosh(1/f)/m)
	case ShelfElliptic:
		k1 := math.Sqrt(lv.e2 / lv.es2)
		k := ellipticmath.EllipDeg(s.Order, k1, Tol)
		u := ellipticmath.ACDE(complex(f, 0), k1, Tol) / complex(m, 0)
		w = real(ellipticmath.CDE(u, k, Tol))
	}

	if !isFinite(w) || w <= 0 {
		return 0, ErrInvalidParams
	}

	return w, nil
}

// ShelfPrototype returns the analog low-shelving prototype of s scaled so
// that it passes the geometric midpoint |H| = sqrt(G) (GainDB/2 in dB) at
// Ω = wc. A cut designed this way is the exact reciprocal of the boost with
// the same |GainDB|, ripples and wc.
//
// The low-frequency (Ω → 0) gain is G for odd orders and for Chebyshev II,
// and the shelf-side bound Gb for even-order Chebyshev I and elliptic. The
// high-frequency gain is 1 for odd orders and for Chebyshev I, and the
// flat-side bound Gs for even-order Chebyshev II and elliptic.
func ShelfPrototype(s ShelfSpec, wc float64) ([]Section, error) {
	if !isFinite(wc) || wc <= 0 {
		return nil, ErrInvalidParams
	}

	lv, err := s.levels()
	if err != nil {
		return nil, err
	}

	w, err := lv.edgeOmega(s, s.GainDB/2)
	if err != nil {
		return nil, err
	}

	wb := wc / w
	if !isFinite(wb) || wb <= 0 {
		return nil, ErrInvalidParams
	}

	G := math.Exp(lv.gain)

	switch s.Family {
	case ShelfChebyshev1:
		return chebyshev1Sections(s.Order, 1, G, math.Exp(lv.shelf), math.Sqrt(lv.e2), wb)
	case ShelfChebyshev2:
		return chebyshev2Sections(s.Order, 1, G, math.Exp(lv.flat), math.Sqrt(lv.e2), wb)
	case ShelfElliptic:
		return ellipticSections(s.Order, 1, G, math.Exp(lv.shelf), math.Sqrt(lv.e2), math.Sqrt(lv.es2), wb)
	default:
		return nil, ErrInvalidParams
	}
}
