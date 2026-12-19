package ir_test

import (
	"fmt"
	"math"
	"math/rand/v2"

	"github.com/cwbudde/algo-dsp/dsp/filter/bank"
	"github.com/cwbudde/algo-dsp/measure/ir"
)

// noisyIR returns a 0.8 s-T60 Gaussian decay with a stationary floor 50 dB
// below its initial level and a direct sound at index 0.
func noisyIR(fs float64) []float64 {
	rng := rand.New(rand.NewPCG(1, 2))
	h := make([]float64, int(1.3*fs))
	k := 3 * math.Ln10 / 0.8
	floor := math.Pow(10, -50.0/20)

	for i := range h {
		h[i] = rng.NormFloat64()*math.Exp(-k*float64(i)/fs) + floor*rng.NormFloat64()
	}

	h[0] = 5

	return h
}

func ExampleAnalyzer_Lundeby() {
	const fs = 48000.0

	a := ir.NewAnalyzer(fs)

	res, err := a.Lundeby(noisyIR(fs))
	if err != nil {
		panic(err)
	}

	fmt.Printf("crossover ≈ %.2f s\n", res.CrossoverTime)
	fmt.Printf("noise     ≈ %.0f dB\n", res.NoiseLevelDB)
	fmt.Printf("late T    ≈ %.1f s\n", -60/res.DecaySlope)

	// Output:
	// crossover ≈ 0.67 s
	// noise     ≈ -50 dB
	// late T    ≈ 0.8 s
}

func ExampleAnalyzer_CompensatedDecayTimes() {
	const fs = 48000.0

	h := noisyIR(fs)
	a := ir.NewAnalyzer(fs)

	plain, err := a.Analyze(h)
	if err != nil {
		panic(err)
	}

	comp, _, err := a.CompensatedDecayTimes(h, ir.WithNoiseSubtraction())
	if err != nil {
		panic(err)
	}

	fmt.Printf("plain T30       = %.2f s\n", plain.T30)
	fmt.Printf("compensated T30 = %.2f s\n", comp.T30)

	// Output:
	// plain T30       = 0.84 s
	// compensated T30 = 0.80 s
}

func ExampleAnalyzer_DRR() {
	const fs = 48000.0

	h := noisyIR(fs)

	drr, err := ir.NewAnalyzer(fs).DRR(h, ir.DefaultDRRWindowMs)
	if err != nil {
		panic(err)
	}

	fmt.Printf("DRR = %.1f dB\n", drr)

	// Output:
	// DRR = -13.4 dB
}

func ExampleAnalyzer_AnalyzeBands() {
	const fs = 48000.0

	b := bank.Octave(1, fs, bank.WithFrequencyRange(500, 4000))

	bands, err := ir.NewAnalyzer(fs).AnalyzeBands(noisyIR(fs), b)
	if err != nil {
		panic(err)
	}

	for _, band := range bands {
		fmt.Printf("%.0f Hz: T20 = %.1f s\n", band.CenterFreq, band.Decay.T20)
	}

	// Output:
	// 501 Hz: T20 = 0.8 s
	// 1000 Hz: T20 = 0.8 s
	// 1995 Hz: T20 = 0.8 s
	// 3981 Hz: T20 = 0.8 s
}
