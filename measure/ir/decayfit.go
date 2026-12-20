package ir

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/cwbudde/algo-linalg"
	"github.com/cwbudde/algo-linalg/optimize"
)

// Errors returned by the decay model fit.
var (
	ErrNonFinite     = errors.New("ir: input contains NaN or infinite values")
	ErrNegativeDecay = errors.New("ir: decay function has a negative value")
	ErrSlopeCount    = errors.New("ir: number of decay slopes must be 1 or 2")
	ErrTooShort      = errors.New("ir: too few points for the decay model")
)

const (
	// ln10e6 converts a time constant τ of the energy into a reverberation
	// time: T60 = τ·ln(10⁶).
	ln10e6 = 6 * math.Ln10

	// dbPerNeper converts the natural logarithm of an energy into dB.
	dbPerNeper = 10 / math.Ln10

	// defaultFitPoints is the number of time points the model is fitted on.
	defaultFitPoints = 100

	// defaultIRFitStartDB is how far the backward integral of an impulse
	// response falls below its value at the peak before the fit starts
	// (the start of the ISO 3382 T20/T30 ranges).
	defaultIRFitStartDB = 5

	// fitTailFraction is the fraction of the integration range at its end
	// that the fit leaves out.
	fitTailFraction = 0.1

	// fallbackMinDropDB is the decay, in dB of the block envelope, that the
	// fallback starting values need when [Analyzer.Lundeby] finds no decay.
	fallbackMinDropDB = 10

	// fallbackNoiseBelowDB places the starting noise power that far below
	// the last block of the envelope when Lundeby gives none.
	fallbackNoiseBelowDB = 10

	// twoSlopeStartRatio is τ_slow/τ_fast at the start of a two-slope fit,
	// and twoSlopeStartBelowDB how far the slow term starts below the fast
	// one at t = 0 when the measured slope is taken as the fast term.
	twoSlopeStartRatio   = 4
	twoSlopeStartBelowDB = 15

	// twoSlopeSplitRatio places the terms of the third two-slope start at
	// τ/2 and 2τ of the measured slope.
	twoSlopeSplitRatio = 2

	// minNoiseShare is the share of the noise term in the fitted backward
	// integral at the end of the fitted range below which the noise is not
	// resolved and the model is refitted without it. The share grows along
	// the range, so a term below it changes the curve by less than
	// 10·log10(1.01) = 0.043 dB anywhere in the range.
	minNoiseShare = 0.01

	// minTermShare is the same bound for an exponential term: a term whose
	// share stays below it everywhere in the fitted range is not resolved.
	minTermShare = 0.01

	// maxTauError is the largest TauError of a resolved term: 1.6 times the
	// largest value (2.4) measured on two-slope responses inside the working
	// range of the tests, at 50, 100 and 200 points.
	maxTauError = 4

	fitMaxIterations = 500
)

// DecayTerm is one exponential term A·e^(−t/τ) of a fitted energy envelope.
type DecayTerm struct {
	// Amplitude is A, the energy of the term at t = 0 per step of the
	// curve: in units of the squared input per sample for
	// [Analyzer.FitDecay].
	Amplitude float64
	// Tau is the time constant τ of the energy in seconds.
	Tau float64
	// T60 is the reverberation time of the term, τ·ln(10⁶), in seconds.
	T60 float64
	// Share is the largest share of the term in the fitted backward
	// integral over the fitted points, between 0 and 1.
	Share float64
	// TauError measures how well the data determine τ: the change of ln τ
	// (about the relative change of Tau), with the other parameters
	// refitted, that doubles the mean square of the residuals, in the
	// linearisation at the solution. It is RMS·√(m·((JᵀJ)⁻¹)ᵢᵢ), with J the
	// Jacobian of the m dB residuals and RMS their root mean square. It does
	// not depend on the number of points, and it is not a confidence
	// interval: the residuals of an integrated curve are not independent.
	// It grows without bound as the Jacobian becomes rank deficient, and is
	// +Inf when JᵀJ is singular to rounding. For a resolved term the
	// parameters of an unresolved term are held fixed; for an unresolved
	// term all parameters are free.
	TauError float64
	// Resolved reports whether the data determine the term. A term is
	// resolved if its Share is at least 1 % (below that it changes the
	// fitted curve by less than 0.043 dB anywhere in the range), its Tau is
	// no longer than the response (a slower term falls by less than 4.3 dB
	// over the whole response and stands in for the noise term), and its
	// TauError is at most 4. When both terms of a two-slope fit pass the
	// first two tests but not both the third, the one with the smaller
	// Share is unresolved, and the other is tested again with it held
	// fixed: two terms with the same τ, or a term that shapes a single
	// fitted point, make JᵀJ singular without making the stronger term
	// uncertain.
	//
	// Unresolved terms are what a two-slope fit of a single-slope decay
	// mostly returns; a weak second term that fits the fluctuations of the
	// curve can still pass, which only a model selection can tell (see
	// [Analyzer.FitDecay]).
	Resolved bool
}

// FitStatus says why the solver of a decay fit stopped. It is this package's
// own type, so the solver behind the fit is not part of the API.
type FitStatus int

const (
	// FitStatusNone is the zero value: no fit has run.
	FitStatusNone FitStatus = iota
	// FitGradientTolerance means the gradient of the sum of squares became
	// small enough: the parameters are stationary to the solver's tolerance.
	FitGradientTolerance
	// FitFunctionTolerance means the last step reduced the sum of squares
	// by no more than the solver's relative tolerance.
	FitFunctionTolerance
	// FitStepTolerance means the step became smaller than the solver's
	// tolerance, relative to the parameters.
	FitStepTolerance
	// FitMaxIterations means the iteration limit was reached first: the
	// result is the best point so far, not a minimum.
	FitMaxIterations
	// FitNoProgress means the solver found no step that improves the fit
	// before a tolerance was met.
	FitNoProgress
)

// Converged reports whether the solver stopped because a tolerance was met,
// as opposed to a limit or a failure.
func (s FitStatus) Converged() bool {
	return s == FitGradientTolerance || s == FitFunctionTolerance || s == FitStepTolerance
}

// String returns a short description of the status.
func (s FitStatus) String() string {
	switch s {
	case FitStatusNone:
		return "none"
	case FitGradientTolerance:
		return "gradient tolerance reached"
	case FitFunctionTolerance:
		return "function tolerance reached"
	case FitStepTolerance:
		return "step tolerance reached"
	case FitMaxIterations:
		return "iteration limit reached"
	case FitNoProgress:
		return "no further progress"
	default:
		return fmt.Sprintf("FitStatus(%d)", int(s))
	}
}

// fitStatus maps the status of the Levenberg–Marquardt solver to FitStatus.
// A status this package does not know counts as no progress, so a new
// stopping test of the solver is never reported as convergence.
func fitStatus(s optimize.Status) FitStatus {
	switch s {
	case optimize.StatusNone:
		return FitStatusNone
	case optimize.StatusGradientTolerance:
		return FitGradientTolerance
	case optimize.StatusFunctionTolerance:
		return FitFunctionTolerance
	case optimize.StatusStepTolerance:
		return FitStepTolerance
	case optimize.StatusMaxIterations:
		return FitMaxIterations
	default:
		return FitNoProgress
	}
}

// DecayFit is the result of [Analyzer.FitDecay] and [FitDecayFunction]: the
// energy envelope
//
//	e(t) = Σ Aᵢ·e^(−t/τᵢ) + N
//
// with one or two terms, fitted through its backward integral. Times are in
// seconds from t = 0, the start of the analysis: the peak of the impulse
// response for FitDecay, the first value of the curve for FitDecayFunction.
type DecayFit struct {
	// Terms holds the exponential terms sorted by Tau, shortest first.
	Terms []DecayTerm
	// NoisePower is N, the stationary energy per step (per sample for
	// FitDecay). It is exactly 0 when the model has no noise term: when the
	// response ends in digital silence, and when a fitted noise term has
	// less than 1 % of the fitted backward integral at the end of the fitted
	// range (it then changes the curve by less than 0.043 dB anywhere in the
	// range, and the model is refitted without it). For a decay that is cut
	// off before it reaches its noise floor, N is not determined by the
	// data: it is then often 0, and otherwise not a measurement of the noise.
	NoisePower float64
	// ResidualRMSDB is the root mean square of the fit residuals in dB.
	ResidualRMSDB float64
	// Status is that of the last Levenberg–Marquardt run: the refit
	// without the noise term when that term was dropped, else the run from
	// the start that reached the lowest sum of squares. Status.Converged
	// reports whether a tolerance was met. Iterations is the sum of the
	// trial steps of all runs: one run per start (one start for one slope,
	// three for two), and one more when the noise term is dropped.
	Status     FitStatus
	Iterations int
	// Start and End delimit the fitted range in seconds; Points is the
	// number of time points in it.
	Start, End float64
	Points     int
	// Length is the end L of the integration in seconds.
	Length float64
	// Step is the time step of the curve in seconds (1/SampleRate for
	// FitDecay).
	Step float64
	// PeakIndex is the index in the input of t = 0: the peak of the impulse
	// response for FitDecay, 0 for FitDecayFunction.
	PeakIndex int
}

// Energy evaluates the fitted energy envelope Σ Aᵢ·e^(−t/τᵢ) + N per step at
// time t in seconds.
func (f DecayFit) Energy(t float64) float64 {
	e := f.NoisePower
	for _, term := range f.Terms {
		e += term.Amplitude * math.Exp(-t/term.Tau)
	}

	return e
}

// DecayFunction evaluates the fitted backward integral at time t in seconds,
// in the units of the fitted curve (squared input summed over samples for
// FitDecay):
//
//	d(t) = Σ Aᵢ·(rᵢ^k − rᵢ^K)/(1 − rᵢ) + N·(K − k),  rᵢ = e^(−Δ/τᵢ),
//
// with Δ = Step, k = t/Δ and K = Length/Δ. For integer k this is the sum
// of the envelope over the steps k, …, K−1. It is 0 for t ≥ Length.
func (f DecayFit) DecayFunction(t float64) float64 {
	if !(f.Step > 0) {
		return math.NaN()
	}

	k := t / f.Step
	total := f.Length / f.Step

	if k >= total {
		return 0
	}

	d := f.NoisePower * (total - k)
	for _, term := range f.Terms {
		d += term.Amplitude * termSum(f.Step/term.Tau, k, total)
	}

	return d
}

// termSum is Σ_{j=k}^{L−1} e^(−λj) = (e^(−λk) − e^(−λL))/(1 − e^(−λ)),
// written with expm1 so that it keeps its precision for small λ and for k
// near L.
func termSum(lambda, k, total float64) float64 {
	return math.Exp(-lambda*k) * math.Expm1(-lambda*(total-k)) / math.Expm1(-lambda)
}

type fitConfig struct {
	points    int
	startSet  bool // start given as a time
	startTime float64
	startDB   float64
}

// FitOption configures [Analyzer.FitDecay] and [FitDecayFunction]. Invalid
// values are ignored and the default is kept.
type FitOption func(*fitConfig)

// WithFitPoints sets the number of time points, equally spaced over the
// fitted range, on which the model is fitted. Default 100. A range with
// fewer steps uses every step.
func WithFitPoints(n int) FitOption {
	return func(cfg *fitConfig) {
		if n > 0 {
			cfg.points = n
		}
	}
}

// WithFitStartTime starts the fit at the given time in seconds after t = 0
// (the peak of the impulse response, or the first value of the curve). It
// replaces the default start and [WithFitStartLevel].
func WithFitStartTime(seconds float64) FitOption {
	return func(cfg *fitConfig) {
		if seconds >= 0 && !math.IsInf(seconds, 1) {
			cfg.startSet = true
			cfg.startTime = seconds
		}
	}
}

// WithFitStartLevel starts the fit at the first point where the backward
// integral has fallen the given number of dB below its value at t = 0. It
// replaces the default start and [WithFitStartTime]. The default is 5 dB
// for [Analyzer.FitDecay] (the start of the T20 and T30 ranges of ISO 3382,
// which leaves out the direct sound and the early reflections) and 0 dB,
// the first value, for [FitDecayFunction].
func WithFitStartLevel(dB float64) FitOption {
	return func(cfg *fitConfig) {
		if dB >= 0 && !math.IsInf(dB, 1) {
			cfg.startSet = false
			cfg.startDB = dB
		}
	}
}

func applyFitOptions(opts []FitOption, defaultStartDB float64) fitConfig {
	cfg := fitConfig{points: defaultFitPoints, startDB: defaultStartDB}
	for _, o := range opts {
		o(&cfg)
	}

	return cfg
}

// FitDecay fits the decay-plus-noise model
//
//	e(t) = Σ_{i=1}^{slopes} Aᵢ·e^(−t/τᵢ) + N,  Aᵢ > 0, τᵢ > 0, N ≥ 0,
//
// with one or two exponential terms (slopes = 1 or 2) to the energy of an
// impulse response, after N. Xiang & P. M. Goggans, "Evaluation of decay
// times in coupled spaces: Bayesian parameter estimation", JASA 110 (2001),
// and "… Bayesian decay model selection", JASA 113 (2003). Deviations from
// the papers: the parameters are the least-squares fit of the dB values,
// where the papers estimate them by Bayesian inference; the discrete-time
// sum replaces their continuous integral; and no model selection is made.
//
// Like [Analyzer.CompensatedDecayTimes], the analysis starts at the
// absolute peak of the IR (t = 0, DecayFit.PeakIndex). Trailing samples
// that are exactly zero are not part of the decay: the integration ends at
// L, the sample after the last non-zero one.
//
// The model is fitted to the Schroeder (1965) backward integral of the
// squared IR, d[k] = Σ_{j=k}^{L−1} h²[j], not to the squared samples, which
// fluctuate by the full range of a χ² variable. The discrete form of the
// model's integral is used (see [DecayFit.DecayFunction]); for Δ ≪ τ it is
// the continuous decay function of Xiang & Goggans,
// d(t) = Σ Aᵢτᵢ(e^(−t/τᵢ) − e^(−L/τᵢ)) + N·(L − t), divided by Δ. The
// residuals are the differences of the two in dB, on [WithFitPoints] points
// (default 100) equally spaced in time from the start of the fit to the
// sample L − round(L/10), the end of the first 90 % of the integration
// range [0, L] in samples. The last 10 % are left out: there d falls to a
// few samples' worth of energy and to 0 at L, where its logarithm does not
// exist. The default start is where d has fallen
// 5 dB below its value at the peak; see [WithFitStartLevel] and
// [WithFitStartTime].
//
// The parameters are fitted as ln Aᵢ, ln τᵢ and ln N, so they stay positive
// without bounds, by [optimize.LevenbergMarquardt] with an analytic
// Jacobian. The starting values come from [Analyzer.Lundeby] on the IR from
// the peak: the late slope and its intercept for the term, the noise power
// for N. A two-slope fit is solved from three starts, because the late
// slope may belong to either term or be a blend of both, and the one with
// the lower sum of squares is kept: the measured slope as the slow term
// with a fast term at a quarter of its time constant (amplitude: the excess
// of the energy at the start over the slow term, at least that of the slow
// term); the measured slope as the fast term with a slow term at four times
// its time constant, 15 dB below it at t = 0; and two terms of half its
// amplitude at half and twice its time constant. When Lundeby finds no decay (a decay cut off
// before it reaches the noise), a line fitted to the 30 ms block envelope
// from its maximum to the end gives the slope, and N starts 10 dB below the
// last block. If the IR ends in digital silence (Lundeby's NoisePower is
// 0), the model has no noise term and N is 0. A noise term that ends up
// with less than 1 % of the fitted curve is dropped; see
// [DecayFit.NoisePower].
//
// slopes = 2 asks for two terms whether or not the decay has two. On a
// single-slope decay the extra term is not determined by the data: it
// becomes very fast and dies out before the fit starts, falls to a
// negligible amplitude, becomes slower than the response is long and
// stands in for the noise, or, less often, splits the decay into two
// similar slopes or fits the fluctuations of the curve as a weak term.
// [DecayTerm.Resolved] is false for the first three; the last two need a
// model selection. No choice between one and two slopes is made here (Xiang
// & Goggans 2003 do it by Bayesian model selection).
//
// The fit has the slow term of a two-slope decay as long as it dominates
// the decay over at least 10 dB above the noise and τ₂/τ₁ ≥ 2 (in the tests).
// The default start leaves out the first 5 dB of the curve, where the fast
// term is strongest; when the IR has no direct sound to leave out, starting
// at the peak ([WithFitStartTime](0) or a sample after it) recovers the fast
// term of a weak-slow-term decay better.
//
// The fit runs on the IR scaled to a peak magnitude of 1, and the
// amplitudes and the noise power are scaled back by the squared peak. For
// peaks beyond about 1e±154 that square, and with it the results, overflow
// to +Inf or lose precision as subnormal numbers and underflow to 0; the
// decay times are not affected.
//
// Errors: [ErrEmptyIR], [ErrInvalidSampleRate], [ErrSlopeCount] for slopes
// other than 1 or 2, [ErrNonFinite] for a NaN or infinite sample,
// [ErrNoEnergy] for an all-zero IR, [ErrTooShort] when the fitted range has
// fewer than two points per parameter, and [ErrNoDecay] when neither
// Lundeby nor the fallback finds a decay of at least 10 dB, or the solver
// cannot start.
func (a *Analyzer) FitDecay(ir []float64, slopes int, opts ...FitOption) (DecayFit, error) {
	if len(ir) == 0 {
		return DecayFit{}, ErrEmptyIR
	}

	// Written so that a NaN fails too.
	if !(a.SampleRate > 0) || math.IsInf(a.SampleRate, 0) {
		return DecayFit{}, ErrInvalidSampleRate
	}

	if slopes != 1 && slopes != 2 {
		return DecayFit{}, ErrSlopeCount
	}

	for _, v := range ir {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return DecayFit{}, ErrNonFinite
		}
	}

	peak := a.findPeak(ir)
	if ir[peak] == 0 {
		return DecayFit{}, ErrNoEnergy
	}

	// The fit runs on the IR scaled to a peak of 1, so that squares of
	// samples beyond about 1e±154 neither overflow nor underflow; the
	// amplitudes and the noise power are scaled back at the end.
	fromPeak := ir[peak:]
	peakAbs := math.Abs(ir[peak])
	energy := make([]float64, len(fromPeak))

	for i, v := range fromPeak {
		energy[i] = (v / peakAbs) * (v / peakAbs)
	}

	tb := timeBase{step: 1 / a.SampleRate, rate: a.SampleRate}
	fit, err := a.fitEnergy(energy, nil, slopes, applyFitOptions(opts, defaultIRFitStartDB), tb, peakAbs*peakAbs)
	fit.PeakIndex = peak

	return fit, err
}

// FitDecayFunction fits the model of [Analyzer.FitDecay] to a decay
// function that the caller has computed, for example the backward integral
// of the energy of a recorded note after it stops, in one frequency band.
//
// curve[k] is read as the backward sum d[k] = Σ_{j=k}^{K−1} e[j] of a
// non-negative energy sequence e with time step step (seconds), so that the
// integration ends at L = K·step, where K is one more than the index of the
// last positive value (trailing zeros are not part of the decay). The
// fitted Aᵢ and N are energies per step, in the units of e. A continuous
// integral ∫_t^L e(s) ds sampled at step is that sum times step: divide it
// by step first. Pass the curve at the full rate: the fit picks its own
// points ([WithFitPoints]), so there is nothing to gain from decimating it.
//
// t = 0 is curve[0], and the fit starts there unless [WithFitStartTime] or
// [WithFitStartLevel] says otherwise. Values that are zero inside the
// curve are left out of the fit. The starting values come from
// [Analyzer.Lundeby] applied to the differences e[k] = d[k] − d[k+1]
// (negative differences, from a curve that is not monotonic, count as 0).
// Everything else, the fitted range included, is as for FitDecay.
//
// The fit runs on the curve scaled to a maximum of 1, and the amplitudes and
// the noise power are scaled back.
//
// Errors: [ErrEmptyIR] for an empty curve, [ErrInvalidTime] for a step that
// is not positive and finite or whose reciprocal is not finite,
// [ErrSlopeCount], [ErrNonFinite],
// [ErrNegativeDecay] for a negative value, [ErrNoEnergy] for an all-zero
// curve, and [ErrTooShort] and [ErrNoDecay] as for FitDecay.
func FitDecayFunction(curve []float64, step float64, slopes int, opts ...FitOption) (DecayFit, error) {
	if len(curve) == 0 {
		return DecayFit{}, ErrEmptyIR
	}

	if !(step > 0) || math.IsInf(step, 1) || math.IsInf(1/step, 1) {
		return DecayFit{}, ErrInvalidTime
	}

	if slopes != 1 && slopes != 2 {
		return DecayFit{}, ErrSlopeCount
	}

	for _, v := range curve {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return DecayFit{}, ErrNonFinite
		}

		if v < 0 {
			return DecayFit{}, ErrNegativeDecay
		}
	}

	// Like FitDecay, the fit runs on the curve scaled to a maximum of 1.
	scale := slices.Max(curve)
	if scale == 0 {
		return DecayFit{}, ErrNoEnergy
	}

	scaled := make([]float64, len(curve))
	for k, v := range curve {
		scaled[k] = v / scale
	}

	energy := make([]float64, len(curve))
	for k := range energy {
		next := 0.0
		if k+1 < len(scaled) {
			next = scaled[k+1]
		}

		energy[k] = max(scaled[k]-next, 0)
	}

	a := Analyzer{SampleRate: 1 / step}

	return a.fitEnergy(energy, scaled, slopes, applyFitOptions(opts, 0), timeBase{step: step}, scale)
}

// timeBase converts sample indices to seconds and back: by the sample rate
// for an impulse response, by the step for a decay function, so that times
// that are whole in either come out exactly.
type timeBase struct {
	step float64 // seconds per step
	rate float64 // steps per second; 0 for none
}

func (b timeBase) seconds(k int) float64 {
	if b.rate > 0 {
		return float64(k) / b.rate
	}

	return float64(k) * b.step
}

func (b timeBase) steps(seconds float64) float64 {
	if b.rate > 0 {
		return seconds * b.rate
	}

	return seconds / b.step
}

// fitEnergy fits the model to an energy sequence starting at t = 0. curve is
// its backward sum, computed here when nil. The analyzer's sample rate is
// used for the Lundeby starting values; tb gives the times. The fitted
// amplitudes and noise power are multiplied by scale.
func (a *Analyzer) fitEnergy(energy, curve []float64, slopes int, cfg fitConfig, tb timeBase, scale float64) (DecayFit, error) {
	dt := tb.step

	total := 0

	if curve == nil {
		for i, e := range energy {
			if e > 0 {
				total = i + 1
			}
		}

		curve = make([]float64, total)

		var cum float64
		for i := total - 1; i >= 0; i-- {
			cum += energy[i]
			curve[i] = cum
		}
	} else {
		for i, v := range curve {
			if v > 0 {
				total = i + 1
			}
		}

		curve = curve[:total]
	}

	if total == 0 {
		return DecayFit{}, ErrNoEnergy
	}

	energy = energy[:total]
	fit := DecayFit{Step: dt, Length: tb.seconds(total)}

	// At least two points per parameter: checked for the model without
	// noise before the starting values are sought, and again once it is
	// known whether the model has a noise term.
	idx := fitIndices(curve, cfg, tb)
	if len(idx) < 2*2*slopes {
		return fit, ErrTooShort
	}

	seed, err := a.fitSeed(energy)
	if err != nil {
		return fit, err
	}

	if seed.noise > 0 && len(idx) < 2*(2*slopes+1) {
		return fit, ErrTooShort
	}

	m := decayModel{
		k:      make([]float64, len(idx)),
		target: make([]float64, len(idx)),
		total:  float64(total),
		dt:     dt,
		slopes: slopes,
		noise:  seed.noise > 0,
	}

	for j, i := range idx {
		m.k[j] = float64(i)
		m.target[j] = dbPerNeper * math.Log(curve[i])
	}

	var (
		x          []float64
		res        optimize.LMResult
		iterations int
		solveErr   error
	)

	// Every start is solved; the lowest sum of squares wins. A start at
	// which the solver cannot begin is skipped.
	for _, start := range seed.starts(slopes) {
		r, err := m.solve(start)
		iterations += r.Iterations

		if err != nil {
			solveErr = err
			continue
		}

		if x == nil || r.SumSquares < res.SumSquares {
			x, res = start, r
		}
	}

	if x == nil {
		return fit, solveErr
	}

	if m.noise && m.noiseShare(x) < minNoiseShare {
		// The noise term is not resolved: refit without it.
		m.noise = false
		x = x[:2*slopes]

		res, err = m.solve(x)
		iterations += res.Iterations

		if err != nil {
			return fit, err
		}
	}

	fit.Terms = m.terms(x, res.SumSquares, fit.Length)
	for i := range fit.Terms {
		fit.Terms[i].Amplitude *= scale
	}

	slices.SortFunc(fit.Terms, func(p, q DecayTerm) int {
		switch {
		case p.Tau < q.Tau:
			return -1
		case p.Tau > q.Tau:
			return 1
		default:
			return 0
		}
	})

	if m.noise {
		fit.NoisePower = math.Exp(x[2*slopes]) * scale
	}

	fit.ResidualRMSDB = math.Sqrt(res.SumSquares / float64(len(idx)))
	fit.Status = fitStatus(res.Status)
	fit.Iterations = iterations
	fit.Start = tb.seconds(idx[0])
	fit.End = tb.seconds(idx[len(idx)-1])
	fit.Points = len(idx)

	return fit, nil
}

// fitIndices returns the sample indices the model is fitted on: up to
// cfg.points indices equally spaced from the start of the fit to the end of
// the first 1 − fitTailFraction of the curve, without those where the
// curve is not positive.
func fitIndices(curve []float64, cfg fitConfig, tb timeBase) []int {
	total := len(curve)
	last := total - max(1, int(math.Round(fitTailFraction*float64(total))))

	first := 0

	switch {
	case cfg.startSet:
		first = clampSamples(tb.steps(cfg.startTime), total)
	case cfg.startDB > 0:
		limit := curve[0] * math.Pow(10, -cfg.startDB/10)
		first = total

		for i, v := range curve {
			if v <= limit {
				first = i
				break
			}
		}
	}

	if first > last {
		return nil
	}

	span := last - first
	n := min(cfg.points, span+1)
	idx := make([]int, 0, n)

	for j := range n {
		i := first
		if n > 1 {
			i = first + int(math.Round(float64(j)*float64(span)/float64(n-1)))
		}

		if curve[i] > 0 && (len(idx) == 0 || idx[len(idx)-1] != i) {
			idx = append(idx, i)
		}
	}

	return idx
}

// fitSeed holds the starting values of a fit.
type fitSeed struct {
	amplitude float64 // energy per step of the late term at t = 0
	tau       float64 // its time constant in seconds
	early     float64 // energy per step at the start of the decay
	noise     float64 // noise power per step, 0 for none
}

// fitSeed derives starting values from [Analyzer.Lundeby], or from a line
// through the block envelope when Lundeby finds no decay.
func (a *Analyzer) fitSeed(energy []float64) (fitSeed, error) {
	cfg := defaultDecayConfig()
	fs := a.SampleRate

	blockLen := max(1, min(secondsToSamples(cfg.window, fs, len(energy)), len(energy)/2))
	times, levels := blockEnvelope(energy, blockLen, fs)
	iMax := argMax(levels)
	early := math.Pow(10, levels[iMax]/10)

	res, err := a.lundebyEnergy(energy, cfg)

	switch {
	case err == nil:
		return fitSeed{
			amplitude: math.Pow(10, res.DecayIntercept/10),
			tau:       -dbPerNeper / res.DecaySlope,
			early:     early,
			noise:     res.NoisePower,
		}, nil
	case !errors.Is(err, ErrNoDecay):
		return fitSeed{}, err
	}

	// Fallback: a decay that does not reach a noise floor.
	weights := make([]float64, len(levels))
	for k := range weights {
		weights[k] = float64(min(blockLen, len(energy)-k*blockLen))
	}

	slope, intercept, ok := weightedLineFit(times[iMax:], levels[iMax:], weights[iMax:])
	if !ok || slope >= 0 || -slope*(times[len(times)-1]-times[iMax]) < fallbackMinDropDB {
		return fitSeed{}, ErrNoDecay
	}

	return fitSeed{
		amplitude: math.Pow(10, intercept/10),
		tau:       -dbPerNeper / slope,
		early:     early,
		noise:     math.Pow(10, (levels[len(levels)-1]-fallbackNoiseBelowDB)/10),
	}, nil
}

// starts returns the starting parameter vectors (ln A, ln τ per term, then
// ln N if there is a noise term). One slope has one start. Two slopes have
// three, because the late slope that the seed measured may belong to either
// term or be a blend of both: as the slow term, with a fast term at a
// quarter of its time constant; as the fast term, with a slow term at four
// times its time constant and twoSlopeStartBelowDB below it at t = 0; and
// split into two terms of half its amplitude at half and twice its time
// constant.
func (s fitSeed) starts(slopes int) [][]float64 {
	noise := func(x []float64) []float64 {
		if s.noise > 0 {
			x = append(x, math.Log(s.noise))
		}

		return x
	}

	lnA, lnTau := math.Log(s.amplitude), math.Log(s.tau)
	if slopes == 1 {
		return [][]float64{noise([]float64{lnA, lnTau})}
	}

	lnRatio := math.Log(twoSlopeStartRatio)
	fast := math.Log(max(s.early-s.amplitude, s.amplitude))

	half := math.Log(0.5)
	lnSplit := math.Log(twoSlopeSplitRatio)

	return [][]float64{
		noise([]float64{fast, lnTau - lnRatio, lnA, lnTau}),
		noise([]float64{lnA, lnTau, lnA - twoSlopeStartBelowDB/dbPerNeper, lnTau + lnRatio}),
		noise([]float64{lnA + half, lnTau - lnSplit, lnA + half, lnTau + lnSplit}),
	}
}

// decayModel evaluates the residuals and the Jacobian of the fit. The
// parameters are x = (ln A₁, ln τ₁[, ln A₂, ln τ₂][, ln N]).
type decayModel struct {
	k      []float64 // step indices of the fitted points
	target []float64 // the curve there in dB
	total  float64   // L in steps
	dt     float64
	slopes int
	noise  bool
}

func (m *decayModel) solve(x []float64) (optimize.LMResult, error) {
	res, err := optimize.LevenbergMarquardt(m.residual, m.jacobian, x, len(m.k), optimize.LMOptions{
		MaxIterations: fitMaxIterations,
	})
	if err != nil {
		return res, fmt.Errorf("%w: %w", ErrNoDecay, err)
	}

	return res, nil
}

// noiseShare is the share of the noise term in the model's backward integral
// at the last fitted point.
func (m *decayModel) noiseShare(x []float64) float64 {
	last := len(m.k) - 1

	return math.Exp(x[2*m.slopes]) * (m.total - m.k[last]) / m.eval(x, last)
}

// terms assembles the fitted terms with their diagnostics. A term is a
// candidate for being resolved if its share reaches minTermShare and its
// time constant does not exceed the response length (lengthSec). TauError
// is computed with the parameters of the other terms that are not
// candidates held fixed; when two candidates do not both meet maxTauError,
// the one with the smaller share is no longer a candidate and the other's
// TauError is computed again without it. An unresolved term's TauError is
// that of the full model.
func (m *decayModel) terms(x []float64, sse, lengthSec float64) []DecayTerm {
	terms := make([]DecayTerm, m.slopes)
	free := make([]bool, len(x))

	for i := range terms {
		tau := math.Exp(x[2*i+1])
		terms[i] = DecayTerm{
			Amplitude: math.Exp(x[2*i]),
			Tau:       tau,
			T60:       tau * ln10e6,
			Share:     m.termShare(x, i),
		}
		terms[i].Resolved = terms[i].Share >= minTermShare && tau <= lengthSec
	}

	setFree := func() {
		for i := range terms {
			free[2*i], free[2*i+1] = terms[i].Resolved, terms[i].Resolved
		}

		if m.noise {
			free[2*m.slopes] = true
		}
	}

	for i := range free {
		free[i] = true
	}

	all := m.standardErrors(x, sse, free)

	for {
		setFree()

		stdErr := m.standardErrors(x, sse, free)
		weakest, failed := -1, false

		for i := range terms {
			if !terms[i].Resolved {
				terms[i].TauError = all[2*i+1]
				continue
			}

			terms[i].TauError = stdErr[2*i+1]
			failed = failed || !(terms[i].TauError <= maxTauError)

			if weakest < 0 || terms[i].Share < terms[weakest].Share {
				weakest = i
			}
		}

		if !failed {
			return terms
		}

		count := 0

		for _, term := range terms {
			if term.Resolved {
				count++
			}
		}

		if count == 1 {
			terms[weakest].Resolved = false
			terms[weakest].TauError = all[2*weakest+1]

			return terms
		}

		terms[weakest].Resolved = false
	}
}

// standardErrors returns, per free parameter, the change that doubles the
// mean square residual with the other free parameters refitted, in the
// linearisation: RMS·√(m·((JᵀJ)⁻¹)ᵢᵢ) = √(SSE·((JᵀJ)⁻¹)ᵢᵢ), with J the
// Jacobian columns of the free parameters. Parameters that are not free are
// held fixed and get NaN. It returns +Inf for the free parameters when JᵀJ
// is singular to rounding. The columns are scaled to unit norm before the
// inversion.
func (m *decayModel) standardErrors(x []float64, sse float64, free []bool) []float64 {
	n := len(x)
	rows := len(m.k)
	jac := make([]float64, rows*n)
	m.jacobian(x, jac)

	var cols []int

	for c := range n {
		if free[c] {
			cols = append(cols, c)
		}
	}

	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}

	nf := len(cols)
	if nf == 0 {
		return out
	}

	norms := make([]float64, nf)

	for p, c := range cols {
		var sum float64
		for r := range rows {
			sum += jac[r*n+c] * jac[r*n+c]
		}

		norms[p] = math.Sqrt(sum)
	}

	for _, norm := range norms {
		if !(norm > 0) || math.IsInf(norm, 1) {
			// A column that is zero or not finite: no inverse.
			for _, c := range cols {
				out[c] = math.Inf(1)
			}

			return out
		}
	}

	gram := make([]float64, nf*nf)

	for p, cp := range cols {
		for q, cq := range cols {
			var sum float64
			for r := range rows {
				sum += jac[r*n+cp] * jac[r*n+cq]
			}

			gram[p*nf+q] = sum / (norms[p] * norms[q])
		}
	}

	if err := linalg.Cholesky(gram, nf); err != nil {
		for _, c := range cols {
			out[c] = math.Inf(1)
		}

		return out
	}

	unit := make([]float64, nf)

	for p, c := range cols {
		clear(unit)
		unit[p] = 1
		_ = linalg.CholeskySolve(gram, nf, unit, 1)
		out[c] = math.Sqrt(sse*unit[p]) / norms[p]
	}

	return out
}

// termShare is the largest share of term i in the model's backward
// integral over the fitted points.
func (m *decayModel) termShare(x []float64, i int) float64 {
	amp := math.Exp(x[2*i])
	lambda := m.dt * math.Exp(-x[2*i+1])
	share := 0.0

	for j, k := range m.k {
		share = max(share, amp*termSum(lambda, k, m.total)/m.eval(x, j))
	}

	return share
}

func (m *decayModel) eval(x []float64, j int) float64 {
	k := m.k[j]

	v := 0.0
	if m.noise {
		v = math.Exp(x[2*m.slopes]) * (m.total - k)
	}

	for i := range m.slopes {
		v += math.Exp(x[2*i]) * termSum(m.dt*math.Exp(-x[2*i+1]), k, m.total)
	}

	return v
}

func (m *decayModel) residual(x, r []float64) {
	for j := range m.k {
		r[j] = dbPerNeper*math.Log(m.eval(x, j)) - m.target[j]
	}
}

// jacobian: with g(λ) = Σ_{j=k}^{L−1} e^(−λj) and λ = Δ/τ,
//
//	∂d/∂ln A = A·g,  ∂d/∂ln τ = −λ·A·∂g/∂λ,  ∂d/∂ln N = N·(L − k),
//	∂g/∂λ = −g·(k + 1/(e^λ − 1)) + (L − k)·e^(−λL)/(1 − e^(−λ)),
//
// and the residual's derivative is (10/ln 10)·(∂d/∂·)/d.
func (m *decayModel) jacobian(x, jac []float64) {
	n := len(x)

	for j := range m.k {
		k := m.k[j]
		scale := dbPerNeper / m.eval(x, j)
		row := jac[j*n : (j+1)*n]

		for i := range m.slopes {
			amp := math.Exp(x[2*i])
			lambda := m.dt * math.Exp(-x[2*i+1])
			g := termSum(lambda, k, m.total)
			dg := -g*(k+1/math.Expm1(lambda)) - (m.total-k)*math.Exp(-lambda*m.total)/math.Expm1(-lambda)
			row[2*i] = scale * amp * g
			row[2*i+1] = scale * -lambda * amp * dg
		}

		if m.noise {
			row[2*m.slopes] = scale * math.Exp(x[2*m.slopes]) * (m.total - k)
		}
	}
}
