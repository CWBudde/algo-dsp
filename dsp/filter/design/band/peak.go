package band

import (
	"errors"
	"math"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// ErrInvalidParams is returned for out-of-range, non-finite or inconsistent
// design parameters.
var ErrInvalidParams = errors.New("band: invalid parameters")

// Family selects the analog prototype of a high-order peak.
type Family uint8

const (
	// FamilyButterworth is maximally flat on both sides of the transition.
	FamilyButterworth Family = iota
	// FamilyChebyshev1 is equiripple on the plateau (around GainDB) and
	// monotonic towards the reference gain.
	FamilyChebyshev1
	// FamilyChebyshev2 is monotonic on the plateau and equiripple on the floor
	// (around RefGainDB).
	FamilyChebyshev2
	// FamilyElliptic is equiripple on both the plateau and the floor.
	FamilyElliptic
)

// String returns the family name.
func (f Family) String() string {
	switch f {
	case FamilyButterworth:
		return "butterworth"
	case FamilyChebyshev1:
		return "chebyshev1"
	case FamilyChebyshev2:
		return "chebyshev2"
	case FamilyElliptic:
		return "elliptic"
	default:
		return "unknown"
	}
}

// WidthLevel selects the magnitude at which a [Width] is measured.
type WidthLevel uint8

const (
	// LevelMidpoint measures the width where |H| = sqrt(G·G0), i.e. halfway
	// between GainDB and RefGainDB in dB. It is the default. At this level the
	// width does not depend on Order or Family: Order only changes how steep
	// the skirts are, and a cut is the exact inverse of the matching boost.
	LevelMidpoint WidthLevel = iota
	// LevelBelowPeak measures the width LevelDB away from GainDB towards
	// RefGainDB (Orfanidis' GB). 0 < LevelDB < |GainDB − RefGainDB|.
	LevelBelowPeak
	// LevelAboveRef measures the width LevelDB away from RefGainDB towards
	// GainDB. 0 < LevelDB < |GainDB − RefGainDB|.
	LevelAboveRef
)

// PlateauAnchor selects which point of a rippled plateau carries GainDB. It
// only matters for even orders of FamilyChebyshev1 and FamilyElliptic: their
// prototype has a ripple extremum at FreqHz on the reference side, so the
// centre gain and the plateau extreme differ by the plateau ripple. Odd orders
// and the other families have their plateau extreme at FreqHz and behave the
// same under both anchors.
type PlateauAnchor uint8

const (
	// AnchorCenter makes |H(FreqHz)| = GainDB exactly. For even orders the
	// plateau then lies in [G, G + ripple] dB (boost; mirrored for a cut) and
	// overshoots GainDB by the plateau ripple. This is the default.
	AnchorCenter PlateauAnchor = iota
	// AnchorPeak makes GainDB the extreme of the plateau: the response never
	// exceeds GainDB (boost; never falls below it for a cut). For even orders
	// |H(FreqHz)| then sits one plateau ripple short of GainDB.
	AnchorPeak
)

// Width specifies the bandwidth of a peak. Exactly one of Q, Octaves and Hz
// must be set (positive); the other two must be zero.
//
// The band edges f1 < FreqHz < f2 are the frequencies where |H| equals the
// level selected by Level. The bilinear bandpass transform places them
// geometrically in tan(πf/fs): tan(πf1/fs)·tan(πf2/fs) = tan²(πf0/fs).
//
//   - Hz is f2 − f1 exactly. It must be below SampleRate/2.
//   - Octaves is log2(f2/f1) exactly.
//   - Q follows the RBJ cookbook: tan(π(f2−f1)/fs) = sin(2πf0/fs)/(2Q). With
//     the midpoint level, a first-order Butterworth peak is then identical to
//     the RBJ peaking biquad with the same Q, and every higher order and family
//     keeps the same midpoint width.
type Width struct {
	Q, Octaves, Hz float64
	Level          WidthLevel
	// LevelDB is the offset for LevelBelowPeak and LevelAboveRef. It is
	// ignored for LevelMidpoint.
	LevelDB float64
}

// PeakSpec describes a high-order peaking (band) equalizer after Orfanidis,
// "High-Order Digital Parametric Equalizer Design", JAES 53(11), 2005: an analog
// lowpass-shelf prototype of order N (G at Ω = 0, G0 at Ω = ∞) mapped through
// the bandpass bilinear transform, one pair of biquads per analog second-order
// section.
type PeakSpec struct {
	// SampleRate in Hz, finite and positive.
	SampleRate float64
	// FreqHz is the centre frequency, 0 < FreqHz < SampleRate/2.
	FreqHz float64
	// GainDB is the peak gain G. With the default Plateau anchor
	// |H(FreqHz)| = G exactly, for every family and order; see PlateauAnchor
	// for the alternative. |GainDB| <= MaxGainDB.
	GainDB float64
	// RefGainDB is the reference gain G0 away from the band (normally 0).
	// |RefGainDB| <= MaxGainDB.
	RefGainDB float64
	// Width is the bandwidth and the level at which it is measured.
	Width Width
	// Family selects the prototype.
	Family Family
	// Order is the prototype order N, 1 <= N <= MaxOrder, odd allowed. The
	// design always has exactly N biquad sections (digital order 2N).
	Order int
	// PlateauRippleDB is the plateau ripple of FamilyChebyshev1 and
	// FamilyElliptic in dB. Zero selects DefaultRippleDB. It is clamped to
	// MaxRippleFraction·|GainDB − RefGainDB|.
	//
	// For odd N the plateau lies in [G − ripple, G] dB (boost; mirrored for a
	// cut). For even N the prototype has a ripple extremum at FreqHz on the
	// reference side; Plateau decides whether the plateau then lies in
	// [G, G + ripple] dB (AnchorCenter) or in [G − ripple, G] dB (AnchorPeak).
	PlateauRippleDB float64
	// Plateau selects whether GainDB is the gain at FreqHz (AnchorCenter, the
	// default) or the extreme of the plateau (AnchorPeak). Width levels are
	// measured relative to GainDB under both anchors.
	Plateau PlateauAnchor
	// FloorRippleDB is the floor ripple of FamilyChebyshev2 and
	// FamilyElliptic in dB: away from the band |H| stays within
	// [G0, G0 + ripple] dB (boost; mirrored for a cut). Zero selects
	// DefaultRippleDB. It is clamped like PlateauRippleDB. For even N the
	// floor touches its ripple bound at DC and Nyquist, so there
	// |H| = G0 ± ripple instead of G0.
	//
	// For FamilyElliptic both ripples are further reduced by a common factor
	// where needed to keep the prototype's complementary modulus at or above
	// MinEllipticModulus (high orders with ripples that are a large fraction
	// of the gain).
	FloorRippleDB float64
}

const (
	// MaxOrder is the highest accepted prototype order.
	MaxOrder = 32
	// MaxGainDB bounds |GainDB| and |RefGainDB|.
	MaxGainDB = 48.0
	// DefaultRippleDB is used when a ripple field is zero.
	DefaultRippleDB = 0.1
	// MaxRippleFraction bounds each ripple to this fraction of
	// |GainDB − RefGainDB|. It keeps the midpoint level outside both ripple
	// bands, so no finite gain makes a design fail.
	MaxRippleFraction = 0.25
)

// DesignPeak designs the peak described by s. It always returns exactly
// s.Order biquad sections. When GainDB == RefGainDB the sections form the
// constant gain RefGainDB (identity sections when both are 0 dB).
//
// A cut is designed as the exact inverse of the boost with the mirrored gain,
// so boost·cut = 1 for every family and order.
func DesignPeak(s PeakSpec) ([]biquad.Coefficients, error) {
	p, err := resolvePeak(s)
	if err != nil {
		return nil, err
	}

	g0Section := math.Exp(s.RefGainDB * ln10over20 / float64(s.Order))

	if p.deltaDB == 0 {
		out := make([]biquad.Coefficients, s.Order)
		for i := range out {
			out[i] = biquad.Coefficients{B0: g0Section}
		}

		return out, nil
	}

	proto, err := buildPrototype(p)
	if err != nil {
		return nil, err
	}

	out := bandpassSections(proto, p.w0, p.tanHalfWidth/proto.xL, proto.centerDB, s.Order)

	cut := s.GainDB < s.RefGainDB
	for i := range out {
		if cut {
			out[i] = invertSection(out[i])
		}

		out[i].B0 *= g0Section
		out[i].B1 *= g0Section
		out[i].B2 *= g0Section
	}

	if !sectionsValid(out) {
		return nil, ErrInvalidParams
	}

	return out, nil
}

// resolvedPeak holds the validated, normalized design parameters: the
// prototype is always a boost of deltaDB over 0 dB.
type resolvedPeak struct {
	family       Family
	order        int
	w0           float64
	tanHalfWidth float64 // tan(Δw/2) of the requested width
	deltaDB      float64 // |GainDB − RefGainDB|
	levelDB      float64 // width level above the reference, (0, deltaDB)
	explicit     bool    // level given explicitly (may fall into a ripple band)
	plateauDB    float64 // effective plateau ripple
	anchorPeak   bool    // GainDB is the plateau extreme, not the centre gain
	floorDB      float64 // effective floor ripple
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func resolvePeak(s PeakSpec) (resolvedPeak, error) {
	var p resolvedPeak

	for _, v := range []float64{
		s.SampleRate, s.FreqHz, s.GainDB, s.RefGainDB,
		s.Width.Q, s.Width.Octaves, s.Width.Hz, s.Width.LevelDB,
		s.PlateauRippleDB, s.FloorRippleDB,
	} {
		if !isFinite(v) {
			return p, ErrInvalidParams
		}
	}

	if s.SampleRate <= 0 || s.FreqHz <= 0 || s.FreqHz >= s.SampleRate/2 {
		return p, ErrInvalidParams
	}

	if s.Order < 1 || s.Order > MaxOrder || s.Family > FamilyElliptic || s.Plateau > AnchorPeak {
		return p, ErrInvalidParams
	}

	if math.Abs(s.GainDB) > MaxGainDB || math.Abs(s.RefGainDB) > MaxGainDB {
		return p, ErrInvalidParams
	}

	if s.PlateauRippleDB < 0 || s.FloorRippleDB < 0 {
		return p, ErrInvalidParams
	}

	p.family = s.Family
	p.order = s.Order
	p.anchorPeak = s.Plateau == AnchorPeak
	p.w0 = 2 * math.Pi * s.FreqHz / s.SampleRate

	var err error

	p.tanHalfWidth, err = resolveWidth(s.Width, p.w0, s.SampleRate)
	if err != nil {
		return p, err
	}

	p.deltaDB = math.Abs(s.GainDB - s.RefGainDB)

	switch s.Width.Level {
	case LevelMidpoint:
		p.levelDB = p.deltaDB / 2
	case LevelBelowPeak, LevelAboveRef:
		// The upper bound is skipped for a flat design, so a gain sweep
		// through RefGainDB does not need a different spec at 0 dB.
		if s.Width.LevelDB <= 0 || (p.deltaDB != 0 && s.Width.LevelDB >= p.deltaDB) {
			return p, ErrInvalidParams
		}

		p.explicit = true

		p.levelDB = s.Width.LevelDB
		if s.Width.Level == LevelBelowPeak {
			p.levelDB = p.deltaDB - s.Width.LevelDB
		}
	default:
		return p, ErrInvalidParams
	}

	p.plateauDB = effectiveRipple(s.PlateauRippleDB, p.deltaDB)
	p.floorDB = effectiveRipple(s.FloorRippleDB, p.deltaDB)

	return p, nil
}

func effectiveRipple(rippleDB, deltaDB float64) float64 {
	if rippleDB == 0 {
		rippleDB = DefaultRippleDB
	}

	return math.Min(rippleDB, MaxRippleFraction*deltaDB)
}

// resolveWidth validates w and returns tan(Δw/2), where Δw = w2 − w1 is the
// width in radians per sample.
func resolveWidth(w Width, w0, sampleRate float64) (float64, error) {
	set := 0

	for _, v := range []float64{w.Q, w.Octaves, w.Hz} {
		if v < 0 {
			return 0, ErrInvalidParams
		}

		if v > 0 {
			set++
		}
	}

	if set != 1 {
		return 0, ErrInvalidParams
	}

	var t float64

	switch {
	case w.Hz > 0:
		dw := 2 * math.Pi * w.Hz / sampleRate
		if dw >= math.Pi {
			return 0, ErrInvalidParams
		}

		t = math.Tan(dw / 2)
	case w.Q > 0:
		t = math.Sin(w0) / (2 * w.Q)
	default:
		t = octaveTanHalfWidth(w0, w.Octaves)
	}

	if !isFinite(t) || t <= 0 {
		return 0, ErrInvalidParams
	}

	return t, nil
}

// octaveTanHalfWidth returns tan((w2−w1)/2) for the edges w1 < w0 < w2 with
// w2/w1 = 2^octaves and tan(w1/2)·tan(w2/2) = tan²(w0/2).
//
// h(w1) = tan(w1/2)·tan(r·w1/2) − tan²(w0/2) increases monotonically on
// (0, min(w0, π/r)) from −tan²(w0/2) to a positive value, so the root is
// unique and bisection converges unconditionally.
func octaveTanHalfWidth(w0, octaves float64) float64 {
	r := math.Exp2(octaves)
	t0sq := math.Tan(w0/2) * math.Tan(w0/2)

	lo, hi := 0.0, math.Min(w0, math.Pi/r)
	for range 200 {
		mid := 0.5 * (lo + hi)
		if mid == lo || mid == hi {
			break
		}

		if math.Tan(mid/2)*math.Tan(r*mid/2) < t0sq {
			lo = mid
		} else {
			hi = mid
		}
	}

	w1 := 0.5 * (lo + hi)
	// tan((w2−w1)/2) = (t2 − t1)/(1 + t1·t2) with t1·t2 = tan²(w0/2).
	t1 := math.Tan(w1 / 2)
	t2 := t0sq / t1

	return (t2 - t1) / (1 + t0sq)
}

// sectionsValid reports whether every coefficient is finite and every pole
// lies strictly inside the unit circle.
func sectionsValid(sections []biquad.Coefficients) bool {
	for _, c := range sections {
		if !isFinite(c.B0) || !isFinite(c.B1) || !isFinite(c.B2) || !isFinite(c.A1) || !isFinite(c.A2) {
			return false
		}

		// Jury criterion for z² + A1·z + A2.
		if !(math.Abs(c.A2) < 1 && math.Abs(c.A1) < 1+c.A2) {
			return false
		}
	}

	return true
}

// invertSection returns 1/H for a section whose zeros lie inside the unit
// circle.
func invertSection(c biquad.Coefficients) biquad.Coefficients {
	return biquad.Coefficients{
		B0: 1 / c.B0, B1: c.A1 / c.B0, B2: c.A2 / c.B0,
		A1: c.B1 / c.B0, A2: c.B2 / c.B0,
	}
}

// ln10over20 is ln(10)/20: a dB value times it is the natural log of the
// linear amplitude.
const ln10over20 = 0.11512925464970228

func db2Lin(db float64) float64 {
	return math.Exp(db * ln10over20)
}
