package shelving

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/cwbudde/algo-dsp/internal/orfanidis"
)

func TestShelf_Bounds(t *testing.T) {
	for _, fc := range propFamilies() {
		for _, c := range []struct {
			name  string
			gain  float64
			order int
		}{
			{"order above MaxOrder", 6, MaxOrder + 1},
			{"gain above MaxGainDB", MaxGainDB + 0.1, 4},
			{"cut below -MaxGainDB", -MaxGainDB - 0.1, 4},
			{"zero order", 6, 0},
		} {
			if _, err := fc.low(testSR, 1000, c.gain, c.order); !errors.Is(err, ErrInvalidParams) {
				t.Errorf("%s low %s: err = %v", fc.name, c.name, err)
			}

			if _, err := fc.high(testSR, 1000, c.gain, c.order); !errors.Is(err, ErrInvalidParams) {
				t.Errorf("%s high %s: err = %v", fc.name, c.name, err)
			}
		}

		// The bounds themselves are accepted.
		for _, gain := range []float64{-MaxGainDB, MaxGainDB} {
			sections, err := fc.low(testSR, 1000, gain, MaxOrder)
			if err != nil {
				t.Errorf("%s M%d %+g dB: %v", fc.name, MaxOrder, gain, err)
				continue
			}

			if !sectionsStable(sections) {
				t.Errorf("%s M%d %+g dB: unstable", fc.name, MaxOrder, gain)
			}

			if got := cascadeMagnitudeDB(sections, 1000, testSR); !absClose(got, gain/2, anchorTol(sections, 1000, testSR)) {
				t.Errorf("%s M%d %+g dB: |H(fc)| = %.12f dB", fc.name, MaxOrder, gain, got)
			}
		}
	}
}

func TestShelf_ZeroGainIsValidatedFirst(t *testing.T) {
	if _, err := ButterworthLowShelf(testSR, math.NaN(), 0, 4); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("butterworth: zero gain must not skip validation, err = %v", err)
	}

	if _, err := Chebyshev1LowShelf(testSR, 1000, 0, -1, 4); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("chebyshev1: zero gain must not skip ripple validation, err = %v", err)
	}

	if _, err := Chebyshev2HighShelf(testSR, 1000, 0, 0.5, 0); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("chebyshev2: zero gain must not skip order validation, err = %v", err)
	}

	if _, err := EllipticLowShelfRipples(testSR, 1000, 0, math.Inf(1), 0.5, 4); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("elliptic: zero gain must not skip ripple validation, err = %v", err)
	}

	for order := 1; order <= 7; order++ {
		sections, err := EllipticHighShelf(testSR, 1000, 0, 0.5, order)
		if err != nil {
			t.Fatal(err)
		}

		assertIdentitySections(t, sections, (order+1)/2)
	}
}

// TestEllipticShelf_DiscriminationLimit: above order 8 the ripples are scaled
// down so the transition never becomes narrower than ellipticMinTransition;
// up to order 8 the requested (capped) ripples are used unchanged.
func TestEllipticShelf_DiscriminationLimit(t *testing.T) {
	for order := 1; order <= 8; order++ {
		if k := maxDiscrimination(order); k <= 1.0/3 {
			t.Errorf("M%d: maxDiscrimination = %g, want > 1/3 so the limit never binds", order, k)
		}
	}

	for _, order := range []int{9, 12, 16, 24, 32} {
		for _, gain := range []float64{-12, 0.01, 1, 18} {
			name := fmt.Sprintf("M%d/%+gdB", order, gain)

			spec := orfanidis.ShelfSpec{
				Family: orfanidis.ShelfElliptic, Order: order, GainDB: gain,
				ShelfRippleDB: effectiveRipple(DefaultShelfRippleDB, gain),
				FlatRippleDB:  effectiveRipple(0.5, gain),
			}

			limited, err := limitDiscrimination(spec)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}

			k1, err := orfanidis.ShelfDiscrimination(limited)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}

			if k1 > maxDiscrimination(order)*(1+1e-12) {
				t.Errorf("%s: k1 = %g above %g", name, k1, maxDiscrimination(order))
			}

			if limited.ShelfRippleDB > spec.ShelfRippleDB || limited.FlatRippleDB > spec.FlatRippleDB {
				t.Errorf("%s: limiting widened a ripple: %+v -> %+v", name, spec, limited)
			}

			// The ripple ratio is preserved.
			if !relClose(limited.ShelfRippleDB/limited.FlatRippleDB, spec.ShelfRippleDB/spec.FlatRippleDB, 1e-12) {
				t.Errorf("%s: ripple ratio changed", name)
			}

			sections, err := EllipticLowShelf(testSR, 1000, gain, 0.5, order)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}

			if got := cascadeMagnitudeDB(sections, 1000, testSR); !absClose(got, gain/2, anchorTol(sections, 1000, testSR)) {
				t.Errorf("%s: |H(fc)| = %.12f dB, want %.12f", name, got, gain/2)
			}

			checkEnvelope(t, name, familyCase{
				name: "elliptic", shelfRipple: limited.ShelfRippleDB, flatRipple: limited.FlatRippleDB,
			}, sections, 1000, gain)
		}
	}
}
