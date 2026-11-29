package pass

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// TestChebyshev2_StopbandEnvelope checks that freq is the stopband edge and
// stopbandDB a real attenuation in dB: |H(fc)| = −As, the stopband maximum
// over [fc, Nyquist] is −As, the stopband has the expected number of
// interior maxima, and the passband is monotone with 0 dB at DC (Nyquist).
func TestChebyshev2_StopbandEnvelope(t *testing.T) {
	const sr = 48000.0

	for _, hp := range []bool{false, true} {
		for _, fc := range []float64{100, 1000, 10000} {
			for _, as := range []float64{10, 20, 40, 60, 80} {
				for order := 1; order <= 12; order++ {
					name := fmt.Sprintf("hp=%v/fc=%g/As=%g/N=%d", hp, fc, as, order)

					var sections = mustDesign(Chebyshev2LP(fc, order, as, sr))
					if hp {
						sections = mustDesign(Chebyshev2HP(fc, order, as, sr))
					}

					tol := specTol(fc, sr)

					if got := cascadeMagDB(sections, fc, sr); math.Abs(got+as) > tol {
						t.Errorf("%s: |H(fc)| = %.12f dB, want %.12f", name, got, -as)
					}

					plo, phi := 0.0, fc
					passEdge := 0.0

					if hp {
						plo, phi = fc, sr/2
						passEdge = sr / 2
					}

					st := scanStopband(sections, fc, 1, sr, tol*math.Pow(10, as/40), hp, 20000)
					if math.Abs(st.maxDB+as) > tol {
						t.Errorf("%s: stopband max %.12f dB at %.3f Hz, want %.12f", name, st.maxDB, st.maxFreq, -as)
					}

					// Even N touches −As again at Nyquist (DC for highpass), odd N has a
					// zero there; the interior maxima sit between the zeros.
					if want := (order - 1) / 2; st.maxima != want {
						t.Errorf("%s: %d interior stopband maxima, want %d", name, st.maxima, want)
					}

					if got := cascadeMagDB(sections, passEdge, sr); math.Abs(got) > tol {
						t.Errorf("%s: passband-end gain %.12f dB, want 0", name, got)
					}

					if v := monotoneViolation(sections, plo, phi, sr, 4000, hp); v > tol {
						t.Errorf("%s: passband not monotone (rises by %.3g dB)", name, v)
					}

					if pass := scanBand(sections, plo, phi, sr, 4000); pass.maxDB > tol {
						t.Errorf("%s: passband exceeds 0 dB: %.3g dB", name, pass.maxDB)
					}
				}
			}
		}
	}
}

// TestChebyshev2_3dBCutoff checks the −3 dB-normalised variants: |H(fc)| is
// −3.0103 dB, and the stopband edge sits at the pre-warped fc/ω₃ (fc·ω₃ for
// the highpass) with |H| = −As there.
func TestChebyshev2_3dBCutoff(t *testing.T) {
	const sr = 48000.0

	minus3 := -10 * math.Log10(2)

	for _, hp := range []bool{false, true} {
		for _, fc := range []float64{100, 1000, 8000} {
			for _, as := range []float64{3.5, 20, 40, 80} {
				for order := 1; order <= 10; order++ {
					name := fmt.Sprintf("hp=%v/fc=%g/As=%g/N=%d", hp, fc, as, order)

					var sections = mustDesign(Chebyshev2LP3dB(fc, order, as, sr))
					if hp {
						sections = mustDesign(Chebyshev2HP3dB(fc, order, as, sr))
					}

					if got := cascadeMagDB(sections, fc, sr); math.Abs(got-minus3) > tol {
						t.Errorf("%s: |H(fc)| = %.12f dB, want %.12f", name, got, minus3)
					}

					w3 := chebyshev2Omega3dB(order, as)

					edge := warpedEdge(fc, 1/w3, sr)
					if hp {
						edge = warpedEdge(fc, w3, sr)
					}

					// The highpass stopband edge can sit below 2 Hz here; scale the
					// tolerance with the lower of the two edges and the stopband
					// level as in the other stopband checks.
					edgeTol := specTol(math.Min(edge, fc), sr) * math.Pow(10, as/40)
					if got := cascadeMagDB(sections, edge, sr); math.Abs(got+as) > edgeTol {
						t.Errorf("%s: |H(stopband edge %.3f Hz)| = %.12f dB, want %.12f", name, edge, got, -as)
					}
				}
			}
		}
	}

	if _, err := Chebyshev2LP3dB(1000, 4, 3, sr); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("As = 3 dB < 3.01 dB: err = %v, want ErrInvalidParams", err)
	}
}

// TestChebyshev2_StopbandIsDecibels pins the parameter meaning against the
// old 1/ε_s interpretation, where 2.0 gave a 7 dB stopband.
func TestChebyshev2_StopbandIsDecibels(t *testing.T) {
	const sr = 48000.0

	for _, as := range []float64{2, 40} {
		sections := mustDesign(Chebyshev2LP(1000, 4, as, sr))

		st := scanStopband(sections, 1000, 1, sr, tol*math.Pow(10, as/40), false, 20000)
		if math.Abs(st.maxDB+as) > tol {
			t.Errorf("As=%g: stopband max %.6f dB, want %.6f", as, st.maxDB, -as)
		}
	}
}

// TestChebyshev2_PairsNearestZero checks that ascending-Q sections carry
// descending zero frequencies, i.e. the highest-Q pole shares its section
// with the zero closest to the passband.
func TestChebyshev2_PairsNearestZero(t *testing.T) {
	sections := mustDesign(Chebyshev2LP(1000, 8, 60, 48000))
	assertZerosDescend(t, sections, false)

	sections = mustDesign(Chebyshev2HP(1000, 8, 60, 48000))
	assertZerosDescend(t, sections, true)
}

// assertZerosDescend checks the pairing on a section list in ascending-Q
// order: the higher the Q, the closer its zero to the passband edge.
func assertZerosDescend(t *testing.T, sections []biquad.Coefficients, hp bool) {
	t.Helper()

	prev := math.Inf(1)
	if hp {
		prev = math.Inf(-1)
	}

	for i, s := range sections {
		if s.B2 == 0 {
			continue
		}

		// Unit-circle zero pair: B1/B0 = −2·cos θ.
		theta := math.Acos(-s.B1 / (2 * s.B0))
		if (!hp && !(theta < prev)) || (hp && !(theta > prev)) {
			t.Errorf("section %d: zero angle %.6f does not continue the expected ordering after %.6f", i, theta, prev)
		}

		prev = theta
	}
}
