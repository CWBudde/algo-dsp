package shelving

import (
	"errors"
	"math"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
	"github.com/cwbudde/algo-dsp/internal/orfanidis"
)

// ErrInvalidParams is returned when filter parameters are out of range.
var ErrInvalidParams = errors.New("shelving: invalid parameters")

const (
	// MaxOrder is the highest filter order the designers accept.
	MaxOrder = 32

	// MaxGainDB bounds |gainDB| for every designer. It covers the largest
	// step between two adjacent bands of a ±48 dB graphic equalizer.
	MaxGainDB = 96.0

	// DefaultShelfRippleDB is the shelf-side ripple used by EllipticLowShelf
	// and EllipticHighShelf.
	DefaultShelfRippleDB = 0.05

	// RippleGainFraction caps every ripple at this fraction of |gainDB|.
	// The cutoff level |gainDB|/2 must lie outside the ripple bands, which
	// allows any ripple below |gainDB|/2; the cap keeps half of that margin.
	// A requested ripple above the cap is reduced to it, so that no finite
	// gain is rejected and the response approaches 0 dB smoothly as the gain
	// does.
	RippleGainFraction = 0.25
)

// validateParams checks the parameters shared by all shelving designers.
func validateParams(sampleRate, freqHz, gainDB float64, order int) error {
	if !isFinite(sampleRate) || !isFinite(freqHz) || !isFinite(gainDB) {
		return ErrInvalidParams
	}

	if sampleRate <= 0 || freqHz <= 0 || freqHz >= sampleRate*0.5 {
		return ErrInvalidParams
	}

	if order < 1 || order > MaxOrder || math.Abs(gainDB) > MaxGainDB {
		return ErrInvalidParams
	}

	return nil
}

// validRipple reports whether a ripple argument is finite and positive.
func validRipple(rippleDB float64) bool {
	return isFinite(rippleDB) && rippleDB > 0
}

// effectiveRipple applies the RippleGainFraction cap.
func effectiveRipple(rippleDB, gainDB float64) float64 {
	return math.Min(rippleDB, math.Abs(gainDB)*RippleGainFraction)
}

// isUnity reports whether gainDB is indistinguishable from 0 dB in linear
// amplitude, where every family degenerates to the identity.
func isUnity(gainDB float64) bool {
	return db2Lin(gainDB) == 1
}

// unitySections returns the identity cascade with the section count a
// non-zero gain of the same order would produce: ⌈order/2⌉ sections.
func unitySections(order int) []biquad.Coefficients {
	sections := make([]biquad.Coefficients, (order+1)/2)
	for i := range sections {
		sections[i] = biquad.Identity()
	}

	return sections
}

// negateOddPowers converts a low-shelf cascade to high-shelf by applying
// H_HS(z) = H_LS(-z): negate odd-power z^{-1} coefficients.
func negateOddPowers(sections []biquad.Coefficients) {
	for i := range sections {
		sections[i].B1 = -sections[i].B1
		sections[i].A1 = -sections[i].A1
	}
}

// finalize rejects non-finite cascades and mirrors a low shelf into a high
// shelf when requested.
func finalize(sections []biquad.Coefficients, high bool) ([]biquad.Coefficients, error) {
	if len(sections) == 0 {
		return nil, ErrInvalidParams
	}

	for _, s := range sections {
		if !coeffsAreFinite(s) {
			return nil, ErrInvalidParams
		}
	}

	if high {
		negateOddPowers(sections)
	}

	return sections, nil
}

// prewarp returns the prewarped low-shelf corner tan(π·f/fs). A high shelf at
// f is the low shelf at π − ω mirrored by z → −z, whose corner is the
// reciprocal.
func prewarp(sampleRate, freqHz float64, high bool) float64 {
	K := math.Tan(math.Pi * freqHz / sampleRate)
	if high {
		return 1 / K
	}

	return K
}

// buildShelf turns an Orfanidis shelving prototype into a digital cascade.
//
// The prototype passes the midpoint |H| = sqrt(G) at the prewarped corner, the
// plain bilinear transform maps it to freqHz, and a high shelf is obtained by
// the substitution z → −z.
func buildShelf(spec orfanidis.ShelfSpec, sampleRate, freqHz float64, high bool) ([]biquad.Coefficients, error) {
	secs, err := orfanidis.ShelfPrototype(spec, prewarp(sampleRate, freqHz, high))
	if err != nil {
		return nil, ErrInvalidParams
	}

	sections, err := orfanidis.LowpassBLT(secs)
	if err != nil {
		return nil, ErrInvalidParams
	}

	sections = foldGainSections(sections)
	balanceSectionGains(sections)

	return finalize(sections, high)
}

// foldGainSections merges plain gain stages into the numerator of the following
// section, so an even-order cascade reports M/2 biquads rather than M/2+1 and
// the section count matches the other shelving families.
func foldGainSections(sections []biquad.Coefficients) []biquad.Coefficients {
	out := make([]biquad.Coefficients, 0, len(sections))

	pending := 1.0

	for _, s := range sections {
		if s.B1 == 0 && s.B2 == 0 && s.A1 == 0 && s.A2 == 0 {
			pending *= s.B0
			continue
		}

		scaleNumerator(&s, pending)
		pending = 1.0

		out = append(out, s)
	}

	if pending != 1.0 {
		if len(out) == 0 {
			return []biquad.Coefficients{{B0: pending}}
		}

		scaleNumerator(&out[len(out)-1], pending)
	}

	return out
}

// balanceSectionGains rescales the numerators so that every section has the
// same DC gain, H(1)^(1/n), instead of leaving the whole shelf gain in one
// section. The cascade response is unchanged.
func balanceSectionGains(sections []biquad.Coefficients) {
	n := len(sections)
	if n < 2 {
		return
	}

	dc := make([]float64, n)
	logTotal := 0.0

	for i, s := range sections {
		dc[i] = (s.B0 + s.B1 + s.B2) / (1 + s.A1 + s.A2)
		if !isFinite(dc[i]) || dc[i] <= 0 {
			return
		}

		logTotal += math.Log(dc[i])
	}

	target := math.Exp(logTotal / float64(n))
	for i := range sections {
		scaleNumerator(&sections[i], target/dc[i])
	}
}

func scaleNumerator(s *biquad.Coefficients, k float64) {
	s.B0 *= k
	s.B1 *= k
	s.B2 *= k
}
