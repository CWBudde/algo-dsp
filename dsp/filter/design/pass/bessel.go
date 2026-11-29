package pass

import (
	"fmt"
	"math"
	"math/big"
	"math/cmplx"
	"sync"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// MaxBesselOrder is the highest order accepted by the Bessel designers.
const MaxBesselOrder = 25

// BesselLP designs a lowpass Bessel (Thomson) cascade with its −3.01 dB point
// at freq.
//
// The analog prototype has a maximally flat group delay at DC. The bilinear
// transform warps the frequency axis, so the digital filter's group delay is
// only approximately flat, and the approximation degrades as freq approaches
// Nyquist; it does not keep a constant delay across the passband.
//
// The order must lie in [1, [MaxBesselOrder]]. Sections are ordered by
// ascending Q; for odd orders the last section is first-order. Errors wrap
// [ErrInvalidParams].
func BesselLP(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	return bessel("BesselLP", freq, order, sampleRate, false)
}

// BesselHP designs a highpass Bessel cascade with its −3.01 dB point at freq.
//
// It applies the LP→HP transform s → ωc/s to the Bessel prototype, which
// mirrors the magnitude response but does not preserve the flat group delay:
// the highpass has no maximally flat delay anywhere in its passband. Choose it
// for its gentle, overshoot-free magnitude transition, not for its phase.
//
// Everything else is as for [BesselLP].
func BesselHP(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	return bessel("BesselHP", freq, order, sampleRate, true)
}

func bessel(name string, freq float64, order int, sampleRate float64, highpass bool) ([]biquad.Coefficients, error) {
	if err := validateDesign(freq, order, 1, MaxBesselOrder, sampleRate); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	proto, err := besselPrototype(order)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	sections, err := proto.digital(prewarp(freq, sampleRate), highpass)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	return sections, nil
}

// besselCache holds the prototype of each order, computed on first use: the
// extended-precision root polish costs about a millisecond at order 25.
var besselCache [MaxBesselOrder + 1]struct {
	once  sync.Once
	proto prototype
	err   error
}

// besselPrototype returns the Bessel lowpass prototype normalised to a
// −3.01 dB point at ω = 1 (scipy besselap norm="mag").
func besselPrototype(order int) (prototype, error) {
	if order < 1 || order > MaxBesselOrder {
		return prototype{}, fmt.Errorf("%w: Bessel order %d outside [1, %d]", ErrInvalidParams, order, MaxBesselOrder)
	}

	c := &besselCache[order]
	c.once.Do(func() { c.proto, c.err = computeBesselPrototype(order) })

	return c.proto, c.err
}

func computeBesselPrototype(order int) (prototype, error) {
	roots, err := besselDelayRoots(order)
	if err != nil {
		return prototype{}, err
	}

	w3 := besselOmega3dB(roots)

	p := prototype{gain: 1}

	for _, r := range roots {
		switch {
		case imag(r) > 0:
			p.sections = append(p.sections, protoSection{pole: r / complex(w3, 0)})
		case imag(r) == 0:
			p.sections = append(p.sections, protoSection{pole: complex(real(r)/w3, 0)})
		}
	}

	if len(p.sections) != (order+1)/2 {
		return prototype{}, fmt.Errorf("%w: Bessel root finder did not separate %d roots", ErrInvalidParams, order)
	}

	return p, nil
}

// besselDelayRoots returns the roots of the reverse Bessel polynomial
//
//	θ_N(s) = Σ_k (2N−k)! / (2^(N−k) · k! · (N−k)!) · s^k,
//
// the poles of the delay-normalised Bessel filter θ_N(0)/θ_N(s), whose group
// delay at DC is 1 s. They are found by Aberth–Ehrlich iteration with Newton
// polishing. For odd N the real root is returned with an imaginary part of
// exactly zero; callers use only the upper-half-plane member of each pair.
func besselDelayRoots(order int) ([]complex128, error) {
	n := order

	// Ascending coefficients a[k]; a[n] = 1, a[k-1] = a[k]·(2n−k+1)·k / (2·(n−k+1)).
	a := make([]float64, n+1)

	a[n] = 1
	for k := n; k >= 1; k-- {
		a[k-1] = a[k] * float64(2*n-k+1) * float64(k) / (2 * float64(n-k+1))
	}

	// Evaluate θ_N and θ_N' by the three-term recurrence
	// θ_n = (2n−1)·θ_{n−1} + s²·θ_{n−2}, θ_0 = 1, θ_1 = s + 1. In double
	// precision θ_N still cancels heavily near its roots, so this stage only
	// locates them; besselPolish supplies the accuracy.
	eval := func(s complex128) (complex128, complex128) {
		pPrev, p := complex(1, 0), s+1
		dPrev, d := complex(0, 0), complex(1, 0)
		s2 := s * s

		for k := 2; k <= n; k++ {
			c := complex(float64(2*k-1), 0)
			pNext := c*p + s2*pPrev
			dNext := c*d + 2*s*pPrev + s2*dPrev
			pPrev, p = p, pNext
			dPrev, d = d, dNext
		}

		if n == 0 {
			return pPrev, dPrev
		}

		return p, d
	}

	// Start on a left-half-plane arc whose radius is the geometric mean of
	// the root magnitudes, |Π r_k| = a[0].
	rho := math.Pow(a[0], 1/float64(n))
	z := make([]complex128, n)

	for k := range z {
		theta := math.Pi/2 + math.Pi*(float64(k)+0.5)/float64(n)
		z[k] = cmplx.Rect(rho, theta)
	}

	// The iteration converges cubically until rounding noise dominates, which
	// for the highest orders happens well above 1e-14; it then only has to
	// leave each estimate closer to its own root than to any other, which the
	// extended-precision Newton polish below verifies.
	const (
		maxIter  = 200
		stopStep = 1e-14
	)

	for range maxIter {
		maxStep := 0.0

		for i := range z {
			p, dp := eval(z[i])
			if p == 0 {
				continue
			}

			ratio := p / dp

			var sum complex128

			for j := range z {
				if j != i {
					sum += 1 / (z[i] - z[j])
				}
			}

			step := ratio / (1 - ratio*sum)
			z[i] -= step

			if s := cmplx.Abs(step) / math.Max(cmplx.Abs(z[i]), 1); s > maxStep {
				maxStep = s
			}
		}

		if maxStep < stopStep {
			break
		}
	}

	// Polish each root by Newton steps evaluated in extended precision, then
	// make sure no two starts converged to the same root.
	for i := range z {
		var ok bool
		if z[i], ok = besselPolish(n, z[i]); !ok {
			return nil, fmt.Errorf("%w: Bessel root polish did not converge for order %d", ErrInvalidParams, order)
		}
	}

	for i := range z {
		for j := range i {
			if cmplx.Abs(z[i]-z[j]) < 1e-6 {
				return nil, fmt.Errorf("%w: Bessel root finder merged two roots for order %d", ErrInvalidParams, order)
			}
		}
	}

	// The real root of an odd-order polynomial.
	if n%2 != 0 {
		best := 0
		for i := range z {
			if math.Abs(imag(z[i])) < math.Abs(imag(z[best])) {
				best = i
			}
		}

		z[best] = complex(real(z[best]), 0)
	}

	return z, nil
}

// besselOmega3dB returns the frequency at which |θ_N(0)/θ_N(jω)|² = 1/2,
// evaluated in product form for accuracy and found by bisection on the
// monotone magnitude.
func besselOmega3dB(roots []complex128) float64 {
	excess := func(w float64) float64 {
		// log(|θ(jω)|² / θ(0)²) − log 2
		s := -math.Ln2

		for _, r := range roots {
			d := complex(0, w) - r
			s += math.Log((real(d)*real(d) + imag(d)*imag(d)) / (real(r)*real(r) + imag(r)*imag(r)))
		}

		return s
	}

	lo, hi := 0.0, 1.0
	for excess(hi) < 0 {
		lo, hi = hi, 2*hi
	}

	for range 200 {
		mid := 0.5 * (lo + hi)
		if mid <= lo || mid >= hi {
			break
		}

		if excess(mid) < 0 {
			lo = mid
		} else {
			hi = mid
		}
	}

	return 0.5 * (lo + hi)
}

// besselPolishPrec is the mantissa precision in bits of the polishing
// arithmetic; 192 bits leave a wide margin over the cancellation in θ_25.
const besselPolishPrec = 192

// bigComplex is a minimal complex number on math/big floats.
type bigComplex struct{ re, im *big.Float }

func newBigComplex(re, im float64) bigComplex {
	return bigComplex{
		re: new(big.Float).SetPrec(besselPolishPrec).SetFloat64(re),
		im: new(big.Float).SetPrec(besselPolishPrec).SetFloat64(im),
	}
}

func bigF() *big.Float { return new(big.Float).SetPrec(besselPolishPrec) }

func (a bigComplex) add(b bigComplex) bigComplex {
	return bigComplex{bigF().Add(a.re, b.re), bigF().Add(a.im, b.im)}
}

func (a bigComplex) sub(b bigComplex) bigComplex {
	return bigComplex{bigF().Sub(a.re, b.re), bigF().Sub(a.im, b.im)}
}

func (a bigComplex) mul(b bigComplex) bigComplex {
	re := bigF().Sub(bigF().Mul(a.re, b.re), bigF().Mul(a.im, b.im))
	im := bigF().Add(bigF().Mul(a.re, b.im), bigF().Mul(a.im, b.re))

	return bigComplex{re, im}
}

func (a bigComplex) scale(f float64) bigComplex {
	s := bigF().SetFloat64(f)
	return bigComplex{bigF().Mul(a.re, s), bigF().Mul(a.im, s)}
}

func (a bigComplex) div(b bigComplex) bigComplex {
	den := bigF().Add(bigF().Mul(b.re, b.re), bigF().Mul(b.im, b.im))
	re := bigF().Add(bigF().Mul(a.re, b.re), bigF().Mul(a.im, b.im))
	im := bigF().Sub(bigF().Mul(a.im, b.re), bigF().Mul(a.re, b.im))

	return bigComplex{bigF().Quo(re, den), bigF().Quo(im, den)}
}

func (a bigComplex) complex128() complex128 {
	re, _ := a.re.Float64()
	im, _ := a.im.Float64()

	return complex(re, im)
}

// besselPolish refines a root of θ_n by Newton steps in extended precision,
// with θ_n and θ_n' from the same recurrence as besselDelayRoots. It reports
// whether the iteration settled, i.e. a step no longer changed the float64
// value of the root.
func besselPolish(n int, z0 complex128) (complex128, bool) {
	s := newBigComplex(real(z0), imag(z0))
	one := newBigComplex(1, 0)

	// Newton converges quadratically once close; a few dozen steps leave room
	// for a rough start.
	prev := z0

	for range 40 {
		pPrev, p := one, s.add(one)
		dPrev, d := newBigComplex(0, 0), one
		s2 := s.mul(s)

		for k := 2; k <= n; k++ {
			c := float64(2*k - 1)
			pNext := p.scale(c).add(s2.mul(pPrev))
			dNext := d.scale(c).add(s.mul(pPrev).scale(2)).add(s2.mul(dPrev))
			pPrev, p = p, pNext
			dPrev, d = d, dNext
		}

		if d.re.Sign() == 0 && d.im.Sign() == 0 {
			return prev, false
		}

		s = s.sub(p.div(d))

		cur := s.complex128()
		if cur == prev {
			return cur, true
		}

		prev = cur
	}

	return prev, false
}
