package lpc

import "errors"

// Sentinel errors returned by this package. Errors are wrapped with context,
// so test for them with errors.Is.
var (
	// ErrInvalidOrder reports a negative prediction order, an order that
	// needs more autocorrelation lags than given, or an empty predictor slice.
	ErrInvalidOrder = errors.New("lpc: invalid order")
	// ErrInvalidLength reports a signal that is empty or not longer than the
	// prediction order.
	ErrInvalidLength = errors.New("lpc: invalid length")
	// ErrInvalidInput reports a non-finite input value, or a coefficient
	// slice that is empty or has a zero leading coefficient where one is
	// needed.
	ErrInvalidInput = errors.New("lpc: invalid input")
	// ErrNotPositiveDefinite reports an autocorrelation with r[0] <= 0
	// (including a silent signal), a reflection coefficient of magnitude
	// above 1, or lags that contradict an exact prediction by the lags before
	// them.
	ErrNotPositiveDefinite = errors.New("lpc: autocorrelation is not positive definite")
	// ErrShortDst reports a destination slice shorter than required.
	ErrShortDst = errors.New("lpc: destination too short")
	// ErrUnstable reports a predictor polynomial with a reflection
	// coefficient of magnitude >= 1 (a zero on or outside the unit circle),
	// for which the step-down recursion is undefined.
	ErrUnstable = errors.New("lpc: predictor is not minimum phase")
)
