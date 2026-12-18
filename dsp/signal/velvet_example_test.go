package signal_test

import (
	"fmt"

	"github.com/cwbudde/algo-dsp/dsp/core"
	"github.com/cwbudde/algo-dsp/dsp/signal"
)

func ExampleGenerator_VelvetNoisePulses() {
	// 1000 pulses/s at 8 kHz: grid period Td = 8 samples, 4 pulses in 32 samples.
	g := signal.NewGeneratorWithOptions(
		[]core.ProcessorOption{core.WithSampleRate(8000)},
		signal.WithSeed(1),
	)

	p, err := g.VelvetNoisePulses(1000, 32)
	if err != nil {
		panic(err)
	}

	for m, k := range p.Positions {
		fmt.Printf("pulse %d: position %2d sign %+.0f\n", m, k, p.Signs[m])
	}

	x, err := g.VelvetNoise(1000, 0.5, 32)
	if err != nil {
		panic(err)
	}

	fmt.Println(x[p.Positions[0]] == 0.5*p.Signs[0])

	// Output:
	// pulse 0: position  4 sign +1
	// pulse 1: position 13 sign -1
	// pulse 2: position 19 sign +1
	// pulse 3: position 24 sign -1
	// true
}
