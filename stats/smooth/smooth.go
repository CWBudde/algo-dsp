// Package smooth fits smooth curves to regularly spaced, noisy or partly
// missing measurements, such as a parameter per key of an instrument.
//
// Whittaker minimizes
//
//	Σ w[i]·(y[i]-f[i])² + penalty·Σ (Δᵏf)²
//
// where Δᵏ is the first or second difference. Large penalties approach a
// constant (order 1) or a straight line (order 2). A weight of zero marks a
// missing value, which is then filled in from its neighbours.
//
// Huber repeats the fit with weights that limit the influence of outliers.
package smooth

import (
	"errors"
	"fmt"
	"math"
)

// ErrInvalidArgument reports unusable data, weights or options.
var ErrInvalidArgument = errors.New("smooth: invalid argument")

// ErrSingular reports data that does not determine the curve, for example
// fewer present values than the difference order.
var ErrSingular = errors.New("smooth: too few observations")

// huberPasses matches the fixed reweighting budget of the instrument fits.
const huberPasses = 10

// Penalty describes the roughness term.
type Penalty struct {
	// Order is the difference order, 1 or 2.
	Order int
	// Strength scales the squared differences.
	Strength float64
	// Breaks lists indices where a new, independent section starts. No
	// difference spans a break.
	Breaks []int
}

// Whittaker returns the penalized least-squares fit to y. A nil weights slice
// means unit weights. Values with zero weight are ignored and may be NaN.
func Whittaker(y, weights []float64, p Penalty) ([]float64, error) {
	w, err := checkInput(y, weights, p)
	if err != nil {
		return nil, err
	}

	return solve(y, w, p)
}

// Huber returns a robust [Whittaker] fit. Residuals beyond scale are
// downweighted in proportion to their size. A nil present slice means that
// every value is present; others are ignored and may be NaN.
func Huber(y []float64, present []bool, scale float64, p Penalty) ([]float64, error) {
	if !(scale > 0) || math.IsInf(scale, 0) || present != nil && len(present) != len(y) {
		return nil, fmt.Errorf("%w: scale %v, %d flags for %d values", ErrInvalidArgument, scale, len(present), len(y))
	}

	mask := make([]float64, len(y))
	for i := range mask {
		if present == nil || present[i] {
			mask[i] = 1
		}
	}

	w, err := checkInput(y, mask, p)
	if err != nil {
		return nil, err
	}

	var fit []float64

	for range huberPasses {
		fit, err = solve(y, w, p)
		if err != nil {
			return nil, err
		}

		for i := range w {
			if mask[i] > 0 {
				w[i] = 1 / math.Max(1, math.Abs(y[i]-fit[i])/scale)
			}
		}
	}

	return fit, nil
}

func checkInput(y, weights []float64, p Penalty) ([]float64, error) {
	if p.Order < 1 || p.Order > 2 || !(p.Strength >= 0) || math.IsInf(p.Strength, 0) {
		return nil, fmt.Errorf("%w: penalty order %d, strength %v", ErrInvalidArgument, p.Order, p.Strength)
	}

	if len(y) == 0 || weights != nil && len(weights) != len(y) {
		return nil, fmt.Errorf("%w: %d values, %d weights", ErrInvalidArgument, len(y), len(weights))
	}

	for _, b := range p.Breaks {
		if b < 0 || b > len(y) {
			return nil, fmt.Errorf("%w: break %d", ErrInvalidArgument, b)
		}
	}

	w := make([]float64, len(y))

	for i := range w {
		w[i] = 1
		if weights != nil {
			w[i] = weights[i]
		}

		if !(w[i] >= 0) || math.IsInf(w[i], 0) || w[i] > 0 && (math.IsNaN(y[i]) || math.IsInf(y[i], 0)) {
			return nil, fmt.Errorf("%w: value %v with weight %v at %d", ErrInvalidArgument, y[i], w[i], i)
		}
	}

	return w, nil
}

// solve factors the symmetric band matrix W + penalty·DᵀD as LDLᵀ.
func solve(y, w []float64, p Penalty) ([]float64, error) {
	n := len(y)
	// band[k][i] holds the matrix entry (i, i+k).
	var band [3][]float64
	for k := range band {
		band[k] = make([]float64, n)
	}

	fit := make([]float64, n)

	for i := range y {
		band[0][i] = w[i]
		if w[i] > 0 {
			fit[i] = w[i] * y[i]
		}
	}

	stencil := []float64{-1, 1}
	if p.Order == 2 {
		stencil = []float64{1, -2, 1}
	}

	for i := 0; i+p.Order < n; i++ {
		if spansBreak(i, p) {
			continue
		}

		for a, u := range stencil {
			for b := a; b < len(stencil); b++ {
				band[b-a][i+a] += p.Strength * u * stencil[b]
			}
		}
	}

	scale := 0.0
	for _, v := range band[0] {
		scale = math.Max(scale, v)
	}

	for i := range n {
		for k := 1; k <= 2 && k <= i; k++ {
			l := band[k][i-k]
			band[0][i] -= l * l * band[0][i-k]
		}

		if !(band[0][i] > 1e-13*scale) {
			return nil, ErrSingular
		}

		for k := 1; k <= 2 && i+k < n; k++ {
			if k == 1 && i > 0 {
				band[1][i] -= band[1][i-1] * band[2][i-1] * band[0][i-1]
			}

			band[k][i] /= band[0][i]
		}

		for k := 1; k <= 2 && k <= i; k++ {
			fit[i] -= band[k][i-k] * fit[i-k]
		}
	}

	for i := n - 1; i >= 0; i-- {
		fit[i] /= band[0][i]

		for k := 1; k <= 2 && i+k < n; k++ {
			fit[i] -= band[k][i] * fit[i+k]
		}
	}

	return fit, nil
}

func spansBreak(start int, p Penalty) bool {
	for _, b := range p.Breaks {
		if b > start && b <= start+p.Order {
			return true
		}
	}

	return false
}
