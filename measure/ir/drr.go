package ir

import "math"

// DefaultDRRWindowMs is the default half-width in milliseconds of the
// direct-sound window used by [Analyzer.DRR]. There is no standard window;
// ±2.5 ms around the peak is one convention in use. It holds the direct sound
// of a band-limited or slightly dispersed source but, in most rooms, not the
// first reflection. Results are comparable only for equal windows.
const DefaultDRRWindowMs = 2.5

// DRR computes the direct-to-reverberant ratio in dB:
//
//	DRR = 10·log10( Σ_{|n−p| ≤ w} h²[n] / Σ_{n > p+w} h²[n] )
//
// where p is the index of the absolute peak (taken as the direct sound) and
// w = round(windowMs·SampleRate/1000) samples. The direct part is the
// symmetric window [p−w, p+w]; the reverberant part is everything after it.
// Samples before p−w (pre-delay, pre-ringing, noise ahead of the onset) are
// ignored. Any reflection arriving within windowMs of the peak counts as
// direct sound, and any noise floor after the window counts as reverberant
// energy: on a noisy IR the result is biased low; no noise compensation is
// applied. Use [DefaultDRRWindowMs] when there is no reason to choose
// otherwise.
//
// Returns +Inf when there is no energy after the window, [ErrInvalidTime] for
// a non-positive or NaN window, and [ErrNoEnergy] for an all-zero IR.
func (a *Analyzer) DRR(ir []float64, windowMs float64) (float64, error) {
	if len(ir) == 0 {
		return 0, ErrEmptyIR
	}

	if a.SampleRate <= 0 {
		return 0, ErrInvalidSampleRate
	}

	if !(windowMs > 0) || math.IsInf(windowMs, 1) {
		return 0, ErrInvalidTime
	}

	peak := a.findPeak(ir)
	if ir[peak] == 0 {
		return 0, ErrNoEnergy
	}

	// Clamped to len(ir) before the int conversion: a window covering the
	// whole IR gives +Inf below, however large it is.
	w := secondsToSamples(windowMs*1e-3, a.SampleRate, len(ir))
	lo := max(0, peak-w)
	hi := min(len(ir), peak+w+1)

	var direct, reverberant float64

	for _, v := range ir[lo:hi] {
		direct += v * v
	}

	for _, v := range ir[hi:] {
		reverberant += v * v
	}

	if reverberant == 0 {
		return math.Inf(1), nil
	}

	return 10 * math.Log10(direct/reverberant), nil
}
