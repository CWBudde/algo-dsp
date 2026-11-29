package pass

import (
	"fmt"
	"math"
	"testing"
)

// TestChebyshev1_RippleEnvelope checks the defining properties on a dense
// grid with every extremum refined: the passband spans exactly
// [−rippleDB, 0] dB, |H(fc)| = −rippleDB for odd and even orders, the
// passband has N−1 interior extrema, the transition band is monotone, and
// the DC (Nyquist for highpass) gain is 0 dB for odd and −rippleDB for even N.
func TestChebyshev1_RippleEnvelope(t *testing.T) {
	const sr = 48000.0

	for _, hp := range []bool{false, true} {
		for _, fc := range []float64{100, 1000, 10000} {
			for _, ripple := range []float64{0.01, 0.1, 0.5, 1, 3} {
				for order := 1; order <= 12; order++ {
					name := fmt.Sprintf("hp=%v/fc=%g/R=%g/N=%d", hp, fc, ripple, order)

					var sections = mustDesign(Chebyshev1LP(fc, order, ripple, sr))
					if hp {
						sections = mustDesign(Chebyshev1HP(fc, order, ripple, sr))
					}

					tol := specTol(fc, sr)

					if got := cascadeMagDB(sections, fc, sr); math.Abs(got+ripple) > tol {
						t.Errorf("%s: |H(fc)| = %.12f dB, want %.12f", name, got, -ripple)
					}

					st := scanPassband(sections, fc, sr, hp, 20000)
					if math.Abs(st.maxDB) > tol {
						t.Errorf("%s: passband max %.12f dB at %.3f Hz, want 0", name, st.maxDB, st.maxFreq)
					}

					if math.Abs(st.minDB+ripple) > tol {
						t.Errorf("%s: passband min %.12f dB at %.3f Hz, want %.12f", name, st.minDB, st.minFreq, -ripple)
					}

					if got := st.maxima + st.minima; got != order-1 {
						t.Errorf("%s: %d interior passband extrema, want %d", name, got, order-1)
					}

					edge := 0.0
					if hp {
						edge = sr / 2
					}

					want := 0.0
					if order%2 == 0 {
						want = -ripple
					}

					if got := cascadeMagDB(sections, edge, sr); math.Abs(got-want) > tol {
						t.Errorf("%s: passband-end gain %.12f dB, want %.12f", name, got, want)
					}

					slo, shi := fc, sr/2*0.999
					if hp {
						slo, shi = 1, fc
					}

					if v := monotoneViolation(sections, slo, shi, sr, 4000, hp); v > tol {
						t.Errorf("%s: transition/stopband not monotone (rises by %.3g dB)", name, v)
					}
				}
			}
		}
	}
}

// TestChebyshev1_RippleIsDecibels pins the parameter meaning: a larger
// rippleDB gives a larger ripple, and the stopband attenuation one octave
// above fc follows the analytic 10·log10(1 + ε²·T_N²(Ω)) with the warped Ω.
func TestChebyshev1_RippleIsDecibels(t *testing.T) {
	const (
		sr    = 48000.0
		fc    = 1000.0
		order = 5
	)

	prev := math.Inf(1)

	for _, ripple := range []float64{0.1, 0.5, 1, 2, 3} {
		sections := mustDesign(Chebyshev1LP(fc, order, ripple, sr))

		f := 2 * fc
		omega := math.Tan(math.Pi*f/sr) / math.Tan(math.Pi*fc/sr)
		eps2 := math.Pow(10, ripple/10) - 1
		tn := math.Cosh(order * math.Acosh(omega))
		want := -10 * math.Log10(1+eps2*tn*tn)

		got := cascadeMagDB(sections, f, sr)
		if math.Abs(got-want) > tol {
			t.Errorf("R=%g: |H(2fc)| = %.12f dB, want %.12f", ripple, got, want)
		}

		if !(got < prev) {
			t.Errorf("R=%g: stopband %.3f dB not deeper than for a smaller ripple (%.3f dB)", ripple, got, prev)
		}

		prev = got
	}
}
