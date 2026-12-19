package separate_test

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/separate"
)

// randMatrix returns a rows × cols matrix of uniform values in [lo, lo+1).
func randMatrix(seed uint64, rows, cols int, lo float64) [][]float64 {
	rng := rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))
	m := make([][]float64, rows)

	for i := range m {
		m[i] = make([]float64, cols)
		for j := range m[i] {
			m[i][j] = lo + rng.Float64()
		}
	}

	return m
}

// exactProduct returns a random non-negative dictionary w0 (r × bins),
// activations h0 (r × frames) and their product v (frames × bins).
func exactProduct(t *testing.T, seed uint64, r, frames, bins int) (w0, h0, v [][]float64) {
	t.Helper()

	w0 = randMatrix(seed, r, bins, 0)
	h0 = randMatrix(seed+1, r, frames, 0)

	// Sparsify the activations a little so that the factorisation is
	// well identified, and keep every component active somewhere.
	for k := range h0 {
		for i := range h0[k] {
			if (i+k)%3 == 0 {
				h0[k][i] = 0
			}
		}
	}

	v, err := separate.Reconstruct(w0, h0)
	if err != nil {
		t.Fatal(err)
	}

	return w0, h0, v
}

func cloneMatrix(m [][]float64) [][]float64 {
	c := make([][]float64, len(m))
	for i := range m {
		c[i] = append([]float64(nil), m[i]...)
	}

	return c
}

// relFrobenius returns ‖got − want‖_F / ‖want‖_F.
func relFrobenius(got, want [][]float64) float64 {
	d, n := 0.0, 0.0

	for i := range want {
		for k := range want[i] {
			e := got[i][k] - want[i][k]
			d += e * e
			n += want[i][k] * want[i][k]
		}
	}

	return math.Sqrt(d / n)
}

func allFinite(ms ...[][]float64) bool {
	for _, m := range ms {
		for _, row := range m {
			for _, x := range row {
				if math.IsNaN(x) || math.IsInf(x, 0) {
					return false
				}
			}
		}
	}

	return true
}

func newNMF(t *testing.T, components int, opts ...separate.NMFOption) *separate.NMF {
	t.Helper()

	n, err := separate.NewNMF(components, opts...)
	if err != nil {
		t.Fatal(err)
	}

	return n
}

// costTrace runs single iterations one after another (warm-started) and
// returns the cost after each. Single iterations with tolerance 0 make the
// trace identical to the iterates of one long run.
func costTrace(t *testing.T, beta float64, mode separate.DictionaryMode, iters int) []float64 {
	t.Helper()

	const frames, bins, comps = 24, 20, 4

	v := randMatrix(7, frames, bins, 0)
	n := newNMF(t, comps, separate.WithBeta(beta), separate.WithMaxIterations(1),
		separate.WithTolerance(0), separate.WithSeed(3))

	w := randMatrix(11, comps, bins, 0.1)
	h := make([][]float64, comps)

	for k := range h {
		h[k] = make([]float64, frames)
	}

	actMode := separate.ActivationsRandom

	costs := make([]float64, 0, iters+1)

	for range iters {
		stats, err := n.FitInto(w, h, v, mode, actMode)
		if err != nil {
			t.Fatal(err)
		}

		if len(costs) == 0 {
			costs = append(costs, stats.InitialCost)
		}

		costs = append(costs, stats.Cost)

		if mode == separate.DictionaryRandom {
			mode = separate.DictionaryInitial
		}

		actMode = separate.ActivationsInitial
	}

	return costs
}

func TestNMFCostNonIncreasing(t *testing.T) {
	t.Parallel()

	for _, beta := range []float64{-0.5, 0, 0.5, 1, 1.5, 2, 3} {
		for _, mode := range []separate.DictionaryMode{separate.DictionaryRandom, separate.DictionaryFixed} {
			name := fmt.Sprintf("beta=%g/%s", beta, map[separate.DictionaryMode]string{
				separate.DictionaryRandom: "free", separate.DictionaryFixed: "fixed",
			}[mode])

			t.Run(name, func(t *testing.T) {
				t.Parallel()

				costs := costTrace(t, beta, mode, 150)

				if !(costs[len(costs)-1] < costs[0]) {
					t.Errorf("β=%g: cost did not fall: %g → %g", beta, costs[0], costs[len(costs)-1])
				}

				for i := 1; i < len(costs); i++ {
					if costs[i] > costs[i-1]*(1+1e-10) {
						t.Fatalf("β=%g: cost rose at iteration %d: %.17g → %.17g", beta, i, costs[i-1], costs[i])
					}
				}
			})
		}
	}
}

func TestNMFSingleRunMatchesTrace(t *testing.T) {
	t.Parallel()

	// One run of 30 iterations equals 30 warm-started runs of one.
	const frames, bins, comps = 24, 20, 4

	v := randMatrix(7, frames, bins, 0)
	n := newNMF(t, comps, separate.WithBeta(0.5), separate.WithMaxIterations(30),
		separate.WithTolerance(0), separate.WithSeed(3))

	w := randMatrix(11, comps, bins, 0.1)
	h := randMatrix(12, comps, frames, 0)

	stats, err := n.FitInto(w, h, v, separate.DictionaryRandom, separate.ActivationsRandom)
	if err != nil {
		t.Fatal(err)
	}

	costs := costTrace(t, 0.5, separate.DictionaryRandom, 30)

	if stats.Iterations != 30 || stats.Converged {
		t.Errorf("stats = %+v, want 30 iterations, not converged", stats)
	}

	if d := math.Abs(stats.Cost-costs[30]) / costs[30]; d > 1e-12 {
		t.Errorf("cost %g, trace %g", stats.Cost, costs[30])
	}
}

func TestNMFFitsExactProduct(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		beta float64
		tol  float64
	}{
		// Multiplicative updates converge slowly; after 3000 iterations
		// the worst of seeds 1–5 is at 0.0066 relative error.
		{"KL", separate.BetaKL, 1e-2},
		{"IS", separate.BetaIS, 1e-2},
		{"Euclidean", separate.BetaEuclidean, 1e-2},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, _, v := exactProduct(t, 21, 3, 40, 32)
			n := newNMF(t, 3, separate.WithBeta(tc.beta), separate.WithMaxIterations(3000),
				separate.WithTolerance(0), separate.WithSeed(5))

			w, h, stats, err := n.Fit(v)
			if err != nil {
				t.Fatal(err)
			}

			vhat, err := separate.Reconstruct(w, h)
			if err != nil {
				t.Fatal(err)
			}

			if e := relFrobenius(vhat, v); e > tc.tol {
				t.Errorf("relative reconstruction error %g > %g (%d iterations, cost %g)",
					e, tc.tol, stats.Iterations, stats.Cost)
			}

			// Free dictionaries are normalised to unit-sum atoms.
			for k, row := range w {
				s := 0.0
				for _, x := range row {
					s += x
				}

				if math.Abs(s-1) > 1e-12 {
					t.Errorf("atom %d sums to %g", k, s)
				}
			}
		})
	}
}

func TestNMFFixedDictionaryRecoversActivations(t *testing.T) {
	t.Parallel()

	// Activations in [0.2, 1.2): the optimum is interior, where the
	// multiplicative updates converge linearly. (Exact zeros are reached
	// only as 1/iterations.)
	w0 := randMatrix(31, 3, 32, 0)
	h0 := randMatrix(32, 3, 40, 0.2)

	v, err := separate.Reconstruct(w0, h0)
	if err != nil {
		t.Fatal(err)
	}

	for _, beta := range []float64{separate.BetaIS, separate.BetaKL, separate.BetaEuclidean} {
		w := cloneMatrix(w0)

		n := newNMF(t, 3, separate.WithBeta(beta), separate.WithMaxIterations(1000),
			separate.WithTolerance(0), separate.WithSeed(1))

		h, stats, err := n.FitActivations(v, w)
		if err != nil {
			t.Fatal(err)
		}

		for k := range w0 {
			for f := range w0[k] {
				if math.Float64bits(w[k][f]) != math.Float64bits(w0[k][f]) {
					t.Fatalf("β=%g: dictionary modified at %d,%d", beta, k, f)
				}
			}
		}

		// Itakura–Saito stalls first: its cost r − log r − 1 rounds to
		// zero once r = x/y is within ~1e-8 of 1.
		maxErr := 0.0

		for k := range h0 {
			for i := range h0[k] {
				maxErr = math.Max(maxErr, math.Abs(h[k][i]-h0[k][i])/h0[k][i])
			}
		}

		if maxErr > 1e-6 {
			t.Errorf("β=%g: max activation error %g (%d iterations)", beta, maxErr, stats.Iterations)
		}
	}
}

func TestNMFDeterministicSeed(t *testing.T) {
	t.Parallel()

	v := randMatrix(41, 20, 16, 0)

	run := func(seed uint64) ([][]float64, [][]float64) {
		n := newNMF(t, 3, separate.WithSeed(seed), separate.WithMaxIterations(20))

		w, h, _, err := n.Fit(v)
		if err != nil {
			t.Fatal(err)
		}

		return w, h
	}

	w1, h1 := run(9)
	w2, h2 := run(9)
	w3, _ := run(10)

	if !bitEqual(w1, w2) || !bitEqual(h1, h2) {
		t.Error("same seed gave different results")
	}

	if bitEqual(w1, w3) {
		t.Error("different seeds gave the same dictionary")
	}

	// A reused object gives the same result again.
	n := newNMF(t, 3, separate.WithSeed(9), separate.WithMaxIterations(20))

	for range 2 {
		w, h, _, err := n.Fit(v)
		if err != nil {
			t.Fatal(err)
		}

		if !bitEqual(w, w1) || !bitEqual(h, h1) {
			t.Error("reused NMF gave a different result")
		}
	}
}

func bitEqual(a, b [][]float64) bool {
	if len(a) != len(b) {
		return false
	}

	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}

		for k := range a[i] {
			if math.Float64bits(a[i][k]) != math.Float64bits(b[i][k]) {
				return false
			}
		}
	}

	return true
}

func TestNMFClone(t *testing.T) {
	t.Parallel()

	v1 := randMatrix(51, 20, 16, 0)
	v2 := randMatrix(52, 30, 12, 0)

	n := newNMF(t, 3, separate.WithBeta(separate.BetaIS), separate.WithMaxIterations(15), separate.WithSeed(4))
	c := n.Clone()

	if c.Components() != 3 || c.Beta() != separate.BetaIS {
		t.Fatalf("clone has %d components, β=%g", c.Components(), c.Beta())
	}

	w1, h1, _, err := n.Fit(v1)
	if err != nil {
		t.Fatal(err)
	}

	// Using the clone with another shape must not disturb the original.
	_, _, _, err = c.Fit(v2)
	if err != nil {
		t.Fatal(err)
	}

	w2, h2, _, err := n.Fit(v1)
	if err != nil {
		t.Fatal(err)
	}

	wc, hc, _, err := c.Fit(v1)
	if err != nil {
		t.Fatal(err)
	}

	if !bitEqual(w1, w2) || !bitEqual(h1, h2) || !bitEqual(w1, wc) || !bitEqual(h1, hc) {
		t.Error("clone is not independent or not equivalent")
	}

	done := make(chan struct{})

	go func() {
		defer close(done)

		_, _, _, _ = c.Fit(v2)
	}()

	_, _, _, err = n.Fit(v1)
	if err != nil {
		t.Error(err)
	}

	<-done
}

func TestNMFZerosAreFinite(t *testing.T) {
	t.Parallel()

	const frames, bins = 16, 12

	v := randMatrix(61, frames, bins, 0)
	clear(v[0])
	clear(v[7])

	for i := range v {
		v[i][3] = 0
		v[i][bins-1] = 0
	}

	zero := make([][]float64, frames)
	for i := range zero {
		zero[i] = make([]float64, bins)
	}

	for _, beta := range []float64{-1, 0, 0.5, 1, 1.5, 2, 3} {
		for _, in := range [][][]float64{v, zero} {
			n := newNMF(t, 3, separate.WithBeta(beta), separate.WithMaxIterations(200), separate.WithTolerance(0))

			w, h, stats, err := n.Fit(in)
			if err != nil {
				t.Fatal(err)
			}

			if !allFinite(w, h) || math.IsNaN(stats.Cost) || math.IsInf(stats.Cost, 0) {
				t.Errorf("β=%g: non-finite output (cost %g)", beta, stats.Cost)
			}

			// A fixed dictionary with a zero atom must not produce NaN.
			wz := randMatrix(62, 3, bins, 0)
			clear(wz[1])

			hz, stats, err := n.FitActivations(in, wz)
			if err != nil {
				t.Fatal(err)
			}

			if !allFinite(hz) || math.IsNaN(stats.Cost) || math.IsInf(stats.Cost, 0) {
				t.Errorf("β=%g fixed: non-finite output (cost %g)", beta, stats.Cost)
			}
		}
	}
}

func TestNMFSuppliedInitialValues(t *testing.T) {
	t.Parallel()

	_, _, v := exactProduct(t, 71, 3, 30, 20)
	n := newNMF(t, 3, separate.WithMaxIterations(200), separate.WithTolerance(0))

	w, h, _, err := n.Fit(v)
	if err != nil {
		t.Fatal(err)
	}

	// Warm start from a converged factorisation: the cost must not rise and
	// the supplied initial dictionary is updated (and stays normalised).
	before, err := separate.Reconstruct(w, h)
	if err != nil {
		t.Fatal(err)
	}

	c0, err := separate.BetaDivergence(v, before, separate.BetaKL)
	if err != nil {
		t.Fatal(err)
	}

	stats, err := n.FitInto(w, h, v, separate.DictionaryInitial, separate.ActivationsInitial)
	if err != nil {
		t.Fatal(err)
	}

	if math.Abs(stats.InitialCost-c0) > 1e-9*c0 {
		t.Errorf("initial cost %g, want the cost of the supplied factors %g", stats.InitialCost, c0)
	}

	if stats.Cost > stats.InitialCost {
		t.Errorf("warm start raised the cost: %g → %g", stats.InitialCost, stats.Cost)
	}

	// Supplied activations with random dictionary: activations are used as
	// given (not overwritten before the first update).
	h2 := cloneMatrix(h)
	w2 := cloneMatrix(w)

	one := newNMF(t, 3, separate.WithMaxIterations(1), separate.WithTolerance(0))

	_, err = one.FitInto(w2, h2, v, separate.DictionaryRandom, separate.ActivationsInitial)
	if err != nil {
		t.Fatal(err)
	}

	if bitEqual(w2, w) {
		t.Error("random dictionary was not drawn")
	}
}

func TestNMFReportedCostMatchesBetaDivergence(t *testing.T) {
	t.Parallel()

	v := randMatrix(81, 20, 16, 0.5)

	for _, beta := range []float64{0, 0.5, 1, 2, 3} {
		n := newNMF(t, 4, separate.WithBeta(beta), separate.WithMaxIterations(25))

		w, h, stats, err := n.Fit(v)
		if err != nil {
			t.Fatal(err)
		}

		vhat, err := separate.Reconstruct(w, h)
		if err != nil {
			t.Fatal(err)
		}

		c, err := separate.BetaDivergence(v, vhat, beta)
		if err != nil {
			t.Fatal(err)
		}

		if math.Abs(c-stats.Cost) > 1e-9*c {
			t.Errorf("β=%g: reported cost %g, BetaDivergence %g", beta, stats.Cost, c)
		}
	}
}

func TestNMFStopsOnTolerance(t *testing.T) {
	t.Parallel()

	v := randMatrix(91, 20, 16, 0)
	n := newNMF(t, 3, separate.WithMaxIterations(5000), separate.WithTolerance(1e-4))

	_, _, stats, err := n.Fit(v)
	if err != nil {
		t.Fatal(err)
	}

	if !stats.Converged || stats.Iterations >= 5000 || stats.Iterations < 1 {
		t.Errorf("stats = %+v, want convergence before the limit", stats)
	}
}

func TestBetaDivergence(t *testing.T) {
	t.Parallel()

	x := [][]float64{{1, 2}, {0, 4}}
	y := [][]float64{{2, 2}, {3, 1}}

	ln2, ln4 := math.Log(2), math.Log(4)

	tests := []struct {
		beta float64
		want float64
	}{
		// ½(x−y)²: 0.5 + 0 + 4.5 + 4.5
		{2, 9.5},
		// x·log(x/y) − x + y: (ln(1/2) + 1) + 0 + 3 + (4·ln4 − 3)
		{1, -ln2 + 1 + 3 + 4*ln4 - 3},
		// x/y − log(x/y) − 1 with x = 0 → +Inf
		{0, math.Inf(1)},
		// (x^β + (β−1)·y^β − β·x·y^(β−1)) / (β(β−1)) at β = 3
		{3, (1+2*8-3*4)/6.0 + 0 + 2*27/6.0 + (64+2-3*4)/6.0},
	}

	for _, tc := range tests {
		got, err := separate.BetaDivergence(x, y, tc.beta)
		if err != nil {
			t.Fatal(err)
		}

		if math.IsInf(tc.want, 1) {
			if !math.IsInf(got, 1) {
				t.Errorf("β=%g: got %g, want +Inf", tc.beta, got)
			}

			continue
		}

		if math.Abs(got-tc.want) > 1e-12*math.Abs(tc.want) {
			t.Errorf("β=%g: got %.17g, want %.17g", tc.beta, got, tc.want)
		}
	}

	// Itakura–Saito on positive data: x/y − log(x/y) − 1.
	xp := [][]float64{{1, 2}, {3, 4}}

	got, err := separate.BetaDivergence(xp, y, 0)
	if err != nil {
		t.Fatal(err)
	}

	want := (0.5 + ln2 - 1) + 0 + (1 - 0 - 1) + (4 - ln4 - 1)
	if math.Abs(got-want) > 1e-12 {
		t.Errorf("IS: got %.17g, want %.17g", got, want)
	}

	// Zero for identical inputs (including zeros), positive otherwise.
	for _, beta := range []float64{-1, 0, 0.5, 1, 1.5, 2, 3} {
		d, err := separate.BetaDivergence(x, x, beta)
		if err != nil || d != 0 {
			t.Errorf("β=%g: D(x|x) = %g, %v", beta, d, err)
		}

		d, err = separate.BetaDivergence(xp, y, beta)
		if err != nil || !(d > 0) {
			t.Errorf("β=%g: D(x|y) = %g, %v, want > 0", beta, d, err)
		}

		// KL d(0|y) = y, finite for β > 0.
		d, err = separate.BetaDivergence([][]float64{{0}}, [][]float64{{2}}, beta)
		if err != nil {
			t.Fatal(err)
		}

		if beta > 0 && math.Abs(d-math.Pow(2, beta)/beta) > 1e-12 {
			t.Errorf("β=%g: d(0|2) = %g, want %g", beta, d, math.Pow(2, beta)/beta)
		}

		if beta <= 0 && !math.IsInf(d, 1) {
			t.Errorf("β=%g: d(0|2) = %g, want +Inf", beta, d)
		}
	}
}

// TestBetaDivergenceNearLimits compares β next to 0 and 1, where the direct
// formula is 0/0, with reference values computed in 80-digit arithmetic.
func TestBetaDivergenceNearLimits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		x, y, beta, want float64
	}{
		{1, 2, -1e-16, 0.19314718055994531},
		{1, 2, 1e-16, 0.19314718055994531},
		{1, 2, -1e-08, 0.19314717969194434},
		{1, 2, 1e-08, 0.19314718142794629},
		{1, 2, -0.01, 0.19228139463157615},
		{1, 2, 0.01, 0.19401740469042575},
		{1, 2, 0.9999999999999998, 0.30685281944005466},
		{1, 2, 1.0000000000000002, 0.30685281944005471},
		{1, 2, 0.99999999, 0.30685281797937614},
		{1, 2, 1.00000001, 0.30685282090073324},
		{1, 2, 0.99, 0.30539599913194548},
		{1, 2, 1.01, 0.30831737067805737},
		{3, 0.5, -1e-16, 3.208240530771945},
		{3, 0.5, 1e-16, 3.208240530771945},
		{3, 0.5, -1e-08, 3.2082405369793783},
		{3, 0.5, 1e-08, 3.2082405245645114},
		{3, 0.5, -0.01, 3.2144783780483013},
		{3, 0.5, 0.01, 3.2020634617206167},
		{3, 0.5, 0.9999999999999998, 2.8752784076841649},
		{3, 0.5, 1.0000000000000002, 2.8752784076841649},
		{3, 0.5, 0.99999999, 2.8752784082108302},
		{3, 0.5, 1.00000001, 2.8752784071574995},
		{3, 0.5, 0.99, 2.8758332224471026},
		{3, 0.5, 1.01, 2.8747799125274427},
		{1e-12, 1, -1e-16, 26.631021115929585},
		{1e-12, 1, 1e-16, 26.631021115929514},
		{1e-12, 1, -1e-08, 26.631024666986292},
		{1e-12, 1, 1e-08, 26.631017564873435},
		{1e-12, 1, -0.01, 30.520469164001693},
		{1e-12, 1, 0.01, 23.376002522305679},
		{1e-12, 1, 0.9999999999999998, 0.99999999997136924},
		{1e-12, 1, 1.0000000000000002, 0.99999999997136879},
		{1e-12, 1, 0.99999999, 1.0000000099713691},
		{1e-12, 1, 1.00000001, 0.99999998997136919},
		{1e-12, 1, 0.99, 1.0101010100678529},
		{1e-12, 1, 1.01, 0.99009900987609678},
		{1, 1e-12, -1e-16, 999999999971.3717},
		{1, 1e-12, 1e-16, 999999999971.36633},
		{1, 1e-12, -1e-08, 1000000266281.6157},
		{1, 1e-12, 1e-08, 999999733661.19336},
		{1, 1e-12, -0.01, 1305204691607.1914},
		{1, 1e-12, 0.01, 766239974751.80103},
		{1, 1e-12, 0.9999999999999998, 26.631021115929634},
		{1, 1e-12, 1.0000000000000002, 26.631021115929464},
		{1, 1e-12, 0.99999999, 26.631024923296557},
		{1, 1e-12, 1.00000001, 26.631017308563283},
		{1, 1e-12, 0.99, 30.815572845541034},
		{1, 1e-12, 1.01, 23.15214348718138},
		{1.000001, 1, -1e-16, 4.9999966658465007e-13},
		{1.000001, 1, 1e-16, 4.9999966658465007e-13},
		{1.000001, 1, -1e-08, 4.9999966658464846e-13},
		{1.000001, 1, 1e-08, 4.9999966658465179e-13},
		{1.000001, 1, -0.01, 4.9999966491798555e-13},
		{1.000001, 1, 0.01, 4.999996682513147e-13},
		{1.000001, 1, 0.9999999999999998, 4.9999983325115003e-13},
		{1.000001, 1, 1.0000000000000002, 4.9999983325115003e-13},
		{1.000001, 1, 0.99999999, 4.9999983325114841e-13},
		{1.000001, 1, 1.00000001, 4.9999983325115174e-13},
		{1.000001, 1, 0.99, 4.9999983158448469e-13},
		{1.000001, 1, 1.01, 4.9999983491781546e-13},
	}

	for _, tc := range tests {
		got, err := separate.BetaDivergence([][]float64{{tc.x}}, [][]float64{{tc.y}}, tc.beta)
		if err != nil {
			t.Fatal(err)
		}

		// Near x = y the value is the small difference of terms of size
		// |x−y|, which limits the relative accuracy.
		tol := 1e-13*tc.want + 1e-15*math.Abs(tc.x-tc.y)
		if !(math.Abs(got-tc.want) <= tol) {
			t.Errorf("d(%g|%g), β=%.17g: got %.17g, want %.17g", tc.x, tc.y, tc.beta, got, tc.want)
		}
	}
}

// TestBetaDivergenceNearLimitsNonNegative checks x ≈ y, where the divergence
// itself vanishes.
func TestBetaDivergenceNearLimitsNonNegative(t *testing.T) {
	t.Parallel()

	for _, limit := range []float64{separate.BetaIS, separate.BetaKL} {
		for _, offset := range []float64{-1e-2, -1e-8, -2.5e-16, 2.5e-16, 1e-8, 1e-2} {
			for _, rel := range []float64{-1e-3, -1e-8, -1e-15, 1e-15, 1e-8, 1e-3} {
				beta, y := limit+offset, 3.0
				x := y * (1 + rel)

				got, err := separate.BetaDivergence([][]float64{{x}}, [][]float64{{y}}, beta)
				if err != nil {
					t.Fatal(err)
				}

				if !(got >= 0 && got <= 10*rel*rel) {
					t.Errorf("d(%.17g|%g), β=%.17g: got %g, want in [0, %g]", x, y, beta, got, 10*rel*rel)
				}
			}
		}
	}
}

// TestNMFNearLimitBetas checks that a β next to 0 or 1 fits like the limit
// itself instead of stopping early on a wrong cost.
func TestNMFNearLimitBetas(t *testing.T) {
	t.Parallel()

	v := [][]float64{{1, 2, 3}, {4, 3, 2}, {1, 2, 1}}

	for _, limit := range []float64{separate.BetaIS, separate.BetaKL} {
		_, _, want, err := newNMF(t, 2, separate.WithBeta(limit)).Fit(v)
		if err != nil {
			t.Fatal(err)
		}

		for _, offset := range []float64{-1e-12, -2.5e-16, 2.5e-16, 1e-12} {
			beta := limit + offset

			_, _, got, err := newNMF(t, 2, separate.WithBeta(beta)).Fit(v)
			if err != nil {
				t.Fatal(err)
			}

			if got.Iterations != want.Iterations || got.Converged != want.Converged ||
				math.Abs(got.Cost-want.Cost) > 1e-9*want.Cost {
				t.Errorf("β=%.17g: stats %+v, want %+v as for β=%g", beta, got, want, limit)
			}
		}
	}
}

func TestBetaDivergenceErrors(t *testing.T) {
	t.Parallel()

	ok := [][]float64{{1, 2}}

	tests := []struct {
		name string
		x, y [][]float64
		beta float64
		want error
	}{
		{"shape", ok, [][]float64{{1}}, 1, separate.ErrShapeMismatch},
		{"rows", ok, [][]float64{{1, 2}, {3, 4}}, 1, separate.ErrShapeMismatch},
		{"negative", [][]float64{{-1, 2}}, ok, 1, separate.ErrInvalidValue},
		{"nan", ok, [][]float64{{math.NaN(), 2}}, 1, separate.ErrInvalidValue},
		{"inf", ok, [][]float64{{math.Inf(1), 2}}, 1, separate.ErrInvalidValue},
		{"beta", ok, ok, math.NaN(), separate.ErrInvalidBeta},
	}

	for _, tc := range tests {
		_, err := separate.BetaDivergence(tc.x, tc.y, tc.beta)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestReconstructComponents(t *testing.T) {
	t.Parallel()

	w := randMatrix(101, 3, 10, 0)
	h := randMatrix(102, 3, 8, 0)

	full, err := separate.Reconstruct(w, h)
	if err != nil {
		t.Fatal(err)
	}

	if len(full) != 8 || len(full[0]) != 10 {
		t.Fatalf("shape %d × %d, want 8 × 10", len(full), len(full[0]))
	}

	parts, err := separate.ReconstructComponents(w, h)
	if err != nil {
		t.Fatal(err)
	}

	for i := range full {
		for f := range full[i] {
			s := 0.0
			for k := range parts {
				s += parts[k][i][f]
			}

			if math.Abs(s-full[i][f]) > 1e-14*full[i][f] {
				t.Fatalf("components sum to %g at %d,%d, model %g", s, i, f, full[i][f])
			}

			if want := w[1][f] * h[1][i]; math.Abs(parts[1][i][f]-want) > 1e-15 {
				t.Fatalf("component 1 at %d,%d is %g, want %g", i, f, parts[1][i][f], want)
			}
		}
	}

	// The components feed SoftMasks directly: masks of power 1 on power
	// estimates are Wiener gains that sum to one.
	masks := make([][][]float64, len(parts))
	for k := range masks {
		masks[k] = cloneMatrix(parts[k])
	}

	err = separate.SoftMasks(masks, parts, 1)
	if err != nil {
		t.Fatal(err)
	}

	for i := range full {
		for f := range full[i] {
			if want := parts[0][i][f] / full[i][f]; math.Abs(masks[0][i][f]-want) > 1e-12 {
				t.Fatalf("mask %g, want %g", masks[0][i][f], want)
			}
		}
	}

	// Into variants check shapes.
	err = separate.ReconstructInto(full[:3], w, h)
	if !errors.Is(err, separate.ErrShapeMismatch) {
		t.Errorf("ReconstructInto with wrong shape: %v", err)
	}

	err = separate.ReconstructComponentsInto(parts[:2], w, h)
	if !errors.Is(err, separate.ErrShapeMismatch) {
		t.Errorf("ReconstructComponentsInto with wrong count: %v", err)
	}

	_, err = separate.Reconstruct(w, h[:2])
	if !errors.Is(err, separate.ErrShapeMismatch) {
		t.Errorf("Reconstruct with mismatched components: %v", err)
	}

	_, err = separate.Reconstruct([][]float64{{1, 2}, {3}}, [][]float64{{1}, {1}})
	if !errors.Is(err, separate.ErrShapeMismatch) {
		t.Errorf("Reconstruct with ragged dictionary: %v", err)
	}
}

func TestNMFOptionErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		comps int
		opt   separate.NMFOption
		want  error
	}{
		{"nil", 2, nil, separate.ErrNilOption},
		{"zero rank", 0, separate.WithBeta(1), separate.ErrInvalidRank},
		{"negative rank", -2, separate.WithBeta(1), separate.ErrInvalidRank},
		{"nan beta", 2, separate.WithBeta(math.NaN()), separate.ErrInvalidBeta},
		{"inf beta", 2, separate.WithBeta(math.Inf(-1)), separate.ErrInvalidBeta},
		{"zero iterations", 2, separate.WithMaxIterations(0), separate.ErrInvalidIterations},
		{"negative tolerance", 2, separate.WithTolerance(-1e-3), separate.ErrInvalidTolerance},
		{"nan tolerance", 2, separate.WithTolerance(math.NaN()), separate.ErrInvalidTolerance},
		{"zero floor", 2, separate.WithFloor(0), separate.ErrInvalidFloor},
		{"inf floor", 2, separate.WithFloor(math.Inf(1)), separate.ErrInvalidFloor},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			n, err := separate.NewNMF(tc.comps, tc.opt)
			if !errors.Is(err, tc.want) || n != nil {
				t.Fatalf("got %v, %v; want %v", n, err, tc.want)
			}
		})
	}
}

func TestNMFInputErrors(t *testing.T) {
	t.Parallel()

	n := newNMF(t, 2)
	good := randMatrix(111, 6, 5, 0)

	tests := []struct {
		name string
		v    [][]float64
		want error
	}{
		{"empty", nil, separate.ErrShapeMismatch},
		{"empty frames", [][]float64{{}, {}}, separate.ErrShapeMismatch},
		{"ragged", [][]float64{{1, 2}, {3}}, separate.ErrShapeMismatch},
		{"negative", [][]float64{{1, -2}, {3, 4}}, separate.ErrInvalidValue},
		{"nan", [][]float64{{1, math.NaN()}, {3, 4}}, separate.ErrInvalidValue},
		{"inf", [][]float64{{1, 2}, {math.Inf(1), 4}}, separate.ErrInvalidValue},
	}

	for _, tc := range tests {
		_, _, _, err := n.Fit(tc.v)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}

	// Dictionary of the wrong shape, or with bad values.
	badW := []struct {
		name string
		w    [][]float64
		want error
	}{
		{"too few atoms", randMatrix(1, 1, 5, 0), separate.ErrShapeMismatch},
		{"too many atoms", randMatrix(1, 3, 5, 0), separate.ErrShapeMismatch},
		{"wrong bins", randMatrix(1, 2, 4, 0), separate.ErrShapeMismatch},
		{"ragged", [][]float64{{1, 2, 3, 4, 5}, {1, 2}}, separate.ErrShapeMismatch},
		{"negative", [][]float64{{1, 2, 3, 4, 5}, {1, 2, -3, 4, 5}}, separate.ErrInvalidValue},
		{"nan", [][]float64{{1, 2, 3, 4, math.NaN()}, {1, 2, 3, 4, 5}}, separate.ErrInvalidValue},
	}

	for _, tc := range badW {
		_, _, err := n.FitActivations(good, tc.w)
		if !errors.Is(err, tc.want) {
			t.Errorf("dictionary %s: got %v, want %v", tc.name, err, tc.want)
		}
	}

	// Activations of the wrong shape or with bad supplied values.
	w := randMatrix(2, 2, 5, 0)

	_, err := n.FitInto(w, randMatrix(3, 2, 5, 0), good, separate.DictionaryFixed, separate.ActivationsRandom)
	if !errors.Is(err, separate.ErrShapeMismatch) {
		t.Errorf("activations of the wrong length: %v", err)
	}

	hBad := randMatrix(3, 2, 6, 0)
	hBad[1][2] = -1

	_, err = n.FitInto(w, hBad, good, separate.DictionaryFixed, separate.ActivationsInitial)
	if !errors.Is(err, separate.ErrInvalidValue) {
		t.Errorf("negative initial activation: %v", err)
	}

	// Supplied initial dictionary values are validated, random ones not.
	wBad := randMatrix(2, 2, 5, 0)
	wBad[0][0] = math.Inf(1)

	_, err = n.FitInto(wBad, randMatrix(3, 2, 6, 0), good, separate.DictionaryInitial, separate.ActivationsRandom)
	if !errors.Is(err, separate.ErrInvalidValue) {
		t.Errorf("infinite initial dictionary: %v", err)
	}

	_, err = n.FitInto(wBad, randMatrix(3, 2, 6, 0), good, separate.DictionaryRandom, separate.ActivationsRandom)
	if err != nil {
		t.Errorf("random dictionary must ignore the contents: %v", err)
	}

	// Unknown modes.
	_, err = n.FitInto(w, randMatrix(3, 2, 6, 0), good, separate.DictionaryMode(9), separate.ActivationsRandom)
	if !errors.Is(err, separate.ErrInvalidMode) {
		t.Errorf("unknown dictionary mode: %v", err)
	}

	_, err = n.FitInto(w, randMatrix(3, 2, 6, 0), good, separate.DictionaryFixed, separate.ActivationMode(-1))
	if !errors.Is(err, separate.ErrInvalidMode) {
		t.Errorf("unknown activation mode: %v", err)
	}
}

func TestNMFFitIntoDoesNotAllocate(t *testing.T) {
	v := randMatrix(121, 30, 24, 0)
	n := newNMF(t, 4, separate.WithBeta(separate.BetaIS), separate.WithMaxIterations(5), separate.WithTolerance(0))

	w, h, _, err := n.Fit(v)
	if err != nil {
		t.Fatal(err)
	}

	allocs := testing.AllocsPerRun(10, func() {
		_, err := n.FitInto(w, h, v, separate.DictionaryRandom, separate.ActivationsRandom)
		if err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Errorf("FitInto allocates %g times per run", allocs)
	}
}
