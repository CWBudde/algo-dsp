package pass_test

import (
	"fmt"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
	"github.com/cwbudde/algo-dsp/dsp/filter/design/pass"
)

func ExampleChebyshev1LP() {
	// 5th order, 0.5 dB passband ripple up to 1 kHz.
	sections, err := pass.Chebyshev1LP(1000, 5, 0.5, 48000)
	if err != nil {
		fmt.Println(err)
		return
	}

	chain := biquad.NewChain(sections)
	fmt.Printf("sections=%d\n", len(sections))
	fmt.Printf("1 kHz: %.3f dB\n", chain.MagnitudeDB(1000, 48000))
	fmt.Printf("2 kHz: %.1f dB\n", chain.MagnitudeDB(2000, 48000))
	// Output:
	// sections=3
	// 1 kHz: -0.500 dB
	// 2 kHz: -42.3 dB
}

func ExampleChebyshev2LP3dB() {
	// 6th order with 60 dB stopband attenuation and its -3 dB point at 1 kHz.
	sections, err := pass.Chebyshev2LP3dB(1000, 6, 60, 48000)
	if err != nil {
		fmt.Println(err)
		return
	}

	chain := biquad.NewChain(sections)
	fmt.Printf("1 kHz: %.3f dB\n", chain.MagnitudeDB(1000, 48000))
	// Output:
	// 1 kHz: -3.010 dB
}

func ExampleEllipticLPStopbandEdge() {
	// 0.1 dB ripple to 1 kHz, at least 60 dB attenuation from the stopband edge.
	edge, err := pass.EllipticLPStopbandEdge(1000, 6, 0.1, 60, 48000)
	if err != nil {
		fmt.Println(err)
		return
	}

	sections, err := pass.EllipticLP(1000, 6, 0.1, 60, 48000)
	if err != nil {
		fmt.Println(err)
		return
	}

	chain := biquad.NewChain(sections)

	fmt.Printf("stopband edge: %.1f Hz\n", edge)
	fmt.Printf("gain there: %.3f dB\n", chain.MagnitudeDB(edge, 48000))
	// Output:
	// stopband edge: 1545.6 Hz
	// gain there: -60.000 dB
}
