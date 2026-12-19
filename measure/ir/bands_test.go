package ir

import (
	"errors"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/bank"
)

// makeBandDecay builds an IR whose decay time depends on frequency: for each
// (centre, T60) pair, Gaussian noise is filtered to one octave around the
// centre and multiplied by its own exponential envelope; the bands are summed.
// The centres are two octaves apart so that the analysis bands overlap only
// through the filter skirts.
func makeBandDecay(fs, durationSec float64, centers, t60s []float64, seed uint64) []float64 {
	n := int(fs * durationSec)
	rng := rand.New(rand.NewPCG(seed, seed^0xabcdef))
	synth := bank.Custom(centers, 1, fs)
	out := make([]float64, n)

	for b, band := range synth.Bands() {
		noise := make([]float64, n)
		for i := range noise {
			noise[i] = rng.NormFloat64()
		}

		band.LP.ProcessBlock(noise)
		band.HP.ProcessBlock(noise)

		k := 3 * math.Ln10 / t60s[b]
		for i := range out {
			out[i] += noise[i] * math.Exp(-k*float64(i)/fs)
		}
	}

	return out
}

// Criterion (d): band-wise analysis returns per-band decay times in the right
// order and close to the constructed values.
func TestAnalyzeBandsPerBandDecay(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	centers := []float64{250, 1000, 4000}
	t60s := []float64{1.2, 0.8, 0.4}
	h := makeBandDecay(fs, 2.0, centers, t60s, 5)

	b := bank.Octave(1, fs, bank.WithFrequencyRange(200, 5000))
	a := NewAnalyzer(fs)

	res, err := a.AnalyzeBands(h, b)
	if err != nil {
		t.Fatal(err)
	}

	if len(res) != b.NumBands() {
		t.Fatalf("got %d bands, want %d", len(res), b.NumBands())
	}

	got := make([]BandMetrics, len(centers))

	for i, c := range centers {
		best := -1

		for j, r := range res {
			if best < 0 || math.Abs(math.Log(r.CenterFreq/c)) < math.Abs(math.Log(res[best].CenterFreq/c)) {
				best = j
			}
		}

		got[i] = res[best]

		r := res[best]
		if r.DecayErr != nil {
			t.Fatalf("%.0f Hz: DecayErr = %v", r.CenterFreq, r.DecayErr)
		}

		// Tolerance 10 %: the band filters are 4th-order Butterworth
		// skirts, so ~-30 dB of the neighbouring (slower) band leaks into
		// each analysis band, and the filter's own ringing adds to the
		// shortest decay. Both bias T20 upward by a few percent.
		for _, v := range []struct {
			name string
			val  float64
		}{
			{"Metrics.T20", r.Metrics.T20},
			{"Metrics.RT60", r.Metrics.RT60},
			{"Decay.T20", r.Decay.T20},
		} {
			if rel := math.Abs(v.val-t60s[i]) / t60s[i]; rel > 0.10 {
				t.Errorf("%.0f Hz: %s = %.4f s, want %.2f ± 10 %%", r.CenterFreq, v.name, v.val, t60s[i])
			}
		}

		if r.LowCutoff >= r.CenterFreq || r.HighCutoff <= r.CenterFreq {
			t.Errorf("%.0f Hz: cutoffs %.1f/%.1f do not bracket the centre", r.CenterFreq, r.LowCutoff, r.HighCutoff)
		}

		t.Logf("%.0f Hz: T20=%.4f RT60=%.4f EDT=%.4f comp T20=%.4f (want %.2f)",
			r.CenterFreq, r.Metrics.T20, r.Metrics.RT60, r.Metrics.EDT, r.Decay.T20, t60s[i])
	}

	if got[0].Metrics.T20 <= got[1].Metrics.T20 || got[1].Metrics.T20 <= got[2].Metrics.T20 {
		t.Errorf("T20 ordering wrong: %.3f, %.3f, %.3f", got[0].Metrics.T20, got[1].Metrics.T20, got[2].Metrics.T20)
	}

	// The bank is left reset: a second run gives identical results.
	res2, err := a.AnalyzeBands(h, b)
	if err != nil {
		t.Fatal(err)
	}

	for i := range res {
		if res[i].Metrics != res2[i].Metrics {
			t.Errorf("band %d: second run differs", i)
		}
	}
}

// AnalyzeBands must give exactly the results of filtering the whole IR with
// the bank's ProcessBlock and analysing each band output with the public
// functions, whatever the order in which it filters internally.
func TestAnalyzeBandsMatchesPerBandAnalysis(t *testing.T) {
	t.Parallel()

	const fs = 48000.0

	h := makeBandDecay(fs, 2.0, []float64{250, 1000, 4000}, []float64{1.2, 0.8, 0.4}, 5)
	b := bank.Octave(1, fs, bank.WithFrequencyRange(200, 5000))
	a := NewAnalyzer(fs)

	got, err := a.AnalyzeBands(h, b)
	if err != nil {
		t.Fatal(err)
	}

	b.Reset()
	outputs := b.ProcessBlock(h)
	b.Reset()

	if len(got) != len(outputs) {
		t.Fatalf("got %d bands, want %d", len(got), len(outputs))
	}

	for i, sig := range outputs {
		m, err := a.Analyze(sig)
		if err != nil {
			t.Fatal(err)
		}

		decay, lundeby, decayErr := a.CompensatedDecayTimes(sig)
		if decayErr != nil {
			decay, lundeby = DecayTimes{}, LundebyResult{}
		}

		if got[i].Metrics != m || got[i].Decay != decay || got[i].Lundeby != lundeby || !errors.Is(got[i].DecayErr, decayErr) {
			t.Errorf("band %d: AnalyzeBands = %+v, want Metrics %+v Decay %+v Lundeby %+v DecayErr %v",
				i, got[i], m, decay, lundeby, decayErr)
		}
	}
}

func TestAnalyzeBandsErrors(t *testing.T) {
	t.Parallel()

	a := NewAnalyzer(48000)
	b := bank.Octave(1, 48000)

	if _, err := a.AnalyzeBands(nil, b); !errors.Is(err, ErrEmptyIR) {
		t.Errorf("nil IR: %v", err)
	}

	if _, err := (&Analyzer{}).AnalyzeBands([]float64{1}, b); !errors.Is(err, ErrInvalidSampleRate) {
		t.Errorf("fs=0: %v", err)
	}

	if _, err := a.AnalyzeBands([]float64{1}, nil); !errors.Is(err, ErrNoBands) {
		t.Errorf("nil bank: %v", err)
	}

	if _, err := a.AnalyzeBands([]float64{1}, bank.Octave(1, 48000, bank.WithFrequencyRange(30000, 40000))); !errors.Is(err, ErrNoBands) {
		t.Errorf("empty bank: %v", err)
	}

	if _, err := a.AnalyzeBands([]float64{1}, bank.Octave(1, 44100)); !errors.Is(err, ErrSampleRateMismatch) {
		t.Errorf("fs mismatch: %v", err)
	}

	// A band without decay reports its Lundeby failure per band, not for
	// the whole call.
	res, err := a.AnalyzeBands([]float64{1, 0, 0, 0}, bank.Octave(1, 48000, bank.WithFrequencyRange(900, 1100)))
	if err != nil {
		t.Fatal(err)
	}

	if len(res) != 1 || res[0].DecayErr == nil {
		t.Errorf("expected one band with DecayErr set, got %+v", res)
	}

	// Stationary noise has no decay in any band.
	rng := rand.New(rand.NewPCG(9, 9))

	noise := make([]float64, 48000)
	for i := range noise {
		noise[i] = rng.NormFloat64()
	}

	res, err = a.AnalyzeBands(noise, bank.Octave(1, 48000, bank.WithFrequencyRange(200, 5000)))
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range res {
		if !errors.Is(r.DecayErr, ErrNoDecay) {
			t.Errorf("noise, %.0f Hz: DecayErr = %v, want ErrNoDecay", r.CenterFreq, r.DecayErr)
		}
	}
}
