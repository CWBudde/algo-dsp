package signal

import (
	"math"
	"strings"
	"testing"

	algofft "github.com/cwbudde/algo-fft"
)

func TestDarkVelvetNoiseDeterministic(t *testing.T) {
	a, err := newVelvetGen(48000, 7).DarkVelvetNoise(2000, 1, 24, 1, 4800)
	if err != nil {
		t.Fatalf("DarkVelvetNoise() error = %v", err)
	}

	b, err := newVelvetGen(48000, 7).DarkVelvetNoise(2000, 1, 24, 1, 4800)
	if err != nil {
		t.Fatalf("DarkVelvetNoise() error = %v", err)
	}

	for i := range a {
		if math.Float64bits(a[i]) != math.Float64bits(b[i]) {
			t.Fatalf("sample %d differs for equal seeds: %v != %v", i, a[i], b[i])
		}
	}

	c, err := newVelvetGen(48000, 8).DarkVelvetNoise(2000, 1, 24, 1, 4800)
	if err != nil {
		t.Fatalf("DarkVelvetNoise() error = %v", err)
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

// checkDarkVelvetStructure verifies the invariants of a dark-velvet-noise
// sequence: one pulse per complete grid period, each pulse [k, k+w) inside
// [round(m*Td), round((m+1)*Td)) and inside [0, samples), widths in
// [minWidth, maxWidth] and signs of exactly ±1.
func checkDarkVelvetStructure(t *testing.T, p DarkVelvetPulses, sampleRate, density float64, minWidth, maxWidth, samples int) {
	t.Helper()

	td := sampleRate / density
	wantCount := int(math.Floor(float64(samples) / td))

	if p.Length != samples {
		t.Fatalf("Length = %d, want %d", p.Length, samples)
	}

	if len(p.Positions) != wantCount || len(p.Signs) != wantCount || len(p.Widths) != wantCount {
		t.Fatalf("got %d positions, %d signs, %d widths, want %d each",
			len(p.Positions), len(p.Signs), len(p.Widths), wantCount)
	}

	for m, k := range p.Positions {
		w := p.Widths[m]
		if w < minWidth || w > maxWidth {
			t.Fatalf("pulse %d: width %d outside [%d,%d]", m, w, minWidth, maxWidth)
		}

		lo := int(math.Round(float64(m) * td))
		hi := int(math.Round(float64(m+1) * td))

		if k < lo || k+w > hi {
			t.Fatalf("pulse %d: [%d,%d) outside its period [%d,%d)", m, k, k+w, lo, hi)
		}

		if k < 0 || k+w > samples {
			t.Fatalf("pulse %d: [%d,%d) runs outside [0,%d)", m, k, k+w, samples)
		}

		if m > 0 && k < p.Positions[m-1]+p.Widths[m-1] {
			t.Fatalf("pulse %d at %d overlaps pulse %d ending at %d", m, k, m-1, p.Positions[m-1]+p.Widths[m-1])
		}

		if s := p.Signs[m]; s != 1 && s != -1 {
			t.Fatalf("pulse %d: sign %v, want ±1", m, s)
		}
	}
}

func TestDarkVelvetNoiseStructure(t *testing.T) {
	cases := []struct {
		name       string
		sampleRate float64
		density    float64
		minWidth   int
		maxWidth   int
		samples    int
	}{
		{"integer Td, full range", 48000, 2000, 1, 24, 48000},
		{"non-integer Td", 44100, 2000, 1, 22, 44100},
		{"non-integer Td, narrow range", 44100, 3000, 5, 14, 9999},
		{"fixed width", 48000, 1000, 10, 10, 4801},
		{"width equal to Td", 48000, 4000, 12, 12, 4800},
		{"short with partial period", 48000, 500, 1, 96, 1000},
		{"shorter than one period", 48000, 500, 1, 96, 50},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newVelvetGen(tc.sampleRate, 3)

			p, err := g.DarkVelvetNoisePulses(tc.density, tc.minWidth, tc.maxWidth, tc.samples)
			if err != nil {
				t.Fatalf("DarkVelvetNoisePulses() error = %v", err)
			}

			checkDarkVelvetStructure(t, p, tc.sampleRate, tc.density, tc.minWidth, tc.maxWidth, tc.samples)
		})
	}
}

// TestDarkVelvetNoiseExactFit covers lengths that hold a whole number of
// grid periods although count*Td exceeds the length by an ulp in float64.
// The last period must be counted, and its pulse, which may be as wide as
// the period, must still end inside the sequence.
func TestDarkVelvetNoiseExactFit(t *testing.T) {
	cases := []struct {
		name       string
		sampleRate float64
		density    float64
		samples    int
		want       int
		widest     int // the largest valid width
	}{
		// Td = 44100/43 is rounded up, so 43*Td > 44100 in float64.
		{"Td rounded up", 44100, 43, 44100, 43, 1025},
		{"one sample short", 44100, 43, 44099, 42, 1025},
		// The density 48000/49 is itself rounded, but Td is exactly 49.
		{"rounded density, integer Td", 48000, 48000.0 / 49, 49 * 1000, 1000, 49},
		// Td = 48000/(48000/31) rounds to 30.999999999999996: a width of 31
		// must still be accepted and fit its 31-sample periods.
		{"rounded density, Td just below 31", 48000, 48000.0 / 31, 31 * 1000, 1000, 31},
		// Td = 78.99999999999999, and 79*density > 48000 in float64 too.
		{"rounded density, Td just below 79", 48000, 48000.0 / 79, 79 * 1000, 1000, 79},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			widest := tc.widest
			g := newVelvetGen(tc.sampleRate, 1)

			// The power helpers accept exactly the widths the generator accepts.
			if _, err := g.DarkVelvetMeanPower(tc.density, 1, widest, 1); err != nil {
				t.Fatalf("DarkVelvetMeanPower(width %d) error = %v", widest, err)
			}

			if _, err := g.DarkVelvetPowerSpectrum(tc.density, 1, widest, 1); err != nil {
				t.Fatalf("DarkVelvetPowerSpectrum(width %d) error = %v", widest, err)
			}

			if _, err := g.DarkVelvetNoisePulses(tc.density, 1, widest+1, tc.samples); err == nil {
				t.Fatalf("DarkVelvetNoisePulses(width %d) error = nil, want error", widest+1)
			}

			for _, minWidth := range []int{1, widest} {
				for seed := range int64(50) {
					p, err := newVelvetGen(tc.sampleRate, seed).DarkVelvetNoisePulses(tc.density, minWidth, widest, tc.samples)
					if err != nil {
						t.Fatalf("DarkVelvetNoisePulses() error = %v", err)
					}

					if len(p.Positions) != tc.want || len(p.Signs) != tc.want || len(p.Widths) != tc.want {
						t.Fatalf("pulse count = %d/%d/%d, want %d",
							len(p.Positions), len(p.Signs), len(p.Widths), tc.want)
					}

					end := 0

					for m, k := range p.Positions {
						if k < end {
							t.Fatalf("seed %d: pulse %d at %d overlaps the pulse ending at %d", seed, m, k, end)
						}

						end = k + p.Widths[m]
					}

					if end > tc.samples {
						t.Fatalf("seed %d: last pulse ends at %d, outside [0,%d)", seed, end, tc.samples)
					}
				}
			}
		})
	}
}

func TestDarkVelvetNoiseDenseEqualsSparse(t *testing.T) {
	const (
		amp     = 0.25
		samples = 9999
	)

	g := newVelvetGen(44100, 5)

	p, err := g.DarkVelvetNoisePulses(1500, 2, 20, samples)
	if err != nil {
		t.Fatalf("DarkVelvetNoisePulses() error = %v", err)
	}

	x, err := g.DarkVelvetNoise(1500, 2, 20, amp, samples)
	if err != nil {
		t.Fatalf("DarkVelvetNoise() error = %v", err)
	}

	want := make([]float64, samples)

	for m, k := range p.Positions {
		for n := k; n < k+p.Widths[m]; n++ {
			want[n] = amp * p.Signs[m]
		}
	}

	if len(x) != samples {
		t.Fatalf("len = %d, want %d", len(x), samples)
	}

	for n := range x {
		if x[n] != want[n] {
			t.Fatalf("sample %d = %v, want %v", n, x[n], want[n])
		}
	}
}

func TestDarkVelvetNoiseUnitWidthIsVelvetNoise(t *testing.T) {
	// With minWidth = maxWidth = 1 no width random number is drawn, so the
	// sequence is bit-identical to original velvet noise with the same seed.
	for _, tc := range []struct {
		sampleRate, density float64
		samples             int
	}{
		{48000, 2000, 48000},
		{44100, 2000, 44100},
		{44100, 44100, 100},
	} {
		g := newVelvetGen(tc.sampleRate, 11)

		ovn, err := g.VelvetNoisePulses(tc.density, tc.samples)
		if err != nil {
			t.Fatalf("VelvetNoisePulses() error = %v", err)
		}

		dvn, err := g.DarkVelvetNoisePulses(tc.density, 1, 1, tc.samples)
		if err != nil {
			t.Fatalf("DarkVelvetNoisePulses() error = %v", err)
		}

		if len(dvn.Positions) != len(ovn.Positions) {
			t.Fatalf("%d pulses, want %d", len(dvn.Positions), len(ovn.Positions))
		}

		for m := range ovn.Positions {
			if dvn.Positions[m] != ovn.Positions[m] || dvn.Signs[m] != ovn.Signs[m] || dvn.Widths[m] != 1 {
				t.Fatalf("pulse %d: (%d,%v,w=%d), want (%d,%v,w=1)",
					m, dvn.Positions[m], dvn.Signs[m], dvn.Widths[m], ovn.Positions[m], ovn.Signs[m])
			}
		}

		a := ovn.Dense(0.5)
		b := dvn.Dense(0.5)

		for n := range a {
			if math.Float64bits(a[n]) != math.Float64bits(b[n]) {
				t.Fatalf("dense sample %d: %v, want %v", n, b[n], a[n])
			}
		}
	}
}

func TestDarkVelvetNoiseWidthDistribution(t *testing.T) {
	// Eq. (8): w = round(r1*(wmax-wmin) + wmin). For wmin = 1, wmax = 24 the
	// end widths 1 and 24 collect half an interval each (prob 0.5/23), the
	// inner widths a full one (1/23). 200000 pulses, chi-square over 24 bins.
	const (
		minWidth = 1
		maxWidth = 24
		pulses   = 200000
	)

	p, err := newVelvetGen(48000, 2).DarkVelvetNoisePulses(2000, minWidth, maxWidth, 24*pulses)
	if err != nil {
		t.Fatalf("DarkVelvetNoisePulses() error = %v", err)
	}

	counts := make([]int, maxWidth-minWidth+1)

	for _, w := range p.Widths {
		counts[w-minWidth]++
	}

	n := float64(len(p.Widths))
	chi2 := 0.0

	for i, c := range counts {
		if c == 0 {
			t.Fatalf("width %d never drawn", i+minWidth)
		}

		e := n * darkVelvetWidthProb(minWidth, maxWidth, i+minWidth)
		chi2 += (float64(c) - e) * (float64(c) - e) / e
	}

	t.Logf("width chi-square = %.2f (23 dof); end-bin shares %.5f %.5f, inner %.5f",
		chi2, float64(counts[0])/n, float64(counts[len(counts)-1])/n, float64(counts[10])/n)

	// Critical value of chi-square with 23 degrees of freedom at p = 0.001.
	if chi2 > 49.73 {
		t.Fatalf("chi-square = %.2f exceeds 49.73 (23 dof, p=0.001)", chi2)
	}
}

func TestDarkVelvetWidthProb(t *testing.T) {
	if got := darkVelvetWidthProb(7, 7, 7); got != 1 {
		t.Fatalf("prob(7..7, 7) = %v, want 1", got)
	}

	for i, want := range []float64{0.25, 0.5, 0.25} {
		if got := darkVelvetWidthProb(3, 5, 3+i); math.Abs(got-want) > 1e-15 {
			t.Fatalf("prob(3..5, %d) = %v, want %v", 3+i, got, want)
		}
	}

	sum := 0.0
	for w := 1; w <= 24; w++ {
		sum += darkVelvetWidthProb(1, 24, w)
	}

	if math.Abs(sum-1) > 1e-14 {
		t.Fatalf("prob(1..24) sums to %v, want 1", sum)
	}
}

func TestDarkVelvetNoiseSignBalance(t *testing.T) {
	// 100000 pulses: the standard deviation of the positive share is
	// 0.5/sqrt(1e5) = 0.0016; the tolerance is 0.01 (~6 sigma).
	p, err := newVelvetGen(48000, 1).DarkVelvetNoisePulses(2000, 1, 24, 50*48000)
	if err != nil {
		t.Fatalf("DarkVelvetNoisePulses() error = %v", err)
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

func TestDarkVelvetNoiseMeanPower(t *testing.T) {
	// The energy is exactly amplitude^2 * sum(w(m)); per sample its mean is
	// amplitude^2 * E[w] / Td with E[w] = (wmin+wmax)/2. 50 s at 2000/s:
	// 100000 pulses, relative standard deviation of the mean width about
	// 0.2 %, tolerance 1 %.
	const (
		sampleRate = 44100.0
		density    = 2000.0
		amp        = 0.5
		minWidth   = 3
		maxWidth   = 20
	)

	samples := 50 * 44100
	g := newVelvetGen(sampleRate, 6)

	p, err := g.DarkVelvetNoisePulses(density, minWidth, maxWidth, samples)
	if err != nil {
		t.Fatalf("DarkVelvetNoisePulses() error = %v", err)
	}

	x := p.Dense(amp)
	energy, widths := 0.0, 0

	for _, v := range x {
		energy += v * v
	}

	for _, w := range p.Widths {
		widths += w
	}

	if want := amp * amp * float64(widths); math.Abs(energy-want) > 1e-9*want {
		t.Fatalf("energy = %v, want amp^2*sum(w) = %v", energy, want)
	}

	got := energy / float64(samples)

	want, err := g.DarkVelvetMeanPower(density, minWidth, maxWidth, amp)
	if err != nil {
		t.Fatalf("DarkVelvetMeanPower() error = %v", err)
	}

	if formula := amp * amp * (minWidth + maxWidth) / 2 * density / sampleRate; math.Abs(want-formula) > 1e-15 {
		t.Fatalf("DarkVelvetMeanPower = %v, want %v", want, formula)
	}

	t.Logf("mean power %.6f, formula %.6f (%.3f %%)", got, want, 100*(got/want-1))

	if math.Abs(got/want-1) > 0.01 {
		t.Fatalf("mean power = %v, want %v ± 1 %%", got, want)
	}
}

// averagedPeriodogram returns the mean of rectangular-window periodograms
// |X(k)|^2 / nfft over consecutive segments of x, bins 0..nfft/2.
func averagedPeriodogram(t *testing.T, x []float64, nfft int) []float64 {
	t.Helper()

	plan, err := algofft.NewPlanReal64(nfft)
	if err != nil {
		t.Fatalf("NewPlanReal64(%d): %v", nfft, err)
	}

	spec := make([]complex128, nfft/2+1)
	psd := make([]float64, nfft/2+1)
	segments := len(x) / nfft

	for s := range segments {
		if err := plan.Forward(spec, x[s*nfft:(s+1)*nfft]); err != nil {
			t.Fatalf("forward FFT: %v", err)
		}

		for b, c := range spec {
			psd[b] += (real(c)*real(c) + imag(c)*imag(c)) / float64(nfft)
		}
	}

	for b := range psd {
		psd[b] /= float64(segments)
	}

	return psd
}

func TestDarkVelvetNoiseSpectrum(t *testing.T) {
	// The setting of the paper's Fig. 3: fs = 48 kHz, density 2000 (Td = 24),
	// widths 1..24. 2000 periodograms of 1024 samples: each bin has a relative
	// standard deviation of about 2.2 % (0.1 dB).
	const (
		sampleRate = 48000.0
		density    = 2000.0
		minWidth   = 1
		maxWidth   = 24
		nfft       = 1024
		segments   = 2000
	)

	g := newVelvetGen(sampleRate, 9)

	dvn, err := g.DarkVelvetNoise(density, minWidth, maxWidth, 1, nfft*segments)
	if err != nil {
		t.Fatalf("DarkVelvetNoise() error = %v", err)
	}

	g.SetSeed(10)

	ovn, err := g.VelvetNoise(density, 1, nfft*segments)
	if err != nil {
		t.Fatalf("VelvetNoise() error = %v", err)
	}

	pd := averagedPeriodogram(t, dvn, nfft)
	po := averagedPeriodogram(t, ovn, nfft)

	freqs := []float64{125, 250, 500, 1000, 2000, 4000, 8000, 16000}
	levels := make([]float64, len(freqs)) // DVN relative to OVN in dB

	for i, f := range freqs {
		b := int(math.Round(f * nfft / sampleRate))
		omega := 2 * math.Pi * float64(b) / nfft

		// Plain velvet noise is flat at density/fs (Välimäki et al. 2017).
		if dev := 10 * math.Log10(po[b]/(density/sampleRate)); math.Abs(dev) > 0.5 {
			t.Errorf("%5.0f Hz: velvet noise %.2f dB from flat, want ±0.5 dB", f, dev)
		}

		// Exact expected power spectrum, tolerance 0.5 dB.
		want, err := g.DarkVelvetPowerSpectrum(density, minWidth, maxWidth, omega)
		if err != nil {
			t.Fatalf("DarkVelvetPowerSpectrum() error = %v", err)
		}

		devExact := 10 * math.Log10(pd[b]/want)
		if math.Abs(devExact) > 0.5 {
			t.Errorf("%5.0f Hz: DVN %.2f dB from expected power spectrum, want ±0.5 dB", f, devExact)
		}

		// The paper's eq. (12): DVN relative to OVN is the mean pulse
		// magnitude. Eq. (12) averages magnitudes, not powers, so it lies
		// 0.7..1.8 dB below the power average here; tolerance 2.5 dB.
		mag, err := DarkVelvetMeanPulseMagnitude(minWidth, maxWidth, omega)
		if err != nil {
			t.Fatalf("DarkVelvetMeanPulseMagnitude() error = %v", err)
		}

		levels[i] = 10 * math.Log10(pd[b]/po[b])
		devPaper := levels[i] - 20*math.Log10(mag)

		t.Logf("%5.0f Hz: DVN/OVN %6.2f dB, eq.(12) %6.2f dB (diff %+.2f), exact diff %+.2f",
			f, levels[i], 20*math.Log10(mag), devPaper, devExact)

		if devPaper < -0.5 || devPaper > 2.5 {
			t.Errorf("%5.0f Hz: DVN/OVN differs from eq. (12) by %+.2f dB, want within [-0.5, +2.5] dB", f, devPaper)
		}
	}

	// Lowpass: monotonic fall above 500 Hz and about 6 dB/octave
	// (paper §3.2) from 2 kHz to 8 kHz; tolerance ±1.5 dB per octave.
	for i := 3; i < len(freqs); i++ {
		if levels[i] >= levels[i-1] {
			t.Errorf("level at %.0f Hz (%.2f dB) not below %.0f Hz (%.2f dB)", freqs[i], levels[i], freqs[i-1], levels[i-1])
		}
	}

	for i := 5; i <= 6; i++ {
		slope := levels[i] - levels[i-1]
		if slope < -7.5 || slope > -4.5 {
			t.Errorf("slope %.0f->%.0f Hz = %.2f dB/octave, want -6 ± 1.5", freqs[i-1], freqs[i], slope)
		}
	}
}

func TestDarkVelvetMeanPulseMagnitude(t *testing.T) {
	// Single width w: |sin(w*omega/2)/sin(omega/2)|, w at DC.
	got, err := DarkVelvetMeanPulseMagnitude(4, 4, 0)
	if err != nil || got != 4 {
		t.Fatalf("DC magnitude = %v, %v; want 4", got, err)
	}

	got, err = DarkVelvetMeanPulseMagnitude(4, 4, math.Pi/2)
	if err != nil || math.Abs(got) > 1e-12 {
		t.Fatalf("magnitude at the null = %v, %v; want 0", got, err)
	}

	// Widths 1..3 with eq. (8) probabilities 1/4, 1/2, 1/4 at omega = pi:
	// |W1| = 1, |W2| = 0, |W3| = 1, mean 0.5.
	got, err = DarkVelvetMeanPulseMagnitude(1, 3, math.Pi)
	if err != nil || math.Abs(got-0.5) > 1e-12 {
		t.Fatalf("magnitude(1..3, pi) = %v, %v; want 0.5", got, err)
	}

	// Width 1 is flat (original velvet noise).
	for _, omega := range []float64{0, 0.3, 1, math.Pi, 2 * math.Pi} {
		got, err = DarkVelvetMeanPulseMagnitude(1, 1, omega)
		if err != nil || math.Abs(got-1) > 1e-12 {
			t.Fatalf("magnitude(1,1,%v) = %v, %v; want 1", omega, got, err)
		}
	}
}

// TestDarkVelvetMeanPulseMagnitudeWideNull covers pulses so wide that a
// spectral null lies at a frequency where sin(omega/2) is tiny: the limit
// |W_w| = w holds only where w*omega is small too, not merely sin(omega/2).
func TestDarkVelvetMeanPulseMagnitudeWideNull(t *testing.T) {
	const w = 1e13

	// First spectral null of a width-w pulse.
	got, err := DarkVelvetMeanPulseMagnitude(w, w, 2*math.Pi/w)
	if err != nil || got > 1e-2 {
		t.Fatalf("magnitude(w=1e13) at its first null = %v, %v; want about 0", got, err)
	}

	// Half way to the null: |sin(pi/2)/sin(pi/(2w))| = 2w/pi.
	got, err = DarkVelvetMeanPulseMagnitude(w, w, math.Pi/w)
	if want := 2 * w / math.Pi; err != nil || math.Abs(got/want-1) > 1e-9 {
		t.Fatalf("magnitude(w=1e13, pi/w) = %v, %v; want %v", got, err, want)
	}

	// The power spectrum shares the pulse magnitude: Td = 1e13 at fs = 48000.
	g := newVelvetGen(48000, 1)

	ps, err := g.DarkVelvetPowerSpectrum(48000/w, w, w, 2*math.Pi/w)
	if err != nil || ps > 1e-6 {
		t.Fatalf("power spectrum(w=1e13) at its first null = %v, %v; want about 0", ps, err)
	}

	// Ordinary widths and frequencies, including the limit w at multiples of
	// 2*pi and at a subnormal frequency.
	for _, tc := range []struct {
		width int
		omega float64
		want  float64
	}{
		{4, 0.3, math.Abs(math.Sin(4*0.3/2) / math.Sin(0.3/2))},
		{24, 2.5, math.Abs(math.Sin(24*2.5/2) / math.Sin(2.5/2))},
		{7, 1e-9, 7},
		{5, 6 * math.Pi, 5},
		{5, -4 * math.Pi, 5},
		{9, 5e-324, 9},
		{1 << 40, 0, 1 << 40},
	} {
		got, err := DarkVelvetMeanPulseMagnitude(tc.width, tc.width, tc.omega)
		if err != nil || math.Abs(got-tc.want) > 1e-12*tc.want {
			t.Errorf("magnitude(w=%d, %v) = %v, %v; want %v", tc.width, tc.omega, got, err, tc.want)
		}
	}
}

// TestDarkVelvetSpectrumValues pins the spectral helpers to values computed
// with an explicit eq. (8) probability table, and checks that they evaluate
// wide width ranges without allocating.
func TestDarkVelvetSpectrumValues(t *testing.T) {
	g := newVelvetGen(48000, 1)

	for _, tc := range []struct {
		minWidth, maxWidth int
		omega              float64
		magnitude, power   float64
	}{
		{1, 24, 0.3, 4.0524340386715556, 0.86605649292517084},
		{1, 24, 2.5, 0.67278957532095518, 0.02328438964803722},
		{3, 20, 1, 1.292461651210044, 0.086872904187934544},
		{5, 5, 0.7, 2.8696186603694587, 0.34311296899752525},
		{1, 2, 1.1, 1.3525245220595057, 0.08139983839273239},
	} {
		mag, err := DarkVelvetMeanPulseMagnitude(tc.minWidth, tc.maxWidth, tc.omega)
		if err != nil || math.Abs(mag-tc.magnitude) > 1e-14*tc.magnitude {
			t.Errorf("magnitude(%d..%d, %v) = %v, %v; want %v", tc.minWidth, tc.maxWidth, tc.omega, mag, err, tc.magnitude)
		}

		ps, err := g.DarkVelvetPowerSpectrum(2000, tc.minWidth, tc.maxWidth, tc.omega)
		if err != nil || math.Abs(ps-tc.power) > 1e-14*tc.power {
			t.Errorf("power spectrum(%d..%d, %v) = %v, %v; want %v", tc.minWidth, tc.maxWidth, tc.omega, ps, err, tc.power)
		}
	}

	// Widths 1..48000 (density 1 at fs = 48000, Td = 48000).
	if n := testing.AllocsPerRun(10, func() { _, _ = DarkVelvetMeanPulseMagnitude(1, 48000, 1) }); n != 0 {
		t.Errorf("DarkVelvetMeanPulseMagnitude(1..48000) allocates %v times per call, want 0", n)
	}

	if n := testing.AllocsPerRun(10, func() { _, _ = g.DarkVelvetPowerSpectrum(1, 1, 48000, 1) }); n != 0 {
		t.Errorf("DarkVelvetPowerSpectrum(1..48000) allocates %v times per call, want 0", n)
	}
}

// TestDarkVelvetMeanPowerLargeAmplitude covers amplitudes whose square
// overflows on its own although the mean power is finite.
func TestDarkVelvetMeanPowerLargeAmplitude(t *testing.T) {
	g := newVelvetGen(48000, 1)

	for _, tc := range []struct {
		minWidth, maxWidth int
		amplitude, want    float64
	}{
		{24, 24, 1e154, 1e308},         // duty cycle 1
		{12, 12, 1.3e154, 0.845e308},   // amplitude^2 = 1.69e308, duty cycle 0.5
		{1, 23, 1.5e154, 2.25e308 / 2}, // amplitude^2 overflows, duty cycle 0.5
	} {
		got, err := g.DarkVelvetMeanPower(2000, tc.minWidth, tc.maxWidth, tc.amplitude)
		if err != nil || math.Abs(got/tc.want-1) > 1e-14 {
			t.Errorf("DarkVelvetMeanPower(%d..%d, %g) = %v, %v; want %v", tc.minWidth, tc.maxWidth, tc.amplitude, got, err, tc.want)
		}
	}
}

func TestDarkVelvetNoiseInvalidInput(t *testing.T) {
	cases := []struct {
		name       string
		sampleRate float64
		density    float64
		minWidth   int
		maxWidth   int
		amplitude  float64
		samples    int
		want       string
	}{
		{"zero density", 48000, 0, 1, 1, 1, 100, "density"},
		{"NaN density", 48000, math.NaN(), 1, 1, 1, 100, "density"},
		{"density above sample rate", 48000, 48001, 1, 1, 1, 100, "density"},
		{"zero samples", 48000, 1000, 1, 1, 1, 0, "samples"},
		{"zero min width", 48000, 1000, 0, 10, 1, 100, "width"},
		{"min above max", 48000, 1000, 5, 4, 1, 100, "width"},
		{"max above Td", 48000, 2000, 1, 25, 1, 100, "width"},
		{"max above non-integer Td", 44100, 2000, 1, 23, 1, 100, "width"},
		{"NaN amplitude", 48000, 1000, 1, 1, math.NaN(), 100, "amplitude"},
		{"negative amplitude", 48000, 1000, 1, 1, -1, 100, "amplitude"},
		{"Inf sample rate", math.Inf(1), 1000, 1, 1, 1, 100, "sample rate"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newVelvetGen(tc.sampleRate, 1)

			x, err := g.DarkVelvetNoise(tc.density, tc.minWidth, tc.maxWidth, tc.amplitude, tc.samples)
			if err == nil {
				t.Fatalf("DarkVelvetNoise() = %d samples, want error", len(x))
			}

			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}

			if _, err := g.DarkVelvetMeanPower(tc.density, tc.minWidth, tc.maxWidth, tc.amplitude); err == nil && tc.want != "samples" {
				t.Fatal("DarkVelvetMeanPower() error = nil, want error")
			}

			if tc.want == "amplitude" {
				return // the sparse form has no amplitude
			}

			if _, err := g.DarkVelvetNoisePulses(tc.density, tc.minWidth, tc.maxWidth, tc.samples); err == nil {
				t.Fatal("DarkVelvetNoisePulses() error = nil, want error")
			}

			if tc.want == "samples" {
				return // the spectrum has no length
			}

			if _, err := g.DarkVelvetPowerSpectrum(tc.density, tc.minWidth, tc.maxWidth, 1); err == nil {
				t.Fatal("DarkVelvetPowerSpectrum() error = nil, want error")
			}
		})
	}

	var zero Generator
	if _, err := zero.DarkVelvetNoisePulses(1000, 1, 1, 100); err == nil || !strings.Contains(err.Error(), "sample rate") {
		t.Fatalf("zero-value Generator: error = %v, want sample rate error", err)
	}

	for _, tc := range []struct {
		minWidth, maxWidth int
		omega              float64
	}{
		{0, 3, 1},
		{4, 3, 1},
		{1, 3, math.NaN()},
		{1, 3, math.Inf(1)},
	} {
		if _, err := DarkVelvetMeanPulseMagnitude(tc.minWidth, tc.maxWidth, tc.omega); err == nil {
			t.Errorf("DarkVelvetMeanPulseMagnitude(%d, %d, %v) error = nil, want error", tc.minWidth, tc.maxWidth, tc.omega)
		}
	}

	if _, err := newVelvetGen(48000, 1).DarkVelvetPowerSpectrum(2000, 1, 24, math.NaN()); err == nil {
		t.Error("DarkVelvetPowerSpectrum(NaN omega) error = nil, want error")
	}
}

func BenchmarkDarkVelvetNoise(b *testing.B) {
	g := newVelvetGen(48000, 1)

	b.ReportAllocs()

	for b.Loop() {
		if _, err := g.DarkVelvetNoise(2000, 1, 24, 1, 48000); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDarkVelvetNoisePulses(b *testing.B) {
	g := newVelvetGen(48000, 1)

	b.ReportAllocs()

	for b.Loop() {
		if _, err := g.DarkVelvetNoisePulses(2000, 1, 24, 48000); err != nil {
			b.Fatal(err)
		}
	}
}
