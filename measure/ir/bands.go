package ir

import (
	"errors"

	"github.com/cwbudde/algo-dsp/dsp/filter/bank"
)

// Errors returned by band-wise analysis.
var (
	ErrNoBands            = errors.New("ir: filter bank is nil or has no bands")
	ErrSampleRateMismatch = errors.New("ir: filter bank sample rate differs from analyzer sample rate")
)

// BandMetrics holds the analysis of one frequency band of an impulse
// response.
type BandMetrics struct {
	CenterFreq float64 // band centre frequency in Hz
	LowCutoff  float64 // lower band edge in Hz
	HighCutoff float64 // upper band edge in Hz

	// Metrics is [Analyzer.Analyze] applied to the band-filtered IR.
	Metrics Metrics
	// Decay holds the noise-compensated decay times of the band-filtered IR
	// ([Analyzer.CompensatedDecayTimes]); zero when DecayErr is set.
	Decay DecayTimes
	// Lundeby is the noise and crossover estimate for this band, relative
	// to Decay.PeakIndex.
	Lundeby LundebyResult
	// DecayErr is the error of the compensated analysis in this band (for
	// example [ErrNoDecay] in a band without energy). It does not fail the
	// other bands.
	DecayErr error
}

// AnalyzeBands filters the impulse response through every band of b and
// analyses each band signal: the plain [Metrics] of [Analyzer.Analyze] and
// the noise-compensated decay times of [Analyzer.CompensatedDecayTimes]
// (configured by opts). Results are ordered like b.Bands(), low to high.
//
// Use [bank.Octave] for octave or fractional-octave bands per IEC 61260, for
// example bank.Octave(1, fs) or bank.Octave(3, fs, bank.WithFrequencyRange(100, 5000)).
// The bank's sample rate must equal the analyzer's. AnalyzeBands resets the
// bank's filter state before each band and before returning, so a bank must
// not be shared with concurrent users while this runs.
//
// Filter delay and ringing: each band is filtered once, forward in time,
// with the bank's causal IIR (Butterworth LP+HP) filters, and nothing is done
// to undo their group delay or ringing. Because every per-band analysis
// starts at the band signal's own peak, the constant part of the filter delay
// does not bias the decay times. The filter's ringing, however, is convolved
// with the band decay: its own decay (faster for wider and higher bands,
// slower for narrow low-frequency bands and higher filter orders) adds to the
// measured decay and its build-up rounds the start of the curve. Decay times
// that are not clearly longer than the filter's own decay — short EDT and
// T20 in low or fractional-octave bands — are biased upward, and EDT is the
// most affected because it is taken right after the peak. Time-reversed
// filtering is a known remedy and is not implemented here.
//
// The signal ends abruptly at len(ir): the filter ringing past the end is not
// included.
func (a *Analyzer) AnalyzeBands(ir []float64, b *bank.Bank, opts ...DecayOption) ([]BandMetrics, error) {
	if len(ir) == 0 {
		return nil, ErrEmptyIR
	}

	if a.SampleRate <= 0 {
		return nil, ErrInvalidSampleRate
	}

	if b == nil || b.NumBands() == 0 {
		return nil, ErrNoBands
	}

	if b.SampleRate() != a.SampleRate {
		return nil, ErrSampleRateMismatch
	}

	cfg := applyDecayOptions(opts)

	// One band at a time through one reused buffer, so the workspace is
	// proportional to len(ir), not to len(ir) times the number of bands. The
	// filtering is that of b.ProcessBlock (LP, then HP, from a reset state).
	b.Reset()
	defer b.Reset()

	bands := b.Bands()
	result := make([]BandMetrics, len(bands))
	sig := make([]float64, len(ir))

	for i, band := range bands {
		copy(sig, ir)
		band.LP.ProcessBlock(sig)
		band.HP.ProcessBlock(sig)

		m, err := a.Analyze(sig)
		if err != nil {
			return nil, err
		}

		bm := BandMetrics{
			CenterFreq: band.CenterFreq,
			LowCutoff:  band.LowCutoff,
			HighCutoff: band.HighCutoff,
			Metrics:    m,
		}

		peak := a.findPeak(sig)

		res, err := a.lundeby(sig[peak:], cfg)
		if err != nil {
			bm.DecayErr = err
		} else {
			bm.Decay = a.decayTimes(a.compensatedCurve(sig[peak:], res, cfg.subtractNoise), res, peak)
			bm.Lundeby = res
		}

		result[i] = bm
	}

	return result, nil
}
