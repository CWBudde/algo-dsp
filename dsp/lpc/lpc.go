package lpc

import (
	"fmt"
	"math"
)

const (
	// singularTolerance is the prediction-error power, relative to r[0], at
	// or below which the recursion treats the autocorrelation as singular.
	singularTolerance = 1e-12
	// reflectionTolerance is how far above 1 a reflection coefficient may
	// lie, from rounding, before the autocorrelation is rejected.
	reflectionTolerance = 1e-8
)

// Model is a linear predictor of order p = len(A)-1. See the package
// documentation for the sign convention.
type Model struct {
	// A is the prediction-error filter [1, a_1, ..., a_p].
	A []float64
	// K holds the reflection coefficients k_1..k_p, with k_m = a_m of the
	// order-m predictor.
	K []float64
	// Err is the final prediction-error power E_p, in the units of r[0].
	Err float64
}

// Order returns the prediction order p.
func (m Model) Order() int { return len(m.A) - 1 }

// LevinsonDurbin solves the order-p normal equations
//
//	sum_{j=1}^{p} a_j r[|i-j|] = -r[i],  i = 1..p
//
// from the autocorrelation lags r[0..order] (further lags are ignored) and
// returns the predictor, the reflection coefficients and the final
// prediction-error power. order must be in 0..len(r)-1, r[0] must be > 0 and
// all used lags finite. A singular autocorrelation ends the recursion early
// as described in the package documentation.
func LevinsonDurbin(r []float64, order int) (Model, error) {
	if order < 0 || order >= len(r) {
		return Model{}, fmt.Errorf("%w: order %d with %d lags", ErrInvalidOrder, order, len(r))
	}

	m := Model{A: make([]float64, order+1), K: make([]float64, order)}

	e, err := LevinsonDurbinInto(m.A, m.K, r)
	if err != nil {
		return Model{}, err
	}

	m.Err = e

	return m, nil
}

// LevinsonDurbinInto is [LevinsonDurbin] without allocation: the order is
// p = len(a)-1, the predictor is written to a (a[0] = 1), the reflection
// coefficients to k[:p] and the final prediction-error power is returned.
// len(a) must be >= 1, len(r) >= p+1 and len(k) >= p.
func LevinsonDurbinInto(a, k, r []float64) (float64, error) {
	p := len(a) - 1
	if p < 0 || len(r) < p+1 {
		return 0, fmt.Errorf("%w: predictor length %d with %d lags", ErrInvalidOrder, len(a), len(r))
	}

	if len(k) < p {
		return 0, fmt.Errorf("%w: k has %d values, need %d", ErrShortDst, len(k), p)
	}

	for i, v := range r[:p+1] {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, fmt.Errorf("%w: r[%d] is %g", ErrInvalidInput, i, v)
		}
	}

	if r[0] <= 0 {
		return 0, fmt.Errorf("%w: r[0] = %g", ErrNotPositiveDefinite, r[0])
	}

	a[0] = 1
	clear(a[1:])
	clear(k[:p])

	e := r[0]

	for m := 1; m <= p; m++ {
		acc := r[m]
		for j := 1; j < m; j++ {
			acc += a[j] * r[m-j]
		}

		km := -acc / e

		if math.Abs(km) > 1 {
			if math.Abs(km) > 1+reflectionTolerance {
				return 0, fmt.Errorf("%w: |k_%d| = %g", ErrNotPositiveDefinite, m, math.Abs(km))
			}

			km = math.Copysign(1, km)
		}

		stepUp(a, km, m)
		k[m-1] = km

		e *= 1 - km*km
		if e <= singularTolerance*r[0] {
			// Exact prediction at order m; higher stages stay zero.
			return 0, nil
		}
	}

	return e, nil
}

// stepUp applies stage m of the step-up recursion to a[1..m-1] in place and
// sets a[m] = km.
func stepUp(a []float64, km float64, m int) {
	for i, j := 1, m-1; i <= j; i, j = i+1, j-1 {
		if i == j {
			a[i] += km * a[i]

			continue
		}

		ai, aj := a[i], a[j]
		a[i] = ai + km*aj
		a[j] = aj + km*ai
	}

	a[m] = km
}

// Autocorrelation writes the biased autocorrelation estimate
// r[k] = (1/N) sum_{n=k}^{N-1} x[n] x[n-k], N = len(x), for the lags
// k = 0..len(dst)-1 into dst. Lags >= N are zero. x is used as given: apply
// any analysis window before calling. Autocorrelation does not allocate.
func Autocorrelation(dst, x []float64) error {
	if len(dst) == 0 {
		return fmt.Errorf("%w: dst is empty", ErrShortDst)
	}

	if len(x) == 0 {
		return fmt.Errorf("%w: signal is empty", ErrInvalidLength)
	}

	err := checkFinite(x, "x")
	if err != nil {
		return err
	}

	scale := 1 / float64(len(x))

	for lag := range dst {
		acc := 0.0
		for n := lag; n < len(x); n++ {
			acc += x[n] * x[n-lag]
		}

		dst[lag] = acc * scale
	}

	return nil
}

// Analyze computes the order-p linear predictor of the block x with the
// autocorrelation method: [Autocorrelation] followed by [LevinsonDurbin].
// len(x) must exceed order. Windowing is the caller's job. Model.Err is the
// mean-square prediction error per sample. A silent block is rejected with
// [ErrNotPositiveDefinite].
func Analyze(x []float64, order int) (Model, error) {
	if order < 0 {
		return Model{}, fmt.Errorf("%w: order %d", ErrInvalidOrder, order)
	}

	if len(x) <= order {
		return Model{}, fmt.Errorf("%w: %d samples for order %d", ErrInvalidLength, len(x), order)
	}

	r := make([]float64, order+1)

	err := Autocorrelation(r, x)
	if err != nil {
		return Model{}, err
	}

	return LevinsonDurbin(r, order)
}

// Residual applies the prediction-error (analysis) FIR filter A(z) to x with
// zero initial state, writing e[n] = sum_{k=0}^{p} a[k] x[n-k] into
// dst[:len(x)]. dst may be x itself. Residual does not allocate.
func Residual(dst, x, a []float64) error {
	err := checkFilter(dst, x, a, false)
	if err != nil {
		return err
	}

	// Backwards, so that dst may alias x.
	for n := len(x) - 1; n >= 0; n-- {
		acc := 0.0
		for k := min(len(a)-1, n); k >= 0; k-- {
			acc += a[k] * x[n-k]
		}

		dst[n] = acc
	}

	return nil
}

// Synthesize applies the all-pole synthesis filter 1/A(z) to e with zero
// initial state, writing y[n] = (e[n] - sum_{k=1}^{p} a[k] y[n-k]) / a[0]
// into dst[:len(e)]. It inverts [Residual]. a[0] must be non-zero. dst may be
// e itself. Synthesize does not allocate.
func Synthesize(dst, e, a []float64) error {
	err := checkFilter(dst, e, a, true)
	if err != nil {
		return err
	}

	inv := 1 / a[0]

	for n := range e {
		acc := e[n]
		for k := 1; k < len(a) && k <= n; k++ {
			acc -= a[k] * dst[n-k]
		}

		dst[n] = acc * inv
	}

	return nil
}

func checkFilter(dst, x, a []float64, needLeading bool) error {
	if len(a) == 0 {
		return fmt.Errorf("%w: empty coefficient slice", ErrInvalidInput)
	}

	if needLeading && a[0] == 0 {
		return fmt.Errorf("%w: a[0] is zero", ErrInvalidInput)
	}

	if len(dst) < len(x) {
		return fmt.Errorf("%w: dst has %d samples, need %d", ErrShortDst, len(dst), len(x))
	}

	err := checkFinite(a, "a")
	if err != nil {
		return err
	}

	return checkFinite(x, "input")
}

// ReflectionToPredictor converts the reflection coefficients k_1..k_p to the
// predictor [1, a_1, ..., a_p] with the step-up recursion. It accepts any
// finite k; the result is minimum phase if every |k_m| < 1.
func ReflectionToPredictor(k []float64) ([]float64, error) {
	err := checkFinite(k, "k")
	if err != nil {
		return nil, err
	}

	a := make([]float64, len(k)+1)
	a[0] = 1

	for m, km := range k {
		stepUp(a, km, m+1)
	}

	return a, nil
}

// PredictorToReflection converts the predictor a (a[0] != 0; it is
// normalised to 1) to its reflection coefficients k_1..k_p with the
// step-down recursion
//
//	a_j^(m-1) = (a_j^(m) - k_m a_{m-j}^(m)) / (1 - k_m^2),  k_m = a_m^(m)
//
// It returns [ErrUnstable] if some |k_m| >= 1, that is, if A(z) is not
// minimum phase.
func PredictorToReflection(a []float64) ([]float64, error) {
	if len(a) == 0 || a[0] == 0 {
		return nil, fmt.Errorf("%w: predictor is empty or a[0] is zero", ErrInvalidInput)
	}

	err := checkFinite(a, "a")
	if err != nil {
		return nil, err
	}

	p := len(a) - 1
	work := make([]float64, len(a))

	for i, v := range a {
		work[i] = v / a[0]
	}

	k := make([]float64, p)

	for m := p; m >= 1; m-- {
		km := work[m]
		if !(math.Abs(km) < 1) {
			return nil, fmt.Errorf("%w: |k_%d| = %g", ErrUnstable, m, math.Abs(km))
		}

		k[m-1] = km
		den := 1 - km*km

		for i, j := 1, m-1; i <= j; i, j = i+1, j-1 {
			ai, aj := work[i], work[j]
			work[i] = (ai - km*aj) / den
			work[j] = (aj - km*ai) / den
		}
	}

	return k, nil
}

func checkFinite(x []float64, name string) error {
	for i, v := range x {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("%w: %s[%d] is %g", ErrInvalidInput, name, i, v)
		}
	}

	return nil
}
