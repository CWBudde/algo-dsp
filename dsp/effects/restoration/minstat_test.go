package restoration

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/stft"
)

const minStatTestRate = 8000.0

// minStatPeriodograms frames x = gain(i)·w(i), w white Gaussian with unit
// variance, with Hann windows of fftSize samples every hop samples and returns
// |X(k)|²/Σh², so that a bin's expectation is the local gain² (the paper's
// normalisation Σh² = 1, Martin 2001 Sec. II-A).
func minStatPeriodograms(t *testing.T, seed uint64, fftSize, hop int, seconds float64, gain func(sample int) float64) [][]float64 {
	t.Helper()

	transform, err := stft.New(fftSize, hop, stft.WithCenter(stft.PadNone))
	if err != nil {
		t.Fatal(err)
	}

	energy := 0.0
	for _, w := range transform.Window() {
		energy += w * w
	}

	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))

	x := make([]float64, int(seconds*minStatTestRate))
	for i := range x {
		x[i] = gain(i) * rng.NormFloat64()
	}

	frames := make([][]float64, transform.FrameCount(len(x)))
	bins := make([]complex128, transform.Bins())

	for f := range frames {
		if err := transform.FrameInto(bins, x, f); err != nil {
			t.Fatal(err)
		}

		frames[f] = make([]float64, len(bins))
		for k, b := range bins {
			frames[f][k] = (real(b)*real(b) + imag(b)*imag(b)) / energy
		}
	}

	return frames
}

// minStatRun feeds every frame and returns the estimate after each frame.
func minStatRun(t *testing.T, cfg MinimumStatisticsConfig, frames [][]float64) [][]float64 {
	t.Helper()

	m, err := NewMinimumStatistics(cfg)
	if err != nil {
		t.Fatal(err)
	}

	out := make([][]float64, len(frames))
	for f, frame := range frames {
		if err := m.Update(frame); err != nil {
			t.Fatalf("frame %d: %v", f, err)
		}

		out[f] = make([]float64, len(frame))
		if err := m.NoiseInto(out[f]); err != nil {
			t.Fatal(err)
		}
	}

	if m.Frames() != int64(len(frames)) {
		t.Fatalf("frames %d != %d", m.Frames(), len(frames))
	}

	return out
}

// interiorMean averages one estimate frame over the bins k ∉ {0, L/2}, the
// bins for which the paper's exponential model holds (Martin 2001 Sec. II-A).
func interiorMean(frame []float64) float64 {
	sum := 0.0
	for _, v := range frame[1 : len(frame)-1] {
		sum += v
	}

	return sum / float64(len(frame)-2)
}

// TestMinimumStatisticsStationaryWhiteNoise is criterion (a): after the
// search window has filled, the bias-compensated estimate of stationary white
// Gaussian noise matches the true PSD. The overlap changes the correlation of
// successive periodograms, which the variance estimate (20)–(23) has to absorb.
func TestMinimumStatisticsStationaryWhiteNoise(t *testing.T) {
	const level = 2.5 // true PSD, |X|²/Σh² units

	for _, tc := range []struct {
		fftSize, hop int
	}{
		{128, 128}, // no overlap, hop 16 ms, D = 96
		{256, 128}, // 50 % overlap as in the paper, hop 16 ms
		{512, 128}, // 75 % overlap, hop 16 ms
		{256, 64},  // 75 % overlap, hop 8 ms, D = 192 beyond Table III
		{512, 256}, // 50 % overlap, hop 32 ms, D = 48
	} {
		t.Run(fmt.Sprintf("L%d_R%d", tc.fftSize, tc.hop), func(t *testing.T) {
			frames := minStatPeriodograms(t, 11, tc.fftSize, tc.hop, 60, func(int) float64 { return math.Sqrt(level) })
			cfg := MinimumStatisticsConfig{Bins: tc.fftSize/2 + 1, HopSeconds: float64(tc.hop) / minStatTestRate}
			est := minStatRun(t, cfg, frames)

			warm := int(5 / cfg.HopSeconds)
			sum, n := 0.0, 0

			for _, frame := range est[warm:] {
				sum += interiorMean(frame)
				n++
			}

			ratio := sum / float64(n) / level
			t.Logf("mean estimate / true PSD = %.4f", ratio)

			if ratio < 0.9 || ratio > 1.1 {
				t.Fatalf("mean estimate / true PSD = %.4f, want within ±10 %%", ratio)
			}
		})
	}
}

// TestMinimumStatisticsIgnoresBursts is criterion (b): strong bursts shorter
// than the search window (a crude stand-in for speech) do not lift the noise
// estimate, because the minimum of every window still sees noise-only frames.
func TestMinimumStatisticsIgnoresBursts(t *testing.T) {
	const (
		level = 1.0
		burst = 100.0 // +20 dB power
	)

	// 0.4 s bursts every 0.9 s: 0.5 s noise-only gaps, both well below the
	// 1.536 s search window.
	gain := func(i int) float64 {
		phase := math.Mod(float64(i)/minStatTestRate, 0.9)
		if phase < 0.4 {
			return math.Sqrt(burst)
		}

		return math.Sqrt(level)
	}

	frames := minStatPeriodograms(t, 23, 256, 128, 40, gain)
	cfg := MinimumStatisticsConfig{Bins: 129, HopSeconds: 128 / minStatTestRate}
	est := minStatRun(t, cfg, frames)

	warm := int(5 / cfg.HopSeconds)
	sum, peak := 0.0, 0.0

	for _, frame := range est[warm:] {
		m := interiorMean(frame)
		sum += m
		peak = math.Max(peak, m)
	}

	mean := sum / float64(len(est)-warm)
	t.Logf("mean %.3f, peak %.3f (noise %.0f, bursts %.0f)", mean/level, peak/level, level, burst)

	if mean < 0.7*level || mean > 1.5*level {
		t.Fatalf("mean estimate %.3f, want within [0.7, 1.5] of the noise PSD", mean/level)
	}

	if peak > 2*level {
		t.Fatalf("peak estimate %.3f follows the bursts, want below 2× the noise PSD", peak/level)
	}
}

// TestMinimumStatisticsTracksSteps is criterion (c): a rising noise floor is
// reached within about the search window D plus one subwindow V (Martin 2001
// Sec. VI, Fig. 7), a falling floor is followed at once.
func TestMinimumStatisticsTracksSteps(t *testing.T) {
	const (
		low, high = 1.0, 10.0 // 10 dB step
		upAt      = 15.0      // seconds
		downAt    = 30.0
	)

	gain := func(i int) float64 {
		s := float64(i) / minStatTestRate
		if s >= upAt && s < downAt {
			return math.Sqrt(high)
		}

		return math.Sqrt(low)
	}

	frames := minStatPeriodograms(t, 37, 256, 128, 45, gain)
	cfg := MinimumStatisticsConfig{Bins: 129, HopSeconds: 128 / minStatTestRate}
	est := minStatRun(t, cfg, frames)

	frameAt := func(seconds float64) int { return int(seconds / cfg.HopSeconds) }
	d, v := 96, 12 // D and V for a 16 ms hop
	first := func(from, to int, ok func(float64) bool) int {
		for f := from; f < to; f++ {
			if ok(interiorMean(est[f])) {
				return f - from
			}
		}

		return -1
	}

	// Frames are labelled by their first sample; a window reaches across the
	// step up to one window earlier, so count from the first frame after it.
	up := frameAt(upAt)
	rise := first(up, frameAt(downAt), func(m float64) bool { return m > 0.7*high })
	t.Logf("rise to 70 %% of the new level after %d frames (D+V = %d)", rise, d+v)

	if rise < 0 || rise > d+2*v {
		t.Fatalf("rise took %d frames, want ≤ D+2V = %d", rise, d+2*v)
	}

	// The band is checked from D+3V on. The estimate climbs one step per
	// subwindow after the rise; the bound on the normaliser of (23)
	// (minStatStaleNoiseRatio) removes the overcompensation that lifted the
	// step at D+2V, which now reads 0.68 of the new level and 0.81 one
	// subwindow later.
	for f := up + d + 3*v; f < frameAt(downAt); f++ {
		if m := interiorMean(est[f]); m < 0.7*high || m > 1.5*high {
			t.Fatalf("frame %d after the rise: %.3f, want within [0.7, 1.5]·%g", f-up, m, high)
		}
	}

	down := frameAt(downAt)
	fall := first(down, len(est), func(m float64) bool { return m < 1.5*low })
	t.Logf("fall to 150 %% of the new level after %d frames", fall)

	if fall < 0 || fall > 16 {
		t.Fatalf("fall took %d frames, want ≤ 16 (256 ms)", fall)
	}
}

// TestMinimumStatisticsRejectsInvalidInput is criterion (d).
func TestMinimumStatisticsRejectsInvalidInput(t *testing.T) {
	valid := MinimumStatisticsConfig{Bins: 129, HopSeconds: 0.016}
	for name, cfg := range map[string]MinimumStatisticsConfig{
		"no bins":          {HopSeconds: 0.016},
		"negative bins":    {Bins: -1, HopSeconds: 0.016},
		"zero hop":         {Bins: 129},
		"negative hop":     {Bins: 129, HopSeconds: -0.016},
		"NaN hop":          {Bins: 129, HopSeconds: math.NaN()},
		"infinite hop":     {Bins: 129, HopSeconds: math.Inf(1)},
		"negative window":  {Bins: 129, HopSeconds: 0.016, WindowSeconds: -1},
		"NaN window":       {Bins: 129, HopSeconds: 0.016, WindowSeconds: math.NaN()},
		"short subwindows": {Bins: 129, HopSeconds: 0.5},
		"V = 1":            {Bins: 129, HopSeconds: 0.016, WindowSeconds: 0.128},
		"V = 2":            {Bins: 129, HopSeconds: 0.016, WindowSeconds: 0.256},
		"V = 65537":        {Bins: 129, HopSeconds: 0.016, WindowSeconds: 65537 * 8 * 0.016},
		"V beyond int":     {Bins: 129, HopSeconds: 0.016, WindowSeconds: 1e300},
		"V infinite":       {Bins: 129, HopSeconds: 1e-300, WindowSeconds: 1e300},
		"negative U":       {Bins: 129, HopSeconds: 0.016, Subwindows: -1},
		"huge U":           {Bins: 129, HopSeconds: 0.016, Subwindows: 1000},
		"alpha min high":   {Bins: 129, HopSeconds: 0.016, MinSmoothing: 0.31},
		"alpha min < 0":    {Bins: 129, HopSeconds: 0.016, MinSmoothing: -0.1},
		"alpha min NaN":    {Bins: 129, HopSeconds: 0.016, MinSmoothing: math.NaN()},
	} {
		if _, err := NewMinimumStatistics(cfg); err == nil {
			t.Errorf("%s: accepted %+v", name, cfg)
		}
	}

	m, err := NewMinimumStatistics(valid)
	if err != nil {
		t.Fatal(err)
	}

	good := make([]float64, 129)
	for k := range good {
		good[k] = 1
	}

	if err := m.Update(good); err != nil {
		t.Fatal(err)
	}

	before := make([]float64, 129)
	if err := m.NoiseInto(before); err != nil {
		t.Fatal(err)
	}

	for name, frame := range map[string][]float64{
		"nil":      nil,
		"short":    make([]float64, 128),
		"long":     make([]float64, 130),
		"negative": withBin(good, 5, -1),
		"NaN":      withBin(good, 5, math.NaN()),
		"infinite": withBin(good, 5, math.Inf(1)),
		"overflow": withBin(good, 5, 1e200),
	} {
		if err := m.Update(frame); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	if m.Frames() != 1 {
		t.Fatalf("rejected frames counted: %d", m.Frames())
	}

	after := make([]float64, 129)
	if err := m.NoiseInto(after); err != nil {
		t.Fatal(err)
	}

	for k := range before {
		if before[k] != after[k] {
			t.Fatalf("rejected frame changed bin %d", k)
		}
	}

	if m.NoiseInto(make([]float64, 3)) == nil {
		t.Fatal("short destination accepted")
	}

	var nilTracker *MinimumStatistics
	if nilTracker.Update(good) == nil || nilTracker.NoiseInto(after) == nil || nilTracker.Frames() != 0 {
		t.Fatal("nil tracker")
	}

	empty, _ := NewMinimumStatistics(valid)
	if empty.NoiseInto(after) == nil {
		t.Fatal("estimate before the first frame")
	}

	if v := MinSmoothingForSNR(10, 0.016); v != 0.3 {
		t.Fatalf("eq. (12) at 10 dB: %g, want 0.3", v)
	}

	if v := MinSmoothingForSNR(40, 0.016); math.Abs(v-0.1) > 1e-12 {
		t.Fatalf("eq. (12) at 40 dB: %g, want 0.1", v)
	}

	if v := MinSmoothingForSNR(math.NaN(), 0.016); v != 0 {
		t.Fatalf("eq. (12) with NaN: %g, want 0", v)
	}
}

// TestMinimumStatisticsEstimateMoves checks that every accepted subwindow
// length lets the estimate follow a step. Fig. 5 assigns σ̂²_N only in frames
// with 1 < subwc < V, so a subwindow of V = 2 frames would freeze the estimate
// at the first periodogram; such a window must be rejected instead.
func TestMinimumStatisticsEstimateMoves(t *testing.T) {
	for name, window := range map[string]float64{
		"V=2":     0.256, // 0.256 s / 16 ms / 8 subwindows
		"V=3":     0.384,
		"default": 0,
	} {
		m, err := NewMinimumStatistics(MinimumStatisticsConfig{Bins: 3, HopSeconds: 0.016, WindowSeconds: window})
		if err != nil {
			if name == "V=2" {
				continue
			}

			t.Fatalf("%s: %v", name, err)
		}

		if err := m.Update([]float64{1, 1, 1}); err != nil {
			t.Fatal(err)
		}

		for range 1000 {
			if err := m.Update([]float64{10, 10, 10}); err != nil {
				t.Fatal(err)
			}
		}

		got := make([]float64, 3)
		if err := m.NoiseInto(got); err != nil {
			t.Fatal(err)
		}

		// V = 3 and the default both reach 10 within 1e-6 on this input.
		for k, v := range got {
			if math.Abs(v-10) > 0.1 {
				t.Errorf("%s: bin %d estimate %g after a step from 1 to 10, want 10", name, k, v)
			}
		}
	}
}

func withBin(frame []float64, k int, v float64) []float64 {
	out := append([]float64(nil), frame...)
	out[k] = v

	return out
}

// TestMinimumStatisticsDigitalSilence checks that all-zero input stays finite
// and yields a zero estimate.
func TestMinimumStatisticsDigitalSilence(t *testing.T) {
	m, err := NewMinimumStatistics(MinimumStatisticsConfig{Bins: 9, HopSeconds: 0.016, MinSmoothing: MinSmoothingForSNR(30, 0.016)})
	if err != nil {
		t.Fatal(err)
	}

	zero := make([]float64, 9)
	out := make([]float64, 9)

	for range 300 {
		if err := m.Update(zero); err != nil {
			t.Fatal(err)
		}
	}

	if err := m.NoiseInto(out); err != nil {
		t.Fatal(err)
	}

	for k, v := range out {
		if v != 0 {
			t.Fatalf("bin %d: %g, want 0", k, v)
		}
	}
}

// TestMinimumStatisticsBiasTable checks the interpolation of Table III and the
// boundary values of (15): B_min = D for Q_eq = 2 (Appendix I) and B_min = 1
// for D = 1.
func TestMinimumStatisticsBiasTable(t *testing.T) {
	for _, tc := range []struct{ d, m, h float64 }{
		{1, 0, 0}, {2, 0.26, 0.15}, {20, 0.705, 2.0}, {96, 0.875, 3.55}, {160, 0.91, 4.1}, {400, 0.91, 4.1},
	} {
		m, h := minStatTable(tc.d)
		if math.Abs(m-tc.m) > 1e-12 || math.Abs(h-tc.h) > 1e-12 {
			t.Errorf("D=%g: M=%g H=%g, want %g %g", tc.d, m, h, tc.m, tc.h)
		}
	}

	for _, d := range []float64{2, 8, 96, 160} {
		m, h := minStatTable(d)
		if b := minStatBias(d, m, h, 2); math.Abs(b-d) > 1e-9 {
			t.Errorf("B_min(D=%g, Q=2) = %g, want D", d, b)
		}
	}

	if b := minStatBias(1, 0, 0, 7); b != 1 {
		t.Errorf("B_min(D=1) = %g, want 1", b)
	}

	if b := minStatBias(96, 0.875, 3.55, math.Inf(1)); b != 1 {
		t.Errorf("B_min(Q=∞) = %g, want 1", b)
	}
}

// TestMinimumStatisticsNoAllocation is criterion (e).
func TestMinimumStatisticsNoAllocation(t *testing.T) {
	frames := minStatPeriodograms(t, 5, 256, 128, 4, func(int) float64 { return 1 })

	m, err := NewMinimumStatistics(MinimumStatisticsConfig{Bins: 129, HopSeconds: 0.016})
	if err != nil {
		t.Fatal(err)
	}

	out := make([]float64, 129)
	f := 0
	allocs := testing.AllocsPerRun(len(frames), func() {
		if err := m.Update(frames[f%len(frames)]); err != nil {
			t.Fatal(err)
		}

		if err := m.NoiseInto(out); err != nil {
			t.Fatal(err)
		}

		f++
	})

	if allocs != 0 {
		t.Fatalf("%.1f allocations per frame", allocs)
	}
}

func BenchmarkMinimumStatisticsUpdate(b *testing.B) {
	rng := rand.New(rand.NewPCG(1, 2))

	frames := make([][]float64, 256)
	for f := range frames {
		frames[f] = make([]float64, 513)
		for k := range frames[f] {
			frames[f][k] = rng.ExpFloat64()
		}
	}

	m, err := NewMinimumStatistics(MinimumStatisticsConfig{Bins: 513, HopSeconds: 0.016})
	if err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()

	for i := 0; b.Loop(); i++ {
		if err := m.Update(frames[i%len(frames)]); err != nil {
			b.Fatal(err)
		}
	}
}

func ExampleMinimumStatistics() {
	tracker, err := NewMinimumStatistics(MinimumStatisticsConfig{Bins: 3, HopSeconds: 0.016})
	if err != nil {
		panic(err)
	}

	rng := rand.New(rand.NewPCG(1, 2))
	frame := make([]float64, 3)

	for range 2000 {
		for k := range frame {
			frame[k] = 4 * rng.ExpFloat64() // periodogram of noise with PSD 4
		}

		if err := tracker.Update(frame); err != nil {
			panic(err)
		}
	}

	noise := make([]float64, 3)
	_ = tracker.NoiseInto(noise)
	fmt.Println(noise[1] > 2 && noise[1] < 8)
	// Output: true
}

// TestMinimumStatisticsScaleInvariant checks that scaling the input by a power
// of two scales the estimate by the same factor, near both ends of the
// accepted range. Input powers lie in [0.6, 0.99), so that at 2^512 every
// power has a finite square while σ̂²_N ≈ 1.06e154 exceeds sqrt(MaxFloat64/2).
func TestMinimumStatisticsScaleInvariant(t *testing.T) {
	const bins = 9

	rng := rand.New(rand.NewPCG(3, 4))

	frames := make([][]float64, 1500)
	for f := range frames {
		frames[f] = make([]float64, bins)
		for k := range frames[f] {
			frames[f][k] = 0.6 + 0.39*rng.Float64()
		}
	}

	cfg := MinimumStatisticsConfig{Bins: bins, HopSeconds: 0.016}
	ref := minStatRun(t, cfg, frames)

	for _, exp := range []int{-480, 480, 512} {
		scale := math.Ldexp(1, exp)

		scaled := make([][]float64, len(frames))
		for f, frame := range frames {
			scaled[f] = make([]float64, bins)
			for k, y := range frame {
				scaled[f][k] = y * scale
			}
		}

		got := minStatRun(t, cfg, scaled)
		for f := range got {
			for k, v := range got[f] {
				if want := ref[f][k] * scale; math.Abs(v-want) > 1e-12*want {
					t.Fatalf("scale 2^%d, frame %d bin %d: %g, want %g", exp, f, k, v, want)
				}
			}
		}
	}
}

// TestMinimumStatisticsTracksStepsLongHops repeats the rise of
// TestMinimumStatisticsTracksSteps at 32 and 64 ms hops (50 % overlap). With
// the cap of α_min fixed at 0.3 the rise stays within about the search window
// in seconds; a cap converted like a time constant (0.09 at 32 ms, 0.0081 at
// 64 ms) needed 3.3 s and 9.3 s to reach 70 % on this input.
func TestMinimumStatisticsTracksStepsLongHops(t *testing.T) {
	const (
		low, high = 1.0, 10.0 // 10 dB step
		upAt      = 15.0      // seconds
		downAt    = 30.0
	)

	gain := func(i int) float64 {
		s := float64(i) / minStatTestRate
		if s >= upAt && s < downAt {
			return math.Sqrt(high)
		}

		return math.Sqrt(low)
	}

	for _, hop := range []int{256, 512} {
		t.Run(fmt.Sprintf("R%d", hop), func(t *testing.T) {
			frames := minStatPeriodograms(t, 41, 2*hop, hop, 45, gain)
			cfg := MinimumStatisticsConfig{Bins: hop + 1, HopSeconds: float64(hop) / minStatTestRate}
			est := minStatRun(t, cfg, frames)

			frameAt := func(seconds float64) int { return int(seconds / cfg.HopSeconds) }
			v := int(math.Round(minStatWindow / cfg.HopSeconds / minStatSubwindows))
			d := minStatSubwindows * v

			up := frameAt(upAt)
			rise := -1

			for f := up; f < frameAt(downAt); f++ {
				if interiorMean(est[f]) > 0.7*high {
					rise = f - up

					break
				}
			}

			t.Logf("rise to 70 %% after %d frames = %.2f s (D+V = %d)", rise, float64(rise)*cfg.HopSeconds, d+v)

			if rise < 0 || rise > d+2*v {
				t.Fatalf("rise took %d frames, want ≤ D+2V = %d", rise, d+2*v)
			}

			for f := up + d + 2*v; f < frameAt(downAt); f++ {
				if m := interiorMean(est[f]); m < 0.7*high || m > 1.5*high {
					t.Fatalf("frame %d after the rise: %.3f, want within [0.7, 1.5]·%g", f-up, m/high, high)
				}
			}
		})
	}
}

// TestMinimumStatisticsBoundsOvershoot covers the frame in which the last
// minimum from before a rise leaves the search window. Without the bound on
// the normaliser of (23) (minStatStaleNoiseRatio) every stored minimum since
// the rise is overcompensated, and that one frame reads 21–94× the new level
// in single bins (5–26× averaged over the bins) for the +20 dB and the
// silence cases below; with the bound it is 2.5–6.5× (1.1–1.4×). The limits
// hold for every frame and every interior bin after the step.
func TestMinimumStatisticsBoundsOvershoot(t *testing.T) {
	const (
		stepAt   = 15.0 // seconds
		binLimit = 10.0 // single bin, estimate / true PSD
		avgLimit = 2.0  // mean over the interior bins
	)

	for _, tc := range []struct {
		name      string
		low, high float64
		hop       int
	}{
		{"plus20dB_R64", 1, 100, 64},
		{"plus20dB_R128", 1, 100, 128},
		{"plus20dB_R256", 1, 100, 256},
		{"plus20dB_R512", 1, 100, 512},
		{"plus10dB_R128", 1, 10, 128},
		{"silence_R128", 0, 1, 128},
		{"silence_R512", 0, 1, 512},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gain := func(i int) float64 {
				if float64(i)/minStatTestRate >= stepAt {
					return math.Sqrt(tc.high)
				}

				return math.Sqrt(tc.low)
			}

			worstBin, worstAvg, at := 0.0, 0.0, 0

			for seed := uint64(101); seed <= 103; seed++ {
				frames := minStatPeriodograms(t, seed, 2*tc.hop, tc.hop, 2*stepAt, gain)
				cfg := MinimumStatisticsConfig{Bins: tc.hop + 1, HopSeconds: float64(tc.hop) / minStatTestRate}
				est := minStatRun(t, cfg, frames)
				up := int(stepAt / cfg.HopSeconds)

				for f := up; f < len(est); f++ {
					worstAvg = math.Max(worstAvg, interiorMean(est[f])/tc.high)

					for _, v := range est[f][1 : len(est[f])-1] {
						if v/tc.high > worstBin {
							worstBin, at = v/tc.high, f-up
						}
					}
				}
			}

			t.Logf("largest estimate / true PSD: %.2f in one bin (frame +%d), %.2f over the bins", worstBin, at, worstAvg)

			if worstBin > binLimit || worstAvg > avgLimit {
				t.Fatalf("overshoot %.2f× in one bin, %.2f× over the bins; want ≤ %g× and ≤ %g×", worstBin, worstAvg, binLimit, avgLimit)
			}
		})
	}
}
