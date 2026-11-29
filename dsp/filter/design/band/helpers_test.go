package band

import (
	"math"
	"math/cmplx"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

const testSR = 48000.0

// absEqual reports whether |a-b| <= tol.
func absEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

// relEqual reports whether |a-b| <= tol*max(|a|, |b|).
func relEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol*math.Max(math.Abs(a), math.Abs(b))
}

// cascadeResponse evaluates the cascaded frequency response of biquad sections.
func cascadeResponse(sections []biquad.Coefficients, freqHz, sampleRate float64) complex128 {
	h := complex(1, 0)
	for i := range sections {
		h *= sections[i].Response(freqHz, sampleRate)
	}

	return h
}

// cascadeMagnitude returns the cascaded linear magnitude response, evaluated
// accurately for poles and zeros close to z = 1: with u = z⁻¹ − 1,
//
//	1 + a1·z⁻¹ + a2·z⁻² = (1 + a1 + a2) + (a1 + 2·a2)·u + a2·u²,
//
// where u = −2·sin²(w/2) − j·sin(w) carries no cancellation and the two sums
// are exact for a1 ≈ −2, a2 ≈ 1 (Sterbenz). The textbook evaluation loses
// about eps/|1 − p|² there, which for f0 = 31.5 Hz at 384 kHz exceeds the
// tolerances these tests assert.
func cascadeMagnitude(sections []biquad.Coefficients, freqHz, sampleRate float64) float64 {
	w := 2 * math.Pi * freqHz / sampleRate
	sh := math.Sin(w / 2)
	u := complex(-2*sh*sh, -math.Sin(w))

	poly := func(c0, c1, c2 float64) complex128 {
		return complex((c0+c1)+c2, 0) + complex(c1+2*c2, 0)*u + complex(c2, 0)*u*u
	}

	mag := 1.0
	for _, s := range sections {
		mag *= cmplx.Abs(poly(s.B0, s.B1, s.B2)) / cmplx.Abs(poly(1, s.A1, s.A2))
	}

	return mag
}

// cascadeMagnitudeDB returns the cascaded magnitude response in dB.
func cascadeMagnitudeDB(sections []biquad.Coefficients, freqHz, sampleRate float64) float64 {
	return 20 * math.Log10(cascadeMagnitude(sections, freqHz, sampleRate))
}

// coefficientTol returns the relative magnitude error at freqHz that rounding
// each stored coefficient by a few ulps can cause: 8·eps·Σ κ over all
// numerator and denominator polynomials, with κ = Σ|c_i| / |P(e^{jw})| the
// condition number of evaluating P from its coefficients. Below 1e-9 it
// returns 1e-9. Low, narrow bands push poles and zeros so close to the unit
// circle that no set of double-precision direct-form coefficients matches
// the ideal filter to 1e-9; this bound separates that representation limit
// from design error.
func coefficientTol(sections []biquad.Coefficients, freqHz, sampleRate float64) float64 {
	w := 2 * math.Pi * freqHz / sampleRate
	sh := math.Sin(w / 2)
	u := complex(-2*sh*sh, -math.Sin(w))

	kappa := 0.0

	for _, s := range sections {
		for _, c := range [][3]float64{{s.B0, s.B1, s.B2}, {1, s.A1, s.A2}} {
			p := complex((c[0]+c[1])+c[2], 0) + complex(c[1]+2*c[2], 0)*u + complex(c[2], 0)*u*u
			kappa += (math.Abs(c[0]) + math.Abs(c[1]) + math.Abs(c[2])) / cmplx.Abs(p)
		}
	}

	return math.Max(1e-9, 8*2.2e-16*kappa)
}

// assertStable checks that every pole of every section lies strictly inside
// the unit circle, including first-order sections (A2 == 0), and that every
// coefficient is finite.
func assertStable(t *testing.T, sections []biquad.Coefficients) {
	t.Helper()

	for i, s := range sections {
		for _, v := range []float64{s.B0, s.B1, s.B2, s.A1, s.A2} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("section %d: non-finite coefficient %+v", i, s)
			}
		}

		// Roots of z² + A1·z + A2.
		disc := complex(s.A1*s.A1-4*s.A2, 0)
		r1 := (complex(-s.A1, 0) + cmplx.Sqrt(disc)) / 2
		r2 := (complex(-s.A1, 0) - cmplx.Sqrt(disc)) / 2

		if cmplx.Abs(r1) >= 1 || cmplx.Abs(r2) >= 1 {
			t.Errorf("section %d: pole radius %.17g / %.17g >= 1 (%+v)", i, cmplx.Abs(r1), cmplx.Abs(r2), s)
		}
	}
}

// geometricEdges returns the two digital band edges w1 < w0 < w2 with
// tan(w1/2)·tan(w2/2) = tan²(w0/2) and w2 − w1 = dw.
func geometricEdges(w0, dw float64) (float64, float64) {
	t0 := math.Tan(w0 / 2)
	d := math.Tan(dw/2) * (1 + t0*t0)
	t2 := (d + math.Sqrt(d*d+4*t0*t0)) / 2
	t1 := t0 * t0 / t2

	return 2 * math.Atan(t1), 2 * math.Atan(t2)
}

// crossing bisects for the frequency in (lo, hi) where |H| crosses level,
// assuming a single crossing.
func crossing(sections []biquad.Coefficients, sampleRate, lo, hi, level float64) float64 {
	beyond := func(f float64) bool {
		return (cascadeMagnitude(sections, f, sampleRate) > level) == (cascadeMagnitude(sections, lo, sampleRate) > level)
	}

	for range 200 {
		mid := 0.5 * (lo + hi)
		if mid == lo || mid == hi {
			break
		}

		if beyond(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}

	return 0.5 * (lo + hi)
}

// measuredWidth measures the bandwidth in Hz at which |H| crosses level on
// both sides of f0.
func measuredWidth(sections []biquad.Coefficients, f0, sampleRate, level float64) float64 {
	lower := crossing(sections, sampleRate, f0, 1e-9, level)
	upper := crossing(sections, sampleRate, f0, sampleRate/2*(1-1e-12), level)

	return upper - lower
}
