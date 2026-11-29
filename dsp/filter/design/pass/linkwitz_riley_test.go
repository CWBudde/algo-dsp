package pass

import (
	"errors"
	"math"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

func TestLinkwitzRileyLP_Basic(t *testing.T) {
	sampleRate := 48000.0

	tests := []struct {
		order    int
		sections int
	}{
		{2, 2},  // LR2: two 1st-order Butterworth filters
		{3, 2},  // LR3: 1st + 2nd-order Butterworth
		{4, 2},  // LR4: two 2nd-order Butterworth filters
		{5, 3},  // LR5: 2nd + 3rd-order Butterworth
		{8, 4},  // LR8: two 4th-order Butterworth filters
		{12, 6}, // LR12: two 6th-order Butterworth filters
	}
	for _, tt := range tests {
		sections := mustDesign(LinkwitzRileyLP(1000, tt.order, sampleRate))
		if len(sections) != tt.sections {
			t.Errorf("LR%d LP: expected %d sections, got %d", tt.order, tt.sections, len(sections))
			continue
		}

		for i, s := range sections {
			assertFiniteCoefficients(t, s)
			// First-order sections (B2=A2=0) don't have standard pole pairs.
			if s.B2 != 0 || s.A2 != 0 {
				assertStableSection(t, s)
			}

			_ = i
		}
	}
}

func TestLinkwitzRileyHP_Basic(t *testing.T) {
	sampleRate := 48000.0

	tests := []struct {
		order    int
		sections int
	}{
		{2, 2},
		{3, 2},
		{4, 2},
		{5, 3},
		{8, 4},
		{12, 6},
	}
	for _, tt := range tests {
		sections := mustDesign(LinkwitzRileyHP(1000, tt.order, sampleRate))
		if len(sections) != tt.sections {
			t.Errorf("LR%d HP: expected %d sections, got %d", tt.order, tt.sections, len(sections))
			continue
		}

		for _, s := range sections {
			assertFiniteCoefficients(t, s)

			if s.B2 != 0 || s.A2 != 0 {
				assertStableSection(t, s)
			}
		}
	}
}

func TestLinkwitzRileyLP_InvalidOrder(t *testing.T) {
	sampleRate := 48000.0

	invalid := []int{0, -1, 1}
	for _, order := range invalid {
		if got, err := LinkwitzRileyLP(1000, order, sampleRate); got != nil || !errors.Is(err, ErrInvalidParams) {
			t.Errorf("LR LP order %d: expected ErrInvalidParams, got %d sections, err %v", order, len(got), err)
		}
	}
}

func TestLinkwitzRileyHP_InvalidOrder(t *testing.T) {
	sampleRate := 48000.0

	invalid := []int{0, -1, 1}
	for _, order := range invalid {
		if got, err := LinkwitzRileyHP(1000, order, sampleRate); got != nil || !errors.Is(err, ErrInvalidParams) {
			t.Errorf("LR HP order %d: expected ErrInvalidParams, got %d sections, err %v", order, len(got), err)
		}
	}
}

func TestLinkwitzRileyLP_InvalidFrequency(t *testing.T) {
	sampleRate := 48000.0

	invalid := []float64{0, -100, sampleRate / 2, sampleRate}
	for _, freq := range invalid {
		if got, err := LinkwitzRileyLP(freq, 4, sampleRate); got != nil || !errors.Is(err, ErrInvalidParams) {
			t.Errorf("LR LP freq %v: expected ErrInvalidParams, got %d sections, err %v", freq, len(got), err)
		}
	}
}

func TestLinkwitzRileyHP_InvalidFrequency(t *testing.T) {
	sampleRate := 48000.0

	invalid := []float64{0, -100, sampleRate / 2, sampleRate}
	for _, freq := range invalid {
		if got, err := LinkwitzRileyHP(freq, 4, sampleRate); got != nil || !errors.Is(err, ErrInvalidParams) {
			t.Errorf("LR HP freq %v: expected ErrInvalidParams, got %d sections, err %v", freq, len(got), err)
		}
	}
}

func TestLinkwitzRileyLP_InvalidSampleRate(t *testing.T) {
	invalid := []float64{0, -48000}
	for _, sr := range invalid {
		if got, err := LinkwitzRileyLP(1000, 4, sr); got != nil || !errors.Is(err, ErrInvalidParams) {
			t.Errorf("LR LP sr %v: expected ErrInvalidParams, got %d sections, err %v", sr, len(got), err)
		}
	}
}

// TestLinkwitzRiley_CrossoverMagnitude verifies -6.02 dB at the crossover frequency.
func TestLinkwitzRiley_CrossoverMagnitude(t *testing.T) {
	sampleRate := 48000.0
	cutoffFrequency := 1000.0
	expectedDB := -6.02 // Linkwitz-Riley: -6 dB at crossover
	tolerance := 0.05   // dB

	orders := []int{2, 3, 4, 5, 8, 12, 16}
	for _, order := range orders {
		lpSections := mustDesign(LinkwitzRileyLP(cutoffFrequency, order, sampleRate))
		hpSections := mustDesign(LinkwitzRileyHP(cutoffFrequency, order, sampleRate))

		lpMag := cascadeMagDB(lpSections, cutoffFrequency, sampleRate)
		hpMag := cascadeMagDB(hpSections, cutoffFrequency, sampleRate)

		if math.Abs(lpMag-expectedDB) > tolerance {
			t.Errorf("LR%d LP at crossover: %.3f dB, want %.2f ±%.2f dB", order, lpMag, expectedDB, tolerance)
		}

		if math.Abs(hpMag-expectedDB) > tolerance {
			t.Errorf("LR%d HP at crossover: %.3f dB, want %.2f ±%.2f dB", order, hpMag, expectedDB, tolerance)
		}
	}
}

// TestLinkwitzRiley_AllpassSum verifies LP + HP = allpass (flat magnitude)
// when using the correct polarity (inverted HP for orders ≡ 2 mod 4).
func TestLinkwitzRiley_AllpassSum(t *testing.T) {
	sampleRate := 48000.0
	cutoffFrequency := 1000.0
	tolerance := 0.05 // dB

	orders := []int{2, 4, 6, 8, 12}
	for _, order := range orders {
		lpSections := mustDesign(LinkwitzRileyLP(cutoffFrequency, order, sampleRate))

		var hpSections []biquad.Coefficients
		if LinkwitzRileyNeedsHPInvert(order) {
			hpSections = mustDesign(LinkwitzRileyHPInverted(cutoffFrequency, order, sampleRate))
		} else {
			hpSections = mustDesign(LinkwitzRileyHP(cutoffFrequency, order, sampleRate))
		}

		lpChain := biquad.NewChain(lpSections)
		hpChain := biquad.NewChain(hpSections)

		// Check sum magnitude at several frequencies.
		freqs := []float64{20, 100, 500, cutoffFrequency, 2000, 5000, 10000, 20000}
		for _, freq := range freqs {
			if freq >= sampleRate/2 {
				continue
			}

			lpH := lpChain.Response(freq, sampleRate)
			hpH := hpChain.Response(freq, sampleRate)
			sumMag := 20 * math.Log10(cmplxAbs(lpH+hpH))

			if math.Abs(sumMag) > tolerance {
				t.Errorf("LR%d sum at %.0f Hz: %.4f dB (want 0 ±%.2f dB)", order, freq, sumMag, tolerance)
			}
		}
	}
}

// TestLinkwitzRiley_NeedsHPInvert validates the polarity detection helper.
func TestLinkwitzRiley_NeedsHPInvert(t *testing.T) {
	tests := []struct {
		order int
		want  bool
	}{
		{0, false},
		{1, false},
		{2, true},   // LR2: half-order 1 is odd → needs invert
		{3, false},  // Odd order: simple polarity flip is insufficient
		{4, false},  // LR4: half-order 2 is even → no invert
		{5, false},  // Odd order: simple polarity flip is insufficient
		{6, true},   // LR6: half-order 3 is odd → needs invert
		{8, false},  // LR8: half-order 4 is even → no invert
		{10, true},  // LR10: half-order 5 is odd → needs invert
		{12, false}, // LR12: half-order 6 is even → no invert
	}
	for _, tt := range tests {
		got := LinkwitzRileyNeedsHPInvert(tt.order)
		if got != tt.want {
			t.Errorf("NeedsHPInvert(%d) = %v, want %v", tt.order, got, tt.want)
		}
	}
}

// TestLinkwitzRiley_Monotone checks the Butterworth-squared shape: a
// monotone lowpass with exactly -6.02 dB at the crossover.
func TestLinkwitzRiley_Monotone(t *testing.T) {
	sampleRate := 48000.0
	cutoffFrequency := 1000.0

	for _, order := range []int{2, 3, 4, 5, 8} {
		sections := mustDesign(LinkwitzRileyLP(cutoffFrequency, order, sampleRate))

		if v := monotoneViolation(sections, 1, 0.49*sampleRate, sampleRate, 20000, false); v > tol {
			t.Errorf("LR%d LP: response rises by %.3g dB, want monotone", order, v)
		}

		if got := cascadeMagDB(sections, cutoffFrequency, sampleRate); math.Abs(got+20*math.Log10(2)) > 1e-9 {
			t.Errorf("LR%d LP: |H(fc)| = %.12f dB, want -6.0206 dB", order, got)
		}
	}
}

// TestLinkwitzRiley_SectionsAreButterworthSections verifies that an LR cascade
// holds exactly the sections of its two Butterworth prototypes (orders N and
// N for even 2N, N and N+1 for odd 2N+1), sorted into the package's section
// order: ascending Q, first-order sections last.
func TestLinkwitzRiley_SectionsAreButterworthSections(t *testing.T) {
	sampleRate := 48000.0
	cutoffFrequency := 1000.0

	for _, order := range []int{2, 3, 4, 5, 8, 9} {
		for _, hp := range []bool{false, true} {
			design, lr := ButterworthLP, LinkwitzRileyLP
			if hp {
				design, lr = ButterworthHP, LinkwitzRileyHP
			}

			want := append(mustDesign(design(cutoffFrequency, order/2, sampleRate)),
				mustDesign(design(cutoffFrequency, (order+1)/2, sampleRate))...)
			got := mustDesign(lr(cutoffFrequency, order, sampleRate))

			if len(got) != len(want) {
				t.Fatalf("LR%d hp=%v: %d sections, want %d", order, hp, len(got), len(want))
			}

			used := make([]bool, len(want))

			for i, g := range got {
				found := false

				for j, w := range want {
					if !used[j] && coeffEqual(g, w) {
						used[j], found = true, true
						break
					}
				}

				if !found {
					t.Errorf("LR%d hp=%v: section %d %+v is not a Butterworth prototype section", order, hp, i, g)
				}
			}

			assertSectionOrder(t, got)
		}
	}
}

// TestLinkwitzRiley_OddOrderSumNotAllpass verifies odd-order LP/HP pairs do
// not form an exact allpass response via polarity inversion alone.
func TestLinkwitzRiley_OddOrderSumNotAllpass(t *testing.T) {
	sampleRate := 48000.0

	cutoffFrequency := 1000.0
	for _, order := range []int{3, 5, 7} {
		lp := biquad.NewChain(mustDesign(LinkwitzRileyLP(cutoffFrequency, order, sampleRate)))
		hp := biquad.NewChain(mustDesign(LinkwitzRileyHP(cutoffFrequency, order, sampleRate)))
		hpInv := biquad.NewChain(mustDesign(LinkwitzRileyHPInverted(cutoffFrequency, order, sampleRate)))

		lpH := lp.Response(cutoffFrequency, sampleRate)
		sum := 20 * math.Log10(cmplxAbs(lpH+hp.Response(cutoffFrequency, sampleRate)))
		sumInv := 20 * math.Log10(cmplxAbs(lpH+hpInv.Response(cutoffFrequency, sampleRate)))

		if math.Abs(sum) < 0.5 {
			t.Errorf("LR%d odd-order sum unexpectedly near allpass at crossover: %.3f dB", order, sum)
		}

		if math.Abs(sumInv) < 0.5 {
			t.Errorf("LR%d odd-order inverted sum unexpectedly near allpass at crossover: %.3f dB", order, sumInv)
		}
	}
}

// TestLinkwitzRiley_HighOrders verifies that very high orders work.
func TestLinkwitzRiley_HighOrders(t *testing.T) {
	sampleRate := 48000.0
	cutoffFrequency := 1000.0

	for _, order := range []int{20, 21, 24, 33, 48} {
		lowPass := mustDesign(LinkwitzRileyLP(cutoffFrequency, order, sampleRate))
		highPass := mustDesign(LinkwitzRileyHP(cutoffFrequency, order, sampleRate))

		if lowPass == nil {
			t.Errorf("LR%d LP: got nil", order)
			continue
		}

		if highPass == nil {
			t.Errorf("LR%d HP: got nil", order)
			continue
		}

		lowOrder := order / 2
		highOrder := (order + 1) / 2

		expectedSections := len(mustDesign(ButterworthLP(cutoffFrequency, lowOrder, sampleRate))) + len(mustDesign(ButterworthLP(cutoffFrequency, highOrder, sampleRate)))
		if len(lowPass) != expectedSections {
			t.Errorf("LR%d LP: expected %d sections, got %d", order, expectedSections, len(lowPass))
		}

		// Verify crossover magnitude.
		lpMag := cascadeMagDB(lowPass, cutoffFrequency, sampleRate)
		hpMag := cascadeMagDB(highPass, cutoffFrequency, sampleRate)

		if math.Abs(lpMag-(-6.02)) > 0.1 {
			t.Errorf("LR%d LP at crossover: %.3f dB, want -6.02 dB", order, lpMag)
		}

		if math.Abs(hpMag-(-6.02)) > 0.1 {
			t.Errorf("LR%d HP at crossover: %.3f dB, want -6.02 dB", order, hpMag)
		}
	}
}

// TestLinkwitzRileyHPInverted_Polarity verifies inverted HP negates B coefficients.
func TestLinkwitzRileyHPInverted_Polarity(t *testing.T) {
	sampleRate := 48000.0
	cutoffFrequency := 1000.0
	order := 2

	highPass := mustDesign(LinkwitzRileyHP(cutoffFrequency, order, sampleRate))
	hpInv := mustDesign(LinkwitzRileyHPInverted(cutoffFrequency, order, sampleRate))

	if len(highPass) != len(hpInv) {
		t.Fatalf("section count mismatch: %d vs %d", len(highPass), len(hpInv))
	}

	// First section should have negated B coefficients.
	if math.Abs(highPass[0].B0+hpInv[0].B0) > 1e-15 {
		t.Errorf("B0: %v vs %v (should be negated)", highPass[0].B0, hpInv[0].B0)
	}

	if math.Abs(highPass[0].B1+hpInv[0].B1) > 1e-15 {
		t.Errorf("B1: %v vs %v (should be negated)", highPass[0].B1, hpInv[0].B1)
	}

	// A coefficients should be identical.
	if math.Abs(highPass[0].A1-hpInv[0].A1) > 1e-15 {
		t.Errorf("A1 should be identical: %v vs %v", highPass[0].A1, hpInv[0].A1)
	}

	// Remaining sections should be unchanged.
	for i := 1; i < len(highPass); i++ {
		if !coeffEqual(highPass[i], hpInv[i]) {
			t.Errorf("section %d should be unchanged", i)
		}
	}
}

// helpers

func cmplxAbs(c complex128) float64 {
	return math.Sqrt(real(c)*real(c) + imag(c)*imag(c))
}

func coeffEqual(a, b biquad.Coefficients) bool {
	const eps = 1e-15

	return math.Abs(a.B0-b.B0) < eps &&
		math.Abs(a.B1-b.B1) < eps &&
		math.Abs(a.B2-b.B2) < eps &&
		math.Abs(a.A1-b.A1) < eps &&
		math.Abs(a.A2-b.A2) < eps
}
