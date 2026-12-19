package modal

import (
	"errors"
	"math"
	"slices"
	"testing"
)

// strike renders modes of one layer at the given rate.
func strike(modes []Pole, layer, sampleRate int, seconds float64) []float64 {
	out := make([]float64, int(seconds*float64(sampleRate)))
	for i := range out {
		t := float64(i) / float64(sampleRate)
		for _, p := range modes {
			sin, cos := math.Sincos(2 * math.Pi * p.Hz * t)
			out[i] += math.Exp(-p.Rate*t) * (p.X[layer]*cos - p.Y[layer]*sin)
		}
	}

	return out
}

func TestFitSharesPolesAcrossLayers(t *testing.T) {
	want := []Pole{
		{Hz: 261.63, Rate: .9, X: []float64{1, .5}, Y: []float64{.3, -.6}},
		{Hz: 524.9, Rate: 2.2, X: []float64{.4, .7}, Y: []float64{-.5, .1}},
		{Hz: 2731, Rate: 24, X: []float64{.2, .5}, Y: []float64{.2, .3}},
	}

	for _, sampleRate := range []int{32000, 44100, 48000, 96000} {
		layers := [][]float64{strike(want, 0, sampleRate, 1.5), strike(want, 1, sampleRate, 1.5)}

		got, err := Fit(layers, Options{SampleRate: sampleRate, Modes: len(want), Passes: 8})
		if err != nil {
			t.Fatal(err)
		}

		slices.SortFunc(got, func(a, b Pole) int { return int(a.Hz - b.Hz) })

		for i, p := range got {
			if math.Abs(p.Hz-want[i].Hz) > .01 || math.Abs(p.Rate/want[i].Rate-1) > .01 {
				t.Errorf("%d Hz: mode %d is %.4f Hz, %.4f/s, want %.4f Hz, %.4f/s",
					sampleRate, i, p.Hz, p.Rate, want[i].Hz, want[i].Rate)
			}
		}

		// Level normalization scales each layer, so compare amplitude ratios.
		for l := range layers {
			ratio := math.Hypot(got[1].X[l], got[1].Y[l]) / math.Hypot(got[0].X[l], got[0].Y[l])

			wantRatio := math.Hypot(want[1].X[l], want[1].Y[l]) / math.Hypot(want[0].X[l], want[0].Y[l])
			if math.Abs(ratio/wantRatio-1) > .01 {
				t.Errorf("%d Hz: layer %d amplitude ratio %.4f, want %.4f", sampleRate, l, ratio, wantRatio)
			}
		}
	}
}

func TestFitAttack(t *testing.T) {
	const attack = .03

	x := strike([]Pole{{Hz: 700, Rate: 20, X: []float64{1}, Y: []float64{.5}}}, 0, 48000, .5)

	for i := range int(attack * 48000) {
		u := float64(i+1) / (attack * 48000)
		x[i] *= u * u * u * (4 - 3*u + 14*u*u*(1-u)*(1-u))
	}

	got, err := Fit([][]float64{x}, Options{SampleRate: 48000, Modes: 1, Passes: 8, Attack: attack})
	if err != nil {
		t.Fatal(err)
	}

	if math.Abs(got[0].Hz-700) > .01 || math.Abs(got[0].Rate-20) > .05 {
		t.Fatalf("got %+v", got[0])
	}
}

func TestFitIsDeterministic(t *testing.T) {
	x := strike([]Pole{{Hz: 300, Rate: 2, X: []float64{1}, Y: []float64{0}}, {Hz: 910, Rate: 5, X: []float64{.5}, Y: []float64{.2}}}, 0, 48000, 1)
	opts := Options{SampleRate: 48000, Modes: 4, Passes: 2}

	a, errA := Fit([][]float64{x}, opts)
	b, errB := Fit([][]float64{x}, opts)

	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}

	for i := range a {
		if a[i].Hz != b[i].Hz || a[i].Rate != b[i].Rate || a[i].X[0] != b[i].X[0] || a[i].Y[0] != b[i].Y[0] {
			t.Fatalf("mode %d differs: %+v, %+v", i, a[i], b[i])
		}
	}
}

func TestExtendKeepsSeed(t *testing.T) {
	modes := []Pole{{Hz: 220, Rate: 1.5, X: []float64{1}, Y: []float64{0}}, {Hz: 1370, Rate: 6, X: []float64{.4}, Y: []float64{.1}}}
	x := strike(modes, 0, 48000, 1)

	seed, err := Fit([][]float64{x}, Options{SampleRate: 48000, Modes: 1})
	if err != nil {
		t.Fatal(err)
	}

	got, err := Extend(x, seed, Options{SampleRate: 48000, Modes: 2, MinHz: 40})
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 2 || got[0].Hz != seed[0].Hz || got[0].Rate != seed[0].Rate || math.Abs(got[1].Hz-1370) > 1 {
		t.Fatalf("got %+v from seed %+v", got, seed)
	}
}

func TestInvalidArguments(t *testing.T) {
	x := strike([]Pole{{Hz: 300, Rate: 2, X: []float64{1}, Y: []float64{0}}}, 0, 48000, 1)
	ok := Options{SampleRate: 48000, Modes: 1}
	bad := slices.Clone(x)
	bad[100] = math.NaN()

	for name, test := range map[string]struct {
		layers [][]float64
		change func(*Options)
	}{
		"no layers":     {nil, func(*Options) {}},
		"no rate":       {[][]float64{x}, func(o *Options) { o.SampleRate = 0 }},
		"low rate":      {[][]float64{x}, func(o *Options) { o.SampleRate = 100 }},
		"attack":        {[][]float64{x}, func(o *Options) { o.Attack = 2 }},
		"no modes":      {[][]float64{x}, func(o *Options) { o.Modes = 0 }},
		"passes":        {[][]float64{x}, func(o *Options) { o.Passes = -1 }},
		"short":         {[][]float64{x}, func(o *Options) { o.Duration = .1 }},
		"endless":       {[][]float64{x}, func(o *Options) { o.Duration = math.Inf(1) }},
		"NaN duration":  {[][]float64{x}, func(o *Options) { o.Duration = math.NaN() }},
		"high floor":    {[][]float64{x}, func(o *Options) { o.MinHz = MaxHz }},
		"silent layer":  {[][]float64{x, make([]float64, len(x))}, func(*Options) {}},
		"invalid layer": {[][]float64{bad}, func(*Options) {}},
	} {
		opts := ok
		test.change(&opts)

		if _, err := Fit(test.layers, opts); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s: got error %v", name, err)
		}
	}

	if _, err := Extend(x, []Pole{{Hz: 300, Rate: 2}}, Options{SampleRate: 48000, Modes: 2}); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("seed without amplitudes: got error %v", err)
	}

	if _, err := Extend(x, make([]Pole, 2), Options{SampleRate: 48000, Modes: 2}); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("nothing to add: got error %v", err)
	}
}

func BenchmarkFit(b *testing.B) {
	x := strike([]Pole{{Hz: 300, Rate: 2, X: []float64{1}, Y: []float64{0}}, {Hz: 910, Rate: 5, X: []float64{.5}, Y: []float64{.2}}}, 0, 48000, 1)

	b.ReportAllocs()

	for b.Loop() {
		if _, err := Fit([][]float64{x}, Options{SampleRate: 48000, Modes: 2, Passes: 1}); err != nil {
			b.Fatal(err)
		}
	}
}

// The first 200 ms set the level, also of a layer that ends earlier. Samples
// after the fitted time do not matter.
func TestLayerPreparation(t *testing.T) {
	const opening = 48000 / 5

	s := solver{layers: 2, sr: 48000}

	long := append(make([]float64, opening-1), -2, math.NaN())
	if err := s.initialize([][]float64{{1}, long}, opening, 768); err != nil {
		t.Fatal(err)
	}

	if len(s.residual) != 2*opening {
		t.Fatal("unexpected duration")
	}

	for i, x := range s.residual {
		want := 0.

		switch i {
		case 0:
			want = math.Sqrt(opening)
		case len(s.residual) - 1:
			want = -(1 + float64(opening-1)/48000) * math.Sqrt(opening)
		}

		if x != want {
			t.Fatalf("residual %d: got %g, want %g", i, x, want)
		}
	}
}
