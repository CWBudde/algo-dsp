package pass

import (
	"errors"
	"math"
	"math/cmplx"
	"sort"
	"testing"
)

// besselTableDelayPoles is the order-1..10 table the designers used before
// the poles were computed: delay-normalised poles (upper-half-plane member of
// each pair, real pole last) and their −3 dB scale factors, from
// C.R. Bond, "Bessel Filter Constants", crbond.com/papers/bsf.pdf. The table
// carries 10 decimals for the poles and 14 for the scale factors.
var besselTableDelayPoles = [][]complex128{
	{},
	{complex(-1.0, 0)},
	{complex(-1.5, 0.8660254038)},
	{complex(-1.8389073227, 1.7543809598), complex(-2.3221853546, 0)},
	{complex(-2.1037893972, 2.6574180419), complex(-2.8962106028, 0.8672341289)},
	{complex(-2.3246743032, 3.5710229203), complex(-3.3519563992, 1.7426614162), complex(-3.6467385953, 0)},
	{complex(-2.5159322478, 4.4926729537), complex(-3.7357083563, 2.6262723114), complex(-4.2483593959, 0.8675096732)},
	{
		complex(-2.6856768789, 5.4206941307), complex(-4.0701391636, 3.5171740477),
		complex(-4.7582905282, 1.7392860613), complex(-4.9717868585, 0),
	},
	{
		complex(-2.8389839177, 6.3539112470), complex(-4.3682892668, 4.4144425006),
		complex(-5.2048407906, 2.6161751538), complex(-5.5878860022, 0.8676144454),
	},
	{
		complex(-2.9792607983, 7.2914651564), complex(-4.6384398714, 5.3172716754),
		complex(-5.6044218195, 3.4981415816), complex(-6.1293679040, 1.7378483835),
		complex(-6.2970079817, 0),
	},
	{
		complex(-3.1088931555, 8.2324678728), complex(-4.8862195924, 6.2249854825),
		complex(-5.9675283089, 4.3849471924), complex(-6.6152909655, 2.6115679208),
		complex(-6.9220449048, 0.8676594792),
	},
}

var besselTableScaleFactors = []float64{
	0, 1.0, 1.36165412871613, 1.75567236868121, 2.11391767490422, 2.42741070215263,
	2.70339506120292, 2.95172214703872, 3.17961723751065, 3.39169313891166, 3.59098059456916,
}

// upperPoles returns the upper-half-plane and real roots sorted by
// descending imaginary part.
func upperPoles(roots []complex128) []complex128 {
	var out []complex128

	for _, r := range roots {
		if imag(r) >= 0 {
			out = append(out, r)
		}
	}

	sort.Slice(out, func(i, j int) bool { return imag(out[i]) > imag(out[j]) })

	return out
}

// besselTableErrata is the largest pole deviation of the former table from
// the exact roots, per order. Orders 1 to 6 agree to the printed 10 decimals;
// orders 7 to 10 carry errors (largest: order 10, imaginary part of the
// highest pole, 8.2324678728 instead of 8.2326994591), which scipy's besselap
// confirms. The computed poles match scipy to 1e-12 (TestBessel_PolesMatchScipy).
var besselTableErrata = []float64{0, 6e-11, 6e-11, 6e-11, 6e-11, 6e-11, 6e-11, 2e-10, 7e-8, 2e-5, 3e-4}

// TestBessel_ComputedPolesMatchTable proves the computed poles reproduce the
// former order-10 table to its printed precision where the table is right,
// and bounds its known errors elsewhere.
func TestBessel_ComputedPolesMatchTable(t *testing.T) {
	for order := 1; order <= 10; order++ {
		roots, err := besselDelayRoots(order)
		if err != nil {
			t.Fatalf("N=%d: %v", order, err)
		}

		got := upperPoles(roots)
		want := besselTableDelayPoles[order]

		if len(got) != len(want) {
			t.Fatalf("N=%d: %d unique poles, table has %d", order, len(got), len(want))
		}

		for i := range want {
			if d := cmplx.Abs(got[i] - want[i]); d > besselTableErrata[order] {
				t.Errorf("N=%d pole %d: computed %v, table %v (|Δ| = %.2g)", order, i, got[i], want[i], d)
			}
		}

		if w3 := besselOmega3dB(roots); math.Abs(w3-besselTableScaleFactors[order]) > 1e-13 {
			t.Errorf("N=%d: ω₃ = %.15f, table %.15f", order, w3, besselTableScaleFactors[order])
		}
	}
}

// TestBessel_PolesMatchScipy compares the −3 dB normalised prototype poles
// with scipy's besselap(norm="mag") for orders 1 to 25.
func TestBessel_PolesMatchScipy(t *testing.T) {
	refs := mustScipyRefs(t)

	for _, ref := range refs.BesselPoles {
		proto, err := besselPrototype(ref.Order)
		if err != nil {
			t.Fatalf("N=%d: %v", ref.Order, err)
		}

		var want []complex128
		for i := range ref.Re {
			want = append(want, complex(ref.Re[i], ref.Im[i]))
		}

		want = upperPoles(want)

		var got []complex128
		for _, s := range proto.sections {
			got = append(got, s.pole)
		}

		got = upperPoles(got)

		if len(got) != len(want) {
			t.Fatalf("N=%d: %d unique poles, scipy %d", ref.Order, len(got), len(want))
		}

		for i := range want {
			if d := cmplx.Abs(got[i]-want[i]) / cmplx.Abs(want[i]); d > 1e-12 {
				t.Errorf("N=%d pole %d: %v, scipy %v (rel %.2g)", ref.Order, i, got[i], want[i], d)
			}
		}
	}
}

// TestBessel_Cutoff checks |H(fc)| = −3.0103 dB, a monotone magnitude and
// stability for every supported order.
func TestBessel_Cutoff(t *testing.T) {
	const sr = 48000.0

	minus3 := -10 * math.Log10(2)

	for _, hp := range []bool{false, true} {
		for order := 1; order <= MaxBesselOrder; order++ {
			design := BesselLP
			if hp {
				design = BesselHP
			}

			sections := mustDesign(design(1000, order, sr))
			for _, s := range sections {
				assertStableSection(t, s)
			}

			if got := cascadeMagDB(sections, 1000, sr); math.Abs(got-minus3) > tol {
				t.Errorf("hp=%v N=%d: |H(fc)| = %.12f dB, want %.12f", hp, order, got, minus3)
			}

			if v := monotoneViolation(sections, 1, sr/2*0.99, sr, 4000, hp); v > tol {
				t.Errorf("hp=%v N=%d: magnitude not monotone (%.3g dB)", hp, order, v)
			}
		}
	}

	if _, err := BesselLP(1000, MaxBesselOrder+1, sr); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("order %d: err = %v, want ErrInvalidParams", MaxBesselOrder+1, err)
	}
}

// TestBesselLP_GroupDelay checks the delay properties the documentation
// claims. At DC the digital delay equals the analog prototype's delay mapped
// through the bilinear transform, 1/(2·ω₃·wc) samples. Far below fc the
// delay stays flat to 1e-5 relative, which a Butterworth of the same order
// does not achieve (it drifts by more than 1e-3).
func TestBesselLP_GroupDelay(t *testing.T) {
	const (
		sr = 48000.0
		fc = 200.0
	)

	wc := math.Tan(math.Pi * fc / sr)

	for _, order := range []int{4, 6, 8} {
		roots, err := besselDelayRoots(order)
		if err != nil {
			t.Fatal(err)
		}

		// The −3 dB normalised prototype has DC delay ω₃; scaling to wc and
		// the bilinear transform's dΩ/dω = 1/2 at DC give ω₃/(2·wc) samples.
		want := besselOmega3dB(roots) / (2 * wc)

		bessel := mustDesign(BesselLP(fc, order, sr))
		butter := mustDesign(ButterworthLP(fc, order, sr))

		d0 := cascadeGroupDelay(bessel, 0.01*fc, sr)
		if math.Abs(d0-want)/want > 1e-6 {
			t.Errorf("N=%d: DC group delay %.9f samples, want %.9f", order, d0, want)
		}

		dev := math.Abs(cascadeGroupDelay(bessel, 0.2*fc, sr)-d0) / d0
		if dev > 1e-5 {
			t.Errorf("N=%d: Bessel delay drifts by %.3g between 0.01·fc and 0.2·fc", order, dev)
		}

		b0 := cascadeGroupDelay(butter, 0.01*fc, sr)
		if bdev := math.Abs(cascadeGroupDelay(butter, 0.2*fc, sr)-b0) / b0; bdev < 1e-3 {
			t.Errorf("N=%d: Butterworth delay drift %.3g is too small for this test to discriminate", order, bdev)
		}
	}
}
