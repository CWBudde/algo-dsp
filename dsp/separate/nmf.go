package separate

import (
	"fmt"
	"math"
	"math/rand/v2"
)

// Named β values of the β-divergence (see [BetaDivergence]).
const (
	// BetaIS selects the Itakura–Saito divergence (β = 0), which is scale
	// invariant and suits power spectrograms.
	BetaIS = 0.0
	// BetaKL selects the generalised Kullback–Leibler divergence (β = 1),
	// the usual choice for magnitude spectrograms.
	BetaKL = 1.0
	// BetaEuclidean selects half the squared Euclidean distance (β = 2).
	BetaEuclidean = 2.0
)

// Default NMF settings.
const (
	// DefaultNMFBeta is the default β of [NMF] ([BetaKL]).
	DefaultNMFBeta = BetaKL
	// DefaultNMFIterations is the default iteration limit of [NMF].
	DefaultNMFIterations = 200
	// DefaultNMFTolerance is the default relative cost decrease below which
	// [NMF] stops.
	DefaultNMFTolerance = 1e-6
	// DefaultNMFFloor is the default floor ε applied to the data and to the
	// model by [NMF].
	DefaultNMFFloor = 1e-12
)

// nmfSeedStream is the second PCG word; the first is the configured seed.
const nmfSeedStream = 0x6a09e667f3bcc909

// NMFOption configures an [NMF].
type NMFOption func(*nmfConfig) error

type nmfConfig struct {
	beta      float64
	maxIter   int
	tolerance float64
	floor     float64
	seed      uint64
}

func defaultNMFConfig() nmfConfig {
	return nmfConfig{
		beta:      DefaultNMFBeta,
		maxIter:   DefaultNMFIterations,
		tolerance: DefaultNMFTolerance,
		floor:     DefaultNMFFloor,
	}
}

// WithBeta sets the β of the β-divergence to minimise (default
// [DefaultNMFBeta]). β must be finite; [BetaIS], [BetaKL] and
// [BetaEuclidean] name the common choices. The cost is guaranteed not to
// increase for every β (see [NMF]).
func WithBeta(beta float64) NMFOption {
	return func(cfg *nmfConfig) error {
		err := checkBeta(beta)
		if err != nil {
			return err
		}

		cfg.beta = beta

		return nil
	}
}

// WithMaxIterations sets the iteration limit n >= 1 (default
// [DefaultNMFIterations]). One iteration updates the activations and then,
// unless the dictionary is fixed, the dictionary.
func WithMaxIterations(n int) NMFOption {
	return func(cfg *nmfConfig) error {
		if n < 1 {
			return fmt.Errorf("%w: %d, must be >= 1", ErrInvalidIterations, n)
		}

		cfg.maxIter = n

		return nil
	}
}

// WithTolerance sets the stopping tolerance tol >= 0 (default
// [DefaultNMFTolerance]): the iteration stops once an iteration lowers the
// cost by less than tol times the previous cost. tol = 0 always runs the
// iteration limit.
func WithTolerance(tol float64) NMFOption {
	return func(cfg *nmfConfig) error {
		if !(tol >= 0) || math.IsInf(tol, 1) {
			return fmt.Errorf("%w: %g, must be finite and >= 0", ErrInvalidTolerance, tol)
		}

		cfg.tolerance = tol

		return nil
	}
}

// WithFloor sets the floor ε > 0 (default [DefaultNMFFloor]). The data V
// and the model V̂ = W·H are replaced by max(V, ε) and max(V̂, ε) in the
// updates and the cost, so that zeros give neither NaN nor Inf under any β.
// ε is absolute: choose it well below the smallest data value that matters.
func WithFloor(eps float64) NMFOption {
	return func(cfg *nmfConfig) error {
		if !(eps > 0) || math.IsInf(eps, 1) {
			return fmt.Errorf("%w: %g, must be finite and > 0", ErrInvalidFloor, eps)
		}

		cfg.floor = eps

		return nil
	}
}

// WithSeed sets the seed of the random initialisation (default 0). Every
// fit reseeds, so the same seed, data and modes give the same result, also
// on a reused [NMF].
func WithSeed(seed uint64) NMFOption {
	return func(cfg *nmfConfig) error {
		cfg.seed = seed

		return nil
	}
}

// DictionaryMode says how [NMF.FitInto] treats the dictionary it is given.
type DictionaryMode int

const (
	// DictionaryRandom ignores the contents of the dictionary, initialises
	// it randomly from the seed and learns it.
	DictionaryRandom DictionaryMode = iota
	// DictionaryInitial uses the supplied dictionary as the initial value
	// and learns it.
	DictionaryInitial
	// DictionaryFixed uses the supplied dictionary as is and never writes
	// it; only the activations are updated.
	DictionaryFixed
)

// ActivationMode says how [NMF.FitInto] initialises the activations.
type ActivationMode int

const (
	// ActivationsRandom ignores the contents of the activations and
	// initialises them randomly from the seed, scaled so that the initial
	// model has the mean of the data.
	ActivationsRandom ActivationMode = iota
	// ActivationsInitial uses the supplied activations as the initial value.
	ActivationsInitial
)

// NMFStats reports a fit.
type NMFStats struct {
	// Iterations is the number of iterations run.
	Iterations int
	// InitialCost is the cost of the initial factors (after the
	// normalisation of a learned dictionary).
	InitialCost float64
	// Cost is the final cost, D_β(max(V, ε) | max(W·H, ε)) summed over all
	// entries, as [BetaDivergence] computes it.
	Cost float64
	// Converged reports that the relative cost decrease fell below the
	// tolerance before the iteration limit.
	Converged bool
}

// NMF factorises a non-negative spectrogram V ≈ W·H by minimising the
// β-divergence D_β(V | W·H) with the majorisation–minimisation (MM)
// multiplicative updates of Févotte and Idier (2011), "Algorithms for
// nonnegative matrix factorization with the β-divergence", Neural
// Computation 23(9).
//
// # Orientation
//
// V is frame-major, v[frame][bin], like every spectrogram of this package.
// The dictionary w has one row per component, w[component][bin]: row k is
// the spectral template (atom) of component k, laid out like one frame of
// V. The activations h have one row per component, h[component][frame]:
// row k is the gain of component k over time. The model is
//
//	V̂[t][f] = Σ_k w[k][f]·h[k][t]
//
// In the notation of the paper (V is bins × frames, W bins × components,
// H components × frames) w is Wᵀ, h is H and v is Vᵀ. [Reconstruct] and
// [ReconstructComponents] return V̂ and the per-component models
// w[k][f]·h[k][t] in the layout of V, ready for [SoftMasks].
//
// # Updates
//
// With Λ = max(W·H, ε), X = max(V, ε), elementwise products, powers and
// quotients, and γ(β) = 1/(2−β) for β < 1, 1 for 1 <= β <= 2, 1/(β−1) for
// β > 2 (paper notation):
//
//	H ← H ⊙ ( Wᵀ(Λ^(β−2) ⊙ X) / WᵀΛ^(β−1) )^γ(β)
//	W ← W ⊙ ( (Λ^(β−2) ⊙ X)Hᵀ / Λ^(β−1)Hᵀ )^γ(β)
//
// The exponent γ(β) makes each update an MM step, so the cost does not
// increase for any β. One iteration updates H, then W unless the dictionary
// is fixed. Λ is recomputed after every update.
//
// # Floor and scale
//
// The data and the model are floored at ε (see [WithFloor]), so zeros in V,
// whole zero frames or bins, and atoms or activations that decay to zero
// give finite results under every β; the reported cost is D_β(X | Λ). The
// MM guarantee holds exactly while W·H >= ε. An entry whose update
// denominator is zero (an all-zero atom or activation row) is left as is.
//
// The scale ambiguity W·H = (W·D)(D⁻¹·H) is fixed by normalising every
// learned atom to unit sum, Σ_f w[k][f] = 1, with the scale moved into
// h[k], after initialisation and after every dictionary update; this leaves
// the model and the cost unchanged. A fixed dictionary is never normalised.
//
// # Deviations from Févotte and Idier (2011)
//
// The floor ε and the zero-denominator rule are additions for numerical
// safety. The unit-sum normalisation, the random initialisation (uniform in
// [0.5, 1.5), activations scaled to the mean of the data) and the stopping
// rule (relative cost decrease) are choices of this implementation; the
// paper's MM algorithm itself does not prescribe them. Penalties
// (sparsity, smoothness) and the convolutive model (NMFD, Smaragdis 2004)
// are not implemented.
//
// # Concurrency
//
// An NMF keeps scratch buffers that are reused across fits of the same
// spectrogram shape, so it is not safe for concurrent use; see [NMF.Clone].
type NMF struct {
	cfg        nmfConfig
	components int
	gamma      float64

	pcg rand.PCG
	rng *rand.Rand

	// Scratch, sized for (frames, bins).
	frames, bins int
	model        [][]float64 // W·H, frames × bins
	a, b         [][]float64 // X ⊙ Λ^(β−2) and Λ^(β−1), frames × bins
	numW, denW   [][]float64 // components × bins
}

// NewNMF returns a β-divergence NMF with the given number of components
// (rank) >= 1. Without options it minimises the Kullback–Leibler divergence
// for at most [DefaultNMFIterations] iterations with tolerance
// [DefaultNMFTolerance], floor [DefaultNMFFloor] and seed 0.
func NewNMF(components int, opts ...NMFOption) (*NMF, error) {
	if components < 1 {
		return nil, fmt.Errorf("%w: %d components, must be >= 1", ErrInvalidRank, components)
	}

	cfg := defaultNMFConfig()

	err := applyOptions(&cfg, opts)
	if err != nil {
		return nil, err
	}

	return newNMF(cfg, components), nil
}

func newNMF(cfg nmfConfig, components int) *NMF {
	n := &NMF{cfg: cfg, components: components, gamma: mmExponent(cfg.beta)}
	n.rng = rand.New(&n.pcg)

	return n
}

// Clone returns an independent NMF with the same configuration and its own
// scratch buffers, for use in another goroutine.
func (n *NMF) Clone() *NMF { return newNMF(n.cfg, n.components) }

// Components returns the number of components (the rank).
func (n *NMF) Components() int { return n.components }

// Beta returns the β of the divergence being minimised.
func (n *NMF) Beta() float64 { return n.cfg.beta }

// Fit factorises the frame-major spectrogram v (v[frame][bin], rectangular,
// non-empty, finite and non-negative) with a learned dictionary and
// randomly initialised factors. w is components × bins with unit-sum rows,
// h is components × frames; see [NMF] for the layout.
func (n *NMF) Fit(v [][]float64) (w, h [][]float64, stats NMFStats, err error) {
	frames, bins, err := nmfShape(v)
	if err != nil {
		return nil, nil, NMFStats{}, err
	}

	w = newMatrix[float64](n.components, bins)
	h = newMatrix[float64](n.components, frames)

	stats, err = n.FitInto(w, h, v, DictionaryRandom, ActivationsRandom)
	if err != nil {
		return nil, nil, NMFStats{}, err
	}

	return w, h, stats, nil
}

// FitActivations factorises v with the fixed dictionary w (components ×
// bins, finite and non-negative), which is not modified, and returns the
// activations (components × frames), initialised randomly.
func (n *NMF) FitActivations(v, w [][]float64) (h [][]float64, stats NMFStats, err error) {
	frames, _, err := nmfShape(v)
	if err != nil {
		return nil, NMFStats{}, err
	}

	h = newMatrix[float64](n.components, frames)

	stats, err = n.FitInto(w, h, v, DictionaryFixed, ActivationsRandom)
	if err != nil {
		return nil, NMFStats{}, err
	}

	return h, stats, nil
}

// FitInto factorises v (frames × bins) into the caller's dictionary w
// (components × bins) and activations h (components × frames), which are
// both read and written according to dict and act:
//
//   - [DictionaryRandom]: w is overwritten with a random initial value and
//     learned. [DictionaryInitial]: w is the initial value and is learned.
//     [DictionaryFixed]: w is read only.
//   - [ActivationsRandom]: h is overwritten with a random initial value.
//     [ActivationsInitial]: h is the initial value, which a warm start from
//     a previous fit uses.
//
// A learned dictionary is returned with unit-sum rows. If both factors are
// supplied as initial values, the initial normalisation rescales h so that
// the supplied model is kept. Supplied values must be finite and
// non-negative. After the first call for a given spectrogram shape FitInto
// does not allocate.
func (n *NMF) FitInto(w, h, v [][]float64, dict DictionaryMode, act ActivationMode) (NMFStats, error) {
	if dict < DictionaryRandom || dict > DictionaryFixed {
		return NMFStats{}, fmt.Errorf("%w: dictionary mode %d", ErrInvalidMode, dict)
	}

	if act < ActivationsRandom || act > ActivationsInitial {
		return NMFStats{}, fmt.Errorf("%w: activation mode %d", ErrInvalidMode, act)
	}

	frames, bins, err := nmfShape(v)
	if err != nil {
		return NMFStats{}, err
	}

	err = checkFactor("dictionary", w, n.components, bins, dict != DictionaryRandom)
	if err != nil {
		return NMFStats{}, err
	}

	err = checkFactor("activations", h, n.components, frames, act == ActivationsInitial)
	if err != nil {
		return NMFStats{}, err
	}

	n.ensureScratch(frames, bins)
	n.initialise(w, h, v, dict, act)

	n.computeModel(w, h)
	cost := n.prepare(v, true)
	stats := NMFStats{InitialCost: cost, Cost: cost}

	for stats.Iterations < n.cfg.maxIter {
		n.updateActivations(w, h)
		n.computeModel(w, h)

		if dict != DictionaryFixed {
			n.prepare(v, false)
			n.updateDictionary(w, h)
			normaliseDictionary(w, h)
			n.computeModel(w, h)
		}

		prev := stats.Cost
		stats.Cost = n.prepare(v, true)
		stats.Iterations++

		if prev == 0 || (n.cfg.tolerance > 0 && prev-stats.Cost < n.cfg.tolerance*prev) {
			stats.Converged = true

			break
		}
	}

	return stats, nil
}

// initialise draws the random factors and normalises a learned dictionary.
func (n *NMF) initialise(w, h, v [][]float64, dict DictionaryMode, act ActivationMode) {
	n.pcg.Seed(n.cfg.seed, nmfSeedStream)

	if dict == DictionaryRandom {
		fillRandom(n.rng, w)
	}

	if act == ActivationsRandom {
		fillRandom(n.rng, h)
	}

	if dict != DictionaryFixed {
		if dict == DictionaryInitial && act == ActivationsInitial {
			normaliseDictionary(w, h)
		} else {
			normaliseDictionary(w, nil)
		}
	}

	if act != ActivationsRandom {
		return
	}

	// Scale the random activations so that the model has the mean of the
	// (floored) data.
	n.computeModel(w, h)

	sumV, sumM := 0.0, 0.0

	for t, row := range v {
		for f, x := range row {
			sumV += max(x, n.cfg.floor)
			sumM += n.model[t][f]
		}
	}

	if sumM > 0 {
		scale := sumV / sumM

		for _, row := range h {
			for i := range row {
				row[i] *= scale
			}
		}
	}
}

func fillRandom(rng *rand.Rand, m [][]float64) {
	for _, row := range m {
		for i := range row {
			row[i] = 0.5 + rng.Float64()
		}
	}
}

// normaliseDictionary scales every non-zero atom of w to unit sum and, if h
// is not nil, multiplies the matching activation row by the atom's sum.
func normaliseDictionary(w, h [][]float64) {
	for k, atom := range w {
		s := 0.0
		for _, x := range atom {
			s += x
		}

		if !(s > 0) {
			continue
		}

		for f := range atom {
			atom[f] /= s
		}

		if h != nil {
			for i := range h[k] {
				h[k][i] *= s
			}
		}
	}
}

// computeModel writes W·H into n.model.
func (n *NMF) computeModel(w, h [][]float64) {
	modelInto(n.model, w, h)
}

func modelInto(dst, w, h [][]float64) {
	for t, row := range dst {
		clear(row)

		for k, atom := range w {
			g := h[k][t]
			if g == 0 {
				continue
			}

			for f, x := range atom {
				row[f] += g * x
			}
		}
	}
}

// prepare computes n.a = X ⊙ Λ^(β−2) and n.b = Λ^(β−1) from the current
// model and, if withCost, returns D_β(X | Λ).
func (n *NMF) prepare(v [][]float64, withCost bool) float64 {
	beta, eps := n.cfg.beta, n.cfg.floor
	cost := 0.0

	for t, row := range v {
		mr, ar, br := n.model[t], n.a[t], n.b[t]

		for f, vx := range row {
			x := max(vx, eps)
			y := max(mr[f], eps)

			switch beta {
			case 2:
				ar[f], br[f] = x, y
			case 1:
				ar[f], br[f] = x/y, 1
			case 0:
				r := 1 / y
				ar[f], br[f] = x*r*r, r
			default:
				p := math.Pow(y, beta-2)
				ar[f], br[f] = x*p, p*y
			}

			if withCost {
				cost += betaDivPositive(x, y, beta)
			}
		}
	}

	return cost
}

// updateActivations applies the MM update to h.
func (n *NMF) updateActivations(w, h [][]float64) {
	for k, atom := range w {
		hk := h[k]

		for t := range hk {
			ar, br := n.a[t], n.b[t]
			num, den := 0.0, 0.0

			for f, x := range atom {
				num += x * ar[f]
				den += x * br[f]
			}

			if den > 0 {
				hk[t] *= n.mmRatio(num / den)
			}
		}
	}
}

// updateDictionary applies the MM update to w.
func (n *NMF) updateDictionary(w, h [][]float64) {
	for k := range w {
		clear(n.numW[k])
		clear(n.denW[k])
	}

	for t := range n.a {
		ar, br := n.a[t], n.b[t]

		for k := range w {
			g := h[k][t]
			if g == 0 {
				continue
			}

			nw, dw := n.numW[k], n.denW[k]

			for f := range nw {
				nw[f] += g * ar[f]
				dw[f] += g * br[f]
			}
		}
	}

	for k, atom := range w {
		nw, dw := n.numW[k], n.denW[k]

		for f := range atom {
			if dw[f] > 0 {
				atom[f] *= n.mmRatio(nw[f] / dw[f])
			}
		}
	}
}

// mmRatio returns r^γ(β).
func (n *NMF) mmRatio(r float64) float64 {
	switch n.gamma {
	case 1:
		return r
	case 0.5:
		return math.Sqrt(r)
	default:
		return math.Pow(r, n.gamma)
	}
}

// mmExponent returns the exponent γ(β) of Févotte and Idier (2011) that
// turns the heuristic multiplicative update into an MM step.
func mmExponent(beta float64) float64 {
	switch {
	case beta < 1:
		return 1 / (2 - beta)
	case beta > 2:
		return 1 / (beta - 1)
	default:
		return 1
	}
}

func (n *NMF) ensureScratch(frames, bins int) {
	if n.model != nil && frames == n.frames && bins == n.bins {
		return
	}

	n.frames, n.bins = frames, bins
	n.model = newMatrix[float64](frames, bins)
	n.a = newMatrix[float64](frames, bins)
	n.b = newMatrix[float64](frames, bins)
	n.numW = newMatrix[float64](n.components, bins)
	n.denW = newMatrix[float64](n.components, bins)
}

// nmfShape validates a spectrogram for NMF: non-empty, rectangular, finite
// and non-negative.
func nmfShape(v [][]float64) (frames, bins int, err error) {
	frames, bins, err = rectShape(v)
	if err != nil {
		return 0, 0, err
	}

	if frames == 0 || bins == 0 {
		return 0, 0, fmt.Errorf("%w: empty spectrogram (%d frames, %d bins)", ErrShapeMismatch, frames, bins)
	}

	err = checkNonNegative("spectrogram", v)
	if err != nil {
		return 0, 0, err
	}

	return frames, bins, nil
}

// checkFactor verifies that m is rows × cols and, if values, that its
// entries are finite and non-negative.
func checkFactor(name string, m [][]float64, rows, cols int, values bool) error {
	if len(m) != rows {
		return fmt.Errorf("%w: %s has %d rows, want %d components", ErrShapeMismatch, name, len(m), rows)
	}

	for k, row := range m {
		if len(row) != cols {
			return fmt.Errorf("%w: %s row %d has %d entries, want %d", ErrShapeMismatch, name, k, len(row), cols)
		}
	}

	if !values {
		return nil
	}

	return checkNonNegative(name, m)
}

func checkNonNegative(name string, m [][]float64) error {
	for i, row := range m {
		for j, x := range row {
			if !(x >= 0) || math.IsInf(x, 1) {
				return fmt.Errorf("%w: %s [%d][%d] is %g", ErrInvalidValue, name, i, j, x)
			}
		}
	}

	return nil
}

func checkBeta(beta float64) error {
	if math.IsNaN(beta) || math.IsInf(beta, 0) {
		return fmt.Errorf("%w: %g, must be finite", ErrInvalidBeta, beta)
	}

	return nil
}

// BetaDivergence returns the β-divergence D_β(x | y) = Σ d_β(x[i][j] |
// y[i][j]) with
//
//	d_β(x|y) = x/y − log(x/y) − 1                           β = 0 (Itakura–Saito)
//	d_β(x|y) = x·log(x/y) − x + y                           β = 1 (Kullback–Leibler)
//	d_β(x|y) = (x^β + (β−1)·y^β − β·x·y^(β−1)) / (β(β−1))   otherwise
//
// β = 2 gives ½(x−y)². D_β is zero for x = y and positive otherwise. Zeros
// follow the limits: d(x|x) = 0; d(0|y) = y^β/β for β > 0 (y for KL) and
// +Inf for β <= 0; d(x|0) = x^β/(β(β−1)) for β > 1 and +Inf for β <= 1. The
// cost an [NMF] reports is BetaDivergence(max(V, ε), max(W·H, ε), β).
//
// x and y must have the same shape and hold finite non-negative values; β
// must be finite. BetaDivergence does not allocate.
func BetaDivergence(x, y [][]float64, beta float64) (float64, error) {
	err := checkBeta(beta)
	if err != nil {
		return 0, err
	}

	err = sameShape(x, y)
	if err != nil {
		return 0, err
	}

	err = checkNonNegative("x", x)
	if err != nil {
		return 0, err
	}

	err = checkNonNegative("y", y)
	if err != nil {
		return 0, err
	}

	sum := 0.0

	for i, row := range x {
		for j, a := range row {
			sum += betaDiv(a, y[i][j], beta)
		}
	}

	return sum, nil
}

// betaDiv returns d_β(x|y) for finite non-negative x and y.
func betaDiv(x, y, beta float64) float64 {
	switch {
	case x == y:
		return 0
	case x == 0:
		if beta <= 0 {
			return math.Inf(1)
		}

		return math.Pow(y, beta) / beta
	case y == 0:
		if beta <= 1 {
			return math.Inf(1)
		}

		return math.Pow(x, beta) / (beta * (beta - 1))
	default:
		return betaDivPositive(x, y, beta)
	}
}

// betaDivPositive returns d_β(x|y) for positive finite x and y.
func betaDivPositive(x, y, beta float64) float64 {
	switch beta {
	case 0:
		r := x / y

		return r - math.Log(r) - 1
	case 1:
		return x*math.Log(x/y) - x + y
	case 2:
		d := x - y

		return 0.5 * d * d
	}

	switch {
	case math.Abs(beta) < betaLimitRange:
		return betaDivNearIS(x, y, beta)
	case math.Abs(beta-1) < betaLimitRange:
		return betaDivNearKL(x, y, beta)
	default:
		return (math.Pow(x, beta) + (beta-1)*math.Pow(y, beta) - beta*x*math.Pow(y, beta-1)) / (beta * (beta - 1))
	}
}

// betaLimitRange is the distance of β from 0 and 1 below which the direct
// formula of d_β is replaced: there it is 0/0 and amplifies rounding errors
// by 1/|β(β−1)|.
const betaLimitRange = 0.1

// betaDivNearIS returns d_β(x|y) for β near but not at 0, as
//
//	y^β·(L·φ(β·L) − (x−y)/y) / (β−1),  L = log(x/y),  φ(z) = (e^z − 1)/z
//
// which is the direct formula with the division by β carried out and tends
// to the Itakura–Saito divergence. The true value is non-negative, so a
// negative result is rounding and is returned as 0.
func betaDivNearIS(x, y, beta float64) float64 {
	l := logRatio(x, y)

	return max(0, math.Pow(y, beta)*(l*expm1Ratio(beta*l)-(x-y)/y)/(beta-1))
}

// betaDivNearKL returns d_β(x|y) for β near but not at 1, as
//
//	y^(β−1)·(x·L·φ((β−1)·L) − (x−y)) / β
//
// which is the direct formula with the division by β−1 carried out and
// tends to the Kullback–Leibler divergence; see [betaDivNearIS].
func betaDivNearKL(x, y, beta float64) float64 {
	l := logRatio(x, y)

	return max(0, math.Pow(y, beta-1)*(x*l*expm1Ratio((beta-1)*l)-(x-y))/beta)
}

// expm1Ratio returns (e^z − 1)/z, and 1 at z = 0.
func expm1Ratio(z float64) float64 {
	if z == 0 {
		return 1
	}

	return math.Expm1(z) / z
}

// logRatio returns log(x/y) for positive finite x and y, accurately also for
// x ≈ y and when x/y leaves the normal floating-point range.
func logRatio(x, y float64) float64 {
	r := x / y

	switch {
	case r > 0.5 && r < 2:
		return math.Log1p((x - y) / y)
	case r < 0x1p-1022 || r > math.MaxFloat64:
		return math.Log(x) - math.Log(y)
	default:
		return math.Log(r)
	}
}

// Reconstruct returns the NMF model V̂ = W·H as a frame-major spectrogram,
// V̂[t][f] = Σ_k w[k][f]·h[k][t], for a dictionary w (components × bins) and
// activations h (components × frames); see [NMF] for the layout.
func Reconstruct(w, h [][]float64) ([][]float64, error) {
	frames, bins, err := factorShape(w, h)
	if err != nil {
		return nil, err
	}

	dst := newMatrix[float64](frames, bins)
	modelInto(dst, w, h)

	return dst, nil
}

// ReconstructInto is [Reconstruct] writing into dst (frames × bins). It
// does not allocate.
func ReconstructInto(dst, w, h [][]float64) error {
	frames, bins, err := factorShape(w, h)
	if err != nil {
		return err
	}

	err = checkFactor("output", dst, frames, bins, false)
	if err != nil {
		return err
	}

	modelInto(dst, w, h)

	return nil
}

// ReconstructComponents returns the model of every component k,
// dst[k][t][f] = w[k][f]·h[k][t], each a frame-major spectrogram. They sum
// to [Reconstruct] (up to rounding) and can be passed to [SoftMasks] as the
// estimates. If V is a power spectrogram the models are power estimates, so
// power 1 gives Wiener masks; for a magnitude spectrogram use power 2 for
// Wiener-style masks.
func ReconstructComponents(w, h [][]float64) ([][][]float64, error) {
	frames, bins, err := factorShape(w, h)
	if err != nil {
		return nil, err
	}

	dst := make([][][]float64, len(w))
	for k := range dst {
		dst[k] = newMatrix[float64](frames, bins)
	}

	componentsInto(dst, w, h)

	return dst, nil
}

// ReconstructComponentsInto is [ReconstructComponents] writing into dst,
// which must hold one frames × bins matrix per component. It does not
// allocate.
func ReconstructComponentsInto(dst [][][]float64, w, h [][]float64) error {
	frames, bins, err := factorShape(w, h)
	if err != nil {
		return err
	}

	if len(dst) != len(w) {
		return fmt.Errorf("%w: %d outputs for %d components", ErrShapeMismatch, len(dst), len(w))
	}

	for k := range dst {
		err = checkFactor("output", dst[k], frames, bins, false)
		if err != nil {
			return fmt.Errorf("component %d: %w", k, err)
		}
	}

	componentsInto(dst, w, h)

	return nil
}

func componentsInto(dst [][][]float64, w, h [][]float64) {
	for k, atom := range w {
		for t, row := range dst[k] {
			g := h[k][t]

			for f, x := range atom {
				row[f] = g * x
			}
		}
	}
}

// factorShape checks that w (components × bins) and h (components ×
// frames) are rectangular with the same number of components.
func factorShape(w, h [][]float64) (frames, bins int, err error) {
	if len(w) == 0 || len(w) != len(h) {
		return 0, 0, fmt.Errorf("%w: dictionary has %d components, activations %d", ErrShapeMismatch, len(w), len(h))
	}

	_, bins, err = rectShape(w)
	if err != nil {
		return 0, 0, fmt.Errorf("dictionary: %w", err)
	}

	_, frames, err = rectShape(h)
	if err != nil {
		return 0, 0, fmt.Errorf("activations: %w", err)
	}

	return frames, bins, nil
}
