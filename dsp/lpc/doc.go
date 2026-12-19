// Package lpc provides linear prediction of real signals: the
// Levinson-Durbin recursion, autocorrelation-method LPC analysis, the
// prediction-error (analysis) filter and its inverse, the all-pole synthesis
// filter, and the conversion between reflection and predictor coefficients.
//
// The recursion is Levinson (1947), "The Wiener RMS (root mean square) error
// criterion in filter design and prediction", in the form Durbin (1960), "The
// fitting of time-series models", gave it for autoregressive models. The
// conventions and the autocorrelation method follow Makhoul (1975), "Linear
// prediction: a tutorial review", Proc. IEEE 63(4). Not implemented: the
// covariance method, Burg's method, line spectral pairs and complex-valued
// signals.
//
// # Sign convention
//
// Everywhere in this package the prediction-error filter is
//
//	A(z) = 1 + sum_{k=1}^{p} a_k z^-k
//
// and a predictor polynomial is the slice a = [1, a_1, ..., a_p] (a[0] = 1;
// [Residual], [Synthesize] and [PredictorToReflection] also accept another
// non-zero a[0]). The prediction of x[n] is -sum_{k>=1} a_k x[n-k], so the
// residual is
//
//	e[n] = sum_{k=0}^{p} a_k x[n-k]
//
// which is Makhoul's convention. An AR(p) process x[n] = -sum a_k x[n-k] + w[n]
// has exactly these a_k.
//
// The reflection coefficient k_m of stage m is the last coefficient of the
// order-m predictor, k_m = a_m^(m), so it has the sign of a_m and the
// step-up recursion is
//
//	a_j^(m) = a_j^(m-1) + k_m a_{m-j}^(m-1),  j = 1..m-1,  a_m^(m) = k_m
//
// The partial correlation (PARCOR) between x[n] and x[n-m] is -k_m. The
// prediction-error power falls as E_m = (1 - k_m^2) E_{m-1}, E_0 = r[0].
// The synthesis filter 1/A(z) is stable if and only if |k_m| < 1 for every
// m, which holds for any positive-definite autocorrelation.
//
// # Autocorrelation method
//
// [Autocorrelation] computes the biased estimate
//
//	r[k] = (1/N) sum_{n=k}^{N-1} x[n] x[n-k]
//
// of an N-sample block, which is positive semi-definite, so [Analyze] yields
// a stable synthesis filter and its Err is the mean-square residual per sample.
// Windowing the block (a Hamming or Hann window is usual) is the caller's job:
// pass the windowed block. The lags are summed directly in O(N p), which for
// the small orders of LPC is cheaper than the FFT route of dsp/conv and does
// not allocate.
//
// # Singular autocorrelation
//
// If the prediction error of stage m falls to at most 1e-12 * r[0] (in exact
// arithmetic, |k_m| = 1), the signal is predicted exactly by the order-m
// predictor and the higher-order normal equations are singular. The recursion
// then stops: k_m is clamped to +-1 if rounding put it slightly outside,
// the coefficients and reflection coefficients of the stages above m are zero,
// and Err is 0. This is the minimum-order solution of the singular system, and
// it exists only if the remaining lags continue the recurrence
// r[n] = -sum_{j>=1} a_j r[n-j]. They are checked; lags that do not, such as
// [1, 1, 0], are not positive semi-definite.
//
// An autocorrelation that is not positive semi-definite is an error
// ([ErrNotPositiveDefinite]). Because a small prediction error amplifies the
// rounding of the lags, the test allows for it: lags are accepted if they can
// be positive semi-definite up to an error of 8 eps (n+1) r[0] in lag n, with
// eps = 2^-52. With |a| the sum of the absolute coefficients of the current
// predictor, that gives the condition
//
//	|k_m| E_{m-1} <= E_{m-1} + 16 eps (m+1) |a|^2 r[0]
//
// and the same margin for the remaining lags. Lags with larger errors, for
// example sums over 1e5 samples or more of a very smooth block, can still be
// rejected if the autocorrelation is close to singular.
//
// # Filters
//
// [Residual] and [Synthesize] filter whole blocks with zero initial state, so
// Synthesize(Residual(x)) restores x. Both may run in place (dst and the input
// sharing the same backing array from index 0).
//
// # Concurrency
//
// The package has no state; all functions are safe for concurrent use on
// distinct destination slices.
package lpc
