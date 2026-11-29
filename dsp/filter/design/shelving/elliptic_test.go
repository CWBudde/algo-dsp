package shelving

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// shelfDesigner pairs a designer with a label so the low- and high-shelf
// variants can share one test body.
type shelfDesigner struct {
	name string
	fn   func(sampleRate, freqHz, gainDB, flatRippleDB float64, order int) ([]biquad.Coefficients, error)
}

func shelfDesigners() []shelfDesigner {
	return []shelfDesigner{
		{"low", EllipticLowShelf},
		{"high", EllipticHighShelf},
	}
}

// cutoffTargetDB is the magnitude the package's shelving designers must reach at
// the cutoff frequency: the geometric midpoint |H(f_c)| = sqrt(G).
func cutoffTargetDB(gainDB float64) float64 {
	return gainDB / 2
}

// ==== validation ====

func TestEllipticLowShelf_InvalidParams(t *testing.T) {
	tests := []struct {
		name         string
		sr, freq     float64
		gainDB       float64
		flatRippleDB float64
		order        int
	}{
		{"zero sample rate", 0, 1000, 12, 0.5, 4},
		{"negative sample rate", -48000, 1000, 12, 0.5, 4},
		{"zero frequency", testSR, 0, 12, 0.5, 4},
		{"negative frequency", testSR, -100, 12, 0.5, 4},
		{"frequency at Nyquist", testSR, testSR / 2, 12, 0.5, 4},
		{"frequency above Nyquist", testSR, testSR, 12, 0.5, 4},
		{"zero order", testSR, 1000, 12, 0.5, 0},
		{"negative order", testSR, 1000, 12, 0.5, -2},
		{"zero flatRipple", testSR, 1000, 12, 0, 4},
		{"negative flatRipple", testSR, 1000, 12, -0.5, 4},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := EllipticLowShelf(tt.sr, tt.freq, tt.gainDB, tt.flatRippleDB, tt.order); err == nil {
				t.Fatal("expected an error, got nil")
			}
		})
	}
}

func TestEllipticHighShelf_InvalidParams(t *testing.T) {
	if _, err := EllipticHighShelf(0, 1000, 12, 0.5, 4); err == nil {
		t.Error("zero sample rate should error")
	}

	if _, err := EllipticHighShelf(testSR, 1000, 12, 0, 4); err == nil {
		t.Error("zero flatRipple should error")
	}

	if _, err := EllipticHighShelf(testSR, 1000, 12, 0.5, 0); err == nil {
		t.Error("zero order should error")
	}
}

func TestEllipticShelf_ZeroGain(t *testing.T) {
	for _, design := range shelfDesigners() {
		t.Run(design.name, func(t *testing.T) {
			sections, err := design.fn(testSR, 1000, 0, 0.5, 4)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			assertIdentitySections(t, sections, 2)
		})
	}
}

// ==== structure ====

func TestEllipticShelf_SectionCount(t *testing.T) {
	for _, design := range shelfDesigners() {
		for order := 1; order <= 8; order++ {
			t.Run(design.name+"/"+orderName(order), func(t *testing.T) {
				sections, err := design.fn(testSR, 1000, 12, 0.5, order)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				if want := (order + 1) / 2; len(sections) != want {
					t.Errorf("section count = %d, want %d", len(sections), want)
				}
			})
		}
	}
}

func TestEllipticShelf_Stability(t *testing.T) {
	orders := []int{1, 2, 3, 4, 5, 6, 8, 10, 12}
	gains := []float64{-24, -12, -3, 3, 12, 24}

	for _, design := range shelfDesigners() {
		for _, order := range orders {
			for _, gain := range gains {
				sections, err := design.fn(testSR, 1000, gain, 0.5, order)
				if err != nil {
					t.Fatalf("%s %s %s: %v", design.name, orderName(order), gainName(gain), err)
				}

				allPolesStable(t, sections)
			}
		}
	}
}

// ==== the defining anchors ====

// TestEllipticShelf_CutoffAnchor is the test that pins freqHz to the same
// meaning the Butterworth and Chebyshev I designers give it.
func TestEllipticShelf_CutoffAnchor(t *testing.T) {
	gains := []float64{-24, -12, -6, -1, 1, 6, 12, 24}
	freqs := []float64{100, 300, 1000, 5000, 10000}

	for _, design := range shelfDesigners() {
		for order := 1; order <= 8; order++ {
			for _, gain := range gains {
				for _, freq := range freqs {
					sections, err := design.fn(testSR, freq, gain, 0.5, order)
					if err != nil {
						t.Fatalf("%s %s %s %s: %v",
							design.name, orderName(order), gainName(gain), freqName(freq), err)
					}

					got := cascadeMagnitudeDB(sections, freq, testSR)
					if want := cutoffTargetDB(gain); math.Abs(got-want) > anchorTol(sections, freq, testSR) {
						t.Errorf("%s %s %s %s: |H(fc)| = %.9f dB, want %.9f",
							design.name, orderName(order), gainName(gain), freqName(freq), got, want)
					}
				}
			}
		}
	}
}

func TestEllipticShelf_EndpointAnchors(t *testing.T) {
	const flatRippleDB = 0.5

	gains := []float64{-24, -12, -6, -0.1, 0.1, 6, 12, 24}

	for order := 1; order <= 8; order++ {
		for _, gain := range gains {
			// Even orders land exactly on the (capped) ripple bounds at the
			// band edges, odd orders on the nominal values.
			shelf, flat := gain, 0.0
			if order%2 == 0 {
				capDB := math.Abs(gain) / 4
				shelf = gain - math.Copysign(math.Min(DefaultShelfRippleDB, capDB), gain)
				flat = math.Copysign(math.Min(flatRippleDB, capDB), gain)
			}

			low, err := EllipticLowShelf(testSR, 1000, gain, flatRippleDB, order)
			if err != nil {
				t.Fatalf("low %s %s: %v", orderName(order), gainName(gain), err)
			}

			if got := dcGainDB(low); math.Abs(got-shelf) > 1e-9 {
				t.Errorf("low %s %s: DC = %.12f dB, want %.12f", orderName(order), gainName(gain), got, shelf)
			}

			if got := nyquistGainDB(low); math.Abs(got-flat) > 1e-9 {
				t.Errorf("low %s %s: Nyquist = %.12f dB, want %.12f", orderName(order), gainName(gain), got, flat)
			}

			high, err := EllipticHighShelf(testSR, 1000, gain, flatRippleDB, order)
			if err != nil {
				t.Fatalf("high %s %s: %v", orderName(order), gainName(gain), err)
			}

			if got := nyquistGainDB(high); math.Abs(got-shelf) > 1e-9 {
				t.Errorf("high %s %s: Nyquist = %.12f dB, want %.12f", orderName(order), gainName(gain), got, shelf)
			}

			if got := dcGainDB(high); math.Abs(got-flat) > 1e-9 {
				t.Errorf("high %s %s: DC = %.12f dB, want %.12f", orderName(order), gainName(gain), got, flat)
			}
		}
	}
}

// ==== equiripple behaviour ====

// TestEllipticLowShelf_FlatBandEquiripple checks the property that separates a
// genuine elliptic design from a Butterworth one: once the response has entered
// the reference band it never leaves the flatRippleDB envelope again, and it
// oscillates there with exactly M-1 local extrema.
func TestEllipticLowShelf_FlatBandEquiripple(t *testing.T) {
	const (
		steps        = 60000
		flatRippleDB = 0.5
	)

	gains := []float64{-24, -12, -3, 3, 12, 24}

	for order := 1; order <= 8; order++ {
		for _, gain := range gains {
			sections, err := EllipticLowShelf(testSR, 1000, gain, flatRippleDB, order)
			if err != nil {
				t.Fatalf("%s %s: %v", orderName(order), gainName(gain), err)
			}

			entered := false
			extrema := 0
			worst := 0.0

			var prev, prev2 float64

			for i := range steps {
				freq := 1 + (testSR/2-2)*float64(i)/float64(steps-1)
				mag := cascadeMagnitudeDB(sections, freq, testSR)

				if !entered && math.Abs(mag) <= flatRippleDB+1e-9 {
					entered = true
				}

				if entered {
					if dev := math.Abs(mag) - flatRippleDB; dev > worst {
						worst = dev
					}

					if i >= 2 && ((prev > prev2 && prev > mag) || (prev < prev2 && prev < mag)) {
						extrema++
					}
				}

				prev2, prev = prev, mag
			}

			if !entered {
				t.Errorf("%s %s: response never reached the %.2f dB envelope",
					orderName(order), gainName(gain), flatRippleDB)

				continue
			}

			if worst > 1e-9 {
				t.Errorf("%s %s: flat band exceeds the %.2f dB envelope by %.3e dB",
					orderName(order), gainName(gain), flatRippleDB, worst)
			}

			if extrema != order-1 {
				t.Errorf("%s %s: %d flat-band extrema, want %d",
					orderName(order), gainName(gain), extrema, order-1)
			}
		}
	}
}

// TestEllipticLowShelf_ShelfBandRipple checks the mirrored bound on the shelf
// side, DefaultShelfRippleDB for EllipticLowShelf.
func TestEllipticLowShelf_ShelfBandRipple(t *testing.T) {
	const steps = 20000

	gains := []float64{-24, -12, 12, 24}

	for order := 1; order <= 8; order++ {
		for _, gain := range gains {
			sections, err := EllipticLowShelf(testSR, 1000, gain, 0.5, order)
			if err != nil {
				t.Fatalf("%s %s: %v", orderName(order), gainName(gain), err)
			}

			entered := false
			worst := 0.0

			// Walk down from the cutoff towards DC; once inside the shelf
			// envelope the response must stay there.
			for i := range steps {
				freq := 1000 * (1 - float64(i)/float64(steps))
				dev := math.Abs(cascadeMagnitudeDB(sections, freq, testSR) - gain)

				if !entered && dev <= DefaultShelfRippleDB+1e-9 {
					entered = true
				}

				if entered && dev-DefaultShelfRippleDB > worst {
					worst = dev - DefaultShelfRippleDB
				}
			}

			if !entered {
				t.Errorf("%s %s: response never reached the shelf envelope",
					orderName(order), gainName(gain))

				continue
			}

			if worst > 1e-9 {
				t.Errorf("%s %s: shelf band exceeds the %.2f dB envelope by %.3e dB",
					orderName(order), gainName(gain), DefaultShelfRippleDB, worst)
			}
		}
	}
}

// ==== reciprocity and sweeps ====

// TestEllipticShelf_BoostCutInversion: with the midpoint cutoff a cut is the
// exact reciprocal of the boost (Holters & Zölzer eq. 11 generalised to every
// family).
func TestEllipticShelf_BoostCutInversion(t *testing.T) {
	for _, design := range shelfDesigners() {
		for order := 1; order <= 8; order++ {
			for _, gain := range []float64{0.1, 1, 12, 24} {
				assertReciprocal(t, func(fs, f, g float64, n int) ([]biquad.Coefficients, error) {
					return design.fn(fs, f, g, 0.5, n)
				}, gain, order)
			}
		}
	}
}

func TestEllipticShelf_VariousFrequencies(t *testing.T) {
	freqs := []float64{100, 300, 500, 1000, 2000, 5000, 10000}

	for _, design := range shelfDesigners() {
		for _, freq := range freqs {
			sections, err := design.fn(testSR, freq, 12, 0.5, 6)
			if err != nil {
				t.Fatalf("%s %s: %v", design.name, freqName(freq), err)
			}

			allPolesStable(t, sections)
		}
	}
}

func TestEllipticShelf_VariousFlatRipple(t *testing.T) {
	flatRipples := []float64{0.05, 0.1, 0.25, 0.5, 1.0, 2.0}

	for _, design := range shelfDesigners() {
		for _, flatRipple := range flatRipples {
			sections, err := design.fn(testSR, 1000, 18, flatRipple, 6)
			if err != nil {
				t.Fatalf("%s flatRipple %.2f: %v", design.name, flatRipple, err)
			}

			allPolesStable(t, sections)

			if got, want := cascadeMagnitudeDB(sections, 1000, testSR), cutoffTargetDB(18); math.Abs(got-want) > anchorTol(sections, 1000, testSR) {
				t.Errorf("%s flatRipple %.2f: |H(fc)| = %.9f dB, want %.9f", design.name, flatRipple, got, want)
			}
		}
	}
}

// ==== grids ====

const ellipticGridMaxExamples = 8

func ellipticGridCaseName(gainDB, flatRippleDB float64, order int, cutoffHz float64) string {
	return fmt.Sprintf("G%+.1f_FR%.2f_M%d_F%.0f", gainDB, flatRippleDB, order, cutoffHz)
}

func ellipticAppendFailure(examples *[]string, msg string) {
	if len(*examples) < ellipticGridMaxExamples {
		*examples = append(*examples, msg)
	}
}

func TestEllipticShelf_CutoffAnchorGrid(t *testing.T) {
	orders := []int{1, 2, 3, 4, 6, 8}
	cutoffs := []float64{300, 1000, 3000}
	flatRipples := []float64{0.1, 0.5, 1.0}
	gains := []float64{-24, -12, -6, -3, 3, 6, 12, 24}

	var examples []string

	total, failed := 0, 0

	for _, design := range shelfDesigners() {
		for _, order := range orders {
			for _, cutoff := range cutoffs {
				for _, flatRipple := range flatRipples {
					for _, gain := range gains {
						total++

						sections, err := design.fn(testSR, cutoff, gain, flatRipple, order)
						if err != nil {
							failed++

							ellipticAppendFailure(&examples, fmt.Sprintf("%s %s: %v",
								design.name, ellipticGridCaseName(gain, flatRipple, order, cutoff), err))

							continue
						}

						got := cascadeMagnitudeDB(sections, cutoff, testSR)
						if want := cutoffTargetDB(gain); math.Abs(got-want) > anchorTol(sections, cutoff, testSR) {
							failed++

							ellipticAppendFailure(&examples, fmt.Sprintf("%s %s: |H(fc)| = %.9f dB, want %.9f",
								design.name, ellipticGridCaseName(gain, flatRipple, order, cutoff), got, want))
						}
					}
				}
			}
		}
	}

	if failed > 0 {
		t.Fatalf("cutoff-anchor grid failures: %d/%d cases failed. First %d:\n%s",
			failed, total, len(examples), strings.Join(examples, "\n"))
	}
}

func TestEllipticShelf_StabilityGrid(t *testing.T) {
	orders := []int{1, 2, 3, 4, 5, 6, 8, 10}
	cutoffs := []float64{50, 300, 1000, 3000, 12000}
	flatRipples := []float64{0.1, 0.5, 1.0}
	gains := []float64{-30, -12, -3, 3, 12, 30}

	var examples []string

	total, failed := 0, 0

	for _, design := range shelfDesigners() {
		for _, order := range orders {
			for _, cutoff := range cutoffs {
				for _, flatRipple := range flatRipples {
					for _, gain := range gains {
						total++

						sections, err := design.fn(testSR, cutoff, gain, flatRipple, order)
						if err != nil {
							failed++

							ellipticAppendFailure(&examples, fmt.Sprintf("%s %s: %v",
								design.name, ellipticGridCaseName(gain, flatRipple, order, cutoff), err))

							continue
						}

						for i, s := range sections {
							if !sectionStable(s) {
								failed++

								ellipticAppendFailure(&examples, fmt.Sprintf("%s %s: section %d unstable (A1=%.6f A2=%.6f)",
									design.name, ellipticGridCaseName(gain, flatRipple, order, cutoff), i, s.A1, s.A2))

								break
							}
						}
					}
				}
			}
		}
	}

	if failed > 0 {
		t.Fatalf("stability grid failures: %d/%d cases failed. First %d:\n%s",
			failed, total, len(examples), strings.Join(examples, "\n"))
	}
}

// ==== shelf-side ripple parameter ====

// TestEllipticShelf_DefaultShelfRipple: the four-argument designers are the
// Ripples variants with DefaultShelfRippleDB.
func TestEllipticShelf_DefaultShelfRipple(t *testing.T) {
	for order := 1; order <= 6; order++ {
		a, err := EllipticLowShelf(testSR, 1000, 9, 0.3, order)
		if err != nil {
			t.Fatal(err)
		}

		b, err := EllipticLowShelfRipples(testSR, 1000, 9, DefaultShelfRippleDB, 0.3, order)
		if err != nil {
			t.Fatal(err)
		}

		c, err := EllipticHighShelf(testSR, 1000, 9, 0.3, order)
		if err != nil {
			t.Fatal(err)
		}

		d, err := EllipticHighShelfRipples(testSR, 1000, 9, DefaultShelfRippleDB, 0.3, order)
		if err != nil {
			t.Fatal(err)
		}

		for i := range a {
			if a[i] != b[i] || c[i] != d[i] {
				t.Fatalf("%s section %d differs from the Ripples variant", orderName(order), i)
			}
		}
	}
}

// TestEllipticShelf_ShelfRippleParameter: the shelf-side ripple is honoured:
// even orders sit on it at the band edge, the shelf band stays inside it, and
// a wider shelf ripple steepens the transition.
func TestEllipticShelf_ShelfRippleParameter(t *testing.T) {
	for _, shelfRipple := range []float64{0.01, 0.2, 1} {
		for _, gain := range []float64{-12, 12} {
			for _, order := range []int{2, 3, 4} {
				low, err := EllipticLowShelfRipples(testSR, 1000, gain, shelfRipple, 0.5, order)
				if err != nil {
					t.Fatal(err)
				}

				want := gain
				if order%2 == 0 {
					want = gain - math.Copysign(shelfRipple, gain)
				}

				if got := dcGainDB(low); math.Abs(got-want) > 1e-9 {
					t.Errorf("shelf %.2f %+g %s: DC = %.12f dB, want %.12f", shelfRipple, gain, orderName(order), got, want)
				}

				checkEnvelope(t, fmt.Sprintf("shelf %.2f %+g %s", shelfRipple, gain, orderName(order)),
					familyCase{shelfRipple: shelfRipple, flatRipple: 0.5}, low, 1000, gain)

				high, err := EllipticHighShelfRipples(testSR, 1000, gain, shelfRipple, 0.5, order)
				if err != nil {
					t.Fatal(err)
				}

				if got := nyquistGainDB(high); math.Abs(got-want) > 1e-9 {
					t.Errorf("high shelf %.2f %+g %s: Nyquist = %.12f dB, want %.12f", shelfRipple, gain, orderName(order), got, want)
				}
			}
		}
	}

	narrow, err := EllipticLowShelfRipples(testSR, 1000, 12, 0.01, 0.5, 4)
	if err != nil {
		t.Fatal(err)
	}

	wide, err := EllipticLowShelfRipples(testSR, 1000, 12, 1, 0.5, 4)
	if err != nil {
		t.Fatal(err)
	}

	// Transition width: frequency ratio between the 9 dB and 3 dB crossings,
	// both inside the monotonic transition for either design.
	width := func(s []biquad.Coefficients) float64 {
		return crossingHz(s, 3) / crossingHz(s, 9)
	}

	if n, w := width(narrow), width(wide); w >= n {
		t.Errorf("wider shelf ripple should steepen the transition: 9→3 dB ratio %.4f (1 dB) vs %.4f (0.01 dB)", w, n)
	}

	if _, err := EllipticLowShelfRipples(testSR, 1000, 12, 0, 0.5, 4); err == nil {
		t.Error("zero shelf ripple should error")
	}

	if _, err := EllipticHighShelfRipples(testSR, 1000, 12, math.NaN(), 0.5, 4); err == nil {
		t.Error("NaN shelf ripple should error")
	}
}

// TestEllipticShelf_GainDistributed: the shelf gain is spread evenly instead
// of sitting in the first biquad, every section carrying H(DC)^(1/n).
func TestEllipticShelf_GainDistributed(t *testing.T) {
	for _, gain := range []float64{-24, 12} {
		for order := 2; order <= 8; order++ {
			sections, err := EllipticLowShelf(testSR, 1000, gain, 0.5, order)
			if err != nil {
				t.Fatal(err)
			}

			per := dcGainDB(sections) / float64(len(sections))
			for i, s := range sections {
				if got := dcGainDB([]biquad.Coefficients{s}); !relClose(got, per, 1e-9) {
					t.Errorf("%+g dB %s section %d: DC %.9f dB, want %.9f", gain, orderName(order), i, got, per)
				}
			}
		}
	}
}

// crossingHz bisects (geometrically) for the frequency where a decreasing
// low-shelf boost crosses levelDB. The level must be crossed exactly once.
func crossingHz(sections []biquad.Coefficients, levelDB float64) float64 {
	lo, hi := 1.0, testSR/2-1
	for range 200 {
		mid := math.Sqrt(lo * hi)
		if cascadeMagnitudeDB(sections, mid, testSR) > levelDB {
			lo = mid
		} else {
			hi = mid
		}
	}

	return lo
}
