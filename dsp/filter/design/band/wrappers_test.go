package band

import (
	"math"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

type bandDesigner func(sampleRate, f0Hz, bandwidthHz, gainDB float64, order int) ([]biquad.Coefficients, error)

var wrapperDesigners = []struct {
	name string
	fn   bandDesigner
}{
	{"Butterworth", ButterworthBand},
	{"Chebyshev1", Chebyshev1Band},
	{"Chebyshev2", Chebyshev2Band},
	{"Elliptic", EllipticBand},
}

// Every wrapper returns exactly N sections, reaches the requested gain at f0
// and accepts the gains that used to fail (+3 dB for Butterworth, |G| <= 0.1 dB
// for the equiripple families).
func TestWrappersGainSectionsAndSmallGains(t *testing.T) {
	for _, d := range wrapperDesigners {
		for _, order := range []int{4, 5, 8} {
			for _, gain := range []float64{-12, -3, -0.1, -0.05, -0.01, 0, 0.01, 0.05, 0.1, 3, 12} {
				sections, err := d.fn(testSR, 1000, 500, gain, order)
				if err != nil {
					t.Errorf("%s N=%d %+g dB: %v", d.name, order, gain, err)
					continue
				}

				if len(sections) != order {
					t.Errorf("%s N=%d %+g dB: %d sections, want %d", d.name, order, gain, len(sections), order)
				}

				assertStable(t, sections)

				if got, want := cascadeMagnitude(sections, 1000, testSR), db2Lin(gain); !relEqual(got, want, 1e-9) {
					t.Errorf("%s N=%d %+g dB: |H(f0)| = %.12g, want %.12g", d.name, order, gain, got, want)
				}
			}
		}
	}
}

// The wrappers keep their historical width level where it is well defined.
func TestWrappersWidthLevelConvention(t *testing.T) {
	const f0, bw, gain = 1000.0, 500.0, 12.0

	levels := map[string]float64{
		"Butterworth": gain - 3,
		"Chebyshev1":  gain - 0.1,
		"Chebyshev2":  0.1,
		"Elliptic":    gain - 0.05,
	}

	w0 := 2 * math.Pi * f0 / testSR
	w1, w2 := geometricEdges(w0, 2*math.Pi*bw/testSR)

	for _, d := range wrapperDesigners {
		for _, order := range []int{4, 6, 8} {
			for _, sign := range []float64{1, -1} {
				sections, err := d.fn(testSR, f0, bw, sign*gain, order)
				if err != nil {
					t.Fatalf("%s: %v", d.name, err)
				}

				want := db2Lin(sign * levels[d.name])

				for _, w := range []float64{w1, w2} {
					got := cascadeMagnitude(sections, w*testSR/(2*math.Pi), testSR)
					if !relEqual(got, want, 1e-9) {
						t.Errorf("%s N=%d %+g dB: edge |H| = %.12g dB, want %.12g dB",
							d.name, order, sign*gain, 20*math.Log10(got), sign*levels[d.name])
					}
				}
			}
		}
	}
}

// Butterworth's G-3 dB rule is ill defined near 3 dB; below 6 dB the wrapper
// uses the midpoint, so the half-gain width varies continuously through 3 dB.
func TestButterworthBandContinuousThroughThreeDB(t *testing.T) {
	var prev float64

	for i, gain := range []float64{2.9, 2.99, 3, 3.01, 3.1} {
		sections, err := ButterworthBand(testSR, 1000, 500, gain, 4)
		if err != nil {
			t.Fatalf("%g dB: %v", gain, err)
		}

		width := measuredWidth(sections, 1000, testSR, math.Sqrt(db2Lin(gain)))
		if i > 0 && math.Abs(width-prev) > 1e-6*prev {
			t.Errorf("%g dB: midpoint width %.9g Hz, previous %.9g Hz", gain, width, prev)
		}

		prev = width
	}
}

func TestWrappersRejectInvalidParams(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)

	for _, d := range wrapperDesigners {
		for _, tc := range []struct {
			sr, f0, bw, gain float64
			order            int
		}{
			{0, 1000, 500, 12, 4},
			{nan, 1000, 500, 12, 4},
			{testSR, -1, 500, 12, 4},
			{testSR, 24000, 500, 12, 4},
			{testSR, nan, 500, 12, 4},
			{testSR, 1000, 0, 12, 4},
			{testSR, 1000, 24000, 12, 4},
			{testSR, 1000, inf, 12, 4},
			{testSR, 1000, 500, nan, 4},
			{testSR, 1000, 500, inf, 4},
			{testSR, 1000, 500, 49, 4},
			{testSR, 1000, 500, 12, 0},
			{testSR, 1000, 500, 0, 0},
			{testSR, 1000, 500, 0, MaxOrder + 1},
		} {
			if _, err := d.fn(tc.sr, tc.f0, tc.bw, tc.gain, tc.order); err == nil {
				t.Errorf("%s accepted %+v", d.name, tc)
			}
		}
	}
}

// The old validation rejected bands whose arithmetic edges f0 ± bw/2 left
// (0, fs/2), although the bandpass transform fits any bandwidth below fs/2.
func TestWrappersAcceptWideBandsNearDC(t *testing.T) {
	for _, d := range wrapperDesigners {
		sections, err := d.fn(testSR, 100, 300, 12, 4)
		if err != nil {
			t.Errorf("%s: %v", d.name, err)
			continue
		}

		if got := cascadeMagnitude(sections, 100, testSR); !relEqual(got, db2Lin(12), 1e-9) {
			t.Errorf("%s: |H(f0)| = %g", d.name, got)
		}
	}
}

func TestButterworthPeakDigitalOrder(t *testing.T) {
	for _, order := range []int{2, 4, 6, 32} {
		for _, gain := range []float64{-48, -3, 0, 3, 48} {
			sections, err := ButterworthPeak(testSR, 1000, 500, gain, order)
			if err != nil {
				t.Fatalf("order %d gain %g: %v", order, gain, err)
			}

			if len(sections) != order/2 {
				t.Fatalf("order %d: %d sections", order, len(sections))
			}

			if got := cascadeMagnitude(sections, 1000, testSR); !relEqual(got, db2Lin(gain), 1e-9) {
				t.Fatalf("order %d gain %g: |H(f0)| = %g", order, gain, got)
			}
		}
	}

	for _, order := range []int{0, 1, 3, 34} {
		if _, err := ButterworthPeak(testSR, 1000, 500, 6, order); err == nil {
			t.Errorf("accepted digital order %d", order)
		}
	}
}
