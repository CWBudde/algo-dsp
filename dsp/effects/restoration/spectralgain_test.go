package restoration

import (
	"math"
	"math/cmplx"
	"math/rand/v2"
	"slices"
	"testing"
)

var gainRules = []GainRule{GainWiener, GainSubtraction, GainGate}

// plainGain is a configuration without any smoothing.
func plainGain(bins int, rule GainRule) SpectralGainConfig {
	return SpectralGainConfig{Bins: bins, Rule: rule, MaxAttenuationDB: 30, OverSubtraction: 1.5, GateThreshold: 2}
}

func newGain(t *testing.T, cfg SpectralGainConfig) *SpectralGain {
	t.Helper()

	g, err := NewSpectralGain(cfg)
	if err != nil {
		t.Fatal(err)
	}

	return g
}

func gainsOf(t *testing.T, g *SpectralGain, power, noise []float64) []float64 {
	t.Helper()

	dst := make([]float64, len(power))
	if err := g.GainsInto(dst, power, noise); err != nil {
		t.Fatal(err)
	}

	return dst
}

// closedForm is the gain of a rule without smoothing, as a function of the
// power and the noise alone.
func closedForm(cfg SpectralGainConfig, power, noise float64) float64 {
	floor := math.Pow(10, -cfg.MaxAttenuationDB/20)
	gain := 1.0

	switch cfg.Rule {
	case GainWiener:
		gain = math.Max(0, 1-noise/power)
	case GainSubtraction:
		gain = math.Sqrt(math.Max(0, 1-cfg.OverSubtraction*noise/power))
	case GainGate:
		if power < cfg.GateThreshold*noise {
			gain = floor
		}
	}

	return math.Max(floor, gain)
}

func near(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance }

func randomPowers(rng *rand.Rand, n int, lo, hi float64) []float64 {
	x := make([]float64, n)
	for i := range x {
		x[i] = math.Pow(10, lo+(hi-lo)*rng.Float64())
	}

	return x
}

// The point of the type: under a constant input the noise falls by 1.5 dB per
// frame from 10 dB above the signal to 50 dB below it, and with the smoothing
// off the gain of every frame is the closed form at the noise of that frame.
func TestSpectralGainFollowsDecayingNoise(t *testing.T) {
	for _, rule := range gainRules {
		t.Run(rule.String(), func(t *testing.T) {
			cfg := plainGain(8, rule)
			g := newGain(t, cfg)
			power, noise := make([]float64, 8), make([]float64, 8)
			first, last := 0.0, 0.0

			for frame := range 41 {
				for k := range power {
					power[k] = 3 * float64(k+1)
					noise[k] = power[k] * math.Pow(10, 1-0.15*float64(frame))
				}

				gains := gainsOf(t, g, power, noise)
				for k, got := range gains {
					want := closedForm(cfg, power[k], noise[k])
					if !near(got, want, 1e-14) {
						t.Fatalf("frame %d bin %d: gain %g, closed form %g", frame, k, got, want)
					}
				}

				if frame == 0 {
					first = gains[0]
				}

				last = gains[0]
			}

			if !near(first, math.Pow(10, -1.5), 1e-15) || last < 0.9999 {
				t.Fatalf("gain runs from %g to %g, want from the floor to 1", first, last)
			}
		})
	}
}

// With everything off a frame is not influenced by the frames before it.
func TestSpectralGainWithoutSmoothingHasNoMemory(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))

	for _, rule := range gainRules {
		used := newGain(t, plainGain(33, rule))

		for frame := range 200 {
			power, noise := randomPowers(rng, 33, -6, 6), randomPowers(rng, 33, -6, 6)
			got := gainsOf(t, used, power, noise)

			if want := gainsOf(t, newGain(t, plainGain(33, rule)), power, noise); !slices.Equal(got, want) {
				t.Fatalf("%v frame %d: used %v, fresh %v", rule, frame, got, want)
			}
		}
	}
}

// An onset 20 dB above the noise after 50 frames of noise only: without
// smoothing it gets the gain of the rule at once, with the settings of
// NoiseReducer it loses more than 10 dB in its first frame.
func TestSpectralGainOnset(t *testing.T) {
	const snr = 100.0

	onset := func(cfg SpectralGainConfig) float64 {
		g := newGain(t, cfg)
		noise := []float64{1, 1, 1, 1, 1}

		for range 50 {
			gainsOf(t, g, []float64{1, 1, 1, 1, 1}, noise)
		}

		return gainsOf(t, g, []float64{snr, snr, snr, snr, snr}, noise)[2]
	}

	for _, rule := range gainRules {
		cfg := plainGain(5, rule)
		if got, want := onset(cfg), closedForm(cfg, snr, 1); !near(got, want, 1e-14) || want < 0.98 {
			t.Fatalf("%v: onset gain %g, want %g", rule, got, want)
		}
	}

	smoothed := onset(DefaultSpectralGainConfig(5))
	t.Logf("first frame of the onset with the default smoothing: gain %.4f", smoothed) // 0.1954

	if smoothed > 0.3 {
		t.Fatalf("default smoothing passes the onset with %g: the comparison shows nothing", smoothed)
	}
}

// The decision-directed a-priori SNR of Ephraim & Malah 1984, eq. (51):
// α·A²(λ−1)/σ²(λ−1) + (1−α)·max(γ(λ)−1, 0), written out for one bin with a
// noise that changes by up to 20 dB from frame to frame.
func TestSpectralGainDecisionDirected(t *testing.T) {
	const alpha = 0.9

	rng := rand.New(rand.NewPCG(3, 4))
	cfg := plainGain(1, GainWiener)
	cfg.DecisionWeight = alpha
	g := newGain(t, cfg)
	floor := math.Pow(10, -1.5)
	previous := 0.0 // G²·γ of the previous frame

	for frame := range 500 {
		power, noise := math.Pow(10, 2*rng.Float64()), math.Pow(10, 2*rng.Float64())
		gamma := power / noise
		xi := alpha*previous + (1-alpha)*math.Max(gamma-1, 0)

		if frame == 0 {
			xi = math.Max(gamma-1, 0) // starts open: there is no estimate yet
		}

		want := math.Max(floor, xi/(1+xi))
		if got := gainsOf(t, g, []float64{power}, []float64{noise})[0]; !near(got, want, 1e-12) {
			t.Fatalf("frame %d: gain %g, want %g", frame, got, want)
		}

		previous = want * want * gamma
	}
}

func TestSpectralGainTimeSmoothing(t *testing.T) {
	cfg := plainGain(1, GainGate)
	cfg.RiseSmoothing, cfg.FallSmoothing = 0.5, 0.8
	g := newGain(t, cfg)
	floor := math.Pow(10, -1.5)

	// Closed bin: from 1 towards the floor, 0.8 of the distance per frame.
	last := 0.0

	for n := 1; n <= 10; n++ {
		last = gainsOf(t, g, []float64{1}, []float64{1})[0]
		if want := floor + (1-floor)*math.Pow(0.8, float64(n)); !near(last, want, 1e-14) {
			t.Fatalf("fall frame %d: %g, want %g", n, last, want)
		}
	}

	// Open bin: towards 1, half of the distance per frame.
	start := last

	for n := 1; n <= 10; n++ {
		got := gainsOf(t, g, []float64{100}, []float64{1})[0]
		if want := 1 - (1-start)*math.Pow(0.5, float64(n)); !near(got, want, 1e-14) {
			t.Fatalf("rise frame %d: %g, want %g", n, got, want)
		}
	}
}

// One open bin among closed ones, in the middle and at the edge, where the
// neighbourhood is cut and its weights 1, 2, 3, 2, 1 are normalised anew.
func TestSpectralGainNeighbourhood(t *testing.T) {
	cfg := plainGain(9, GainGate)
	cfg.MaxAttenuationDB = math.Inf(1)
	cfg.NeighbourWeight = 0.6

	for _, c := range []struct {
		open int
		want []float64
	}{
		{4, []float64{0, 0, 0.6 / 9, 0.6 * 2 / 9, 0.4 + 0.6*3/9, 0.6 * 2 / 9, 0.6 / 9, 0, 0}},
		{0, []float64{0.4 + 0.6*3/6, 0.6 * 2 / 8, 0.6 / 9, 0, 0, 0, 0, 0, 0}},
	} {
		power, noise := make([]float64, 9), make([]float64, 9)
		for k := range noise {
			noise[k] = 1
		}

		power[c.open] = 10

		for k, got := range gainsOf(t, newGain(t, cfg), power, noise) {
			if !near(got, c.want[k], 1e-15) {
				t.Fatalf("open bin %d: gain %d is %g, want %g", c.open, k, got, c.want[k])
			}
		}
	}
}

// Every gain lies in [floor, 1], exactly, whatever is smoothed. The floor is
// reached, so the bound is not empty.
func TestSpectralGainNeverExceedsMaxAttenuation(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))

	for _, rule := range gainRules {
		for range 60 {
			cfg := plainGain(17, rule)
			cfg.MaxAttenuationDB = 80 * rng.Float64()
			cfg.StartAtFloor = rng.IntN(2) == 0

			if rng.IntN(4) > 0 {
				cfg.DecisionWeight, cfg.RiseSmoothing, cfg.FallSmoothing = rng.Float64(), 0.9*rng.Float64(), 0.9*rng.Float64()
				cfg.NeighbourWeight = rng.Float64()
			}

			g := newGain(t, cfg)
			floor := math.Pow(10, -cfg.MaxAttenuationDB/20)
			lowest := 1.0

			for frame := range 900 {
				lo, hi := -4.0, 4.0
				if frame > 500 {
					lo, hi = -12, -11 // quiet frames let every gain settle at the floor
				}

				for k, gain := range gainsOf(t, g, randomPowers(rng, 17, lo, hi), randomPowers(rng, 17, -2, 2)) {
					if !(gain >= floor && gain <= 1) {
						t.Fatalf("%+v frame %d bin %d: gain %v outside [%v, 1]", cfg, frame, k, gain, floor)
					}

					lowest = math.Min(lowest, gain)
				}
			}

			if lowest > floor*(1+1e-9) {
				t.Fatalf("%+v: lowest gain %g, floor %g", cfg, lowest, floor)
			}
		}
	}
}

func TestSpectralGainFirstFrame(t *testing.T) {
	// γ = 11, so the Wiener gain is 10/11 without the decision-directed
	// estimate and 0.4/1.4 with the weight 0.96 and no estimate before it.
	power, noise := []float64{11}, []float64{1}
	cfg := plainGain(1, GainWiener)
	cfg.DecisionWeight, cfg.RiseSmoothing, cfg.FallSmoothing = 0.96, 0.82, 0.92
	floor := math.Pow(10, -1.5)

	open := gainsOf(t, newGain(t, cfg), power, noise)[0]
	if want := 1 + 0.08*(10.0/11-1); !near(open, want, 1e-14) {
		t.Fatalf("open start: %g, want %g", open, want)
	}

	cfg.StartAtFloor = true

	closed := gainsOf(t, newGain(t, cfg), power, noise)[0]
	if want := floor + 0.18*(0.4/1.4-floor); !near(closed, want, 1e-14) {
		t.Fatalf("start at the floor: %g, want %g", closed, want)
	}
}

func TestSpectralGainReset(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))

	for _, atFloor := range []bool{false, true} {
		cfg := DefaultSpectralGainConfig(9)
		cfg.StartAtFloor = atFloor
		g := newGain(t, cfg)

		var powers, noises, want [][]float64

		for range 20 {
			powers, noises = append(powers, randomPowers(rng, 9, -1, 3)), append(noises, randomPowers(rng, 9, -1, 1))
			want = append(want, gainsOf(t, g, powers[len(powers)-1], noises[len(noises)-1]))
		}

		if slices.Equal(gainsOf(t, g, powers[0], noises[0]), want[0]) {
			t.Fatal("no memory to reset")
		}

		g.Reset()

		for i := range want {
			if got := gainsOf(t, g, powers[i], noises[i]); !slices.Equal(got, want[i]) {
				t.Fatalf("frame %d after Reset: %v, want %v", i, got, want[i])
			}
		}
	}
}

func TestSpectralGainEdgePowers(t *testing.T) {
	const huge, tiny = math.MaxFloat64, math.SmallestNonzeroFloat64

	for _, rule := range gainRules {
		for _, weight := range []float64{0, 0.96} {
			cfg := plainGain(1, rule)
			cfg.DecisionWeight = weight
			floor := math.Pow(10, -1.5)

			// Each case runs three frames, so that the ratio stored for the
			// decision-directed estimate is used as well.
			for _, c := range []struct {
				name               string
				power, noise, want float64
			}{
				{"no noise", 1, 0, 1},
				{"silence without noise", 0, 0, 1},
				{"negative zero noise", 1, math.Copysign(0, -1), 1},
				{"silence in noise", 0, 1, floor},
				{"negative zero power", math.Copysign(0, -1), 1, floor},
				{"silence in the smallest noise", 0, tiny, floor},
				{"overflowing ratio", huge, tiny, 1},
				{"largest power without noise", huge, 0, 1},
				{"smallest power in the largest noise", tiny, huge, floor},
			} {
				g := newGain(t, cfg)

				for frame := range 3 {
					if got := gainsOf(t, g, []float64{c.power}, []float64{c.noise})[0]; got != c.want {
						t.Fatalf("%v weight %g, %s, frame %d: gain %v, want %v", rule, weight, c.name, frame, got, c.want)
					}
				}
			}
		}
	}

	// A frame without noise is an unbounded SNR for the frame after it if it
	// held a signal, and no estimate at all if it was silent.
	cfg := plainGain(2, GainWiener)
	cfg.DecisionWeight = 0.96
	g := newGain(t, cfg)
	gainsOf(t, g, []float64{1, 0}, []float64{0, 0})

	if got := gainsOf(t, g, []float64{1, 11}, []float64{1, 1}); got[0] != 1 || !near(got[1], 0.4/1.4, 1e-14) {
		t.Fatalf("gains after a frame without noise: %v", got)
	}

	// The same for the zeros and powers that make α·estimate/noise something
	// else than +Inf: a negative zero, and an estimate that rounds to 0.
	negativeZero := math.Copysign(0, -1)

	for _, c := range []struct{ weight, power, noise float64 }{
		{0.96, 1, negativeZero}, {0.3, tiny, 0}, {0.3, tiny, negativeZero}, {0.96, huge, 0},
	} {
		cfg := plainGain(1, GainWiener)
		cfg.DecisionWeight = c.weight
		g := newGain(t, cfg)
		gainsOf(t, g, []float64{c.power}, []float64{c.noise})

		for frame, want := range []float64{1, c.weight / (1 + c.weight)} {
			if got := gainsOf(t, g, []float64{1}, []float64{1})[0]; !near(got, want, 1e-14) {
				t.Fatalf("%+v: gain %v in frame %d with noise, want %v", c, got, frame, want)
			}
		}
	}

	// Apart from the smoothing: noise that vanishes opens the gain gradually.
	smooth := plainGain(1, GainSubtraction)
	smooth.RiseSmoothing, smooth.StartAtFloor = 0.5, true

	if got, floor := gainsOf(t, newGain(t, smooth), []float64{1}, []float64{0})[0], math.Pow(10, -1.5); !near(got, (1+floor)/2, 1e-15) {
		t.Fatalf("smoothed gain without noise %g", got)
	}
}

// The gate is open at its threshold.
func TestSpectralGainGateThreshold(t *testing.T) {
	cfg := plainGain(2, GainGate)
	cfg.GateThreshold = 4

	got := gainsOf(t, newGain(t, cfg), []float64{8, math.Nextafter(8, 0)}, []float64{2, 2})
	if got[0] != 1 || got[1] > 0.04 {
		t.Fatalf("gains at and below the threshold: %v", got)
	}
}

// No limit on the attenuation: the closed forms reach 0.
func TestSpectralGainUnlimitedAttenuation(t *testing.T) {
	for _, rule := range gainRules {
		cfg := plainGain(1, rule)
		cfg.MaxAttenuationDB = math.Inf(1)

		if got := gainsOf(t, newGain(t, cfg), []float64{1}, []float64{1})[0]; got != 0 {
			t.Fatalf("%v: gain %g, want 0", rule, got)
		}

		cfg.MaxAttenuationDB = 0

		if got := gainsOf(t, newGain(t, cfg), []float64{1}, []float64{1})[0]; got != 1 {
			t.Fatalf("%v: gain %g without attenuation, want 1", rule, got)
		}
	}
}

// Process is GainsInto on the powers of the bins, followed by the product. The
// powers can differ in the last bit: the compiler may fuse one or the other
// product of re²+im² with the sum (arm64), and chooses anew at every place.
func TestSpectralGainProcessMatchesGainsInto(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 10))

	for _, rule := range gainRules {
		cfg := DefaultSpectralGainConfig(33)
		cfg.Rule = rule
		direct, viaGains := newGain(t, cfg), newGain(t, cfg)

		for frame := range 300 {
			power, noise := randomPowers(rng, 33, -3, 3), randomPowers(rng, 33, -2, 2)
			left, right := make([]complex128, 33), make([]complex128, 33)

			for k, p := range power {
				left[k] = cmplx.Rect(math.Sqrt(p), 6*rng.Float64())
				power[k] = real(left[k])*real(left[k]) + imag(left[k])*imag(left[k])
			}

			copy(right, left)

			if err := direct.Process(left, noise); err != nil {
				t.Fatal(err)
			}

			// dst may be the slice of the powers.
			if err := viaGains.GainsInto(power, power, noise); err != nil {
				t.Fatal(err)
			}

			for k, gain := range power {
				if want := right[k] * complex(gain, 0); cmplx.Abs(left[k]-want) > 1e-12*cmplx.Abs(right[k]) {
					t.Fatalf("%v frame %d bin %d: %v, want %v times %g", rule, frame, k, left[k], right[k], gain)
				}
			}
		}
	}
}

// The defaults are the settings of NoiseReducer with a constant noise. The two
// differ in the rounding of 1−0.96, 1−0.82 and 1−0.92 only.
func TestSpectralGainDefaultsMatchNoiseReducer(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	profile := referenceProfile(t, rng, -4, 4)
	noise := profile.Powers()

	if got := DefaultSpectralGainConfig(1); got.MaxAttenuationDB != 24 || got.Rule != GainWiener {
		t.Fatalf("defaults %+v", got)
	}

	for k := range noise {
		noise[k] = math.Max(noise[k], 1e-24)
	}

	for _, rule := range gainRules {
		cfg := DefaultSpectralGainConfig(len(noise))
		cfg.Rule = rule
		g := newGain(t, cfg)

		r, err := NewNoiseReducer(profile, cfg.MaxAttenuationDB, rule.String())
		if err != nil {
			t.Fatal(err)
		}

		worst := 0.0

		for range 500 {
			a := make([]complex128, len(noise))
			for k := range a {
				a[k] = cmplx.Rect(math.Sqrt(noise[k])*math.Pow(10, 3*rng.Float64()-1.5), 6*rng.Float64())
			}

			b := slices.Clone(a)

			if err := r.ProcessSpectrum(a); err != nil {
				t.Fatal(err)
			}

			if err := g.Process(b, noise); err != nil {
				t.Fatal(err)
			}

			for k := range a {
				worst = math.Max(worst, cmplx.Abs(a[k]-b[k])/cmplx.Abs(a[k]))
			}
		}

		t.Logf("%v: largest relative difference %.2g", rule, worst)

		if worst > 1e-12 {
			t.Fatalf("%v: relative difference %g", rule, worst)
		}
	}
}

func TestSpectralGainRejectsInvalidFrames(t *testing.T) {
	cfg := DefaultSpectralGainConfig(4)
	g, twin := newGain(t, cfg), newGain(t, cfg)
	power, noise := []float64{1, 20, 3, 0}, []float64{1, 2, 0, 4}
	gainsOf(t, g, power, noise)
	gainsOf(t, twin, power, noise)

	badGains := func(name string, dst, p, n []float64) {
		t.Helper()

		before := slices.Clone(dst)
		if g.GainsInto(dst, p, n) == nil {
			t.Fatalf("GainsInto accepts %s", name)
		}

		if !slices.Equal(dst, before) {
			t.Fatalf("%s: GainsInto wrote to dst", name)
		}
	}
	badBins := func(name string, bins []complex128, n []float64) {
		t.Helper()

		before := slices.Clone(bins)
		if g.Process(bins, n) == nil {
			t.Fatalf("Process accepts %s", name)
		}

		for k := range bins {
			if !sameBits(real(bins[k]), real(before[k])) || !sameBits(imag(bins[k]), imag(before[k])) {
				t.Fatalf("%s: Process changed bin %d", name, k)
			}
		}
	}

	dst := []float64{9, 9, 9, 9}
	bins := []complex128{1, 2, 3i, 4}

	// The bad value sits in the last bin: everything before it is valid.
	for _, v := range []float64{-1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		bad := []float64{1, 1, 1, v}
		badGains("a bad power", dst, bad, noise)
		badGains("a bad noise power", dst, power, bad)
		badBins("a bad noise power", bins, bad)
	}

	for _, b := range []complex128{complex(math.NaN(), 0), complex(0, math.Inf(1)), complex(1e200, 0), complex(0, -1e200)} {
		badBins("a bad bin", []complex128{1, 2, 3, b}, noise)
	}

	for _, n := range []int{0, 3, 5} {
		badGains("a wrong dst length", make([]float64, n), power, noise)
		badGains("a wrong power length", dst, make([]float64, n), noise)
		badGains("a wrong noise length", dst, power, make([]float64, n))
		badBins("a wrong number of bins", make([]complex128, n), noise)
		badBins("a wrong noise length", bins, make([]float64, n))
	}

	for range 3 {
		if got, want := gainsOf(t, g, power, noise), gainsOf(t, twin, power, noise); !slices.Equal(got, want) {
			t.Fatalf("a rejected frame changed the state: %v, want %v", got, want)
		}
	}

	var none *SpectralGain
	if none.Process(nil, nil) == nil || none.GainsInto(nil, nil, nil) == nil {
		t.Fatal("nil receiver accepted")
	}

	none.Reset()
}

func TestSpectralGainRejectsInvalidConfig(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)

	for name, change := range map[string]func(*SpectralGainConfig){
		"no bins":                   func(c *SpectralGainConfig) { c.Bins = 0 },
		"too many bins":             func(c *SpectralGainConfig) { c.Bins = 1<<20 + 1 },
		"no rule":                   func(c *SpectralGainConfig) { c.Rule = 0 },
		"unknown rule":              func(c *SpectralGainConfig) { c.Rule = GainGate + 1 },
		"negative attenuation":      func(c *SpectralGainConfig) { c.MaxAttenuationDB = -1 },
		"NaN attenuation":           func(c *SpectralGainConfig) { c.MaxAttenuationDB = nan },
		"subtraction without β":     func(c *SpectralGainConfig) { c.Rule, c.OverSubtraction = GainSubtraction, 0 },
		"NaN β":                     func(c *SpectralGainConfig) { c.OverSubtraction = nan },
		"infinite threshold":        func(c *SpectralGainConfig) { c.GateThreshold = inf },
		"NaN neighbour weight":      func(c *SpectralGainConfig) { c.NeighbourWeight = nan },
		"negative β":                func(c *SpectralGainConfig) { c.OverSubtraction = -1 },
		"infinite β":                func(c *SpectralGainConfig) { c.OverSubtraction = inf },
		"gate without threshold":    func(c *SpectralGainConfig) { c.Rule, c.GateThreshold = GainGate, 0 },
		"negative threshold":        func(c *SpectralGainConfig) { c.GateThreshold = -1 },
		"NaN threshold":             func(c *SpectralGainConfig) { c.GateThreshold = nan },
		"decision weight 1":         func(c *SpectralGainConfig) { c.DecisionWeight = 1 },
		"NaN decision weight":       func(c *SpectralGainConfig) { c.DecisionWeight = nan },
		"rise 1":                    func(c *SpectralGainConfig) { c.RiseSmoothing = 1 },
		"negative rise":             func(c *SpectralGainConfig) { c.RiseSmoothing = -0.1 },
		"fall 1":                    func(c *SpectralGainConfig) { c.FallSmoothing = 1 },
		"NaN fall":                  func(c *SpectralGainConfig) { c.FallSmoothing = nan },
		"neighbour weight above 1":  func(c *SpectralGainConfig) { c.NeighbourWeight = 1.1 },
		"negative neighbour weight": func(c *SpectralGainConfig) { c.NeighbourWeight = -0.1 },
	} {
		cfg := DefaultSpectralGainConfig(4)
		change(&cfg)

		if _, err := NewSpectralGain(cfg); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	if _, err := NewSpectralGain(DefaultSpectralGainConfig(1 << 20)); err != nil {
		t.Fatal(err)
	}

	// The constant of a rule that is not selected may be left out.
	if _, err := NewSpectralGain(SpectralGainConfig{Bins: 4, Rule: GainWiener}); err != nil {
		t.Fatal(err)
	}

	if got := GainRule(9).String(); got != "GainRule(9)" {
		t.Fatal(got)
	}
}

func TestSpectralGainNoAllocation(t *testing.T) {
	g := newGain(t, DefaultSpectralGainConfig(129))
	bins, dst, noise := make([]complex128, 129), make([]float64, 129), make([]float64, 129)

	if n := testing.AllocsPerRun(100, func() {
		if g.Process(bins, noise) != nil || g.GainsInto(dst, noise, noise) != nil {
			t.Fatal("frame rejected")
		}

		g.Reset()
	}); n != 0 {
		t.Fatalf("%g allocations per frame", n)
	}
}

func BenchmarkSpectralGain(b *testing.B) {
	for _, rule := range gainRules {
		b.Run(rule.String(), func(b *testing.B) {
			cfg := DefaultSpectralGainConfig(1025)
			cfg.Rule = rule

			g, err := NewSpectralGain(cfg)
			if err != nil {
				b.Fatal(err)
			}

			bins, noise := make([]complex128, 1025), make([]float64, 1025)
			for k := range noise {
				noise[k] = 1
			}

			b.ReportAllocs()

			for b.Loop() {
				for k := range bins {
					bins[k] = 1
				}

				if err := g.Process(bins, noise); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
