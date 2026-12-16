package interp

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

// ErrInvalidKnots reports knots a [Curve] cannot be built from.
var ErrInvalidKnots = errors.New("interp: invalid knots")

// Curve is a piecewise cubic through irregularly spaced knots, for control
// curves rather than audio-rate interpolation. It is immutable and safe for
// concurrent use.
type Curve struct {
	x, y, d []float64
}

// NewPCHIP returns the monotone piecewise cubic Hermite interpolant of
// Fritsch and Butland through (x[i], y[i]). It never overshoots the data: the
// curve is monotone wherever the knots are. At least two knots with strictly
// increasing x are required. The result matches SciPy's PchipInterpolator.
func NewPCHIP(x, y []float64) (*Curve, error) {
	err := checkKnots(x, y)
	if err != nil {
		return nil, err
	}

	n := len(x)
	d := make([]float64, n)

	if n == 2 {
		d[0] = (y[1] - y[0]) / (x[1] - x[0])
		d[1] = d[0]

		return newCurve(x, y, d), nil
	}

	h, slope := segments(x, y)

	for i := 1; i < n-1; i++ {
		if slope[i-1]*slope[i] <= 0 {
			continue
		}

		w1 := 2*h[i] + h[i-1]
		w2 := h[i] + 2*h[i-1]
		d[i] = (w1 + w2) / (w1/slope[i-1] + w2/slope[i])
	}

	d[0] = pchipEnd(h[0], h[1], slope[0], slope[1])
	d[n-1] = pchipEnd(h[n-2], h[n-3], slope[n-2], slope[n-3])

	return newCurve(x, y, d), nil
}

// NewNaturalSpline returns the twice continuously differentiable cubic spline
// through (x[i], y[i]) whose second derivative vanishes at both ends. At least
// two knots with strictly increasing x are required.
func NewNaturalSpline(x, y []float64) (*Curve, error) {
	err := checkKnots(x, y)
	if err != nil {
		return nil, err
	}

	n := len(x)
	h, slope := segments(x, y)

	// Solve the tridiagonal system for the knot derivatives.
	lower := make([]float64, n)
	diag := make([]float64, n)
	upper := make([]float64, n)
	d := make([]float64, n)

	diag[0], upper[0], d[0] = 2, 1, 3*slope[0]
	lower[n-1], diag[n-1], d[n-1] = 1, 2, 3*slope[n-2]

	for i := 1; i < n-1; i++ {
		lower[i], diag[i], upper[i] = h[i], 2*(h[i-1]+h[i]), h[i-1]
		d[i] = 3 * (h[i]*slope[i-1] + h[i-1]*slope[i])
	}

	for i := 1; i < n; i++ {
		m := lower[i] / diag[i-1]
		diag[i] -= m * upper[i-1]
		d[i] -= m * d[i-1]
	}

	d[n-1] /= diag[n-1]
	for i := n - 2; i >= 0; i-- {
		d[i] = (d[i] - upper[i]*d[i+1]) / diag[i]
	}

	return newCurve(x, y, d), nil
}

// At evaluates the curve. Outside the knots the first or last cubic is
// extended; clamp t to hold the end values instead.
func (c *Curve) At(t float64) float64 {
	i := sort.SearchFloat64s(c.x, t)
	i = max(1, min(i, len(c.x)-1)) - 1

	h := c.x[i+1] - c.x[i]
	u := (t - c.x[i]) / h
	v := 1 - u

	return c.y[i]*v*v*(1+2*u) + c.y[i+1]*u*u*(3-2*u) + h*u*v*(c.d[i]*v-c.d[i+1]*u)
}

func newCurve(x, y, d []float64) *Curve {
	return &Curve{x: append([]float64(nil), x...), y: append([]float64(nil), y...), d: d}
}

func segments(x, y []float64) (h, slope []float64) {
	h = make([]float64, len(x)-1)
	slope = make([]float64, len(x)-1)

	for i := range h {
		h[i] = x[i+1] - x[i]
		slope[i] = (y[i+1] - y[i]) / h[i]
	}

	return h, slope
}

// pchipEnd is the shape-preserving three-point derivative at an end knot.
func pchipEnd(h0, h1, m0, m1 float64) float64 {
	d := ((2*h0+h1)*m0 - h0*m1) / (h0 + h1)

	switch {
	case d*m0 <= 0:
		return 0
	case m0*m1 <= 0 && math.Abs(d) > 3*math.Abs(m0):
		return 3 * m0
	default:
		return d
	}
}

func checkKnots(x, y []float64) error {
	if len(x) != len(y) || len(x) < 2 {
		return fmt.Errorf("%w: %d positions and %d values", ErrInvalidKnots, len(x), len(y))
	}

	for i := range x {
		if math.IsNaN(x[i]) || math.IsInf(x[i], 0) || math.IsNaN(y[i]) || math.IsInf(y[i], 0) {
			return fmt.Errorf("%w: non-finite knot %d", ErrInvalidKnots, i)
		}

		if i > 0 && x[i] <= x[i-1] {
			return fmt.Errorf("%w: position %d does not increase", ErrInvalidKnots, i)
		}
	}

	return nil
}
