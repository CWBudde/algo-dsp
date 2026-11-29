package pass

import (
	"encoding/json"
	"fmt"
	"math"
	"math/cmplx"
	"os"
	"sync"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// scipyRefs mirrors testdata/scipy_refs.json, generated offline by
// testdata/gen_scipy_refs.py. No Python runs at test time.
type scipyRefs struct {
	Scipy string `json:"scipy"`
	Cases []struct {
		Family string      `json:"family"`
		Btype  string      `json:"btype"`
		Order  int         `json:"order"`
		Fc     float64     `json:"fc"`
		Rp     float64     `json:"rp"`
		Rs     float64     `json:"rs"`
		Fs     float64     `json:"fs"`
		SOS    [][]float64 `json:"sos"`
	} `json:"cases"`
	BesselPoles []struct {
		Order int       `json:"order"`
		Re    []float64 `json:"re"`
		Im    []float64 `json:"im"`
	} `json:"bessel_poles"`
}

var loadScipyRefs = sync.OnceValues(func() (*scipyRefs, error) {
	raw, err := os.ReadFile("testdata/scipy_refs.json")
	if err != nil {
		return nil, err
	}

	var refs scipyRefs
	if err := json.Unmarshal(raw, &refs); err != nil {
		return nil, err
	}

	return &refs, nil
})

func mustScipyRefs(t *testing.T) *scipyRefs {
	t.Helper()

	refs, err := loadScipyRefs()
	if err != nil {
		t.Fatalf("load scipy references: %v", err)
	}

	return refs
}

func sosToCoefficients(sos [][]float64) []biquad.Coefficients {
	out := make([]biquad.Coefficients, len(sos))
	for i, row := range sos {
		// scipy rows are [b0 b1 b2 a0 a1 a2] with a0 = 1.
		out[i] = biquad.Coefficients{
			B0: row[0] / row[3], B1: row[1] / row[3], B2: row[2] / row[3],
			A1: row[4] / row[3], A2: row[5] / row[3],
		}
	}

	return out
}

// TestScipyReferenceResponses compares the complex frequency response of
// every design with scipy's on a log grid from 1 Hz to just below Nyquist.
// Section order and gain distribution differ from scipy by design, so the
// responses are compared, not the coefficients.
func TestScipyReferenceResponses(t *testing.T) {
	refs := mustScipyRefs(t)

	const relTol = 1e-10

	worst := 0.0

	for _, c := range refs.Cases {
		name := fmt.Sprintf("%s/%s/N%d/fc%g/rp%g/rs%g", c.Family, c.Btype, c.Order, c.Fc, c.Rp, c.Rs)
		hp := c.Btype == "highpass"

		var (
			got []biquad.Coefficients
			err error
		)

		switch c.Family {
		case "cheby1":
			if hp {
				got, err = Chebyshev1HP(c.Fc, c.Order, c.Rp, c.Fs)
			} else {
				got, err = Chebyshev1LP(c.Fc, c.Order, c.Rp, c.Fs)
			}
		case "cheby2":
			if hp {
				got, err = Chebyshev2HP(c.Fc, c.Order, c.Rs, c.Fs)
			} else {
				got, err = Chebyshev2LP(c.Fc, c.Order, c.Rs, c.Fs)
			}
		case "ellip":
			if hp {
				got, err = EllipticHP(c.Fc, c.Order, c.Rp, c.Rs, c.Fs)
			} else {
				got, err = EllipticLP(c.Fc, c.Order, c.Rp, c.Rs, c.Fs)
			}
		case "bessel":
			if hp {
				got, err = BesselHP(c.Fc, c.Order, c.Fs)
			} else {
				got, err = BesselLP(c.Fc, c.Order, c.Fs)
			}
		default:
			t.Fatalf("%s: unknown family", name)
		}

		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}

		if len(got) != len(c.SOS) {
			t.Errorf("%s: %d sections, scipy has %d", name, len(got), len(c.SOS))
		}

		want := sosToCoefficients(c.SOS)

		for i := 0; i <= 400; i++ {
			f := math.Pow(10, math.Log10(c.Fs/2*0.999)*float64(i)/400)
			hg := cascadeResponse(got, f, c.Fs)
			hw := cascadeResponse(want, f, c.Fs)

			// Relative error where |H| >= -40 dB, absolute error (scaled by
			// 1e-2) below. Near a transmission zero the relative error of
			// either design grows without bound: rounding the zero angle w0
			// of a low-frequency section by 1e-16 already moves |H| by 1e-9
			// relative a few Hz from the zero.
			e := cmplx.Abs(hg-hw) / math.Max(cmplx.Abs(hw), 1e-2)
			worst = math.Max(worst, e)

			// At fc = 100 Hz the poles sit so close to z = 1 that rounding the
			// biquad coefficients limits both designs: checked against the
			// exact response (the analog prototype at the warped frequency),
			// Cheby2 N=2 As=60 at 1 Hz is off by 1.2e-10 here and 4.3e-10 in
			// scipy. Allow 1e-9 there.
			limit := relTol
			if c.Fc < 1000 {
				limit = 1e-9
			}

			if e > limit {
				t.Errorf("%s: f=%.6g Hz relative error %.3g (got %v, scipy %v)", name, f, e, hg, hw)
				break
			}
		}
	}

	t.Logf("%d scipy %s cases, worst relative response error %.3g", len(refs.Cases), refs.Scipy, worst)
}
