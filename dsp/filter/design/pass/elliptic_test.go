package pass

import (
	"errors"
	"fmt"
	"math"
	"testing"
)

// TestElliptic_Envelope checks both ripple bands on a dense grid with every
// extremum refined: the passband spans exactly [−R, 0] dB with N−1 interior
// extrema, |H(fc)| = −R, the DC (Nyquist) gain is 0 dB for odd and −R for
// even N, |H| = −As at the reported stopband edge and the stopband maximum
// beyond it is exactly −As.
func TestElliptic_Envelope(t *testing.T) {
	const sr = 48000.0

	specs := [][2]float64{{0.1, 40}, {0.5, 60}, {1, 80}, {3, 40}, {0.01, 100}}

	for _, hp := range []bool{false, true} {
		for _, fc := range []float64{100, 1000, 10000} {
			for _, spec := range specs {
				rp, as := spec[0], spec[1]

				for order := 1; order <= 10; order++ {
					name := fmt.Sprintf("hp=%v/fc=%g/R=%g/As=%g/N=%d", hp, fc, rp, as, order)

					var (
						sections = mustDesign(EllipticLP(fc, order, rp, as, sr))
						edge, _  = EllipticLPStopbandEdge(fc, order, rp, as, sr)
					)

					if hp {
						sections = mustDesign(EllipticHP(fc, order, rp, as, sr))
						edge, _ = EllipticHPStopbandEdge(fc, order, rp, as, sr)
					}

					tol := specTol(fc, sr)

					if got := cascadeMagDB(sections, fc, sr); math.Abs(got+rp) > tol {
						t.Errorf("%s: |H(fc)| = %.12f dB, want %.12f", name, got, -rp)
					}

					passEnd := 0.0
					if hp {
						passEnd = sr / 2
					}

					pass := scanPassband(sections, fc, sr, hp, 20000)
					if math.Abs(pass.maxDB) > tol || math.Abs(pass.minDB+rp) > tol {
						t.Errorf("%s: passband [%.12f, %.12f] dB, want [%g, 0]", name, pass.minDB, pass.maxDB, -rp)
					}

					if got := pass.maxima + pass.minima; got != order-1 {
						t.Errorf("%s: %d interior passband extrema, want %d", name, got, order-1)
					}

					want := 0.0
					if order%2 == 0 {
						want = -rp
					}

					if got := cascadeMagDB(sections, passEnd, sr); math.Abs(got-want) > tol {
						t.Errorf("%s: passband-end gain %.12f dB, want %.12f", name, got, want)
					}

					// Stopband values sit at a gain of 10^(−As/20), where the same
					// absolute rounding weighs 10^(As/20) times more in relative
					// terms; scale the tolerance by its square root.
					stopTol := tol * math.Pow(10, as/40)

					if got := cascadeMagDB(sections, edge, sr); math.Abs(got+as) > stopTol {
						t.Errorf("%s: |H(stopband edge %.4f Hz)| = %.12f dB, want %.12f", name, edge, got, -as)
					}

					proto, _ := ellipticPrototype(order, rp, as)

					stop := scanStopband(sections, fc, proto.stopEdge, sr, 1e-9*math.Pow(10, as/40), hp, 20000)
					if math.Abs(stop.maxDB+as) > stopTol {
						t.Errorf("%s: stopband max %.12f dB at %.4f Hz, want %.12f", name, stop.maxDB, stop.maxFreq, -as)
					}

					// Interior stopband maxima between the zeros, as for Chebyshev II.
					if want := (order - 1) / 2; stop.maxima != want {
						t.Errorf("%s: %d interior stopband maxima, want %d", name, stop.maxima, want)
					}
				}
			}
		}
	}
}

// TestElliptic_SelectiveSpec covers the spec that returned nil before K′ was
// taken from EllipK(k1): R = 0.01 dB, As = 150 dB, N = 6.
func TestElliptic_SelectiveSpec(t *testing.T) {
	const sr = 48000.0

	for _, hp := range []bool{false, true} {
		design := EllipticLP
		if hp {
			design = EllipticHP
		}

		sections, err := design(1000, 6, 0.01, 150, sr)
		if err != nil {
			t.Fatalf("hp=%v: %v", hp, err)
		}

		if got := cascadeMagDB(sections, 1000, sr); math.Abs(got+0.01) > 1e-9 {
			t.Errorf("hp=%v: |H(fc)| = %.12f dB, want -0.01", hp, got)
		}
	}
}

// TestElliptic_SectionGains checks the gain split: every section has unity
// gain at DC (Nyquist for highpass) except the first, which carries the
// overall 1/sqrt(1+ε²) of an even order.
func TestElliptic_SectionGains(t *testing.T) {
	const sr = 48000.0

	for _, hp := range []bool{false, true} {
		for order := 1; order <= 9; order++ {
			sections := mustDesign(EllipticLP(1000, order, 1, 60, sr))
			edge := 0.0

			if hp {
				sections = mustDesign(EllipticHP(1000, order, 1, 60, sr))
				edge = sr / 2
			}

			for i, s := range sections {
				want := 0.0
				if i == 0 && order%2 == 0 {
					want = -1
				}

				if got := s.MagnitudeDB(edge, sr); math.Abs(got-want) > tol {
					t.Errorf("hp=%v N=%d section %d: passband gain %.12f dB, want %g", hp, order, i, got, want)
				}
			}
		}
	}
}

// TestElliptic_PairsNearestZero checks that the highest-Q pole shares its
// section with the zero nearest to the passband edge. Before the fix the
// highest-Q pole got the farthest zero.
func TestElliptic_PairsNearestZero(t *testing.T) {
	for _, order := range []int{4, 5, 6, 7, 8} {
		assertZerosDescend(t, mustDesign(EllipticLP(1000, order, 1, 60, 48000)), false)
		assertZerosDescend(t, mustDesign(EllipticHP(1000, order, 1, 60, 48000)), true)
	}
}

// TestElliptic_OrderBound checks that every order up to MaxEllipticOrder
// designs for typical specs and that higher orders are rejected.
func TestElliptic_OrderBound(t *testing.T) {
	const sr = 48000.0

	for _, spec := range [][2]float64{{0.01, 40}, {0.1, 60}, {1, 80}, {3, 120}} {
		for order := 1; order <= MaxEllipticOrder; order++ {
			sections, err := EllipticLP(1000, order, spec[0], spec[1], sr)
			if err != nil {
				t.Errorf("R=%g As=%g N=%d: %v", spec[0], spec[1], order, err)
				continue
			}

			for _, s := range sections {
				assertStableSection(t, s)
			}

			if got := cascadeMagDB(sections, 1000, sr); math.Abs(got+spec[0]) > 1e-6 {
				t.Errorf("R=%g As=%g N=%d: |H(fc)| = %.9f dB", spec[0], spec[1], order, got)
			}
		}
	}

	if _, err := EllipticLP(1000, MaxEllipticOrder+1, 1, 60, sr); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("order %d: err = %v, want ErrInvalidParams", MaxEllipticOrder+1, err)
	}
}
