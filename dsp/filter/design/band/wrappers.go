package band

import (
	"math"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// The functions in this file are the original band designers, kept as thin
// wrappers over DesignPeak. Each keeps its historical bandwidth level where
// that level is well defined. In all of them bandwidthHz is f2 − f1 between
// the two edges at that level (any value below sampleRate/2 is accepted), the
// reference gain is 0 dB, |H(f0)| = gainDB exactly, and gainDB must be finite
// within ±MaxGainDB.

// legacyRipple returns the historical ripple and width offset, limited to
// MaxRippleFraction of |gainDB| so that small gains remain designable.
func legacyRipple(nominalDB, gainDB float64) float64 {
	return math.Min(nominalDB, MaxRippleFraction*math.Abs(gainDB))
}

// legacySpec builds the spec shared by the wrappers; offsetDB == 0 selects
// the midpoint level.
func legacySpec(sampleRate, f0Hz, bandwidthHz, gainDB float64, family Family, order int,
	level WidthLevel, offsetDB float64,
) PeakSpec {
	width := Width{Hz: bandwidthHz, Level: level, LevelDB: offsetDB}
	if offsetDB == 0 || math.IsNaN(offsetDB) {
		width.Level, width.LevelDB = LevelMidpoint, 0
	}

	return PeakSpec{
		SampleRate: sampleRate, FreqHz: f0Hz, GainDB: gainDB,
		Width: width, Family: family, Order: order,
	}
}

// butterworthOffset is the historical Butterworth width level, 3 dB below the
// peak, applied where it lies on the peak side of the midpoint (|gainDB| >= 6).
// Below 6 dB it would approach or cross the reference level, so the midpoint is
// used instead; both agree at exactly 6 dB, so the width varies continuously.
func butterworthOffset(gainDB float64) float64 {
	return math.Min(3, math.Abs(gainDB)/2)
}

// ButterworthBand designs a Butterworth peak of prototype order N = order
// (1 <= order <= MaxOrder, odd allowed), returning exactly N biquads.
//
// bandwidthHz is measured 3 dB below the peak (towards 0 dB) for |gainDB| >= 6
// and at the midpoint gainDB/2 below that.
func ButterworthBand(sampleRate, f0Hz, bandwidthHz, gainDB float64, order int) ([]biquad.Coefficients, error) {
	return DesignPeak(legacySpec(sampleRate, f0Hz, bandwidthHz, gainDB, FamilyButterworth, order,
		LevelBelowPeak, butterworthOffset(gainDB)))
}

// ButterworthPeak designs a Butterworth peak with total digital order
// order (an even number from 2 to 32), i.e. prototype order order/2 and
// order/2 biquads. Bandwidth follows ButterworthBand's convention.
func ButterworthPeak(sampleRate, f0Hz, bandwidthHz, gainDB float64, order int) ([]biquad.Coefficients, error) {
	if order < 2 || order > 32 || order%2 != 0 {
		return nil, ErrInvalidParams
	}

	return ButterworthBand(sampleRate, f0Hz, bandwidthHz, gainDB, order/2)
}

// Chebyshev1Band designs a Chebyshev type I peak of prototype order
// N = order (1 <= order <= MaxOrder), returning exactly N biquads.
//
// The plateau ripple is r = min(0.1 dB, |gainDB|/4) and bandwidthHz is
// measured r below the peak (towards 0 dB). For odd N that is the ripple
// edge; for even N the plateau lies between gainDB and gainDB ± r (see
// PeakSpec.PlateauRippleDB).
func Chebyshev1Band(sampleRate, f0Hz, bandwidthHz, gainDB float64, order int) ([]biquad.Coefficients, error) {
	r := legacyRipple(0.1, gainDB)
	spec := legacySpec(sampleRate, f0Hz, bandwidthHz, gainDB, FamilyChebyshev1, order, LevelBelowPeak, r)
	spec.PlateauRippleDB = r

	return DesignPeak(spec)
}

// Chebyshev2Band designs a Chebyshev type II peak of prototype order
// N = order (1 <= order <= MaxOrder), returning exactly N biquads.
//
// The floor ripple is r = min(0.1 dB, |gainDB|/4) and bandwidthHz is
// measured r above 0 dB (towards the peak), the floor's ripple edge.
func Chebyshev2Band(sampleRate, f0Hz, bandwidthHz, gainDB float64, order int) ([]biquad.Coefficients, error) {
	r := legacyRipple(0.1, gainDB)
	spec := legacySpec(sampleRate, f0Hz, bandwidthHz, gainDB, FamilyChebyshev2, order, LevelAboveRef, r)
	spec.FloorRippleDB = r

	return DesignPeak(spec)
}

// EllipticBand designs an elliptic peak of prototype order N = order
// (1 <= order <= MaxOrder), returning exactly N biquads.
//
// Plateau and floor ripple are both r = min(0.05 dB, |gainDB|/4) and
// bandwidthHz is measured r below the peak (towards 0 dB).
func EllipticBand(sampleRate, f0Hz, bandwidthHz, gainDB float64, order int) ([]biquad.Coefficients, error) {
	r := legacyRipple(0.05, gainDB)
	spec := legacySpec(sampleRate, f0Hz, bandwidthHz, gainDB, FamilyElliptic, order, LevelBelowPeak, r)
	spec.PlateauRippleDB = r
	spec.FloorRippleDB = r

	return DesignPeak(spec)
}
