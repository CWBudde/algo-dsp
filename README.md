# algo-dsp

Production-quality DSP (Digital Signal Processing) algorithms for Go. Algorithm-centric and transport-agnostic -- no UI, audio device, or file format dependencies.

**Module**: `github.com/cwbudde/algo-dsp`

Try an interactive DSP demo live in your browser: [https://cwbudde.github.io/algo-dsp/](https://cwbudde.github.io/algo-dsp/)

## Quick Start

```bash
go get github.com/cwbudde/algo-dsp@latest
```

```go
package main

import (
	"fmt"

	"github.com/cwbudde/algo-dsp/dsp/window"
)

func main() {
	w, err := window.Generate(window.Hann, 8)
	if err != nil {
		panic(err)
	}
	fmt.Println(w)
}
```

## Packages

### DSP Core (`dsp/`)

| Package                | Description                                                                                                                                                                                                                                                                                                                                                                                                                                |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `dsp/window`           | 46 window types (Hann, Hamming, Blackman, Kaiser, Flat-Top, Tukey, Gaussian, Albrecht, Lawrey, Burgess, and more) with slope modes, DC removal, inversion, and spectral metadata (ENBW, sidelobe level, coherent gain)                                                                                                                                                                                                                     |
| `dsp/filter/biquad`    | Biquad IIR filter with Direct Form II Transposed topology. Single-sample and block processing, cascadeable chains, state save/restore. SIMD-accelerated (AVX2, SSE2, NEON)                                                                                                                                                                                                                                                                 |
| `dsp/filter/fir`       | FIR filter runtime with circular-buffer delay line                                                                                                                                                                                                                                                                                                                                                                                         |
| `dsp/filter/design`    | Biquad coefficient designers (Lowpass, Highpass, Bandpass, Notch, Allpass, Peak, LowShelf, HighShelf) plus Butterworth and Chebyshev Type I/II cascade design                                                                                                                                                                                                                                                                              |
| `dsp/filter/bank`      | Octave and fractional-octave filter bank builders with standard center frequencies                                                                                                                                                                                                                                                                                                                                                         |
| `dsp/filter/weighting` | A/B/C/Z frequency weighting filters (IEC 61672 validated) as pre-designed biquad chains                                                                                                                                                                                                                                                                                                                                                    |
| `dsp/spectrum`         | Magnitude, phase, power extraction from complex FFT output. Phase unwrapping, group delay, 1/N-octave smoothing                                                                                                                                                                                                                                                                                                                            |
| `dsp/cepstrum`         | Real and complex cepstrum on a fixed FFT grid, their inverses, and the minimum-phase fold. Allocation-free transform object                                                                                                                                                                                                                                                                                                                |
| `dsp/lpc`              | Levinson–Durbin recursion, autocorrelation-method LPC, prediction-error and all-pole synthesis filters, reflection/predictor conversion                                                                                                                                                                                                                                                                                                    |
| `dsp/stft`             | Short-time Fourier transform for float64/float32: centred zero/reflect or unpadded framing, unitary scaling, zero-alloc per-frame analysis, window-sum-squared normalized inverse                                                                                                                                                                                                                                                          |
| `dsp/separate`         | Classical source separation: HPSS (median filtering with soft or margin masks), N-source soft masks, mid/side and heuristic centre extraction, NMF with β-divergence multiplicative updates (KL, Itakura–Saito) and learned or fixed dictionaries                                                                                                                                                                                          |
| `dsp/conv`             | Direct, overlap-add, and overlap-save convolution. Cross/auto-correlation. Deconvolution (naive, regularized, Wiener). Auto-selects strategy based on kernel size                                                                                                                                                                                                                                                                          |
| `dsp/resample`         | Polyphase FIR resampler with rational ratio API. Three quality modes (Fast/Balanced/Best) with configurable anti-aliasing                                                                                                                                                                                                                                                                                                                  |
| `dsp/signal`           | Signal generators (sine, multisine, white/pink noise, impulse, linear/log sweep) and utilities (normalize, clip, DC removal, envelope)                                                                                                                                                                                                                                                                                                     |
| `dsp/effects`          | Algorithmic audio effects: soft-knee compressor (log₂-domain, zero-alloc), time-domain pitch shifter (WSOLA), frequency-domain pitch shifter (phase vocoder), YIN pitch detection and auto-tune style pitch correction, channel vocoder (1/3-octave and Bark filter banks, optional multirate analysis), chorus (modulated delay), feedback delay, reverb (Schroeder/Freeverb). Optional fast-math mode (`-tags=fastmath`) for 26% speedup |
| `dsp/buffer`           | Buffer type with pool-based reuse for real-time hot paths                                                                                                                                                                                                                                                                                                                                                                                  |
| `dsp/core`             | Numeric helpers (clamp, epsilon compare, dB conversions)                                                                                                                                                                                                                                                                                                                                                                                   |

### Measurement (`measure/`)

| Package                   | Description                                                                                                                                                                           |
| ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `measure/thd`             | THD and THD+N analysis with auto fundamental detection, odd/even harmonic separation, rub-and-buzz detection, SINAD, and configurable frequency range                                 |
| `measure/sweep`           | Log and linear sweep generation with inverse filter calculation, FFT-based deconvolution, and harmonic IR extraction                                                                  |
| `measure/ir`              | Impulse response metrics: RT60, EDT, T20, T30, C50, C80, D50, D80, center time, DRR, Schroeder integration, Lundeby truncation, noise-compensated decay times, band-wise analysis     |
| `measure/loudness`        | Bounded integrated BS.1770 analysis, linked loudness-gain planning and normalization; legacy approximate live meter                                                                   |
| `measure/music/features`  | Frame features for music analysis: RMS, peak, centroid, stereo width, spectral flux, band envelopes, energy-preserving log-frequency spectrogram, envelope normalizer, silence finder |
| `measure/music/onset`     | Spectral-flux onset detection with attack refinement, heuristic kick/snare/hat classification                                                                                         |
| `measure/music/rhythm`    | Novelty, autocorrelation tempo estimate with optional prior, beat phase and grid, downbeat                                                                                            |
| `measure/music/melody`    | Predominant pitch (harmonic-sum salience on the STFT or a CQT), voicing, 12-bin chroma, note segmentation with onset snapping                                                         |
| `measure/music/chroma`    | CQT chroma with tuning reference and frame normalization, frame-range profiles for key estimation, beat pooling for chroma motifs                                                     |
| `measure/music/align`     | Alignment of a mix against the sum of separated parts: correlation, best lag, residual, fitted fractional delays and gains per part                                                   |
| `measure/music/harmony`   | Krumhansl–Kessler key estimation, RMS-weighted chroma windows, template chord recognition with Viterbi smoothing                                                                      |
| `measure/music/structure` | Weighted feature blocks, cosine self-similarity, Foote novelty, boundary peaks, A/A′/B phrase labels                                                                                  |
| `measure/music/motif`     | Transposition-invariant motif discovery on notes and beat chroma, salience ranking, leitmotif pick                                                                                    |
| `measure/partials`        | Stretched partial series of stiff strings, robust tuning and inharmonicity estimates, complex demodulation of single partials                                                         |
| `measure/modal`           | Joint fit of exponentially decaying sinusoids to one or more recordings of a struck resonator, extension of a known set of modes                                                      |

### Offline integrated loudness

`measure/loudness.NewIntegratedAnalyzer` accepts planar float64 or float32 blocks
of at most 65536 frames. It reserves bounded workspace from `MaxFrames`, uses
complete 400 ms K-weighted windows with 100 ms hops, and applies the absolute
-70 LUFS and relative -10 LU gates. Processing and incremental `FinishStep`
finalization allocate nothing; `Reset` reuses storage. K-weighting uses the
published [ITU-R BS.1770-5](https://www.itu.int/dms_pubrec/itu-r/rec/bs/R-REC-BS.1770-5-202311-I!!PDF-E.pdf)
48 kHz coefficients, mapped to other supported rates through their
inverse-bilinear analog transfer functions.
Window endpoints round accumulated nominal time to the nearest sample, avoiding
cadence drift at fractional-frame rates.

Channel weights are explicit power weights in input order. Nil means all ones,
not an inferred surround layout; use zero for an excluded LFE channel. All
supplied channels still contribute to the reported sample peak, which is not
true peak. Short selections and entirely below-gate material return errors,
not invented LUFS readings. Nonfinite input is rejected before changing state;
arithmetic overflow requires `Reset`.

`PlanNormalization` computes one input-derived linked gain, and
`NormalizeLoudness(planar, targetLUFS, config)` returns fresh scaled channel
slices without changing its source. Neither limits peaks nor guarantees the
post-gain integrated LUFS: scaling can change absolute-gate membership. Remeasure
the result when that guarantee is required. See the runnable package examples.
For a re-gated target, use `NewTargetAnalyzer(config, targetLUFS)` and bounded
`FinishStep` calls. It retains positive windows even when the input is below the
original absolute gate, and searches consistent gate intervals for the smallest
linked gain. `TargetResult.HasMeasuredLUFS` makes an undefined input reading
explicit; `PredictedLUFS` is an energy-domain prediction, not a measurement of
rounded output. `NeedsFloat32Verification` currently requires an actual stored
float32 candidate scan before claiming 0.01 LU target accuracy. A fresh
`TargetAnalyzer` can do that scan and finish with `FinishMeasurementStep` /
`MeasurementResult`, without sorting or solving another target. Choose only one
finalization mode per scan, or call `Reset` first. Processing and both bounded
finalization modes allocate nothing. The fast four-hop positive summation may
round differently from the original analyzer, whose behavior remains unchanged.

`dsp/signal.PlanPeakNormalization(inputPeak, targetDBFS)` similarly derives a
linked peak gain, including subnormal positive sources and an explicit silent
identity, without a UI gain clamp or limiting the output.

The existing `Meter` retains its approximate filters and startup behavior for
compatibility; its `Peaks` method measures sample peaks, not true peaks.

### Statistics (`stats/`)

| Package           | Description                                                                                                                                                                     |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `stats/time`      | Single-pass time-domain statistics (DC, RMS, peak, crest factor, energy, power, zero crossings, variance, skewness, kurtosis) with streaming incremental mode. Zero allocations |
| `stats/frequency` | Spectral descriptors: centroid, spread, flatness (Wiener entropy), rolloff, 3dB bandwidth. Works with magnitude or complex spectrum input. Zero allocations                     |
| `stats/smooth`    | Whittaker smoothing of regularly spaced data with missing values, section breaks and optional Huber weights                                                                     |

## Features

- **Zero-allocation fast paths** for real-time and streaming use cases
- **SIMD acceleration** on amd64 (AVX2/SSE2) and arm64 (NEON) with automatic runtime detection and pure-Go scalar fallbacks (`-tags=purego`)
- **Deterministic processing** -- same input + options = same output
- **Streaming-friendly APIs** with both one-shot and in-place processing variants
- **Comprehensive test coverage** (90%+ on core packages) with golden-vector validation against trusted references

## Development

Requirements: Go 1.25+, `just` (optional)

```bash
just test        # Run all tests
just test-race   # Run tests with race detector
just lint        # Run golangci-lint
just fmt         # Format code
just bench       # Run benchmarks
just bench-guard # Check hot paths against benchmarks/baseline.json
just ci          # Run all CI checks
```

Hot-path benchmarks are guarded against regressions: `just bench-guard` diffs a fresh run
against the checked-in baseline, treating allocation counts as exact and timing as
advisory. See [BENCHMARKS.md](BENCHMARKS.md) for the thresholds and how to re-record a
baseline.

Or without `just`:

```bash
go test ./...
go test -race ./...
go test -bench=. -benchmem ./...
```

## Scope Boundaries

This library is algorithm-centric and transport-agnostic:

- **No** UI/visualization frameworks
- **No** audio device APIs (ASIO, CoreAudio, JACK, PortAudio)
- **No** file format codecs (WAV, AIFF, FLAC)
- **No** application logging or configuration frameworks

Related repositories: [`algo-fft`](https://github.com/cwbudde/algo-fft) (FFT backend), [`algo-mixedphase`](https://github.com/cwbudde/algo-mixedphase) (mixed-phase FIR design, builds on this library), [`wav`](https://github.com/cwbudde/wav) (WAV support), [`mfw`](https://github.com/cwbudde/mfw) (application)

## Project Docs

- [PLAN.md](PLAN.md) -- development roadmap
- [CHANGELOG.md](CHANGELOG.md) -- release notes
- [BENCHMARKS.md](BENCHMARKS.md) -- performance baselines
- [API_REVIEW.md](API_REVIEW.md) -- API review notes
- [MIGRATION.md](MIGRATION.md) -- migration guide from mfw
- [CONTRIBUTING.md](CONTRIBUTING.md) -- contribution guidelines
- [Web demo](web/) -- GitHub Pages step sequencer with DSP running in Go/WASM

## License

See [LICENSE](LICENSE).
