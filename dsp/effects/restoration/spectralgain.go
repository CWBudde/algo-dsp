package restoration

import (
	"fmt"
	"math"
)

// GainRule selects how [SpectralGain] turns the a-posteriori SNR γ = |Y|²/σ²
// of a bin into a gain. The zero value is no rule and is rejected.
type GainRule int

const (
	// GainWiener is the Wiener gain ξ/(1+ξ) of the a-priori SNR ξ, which is
	// the decision-directed estimate of Ephraim & Malah 1984 (see
	// [SpectralGainConfig].DecisionWeight) or max(γ−1, 0) without it.
	GainWiener GainRule = iota + 1
	// GainSubtraction is power subtraction, √max(0, 1 − β/γ), with the
	// over-subtraction factor β.
	GainSubtraction
	// GainGate is 1 for γ at or above the gate threshold and the gain floor
	// below it.
	GainGate
)

// String returns the name [NewNoiseReducer] uses for the rule.
func (r GainRule) String() string {
	switch r {
	case GainWiener:
		return "wiener"
	case GainSubtraction:
		return "subtraction"
	case GainGate:
		return "gate"
	default:
		return fmt.Sprintf("GainRule(%d)", int(r))
	}
}

// SpectralGainConfig configures [NewSpectralGain]. Zero switches a smoothing
// off; it never selects a default. [DefaultSpectralGainConfig] returns the
// settings of [NoiseReducer] as a starting point.
//
// The three weights over time are per frame, not in seconds: each is the share
// of the previous frame that is kept. The decision-directed weight is defined
// per frame in the paper, [NoiseReducer] has its constants per frame, and so
// one convention holds for all of them and the type needs no hop size. The
// price is that a weight has to be converted when the hop changes: a time
// constant of τ seconds is the weight exp(−hop/τ).
type SpectralGainConfig struct {
	// Bins is the number of bins per frame, for example FFTSize/2+1, from 1
	// to 1<<20.
	Bins int
	// Rule is the gain rule. It has no default.
	Rule GainRule
	// MaxAttenuationDB is the largest attenuation in dB, at least 0: no gain
	// is below the floor 10^(−MaxAttenuationDB/20). Zero allows no attenuation,
	// so every gain is 1. math.Inf(1) removes the floor.
	MaxAttenuationDB float64
	// OverSubtraction is the factor β on the noise power of GainSubtraction.
	// It must be finite, and positive for that rule; the other rules do not
	// use it and accept 0.
	OverSubtraction float64
	// GateThreshold is the power ratio γ (not dB) at which GainGate opens. It
	// must be finite, and positive for that rule; the other rules do not use
	// it and accept 0.
	GateThreshold float64
	// DecisionWeight is α in [0, 1) of the decision-directed a-priori SNR of
	// GainWiener (Ephraim & Malah 1984, eq. 51),
	//
	//	ξ(λ) = α·|G(λ−1)·Y(λ−1)|²/σ²(λ−1) + (1−α)·max(γ(λ)−1, 0).
	//
	// The estimate of the previous frame is related to the noise of that
	// frame, as in the paper. G is the gain after all smoothing. Zero leaves
	// ξ = max(γ−1, 0). The other rules do not use it.
	DecisionWeight float64
	// RiseSmoothing is the weight in [0, 1) of the previous gain while the
	// gain rises: G(λ) = w·G(λ−1) + (1−w)·target. Zero opens at once.
	RiseSmoothing float64
	// FallSmoothing is the same weight while the gain falls. Zero closes at
	// once.
	FallSmoothing float64
	// NeighbourWeight is the weight in [0, 1] of the mean over the five-bin
	// neighbourhood (weights 1, 2, 3, 2, 1, cut and normalised anew at both
	// ends); the gain of the bin itself has the rest. It suppresses isolated
	// gain openings. Zero leaves the bins independent of each other.
	NeighbourWeight float64
	// StartAtFloor starts all gains at the floor, with an a-priori SNR of 0
	// before the first frame, as [NoiseReducer] does: with smoothing, the
	// signal fades in over the first frames. False starts open: the first
	// frame is smoothed against a gain of 1, and, as there is no earlier
	// estimate, its ξ is max(γ−1, 0) without the factor 1−α. With all
	// smoothing off the two are the same.
	StartAtFloor bool
}

// DefaultSpectralGainConfig returns the settings of [NoiseReducer] with the
// "wiener" method: a decision weight of 0.96, 0.82 and 0.92 of the previous
// gain kept while it rises and falls, a neighbourhood weight of 0.1, a start at
// the floor, and, for the other rules, an over-subtraction of 1.5 and a gate
// threshold of 2. The maximum attenuation, which [NewNoiseReducer] takes as an
// argument, is 24 dB. These settings suit stationary noise; they dull an onset,
// which opens by 18 % of the remaining distance per frame.
func DefaultSpectralGainConfig(bins int) SpectralGainConfig {
	return SpectralGainConfig{
		Bins:             bins,
		Rule:             GainWiener,
		MaxAttenuationDB: 24,
		OverSubtraction:  1.5,
		GateThreshold:    2,
		DecisionWeight:   0.96,
		RiseSmoothing:    0.82,
		FallSmoothing:    0.92,
		NeighbourWeight:  0.1,
		StartAtFloor:     true,
	}
}

// SpectralGain computes a gain per bin from the power of a frame and a noise
// power spectrum that is passed with every frame, so the noise may change over
// time: late reverberation, or the running estimate of [MinimumStatistics].
// [NoiseReducer] applies the same rules with a fixed [NoiseProfile].
//
// Power and noise are unnormalised powers |Y|² in the same units, as
// [NoiseProfile] and [MinimumStatistics] use them; only their ratio matters.
// Before the smoothing over time and over bins, a bin with a noise power of 0
// has a gain of 1, also when it is silent, and a silent bin in noise has the
// floor; under GainWiener with a decision weight the frame before a silent one
// can still hold its gain up. After a frame without noise a bin that held a
// signal counts as an unbounded SNR in the decision-directed estimate, and a
// silent one as an SNR of 0.
//
// Process and GainsInto do not allocate and share one state: call one of them
// once per frame. One caller owns a SpectralGain. The zero value has no bins;
// use [NewSpectralGain].
//
// Y. Ephraim and D. Malah, "Speech enhancement using a minimum mean-square
// error short-time spectral amplitude estimator", IEEE Trans. Acoust. Speech
// Signal Process. 32(6), pp. 1109–1121, 1984. The decision-directed estimate is
// taken from there, not the amplitude estimator. Deviation: the first frame
// does not use the paper's start value ξ(0) = α + (1−α)·max(γ(0)−1, 0), see
// [SpectralGainConfig].StartAtFloor.
type SpectralGain struct {
	core         gainCore
	power        []float64
	startAtFloor bool
}

// NewSpectralGain validates cfg and allocates all state. It fails for a value
// outside the range given at its field.
func NewSpectralGain(cfg SpectralGainConfig) (*SpectralGain, error) {
	if cfg.Bins < 1 || cfg.Bins > 1<<20 {
		return nil, fmt.Errorf("restoration.gain: invalid number of bins %d", cfg.Bins)
	}

	if cfg.Rule < GainWiener || cfg.Rule > GainGate {
		return nil, fmt.Errorf("restoration.gain: unknown rule %v", cfg.Rule)
	}

	// Written so that NaN fails; +Inf is allowed.
	if !(cfg.MaxAttenuationDB >= 0) {
		return nil, fmt.Errorf("restoration.gain: invalid maximum attenuation %g dB", cfg.MaxAttenuationDB)
	}

	if !finite(cfg.OverSubtraction) || cfg.OverSubtraction < 0 || (cfg.Rule == GainSubtraction && cfg.OverSubtraction == 0) {
		return nil, fmt.Errorf("restoration.gain: invalid over-subtraction %g", cfg.OverSubtraction)
	}

	if !finite(cfg.GateThreshold) || cfg.GateThreshold < 0 || (cfg.Rule == GainGate && cfg.GateThreshold == 0) {
		return nil, fmt.Errorf("restoration.gain: invalid gate threshold %g", cfg.GateThreshold)
	}

	for _, w := range [...]float64{cfg.DecisionWeight, cfg.RiseSmoothing, cfg.FallSmoothing} {
		if !(w >= 0 && w < 1) {
			return nil, fmt.Errorf("restoration.gain: smoothing weight %g outside [0, 1)", w)
		}
	}

	if !(cfg.NeighbourWeight >= 0 && cfg.NeighbourWeight <= 1) {
		return nil, fmt.Errorf("restoration.gain: neighbourhood weight %g outside [0, 1]", cfg.NeighbourWeight)
	}

	floor := math.Pow(10, -cfg.MaxAttenuationDB/20)
	g := &SpectralGain{
		core: gainCore{
			rule:            cfg.Rule,
			overSubtraction: cfg.OverSubtraction,
			gateThreshold:   cfg.GateThreshold,
			floor:           floor,
			decisionWeight:  cfg.DecisionWeight,
			instantWeight:   1 - cfg.DecisionWeight,
			rise:            1 - cfg.RiseSmoothing,
			fall:            1 - cfg.FallSmoothing,
			neighbourWeight: cfg.NeighbourWeight,
			ownWeight:       1 - cfg.NeighbourWeight,
			low:             floor,
			high:            1,
			maxPrioriSNR:    math.MaxFloat64,
		},
		power:        make([]float64, cfg.Bins),
		startAtFloor: cfg.StartAtFloor,
	}
	g.core.allocate(cfg.Bins)
	g.Reset()

	return g, nil
}

// Reset returns to the state before the first frame.
func (g *SpectralGain) Reset() {
	if g == nil {
		return
	}

	start := 1.0
	if g.startAtFloor {
		start = g.core.floor
	}

	g.core.reset(start)
	g.core.noDecision = !g.startAtFloor
}

// Process multiplies the bins of one frame by their gains in place. noise is
// the noise power per bin. The gains are those GainsInto returns for the powers
// of the bins, up to the rounding of these powers. A wrong length, a bin that is not finite or whose power
// overflows, and a noise power that is negative or not finite are errors; they
// change neither the bins nor the state.
func (g *SpectralGain) Process(bins []complex128, noise []float64) error {
	if g == nil || len(bins) != len(g.power) || len(noise) != len(g.power) {
		return fmt.Errorf("restoration.gain: invalid number of bins")
	}

	for k, b := range bins {
		power := real(b)*real(b) + imag(b)*imag(b)
		if !finite(power) {
			return fmt.Errorf("restoration.gain: nonfinite bin or power")
		}

		g.power[k] = power
	}

	if err := checkPowers(noise); err != nil {
		return err
	}

	g.step(g.power, noise)

	for k, gain := range g.core.gain {
		bins[k] *= complex(gain, 0)
	}

	return nil
}

// GainsInto writes the gains of one frame to dst, for one gain that is applied
// to several channels: power is then for example the mean of their powers.
// noise is the noise power per bin. dst may be power or noise itself. A wrong
// length and a power that is negative or not finite are errors; they change
// neither dst nor the state.
func (g *SpectralGain) GainsInto(dst, power, noise []float64) error {
	if g == nil || len(dst) != len(g.power) || len(power) != len(g.power) || len(noise) != len(g.power) {
		return fmt.Errorf("restoration.gain: invalid number of bins")
	}

	if err := checkPowers(power); err != nil {
		return err
	}

	if err := checkPowers(noise); err != nil {
		return err
	}

	g.step(power, noise)
	copy(dst, g.core.gain)

	return nil
}

func (g *SpectralGain) step(power, noise []float64) {
	g.core.update(power, noise)
	g.core.noDecision = false

	for k, gain := range g.core.gain {
		g.core.decide(k, gain*gain*power[k], noise[k])
	}
}

func checkPowers(x []float64) error {
	for _, v := range x {
		if !finite(v) || v < 0 {
			return fmt.Errorf("restoration.gain: negative or nonfinite power")
		}
	}

	return nil
}

// gainCore holds the gain rules and the smoothing of [SpectralGain] and
// [NoiseReducer].
//
// The output of NoiseReducer is pinned bit for bit
// (TestNoiseReducerMatchesReference). Both weights of a pair are stored for
// that, because 1−0.96 is not the float64 nearest to 0.04, which NoiseReducer
// has always used. The limits low, high and maxPrioriSNR are fields for the
// same reason: NoiseReducer never had them and leaves them open.
type gainCore struct {
	rule                           GainRule
	overSubtraction, gateThreshold float64
	floor                          float64
	decisionWeight, instantWeight  float64 // α and 1−α
	rise, fall                     float64 // share of the distance per frame
	ownWeight, neighbourWeight     float64

	// low and high bound the smoothed gain: rounding of the weighted means can
	// take it below the floor in the last bit; high is the same precaution at
	// 1, where no such case is known. maxPrioriSNR keeps ξ/(1+ξ) from becoming
	// Inf/Inf, which is NaN; NoiseReducer still returns NaN there (a bin power
	// above about 1.8e284 over a profile power of 1e-24 or less).
	low, high, maxPrioriSNR float64

	gain     []float64 // G(λ−1), then G(λ)
	decision []float64 // α·|G·Y|²/σ² of the previous frame
	target   []float64 // scratch: gain of the rule, before smoothing

	// noDecision is set while there is no previous frame to take the
	// decision-directed estimate from, and none is to be assumed.
	noDecision bool
}

func (c *gainCore) allocate(bins int) {
	c.gain, c.decision, c.target = make([]float64, bins), make([]float64, bins), make([]float64, bins)
}

func (c *gainCore) reset(gain float64) {
	for k := range c.gain {
		c.gain[k] = gain
	}

	clear(c.decision)
}

// update computes the gains of a frame. The caller has checked the input and
// calls decide for every bin afterwards.
func (c *gainCore) update(power, noise []float64) {
	instantWeight := c.instantWeight
	if c.noDecision {
		instantWeight = 1
	}

	gains, targets := c.gain, c.target[:len(c.gain)]
	power, noise, decisions := power[:len(gains)], noise[:len(gains)], c.decision[:len(gains)]

	for k, n := range noise {
		gain := 1.0

		if n > 0 {
			gamma := power[k] / n

			switch c.rule {
			case GainWiener:
				xi := math.Min(decisions[k]+instantWeight*math.Max(gamma-1, 0), c.maxPrioriSNR)
				gain = xi / (1 + xi)
			case GainSubtraction:
				gain = 0
				if gamma > 0 {
					gain = math.Sqrt(math.Max(0, 1-c.overSubtraction/gamma))
				}
			case GainGate:
				if gamma < c.gateThreshold {
					gain = c.floor
				}
			}
		}

		targets[k] = math.Max(c.floor, math.Min(1, gain))
	}

	for k, old := range gains {
		// A five-bin neighbourhood suppresses isolated random gain openings.
		sum, weight := 0.0, 0.0

		for j := max(0, k-2); j <= min(len(targets)-1, k+2); j++ {
			w := float64(3 - absInt(j-k))
			sum += targets[j] * w
			weight += w
		}

		target := c.ownWeight*targets[k] + c.neighbourWeight*sum/weight

		coefficient := c.rise
		if target < old {
			coefficient = c.fall
		}

		// Without smoothing the old gain must not leave a rounding error.
		gain := target
		if coefficient != 1 {
			gain = old + coefficient*(target-old)
		}

		gains[k] = math.Max(c.low, math.Min(c.high, gain))
	}
}

// decide stores the decision-directed part of the a-priori SNR of the next
// frame from estimate = |G·Y|² and the noise power of this one.
func (c *gainCore) decide(k int, estimate, noise float64) {
	switch {
	case c.decisionWeight == 0 || estimate == 0:
		c.decision[k] = 0
	case noise == 0:
		// Not left to the division: it gives −Inf for a noise of −0 and NaN
		// if the product with a subnormal estimate rounds to 0.
		c.decision[k] = math.Inf(1)
	default:
		c.decision[k] = c.decisionWeight * estimate / noise
	}
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}

	return x
}
