package cepstrum_test

import (
	"fmt"
	"math"
	"math/cmplx"

	"github.com/cwbudde/algo-dsp/dsp/cepstrum"
)

// An echo of gain 0.5 after 40 samples shows up as a cepstral peak at
// quefrency 40.
func ExampleTransform_Real() {
	const n = 512

	x := make([]float64, 200)
	x[0] = 1
	x[40] = 0.5

	tr, err := cepstrum.New(n)
	if err != nil {
		panic(err)
	}

	c := make([]float64, n)

	err = tr.Real(c, x)
	if err != nil {
		panic(err)
	}

	peak := 1
	for q := 1; q < n/2; q++ {
		if math.Abs(c[q]) > math.Abs(c[peak]) {
			peak = q
		}
	}

	fmt.Printf("peak at quefrency %d, c=%.3f\n", peak, c[peak])
	// Output:
	// peak at quefrency 40, c=0.250
}

// The minimum-phase sequence with the magnitude of 1 - 2z^-1 is 2 - z^-1.
func ExampleTransform_MinimumPhase() {
	const n = 256

	tr, err := cepstrum.New(n)
	if err != nil {
		panic(err)
	}

	mag := make([]float64, tr.Bins())
	for k := range mag {
		mag[k] = cmplx.Abs(1 - 2*cmplx.Rect(1, -2*math.Pi*float64(k)/n))
	}

	h := make([]float64, n)

	err = tr.MinimumPhase(h, mag)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%.6f %.6f, |h[2]| < 1e-12: %v\n", h[0], h[1], math.Abs(h[2]) < 1e-12)
	// Output:
	// 2.000000 -1.000000, |h[2]| < 1e-12: true
}
