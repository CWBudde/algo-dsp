package band_test

import (
	"fmt"
	"math"
	"math/cmplx"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/design"
	"github.com/cwbudde/algo-dsp/dsp/filter/design/band"
)

// A first-order Butterworth peak at the midpoint level with Width.Q is the
// RBJ peaking biquad: tan(Δw/2) = sin(w0)/(2Q) gives β = α/A.
//
// The coefficients agree to 1e-12 except where the biquad is so
// ill-conditioned at f0 (31.5 Hz with Q = 30) that a few ulps in any
// coefficient move |H(f0)| measurably: DesignPeak scales the numerator so
// that its own stored coefficients hit GainDB exactly at f0, the RBJ formula
// does not. The tolerance therefore grows with the evaluation condition
// number at f0.
func TestDesignPeakFirstOrderMatchesRBJ(t *testing.T) {
	for _, sr := range []float64{44100, 48000, 192000} {
		for _, f0 := range []float64{31.5, 1000, 0.45 * sr} {
			for _, q := range []float64{0.1, 0.707, 4, 30} {
				for _, gain := range []float64{-24, -3, 0.5, 12} {
					sections, err := band.DesignPeak(band.PeakSpec{
						SampleRate: sr, FreqHz: f0, GainDB: gain,
						Width: band.Width{Q: q}, Order: 1,
					})
					if err != nil {
						t.Fatal(err)
					}

					got, want := sections[0], design.Peak(f0, gain, q, sr)
					tol := 1e-12 + 64*2.2e-16*conditionAt(want.B0, want.B1, want.B2, 2*math.Pi*f0/sr) +
						64*2.2e-16*conditionAt(1, want.A1, want.A2, 2*math.Pi*f0/sr)

					for _, pair := range [][2]float64{
						{got.B0, want.B0}, {got.B1, want.B1}, {got.B2, want.B2}, {got.A1, want.A1}, {got.A2, want.A2},
					} {
						if math.Abs(pair[0]-pair[1]) > tol {
							t.Fatalf("sr=%g f0=%g Q=%g %g dB: %+v, RBJ %+v", sr, f0, q, gain, got, want)
						}
					}
				}
			}
		}
	}
}

// conditionAt returns Σ|c_i| / |c0 + c1·z⁻¹ + c2·z⁻²| at z = e^{jw}, evaluated
// without cancellation near z = 1.
func conditionAt(c0, c1, c2, w float64) float64 {
	sh := math.Sin(w / 2)
	u := complex(-2*sh*sh, -math.Sin(w))
	p := complex((c0+c1)+c2, 0) + complex(c1+2*c2, 0)*u + complex(c2, 0)*u*u

	return (math.Abs(c0) + math.Abs(c1) + math.Abs(c2)) / cmplx.Abs(p)
}

func ExampleDesignPeak() {
	sections, err := band.DesignPeak(band.PeakSpec{
		SampleRate: 48000,
		FreqHz:     1000,
		GainDB:     6,
		Width:      band.Width{Octaves: 1}, // measured at the midpoint, +3 dB
		Family:     band.FamilyElliptic,
		Order:      5,
	})
	if err != nil {
		panic(err)
	}

	fmt.Println(len(sections))
	// Output: 5
}
