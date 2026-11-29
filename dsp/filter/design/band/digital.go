package band

import (
	"math"
	"math/cmplx"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// bandpassSections maps a normalized prototype, scaled by wb, through the
// bandpass bilinear transform s = (1 − 2·cos(w0)·z⁻¹ + z⁻²)/(1 − z⁻²) and
// returns exactly order biquads.
//
// An analog root r becomes the two roots of (1 − r)z² − 2·cos(w0)·z + (1 + r).
// A conjugate pair section therefore yields two biquads, one per square-root
// branch, each holding the same branch for its poles and its zeros. A real
// section yields one biquad. Analog s = 0 maps to z = e^{±j·w0}, where every
// section of the prototype carries the gain g^(n/N) (n = 2 for a pair, 1 for a
// real section, g = 10^(deltaDB/20)); each biquad of a pair is scaled to the
// square root of its section's gain there.
func bandpassSections(proto prototype, w0, wb, deltaDB float64, order int) []biquad.Coefficients {
	out := make([]biquad.Coefficients, 0, order)
	sh := math.Sin(w0 / 2)
	u := complex(-2*sh*sh, -math.Sin(w0)) // e^{−j·w0} − 1 without cancellation
	logGain := ln10over20 * deltaDB / float64(order)
	c0 := math.Cos(w0)

	for _, s := range proto.sections {
		rp := s.pole * complex(wb, 0)
		rq := s.zero * complex(wb, 0)

		if s.real {
			den := [2]float64{-2 * c0 / (1 - real(rp)), (1 + real(rp)) / (1 - real(rp))}
			num := [2]float64{-2 * c0 / (1 - real(rq)), (1 + real(rq)) / (1 - real(rq))}
			out = append(out, scaledBiquad(num, den, u, math.Exp(logGain)))

			continue
		}

		p1, p2 := bandQuadraticRoots(w0, -rp)
		q1, q2 := bandQuadraticRoots(w0, -rq)
		gain := math.Exp(logGain) // sqrt of the pair's gain g^(2/N)

		out = append(
			out,
			scaledBiquad(monic(q1), monic(p1), u, gain),
			scaledBiquad(monic(q2), monic(p2), u, gain),
		)
	}

	return out
}

// monic returns [b1, b2] of (1 − r·z⁻¹)(1 − r̄·z⁻¹).
func monic(r complex128) [2]float64 {
	return [2]float64{-2 * real(r), real(r)*real(r) + imag(r)*imag(r)}
}

// scaledBiquad builds (k + k·n1·z⁻¹ + k·n2·z⁻²)/(1 + d1·z⁻¹ + d2·z⁻²) with k
// chosen so that the magnitude at z⁻¹ = 1 + u equals gain.
func scaledBiquad(num, den [2]float64, u complex128, gain float64) biquad.Coefficients {
	k := gain * cmplx.Abs(monicAt(den, u)) / cmplx.Abs(monicAt(num, u))

	return biquad.Coefficients{B0: k, B1: k * num[0], B2: k * num[1], A1: den[0], A2: den[1]}
}

// monicAt evaluates 1 + c1·z⁻¹ + c2·z⁻² at z⁻¹ = 1 + u as
// (1 + c1 + c2) + (c1 + 2·c2)·u + c2·u². Near z = 1 both sums are exact
// (c1 ≈ −2, c2 ≈ 1) and u is small, so the result keeps its relative accuracy
// where the direct evaluation would cancel to a few significant digits.
func monicAt(c [2]float64, u complex128) complex128 {
	return complex((1+c[0])+c[1], 0) + complex(c[0]+2*c[1], 0)*u + complex(c[1], 0)*u*u
}

// bandQuadraticRoots solves (1+v)z² − 2·cos(w0)·z + (1−v) = 0 and returns
// the roots (c + δ)/(1 + v) and (c − δ)/(1 + v), δ = sqrt(v² − sin²w0), in
// that order. sin(w0)² replaces 1 − cos(w0)² to avoid cancellation near DC
// and Nyquist, and the root whose numerator would cancel is taken from the
// product of the roots, (1 − v)/(1 + v), without changing which branch is
// returned first.
func bandQuadraticRoots(w0 float64, v complex128) (complex128, complex128) {
	sine := math.Sin(w0)
	delta := cmplx.Sqrt(v*v - complex(sine*sine, 0))
	cosine := complex(math.Cos(w0), 0)
	plus, minus := cosine+delta, cosine-delta

	if cmplx.Abs(plus) >= cmplx.Abs(minus) {
		return plus / (1 + v), (1 - v) / plus
	}

	return (1 - v) / minus, minus / (1 + v)
}
