package ir

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/bank"
	"github.com/cwbudde/algo-linalg/optimize"
)

// modelEnergy returns e[n] = N + Σ amps[i]·exp(−t·ln10⁶/t60s[i]), t = n/fs,
// the exact energy envelope of the fit model.
func modelEnergy(fs float64, n int, amps, t60s []float64, noise float64) []float64 {
	e := make([]float64, n)

	for i := range e {
		t := float64(i) / fs

		v := noise
		for k := range amps {
			v += amps[k] * math.Exp(-t*ln10e6/t60s[k])
		}

		e[i] = v
	}

	return e
}

func sqrtAll(e []float64) []float64 {
	h := make([]float64, len(e))
	for i, v := range e {
		h[i] = math.Sqrt(v)
	}

	return h
}

// backwardSum returns d[k] = Σ_{j≥k} e[j].
func backwardSum(e []float64) []float64 {
	d := make([]float64, len(e))

	var cum float64
	for i := len(e) - 1; i >= 0; i-- {
		cum += e[i]
		d[i] = cum
	}

	return d
}

// makeTwoSlope builds h[n] = g[n]·√(e^(−t/τ₁) + a₂·e^(−t/τ₂)) + σ·w[n] with
// a direct sound of directAmplitude at index 0: a two-slope Gaussian decay
// whose second term starts belowDB under the first, on a stationary floor
// at noiseDB (dB re the first term at t = 0).
func makeTwoSlope(fs, t1, t2, belowDB, noiseDB, dur float64, seed uint64) []float64 {
	rng := rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))
	h := make([]float64, int(fs*dur))
	a2 := math.Pow(10, -belowDB/10)
	sigma := math.Pow(10, noiseDB/20)

	for i := range h {
		t := float64(i) / fs
		env := math.Exp(-t*ln10e6/t1) + a2*math.Exp(-t*ln10e6/t2)
		h[i] = rng.NormFloat64()*math.Sqrt(env) + sigma*rng.NormFloat64()
	}

	h[0] = directAmplitude

	return h
}

// twoSlopeDuration leaves 50 % more time than the slow term needs to reach
// the floor, plus 0.3 s of noise.
func twoSlopeDuration(t2, belowDB, noiseDB float64) float64 {
	return 1.5*t2*(-noiseDB-belowDB)/60 + 0.3
}

// stats are the median of the signed errors and the largest absolute error.
type stats struct {
	median, worst float64
}

func summarise(v []float64) stats {
	if len(v) == 0 {
		return stats{median: math.NaN(), worst: math.NaN()}
	}

	s := slices.Clone(v)
	slices.Sort(s)

	worst := 0.0
	for _, x := range v {
		worst = max(worst, math.Abs(x))
	}

	return stats{median: s[len(s)/2], worst: worst}
}

func relErr(got, want float64) float64 { return math.Abs(got/want - 1) }

// Point 1: exact model curves come back to near the solver's precision.
func TestFitDecayExactModel(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	cases := []struct {
		name      string
		amps, t60 []float64
		noise     float64
		dur       float64
	}{
		{"one slope", []float64{1}, []float64{1.0}, 0, 1.0},
		{"one slope + noise", []float64{1}, []float64{1.0}, 1e-5, 2.0},
		{"one slope + noise, short T60", []float64{0.01}, []float64{0.3}, 1e-9, 0.8},
		{"two slopes", []float64{1, 0.1}, []float64{0.4, 1.6}, 0, 2.0},
		{"two slopes + noise", []float64{1, 0.1}, []float64{0.4, 1.6}, 1e-6, 3.0},
		{"two slopes + noise, close", []float64{1, 0.3}, []float64{0.8, 2.4}, 1e-7, 4.0},
	}

	// Tolerance: the solver's StepTolerance of 1e-10 in the scaled
	// parameter norm, with a factor 10 for the conditioning of the two-slope
	// problem. Measured: see the log.
	const tol = 1e-9

	for _, c := range cases {
		for _, entry := range []string{"FitDecay", "FitDecayFunction"} {
			for si, start := range []FitOption{WithFitStartLevel(0), WithFitStartLevel(5)} {
				e := modelEnergy(fs, int(c.dur*fs), c.amps, c.t60, c.noise)

				var (
					fit DecayFit
					err error
				)

				if entry == "FitDecay" {
					fit, err = NewAnalyzer(fs).FitDecay(sqrtAll(e), len(c.amps), start)
				} else {
					fit, err = FitDecayFunction(backwardSum(e), 1/fs, len(c.amps), start)
				}

				if err != nil {
					t.Fatalf("%s %s: %v", c.name, entry, err)
				}

				if !fit.Status.Converged() {
					t.Errorf("%s %s: status %v", c.name, entry, fit.Status)
				}

				worst := 0.0

				for i, term := range fit.Terms {
					worst = max(worst, relErr(term.Amplitude, c.amps[i]), relErr(term.T60, c.t60[i]),
						relErr(term.Tau, c.t60[i]/ln10e6))

					if !term.Resolved {
						t.Errorf("%s %s: term %d not resolved: %+v", c.name, entry, i, term)
					}
				}

				if c.noise == 0 {
					if fit.NoisePower != 0 {
						t.Errorf("%s %s: NoisePower = %g, want exactly 0", c.name, entry, fit.NoisePower)
					}
				} else {
					worst = max(worst, relErr(fit.NoisePower, c.noise))
				}

				if worst > tol || fit.ResidualRMSDB > 1e-10 {
					t.Errorf("%s %s: worst relative error %.3g, RMS %.3g dB (terms %+v, N %g)",
						c.name, entry, worst, fit.ResidualRMSDB, fit.Terms, fit.NoisePower)
				}

				t.Logf("%-30s %-16s start %d dB: worst rel. error %.2g, RMS %.2g dB, %d iterations, %v",
					c.name, entry, 5*si, worst, fit.ResidualRMSDB, fit.Iterations, fit.Status)
			}
		}
	}
}

// The fitted model evaluates back to the curve it was fitted to.
func TestDecayFitEvaluation(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	e := modelEnergy(fs, int(3*fs), []float64{1, 0.1}, []float64{0.4, 1.6}, 1e-6)
	d := backwardSum(e)

	fit, err := FitDecayFunction(d, 1/fs, 2)
	if err != nil {
		t.Fatal(err)
	}

	if fit.Length != 3 || fit.Step != 1/fs || fit.PeakIndex != 0 || fit.Start != 0 {
		t.Errorf("Length %g Step %g PeakIndex %d Start %g", fit.Length, fit.Step, fit.PeakIndex, fit.Start)
	}

	// The fitted range ends at the last of the first 90 % of the samples;
	// times of a decay function are index·step.
	if want := float64(len(d)-len(d)/10) * (1 / fs); fit.End != want || fit.Points != defaultFitPoints {
		t.Errorf("End %g (want %g), Points %d", fit.End, want, fit.Points)
	}

	for _, k := range []int{0, 1, 4800, 72000, 140000, len(d) - 1} {
		tk := float64(k) / fs
		if got := fit.DecayFunction(tk); relErr(got, d[k]) > 1e-9 {
			t.Errorf("DecayFunction(%g) = %.12g, want %.12g", tk, got, d[k])
		}

		if got := fit.Energy(tk); relErr(got, e[k]) > 1e-9 {
			t.Errorf("Energy(%g) = %.12g, want %.12g", tk, got, e[k])
		}
	}

	if got := fit.DecayFunction(fit.Length); got != 0 {
		t.Errorf("DecayFunction(Length) = %g, want 0", got)
	}

	if got := (DecayFit{}).DecayFunction(0); !math.IsNaN(got) {
		t.Errorf("zero DecayFit: DecayFunction = %g, want NaN", got)
	}
}

// FitDecayFunction on the backward sum of h² is FitDecay on h, up to the
// rounding of the differences that give its starting values.
func TestFitDecayFunctionMatchesFitDecay(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	h := makeNoisyDecay(fs, 0.8, -50, noisyDuration(0.8, -50), 3)
	e := make([]float64, len(h))

	for i, v := range h {
		e[i] = v * v
	}

	for slopes := 1; slopes <= 2; slopes++ {
		want, err := NewAnalyzer(fs).FitDecay(h, slopes)
		if err != nil {
			t.Fatal(err)
		}

		got, err := FitDecayFunction(backwardSum(e), 1/fs, slopes, WithFitStartLevel(defaultIRFitStartDB))
		if err != nil {
			t.Fatal(err)
		}

		for i := range want.Terms {
			if relErr(got.Terms[i].T60, want.Terms[i].T60) > 1e-6 || relErr(got.Terms[i].Amplitude, want.Terms[i].Amplitude) > 1e-6 {
				t.Errorf("slopes %d term %d: %+v, want %+v", slopes, i, got.Terms[i], want.Terms[i])
			}
		}

		if relErr(got.NoisePower, want.NoisePower) > 1e-6 || got.Start != want.Start || got.End != want.End {
			t.Errorf("slopes %d: N %g range %g–%g, want N %g range %g–%g",
				slopes, got.NoisePower, got.Start, got.End, want.NoisePower, want.Start, want.End)
		}
	}
}

// Point 2: synthetic responses, one slope, against CompensatedDecayTimes.
func TestFitDecaySyntheticOneSlope(t *testing.T) {
	if testing.Short() {
		t.Skip("1200 synthetic responses")
	}

	t.Parallel()

	const (
		fs    = 48000.0
		seeds = 20
	)

	lengths := []struct {
		name string
		dur  func(t60, pnr float64) float64
		// Tolerances on the worst T60 error, the median T60 error and the
		// worst noise-level error over all T60, peak-to-noise ratios and
		// seeds; NaN: not pinned.
		t60Tol, t60MedTol, noiseTol float64
	}{
		{"inside", func(t60, pnr float64) float64 { return noisyDuration(t60, -pnr) }, 0.03, 0.006, 0.3},
		{"crossover", func(t60, pnr float64) float64 { return analyticCrossover(t60, -pnr) }, 0.05, 0.006, 4},
		{"before", func(t60, pnr float64) float64 { return 0.6 * analyticCrossover(t60, -pnr) }, 0.20, 0.05, math.NaN()},
	}

	type result struct {
		row                string
		t60, noise         stats
		cdtT60, cdtNoise   stats
		noiseZero, cdtFail int
	}

	var (
		mu   sync.Mutex
		rows = map[string]result{}
		wg   sync.WaitGroup
	)

	for li, l := range lengths {
		for _, t60 := range []float64{0.3, 0.6, 1.2, 2, 3} {
			for _, pnr := range []float64{30, 45, 60, 90} {
				wg.Go(func() {
					var t60Err, noiseErr, cdtT60Err, cdtNoiseErr []float64

					r := result{row: fmt.Sprintf("%d %-9s T60 %.1f s PNR %2.0f dB", li, l.name, t60, pnr)}
					a := NewAnalyzer(fs)

					for s := range seeds {
						h := makeNoisyDecay(fs, t60, -pnr, l.dur(t60, pnr), uint64(1000+s))

						fit, err := a.FitDecay(h, 1)
						if err != nil {
							t.Errorf("%s seed %d: %v", r.row, s, err)
							continue
						}

						if !fit.Status.Converged() || !fit.Terms[0].Resolved {
							t.Errorf("%s seed %d: status %v, term %+v", r.row, s, fit.Status, fit.Terms[0])
						}

						t60Err = append(t60Err, fit.Terms[0].T60/t60-1)

						if fit.NoisePower > 0 {
							noiseErr = append(noiseErr, 10*math.Log10(fit.NoisePower)+pnr)
						} else {
							r.noiseZero++
						}

						dt, lr, err := a.CompensatedDecayTimes(h, WithNoiseSubtraction())
						if err != nil || dt.RT60 == 0 {
							r.cdtFail++
						} else {
							cdtT60Err = append(cdtT60Err, dt.RT60/t60-1)
							cdtNoiseErr = append(cdtNoiseErr, lr.NoiseLevelDB+pnr)
						}
					}

					r.t60, r.noise = summarise(t60Err), summarise(noiseErr)
					r.cdtT60, r.cdtNoise = summarise(cdtT60Err), summarise(cdtNoiseErr)

					if r.t60.worst > l.t60Tol || math.Abs(r.t60.median) > l.t60MedTol {
						t.Errorf("%s: T60 error median %+.2f %%, worst %.2f %% (tolerance %.1f %%, median %.1f %%)",
							r.row, 100*r.t60.median, 100*r.t60.worst, 100*l.t60Tol, 100*l.t60MedTol)
					}

					if !math.IsNaN(l.noiseTol) && (r.noiseZero > 0 || r.noise.worst > l.noiseTol) {
						t.Errorf("%s: noise level error worst %.2f dB, %d without noise term (tolerance %.1f dB)",
							r.row, r.noise.worst, r.noiseZero, l.noiseTol)
					}

					mu.Lock()
					rows[r.row] = r
					mu.Unlock()
				})
			}
		}
	}

	wg.Wait()

	keys := make([]string, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}

	slices.Sort(keys)
	t.Log("case | fit T60 err median/worst % | fit N err median/worst dB (N=0 count) | CDT T60 err median/worst % (fail) | CDT N err median/worst dB")

	for _, k := range keys {
		r := rows[k]
		t.Logf("%s | %+6.2f / %5.2f | %+6.2f / %5.2f (%2d) | %+6.2f / %5.2f (%2d) | %+6.2f / %5.2f",
			k[2:], 100*r.t60.median, 100*r.t60.worst, r.noise.median, r.noise.worst, r.noiseZero,
			100*r.cdtT60.median, 100*r.cdtT60.worst, r.cdtFail, r.cdtNoise.median, r.cdtNoise.worst)
	}
}

type twoSlopeCase struct {
	t1, t2, belowDB, noiseDB float64
}

func (c twoSlopeCase) name() string {
	return fmt.Sprintf("T60 %.1f/%.1f s, 2nd %2.0f dB below, noise %3.0f dB", c.t1, c.t2, c.belowDB, c.noiseDB)
}

// dominanceDB is how far above the noise the slow term takes over from the
// fast one: they are equal at the level −belowDB·r/(r−1) dB, r = τ₂/τ₁.
func (c twoSlopeCase) dominanceDB() float64 {
	r := c.t2 / c.t1
	return -c.belowDB*r/(r-1) - c.noiseDB
}

type twoSlopeStats struct {
	t1, t2, a1, a2, noise stats
	unresolved            int
}

func runTwoSlope(t *testing.T, c twoSlopeCase, seeds int, opts ...FitOption) twoSlopeStats {
	t.Helper()

	const fs = 48000.0

	var e1, e2, ea1, ea2, en []float64

	res := twoSlopeStats{}
	a := NewAnalyzer(fs)

	for s := range seeds {
		h := makeTwoSlope(fs, c.t1, c.t2, c.belowDB, c.noiseDB, twoSlopeDuration(c.t2, c.belowDB, c.noiseDB), uint64(500+s))

		fit, err := a.FitDecay(h, 2, opts...)
		if err != nil {
			t.Errorf("%s seed %d: %v", c.name(), s, err)
			continue
		}

		if !fit.Terms[0].Resolved || !fit.Terms[1].Resolved {
			res.unresolved++
		}

		e1 = append(e1, fit.Terms[0].T60/c.t1-1)
		e2 = append(e2, fit.Terms[1].T60/c.t2-1)
		ea1 = append(ea1, 10*math.Log10(fit.Terms[0].Amplitude))
		ea2 = append(ea2, 10*math.Log10(fit.Terms[1].Amplitude)+c.belowDB)
		en = append(en, 10*math.Log10(fit.NoisePower)-c.noiseDB)
	}

	res.t1, res.t2 = summarise(e1), summarise(e2)
	res.a1, res.a2, res.noise = summarise(ea1), summarise(ea2), summarise(en)

	return res
}

func logTwoSlope(t *testing.T, label string, c twoSlopeCase, r twoSlopeStats) {
	t.Helper()
	t.Logf("%s %s | T1 %+.2f/%.2f %% | T2 %+.2f/%.2f %% | A1 %+.2f/%.2f dB | A2 %+.2f/%.2f dB | N %+.2f/%.2f dB | unresolved %d",
		label, c.name(), 100*r.t1.median, 100*r.t1.worst, 100*r.t2.median, 100*r.t2.worst,
		r.a1.median, r.a1.worst, r.a2.median, r.a2.worst, r.noise.median, r.noise.worst, r.unresolved)
}

// Point 3: two slopes, T60 pairs (0.4, 1.6) and (0.8, 2.4) s, the second
// term 6, 12 and 20 dB below the first, noise 60 dB down.
func TestFitDecayTwoSlopes(t *testing.T) {
	if testing.Short() {
		t.Skip("240 synthetic responses")
	}

	t.Parallel()

	const fs = 48000.0

	// Tolerances per start: worst errors over the 6 cases × 20 seeds.
	starts := []struct {
		label                            string
		opt                              FitOption
		t1Tol, t2Tol, a1Tol, a2Tol, nTol float64
	}{
		{"default start", WithFitPoints(defaultFitPoints), 0.40, 0.012, 7, 0.4, 0.15},
		{"from the peak", WithFitStartTime(1 / fs), 0.18, 0.012, 1.0, 0.4, 0.15},
	}

	for _, st := range starts {
		for _, pair := range [][2]float64{{0.4, 1.6}, {0.8, 2.4}} {
			for _, below := range []float64{6, 12, 20} {
				c := twoSlopeCase{pair[0], pair[1], below, -60}
				r := runTwoSlope(t, c, 20, st.opt)
				logTwoSlope(t, st.label, c, r)

				if r.unresolved > 0 || r.t1.worst > st.t1Tol || r.t2.worst > st.t2Tol ||
					r.a1.worst > st.a1Tol || r.a2.worst > st.a2Tol || r.noise.worst > st.nTol {
					t.Errorf("%s %s: outside tolerance (T1 %.0f %%, T2 %.1f %%, A1 %.1f dB, A2 %.1f dB, N %.2f dB, all resolved)",
						st.label, c.name(), 100*st.t1Tol, 100*st.t2Tol, st.a1Tol, st.a2Tol, st.nTol)
				}
			}
		}
	}
}

// Point 3, working range: τ₂/τ₁ ≥ 2 and the slow term dominating the decay
// over at least 10 dB above the noise. Outside it (ratio 1.5, or the slow
// term reaching the noise before it dominates) the slow term is lost; see
// the measurements in the pull request. The fit starts after the direct
// sound: with the default start the slow term is the same, but the fast
// term of the cases with a strong slow term is cut (up to 65 % T1 error
// measured at 6 dB and τ₂/τ₁ = 4).
func TestFitDecayTwoSlopesWorkingRange(t *testing.T) {
	if testing.Short() {
		t.Skip("many synthetic responses")
	}

	t.Parallel()

	n := 0

	var t1Worst, t2Worst, a1Worst, a2Worst float64

	for _, ratio := range []float64{2, 3, 4} {
		for _, below := range []float64{6, 12, 20, 30} {
			for _, noise := range []float64{-40, -60, -80} {
				c := twoSlopeCase{0.4, 0.4 * ratio, below, noise}
				if c.dominanceDB() < 10 {
					continue
				}

				r := runTwoSlope(t, c, 20, WithFitStartTime(1/48000.0))
				logTwoSlope(t, fmt.Sprintf("D=%4.1f dB", c.dominanceDB()), c, r)

				n++
				t1Worst, t2Worst = max(t1Worst, r.t1.worst), max(t2Worst, r.t2.worst)
				a1Worst, a2Worst = max(a1Worst, r.a1.worst), max(a2Worst, r.a2.worst)

				if r.unresolved > 0 {
					t.Errorf("%s: %d fits with an unresolved term", c.name(), r.unresolved)
				}
			}
		}
	}

	t.Logf("%d cases: worst T1 %.1f %%, T2 %.1f %%, A1 %.2f dB, A2 %.2f dB", n, 100*t1Worst, 100*t2Worst, a1Worst, a2Worst)

	// Tolerances: the measured worst values (in the log line above) with
	// a margin of about a quarter.
	if t1Worst > 0.19 || t2Worst > 0.125 || a1Worst > 1.0 || a2Worst > 3.0 {
		t.Errorf("working range: worst T1 %.1f %%, T2 %.1f %%, A1 %.2f dB, A2 %.2f dB", 100*t1Worst, 100*t2Worst, a1Worst, a2Worst)
	}
}

// Two slopes fitted to a decay that has one: the result marks the extra term
// in most fits, and a term that stays resolved alone has the decay time.
func TestFitDecayTwoSlopesOnOneSlope(t *testing.T) {
	if testing.Short() {
		t.Skip("400 synthetic responses")
	}

	t.Parallel()

	const fs = 48000.0

	var (
		total, flagged     int
		worstOne, worstTwo float64
	)

	kinds := map[string]int{}
	a := NewAnalyzer(fs)

	for _, t60 := range []float64{0.3, 0.6, 1.2, 2, 3} {
		for _, pnr := range []float64{30, 45, 60, 90} {
			for _, dur := range []float64{noisyDuration(t60, -pnr), analyticCrossover(t60, -pnr)} {
				for s := range 10 {
					h := makeNoisyDecay(fs, t60, -pnr, dur, uint64(1000+s))

					fit, err := a.FitDecay(h, 2)
					if err != nil {
						t.Fatal(err)
					}

					total++

					resolved := 0

					for _, term := range fit.Terms {
						if term.Resolved {
							resolved++
						}
					}

					// dom is the term with the larger share, other the other one.
					dom := 0
					if fit.Terms[1].Share > fit.Terms[0].Share {
						dom = 1
					}

					other := fit.Terms[1-dom]

					switch {
					case resolved == 0:
						t.Errorf("T60 %.1f PNR %.0f seed %d: no resolved term: %+v", t60, pnr, s, fit.Terms)
					case resolved == 2:
						kinds["both resolved"]++
						worstTwo = max(worstTwo, relErr(fit.Terms[dom].T60, t60))
					case other.Share < minTermShare:
						kinds["negligible share"]++
					case other.Tau > fit.Length:
						kinds["slower than the response"]++
					default:
						kinds["TauError above 4"]++
					}

					if resolved == 1 {
						flagged++

						for _, term := range fit.Terms {
							if term.Resolved {
								worstOne = max(worstOne, relErr(term.T60, t60))
							}
						}
					}
				}
			}
		}
	}

	t.Logf("%d fits: one term flagged in %d %v; worst T60 error of the resolved term %.2f %%, of the larger-share term when both are resolved %.2f %%",
		total, flagged, kinds, 100*worstOne, 100*worstTwo)

	// Pinned: at least 65 % flagged (measured 74 %), and the term left
	// resolved within 15 % (measured 11.3 %; the one-slope fit's worst at
	// the crossover is 3.9 %: the unresolved term still takes part of the
	// decay). When both terms stay resolved the decay is split between them
	// and neither is the decay time (up to 59 % off): that takes a model
	// selection.
	if float64(flagged) < 0.65*float64(total) || worstOne > 0.15 {
		t.Errorf("flagged %d of %d, worst T60 error of the resolved term %.2f %%", flagged, total, 100*worstOne)
	}
}

// Point 4: edge cases.
func TestFitDecayEdgeCases(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	a := NewAnalyzer(fs)
	decay := sqrtAll(modelEnergy(fs, 48000, []float64{1}, []float64{0.5}, 1e-6))

	errCases := []struct {
		name   string
		ir     []float64
		slopes int
		a      *Analyzer
		want   error
	}{
		{"empty", nil, 1, a, ErrEmptyIR},
		{"sample rate", decay, 1, &Analyzer{}, ErrInvalidSampleRate},
		{"NaN sample rate", decay, 1, &Analyzer{SampleRate: math.NaN()}, ErrInvalidSampleRate},
		{"infinite sample rate", decay, 1, &Analyzer{SampleRate: math.Inf(1)}, ErrInvalidSampleRate},
		{"negative sample rate", decay, 1, &Analyzer{SampleRate: -48000}, ErrInvalidSampleRate},
		{"slopes 0", decay, 0, a, ErrSlopeCount},
		{"slopes 3", decay, 3, a, ErrSlopeCount},
		{"all zeros", make([]float64, 1000), 1, a, ErrNoEnergy},
		{"NaN", append(slices.Clone(decay[:100]), math.NaN()), 1, a, ErrNonFinite},
		{"+Inf", append([]float64{math.Inf(1)}, decay[:100]...), 1, a, ErrNonFinite},
		{"-Inf", append(slices.Clone(decay[:100]), math.Inf(-1)), 2, a, ErrNonFinite},
		{"single non-zero sample", []float64{0, 0, 1, 0, 0, 0}, 1, a, ErrTooShort},
		// Four samples from the peak: the first 90 % are three points, fewer
		// than two per parameter of a one-slope model without noise.
		{"too short, one slope", decay[:4], 1, a, ErrTooShort},
		{"too short, two slopes", decay[:8], 2, a, ErrTooShort},
		{"constant", constant(4800, 0.5), 1, a, ErrNoDecay},
		{"constant, two slopes", constant(4800, 0.5), 2, a, ErrNoDecay},
		{"stationary noise", whiteNoise(48000, 4), 1, a, ErrNoDecay},
	}

	for _, c := range errCases {
		fit, err := c.a.FitDecay(c.ir, c.slopes)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}

		if fit.Terms != nil {
			t.Errorf("%s: Terms = %+v on error", c.name, fit.Terms)
		}
	}

	// Digital silence at the end: the integration ends at the last non-zero
	// sample and the model has no noise term.
	silent := sqrtAll(modelEnergy(fs, 24000, []float64{1}, []float64{0.5}, 0))
	silent = append(silent, make([]float64, 24000)...)

	fit, err := a.FitDecay(silent, 1)
	if err != nil {
		t.Fatal(err)
	}

	if fit.NoisePower != 0 || fit.Length != 0.5 || relErr(fit.Terms[0].T60, 0.5) > 1e-9 {
		t.Errorf("digital silence: N %g Length %g T60 %.12g", fit.NoisePower, fit.Length, fit.Terms[0].T60)
	}

	// The same for a noisy decay that ends in zeros (Lundeby's silent-tail
	// path gives the starting values).
	h := makeNoisyDecay(fs, 0.6, math.Inf(-1), 0.5, 7)
	h = append(h, make([]float64, 10000)...)

	fit, err = a.FitDecay(h, 1)
	if err != nil {
		t.Fatal(err)
	}

	if fit.NoisePower != 0 || fit.Length != 0.5 || relErr(fit.Terms[0].T60, 0.6) > 0.02 {
		t.Errorf("noisy decay into silence: N %g Length %g T60 %.4f", fit.NoisePower, fit.Length, fit.Terms[0].T60)
	}

	t.Logf("noisy decay into silence: T60 %.4f s (true 0.6), RMS %.3f dB", fit.Terms[0].T60, fit.ResidualRMSDB)

	// FitDecayFunction input checks.
	curve := backwardSum(modelEnergy(fs, 4800, []float64{1}, []float64{0.3}, 1e-6))

	fnCases := []struct {
		name   string
		curve  []float64
		step   float64
		slopes int
		want   error
	}{
		{"empty", nil, 1 / fs, 1, ErrEmptyIR},
		{"step 0", curve, 0, 1, ErrInvalidTime},
		{"step NaN", curve, math.NaN(), 1, ErrInvalidTime},
		{"step +Inf", curve, math.Inf(1), 1, ErrInvalidTime},
		{"step with infinite reciprocal", curve, 1e-310, 1, ErrInvalidTime},
		{"slopes", curve, 1 / fs, 5, ErrSlopeCount},
		{"NaN", append(slices.Clone(curve), math.NaN()), 1 / fs, 1, ErrNonFinite},
		{"negative", append(slices.Clone(curve), -1), 1 / fs, 1, ErrNegativeDecay},
		{"all zeros", make([]float64, 100), 1 / fs, 1, ErrNoEnergy},
		{"too short", curve[len(curve)-3:], 1 / fs, 1, ErrTooShort},
		{"linear (noise only)", linearRamp(4800), 1 / fs, 1, ErrNoDecay},
	}

	for _, c := range fnCases {
		if _, err := FitDecayFunction(c.curve, c.step, c.slopes); !errors.Is(err, c.want) {
			t.Errorf("FitDecayFunction %s: err = %v, want %v", c.name, err, c.want)
		}
	}
}

func constant(n int, v float64) []float64 {
	x := make([]float64, n)
	for i := range x {
		x[i] = v
	}

	return x
}

func whiteNoise(n int, seed uint64) []float64 {
	rng := rand.New(rand.NewPCG(seed, seed))

	x := make([]float64, n)
	for i := range x {
		x[i] = rng.NormFloat64()
	}

	return x
}

// linearRamp is the backward sum of a constant energy.
func linearRamp(n int) []float64 {
	x := make([]float64, n)
	for i := range x {
		x[i] = float64(n - i)
	}

	return x
}

// Point 5: the fit runs on an octave band of a synthetic response, filtered
// the way AnalyzeBands filters (LP, then HP, from a reset state).
func TestFitDecayOctaveBand(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	h := makeNoisyDecay(fs, 1.2, -60, noisyDuration(1.2, -60), 11)
	a := NewAnalyzer(fs)
	b := bank.Octave(1, fs, bank.WithFrequencyRange(250, 4000))

	b.Reset()
	defer b.Reset()

	for _, band := range b.Bands() {
		sig := slices.Clone(h)
		band.LP.ProcessBlock(sig)
		band.HP.ProcessBlock(sig)

		fit, err := a.FitDecay(sig, 1)
		if err != nil {
			t.Fatalf("%.0f Hz: %v", band.CenterFreq, err)
		}

		dt, lr, err := a.CompensatedDecayTimes(sig, WithNoiseSubtraction())
		if err != nil {
			t.Fatalf("%.0f Hz: %v", band.CenterFreq, err)
		}

		// White noise through an octave band keeps its envelope: the band
		// decay is the broadband one, and the band noise is the broadband
		// floor scaled by the band's share of the bandwidth. A band signal
		// has fewer independent samples than the broadband one (about
		// bandwidth × duration), so its decay curve fluctuates more:
		// measured, the fit is within 2.4 % in every band from 250 Hz to
		// 4 kHz and CompensatedDecayTimes on the same signals within 2.1 %.
		// The tolerance is 4 %.
		if relErr(fit.Terms[0].T60, 1.2) > 0.04 || !fit.Status.Converged() {
			t.Errorf("%.0f Hz: T60 %.4f s, status %v", band.CenterFreq, fit.Terms[0].T60, fit.Status)
		}

		// The fitted noise level agrees with Lundeby's.
		if math.Abs(10*math.Log10(fit.NoisePower)-lr.NoiseLevelDB) > 0.5 {
			t.Errorf("%.0f Hz: noise %.2f dB, Lundeby %.2f dB", band.CenterFreq, 10*math.Log10(fit.NoisePower), lr.NoiseLevelDB)
		}

		t.Logf("%5.0f Hz: fit T60 %.4f s, N %.2f dB | CompensatedDecayTimes RT60 %.4f s, Lundeby noise %.2f dB",
			band.CenterFreq, fit.Terms[0].T60, 10*math.Log10(fit.NoisePower), dt.RT60, lr.NoiseLevelDB)
	}
}

// Options are applied as documented.
func TestFitDecayOptions(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	h := makeNoisyDecay(fs, 0.8, -50, noisyDuration(0.8, -50), 5)
	a := NewAnalyzer(fs)

	fit, err := a.FitDecay(h, 1, WithFitPoints(37), WithFitStartTime(0.1))
	if err != nil {
		t.Fatal(err)
	}

	if fit.Points != 37 || fit.Start != 0.1 {
		t.Errorf("Points %d Start %g, want 37 and 0.1", fit.Points, fit.Start)
	}

	// The default start is where the backward integral is 5 dB down.
	ref, err := a.FitDecay(h, 1)
	if err != nil {
		t.Fatal(err)
	}

	d := a.schroederIntegral(h)
	k := int(math.Round(ref.Start * fs))

	if d[k] > -5 || d[k-1] <= -5 {
		t.Errorf("default start at %g s, curve %.3f dB there and %.3f dB before", ref.Start, d[k], d[k-1])
	}

	// Invalid values keep the default; a later start option replaces an
	// earlier one.
	for _, opt := range []FitOption{
		WithFitPoints(0), WithFitStartTime(-1), WithFitStartTime(math.Inf(1)), WithFitStartTime(math.NaN()),
		WithFitStartLevel(-3), WithFitStartLevel(math.NaN()), WithFitStartLevel(math.Inf(1)),
	} {
		got, err := a.FitDecay(h, 1, opt)
		if err != nil || got.Points != ref.Points || got.Start != ref.Start {
			t.Errorf("invalid option changed the fit: Points %d Start %g, %v", got.Points, got.Start, err)
		}
	}

	got, _ := a.FitDecay(h, 1, WithFitStartTime(0.2), WithFitStartLevel(5))
	if got.Start != ref.Start {
		t.Errorf("WithFitStartLevel after WithFitStartTime: Start %g, want %g", got.Start, ref.Start)
	}

	got, _ = a.FitDecay(h, 1, WithFitStartLevel(10), WithFitStartTime(0.2))
	if got.Start != 0.2 {
		t.Errorf("WithFitStartTime after WithFitStartLevel: Start %g, want 0.2", got.Start)
	}

	// A start beyond the fitted range leaves no points.
	if _, err := a.FitDecay(h, 1, WithFitStartTime(100)); !errors.Is(err, ErrTooShort) {
		t.Errorf("start beyond the end: %v", err)
	}
}

// The fit does not depend on the scale of the input: the decay times are
// the same, and the amplitudes and the noise power scale with the square of
// the input (or with the curve), until that square leaves the float64
// range.
func TestFitDecayScale(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	h := makeNoisyDecay(fs, 0.8, -50, noisyDuration(0.8, -50), 2)
	a := NewAnalyzer(fs)

	// The scaling changes the rounding, and the rounding where the solver
	// stops: measured, the parameters of a weak second term (TauError 3.4)
	// move by up to 7e-8, the others by less than 1e-10.
	const tol = 1e-6

	for slopes := 1; slopes <= 2; slopes++ {
		ref, err := a.FitDecay(h, slopes)
		if err != nil {
			t.Fatal(err)
		}

		for _, g := range []float64{1e-160, 1e-100, 1e100, 1e150, 1e155} {
			scaled := make([]float64, len(h))
			for i, v := range h {
				scaled[i] = g * v
			}

			got, err := a.FitDecay(scaled, slopes)
			if err != nil {
				t.Fatalf("slopes %d, gain %g: %v", slopes, g, err)
			}

			// The power gain g² of 1e155 overflows: the amplitudes are +Inf.
			// Below the smallest normal float64 (gain 1e-160) they keep only
			// a few digits.
			gain2 := g * g

			for i := range ref.Terms {
				want := ref.Terms[i].Amplitude * gain2
				ampTol := tol

				if want < 0x1p-1022 {
					ampTol = 1e-3
				}

				if relErr(got.Terms[i].T60, ref.Terms[i].T60) > tol ||
					(!math.IsInf(gain2, 1) && relErr(got.Terms[i].Amplitude, want) > ampTol) ||
					(math.IsInf(gain2, 1) && !math.IsInf(got.Terms[i].Amplitude, 1)) {
					t.Errorf("slopes %d, gain %g, term %d: %+v, want T60 %g, amplitude %g", slopes, g, i,
						got.Terms[i], ref.Terms[i].T60, ref.Terms[i].Amplitude*gain2)
				}
			}
		}

		e := make([]float64, len(h))
		for i, v := range h {
			e[i] = v * v
		}

		curve := backwardSum(e)

		cref, err := FitDecayFunction(curve, 1/fs, slopes)
		if err != nil {
			t.Fatal(err)
		}

		for i := range curve {
			curve[i] *= 1e300
		}

		got, err := FitDecayFunction(curve, 1/fs, slopes)
		if err != nil {
			t.Fatal(err)
		}

		for i := range cref.Terms {
			if relErr(got.Terms[i].T60, cref.Terms[i].T60) > tol || relErr(got.Terms[i].Amplitude, cref.Terms[i].Amplitude*1e300) > tol {
				t.Errorf("FitDecayFunction slopes %d ×1e300, term %d: %+v, want %+v", slopes, i, got.Terms[i], cref.Terms[i])
			}
		}
	}
}

// A tail of subnormal energies whose mean rounds to 0 used to send Lundeby
// into a recursion without end (a fatal stack overflow). It now counts as
// digital silence; on this signal the silent-tail fit finds no decay in the
// subnormal block levels, while FitDecay, which scales the IR first, fits it.
func TestLundebySubnormalTail(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	h := make([]float64, 48000)
	for i := range h {
		h[i] = 1e-160 * math.Exp(-float64(i)/4000) * math.Sin(1.3*float64(i))
	}

	a := NewAnalyzer(fs)

	if _, err := a.Lundeby(h); !errors.Is(err, ErrNoDecay) {
		t.Errorf("Lundeby: %v, want ErrNoDecay", err)
	}

	// The amplitude decays with a time constant of 4000 samples, the
	// energy with half of it.
	fit, err := a.FitDecay(h, 1)
	if err != nil {
		t.Fatal(err)
	}

	if want := 2000 / fs * ln10e6; relErr(fit.Terms[0].T60, want) > 0.01 {
		t.Errorf("FitDecay T60 %.4f, want %.4f", fit.Terms[0].T60, want)
	}
}

// FitDecayFunction leaves zeros inside the curve out of the fit, and counts
// the negative differences of a curve that is not monotonic as 0 for the
// starting values.
func TestFitDecayFunctionIrregularCurves(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	d := backwardSum(modelEnergy(fs, int(2*fs), []float64{1}, []float64{0.6}, 1e-5))

	ref, err := FitDecayFunction(d, 1/fs, 1)
	if err != nil {
		t.Fatal(err)
	}

	// A zero at a fitted point (the 34th of 100 over samples 0…86400).
	holed := slices.Clone(d)
	holed[28800] = 0

	got, err := FitDecayFunction(holed, 1/fs, 1)
	if err != nil {
		t.Fatal(err)
	}

	if got.Points != ref.Points-1 || relErr(got.Terms[0].T60, 0.6) > 1e-9 || relErr(got.NoisePower, 1e-5) > 1e-9 {
		t.Errorf("interior zero: Points %d (want %d), T60 %.12g, N %g", got.Points, ref.Points-1, got.Terms[0].T60, got.NoisePower)
	}

	// A curve that rises by 1 % at one sample: one negative difference.
	bumped := slices.Clone(d)
	bumped[30000] *= 1.01

	got, err = FitDecayFunction(bumped, 1/fs, 1)
	if err != nil {
		t.Fatal(err)
	}

	// Measured: T60 within 0.01 % (one point off by 0.04 dB, if fitted).
	if relErr(got.Terms[0].T60, 0.6) > 1e-3 {
		t.Errorf("non-monotonic curve: T60 %.6f", got.Terms[0].T60)
	}
}

// A sole candidate term whose time constant the data do not determine is
// not resolved. The data: a slow term seen over a range far shorter than its
// time constant, with fluctuations, so that ln A and ln τ act almost alike.
func TestDecayTermsUnresolvedByTauError(t *testing.T) {
	t.Parallel()

	m := decayModel{total: 1e6, dt: 1e-5, slopes: 1}
	x := []float64{0, math.Log(1e5 * m.dt)}
	rng := rand.New(rand.NewPCG(1, 1))

	for j := range 50 {
		m.k = append(m.k, float64(2*j))
	}

	m.target = make([]float64, len(m.k))
	r := make([]float64, len(m.k))
	m.residual(x, r)

	var sse float64

	for j := range m.target {
		noise := 0.01 * rng.NormFloat64()
		m.target[j] = -r[j] + noise // residual at x becomes −noise
		sse += noise * noise
	}

	terms := m.terms(x, sse, m.total*m.dt)
	if len(terms) != 1 || terms[0].Resolved || !(terms[0].TauError > maxTauError) || terms[0].Share != 1 {
		t.Errorf("terms = %+v, want one unresolved term with TauError > %g", terms, float64(maxTauError))
	}

	t.Logf("TauError %.3g", terms[0].TauError)
}

// TestFitStatus pins the mapping from the solver's status: every status of
// algo-linalg has its own FitStatus with the same meaning of Converged and
// the same text, and an unknown one is not reported as convergence.
func TestFitStatus(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   optimize.Status
		want FitStatus
	}{
		{optimize.StatusNone, FitStatusNone},
		{optimize.StatusGradientTolerance, FitGradientTolerance},
		{optimize.StatusFunctionTolerance, FitFunctionTolerance},
		{optimize.StatusStepTolerance, FitStepTolerance},
		{optimize.StatusMaxIterations, FitMaxIterations},
		{optimize.StatusNoProgress, FitNoProgress},
	}

	for _, c := range cases {
		got := fitStatus(c.in)
		if got != c.want || got.Converged() != c.in.Converged() || got.String() != c.in.String() {
			t.Errorf("%v: got %v (converged %v), want %v (converged %v)", c.in, got, got.Converged(), c.want, c.in.Converged())
		}
	}

	if got := fitStatus(optimize.Status(99)); got != FitNoProgress || got.Converged() {
		t.Errorf("unknown status: got %v, want no progress", got)
	}

	if got := FitStatus(99).String(); got != "FitStatus(99)" {
		t.Errorf("String of an unknown status: %q", got)
	}

	var zero DecayFit
	if zero.Status != FitStatusNone || zero.Status.Converged() {
		t.Errorf("zero DecayFit: status %v", zero.Status)
	}
}
