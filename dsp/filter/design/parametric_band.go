package design

import (
	"fmt"
	"math"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
	"github.com/cwbudde/algo-dsp/dsp/filter/design/band"
	"github.com/cwbudde/algo-dsp/dsp/filter/design/pass"
	"github.com/cwbudde/algo-dsp/dsp/filter/design/shelving"
)

// ParametricBand designs one peak, lowshelf, highshelf, highpass or lowpass band
// at an even total digital filter order from 2 to 12 (order/2 biquads). Order
// two preserves the RBJ designs, including their Q/resonance control. Higher
// orders use Butterworth responses. For peaks Q keeps its RBJ meaning at every
// order: the peak is a band.DesignPeak of prototype order order/2 with
// Width.Q = q at the midpoint level (gainDB/2), so its midpoint width equals
// the order-two RBJ peak's and order only steepens the skirts. Q is unused for
// higher-order passes and shelves. Pass gain is always ignored. Higher-order
// shelves cross at half gain at freqHz, and peak center gain stays gainDB.
// Sample rate and frequency must be finite, positive and below Nyquist; gain
// must be finite within ±24 dB and Q within [0.2, 8].
func ParametricBand(sampleRate, freqHz, gainDB, q float64, kind string, order int) ([]biquad.Coefficients, error) {
	if _, ok := normalizedW0(freqHz, sampleRate); !ok ||
		math.IsNaN(gainDB) || math.IsInf(gainDB, 0) || math.Abs(gainDB) > 24 ||
		math.IsNaN(q) || q < .2 || q > 8 || order < 2 || order > 12 || order%2 != 0 {
		return nil, fmt.Errorf("parametric band: invalid parameters")
	}

	if order == 2 {
		var c biquad.Coefficients

		switch kind {
		case "highpass":
			c = Highpass(freqHz, q, sampleRate)
		case "lowpass":
			c = Lowpass(freqHz, q, sampleRate)
		case "lowshelf":
			c = LowShelf(freqHz, gainDB, q, sampleRate)
		case "highshelf":
			c = HighShelf(freqHz, gainDB, q, sampleRate)
		case "peak":
			c = Peak(freqHz, gainDB, q, sampleRate)
		default:
			return nil, fmt.Errorf("parametric band: unknown type %q", kind)
		}

		return []biquad.Coefficients{c}, nil
	}

	switch kind {
	case "highpass":
		return pass.ButterworthHP(freqHz, order, sampleRate)
	case "lowpass":
		return pass.ButterworthLP(freqHz, order, sampleRate)
	case "peak":
		return band.DesignPeak(band.PeakSpec{
			SampleRate: sampleRate, FreqHz: freqHz, GainDB: gainDB,
			Width: band.Width{Q: q}, Family: band.FamilyButterworth, Order: order / 2,
		})
	case "lowshelf":
		return shelving.ButterworthLowShelf(sampleRate, freqHz, gainDB, order)
	case "highshelf":
		return shelving.ButterworthHighShelf(sampleRate, freqHz, gainDB, order)
	default:
		return nil, fmt.Errorf("parametric band: unknown type %q", kind)
	}
}
