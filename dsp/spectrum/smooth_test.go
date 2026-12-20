package spectrum

import (
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"os"
	"sort"
	"testing"
)

// refSmoothFractionalOctave is SmoothFractionalOctave as of v0.18.0, which
// sums every window anew in O(bins × window). It is the reference for the
// windows and the means of the running implementation.
func refSmoothFractionalOctave(freqHz, values []float64, fraction int) ([]float64, error) {
	if len(freqHz) == 0 || len(values) == 0 {
		return nil, fmt.Errorf("fractional-octave smoothing requires non-empty inputs")
	}

	if len(freqHz) != len(values) {
		return nil, fmt.Errorf("fractional-octave input length mismatch: %d != %d", len(freqHz), len(values))
	}

	if fraction <= 0 {
		return nil, fmt.Errorf("fractional-octave fraction must be > 0: %d", fraction)
	}

	for i := range freqHz {
		if freqHz[i] <= 0 {
			return nil, fmt.Errorf("fractional-octave frequencies must be > 0 at index %d", i)
		}

		if i > 0 && !(freqHz[i] > freqHz[i-1]) {
			return nil, fmt.Errorf("fractional-octave frequencies must be strictly increasing at index %d", i)
		}
	}

	out := make([]float64, len(values))
	halfBand := math.Pow(2, 1/(2*float64(fraction)))

	for i, f := range freqHz {
		fLo := f / halfBand
		fHi := f * halfBand

		i0 := sort.Search(len(freqHz), func(k int) bool { return freqHz[k] >= fLo })

		i1 := sort.Search(len(freqHz), func(k int) bool { return freqHz[k] > fHi })
		if i0 >= i1 {
			out[i] = values[i]
			continue
		}

		sum := 0.0
		for j := i0; j < i1; j++ {
			sum += values[j]
		}

		out[i] = sum / float64(i1-i0)
	}

	return out, nil
}

// refSmoothFractionalOctaveInto is SmoothFractionalOctaveInto as of v0.18.0.
func refSmoothFractionalOctaveInto(dst, freqHz, values []float64, fraction int) error {
	if len(freqHz) == 0 || len(freqHz) != len(values) || len(dst) < len(values) || fraction < 1 {
		return fmt.Errorf("spectrum.smooth: invalid geometry")
	}

	for i, f := range freqHz {
		if f <= 0 || math.IsNaN(f) || math.IsInf(f, 0) || (i > 0 && f <= freqHz[i-1]) || math.IsNaN(values[i]) || math.IsInf(values[i], 0) {
			return fmt.Errorf("spectrum.smooth: invalid input")
		}
	}

	half := math.Pow(2, 1/(2*float64(fraction)))
	for i, f := range freqHz {
		lo := sort.SearchFloat64s(freqHz, f/half)
		hi := sort.Search(len(freqHz), func(j int) bool { return freqHz[j] > f*half })

		sum := 0.0
		for j := lo; j < hi; j++ {
			sum += values[j]
		}

		dst[i] = sum / float64(hi-lo)
	}

	return nil
}

// refWindow returns the window of bin i as the reference computes it.
func refWindow(freqHz []float64, fraction, i int) (i0, i1 int) {
	halfBand := math.Pow(2, 1/(2*float64(fraction)))
	f := freqHz[i]
	fLo := f / halfBand
	fHi := f * halfBand
	i0 = sort.Search(len(freqHz), func(k int) bool { return freqHz[k] >= fLo })
	i1 = sort.Search(len(freqHz), func(k int) bool { return freqHz[k] > fHi })

	return i0, i1
}

// refBin is the reference mean of bin i alone, for sampled comparisons on
// grids too large to run the reference on every bin.
func refBin(freqHz, values []float64, fraction, i int) float64 {
	i0, i1 := refWindow(freqHz, fraction, i)
	if i0 >= i1 {
		return values[i]
	}

	sum := 0.0
	for j := i0; j < i1; j++ {
		sum += values[j]
	}

	return sum / float64(i1-i0)
}

func uniformGrid(n int) []float64 {
	freq := make([]float64, n)
	df := 48000 / float64(2*(n-1))

	for k := range freq {
		freq[k] = float64(k+1) * df
	}

	return freq
}

func logGrid(n int) []float64 {
	freq := make([]float64, n)
	for k := range freq {
		freq[k] = 20 * math.Pow(1000, float64(k)/float64(n-1))
	}

	return freq
}

// smoothTestSpectrum returns deterministic test values of length n. Power
// spectra are periodograms of white noise (exponentially distributed) shaped
// by a level that changes by the given number of decibels over the grid.
func smoothTestSpectrum(name string, n int) []float64 {
	rng := rand.New(rand.NewPCG(uint64(n), 0x5eed))
	values := make([]float64, n)

	ramp := func(dB float64) {
		for k := range values {
			level := math.Pow(10, dB/10*float64(k)/float64(n-1))
			values[k] = level * rng.ExpFloat64()
		}
	}

	switch name {
	case "flat":
		ramp(0)
	case "fall200":
		ramp(-200)
	case "rise200":
		ramp(200)
	case "fall300":
		ramp(-300)
	case "rise300":
		ramp(300)
	case "peak200":
		ramp(0)

		for k := n/3 - 1; k <= n/3+1; k++ {
			values[k] *= 1e20
		}
	case "mixed":
		for k := range values {
			level := math.Pow(10, -10*float64(k)/float64(n-1))
			values[k] = level * rng.NormFloat64()
		}
	default:
		panic(name)
	}

	return values
}

var smoothTestSpectra = []string{"flat", "fall200", "rise200", "fall300", "rise300", "peak200", "mixed"}

var smoothTestFractions = []int{1, 3, 6, 12, 48}

// exactWindowMeans returns, for each bin, the exact window sum rounded once
// to float64 and divided by the bin count, and the exact window mean rounded
// to float64. It uses prefix sums in math/big at a precision that makes every
// prefix sum exact. Only the given bins are filled (all bins when bins is
// nil).
func exactWindowMeans(tb testing.TB, freqHz, values []float64, fraction int, bins []int) (rounded, exactMean []float64) {
	tb.Helper()

	minExp, maxExp := math.MaxInt, math.MinInt

	for _, v := range values {
		if v != 0 {
			_, e := math.Frexp(v)
			minExp = min(minExp, e-53)
			maxExp = max(maxExp, e)
		}
	}

	prec := uint(64)
	if maxExp > minExp {
		prec = uint(maxExp-minExp) + 64
	}

	prefix := make([]*big.Float, len(values)+1)
	prefix[0] = new(big.Float).SetPrec(prec)

	for k, v := range values {
		prefix[k+1] = new(big.Float).SetPrec(prec).Add(prefix[k], big.NewFloat(v))
		if prefix[k+1].Acc() != big.Exact {
			tb.Fatalf("prefix sum %d not exact at precision %d", k+1, prec)
		}
	}

	rounded = make([]float64, len(values))
	exactMean = make([]float64, len(values))

	for _, i := range allBins(bins, len(freqHz)) {
		i0, i1 := refWindow(freqHz, fraction, i)

		sum := new(big.Float).SetPrec(prec).Sub(prefix[i1], prefix[i0])
		s, _ := sum.Float64()
		rounded[i] = s / float64(i1-i0)

		mean := new(big.Float).SetPrec(prec).Quo(sum, new(big.Float).SetInt64(int64(i1-i0)))
		exactMean[i], _ = mean.Float64()
	}

	return rounded, exactMean
}

func allBins(bins []int, n int) []int {
	if bins != nil {
		return bins
	}

	bins = make([]int, n)
	for i := range bins {
		bins[i] = i
	}

	return bins
}

func meanAbs(values []float64, i0, i1 int) float64 {
	s := 0.0
	for _, v := range values[i0:i1] {
		s += math.Abs(v)
	}

	return s / float64(i1-i0)
}

func TestBandEdgesMatchBinarySearch(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))

	grids := map[string][]float64{
		"uniform": uniformGrid(3000),
		"log":     logGrid(3000),
		"tiny":    {math.SmallestNonzeroFloat64, 2 * math.SmallestNonzeroFloat64, 1e-310, 1e-300, 1},
		"huge":    {1, 1e300, math.MaxFloat64 / 2, math.MaxFloat64, math.Inf(1)},
	}

	random := make([]float64, 3000)
	f := 1.0

	for k := range random {
		f += rng.ExpFloat64() * math.Pow(10, 4*rng.Float64()-2)
		random[k] = f
	}

	grids["random"] = random

	// Neighbours one ulp apart put window edges on exact ties.
	ulps := make([]float64, 200)
	ulps[0] = 1000

	for k := 1; k < len(ulps); k++ {
		ulps[k] = math.Nextafter(ulps[k-1], math.Inf(1))
	}

	grids["ulps"] = ulps

	for name, freq := range grids {
		for _, fraction := range []int{1, 2, 3, 6, 12, 24, 48, 1000, 1 << 40} {
			edges := newBandEdges(freq, fraction)

			for i, f := range freq {
				edges.advance(f)

				i0, i1 := refWindow(freq, fraction, i)
				if edges.i0 != i0 || edges.i1 != i1 {
					t.Fatalf("%s, fraction %d, bin %d: window [%d,%d), reference [%d,%d)", name, fraction, i, edges.i0, edges.i1, i0, i1)
				}
			}
		}
	}
}

func TestExactSumMatchesBig(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))

	draw := func() float64 {
		switch rng.IntN(6) {
		case 0:
			return math.Float64frombits(rng.Uint64() &^ (0x7ff << 52)) // subnormal or zero
		case 1:
			return (rng.Float64()*2 - 1) * math.MaxFloat64 / 4
		case 2:
			return float64(rng.IntN(5) - 2)
		default:
			return rng.NormFloat64() * math.Pow(2, float64(rng.IntN(2000)-1000))
		}
	}

	for trial := range 300 {
		values := make([]float64, 1+rng.IntN(64))
		for k := range values {
			values[k] = draw()
		}

		var acc exactSum
		acc.setRange(values)

		exact := new(big.Float).SetPrec(2400)

		// Add everything, then remove a random prefix, as the sliding window
		// does; read the sum after each step.
		check := func(step string) {
			want, _ := exact.Float64()
			if got := acc.float64(); got != want && !(got == 0 && want == 0) {
				t.Fatalf("trial %d, %s: sum %v, want %v", trial, step, got, want)
			}
		}

		for k, v := range values {
			acc.add(v, false)
			exact.Add(exact, big.NewFloat(v))
			check(fmt.Sprintf("add %d", k))
		}

		for k, v := range values[:rng.IntN(len(values)+1)] {
			acc.add(v, true)
			exact.Sub(exact, big.NewFloat(v))
			check(fmt.Sprintf("sub %d", k))
		}
	}
}

func TestExactSumRounding(t *testing.T) {
	one := 1.0
	ulp := math.Nextafter(one, 2) - one // 2^-52
	tiny := math.Ldexp(1, -200)

	for _, tc := range []struct {
		name   string
		values []float64
		want   float64
	}{
		{"tie to even, down", []float64{one, ulp / 2}, one},
		{"tie to even, up", []float64{one + ulp, ulp / 2}, one + 2*ulp},
		{"above tie", []float64{one, ulp / 2, tiny}, one + ulp},
		{"below tie", []float64{one, ulp / 2, -tiny}, one},
		{"cancellation", []float64{1e300, 1, -1e300}, 1},
		{"negative tie", []float64{-one, -ulp / 2}, -one},
		{"subnormal", []float64{math.SmallestNonzeroFloat64, math.SmallestNonzeroFloat64}, 2 * math.SmallestNonzeroFloat64},
		{"overflow", []float64{math.MaxFloat64, math.MaxFloat64}, math.Inf(1)},
		{"negative overflow", []float64{-math.MaxFloat64, -math.MaxFloat64}, math.Inf(-1)},
		{"max", []float64{math.MaxFloat64, math.MaxFloat64, -math.MaxFloat64}, math.MaxFloat64},
		{"zero", []float64{0, 3, -3}, 0},
	} {
		var acc exactSum
		acc.setRange(tc.values)

		for _, v := range tc.values {
			acc.add(v, false)
		}

		if got := acc.float64(); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestExactSumPeriodicNormalize drives the accumulator through the
// normalization that add performs every 2^28 calls, without making them.
func TestExactSumPeriodicNormalize(t *testing.T) {
	values := []float64{math.MaxFloat64 / 8, 3, -1e-300}

	var acc exactSum
	acc.setRange(values)

	// Load every limb close to the limit of what 2^28 additions can reach
	// before normalize must run.
	acc.limb[acc.lo] = 1 << 59
	acc.limb[acc.lo+1] = -(1 << 59)
	acc.adds = 1<<28 - 1

	exact := new(big.Float).SetPrec(2400)
	exact.Add(exact, new(big.Float).SetMantExp(big.NewFloat(1<<59), 32*acc.lo-exactExpOffset))
	exact.Sub(exact, new(big.Float).SetMantExp(big.NewFloat(1<<59), 32*(acc.lo+1)-exactExpOffset))

	for i, v := range values {
		acc.add(v, false)
		exact.Add(exact, big.NewFloat(v))

		if i > 0 {
			continue
		}

		// The first add is call number 2^28 and must have normalized.
		if acc.adds != 0 {
			t.Fatalf("adds = %d: the periodic normalize did not run", acc.adds)
		}

		for k := acc.lo; k < acc.hi; k++ {
			if acc.limb[k] < 0 || acc.limb[k] >= 1<<32 {
				t.Fatalf("limb %d = %d after normalize", k, acc.limb[k])
			}
		}
	}

	want, _ := exact.Float64()
	if got := acc.float64(); got != want {
		t.Fatalf("sum %v, want %v", got, want)
	}
}

// TestSmoothFractionalOctaveExactRounding pins the documented bound: every
// output is the exact window sum rounded once to float64, divided by the bin
// count, bit for bit, so it lies within 2^-52 of the exact window mean
// relative to that mean.
func TestSmoothFractionalOctaveExactRounding(t *testing.T) {
	for _, n := range []int{1 << 10, 1 << 12} {
		for gridName, freq := range map[string][]float64{"uniform": uniformGrid(n), "log": logGrid(n)} {
			for _, name := range smoothTestSpectra {
				values := smoothTestSpectrum(name, n)

				for _, fraction := range smoothTestFractions {
					got, err := SmoothFractionalOctave(freq, values, fraction)
					if err != nil {
						t.Fatal(err)
					}

					dst := make([]float64, n)
					if err := SmoothFractionalOctaveInto(dst, freq, values, fraction); err != nil {
						t.Fatal(err)
					}

					want, exactMean := exactWindowMeans(t, freq, values, fraction, nil)

					for i := range got {
						if got[i] != want[i] || dst[i] != want[i] {
							t.Fatalf("n %d, %s, %s, fraction %d, bin %d: %v and %v, want %v", n, gridName, name, fraction, i, got[i], dst[i], want[i])
						}

						if exactMean[i] != 0 && math.Abs(got[i]-exactMean[i]) > 0x1p-52*math.Abs(exactMean[i]) {
							t.Fatalf("n %d, %s, %s, fraction %d, bin %d: %v deviates from exact mean %v", n, gridName, name, fraction, i, got[i], exactMean[i])
						}
					}
				}
			}
		}
	}
}

type smoothDeviation struct {
	new, ref float64 // max |x − exact mean| / mean(|v|) over the bins
	newRef   float64 // max |new − ref| / mean(|v|)
}

// measureSmoothDeviation compares the implementation with the reference and
// with the exact mean at the given bins (all bins when bins is nil).
func measureSmoothDeviation(tb testing.TB, freq, values []float64, fraction int, bins []int) smoothDeviation {
	tb.Helper()

	got, err := SmoothFractionalOctave(freq, values, fraction)
	if err != nil {
		tb.Fatal(err)
	}

	_, exactMean := exactWindowMeans(tb, freq, values, fraction, bins)

	var d smoothDeviation

	for _, i := range allBins(bins, len(freq)) {
		i0, i1 := refWindow(freq, fraction, i)
		scale := meanAbs(values, i0, i1)
		ref := refBin(freq, values, fraction, i)

		d.new = max(d.new, math.Abs(got[i]-exactMean[i])/scale)
		d.ref = max(d.ref, math.Abs(ref-exactMean[i])/scale)
		d.newRef = max(d.newRef, math.Abs(got[i]-ref)/scale)
	}

	return d
}

// TestSmoothFractionalOctaveDeviationFromSequentialSum pins how far the
// running implementation is from the earlier sequential summation, in
// |new − ref| / mean(|v|) of the window, and from the exact window mean.
//
// Measured on darwin/arm64 at 2^14 bins, both grids, fraction 1 to 48: the
// new result is at most 1.00·2^-52 from the exact mean (one ulp), the
// reference at most 102.7·2^-52 (fall300, uniform grid, fraction 1), and
// new and reference differ by at most 102.7·2^-52: the deviation is the
// rounding error of the sequential sum itself. The limit leaves a factor of
// about 2.5. TestSmoothFractionalOctaveDeviationReport extends this to 2^20
// bins, where the reference error reaches 5.53e3·2^-52.
func TestSmoothFractionalOctaveDeviationFromSequentialSum(t *testing.T) {
	n := 1 << 14
	if testing.Short() {
		n = 1 << 12
	}

	for gridName, freq := range map[string][]float64{"uniform": uniformGrid(n), "log": logGrid(n)} {
		for _, name := range smoothTestSpectra {
			values := smoothTestSpectrum(name, n)

			for _, fraction := range smoothTestFractions {
				d := measureSmoothDeviation(t, freq, values, fraction, nil)
				t.Logf("%-7s %-7s fraction %2d: new−exact %5.2f, ref−exact %5.2f, new−ref %5.2f (units of 2^-52 · mean|v|)",
					gridName, name, fraction, d.new/0x1p-52, d.ref/0x1p-52, d.newRef/0x1p-52)

				if d.new > 0x1p-52 {
					t.Errorf("%s %s fraction %d: deviation from exact mean %g > 2^-52", gridName, name, fraction, d.new)
				}

				if limit := 256 * 0x1p-52; d.newRef > limit {
					t.Errorf("%s %s fraction %d: deviation from reference %g·2^-52 > %g·2^-52", gridName, name, fraction, d.newRef/0x1p-52, limit/0x1p-52)
				}
			}
		}
	}
}

// TestSmoothFractionalOctaveDeviationReport prints the deviation table of
// the pull request for 2^10 to 2^20 bins. It is slow and runs only with
// ALGO_DSP_SMOOTH_REPORT=1. Above 2^14 bins the reference runs on 4096
// sampled bins (every bin of the first 1024, then evenly spaced).
func TestSmoothFractionalOctaveDeviationReport(t *testing.T) {
	if os.Getenv("ALGO_DSP_SMOOTH_REPORT") == "" {
		t.Skip("set ALGO_DSP_SMOOTH_REPORT=1 to run")
	}

	for _, logN := range []int{10, 12, 14, 16, 18, 20} {
		n := 1 << logN

		var bins []int

		if n > 1<<14 {
			for i := range 1024 {
				bins = append(bins, i)
			}

			for k := range 3072 {
				bins = append(bins, 1024+k*(n-1025)/3071)
			}
		}

		for _, grid := range []string{"uniform", "log"} {
			freq := uniformGrid(n)
			if grid == "log" {
				freq = logGrid(n)
			}

			for _, name := range smoothTestSpectra {
				values := smoothTestSpectrum(name, n)

				var worst smoothDeviation

				for _, fraction := range smoothTestFractions {
					d := measureSmoothDeviation(t, freq, values, fraction, bins)
					worst.new = max(worst.new, d.new)
					worst.ref = max(worst.ref, d.ref)
					worst.newRef = max(worst.newRef, d.newRef)
				}

				t.Logf("| 2^%d | %s | %s | %.2f | %.2f | %.2f |", logN, grid, name, worst.new/0x1p-52, worst.ref/0x1p-52, worst.newRef/0x1p-52)
			}
		}
	}
}

func TestSmoothFractionalOctaveNonFinite(t *testing.T) {
	freq := uniformGrid(64)
	base := smoothTestSpectrum("flat", 64)

	for _, tc := range []struct {
		name string
		set  map[int]float64
	}{
		{"nan", map[int]float64{20: math.NaN()}},
		{"+inf", map[int]float64{20: math.Inf(1)}},
		{"-inf", map[int]float64{40: math.Inf(-1)}},
		{"both infinities", map[int]float64{30: math.Inf(1), 34: math.Inf(-1)}},
	} {
		values := append([]float64(nil), base...)
		for k, v := range tc.set {
			values[k] = v
		}

		want, err := refSmoothFractionalOctave(freq, values, 3)
		if err != nil {
			t.Fatal(err)
		}

		got, err := SmoothFractionalOctave(freq, values, 3)
		if err != nil {
			t.Fatal(err)
		}

		for i := range got {
			finite := !math.IsNaN(want[i]) && !math.IsInf(want[i], 0)

			switch {
			case finite && math.Abs(got[i]-want[i]) > 4*0x1p-52*math.Abs(want[i]):
				t.Fatalf("%s, bin %d: %v, want %v", tc.name, i, got[i], want[i])
			case !finite && !(math.IsNaN(got[i]) && math.IsNaN(want[i])) && got[i] != want[i]:
				t.Fatalf("%s, bin %d: %v, want %v", tc.name, i, got[i], want[i])
			}
		}

		if err := SmoothFractionalOctaveInto(make([]float64, 64), freq, values, 3); err == nil {
			t.Fatalf("%s: SmoothFractionalOctaveInto accepted a non-finite value", tc.name)
		}
	}
}

// TestSmoothFractionalOctaveEmptyWindow pins the one input that gives an
// empty window: SmoothFractionalOctave accepts a single NaN frequency and
// returns the input value, as before; SmoothFractionalOctaveInto rejects it.
func TestSmoothFractionalOctaveEmptyWindow(t *testing.T) {
	freq := []float64{math.NaN()}
	values := []float64{7}

	want, err := refSmoothFractionalOctave(freq, values, 3)
	if err != nil {
		t.Fatal(err)
	}

	got, err := SmoothFractionalOctave(freq, values, 3)
	if err != nil || got[0] != want[0] || got[0] != 7 {
		t.Fatalf("got %v, %v; want %v", got, err, want)
	}

	if err := SmoothFractionalOctaveInto(make([]float64, 1), freq, values, 3); err == nil {
		t.Fatal("SmoothFractionalOctaveInto accepted a NaN frequency")
	}
}

func TestSmoothFractionalOctaveErrorsUnchanged(t *testing.T) {
	for _, tc := range []struct {
		freq, values []float64
		fraction     int
	}{
		{nil, nil, 3},
		{[]float64{1}, []float64{1, 2}, 3},
		{[]float64{1}, []float64{1}, 0},
		{[]float64{0, 2}, []float64{1, 2}, 3},
		{[]float64{2, 2}, []float64{1, 2}, 3},
		{[]float64{1, math.NaN()}, []float64{1, 2}, 3},
		{[]float64{1, 2}, []float64{1, math.Inf(1)}, 3},
	} {
		_, err := SmoothFractionalOctave(tc.freq, tc.values, tc.fraction)
		_, wantErr := refSmoothFractionalOctave(tc.freq, tc.values, tc.fraction)

		if fmt.Sprint(err) != fmt.Sprint(wantErr) {
			t.Errorf("SmoothFractionalOctave(%v, %v, %d): %v, want %v", tc.freq, tc.values, tc.fraction, err, wantErr)
		}

		for _, dstLen := range []int{len(tc.values), len(tc.values) - 1} {
			if dstLen < 0 {
				continue
			}

			err := SmoothFractionalOctaveInto(make([]float64, dstLen), tc.freq, tc.values, tc.fraction)
			wantErr := refSmoothFractionalOctaveInto(make([]float64, dstLen), tc.freq, tc.values, tc.fraction)

			if fmt.Sprint(err) != fmt.Sprint(wantErr) {
				t.Errorf("SmoothFractionalOctaveInto(len %d, %v, %v, %d): %v, want %v", dstLen, tc.freq, tc.values, tc.fraction, err, wantErr)
			}
		}
	}
}

func TestSmoothFractionalOctaveIntoLongerDestination(t *testing.T) {
	freq := uniformGrid(100)
	values := smoothTestSpectrum("fall200", 100)
	dst := make([]float64, 103)
	dst[100], dst[101], dst[102] = -1, -2, -3

	if err := SmoothFractionalOctaveInto(dst, freq, values, 3); err != nil {
		t.Fatal(err)
	}

	if dst[100] != -1 || dst[101] != -2 || dst[102] != -3 {
		t.Fatalf("wrote past len(values): %v", dst[100:])
	}
}

func TestSmoothFractionalOctaveIntoNoAllocations(t *testing.T) {
	n := 1 << 14
	freq := logGrid(n)
	values := smoothTestSpectrum("mixed", n)
	dst := make([]float64, n)

	for _, fraction := range []int{1, 48} {
		if allocs := testing.AllocsPerRun(5, func() {
			if err := SmoothFractionalOctaveInto(dst, freq, values, fraction); err != nil {
				t.Fatal(err)
			}
		}); allocs != 0 {
			t.Fatalf("fraction %d: %v allocations", fraction, allocs)
		}
	}
}
