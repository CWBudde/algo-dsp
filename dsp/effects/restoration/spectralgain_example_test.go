package restoration_test

import (
	"fmt"
	"math"
	"math/rand/v2"

	"github.com/cwbudde/algo-dsp/dsp/effects/restoration"
	"github.com/cwbudde/algo-dsp/dsp/stft"
)

// A noise that decays by 60 dB per second, as a reverberant tail does, under a
// tone that starts after half a second. The noise power is computed anew for
// every frame; here its law is known, in practice it is an estimate.
func ExampleSpectralGain() {
	const (
		sampleRate = 8000
		nfft       = 256
		hop        = 64
		onset      = sampleRate / 2
	)

	variance := func(sample int) float64 {
		return 0.01 * math.Pow(10, -6*float64(sample)/sampleRate)
	}

	rng := rand.New(rand.NewPCG(1, 2))
	tone, mixed := make([]float64, sampleRate), make([]float64, sampleRate)

	for i := range mixed {
		if i >= onset {
			tone[i] = 0.1 * math.Sin(2*math.Pi*1000*float64(i)/sampleRate)
		}

		mixed[i] = tone[i] + math.Sqrt(variance(i))*rng.NormFloat64()
	}

	transform, err := stft.New(nfft, hop)
	if err != nil {
		panic(err)
	}

	spec, err := transform.Forward(mixed)
	if err != nil {
		panic(err)
	}

	// Without smoothing over time every onset passes at once.
	gain, err := restoration.NewSpectralGain(restoration.SpectralGainConfig{
		Bins:             transform.Bins(),
		Rule:             restoration.GainSubtraction,
		OverSubtraction:  4,
		MaxAttenuationDB: 20,
	})
	if err != nil {
		panic(err)
	}

	// White noise of variance σ² has the power σ²·Σw² in every bin.
	energy := 0.0
	for _, w := range transform.Window() {
		energy += w * w
	}

	noise := make([]float64, transform.Bins())

	for i, bins := range spec {
		for k := range noise {
			noise[k] = variance(i*hop) * energy
		}

		if err := gain.Process(bins, noise); err != nil {
			panic(err)
		}
	}

	out, err := transform.Inverse(spec, len(mixed))
	if err != nil {
		panic(err)
	}

	// Error against the clean tone in dB, before and after.
	level := func(x []float64, from, to int) float64 {
		sum := 0.0
		for i := from; i < to; i++ {
			sum += (x[i] - tone[i]) * (x[i] - tone[i])
		}

		return 10 * math.Log10(sum/float64(to-from))
	}

	fmt.Printf("noise only:  %.0f dB -> %.0f dB\n", level(mixed, 0, onset-nfft), level(out, 0, onset-nfft))
	fmt.Printf("with a tone: %.0f dB -> %.0f dB\n", level(mixed, onset+nfft, sampleRate), level(out, onset+nfft, sampleRate))
	// Output:
	// noise only:  -28 dB -> -45 dB
	// with a tone: -60 dB -> -74 dB
}
