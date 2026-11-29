package band

import (
	"math"
	"testing"
)

// TestDesignPeak_PlateauAnchor checks both placements of GainDB on an
// even-order rippled plateau: AnchorCenter puts it at FreqHz and lets the
// plateau overshoot by the ripple, AnchorPeak caps the plateau at GainDB and
// leaves FreqHz one ripple short.
func TestDesignPeak_PlateauAnchor(t *testing.T) {
	const (
		sampleRate = 48000.0
		f0         = 1000.0
		ripple     = 0.5
	)

	for _, family := range []Family{FamilyChebyshev1, FamilyElliptic} {
		for _, order := range []int{2, 4, 6, 8} {
			for _, gain := range []float64{12, -12, 3, -3} {
				sign := math.Copysign(1, gain)

				for _, anchor := range []PlateauAnchor{AnchorCenter, AnchorPeak} {
					spec := PeakSpec{
						SampleRate: sampleRate, FreqHz: f0, GainDB: gain,
						Width: Width{Hz: 500}, Family: family, Order: order,
						PlateauRippleDB: ripple, FloorRippleDB: 0.1, Plateau: anchor,
					}

					sections, err := DesignPeak(spec)
					if err != nil {
						t.Fatalf("%s N=%d %+g dB anchor %d: %v", family, order, gain, anchor, err)
					}

					if len(sections) != order {
						t.Fatalf("%s N=%d: got %d sections", family, order, len(sections))
					}

					assertStable(t, sections)

					// Extreme of the response in the direction of the gain.
					extreme := 0.0

					for f := 20.0; f < sampleRate/2; f *= 1.0005 {
						if db := sign * cascadeMagnitudeDB(sections, f, sampleRate); db > extreme {
							extreme = db
						}
					}

					center := sign * cascadeMagnitudeDB(sections, f0, sampleRate)
					wantCenter, wantExtreme := math.Abs(gain), math.Abs(gain)+ripple

					if anchor == AnchorPeak {
						wantCenter, wantExtreme = math.Abs(gain)-ripple, math.Abs(gain)
					}

					if !absEqual(center, wantCenter, 1e-9) {
						t.Errorf("%s N=%d %+g dB anchor %d: centre %.12g dB, want %.12g", family, order, gain, anchor, center, wantCenter)
					}

					if extreme > wantExtreme+1e-9 || extreme < wantExtreme-1e-4 {
						t.Errorf("%s N=%d %+g dB anchor %d: extreme %.12g dB, want %.12g", family, order, gain, anchor, extreme, wantExtreme)
					}

					// The midpoint width is measured relative to GainDB under
					// both anchors.
					level := math.Pow(10, gain/40)
					if width := measuredWidth(sections, f0, sampleRate, level); !relEqual(width, 500, 1e-6) {
						t.Errorf("%s N=%d %+g dB anchor %d: midpoint width %.9g Hz, want 500", family, order, gain, anchor, width)
					}
				}
			}
		}
	}
}

// TestDesignPeak_PlateauAnchorNoEffect checks that the anchor changes nothing
// where the plateau extreme already lies at FreqHz: odd orders and the
// families without plateau ripple.
func TestDesignPeak_PlateauAnchorNoEffect(t *testing.T) {
	cases := []struct {
		family Family
		order  int
	}{
		{FamilyChebyshev1, 3},
		{FamilyChebyshev1, 7},
		{FamilyElliptic, 5},
		{FamilyButterworth, 4},
		{FamilyButterworth, 5},
		{FamilyChebyshev2, 4},
		{FamilyChebyshev2, 5},
	}

	for _, tc := range cases {
		spec := PeakSpec{
			SampleRate: 48000, FreqHz: 1000, GainDB: 9,
			Width: Width{Q: 2}, Family: tc.family, Order: tc.order, PlateauRippleDB: 0.5,
		}

		want, err := DesignPeak(spec)
		if err != nil {
			t.Fatal(err)
		}

		spec.Plateau = AnchorPeak

		got, err := DesignPeak(spec)
		if err != nil {
			t.Fatal(err)
		}

		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s N=%d: section %d differs between anchors", tc.family, tc.order, i)
			}
		}
	}
}

func TestDesignPeak_PlateauAnchorInvalid(t *testing.T) {
	_, err := DesignPeak(PeakSpec{
		SampleRate: 48000, FreqHz: 1000, GainDB: 6,
		Width: Width{Q: 1}, Family: FamilyChebyshev1, Order: 4, Plateau: AnchorPeak + 1,
	})
	if err == nil {
		t.Fatal("expected an error for an unknown plateau anchor")
	}
}
