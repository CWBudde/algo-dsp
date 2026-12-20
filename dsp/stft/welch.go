package stft

import (
	"fmt"

	"github.com/cwbudde/algo-dsp/dsp/core"
)

// Welch returns the averaged periodogram of x (Welch 1967): the squared
// magnitudes of the windowed frames of x, summed over the frames and divided
// by the energy of the window over the samples the frames hold. See
// [Transform.WelchInto] for the definition. The result has Bins() values.
func (t *Transform[F, C]) Welch(x []F) ([]float64, error) {
	dst := make([]float64, t.bins)

	err := t.WelchInto(dst, x)
	if err != nil {
		return nil, err
	}

	return dst, nil
}

// WelchInto writes the averaged periodogram of x (Welch 1967) into
// dst[:Bins()]:
//
//	P[k] = Σ_i |X_i[k]|² / Σ_i Σ_j w[j]²
//
// X_i is the FFT of frame i of x multiplied by the analysis window w, without
// the scaling of [WithNormalized]. The second sum of the divisor runs over
// the samples of frame i that the padding did not fill with zeros, so a frame
// that reaches past the signal counts with the part of the window that lies
// on it. White noise of variance σ² therefore reads σ² in every bin on
// average, whatever the window and the hop, with PadNone and with PadZero,
// there also for a signal shorter than one frame. With PadReflect the frames
// at the two ends hold samples twice, which leaves the mean over the bins at
// σ² but not every single bin. A sine of amplitude A at the centre of a bin reads
// A²·(Σw)²/(4·Σw²) there, which is A²·nfft/6 for the periodic Hann window.
// For a one-sided density in units²/Hz, multiply by 2/sampleRate, and by
// 1/sampleRate at 0 Hz and, for an even nfft, at half the sample rate.
//
// The frames are those of the framing of the Transform:
//
//   - PadNone: the FrameCount(len(x)) frames that lie in x, as in Welch's
//     paper. Samples after the last whole frame are not used. A signal
//     shorter than nfft has no frame and gives [ErrNoFrame].
//   - PadZero: the frames centred on 0, hop, 2·hop and so on, up to the first
//     multiple of hop that is not below len(x). That is one frame more than
//     FrameCount(len(x)), so that every sample lies between two centres:
//     with a hop of nfft/2 every sample is in two frames, also the first and
//     the last ones. A signal of any length above zero has frames.
//   - PadReflect: the frames [Transform.FrameInto] accepts, with their
//     mirrored samples counted as samples. It needs more than nfft/2 samples
//     ([ErrSignalTooShort]).
//
// The values of x are not detrended and not checked: a non-finite sample
// gives non-finite bins. The window is the analysis window, by default the
// periodic Hann; Welch's paper uses segments that overlap by half, which is
// a hop of nfft/2.
//
// The bins are summed in dst while the frames of x are read, so dst[:Bins()]
// must not share samples with x: that gives [ErrOverlap], and neither slice
// is written. A dst that reaches x only behind its Bins() values is accepted.
//
// WelchInto does not allocate. It uses the scratch buffers of the Transform
// and must not be called concurrently. It returns [ErrShortDst] for a dst
// shorter than Bins(), [ErrNoFrame] for an empty signal, and
// [ErrWindowSumZero] if the window is zero on every sample of every frame.
func (t *Transform[F, C]) WelchInto(dst []float64, x []F) error {
	if len(dst) < t.bins {
		return fmt.Errorf("%w: dst has %d bins, need %d", ErrShortDst, len(dst), t.bins)
	}

	dst = dst[:t.bins]

	// Only a float64 signal can lie on the float64 bins.
	if xs, ok := any(x).([]float64); ok && core.Overlaps(dst, xs) {
		return fmt.Errorf("%w: dst[:%d] and x share samples", ErrOverlap, t.bins)
	}

	frames, err := t.welchFrames(len(x))
	if err != nil {
		return err
	}

	clear(dst)

	whole := 0.0
	for _, v := range t.winSq {
		whole += v
	}

	energy := 0.0

	for i := range frames {
		t.fillFrame(x, i)

		err = t.plan.Forward(t.spec, t.frame)
		if err != nil {
			return fmt.Errorf("stft: forward FFT: %w", err)
		}

		for k, v := range t.spec {
			c := complex128(v)
			dst[k] += real(c)*real(c) + imag(c)*imag(c)
		}

		energy += t.windowEnergy(len(x), i, whole)
	}

	if !(energy > 0) {
		return fmt.Errorf("%w: the window is zero on every sample of the %d frames", ErrWindowSumZero, frames)
	}

	for k := range dst {
		dst[k] /= energy
	}

	return nil
}

// welchFrames returns the number of frames of the averaged periodogram of a
// signal of n samples.
func (t *Transform[F, C]) welchFrames(n int) (int, error) {
	if n <= 0 {
		return 0, fmt.Errorf("%w: the signal is empty", ErrNoFrame)
	}

	switch t.padding {
	case PadNone:
		if n < t.nfft {
			return 0, fmt.Errorf("%w: %d samples, PadNone needs %d", ErrNoFrame, n, t.nfft)
		}

		return t.FrameCount(n), nil
	case PadReflect:
		if n <= t.nfft/2 {
			return 0, fmt.Errorf("%w: %d samples, need > %d", ErrSignalTooShort, n, t.nfft/2)
		}

		// The frames FrameInto accepts, see checkFrame.
		return (n-t.nfft%2)/t.hop + 1, nil
	case PadZero:
	}

	// Centres 0, hop, … up to the first multiple of hop that is not below n.
	return (n+t.hop-1)/t.hop + 1, nil
}

// windowEnergy returns the sum of the squared window over the samples of the
// given frame that are not zero padding. whole is the sum over the whole
// window.
func (t *Transform[F, C]) windowEnergy(n, frame int, whole float64) float64 {
	if t.padding != PadZero {
		return whole
	}

	// As in fillFrame: the samples lo to hi-1 of the frame lie in the signal.
	start := t.frameStart(frame)
	lo := min(max(-start, 0), t.nfft)
	hi := max(min(n-start, t.nfft), lo)

	if lo == 0 && hi == t.nfft {
		return whole
	}

	sum := 0.0
	for _, v := range t.winSq[lo:hi] {
		sum += v
	}

	return sum
}
