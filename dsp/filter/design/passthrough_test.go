package design

import (
	"errors"
	"math"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
	"github.com/cwbudde/algo-dsp/dsp/filter/design/pass"
)

// assertPassesImpulseThrough checks that a section built from c reproduces its
// input exactly, which is the observable meaning of "transparent".
func assertPassesImpulseThrough(t *testing.T, name string, c biquad.Coefficients) {
	t.Helper()

	if c.IsZero() {
		t.Fatalf("%s: returned the zero (muting) section", name)
	}

	in := []float64{1, 0, 0, 0, 0.5, -0.25, 0, 0}
	buf := append([]float64(nil), in...)

	s := biquad.NewSection(c)
	s.ProcessBlock(buf)

	for i := range in {
		if buf[i] != in[i] {
			t.Fatalf("%s: sample %d = %v, want %v (filter is not transparent)", name, i, buf[i], in[i])
		}
	}
}

// TestUndesignableFiltersArePassThrough pins the package contract: a designer
// that cannot honour its parameters returns biquad.Identity, not the zero
// value, so the stage passes audio through instead of muting it.
func TestUndesignableFiltersArePassThrough(t *testing.T) {
	designers := map[string]func(freq, sampleRate float64) biquad.Coefficients{
		"Lowpass":   func(f, sr float64) biquad.Coefficients { return Lowpass(f, 0.707, sr) },
		"Highpass":  func(f, sr float64) biquad.Coefficients { return Highpass(f, 0.707, sr) },
		"Bandpass":  func(f, sr float64) biquad.Coefficients { return Bandpass(f, 0.707, sr) },
		"Notch":     func(f, sr float64) biquad.Coefficients { return Notch(f, 0.707, sr) },
		"Allpass":   func(f, sr float64) biquad.Coefficients { return Allpass(f, 0.707, sr) },
		"Peak":      func(f, sr float64) biquad.Coefficients { return Peak(f, 6, 0.707, sr) },
		"LowShelf":  func(f, sr float64) biquad.Coefficients { return LowShelf(f, 6, 0.707, sr) },
		"HighShelf": func(f, sr float64) biquad.Coefficients { return HighShelf(f, 6, 0.707, sr) },
	}

	params := []struct {
		name             string
		freq, sampleRate float64
	}{
		// The downstream case that motivated this contract: a 20 kHz cutoff
		// requested at a 32 kHz sample rate.
		{"freq above Nyquist", 20000, 32000},
		{"freq at Nyquist", 24000, 48000},
		{"zero freq", 0, 48000},
		{"negative freq", -100, 48000},
		{"zero sample rate", 1000, 0},
		{"negative sample rate", 1000, -48000},
		// Non-finite parameters: every ordered comparison against NaN is
		// false, so these slip past a naive range check and poison the
		// coefficients instead of bypassing.
		{"NaN freq", math.NaN(), 48000},
		{"NaN sample rate", 1000, math.NaN()},
		{"Inf freq", math.Inf(1), 48000},
		{"Inf sample rate", 1000, math.Inf(1)},
		{"-Inf sample rate", 1000, math.Inf(-1)},
	}

	for name, design := range designers {
		for _, p := range params {
			t.Run(name+"/"+p.name, func(t *testing.T) {
				got := design(p.freq, p.sampleRate)
				if got != biquad.Identity() {
					t.Fatalf("got %#v, want biquad.Identity()", got)
				}

				assertPassesImpulseThrough(t, name, got)
			})
		}
	}
}

// TestPeakOrfanidisUndesignableIsPassThrough covers the Orfanidis option path,
// whose RBJ fallback is also undesignable at these parameters.
func TestPeakOrfanidisUndesignableIsPassThrough(t *testing.T) {
	got := Peak(20000, 6, 0.707, 32000, WithDCGain(1.0), WithNyquistGain(1.0))
	if got != biquad.Identity() {
		t.Fatalf("got %#v, want biquad.Identity()", got)
	}

	assertPassesImpulseThrough(t, "Peak+Orfanidis", got)
}

// TestButterworthCascadeUndesignableReportsError checks the cascade
// contract: a frequency outside (0, Nyquist) yields nil sections and an error
// wrapping pass.ErrInvalidParams. (Before the cascades returned errors, such
// a design came back as pass-through sections.)
func TestButterworthCascadeUndesignableReportsError(t *testing.T) {
	for _, order := range []int{1, 2, 3, 4, 5} {
		for _, design := range []struct {
			name string
			fn   func(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error)
		}{
			{"ButterworthLP", ButterworthLP},
			{"ButterworthHP", ButterworthHP},
		} {
			sections, err := design.fn(20000, order, 32000)
			if sections != nil || !errors.Is(err, pass.ErrInvalidParams) {
				t.Fatalf("%s order %d: got %d sections, err %v; want nil, pass.ErrInvalidParams",
					design.name, order, len(sections), err)
			}
		}
	}
}

// TestButterworthCascadeNonFiniteReportsError covers the same contract for
// non-finite parameters, which a plain range check lets through.
func TestButterworthCascadeNonFiniteReportsError(t *testing.T) {
	params := []struct {
		name             string
		freq, sampleRate float64
	}{
		{"NaN freq", math.NaN(), 48000},
		{"NaN sample rate", 1000, math.NaN()},
		{"Inf sample rate", 1000, math.Inf(1)},
	}

	for _, p := range params {
		for _, order := range []int{1, 2, 3, 4, 5} {
			if got, err := ButterworthLP(p.freq, order, p.sampleRate); got != nil || !errors.Is(err, pass.ErrInvalidParams) {
				t.Fatalf("ButterworthLP(%s, order %d): got %d sections, err %v", p.name, order, len(got), err)
			}

			if got, err := ButterworthHP(p.freq, order, p.sampleRate); got != nil || !errors.Is(err, pass.ErrInvalidParams) {
				t.Fatalf("ButterworthHP(%s, order %d): got %d sections, err %v", p.name, order, len(got), err)
			}
		}
	}
}

// TestPeakCascadeUndesignableGainReportsError pins that the explicit-error API
// still reports failure when the RBJ normalization degenerates: a gain that
// negative underflows math.Pow to zero, making a0 infinite. Returning
// transparent sections with a nil error would hide that from the caller.
func TestPeakCascadeUndesignableGainReportsError(t *testing.T) {
	_, err := PeakCascade(48000, 1000, 0.707, -20000, 2)
	if !errors.Is(err, ErrInvalidPeakParams) {
		t.Fatalf("err = %v, want ErrInvalidPeakParams", err)
	}
}

// TestValidParametersStillDesign guards against the pass-through contract
// swallowing legitimate designs.
func TestValidParametersStillDesign(t *testing.T) {
	c := Lowpass(1000, 0.707, 48000)
	if c == biquad.Identity() || c.IsZero() {
		t.Fatalf("valid lowpass degenerated to %#v", c)
	}
}
