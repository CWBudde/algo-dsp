//nolint:funlen,gocognit,gocyclo,cyclop
package webdemo

import (
	"math"
	"strings"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
	"github.com/cwbudde/algo-dsp/dsp/filter/design"
	"github.com/cwbudde/algo-dsp/dsp/filter/design/band"
	"github.com/cwbudde/algo-dsp/dsp/filter/design/shelving"
)

const eqEllipticStopbandDB = 40.0

// eqShelfSideRippleDB mirrors the fixed shelf-side ripple the elliptic shelving
// designers reserve below the nominal gain, and eqShelfRippleHeadroom keeps the
// bounded ripple strictly inside the designers' admissible range.
const (
	eqShelfSideRippleDB   = 0.05
	eqShelfRippleHeadroom = 0.9
)

// equirippleShelfRipple bounds the node's ripple control against the shelf gain.
//
// The Chebyshev II and elliptic shelving designers place the cutoff at
// |H(freqHz)|² = (G² + 1)/2, so the reference-side ripple must stay below that
// level — otherwise the cutoff falls inside the ripple band and the design is
// rejected. The elliptic family additionally reserves eqShelfSideRippleDB below
// the nominal gain. The node's shape control is clamped to a fixed dB range
// independently of gain, so without this bound the designer rejects common
// small-gain settings and buildEQChain silently falls back to a one-section RBJ
// shelf while still reporting the selected family and order.
//
// The second result is false only when the gain is too small to host any
// stopband at all, where the shelf is inaudible and the fallback is harmless.
func equirippleShelfRipple(family string, gainDB, ripple float64) (float64, bool) {
	// The cutoff level in dB, always strictly between 0 dB and gainDB.
	g := math.Pow(10, gainDB/20)
	limit := math.Abs(10 * math.Log10((g*g+1)*0.5))

	if family == eqFamilyElliptic {
		limit = math.Min(limit, math.Abs(gainDB)-eqShelfSideRippleDB)
	}

	if limit <= 0 {
		return 0, false
	}

	return math.Min(ripple, limit*eqShelfRippleHeadroom), true
}

// SetEQ updates EQ parameters and rebuilds the filters.
func (e *Engine) SetEQ(eq EQParams) error {
	eq.HPFreq = clamp(eq.HPFreq, 20, e.sampleRate*0.49)
	eq.HPType = normalizeEQType(eqNodeHP, eq.HPType)
	eq.HPFamily = normalizeEQFamily(eq.HPFamily)
	eq.HPFamily = normalizeEQFamilyForType(eq.HPType, eq.HPFamily)
	eq.HPOrder = normalizeEQOrder(eq.HPType, eq.HPFamily, eq.HPOrder)
	eq.LowFreq = clamp(eq.LowFreq, 20, e.sampleRate*0.49)
	eq.LowType = normalizeEQType(eqNodeLow, eq.LowType)
	eq.LowFamily = normalizeEQFamily(eq.LowFamily)
	eq.LowFamily = normalizeEQFamilyForType(eq.LowType, eq.LowFamily)
	eq.LowOrder = normalizeEQOrder(eq.LowType, eq.LowFamily, eq.LowOrder)
	eq.MidFreq = clamp(eq.MidFreq, 20, e.sampleRate*0.49)
	eq.MidType = normalizeEQType(eqNodeMid, eq.MidType)
	eq.MidFamily = normalizeEQFamily(eq.MidFamily)
	eq.MidFamily = normalizeEQFamilyForType(eq.MidType, eq.MidFamily)
	eq.MidOrder = normalizeEQOrder(eq.MidType, eq.MidFamily, eq.MidOrder)
	eq.HighFreq = clamp(eq.HighFreq, 20, e.sampleRate*0.49)
	eq.HighType = normalizeEQType(eqNodeHigh, eq.HighType)
	eq.HighFamily = normalizeEQFamily(eq.HighFamily)
	eq.HighFamily = normalizeEQFamilyForType(eq.HighType, eq.HighFamily)
	eq.HighOrder = normalizeEQOrder(eq.HighType, eq.HighFamily, eq.HighOrder)
	eq.LPFreq = clamp(eq.LPFreq, 20, e.sampleRate*0.49)
	eq.LPType = normalizeEQType(eqNodeLP, eq.LPType)
	eq.LPFamily = normalizeEQFamily(eq.LPFamily)
	eq.LPFamily = normalizeEQFamilyForType(eq.LPType, eq.LPFamily)
	eq.LPOrder = normalizeEQOrder(eq.LPType, eq.LPFamily, eq.LPOrder)
	eq.LowGain = clamp(eq.LowGain, -24, 24)
	eq.HPGain = clamp(eq.HPGain, -24, 24)
	eq.MidGain = clamp(eq.MidGain, -24, 24)
	eq.HighGain = clamp(eq.HighGain, -24, 24)
	eq.LPGain = clamp(eq.LPGain, -24, 24)
	eq.HPQ = clampEQShape(eq.HPType, eq.HPFamily, eq.HPFreq, e.sampleRate, eq.HPQ)
	eq.LowQ = clampEQShape(eq.LowType, eq.LowFamily, eq.LowFreq, e.sampleRate, eq.LowQ)
	eq.MidQ = clampEQShape(eq.MidType, eq.MidFamily, eq.MidFreq, e.sampleRate, eq.MidQ)
	eq.HighQ = clampEQShape(eq.HighType, eq.HighFamily, eq.HighFreq, e.sampleRate, eq.HighQ)
	eq.LPQ = clampEQShape(eq.LPType, eq.LPFamily, eq.LPFreq, e.sampleRate, eq.LPQ)

	eq.Master = clamp(eq.Master, 0, 1)
	e.eq = eq

	return e.rebuildEQ()
}

func (e *Engine) rebuildEQ() error {
	e.updateEQBand(&e.hp, e.eq.HPFamily, e.eq.HPType, e.eq.HPOrder, e.eq.HPFreq, e.eq.HPGain, e.eq.HPQ)
	e.updateEQBand(&e.low, e.eq.LowFamily, e.eq.LowType, e.eq.LowOrder, e.eq.LowFreq, e.eq.LowGain, e.eq.LowQ)
	e.updateEQBand(&e.mid, e.eq.MidFamily, e.eq.MidType, e.eq.MidOrder, e.eq.MidFreq, e.eq.MidGain, e.eq.MidQ)
	e.updateEQBand(&e.high, e.eq.HighFamily, e.eq.HighType, e.eq.HighOrder, e.eq.HighFreq, e.eq.HighGain, e.eq.HighQ)
	e.updateEQBand(&e.lp, e.eq.LPFamily, e.eq.LPType, e.eq.LPOrder, e.eq.LPFreq, e.eq.LPGain, e.eq.LPQ)

	return nil
}

// updateEQBand applies new EQ parameters to an existing biquad chain in-place.
// When the new configuration yields the same number of biquad sections as the
// current chain, the coefficients are overwritten in place so the delay-line
// state is preserved, avoiding the output discontinuity of a freshly-zeroed
// chain. State is therefore preserved whenever the section count is unchanged —
// which includes switching between filter kinds of equal order; only a change in
// section count replaces the chain and resets state.
func (e *Engine) updateEQBand(dst **biquad.Chain, family, kind string, order int, freq, gainDB, q float64) {
	fresh := buildEQChain(family, kind, order, freq, gainDB, q, e.sampleRate)
	if *dst == nil {
		*dst = fresh
		return
	}

	// Same section count: overwrite coefficients in place so the existing
	// delay-line state is preserved; otherwise replace the chain wholesale.
	if (*dst).NumSections() == fresh.NumSections() {
		for i := range fresh.NumSections() {
			(*dst).Section(i).Coefficients = fresh.Section(i).Coefficients
		}

		(*dst).SetGain(fresh.Gain())

		return
	}

	*dst = fresh
}

func buildEQChain(family, kind string, order int, freq, gainDB, q, sampleRate float64) *biquad.Chain {
	family = normalizeEQFamilyForType(kind, normalizeEQFamily(family))
	order = normalizeEQOrder(kind, family, order)
	q = clampEQShape(kind, family, freq, sampleRate, q)
	linGain := nodeLinearGain(family, kind, gainDB)
	ripple := chebyshevRippleFromShape(q)

	switch family {
	case eqFamilyButterworth:
		switch kind {
		case eqKindHighpass:
			return chainFromCoeffs(passCoeffs(design.ButterworthHP(freq, order, sampleRate)), linGain)
		case eqKindLowpass:
			return chainFromCoeffs(passCoeffs(design.ButterworthLP(freq, order, sampleRate)), linGain)
		case eqKindPeak:
			bw := peakBandwidthHz(kind, family, freq, sampleRate, q)

			coeffs, err := band.ButterworthBand(sampleRate, freq, bw, gainDB, order)
			if err == nil {
				return chainFromCoeffs(coeffs, linGain)
			}
		case eqKindHighShelf:
			coeffs, err := shelving.ButterworthHighShelf(sampleRate, freq, gainDB, order)
			if err == nil {
				return chainFromCoeffs(coeffs, linGain)
			}
		case eqKindLowShelf:
			coeffs, err := shelving.ButterworthLowShelf(sampleRate, freq, gainDB, order)
			if err == nil {
				return chainFromCoeffs(coeffs, linGain)
			}
		}
	case eqFamilyChebyshev1:
		switch kind {
		case eqKindHighpass:
			return chainFromCoeffs(passCoeffs(design.Chebyshev1HP(freq, order, legacyCheby1RippleDB(ripple), sampleRate)), linGain)
		case eqKindLowpass:
			return chainFromCoeffs(passCoeffs(design.Chebyshev1LP(freq, order, legacyCheby1RippleDB(ripple), sampleRate)), linGain)
		case eqKindPeak:
			bw := peakBandwidthHz(kind, family, freq, sampleRate, q)

			coeffs, err := band.Chebyshev1Band(sampleRate, freq, bw, gainDB, order)
			if err == nil {
				return chainFromCoeffs(coeffs, linGain)
			}
		case eqKindHighShelf:
			coeffs, err := shelving.Chebyshev1HighShelf(sampleRate, freq, gainDB, ripple, order)
			if err == nil {
				return chainFromCoeffs(coeffs, linGain)
			}
		case eqKindLowShelf:
			coeffs, err := shelving.Chebyshev1LowShelf(sampleRate, freq, gainDB, ripple, order)
			if err == nil {
				return chainFromCoeffs(coeffs, linGain)
			}
		}
	case eqFamilyChebyshev2:
		switch kind {
		case eqKindHighpass:
			return chainFromCoeffs(passCoeffs(design.Chebyshev2HP(freq, order, legacyCheby2StopbandDB(ripple), sampleRate)), linGain)
		case eqKindLowpass:
			return chainFromCoeffs(passCoeffs(design.Chebyshev2LP(freq, order, legacyCheby2StopbandDB(ripple), sampleRate)), linGain)
		case eqKindPeak:
			bw := peakBandwidthHz(kind, family, freq, sampleRate, q)

			coeffs, err := band.Chebyshev2Band(sampleRate, freq, bw, gainDB, order)
			if err == nil {
				return chainFromCoeffs(coeffs, linGain)
			}
		case eqKindHighShelf:
			if stopband, ok := equirippleShelfRipple(family, gainDB, ripple); ok {
				coeffs, err := shelving.Chebyshev2HighShelf(sampleRate, freq, gainDB, stopband, order)
				if err == nil {
					return chainFromCoeffs(coeffs, linGain)
				}
			}
		case eqKindLowShelf:
			if stopband, ok := equirippleShelfRipple(family, gainDB, ripple); ok {
				coeffs, err := shelving.Chebyshev2LowShelf(sampleRate, freq, gainDB, stopband, order)
				if err == nil {
					return chainFromCoeffs(coeffs, linGain)
				}
			}
		}
	case eqFamilyBessel:
		switch kind {
		case eqKindHighpass:
			return chainFromCoeffs(passCoeffs(design.BesselHP(freq, order, sampleRate)), linGain)
		case eqKindLowpass:
			return chainFromCoeffs(passCoeffs(design.BesselLP(freq, order, sampleRate)), linGain)
		}
	case eqFamilyElliptic:
		switch kind {
		case eqKindHighpass:
			return chainFromCoeffs(passCoeffs(design.EllipticHP(freq, order, ripple, eqEllipticStopbandDB, sampleRate)), linGain)
		case eqKindLowpass:
			return chainFromCoeffs(passCoeffs(design.EllipticLP(freq, order, ripple, eqEllipticStopbandDB, sampleRate)), linGain)
		case eqKindPeak:
			bw := peakBandwidthHz(kind, family, freq, sampleRate, q)

			coeffs, err := band.EllipticBand(sampleRate, freq, bw, gainDB, order)
			if err == nil {
				return chainFromCoeffs(coeffs, linGain)
			}
		case eqKindHighShelf:
			// The shelving designers take the reference-side ripple bound, which
			// the node's shape control supplies; the fixed eqEllipticStopbandDB
			// used by the high/lowpass designers would exceed any usable gain.
			if stopband, ok := equirippleShelfRipple(family, gainDB, ripple); ok {
				coeffs, err := shelving.EllipticHighShelf(sampleRate, freq, gainDB, stopband, order)
				if err == nil {
					return chainFromCoeffs(coeffs, linGain)
				}
			}
		case eqKindLowShelf:
			if stopband, ok := equirippleShelfRipple(family, gainDB, ripple); ok {
				coeffs, err := shelving.EllipticLowShelf(sampleRate, freq, gainDB, stopband, order)
				if err == nil {
					return chainFromCoeffs(coeffs, linGain)
				}
			}
		}
	}

	fq := rbjFallbackQ(kind, family, freq, q)

	switch kind {
	case eqKindHighpass:
		return chainFromCoeffs([]biquad.Coefficients{design.Highpass(freq, fq, sampleRate)}, linGain)
	case eqKindBandpass:
		return chainFromCoeffs([]biquad.Coefficients{design.Bandpass(freq, fq, sampleRate)}, linGain)
	case eqKindNotch:
		return chainFromCoeffs([]biquad.Coefficients{design.Notch(freq, fq, sampleRate)}, linGain)
	case eqKindAllpass:
		return chainFromCoeffs([]biquad.Coefficients{design.Allpass(freq, fq, sampleRate)}, linGain)
	case eqKindPeak:
		return chainFromCoeffs([]biquad.Coefficients{design.Peak(freq, gainDB, fq, sampleRate)}, linGain)
	case eqKindHighShelf:
		return chainFromCoeffs([]biquad.Coefficients{design.HighShelf(freq, gainDB, fq, sampleRate)}, linGain)
	case eqKindLowShelf:
		return chainFromCoeffs([]biquad.Coefficients{design.LowShelf(freq, gainDB, fq, sampleRate)}, linGain)
	default:
		return chainFromCoeffs([]biquad.Coefficients{design.Lowpass(freq, fq, sampleRate)}, linGain)
	}
}

// rbjDefaultQ is the Butterworth-flat Q the RBJ cookbook filters default to.
const rbjDefaultQ = math.Sqrt2 / 2

// rbjFallbackQ supplies the Q for the single-section RBJ fallback.
//
// When the node's shape control is in ripple mode its value is a dB ripple
// bound, not a Q, so a high-order design that bails out must not hand that
// number to an RBJ filter — a 12 dB ripple would silently become a Q of 12.
// There is no meaningful Q to recover in that case, so use the RBJ default.
func rbjFallbackQ(kind, family string, freq, shape float64) float64 {
	if eqShapeMode(kind, family) == eqShapeModeRipple {
		return rbjDefaultQ
	}

	return rbjQFromShape(kind, family, freq, shape)
}

func chainFromCoeffs(coeffs []biquad.Coefficients, gain float64) *biquad.Chain {
	if len(coeffs) == 0 {
		coeffs = []biquad.Coefficients{{B0: 1}}
	}

	return biquad.NewChain(coeffs, biquad.WithGain(gain))
}

func typeUsesEmbeddedGain(family, kind string) bool {
	if kind == eqKindPeak || kind == eqKindLowShelf || kind == eqKindHighShelf {
		return true
	}

	return kind == eqKindBandpass && family != eqFamilyRBJ
}

func nodeLinearGain(family, kind string, gainDB float64) float64 {
	if typeUsesEmbeddedGain(family, kind) {
		return 1
	}

	return math.Pow(10, gainDB/20)
}

func chebyshevRippleFromShape(shape float64) float64 {
	// Reuse the node's shape control as Chebyshev ripple (dB-like control).
	return clamp(shape, 0.05, 24)
}

func eqShapeMode(kind, family string) string {
	if kind == eqKindPeak && family != eqFamilyRBJ {
		return eqShapeModeBandwidth
	}

	if (family == eqFamilyChebyshev1 || family == eqFamilyChebyshev2 || family == eqFamilyElliptic) &&
		(kind == eqKindHighpass || kind == eqKindLowpass || kind == eqKindHighShelf || kind == eqKindLowShelf) {
		return eqShapeModeRipple
	}

	return eqShapeModeQ
}

func maxPeakBandwidth(freq, sampleRate float64) float64 {
	nyquist := sampleRate * 0.5

	maxBW := 2 * math.Min(math.Max(freq, 1), math.Max(nyquist-freq, 1))
	if maxBW < 1 {
		maxBW = 1
	}

	return maxBW
}

func clampEQShape(kind, family string, freq, sampleRate, value float64) float64 {
	switch eqShapeMode(kind, family) {
	case eqShapeModeBandwidth:
		return clamp(value, 1, maxPeakBandwidth(freq, sampleRate))
	case eqShapeModeRipple:
		if family == eqFamilyChebyshev2 {
			return clamp(value, 0.05, 24)
		}

		return clamp(value, 0.05, 12)
	default:
		return clamp(value, 0.2, 8)
	}
}

func peakBandwidthHz(kind, family string, freq, sampleRate, shape float64) float64 {
	if eqShapeMode(kind, family) == eqShapeModeBandwidth {
		return clamp(shape, 1, maxPeakBandwidth(freq, sampleRate))
	}

	return clamp(freq/math.Max(shape, 1e-6), 1, maxPeakBandwidth(freq, sampleRate))
}

func rbjQFromShape(kind, family string, freq, shape float64) float64 {
	if eqShapeMode(kind, family) == eqShapeModeBandwidth {
		return clamp(freq/math.Max(shape, 1e-6), 0.2, 8)
	}

	return clamp(shape, 0.2, 8)
}

func normalizeEQFamily(family string) string {
	switch strings.ToLower(strings.TrimSpace(family)) {
	case eqFamilyRBJ, eqFamilyButterworth, eqFamilyBessel, eqFamilyChebyshev1, eqFamilyChebyshev2, eqFamilyElliptic:
		return strings.ToLower(strings.TrimSpace(family))
	default:
		return eqFamilyRBJ
	}
}

func supportsEQFamily(kind, family string) bool {
	switch family {
	case eqFamilyRBJ:
		return true
	case eqFamilyBessel:
		return kind == eqKindHighpass || kind == eqKindLowpass
	case eqFamilyButterworth, eqFamilyChebyshev1, eqFamilyChebyshev2, eqFamilyElliptic:
		return kind == eqKindHighpass || kind == eqKindLowpass || kind == eqKindPeak || kind == eqKindLowShelf || kind == eqKindHighShelf
	default:
		return false
	}
}

func normalizeEQFamilyForType(kind, family string) string {
	if supportsEQFamily(kind, family) {
		return family
	}

	return eqFamilyRBJ
}

func supportsEQOrder(kind, family string) bool {
	if family == eqFamilyRBJ {
		return false
	}

	if family == eqFamilyBessel {
		return kind == eqKindHighpass || kind == eqKindLowpass
	}

	if family == eqFamilyButterworth || family == eqFamilyChebyshev1 ||
		family == eqFamilyChebyshev2 || family == eqFamilyElliptic {
		return kind == eqKindHighpass || kind == eqKindLowpass || kind == eqKindPeak || kind == eqKindLowShelf || kind == eqKindHighShelf
	}

	return false
}

func normalizeEQOrder(kind, family string, order int) int {
	if !supportsEQOrder(kind, family) {
		return 1
	}

	if order <= 0 {
		order = eqDefaultOrder
	}

	maxOrder := 12.0
	if family == eqFamilyBessel {
		maxOrder = 10
	}

	if kind == eqKindPeak {
		order = int(clamp(float64(order), 4, maxOrder))
		if order%2 != 0 {
			order++
		}

		return order
	}

	return int(clamp(float64(order), 1, maxOrder))
}

//nolint:cyclop
//nolint:funlen
func normalizeEQType(node, kind string) string {
	normalized := strings.ToLower(strings.TrimSpace(kind))
	switch normalized {
	case "bandeq", "band-eq", "bandeqpeak", "bell", "bandbell":
		normalized = eqKindPeak
	}

	switch normalized {
	case eqKindHighpass, eqKindLowpass, eqKindBandpass, eqKindNotch, eqKindAllpass, eqKindPeak, eqKindHighShelf, eqKindLowShelf:
	default:
		normalized = ""
	}

	switch node {
	case eqNodeHP:
		switch normalized {
		case eqKindHighpass, eqKindLowpass, eqKindBandpass, eqKindNotch, eqKindAllpass, eqKindPeak, eqKindLowShelf, eqKindHighShelf:
			return normalized
		default:
			return eqKindHighpass
		}
	case eqNodeLow:
		switch normalized {
		case eqKindHighpass, eqKindLowpass, eqKindBandpass, eqKindNotch, eqKindAllpass, eqKindPeak, eqKindLowShelf, eqKindHighShelf:
			return normalized
		default:
			return eqKindLowShelf
		}
	case eqNodeMid:
		switch normalized {
		case eqKindHighpass, eqKindLowpass, eqKindBandpass, eqKindNotch, eqKindAllpass, eqKindPeak, eqKindLowShelf, eqKindHighShelf:
			return normalized
		default:
			return eqKindPeak
		}
	case eqNodeHigh:
		switch normalized {
		case eqKindHighpass, eqKindLowpass, eqKindBandpass, eqKindNotch, eqKindAllpass, eqKindPeak, eqKindLowShelf, eqKindHighShelf:
			return normalized
		default:
			return eqKindHighShelf
		}
	case eqNodeLP:
		switch normalized {
		case eqKindHighpass, eqKindLowpass, eqKindBandpass, eqKindNotch, eqKindAllpass, eqKindPeak, eqKindLowShelf, eqKindHighShelf:
			return normalized
		default:
			return eqKindLowpass
		}
	default:
		return eqKindPeak
	}
}
