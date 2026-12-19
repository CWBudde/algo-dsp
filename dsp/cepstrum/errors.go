package cepstrum

import "errors"

// Sentinel errors returned by this package. Errors are wrapped with context,
// so test for them with errors.Is.
var (
	// ErrInvalidSize reports an FFT size that is not even and >= 2.
	ErrInvalidSize = errors.New("cepstrum: invalid size")
	// ErrNilOption reports a nil [Option] passed to [New].
	ErrNilOption = errors.New("cepstrum: nil option")
	// ErrInvalidFloor reports a magnitude floor outside (0, 1).
	ErrInvalidFloor = errors.New("cepstrum: invalid floor")
	// ErrShortDst reports a destination slice shorter than required.
	ErrShortDst = errors.New("cepstrum: destination too short")
	// ErrInvalidLength reports an input of the wrong length: a signal that is
	// empty or longer than the FFT size, a half spectrum that does not have
	// N/2+1 bins, or a cepstrum that does not have N values.
	ErrInvalidLength = errors.New("cepstrum: invalid length")
	// ErrInvalidValue reports a non-finite input value, or a negative
	// magnitude or power.
	ErrInvalidValue = errors.New("cepstrum: invalid value")
	// ErrZeroSpectrum reports a spectrum that is zero in every bin, for
	// which the relative magnitude floor is undefined.
	ErrZeroSpectrum = errors.New("cepstrum: spectrum is zero")
)
