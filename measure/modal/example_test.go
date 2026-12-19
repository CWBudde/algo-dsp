package modal_test

import (
	"fmt"
	"math"

	"github.com/cwbudde/algo-dsp/measure/modal"
)

func ExampleFit() {
	const sampleRate = 48000

	signal := make([]float64, sampleRate)
	for i := range signal {
		t := float64(i) / sampleRate
		signal[i] = math.Exp(-3*t)*math.Cos(2*math.Pi*440*t) + .3*math.Exp(-8*t)*math.Cos(2*math.Pi*1210*t)
	}

	poles, err := modal.Fit([][]float64{signal}, modal.Options{SampleRate: sampleRate, Modes: 2, Passes: 4})
	if err != nil {
		panic(err)
	}

	for _, p := range poles {
		fmt.Printf("%.0f Hz, decay %.1f/s\n", p.Hz, p.Rate)
	}
	// Output:
	// 440 Hz, decay 3.0/s
	// 1210 Hz, decay 8.0/s
}
