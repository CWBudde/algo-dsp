package orfanidis

import (
	"errors"
	"fmt"
	"math"
	"testing"
)

// chebT evaluates the Chebyshev polynomial T_n(x) for any real x.
func chebT(n int, x float64) float64 {
	switch {
	case math.Abs(x) <= 1:
		return math.Cos(float64(n) * math.Acos(x))
	case x > 1:
		return math.Cosh(float64(n) * math.Acosh(x))
	default:
		return math.Pow(-1, float64(n)) * math.Cosh(float64(n)*math.Acosh(-x))
	}
}

// TestChebyshev1Prototype_MatchesClosedForm checks the realized sections
// against |H|² = (G² + G0²e²T_M²(w))/(1 + e²T_M²(w)) on a dense grid.
func TestChebyshev1Prototype_MatchesClosedForm(t *testing.T) {
	t.Parallel()

	cases := []struct{ g0, g, gb float64 }{
		{1, 4, 3.5},
		{1, 0.25, 0.3},
		{0.5, 3, 2.7},
		{1, 1.2, 1.15},
	}

	for _, c := range cases {
		for order := 1; order <= 9; order++ {
			const wb = 0.7

			secs, err := Chebyshev1Prototype(Spec{Order: order, G0: c.g0, G: c.g, Gb: c.gb, WB: wb})
			if err != nil {
				t.Fatalf("order %d %+v: %v", order, c, err)
			}

			if want := (order + 1) / 2; len(secs) != want {
				t.Fatalf("order %d: %d sections, want %d", order, len(secs), want)
			}

			e2 := (c.g*c.g - c.gb*c.gb) / (c.gb*c.gb - c.g0*c.g0)

			for i := 0; i <= 400; i++ {
				omega := 1e-3 * math.Pow(1e6, float64(i)/400)
				tn := chebT(order, omega/wb)
				want := math.Sqrt((c.g*c.g + c.g0*c.g0*e2*tn*tn) / (1 + e2*tn*tn))

				got := AnalogMagnitude(secs, omega)
				if math.Abs(got-want) > 1e-12*want {
					t.Fatalf("order %d %+v Ω=%g: |H|=%.15g want %.15g", order, c, omega, got, want)
				}
			}
		}
	}
}

func TestChebyshev1Prototype_Errors(t *testing.T) {
	t.Parallel()

	bad := []Spec{
		{Order: 0, G0: 1, G: 2, Gb: 1.5, WB: 1},
		{Order: 2, G0: 1, G: 2, Gb: 1.5, WB: 0},
		{Order: 2, G0: 1, G: 2, Gb: 1, WB: 1},
		{Order: 2, G0: 1, G: 2, Gb: 2.5, WB: 1},
	}

	for _, s := range bad {
		if _, err := Chebyshev1Prototype(s); !errors.Is(err, ErrInvalidParams) {
			t.Errorf("%+v: err = %v, want ErrInvalidParams", s, err)
		}
	}
}

func shelfSpecs() []ShelfSpec {
	var out []ShelfSpec

	for _, fam := range []ShelfFamily{ShelfChebyshev1, ShelfChebyshev2, ShelfElliptic} {
		for _, gain := range []float64{24, 12, 3, 0.4, -0.4, -6, -18} {
			for order := 1; order <= 10; order++ {
				r := math.Min(0.5, math.Abs(gain)/4)
				out = append(out, ShelfSpec{
					Family: fam, Order: order, GainDB: gain,
					ShelfRippleDB: math.Min(0.05, r), FlatRippleDB: r,
				})
			}
		}
	}

	return out
}

// TestShelfEdgeOmega_RoundTrip designs at WB = 1 and evaluates the realized
// prototype at the closed-form frequency for targets across the transition.
func TestShelfEdgeOmega_RoundTrip(t *testing.T) {
	t.Parallel()

	for _, s := range shelfSpecs() {
		lv, err := s.levels()
		if err != nil {
			t.Fatalf("%+v: %v", s, err)
		}

		var lo, hi float64

		switch s.Family {
		case ShelfChebyshev1:
			lo, hi = 0, lv.shelf
		case ShelfChebyshev2:
			lo, hi = lv.flat, lv.gain
		case ShelfElliptic:
			lo, hi = lv.flat, lv.shelf
		}

		protoAtOne, err := ShelfPrototype(s, 1)
		if err != nil {
			t.Fatalf("%+v: %v", s, err)
		}

		wMid, err := ShelfEdgeOmega(s, s.GainDB/2)
		if err != nil {
			t.Fatalf("%+v: %v", s, err)
		}

		for i := 1; i < 20; i++ {
			targetDB := (lo + (hi-lo)*float64(i)/20) / ln10Over20

			w, err := ShelfEdgeOmega(s, targetDB)
			if err != nil {
				t.Fatalf("%+v target %g: %v", s, targetDB, err)
			}

			// protoAtOne has WB = 1/wMid, so normalized w sits at Ω = w/wMid.
			gotDB := 20 * math.Log10(AnalogMagnitude(protoAtOne, w/wMid))
			if math.Abs(gotDB-targetDB) > conditionedTol(protoAtOne, w/wMid) {
				t.Errorf("%s: target %.6f dB reached %.12f dB at w=%g",
					name(s), targetDB, gotDB, w)
			}
		}
	}
}

// conditionedTol is 1e-9 dB plus the level change caused by a relative
// frequency error of 1e-15 (a few ulp) at omega. Steep high-order elliptic
// transitions can span less than 1e-7 in relative frequency, where the
// level is only defined to that precision in double arithmetic.
func conditionedTol(secs []Section, omega float64) float64 {
	const h = 1e-9

	up := 20 * math.Log10(AnalogMagnitude(secs, omega*(1+h)))
	dn := 20 * math.Log10(AnalogMagnitude(secs, omega*(1-h)))

	return 1e-9 + 1e-15*math.Abs(up-dn)/(2*h)
}

func name(s ShelfSpec) string {
	return fmt.Sprintf("fam%d/N%d/%+gdB", s.Family, s.Order, s.GainDB)
}

func TestShelfEdgeOmega_RejectsRippleBands(t *testing.T) {
	t.Parallel()

	cheb1 := ShelfSpec{Family: ShelfChebyshev1, Order: 4, GainDB: 12, ShelfRippleDB: 0.5}
	cheb2 := ShelfSpec{Family: ShelfChebyshev2, Order: 4, GainDB: 12, FlatRippleDB: 0.5}
	ellip := ShelfSpec{Family: ShelfElliptic, Order: 4, GainDB: -12, ShelfRippleDB: 0.05, FlatRippleDB: 0.5}

	for _, c := range []struct {
		s      ShelfSpec
		target float64
	}{
		{cheb1, 11.8},
		{cheb1, 11.5},
		{cheb1, 12},
		{cheb1, 0},
		{cheb1, -1},
		{cheb1, 13},
		{cheb2, 0.3},
		{cheb2, 0.5},
		{cheb2, 0},
		{cheb2, 12},
		{ellip, -0.2},
		{ellip, -11.97},
		{ellip, -11.95},
		{ellip, 3},
		{cheb1, math.NaN()},
	} {
		if _, err := ShelfEdgeOmega(c.s, c.target); !errors.Is(err, ErrInvalidParams) {
			t.Errorf("%s target %g: err = %v, want ErrInvalidParams", name(c.s), c.target, err)
		}
	}
}

func TestShelfSpec_Validation(t *testing.T) {
	t.Parallel()

	bad := []ShelfSpec{
		{Family: ShelfChebyshev1, Order: 0, GainDB: 6, ShelfRippleDB: 1},
		{Family: ShelfChebyshev1, Order: 2, GainDB: 0, ShelfRippleDB: 1},
		{Family: ShelfChebyshev1, Order: 2, GainDB: math.NaN(), ShelfRippleDB: 1},
		{Family: ShelfChebyshev1, Order: 2, GainDB: 6, ShelfRippleDB: 3},
		{Family: ShelfChebyshev1, Order: 2, GainDB: 6, ShelfRippleDB: 0},
		{Family: ShelfChebyshev2, Order: 2, GainDB: 6, FlatRippleDB: math.Inf(1)},
		{Family: ShelfElliptic, Order: 2, GainDB: 6, ShelfRippleDB: 0.05},
		{Family: 0, Order: 2, GainDB: 6, ShelfRippleDB: 1, FlatRippleDB: 1},
	}

	for _, s := range bad {
		if _, err := ShelfPrototype(s, 1); !errors.Is(err, ErrInvalidParams) {
			t.Errorf("%+v: err = %v, want ErrInvalidParams", s, err)
		}
	}

	if _, err := ShelfPrototype(ShelfSpec{Family: ShelfChebyshev1, Order: 2, GainDB: 6, ShelfRippleDB: 1}, 0); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("wc = 0: err = %v, want ErrInvalidParams", err)
	}
}

// TestShelfPrototype_MidpointAndReciprocity: the midpoint lands on wc and a
// cut is the exact reciprocal of the boost.
func TestShelfPrototype_MidpointAndReciprocity(t *testing.T) {
	t.Parallel()

	for _, s := range shelfSpecs() {
		if s.GainDB < 0 {
			continue
		}

		const wc = 0.3

		boost, err := ShelfPrototype(s, wc)
		if err != nil {
			t.Fatalf("%s: %v", name(s), err)
		}

		cutSpec := s
		cutSpec.GainDB = -s.GainDB

		cut, err := ShelfPrototype(cutSpec, wc)
		if err != nil {
			t.Fatalf("%s cut: %v", name(s), err)
		}

		if got := 20 * math.Log10(AnalogMagnitude(boost, wc)); math.Abs(got-s.GainDB/2) > conditionedTol(boost, wc) {
			t.Errorf("%s: |H(wc)| = %.12f dB, want %.12f", name(s), got, s.GainDB/2)
		}

		for i := 0; i <= 300; i++ {
			omega := 1e-3 * math.Pow(1e6, float64(i)/300)
			if p := AnalogMagnitude(boost, omega) * AnalogMagnitude(cut, omega); math.Abs(p-1) > 1e-10 {
				t.Fatalf("%s Ω=%g: |boost|·|cut| = %.15f", name(s), omega, p)
			}
		}
	}
}

// TestShelfPrototype_TinyGains: gains far below what linear-amplitude
// arithmetic resolves still give a valid, finite, near-unity design.
func TestShelfPrototype_TinyGains(t *testing.T) {
	t.Parallel()

	for _, fam := range []ShelfFamily{ShelfChebyshev1, ShelfChebyshev2, ShelfElliptic} {
		for _, gain := range []float64{1e-6, 1e-9, 1e-12, -1e-14, 1e-300} {
			r := math.Abs(gain) / 4
			s := ShelfSpec{Family: fam, Order: 5, GainDB: gain, ShelfRippleDB: r, FlatRippleDB: r}

			secs, err := ShelfPrototype(s, 1)
			if err != nil {
				t.Fatalf("%s: %v", name(s), err)
			}

			for _, omega := range []float64{0, 0.5, 1, 2, 1e3} {
				if got := 20 * math.Log10(AnalogMagnitude(secs, omega)); math.Abs(got) > 2*math.Abs(gain)+1e-13 {
					t.Errorf("%s Ω=%g: %g dB", name(s), omega, got)
				}
			}
		}
	}
}
