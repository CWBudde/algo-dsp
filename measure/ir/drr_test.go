package ir

import (
	"errors"
	"math"
	"math/rand/v2"
	"testing"
)

// Criterion (c): DRR from known direct and tail energies.
func TestDRRConstructed(t *testing.T) {
	t.Parallel()

	const (
		fs      = 48000.0
		onset   = 480 // 10 ms pre-delay
		winMs   = DefaultDRRWindowMs
		t60     = 0.6
		lengthS = 1.0
	)

	win := int(math.Round(winMs * 1e-3 * fs)) // 120 samples

	for _, tailGain := range []float64{0.01, 0.05, 0.2} {
		rng := rand.New(rand.NewPCG(42, uint64(tailGain*1000)))
		h := make([]float64, int(lengthS*fs))

		// Pre-delay noise far below the direct sound. DRR ignores
		// everything before the direct window.
		for i := range onset - win - 1 {
			h[i] = 1e-4 * rng.NormFloat64()
		}

		// Direct sound: a short, three-sample band-limited pulse around
		// the onset, entirely inside the ±2.5 ms window.
		h[onset-1], h[onset], h[onset+1] = 0.3, 1.0, -0.2
		direct := 0.3*0.3 + 1.0 + 0.2*0.2

		// Reverberant tail: starts after the direct window, so its energy
		// is entirely "reverberant" by the documented split.
		k := 3 * math.Ln10 / t60

		var tail float64

		for i := onset + win + 1; i < len(h); i++ {
			tt := float64(i-onset) / fs
			v := tailGain * rng.NormFloat64() * math.Exp(-k*tt)
			h[i] = v
			tail += v * v
		}

		want := 10 * math.Log10(direct/tail)

		got, err := NewAnalyzer(fs).DRR(h, winMs)
		if err != nil {
			t.Fatal(err)
		}

		// Both sides sum the same float64 samples; only summation order
		// differs, so 1e-9 dB is ample.
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("tailGain=%g: DRR = %.12f dB, want %.12f dB", tailGain, got, want)
		}
	}
}

// Energy in the window around the peak, including early-arriving tail, counts
// as direct; energy after it counts as reverberant.
func TestDRRWindowSplit(t *testing.T) {
	t.Parallel()

	const fs = 1000.0 // 1 sample per ms, so the window maths is easy to read

	h := make([]float64, 100)
	h[10] = 2   // peak
	h[8] = 1    // inside the ±2 ms window
	h[12] = 1   // inside
	h[13] = 1.5 // just outside (reverberant)
	h[50] = 0.5 // reverberant
	h[2] = 0.1  // before the window: ignored

	got, err := NewAnalyzer(fs).DRR(h, 2)
	if err != nil {
		t.Fatal(err)
	}

	want := 10 * math.Log10((4.0+1+1)/(2.25+0.25))
	if math.Abs(got-want) > 1e-12 {
		t.Errorf("DRR = %.6f, want %.6f", got, want)
	}
}

func TestDRREdgeCases(t *testing.T) {
	t.Parallel()

	a := NewAnalyzer(48000)

	if _, err := a.DRR(nil, 2.5); !errors.Is(err, ErrEmptyIR) {
		t.Errorf("nil: %v", err)
	}

	if _, err := (&Analyzer{}).DRR([]float64{1}, 2.5); !errors.Is(err, ErrInvalidSampleRate) {
		t.Errorf("fs=0: %v", err)
	}

	for _, w := range []float64{0, -1, math.NaN()} {
		if _, err := a.DRR([]float64{1}, w); !errors.Is(err, ErrInvalidTime) {
			t.Errorf("window %g: %v", w, err)
		}
	}

	if _, err := a.DRR(make([]float64, 10), 2.5); !errors.Is(err, ErrNoEnergy) {
		t.Errorf("silence: %v", err)
	}

	got, err := a.DRR([]float64{0, 1, 0, 0}, 2.5)
	if err != nil || !math.IsInf(got, 1) {
		t.Errorf("pure impulse: DRR = %v, %v; want +Inf, nil", got, err)
	}
}

// A finite window longer than the IR covers all of it: no reverberant part,
// +Inf, however large the window (the sample count must not overflow int).
func TestDRRHugeWindow(t *testing.T) {
	t.Parallel()

	a := NewAnalyzer(48000)
	h := []float64{0, 1, 0.5, 0.25}

	for _, w := range []float64{1e6, 1e300, math.MaxFloat64} {
		got, err := a.DRR(h, w)
		if err != nil || !math.IsInf(got, 1) {
			t.Errorf("DRR(window %g ms) = %v, %v; want +Inf, nil", w, got, err)
		}
	}
}
