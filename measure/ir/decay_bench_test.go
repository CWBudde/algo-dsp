package ir

import (
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/bank"
)

func BenchmarkLundeby(b *testing.B) {
	h := makeNoisyDecay(48000, 1.0, -50, noisyDuration(1.0, -50), 1)
	a := NewAnalyzer(48000)

	for b.Loop() {
		if _, err := a.Lundeby(h); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompensatedDecayTimes(b *testing.B) {
	h := makeNoisyDecay(48000, 1.0, -50, noisyDuration(1.0, -50), 1)
	a := NewAnalyzer(48000)

	for b.Loop() {
		if _, _, err := a.CompensatedDecayTimes(h, WithNoiseSubtraction()); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDRR(b *testing.B) {
	h := makeNoisyDecay(48000, 1.0, -50, 1.5, 1)
	a := NewAnalyzer(48000)

	for b.Loop() {
		if _, err := a.DRR(h, DefaultDRRWindowMs); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAnalyzeBandsOctave(b *testing.B) {
	h := makeNoisyDecay(48000, 1.0, -50, 1.5, 1)
	a := NewAnalyzer(48000)
	fb := bank.Octave(1, 48000, bank.WithFrequencyRange(63, 8000))

	for b.Loop() {
		if _, err := a.AnalyzeBands(h, fb); err != nil {
			b.Fatal(err)
		}
	}
}

// A 3 s response at 48 kHz: T60 1.2 s, noise 60 dB below the start.
func BenchmarkFitDecayOneSlope(b *testing.B) {
	h := makeNoisyDecay(48000, 1.2, -60, 3, 1)
	a := NewAnalyzer(48000)

	for b.Loop() {
		if _, err := a.FitDecay(h, 1); err != nil {
			b.Fatal(err)
		}
	}
}

// A 3 s response at 48 kHz: T60 0.4 and 1.6 s, the second term 12 dB below
// the first, noise 60 dB below the start.
func BenchmarkFitDecayTwoSlopes(b *testing.B) {
	h := makeTwoSlope(48000, 0.4, 1.6, 12, -60, 3, 1)
	a := NewAnalyzer(48000)

	for b.Loop() {
		if _, err := a.FitDecay(h, 2); err != nil {
			b.Fatal(err)
		}
	}
}
