package align

import (
	"errors"
	"math"
	"math/rand/v2"
	"testing"
)

const partsRate = 48000

var chordConfig = PartsConfig{Samples: 14400, Limit: 2880, Separation: 48}

// chordParts returns two seconds of three decaying notes with noisy attacks.
func chordParts() [][]float64 {
	rng := rand.New(rand.NewPCG(42, 1))
	parts := make([][]float64, 3)

	for i, f := range []float64{220, 261.63, 329.63} {
		parts[i] = make([]float64, 2*partsRate)
		for j := range parts[i] {
			t := float64(j) / partsRate
			tone := math.Sin(2*math.Pi*f*t) + 0.4*math.Sin(2*math.Pi*2.003*f*t)
			parts[i][j] = (tone + 0.25*rng.NormFloat64()*math.Exp(-15*t)) * math.Exp(-2*t)
		}
	}

	return parts
}

func mixParts(parts [][]float64, lags, gains []float64) []float64 {
	mix := make([]float64, len(parts[0]))

	for i, x := range parts {
		for j, v := range Shift(x, lags[i]) {
			mix[j] += gains[i] * v
		}
	}

	return mix
}

func fitChord(t *testing.T, mix []float64, parts [][]float64) []PartFit {
	t.Helper()

	fit, err := FitParts(mix, parts, chordConfig)
	if err != nil {
		t.Fatal(err)
	}

	return fit
}

func TestFitPartsRecoversDelaysAndGains(t *testing.T) {
	t.Parallel()

	parts := chordParts()
	lags, gains := []float64{-156.5, 0, 1751.25}, []float64{.63, 1.4, .94}

	for i, fit := range fitChord(t, mixParts(parts, lags, gains), parts) {
		if math.Abs(fit.Lag-lags[i]) > 1e-4 || math.Abs(fit.Gain-gains[i]) > 1e-5 || fit.AtLimit {
			t.Errorf("part %d: %+v, want lag %v and gain %v", i, fit, lags[i], gains[i])
		}
	}
}

func TestFitPartsIgnoresSamplesAfterWindow(t *testing.T) {
	t.Parallel()

	parts := chordParts()
	mix := mixParts(parts, []float64{0, 0, 0}, []float64{1, 1, 1})

	for i := partsRate / 3; i < len(mix); i++ {
		mix[i] *= .5
	}

	for i, fit := range fitChord(t, mix, parts) {
		if math.Abs(fit.Lag) > 1e-4 || math.Abs(fit.Gain-1) > 1e-5 {
			t.Errorf("part %d: %+v, want the unchanged part", i, fit)
		}
	}
}

func TestFitPartsFlagsAmbiguousLags(t *testing.T) {
	t.Parallel()

	parts := make([][]float64, 3)

	for i, f := range []float64{200, 300, 400} {
		parts[i] = make([]float64, 2*partsRate)
		for j := range parts[i] {
			parts[i][j] = math.Sin(2 * math.Pi * f * float64(j) / partsRate)
		}
	}

	for i, fit := range fitChord(t, mixParts(parts, make([]float64, 3), []float64{1, 1, 1}), parts) {
		if fit.Margin > 1e-6 {
			t.Errorf("part %d: margin %v of a periodic tone", i, fit.Margin)
		}
	}
}

func TestFitPartsFlagsLagAtLimit(t *testing.T) {
	t.Parallel()

	parts := chordParts()
	fit := fitChord(t, mixParts(parts, []float64{2880, 0, 0}, []float64{1, 1, 1}), parts)

	if !fit[0].AtLimit || math.Abs(fit[0].Lag-2880) > 1e-4 || fit[1].AtLimit {
		t.Errorf("unexpected fits %+v", fit)
	}
}

func TestFitPartsDropsInvertedPart(t *testing.T) {
	t.Parallel()

	parts := chordParts()
	mix := mixParts(parts[:2], []float64{0, 0}, []float64{1, 1})
	// A constant only correlates negatively with a negative constant.
	offset := make([]float64, len(mix))

	for i := range mix {
		mix[i] -= .1
		offset[i] = 1
	}

	fit := fitChord(t, mix, [][]float64{parts[0], parts[1], offset})
	if fit[2].Gain != 0 || fit[2].Margin != 0 {
		t.Errorf("inverted part has %+v", fit[2])
	}
}

func TestDelayFitterSilence(t *testing.T) {
	t.Parallel()

	f, err := NewDelayFitter(make([]float64, 100), 50, 10)
	if err != nil {
		t.Fatal(err)
	}

	target := make([]float64, 50)
	target[3] = 1

	got, err := f.Fit(target, 1)
	if err != nil || got != (Delay{}) {
		t.Errorf("Fit = %+v, %v", got, err)
	}
}

func TestShift(t *testing.T) {
	t.Parallel()

	x := []float64{1, 2, 3, 4}

	for _, c := range []struct {
		lag  float64
		want []float64
	}{
		{0, x},
		{1, []float64{0, 1, 2, 3}},
		{-1, []float64{2, 3, 4, 0}},
		{.25, []float64{.75, 1.75, 2.75, 3.75}},
		{-.5, []float64{1.5, 2.5, 3.5, 2}},
		{9, make([]float64, 4)},
		{-9, make([]float64, 4)},
	} {
		for i, v := range Shift(x, c.lag) {
			if v != c.want[i] {
				t.Errorf("Shift(%v)[%d] = %v, want %v", c.lag, i, v, c.want[i])
			}
		}
	}
}

func TestPartsRejectInvalidInput(t *testing.T) {
	t.Parallel()

	x := make([]float64, 10)

	for name, run := range map[string]func() error{
		"window":  func() error { _, err := NewDelayFitter(x, 0, 1); return err },
		"limit":   func() error { _, err := NewDelayFitter(x, 5, -1); return err },
		"NaN":     func() error { _, err := NewDelayFitter([]float64{math.NaN()}, 5, 1); return err },
		"parts":   func() error { _, err := FitParts(x, nil, PartsConfig{5, 1, 1}); return err },
		"mix":     func() error { _, err := FitParts(x, [][]float64{x}, PartsConfig{11, 1, 1}); return err },
		"samples": func() error { _, err := FitParts(x, [][]float64{x}, PartsConfig{-1, 1, 1}); return err },
		"target": func() error {
			f, err := NewDelayFitter(x, 5, 1)
			if err != nil {
				return err
			}

			_, err = f.Fit(x, 1)

			return err
		},
	} {
		if err := run(); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s: error %v, want ErrInvalidArgument", name, err)
		}
	}
}
