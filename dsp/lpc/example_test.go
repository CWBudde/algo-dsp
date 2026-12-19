package lpc_test

import (
	"fmt"
	"math"

	"github.com/cwbudde/algo-dsp/dsp/lpc"
)

// The AR(1) process x[n] = 0.8 x[n-1] + w[n] with unit-variance w has the
// autocorrelation r[k] = 0.8^k / (1 - 0.8^2). In the convention
// A(z) = 1 + a_1 z^-1 its predictor is a_1 = -0.8; the second-order
// coefficient is zero and the prediction-error power is 1.
func ExampleLevinsonDurbin() {
	r := make([]float64, 3)
	for k := range r {
		r[k] = math.Pow(0.8, float64(k)) / (1 - 0.64)
	}

	m, err := lpc.LevinsonDurbin(r, 2)
	if err != nil {
		panic(err)
	}

	fmt.Printf("A = [%.3f %.3f %.3f]\n", m.A[0], m.A[1], math.Abs(m.A[2]))
	fmt.Printf("K = [%.3f %.3f]\n", m.K[0], math.Abs(m.K[1]))
	fmt.Printf("Err = %.3f\n", m.Err)
	// Output:
	// A = [1.000 -0.800 0.000]
	// K = [-0.800 0.000]
	// Err = 1.000
}

// The residual of a block under its own predictor, filtered by the synthesis
// filter, gives the block back.
func ExampleResidual() {
	x := []float64{0, 1, 0.5, -0.2, -0.6, -0.1, 0.4, 0.3}

	m, err := lpc.Analyze(x, 2)
	if err != nil {
		panic(err)
	}

	e := make([]float64, len(x))

	err = lpc.Residual(e, x, m.A)
	if err != nil {
		panic(err)
	}

	y := make([]float64, len(x))

	err = lpc.Synthesize(y, e, m.A)
	if err != nil {
		panic(err)
	}

	worst := 0.0
	for i := range x {
		worst = max(worst, math.Abs(y[i]-x[i]))
	}

	fmt.Printf("order %d, round trip error below 1e-12: %v\n", m.Order(), worst < 1e-12)
	// Output:
	// order 2, round trip error below 1e-12: true
}
