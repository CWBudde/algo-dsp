package align

import (
	"fmt"
	"math"
	"sort"

	"github.com/cwbudde/algo-dsp/dsp/conv"
)

const (
	// partsPasses bounds the coordinate descent of [FitParts].
	partsPasses = 12
	// energyFloor is the share of the loudest window below which a lag has
	// too little signal to fit a gain.
	energyFloor = 1e-12
)

// Delay is a gain and a fractional delay fitted by [DelayFitter.Fit].
type Delay struct {
	// Lag in samples. Positive places the part later in the target.
	Lag float64
	// Gain is linear and never negative.
	Gain float64
	// Margin is the relative drop in explained energy of the best competing
	// lag. Values near zero mean an ambiguous lag, as with periodic signals.
	Margin float64
}

// DelayFitter finds the gain and fractional delay with which one part best
// explains a target in the least-squares sense. Fractional delays use linear
// interpolation and shifts pad with zeros, so a release never wraps around
// into the attack. It is immutable and safe for concurrent use.
type DelayFitter struct {
	limit, samples int
	data           []float64
	energy, cross  []float64
	floor          float64
}

// NewDelayFitter prepares part for targets of the given length in samples and
// lags within ±limit samples. Samples missing at the end of part count as zero.
func NewDelayFitter(part []float64, samples, limit int) (*DelayFitter, error) {
	if samples < 1 || limit < 0 {
		return nil, fmt.Errorf("%w: %d samples, lag limit %d", ErrInvalidArgument, samples, limit)
	}

	f := &DelayFitter{limit: limit, samples: samples, data: make([]float64, samples+2*limit)}
	copy(f.data[limit:], part)

	for i, v := range f.data {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("%w: non-finite sample %d", ErrInvalidArgument, i-limit)
		}
	}

	square := make([]float64, len(f.data))
	product := make([]float64, len(f.data)-1)

	for i, v := range f.data {
		square[i] = v * v
		if i > 0 {
			product[i-1] = v * f.data[i-1]
		}
	}

	f.energy = windowSums(square, samples)
	f.cross = windowSums(product, samples)

	for _, e := range f.energy {
		f.floor = math.Max(f.floor, e*energyFloor)
	}

	return f, nil
}

// Fit explains target, which must have the length given to [NewDelayFitter].
// Lags at least separation samples from the best one compete for the margin.
// The zero Delay means that no lag correlates positively with the target.
func (f *DelayFitter) Fit(target []float64, separation int) (Delay, error) {
	if len(target) != f.samples || separation < 1 {
		return Delay{}, fmt.Errorf("%w: target length %d, want %d; separation %d",
			ErrInvalidArgument, len(target), f.samples, separation)
	}

	full, err := conv.Correlate(f.data, target)
	if err != nil {
		return Delay{}, fmt.Errorf("align: correlating: %w", err)
	}

	c := full[f.samples-1 : f.samples+2*f.limit]
	e, p := f.energy, f.cross
	gain := make([]float64, len(c))
	score := make([]float64, len(c))
	pos := make([]float64, len(c))

	for i := range c {
		pos[i] = float64(i)
		if e[i] > f.floor {
			gain[i] = math.Max(0, c[i]) / e[i]
		}

		score[i] = c[i] * gain[i]
	}

	// Search the positive cone of each pair of adjacent lags. Two nonnegative
	// coefficients are exactly one gain and one fractional delay; their
	// boundaries are the integer lags above.
	for i := range len(c) - 1 {
		det := e[i]*e[i+1] - p[i]*p[i]
		a := c[i]*e[i+1] - c[i+1]*p[i]
		b := c[i+1]*e[i] - c[i]*p[i]

		if e[i] <= f.floor || e[i+1] <= f.floor || det <= 1e-10*e[i]*e[i+1] || a <= 0 || b <= 0 {
			continue
		}

		pos[i] += b / (a + b)
		gain[i] = (a + b) / det
		score[i] = (c[i]*a + c[i+1]*b) / det
	}

	best := 0
	for i, s := range score {
		if s > score[best] {
			best = i
		}
	}

	if !(score[best] > 0) {
		return Delay{}, nil
	}

	alternative := 0.0

	for i, s := range score {
		if math.Abs(pos[i]-pos[best]) >= float64(separation) {
			alternative = math.Max(alternative, s)
		}
	}

	return Delay{
		Lag:    float64(f.limit) - pos[best],
		Gain:   gain[best],
		Margin: 1 - alternative/score[best],
	}, nil
}

// Shift delays x by lag samples with linear interpolation and zero padding,
// keeping its length. Negative lags advance it.
func Shift(x []float64, lag float64) []float64 {
	out := make([]float64, len(x))
	whole := math.Floor(lag)
	frac := lag - whole

	if math.Abs(whole) > float64(len(x)) {
		return out
	}

	at := func(i int) float64 {
		if i < 0 || i >= len(x) {
			return 0
		}

		return x[i]
	}

	for i := range out {
		k := i - int(whole)
		out[i] = (1-frac)*at(k) + frac*at(k-1)
	}

	return out
}

// PartsConfig configures [FitParts]. All fields count samples.
type PartsConfig struct {
	// Samples is the length of the fitted window at the start of the mix.
	Samples int
	// Limit bounds each lag to ±Limit.
	Limit int
	// Separation is the minimum distance of a competing lag, see
	// [Delay.Margin].
	Separation int
}

// PartFit is the fitted delay of one part of a mix.
type PartFit struct {
	Delay

	// AtLimit reports a lag within one sample of the search limit.
	AtLimit bool
}

// FitParts jointly estimates how isolated parts, such as the notes of a chord,
// sit in a mix: one fractional delay and one nonnegative gain per part that
// minimize the squared error over the first cfg.Samples samples.
//
// The delays maximize waveform agreement, so they can also absorb differences
// in phase, pitch or microphone position. Coordinate descent can end in a
// local optimum; check [Delay.Margin] for ambiguous lags.
func FitParts(mix []float64, parts [][]float64, cfg PartsConfig) ([]PartFit, error) {
	if len(mix) < cfg.Samples || len(parts) == 0 {
		return nil, fmt.Errorf("%w: %d parts, mix of %d samples", ErrInvalidArgument, len(parts), len(mix))
	}

	target := mix[:max(0, cfg.Samples)]
	fitters := make([]*DelayFitter, len(parts))
	shifted := make([][]float64, len(parts))
	level := make([]float64, len(parts))
	order := make([]int, len(parts))

	for i, part := range parts {
		var err error

		fitters[i], err = NewDelayFitter(part, cfg.Samples, cfg.Limit)
		if err != nil {
			return nil, fmt.Errorf("part %d: %w", i, err)
		}

		shifted[i] = make([]float64, cfg.Samples)
		copy(shifted[i], part)
		level[i] = dot(shifted[i], shifted[i])
		order[i] = i
	}

	// Start with the loudest part, then revisit all of them against the
	// residual left by the others. Update the gains jointly after each pass.
	sort.SliceStable(order, func(a, b int) bool { return level[order[a]] > level[order[b]] })

	lags := make([]float64, len(parts))
	gains := make([]float64, len(parts))

	for range partsPasses {
		lastLags := append([]float64(nil), lags...)
		lastGains := append([]float64(nil), gains...)

		for _, i := range order {
			gains[i] = 0

			fit, err := fitters[i].Fit(residual(target, shifted, gains), cfg.Separation)
			if err != nil {
				return nil, err
			}

			lags[i], gains[i] = fit.Lag, fit.Gain
			shifted[i] = shiftWindow(parts[i], fit.Lag, cfg)
		}

		gains = nonnegativeGains(shifted, target)

		if settled(lastLags, lags, 1e-6, 0) && settled(lastGains, gains, 1e-8, 1e-7) {
			break
		}
	}

	out := make([]PartFit, len(parts))
	rest := residual(target, shifted, gains)

	for i, f := range fitters {
		own := make([]float64, cfg.Samples)
		for j := range own {
			own[j] = rest[j] + gains[i]*shifted[i][j]
		}

		fit, err := f.Fit(own, cfg.Separation)
		if err != nil {
			return nil, err
		}

		out[i] = PartFit{
			Delay:   Delay{Lag: lags[i], Gain: gains[i]},
			AtLimit: math.Abs(lags[i]) >= float64(cfg.Limit-1),
		}
		if gains[i] > 0 {
			out[i].Margin = fit.Margin
		}
	}

	return out, nil
}

func shiftWindow(part []float64, lag float64, cfg PartsConfig) []float64 {
	x := make([]float64, cfg.Samples+cfg.Limit)
	copy(x, part)

	return Shift(x, lag)[:cfg.Samples]
}

func residual(target []float64, shifted [][]float64, gains []float64) []float64 {
	out := append([]float64(nil), target...)

	for i, x := range shifted {
		if gains[i] == 0 {
			continue
		}

		for j, v := range x {
			out[j] -= gains[i] * v
		}
	}

	return out
}

func settled(a, b []float64, absolute, relative float64) bool {
	for i := range a {
		if math.Abs(a[i]-b[i]) > absolute+relative*math.Abs(b[i]) {
			return false
		}
	}

	return true
}

func dot(a, b []float64) float64 {
	sum := 0.0
	for i, v := range a {
		sum += v * b[i]
	}

	return sum
}

func windowSums(x []float64, n int) []float64 {
	sums := make([]float64, len(x)+1)
	for i, v := range x {
		sums[i+1] = sums[i] + v
	}

	out := make([]float64, max(0, len(x)-n+1))
	for i := range out {
		out[i] = sums[i+n] - sums[i]
	}

	return out
}

// nonnegativeGains solves the nonnegative least-squares problem with the
// active-set method of Lawson and Hanson on the normal equations.
func nonnegativeGains(parts [][]float64, target []float64) []float64 {
	n := len(parts)
	gram := make([][]float64, n)
	rhs := make([]float64, n)
	largest := 0.0

	for i := range gram {
		gram[i] = make([]float64, n)
		for j := range gram[i] {
			gram[i][j] = dot(parts[i], parts[j])
		}

		rhs[i] = dot(parts[i], target)
		largest = math.Max(largest, math.Abs(rhs[i]))
	}

	gains := make([]float64, n)
	active := make([]bool, n)

	for range 3 * n {
		next, steepest := -1, 1e-14*largest

		for i := range n {
			gradient := rhs[i] - dot(gram[i], gains)
			if !active[i] && gradient > steepest {
				next, steepest = i, gradient
			}
		}

		if next < 0 {
			break
		}

		active[next] = true

		for {
			trial, ok := solveActive(gram, rhs, active)
			if !ok {
				active[next] = false
				break
			}

			step := 1.0

			for i := range n {
				if active[i] && trial[i] <= 0 {
					step = math.Min(step, gains[i]/(gains[i]-trial[i]))
				}
			}

			for i := range n {
				gains[i] += step * (trial[i] - gains[i])
			}

			if step == 1 {
				break
			}

			for i := range n {
				if active[i] && trial[i] <= 0 && gains[i] <= 1e-15 {
					active[i], gains[i] = false, 0
				}
			}
		}
	}

	return gains
}

// solveActive solves the normal equations of the active parts by Gaussian
// elimination. It reports false for linearly dependent parts.
func solveActive(gram [][]float64, rhs []float64, active []bool) ([]float64, bool) {
	var index []int

	for i, a := range active {
		if a {
			index = append(index, i)
		}
	}

	m := make([][]float64, len(index))
	for r, i := range index {
		m[r] = make([]float64, len(index)+1)
		for c, j := range index {
			m[r][c] = gram[i][j]
		}

		m[r][len(index)] = rhs[i]
	}

	for k := range m {
		if !(m[k][k] > 1e-14*gram[index[k]][index[k]]) {
			return nil, false
		}

		for r := k + 1; r < len(m); r++ {
			f := m[r][k] / m[k][k]
			for c := k; c <= len(m); c++ {
				m[r][c] -= f * m[k][c]
			}
		}
	}

	out := make([]float64, len(rhs))

	for k := len(m) - 1; k >= 0; k-- {
		v := m[k][len(m)]
		for c := k + 1; c < len(m); c++ {
			v -= m[k][c] * out[index[c]]
		}

		out[index[k]] = v / m[k][k]
	}

	return out, true
}
