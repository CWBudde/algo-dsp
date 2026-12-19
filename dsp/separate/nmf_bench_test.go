package separate_test

import (
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/separate"
)

// BenchmarkNMFFitInto times 10 iterations on a 1 s, 1025-bin spectrogram
// (47 frames at hop 512, 24 kHz) with 8 components, per β.
func BenchmarkNMFFitInto(b *testing.B) {
	const frames, bins, comps = 47, 1025, 8

	v := randMatrix(1, frames, bins, 0)

	for _, tc := range []struct {
		name string
		beta float64
	}{{"IS", separate.BetaIS}, {"KL", separate.BetaKL}, {"beta0.5", 0.5}} {
		b.Run(tc.name, func(b *testing.B) {
			n, err := separate.NewNMF(comps, separate.WithBeta(tc.beta),
				separate.WithMaxIterations(10), separate.WithTolerance(0))
			if err != nil {
				b.Fatal(err)
			}

			w, h, _, err := n.Fit(v)
			if err != nil {
				b.Fatal(err)
			}

			b.ReportAllocs()
			b.ResetTimer()

			for b.Loop() {
				_, err := n.FitInto(w, h, v, separate.DictionaryRandom, separate.ActivationsRandom)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
