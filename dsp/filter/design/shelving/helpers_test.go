package shelving

import (
	"math"
	"math/cmplx"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

const testSR = 48000.0

// absClose reports |a − b| <= tol.
func absClose(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

// relClose reports |a − b| <= tol·max(|a|, |b|).
func relClose(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol*math.Max(math.Abs(a), math.Abs(b))
}

// anchorTol is the tolerance for the level at freqHz: 1e-9 dB plus the level
// uncertainty that storing the coefficients in float64 imposes. Rounding a
// coefficient by one ulp (ε ≈ 2.2e-16) moves a pole pair at angle θ by about
// ε/(2θ); near a pole at radius r that changes the level by roughly
// 8.7 dB · ε/(2θ·(1−r)). θ is taken from freqHz (the shelf poles cluster
// around the corner) and r from the pole closest to the unit circle, with a
// safety factor of 10. The bound stays at 1e-9 dB except for poles within
// about 1e-5 of the unit circle, which occur for high-order elliptic shelves
// with small gain-to-ripple ratios and for very low freqHz/fs.
func anchorTol(sections []biquad.Coefficients, freqHz, sampleRate float64) float64 {
	const eps = 2.2e-16

	rMax := 0.0

	for _, s := range sections {
		r := math.Sqrt(math.Abs(s.A2))
		if s.A2 == 0 {
			r = math.Abs(s.A1)
		}

		rMax = math.Max(rMax, r)
	}

	theta := 2 * math.Pi * math.Min(freqHz, sampleRate/2-freqHz) / sampleRate

	return 1e-9 + 10*8.7*eps/(2*theta*(1-rMax))
}

// assertIdentitySections checks that a zero-gain design is n exact identity
// sections.
func assertIdentitySections(t *testing.T, sections []biquad.Coefficients, n int) {
	t.Helper()

	if len(sections) != n {
		t.Fatalf("got %d sections, want %d identity sections", len(sections), n)
	}

	for i, s := range sections {
		if s != biquad.Identity() {
			t.Errorf("section %d = %+v, want identity", i, s)
		}
	}
}

// assertReciprocal checks |H(gainDB)|·|H(−gainDB)| = 1 to 1e-9 on a dense
// grid from DC to Nyquist.
func assertReciprocal(
	t *testing.T,
	design func(sampleRate, freqHz, gainDB float64, order int) ([]biquad.Coefficients, error),
	gainDB float64, order int,
) {
	t.Helper()

	boost, err := design(testSR, 1000, gainDB, order)
	if err != nil {
		t.Fatal(err)
	}

	cut, err := design(testSR, 1000, -gainDB, order)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i <= 4000; i++ {
		f := testSR / 2 * float64(i) / 4000
		if p := cmplx.Abs(cascadeResponse(boost, f, testSR) * cascadeResponse(cut, f, testSR)); !absClose(p, 1, 1e-9) {
			t.Fatalf("f=%g Hz: |H_boost|·|H_cut| = %.15f, want 1", f, p)
		}
	}
}

func cascadeResponse(sections []biquad.Coefficients, freqHz, sampleRate float64) complex128 {
	h := complex(1, 0)
	for i := range sections {
		h *= sections[i].Response(freqHz, sampleRate)
	}

	return h
}

func cascadeMagnitudeDB(sections []biquad.Coefficients, freqHz, sampleRate float64) float64 {
	h := cascadeResponse(sections, freqHz, sampleRate)
	return 20 * math.Log10(cmplx.Abs(h))
}

// dcGainDB evaluates the cascade exactly at z = 1.
func dcGainDB(sections []biquad.Coefficients) float64 {
	h := 1.0
	for _, s := range sections {
		h *= (s.B0 + s.B1 + s.B2) / (1 + s.A1 + s.A2)
	}

	return 20 * math.Log10(math.Abs(h))
}

// nyquistGainDB evaluates the cascade exactly at z = −1.
func nyquistGainDB(sections []biquad.Coefficients) float64 {
	h := 1.0
	for _, s := range sections {
		h *= (s.B0 - s.B1 + s.B2) / (1 - s.A1 + s.A2)
	}

	return 20 * math.Log10(math.Abs(h))
}

// sectionStable reports whether the poles of one section lie strictly inside
// the unit circle. The triangle conditions |A2| < 1 and |A1| < 1 + A2 also
// cover first-order sections (A2 = 0), whose single pole is −A1.
func sectionStable(s biquad.Coefficients) bool {
	return math.Abs(s.A2) < 1 && math.Abs(s.A1) < 1+s.A2
}

// sectionsStable reports whether every pole of the cascade lies inside the unit
// circle, without failing a test (for use inside grid counters).
func sectionsStable(sections []biquad.Coefficients) bool {
	for _, s := range sections {
		if !sectionStable(s) {
			return false
		}
	}

	return true
}

func allPolesStable(t *testing.T, sections []biquad.Coefficients) {
	t.Helper()

	for i, s := range sections {
		if !sectionStable(s) {
			t.Errorf("section %d: poles outside unit circle (A1=%.9f A2=%.9f)", i, s.A1, s.A2)
		}
	}
}

func orderName(order int) string {
	return "M" + itoa(order)
}

func gainName(gain float64) string {
	if gain >= 0 {
		return "+" + ftoa(gain) + "dB"
	}

	return ftoa(gain) + "dB"
}

func freqName(freq float64) string {
	return ftoa(freq) + "Hz"
}

func itoa(n int) string {
	return ftoa(float64(n))
}

func ftoa(f float64) string {
	s := ""
	if f < 0 {
		s = "-"
		f = -f
	}

	whole := int(f)
	frac := f - float64(whole)

	result := s + intToStr(whole)
	if frac > 0.001 {
		result += "." + intToStr(int(frac*10))
	}

	return result
}

func intToStr(n int) string {
	if n == 0 {
		return "0"
	}

	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}

	return digits
}
