package pass

import (
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"sort"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// ErrInvalidParams is returned (wrapped, with context) when a designer is
// given parameters it cannot design for. Test for it with [errors.Is].
var ErrInvalidParams = errors.New("pass: invalid parameters")

// MaxOrder is the highest filter order accepted by the Butterworth,
// Linkwitz-Riley, Chebyshev I and Chebyshev II designers.
const MaxOrder = 64

// defaultQ is the Butterworth quality factor used when no usable Q is given.
const defaultQ = 1 / math.Sqrt2

// validPassband reports whether freq and sampleRate describe a designable
// corner frequency: both finite, sampleRate positive and freq strictly inside
// (0, Nyquist). Non-finite inputs are rejected explicitly because every
// ordered comparison against NaN is false, which would otherwise let NaN slip
// through into the coefficients.
func validPassband(freq, sampleRate float64) bool {
	if sampleRate <= 0 || math.IsNaN(sampleRate) || math.IsInf(sampleRate, 0) {
		return false
	}

	if freq <= 0 || freq >= sampleRate/2 || math.IsNaN(freq) || math.IsInf(freq, 0) {
		return false
	}

	return true
}

// validateDesign checks the parameters every cascade designer shares.
func validateDesign(freq float64, order, minOrder, maxOrder int, sampleRate float64) error {
	if order < minOrder || order > maxOrder {
		return fmt.Errorf("%w: order %d outside [%d, %d]", ErrInvalidParams, order, minOrder, maxOrder)
	}

	if !(sampleRate > 0) || math.IsInf(sampleRate, 0) {
		return fmt.Errorf("%w: sample rate %v must be finite and positive", ErrInvalidParams, sampleRate)
	}

	if !validPassband(freq, sampleRate) {
		return fmt.Errorf("%w: frequency %v outside (0, %v)", ErrInvalidParams, freq, sampleRate/2)
	}

	return nil
}

// validatePositiveDB checks a ripple or attenuation argument given in dB.
func validatePositiveDB(name string, v float64) error {
	if !(v > 0) || math.IsInf(v, 0) {
		return fmt.Errorf("%w: %s %v dB must be finite and positive", ErrInvalidParams, name, v)
	}

	return nil
}

// checkDesign rejects a design that float64 cannot represent: coefficients
// that overflowed or became NaN, a numerator that vanished, or a pole that
// rounding moved onto or outside the unit circle (stability triangle
// |A2| < 1, |A1| < 1 + A2). The last two happen for edge frequencies so
// close to DC or Nyquist that the poles round to z = ±1.
func checkDesign(sections []biquad.Coefficients) error {
	for i, s := range sections {
		for _, v := range [...]float64{s.B0, s.B1, s.B2, s.A1, s.A2} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("%w: section %d has non-finite coefficients", ErrInvalidParams, i)
			}
		}

		if s.B0 == 0 && s.B1 == 0 && s.B2 == 0 {
			return fmt.Errorf("%w: section %d has a vanishing numerator (edge too close to DC or Nyquist)", ErrInvalidParams, i)
		}

		if !(math.Abs(s.A2) < 1) || !(math.Abs(s.A1) < 1+s.A2) {
			return fmt.Errorf("%w: section %d is not strictly stable after rounding (edge too close to DC or Nyquist)", ErrInvalidParams, i)
		}
	}

	return nil
}

// normalizedQ clamps an unusable quality factor to the Butterworth default.
func normalizedQ(q float64) float64 {
	if q <= 0 || math.IsNaN(q) || math.IsInf(q, 0) {
		return defaultQ
	}

	return q
}

// prewarp returns the bilinear-transform pre-warped analog frequency
// tan(π·freq/sampleRate) for the s = (z−1)/(z+1) convention used throughout
// this package.
func prewarp(freq, sampleRate float64) float64 {
	return math.Tan(math.Pi * freq / sampleRate)
}

// butterworthQ returns the quality factor for a Butterworth filter section.
// index ranges from 0 to (order/2 - 1) for the biquad sections.
func butterworthQ(order, index int) float64 {
	theta := math.Pi * float64(2*index+1) / (2 * float64(order))

	s := math.Sin(theta)
	if s == 0 {
		return 1 / math.Sqrt2 // default Q
	}

	return 1 / (2 * s)
}

// butterworthFirstOrderLP designs a first-order lowpass Butterworth section.
// Callers validate the parameters first.
func butterworthFirstOrderLP(freq, sampleRate float64) biquad.Coefficients {
	k := prewarp(freq, sampleRate)
	norm := 1 / (1 + k)

	return biquad.Coefficients{
		B0: k * norm,
		B1: k * norm,
		B2: 0,
		A1: (k - 1) * norm,
		A2: 0,
	}
}

// butterworthFirstOrderHP designs a first-order highpass Butterworth section.
// Callers validate the parameters first.
func butterworthFirstOrderHP(freq, sampleRate float64) biquad.Coefficients {
	k := prewarp(freq, sampleRate)
	norm := 1 / (1 + k)

	return biquad.Coefficients{
		B0: norm,
		B1: -norm,
		B2: 0,
		A1: (k - 1) * norm,
		A2: 0,
	}
}

// protoSection is one section of a normalised analog lowpass prototype: a
// pole with positive imaginary part standing for a conjugate pair, or a real
// pole for a first-order section. zero is the imaginary-axis zero frequency
// of the pair (zeros at ±j·zero); zero == 0 means both zeros lie at infinity.
type protoSection struct {
	pole complex128
	zero float64
}

// q returns the quality factor of the section's pole pair, or 0 for a real
// pole. It is invariant under lowpass scaling and the LP→HP transform.
func (s protoSection) q() float64 {
	if imag(s.pole) == 0 {
		return 0
	}

	return cmplx.Abs(s.pole) / (-2 * real(s.pole))
}

// prototype is a normalised analog lowpass prototype. gain is the overall
// passband gain at DC: 1 for monotone-passband families and odd orders,
// 1/sqrt(1+ε²) for even-order equiripple-passband families.
type prototype struct {
	sections []protoSection
	gain     float64
}

// scale multiplies every pole and zero by f, moving the prototype's
// frequency axis so that prototype frequency w becomes f·w.
func (p prototype) scale(f float64) prototype {
	out := prototype{sections: make([]protoSection, len(p.sections)), gain: p.gain}
	for i, s := range p.sections {
		out.sections[i] = protoSection{pole: s.pole * complex(f, 0), zero: s.zero * f}
	}

	return out
}

// sortSections puts the sections into the package's documented order:
// ascending pole Q, with the first-order section (real pole) last.
func sortSections(secs []protoSection) {
	sort.SliceStable(secs, func(i, j int) bool {
		qi, qj := secs[i].q(), secs[j].q()
		if (qi == 0) != (qj == 0) {
			return qj == 0
		}

		return qi < qj
	})
}

// pairZeros assigns each zero frequency to the pole it lies nearest to,
// starting with the highest-Q pole. poles holds the upper-half-plane poles
// (and the real pole for odd orders, which never gets a finite zero).
func pairZeros(poles []complex128, zeros []float64) []protoSection {
	secs := make([]protoSection, len(poles))
	for i, p := range poles {
		secs[i] = protoSection{pole: p}
	}

	order := make([]int, 0, len(poles))
	for i, p := range poles {
		if imag(p) != 0 {
			order = append(order, i)
		}
	}

	sort.SliceStable(order, func(a, b int) bool { return secs[order[a]].q() > secs[order[b]].q() })

	used := make([]bool, len(zeros))

	for _, idx := range order {
		best, bestDist := -1, math.Inf(1)

		for j, z := range zeros {
			if used[j] {
				continue
			}

			if d := cmplx.Abs(poles[idx] - complex(0, z)); d < bestDist {
				best, bestDist = j, d
			}
		}

		if best >= 0 {
			used[best] = true
			secs[idx].zero = zeros[best]
		}
	}

	return secs
}

// digital maps the prototype to biquad sections through the bilinear
// transform s = (z−1)/(z+1) at the pre-warped analog edge wc. Each section is
// normalised to unity gain at its passband extreme (DC for lowpass, Nyquist
// for highpass); the prototype's residual passband gain is applied to the
// first section.
func (p prototype) digital(wc float64, highpass bool) ([]biquad.Coefficients, error) {
	secs := append([]protoSection(nil), p.sections...)
	sortSections(secs)

	out := make([]biquad.Coefficients, 0, len(secs))
	for _, s := range secs {
		out = append(out, bilinearSection(s, wc, highpass))
	}

	if len(out) > 0 {
		out[0].B0 *= p.gain
		out[0].B1 *= p.gain
		out[0].B2 *= p.gain
	}

	if err := checkDesign(out); err != nil {
		return nil, err
	}

	return out, nil
}

// bilinearSection transforms one prototype section. For a lowpass the analog
// pole is wc·p and a finite zero wc·zero; for a highpass (s → wc/s) they are
// wc/p and wc/zero, and zeros at infinity move to s = 0.
func bilinearSection(s protoSection, wc float64, highpass bool) biquad.Coefficients {
	var pa complex128
	if highpass {
		pa = complex(wc, 0) / s.pole
	} else {
		pa = complex(wc, 0) * s.pole
	}

	sigma := -real(pa)

	if imag(s.pole) == 0 {
		// First order: (z−1) + σ(z+1) in the denominator.
		norm := 1 / (1 + sigma)
		if highpass {
			return biquad.Coefficients{B0: norm, B1: -norm, A1: (sigma - 1) * norm}
		}

		return biquad.Coefficients{B0: sigma * norm, B1: sigma * norm, A1: (sigma - 1) * norm}
	}

	omega := math.Abs(imag(pa))
	m2 := sigma*sigma + omega*omega
	a0 := 1 + 2*sigma + m2
	a1 := (2*m2 - 2) / a0
	a2 := (1 - 2*sigma + m2) / a0

	if s.zero == 0 {
		if highpass {
			g := 1 / a0
			return biquad.Coefficients{B0: g, B1: -2 * g, B2: g, A1: a1, A2: a2}
		}

		g := m2 / a0

		return biquad.Coefficients{B0: g, B1: 2 * g, B2: g, A1: a1, A2: a2}
	}

	var om float64
	if highpass {
		om = wc / s.zero
	} else {
		om = wc * s.zero
	}

	om2 := om * om

	// Analog (s² + Ω²): lowpass sections scaled by m2/Ω² for unity DC gain;
	// highpass sections already have unity gain at s = ∞ (Nyquist).
	g := 1 / a0
	if !highpass {
		g = m2 / (om2 * a0)
	}

	return biquad.Coefficients{
		B0: g * (1 + om2),
		B1: g * (2*om2 - 2),
		B2: g * (1 + om2),
		A1: a1,
		A2: a2,
	}
}

// dbToMinusOne returns 10^(db/10) − 1 without cancellation for small db.
func dbToMinusOne(db float64) float64 {
	return math.Expm1(math.Ln10 * db / 10.0)
}
