package design

import (
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

func TestPeakRaw_InvalidParams(t *testing.T) {
	if _, err := PeakRaw(0, 1, 1, 1, 1, 1); err == nil {
		t.Fatal("expected error for G0 <= 0")
	}

	if _, err := PeakRaw(1, 1, 1, 1, 0, 1); err == nil {
		t.Fatal("expected error for w0 <= 0")
	}

	if _, err := PeakRaw(1, 1, 1, 1, math.Pi, 1); err == nil {
		t.Fatal("expected error for w0 >= pi")
	}

	if _, err := PeakRaw(1, 1, 1, 1, 1, 0); err == nil {
		t.Fatal("expected error for dw <= 0")
	}

	if _, err := PeakRaw(1, 1, 1, 1, 1, math.Pi); err == nil {
		t.Fatal("expected error for dw >= pi")
	}
}

// magAtOmega evaluates |H(e^{jw})| of a normalized section directly from its
// coefficients, independently of biquad.Coefficients.Response.
func magAtOmega(c biquad.Coefficients, w float64) float64 {
	z1 := cmplx.Exp(complex(0, -w))
	z2 := z1 * z1
	num := complex(c.B0, 0) + complex(c.B1, 0)*z1 + complex(c.B2, 0)*z2
	den := 1 + complex(c.A1, 0)*z1 + complex(c.A2, 0)*z2

	return cmplx.Abs(num / den)
}

// bandEdge finds the frequency in (lo, hi) where |H| crosses gb by bisection.
// The crossing must be bracketed: |H(lo)| - gb and |H(hi)| - gb differ in sign.
func bandEdge(t *testing.T, c biquad.Coefficients, gb, lo, hi float64) float64 {
	t.Helper()

	f := func(w float64) float64 { return magAtOmega(c, w) - gb }

	flo, fhi := f(lo), f(hi)
	if flo*fhi > 0 {
		t.Fatalf("band edge gain %.12g not bracketed in [%.12g, %.12g]: %.3g, %.3g", gb, lo, hi, flo, fhi)
	}

	for range 200 {
		mid := 0.5 * (lo + hi)
		if mid == lo || mid == hi {
			break
		}

		if fm := f(mid); (fm < 0) == (flo < 0) {
			lo, flo = mid, fm
		} else {
			hi = mid
		}
	}

	return 0.5 * (lo + hi)
}

// analogPeakMag is the magnitude of the analog second-order peak
//
//	H(s) = (G0·(s² + w0²) + G·α·s) / (s² + α·s + w0²)
//
// at s = jΩ, with α chosen so that |H| = GB at two frequencies Δw apart
// (α² = Δw²·|GB² − G0²| / |G² − GB²|). Orfanidis sets the digital Nyquist gain
// to this value at Ω = π.
func analogPeakMag(g0, g, gb, w0, dw, omega float64) float64 {
	alpha := dw * math.Sqrt(math.Abs(gb*gb-g0*g0)/math.Abs(g*g-gb*gb))
	s := complex(0, omega)
	h := (complex(g0, 0)*(s*s+complex(w0*w0, 0)) + complex(g*alpha, 0)*s) /
		(s*s + complex(alpha, 0)*s + complex(w0*w0, 0))

	return cmplx.Abs(h)
}

// rbjBandwidth is the digital bandwidth peakOrfanidisFromAudio derives from Q.
func rbjBandwidth(w0, q float64) float64 {
	return 2 * w0 * math.Sinh((math.Sin(w0)/w0)*math.Asinh(1/(2*q)))
}

func relClose(got, want, tol float64) bool {
	return math.Abs(got-want) <= tol*math.Abs(want)
}

// TestPeakRaw_MagnitudeConditions checks the four conditions that define the
// Orfanidis design: |H| = G0 at DC, G1 at Nyquist, G at w0, and GB at two band
// edges exactly Δw apart, with w0 the extremum. These conditions are the
// reference; no third-party coefficient vectors are involved.
func TestPeakRaw_MagnitudeConditions(t *testing.T) {
	const (
		sr  = 48000.0
		tol = 1e-9
	)

	type gains struct{ g0, g1, g, gb float64 }

	var cases []struct {
		name   string
		gains  gains
		w0, dw float64
	}

	for _, f0 := range []float64{50, 1000, 10000, 18000, 22000} {
		for _, q := range []float64{0.5, 1.414, 4} {
			for _, gainDB := range []float64{12, -12, 3} {
				w0 := 2 * math.Pi * f0 / sr
				dw := rbjBandwidth(w0, q)
				g := math.Pow(10, gainDB/20)
				gb := math.Sqrt(g)
				analog := analogPeakMag(1, g, gb, w0, dw, math.Pi)

				for _, g1 := range []float64{1, analog} {
					cases = append(cases, struct {
						name   string
						gains  gains
						w0, dw float64
					}{
						name:  fmt.Sprintf("f0=%g/Q=%g/%+gdB/G1=%.6g", f0, q, gainDB, g1),
						gains: gains{1, g1, g, gb},
						w0:    w0, dw: dw,
					})
				}
			}
		}
	}

	// Non-unity reference levels and a non-midpoint band-edge level.
	cases = append(cases,
		struct {
			name   string
			gains  gains
			w0, dw float64
		}{"G0=0.8/G1=1.1/boost", gains{0.8, 1.1, 4, 2}, 0.3, 0.2},
		struct {
			name   string
			gains  gains
			w0, dw float64
		}{"G0=1.2/G1=0.9/cut", gains{1.2, 0.9, 0.25, 0.6}, 2.0, 0.5},
		struct {
			name   string
			gains  gains
			w0, dw float64
		}{"3dB-edge boost", gains{1, 1, 4, math.Sqrt((16 + 1) / 2.0)}, 1.0, 0.3},
		struct {
			name   string
			gains  gains
			w0, dw float64
		}{"boost with Nyquist below DC", gains{1, 0.9, 2, 1.4}, 1.0, 0.5},
	)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.gains

			c, err := PeakRaw(p.g0, p.g1, p.g, p.gb, tc.w0, tc.dw)

			boost := p.g > p.g0

			ordered := (boost && p.gb > math.Max(p.g0, p.g1) && p.gb < p.g) ||
				(!boost && p.gb < math.Min(p.g0, p.g1) && p.gb > p.g)
			if !ordered {
				// The Nyquist gain lies beyond the band-edge level, so |H|
				// crosses GB only once: the band edges do not exist.
				if !errors.Is(err, ErrInvalidPeakParams) || c != biquad.Identity() {
					t.Fatalf("unrealizable band edges: got %+v, %v; want Identity, ErrInvalidPeakParams", c, err)
				}

				return
			}

			if err != nil {
				t.Fatalf("PeakRaw: %v", err)
			}

			assertStableSection(t, c)

			if got := magAtOmega(c, 0); !relClose(got, p.g0, tol) {
				t.Errorf("|H(0)| = %.15g, want G0 = %.15g", got, p.g0)
			}

			if got := magAtOmega(c, math.Pi); !relClose(got, p.g1, tol) {
				t.Errorf("|H(pi)| = %.15g, want G1 = %.15g", got, p.g1)
			}

			if got := magAtOmega(c, tc.w0); !relClose(got, p.g, tol) {
				t.Errorf("|H(w0)| = %.15g, want G = %.15g", got, p.g)
			}

			// w0 is the extremum, not merely a crossing of G.
			for _, d := range []float64{1e-3, 1e-2} {
				for _, w := range []float64{tc.w0 - d*tc.w0, tc.w0 + d*(math.Pi-tc.w0)} {
					m := magAtOmega(c, w)
					if (boost && m > p.g*(1+tol)) || (!boost && m < p.g*(1-tol)) {
						t.Errorf("|H(%.6g)| = %.15g exceeds the extremum G = %.15g", w, m, p.g)
					}
				}
			}

			w1 := bandEdge(t, c, p.gb, 0, tc.w0)
			w2 := bandEdge(t, c, p.gb, tc.w0, math.Pi)

			if got := w2 - w1; math.Abs(got-tc.dw) > tol {
				t.Errorf("band-edge separation = %.15g, want dw = %.15g (w1=%.12g w2=%.12g)", got, tc.dw, w1, w2)
			}
		})
	}
}

func TestPeakRaw_FlatIsIdentity(t *testing.T) {
	c, err := PeakRaw(1, 1, 1, 1, 1, 0.5)
	if err != nil || c != biquad.Identity() {
		t.Fatalf("flat design returned %+v, %v; want Identity, nil", c, err)
	}
}

func TestPeakRaw_UnorderedGainsError(t *testing.T) {
	tests := []struct {
		name          string
		g0, g1, g, gb float64
	}{
		{"edge above peak", 1, 1, 2, 3},
		{"edge below reference", 1, 1, 2, 0.9},
		{"edge equals peak", 1, 1, 2, 2},
		{"nyquist above edge", 1, 1.5, 2, 1.4},
		{"cut edge below dip", 1, 1, 0.5, 0.4},
		{"cut nyquist below edge", 1, 0.6, 0.5, 0.7},
		{"nyquist above peak", 1, 2.5, 2, 1.4},
		{"peak equals reference", 1, 1.2, 1, 1.1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := PeakRaw(tc.g0, tc.g1, tc.g, tc.gb, 1, 0.5)
			if !errors.Is(err, ErrInvalidPeakParams) || c != biquad.Identity() {
				t.Fatalf("got %+v, %v; want Identity, ErrInvalidPeakParams", c, err)
			}
		})
	}
}

func TestPeak_WithOrfanidisOptions_ResponseSanity(t *testing.T) {
	sr := 48000.0
	f0 := 1000.0
	q := 0.707
	gainDB := 6.0

	c := Peak(f0, gainDB, q, sr, WithDCGain(1.0), WithNyquistGain(1.0))
	if c == biquad.Identity() {
		t.Fatal("Orfanidis design unexpectedly reported as undesignable")
	}

	G := math.Pow(10, gainDB/20.0)

	if got := cmplx.Abs(c.Response(f0, sr)); !relClose(got, G, 1e-9) {
		t.Fatalf("peak magnitude=%.12f, want %.12f", got, G)
	}

	if got := cmplx.Abs(c.Response(0, sr)); !relClose(got, 1, 1e-9) {
		t.Fatalf("DC magnitude=%.12f, want 1", got)
	}

	if got := cmplx.Abs(c.Response(sr/2, sr)); !relClose(got, 1, 1e-9) {
		t.Fatalf("Nyquist magnitude=%.12f, want 1", got)
	}

	assertStableSection(t, c)
}

// TestPeak_OrfanidisPathTaken pins that the options really select the
// Orfanidis design instead of silently returning the RBJ peak. RBJ's peak has
// unity gain at Nyquist, so any other prescribed Nyquist gain must change the
// coefficients and appear at Nyquist.
func TestPeak_OrfanidisPathTaken(t *testing.T) {
	const sr = 48000.0

	rbj, ok := peakRBJ(1000, 6, 0.707, sr)
	if !ok {
		t.Fatal("peakRBJ reported the section as undesignable")
	}

	for _, nyq := range []float64{0.9, 1.1, 1.3} {
		c := Peak(1000, 6, 0.707, sr, WithNyquistGain(nyq))
		if c == rbj || c == biquad.Identity() {
			t.Fatalf("WithNyquistGain(%g) returned %+v, not an Orfanidis design", nyq, c)
		}

		if got := cmplx.Abs(c.Response(sr/2, sr)); !relClose(got, nyq, 1e-9) {
			t.Errorf("WithNyquistGain(%g): |H(Nyquist)| = %.12g", nyq, got)
		}

		if got, want := cmplx.Abs(c.Response(1000, sr)), math.Pow(10, 6.0/20); !relClose(got, want, 1e-9) {
			t.Errorf("WithNyquistGain(%g): |H(f0)| = %.12g, want %.12g", nyq, got, want)
		}
	}
}

// TestPeak_OrfanidisBandEdgeGainNotInverted pins that a user-supplied band-edge
// gain is honoured for both boost and cut.
func TestPeak_OrfanidisBandEdgeGainNotInverted(t *testing.T) {
	const (
		sr = 48000.0
		f0 = 2000.0
		q  = 1.0
	)

	w0 := 2 * math.Pi * f0 / sr
	dw := rbjBandwidth(w0, q)

	for _, tc := range []struct {
		gainDB, gb float64
	}{{12, 2.5}, {-12, 0.4}} {
		c := Peak(f0, tc.gainDB, q, sr, WithNyquistGain(1), WithBandEdgeGain(tc.gb))
		if c == biquad.Identity() {
			t.Fatalf("gain %+g dB, GB %g: undesignable", tc.gainDB, tc.gb)
		}

		w1 := bandEdge(t, c, tc.gb, 0, w0)
		w2 := bandEdge(t, c, tc.gb, w0, math.Pi)

		if math.Abs((w2-w1)-dw) > 1e-9 {
			t.Errorf("gain %+g dB, GB %g: edge separation %.12g, want %.12g", tc.gainDB, tc.gb, w2-w1, dw)
		}
	}
}

// TestPeak_OrfanidisUndesignableIsIdentity pins that an impossible Orfanidis
// specification yields the package's documented pass-through section rather
// than an RBJ peak that ignores the options.
func TestPeak_OrfanidisUndesignableIsIdentity(t *testing.T) {
	// A Nyquist gain above the band-edge level sqrt(2) leaves no upper band edge.
	c := Peak(1000, 6, 0.707, 48000, WithNyquistGain(1.5))
	if c != biquad.Identity() {
		t.Fatalf("got %+v, want biquad.Identity()", c)
	}

	if _, err := PeakCascade(48000, 1000, 0.707, 6, 1, WithNyquistGain(1.5)); !errors.Is(err, ErrInvalidPeakParams) {
		t.Fatalf("PeakCascade err = %v, want ErrInvalidPeakParams", err)
	}
}

func TestPeak_AnalogMatchedNyquistGain(t *testing.T) {
	const sr = 48000.0

	for _, tc := range []struct {
		f0, q, gainDB float64
	}{
		{1000, 0.707, 6},
		{10000, 1, 12},
		{15000, 2, -12},
		{20000, 4, 9},
	} {
		w0 := 2 * math.Pi * tc.f0 / sr
		dw := rbjBandwidth(w0, tc.q)
		g := math.Pow(10, tc.gainDB/20)
		want := analogPeakMag(1, g, math.Sqrt(g), w0, dw, math.Pi)

		c := Peak(tc.f0, tc.gainDB, tc.q, sr, WithAnalogMatchedNyquistGain())
		if c == biquad.Identity() {
			t.Fatalf("%+v: undesignable", tc)
		}

		if got := magAtOmega(c, math.Pi); !relClose(got, want, 1e-9) {
			t.Errorf("%+v: |H(pi)| = %.15g, want analog %.15g", tc, got, want)
		}

		if got := magAtOmega(c, w0); !relClose(got, g, 1e-9) {
			t.Errorf("%+v: |H(w0)| = %.15g, want %.15g", tc, got, g)
		}

		if got := magAtOmega(c, 0); !relClose(got, 1, 1e-9) {
			t.Errorf("%+v: |H(0)| = %.15g, want 1", tc, got)
		}
	}
}

// TestPeak_AnalogMatchedReducesCramping compares a peak near Nyquist against
// its analog prototype. The RBJ peak is forced to unity gain at Nyquist and
// cramps; matching the analog Nyquist gain should track the prototype much
// more closely.
func TestPeak_AnalogMatchedReducesCramping(t *testing.T) {
	const (
		sr     = 48000.0
		f0     = 15000.0
		q      = 1.0
		gainDB = 12.0
	)

	w0 := 2 * math.Pi * f0 / sr
	dw := rbjBandwidth(w0, q)
	g := math.Pow(10, gainDB/20)

	rbj := Peak(f0, gainDB, q, sr)
	orf := Peak(f0, gainDB, q, sr, WithAnalogMatchedNyquistGain())

	maxErr := func(c biquad.Coefficients) float64 {
		worst := 0.0

		for i := 1; i < 1000; i++ {
			w := math.Pi * float64(i) / 1000
			d := math.Abs(20 * math.Log10(magAtOmega(c, w)/analogPeakMag(1, g, math.Sqrt(g), w0, dw, w)))
			worst = math.Max(worst, d)
		}

		return worst
	}

	rbjErr, orfErr := maxErr(rbj), maxErr(orf)
	if !(orfErr < rbjErr/3) {
		t.Fatalf("max deviation from analog prototype: Orfanidis %.3f dB, RBJ %.3f dB", orfErr, rbjErr)
	}
}

func TestPeak_WithoutOptions_MatchesRBJ(t *testing.T) {
	sr := 48000.0
	f0 := 1000.0
	q := 0.707
	gainDB := 6.0

	withOpts := Peak(f0, gainDB, q, sr)

	rbj, ok := peakRBJ(f0, gainDB, q, sr)
	if !ok {
		t.Fatal("peakRBJ reported the section as undesignable")
	}

	if !almostEqual(withOpts.B0, rbj.B0, 1e-12) ||
		!almostEqual(withOpts.B1, rbj.B1, 1e-12) ||
		!almostEqual(withOpts.B2, rbj.B2, 1e-12) ||
		!almostEqual(withOpts.A1, rbj.A1, 1e-12) ||
		!almostEqual(withOpts.A2, rbj.A2, 1e-12) {
		t.Fatalf("Peak() without options should match RBJ\ngot:  %+v\nwant: %+v", withOpts, rbj)
	}
}

func TestPeakCascade_ResponseAtF0(t *testing.T) {
	sr := 48000.0
	f0 := 1000.0
	q := 0.707
	gainDB := 9.0
	sections := 3

	coeffs, err := PeakCascade(sr, f0, q, gainDB, sections, WithDCGain(1.0), WithNyquistGain(1.0))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chain := biquad.NewChain(coeffs)

	G := math.Pow(10, gainDB/20.0)

	if got := cmplx.Abs(chain.Response(f0, sr)); !relClose(got, G, 1e-9) {
		t.Fatalf("cascade magnitude=%.12f, want %.12f", got, G)
	}
}

// TestPeakCascade_IdenticalSections pins what PeakCascade is: N copies of one
// second-order peak at the N-th root of the gain, not a higher-order design.
func TestPeakCascade_IdenticalSections(t *testing.T) {
	coeffs, err := PeakCascade(48000, 1000, 0.707, 9, 3)
	if err != nil {
		t.Fatal(err)
	}

	want := Peak(1000, 3, 0.707, 48000)
	for i, c := range coeffs {
		if !almostEqual(c.B0, want.B0, 1e-12) || !almostEqual(c.B1, want.B1, 1e-12) ||
			!almostEqual(c.B2, want.B2, 1e-12) || !almostEqual(c.A1, want.A1, 1e-12) ||
			!almostEqual(c.A2, want.A2, 1e-12) {
			t.Fatalf("section %d = %+v, want %+v", i, c, want)
		}
	}
}

func TestPeakCascade_InvalidParams(t *testing.T) {
	if _, err := PeakCascade(48000, 1000, 0.707, 6, 0); err == nil {
		t.Fatal("expected error for sections <= 0")
	}
}

func TestPeakCascade_WithoutOptions(t *testing.T) {
	sr := 48000.0
	f0 := 1000.0
	q := 0.707
	gainDB := 9.0

	coeffs, err := PeakCascade(sr, f0, q, gainDB, 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(coeffs) != 3 {
		t.Fatalf("expected 3 sections, got %d", len(coeffs))
	}

	for _, c := range coeffs {
		assertStableSection(t, c)
	}
}

// TestPeak_AnalogMatchedFlatGain checks that a gain equal to the reference
// designs the flat section with the analog-matched Nyquist gain as well; the
// analog formula is undefined there.
func TestPeak_AnalogMatchedFlatGain(t *testing.T) {
	sections, err := PeakCascade(48000, 1000, 1, 0, 1, WithAnalogMatchedNyquistGain())
	if err != nil {
		t.Fatalf("0 dB: %v", err)
	}

	if len(sections) != 1 || sections[0] != biquad.Identity() {
		t.Errorf("0 dB: got %+v, want one identity section", sections)
	}

	if c := Peak(1000, 0, 1, 48000, WithAnalogMatchedNyquistGain()); c != biquad.Identity() {
		t.Errorf("Peak at 0 dB: got %+v, want identity", c)
	}

	// Flat at a non-unity reference gain.
	sections, err = PeakCascade(48000, 1000, 1, -6, 1, WithDCGain(math.Pow(10, -6.0/20)), WithAnalogMatchedNyquistGain())
	if err != nil {
		t.Fatalf("-6 dB flat: %v", err)
	}

	want := math.Pow(10, -6.0/20)
	if c := sections[0]; math.Abs(c.B0-want) > 1e-12 || c.B1 != 0 || c.B2 != 0 || c.A1 != 0 || c.A2 != 0 {
		t.Errorf("-6 dB flat: got %+v, want constant gain %g", c, want)
	}
}
