package spectrum

import (
	"fmt"
	"math"
	"math/cmplx"
	"testing"
)

func BenchmarkMagnitude(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{"64", 64},
		{"256", 256},
		{"1K", 1024},
		{"4K", 4096},
		{"16K", 16384},
	}

	for _, testCase := range sizes {
		b.Run(testCase.name, func(b *testing.B) {
			inData := make([]complex128, testCase.size)
			for i := range inData {
				inData[i] = complex(float64(i)/10.0, float64(testCase.size-i)/10.0)
			}

			b.SetBytes(int64(testCase.size * 16)) // complex128 = 16 bytes
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				_ = Magnitude(inData)
			}
		})
	}
}

func BenchmarkPower(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{"64", 64},
		{"256", 256},
		{"1K", 1024},
		{"4K", 4096},
		{"16K", 16384},
	}

	for _, testCase := range sizes {
		b.Run(testCase.name, func(b *testing.B) {
			inData := make([]complex128, testCase.size)
			for i := range inData {
				inData[i] = complex(float64(i)/10.0, float64(testCase.size-i)/10.0)
			}

			b.SetBytes(int64(testCase.size * 16)) // complex128 = 16 bytes
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				_ = Power(inData)
			}
		})
	}
}

func BenchmarkMagnitudeFromParts(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{"64", 64},
		{"256", 256},
		{"1K", 1024},
		{"4K", 4096},
		{"16K", 16384},
	}

	for _, testCase := range sizes {
		b.Run(testCase.name, func(b *testing.B) {
			re := make([]float64, testCase.size)
			im := make([]float64, testCase.size)
			dst := make([]float64, testCase.size)

			for i := range re {
				re[i] = float64(i) / 10.0
				im[i] = float64(testCase.size-i) / 10.0
			}

			b.SetBytes(int64(testCase.size * 16)) // re+im = 16 bytes per element
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				MagnitudeFromParts(dst, re, im)
			}
		})
	}
}

func BenchmarkPowerFromParts(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{"64", 64},
		{"256", 256},
		{"1K", 1024},
		{"4K", 4096},
		{"16K", 16384},
	}

	for _, testCase := range sizes {
		b.Run(testCase.name, func(b *testing.B) {
			re := make([]float64, testCase.size)
			im := make([]float64, testCase.size)
			dst := make([]float64, testCase.size)

			for i := range re {
				re[i] = float64(i) / 10.0
				im[i] = float64(testCase.size-i) / 10.0
			}

			b.SetBytes(int64(testCase.size * 16)) // re+im = 16 bytes per element
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				PowerFromParts(dst, re, im)
			}
		})
	}
}

// Benchmark the old implementation for comparison
func magnitudeNaive(inData []complex128) []float64 {
	if len(inData) == 0 {
		return nil
	}

	out := make([]float64, len(inData))
	for i := range out {
		out[i] = cmplx.Abs(inData[i])
	}

	return out
}

func powerNaive(inData []complex128) []float64 {
	if len(inData) == 0 {
		return nil
	}

	out := make([]float64, len(inData))
	for i := range out {
		x := inData[i]
		re := real(x)
		im := imag(x)
		out[i] = re*re + im*im
	}

	return out
}

func BenchmarkMagnitudeNaive(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{"64", 64},
		{"256", 256},
		{"1K", 1024},
		{"4K", 4096},
		{"16K", 16384},
	}

	for _, testCase := range sizes {
		b.Run(testCase.name, func(b *testing.B) {
			inData := make([]complex128, testCase.size)
			for i := range inData {
				inData[i] = complex(float64(i)/10.0, float64(testCase.size-i)/10.0)
			}

			b.SetBytes(int64(testCase.size * 16)) // complex128 = 16 bytes
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				_ = magnitudeNaive(inData)
			}
		})
	}
}

func BenchmarkPowerNaive(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{"64", 64},
		{"256", 256},
		{"1K", 1024},
		{"4K", 4096},
		{"16K", 16384},
	}

	for _, testCase := range sizes {
		b.Run(testCase.name, func(b *testing.B) {
			inData := make([]complex128, testCase.size)
			for i := range inData {
				inData[i] = complex(float64(i)/10.0, float64(testCase.size-i)/10.0)
			}

			b.SetBytes(int64(testCase.size * 16)) // complex128 = 16 bytes
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				_ = powerNaive(inData)
			}
		})
	}
}

// smoothBenchInput returns a uniform FFT grid without DC (bins 1..n of an
// FFT of 2(n-1) points at 48 kHz) and a power spectrum that falls by 100 dB
// over the grid with a ripple on top.
func smoothBenchInput(n int) (freq, values []float64) {
	freq = make([]float64, n)
	values = make([]float64, n)
	df := 48000 / float64(2*(n-1))

	for k := range n {
		freq[k] = float64(k+1) * df
		values[k] = math.Pow(10, -10*float64(k)/float64(n)) * (1.5 + math.Sin(0.37*float64(k)))
	}

	return freq, values
}

var smoothBenchCases = []struct {
	bins     int
	fraction int
}{
	{1 << 12, 1},
	{1 << 12, 3},
	{1 << 12, 48},
	{1 << 16, 1},
	{1 << 16, 3},
	{1 << 16, 48},
	{131073, 1},
	{131073, 3},
	{131073, 48},
}

func BenchmarkSmoothFractionalOctave(b *testing.B) {
	for _, tc := range smoothBenchCases {
		b.Run(fmt.Sprintf("bins=%d/fraction=%d", tc.bins, tc.fraction), func(b *testing.B) {
			freq, values := smoothBenchInput(tc.bins)

			b.SetBytes(int64(tc.bins * 8))
			b.ResetTimer()

			for b.Loop() {
				if _, err := SmoothFractionalOctave(freq, values, tc.fraction); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkSmoothFractionalOctaveInto(b *testing.B) {
	for _, tc := range smoothBenchCases {
		b.Run(fmt.Sprintf("bins=%d/fraction=%d", tc.bins, tc.fraction), func(b *testing.B) {
			freq, values := smoothBenchInput(tc.bins)
			dst := make([]float64, tc.bins)

			b.SetBytes(int64(tc.bins * 8))
			b.ResetTimer()

			for b.Loop() {
				if err := SmoothFractionalOctaveInto(dst, freq, values, tc.fraction); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
