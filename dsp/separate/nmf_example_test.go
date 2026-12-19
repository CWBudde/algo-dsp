package separate_test

import (
	"fmt"
	"math"

	"github.com/cwbudde/algo-dsp/dsp/separate"
)

// twoNotes returns a 6-frame, 4-bin power spectrogram of two "notes" with
// fixed spectra: note A in frames 0–3, note B in frames 2–5.
func twoNotes() (v, atoms [][]float64) {
	atoms = [][]float64{
		{0.6, 0.3, 0.1, 0}, // note A, unit sum
		{0, 0.2, 0.3, 0.5}, // note B, unit sum
	}
	gains := [][]float64{
		{4, 4, 2, 2, 0, 0},
		{0, 0, 1, 3, 3, 3},
	}

	v, err := separate.Reconstruct(atoms, gains)
	if err != nil {
		panic(err)
	}

	return v, atoms
}

func ExampleNMF_FitActivations() {
	v, atoms := twoNotes()

	// Known note spectra: only the activations are estimated.
	n, err := separate.NewNMF(2,
		separate.WithBeta(separate.BetaKL),
		separate.WithMaxIterations(2000),
		separate.WithTolerance(0),
	)
	if err != nil {
		panic(err)
	}

	h, _, err := n.FitActivations(v, atoms)
	if err != nil {
		panic(err)
	}

	for k, row := range h {
		fmt.Printf("note %c:", 'A'+k)

		for _, g := range row {
			fmt.Printf(" %.2f", math.Abs(g)) // Abs avoids printing -0.00
		}

		fmt.Println()
	}
	// Output:
	// note A: 4.00 4.00 2.00 2.00 0.00 0.00
	// note B: 0.00 0.00 1.00 3.00 3.00 3.00
}

func ExampleNMF_Fit() {
	v, _ := twoNotes()

	// Learn two components under Itakura–Saito from a seeded random start.
	n, err := separate.NewNMF(2,
		separate.WithBeta(separate.BetaIS),
		separate.WithMaxIterations(500),
		separate.WithSeed(1),
	)
	if err != nil {
		panic(err)
	}

	w, h, stats, err := n.Fit(v)
	if err != nil {
		panic(err)
	}

	vhat, err := separate.Reconstruct(w, h)
	if err != nil {
		panic(err)
	}

	maxErr := 0.0

	for i := range v {
		for f := range v[i] {
			maxErr = math.Max(maxErr, math.Abs(vhat[i][f]-v[i][f]))
		}
	}

	// Per-component models as estimates for Wiener masks (power
	// spectrogram, so power 1).
	parts, err := separate.ReconstructComponents(w, h)
	if err != nil {
		panic(err)
	}

	masks := [][][]float64{newZeros(len(v), len(v[0])), newZeros(len(v), len(v[0]))}

	err = separate.SoftMasks(masks, parts, 1)
	if err != nil {
		panic(err)
	}

	fmt.Printf("cost fell: %t\n", stats.Cost < stats.InitialCost)
	fmt.Printf("model fits within 1%%: %t\n", maxErr < 0.01*4)
	fmt.Printf("masks of frame 0, bin 0 sum to %.2f\n", masks[0][0][0]+masks[1][0][0])
	// Output:
	// cost fell: true
	// model fits within 1%: true
	// masks of frame 0, bin 0 sum to 1.00
}

func newZeros(rows, cols int) [][]float64 {
	m := make([][]float64, rows)
	for i := range m {
		m[i] = make([]float64, cols)
	}

	return m
}

func ExampleBetaDivergence() {
	x := [][]float64{{1}}
	y := [][]float64{{2}}

	for _, beta := range []float64{separate.BetaIS, separate.BetaKL, separate.BetaEuclidean} {
		d, err := separate.BetaDivergence(x, y, beta)
		if err != nil {
			panic(err)
		}

		fmt.Printf("β=%g: %.4f\n", beta, d)
	}
	// Output:
	// β=0: 0.1931
	// β=1: 0.3069
	// β=2: 0.5000
}
