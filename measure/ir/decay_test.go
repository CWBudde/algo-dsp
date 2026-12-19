package ir

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// directAmplitude is the single-sample direct sound placed at index 0 of the
// synthetic noisy IRs, so that the peak (where Analyze starts) is at index 0.
// Its energy (25) is negligible against the reverberant energy
// (≈ fs·T60/(6·ln10) ≈ 3500 per second of T60 at 48 kHz).
const directAmplitude = 5.0

// makeNoisyDecay builds h[n] = g[n]·exp(−3·ln10·t/T60) + σ·w[n], with g and w
// independent unit-variance Gaussian sequences. The reverberant energy
// envelope starts at 1 (0 dB) and decays by 60 dB in t60 seconds; the
// stationary floor has power floorDB (dB re the initial envelope). A
// floorDB of -Inf gives a noise-free decay.
func makeNoisyDecay(fs, t60, floorDB, durationSec float64, seed uint64) []float64 {
	rng := rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))
	n := int(fs * durationSec)
	h := make([]float64, n)
	k := 3 * math.Ln10 / t60
	sigma := math.Pow(10, floorDB/20)

	for i := range h {
		t := float64(i) / fs
		h[i] = rng.NormFloat64()*math.Exp(-k*t) + sigma*rng.NormFloat64()
	}

	h[0] = directAmplitude

	return h
}

// analyticCrossover is the time where the decay envelope meets the floor.
func analyticCrossover(t60, floorDB float64) float64 {
	return t60 * -floorDB / 60
}

// noisyDuration leaves at least 10 dB of extra decay and a long noise-only
// tail after the analytic crossover.
func noisyDuration(t60, floorDB float64) float64 {
	return 1.5*analyticCrossover(t60, floorDB) + 0.3
}

type noisyCase struct {
	t60     float64
	floorDB float64
	seed    uint64
}

func noisyCases() []noisyCase {
	var cases []noisyCase

	seed := uint64(1)

	for _, t60 := range []float64{0.3, 0.8, 1.5} {
		for _, floorDB := range []float64{-40, -50, -60} {
			cases = append(cases, noisyCase{t60: t60, floorDB: floorDB, seed: seed})
			seed++
		}
	}

	return cases
}

func (c noisyCase) name() string {
	return fmt.Sprintf("T60=%.1fs/floor=%.0fdB", c.t60, c.floorDB)
}

// Criterion (a): crossover time and noise level.
func TestLundebyCrossoverAndNoiseLevel(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	for _, c := range noisyCases() {
		t.Run(c.name(), func(t *testing.T) {
			t.Parallel()

			h := makeNoisyDecay(fs, c.t60, c.floorDB, noisyDuration(c.t60, c.floorDB), c.seed)
			a := NewAnalyzer(fs)

			res, err := a.Lundeby(h)
			if err != nil {
				t.Fatal(err)
			}

			wantTc := analyticCrossover(c.t60, c.floorDB)
			// Tolerance: 5 % of the crossover time or 10 ms, whichever is
			// larger. A 5 % error in tc is a 0.05·|floor| dB ≤ 3 dB error in
			// where the decay is cut, well inside Lundeby's 5–10 dB margins.
			tol := math.Max(0.05*wantTc, 0.010)
			if math.Abs(res.CrossoverTime-wantTc) > tol {
				t.Errorf("CrossoverTime = %.4f s, want %.4f ± %.4f s", res.CrossoverTime, wantTc, tol)
			}

			// The noise estimate averages ≥ 10 % of the IR (≥ 0.1·fs·dur
			// samples of χ²₁ noise), so its sampling error is ≪ 0.1 dB; the
			// residual decay energy inside the window adds a small positive
			// bias. 0.5 dB covers both.
			if math.Abs(res.NoiseLevelDB-c.floorDB) > 0.5 {
				t.Errorf("NoiseLevelDB = %.2f dB, want %.2f ± 0.5 dB", res.NoiseLevelDB, c.floorDB)
			}

			wantSlope := -60 / c.t60
			if math.Abs(res.DecaySlope-wantSlope) > 0.05*math.Abs(wantSlope) {
				t.Errorf("DecaySlope = %.2f dB/s, want %.2f ± 5 %%", res.DecaySlope, wantSlope)
			}

			if res.CrossoverIndex != int(math.Round(res.CrossoverTime*fs)) {
				t.Errorf("CrossoverIndex = %d inconsistent with CrossoverTime %.4f", res.CrossoverIndex, res.CrossoverTime)
			}

			if res.Iterations < 1 {
				t.Errorf("Iterations = %d, want ≥ 1", res.Iterations)
			}

			t.Logf("tc=%.4f (want %.4f) noise=%.2f dB (want %.0f) slope=%.2f dB/s (want %.2f) iter=%d conv=%v",
				res.CrossoverTime, wantTc, res.NoiseLevelDB, c.floorDB, res.DecaySlope, wantSlope, res.Iterations, res.Converged)
		})
	}
}

// Criterion (b): compensated decay times are unbiased where the plain
// Schroeder integral is visibly biased by the floor.
func TestCompensatedDecayTimesUnderNoise(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	for _, c := range noisyCases() {
		t.Run(c.name(), func(t *testing.T) {
			t.Parallel()

			h := makeNoisyDecay(fs, c.t60, c.floorDB, noisyDuration(c.t60, c.floorDB), c.seed)
			a := NewAnalyzer(fs)

			plain, err := a.Analyze(h)
			if err != nil {
				t.Fatal(err)
			}

			for _, variant := range []struct {
				name string
				opts []DecayOption
			}{
				{"lundeby", nil},
				{"lundeby+chu", []DecayOption{WithNoiseSubtraction()}},
			} {
				comp, _, err := a.CompensatedDecayTimes(h, variant.opts...)
				if err != nil {
					t.Fatalf("%s: %v", variant.name, err)
				}

				// Tolerance 5 % of T60: the random (Gaussian-noise) fine
				// structure alone gives a few-percent spread of T20/T30 on a
				// single realisation; 5 % is the usual just-noticeable
				// difference for reverberation time.
				if rel := math.Abs(comp.T20-c.t60) / c.t60; rel > 0.05 {
					t.Errorf("%s: T20 = %.4f s, want %.4f ± 5 %%", variant.name, comp.T20, c.t60)
				}

				// T30 needs its -35 dB end 10 dB above the crossover:
				// present for floors ≤ -50 dB, withheld at -40 dB, where
				// RT60 falls back to T20.
				switch {
				case c.floorDB <= -50:
					if rel := math.Abs(comp.T30-c.t60) / c.t60; rel > 0.05 {
						t.Errorf("%s: T30 = %.4f s, want %.4f ± 5 %%", variant.name, comp.T30, c.t60)
					}

					if comp.RT60 != comp.T30 {
						t.Errorf("%s: RT60 = %.4f, want T30 %.4f", variant.name, comp.RT60, comp.T30)
					}
				default:
					if comp.T30 != 0 || comp.RT60 != comp.T20 {
						t.Errorf("%s: T30 = %.4f RT60 = %.4f, want T30 withheld and RT60 = T20 = %.4f",
							variant.name, comp.T30, comp.RT60, comp.T20)
					}
				}

				if rel := math.Abs(comp.EDT-c.t60) / c.t60; rel > 0.10 {
					t.Errorf("%s: EDT = %.4f s, want %.4f ± 10 %%", variant.name, comp.EDT, c.t60)
				}

				t.Logf("%s: EDT=%.4f T20=%.4f T30=%.4f | plain EDT=%.4f T20=%.4f T30=%.4f (true %.2f)",
					variant.name, comp.EDT, comp.T20, comp.T30, plain.EDT, plain.T20, plain.T30, c.t60)
			}

			// The plain Schroeder integral of a 40 dB-floor IR must be
			// visibly biased: its T30 range (-5…-35 dB) reaches into the
			// noise-dominated part, so T30 comes out ≥ 15 % too long.
			if c.floorDB == -40 {
				if rel := (plain.T30 - c.t60) / c.t60; rel < 0.15 {
					t.Errorf("plain T30 = %.4f s is only %.1f %% above %.2f s; the test IR is not noisy enough to show the bias",
						plain.T30, 100*rel, c.t60)
				}
			}
		})
	}
}

// Criterion (e): no noise floor → compensation changes nothing measurable.
func TestCompensationWithoutNoiseFloor(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	for i, t60 := range []float64{0.3, 0.8, 1.5} {
		t.Run(fmt.Sprintf("T60=%.1fs", t60), func(t *testing.T) {
			t.Parallel()

			// 2·T60 of decay: the tail reaches -120 dB, far below any
			// double-precision-relevant level, and no floor is added.
			h := makeNoisyDecay(fs, t60, math.Inf(-1), 2*t60, uint64(100+i))
			a := NewAnalyzer(fs)

			plain, err := a.Analyze(h)
			if err != nil {
				t.Fatal(err)
			}

			for _, opts := range [][]DecayOption{nil, {WithNoiseSubtraction()}} {
				comp, _, err := a.CompensatedDecayTimes(h, opts...)
				if err != nil {
					t.Fatal(err)
				}

				// Tolerance 0.5 %: both curves share the samples above
				// -60 dB; they differ only by the energy below the
				// crossover (≤ -60 dB re total), which shifts the curve
				// by < 0.01 dB in the T30 range.
				for _, p := range []struct {
					name        string
					plain, comp float64
				}{
					{"EDT", plain.EDT, comp.EDT},
					{"T20", plain.T20, comp.T20},
					{"T30", plain.T30, comp.T30},
					{"RT60", plain.RT60, comp.RT60},
				} {
					if p.plain <= 0 || math.Abs(p.comp-p.plain)/p.plain > 0.005 {
						t.Errorf("%s: compensated %.5f s vs plain %.5f s, want equal within 0.5 %%", p.name, p.comp, p.plain)
					}
				}
			}
		})
	}
}

func TestCompensatedSchroederIntegralShape(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	h := makeNoisyDecay(fs, 0.8, -50, noisyDuration(0.8, -50), 7)
	a := NewAnalyzer(fs)

	curve, res, err := a.CompensatedSchroederIntegral(h)
	if err != nil {
		t.Fatal(err)
	}

	if len(curve) != res.CrossoverIndex {
		t.Fatalf("len(curve) = %d, want CrossoverIndex %d", len(curve), res.CrossoverIndex)
	}

	if math.Abs(curve[0]) > 1e-9 {
		t.Errorf("curve[0] = %g dB, want 0", curve[0])
	}

	for i := 1; i < len(curve); i++ {
		if curve[i] > curve[i-1]+1e-9 {
			t.Fatalf("curve not monotonic at %d: %g > %g", i, curve[i], curve[i-1])
		}
	}

	// The compensation keeps the end of the curve finite and near the
	// level of the decay at the crossover (≈ floor, -50 dB re start).
	last := curve[len(curve)-1]
	if last < -56 || last > -44 {
		t.Errorf("curve end = %.2f dB, want ≈ -50 dB", last)
	}

	// The plain integral is not changed by the new API.
	plain, err := a.SchroederIntegral(h)
	if err != nil {
		t.Fatal(err)
	}

	if len(plain) != len(h) {
		t.Errorf("SchroederIntegral length changed: %d", len(plain))
	}
}

func TestLundebyErrors(t *testing.T) {
	t.Parallel()

	a := NewAnalyzer(48000)

	if _, err := a.Lundeby(nil); !errors.Is(err, ErrEmptyIR) {
		t.Errorf("empty: err = %v, want ErrEmptyIR", err)
	}

	if _, err := (&Analyzer{}).Lundeby([]float64{1, 0.5}); !errors.Is(err, ErrInvalidSampleRate) {
		t.Errorf("fs=0: err = %v, want ErrInvalidSampleRate", err)
	}

	if _, err := a.Lundeby(make([]float64, 1000)); !errors.Is(err, ErrNoEnergy) {
		t.Errorf("silence: err = %v, want ErrNoEnergy", err)
	}

	// Stationary noise has no decay.
	rng := rand.New(rand.NewPCG(3, 4))

	noise := make([]float64, 48000)
	for i := range noise {
		noise[i] = rng.NormFloat64()
	}

	if _, err := a.Lundeby(noise); !errors.Is(err, ErrNoDecay) {
		t.Errorf("noise: err = %v, want ErrNoDecay", err)
	}

	if _, _, err := a.CompensatedSchroederIntegral(noise); !errors.Is(err, ErrNoDecay) {
		t.Errorf("CompensatedSchroederIntegral(noise): err = %v, want ErrNoDecay", err)
	}

	if _, _, err := a.CompensatedDecayTimes(nil); !errors.Is(err, ErrEmptyIR) {
		t.Errorf("CompensatedDecayTimes(nil): err = %v, want ErrEmptyIR", err)
	}
}

// A level that never rises clearly above the noise is not a decay: a 0.043 dB
// step between the first and the second averaging interval, or the
// interval-to-interval fluctuation of stationary noise, must not be fitted as
// one.
func TestLundebyNoDecayAboveNoise(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	a := NewAnalyzer(fs)

	// 1 s at amplitude 1, the first 30 ms (one default interval) at
	// sqrt(1.01): the first interval is 0.043 dB above the rest.
	step := make([]float64, int(fs))
	for i := range step {
		step[i] = 1
		if i < 1440 {
			step[i] = math.Sqrt(1.01)
		}
	}

	inputs := []struct {
		name string
		ir   []float64
	}{{"step", step}}

	for seed := range uint64(20) {
		rng := rand.New(rand.NewPCG(seed, 0x5eed))

		noise := make([]float64, int(fs))
		for i := range noise {
			noise[i] = rng.NormFloat64()
		}

		inputs = append(inputs, struct {
			name string
			ir   []float64
		}{fmt.Sprintf("noise/seed=%d", seed), noise})
	}

	for _, in := range inputs {
		if res, err := a.Lundeby(in.ir); !errors.Is(err, ErrNoDecay) {
			t.Errorf("%s: Lundeby err = %v (crossover %.4f s, slope %.3f dB/s), want ErrNoDecay",
				in.name, err, res.CrossoverTime, res.DecaySlope)
		}

		if _, _, err := a.CompensatedSchroederIntegral(in.ir); !errors.Is(err, ErrNoDecay) {
			t.Errorf("%s: CompensatedSchroederIntegral err = %v, want ErrNoDecay", in.name, err)
		}

		if _, _, err := a.CompensatedDecayTimes(in.ir); !errors.Is(err, ErrNoDecay) {
			t.Errorf("%s: CompensatedDecayTimes err = %v, want ErrNoDecay", in.name, err)
		}
	}
}

// The check against noise fluctuations must not reject a real decay with
// little dynamic range: with the floor only 20 dB below the start of the
// decay, the slope and the crossover are still found.
func TestLundebyLowDynamicRange(t *testing.T) {
	t.Parallel()

	const (
		fs      = 48000.0
		floorDB = -20.0
	)

	for i, t60 := range []float64{0.3, 0.8, 1.5} {
		t.Run(fmt.Sprintf("T60=%.1fs", t60), func(t *testing.T) {
			t.Parallel()

			h := makeNoisyDecay(fs, t60, floorDB, noisyDuration(t60, floorDB), uint64(200+i))

			res, err := NewAnalyzer(fs).Lundeby(h)
			if err != nil {
				t.Fatal(err)
			}

			// Tolerance 10 %, twice that of TestLundebyCrossoverAndNoiseLevel:
			// with 20 dB of range the fit covers only about the 10 dB above
			// the end margin, where the noise still lifts the level, so the
			// slope comes out a few percent shallow (about 6–7 % for the
			// longer T60s here). The test is about the decay being accepted;
			// the bound only rules out a fit to something else.
			wantSlope := -60 / t60
			if math.Abs(res.DecaySlope-wantSlope) > 0.10*math.Abs(wantSlope) {
				t.Errorf("DecaySlope = %.2f dB/s, want %.2f ± 10 %%", res.DecaySlope, wantSlope)
			}

			wantTc := analyticCrossover(t60, floorDB)
			if tol := math.Max(0.10*wantTc, 0.010); math.Abs(res.CrossoverTime-wantTc) > tol {
				t.Errorf("CrossoverTime = %.4f s, want %.4f ± %.4f s", res.CrossoverTime, wantTc, tol)
			}
		})
	}
}

// A decay that ends in digital silence has no noise to remove: the crossover
// is the end of the signal and nothing is added for a truncated tail.
func TestLundebyDigitalSilenceTail(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	h := makeNoisyDecay(fs, 0.5, math.Inf(-1), 0.6, 11)
	h = append(h, make([]float64, int(0.4*fs))...)
	a := NewAnalyzer(fs)

	res, err := a.Lundeby(h)
	if err != nil {
		t.Fatal(err)
	}

	if res.NoisePower != 0 || !math.IsInf(res.NoiseLevelDB, -1) {
		t.Errorf("noise = %g (%g dB), want 0 (-Inf)", res.NoisePower, res.NoiseLevelDB)
	}

	if res.CrossoverIndex != int(0.6*fs) {
		t.Errorf("CrossoverIndex = %d, want %d", res.CrossoverIndex, int(0.6*fs))
	}

	comp, _, err := a.CompensatedDecayTimes(h)
	if err != nil {
		t.Fatal(err)
	}

	if math.Abs(comp.T20-0.5)/0.5 > 0.05 {
		t.Errorf("T20 = %.4f, want 0.5 ± 5 %%", comp.T20)
	}
}

// Zero-padding a noisy IR (to a power of two, say) must not change its
// analysis: the zeros are not a silent tail of the decay, the noise plateau
// before them is the floor.
func TestLundebyZeroPaddedNoisyIR(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	a := NewAnalyzer(fs)

	for _, c := range noisyCases() {
		t.Run(c.name(), func(t *testing.T) {
			t.Parallel()

			h := makeNoisyDecay(fs, c.t60, c.floorDB, noisyDuration(c.t60, c.floorDB), c.seed)
			padded := append(append([]float64(nil), h...), make([]float64, len(h)/2)...)

			want, err := a.Lundeby(h)
			if err != nil {
				t.Fatal(err)
			}

			got, err := a.Lundeby(padded)
			if err != nil {
				t.Fatal(err)
			}

			if got != want {
				t.Errorf("padded Lundeby = %+v, want %+v", got, want)
			}

			wantDT, _, err := a.CompensatedDecayTimes(h)
			if err != nil {
				t.Fatal(err)
			}

			gotDT, _, err := a.CompensatedDecayTimes(padded)
			if err != nil {
				t.Fatal(err)
			}

			if gotDT != wantDT {
				t.Errorf("padded CompensatedDecayTimes = %+v, want %+v", gotDT, wantDT)
			}
		})
	}
}

// A noiseless decay shorter than the 30 ms averaging interval, followed by
// digital silence, is still a decay.
func TestLundebyShortSilentTailDecay(t *testing.T) {
	t.Parallel()

	const (
		fs  = 48000.0
		t60 = 0.02
	)

	a := NewAnalyzer(fs)

	for _, dur := range []float64{0.010, 0.015, 0.020} {
		t.Run(fmt.Sprintf("%.0fms", 1000*dur), func(t *testing.T) {
			t.Parallel()

			h := makeNoisyDecay(fs, t60, math.Inf(-1), dur, 21)
			h = append(h, make([]float64, int(0.1*fs))...)

			res, err := a.Lundeby(h)
			if err != nil {
				t.Fatal(err)
			}

			// Tolerance 20 %: at 10 ms the fit has two 5 ms intervals. The
			// direct sound of makeNoisyDecay (energy 25 at index 0) lifts the
			// first one by about 1.4 dB against a reverberant energy of
			// about 67, which steepens the slope by about 9 %; and the
			// Gaussian fine structure leaves about 70 samples carrying each
			// interval mean (the decay within it), a spread of about 7 %
			// (1σ) for the two-point slope.
			if want := -60 / t60; math.Abs(res.DecaySlope-want) > 0.20*math.Abs(want) {
				t.Errorf("DecaySlope = %.1f dB/s, want %.1f ± 20 %%", res.DecaySlope, want)
			}

			if want := int(math.Round(dur * fs)); res.CrossoverIndex != want {
				t.Errorf("CrossoverIndex = %d, want %d", res.CrossoverIndex, want)
			}
		})
	}
}

// A sparse decay (isolated non-zero samples, as in a quantised tail) whose
// last non-zero sample opens a new averaging interval: that one-sample
// interval must not be averaged as if the decay were dense.
func TestLundebySparseSilentTailDecay(t *testing.T) {
	t.Parallel()

	const (
		fs      = 48000.0
		t60     = 0.5
		spacing = 96 // 15 non-zero samples per 30 ms interval
	)

	h := make([]float64, int(fs))

	k := 3 * math.Ln10 / t60
	for i := 0; i <= 20*1440; i += spacing {
		h[i] = math.Exp(-k * float64(i) / fs)
	}

	res, err := NewAnalyzer(fs).Lundeby(h)
	if err != nil {
		t.Fatal(err)
	}

	if want := -60 / t60; math.Abs(res.DecaySlope-want) > 0.05*math.Abs(want) {
		t.Errorf("DecaySlope = %.1f dB/s, want %.1f ± 5 %%", res.DecaySlope, want)
	}
}

func TestDecayOptionsIgnoreInvalid(t *testing.T) {
	t.Parallel()

	cfg := defaultDecayConfig()
	for _, o := range []DecayOption{
		WithLundebyWindow(-1), WithIntervalsPer10dB(0), WithMaxIterations(0),
	} {
		o(&cfg)
	}

	if cfg != defaultDecayConfig() {
		t.Errorf("invalid options changed config: %+v", cfg)
	}

	for _, o := range []DecayOption{
		WithLundebyWindow(0.01), WithIntervalsPer10dB(8), WithMaxIterations(3), WithNoiseSubtraction(),
	} {
		o(&cfg)
	}

	want := decayConfig{window: 0.01, intervalsPer10dB: 8, maxIterations: 3, subtractNoise: true}
	if cfg != want {
		t.Errorf("config = %+v, want %+v", cfg, want)
	}
}

// A finite averaging interval longer than the IR is clamped to the IR: the
// result equals that of an interval of exactly the IR length, and the sample
// count must not overflow int.
func TestLundebyHugeWindow(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	a := NewAnalyzer(fs)
	noisy := makeNoisyDecay(fs, 0.8, -50, noisyDuration(0.8, -50), 1)
	silent := append(makeNoisyDecay(fs, 0.5, math.Inf(-1), 0.6, 11), make([]float64, int(0.4*fs))...)

	for name, h := range map[string][]float64{"noisy": noisy, "silent": silent} {
		want, wantErr := a.Lundeby(h, WithLundebyWindow(float64(len(h))/fs))

		for _, w := range []float64{1e6, 1e300, math.MaxFloat64} {
			got, err := a.Lundeby(h, WithLundebyWindow(w))
			if got != want || !errors.Is(err, wantErr) {
				t.Errorf("%s, window %g s: Lundeby = %+v, %v; want %+v, %v", name, w, got, err, want, wantErr)
			}
		}
	}
}
