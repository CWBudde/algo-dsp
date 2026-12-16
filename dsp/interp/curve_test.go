package interp

import (
	"errors"
	"math"
	"testing"
)

func checkCurve(t *testing.T, c *Curve, at, want []float64) {
	t.Helper()

	for i, x := range at {
		if got := c.At(x); math.Abs(got-want[i]) > 1e-12*math.Max(1, math.Abs(want[i])) {
			t.Errorf("At(%v) = %v, want %v", x, got, want[i])
		}
	}
}

// The expected values come from SciPy 1.18.
func TestCurvesMatchSciPy(t *testing.T) {
	t.Parallel()

	at := []float64{32, 40, 60.5, 80, 100, 127, 10, 140}

	for _, c := range []struct{ y, want []float64 }{
		{[]float64{-30, -21.5, -20}, []float64{
			-30, -28.039029524480945, -23.76165002035793, -21.5,
			-20.560221553548182, -20, -35.517025658965146, -20.1601034872159,
		}},
		{[]float64{1, 3, 2.5}, []float64{
			1, 1.5264505827215795, 2.598244005568484, 3,
			2.9614728913631856, 2.5, -0.5404718346916347, 1.9597680668060065,
		}},
	} {
		curve, err := NewPCHIP([]float64{32, 80, 127}, c.y)
		if err != nil {
			t.Fatal(err)
		}

		checkCurve(t, curve, at, c.want)
	}

	x, y := []float64{0, 1, 2.5, 4, 7}, []float64{0, 2, 1, 1.5, -1}

	curve, err := NewPCHIP(x, y)
	if err != nil {
		t.Fatal(err)
	}

	checkCurve(t, curve, []float64{.3, 1.7, 3, 5, 6.9}, []float64{
		0.8828, 1.549925925925926, 1.1296296296296298, 1.2098765432098766, -0.8413024691358031,
	})

	curve, err = NewNaturalSpline(x, y)
	if err != nil {
		t.Fatal(err)
	}

	checkCurve(t, curve, []float64{.3, 1.7, 3, 5, 6.9, 8}, []float64{
		0.7764198113207548, 1.779150244584207, 0.9813067784765896,
		1.3078266946191475, -0.8590263801537397, -2.3462613556953187,
	})
}

func TestCurvesWithTwoKnotsAreLinear(t *testing.T) {
	t.Parallel()

	for _, build := range []func(x, y []float64) (*Curve, error){NewPCHIP, NewNaturalSpline} {
		c, err := build([]float64{1, 3}, []float64{2, 6})
		if err != nil {
			t.Fatal(err)
		}

		checkCurve(t, c, []float64{0, 1, 2.5, 3, 4}, []float64{0, 2, 5, 6, 8})
	}
}

func TestCurvesRejectInvalidKnots(t *testing.T) {
	t.Parallel()

	for _, c := range [][2][]float64{
		{{1}, {1}},
		{{1, 2}, {1}},
		{{1, 1}, {1, 2}},
		{{2, 1}, {1, 2}},
		{{1, 2}, {1, math.NaN()}},
		{{1, math.Inf(1)}, {1, 2}},
	} {
		for _, build := range []func(x, y []float64) (*Curve, error){NewPCHIP, NewNaturalSpline} {
			if _, err := build(c[0], c[1]); !errors.Is(err, ErrInvalidKnots) {
				t.Errorf("%v: error %v, want ErrInvalidKnots", c, err)
			}
		}
	}
}
