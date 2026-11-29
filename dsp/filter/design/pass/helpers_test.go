package pass

import (
	"math"
	"math/cmplx"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

const tol = 1e-9

// specTol is the tolerance in dB for an analytically exact property of a
// design with edge fc. Down to fc/sr = 1/48 it is 1e-9 dB. Lower edges put
// the poles so close to z = 1 that rounding the biquad coefficients alone
// moves the response by more (about 1e-8 dB at fc = 100 Hz, 48 kHz; see
// TestScipyReferenceResponses), so the tolerance grows as (sr/(48·fc))².
func specTol(fc, sr float64) float64 {
	r := sr / (48 * fc)
	if r <= 1 {
		return tol
	}

	return tol * r * r
}

// mustDesign unwraps a designer result in tests whose parameters are valid by
// construction; a design error there is a test bug.
func mustDesign(sections []biquad.Coefficients, err error) []biquad.Coefficients {
	if err != nil {
		panic(err)
	}

	return sections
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

// assertStableSection checks both denominator roots, which also covers
// first-order sections (A2 = 0 gives the roots 0 and −A1).
func assertStableSection(t *testing.T, c biquad.Coefficients) {
	t.Helper()

	r1, r2 := sectionRoots(c)
	if cmplx.Abs(r1) >= 1 || cmplx.Abs(r2) >= 1 {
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

// sectionQ maps a section's pole back to the analog domain through the
// inverse bilinear transform s = (z−1)/(z+1) and returns its quality factor,
// or 0 for a first-order section.
func sectionQ(c biquad.Coefficients) float64 {
	if c.A2 == 0 && c.B2 == 0 {
		return 0
	}

	r, _ := sectionRoots(c)
	if imag(r) == 0 {
		return 0
	}

	s := (r - 1) / (r + 1)

	return cmplx.Abs(s) / (-2 * real(s))
}

func cascadeResponse(sections []biquad.Coefficients, freq, sr float64) complex128 {
	h := complex(1, 0)
	for _, c := range sections {
		h *= c.Response(freq, sr)
	}

	return h
}

func cascadeMagDB(sections []biquad.Coefficients, freq, sr float64) float64 {
	return 20 * math.Log10(cmplx.Abs(cascadeResponse(sections, freq, sr)))
}

// cascadeGroupDelay returns the group delay in samples at freq by a central
// difference of the unwrapped per-section phases.
func cascadeGroupDelay(sections []biquad.Coefficients, freq, sr float64) float64 {
	h := 1e-4 * freq
	dphi := 0.0

	for _, c := range sections {
		dphi += cmplx.Phase(c.Response(freq+h, sr) / c.Response(freq-h, sr))
	}

	return -dphi / (2 * math.Pi * 2 * h / sr)
}

// bandStats scans [lo, hi] on a dense grid, refines every interior local
// extremum by golden-section search and returns the extreme values in dB and
// the number of interior local maxima and minima.
type bandStats struct {
	maxDB, minDB     float64
	maxima, minima   int
	maxFreq, minFreq float64
}

func scanBand(sections []biquad.Coefficients, lo, hi, sr float64, points int) bandStats {
	const noiseDB = 1e-9
	return scanMapped(sections, sr, points, noiseDB, func(t float64) float64 { return lo + (hi-lo)*t })
}

// protoFreq maps a normalised prototype frequency x (1 = the edge fc) to Hz
// through the bilinear warping: x·tan(π·fc/sr) for a lowpass, tan(π·fc/sr)/x
// for a highpass, whose prototype axis runs from Nyquist (x = 0) down to DC.
func protoFreq(fc, sr, x float64, hp bool) float64 {
	wc := math.Tan(math.Pi * fc / sr)
	if hp {
		return math.Atan2(wc, x) * sr / math.Pi
	}

	return math.Atan(x*wc) * sr / math.Pi
}

// scanPassband scans the passband x ∈ [0, 1] on a grid uniform in the
// prototype frequency, where equiripple extrema are spread out regardless of
// fc and of the lowpass/highpass mirroring.
func scanPassband(sections []biquad.Coefficients, fc, sr float64, hp bool, points int) bandStats {
	const noiseDB = tol
	return scanMapped(sections, sr, points, noiseDB, func(t float64) float64 { return protoFreq(fc, sr, t, hp) })
}

// scanStopband scans the stopband x ∈ [xs, ∞) on a grid uniform in 1/x;
// noiseDB is the rounding-noise level at the stopband gain.
func scanStopband(sections []biquad.Coefficients, fc, xs, sr, noiseDB float64, hp bool, points int) bandStats {
	return scanMapped(sections, sr, points, noiseDB, func(t float64) float64 {
		y := (1 - t) / xs
		if hp {
			return math.Atan(y*math.Tan(math.Pi*fc/sr)) * sr / math.Pi
		}

		return math.Atan2(math.Tan(math.Pi*fc/sr), y) * sr / math.Pi
	})
}

// scanMapped scans t ∈ [0, 1] mapped to Hz by fmap.
func scanMapped(sections []biquad.Coefficients, sr float64, points int, noiseDB float64, fmap func(float64) float64) bandStats {
	mag := func(t float64) float64 { return cascadeMagDB(sections, fmap(t), sr) }

	st := bandStats{maxDB: math.Inf(-1), minDB: math.Inf(1)}
	update := func(f, v float64) {
		if v > st.maxDB {
			st.maxDB, st.maxFreq = v, f
		}

		if v < st.minDB {
			st.minDB, st.minFreq = v, f
		}
	}

	ts := make([]float64, points+1)
	vals := make([]float64, points+1)

	for i := range ts {
		ts[i] = float64(i) / float64(points)
		vals[i] = mag(ts[i])
		update(fmap(ts[i]), vals[i])
	}

	// An extremum counts only if it stands out by more than noiseDB against
	// the grid points ten steps away on both sides: rounding noise in very
	// flat regions (near DC of a deep stopband) produces local wiggles of
	// that size, real ripple extrema stand out by orders of magnitude more.
	prominent := func(i int, sign float64) bool {
		lo, hi := max(i-10, 0), min(i+10, points)
		return sign*(vals[i]-vals[lo]) > noiseDB && sign*(vals[i]-vals[hi]) > noiseDB
	}

	for i := 1; i < points; i++ {
		switch {
		case vals[i] > vals[i-1] && vals[i] >= vals[i+1] && prominent(i, 1):
			st.maxima++
			x := goldenExtremum(mag, ts[i-1], ts[i+1], true)
			update(fmap(x), mag(x))
		case vals[i] < vals[i-1] && vals[i] <= vals[i+1] && prominent(i, -1):
			st.minima++
			x := goldenExtremum(mag, ts[i-1], ts[i+1], false)
			update(fmap(x), mag(x))
		}
	}

	return st
}

func goldenExtremum(f func(float64) float64, a, b float64, maximize bool) float64 {
	sign := 1.0
	if maximize {
		sign = -1
	}

	g := func(x float64) float64 { return sign * f(x) }
	invPhi := (math.Sqrt(5) - 1) / 2
	c := b - invPhi*(b-a)
	d := a + invPhi*(b-a)
	gc, gd := g(c), g(d)

	for range 200 {
		if b-a <= 1e-13*math.Max(1, math.Abs(a)) {
			break
		}

		if gc < gd {
			b, d, gd = d, c, gc
			c = b - invPhi*(b-a)
			gc = g(c)
		} else {
			a, c, gc = c, d, gd
			d = a + invPhi*(b-a)
			gd = g(d)
		}
	}

	return (a + b) / 2
}

// monotoneViolation scans [lo, hi] and returns the largest rise in dB between
// neighbouring grid points (the largest fall when increasing is true). A
// monotone band returns at most rounding noise, about 1e-10 dB.
func monotoneViolation(sections []biquad.Coefficients, lo, hi, sr float64, points int, increasing bool) float64 {
	worst := 0.0
	prev := cascadeMagDB(sections, lo, sr)

	for i := 1; i <= points; i++ {
		v := cascadeMagDB(sections, lo+(hi-lo)*float64(i)/float64(points), sr)

		d := v - prev
		if increasing {
			d = -d
		}

		worst = math.Max(worst, d)
		prev = v
	}

	return worst
}

// warpedEdge maps a prototype frequency ratio r (relative to the pre-warped
// edge of freq) back to Hz: atan(r·tan(π·freq/sr))·sr/π.
func warpedEdge(freq, r, sr float64) float64 {
	return math.Atan(r*math.Tan(math.Pi*freq/sr)) * sr / math.Pi
}
