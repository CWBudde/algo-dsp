package cepstrum_test

import (
	"errors"
	"math"
	"math/cmplx"
	"math/rand/v2"
	"sync"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/cepstrum"
)

// dftHalf is a direct O(N^2) DFT of x zero-padded to n, returning bins
// 0..n/2. It is independent of the FFT the package uses.
func dftHalf(x []float64, n int) []complex128 {
	out := make([]complex128, n/2+1)
	for k := range out {
		var acc complex128

		for i, v := range x {
			acc += complex(v, 0) * cmplx.Rect(1, -2*math.Pi*float64(k*i%n)/float64(n))
		}

		out[k] = acc
	}

	return out
}

func newTransform(t *testing.T, n int, opts ...cepstrum.Option) *cepstrum.Transform {
	t.Helper()

	tr, err := cepstrum.New(n, opts...)
	if err != nil {
		t.Fatal(err)
	}

	return tr
}

// maxAbsDiff returns the largest |a[i]-b[i]|. A NaN difference counts as +Inf,
// so that a "d > tolerance" check fails on invalid output.
func maxAbsDiff(a, b []float64) float64 {
	d := 0.0

	for i := range a {
		diff := math.Abs(a[i] - b[i])
		if math.IsNaN(diff) {
			return math.Inf(1)
		}

		d = max(d, diff)
	}

	return d
}

func conv(a, b []float64) []float64 {
	out := make([]float64, len(a)+len(b)-1)
	for i, x := range a {
		for j, y := range b {
			out[i+j] += x * y
		}
	}

	return out
}

func noise(seed uint64, n int) []float64 {
	rng := rand.New(rand.NewPCG(seed, 0))

	x := make([]float64, n)
	for i := range x {
		x[i] = rng.NormFloat64()
	}

	return x
}

func TestNewAccessors(t *testing.T) {
	t.Parallel()

	tr := newTransform(t, 256, cepstrum.WithFloor(1e-6))
	if tr.NFFT() != 256 || tr.Bins() != 129 || tr.Floor() != 1e-6 {
		t.Fatalf("got NFFT=%d Bins=%d Floor=%g", tr.NFFT(), tr.Bins(), tr.Floor())
	}

	def := newTransform(t, 16)
	if def.Floor() != cepstrum.DefaultFloor {
		t.Fatalf("default floor %g, want %g", def.Floor(), cepstrum.DefaultFloor)
	}
}

func TestRealCepstrumIsEven(t *testing.T) {
	t.Parallel()

	const n = 512

	tr := newTransform(t, n)
	c := make([]float64, n)

	err := tr.Real(c, noise(1, 300))
	if err != nil {
		t.Fatal(err)
	}

	scale := 0.0
	for _, v := range c {
		scale = max(scale, math.Abs(v))
	}

	for i := 1; i < n; i++ {
		if d := math.Abs(c[i] - c[n-i]); d > 1e-14*scale {
			t.Fatalf("c[%d]=%g != c[%d]=%g (diff %g)", i, c[i], n-i, c[n-i], d)
		}
	}
}

func TestRealCepstrumMatchesDefinition(t *testing.T) {
	t.Parallel()

	const n = 64

	x := noise(2, 40)
	tr := newTransform(t, n)
	c := make([]float64, n)

	err := tr.Real(c, x)
	if err != nil {
		t.Fatal(err)
	}

	// c[q] = (1/N) sum_k log|X[k]| cos(2 pi k q / N) for an even log spectrum.
	half := dftHalf(x, n)
	for q := range n {
		acc := 0.0

		for k := range n {
			kk := k
			if kk > n/2 {
				kk = n - k
			}

			acc += math.Log(cmplx.Abs(half[kk])) * math.Cos(2*math.Pi*float64(k*q%n)/n)
		}

		acc /= n
		if math.Abs(acc-c[q]) > 1e-12 {
			t.Fatalf("c[%d]=%.15g, definition gives %.15g", q, c[q], acc)
		}
	}
}

func TestRealCepstrumOfTwoTapMinimumPhase(t *testing.T) {
	t.Parallel()

	// For x = [1, a], |a| < 1, the complex cepstrum is causal with
	// chat[n] = -(-a)^n / n; the real cepstrum is its even part,
	// c[n] = c[N-n] = chat[n]/2 for 1 <= n < N/2, and c[0] = 0.
	const (
		n = 1024
		a = 0.6
	)

	tr := newTransform(t, n)
	c := make([]float64, n)

	err := tr.Real(c, []float64{1, a})
	if err != nil {
		t.Fatal(err)
	}

	if math.Abs(c[0]) > 1e-14 {
		t.Fatalf("c[0]=%g, want 0", c[0])
	}

	for q := 1; q < 40; q++ {
		want := -math.Pow(-a, float64(q)) / float64(q) / 2
		if math.Abs(c[q]-want) > 1e-14 || math.Abs(c[n-q]-want) > 1e-14 {
			t.Fatalf("c[%d]=%g c[N-%d]=%g, want %g", q, c[q], q, c[n-q], want)
		}
	}
}

func TestRealFromMagnitudeRoundTrip(t *testing.T) {
	t.Parallel()

	const n = 1024

	rng := rand.New(rand.NewPCG(3, 0))
	tr := newTransform(t, n)

	mag := make([]float64, tr.Bins())
	power := make([]float64, tr.Bins())

	for k := range mag {
		mag[k] = 0.05 + 2*rng.Float64()
		power[k] = mag[k] * mag[k]
	}

	c := make([]float64, n)

	err := tr.RealFromMagnitude(c, mag)
	if err != nil {
		t.Fatal(err)
	}

	back := make([]float64, tr.Bins())

	err = tr.MagnitudeFromReal(back, c)
	if err != nil {
		t.Fatal(err)
	}

	if d := maxAbsDiff(back, mag); d > 1e-10 {
		t.Fatalf("magnitude round trip error %g", d)
	}

	cp := make([]float64, n)

	err = tr.RealFromPower(cp, power)
	if err != nil {
		t.Fatal(err)
	}

	if d := maxAbsDiff(cp, c); d > 1e-13 {
		t.Fatalf("power and magnitude cepstra differ by %g", d)
	}
}

func TestRealMatchesRealFromMagnitude(t *testing.T) {
	t.Parallel()

	const n = 128

	x := noise(4, 100)
	tr := newTransform(t, n)

	half := dftHalf(x, n)

	mag := make([]float64, len(half))
	for k, v := range half {
		mag[k] = cmplx.Abs(v)
	}

	c1 := make([]float64, n)
	c2 := make([]float64, n)

	err := tr.Real(c1, x)
	if err != nil {
		t.Fatal(err)
	}

	err = tr.RealFromMagnitude(c2, mag)
	if err != nil {
		t.Fatal(err)
	}

	if d := maxAbsDiff(c1, c2); d > 1e-12 {
		t.Fatalf("Real and RealFromMagnitude differ by %g", d)
	}
}

func TestFloorKeepsCepstrumFinite(t *testing.T) {
	t.Parallel()

	// x = [1, 1] has an exact zero at the Nyquist bin.
	const (
		n     = 8
		floor = 1e-6
	)

	tr := newTransform(t, n, cepstrum.WithFloor(floor))
	c := make([]float64, n)

	err := tr.Real(c, []float64{1, 1})
	if err != nil {
		t.Fatal(err)
	}

	for i, v := range c {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("c[%d]=%g is not finite", i, v)
		}
	}

	mag := make([]float64, tr.Bins())

	err = tr.MagnitudeFromReal(mag, c)
	if err != nil {
		t.Fatal(err)
	}

	// Peak magnitude is |X[0]| = 2, so the floor is 2e-6.
	if math.Abs(mag[n/2]-2*floor) > 1e-15 {
		t.Fatalf("floored Nyquist magnitude %g, want %g", mag[n/2], 2*floor)
	}

	if math.Abs(mag[0]-2) > 1e-12 {
		t.Fatalf("DC magnitude %g, want 2", mag[0])
	}
}

// floor * peak underflows to zero for a tiny peak or a tiny floor; the floor
// must still apply to the zero at Nyquist.
func TestFloorDoesNotUnderflow(t *testing.T) {
	t.Parallel()

	const n = 2

	// The logarithms are given explicitly: math.Log is wrong for subnormal
	// arguments on amd64, so it cannot serve as the reference here.
	tests := []struct {
		name              string
		peak, floor       float64
		logPeak, logFloor float64
	}{
		{
			name: "tiny peak",
			peak: 0x1p-1070, floor: cepstrum.DefaultFloor,
			logPeak: -1070 * math.Ln2, logFloor: math.Log(cepstrum.DefaultFloor),
		},
		{
			name: "tiny floor",
			peak: 0x1p-20, floor: 0x1p-1070,
			logPeak: -20 * math.Ln2, logFloor: -1070 * math.Ln2,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tr := newTransform(t, n, cepstrum.WithFloor(tc.floor))
			x := []float64{tc.peak / 2, tc.peak / 2}
			mag := []float64{tc.peak, 0}

			// Log spectrum: log(peak) at DC, log(floor)+log(peak) at Nyquist.
			dc := tc.logPeak
			ny := dc + tc.logFloor
			want := []float64{(dc + ny) / 2, (dc - ny) / 2}

			run := map[string]func(dst []float64) error{
				"Real":              func(dst []float64) error { return tr.Real(dst, x) },
				"Complex":           func(dst []float64) error { return complexErr(tr, dst, x) },
				"RealFromMagnitude": func(dst []float64) error { return tr.RealFromMagnitude(dst, mag) },
			}

			for name, f := range run {
				got := make([]float64, n)

				err := f(got)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}

				if d := maxAbsDiff(got, want); d > 1e-12*math.Abs(ny) {
					t.Errorf("%s: got %v, want %v", name, got, want)
				}
			}

			h := make([]float64, n)

			err := tr.MinimumPhase(h, mag)
			if err != nil {
				t.Fatal(err)
			}

			if d := maxAbsDiff(h, x); d > 1e-10*tc.peak+0x1p-1074 {
				t.Errorf("MinimumPhase: got %v, want %v", h, x)
			}
		})
	}

	// The same for a power spectrum, whose magnitude cannot be that small.
	tr := newTransform(t, n, cepstrum.WithFloor(0x1p-1070))
	got := make([]float64, n)

	err := tr.RealFromPower(got, []float64{0x1p-40, 0})
	if err != nil {
		t.Fatal(err)
	}

	if want := []float64{-555 * math.Ln2, 535 * math.Ln2}; maxAbsDiff(got, want) > 1e-10 {
		t.Errorf("RealFromPower: got %v, want %v", got, want)
	}
}

func TestComplexCepstrumOfMinimumPhaseTwoTap(t *testing.T) {
	t.Parallel()

	// x = [1, a] = 1 + a z^-1, log(1 + a z^-1) = sum_{n>=1} -(-a)^n/n z^-n,
	// so chat[0] = 0 and chat[n] = -(-a)^n / n. With N = 1024 the
	// time-aliasing error is bounded by |a|^(N/2) / (N/2), far below the
	// tolerance.
	const n = 1024

	for _, a := range []float64{0.6, -0.7, 0.3} {
		tr := newTransform(t, n)
		c := make([]float64, n)

		lp, err := tr.Complex(c, []float64{1, a})
		if err != nil {
			t.Fatal(err)
		}

		if lp.Delay != 0 || lp.Negated {
			t.Fatalf("a=%g: linear phase %+v, want zero", a, lp)
		}

		if math.Abs(c[0]) > 1e-14 {
			t.Fatalf("a=%g: c[0]=%g, want 0", a, c[0])
		}

		for q := 1; q < n; q++ {
			want := 0.0
			if q <= n/2 {
				want = -math.Pow(-a, float64(q)) / float64(q)
			}

			if math.Abs(c[q]-want) > 1e-13 {
				t.Fatalf("a=%g: c[%d]=%g, want %g", a, q, c[q], want)
			}
		}
	}
}

func TestComplexCepstrumOfMaximumPhaseTwoTap(t *testing.T) {
	t.Parallel()

	// x = [1, b] with |b| > 1 = b z^-1 (1 + z/b): delay 1, and the remaining
	// factor b(1 + z/b) has chat[0] = log|b|, chat[-n] = -(-1/b)^n / n.
	// For b < 0 the DC value 1 + b is negative.
	const n = 1024

	for _, b := range []float64{2, -2.5} {
		tr := newTransform(t, n)
		c := make([]float64, n)

		lp, err := tr.Complex(c, []float64{1, b})
		if err != nil {
			t.Fatal(err)
		}

		if lp.Delay != 1 || lp.Negated != (b < 0) {
			t.Fatalf("b=%g: linear phase %+v", b, lp)
		}

		if math.Abs(c[0]-math.Log(math.Abs(b))) > 1e-13 {
			t.Fatalf("b=%g: c[0]=%g, want %g", b, c[0], math.Log(math.Abs(b)))
		}

		for q := 1; q < n/2; q++ {
			want := -math.Pow(-1/b, float64(q)) / float64(q)
			if math.Abs(c[n-q]-want) > 1e-13 || math.Abs(c[q]) > 1e-13 {
				t.Fatalf("b=%g: c[%d]=%g c[N-%d]=%g, want 0 and %g", b, q, c[q], q, c[n-q], want)
			}
		}
	}
}

func TestComplexCepstrumRoundTrip(t *testing.T) {
	t.Parallel()

	mixed := conv([]float64{1, 0.5}, []float64{1, -2})
	delayedMixed := append([]float64{0, 0, 0}, mixed...)

	tests := []struct {
		name    string
		x       []float64
		n       int
		delay   int
		negated bool
		check   bool
	}{
		{name: "minimum phase", x: []float64{1, 0.5}, n: 256, check: true},
		{name: "negative gain", x: []float64{-2, -0.6}, n: 256, negated: true, check: true},
		{name: "delayed mixed phase", x: delayedMixed, n: 512, delay: 4, negated: true, check: true},
		{name: "pure delay", x: []float64{0, 0, 0, 0, 0, 0.7}, n: 64, delay: 5, check: true},
		{name: "noise", x: noise(5, 64), n: 4096},
		{name: "decaying noise", x: decaying(noise(6, 300), 0.98), n: 4096},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tr := newTransform(t, tc.n)
			c := make([]float64, tc.n)

			lp, err := tr.Complex(c, tc.x)
			if err != nil {
				t.Fatal(err)
			}

			if tc.check && (lp.Delay != tc.delay || lp.Negated != tc.negated) {
				t.Fatalf("linear phase %+v, want delay %d negated %v", lp, tc.delay, tc.negated)
			}

			y := make([]float64, tc.n)

			err = tr.InverseComplex(y, c, lp)
			if err != nil {
				t.Fatal(err)
			}

			want := make([]float64, tc.n)
			copy(want, tc.x)

			if d := maxAbsDiff(y, want); d > 1e-9 {
				t.Fatalf("round trip error %g", d)
			}
		})
	}
}

// A delay changes only LinearPhase.Delay: the complex cepstrum of a delayed
// sequence equals that of the undelayed one. This fails if the linear-phase
// term is removed modulo 2*pi, which leaves the phase discontinuous.
func TestComplexCepstrumIsShiftInvariant(t *testing.T) {
	t.Parallel()

	const n = 256

	base := conv([]float64{1, 0.6}, []float64{1, -0.3, 0.2})

	tr := newTransform(t, n)
	want := make([]float64, n)

	lp, err := tr.Complex(want, base)
	if err != nil {
		t.Fatal(err)
	}

	if lp.Delay != 0 || lp.Negated {
		t.Fatalf("linear phase of the undelayed sequence %+v, want zero", lp)
	}

	for _, delay := range []int{1, 2, 6, 31, 100} {
		x := make([]float64, delay+len(base))
		copy(x[delay:], base)

		got := make([]float64, n)

		lp, err := tr.Complex(got, x)
		if err != nil {
			t.Fatal(err)
		}

		if lp.Delay != delay || lp.Negated {
			t.Fatalf("delay %d: linear phase %+v", delay, lp)
		}

		if d := maxAbsDiff(got, want); d > 1e-10 {
			t.Errorf("delay %d: cepstrum differs from the undelayed one by %g", delay, d)
		}
	}
}

// With n = 100000 the product of bin and delay exceeds 2^31, so this fails
// where int has 32 bits if the product is formed in int. On 64-bit targets it
// only checks a large delay on a grid that is not a power of two.
func TestInverseComplexLargeDelay(t *testing.T) {
	t.Parallel()

	const (
		n     = 100000
		delay = 49999
	)

	tr := newTransform(t, n)
	y := make([]float64, n)

	// A zero cepstrum is a unit impulse.
	err := tr.InverseComplex(y, make([]float64, n), cepstrum.LinearPhase{Delay: delay})
	if err != nil {
		t.Fatal(err)
	}

	want := make([]float64, n)
	want[delay] = 1

	if d := maxAbsDiff(y, want); d > 1e-10 {
		t.Fatalf("delayed impulse differs by %g", d)
	}
}

func decaying(x []float64, r float64) []float64 {
	g := 1.0
	for i := range x {
		x[i] *= g
		g *= r
	}

	return x
}

func TestFoldMinimumPhase(t *testing.T) {
	t.Parallel()

	c := []float64{1, 2, 3, 4, 5, 6, 7, 8}
	dst := make([]float64, len(c))

	err := cepstrum.FoldMinimumPhase(dst, c)
	if err != nil {
		t.Fatal(err)
	}

	want := []float64{1, 4, 6, 8, 5, 0, 0, 0}
	if maxAbsDiff(dst, want) != 0 {
		t.Fatalf("got %v, want %v", dst, want)
	}

	// In place.
	err = cepstrum.FoldMinimumPhase(c, c)
	if err != nil {
		t.Fatal(err)
	}

	if maxAbsDiff(c, want) != 0 {
		t.Fatalf("in place: got %v, want %v", c, want)
	}
}

// dst may start anywhere inside c, or the other way round.
func TestFoldMinimumPhaseOverlappingSlices(t *testing.T) {
	t.Parallel()

	c := []float64{1, 2, 3, 4, 5, 4, 3, 2}
	want := []float64{1, 4, 6, 8, 5, 0, 0, 0}
	n := len(c)

	for shift := -n; shift <= n; shift++ {
		backing := make([]float64, 3*n)
		src := backing[n : 2*n]
		dst := backing[n+shift : 2*n+shift]

		copy(src, c)

		err := cepstrum.FoldMinimumPhase(dst, src)
		if err != nil {
			t.Fatal(err)
		}

		if maxAbsDiff(dst, want) != 0 {
			t.Errorf("shift %d: got %v, want %v", shift, dst, want)
		}
	}
}

func TestMinimumPhaseFromMagnitude(t *testing.T) {
	t.Parallel()

	const n = 1024

	tests := []struct {
		name string
		src  []float64 // sequence whose magnitude is requested
		want []float64 // minimum-phase sequence with that magnitude
	}{
		{
			name: "already minimum phase",
			src:  conv(conv([]float64{1, 0.5}, []float64{1, -0.3}), []float64{1, 0.8}),
			want: conv(conv([]float64{1, 0.5}, []float64{1, -0.3}), []float64{1, 0.8}),
		},
		{
			// 1 - 2 z^-1 has its zero at 2; reflecting it to 1/2 gives the
			// same magnitude: |1 - 2 e^{-jw}| = |2 - e^{-jw}|.
			name: "maximum phase",
			src:  []float64{1, -2},
			want: []float64{2, -1},
		},
		{
			name: "mixed phase",
			src:  conv([]float64{1, 0.4}, []float64{1, -3}),
			want: conv([]float64{1, 0.4}, []float64{3, -1}),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tr := newTransform(t, n)

			half := dftHalf(tc.src, n)

			mag := make([]float64, len(half))
			for k, v := range half {
				mag[k] = cmplx.Abs(v)
			}

			h := make([]float64, n)

			err := tr.MinimumPhase(h, mag)
			if err != nil {
				t.Fatal(err)
			}

			want := make([]float64, n)
			copy(want, tc.want)

			if d := maxAbsDiff(h, want); d > 1e-9 {
				t.Fatalf("minimum-phase sequence differs by %g", d)
			}

			// Requested magnitude.
			got := dftHalf(h, n)
			for k := range got {
				if d := math.Abs(cmplx.Abs(got[k]) - mag[k]); d > 1e-10 {
					t.Fatalf("bin %d: magnitude %g, want %g", k, cmplx.Abs(got[k]), mag[k])
				}
			}

			// Causal: no energy in the negative-time half.
			tail := 0.0
			for _, v := range h[n/2:] {
				tail += v * v
			}

			if tail > 1e-20 {
				t.Fatalf("anticausal energy %g", tail)
			}
		})
	}
}

// On a coarse grid the result is the time-aliased minimum-phase sequence, and
// as an FIR filter it need not be minimum phase: the product of its zeros,
// |h[N-1]/h[0]|, exceeds 1 here. This pins the documented limit.
func TestMinimumPhaseCoarseGridLimit(t *testing.T) {
	t.Parallel()

	tr := newTransform(t, 4)
	h := make([]float64, 4)

	err := tr.MinimumPhase(h, []float64{1, 100, 100})
	if err != nil {
		t.Fatal(err)
	}

	if ratio := math.Abs(h[3] / h[0]); math.Abs(ratio-1.53) > 0.01 {
		t.Fatalf("|h[3]/h[0]|=%g, want about 1.53", ratio)
	}

	for k, want := range []float64{1, 100, 100} {
		if got := cmplx.Abs(dftHalf(h, 4)[k]); math.Abs(got-want) > 1e-10 {
			t.Fatalf("bin %d: magnitude %g, want %g", k, got, want)
		}
	}
}

func TestMinimumPhaseFoldIsCausalCepstrum(t *testing.T) {
	t.Parallel()

	// The complex cepstrum of the sequence MinimumPhase returns is the
	// folded real cepstrum: causal, and its real cepstrum is the input's.
	const n = 2048

	x := decaying(noise(7, 200), 0.97)
	tr := newTransform(t, n)

	c := make([]float64, n)

	err := tr.Real(c, x)
	if err != nil {
		t.Fatal(err)
	}

	mag := make([]float64, tr.Bins())

	err = tr.MagnitudeFromReal(mag, c)
	if err != nil {
		t.Fatal(err)
	}

	h := make([]float64, n)

	err = tr.MinimumPhase(h, mag)
	if err != nil {
		t.Fatal(err)
	}

	hc := make([]float64, n)

	lp, err := tr.Complex(hc, h)
	if err != nil {
		t.Fatal(err)
	}

	if lp.Delay != 0 || lp.Negated {
		t.Fatalf("minimum-phase result has linear phase %+v", lp)
	}

	fold := make([]float64, n)

	err = cepstrum.FoldMinimumPhase(fold, c)
	if err != nil {
		t.Fatal(err)
	}

	if d := maxAbsDiff(hc, fold); d > 1e-9 {
		t.Fatalf("complex cepstrum of minimum-phase result differs from fold by %g", d)
	}
}

func TestErrors(t *testing.T) {
	t.Parallel()

	const n = 16

	tr := newTransform(t, n)
	good := make([]float64, n)
	goodMag := make([]float64, tr.Bins())

	for i := range goodMag {
		goodMag[i] = 1
	}

	good[0] = 1

	nan := []float64{1, math.NaN()}

	tests := []struct {
		name string
		err  error
		want error
	}{
		{"size zero", newErr(0), cepstrum.ErrInvalidSize},
		{"size odd", newErr(15), cepstrum.ErrInvalidSize},
		{"size negative", newErr(-4), cepstrum.ErrInvalidSize},
		{"nil option", newErr(n, nil), cepstrum.ErrNilOption},
		{"floor zero", newErr(n, cepstrum.WithFloor(0)), cepstrum.ErrInvalidFloor},
		{"floor one", newErr(n, cepstrum.WithFloor(1)), cepstrum.ErrInvalidFloor},
		{"floor NaN", newErr(n, cepstrum.WithFloor(math.NaN())), cepstrum.ErrInvalidFloor},

		{"Real short dst", tr.Real(make([]float64, n-1), good), cepstrum.ErrShortDst},
		{"Real empty x", tr.Real(make([]float64, n), nil), cepstrum.ErrInvalidLength},
		{"Real long x", tr.Real(make([]float64, n), make([]float64, n+1)), cepstrum.ErrInvalidLength},
		{"Real NaN", tr.Real(make([]float64, n), nan), cepstrum.ErrInvalidValue},
		{"Real silent", tr.Real(make([]float64, n), make([]float64, 4)), cepstrum.ErrZeroSpectrum},

		{"Mag short dst", tr.RealFromMagnitude(make([]float64, n-1), goodMag), cepstrum.ErrShortDst},
		{"Mag length", tr.RealFromMagnitude(make([]float64, n), goodMag[1:]), cepstrum.ErrInvalidLength},
		{"Mag negative", tr.RealFromMagnitude(make([]float64, n), withValue(goodMag, 3, -1)), cepstrum.ErrInvalidValue},
		{"Mag Inf", tr.RealFromMagnitude(make([]float64, n), withValue(goodMag, 3, math.Inf(1))), cepstrum.ErrInvalidValue},
		{"Mag zero", tr.RealFromMagnitude(make([]float64, n), make([]float64, tr.Bins())), cepstrum.ErrZeroSpectrum},
		{"Power negative", tr.RealFromPower(make([]float64, n), withValue(goodMag, 0, -1)), cepstrum.ErrInvalidValue},

		{"MagFromReal short dst", tr.MagnitudeFromReal(make([]float64, tr.Bins()-1), good), cepstrum.ErrShortDst},
		{"MagFromReal length", tr.MagnitudeFromReal(make([]float64, tr.Bins()), good[1:]), cepstrum.ErrInvalidLength},
		{"MagFromReal NaN", tr.MagnitudeFromReal(make([]float64, tr.Bins()), withValue(good, 2, math.NaN())), cepstrum.ErrInvalidValue},

		{"Complex short dst", complexErr(tr, make([]float64, n-1), good), cepstrum.ErrShortDst},
		{"Complex empty", complexErr(tr, make([]float64, n), nil), cepstrum.ErrInvalidLength},
		{"Complex NaN", complexErr(tr, make([]float64, n), nan), cepstrum.ErrInvalidValue},
		{"Complex silent", complexErr(tr, make([]float64, n), make([]float64, 3)), cepstrum.ErrZeroSpectrum},

		{"Inverse short dst", tr.InverseComplex(make([]float64, n-1), good, cepstrum.LinearPhase{}), cepstrum.ErrShortDst},
		{"Inverse length", tr.InverseComplex(make([]float64, n), good[1:], cepstrum.LinearPhase{}), cepstrum.ErrInvalidLength},
		{"Inverse Inf", tr.InverseComplex(make([]float64, n), withValue(good, 1, math.Inf(-1)), cepstrum.LinearPhase{}), cepstrum.ErrInvalidValue},

		{"Fold odd", cepstrum.FoldMinimumPhase(make([]float64, 3), make([]float64, 3)), cepstrum.ErrInvalidLength},
		{"Fold empty", cepstrum.FoldMinimumPhase(nil, nil), cepstrum.ErrInvalidLength},
		{"Fold short dst", cepstrum.FoldMinimumPhase(make([]float64, 2), make([]float64, 4)), cepstrum.ErrShortDst},

		{"MinimumPhase length", tr.MinimumPhase(make([]float64, n), goodMag[1:]), cepstrum.ErrInvalidLength},
		{"MinimumPhase short dst", tr.MinimumPhase(make([]float64, n-1), goodMag), cepstrum.ErrShortDst},
	}

	for _, tc := range tests {
		if !errors.Is(tc.err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, tc.err, tc.want)
		}
	}
}

func newErr(n int, opts ...cepstrum.Option) error {
	_, err := cepstrum.New(n, opts...)

	return err
}

func complexErr(tr *cepstrum.Transform, dst, x []float64) error {
	_, err := tr.Complex(dst, x)

	return err
}

func withValue(x []float64, i int, v float64) []float64 {
	out := append([]float64(nil), x...)
	out[i] = v

	return out
}

func TestNoAllocations(t *testing.T) {
	const n = 1024

	tr := newTransform(t, n)
	x := noise(8, 500)
	c := make([]float64, n)
	y := make([]float64, n)
	mag := make([]float64, tr.Bins())

	var lp cepstrum.LinearPhase

	cases := map[string]func(){
		"Real":              func() { _ = tr.Real(c, x) },
		"MagnitudeFromReal": func() { _ = tr.MagnitudeFromReal(mag, c) },
		"RealFromMagnitude": func() { _ = tr.RealFromMagnitude(c, mag) },
		"Complex":           func() { lp, _ = tr.Complex(c, x) },
		"InverseComplex":    func() { _ = tr.InverseComplex(y, c, lp) },
		"MinimumPhase":      func() { _ = tr.MinimumPhase(y, mag) },
	}

	// Run each once so the cepstrum and magnitude buffers hold valid data.
	for _, name := range []string{"Real", "MagnitudeFromReal", "RealFromMagnitude", "Complex", "InverseComplex", "MinimumPhase"} {
		cases[name]()
	}

	for name, f := range cases {
		if allocs := testing.AllocsPerRun(20, f); allocs != 0 {
			t.Errorf("%s: %.1f allocations per call", name, allocs)
		}
	}
}

func TestCloneConcurrent(t *testing.T) {
	t.Parallel()

	const n = 512

	base := newTransform(t, n)
	x := noise(9, 200)

	want := make([]float64, n)

	err := base.Real(want, x)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup

	errs := make(chan error, 8)

	for range 8 {
		tr := base.Clone()

		wg.Go(func() {
			c := make([]float64, n)
			for range 50 {
				err := tr.Real(c, x)
				if err != nil {
					errs <- err

					return
				}

				if maxAbsDiff(c, want) != 0 {
					errs <- errors.New("clone result differs")

					return
				}
			}
		})
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatal(err)
	}
}
