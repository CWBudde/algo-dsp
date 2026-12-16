// Package partials measures the partials of struck and plucked strings: their
// tuning, the stretch caused by string stiffness, and their complex envelopes.
//
// A stiff string sounds partial k at
//
//	f(k) = f(1)·k·sqrt((1 + B·k²) / (1 + B))
//
// where B is the inharmonicity coefficient and f(1) the measured first
// partial. [Series] evaluates this law, [EstimateTuning] fits it to a spectrum
// and [Demodulate] follows single partials over time.
package partials

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

// Sentinel errors returned by this package. Errors are wrapped with context,
// so test for them with errors.Is.
var (
	// ErrInvalidArgument reports unusable input.
	ErrInvalidArgument = errors.New("partials: invalid argument")
	// ErrNoFit reports a spectrum without a credible partial series.
	ErrNoFit = errors.New("partials: no consistent partial series")
)

// Search limits of [EstimateTuning].
const (
	// MaxDetuneCents is the searched deviation from the nominal pitch.
	MaxDetuneCents = 65
	// MinInharmonicity and MaxInharmonicity bound the fitted coefficient B.
	MinInharmonicity = 1e-5
	MaxInharmonicity = 0.04
	// MaxPartials is the number of partials used for the estimate.
	MaxPartials = 16

	highestHz          = 14500 // partials above this frequency are not used
	stiffnessSteps     = 180
	quietPeak          = 0.006 // least magnitude of a usable peak
	robustCents        = 2     // residual where the robust loss turns linear
	inlierCents        = 5
	maxMedianCents     = 4
	minPeaks           = 3
	boundMarginCents   = 1
	octave             = 1200.0
	centsPerLogStretch = octave / 2
)

// Tuning describes a partial series relative to a nominal pitch.
type Tuning struct {
	// Cents is the deviation of the first partial from the nominal pitch.
	Cents float64
	// Inharmonicity is the stiffness coefficient B.
	Inharmonicity float64
}

// Series returns the frequencies of the first n partials above a first partial
// of firstHz. Zero inharmonicity gives a harmonic series.
func Series(firstHz, inharmonicity float64, n int) []float64 {
	out := make([]float64, max(0, n))
	for i := range out {
		out[i] = firstHz * stretched(float64(i+1), inharmonicity)
	}

	return out
}

func stretched(k, b float64) float64 {
	return k * math.Sqrt((1+b*k*k)/(1+b))
}

// EstimateTuning fits first-partial tuning and inharmonicity to a magnitude
// spectrum with bins spaced binHz apart, starting at DC. Scale the spectrum to
// a maximum of about one, for example by averaging several strikes that were
// normalized one by one: peaks below 0.6% of that reference are ignored. A
// spacing of 0.25 Hz suits sounds of one second; zero-pad the transform
// accordingly.
//
// A comb search over both parameters avoids confusing neighbouring partials.
// It covers coefficients up to 3/n³ for the n partials in use, beyond which
// partial n would pass for its neighbour. Interpolated peak frequencies then refine the result with a robust fit. The
// error wraps [ErrNoFit] when too few partials agree or the fit ends at a
// search limit.
func EstimateTuning(magnitude []float64, binHz, nominalHz float64) (Tuning, error) {
	err := checkSpectrum(magnitude, binHz, nominalHz)
	if err != nil {
		return Tuning{}, err
	}

	count := min(MaxPartials, int(highestHz/nominalHz))
	if count < minPeaks {
		return Tuning{}, fmt.Errorf("%w: only %d partials below %d Hz", ErrNoFit, count, highestHz)
	}

	cents, logB := combSearch(magnitude, binHz, nominalHz, count)
	orders, measured := refinePeaks(magnitude, binHz, nominalHz,
		Series(nominalHz*math.Exp2(cents/octave), math.Exp(logB), count))

	if len(orders) < minPeaks {
		return Tuning{}, fmt.Errorf("%w: %d clear partials", ErrNoFit, len(orders))
	}

	fit := robustStretch{orders: orders, cents: measured}

	cents, logB, bounded := fit.solve(cents, logB)
	if bounded {
		return Tuning{}, fmt.Errorf("%w: fit ended at a search limit", ErrNoFit)
	}

	inliers := 0
	deviation := make([]float64, len(orders))

	for i := range orders {
		deviation[i] = math.Abs(fit.residual(i, cents, logB))
		if deviation[i] < inlierCents {
			inliers++
		}
	}

	if inliers < minPeaks || median(deviation) > maxMedianCents {
		return Tuning{}, fmt.Errorf("%w: %d of %d partials agree", ErrNoFit, inliers, len(orders))
	}

	return Tuning{Cents: cents, Inharmonicity: math.Exp(logB)}, nil
}

// EstimatePitch returns the deviation in cents of the strongest bin within
// ±rangeCents of nominalHz. Use it where too few partials remain in band for
// [EstimateTuning], as in the top octaves of a piano.
func EstimatePitch(magnitude []float64, binHz, nominalHz, rangeCents float64) (float64, error) {
	err := checkSpectrum(magnitude, binHz, nominalHz)
	if err != nil {
		return 0, err
	}

	lo := int(math.RoundToEven(nominalHz * math.Exp2(-rangeCents/octave) / binHz))
	hi := int(math.RoundToEven(nominalHz * math.Exp2(rangeCents/octave) / binHz))

	if !(rangeCents > 0) || lo < 0 || hi >= len(magnitude) {
		return 0, fmt.Errorf("%w: range of %v cents", ErrInvalidArgument, rangeCents)
	}

	return octave * math.Log2(float64(argmax(magnitude, lo, hi))*binHz/nominalHz), nil
}

// Demodulate returns the complex amplitude of x around the frequency hz at
// each center sample. The window is centered on it, with its middle at index
// len(window)/2, and samples outside x count as zero. A stationary cosine of
// that frequency yields a constant equal to its amplitude and phase at sample
// zero, so the phase of the result shows detuning and beating.
func Demodulate(x []float64, hz, sampleRate float64, centers []int, window []float64) ([]complex128, error) {
	gain := 0.0
	for _, w := range window {
		gain += w
	}

	if !(sampleRate > 0) || math.IsNaN(hz) || math.IsInf(hz, 0) || !(gain > 0) {
		return nil, fmt.Errorf("%w: %v Hz at rate %v with window sum %v", ErrInvalidArgument, hz, sampleRate, gain)
	}

	step := 2 * math.Pi * hz / sampleRate
	kernel := make([]complex128, len(window))

	for i, w := range window {
		sin, cos := math.Sincos(-step * float64(i-len(window)/2))
		kernel[i] = complex(cos*w*2/gain, sin*w*2/gain)
	}

	out := make([]complex128, len(centers))

	for i, center := range centers {
		start := center - len(window)/2

		var re, im float64

		for j := max(0, -start); j < len(kernel) && start+j < len(x); j++ {
			re += x[start+j] * real(kernel[j])
			im += x[start+j] * imag(kernel[j])
		}

		sin, cos := math.Sincos(-step * float64(center))
		out[i] = complex(re, im) * complex(cos, sin)
	}

	return out, nil
}

func checkSpectrum(magnitude []float64, binHz, nominalHz float64) error {
	if !(binHz > 0) || !(nominalHz > 0) || nominalHz/binHz >= float64(len(magnitude)) {
		return fmt.Errorf("%w: pitch %v Hz with %d bins of %v Hz", ErrInvalidArgument, nominalHz, len(magnitude), binHz)
	}

	peak := 0.0

	for i, m := range magnitude {
		if !(m >= 0) || math.IsInf(m, 0) {
			return fmt.Errorf("%w: magnitude %v in bin %d", ErrInvalidArgument, m, i)
		}

		peak = math.Max(peak, m)
	}

	if peak == 0 {
		return fmt.Errorf("%w: silent spectrum", ErrNoFit)
	}

	return nil
}

// combSearch maximizes the log magnitude collected by a stretched comb.
func combSearch(magnitude []float64, binHz, nominalHz float64, count int) (cents, logB float64) {
	highest := float64(count)
	limit := math.Min(MaxInharmonicity, 3/(highest*highest*highest))
	first := math.Log(MinInharmonicity)
	step := (math.Log(limit) - first) / (stiffnessSteps - 1)
	best := math.Inf(-1)

	for i := range stiffnessSteps {
		trial := first + step*float64(i)
		comb := Series(nominalHz/binHz, math.Exp(trial), count)

		for tune := -MaxDetuneCents; tune <= MaxDetuneCents; tune++ {
			shift := math.Exp2(float64(tune) / octave)
			score := 0.0

			for _, bin := range comb {
				k := int(math.RoundToEven(bin * shift))
				if k < len(magnitude) {
					score += math.Log1p(100 * magnitude[k])
				}
			}

			if score > best {
				best, cents, logB = score, float64(tune), trial
			}
		}
	}

	return cents, logB
}

// refinePeaks returns the orders and the deviation from a harmonic series in
// cents of all partials with a clear local maximum.
func refinePeaks(magnitude []float64, binHz, nominalHz float64, hz []float64) (orders, cents []float64) {
	for i, center := range hz {
		radius := math.Min(nominalHz*0.32, math.Max(3, center*0.004))
		lo := int(math.RoundToEven((center - radius) / binHz))
		hi := int(math.RoundToEven((center + radius) / binHz))

		if lo < 1 || hi >= len(magnitude)-1 {
			continue
		}

		k := argmax(magnitude, lo, hi)
		if k == lo || k == hi || magnitude[k] < quietPeak || magnitude[k-1] == 0 || magnitude[k+1] == 0 {
			continue
		}

		a, m, c := math.Log(magnitude[k-1]), math.Log(magnitude[k]), math.Log(magnitude[k+1])

		offset := 0.0
		if curvature := a - 2*m + c; curvature != 0 {
			offset = 0.5 * (a - c) / curvature
		}

		order := float64(i + 1)
		orders = append(orders, order)
		cents = append(cents, octave*math.Log2((float64(k)+offset)*binHz/(order*nominalHz)))
	}

	return orders, cents
}

// robustStretch fits tuning and log stiffness with the loss 2(sqrt(1+z²)-1).
type robustStretch struct {
	orders, cents []float64
}

func (r robustStretch) residual(i int, cents, logB float64) float64 {
	k, b := r.orders[i], math.Exp(logB)

	return cents + centsPerLogStretch*math.Log2((1+b*k*k)/(1+b)) - r.cents[i]
}

func (r robustStretch) cost(cents, logB float64) float64 {
	sum := 0.0

	for i := range r.orders {
		z := r.residual(i, cents, logB) / robustCents
		sum += math.Sqrt(1+z*z) - 1
	}

	return sum
}

func (r robustStretch) solve(cents, logB float64) (float64, float64, bool) {
	const span = MaxDetuneCents + boundMarginCents

	lowest, highest := math.Log(MinInharmonicity), math.Log(MaxInharmonicity)
	damping := 1e-3
	cost := r.cost(cents, logB)

	for range 200 {
		var aa, ab, bb, ga, gb float64

		b := math.Exp(logB)

		for i, k := range r.orders {
			e := r.residual(i, cents, logB)
			z := e / robustCents
			w := 1 / math.Sqrt(1+z*z)
			slope := centsPerLogStretch / math.Ln2 * (b*k*k/(1+b*k*k) - b/(1+b))
			aa += w
			ab += w * slope
			bb += w * slope * slope
			ga += w * e
			gb += w * slope * e
		}

		// A parameter held at its limit leaves the step to the other one.
		if logB <= lowest && gb > 0 || logB >= highest && gb < 0 {
			ab, gb = 0, 0
		}

		aa *= 1 + damping
		bb = bb*(1+damping) + 1e-12
		det := aa*bb - ab*ab
		nextCents := math.Max(-span, math.Min(span, cents-(bb*ga-ab*gb)/det))
		nextB := math.Max(lowest, math.Min(highest, logB-(aa*gb-ab*ga)/det))
		next := r.cost(nextCents, nextB)

		if next > cost {
			damping *= 10
			if damping > 1e12 {
				break
			}

			continue
		}

		moved := math.Abs(nextCents-cents) + math.Abs(nextB-logB)
		cents, logB, cost = nextCents, nextB, next
		damping = math.Max(1e-12, damping/10)

		if moved < 1e-11 {
			break
		}
	}

	bounded := math.Abs(cents) >= span-1e-6 || logB <= lowest+1e-6 || logB >= highest-1e-6

	return cents, logB, bounded
}

func argmax(x []float64, lo, hi int) int {
	best := lo
	for i := lo; i <= hi; i++ {
		if x[i] > x[best] {
			best = i
		}
	}

	return best
}

func median(x []float64) float64 {
	sorted := append([]float64(nil), x...)
	sort.Float64s(sorted)
	m := len(sorted) / 2

	if len(sorted)%2 == 1 {
		return sorted[m]
	}

	return (sorted[m-1] + sorted[m]) / 2
}
