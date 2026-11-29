package shelving

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// Analytic property tests shared by all four families. They use only the
// designer signatures, so they can be run against older revisions too.

type designFn func(sampleRate, freqHz, gainDB float64, order int) ([]biquad.Coefficients, error)

type familyCase struct {
	name string
	low  designFn
	high designFn
	// Requested ripples (dB); zero when the family has no such ripple.
	shelfRipple, flatRipple float64
	// Monotonic on the shelf / flat side of the transition.
	monoShelf, monoFlat bool
}

const (
	propRipple      = 0.5
	propShelfRipple = 0.05 // the elliptic default
	propGainFrac    = 0.25 // ripple cap as a fraction of |gainDB|
	anchorTolDB     = 1e-9
)

func propFamilies() []familyCase {
	return []familyCase{
		{
			name: "butterworth", low: ButterworthLowShelf, high: ButterworthHighShelf,
			monoShelf: true, monoFlat: true,
		},
		{
			name: "chebyshev1",
			low: func(fs, f, g float64, n int) ([]biquad.Coefficients, error) {
				return Chebyshev1LowShelf(fs, f, g, propRipple, n)
			},
			high: func(fs, f, g float64, n int) ([]biquad.Coefficients, error) {
				return Chebyshev1HighShelf(fs, f, g, propRipple, n)
			},
			shelfRipple: propRipple, monoFlat: true,
		},
		{
			name: "chebyshev2",
			low: func(fs, f, g float64, n int) ([]biquad.Coefficients, error) {
				return Chebyshev2LowShelf(fs, f, g, propRipple, n)
			},
			high: func(fs, f, g float64, n int) ([]biquad.Coefficients, error) {
				return Chebyshev2HighShelf(fs, f, g, propRipple, n)
			},
			flatRipple: propRipple, monoShelf: true,
		},
		{
			name: "elliptic",
			low: func(fs, f, g float64, n int) ([]biquad.Coefficients, error) {
				return EllipticLowShelf(fs, f, g, propRipple, n)
			},
			high: func(fs, f, g float64, n int) ([]biquad.Coefficients, error) {
				return EllipticHighShelf(fs, f, g, propRipple, n)
			},
			shelfRipple: propShelfRipple, flatRipple: propRipple,
		},
	}
}

func effRipple(r, gainDB float64) float64 {
	return math.Min(r, math.Abs(gainDB)*propGainFrac)
}

// expectedEndpoints returns the exact low-shelf DC and Nyquist gains.
func (fc familyCase) expectedEndpoints(gainDB float64, order int) (dc, nyq float64) {
	dc, nyq = gainDB, 0
	if order%2 == 1 {
		return dc, nyq
	}

	if fc.shelfRipple > 0 {
		dc = gainDB - math.Copysign(effRipple(fc.shelfRipple, gainDB), gainDB)
	}

	if fc.flatRipple > 0 {
		nyq = math.Copysign(effRipple(fc.flatRipple, gainDB), gainDB)
	}

	return dc, nyq
}

var (
	propGains  = []float64{-24, -12, -6, -1, 1, 6, 12, 24}
	propFreqs  = []float64{100, 1000, 10000}
	propOrders = []int{1, 2, 3, 4, 5, 6, 7, 8}
)

func caseName(fam, side string, order int, gainDB, freq float64) string {
	return fmt.Sprintf("%s/%s/M%d/%+gdB/%gHz", fam, side, order, gainDB, freq)
}

// TestShelfProperty_MidpointAtCutoff: every family passes gainDB/2 exactly at
// freqHz, for boost and cut, low and high shelves, odd and even orders.
func TestShelfProperty_MidpointAtCutoff(t *testing.T) {
	for _, fc := range propFamilies() {
		for _, side := range []string{"low", "high"} {
			design := fc.low
			if side == "high" {
				design = fc.high
			}

			for _, order := range propOrders {
				for _, gain := range propGains {
					for _, freq := range propFreqs {
						name := caseName(fc.name, side, order, gain, freq)

						sections, err := design(testSR, freq, gain, order)
						if err != nil {
							t.Errorf("%s: %v", name, err)
							continue
						}

						if got := cascadeMagnitudeDB(sections, freq, testSR); !absClose(got, gain/2, anchorTol(sections, freq, testSR)) {
							t.Errorf("%s: |H(fc)| = %.12f dB, want %.12f", name, got, gain/2)
						}
					}
				}
			}
		}
	}
}

// TestShelfProperty_BoostCutReciprocal: |H_boost|·|H_cut| = 1 everywhere.
func TestShelfProperty_BoostCutReciprocal(t *testing.T) {
	for _, fc := range propFamilies() {
		for _, side := range []string{"low", "high"} {
			design := fc.low
			if side == "high" {
				design = fc.high
			}

			for _, order := range propOrders {
				for _, gain := range []float64{1, 6, 12, 24} {
					name := caseName(fc.name, side, order, gain, 1000)

					boost, err := design(testSR, 1000, gain, order)
					if err != nil {
						t.Errorf("%s boost: %v", name, err)
						continue
					}

					cut, err := design(testSR, 1000, -gain, order)
					if err != nil {
						t.Errorf("%s cut: %v", name, err)
						continue
					}

					worst := 0.0

					for i := 0; i <= 2000; i++ {
						f := testSR / 2 * float64(i) / 2000
						p := cascadeResponse(boost, f, testSR) * cascadeResponse(cut, f, testSR)
						worst = math.Max(worst, math.Abs(math.Hypot(real(p), imag(p))-1))
					}

					if worst > 1e-9 {
						t.Errorf("%s: max ||H_boost|·|H_cut| − 1| = %.3e", name, worst)
					}
				}
			}
		}
	}
}

// TestShelfProperty_EndpointGains: DC and Nyquist gains are exact for every
// family (odd orders: gain and 0 dB; even orders: the ripple bounds).
func TestShelfProperty_EndpointGains(t *testing.T) {
	for _, fc := range propFamilies() {
		for _, order := range propOrders {
			for _, gain := range propGains {
				dc, nyq := fc.expectedEndpoints(gain, order)
				name := caseName(fc.name, "low", order, gain, 1000)

				low, err := fc.low(testSR, 1000, gain, order)
				if err != nil {
					t.Errorf("%s: %v", name, err)
					continue
				}

				if got := dcGainDB(low); !absClose(got, dc, anchorTolDB) {
					t.Errorf("%s: DC = %.12f dB, want %.12f", name, got, dc)
				}

				if got := nyquistGainDB(low); !absClose(got, nyq, anchorTolDB) {
					t.Errorf("%s: Nyquist = %.12f dB, want %.12f", name, got, nyq)
				}

				high, err := fc.high(testSR, 1000, gain, order)
				if err != nil {
					t.Errorf("%s high: %v", name, err)
					continue
				}

				if got := nyquistGainDB(high); !absClose(got, dc, anchorTolDB) {
					t.Errorf("%s high: Nyquist = %.12f dB, want %.12f", name, got, dc)
				}

				if got := dcGainDB(high); !absClose(got, nyq, anchorTolDB) {
					t.Errorf("%s high: DC = %.12f dB, want %.12f", name, got, nyq)
				}
			}
		}
	}
}

// checkEnvelope walks a low shelf from DC to Nyquist on a dense grid and checks
// the ripple envelope of its family. Magnitudes are mirrored to a boost so a
// single set of bounds applies to cuts too.
func checkEnvelope(t *testing.T, name string, fc familyCase, sections []biquad.Coefficients,
	freq, gain float64,
) {
	t.Helper()

	const (
		steps = 40000
		tol   = 1e-9
	)

	sign := math.Copysign(1, gain)
	g := math.Abs(gain)
	rShelf := effRipple(fc.shelfRipple, gain)
	rFlat := effRipple(fc.flatRipple, gain)

	enteredShelf := false
	prev := math.Inf(1)

	// Shelf side: walk from the cutoff down to DC. Once the response is
	// within the shelf envelope [g − rShelf, g] it must stay there.
	for i := 0; i <= steps; i++ {
		f := freq * (1 - float64(i)/steps)
		mag := sign * cascadeMagnitudeDB(sections, f, testSR)

		if mag < -tol || mag > g+tol {
			t.Errorf("%s: %.3f Hz at %.12f dB leaves [0, %g]", name, f, sign*mag, gain)
			return
		}

		if mag >= g-rShelf-tol {
			enteredShelf = true
		} else if enteredShelf {
			t.Errorf("%s: shelf side re-exits the %.4f dB envelope at %.3f Hz (%.12f dB)",
				name, rShelf, f, sign*mag)

			return
		}

		if fc.monoShelf && i > 0 && mag < prev-tol {
			t.Errorf("%s: shelf side not monotonic at %.3f Hz", name, f)
			return
		}

		prev = mag
	}

	if !enteredShelf {
		t.Errorf("%s: shelf side never reaches the shelf envelope", name)
	}

	enteredFlat := false
	prev = math.Inf(1)

	// Flat side: walk from the cutoff up to Nyquist. Once within [0, rFlat]
	// it must stay there; it never crosses 0 dB.
	for i := 0; i <= steps; i++ {
		f := freq + (testSR/2-freq)*float64(i)/steps
		mag := sign * cascadeMagnitudeDB(sections, f, testSR)

		if mag < -tol || mag > g+tol {
			t.Errorf("%s: %.3f Hz at %.12f dB leaves [0, %g]", name, f, sign*mag, gain)
			return
		}

		if mag <= rFlat+tol {
			enteredFlat = true
		} else if enteredFlat {
			t.Errorf("%s: flat side re-exits the %.4f dB envelope at %.3f Hz (%.12f dB)",
				name, rFlat, f, sign*mag)

			return
		}

		if fc.monoFlat && i > 0 && mag > prev+tol {
			t.Errorf("%s: flat side not monotonic at %.3f Hz", name, f)
			return
		}

		prev = mag
	}

	if !enteredFlat {
		t.Errorf("%s: flat side never reaches the flat envelope", name)
	}
}

// TestShelfProperty_RippleEnvelope checks the envelope of every family on a
// dense grid from DC to Nyquist: Butterworth monotonic, Chebyshev I monotonic
// on the flat side and never crossing 0 dB, Chebyshev II monotonic on the
// shelf side and within the flat ripple, elliptic within both ripples.
func TestShelfProperty_RippleEnvelope(t *testing.T) {
	for _, fc := range propFamilies() {
		for _, order := range []int{1, 2, 3, 4, 6, 7} {
			for _, gain := range []float64{-20, -12, -1, 1, 6, 20} {
				name := caseName(fc.name, "low", order, gain, 1000)

				sections, err := fc.low(testSR, 1000, gain, order)
				if err != nil {
					t.Errorf("%s: %v", name, err)
					continue
				}

				checkEnvelope(t, name, fc, sections, 1000, gain)
			}
		}
	}
}

// TestShelfProperty_LowHighMirror: a high shelf at f is the low shelf at
// fs/2 − f mirrored in frequency, |H_HS(ν)| = |H_LS(fs/2 − ν)|.
func TestShelfProperty_LowHighMirror(t *testing.T) {
	for _, fc := range propFamilies() {
		for _, order := range []int{1, 2, 5, 8} {
			for _, gain := range []float64{-12, 9} {
				name := caseName(fc.name, "mirror", order, gain, 3000)

				high, err := fc.high(testSR, 3000, gain, order)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}

				low, err := fc.low(testSR, testSR/2-3000, gain, order)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}

				for i := 0; i <= 500; i++ {
					f := testSR / 2 * float64(i) / 500
					h := cascadeMagnitudeDB(high, f, testSR)
					l := cascadeMagnitudeDB(low, testSR/2-f, testSR)

					if !absClose(h, l, 1e-9) {
						t.Fatalf("%s: |H_HS(%g)| = %.12f dB, |H_LS(%g)| = %.12f dB",
							name, f, h, testSR/2-f, l)
					}
				}
			}
		}
	}
}

// TestShelfProperty_LowFrequencyHighRate designs 20 Hz shelves at 96 and
// 192 kHz up to order 16. Biquad coefficients near z = 1 are ill-conditioned;
// anchorTol accounts for that (it stays near 1e-9 dB except for steep
// high-order elliptic transitions).
func TestShelfProperty_LowFrequencyHighRate(t *testing.T) {
	for _, fc := range propFamilies() {
		for _, fs := range []float64{96000, 192000} {
			for _, side := range []string{"low", "high"} {
				design := fc.low
				if side == "high" {
					design = fc.high
				}

				for order := 1; order <= 16; order++ {
					for _, gain := range []float64{-18, 6, 15} {
						name := fmt.Sprintf("%s/%s/fs%g/M%d/%+gdB", fc.name, side, fs, order, gain)

						sections, err := design(fs, 20, gain, order)
						if err != nil {
							t.Errorf("%s: %v", name, err)
							continue
						}

						if want := (order + 1) / 2; len(sections) != want {
							t.Errorf("%s: %d sections, want %d", name, len(sections), want)
						}

						if !sectionsStable(sections) {
							t.Errorf("%s: unstable", name)
						}

						if got := cascadeMagnitudeDB(sections, 20, fs); !absClose(got, gain/2, anchorTol(sections, 20, fs)) {
							t.Errorf("%s: |H(20 Hz)| = %.9f dB, want %.9f", name, got, gain/2)
						}
					}
				}
			}
		}
	}
}

// TestShelfProperty_NonFiniteInputs: NaN and ±Inf in any float argument are
// rejected with ErrInvalidParams, never turned into NaN coefficients.
func TestShelfProperty_NonFiniteInputs(t *testing.T) {
	bad := []float64{math.NaN(), math.Inf(1), math.Inf(-1)}

	type rippled func(fs, f, g, r float64, n int) ([]biquad.Coefficients, error)

	rippledDesigners := map[string]rippled{
		"chebyshev1/low":  Chebyshev1LowShelf,
		"chebyshev1/high": Chebyshev1HighShelf,
		"chebyshev2/low":  Chebyshev2LowShelf,
		"chebyshev2/high": Chebyshev2HighShelf,
		"elliptic/low":    EllipticLowShelf,
		"elliptic/high":   EllipticHighShelf,
	}

	for name, d := range rippledDesigners {
		for _, v := range bad {
			for arg, call := range map[string]func() ([]biquad.Coefficients, error){
				"sampleRate": func() ([]biquad.Coefficients, error) { return d(v, 1000, 6, 0.5, 4) },
				"freqHz":     func() ([]biquad.Coefficients, error) { return d(testSR, v, 6, 0.5, 4) },
				"gainDB":     func() ([]biquad.Coefficients, error) { return d(testSR, 1000, v, 0.5, 4) },
				"ripple":     func() ([]biquad.Coefficients, error) { return d(testSR, 1000, 6, v, 4) },
			} {
				if s, err := call(); !errors.Is(err, ErrInvalidParams) {
					t.Errorf("%s %s=%v: err = %v, sections = %v", name, arg, v, err, s)
				}
			}
		}
	}

	for name, d := range map[string]designFn{"butterworth/low": ButterworthLowShelf, "butterworth/high": ButterworthHighShelf} {
		for _, v := range bad {
			for arg, call := range map[string]func() ([]biquad.Coefficients, error){
				"sampleRate": func() ([]biquad.Coefficients, error) { return d(v, 1000, 6, 4) },
				"freqHz":     func() ([]biquad.Coefficients, error) { return d(testSR, v, 6, 4) },
				"gainDB":     func() ([]biquad.Coefficients, error) { return d(testSR, 1000, v, 4) },
			} {
				if s, err := call(); !errors.Is(err, ErrInvalidParams) {
					t.Errorf("%s %s=%v: err = %v, sections = %v", name, arg, v, err, s)
				}
			}
		}
	}
}

// TestShelfProperty_GainSweepThroughZero: a gain sweep across 0 dB, including
// gains far below what any ripple could fit, never errors, keeps the section
// count, stays stable and keeps the midpoint at freqHz.
func TestShelfProperty_GainSweepThroughZero(t *testing.T) {
	gains := []float64{1e-300, -1e-300, 5e-324, 1e-15, -1e-12, 1e-9, -1e-9, 1e-6, 0.04, -0.04, 0.3, -0.3}
	for i := -200; i <= 200; i++ {
		gains = append(gains, float64(i)*0.01)
	}

	for _, fc := range propFamilies() {
		for _, order := range []int{1, 2, 5, 8} {
			for _, gain := range gains {
				name := caseName(fc.name, "low", order, gain, 1000)

				sections, err := fc.low(testSR, 1000, gain, order)
				if err != nil {
					t.Errorf("%s: %v", name, err)
					continue
				}

				if want := (order + 1) / 2; len(sections) != want {
					t.Errorf("%s: %d sections, want %d", name, len(sections), want)
				}

				for _, s := range sections {
					if !coeffsAreFinite(s) {
						t.Fatalf("%s: non-finite coefficients %+v", name, s)
					}
				}

				if !sectionsStable(sections) {
					t.Errorf("%s: unstable", name)
				}

				if got := cascadeMagnitudeDB(sections, 1000, testSR); !absClose(got, gain/2, anchorTol(sections, 1000, testSR)) {
					t.Errorf("%s: |H(fc)| = %.15g dB, want %.15g", name, got, gain/2)
				}
			}
		}
	}
}
