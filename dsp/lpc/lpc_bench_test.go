package lpc_test

import (
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/lpc"
	"github.com/cwbudde/algo-dsp/internal/testutil"
)

// BenchmarkFrame measures one allocation-free analysis frame: order-16
// autocorrelation, Levinson-Durbin and the residual of a 1024-sample block.
func BenchmarkFrame(b *testing.B) {
	const order = 16

	x := testutil.DeterministicNoise(1, 1, 1024)
	r := make([]float64, order+1)
	a := make([]float64, order+1)
	k := make([]float64, order)
	e := make([]float64, len(x))

	b.ReportAllocs()

	for b.Loop() {
		err := lpc.Autocorrelation(r, x)
		if err != nil {
			b.Fatal(err)
		}

		_, err = lpc.LevinsonDurbinInto(a, k, r)
		if err != nil {
			b.Fatal(err)
		}

		err = lpc.Residual(e, x, a)
		if err != nil {
			b.Fatal(err)
		}
	}
}
