package shelving

import (
	"math"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// TestShelves_MaxGain checks every family at the gain limit. MaxGainDB covers
// the largest step a ±48 dB graphic equalizer can ask for between two bands.
func TestShelves_MaxGain(t *testing.T) {
	type designer func(sampleRate, freqHz, gainDB float64, order int) ([]biquad.Coefficients, error)

	families := map[string]designer{
		"butterworth-low":  ButterworthLowShelf,
		"butterworth-high": ButterworthHighShelf,
		"chebyshev1-low": func(sr, f, g float64, n int) ([]biquad.Coefficients, error) {
			return Chebyshev1LowShelf(sr, f, g, 0.5, n)
		},
		"chebyshev2-high": func(sr, f, g float64, n int) ([]biquad.Coefficients, error) {
			return Chebyshev2HighShelf(sr, f, g, 0.5, n)
		},
		"elliptic-low": func(sr, f, g float64, n int) ([]biquad.Coefficients, error) {
			return EllipticLowShelf(sr, f, g, 0.5, n)
		},
	}

	points := []struct{ sampleRate, freq float64 }{{48000, 1000}, {192000, 20}, {44100, 18000}}

	for name, design := range families {
		for _, p := range points {
			for _, order := range []int{1, 2, 3, 8, 16, MaxOrder} {
				for _, gain := range []float64{MaxGainDB, -MaxGainDB} {
					sections, err := design(p.sampleRate, p.freq, gain, order)
					if err != nil {
						t.Fatalf("%s fs=%g f=%g N=%d %+g dB: %v", name, p.sampleRate, p.freq, order, gain, err)
					}

					allPolesStable(t, sections)

					// The elliptic designer trades accuracy for stability at
					// high orders; everything else hits the midpoint closely.
					tol := math.Max(anchorTol(sections, p.freq, p.sampleRate), 1e-6)
					if name == "elliptic-low" && order > 8 {
						tol = 0.05
					}

					if db := cascadeMagnitudeDB(sections, p.freq, p.sampleRate); !absClose(db, gain/2, tol) {
						t.Errorf("%s fs=%g f=%g N=%d %+g dB: %.9g dB at fc, want %g (tol %g)",
							name, p.sampleRate, p.freq, order, gain, db, gain/2, tol)
					}
				}
			}
		}
	}

	if _, err := ButterworthLowShelf(48000, 1000, math.Nextafter(MaxGainDB, 200), 2); err == nil {
		t.Error("gain above MaxGainDB accepted")
	}
}
