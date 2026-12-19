package cepstrum

import (
	"fmt"
	"math"

	algofft "github.com/cwbudde/algo-fft"
)

// DefaultFloor is the default relative magnitude floor, 1e-12 (-240 dB)
// below the largest magnitude of the spectrum.
const DefaultFloor = 1e-12

// Option configures a [Transform].
type Option func(*config) error

type config struct {
	floor float64
}

// WithFloor sets the relative magnitude floor: magnitudes below
// floor * max|X| are raised to that value before the logarithm. floor must
// lie in (0, 1). The default is [DefaultFloor].
func WithFloor(floor float64) Option {
	return func(cfg *config) error {
		if !(floor > 0 && floor < 1) {
			return fmt.Errorf("%w: %g, need 0 < floor < 1", ErrInvalidFloor, floor)
		}

		cfg.floor = floor

		return nil
	}
}

// LinearPhase holds the terms [Transform.Complex] removes from the unwrapped
// phase before the inverse transform, and that [Transform.InverseComplex]
// restores: X[k] = (-1 if Negated) * e^{-j 2 pi k Delay / N} * exp(C[k]).
type LinearPhase struct {
	// Delay is the circular delay in samples whose linear phase was removed.
	Delay int
	// Negated reports that the spectrum at DC was negative, so the signal
	// was negated (a constant phase of pi removed).
	Negated bool
}

// Transform computes real and complex cepstra on a grid of N points. See the
// package documentation for the conventions.
//
// A Transform holds scratch buffers and is not safe for concurrent use; see
// [Transform.Clone].
type Transform struct {
	n     int
	bins  int
	floor float64
	plan  *algofft.PlanReal[float64, complex128]

	buf  []float64    // length n: padded input
	spec []complex128 // length bins
	cep  []float64    // length n: MinimumPhase scratch
}

// New returns a Transform with FFT size n, which must be even and >= 2.
// Without options the magnitude floor is [DefaultFloor].
func New(n int, opts ...Option) (*Transform, error) {
	if n < 2 || n%2 != 0 {
		return nil, fmt.Errorf("%w: n must be even and >= 2, got %d", ErrInvalidSize, n)
	}

	cfg := config{floor: DefaultFloor}

	for i, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("%w: option %d", ErrNilOption, i)
		}

		err := opt(&cfg)
		if err != nil {
			return nil, err
		}
	}

	plan, err := algofft.NewPlanReal[float64, complex128](n)
	if err != nil {
		return nil, fmt.Errorf("cepstrum: create FFT plan: %w", err)
	}

	t := &Transform{
		n:     n,
		bins:  n/2 + 1,
		floor: cfg.floor,
		plan:  plan,
	}
	t.allocScratch()

	return t, nil
}

func (t *Transform) allocScratch() {
	t.buf = make([]float64, t.n)
	t.spec = make([]complex128, t.bins)
	t.cep = make([]float64, t.n)
}

// Clone returns an independent Transform with the same configuration. The
// FFT plan is shared (it is safe for concurrent use); scratch buffers are
// not, so the clone can be used concurrently with the original.
func (t *Transform) Clone() *Transform {
	c := *t
	c.allocScratch()

	return &c
}

// NFFT returns the FFT size N, which is also the length of every cepstrum.
func (t *Transform) NFFT() int { return t.n }

// Bins returns the number of half-spectrum bins, N/2+1.
func (t *Transform) Bins() int { return t.bins }

// Floor returns the relative magnitude floor.
func (t *Transform) Floor() float64 { return t.floor }

// Real computes the real cepstrum c = IFFT(log|FFT(x)|) of x zero padded to
// N samples into dst[:N]. len(x) must be in 1..N. Magnitudes are floored as
// described in the package documentation. The result is even,
// c[n] = c[N-n]. Real does not allocate.
func (t *Transform) Real(dst, x []float64) error {
	err := t.checkDst(dst, t.n)
	if err != nil {
		return err
	}

	err = t.forwardSignal(x)
	if err != nil {
		return err
	}

	peak := 0.0
	for _, v := range t.spec {
		peak = max(peak, abs(v))
	}

	if peak == 0 {
		return fmt.Errorf("%w: input block is silent", ErrZeroSpectrum)
	}

	logFloor := t.logFloor(peak)
	for k, v := range t.spec {
		t.spec[k] = complex(max(logMag(abs(v)), logFloor), 0)
	}

	return t.inverse(dst[:t.n])
}

// RealFromMagnitude computes the real cepstrum of the magnitude half spectrum
// mag (N/2+1 non-negative bins) into dst[:N]. Magnitudes are floored as
// described in the package documentation. RealFromMagnitude does not
// allocate.
func (t *Transform) RealFromMagnitude(dst, mag []float64) error {
	return t.realFromHalf(dst, mag, false)
}

// RealFromPower computes the real cepstrum of the power half spectrum power
// (N/2+1 non-negative bins, |X|^2) into dst[:N]; it equals
// RealFromMagnitude of sqrt(power). The floor applies to the magnitude.
// RealFromPower does not allocate.
func (t *Transform) RealFromPower(dst, power []float64) error {
	return t.realFromHalf(dst, power, true)
}

func (t *Transform) realFromHalf(dst, half []float64, isPower bool) error {
	err := t.checkDst(dst, t.n)
	if err != nil {
		return err
	}

	if len(half) != t.bins {
		return fmt.Errorf("%w: half spectrum has %d bins, need %d", ErrInvalidLength, len(half), t.bins)
	}

	peak := 0.0

	for k, v := range half {
		if !(v >= 0) || math.IsInf(v, 1) {
			return fmt.Errorf("%w: bin %d is %g", ErrInvalidValue, k, v)
		}

		peak = max(peak, v)
	}

	if peak == 0 {
		return fmt.Errorf("%w: every bin is zero", ErrZeroSpectrum)
	}

	if isPower {
		peak = math.Sqrt(peak)
	}

	logFloor := t.logFloor(peak)

	for k, v := range half {
		if isPower {
			v = math.Sqrt(v)
		}

		t.spec[k] = complex(max(logMag(v), logFloor), 0)
	}

	return t.inverse(dst[:t.n])
}

// MagnitudeFromReal inverts the real cepstrum: it writes the magnitude half
// spectrum exp(Re FFT(c)) of the length-N cepstrum c into dst[:N/2+1]. Only
// the even part of c contributes; a real cepstrum is even. MagnitudeFromReal
// does not allocate.
func (t *Transform) MagnitudeFromReal(dst, c []float64) error {
	err := t.checkDst(dst, t.bins)
	if err != nil {
		return err
	}

	err = t.forwardCepstrum(c)
	if err != nil {
		return err
	}

	for k, v := range t.spec {
		dst[k] = math.Exp(real(v))
	}

	return nil
}

// Complex computes the complex cepstrum c = IFFT(log|X| + j arg X) of x zero
// padded to N samples into dst[:N], with the phase unwrapped and the sign and
// linear-phase terms removed as described in the package documentation. The
// removed terms are returned; pass them to [Transform.InverseComplex] to
// restore x. len(x) must be in 1..N. Complex does not allocate.
func (t *Transform) Complex(dst, x []float64) (LinearPhase, error) {
	err := t.checkDst(dst, t.n)
	if err != nil {
		return LinearPhase{}, err
	}

	err = t.forwardSignal(x)
	if err != nil {
		return LinearPhase{}, err
	}

	peak := 0.0
	for _, v := range t.spec {
		peak = max(peak, abs(v))
	}

	if peak == 0 {
		return LinearPhase{}, fmt.Errorf("%w: input block is silent", ErrZeroSpectrum)
	}

	logFloor := t.logFloor(peak)
	half := t.n / 2

	// The DC bin of a real signal is real: its phase is 0 or pi. Taking it
	// from the sign of the real part avoids atan2(-0, x<0) = -pi.
	lp := LinearPhase{Negated: real(t.spec[0]) < 0}

	prev := 0.0
	if lp.Negated {
		prev = math.Pi
	}

	phase := prev

	for k, v := range t.spec {
		if k > 0 {
			p := math.Atan2(imag(v), real(v))
			d := p - prev
			d -= 2 * math.Pi * math.Round(d/(2*math.Pi))
			phase += d
			prev = p
		}

		t.spec[k] = complex(max(logMag(abs(v)), logFloor), phase)
	}

	offset := 0.0
	if lp.Negated {
		offset = math.Pi
	}

	// After removing the sign, the phase at N/2 is -pi*Delay.
	lp.Delay = -int(math.Round((imag(t.spec[half]) - offset) / math.Pi))

	// The ramp is added as it is, not modulo 2*pi: reducing k*Delay modulo N
	// would put a 2*pi step back into the phase wherever k*Delay passes a
	// multiple of N, and the result would no longer be the cepstrum of the
	// undelayed sequence.
	ramp := 2 * math.Pi * float64(lp.Delay) / float64(t.n)

	for k, v := range t.spec {
		ph := imag(v) - offset + ramp*float64(k)
		t.spec[k] = complex(real(v), ph)
	}

	// Both are zero up to rounding by construction; the real inverse FFT
	// requires them exactly real.
	t.spec[0] = complex(real(t.spec[0]), 0)
	t.spec[half] = complex(real(t.spec[half]), 0)

	return lp, t.inverse(dst[:t.n])
}

// InverseComplex restores a signal from its length-N complex cepstrum c and
// the [LinearPhase] that [Transform.Complex] returned: it writes
// IFFT((-1 if Negated) * e^{-j 2 pi k Delay / N} * exp(FFT(c))) into dst[:N].
// With a zero LinearPhase it is the plain inverse complex cepstrum, which
// [Transform.MinimumPhase] uses. InverseComplex does not allocate.
func (t *Transform) InverseComplex(dst, c []float64, lp LinearPhase) error {
	err := t.checkDst(dst, t.n)
	if err != nil {
		return err
	}

	err = t.forwardCepstrum(c)
	if err != nil {
		return err
	}

	t.expSpectrum(lp)

	return t.inverse(dst[:t.n])
}

// expSpectrum replaces the log spectrum in t.spec by the spectrum, restoring
// the sign and linear phase.
func (t *Transform) expSpectrum(lp LinearPhase) {
	half := t.n / 2

	sign := 1.0
	if lp.Negated {
		sign = -1
	}

	// Reduce the delay modulo N so that k*delay cannot overflow. The product
	// needs 64 bits even so, because int may have only 32.
	n := int64(t.n)
	delay := (int64(lp.Delay)%n + n) % n

	// DC and Nyquist of a real sequence are real: imag(FFT(c)) is zero there
	// and the delay term is +-1, so they are set exactly.
	dc := sign * math.Exp(real(t.spec[0]))

	nyq := sign * math.Exp(real(t.spec[half]))
	if delay%2 != 0 {
		nyq = -nyq
	}

	for k := 1; k < half; k++ {
		v := t.spec[k]
		m := math.Exp(real(v)) * sign
		sin, cos := math.Sincos(imag(v) - 2*math.Pi*float64((int64(k)*delay)%n)/float64(n))
		t.spec[k] = complex(m*cos, m*sin)
	}

	t.spec[0] = complex(dc, 0)
	t.spec[half] = complex(nyq, 0)
}

// FoldMinimumPhase maps the real cepstrum c (even length N) to the complex
// cepstrum of the minimum-phase sequence with the same magnitude, writing it
// into dst[:N]: dst[0] = c[0], dst[n] = 2*c[n] for 0 < n < N/2,
// dst[N/2] = c[N/2] and dst[n] = 0 for n > N/2. dst may be c or overlap it.
// FoldMinimumPhase does not allocate.
func FoldMinimumPhase(dst, c []float64) error {
	n := len(c)
	if n < 2 || n%2 != 0 {
		return fmt.Errorf("%w: cepstrum length %d is not even and >= 2", ErrInvalidLength, n)
	}

	if len(dst) < n {
		return fmt.Errorf("%w: dst has %d values, need %d", ErrShortDst, len(dst), n)
	}

	// Copy before doubling: dst may overlap c at any offset.
	half := n / 2
	copy(dst[:half+1], c[:half+1])

	for i := 1; i < half; i++ {
		dst[i] *= 2
	}

	clear(dst[half+1 : n])

	return nil
}

// MinimumPhase writes an N-point approximation of the minimum-phase sequence
// whose magnitude half spectrum is mag (N/2+1 non-negative bins) into dst[:N].
// It is RealFromMagnitude, [FoldMinimumPhase] and InverseComplex with a zero
// [LinearPhase]. The result has the floored magnitude mag on the grid, but it
// is time-aliased with period N. A larger N reduces the aliasing; on a grid too
// coarse for mag the result, taken as an FIR filter, can have zeros outside the
// unit circle, so a stable FIR inverse is not guaranteed. See the package
// documentation. MinimumPhase does not allocate.
func (t *Transform) MinimumPhase(dst, mag []float64) error {
	err := t.checkDst(dst, t.n)
	if err != nil {
		return err
	}

	err = t.RealFromMagnitude(t.cep, mag)
	if err != nil {
		return err
	}

	err = FoldMinimumPhase(t.cep, t.cep)
	if err != nil {
		return err
	}

	return t.InverseComplex(dst, t.cep, LinearPhase{})
}

// logFloor returns the logarithm of the magnitude floor for a spectrum with the
// given positive peak. The sum of logarithms is finite where the product
// floor*peak underflows to zero.
func (t *Transform) logFloor(peak float64) float64 {
	return logMag(t.floor) + logMag(peak)
}

func (t *Transform) checkDst(dst []float64, need int) error {
	if len(dst) < need {
		return fmt.Errorf("%w: dst has %d values, need %d", ErrShortDst, len(dst), need)
	}

	return nil
}

// forwardSignal validates x, zero pads it into t.buf and transforms it into
// t.spec.
func (t *Transform) forwardSignal(x []float64) error {
	if len(x) == 0 || len(x) > t.n {
		return fmt.Errorf("%w: signal has %d samples, need 1..%d", ErrInvalidLength, len(x), t.n)
	}

	for i, v := range x {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("%w: sample %d is %g", ErrInvalidValue, i, v)
		}
	}

	copy(t.buf, x)
	clear(t.buf[len(x):])

	err := t.plan.Forward(t.spec, t.buf)
	if err != nil {
		return fmt.Errorf("cepstrum: forward FFT: %w", err)
	}

	return nil
}

// forwardCepstrum validates a length-N cepstrum and transforms it into
// t.spec.
func (t *Transform) forwardCepstrum(c []float64) error {
	if len(c) != t.n {
		return fmt.Errorf("%w: cepstrum has %d values, need %d", ErrInvalidLength, len(c), t.n)
	}

	for i, v := range c {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("%w: quefrency %d is %g", ErrInvalidValue, i, v)
		}
	}

	err := t.plan.Forward(t.spec, c)
	if err != nil {
		return fmt.Errorf("cepstrum: forward FFT: %w", err)
	}

	return nil
}

func (t *Transform) inverse(dst []float64) error {
	err := t.plan.Inverse(dst, t.spec)
	if err != nil {
		return fmt.Errorf("cepstrum: inverse FFT: %w", err)
	}

	return nil
}

func abs(v complex128) float64 {
	return math.Hypot(real(v), imag(v))
}

// logMag returns the natural logarithm of v >= 0, and -Inf for zero. It scales
// subnormal values into the normal range first, because the amd64 assembly of
// math.Log ignores their leading zeros and returns about -709 for all of them.
func logMag(v float64) float64 {
	const minNormal = 0x1p-1022

	if v < minNormal {
		return math.Log(v*0x1p52) - 52*math.Ln2
	}

	return math.Log(v)
}
