package orfanidis

import (
	"errors"
	"math"
	"testing"
)

func TestIsZero(t *testing.T) {
	if !IsZero(0) || !IsZero(1e-13) || !IsZero(-1e-13) {
		t.Error("negligible values should be reported as zero")
	}

	if IsZero(1e-11) || IsZero(-1e-11) {
		t.Error("1e-11 should not be reported as zero")
	}
}

func TestSectionOrder(t *testing.T) {
	tests := []struct {
		name string
		sec  Section
		want int
	}{
		{"gain only", Section{B0: 2, A0: 1}, 0},
		{"first order", Section{B0: 1, B1: 2, A0: 1, A1: 3}, 1},
		{"first order from denominator", Section{B0: 1, A0: 1, A1: 3}, 1},
		{"second order", Section{B0: 1, B2: 1, A0: 1, A2: 1}, 2},
		{"second order from denominator", Section{B0: 1, A0: 1, A2: 1}, 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sectionOrder(tt.sec); got != tt.want {
				t.Errorf("sectionOrder = %d, want %d", got, tt.want)
			}
		})
	}
}

// TestLowpassBLT_MatchesDirectEvaluation checks the bilinear transform by
// comparing the digital response at several frequencies against the analog
// prototype evaluated at the prewarped frequency, which is the defining
// property of the transform.
func TestLowpassBLT_MatchesDirectEvaluation(t *testing.T) {
	secs := []Section{
		{B0: 4, A0: 1},
		{B0: 2, B1: 0.5, A0: 1, A1: 0.75},
		{B0: 1, B1: 0.3, B2: 0.2, A0: 1, A1: 0.9, A2: 0.4},
	}

	sections, err := LowpassBLT(secs)
	if err != nil {
		t.Fatalf("LowpassBLT: %v", err)
	}

	if len(sections) != len(secs) {
		t.Fatalf("section count = %d, want %d", len(sections), len(secs))
	}

	const sampleRate = 48000.0

	for _, freq := range []float64{10, 250, 1000, 6000, 20000} {
		omega := math.Tan(math.Pi * freq / sampleRate)
		want := AnalogMagnitude(secs, omega)

		got := 1.0

		for i := range sections {
			h := sections[i].Response(freq, sampleRate)
			got *= math.Hypot(real(h), imag(h))
		}

		if math.Abs(got-want) > 1e-9*math.Max(1, want) {
			t.Errorf("freq %.0f Hz: digital |H| = %.12f, analog |H| = %.12f", freq, got, want)
		}
	}
}

func TestLowpassBLT_Errors(t *testing.T) {
	if _, err := LowpassBLT(nil); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("empty input: err = %v, want ErrInvalidParams", err)
	}

	// A denominator that sums to zero cannot be normalized.
	if _, err := LowpassBLT([]Section{{B0: 1, A0: 1, A1: -2, A2: 1}}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("singular denominator: err = %v, want ErrInvalidParams", err)
	}

	if _, err := LowpassBLT([]Section{{B0: 1, A0: 0}}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("zero gain denominator: err = %v, want ErrInvalidParams", err)
	}

	if _, err := LowpassBLT([]Section{{B0: 1, B1: 1, A0: 1, A1: -1}}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("singular first-order denominator: err = %v, want ErrInvalidParams", err)
	}
}

func TestBandpassBLT_Errors(t *testing.T) {
	if _, err := BandpassBLT([]Section{{B0: 1, A0: 0}}, 0.5); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("err = %v, want ErrInvalidParams", err)
	}
}

// TestBandpassBLT_DegenerateMatchesLowpass checks that ω0 = 0 reproduces the
// plain lowpass transform and ω0 = π negates the odd-power coefficients, which
// is what makes the shelving designers a special case of the band ones.
func TestBandpassBLT_DegenerateMatchesLowpass(t *testing.T) {
	secs := []Section{
		{B0: 2, A0: 1},
		{B0: 1, B1: 0.4, B2: 0.25, A0: 1, A1: 0.8, A2: 0.3},
	}

	low, err := LowpassBLT(secs)
	if err != nil {
		t.Fatalf("LowpassBLT: %v", err)
	}

	atDC, err := BandpassBLT(secs, 0)
	if err != nil {
		t.Fatalf("BandpassBLT(0): %v", err)
	}

	atNyquist, err := BandpassBLT(secs, math.Pi)
	if err != nil {
		t.Fatalf("BandpassBLT(pi): %v", err)
	}

	for i := range low {
		if math.Abs(atDC[i].B[1]-low[i].B1) > 1e-12 || math.Abs(atDC[i].A[1]-low[i].A1) > 1e-12 {
			t.Errorf("section %d: w0=0 does not match the lowpass transform", i)
		}

		if math.Abs(atNyquist[i].B[1]+low[i].B1) > 1e-12 || math.Abs(atNyquist[i].A[1]+low[i].A1) > 1e-12 {
			t.Errorf("section %d: w0=pi does not negate the odd-power coefficients", i)
		}
	}
}

func TestAnalogMagnitude(t *testing.T) {
	// A first-order shelf from 4 down to 2.
	secs := []Section{{B0: 4, B1: 2, A0: 1, A1: 1}}

	if got := AnalogMagnitude(secs, 0); math.Abs(got-4) > 1e-12 {
		t.Errorf("DC magnitude = %v, want 4", got)
	}

	if got := AnalogMagnitude(secs, 1e9); math.Abs(got-2) > 1e-8 {
		t.Errorf("high-frequency magnitude = %v, want 2", got)
	}

	if got := AnalogMagnitude([]Section{{B0: 1}}, 1); !math.IsInf(got, 1) {
		t.Errorf("zero denominator magnitude = %v, want +Inf", got)
	}
}

func TestPrototypes_RejectInvalidSpecs(t *testing.T) {
	builders := map[string]func(Spec) ([]Section, error){
		"elliptic":   EllipticPrototype,
		"chebyshev2": Chebyshev2Prototype,
	}

	base := Spec{Order: 4, G0: 1, G: 4, Gb: 3.9, Gs: 1.05, WB: 1}

	for name, build := range builders {
		t.Run(name, func(t *testing.T) {
			bad := base
			bad.Order = 0

			if _, err := build(bad); !errors.Is(err, ErrInvalidParams) {
				t.Errorf("zero order: err = %v, want ErrInvalidParams", err)
			}

			bad = base
			bad.WB = 0

			if _, err := build(bad); !errors.Is(err, ErrInvalidParams) {
				t.Errorf("zero WB: err = %v, want ErrInvalidParams", err)
			}

			// Gs == G0 makes the ripple ratio singular.
			bad = base
			bad.Gs = 1

			if _, err := build(bad); !errors.Is(err, ErrInvalidParams) {
				t.Errorf("Gs == G0: err = %v, want ErrInvalidParams", err)
			}
		})
	}
}
