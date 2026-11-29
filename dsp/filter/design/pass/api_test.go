package pass

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// designer is one cascade designer reduced to a common signature for the
// table tests: args are freq, ripple, stopband, sampleRate (unused ones are
// ignored).
type designer struct {
	name     string
	maxOrder int
	minOrder int
	// floats lists the indices into args that the designer reads.
	floats []int
	design func(freq float64, order int, ripple, stopband, sr float64) ([]biquad.Coefficients, error)
	// edgeDB is the specified |H(freq)| in dB.
	edgeDB func(order int, ripple, stopband float64) float64
}

const (
	argFreq = iota
	argRipple
	argStopband
	argRate
)

var minus3dB = -10 * math.Log10(2)

func allDesigners() []designer {
	fixed := func(v float64) func(int, float64, float64) float64 {
		return func(int, float64, float64) float64 { return v }
	}
	ripple := func(_ int, r, _ float64) float64 { return -r }
	stop := func(_ int, _, s float64) float64 { return -s }

	return []designer{
		{"ButterworthLP", MaxOrder, 1, []int{argFreq, argRate}, func(f float64, n int, _, _, sr float64) ([]biquad.Coefficients, error) {
			return ButterworthLP(f, n, sr)
		}, fixed(minus3dB)},
		{"ButterworthHP", MaxOrder, 1, []int{argFreq, argRate}, func(f float64, n int, _, _, sr float64) ([]biquad.Coefficients, error) {
			return ButterworthHP(f, n, sr)
		}, fixed(minus3dB)},
		{"LinkwitzRileyLP", MaxOrder, 2, []int{argFreq, argRate}, func(f float64, n int, _, _, sr float64) ([]biquad.Coefficients, error) {
			return LinkwitzRileyLP(f, n, sr)
		}, fixed(2 * minus3dB)},
		{"LinkwitzRileyHP", MaxOrder, 2, []int{argFreq, argRate}, func(f float64, n int, _, _, sr float64) ([]biquad.Coefficients, error) {
			return LinkwitzRileyHP(f, n, sr)
		}, fixed(2 * minus3dB)},
		{"Chebyshev1LP", MaxOrder, 1, []int{argFreq, argRipple, argRate}, func(f float64, n int, r, _, sr float64) ([]biquad.Coefficients, error) {
			return Chebyshev1LP(f, n, r, sr)
		}, ripple},
		{"Chebyshev1HP", MaxOrder, 1, []int{argFreq, argRipple, argRate}, func(f float64, n int, r, _, sr float64) ([]biquad.Coefficients, error) {
			return Chebyshev1HP(f, n, r, sr)
		}, ripple},
		{"Chebyshev2LP", MaxOrder, 1, []int{argFreq, argStopband, argRate}, func(f float64, n int, _, s, sr float64) ([]biquad.Coefficients, error) {
			return Chebyshev2LP(f, n, s, sr)
		}, stop},
		{"Chebyshev2HP", MaxOrder, 1, []int{argFreq, argStopband, argRate}, func(f float64, n int, _, s, sr float64) ([]biquad.Coefficients, error) {
			return Chebyshev2HP(f, n, s, sr)
		}, stop},
		{"Chebyshev2LP3dB", MaxOrder, 1, []int{argFreq, argStopband, argRate}, func(f float64, n int, _, s, sr float64) ([]biquad.Coefficients, error) {
			return Chebyshev2LP3dB(f, n, s, sr)
		}, fixed(minus3dB)},
		{"Chebyshev2HP3dB", MaxOrder, 1, []int{argFreq, argStopband, argRate}, func(f float64, n int, _, s, sr float64) ([]biquad.Coefficients, error) {
			return Chebyshev2HP3dB(f, n, s, sr)
		}, fixed(minus3dB)},
		{"EllipticLP", MaxEllipticOrder, 1, []int{argFreq, argRipple, argStopband, argRate}, func(f float64, n int, r, s, sr float64) ([]biquad.Coefficients, error) {
			return EllipticLP(f, n, r, s, sr)
		}, ripple},
		{"EllipticHP", MaxEllipticOrder, 1, []int{argFreq, argRipple, argStopband, argRate}, func(f float64, n int, r, s, sr float64) ([]biquad.Coefficients, error) {
			return EllipticHP(f, n, r, s, sr)
		}, ripple},
		{"BesselLP", MaxBesselOrder, 1, []int{argFreq, argRate}, func(f float64, n int, _, _, sr float64) ([]biquad.Coefficients, error) {
			return BesselLP(f, n, sr)
		}, fixed(minus3dB)},
		{"BesselHP", MaxBesselOrder, 1, []int{argFreq, argRate}, func(f float64, n int, _, _, sr float64) ([]biquad.Coefficients, error) {
			return BesselHP(f, n, sr)
		}, fixed(minus3dB)},
	}
}

// TestDesigners_RejectInvalidArguments feeds NaN, ±Inf, zero and negative
// values into every float argument a designer reads, plus out-of-range
// orders and frequencies, and expects ErrInvalidParams with nil sections.
// Before the API change, NaN ripple produced NaN coefficients and a
// non-positive ripple was silently replaced by 1.
func TestDesigners_RejectInvalidArguments(t *testing.T) {
	valid := [4]float64{1000, 0.5, 60, 48000}
	bad := []float64{math.NaN(), math.Inf(1), math.Inf(-1), 0, -1}

	for _, d := range allDesigners() {
		if _, err := d.design(valid[0], 4, valid[1], valid[2], valid[3]); err != nil {
			t.Fatalf("%s: valid arguments rejected: %v", d.name, err)
		}

		check := func(desc string, args [4]float64, order int) {
			t.Helper()

			got, err := d.design(args[0], order, args[1], args[2], args[3])
			if got != nil || !errors.Is(err, ErrInvalidParams) {
				t.Errorf("%s %s: got %d sections, err %v; want nil, ErrInvalidParams", d.name, desc, len(got), err)
			}
		}

		for _, idx := range d.floats {
			for _, v := range bad {
				args := valid
				args[idx] = v
				check(fmt.Sprintf("arg %d = %v", idx, v), args, 4)
			}
		}

		for _, f := range []float64{24000, 30000} {
			args := valid
			args[argFreq] = f
			check(fmt.Sprintf("freq %v", f), args, 4)
		}

		for _, n := range []int{d.minOrder - 1, -3, d.maxOrder + 1} {
			check(fmt.Sprintf("order %d", n), valid, n)
		}
	}

	if _, err := EllipticLP(1000, 4, 60, 60, 48000); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("EllipticLP stopband == ripple: err = %v, want ErrInvalidParams", err)
	}

	for _, fn := range []func(float64, int, float64, float64, float64) (float64, error){EllipticLPStopbandEdge, EllipticHPStopbandEdge} {
		if _, err := fn(1000, 4, math.NaN(), 60, 48000); !errors.Is(err, ErrInvalidParams) {
			t.Errorf("stopband edge with NaN ripple: err = %v, want ErrInvalidParams", err)
		}
	}
}

// assertSectionOrder checks the package's documented section order:
// ascending Q, first-order sections last.
func assertSectionOrder(t *testing.T, sections []biquad.Coefficients) {
	t.Helper()

	prev := 0.0
	firstOrderSeen := false

	for i, s := range sections {
		q := sectionQ(s)
		if q == 0 {
			firstOrderSeen = true
			continue
		}

		if firstOrderSeen {
			t.Errorf("section %d (Q=%.6f) follows a first-order section", i, q)
		}

		if q < prev*(1-1e-9) {
			t.Errorf("section %d: Q=%.9f after Q=%.9f, want ascending", i, q, prev)
		}

		prev = q
	}
}

// TestDesigners_SectionOrder checks the section order and the section count
// for every family, odd and even orders, lowpass and highpass.
func TestDesigners_SectionOrder(t *testing.T) {
	for _, d := range allDesigners() {
		for order := max(d.minOrder, 1); order <= 9; order++ {
			sections, err := d.design(1000, order, 0.5, 60, 48000)
			if err != nil {
				t.Fatalf("%s N=%d: %v", d.name, order, err)
			}

			wantLen := (order + 1) / 2
			if d.minOrder == 2 { // Linkwitz-Riley: two Butterworth prototypes
				wantLen = (order/2+1)/2 + ((order+1)/2+1)/2
			}

			if len(sections) != wantLen {
				t.Errorf("%s N=%d: %d sections, want %d", d.name, order, len(sections), wantLen)
			}

			assertSectionOrder(t, sections)
		}
	}
}

// TestDesigners_LowCutoffHighOrder covers fc = 20 Hz at 192 kHz with orders
// 12 to 16: every section stable, every coefficient finite and the edge gain
// on specification. The highest-Q poles sit within about 1e-5 of the unit
// circle near z = 1, where rounding the direct-form coefficients A1 ≈ −2 and
// A2 ≈ 1 to float64 already moves the response by up to 2e-6 dB (elliptic,
// N = 16; the same designs at 1 kHz / 48 kHz are exact to 1e-10 dB). The edge
// gain is therefore checked to 1e-5 dB here.
func TestDesigners_LowCutoffHighOrder(t *testing.T) {
	const (
		sr = 192000.0
		fc = 20.0
	)

	worst := 0.0

	for _, d := range allDesigners() {
		for order := 12; order <= 16; order++ {
			sections, err := d.design(fc, order, 0.5, 60, sr)
			if err != nil {
				t.Errorf("%s N=%d: %v", d.name, order, err)
				continue
			}

			for _, s := range sections {
				assertFiniteCoefficients(t, s)
				assertStableSection(t, s)
			}

			want := d.edgeDB(order, 0.5, 60)
			got := cascadeMagDB(sections, fc, sr)
			worst = math.Max(worst, math.Abs(got-want))

			if math.Abs(got-want) > 1e-5 {
				t.Errorf("%s N=%d: |H(%g Hz)| = %.9f dB, want %.9f", d.name, order, fc, got, want)
			}
		}
	}

	t.Logf("worst edge-gain error %.3g dB", worst)
}

// TestDesigners_AllOrdersStable designs every supported order at three
// corner frequencies and checks stability, finiteness and the edge gain.
func TestDesigners_AllOrdersStable(t *testing.T) {
	for _, d := range allDesigners() {
		for _, fc := range []float64{30, 1000, 20000} {
			for order := d.minOrder; order <= d.maxOrder; order++ {
				sections, err := d.design(fc, order, 0.5, 60, 48000)
				if err != nil {
					t.Errorf("%s fc=%g N=%d: %v", d.name, fc, order, err)
					continue
				}

				for _, s := range sections {
					assertFiniteCoefficients(t, s)
					assertStableSection(t, s)
				}

				// 1e-5 dB as in TestDesigners_LowCutoffHighOrder: elliptic N=20
				// at 30 Hz reaches 1.3e-6 dB from coefficient rounding alone.
				want := d.edgeDB(order, 0.5, 60)
				if got := cascadeMagDB(sections, fc, 48000); math.Abs(got-want) > 1e-5 {
					t.Errorf("%s fc=%g N=%d: |H(fc)| = %.9f dB, want %.9f", d.name, fc, order, got, want)
				}
			}
		}
	}
}
