// Package cepstrum provides the real and complex cepstrum of real signals,
// their inverses, and the fold from a real cepstrum to the cepstrum of the
// minimum-phase sequence with the same magnitude.
//
// The cepstrum was introduced by Bogert, Healy and Tukey (1963), "The
// quefrency alanysis of time series for echoes: cepstrum, pseudo-
// autocovariance, cross-cepstrum and saphe cracking". The complex cepstrum,
// its phase unwrapping and the minimum-phase fold follow Oppenheim and
// Schafer, "Discrete-Time Signal Processing", chapter "Cepstrum Analysis and
// Homomorphic Deconvolution" (chapter 13 of the 3rd edition). Everything is
// computed with the DFT on a fixed grid of N points, as described below; the
// textbook's alternatives for the complex cepstrum (root factoring, the
// logarithmic-derivative recursion) are not implemented.
//
// # Grid and scaling
//
// A [Transform] works on a fixed, even FFT size N (see [New]). An input block
// of at most N samples is zero padded to N. The forward DFT is unscaled and
// the inverse scaled by 1/N:
//
//	X[k] = sum_{n=0}^{N-1} x[n] e^{-j 2 pi k n / N}
//	c[n] = (1/N) sum_{k=0}^{N-1} L[k] e^{+j 2 pi k n / N}
//
// where L[k] is the logarithm of the spectrum (below). Spectra are passed as
// half spectra, bins 0..N/2 ([Transform.Bins] values); the other bins follow
// from conjugate symmetry.
//
// Cepstra are length-N real sequences. Index n is the quefrency in samples
// (n / sampleRate seconds): indices 0 <= n < N/2 are the non-negative
// quefrencies, index n > N/2 is the negative quefrency n - N, and index N/2 is
// shared by +N/2 and -N/2. A cepstrum computed on a grid of N points is the
// true cepstrum time-aliased with period N, c_N[n] = sum_m c[n + mN]. The
// cepstrum of a rational spectrum decays like a^|n|/|n|, so the aliasing is
// controlled by choosing N well above the length of the signal.
//
// # Real cepstrum
//
// [Transform.Real] computes c = IFFT(log|X|), the real cepstrum. Because
// log|X| is real and even, c is real and even, c[n] = c[N-n].
// [Transform.RealFromMagnitude] and [Transform.RealFromPower] start from a
// given magnitude or power half spectrum, and [Transform.MagnitudeFromReal]
// inverts: |X| = exp(FFT(c)).
//
// # Magnitude floor
//
// So that a spectral zero does not give -Inf, every magnitude is raised to at
// least floor * max_k |X[k]| before the logarithm, with floor set by
// [WithFloor] (default [DefaultFloor], -240 dB). For a power spectrum the
// floor applies to the magnitude sqrt(P). A spectrum that is zero in every bin
// has no scale for the floor and is rejected with [ErrZeroSpectrum].
// Magnitudes at or above the floor are reproduced exactly by the round trip
// through the cepstrum; floored bins come back as the floor value.
//
// # Complex cepstrum
//
// [Transform.Complex] computes c = IFFT(log|X| + j arg X) with the continuous
// (unwrapped) phase arg X. The phase is unwrapped bin by bin from DC to N/2: to
// the principal value of each bin a multiple of 2 pi is added so that it
// differs from the previous bin by at most pi (Oppenheim and Schafer's
// principal-value unwrapping). This is correct only if the true phase changes
// by less than pi between neighbouring bins, which zero padding (N several
// times the signal length) ensures except near zeros on or very close to the
// unit circle. Where it fails, the cepstrum is that of a different phase, but
// [Transform.InverseComplex] still restores the signal exactly, because a
// wrong multiple of 2 pi disappears in the exponential.
//
// Before the inverse transform, two terms that would make the complex
// cepstrum non-real or non-decaying are taken out of the phase and returned as
// a [LinearPhase]:
//
//   - the sign: if X[0] < 0 the phase starts at pi; pi is subtracted from the
//     whole phase and Negated is set (the signal is negated);
//   - the linear phase: the unwrapped phase at N/2 is an integer multiple of
//     pi, -pi * Delay; 2 pi k Delay / N is added to bin k so that the phase
//     at N/2 becomes zero. Delay is the circular delay in samples.
//
// So X[k] = (-1 if Negated) * e^{-j 2 pi k Delay / N} * exp(C[k]) with
// C = FFT(c). For a causal x with z-transform zeros inside the unit circle
// (minimum phase) and X[0] > 0, Delay is 0, Negated is false and c is causal.
// Each zero outside the unit circle adds one sample to Delay and contributes to
// the negative quefrencies.
//
// # Minimum phase
//
// [FoldMinimumPhase] maps a real cepstrum c to the complex cepstrum of the
// minimum-phase sequence with the same magnitude: index 0 and N/2 are kept, the
// indices 1..N/2-1 are doubled and the negative quefrencies are set to zero.
// [Transform.InverseComplex] of the fold, with a zero [LinearPhase], gives the
// sequence on the grid of N points; [Transform.MinimumPhase] does both from a
// magnitude spectrum.
//
// The result has the requested (floored) magnitude on the grid, but it is an
// approximation: the minimum-phase sequence is in general infinitely long, and
// the N samples returned are that sequence time-aliased with period N. On top
// of that, c itself is the aliased cepstrum of the magnitude between the bins.
// Both errors fall as N grows and are negligible once the cepstrum and the
// sequence have decayed within N/2 and N samples. They are large if N is too
// small for the magnitude, for example for deep notches or bins at the floor.
// The N samples are then not a minimum-phase FIR filter: zeros can lie outside
// the unit circle, and the all-pole inverse is unstable. Nothing in this
// package checks for that. Where a stable inverse matters, increase N until the
// result no longer changes, and test the zeros of the (truncated) filter, for
// example with PredictorToReflection of dsp/lpc.
//
// # Concurrency
//
// A Transform owns scratch buffers, so its methods must not be called
// concurrently. Use [Transform.Clone] to obtain an independent Transform per
// goroutine; clones share the immutable FFT plan. [FoldMinimumPhase] has no
// state.
package cepstrum
