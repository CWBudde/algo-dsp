package stft_test

import (
	"errors"
	"math"
	"math/cmplx"
	"slices"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/stft"
	"github.com/cwbudde/algo-dsp/dsp/window"
	"github.com/cwbudde/algo-dsp/internal/testutil"
)

// welchReference computes the averaged periodogram from its definition, with
// a frame set and a padding written out anew and a plain DFT: the sum of
// |DFT(frame·w)|² over the frames, divided by the window energy over the
// samples that are not zero padding.
func welchReference(x, w []float64, hop int, p stft.Padding) []float64 {
	n, nfft := len(x), len(w)

	var starts []int

	switch p {
	case stft.PadNone:
		for s := 0; s+nfft <= n; s += hop {
			starts = append(starts, s)
		}
	case stft.PadZero:
		for c := 0; ; c += hop {
			starts = append(starts, c-nfft/2)

			if c >= n {
				break
			}
		}
	case stft.PadReflect:
		for i := 0; i <= (n-nfft%2)/hop; i++ {
			starts = append(starts, i*hop-nfft/2)
		}
	}

	sample := func(j int) (float64, bool) {
		switch {
		case j >= 0 && j < n:
			return x[j], true
		case p != stft.PadReflect:
			return 0, false
		case j < 0:
			return x[-j], true
		default:
			return x[2*(n-1)-j], true
		}
	}

	power := make([]float64, nfft/2+1)
	energy := 0.0
	frame := make([]float64, nfft)

	for _, s := range starts {
		for k := range frame {
			v, real := sample(s + k)
			frame[k] = v * w[k]

			if real {
				energy += w[k] * w[k]
			}
		}

		for b := range power {
			var sum complex128
			for k, v := range frame {
				sum += complex(v, 0) * cmplx.Rect(1, -2*math.Pi*float64(b)*float64(k)/float64(nfft))
			}

			power[b] += real(sum)*real(sum) + imag(sum)*imag(sum)
		}
	}

	for b := range power {
		power[b] /= energy
	}

	return power
}

func TestWelchMatchesDefinition(t *testing.T) {
	t.Parallel()

	cases := []struct {
		nfft, hop int
		lengths   []int
	}{
		{64, 32, []int{1, 31, 32, 33, 64, 65, 200, 256, 1000}},
		{64, 16, []int{40, 64, 250}},
		{48, 20, []int{30, 48, 333}},
		{33, 11, []int{20, 33, 100}},
	}

	largest := 0.0

	for _, tc := range cases {
		for _, p := range []stft.Padding{stft.PadNone, stft.PadZero, stft.PadReflect} {
			s, err := stft.New(tc.nfft, tc.hop, stft.WithCenter(p))
			if err != nil {
				t.Fatal(err)
			}

			for _, n := range tc.lengths {
				if p == stft.PadNone && n < tc.nfft || p == stft.PadReflect && n <= tc.nfft/2 {
					continue
				}

				x := testutil.DeterministicNoise(int64(n), 1, n)

				got, err := s.Welch(x)
				if err != nil {
					t.Fatalf("nfft %d hop %d %v n %d: %v", tc.nfft, tc.hop, p, n, err)
				}

				want := welchReference(x, s.Window(), tc.hop, p)
				if len(got) != len(want) {
					t.Fatalf("got %d bins, want %d", len(got), len(want))
				}

				for k := range want {
					d := math.Abs(got[k]-want[k]) / want[k]
					largest = math.Max(largest, d)

					// Measured: at most 5.9e-14.
					if !(d < 1e-10) {
						t.Fatalf("nfft %d hop %d %v n %d bin %d: got %g, want %g", tc.nfft, tc.hop, p, n, k, got[k], want[k])
					}
				}
			}
		}
	}

	t.Logf("largest relative difference from the definition: %.1e", largest)
}

// TestWelchWhiteNoise checks the scale: white noise of variance σ² reads σ²
// per bin on average, in every framing, and with zero padding also when the
// signal is shorter than a frame.
func TestWelchWhiteNoise(t *testing.T) {
	t.Parallel()

	mean := func(v []float64) float64 {
		sum := 0.0
		for _, p := range v {
			sum += p
		}

		return sum / float64(len(v))
	}

	// Uniform noise in ±1 has the variance 1/3.
	const variance = 1.0 / 3

	x := testutil.DeterministicNoise(7, 1, 1<<16)

	for _, p := range []stft.Padding{stft.PadNone, stft.PadZero, stft.PadReflect} {
		s, err := stft.New(1024, 512, stft.WithCenter(p))
		if err != nil {
			t.Fatal(err)
		}

		power, err := s.Welch(x)
		if err != nil {
			t.Fatal(err)
		}

		// Measured 0.997 in all three framings, single bins 0.77 to 1.41.
		got := mean(power) / variance
		if !(math.Abs(got-1) < 0.02) {
			t.Errorf("%v: mean of the bins is %.4f variances, want 1", p, got)
		}

		// About 128 frames average each bin.
		lowest, highest := math.Inf(1), math.Inf(-1)
		for k, v := range power {
			lowest, highest = math.Min(lowest, v/variance), math.Max(highest, v/variance)

			if !(v > 0.6*variance && v < 1.5*variance) {
				t.Errorf("%v: bin %d reads %.3f variances", p, k, v/variance)
			}
		}

		t.Logf("%v: mean of the bins %.4f variances, bins from %.3f to %.3f", p, got, lowest, highest)
	}

	s, err := stft.New(1024, 512)
	if err != nil {
		t.Fatal(err)
	}

	for _, n := range []int{100, 300, 700} {
		sum := 0.0

		const seeds = 400
		for seed := range seeds {
			power, err := s.Welch(testutil.DeterministicNoise(int64(1000+seed), 1, n))
			if err != nil {
				t.Fatal(err)
			}

			sum += mean(power)
		}

		// Measured 0.9975, 0.9994 and 1.0003. Divided by the energy of the
		// whole window of every frame, they would be 0.123, 0.280 and 0.469:
		// the share of the window energy that lies on the signal.
		got := sum / seeds / variance
		if !(math.Abs(got-1) < 0.04) {
			t.Errorf("%d samples, zero padding: mean of the bins is %.4f variances over %d seeds, want 1", n, got, seeds)
		}

		t.Logf("%d samples, zero padding: mean of the bins %.4f variances over %d seeds", n, got, seeds)
	}
}

func TestWelchSineAndParseval(t *testing.T) {
	t.Parallel()

	const (
		nfft = 256
		bin  = 32
		amp  = 0.5
	)

	x := make([]float64, 10*nfft+17)
	for i := range x {
		x[i] = amp * math.Sin(2*math.Pi*bin*float64(i)/nfft+0.3)
	}

	s, err := stft.New(nfft, nfft/2, stft.WithCenter(stft.PadNone))
	if err != nil {
		t.Fatal(err)
	}

	power, err := s.Welch(x)
	if err != nil {
		t.Fatal(err)
	}

	// A²·(Σw)²/(4·Σw²) with Σw = nfft/2 and Σw² = 3·nfft/8.
	want := amp * amp * nfft / 6
	if d := math.Abs(power[bin]/want - 1); !(d < 1e-12) {
		t.Errorf("sine at a bin centre reads %.15g, want %.15g", power[bin], want)
	}

	// Rectangular window without overlap: the mean of the two-sided
	// spectrum is the mean square of the samples in the frames.
	rect, err := stft.New(nfft, nfft, stft.WithCenter(stft.PadNone), stft.WithWindow(window.TypeRectangular))
	if err != nil {
		t.Fatal(err)
	}

	noise := testutil.DeterministicNoise(3, 1, 5*nfft+100)

	power, err = rect.Welch(noise)
	if err != nil {
		t.Fatal(err)
	}

	twoSided := power[0] + power[nfft/2]
	for _, v := range power[1 : nfft/2] {
		twoSided += 2 * v
	}

	meanSquare := 0.0
	for _, v := range noise[:5*nfft] {
		meanSquare += v * v
	}

	meanSquare /= 5 * nfft

	if d := math.Abs(twoSided/nfft/meanSquare - 1); !(d < 1e-12) {
		t.Errorf("mean of the two-sided spectrum is %.15g, want the mean square %.15g", twoSided/nfft, meanSquare)
	}
}

func TestWelchNormalizedAndFloat32(t *testing.T) {
	t.Parallel()

	x := testutil.DeterministicNoise(11, 1, 5000)

	plain, err := stft.New(512, 256)
	if err != nil {
		t.Fatal(err)
	}

	want, err := plain.Welch(x)
	if err != nil {
		t.Fatal(err)
	}

	normalized, err := stft.New(512, 256, stft.WithNormalized())
	if err != nil {
		t.Fatal(err)
	}

	got, err := normalized.Welch(x)
	if err != nil {
		t.Fatal(err)
	}

	if d := maxAbsDiff(t, got, want); d != 0 {
		t.Errorf("WithNormalized changes the periodogram by %g", d)
	}

	s32, err := stft.New32(512, 256)
	if err != nil {
		t.Fatal(err)
	}

	x32 := make([]float32, len(x))
	for i, v := range x {
		x32[i] = float32(v)
	}

	got32, err := s32.Welch(x32)
	if err != nil {
		t.Fatal(err)
	}

	// Measured: at most 1.7e-7.
	largest := 0.0

	for k := range want {
		d := math.Abs(got32[k]/want[k] - 1)
		largest = math.Max(largest, d)

		if !(d < 1e-4) {
			t.Fatalf("float32 bin %d: got %g, want %g", k, got32[k], want[k])
		}
	}

	t.Logf("float32 differs from float64 by at most %.1e", largest)

	// WelchInto overwrites dst and leaves what follows Bins() alone.
	dst := make([]float64, plain.Bins()+2)
	for i := range dst {
		dst[i] = 99
	}

	err = plain.WelchInto(dst, x)
	if err != nil {
		t.Fatal(err)
	}

	if d := maxAbsDiff(t, dst[:plain.Bins()], want); d != 0 || dst[plain.Bins()] != 99 || dst[plain.Bins()+1] != 99 {
		t.Errorf("WelchInto: differs from Welch by %g, tail %v", d, dst[plain.Bins():])
	}
}

func TestWelchErrors(t *testing.T) {
	t.Parallel()

	for _, p := range []stft.Padding{stft.PadNone, stft.PadZero, stft.PadReflect} {
		s, err := stft.New(64, 32, stft.WithCenter(p))
		if err != nil {
			t.Fatal(err)
		}

		_, err = s.Welch(nil)
		if !errors.Is(err, stft.ErrNoFrame) {
			t.Errorf("%v, empty signal: error = %v, want ErrNoFrame", p, err)
		}

		err = s.WelchInto(make([]float64, s.Bins()-1), make([]float64, 100))
		if !errors.Is(err, stft.ErrShortDst) {
			t.Errorf("%v, short dst: error = %v, want ErrShortDst", p, err)
		}
	}

	none, err := stft.New(64, 32, stft.WithCenter(stft.PadNone))
	if err != nil {
		t.Fatal(err)
	}

	_, err = none.Welch(make([]float64, 63))
	if !errors.Is(err, stft.ErrNoFrame) {
		t.Errorf("PadNone, 63 samples: error = %v, want ErrNoFrame", err)
	}

	reflect, err := stft.New(64, 32, stft.WithCenter(stft.PadReflect))
	if err != nil {
		t.Fatal(err)
	}

	_, err = reflect.Welch(make([]float64, 32))
	if !errors.Is(err, stft.ErrSignalTooShort) {
		t.Errorf("PadReflect, 32 samples: error = %v, want ErrSignalTooShort", err)
	}

	// One sample under a window that is zero wherever the two frames hold it.
	w := make([]float64, 64)
	w[1] = 1

	sparse, err := stft.New(64, 32, stft.WithCustomWindow(w))
	if err != nil {
		t.Fatal(err)
	}

	_, err = sparse.Welch([]float64{1})
	if !errors.Is(err, stft.ErrWindowSumZero) {
		t.Errorf("window zero on the signal: error = %v, want ErrWindowSumZero", err)
	}
}

// TestWelchIntoOverlap pins that a destination on the samples of the signal is
// refused before anything is written: the bins are summed while the frames are
// read, so the first write would already change the signal.
func TestWelchIntoOverlap(t *testing.T) {
	t.Parallel()

	s, err := stft.New(64, 32)
	if err != nil {
		t.Fatal(err)
	}

	const n = 200

	bins := s.Bins()
	buf := testutil.DeterministicNoise(3, 1, bins+n)
	want := slices.Clone(buf)

	for _, tc := range []struct {
		name string
		dst  []float64
		x    []float64
	}{
		{name: "dst at the start of x", dst: buf[:bins], x: buf[:n]},
		{name: "dst inside x", dst: buf[50 : 50+bins], x: buf[:n]},
		{name: "last bin on the first sample", dst: buf[:bins], x: buf[bins-1 : bins-1+n]},
		{name: "x inside dst", dst: buf[:bins], x: buf[10:11]},
	} {
		err = s.WelchInto(tc.dst, tc.x)
		if !errors.Is(err, stft.ErrOverlap) {
			t.Errorf("%s: error = %v, want ErrOverlap", tc.name, err)
		}

		if !slices.Equal(buf, want) {
			t.Fatalf("%s: the buffer was changed", tc.name)
		}
	}

	// Only dst[:Bins()] is written. A destination that reaches the signal
	// behind its bins, or that only shares the array with it, is accepted and
	// gives the periodogram of the untouched signal.
	x := buf[bins:]

	ref, err := s.Welch(slices.Clone(x))
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		dst  []float64
	}{
		{name: "dst ends where x begins", dst: buf[:bins]},
		{name: "dst reaches x behind its bins", dst: buf[:bins+10]},
	} {
		copy(buf, want)

		err = s.WelchInto(tc.dst, x)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		if !slices.Equal(tc.dst[:bins], ref) {
			t.Errorf("%s: bins differ from those of a destination of its own", tc.name)
		}

		if !slices.Equal(x, want[bins:]) {
			t.Errorf("%s: the signal was changed", tc.name)
		}
	}
}

// TestWelchIntoZeroAlloc is not parallel: testing.AllocsPerRun panics in
// parallel tests.
func TestWelchIntoZeroAlloc(t *testing.T) {
	x := testutil.DeterministicNoise(1, 1, 24000)

	for _, p := range []stft.Padding{stft.PadZero, stft.PadReflect, stft.PadNone} {
		s, err := stft.New(2048, 1024, stft.WithCenter(p))
		if err != nil {
			t.Fatal(err)
		}

		dst := make([]float64, s.Bins())

		allocs := testing.AllocsPerRun(20, func() {
			err = s.WelchInto(dst, x)
		})

		if err != nil {
			t.Fatal(err)
		}

		if allocs != 0 {
			t.Errorf("%v: WelchInto allocates %v times per call", p, allocs)
		}
	}
}
