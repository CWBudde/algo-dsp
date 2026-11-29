package design

import (
	"errors"
	"math"
	"math/cmplx"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
	"github.com/cwbudde/algo-dsp/dsp/filter/design/pass"
)

const tol = 1e-9

func almostEqual(a, b, eps float64) bool {
	return math.Abs(a-b) <= eps
}

func TestBilinearTransform_NormalizesA0(t *testing.T) {
	got := BilinearTransform([3]float64{1, 1, 1}, 48000)
	if !almostEqual(got[0], 1, 1e-12) {
		t.Fatalf("got a0=%v, want 1", got[0])
	}

	for i := range got {
		if math.IsNaN(got[i]) || math.IsInf(got[i], 0) {
			t.Fatalf("coef[%d] invalid: %v", i, got[i])
		}
	}
}

func TestBiquadDesigners_BasicResponseShape(t *testing.T) {
	sr := 48000.0
	f := 1000.0
	q := 1 / math.Sqrt2

	lp := Lowpass(f, q, sr)
	if !(mag(lp, 100, sr) > mag(lp, 10000, sr)) {
		t.Fatal("lowpass shape check failed")
	}

	hp := Highpass(f, q, sr)
	if !(mag(hp, 10000, sr) > mag(hp, 100, sr)) {
		t.Fatal("highpass shape check failed")
	}

	bp := Bandpass(f, q, sr)
	if !(mag(bp, f, sr) > mag(bp, 100, sr) && mag(bp, f, sr) > mag(bp, 10000, sr)) {
		t.Fatal("bandpass shape check failed")
	}

	n := Notch(f, q, sr)
	if !(mag(n, f, sr) < mag(n, 100, sr) && mag(n, f, sr) < mag(n, 10000, sr)) {
		t.Fatal("notch shape check failed")
	}

	ap := Allpass(f, q, sr)
	for _, hz := range []float64{100, 500, 1000, 5000, 10000} {
		if !almostEqual(mag(ap, hz, sr), 1, 1e-6) {
			t.Fatalf("allpass magnitude at %v Hz = %v, want ~1", hz, mag(ap, hz, sr))
		}
	}
}

func TestEQDesigners_BasicBehavior(t *testing.T) {
	sampleRate := 48000.0
	freq := 1000.0
	q := 1.0

	peakUp := Peak(freq, 6, q, sampleRate)

	peakDown := Peak(freq, -6, q, sampleRate)
	if !(mag(peakUp, freq, sampleRate) > 1 && mag(peakDown, freq, sampleRate) < 1) {
		t.Fatal("peak filter gain check failed")
	}

	ls := LowShelf(500, 6, q, sampleRate)
	if !(mag(ls, 100, sampleRate) > mag(ls, 10000, sampleRate)) {
		t.Fatal("low shelf tilt check failed")
	}

	hs := HighShelf(4000, 6, q, sampleRate)
	if !(mag(hs, 10000, sampleRate) > mag(hs, 100, sampleRate)) {
		t.Fatal("high shelf tilt check failed")
	}
}

func TestDesigners_ValidateAcrossSampleRates(t *testing.T) {
	for _, sr := range []float64{44100, 48000, 96000, 192000} {
		for _, c := range []biquad.Coefficients{
			Lowpass(1000, 0.707, sr),
			Highpass(1000, 0.707, sr),
			Bandpass(1000, 1.2, sr),
			Notch(1000, 1.2, sr),
			Allpass(1000, 1.2, sr),
			Peak(1000, 3, 1.0, sr),
			LowShelf(300, 6, 1.0, sr),
			HighShelf(3000, -6, 1.0, sr),
		} {
			assertFiniteCoefficients(t, c)
			assertStableSection(t, c)
		}
	}
}

func TestButterworthLP_OrderAndShape(t *testing.T) {
	sr := 48000.0

	coeffs := mustCascade(ButterworthLP(1000, 5, sr))
	if len(coeffs) != 3 {
		t.Fatalf("len=%d, want 3", len(coeffs))
	}

	if coeffs[len(coeffs)-1].A2 != 0 || coeffs[len(coeffs)-1].B2 != 0 {
		t.Fatalf("expected final first-order section, got %#v", coeffs[len(coeffs)-1])
	}

	for _, c := range coeffs {
		assertStableSection(t, c)
	}

	chain := biquad.NewChain(coeffs)
	if !(magChain(chain, 100, sr) > magChain(chain, 10000, sr)) {
		t.Fatal("ButterworthLP response shape check failed")
	}
}

func TestButterworthHP_OrderAndShape(t *testing.T) {
	sampleRate := 48000.0

	coeffs := mustCascade(ButterworthHP(1000, 5, sampleRate))
	if len(coeffs) != 3 {
		t.Fatalf("len=%d, want 3", len(coeffs))
	}

	if coeffs[len(coeffs)-1].A2 != 0 || coeffs[len(coeffs)-1].B2 != 0 {
		t.Fatalf("expected final first-order section, got %#v", coeffs[len(coeffs)-1])
	}

	for _, c := range coeffs {
		assertStableSection(t, c)
	}

	chain := biquad.NewChain(coeffs)
	if !(magChain(chain, 10000, sampleRate) > magChain(chain, 100, sampleRate)) {
		t.Fatal("ButterworthHP response shape check failed")
	}
}

func TestChebyshevResponseShape(t *testing.T) {
	sr := 48000.0
	freq := 1000.0
	order := 4
	ripple := 2.0

	c1lp := biquad.NewChain(mustCascade(Chebyshev1LP(freq, order, ripple, sr)))
	c1hp := biquad.NewChain(mustCascade(Chebyshev1HP(freq, order, ripple, sr)))

	if !(magChain(c1lp, 100, sr) > magChain(c1lp, 10000, sr)) {
		t.Fatal("Chebyshev1LP shape check failed")
	}

	if !(magChain(c1hp, 10000, sr) > magChain(c1hp, 100, sr)) {
		t.Fatal("Chebyshev1HP shape check failed")
	}
}

func TestChebyshev2FiniteResponses(t *testing.T) {
	for _, sr := range []float64{44100, 48000, 96000, 192000} {
		for _, order := range []int{3, 4, 5} {
			lp := mustCascade(Chebyshev2LP(1000, order, 40, sr))

			hp := mustCascade(Chebyshev2HP(1000, order, 40, sr))
			if len(lp) == 0 || len(hp) == 0 {
				t.Fatalf("expected non-empty sections for sr=%v order=%d", sr, order)
			}

			for _, s := range lp {
				assertFiniteCoefficients(t, s)
			}

			for _, s := range hp {
				assertFiniteCoefficients(t, s)
			}

			chainLP := biquad.NewChain(lp)
			chainHP := biquad.NewChain(hp)

			for _, f := range []float64{10, 100, 1000, 5000, 10000, 20000} {
				if m := magChain(chainLP, f, sr); math.IsNaN(m) || math.IsInf(m, 0) {
					t.Fatalf("invalid Chebyshev2LP response at sr=%v order=%d f=%v", sr, order, f)
				}

				if m := magChain(chainHP, f, sr); math.IsNaN(m) || math.IsInf(m, 0) {
					t.Fatalf("invalid Chebyshev2HP response at sr=%v order=%d f=%v", sr, order, f)
				}
			}
		}
	}
}

func TestInvalidInputs(t *testing.T) {
	if got := Lowpass(1000, 0.707, 0); got != biquad.Identity() {
		t.Fatalf("expected pass-through coefficients for invalid sample rate, got %#v", got)
	}

	if got := Highpass(0, 0.707, 48000); got != biquad.Identity() {
		t.Fatalf("expected pass-through coefficients for invalid frequency, got %#v", got)
	}

	_ = Bandpass(1000, 0, 48000) // q<=0 path uses defaultQ
	_ = Notch(1000, -1, 48000)   // q<=0 path uses defaultQ
	_ = Allpass(1000, 0, 48000)  // q<=0 path uses defaultQ
	_ = Peak(1000, 3, 0, 48000)  // q<=0 path uses defaultQ
	_ = LowShelf(1000, 3, 0, 48000)
	_ = HighShelf(1000, 3, 0, 48000)

	if got := BilinearTransform([3]float64{1, 1, 1}, 0); got != ([3]float64{1, 0, 0}) {
		t.Fatalf("unexpected bilinear fallback: %#v", got)
	}

	if got := BilinearTransform([3]float64{0, 0, 0}, 48000); got != ([3]float64{1, 0, 0}) {
		t.Fatalf("unexpected bilinear zero-poly fallback: %#v", got)
	}

	if got, err := ButterworthLP(1000, 0, 48000); got != nil || !errors.Is(err, pass.ErrInvalidParams) {
		t.Fatalf("expected nil and ErrInvalidParams for order <= 0, got %#v, %v", got, err)
	}

	if got, err := ButterworthHP(1000, 0, 48000); got != nil || !errors.Is(err, pass.ErrInvalidParams) {
		t.Fatalf("expected nil and ErrInvalidParams for order <= 0, got %#v, %v", got, err)
	}
}

func mag(c biquad.Coefficients, freq, sr float64) float64 {
	h := c.Response(freq, sr)
	return cmplx.Abs(h)
}

func magChain(c *biquad.Chain, freq, sr float64) float64 {
	h := c.Response(freq, sr)
	return cmplx.Abs(h)
}

func assertFiniteCoefficients(t *testing.T, c biquad.Coefficients) {
	t.Helper()

	v := []float64{c.B0, c.B1, c.B2, c.A1, c.A2}
	for i := range v {
		if math.IsNaN(v[i]) || math.IsInf(v[i], 0) {
			t.Fatalf("invalid coefficient[%d]=%v", i, v[i])
		}
	}
}

func assertStableSection(t *testing.T, c biquad.Coefficients) {
	t.Helper()

	r1, r2 := sectionRoots(c)
	if cmplx.Abs(r1) >= 1+tol || cmplx.Abs(r2) >= 1+tol {
		t.Fatalf("unstable poles: |r1|=%v |r2|=%v coeff=%#v", cmplx.Abs(r1), cmplx.Abs(r2), c)
	}
}

func sectionRoots(c biquad.Coefficients) (complex128, complex128) {
	disc := complex(c.A1*c.A1-4*c.A2, 0)
	sqrtDisc := cmplx.Sqrt(disc)
	r1 := (-complex(c.A1, 0) + sqrtDisc) / 2
	r2 := (-complex(c.A1, 0) - sqrtDisc) / 2

	return r1, r2
}

// mustCascade unwraps a cascade designer result whose parameters are valid by
// construction.
func mustCascade(sections []biquad.Coefficients, err error) []biquad.Coefficients {
	if err != nil {
		panic(err)
	}

	return sections
}

// TestCascadeWrappersMatchPass checks that the design-level wrappers return
// exactly what the pass designers return, errors included. The designs
// themselves are tested against scipy references and analytic properties in
// the pass package.
func TestCascadeWrappersMatchPass(t *testing.T) {
	const (
		sr = 48000.0
		fc = 1000.0
	)

	type pair struct {
		name    string
		wrapper func(n int) ([]biquad.Coefficients, error)
		direct  func(n int) ([]biquad.Coefficients, error)
	}

	pairs := []pair{
		{"ButterworthLP", func(n int) ([]biquad.Coefficients, error) { return ButterworthLP(fc, n, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.ButterworthLP(fc, n, sr) }},
		{"ButterworthHP", func(n int) ([]biquad.Coefficients, error) { return ButterworthHP(fc, n, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.ButterworthHP(fc, n, sr) }},
		{"Chebyshev1LP", func(n int) ([]biquad.Coefficients, error) { return Chebyshev1LP(fc, n, 1, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.Chebyshev1LP(fc, n, 1, sr) }},
		{"Chebyshev1HP", func(n int) ([]biquad.Coefficients, error) { return Chebyshev1HP(fc, n, 1, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.Chebyshev1HP(fc, n, 1, sr) }},
		{"Chebyshev2LP", func(n int) ([]biquad.Coefficients, error) { return Chebyshev2LP(fc, n, 40, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.Chebyshev2LP(fc, n, 40, sr) }},
		{"Chebyshev2HP", func(n int) ([]biquad.Coefficients, error) { return Chebyshev2HP(fc, n, 40, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.Chebyshev2HP(fc, n, 40, sr) }},
		{"Chebyshev2LP3dB", func(n int) ([]biquad.Coefficients, error) { return Chebyshev2LP3dB(fc, n, 40, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.Chebyshev2LP3dB(fc, n, 40, sr) }},
		{"Chebyshev2HP3dB", func(n int) ([]biquad.Coefficients, error) { return Chebyshev2HP3dB(fc, n, 40, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.Chebyshev2HP3dB(fc, n, 40, sr) }},
		{"EllipticLP", func(n int) ([]biquad.Coefficients, error) { return EllipticLP(fc, n, 0.5, 60, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.EllipticLP(fc, n, 0.5, 60, sr) }},
		{"EllipticHP", func(n int) ([]biquad.Coefficients, error) { return EllipticHP(fc, n, 0.5, 60, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.EllipticHP(fc, n, 0.5, 60, sr) }},
		{"BesselLP", func(n int) ([]biquad.Coefficients, error) { return BesselLP(fc, n, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.BesselLP(fc, n, sr) }},
		{"BesselHP", func(n int) ([]biquad.Coefficients, error) { return BesselHP(fc, n, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.BesselHP(fc, n, sr) }},
		{"LinkwitzRileyLP", func(n int) ([]biquad.Coefficients, error) { return LinkwitzRileyLP(fc, n, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.LinkwitzRileyLP(fc, n, sr) }},
		{"LinkwitzRileyHP", func(n int) ([]biquad.Coefficients, error) { return LinkwitzRileyHP(fc, n, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.LinkwitzRileyHP(fc, n, sr) }},
		{"LinkwitzRileyHPInverted", func(n int) ([]biquad.Coefficients, error) { return LinkwitzRileyHPInverted(fc, n, sr) }, func(n int) ([]biquad.Coefficients, error) { return pass.LinkwitzRileyHPInverted(fc, n, sr) }},
	}

	for _, p := range pairs {
		for _, n := range []int{0, 1, 2, 5, 8} {
			got, gotErr := p.wrapper(n)
			want, wantErr := p.direct(n)

			if (gotErr == nil) != (wantErr == nil) {
				t.Errorf("%s N=%d: err %v, pass err %v", p.name, n, gotErr, wantErr)
				continue
			}

			if gotErr != nil && !errors.Is(gotErr, pass.ErrInvalidParams) {
				t.Errorf("%s N=%d: err %v does not wrap pass.ErrInvalidParams", p.name, n, gotErr)
			}

			if len(got) != len(want) {
				t.Errorf("%s N=%d: %d sections, pass %d", p.name, n, len(got), len(want))
				continue
			}

			for i := range got {
				if got[i] != want[i] {
					t.Errorf("%s N=%d section %d: %+v, pass %+v", p.name, n, i, got[i], want[i])
				}
			}
		}
	}
}
