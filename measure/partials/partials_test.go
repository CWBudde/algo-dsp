package partials

import (
	"errors"
	"math"
	"math/cmplx"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/window"
	algofft "github.com/cwbudde/algo-fft"
)

const (
	rate    = 48000
	padded  = 4 * rate
	spacing = float64(rate) / padded
)

func magnitude(t *testing.T, x []float64) []float64 {
	t.Helper()

	plan, err := algofft.NewPlanReal64(padded)
	if err != nil {
		t.Fatal(err)
	}

	in := make([]float64, padded)
	for i, w := range window.Generate(window.TypeTukey, len(x), window.WithAlpha(.1)) {
		in[i] = x[i] * w
	}

	bins := make([]complex128, padded/2+1)

	err = plan.Forward(bins, in)
	if err != nil {
		t.Fatal(err)
	}

	out := make([]float64, len(bins))
	peak := 0.0

	for i, b := range bins {
		out[i] = cmplx.Abs(b)
		peak = math.Max(peak, out[i])
	}

	for i := range out {
		out[i] /= peak
	}

	return out
}

func stringTone(hz []float64, decay float64) []float64 {
	x := make([]float64, rate)

	for k, f := range hz {
		if f >= rate/2 {
			break
		}

		for i := range x {
			t := float64(i) / rate
			x[i] += math.Sin(2*math.Pi*f*t+float64(k)) * math.Exp(-decay*t) / float64(k+1)
		}
	}

	return x
}

func TestEstimateTuning(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ nominal, cents, b float64 }{
		{27.5, -14, 3e-4},
		{110, 3.5, 9e-5},
		{261.6, -7.25, 4.2e-4},
		{659.3, 11, 7e-4},
	} {
		tone := stringTone(Series(c.nominal*math.Exp2(c.cents/1200), c.b, 20), 3)

		got, err := EstimateTuning(magnitude(t, tone), spacing, c.nominal)
		if err != nil {
			t.Fatalf("%v Hz: %v", c.nominal, err)
		}

		if math.Abs(got.Cents-c.cents) > .3 || math.Abs(got.Inharmonicity/c.b-1) > .03 {
			t.Errorf("%v Hz: got %+v, want %v cents and %v", c.nominal, got, c.cents, c.b)
		}
	}
}

func TestEstimateTuningIgnoresForeignPeak(t *testing.T) {
	t.Parallel()

	hz := Series(220, 2e-4, 16)
	hz[6] *= 1.0035 // a board mode next to the seventh partial

	got, err := EstimateTuning(magnitude(t, stringTone(hz, 3)), spacing, 220)
	if err != nil {
		t.Fatal(err)
	}

	if math.Abs(got.Cents) > .3 || math.Abs(got.Inharmonicity/2e-4-1) > .05 {
		t.Errorf("got %+v", got)
	}
}

func TestEstimateTuningRejectsSingleTone(t *testing.T) {
	t.Parallel()

	_, err := EstimateTuning(magnitude(t, stringTone([]float64{220}, 3)), spacing, 220)
	if !errors.Is(err, ErrNoFit) {
		t.Errorf("error %v, want ErrNoFit", err)
	}

	_, err = EstimateTuning(make([]float64, 1000), 1, 220)
	if !errors.Is(err, ErrNoFit) {
		t.Errorf("silence: error %v, want ErrNoFit", err)
	}
}

func TestEstimatePitch(t *testing.T) {
	t.Parallel()

	tone := stringTone([]float64{3520 * math.Exp2(20./1200)}, 10)

	got, err := EstimatePitch(magnitude(t, tone), spacing, 3520, 75)
	if err != nil || math.Abs(got-20) > .2 {
		t.Errorf("EstimatePitch = %v, %v", got, err)
	}

	_, err = EstimatePitch([]float64{1, 2, 3}, 1, 2, 75*12)
	if !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("error %v, want ErrInvalidArgument", err)
	}
}

func TestDemodulate(t *testing.T) {
	t.Parallel()

	const hz = 441.3

	x := make([]float64, rate)
	for i := range x {
		x[i] = .7 * math.Cos(2*math.Pi*hz*float64(i)/rate+.4)
	}

	centers := []int{9600, 12001, 40000}

	got, err := Demodulate(x, hz, rate, centers, window.Generate(window.TypeHann, 9600))
	if err != nil {
		t.Fatal(err)
	}

	for i, z := range got {
		if cmplx.Abs(z-cmplx.Rect(.7, .4)) > 1e-5 {
			t.Errorf("center %d: %v", centers[i], z)
		}
	}

	// Windows that reach beyond the signal see zeros.
	got, err = Demodulate(x, hz, rate, []int{-20000, 0, 80000}, window.Generate(window.TypeHann, 9600))
	if err != nil || got[0] != 0 || got[2] != 0 || cmplx.Abs(got[1]) > .5 {
		t.Errorf("edges: %v, %v", got, err)
	}

	_, err = Demodulate(x, hz, 0, centers, []float64{1})
	if !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("error %v, want ErrInvalidArgument", err)
	}
}

func TestSeries(t *testing.T) {
	t.Parallel()

	for i, f := range Series(100, 0, 4) {
		if f != 100*float64(i+1) {
			t.Errorf("harmonic partial %d at %v", i+1, f)
		}
	}

	if got := Series(100, 1e-3, 3); got[0] != 100 || !(got[2] > 300) {
		t.Errorf("stretched series %v", got)
	}
}
