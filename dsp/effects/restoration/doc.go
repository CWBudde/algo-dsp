// Package restoration provides bounded spectral restoration, noise profiles,
// short-gap interpolation and harmonic hum filtering. Audio and transport are
// supplied by the caller; no complete document is retained.
//
// Profile capture and per-bin gating follow the Noise Reduction and Spectral
// Noise Gate Delphi examples (DAV_DspSpectralNoiseReduction.pas): averaged bin
// powers, separate DC/Nyquist handling and smoothed gain. The legacy DC capture
// typo (filter power instead of input power) is deliberately corrected. Wiener
// mode adds decision-directed SNR estimation; frequency and temporal smoothing
// reduce isolated musical-noise peaks. These are deterministic algorithms, not
// a guarantee of perceptual transparency on arbitrary recordings.
//
// [NoiseReducer] applies these gains with a captured [NoiseProfile] and fixed
// smoothing. [SpectralGain] has the same three rules for a noise power spectrum
// that the caller passes with every frame, such as the late reverberation of a
// room, with the constants and each smoothing as a setting; the gains can be
// applied to the bins or returned for use on several channels. Its a-priori SNR
// is the decision-directed estimate of Y. Ephraim and D. Malah, "Speech
// enhancement using a minimum mean-square error short-time spectral amplitude
// estimator", IEEE Trans. Acoust. Speech Signal Process. 32(6), 1984.
//
// [MinimumStatistics] tracks the noise power spectral density of a running
// stream without a noise-only capture, by minimum statistics (R. Martin,
// "Noise power spectral density estimation based on optimal smoothing and
// minimum statistics", IEEE Trans. Speech Audio Process. 9(5), 2001). It is
// written from the paper; the deviations are listed at the type and in
// minstat.go.
package restoration
