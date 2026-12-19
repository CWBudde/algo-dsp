package cepstrum_test

import (
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/cepstrum"
	"github.com/cwbudde/algo-dsp/internal/testutil"
)

func BenchmarkReal(b *testing.B) {
	tr, err := cepstrum.New(2048)
	if err != nil {
		b.Fatal(err)
	}

	x := testutil.DeterministicNoise(1, 1, 2048)
	c := make([]float64, tr.NFFT())

	b.ReportAllocs()

	for b.Loop() {
		err := tr.Real(c, x)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkComplexRoundTrip(b *testing.B) {
	tr, err := cepstrum.New(2048)
	if err != nil {
		b.Fatal(err)
	}

	x := testutil.DeterministicNoise(1, 1, 512)
	c := make([]float64, tr.NFFT())
	y := make([]float64, tr.NFFT())

	b.ReportAllocs()

	for b.Loop() {
		lp, err := tr.Complex(c, x)
		if err != nil {
			b.Fatal(err)
		}

		err = tr.InverseComplex(y, c, lp)
		if err != nil {
			b.Fatal(err)
		}
	}
}
