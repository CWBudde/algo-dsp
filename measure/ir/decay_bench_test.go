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
