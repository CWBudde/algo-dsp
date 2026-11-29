package design

import (
	"errors"
	"math"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// ErrInvalidPeakParams is returned when Orfanidis peaking parameters are
// invalid (negative gains, out-of-range frequencies, etc.).
var ErrInvalidPeakParams = errors.New("design: invalid peaking parameters")

// PeakRaw designs the second-order peaking EQ with prescribed Nyquist gain of
// S. J. Orfanidis, "Digital Parametric Equalizer Design with Prescribed
// Nyquist-Frequency Gain", J. Audio Eng. Soc. 45(6), 1997.
//
// Inputs are linear gains and digital rad/sample frequencies:
//
//	G0 = DC gain (linear)
//	G1 = Nyquist gain (linear)
//	G  = gain at the center w0, the extremum of the response (linear)
//	GB = gain at the two band edges (linear)
//	w0 = center frequency (rad/sample)
//	dw = distance between the band edges (rad/sample)
//
// The designed section meets all four conditions exactly: |H| = G0 at DC,
// G1 at Nyquist, G at w0, and GB at two frequencies exactly dw apart. The band
// edges are not centered on w0 unless G0 = G1.
//
// For a boost (G > G0) the gains must satisfy max(G0, G1) < GB < G, for a cut
// (G < G0) G < GB < min(G0, G1). Otherwise |H| crosses GB at most once and the
// band edges do not exist. G = G0 = G1 is the flat response and returns the
// gain-G section, which is [biquad.Identity] for unity gain.
//
// Returns biquad.Coefficients in the DF-II-T sign convention with a0
// normalized to 1. On error the returned coefficients are [biquad.Identity],
// so a caller that ignores the error passes audio through unchanged rather
// than muting it.
func PeakRaw(G0, G1, G, GB, w0, dw float64) (biquad.Coefficients, error) {
	if !(G0 > 0 && G1 > 0 && G > 0 && GB > 0) {
		return biquad.Identity(), ErrInvalidPeakParams
	}

	if !(w0 > 0 && w0 < math.Pi) {
		return biquad.Identity(), ErrInvalidPeakParams
	}

	if !(dw > 0 && dw < math.Pi) {
		return biquad.Identity(), ErrInvalidPeakParams
	}

	if hasInvalidFloat(G0, G1, G, GB, w0, dw) {
		return biquad.Identity(), ErrInvalidPeakParams
	}

	if G == G0 && G == G1 {
		return biquad.Coefficients{B0: G}, nil
	}

	if !peakGainsOrdered(G0, G1, G, GB) {
		return biquad.Identity(), ErrInvalidPeakParams
	}

	p := newOrfanidisPeak(G0, G1, G, GB)
	w2 := p.centerSquared(math.Tan(w0 / 2))

	// The analog band edges satisfy Ω1·Ω2 = sqrt(F00/F11)·W², and the bilinear
	// map gives tan((w2−w1)/2) = (Ω2−Ω1)/(1+Ω1·Ω2).
	warpedWidth := (1 + math.Sqrt(p.edgeToDC/p.edgeToNyquist)*w2) * math.Tan(dw/2)

	c, ok := p.section(w2, warpedWidth)
	if !ok {
		return biquad.Identity(), ErrInvalidPeakParams
	}

	return c, nil
}

// peakGainsOrdered reports whether the band-edge gain lies strictly between
// the reference gains (DC and Nyquist) and the peak gain, which is necessary
// for two band edges to exist.
func peakGainsOrdered(g0, g1, g, gb float64) bool {
	if g > g0 {
		return gb > math.Max(g0, g1) && gb < g
	}

	return gb < math.Min(g0, g1) && gb > g
}

// orfanidisPeak holds the squared-gain differences of Orfanidis' peaking
// design (his G00, G11, F, F00, F11, written as absolute values).
//
// [PeakRaw] and [PeakOrfanidisOctaves] share it. The expressions are ordered
// so that PeakOrfanidisOctaves (G0 = 1) reproduces its reference coefficients
// bit for bit.
type orfanidisPeak struct {
	g0, g1        float64
	gainSquared   float64 // G²
	edgeSquared   float64 // GB²
	peakToEdge    float64 // F   = |G² − GB²|
	peakToDC      float64 // G00 = |G² − G0²|
	edgeToDC      float64 // F00 = |GB² − G0²|
	peakToNyquist float64 // G11 = |G² − G1²|
	edgeToNyquist float64 // F11 = |GB² − G1²|
}

func newOrfanidisPeak(g0, g1, g, gb float64) orfanidisPeak {
	gainSquared := g * g
	edgeSquared := gb * gb
	g0Squared := g0 * g0
	g1Squared := g1 * g1

	return orfanidisPeak{
		g0:            g0,
		g1:            g1,
		gainSquared:   gainSquared,
		edgeSquared:   edgeSquared,
		peakToEdge:    math.Abs(gainSquared - edgeSquared),
		peakToDC:      math.Abs(gainSquared - g0Squared),
		edgeToDC:      math.Abs(edgeSquared - g0Squared),
		peakToNyquist: math.Abs(gainSquared - g1Squared),
		edgeToNyquist: math.Abs(edgeSquared - g1Squared),
	}
}

// centerSquared returns W² = sqrt(G11/G00)·tan²(w0/2), the squared analog
// pole frequency for which |H|² − G² has a double root at w0, so that w0 is
// the extremum of the response.
func (p orfanidisPeak) centerSquared(tangent float64) float64 {
	return math.Sqrt(p.peakToNyquist/p.peakToDC) * tangent * tangent
}

// section returns the bilinear-transformed section for squared pole frequency
// w2 and analog bandwidth dw:
//
//	C = F11·ΔΩ² − 2·W²·(|GB² − G0·G1| − sqrt(F00·F11))
//	D = 2·W²·(|G² − G0·G1| − sqrt(G00·G11))
//	A = sqrt((C + D)/F),  B = sqrt((G²·C + GB²·D)/F)
//	H(s) = (G1·s² + B·s + G0·W²) / (s² + A·s + W²),  s = (1 − z⁻¹)/(1 + z⁻¹)
//
// The second result is false when a radicand is negative (the gains cannot be
// met) or the section is not finite and stable.
func (p orfanidisPeak) section(w2, dw float64) (biquad.Coefficients, bool) {
	c := p.edgeToNyquist*dw*dw -
		2*w2*(math.Abs(p.edgeSquared-p.g0*p.g1)-math.Sqrt(p.edgeToDC*p.edgeToNyquist))
	d := 2 * w2 * (math.Abs(p.gainSquared-p.g0*p.g1) - math.Sqrt(p.peakToDC*p.peakToNyquist))

	// Negative radicands mean the requested peak gain cannot be met; taking
	// their magnitude would silently design a section with the wrong gain.
	poleRadicand := (c + d) / p.peakToEdge
	zeroRadicand := (p.gainSquared*c + p.edgeSquared*d) / p.peakToEdge

	if !(poleRadicand >= 0 && zeroRadicand >= 0) || hasInvalidFloat(poleRadicand, zeroRadicand) {
		return biquad.Identity(), false
	}

	a := math.Sqrt(poleRadicand)
	b := math.Sqrt(zeroRadicand)

	coefficients, ok := normalizeBiquadOK(
		p.g1+p.g0*w2+b,
		-2*(p.g1-p.g0*w2),
		p.g1+p.g0*w2-b,
		1+w2+a,
		-2*(1-w2),
		1+w2-a,
	)
	if !ok || !polesInsideUnitCircle(coefficients) {
		return biquad.Identity(), false
	}

	return coefficients, true
}

// analogNyquistGain returns the gain at Nyquist (Ω = π) of the analog
// second-order peak with DC gain g0, peak gain g at w0 and gain gb at two
// band edges dw apart (all frequencies in rad/sample):
//
//	G1² = (G0²·(w0² − π²)² + G²·F00·π²·dw²/F) / ((w0² − π²)² + F00·π²·dw²/F)
func analogNyquistGain(g0, g, gb, w0, dw float64) float64 {
	const piSquared = math.Pi * math.Pi

	gainSquared := g * g
	edgeSquared := gb * gb
	peakToEdge := math.Abs(gainSquared - edgeSquared)
	edgeToDC := math.Abs(edgeSquared - g0*g0)

	nyquistDistance := w0*w0 - piSquared
	nyquistDistanceSquared := nyquistDistance * nyquistDistance
	correction := edgeToDC * piSquared * dw * dw / peakToEdge

	return math.Sqrt((g0*g0*nyquistDistanceSquared + gainSquared*correction) /
		(nyquistDistanceSquared + correction))
}

// PeakCascade returns sections identical second-order peaks in series, each
// with gain G^(1/sections) at f0, so that the cascade has gain G at f0.
//
// It is not a higher-order peaking design: every section has the same center
// and Q, so the cascade's skirts are no steeper than one section's and its
// shape is that section's response raised to the power sections. The
// bandwidth at a given level therefore depends on the number of sections.
// For genuine higher-order peaks with steeper skirts, use design/band.
//
// Each section is designed by [Peak] with the given options: the RBJ formula
// without options, the Orfanidis design with them. If any section cannot be
// designed, PeakCascade returns [ErrInvalidPeakParams].
func PeakCascade(sampleRate, f0Hz, Q, gainDB float64, sections int, opts ...PeakOption) ([]biquad.Coefficients, error) {
	if sections <= 0 {
		return nil, ErrInvalidPeakParams
	}

	if sampleRate <= 0 || f0Hz <= 0 || f0Hz >= sampleRate/2 || Q <= 0 {
		return nil, ErrInvalidPeakParams
	}

	if hasInvalidFloat(sampleRate, f0Hz, Q, gainDB) {
		return nil, ErrInvalidPeakParams
	}

	G := math.Pow(10, gainDB/20.0)
	Gs := math.Pow(G, 1.0/float64(sections))
	gainPerSectionDB := 20 * math.Log10(Gs)

	out := make([]biquad.Coefficients, sections)
	for i := range out {
		c, ok := peakWithOpts(f0Hz, gainPerSectionDB, Q, sampleRate, opts)
		if !ok {
			return nil, ErrInvalidPeakParams
		}

		out[i] = c
	}

	return out, nil
}

// peakOrfanidisFromAudio maps audio-style parameters to [PeakRaw]: gainDB is
// the absolute gain at freq, and Q is converted to the band-edge distance with
// the RBJ octave-bandwidth relation. The second result is false if the
// constraints cannot be met, in which case the coefficients are the
// pass-through section.
func peakOrfanidisFromAudio(freq, gainDB, q, sampleRate float64, cfg peakConfig) (biquad.Coefficients, bool) {
	w0, ok := normalizedW0(freq, sampleRate)
	if !ok {
		return biquad.Identity(), false
	}

	q = normalizedQ(q)

	G0 := 1.0
	if cfg.hasDCGain {
		G0 = cfg.dcGain
	}

	G := math.Pow(10, gainDB/20.0)

	// Default band edges at the dB midpoint between reference and peak.
	GB := math.Sqrt(G0 * G)
	if cfg.hasBEGain {
		GB = cfg.bandEdgeGain
	}

	dw := 2 * w0 * math.Sinh((math.Sin(w0)/w0)*math.Asinh(1/(2*q)))
	if !(dw > 0 && dw < math.Pi) {
		return biquad.Identity(), false
	}

	var G1 float64

	switch cfg.nyquist {
	case nyquistFixed:
		G1 = cfg.nyquistGain
	case nyquistAnalog:
		// A flat prototype has no band edges, and the formula would divide
		// zero by zero; its gain is G0 at every frequency.
		G1 = G0
		if G != G0 {
			G1 = analogNyquistGain(G0, G, GB, w0, dw)
		}
	default:
		G1 = 1
	}

	c, err := PeakRaw(G0, G1, G, GB, w0, dw)
	if err != nil {
		return biquad.Identity(), false
	}

	return c, true
}

// peakWithOpts routes to either the Orfanidis or the RBJ algorithm based on
// whether options were supplied. An Orfanidis specification that cannot be met
// is reported as undesignable; it never falls back to the RBJ formula, which
// would silently ignore the options.
//
// The second result reports whether a filter could be designed. When it is
// false the coefficients are the pass-through section.
func peakWithOpts(freq, gainDB, q, sampleRate float64, opts []PeakOption) (biquad.Coefficients, bool) {
	cfg := applyPeakOpts(opts)
	if cfg.orfanidis {
		return peakOrfanidisFromAudio(freq, gainDB, q, sampleRate, cfg)
	}

	return peakRBJ(freq, gainDB, q, sampleRate)
}

func hasInvalidFloat(vals ...float64) bool {
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return true
		}
	}

	return false
}
