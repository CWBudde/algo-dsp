package ir

import (
	"errors"
	"math"
)

// ErrNoEnergy is returned when an impulse response contains only zeros.
var ErrNoEnergy = errors.New("ir: impulse response has no energy")

// Lundeby iteration constants. The ranges and margins are those of the method
// as it is commonly described and implemented (the secondary source was the
// MIT-licensed pyrato, which cites Lundeby et al. 1995); they were not checked
// against the paper itself. The 1 ms convergence threshold is this package's
// choice.
const (
	defaultLundebyWindow     = 0.030 // s, initial averaging interval (described range 10–50 ms)
	defaultIntervalsPer10dB  = 5     // described range 3–10
	defaultLundebyIterations = 5     // described as sufficient

	lundebyAboveNoiseDB   = 10    // regression ends this far above the noise
	lundebyDynamicRangeDB = 20    // dynamic range of the late-slope regression
	lundebyNoiseDecayDB   = 10    // noise is averaged from this much decay past the crossover
	lundebyTailFraction   = 0.1   // noise is averaged over at least this fraction of the IR
	lundebyConvergence    = 0.001 // s, change of the crossover time that ends the iteration

	// lundebyMinFitRangeDB is the level range a regression must have above
	// its end point (lundebyAboveNoiseDB above the noise) before its slope
	// is accepted as a decay: the interval where the fit starts must lie at
	// least this far above that end point. Without it, a fluctuation of a
	// fraction of a dB between two intervals of stationary noise passes as
	// a decay. The value is this package's choice, not part of the described
	// method: half the end margin. In the tests it rejects stationary white
	// noise, also after octave-band filtering, and still fits a decay whose
	// loudest interval is 20 dB above the noise.
	lundebyMinFitRangeDB = lundebyAboveNoiseDB / 2

	// minHeadroomDB is how far the lower end of a decay-time regression range
	// must lie above the crossover level (ISO 3382 practice: the evaluation
	// range ends at least 10 dB above the noise).
	minHeadroomDB = 10

	// levelFloorDB stands in for 10·log10(0) in the smoothed envelope.
	levelFloorDB = -3000
)

// LundebyResult describes the late decay and the noise floor of an impulse
// response as estimated by [Analyzer.Lundeby].
//
// All times are in seconds from the first sample of the analysed slice; all
// levels are 10·log10 of the mean squared amplitude per sample, in the
// absolute units of the input (no normalisation to the peak).
type LundebyResult struct {
	// CrossoverIndex is the sample index of the crossover point, where the
	// late-decay regression line meets the noise level. It equals
	// round(CrossoverTime·SampleRate) clamped to [1, len(ir)].
	CrossoverIndex int
	// CrossoverTime is the crossover point in seconds.
	CrossoverTime float64
	// NoisePower is the estimated mean squared amplitude of the stationary
	// noise floor. It is 0 when the response ends in digital silence.
	NoisePower float64
	// NoiseLevelDB is 10·log10(NoisePower); -Inf for digital silence.
	NoiseLevelDB float64
	// DecaySlope is the slope of the late-decay regression line in dB/s
	// (negative). The corresponding reverberation time is -60/DecaySlope.
	DecaySlope float64
	// DecayIntercept is the level of the late-decay regression line at
	// t = 0 in dB.
	DecayIntercept float64
	// Iterations is the number of refinement iterations run after the
	// preliminary estimate.
	Iterations int
	// Converged reports whether the crossover time changed by less than
	// 1 ms in the last iteration.
	Converged bool
}

// tailEnergy returns the energy of the regression-line decay beyond the
// crossover, Σ_{n≥nc} E(tc)·r^(n−nc) = E(tc)/(1−r), with E(tc) the
// per-sample energy on the regression line and r its per-sample decay ratio.
// In continuous time this is Lundeby's E(tc)·T/(6·ln10).
func (r LundebyResult) tailEnergy(sampleRate float64) float64 {
	if r.NoisePower <= 0 || r.DecaySlope >= 0 {
		return 0
	}

	ec := math.Pow(10, (r.DecayIntercept+r.DecaySlope*r.CrossoverTime)/10)
	ratio := math.Pow(10, r.DecaySlope/(10*sampleRate))

	return ec / (1 - ratio)
}

// DecayTimes holds decay times derived from an energy decay curve, with the
// same regression ranges as [Metrics].
type DecayTimes struct {
	EDT       float64 // early decay time in seconds (0 to -10 dB)
	T20       float64 // RT from -5 to -25 dB slope
	T30       float64 // RT from -5 to -35 dB slope
	RT60      float64 // T30 if available, else T20
	PeakIndex int     // sample index of the IR peak; the curve starts here
}

type decayConfig struct {
	window           float64
	intervalsPer10dB int
	maxIterations    int
	subtractNoise    bool
}

func defaultDecayConfig() decayConfig {
	return decayConfig{
		window:           defaultLundebyWindow,
		intervalsPer10dB: defaultIntervalsPer10dB,
		maxIterations:    defaultLundebyIterations,
	}
}

// DecayOption configures [Analyzer.Lundeby], [Analyzer.CompensatedSchroederIntegral],
// [Analyzer.CompensatedDecayTimes] and [Analyzer.AnalyzeBands]. Invalid values
// are ignored and the default is kept.
type DecayOption func(*decayConfig)

// WithLundebyWindow sets the length in seconds of the local averaging
// interval for the preliminary Lundeby estimate. Default 30 ms (the method
// is described with 10–50 ms). Later iterations derive the interval from the
// estimated slope.
func WithLundebyWindow(seconds float64) DecayOption {
	return func(cfg *decayConfig) {
		if seconds > 0 && !math.IsInf(seconds, 1) {
			cfg.window = seconds
		}
	}
}

// WithIntervalsPer10dB sets how many averaging intervals cover 10 dB of
// decay in the refinement iterations. Default 5 (described range 3–10).
func WithIntervalsPer10dB(n int) DecayOption {
	return func(cfg *decayConfig) {
		if n > 0 {
			cfg.intervalsPer10dB = n
		}
	}
}

// WithMaxIterations sets the maximum number of Lundeby refinement
// iterations. Default 5.
func WithMaxIterations(n int) DecayOption {
	return func(cfg *decayConfig) {
		if n > 0 {
			cfg.maxIterations = n
		}
	}
}

// WithNoiseSubtraction subtracts the estimated noise power from the squared
// impulse response before the backward integration (Chu, 1978), in addition
// to the truncation and tail compensation of Lundeby et al. (1995).
func WithNoiseSubtraction() DecayOption {
	return func(cfg *decayConfig) {
		cfg.subtractNoise = true
	}
}

func applyDecayOptions(opts []DecayOption) decayConfig {
	cfg := defaultDecayConfig()
	for _, o := range opts {
		o(&cfg)
	}

	return cfg
}

// Lundeby estimates the noise floor, the late decay slope and the crossover
// point of an impulse response with the iterative method of Lundeby, Vigran,
// Bietz & Vorländer (1995), "Uncertainties of measurements in room
// acoustics", Acustica 81.
//
// The analysed slice should start at (or shortly before) the direct sound.
// The procedure is:
//
//  1. Square the IR and average it in local intervals (default 30 ms).
//  2. Estimate the noise power from the last 10 % of the IR.
//  3. Fit a line (dB over time) from the interval with the maximum level to
//     the first interval within 10 dB of the noise.
//  4. The preliminary crossover is where this line meets the noise level.
//  5. Choose a new interval length such that 10 dB of decay spans
//     5 intervals (see [WithIntervalsPer10dB]) and average again.
//  6. Estimate the noise from the point 10 dB of decay past the crossover,
//     but over at least the last 10 % of the IR.
//  7. Fit the late decay between 30 dB and 10 dB above the noise (a 20 dB
//     dynamic range); if the maximum is less than 30 dB above the noise,
//     start at the maximum.
//  8. Update the crossover; repeat 6–8 until it moves by less than 1 ms or
//     the iteration limit (default 5) is reached.
//
// The margins and ranges above were taken from a secondary description of
// the method (the MIT-licensed pyrato), not from the 1995 paper.
//
// Deviations: the averaging intervals do not overlap; the convergence
// threshold of 1 ms is this package's choice; when a refinement step cannot
// fit a decaying line, the previous estimate is kept and Converged is false.
// A fit is accepted only if the interval where it starts lies at least 5 dB
// above its end point, i.e. at least 15 dB above the noise (this package's
// choice, to reject interval-to-interval fluctuations of the noise); a
// refinement step that fails this keeps the previous estimate as above.
//
// Trailing zeros: if the last 10 % of the IR is exactly zero, the procedure
// is first run on the IR up to its last non-zero sample. If that succeeds
// and the crossover plus the 10 dB of further decay of step 6 lie before the
// last 10 % of that non-zero part, the part ends in a noise plateau and the
// zeros are padding: that result is returned, identical to the result for
// the IR without the zeros. Otherwise the decay itself ends in digital
// silence (a decaying tail has no plateau, so its crossover falls inside its
// own last 10 %): the crossover is the sample after the last non-zero
// sample, NoisePower is 0, and the slope is fitted from the loudest interval
// to the end of the non-zero part. For that fit the interval is shortened to
// half the non-zero part if needed, so that a decay shorter than two
// intervals is still fitted, and each interval is weighted by its number of
// samples, so that a partial last interval (one non-zero sample of a sparse
// tail, say) does not count as much as a whole one. This rule is this
// package's choice.
//
// Returns [ErrNoDecay] if the loudest averaging interval of the preliminary
// estimate is less than 15 dB above the noise or the level does not then
// fall to within 10 dB of the noise as a decaying line, and [ErrNoEnergy]
// for an all-zero IR.
func (a *Analyzer) Lundeby(ir []float64, opts ...DecayOption) (LundebyResult, error) {
	if len(ir) == 0 {
		return LundebyResult{}, ErrEmptyIR
	}

	if a.SampleRate <= 0 {
		return LundebyResult{}, ErrInvalidSampleRate
	}

	return a.lundeby(ir, applyDecayOptions(opts))
}

func (a *Analyzer) lundeby(ir []float64, cfg decayConfig) (LundebyResult, error) {
	energy := make([]float64, len(ir))
	for i, v := range ir {
		energy[i] = v * v
	}

	return a.lundebyEnergy(energy, cfg)
}

// lundebyEnergy is [Analyzer.Lundeby] on the squared impulse response
// (energy[n] = ir[n]², or any non-negative energy sequence). It does not
// modify energy.
func (a *Analyzer) lundebyEnergy(energy []float64, cfg decayConfig) (LundebyResult, error) {
	fs := a.SampleRate
	n := len(energy)

	lastNonZero := -1

	for i, e := range energy {
		if e > 0 {
			lastNonZero = i
		}
	}

	if lastNonZero < 0 {
		return LundebyResult{}, ErrNoEnergy
	}

	tailStart := tailStartIndex(n)
	noise := mean(energy[tailStart:])

	if noise <= 0 {
		// Trailing zeros: retry without them. The last sample of
		// energy[:active] is non-zero, so the retry takes the noise path
		// unless the mean of its tail underflows to 0 as well; with
		// active == n (a tail of subnormal energies whose mean rounds to 0)
		// there are no zeros to strip and the retry would not end, so the
		// tail counts as digital silence.
		active := lastNonZero + 1
		if active < n {
			if res, err := a.lundebyEnergy(energy[:active], cfg); err == nil && endsInNoisePlateau(res, active, fs) {
				return res, nil
			}
		}

		return a.silentTailDecay(energy, lastNonZero, cfg)
	}

	// Preliminary estimate (steps 1–4).
	blockLen := max(1, secondsToSamples(cfg.window, fs, n))
	times, levels := blockEnvelope(energy, blockLen, fs)
	noiseDB := 10 * math.Log10(noise)

	iMax := argMax(levels)
	if levels[iMax] < noiseDB+lundebyAboveNoiseDB+lundebyMinFitRangeDB {
		return LundebyResult{}, ErrNoDecay
	}

	iEnd := firstAtOrBelow(levels, iMax+1, noiseDB+lundebyAboveNoiseDB)
	if iEnd < 0 {
		return LundebyResult{}, ErrNoDecay
	}

	slope, intercept, ok := lineFit(times[iMax:iEnd+1], levels[iMax:iEnd+1])
	if !ok || slope >= 0 {
		return LundebyResult{}, ErrNoDecay
	}

	res := LundebyResult{
		NoisePower:     noise,
		NoiseLevelDB:   noiseDB,
		DecaySlope:     slope,
		DecayIntercept: intercept,
	}
	tc := clampTime((noiseDB-intercept)/slope, n, fs)

	// Refinement (steps 5–8).
	for it := 1; it <= cfg.maxIterations; it++ {
		decay10 := 10 / -slope // seconds per 10 dB of decay
		blockLen = max(1, clampSamples(fs*decay10/float64(cfg.intervalsPer10dB), n))
		times, levels = blockEnvelope(energy, blockLen, fs)

		noiseStart := clampSamples((tc+lundebyNoiseDecayDB/-slope)*fs, tailStart)

		newNoise := mean(energy[max(0, noiseStart):])
		if newNoise <= 0 {
			break
		}

		newNoiseDB := 10 * math.Log10(newNoise)

		iMax = argMax(levels)
		i0 := firstAtOrBelow(levels, iMax, newNoiseDB+lundebyAboveNoiseDB+lundebyDynamicRangeDB)
		i1 := -1

		if i0 >= 0 {
			i1 = firstAtOrBelow(levels, i0+1, newNoiseDB+lundebyAboveNoiseDB)
		}

		if i0 < 0 || i1 < 0 || levels[i0] < newNoiseDB+lundebyAboveNoiseDB+lundebyMinFitRangeDB {
			break
		}

		s, b, ok := lineFit(times[i0:i1+1], levels[i0:i1+1])
		if !ok || s >= 0 {
			break
		}

		newTc := clampTime((newNoiseDB-b)/s, n, fs)
		res.Iterations = it
		res.NoisePower, res.NoiseLevelDB = newNoise, newNoiseDB
		res.DecaySlope, res.DecayIntercept = s, b
		slope = s

		converged := math.Abs(newTc-tc) < lundebyConvergence
		tc = newTc

		if converged {
			res.Converged = true
			break
		}
	}

	res.CrossoverIndex = clampInt(int(math.Round(tc*fs)), 1, n)
	res.CrossoverTime = float64(res.CrossoverIndex) / fs

	return res, nil
}

// endsInNoisePlateau reports whether a result of the noise path on the
// non-zero part of an IR (length active) found a noise plateau: the
// crossover plus lundebyNoiseDecayDB of further decay, where step 6 starts
// averaging the noise, lies before the last lundebyTailFraction of the part.
// For a decay cut off while still decaying, the "noise" is the mean of its
// own last interval, which lies below the level at the start of that
// interval, so the crossover falls inside it and this is false.
func endsInNoisePlateau(res LundebyResult, active int, fs float64) bool {
	return res.CrossoverTime+lundebyNoiseDecayDB/-res.DecaySlope <= float64(tailStartIndex(active))/fs
}

// silentTailDecay handles an IR whose decay ends in digital silence: there is
// no noise to estimate, the crossover is the end of the non-zero part, and
// the slope is fitted from the maximum to that end.
func (a *Analyzer) silentTailDecay(energy []float64, lastNonZero int, cfg decayConfig) (LundebyResult, error) {
	fs := a.SampleRate
	active := energy[:lastNonZero+1]
	// At least two intervals, so that a decay shorter than two default
	// intervals is still fitted.
	blockLen := max(1, min(secondsToSamples(cfg.window, fs, len(active)), len(active)/2))
	times, levels := blockEnvelope(active, blockLen, fs)

	// Each interval level is a mean over its samples; the partial last one
	// has fewer and is weighted accordingly, so that a sparse tail whose last
	// non-zero sample opens a new interval does not dominate the fit.
	weights := make([]float64, len(levels))
	for k := range weights {
		weights[k] = float64(min(blockLen, len(active)-k*blockLen))
	}

	iMax := argMax(levels)

	slope, intercept, ok := weightedLineFit(times[iMax:], levels[iMax:], weights[iMax:])
	if !ok || slope >= 0 {
		return LundebyResult{}, ErrNoDecay
	}

	return LundebyResult{
		CrossoverIndex: lastNonZero + 1,
		CrossoverTime:  float64(lastNonZero+1) / fs,
		NoisePower:     0,
		NoiseLevelDB:   math.Inf(-1),
		DecaySlope:     slope,
		DecayIntercept: intercept,
		Converged:      true,
	}, nil
}

// CompensatedSchroederIntegral computes a noise-compensated energy decay
// curve in dB, normalised to 0 dB at the first sample.
//
// The squared IR is integrated backwards (Schroeder, 1965) from the
// crossover point found by [Analyzer.Lundeby] instead of from the end of the
// IR, and the energy of the truncated tail is added as a constant
// (Lundeby et al., 1995): with E(tc) the per-sample energy of the late-decay
// regression line at the crossover and T its reverberation time,
//
//	C = E(tc) · T / (6·ln 10)   (continuous form; the discrete sum is used)
//
// so that the curve keeps decaying linearly in dB up to the crossover instead
// of bending into the noise. With [WithNoiseSubtraction] the estimated noise
// power is subtracted from every squared sample before integration
// (Chu, 1978).
//
// The returned curve has length LundebyResult.CrossoverIndex, not len(ir):
// samples after the crossover are noise and are not part of the decay.
// Values whose integrated energy is not positive (possible with noise
// subtraction) are floored at -200 dB like [Analyzer.SchroederIntegral].
// If the IR ends in digital silence, no tail is added and the curve equals
// the plain Schroeder integral of the non-zero part.
//
// The errors are those of [Analyzer.Lundeby]; in particular [ErrNoDecay] when
// there is no measurable decay above the noise.
func (a *Analyzer) CompensatedSchroederIntegral(ir []float64, opts ...DecayOption) ([]float64, LundebyResult, error) {
	if len(ir) == 0 {
		return nil, LundebyResult{}, ErrEmptyIR
	}

	if a.SampleRate <= 0 {
		return nil, LundebyResult{}, ErrInvalidSampleRate
	}

	cfg := applyDecayOptions(opts)

	res, err := a.lundeby(ir, cfg)
	if err != nil {
		return nil, res, err
	}

	return a.compensatedCurve(ir, res, cfg.subtractNoise), res, nil
}

func (a *Analyzer) compensatedCurve(ir []float64, res LundebyResult, subtractNoise bool) []float64 {
	nc := res.CrossoverIndex
	curve := make([]float64, nc)

	noise := 0.0
	if subtractNoise {
		noise = res.NoisePower
	}

	cum := res.tailEnergy(a.SampleRate)
	for i := nc - 1; i >= 0; i-- {
		cum += ir[i]*ir[i] - noise
		curve[i] = cum
	}

	total := curve[0]
	for i, v := range curve {
		if total <= 0 || v <= 0 {
			curve[i] = -200
			continue
		}

		curve[i] = 10 * math.Log10(v/total)
	}

	return curve
}

// CompensatedDecayTimes computes EDT, T20, T30 and RT60 from the
// noise-compensated energy decay curve of [Analyzer.CompensatedSchroederIntegral].
//
// Like [Analyzer.Analyze], the analysis starts at the absolute peak of the
// IR; the returned LundebyResult is therefore relative to the peak
// (CrossoverIndex counts from DecayTimes.PeakIndex). The regression ranges
// and the RT60 choice are those of [Metrics].
//
// A decay time is reported (non-zero) only if the lower end of its range lies
// at least 10 dB above the level where the decay meets the noise, i.e. above
// the final value of the compensated curve: T30 needs about 45 dB and T20
// about 35 dB between the start of the decay curve and the crossover. Closer
// to the floor the noise still inflates the smoothed decay that the
// truncation uses, and the estimate is biased long (without
// [WithNoiseSubtraction], about +6 % for T30 at 40 dB in the tests). An IR
// that ends in digital silence has no such limit.
//
// The errors are those of [Analyzer.Lundeby] applied from the peak; in
// particular [ErrNoDecay] when there is no measurable decay above the noise.
func (a *Analyzer) CompensatedDecayTimes(ir []float64, opts ...DecayOption) (DecayTimes, LundebyResult, error) {
	if len(ir) == 0 {
		return DecayTimes{}, LundebyResult{}, ErrEmptyIR
	}

	if a.SampleRate <= 0 {
		return DecayTimes{}, LundebyResult{}, ErrInvalidSampleRate
	}

	cfg := applyDecayOptions(opts)
	peak := a.findPeak(ir)
	fromPeak := ir[peak:]

	res, err := a.lundeby(fromPeak, cfg)
	if err != nil {
		return DecayTimes{PeakIndex: peak}, res, err
	}

	return a.decayTimes(a.compensatedCurve(fromPeak, res, cfg.subtractNoise), res, peak), res, nil
}

// decayTimes evaluates the regression ranges on a compensated curve. A range
// is used only if its lower end lies at least minHeadroomDB above the
// curve's final value, which is the level where the decay meets the noise.
func (a *Analyzer) decayTimes(curve []float64, res LundebyResult, peak int) DecayTimes {
	limit := math.Inf(-1)
	if res.NoisePower > 0 && len(curve) > 0 {
		limit = curve[len(curve)-1] + minHeadroomDB
	}

	rt := func(startDB, endDB float64) float64 {
		if endDB < limit {
			return 0
		}

		return a.reverbTime(curve, startDB, endDB)
	}

	dt := DecayTimes{
		PeakIndex: peak,
		EDT:       rt(0, -10),
		T20:       rt(-5, -25),
		T30:       rt(-5, -35),
	}

	if dt.T30 > 0 {
		dt.RT60 = dt.T30
	} else {
		dt.RT60 = dt.T20
	}

	return dt
}

// tailStartIndex is the first sample of the last lundebyTailFraction of an IR
// of n samples, where the noise is averaged at least.
func tailStartIndex(n int) int {
	return min(int(math.Round((1-lundebyTailFraction)*float64(n))), n-1)
}

// secondsToSamples converts a duration to a sample count in [0, maxSamples]
// (see clampSamples).
func secondsToSamples(seconds, fs float64, maxSamples int) int {
	return clampSamples(seconds*fs, maxSamples)
}

// clampSamples rounds a sample count to an int in [0, maxSamples], clamping
// in floating point first so that huge or infinite counts do not overflow
// the int conversion.
func clampSamples(x float64, maxSamples int) int {
	return int(math.Round(math.Min(math.Max(x, 0), float64(maxSamples))))
}

// blockEnvelope averages energy in non-overlapping blocks of blockLen
// samples (the last block may be shorter) and returns the block centre times
// in seconds and the block levels in dB.
func blockEnvelope(energy []float64, blockLen int, fs float64) ([]float64, []float64) {
	nBlocks := (len(energy) + blockLen - 1) / blockLen
	times := make([]float64, nBlocks)
	levels := make([]float64, nBlocks)

	for k := range nBlocks {
		start := k * blockLen
		end := min(start+blockLen, len(energy))
		times[k] = (float64(start+end-1) / 2) / fs

		m := mean(energy[start:end])
		if m > 0 {
			levels[k] = 10 * math.Log10(m)
		} else {
			levels[k] = levelFloorDB
		}
	}

	return times, levels
}

// lineFit returns the least-squares line y = slope·x + intercept.
func lineFit(x, y []float64) (float64, float64, bool) {
	n := float64(len(x))
	if len(x) < 2 {
		return 0, 0, false
	}

	var sx, sy, sxx, sxy float64

	for i := range x {
		sx += x[i]
		sy += y[i]
		sxx += x[i] * x[i]
		sxy += x[i] * y[i]
	}

	den := n*sxx - sx*sx
	if den == 0 {
		return 0, 0, false
	}

	slope := (n*sxy - sx*sy) / den

	return slope, (sy - slope*sx) / n, true
}

// weightedLineFit returns the weighted least-squares line
// y = slope·x + intercept, minimising Σ w·(y − slope·x − intercept)².
func weightedLineFit(x, y, w []float64) (float64, float64, bool) {
	if len(x) < 2 {
		return 0, 0, false
	}

	var sw, sx, sy, sxx, sxy float64

	for i := range x {
		sw += w[i]
		sx += w[i] * x[i]
		sy += w[i] * y[i]
		sxx += w[i] * x[i] * x[i]
		sxy += w[i] * x[i] * y[i]
	}

	den := sw*sxx - sx*sx
	if den == 0 {
		return 0, 0, false
	}

	slope := (sw*sxy - sx*sy) / den

	return slope, (sy - slope*sx) / sw, true
}

func mean(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}

	var s float64
	for _, v := range x {
		s += v
	}

	return s / float64(len(x))
}

func argMax(x []float64) int {
	best := 0

	for i, v := range x {
		if v > x[best] {
			best = i
		}
	}

	return best
}

// firstAtOrBelow returns the first index ≥ from with x[i] ≤ limit, or -1.
func firstAtOrBelow(x []float64, from int, limit float64) int {
	for i := max(from, 0); i < len(x); i++ {
		if x[i] <= limit {
			return i
		}
	}

	return -1
}

func clampInt(v, lo, hi int) int {
	return min(max(v, lo), hi)
}

func clampTime(t float64, n int, fs float64) float64 {
	if math.IsNaN(t) {
		return float64(n) / fs
	}

	return math.Min(math.Max(t, 0), float64(n)/fs)
}
