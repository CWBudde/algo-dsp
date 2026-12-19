package lpc_test

import (
	"errors"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/lpc"
)

// polyMul multiplies two polynomials in z^-1.
func polyMul(a, b []float64) []float64 {
	out := make([]float64, len(a)+len(b)-1)
	for i, x := range a {
		for j, y := range b {
			out[i+j] += x * y
		}
	}

	return out
}

// arFromPoles builds A(z) = prod (1 - 2 r cos(theta) z^-1 + r^2 z^-2) from
// complex-conjugate pole pairs r*e^{+-j theta}.
func arFromPoles(radius, theta []float64) []float64 {
	a := []float64{1}

	for i := range radius {
		r, th := radius[i], theta[i]
		a = polyMul(a, []float64{1, -2 * r * math.Cos(th), r * r})
	}

	return a
}

// exactAutocorrelation returns r[0..maxLag] of the AR process driven by unit
// variance white noise through 1/A(z), from its impulse response truncated
// where it has decayed below 1e-300 relative to its start.
func exactAutocorrelation(a []float64, maxLag, length int) []float64 {
	h := make([]float64, length)
	for n := range h {
		v := 0.0
		if n == 0 {
			v = 1
		}

		for k := 1; k < len(a) && k <= n; k++ {
			v -= a[k] * h[n-k]
		}

		h[n] = v
	}

	r := make([]float64, maxLag+1)
	for k := range r {
		for n := 0; n+k < length; n++ {
			r[k] += h[n] * h[n+k]
		}
	}

	return r
}

// solveNormalEquations solves the Toeplitz normal equations
// sum_j a_j r[|i-j|] = -r[i], i = 1..p, by Gaussian elimination with
// partial pivoting, and returns [1, a_1..a_p].
func solveNormalEquations(r []float64, p int) []float64 {
	m := make([][]float64, p)
	for i := range p {
		m[i] = make([]float64, p+1)
		for j := range p {
			m[i][j] = r[absInt(i-j)]
		}

		m[i][p] = -r[i+1]
	}

	x := gauss(m, p)

	return append([]float64{1}, x...)
}

// inverseDiagonal returns the diagonal of the inverse of the p x p Toeplitz
// matrix R[i][j] = r[|i-j|].
func inverseDiagonal(r []float64, p int) []float64 {
	diag := make([]float64, p)

	for col := range p {
		m := make([][]float64, p)
		for i := range p {
			m[i] = make([]float64, p+1)
			for j := range p {
				m[i][j] = r[absInt(i-j)]
			}

			if i == col {
				m[i][p] = 1
			}
		}

		diag[col] = gauss(m, p)[col]
	}

	return diag
}

func gauss(m [][]float64, p int) []float64 {
	for c := range p {
		piv := c
		for i := c + 1; i < p; i++ {
			if math.Abs(m[i][c]) > math.Abs(m[piv][c]) {
				piv = i
			}
		}

		m[c], m[piv] = m[piv], m[c]

		for i := c + 1; i < p; i++ {
			f := m[i][c] / m[c][c]
			for j := c; j <= p; j++ {
				m[i][j] -= f * m[c][j]
			}
		}
	}

	x := make([]float64, p)
	for i := p - 1; i >= 0; i-- {
		v := m[i][p]
		for j := i + 1; j < p; j++ {
			v -= m[i][j] * x[j]
		}

		x[i] = v / m[i][i]
	}

	return x
}

func absInt(i int) int {
	if i < 0 {
		return -i
	}

	return i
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

func noise(seed uint64, n int) []float64 {
	rng := rand.New(rand.NewPCG(seed, 0))

	x := make([]float64, n)
	for i := range x {
		x[i] = rng.NormFloat64()
	}

	return x
}

// arProcess filters unit-variance white noise through 1/A(z), discarding a
// warm-up of 10000 samples.
func arProcess(a []float64, seed uint64, n int) []float64 {
	const warmup = 10000

	e := noise(seed, n+warmup)
	y := make([]float64, len(e))

	for i := range e {
		v := e[i]
		for k := 1; k < len(a) && k <= i; k++ {
			v -= a[k] * y[i-k]
		}

		y[i] = v
	}

	return y[warmup:]
}

var arModels = []struct {
	name   string
	radius []float64
	theta  []float64
}{
	{name: "AR(2)", radius: []float64{0.9}, theta: []float64{0.7}},
	{name: "AR(4)", radius: []float64{0.95, 0.6}, theta: []float64{0.3, 2.0}},
	{
		name:   "AR(8)",
		radius: []float64{0.95, 0.9, 0.8, 0.7},
		theta:  []float64{0.2, 0.9, 1.7, 2.6},
	},
}

func TestLevinsonDurbinRecoversARModel(t *testing.T) {
	t.Parallel()

	for _, m := range arModels {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()

			a := arFromPoles(m.radius, m.theta)
			p := len(a) - 1
			r := exactAutocorrelation(a, p, 20000)

			model, err := lpc.LevinsonDurbin(r, p)
			if err != nil {
				t.Fatal(err)
			}

			if model.Order() != p || len(model.A) != p+1 || len(model.K) != p {
				t.Fatalf("order %d, len(A)=%d, len(K)=%d", model.Order(), len(model.A), len(model.K))
			}

			if d := maxAbsDiff(model.A, a); d > 1e-10 {
				t.Fatalf("A=%v, want %v (diff %g)", model.A, a, d)
			}

			// Driven by unit-variance noise, the prediction error power is 1.
			if math.Abs(model.Err-1) > 1e-10 {
				t.Fatalf("Err=%.15g, want 1", model.Err)
			}

			direct := solveNormalEquations(r, p)
			if d := maxAbsDiff(model.A, direct); d > 1e-10 {
				t.Fatalf("Levinson-Durbin and direct solve differ by %g", d)
			}
		})
	}
}

func TestLevinsonDurbinMatchesDirectSolve(t *testing.T) {
	t.Parallel()

	for _, p := range []int{1, 2, 5, 8, 16} {
		x := noise(uint64(10+p), 400)
		r := make([]float64, p+1)

		err := lpc.Autocorrelation(r, x)
		if err != nil {
			t.Fatal(err)
		}

		model, err := lpc.LevinsonDurbin(r, p)
		if err != nil {
			t.Fatal(err)
		}

		direct := solveNormalEquations(r, p)
		if d := maxAbsDiff(model.A, direct); d > 1e-10 {
			t.Fatalf("p=%d: Levinson-Durbin and direct solve differ by %g", p, d)
		}

		// Err = sum_k a_k r[k] for the solution of the normal equations.
		e := 0.0
		for k, v := range model.A {
			e += v * r[k]
		}

		if math.Abs(e-model.Err) > 1e-12*r[0] {
			t.Fatalf("p=%d: Err=%g, a.r=%g", p, model.Err, e)
		}
	}
}

func TestReflectionBoundedAndErrorNonIncreasing(t *testing.T) {
	t.Parallel()

	const p = 20

	// A biased autocorrelation estimate is positive definite.
	inputs := map[string][]float64{
		"white":    noise(20, 500),
		"AR(8)":    arProcess(arFromPoles(arModels[2].radius, arModels[2].theta), 21, 2000),
		"lowpass":  arProcess([]float64{1, -0.99}, 22, 2000),
		"sinusoid": sinusoidPlusNoise(23, 1000),
	}

	for name, x := range inputs {
		r := make([]float64, p+1)

		err := lpc.Autocorrelation(r, x)
		if err != nil {
			t.Fatal(err)
		}

		prev := r[0]

		for order := 0; order <= p; order++ {
			model, err := lpc.LevinsonDurbin(r, order)
			if err != nil {
				t.Fatalf("%s order %d: %v", name, order, err)
			}

			for i, k := range model.K {
				if !(math.Abs(k) < 1) {
					t.Fatalf("%s order %d: |K[%d]|=%g >= 1", name, order, i, math.Abs(k))
				}
			}

			if model.Err > prev || model.Err <= 0 {
				t.Fatalf("%s order %d: Err=%g after %g", name, order, model.Err, prev)
			}

			// E_m = r[0] * prod (1 - k_i^2).
			e := r[0]
			for _, k := range model.K {
				e *= 1 - k*k
			}

			if math.Abs(e-model.Err) > 1e-12*r[0] {
				t.Fatalf("%s order %d: Err=%g, product form %g", name, order, model.Err, e)
			}

			prev = model.Err
		}
	}
}

func sinusoidPlusNoise(seed uint64, n int) []float64 {
	x := noise(seed, n)
	for i := range x {
		x[i] = 0.01*x[i] + math.Sin(0.3*float64(i))
	}

	return x
}

func TestAnalyzeRecoversARProcess(t *testing.T) {
	t.Parallel()

	// The Yule-Walker estimate is asymptotically normal with covariance
	// sigma^2 R^{-1} / N (R the p x p autocorrelation matrix, sigma^2 = 1
	// here). Each coefficient must lie within 5 standard deviations.
	const n = 200000

	for i, m := range arModels {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()

			a := arFromPoles(m.radius, m.theta)
			p := len(a) - 1
			x := arProcess(a, uint64(30+i), n)

			model, err := lpc.Analyze(x, p)
			if err != nil {
				t.Fatal(err)
			}

			rTrue := exactAutocorrelation(a, p, 20000)
			diag := inverseDiagonal(rTrue, p)

			for k := 1; k <= p; k++ {
				std := math.Sqrt(diag[k-1] / n)
				if d := math.Abs(model.A[k] - a[k]); d > 5*std {
					t.Errorf("a[%d]=%.5f, want %.5f +- %.5f (5 sigma)", k, model.A[k], a[k], 5*std)
				}
			}

			// Var of the mean-square residual of unit Gaussian noise is 2/N.
			if d := math.Abs(model.Err - 1); d > 5*math.Sqrt(2.0/n) {
				t.Errorf("Err=%.5f, want 1 +- %.5f", model.Err, 5*math.Sqrt(2.0/n))
			}
		})
	}
}

func TestResidualSynthesisRoundTrip(t *testing.T) {
	t.Parallel()

	x := arProcess(arFromPoles(arModels[2].radius, arModels[2].theta), 40, 5000)

	model, err := lpc.Analyze(x, 12)
	if err != nil {
		t.Fatal(err)
	}

	e := make([]float64, len(x))

	err = lpc.Residual(e, x, model.A)
	if err != nil {
		t.Fatal(err)
	}

	// Residual matches its definition e[n] = sum_k a_k x[n-k].
	for _, n := range []int{0, 1, 5, 12, 13, 2000, len(x) - 1} {
		want := 0.0
		for k := 0; k < len(model.A) && k <= n; k++ {
			want += model.A[k] * x[n-k]
		}

		if math.Abs(e[n]-want) > 1e-12 {
			t.Fatalf("e[%d]=%g, want %g", n, e[n], want)
		}
	}

	y := make([]float64, len(x))

	err = lpc.Synthesize(y, e, model.A)
	if err != nil {
		t.Fatal(err)
	}

	if d := maxAbsDiff(y, x); d > 1e-12 {
		t.Fatalf("round trip error %g", d)
	}

	// In place, and with a leading coefficient other than 1.
	scaled := make([]float64, len(model.A))
	for i, v := range model.A {
		scaled[i] = 2.5 * v
	}

	buf := append([]float64(nil), x...)

	err = lpc.Residual(buf, buf, scaled)
	if err != nil {
		t.Fatal(err)
	}

	for n := range buf {
		if math.Abs(buf[n]-2.5*e[n]) > 1e-11 {
			t.Fatalf("in-place residual[%d]=%g, want %g", n, buf[n], 2.5*e[n])
		}
	}

	err = lpc.Synthesize(buf, buf, scaled)
	if err != nil {
		t.Fatal(err)
	}

	if d := maxAbsDiff(buf, x); d > 1e-12 {
		t.Fatalf("in-place round trip error %g", d)
	}
}

func TestSingularAutocorrelation(t *testing.T) {
	t.Parallel()

	// The autocorrelation of a sinusoid, r[k] = cos(w k), is singular from
	// order 2 on: x[n] = 2 cos(w) x[n-1] - x[n-2] predicts it exactly.
	const w = 0.4

	r := make([]float64, 7)
	for k := range r {
		r[k] = math.Cos(w * float64(k))
	}

	model, err := lpc.LevinsonDurbin(r, 6)
	if err != nil {
		t.Fatal(err)
	}

	want := []float64{1, -2 * math.Cos(w), 1, 0, 0, 0, 0}
	if d := maxAbsDiff(model.A, want); d > 1e-9 {
		t.Fatalf("A=%v, want %v", model.A, want)
	}

	if model.Err != 0 {
		t.Fatalf("Err=%g, want 0", model.Err)
	}

	wantK := []float64{-math.Cos(w), 1, 0, 0, 0, 0}
	if d := maxAbsDiff(model.K, wantK); d > 1e-9 {
		t.Fatalf("K=%v, want %v", model.K, wantK)
	}

	// A constant signal is singular from order 1 on.
	model, err = lpc.LevinsonDurbin([]float64{2, 2, 2, 2}, 3)
	if err != nil {
		t.Fatal(err)
	}

	if maxAbsDiff(model.A, []float64{1, -1, 0, 0}) != 0 || model.Err != 0 {
		t.Fatalf("constant: A=%v Err=%g", model.A, model.Err)
	}
}

// After an exact prediction at order m the remaining lags are determined by
// the predictor; anything else is not positive semi-definite.
func TestSingularAutocorrelationChecksRemainingLags(t *testing.T) {
	t.Parallel()

	tone := func(n int) []float64 {
		r := make([]float64, n)
		for k := range r {
			r[k] = math.Cos(0.4 * float64(k))
		}

		return r
	}

	lastOff := tone(9)
	lastOff[8] += 1e-6

	middleOff := tone(9)
	middleOff[4] -= 1e-6

	for _, r := range [][]float64{
		{1, 1, 0},
		{1, 1, 1 - 1e-7},
		{1, -1, -1},
		{1, 1, 1, 1, 0.5},
		{1e-300, 1e-300, 0},
		{1e300, 1e300, 0},
		lastOff,
		middleOff,
	} {
		_, err := lpc.LevinsonDurbin(r, len(r)-1)
		if !errors.Is(err, lpc.ErrNotPositiveDefinite) {
			t.Errorf("r=%v: got %v, want ErrNotPositiveDefinite", r, err)
		}
	}
}

// A weak second tone leaves a stage error close to the singularity threshold;
// dividing by it amplifies the rounding of the lags.
func TestLevinsonDurbinWeakSecondTone(t *testing.T) {
	t.Parallel()

	r := make([]float64, 5)
	for k := range r {
		r[k] = 0.5*math.Cos(0.5*float64(k)) + 0.5*1e-10*math.Cos(0.7*float64(k))
	}

	model, err := lpc.LevinsonDurbin(r, 4)
	if err != nil {
		t.Fatal(err)
	}

	for i, k := range model.K {
		if !(math.Abs(k) <= 1) {
			t.Errorf("|K[%d]|=%g > 1", i, math.Abs(k))
		}
	}
}

// Sums of cosines are positive semi-definite and, with 2*tones <= order,
// singular. Their rounded lags must be accepted at any order and level, and
// must be rejected once the last lag is clearly off.
func TestLevinsonDurbinToneSweep(t *testing.T) {
	t.Parallel()

	rng := rand.New(rand.NewPCG(70, 0))

	for _, p := range []int{2, 3, 4, 6, 10, 16, 32, 64, 200} {
		for trial := range 300 {
			r := make([]float64, p+1)

			tones := 1 + rng.IntN(min(p, 20))
			for range tones {
				w := math.Pi * rng.Float64()
				amp := math.Pow(10, -14*rng.Float64())

				for k := range r {
					r[k] += amp * math.Cos(w*float64(k))
				}
			}

			model, err := lpc.LevinsonDurbin(r, p)
			if err != nil {
				t.Fatalf("p=%d trial %d, %d tones: %v", p, trial, tones, err)
			}

			for i, k := range model.K {
				if !(math.Abs(k) <= 1) {
					t.Fatalf("p=%d trial %d: |K[%d]|=%g > 1", p, trial, i, math.Abs(k))
				}
			}
		}
	}

	// Two tones are predicted exactly at order 4: every lag above is determined.
	for _, p := range []int{5, 6, 8, 16, 64} {
		for range 300 {
			w1, w2 := 0.2+rng.Float64(), 1.6+rng.Float64()

			r := make([]float64, p+1)
			for k := range r {
				r[k] = math.Cos(w1*float64(k)) + 0.5*math.Cos(w2*float64(k))
			}

			r[p] += math.Copysign(1e-9, rng.Float64()-0.5)

			_, err := lpc.LevinsonDurbin(r, p)
			if !errors.Is(err, lpc.ErrNotPositiveDefinite) {
				t.Fatalf("p=%d, w=%g, %g, last lag off by 1e-9: got %v, want ErrNotPositiveDefinite", p, w1, w2, err)
			}
		}
	}
}

// The biased autocorrelation of a smooth block is positive definite, but its
// prediction error soon falls to the rounding level of the lags.
func TestAnalyzeSmoothBlock(t *testing.T) {
	t.Parallel()

	const n = 1000

	for _, w := range []float64{0, 0.05, 0.7} {
		for _, width := range []float64{3, 5, 7} {
			x := make([]float64, n)
			for i := range x {
				z := (2*float64(i)/(n-1) - 1) * width
				x[i] = math.Exp(-z*z/2) * math.Cos(w*float64(i))
			}

			for order := 1; order <= 40; order++ {
				_, err := lpc.Analyze(x, order)
				if err != nil {
					t.Errorf("w=%g width=%g order %d: %v", w, width, order, err)
				}
			}
		}
	}
}

// 1/a[0] overflows for a tiny leading coefficient; the quotient does not.
func TestSynthesizeTinyLeadingCoefficient(t *testing.T) {
	t.Parallel()

	const tiny = 1e-320

	y := make([]float64, 3)

	err := lpc.Synthesize(y, []float64{tiny, 0, 2 * tiny}, []float64{tiny})
	if err != nil {
		t.Fatal(err)
	}

	if want := []float64{1, 0, 2}; maxAbsDiff(y, want) != 0 {
		t.Fatalf("got %v, want %v", y, want)
	}
}

func TestStepUpStepDown(t *testing.T) {
	t.Parallel()

	x := arProcess(arFromPoles(arModels[1].radius, arModels[1].theta), 50, 3000)

	model, err := lpc.Analyze(x, 10)
	if err != nil {
		t.Fatal(err)
	}

	a, err := lpc.ReflectionToPredictor(model.K)
	if err != nil {
		t.Fatal(err)
	}

	if d := maxAbsDiff(a, model.A); d > 1e-12 {
		t.Fatalf("step-up differs from Levinson-Durbin by %g", d)
	}

	k, err := lpc.PredictorToReflection(model.A)
	if err != nil {
		t.Fatal(err)
	}

	if d := maxAbsDiff(k, model.K); d > 1e-10 {
		t.Fatalf("step-down differs from Levinson-Durbin by %g", d)
	}

	// A leading coefficient other than 1 is normalised away.
	k2, err := lpc.PredictorToReflection([]float64{2, 1, 0.5})
	if err != nil {
		t.Fatal(err)
	}

	k3, err := lpc.PredictorToReflection([]float64{1, 0.5, 0.25})
	if err != nil {
		t.Fatal(err)
	}

	if maxAbsDiff(k2, k3) > 1e-15 {
		t.Fatalf("normalisation: %v vs %v", k2, k3)
	}

	// Zeros outside the unit circle: (1 - 2z^-1)(1 - 0.5z^-1).
	_, err = lpc.PredictorToReflection([]float64{1, -2.5, 1})
	if !errors.Is(err, lpc.ErrUnstable) {
		t.Fatalf("got %v, want ErrUnstable", err)
	}
}

func TestAutocorrelation(t *testing.T) {
	t.Parallel()

	x := []float64{1, 2, 3}
	r := make([]float64, 5)

	err := lpc.Autocorrelation(r, x)
	if err != nil {
		t.Fatal(err)
	}

	want := []float64{14.0 / 3, 8.0 / 3, 3.0 / 3, 0, 0}
	if d := maxAbsDiff(r, want); d > 1e-15 {
		t.Fatalf("r=%v, want %v", r, want)
	}
}

func TestOrderZero(t *testing.T) {
	t.Parallel()

	model, err := lpc.LevinsonDurbin([]float64{3}, 0)
	if err != nil {
		t.Fatal(err)
	}

	if len(model.A) != 1 || model.A[0] != 1 || len(model.K) != 0 || model.Err != 3 {
		t.Fatalf("got %+v", model)
	}
}

func TestErrors(t *testing.T) {
	t.Parallel()

	good := []float64{1, 0.5, 0.25}
	nan := math.NaN()

	tests := []struct {
		name string
		err  error
		want error
	}{
		{"LD r0 zero", ldErr([]float64{0, 0, 0}, 2), lpc.ErrNotPositiveDefinite},
		{"LD r0 negative", ldErr([]float64{-1, 0.5}, 1), lpc.ErrNotPositiveDefinite},
		{"LD not PD", ldErr([]float64{1, 2}, 1), lpc.ErrNotPositiveDefinite},
		{"LD NaN", ldErr([]float64{1, nan, 0.2}, 2), lpc.ErrInvalidInput},
		{"LD Inf", ldErr([]float64{math.Inf(1), 0.5}, 1), lpc.ErrInvalidInput},
		{"LD order negative", ldErr(good, -1), lpc.ErrInvalidOrder},
		{"LD order too high", ldErr(good, 3), lpc.ErrInvalidOrder},
		{"LD empty", ldErr(nil, 0), lpc.ErrInvalidOrder},

		{"LDInto empty a", ldIntoErr(nil, nil, good), lpc.ErrInvalidOrder},
		{"LDInto short r", ldIntoErr(make([]float64, 4), make([]float64, 3), good), lpc.ErrInvalidOrder},
		{"LDInto short k", ldIntoErr(make([]float64, 3), make([]float64, 1), good), lpc.ErrShortDst},

		{"Analyze short signal", analyzeErr([]float64{1, 2}, 2), lpc.ErrInvalidLength},
		{"Analyze order negative", analyzeErr([]float64{1, 2}, -1), lpc.ErrInvalidOrder},
		{"Analyze silent", analyzeErr(make([]float64, 10), 2), lpc.ErrNotPositiveDefinite},
		{"Analyze NaN", analyzeErr([]float64{1, nan, 3, 4}, 2), lpc.ErrInvalidInput},

		{"Autocorrelation empty x", lpc.Autocorrelation(make([]float64, 2), nil), lpc.ErrInvalidLength},
		{"Autocorrelation empty dst", lpc.Autocorrelation(nil, good), lpc.ErrShortDst},
		{"Autocorrelation Inf", lpc.Autocorrelation(make([]float64, 2), []float64{math.Inf(-1)}), lpc.ErrInvalidInput},

		{"Residual short dst", lpc.Residual(make([]float64, 2), good, good), lpc.ErrShortDst},
		{"Residual empty a", lpc.Residual(make([]float64, 3), good, nil), lpc.ErrInvalidInput},
		{"Residual NaN a", lpc.Residual(make([]float64, 3), good, []float64{1, nan}), lpc.ErrInvalidInput},
		{"Residual NaN x", lpc.Residual(make([]float64, 2), []float64{1, nan}, good), lpc.ErrInvalidInput},

		{"Synthesize short dst", lpc.Synthesize(make([]float64, 2), good, good), lpc.ErrShortDst},
		{"Synthesize a0 zero", lpc.Synthesize(make([]float64, 3), good, []float64{0, 1}), lpc.ErrInvalidInput},
		{"Synthesize empty a", lpc.Synthesize(make([]float64, 3), good, nil), lpc.ErrInvalidInput},

		{"StepUp NaN", stepUpErr([]float64{0.5, nan}), lpc.ErrInvalidInput},
		{"StepDown empty", stepDownErr(nil), lpc.ErrInvalidInput},
		{"StepDown a0 zero", stepDownErr([]float64{0, 1}), lpc.ErrInvalidInput},
		{"StepDown unit k", stepDownErr([]float64{1, 0, 1}), lpc.ErrUnstable},
	}

	for _, tc := range tests {
		if !errors.Is(tc.err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, tc.err, tc.want)
		}
	}
}

func ldErr(r []float64, order int) error {
	_, err := lpc.LevinsonDurbin(r, order)

	return err
}

func ldIntoErr(a, k, r []float64) error {
	_, err := lpc.LevinsonDurbinInto(a, k, r)

	return err
}

func analyzeErr(x []float64, order int) error {
	_, err := lpc.Analyze(x, order)

	return err
}

func stepUpErr(k []float64) error {
	_, err := lpc.ReflectionToPredictor(k)

	return err
}

func stepDownErr(a []float64) error {
	_, err := lpc.PredictorToReflection(a)

	return err
}

func TestNoAllocations(t *testing.T) {
	x := noise(60, 1024)
	r := make([]float64, 17)
	a := make([]float64, 17)
	k := make([]float64, 16)
	e := make([]float64, len(x))
	y := make([]float64, len(x))

	allocs := testing.AllocsPerRun(20, func() {
		_ = lpc.Autocorrelation(r, x)
		_, _ = lpc.LevinsonDurbinInto(a, k, r)
		_ = lpc.Residual(e, x, a)
		_ = lpc.Synthesize(y, e, a)
	})
	if allocs != 0 {
		t.Fatalf("%.1f allocations per frame", allocs)
	}
}
