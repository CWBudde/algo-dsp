package signal

import (
	"math"
	"strings"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/core"
)

func newVelvetGen(sampleRate float64, seed int64) *Generator {
	return NewGeneratorWithOptions([]core.ProcessorOption{core.WithSampleRate(sampleRate)}, WithSeed(seed))
}

func TestVelvetNoiseDeterministic(t *testing.T) {
	a, err := newVelvetGen(44100, 7).VelvetNoise(2000, 1, 4410)
	if err != nil {
		t.Fatalf("VelvetNoise() error = %v", err)
	}

	b, err := newVelvetGen(44100, 7).VelvetNoise(2000, 1, 4410)
	if err != nil {
		t.Fatalf("VelvetNoise() error = %v", err)
	}

	for i := range a {
		if math.Float64bits(a[i]) != math.Float64bits(b[i]) {
			t.Fatalf("sample %d differs for equal seeds: %v != %v", i, a[i], b[i])
		}
	}

	c, err := newVelvetGen(44100, 8).VelvetNoise(2000, 1, 4410)
	if err != nil {
		t.Fatalf("VelvetNoise() error = %v", err)
	}

	same := true

	for i := range a {
		if a[i] != c[i] {
			same = false
			break
		}
	}

	if same {
		t.Fatal("different seeds produced identical sequences")
	}
}

// checkVelvetStructure verifies the invariants of an original velvet-noise
// sequence: one pulse per complete grid period, strictly increasing positions
// inside [0, samples) and signs of exactly ±1.
func checkVelvetStructure(t *testing.T, p VelvetPulses, sampleRate, density float64, samples int) {
	t.Helper()

	td := sampleRate / density
	wantCount := int(math.Floor(float64(samples) / td))

	if p.Length != samples {
		t.Fatalf("Length = %d, want %d", p.Length, samples)
	}

	if len(p.Positions) != wantCount || len(p.Signs) != wantCount {
		t.Fatalf("pulse count = %d/%d, want %d (floor(%d/%g))",
			len(p.Positions), len(p.Signs), wantCount, samples, td)
	}

	for m, k := range p.Positions {
		if k < 0 || k >= samples {
			t.Fatalf("pulse %d at %d outside [0,%d)", m, k, samples)
		}

		if m > 0 && k <= p.Positions[m-1] {
			t.Fatalf("positions not strictly increasing at %d: %d <= %d", m, k, p.Positions[m-1])
		}

		// Each pulse lies inside its own grid period [m*Td, (m+1)*Td),
		// widened by the half sample that rounding can add.
		lo := float64(m) * td
		hi := float64(m+1) * td

		if float64(k) < lo-0.5 || float64(k) >= hi {
			t.Fatalf("pulse %d at %d outside its grid period [%g,%g)", m, k, lo, hi)
		}

		if s := p.Signs[m]; s != 1 && s != -1 {
			t.Fatalf("sign %d = %v, want ±1", m, s)
		}
	}
}

func TestVelvetNoiseStructure(t *testing.T) {
	cases := []struct {
		name       string
		sampleRate float64
		density    float64
		samples    int
	}{
		{"integer Td=20", 44100, 2205, 44100},
		{"non-integer Td=22.05", 44100, 2000, 44100},
		{"partial last period", 44100, 2000, 1000}, // 1000/22.05 = 45.35 -> 45 pulses
		{"Td=1 every sample", 48000, 48000, 100},
		{"Td just above 1", 48000, 47000, 1000},
		{"low density", 48000, 1.5, 96000},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			const amp = 0.25

			g := newVelvetGen(tc.sampleRate, 3)

			p, err := g.VelvetNoisePulses(tc.density, tc.samples)
			if err != nil {
				t.Fatalf("VelvetNoisePulses() error = %v", err)
			}

			checkVelvetStructure(t, p, tc.sampleRate, tc.density, tc.samples)

			x, err := g.VelvetNoise(tc.density, amp, tc.samples)
			if err != nil {
				t.Fatalf("VelvetNoise() error = %v", err)
			}

			if len(x) != tc.samples {
				t.Fatalf("len = %d, want %d", len(x), tc.samples)
			}

			nonZero := 0

			for i, v := range x {
				switch v {
				case 0:
				case amp, -amp:
					nonZero++
				default:
					t.Fatalf("sample %d = %v, want 0 or ±%v", i, v, amp)
				}
			}

			if nonZero != len(p.Positions) {
				t.Fatalf("non-zero samples = %d, want %d", nonZero, len(p.Positions))
			}
		})
	}
}

func TestVelvetNoisePartialPeriodIsSilent(t *testing.T) {
	// Td = 22.05; 1000 samples hold 45 complete periods (ending at 992.25).
	// The trailing partial period [992.25, 1000) carries no pulse.
	p, err := newVelvetGen(44100, 11).VelvetNoisePulses(2000, 1000)
	if err != nil {
		t.Fatalf("VelvetNoisePulses() error = %v", err)
	}

	if len(p.Positions) != 45 {
		t.Fatalf("pulse count = %d, want 45", len(p.Positions))
	}

	if last := p.Positions[len(p.Positions)-1]; float64(last) >= 45*22.05 {
		t.Fatalf("last pulse at %d lies in the partial period", last)
	}

	// Exact fit: 441 samples = 20 periods of 22.05.
	p, err = newVelvetGen(44100, 11).VelvetNoisePulses(2000, 441)
	if err != nil {
		t.Fatalf("VelvetNoisePulses() error = %v", err)
	}

	if len(p.Positions) != 20 {
		t.Fatalf("exact fit pulse count = %d, want 20", len(p.Positions))
	}
}

func TestVelvetNoiseExactFitCount(t *testing.T) {
	cases := []struct {
		name       string
		sampleRate float64
		density    float64
		samples    int
		want       int
	}{
		// Td = 44100/43 is rounded up, so 43*Td > 44100 in float64.
		{"one second, Td rounded up", 44100, 43, 44100, 43},
		{"one sample short", 44100, 43, 44099, 42},
		{"one sample over", 44100, 43, 44101, 43},
		// The density 48000/49 is itself rounded, but Td is exactly 49.
		{"rounded density, integer Td", 48000, 48000.0 / 49, 49 * 1000, 1000},
		{"rounded density, one sample short", 48000, 48000.0 / 49, 49*1000 - 1, 999},
		// samples*density overflows and must not count as a fit.
		{"huge rates", 1e308, 0.5e308, 101, 50},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for seed := range int64(50) {
				p, err := newVelvetGen(tc.sampleRate, seed).VelvetNoisePulses(tc.density, tc.samples)
				if err != nil {
					t.Fatalf("VelvetNoisePulses() error = %v", err)
				}

				if len(p.Positions) != tc.want || len(p.Signs) != tc.want {
					t.Fatalf("pulse count = %d/%d, want %d", len(p.Positions), len(p.Signs), tc.want)
				}

				if last := p.Positions[tc.want-1]; last >= tc.samples {
					t.Fatalf("seed %d: last pulse at %d outside [0,%d)", seed, last, tc.samples)
				}
			}
		})
	}
}

func TestVelvetNoiseExtremes(t *testing.T) {
	// density == sample rate: Td = 1, every sample is a pulse.
	p, err := newVelvetGen(48000, 5).VelvetNoisePulses(48000, 64)
	if err != nil {
		t.Fatalf("VelvetNoisePulses() error = %v", err)
	}

	for m, k := range p.Positions {
		if k != m {
			t.Fatalf("Td=1: pulse %d at %d, want %d", m, k, m)
		}
	}

	if len(p.Positions) != 64 {
		t.Fatalf("Td=1: pulse count = %d, want 64", len(p.Positions))
	}

	// One pulse per sequence: samples == Td.
	for seed := int64(0); seed < 50; seed++ {
		p, err = newVelvetGen(48000, seed).VelvetNoisePulses(100, 480)
		if err != nil {
			t.Fatalf("VelvetNoisePulses() error = %v", err)
		}

		if len(p.Positions) != 1 {
			t.Fatalf("seed %d: pulse count = %d, want 1", seed, len(p.Positions))
		}

		if k := p.Positions[0]; k < 0 || k >= 480 {
			t.Fatalf("seed %d: pulse at %d outside [0,480)", seed, k)
		}
	}

	// Shorter than one grid period: no pulse, all zeros.
	x, err := newVelvetGen(48000, 5).VelvetNoise(100, 1, 479)
	if err != nil {
		t.Fatalf("VelvetNoise() error = %v", err)
	}

	for i, v := range x {
		if v != 0 {
			t.Fatalf("sample %d = %v, want 0 for a sequence shorter than Td", i, v)
		}
	}
}

func TestVelvetNoiseDenseEqualsSparse(t *testing.T) {
	const amp = 0.7

	g := newVelvetGen(44100, 21)

	p, err := g.VelvetNoisePulses(2000, 10000)
	if err != nil {
		t.Fatalf("VelvetNoisePulses() error = %v", err)
	}

	x, err := g.VelvetNoise(2000, amp, 10000)
	if err != nil {
		t.Fatalf("VelvetNoise() error = %v", err)
	}

	want := make([]float64, p.Length)
	for m, k := range p.Positions {
		want[k] = amp * p.Signs[m]
	}

	for i := range want {
		if math.Float64bits(x[i]) != math.Float64bits(want[i]) {
			t.Fatalf("sample %d: dense %v, scattered sparse %v", i, x[i], want[i])
		}
	}

	if got := p.Dense(amp); len(got) != len(x) {
		t.Fatalf("Dense() len = %d, want %d", len(got), len(x))
	} else {
		for i := range got {
			if got[i] != x[i] {
				t.Fatalf("Dense() sample %d = %v, want %v", i, got[i], x[i])
			}
		}
	}
}

func TestVelvetNoiseSignBalance(t *testing.T) {
	// 50 s at 2000 pulses/s: 100000 pulses. The standard deviation of the
	// positive share is 0.5/sqrt(1e5) = 0.0016; the tolerance is 0.01 (~6 sigma).
	p, err := newVelvetGen(44100, 1).VelvetNoisePulses(2000, 50*44100)
	if err != nil {
		t.Fatalf("VelvetNoisePulses() error = %v", err)
	}

	pos := 0

	for _, s := range p.Signs {
		if s > 0 {
			pos++
		}
	}

	share := float64(pos) / float64(len(p.Signs))
	t.Logf("positive share = %.5f over %d pulses", share, len(p.Signs))

	if math.Abs(share-0.5) > 0.01 {
		t.Fatalf("positive share = %.5f, want 0.5 ± 0.01", share)
	}
}

func TestVelvetNoiseOffsetDistributionIntegerTd(t *testing.T) {
	// Td = 20: the offset k(m) - 20m = round(19*r1) takes values 0..19.
	// The end bins 0 and 19 collect half an interval each (prob 0.5/19),
	// the inner bins a full interval (1/19).
	const (
		td     = 20
		pulses = 200000
	)

	p, err := newVelvetGen(44100, 2).VelvetNoisePulses(44100.0/td, td*pulses)
	if err != nil {
		t.Fatalf("VelvetNoisePulses() error = %v", err)
	}

	var counts [td]int

	minOff, maxOff, sum := td, -1, 0

	for m, k := range p.Positions {
		off := k - td*m
		if off < 0 || off >= td {
			t.Fatalf("offset %d of pulse %d outside [0,%d)", off, m, td)
		}

		counts[off]++
		sum += off
		minOff = min(minOff, off)
		maxOff = max(maxOff, off)
	}

	n := float64(len(p.Positions))
	chi2 := 0.0

	for off, c := range counts {
		prob := 1.0 / (td - 1)
		if off == 0 || off == td-1 {
			prob = 0.5 / (td - 1)
		}

		e := n * prob
		chi2 += (float64(c) - e) * (float64(c) - e) / e
	}

	mean := float64(sum) / n
	t.Logf("offsets: min=%d max=%d mean=%.4f chi2=%.2f (19 dof)", minOff, maxOff, mean, chi2)

	if minOff != 0 || maxOff != td-1 {
		t.Fatalf("offset range = [%d,%d], want [0,%d]", minOff, maxOff, td-1)
	}

	// Critical value of chi-square with 19 degrees of freedom at p = 0.001.
	if chi2 > 43.82 {
		t.Fatalf("chi-square = %.2f exceeds 43.82 (19 dof, p=0.001)", chi2)
	}

	if math.Abs(mean-9.5) > 0.05 {
		t.Fatalf("mean offset = %.4f, want 9.5 ± 0.05", mean)
	}
}

func TestVelvetNoiseOffsetSpreadNonIntegerTd(t *testing.T) {
	// Td = 22.05. The relative offset (k - m*Td)/Td must cover the period:
	// minimum near 0, maximum near (Td-1)/Td, mean near (Td-1)/(2*Td).
	const (
		sampleRate = 44100.0
		density    = 2000.0
	)

	td := sampleRate / density

	p, err := newVelvetGen(sampleRate, 4).VelvetNoisePulses(density, 50*44100)
	if err != nil {
		t.Fatalf("VelvetNoisePulses() error = %v", err)
	}

	lo, hi, sum := math.Inf(1), math.Inf(-1), 0.0

	for m, k := range p.Positions {
		u := (float64(k) - float64(m)*td) / td
		lo = math.Min(lo, u)
		hi = math.Max(hi, u)
		sum += u
	}

	mean := sum / float64(len(p.Positions))
	wantMean := (td - 1) / (2 * td)
	t.Logf("relative offsets: min=%.4f max=%.4f mean=%.4f (want mean %.4f)", lo, hi, mean, wantMean)

	if lo > 0.01 || hi < (td-1)/td-0.01 {
		t.Fatalf("relative offsets span [%.4f,%.4f], want about [0,%.4f]", lo, hi, (td-1)/td)
	}

	if math.Abs(mean-wantMean) > 0.005 {
		t.Fatalf("mean relative offset = %.4f, want %.4f ± 0.005", mean, wantMean)
	}
}

func TestVelvetNoiseSpectrumFlat(t *testing.T) {
	// Welch-style average of 1600 rectangular periodograms of 256 samples.
	// Td = 32, so the grid frequency and its harmonics fall on bins 8, 16, ...
	// Because the signs are independent and zero-mean, the autocorrelation
	// is a delta and the expected spectrum is flat at density/fs * amp^2.
	// With 1600 averages each bin has a relative standard deviation of 2.5 %;
	// the tolerance is ±1 dB (about +26 % / -21 %) for every bin.
	const (
		sampleRate = 48000.0
		density    = 1500.0
		nfft       = 256
		segments   = 1600
	)

	x, err := newVelvetGen(sampleRate, 9).VelvetNoise(density, 1, nfft*segments)
	if err != nil {
		t.Fatalf("VelvetNoise() error = %v", err)
	}

	nb := nfft/2 + 1
	cosT := make([]float64, nfft)
	sinT := make([]float64, nfft)

	for i := range nfft {
		cosT[i] = math.Cos(2 * math.Pi * float64(i) / nfft)
		sinT[i] = math.Sin(2 * math.Pi * float64(i) / nfft)
	}

	psd := make([]float64, nb)

	for s := range segments {
		seg := x[s*nfft : (s+1)*nfft]

		for b := range nb {
			re, im := 0.0, 0.0

			for n, v := range seg {
				if v == 0 {
					continue
				}

				idx := (b * n) % nfft
				re += v * cosT[idx]
				im -= v * sinT[idx]
			}

			psd[b] += (re*re + im*im) / nfft
		}
	}

	want := density / sampleRate // expected power per bin, amplitude 1
	worst := 0.0

	for b := range psd {
		psd[b] /= segments
		dev := 10 * math.Log10(psd[b]/want)

		if math.Abs(dev) > math.Abs(worst) {
			worst = dev
		}

		if math.Abs(dev) > 1 {
			t.Errorf("bin %d: %.2f dB from flat, want within ±1 dB", b, dev)
		}
	}

	gridBin := int(nfft * density / sampleRate)
	t.Logf("worst bin deviation %.3f dB; grid bin %d: %.3f dB", worst, gridBin,
		10*math.Log10(psd[gridBin]/want))

	for h := gridBin; h < nb; h += gridBin {
		if dev := 10 * math.Log10(psd[h]/want); dev > 1 {
			t.Errorf("grid harmonic bin %d: %.2f dB peak", h, dev)
		}
	}
}

func TestVelvetNoiseInvalidInput(t *testing.T) {
	cases := []struct {
		name       string
		sampleRate float64
		density    float64
		amplitude  float64
		samples    int
		want       string
	}{
		{"zero density", 48000, 0, 1, 100, "density"},
		{"negative density", 48000, -1, 1, 100, "density"},
		{"NaN density", 48000, math.NaN(), 1, 100, "density"},
		{"Inf density", 48000, math.Inf(1), 1, 100, "density"},
		{"density above sample rate", 48000, 48001, 1, 100, "density"},
		{"negative samples", 48000, 1000, 1, -1, "samples"},
		{"zero samples", 48000, 1000, 1, 0, "samples"},
		{"NaN amplitude", 48000, 1000, math.NaN(), 100, "amplitude"},
		{"Inf amplitude", 48000, 1000, math.Inf(-1), 100, "amplitude"},
		{"negative amplitude", 48000, 1000, -1, 100, "amplitude"},
		// core.WithSampleRate ignores values <= 0 and NaN; +Inf passes it.
		{"Inf sample rate", math.Inf(1), 1000, 1, 100, "sample rate"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newVelvetGen(tc.sampleRate, 1)

			x, err := g.VelvetNoise(tc.density, tc.amplitude, tc.samples)
			if err == nil {
				t.Fatalf("VelvetNoise() = %d samples, want error", len(x))
			}

			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}

			if tc.want == "amplitude" {
				return // the sparse form has no amplitude
			}

			if _, err := g.VelvetNoisePulses(tc.density, tc.samples); err == nil {
				t.Fatal("VelvetNoisePulses() error = nil, want error")
			}
		})
	}

	// A zero-value Generator has sample rate 0, which no option can set.
	var zero Generator
	if _, err := zero.VelvetNoisePulses(1000, 100); err == nil || !strings.Contains(err.Error(), "sample rate") {
		t.Fatalf("zero-value Generator: error = %v, want sample rate error", err)
	}
}

func BenchmarkVelvetNoise(b *testing.B) {
	g := newVelvetGen(48000, 1)

	b.ReportAllocs()

	for b.Loop() {
		if _, err := g.VelvetNoise(2000, 1, 48000); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkVelvetNoisePulses(b *testing.B) {
	g := newVelvetGen(48000, 1)

	b.ReportAllocs()

	for b.Loop() {
		if _, err := g.VelvetNoisePulses(2000, 48000); err != nil {
			b.Fatal(err)
		}
	}
}
