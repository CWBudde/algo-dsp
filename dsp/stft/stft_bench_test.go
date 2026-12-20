package stft_test

import (
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/stft"
	"github.com/cwbudde/algo-dsp/internal/testutil"
)

func BenchmarkFrameInto(b *testing.B) {
	s, err := stft.New(2048, 240)
	if err != nil {
		b.Fatal(err)
	}

	x := testutil.DeterministicNoise(1, 1, 24000)
	dst := make([]complex128, s.Bins())
	frames := s.FrameCount(len(x))

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; b.Loop(); i++ {
		err := s.FrameInto(dst, x, i%frames)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFrameInto32(b *testing.B) {
	s, err := stft.New32(2048, 240)
	if err != nil {
		b.Fatal(err)
	}

	x64 := testutil.DeterministicNoise(1, 1, 24000)

	x := make([]float32, len(x64))
	for i, v := range x64 {
		x[i] = float32(v)
	}

	dst := make([]complex64, s.Bins())
	frames := s.FrameCount(len(x))

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; b.Loop(); i++ {
		err := s.FrameInto(dst, x, i%frames)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkInverse(b *testing.B) {
	s, err := stft.New(4096, 1024, stft.WithCenter(stft.PadReflect), stft.WithNormalized())
	if err != nil {
		b.Fatal(err)
	}

	x := testutil.DeterministicNoise(1, 1, 44100)

	spec, err := s.Forward(x)
	if err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()

	for b.Loop() {
		_, err := s.Inverse(spec, len(x))
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkWelchInto averages a signal of 10 s at 48 kHz in segments of
// 32768 samples that overlap by half: 31 centred frames with zero padding,
// 28 frames without padding.
func BenchmarkWelchInto(b *testing.B) {
	for _, bc := range []struct {
		name    string
		padding stft.Padding
	}{
		{"PadZero", stft.PadZero},
		{"PadNone", stft.PadNone},
	} {
		b.Run(bc.name, func(b *testing.B) {
			s, err := stft.New(32768, 16384, stft.WithCenter(bc.padding))
			if err != nil {
				b.Fatal(err)
			}

			x := testutil.DeterministicNoise(1, 1, 480000)
			dst := make([]float64, s.Bins())

			b.ReportAllocs()
			b.SetBytes(int64(8 * len(x)))
			b.ResetTimer()

			for b.Loop() {
				err := s.WelchInto(dst, x)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
