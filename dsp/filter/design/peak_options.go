package design

// PeakOption configures the Peak and PeakCascade designers.
//
// Without options, Peak uses the standard RBJ peaking-EQ formula, whose gain
// at Nyquist is always unity. Supplying any option selects the Orfanidis
// design (see [PeakRaw]), which prescribes the gain at DC, at Nyquist, at the
// center frequency and at both band edges. Gains not set by an option default
// to unity at DC and Nyquist and to sqrt(G0·G) at the band edges, the dB
// midpoint between the reference level and the peak.
//
// When the Orfanidis specification cannot be met, Peak returns
// [biquad.Identity] and PeakCascade returns [ErrInvalidPeakParams]; neither
// substitutes an RBJ peak.
type PeakOption func(*peakConfig)

// nyquistMode selects how the Orfanidis design chooses its Nyquist gain.
type nyquistMode int

const (
	nyquistUnity  nyquistMode = iota // G1 = 1, the RBJ value
	nyquistFixed                     // G1 = peakConfig.nyquistGain
	nyquistAnalog                    // G1 = analog prototype gain at Nyquist
)

type peakConfig struct {
	dcGain       float64
	nyquistGain  float64
	bandEdgeGain float64
	nyquist      nyquistMode
	hasDCGain    bool
	hasBEGain    bool
	orfanidis    bool
}

// WithDCGain sets the DC gain G0 (linear) of the Orfanidis peaking design.
// The gain requested from Peak is the absolute gain at the center frequency,
// not a gain relative to G0. Setting this selects the Orfanidis design.
func WithDCGain(g float64) PeakOption {
	return func(c *peakConfig) {
		c.dcGain = g
		c.hasDCGain = true
		c.orfanidis = true
	}
}

// WithNyquistGain sets the Nyquist gain G1 (linear) of the Orfanidis peaking
// design. G1 must lie on the reference side of the band-edge gain (below it
// for a boost, above it for a cut), otherwise the upper band edge does not
// exist and the design fails. Setting this selects the Orfanidis design and
// overrides an earlier [WithAnalogMatchedNyquistGain].
func WithNyquistGain(g float64) PeakOption {
	return func(c *peakConfig) {
		c.nyquistGain = g
		c.nyquist = nyquistFixed
		c.orfanidis = true
	}
}

// WithAnalogMatchedNyquistGain sets the Nyquist gain G1 of the Orfanidis
// peaking design to the gain the analog prototype peak (same center, peak
// gain, band-edge gain and bandwidth) has at the Nyquist frequency. This is
// the point of Orfanidis' method: the digital response then follows the
// analog one up to Nyquist instead of being forced to the reference gain
// there, which removes the bilinear-transform cramping of peaks close to
// Nyquist. For very wide peaks near Nyquist the analog gain at Nyquist can
// exceed the band-edge level, in which case the design fails.
//
// Setting this selects the Orfanidis design and overrides an earlier
// [WithNyquistGain].
func WithAnalogMatchedNyquistGain() PeakOption {
	return func(c *peakConfig) {
		c.nyquist = nyquistAnalog
		c.orfanidis = true
	}
}

// WithBandEdgeGain sets the band-edge gain GB (linear) of the Orfanidis
// peaking design: the gain at the two frequencies, one bandwidth apart, that
// define the bandwidth. It must lie strictly between the reference gains and
// the peak gain. If not set, it defaults to sqrt(G0·G), which is sqrt(G) for
// unity DC gain. Setting this selects the Orfanidis design.
func WithBandEdgeGain(g float64) PeakOption {
	return func(c *peakConfig) {
		c.bandEdgeGain = g
		c.hasBEGain = true
		c.orfanidis = true
	}
}

func applyPeakOpts(opts []PeakOption) peakConfig {
	// Taking the address of a local config forces it onto the heap, so the
	// common no-option call stays allocation-free for real-time coefficient
	// updates (see dynamics.DynamicEQ, which redesigns bands at control rate).
	if len(opts) == 0 {
		return peakConfig{}
	}

	var cfg peakConfig
	for _, o := range opts {
		o(&cfg)
	}

	return cfg
}
