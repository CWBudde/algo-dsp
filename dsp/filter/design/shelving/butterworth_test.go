package shelving

import (
	"math"
	"testing"
)

// ============================================================
// Butterworth shelving filter tests
// ============================================================

func TestButterworthLowShelf_InvalidParams(t *testing.T) {
	tests := []struct {
		name     string
		sr, freq float64
		gainDB   float64
		order    int
	}{
		{"zero sample rate", 0, 1000, 6, 2},
		{"negative freq", 48000, -1, 6, 2},
		{"freq at Nyquist", 48000, 24000, 6, 2},
		{"freq above Nyquist", 48000, 25000, 6, 2},
		{"zero order", 48000, 1000, 6, 0},
		{"negative order", 48000, 1000, 6, -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ButterworthLowShelf(tt.sr, tt.freq, tt.gainDB, tt.order)
			if err == nil {
				t.Error("expected error, got nil")
			}
		})
	}
}

func TestButterworthHighShelf_InvalidParams(t *testing.T) {
	_, err := ButterworthHighShelf(0, 1000, 6, 2)
	if err == nil {
		t.Error("expected error for zero sample rate")
	}

	_, err = ButterworthHighShelf(48000, 1000, 6, 0)
	if err == nil {
		t.Error("expected error for zero order")
	}
}

// ============================================================
// Passthrough at zero gain
// ============================================================

func TestLowShelf_ZeroGain(t *testing.T) {
	sections, err := ButterworthLowShelf(testSR, 1000, 0, 4)
	if err != nil {
		t.Fatal(err)
	}

	assertIdentitySections(t, sections, 2)
}

func TestHighShelf_ZeroGain(t *testing.T) {
	sections, err := ButterworthHighShelf(testSR, 1000, 0, 4)
	if err != nil {
		t.Fatal(err)
	}

	assertIdentitySections(t, sections, 2)
}

// ============================================================
// Section count
// ============================================================

func TestLowShelf_SectionCount(t *testing.T) {
	for _, M := range []int{1, 2, 3, 4, 5, 6, 7, 8} {
		t.Run(orderName(M), func(t *testing.T) {
			sections, err := ButterworthLowShelf(testSR, 1000, 6, M)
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
// First-order section structure for odd M
// ============================================================

func TestLowShelf_Order1_FirstOrderSection(t *testing.T) {
	sections, err := ButterworthLowShelf(testSR, 1000, 6, 1)
	if err != nil {
		t.Fatal(err)
	}

	if len(sections) != 1 {
		t.Fatalf("expected 1 section, got %d", len(sections))
	}

	s := sections[0]
	if s.B2 != 0 || s.A2 != 0 {
		t.Errorf("M=1 should produce first-order section, but B2=%.6f A2=%.6f", s.B2, s.A2)
	}
}

func TestLowShelf_Order3_HasFirstOrder(t *testing.T) {
	sections, err := ButterworthLowShelf(testSR, 1000, 6, 3)
	if err != nil {
		t.Fatal(err)
	}

	if len(sections) != 2 {
		t.Fatalf("expected 2 sections, got %d", len(sections))
	}
	// Last section should be first-order.
	last := sections[len(sections)-1]
	if last.B2 != 0 || last.A2 != 0 {
		t.Errorf("last section of odd M should be first-order, but B2=%.6f A2=%.6f", last.B2, last.A2)
	}
}

// ============================================================
// Low-shelf frequency response
// ============================================================

func TestLowShelf_DCGain(t *testing.T) {
	for _, gainDB := range []float64{-12, -6, 6, 12, 20} {
		t.Run(gainName(gainDB), func(t *testing.T) {
			sections, err := ButterworthLowShelf(testSR, 1000, gainDB, 4)
			if err != nil {
				t.Fatal(err)
			}

			dcMag := dcGainDB(sections)
			if !absClose(dcMag, gainDB, 1e-9) {
				t.Errorf("DC gain = %.4f dB, expected %.4f dB", dcMag, gainDB)
			}
		})
	}
}

func TestLowShelf_NyquistGain(t *testing.T) {
	for _, gainDB := range []float64{-12, -6, 6, 12} {
		t.Run(gainName(gainDB), func(t *testing.T) {
			sections, err := ButterworthLowShelf(testSR, 1000, gainDB, 4)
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

func TestLowShelf_CutoffGain(t *testing.T) {
	// The cutoff is the geometric midpoint: |H(fc)| = sqrt(G), gainDB/2 in dB.
	for _, gainDB := range []float64{-24, -12, -3, 3, 12, 24} {
		for _, M := range []int{1, 2, 5, 6} {
			sections, err := ButterworthLowShelf(testSR, 1000, gainDB, M)
			if err != nil {
				t.Fatal(err)
			}

			if got := cascadeMagnitudeDB(sections, 1000, testSR); !absClose(got, gainDB/2, 1e-9) {
				t.Errorf("M=%d %+g dB: cutoff gain = %.12f dB, expected %.12f dB", M, gainDB, got, gainDB/2)
			}
		}
	}
}

// TestButterworthShelf_AnalyticMagnitude compares the cascade with the
// closed form |H|² = (Ω^(2M) + (P·Kd)^(2M)) / (Ω^(2M) + Kd^(2M)),
// Ω = tan(πf/fs), P = g^(1/M), Kd = tan(πfc/fs)·g^(−1/(2M)).
func TestButterworthShelf_AnalyticMagnitude(t *testing.T) {
	for _, gainDB := range []float64{-18, -2, 7, 20} {
		for M := 1; M <= 9; M++ {
			sections, err := ButterworthLowShelf(testSR, 800, gainDB, M)
			if err != nil {
				t.Fatal(err)
			}

			g := db2Lin(gainDB)
			m := float64(M)
			kd := math.Tan(math.Pi*800/testSR) * math.Pow(g, -0.5/m)
			kn := kd * math.Pow(g, 1/m)

			for i := 1; i < 400; i++ {
				f := testSR / 2 * float64(i) / 400
				w := math.Tan(math.Pi * f / testSR)
				want := 10 * math.Log10((math.Pow(w, 2*m)+math.Pow(kn, 2*m))/(math.Pow(w, 2*m)+math.Pow(kd, 2*m)))

				if got := cascadeMagnitudeDB(sections, f, testSR); !absClose(got, want, 1e-9) {
					t.Fatalf("M=%d %+g dB f=%g: %.12f dB, want %.12f", M, gainDB, f, got, want)
				}
			}
		}
	}
}

// ============================================================
// High-shelf frequency response
// ============================================================

func TestHighShelf_NyquistGain(t *testing.T) {
	for _, gainDB := range []float64{-12, -6, 6, 12, 20} {
		t.Run(gainName(gainDB), func(t *testing.T) {
			sections, err := ButterworthHighShelf(testSR, 1000, gainDB, 4)
			if err != nil {
				t.Fatal(err)
			}

			nyqMag := nyquistGainDB(sections)
			if !absClose(nyqMag, gainDB, 1e-9) {
				t.Errorf("Nyquist gain = %.4f dB, expected %.4f dB", nyqMag, gainDB)
			}
		})
	}
}

func TestHighShelf_DCGain(t *testing.T) {
	for _, gainDB := range []float64{-12, -6, 6, 12} {
		t.Run(gainName(gainDB), func(t *testing.T) {
			sections, err := ButterworthHighShelf(testSR, 1000, gainDB, 4)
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
// Pole stability
// ============================================================

func TestLowShelf_Stability(t *testing.T) {
	for _, M := range []int{1, 2, 3, 4, 5, 6, 8, 10, 12} {
		t.Run(orderName(M), func(t *testing.T) {
			sections, err := ButterworthLowShelf(testSR, 1000, 12, M)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)
		})
	}
}

func TestHighShelf_Stability(t *testing.T) {
	for _, M := range []int{1, 2, 3, 4, 5, 6, 8, 10, 12} {
		t.Run(orderName(M), func(t *testing.T) {
			sections, err := ButterworthHighShelf(testSR, 1000, 12, M)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)
		})
	}
}

// ============================================================
// Boost/cut inversion
// ============================================================

func TestLowShelf_BoostCutInversion(t *testing.T) {
	// With the midpoint cutoff, a cut is the exact reciprocal of the boost.
	assertReciprocal(t, ButterworthLowShelf, 12, 6)
}

func TestHighShelf_BoostCutInversion(t *testing.T) {
	assertReciprocal(t, ButterworthHighShelf, 12, 6)
}

// ============================================================
// Order sweep
// ============================================================

func TestLowShelf_VariousOrders(t *testing.T) {
	for _, M := range []int{1, 2, 3, 4, 5, 6, 8, 10, 12} {
		t.Run(orderName(M), func(t *testing.T) {
			sections, err := ButterworthLowShelf(testSR, 1000, 12, M)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)

			dcMag := dcGainDB(sections)
			if !absClose(dcMag, 12, 1e-9) {
				t.Errorf("M=%d: DC gain = %.4f dB, expected ~12 dB", M, dcMag)
			}

			nyqMag := nyquistGainDB(sections)
			if math.Abs(nyqMag) > 1e-9 {
				t.Errorf("M=%d: Nyquist gain = %.4f dB, expected ~0 dB", M, nyqMag)
			}
		})
	}
}

// ============================================================
// Frequency sweep
// ============================================================

func TestLowShelf_VariousFrequencies(t *testing.T) {
	for _, freq := range []float64{100, 300, 500, 1000, 2000, 5000, 10000} {
		t.Run(freqName(freq), func(t *testing.T) {
			sections, err := ButterworthLowShelf(testSR, freq, 12, 4)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)

			dcMag := dcGainDB(sections)
			if !absClose(dcMag, 12, 1e-9) {
				t.Errorf("freq=%v: DC gain = %.4f dB, expected ~12 dB", freq, dcMag)
			}
		})
	}
}

func TestHighShelf_VariousFrequencies(t *testing.T) {
	for _, freq := range []float64{100, 300, 500, 1000, 2000, 5000, 10000} {
		t.Run(freqName(freq), func(t *testing.T) {
			sections, err := ButterworthHighShelf(testSR, freq, 12, 4)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)

			nyqMag := nyquistGainDB(sections)
			if !absClose(nyqMag, 12, 1e-9) {
				t.Errorf("freq=%v: Nyquist gain = %.4f dB, expected ~12 dB", freq, nyqMag)
			}
		})
	}
}

// ============================================================
// Extreme gains
// ============================================================

func TestLowShelf_ExtremeGains(t *testing.T) {
	for _, gainDB := range []float64{-30, -20, -6, -1, 1, 6, 20, 30} {
		t.Run(gainName(gainDB), func(t *testing.T) {
			sections, err := ButterworthLowShelf(testSR, 1000, gainDB, 4)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)

			dcMag := dcGainDB(sections)
			if !absClose(dcMag, gainDB, 1e-9) {
				t.Errorf("DC gain = %.4f dB, expected %.4f dB", dcMag, gainDB)
			}
		})
	}
}

// ============================================================
// Monotonicity (Butterworth property)
// ============================================================

func TestLowShelf_Monotonic(t *testing.T) {
	sections, err := ButterworthLowShelf(testSR, 1000, 12, 6)
	if err != nil {
		t.Fatal(err)
	}

	// For a boost low-shelf, magnitude should decrease monotonically
	// from DC to Nyquist.
	prevMag := dcGainDB(sections)
	for f := 10.0; f < testSR/2-10; f += 10 {
		mag := cascadeMagnitudeDB(sections, f, testSR)
		if mag > prevMag+0.01 {
			t.Errorf("non-monotonic at %.0f Hz: %.4f dB > %.4f dB (prev)", f, mag, prevMag)
			break
		}

		prevMag = mag
	}
}

func TestHighShelf_Monotonic(t *testing.T) {
	sections, err := ButterworthHighShelf(testSR, 1000, 12, 6)
	if err != nil {
		t.Fatal(err)
	}

	// For a boost high-shelf, magnitude should increase monotonically
	// from DC to Nyquist.
	prevMag := dcGainDB(sections)
	for f := 10.0; f < testSR/2-10; f += 10 {
		mag := cascadeMagnitudeDB(sections, f, testSR)
		if mag < prevMag-0.01 {
			t.Errorf("non-monotonic at %.0f Hz: %.4f dB < %.4f dB (prev)", f, mag, prevMag)
			break
		}

		prevMag = mag
	}
}

// ============================================================
// Holters & Zölzer design example
// ============================================================

func TestPaperDesignExample(t *testing.T) {
	// The paper uses fs=48kHz, f_B=300Hz, G=-5dB for a low-shelf.
	// K = tan(pi * 300 / 48000) = tan(0.019635) ~ 0.019637
	// Verify K computation.
	K := math.Tan(math.Pi * 300 / 48000)
	if !absClose(K, 0.019637, 1e-6) {
		t.Errorf("K = %v, expected ~0.019637", K)
	}

	// Verify M=1 and M=6 produce valid filters.
	for _, M := range []int{1, 2, 6} {
		t.Run(orderName(M), func(t *testing.T) {
			sections, err := ButterworthLowShelf(48000, 300, -5, M)
			if err != nil {
				t.Fatal(err)
			}

			allPolesStable(t, sections)

			dcMag := dcGainDB(sections)
			if !absClose(dcMag, -5, 1e-9) {
				t.Errorf("DC gain = %.4f dB, expected -5 dB", dcMag)
			}
		})
	}
}
