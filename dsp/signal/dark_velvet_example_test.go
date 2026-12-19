package signal_test

import (
	"fmt"
	"math"

	"github.com/cwbudde/algo-dsp/dsp/core"
	"github.com/cwbudde/algo-dsp/dsp/signal"
)

func ExampleGenerator_DarkVelvetNoisePulses() {
	// 1000 pulses/s at 8 kHz: grid period Td = 8 samples, 4 pulses in 32
	// samples, each 1..8 samples wide.
	g := signal.NewGeneratorWithOptions(
		[]core.ProcessorOption{core.WithSampleRate(8000)},
		signal.WithSeed(1),
	)

	p, err := g.DarkVelvetNoisePulses(1000, 1, 8, 32)
	if err != nil {
		panic(err)
	}

	for m, k := range p.Positions {
		fmt.Printf("pulse %d: samples [%2d,%2d) sign %+.0f\n", m, k, k+p.Widths[m], p.Signs[m])
	}

	x, err := g.DarkVelvetNoise(1000, 1, 8, 0.5, 32)
	if err != nil {
		panic(err)
	}

	fmt.Println(x)

	// The colouration relative to plain velvet noise, eq. (12), at fs/4.
	mag, err := signal.DarkVelvetMeanPulseMagnitude(1, 8, math.Pi/2)
	if err != nil {
		panic(err)
	}

	fmt.Printf("mean pulse magnitude at fs/4: %.2f dB\n", 20*math.Log10(mag))

	// Output:
	// pulse 0: samples [ 1, 7) sign +1
	// pulse 1: samples [ 9,15) sign -1
	// pulse 2: samples [16,18) sign -1
	// pulse 3: samples [24,31) sign +1
	// [0 0.5 0.5 0.5 0.5 0.5 0.5 0 0 -0.5 -0.5 -0.5 -0.5 -0.5 -0.5 0 -0.5 -0.5 0 0 0 0 0 0 0.5 0.5 0.5 0.5 0.5 0.5 0.5 0]
	// mean pulse magnitude at fs/4: -0.88 dB
}
