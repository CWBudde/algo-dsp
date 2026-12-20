// Package ir provides impulse response analysis metrics for room acoustics
// and system characterization.
//
// The package implements standard ISO 3382 room acoustic parameters
// derived from the Schroeder backward integration of squared impulse responses
// (Schroeder, 1965, "New method of measuring reverberation time", JASA 37):
//
//   - RT60: Reverberation time (time for -60 dB decay)
//   - EDT: Early Decay Time (extrapolated from 0 to -10 dB)
//   - T20, T30: Reverberation time from -5 to -25 dB and -5 to -35 dB
//   - C50, C80: Clarity (early-to-late energy ratio at 50ms and 80ms)
//   - D50, D80: Definition (early energy fraction at 50ms and 80ms)
//   - Center Time: Temporal energy centroid
//
// For impulse responses with a stationary noise floor it adds:
//
//   - [Analyzer.Lundeby]: noise level, late decay slope and the crossover
//     point where the decay meets the noise (Lundeby, Vigran, Bietz &
//     Vorländer, 1995, "Uncertainties of measurements in room acoustics",
//     Acustica 81).
//   - [Analyzer.CompensatedSchroederIntegral] and
//     [Analyzer.CompensatedDecayTimes]: the Schroeder integral truncated at
//     the crossover with Lundeby's compensation for the truncated tail, and
//     optionally with the noise power subtracted first (Chu, 1978,
//     "Comparison of reverberation measurements using Schroeder's impulse
//     method and decay-curve averaging method", JASA 63).
//   - [Analyzer.DRR]: the direct-to-reverberant ratio.
//   - [Analyzer.AnalyzeBands]: the metrics of [Analyzer.Analyze] and the
//     compensated decay times per octave or fractional-octave band, using a
//     filter bank from package dsp/filter/bank.
//   - [Analyzer.FitDecay] and [FitDecayFunction]: a decay-plus-noise model
//     Σ Aᵢ·e^(−t/τᵢ) + N with one or two exponential terms, fitted by
//     Levenberg–Marquardt to the Schroeder backward integral of an impulse
//     response or to a backward integral the caller supplies (Xiang &
//     Goggans, 2001, "Evaluation of decay times in coupled spaces: Bayesian
//     parameter estimation", JASA 110; Xiang & Goggans, 2003, "Evaluation
//     of decay times in coupled spaces: Bayesian decay model selection",
//     JASA 113; Schroeder, 1965). The fit is to the integral, not to the
//     block-averaged energy envelope of Karjalainen, Antsalo, Mäkivirta,
//     Peltonen & Välimäki (2002, "Estimation of modal decay parameters from
//     noisy response measurements", JAES 50); the result marks the terms the
//     data do not determine, and no choice between one and two slopes is
//     made.
//
// The plain [Analyzer.Analyze], [Analyzer.SchroederIntegral] and
// [Analyzer.RT60] integrate to the end of the IR and include any noise floor.
//
// # Usage
//
//	analyzer := ir.NewAnalyzer(48000) // sample rate
//	metrics, err := analyzer.Analyze(impulseResponse)
//	fmt.Printf("RT60 = %.2f s, C80 = %.1f dB\n", metrics.RT60, metrics.C80)
//
//	decay, lundeby, err := analyzer.CompensatedDecayTimes(impulseResponse)
//	fmt.Printf("T30 = %.2f s, noise at %.0f dB\n", decay.T30, lundeby.NoiseLevelDB)
package ir
