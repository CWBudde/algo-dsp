package shelving

import (
	"math"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// ============================================================
// Chebyshev Type I shelving filter tests
// ============================================================

func TestChebyshev1LowShelf_InvalidParams(t *testing.T) {
	tests := []struct {
		name             string
		sr, freq, gainDB float64
		rippleDB         float64
		order            int
	}{
		{"zero sample rate", 0, 1000, 6, 0.5, 2},
		{"negative freq", 48000, -1, 6, 0.5, 2},
		{"freq at Nyquist", 48000, 24000, 6, 0.5, 2},
		{"zero order", 48000, 1000, 6, 0.5, 0},
		{"zero ripple", 48000, 1000, 6, 0, 2},
		{"negative ripple", 48000, 1000, 6, -1, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Chebyshev1LowShelf(tt.sr, tt.freq, tt.gainDB, tt.rippleDB, tt.order)
			if err == nil {
				t.Error("expected error, got nil")
			}
		})
	}
}

func TestChebyshev1HighShelf_InvalidParams(t *testing.T) {
	_, err := Chebyshev1HighShelf(0, 1000, 6, 0.5, 2)
	if err == nil {
		t.Error("expected error for zero sample rate")
	}

	_, err = Chebyshev1HighShelf(48000, 1000, 6, 0, 2)
	if err == nil {
		t.Error("expected error for zero ripple")
	}
}

// ============================================================
// Chebyshev Type I: passthrough at zero gain
// ============================================================

func TestChebyshev1LowShelf_ZeroGain(t *testing.T) {
	sections, err := Chebyshev1LowShelf(testSR, 1000, 0, 0.5, 4)
	if err != nil {
		t.Fatal(err)
	}

	assertIdentitySections(t, sections, 2)
}

// ============================================================
// Chebyshev Type I: section count (same as Butterworth)
// ============================================================

func TestChebyshev1LowShelf_SectionCount(t *testing.T) {
	for _, M := range []int{1, 2, 3, 4, 5, 6, 7, 8} {
		t.Run(orderName(M), func(t *testing.T) {
			sections, err := Chebyshev1LowShelf(testSR, 1000, 6, 0.5, M)
			if err != nil {
				t.Fatal(err)
			}

			expected := (M + 1) / 2
			if len(sections) != expected {
				t.Errorf("order %d: got %d sections, expected %d", M, len(sections), expected)
			}
		})
	}
}

// ============================================================
// Chebyshev Type I: DC and Nyquist gain accuracy
// ============================================================

func TestChebyshev1LowShelf_DCGain(t *testing.T) {
	for _, gainDB := range []float64{-12, -6, 6, 12, 20} {
		t.Run(gainName(gainDB), func(t *testing.T) {
			sections, err := Chebyshev1LowShelf(testSR, 1000, gainDB, 0.5, 4)
			if err != nil {
				t.Fatal(err)
			}

			// Even order: DC sits on the ripple bound, 0.5 dB towards 0 dB.
			dcMag := dcGainDB(sections)
			if want := cheb1DC(gainDB, 0.5, 4); !absClose(dcMag, want, 1e-9) {
				t.Errorf("DC gain = %.12f dB, expected %.12f dB", dcMag, want)
			}
		})
	}
}

func TestChebyshev1LowShelf_NyquistGain(t *testing.T) {
	for _, gainDB := range []float64{-12, -6, 6, 12} {
		t.Run(gainName(gainDB), func(t *testing.T) {
			sections, err := Chebyshev1LowShelf(testSR, 1000, gainDB, 0.5, 4)
			if err != nil {
				t.Fatal(err)
			}

			nyqMag := nyquistGainDB(sections)
			if math.Abs(nyqMag) > 1e-9 {
				t.Errorf("Nyquist gain = %.4f dB, expected ~0 dB", nyqMag)
			}
		})
	}
}

func TestChebyshev1HighShelf_NyquistGain(t *testing.T) {
	for _, gainDB := range []float64{-12, -6, 6, 12, 20} {
		t.Run(gainName(gainDB), func(t *testing.T) {
			sections, err := Chebyshev1HighShelf(testSR, 1000, gainDB, 0.5, 4)
			if err != nil {
				t.Fatal(err)
			}

			nyqMag := nyquistGainDB(sections)
			if want := cheb1DC(gainDB, 0.5, 4); !absClose(nyqMag, want, 1e-9) {
				t.Errorf("Nyquist gain = %.12f dB, expected %.12f dB", nyqMag, want)
			}
		})
	}
}

func TestChebyshev1HighShelf_DCGain(t *testing.T) {
	for _, gainDB := range []float64{-12, -6, 6, 12} {
		t.Run(gainName(gainDB), func(t *testing.T) {
			sections, err := Chebyshev1HighShelf(testSR, 1000, gainDB, 0.5, 4)
			if err != nil {
				t.Fatal(err)
			}

			dcMag := dcGainDB(sections)
			if math.Abs(dcMag) > 1e-9 {
				t.Errorf("DC gain = %.4f dB, expected ~0 dB", dcMag)
			}
		})
	}
}

// ============================================================
// Chebyshev Type I: pole stability
// ============================================================

func TestChebyshev1LowShelf_Stability(t *testing.T) {
	for _, M := range []int{1, 2, 3, 4, 5, 6, 8, 10, 12} {
		t.Run(orderName(M), func(t *testing.T) {
			sections, err := Chebyshev1LowShelf(testSR, 1000, 12, 0.5, M)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)
		})
	}
}

func TestChebyshev1HighShelf_Stability(t *testing.T) {
	for _, M := range []int{1, 2, 3, 4, 5, 6, 8, 10, 12} {
		t.Run(orderName(M), func(t *testing.T) {
			sections, err := Chebyshev1HighShelf(testSR, 1000, 12, 0.5, M)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)
		})
	}
}

// ============================================================
// Chebyshev Type I: order sweep
// ============================================================

func TestChebyshev1LowShelf_VariousOrders(t *testing.T) {
	for _, M := range []int{1, 2, 3, 4, 5, 6, 8, 10, 12} {
		t.Run(orderName(M), func(t *testing.T) {
			sections, err := Chebyshev1LowShelf(testSR, 1000, 12, 0.5, M)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)

			dcMag := dcGainDB(sections)
			if want := cheb1DC(12, 0.5, M); !absClose(dcMag, want, 1e-9) {
				t.Errorf("M=%d: DC gain = %.12f dB, expected %.12f dB", M, dcMag, want)
			}

			nyqMag := nyquistGainDB(sections)
			if math.Abs(nyqMag) > 1e-9 {
				t.Errorf("M=%d: Nyquist gain = %.4f dB, expected ~0 dB", M, nyqMag)
			}
		})
	}
}

// ============================================================
// Chebyshev Type I: steeper transition than Butterworth
// ============================================================

func TestChebyshev1_SteeperTransition(t *testing.T) {
	// For the same order, Chebyshev I should have a steeper transition.
	// We verify this by comparing magnitude at a frequency in the transition
	// region: the Chebyshev I filter should be closer to the shelf gain
	// (for boost low-shelf, higher magnitude in the transition).
	order := 6
	gainDB := 12.0
	freq := 1000.0

	bw, err := ButterworthLowShelf(testSR, freq, gainDB, order)
	if err != nil {
		t.Fatal(err)
	}

	ch, err := Chebyshev1LowShelf(testSR, freq, gainDB, 1.0, order)
	if err != nil {
		t.Fatal(err)
	}

	// Check at a frequency slightly below cutoff (still in the shelf region).
	// Chebyshev should be closer to the full shelf gain.
	fTest := freq * 0.7
	bwMag := cascadeMagnitudeDB(bw, fTest, testSR)
	chMag := cascadeMagnitudeDB(ch, fTest, testSR)

	// For a boost low-shelf, both should be positive and Chebyshev should
	// be higher (closer to 12 dB) in the transition region.
	if chMag <= bwMag {
		t.Errorf("expected Chebyshev steeper: cheby=%.4f dB, butter=%.4f dB at %.0f Hz",
			chMag, bwMag, fTest)
	}
}

// ============================================================
// Chebyshev Type I: extreme gains
// ============================================================

func TestChebyshev1LowShelf_ExtremeGains(t *testing.T) {
	for _, gainDB := range []float64{-30, -20, -6, -1, 1, 6, 20, 30} {
		t.Run(gainName(gainDB), func(t *testing.T) {
			sections, err := Chebyshev1LowShelf(testSR, 1000, gainDB, 0.5, 4)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)

			dcMag := dcGainDB(sections)
			if want := cheb1DC(gainDB, 0.5, 4); !absClose(dcMag, want, 1e-9) {
				t.Errorf("DC gain = %.12f dB, expected %.12f dB", dcMag, want)
			}
		})
	}
}

// ============================================================
// Chebyshev Type I: various ripple values
// ============================================================

func TestChebyshev1LowShelf_VariousRipple(t *testing.T) {
	ripples := []float64{0.1, 0.25, 0.5, 1.0, 2.0, 3.0}
	for _, rip := range ripples {
		name := ftoa(rip) + "dBripple"
		t.Run(name, func(t *testing.T) {
			sections, err := Chebyshev1LowShelf(testSR, 1000, 12, rip, 6)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)

			// Ripples above |gain|/4 = 3 dB would be capped; none here is.
			dcMag := dcGainDB(sections)
			if want := cheb1DC(12, rip, 6); !absClose(dcMag, want, 1e-9) {
				t.Errorf("ripple=%.2f: DC gain = %.12f dB, expected %.12f dB", rip, dcMag, want)
			}

			nyqMag := nyquistGainDB(sections)
			if math.Abs(nyqMag) > 1e-9 {
				t.Errorf("ripple=%.1f: Nyquist gain = %.4f dB, expected ~0 dB", rip, nyqMag)
			}
		})
	}
}

// ============================================================
// Chebyshev Type I: frequency sweep
// ============================================================

func TestChebyshev1LowShelf_VariousFrequencies(t *testing.T) {
	for _, freq := range []float64{100, 300, 500, 1000, 2000, 5000, 10000} {
		t.Run(freqName(freq), func(t *testing.T) {
			sections, err := Chebyshev1LowShelf(testSR, freq, 12, 0.5, 4)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)

			dcMag := dcGainDB(sections)
			if want := cheb1DC(12, 0.5, 4); !absClose(dcMag, want, 1e-9) {
				t.Errorf("freq=%v: DC gain = %.12f dB, expected %.12f dB", freq, dcMag, want)
			}
		})
	}
}

// cheb1DC is the exact low-shelf DC gain: gainDB for odd orders, the ripple
// bound (capped at |gainDB|/4) towards 0 dB for even orders.
func cheb1DC(gainDB, rippleDB float64, order int) float64 {
	if order%2 == 1 {
		return gainDB
	}

	return gainDB - math.Copysign(math.Min(rippleDB, math.Abs(gainDB)/4), gainDB)
}

// chebT evaluates the Chebyshev polynomial T_n(x) for x >= 0.
func chebT(n int, x float64) float64 {
	if x <= 1 {
		return math.Cos(float64(n) * math.Acos(x))
	}

	return math.Cosh(float64(n) * math.Acosh(x))
}

// TestChebyshev1Shelf_AnalyticMagnitude compares the cascade with the
// Orfanidis type 1 closed form evaluated independently of the designer:
//
//	|H|² = (G² + ε²T_M²(w)) / (1 + ε²T_M²(w)),  ε² = (G² − Gb²)/(Gb² − 1),
//	w = tan(πf/fs)/WB,  WB = tan(πfc/fs)/cosh(acosh(sqrt(G)/ε)/M).
//
// The old scaled-pole construction gave g²(1+ε²T²(x/P))/(1+ε²T²(x)) instead,
// which dips far below 0 dB above the cutoff for large boosts.
func TestChebyshev1Shelf_AnalyticMagnitude(t *testing.T) {
	for _, gainDB := range []float64{-12, -3, 2, 20} {
		for _, rippleDB := range []float64{0.1, 0.5} {
			for M := 1; M <= 9; M++ {
				sections, err := Chebyshev1LowShelf(testSR, 1000, gainDB, rippleDB, M)
				if err != nil {
					t.Fatal(err)
				}

				r := math.Min(rippleDB, math.Abs(gainDB)/4)
				G := db2Lin(gainDB)
				Gb := db2Lin(gainDB - math.Copysign(r, gainDB))
				e2 := (G*G - Gb*Gb) / (Gb*Gb - 1)
				wb := math.Tan(math.Pi*1000/testSR) / math.Cosh(math.Acosh(math.Sqrt(G/e2))/float64(M))

				for i := 1; i < 600; i++ {
					f := testSR / 2 * float64(i) / 600
					tn := chebT(M, math.Tan(math.Pi*f/testSR)/wb)
					want := 10 * math.Log10((G*G+e2*tn*tn)/(1+e2*tn*tn))

					if got := cascadeMagnitudeDB(sections, f, testSR); !absClose(got, want, 1e-9) {
						t.Fatalf("M=%d %+g dB r=%g f=%g: %.12f dB, want %.12f", M, gainDB, rippleDB, f, got, want)
					}
				}
			}
		}
	}
}

func TestChebyshev1Shelf_BoostCutInversion(t *testing.T) {
	for M := 1; M <= 8; M++ {
		for _, gain := range []float64{1, 12, 24} {
			assertReciprocal(t, func(fs, f, g float64, n int) ([]biquad.Coefficients, error) {
				return Chebyshev1LowShelf(fs, f, g, 0.5, n)
			}, gain, M)
			assertReciprocal(t, func(fs, f, g float64, n int) ([]biquad.Coefficients, error) {
				return Chebyshev1HighShelf(fs, f, g, 0.5, n)
			}, gain, M)
		}
	}
}

// TestChebyshev1Shelf_RippleCapped: a ripple wider than the cap is reduced to
// |gainDB|/4 instead of being rejected.
func TestChebyshev1Shelf_RippleCapped(t *testing.T) {
	wide, err := Chebyshev1LowShelf(testSR, 1000, 2, 3, 4)
	if err != nil {
		t.Fatal(err)
	}

	capped, err := Chebyshev1LowShelf(testSR, 1000, 2, 0.5, 4)
	if err != nil {
		t.Fatal(err)
	}

	for i := range wide {
		if wide[i] != capped[i] {
			t.Fatalf("section %d: ripple 3 dB gave %+v, ripple 0.5 dB (= cap) gave %+v", i, wide[i], capped[i])
		}
	}
}
