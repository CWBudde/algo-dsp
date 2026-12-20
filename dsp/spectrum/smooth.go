package spectrum

import (
	"math"
	"math/bits"
)

// smoothFractionalOctaveCore writes the fractional-octave band means of values
// to dst[:len(values)]. The caller has validated the inputs: equal lengths,
// fraction >= 1 and strictly increasing frequencies.
//
// The window of bin i holds every bin k with freqHz[k] >= freqHz[i]/halfBand
// and !(freqHz[k] > freqHz[i]*halfBand): the same comparisons on the same
// expressions as the earlier implementation with its two binary searches.
// Both bounds are non-decreasing in i (division and multiplication by a
// positive constant are monotone under rounding), so the two window edges
// only move forward and the whole pass costs O(len(values)).
//
// The window sum is kept exactly (windowSum): the bin that enters is added,
// the bin that leaves is subtracted, both without rounding, so a quiet window
// after a loud region does not suffer from cancellation. Each output is the
// exact window sum rounded once to float64 and divided by the bin count.
func smoothFractionalOctaveCore(dst, freqHz, values []float64, fraction int) {
	var sum windowSum
	sum.exact.setRange(values)

	edges := newBandEdges(freqHz, fraction)

	for i, f := range freqHz {
		prev0, prev1 := edges.i0, edges.i1
		edges.advance(f)

		for k := prev1; k < edges.i1; k++ {
			sum.add(values[k], false)
		}

		// Every bin below i1 has been added; a bin at or above it has not.
		for k := prev0; k < min(edges.i0, edges.i1); k++ {
			sum.add(values[k], true)
		}

		if edges.i0 >= edges.i1 {
			// Only reachable for a single bin at a NaN frequency, which
			// SmoothFractionalOctave accepts: keep the input value as the
			// earlier implementation did.
			dst[i] = values[i]
			continue
		}

		dst[i] = sum.value() / float64(edges.i1-edges.i0)
	}
}

// bandEdges walks the windows [i0, i1) of the bins of a sorted grid in
// increasing order of the centre frequency.
type bandEdges struct {
	freq     []float64
	halfBand float64
	i0, i1   int
}

func newBandEdges(freqHz []float64, fraction int) bandEdges {
	return bandEdges{freq: freqHz, halfBand: math.Pow(2, 1/(2*float64(fraction)))}
}

// advance moves the window to the centre frequency f, which must not be
// below the previous one. i0 becomes the first k with freq[k] >= f/halfBand
// and i1 the first k with freq[k] > f*halfBand, the results of the binary
// searches of the earlier implementation.
func (e *bandEdges) advance(f float64) {
	fLo := f / e.halfBand
	fHi := f * e.halfBand
	n := len(e.freq)

	for e.i1 < n && !(e.freq[e.i1] > fHi) {
		e.i1++
	}

	for e.i0 < n && !(e.freq[e.i0] >= fLo) {
		e.i0++
	}
}

// windowSum is the sum over a sliding window. Finite values go into an exact
// accumulator; NaN and infinite values are counted, and the sum is then the
// one IEEE addition gives for them: NaN when a NaN or both infinities are in
// the window, otherwise the infinity that is.
type windowSum struct {
	exact               exactSum
	nan, posInf, negInf int
}

func (w *windowSum) add(v float64, sub bool) {
	d := 1
	if sub {
		d = -1
	}

	switch {
	case math.IsNaN(v):
		w.nan += d
	case math.IsInf(v, 1):
		w.posInf += d
	case math.IsInf(v, -1):
		w.negInf += d
	default:
		w.exact.add(v, sub)
	}
}

func (w *windowSum) value() float64 {
	switch {
	case w.nan > 0 || (w.posInf > 0 && w.negInf > 0):
		return math.NaN()
	case w.posInf > 0:
		return math.Inf(1)
	case w.negInf > 0:
		return math.Inf(-1)
	default:
		return w.exact.float64()
	}
}

// Layout of exactSum. A finite non-zero float64 is m·2^e with an integer
// mantissa m < 2^53 and -1074 <= e <= 971. Limb k carries the bits of weight
// 2^(32k-1074) to 2^(32k-1043). A value touches at most three limbs; a sum of
// up to 2^63 values needs 63 bits above the largest value, and one limb more
// holds the sign.
const (
	exactLimbBits  = 32
	exactLimbMask  = 1<<exactLimbBits - 1
	exactExpOffset = 1074
	exactLimbs     = (exactExpOffset+971+52+63)/exactLimbBits + 2
)

// exactSum is an exact accumulator for sums of finite float64 values: a
// fixed-point number in base 2^32 that covers the whole range of float64 with
// 63 bits of headroom: the long accumulator of Kulisch and Miranker (1981),
// here with signed limbs that take additions without carrying. normalize
// propagates the carries.
// [lo, hi] bounds the limbs that the values of the current call and their
// sums can reach, so the work per read is proportional to the dynamic range
// of the data, not to the width of the whole accumulator.
type exactSum struct {
	limb   [exactLimbs]int64
	lo, hi int
	adds   int
}

// setRange limits the accumulator to the limbs that the finite values in vs
// and every sum of them can reach.
func (a *exactSum) setRange(vs []float64) {
	minOff, maxOff := math.MaxInt, -1

	for _, v := range vs {
		if v == 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}

		_, off := exactDecompose(v)
		minOff = min(minOff, off)
		maxOff = max(maxOff, off)
	}

	if maxOff < 0 {
		a.lo, a.hi = 0, 0
		return
	}

	// The top bit of a value sits at most at offset maxOff+52; a sum of
	// len(vs) values grows by at most bits.Len(len(vs)) bits. Limb hi lies
	// above all of them and holds only the sign after normalize.
	topBit := maxOff + 52 + bits.Len(uint(len(vs)))
	a.lo = minOff / exactLimbBits
	a.hi = topBit/exactLimbBits + 1
}

// exactDecompose returns the integer mantissa m and the bit offset
// off = e+exactExpOffset >= 0 of a finite non-zero |v| = m·2^e.
func exactDecompose(v float64) (mant uint64, off int) {
	b := math.Float64bits(v)
	exp := int(b>>52) & 0x7ff
	mant = b & (1<<52 - 1)

	if exp == 0 {
		return mant, 0 // subnormal: e = -1074
	}

	return mant | 1<<52, exp - 1
}

// add adds v exactly, or subtracts it when sub is set. v must be finite and
// must have been seen by setRange.
func (a *exactSum) add(v float64, sub bool) {
	if v == 0 {
		return
	}

	if v < 0 {
		sub = !sub
	}

	mant, off := exactDecompose(v)
	k, s := off/exactLimbBits, uint(off%exactLimbBits)

	// mant·2^s spans at most 53+31 = 84 bits: three limbs.
	lo := mant << s
	l0 := int64(lo & exactLimbMask)
	l1 := int64(lo >> exactLimbBits)
	l2 := int64(mant >> (64 - s)) // zero for s == 0

	if sub {
		a.limb[k] -= l0
		a.limb[k+1] -= l1
		a.limb[k+2] -= l2
	} else {
		a.limb[k] += l0
		a.limb[k+1] += l1
		a.limb[k+2] += l2
	}

	// Each call moves a limb by less than 2^32. Normalize long before an
	// int64 can overflow, also when no read comes in between.
	a.adds++
	if a.adds >= 1<<28 {
		a.normalize()
	}
}

// normalize propagates carries so that every limb in [lo, hi) lies in
// [0, 2^32) and limb hi carries the sign (0 or -1).
func (a *exactSum) normalize() {
	for k := a.lo; k < a.hi; k++ {
		c := a.limb[k] >> exactLimbBits // arithmetic shift: floor division
		a.limb[k] -= c << exactLimbBits
		a.limb[k+1] += c
	}

	a.adds = 0
}

// float64 returns the accumulated sum rounded to the nearest float64, ties to
// even. A sum beyond the range of float64 gives ±Inf.
func (a *exactSum) float64() float64 {
	a.normalize()

	if a.limb[a.hi] < 0 {
		// Round the magnitude of a negative sum, then restore the
		// accumulator: negating every limb and normalizing again is exact.
		a.negate()
		r := -a.magnitude()
		a.negate()

		return r
	}

	return a.magnitude()
}

func (a *exactSum) negate() {
	for k := a.lo; k <= a.hi; k++ {
		a.limb[k] = -a.limb[k]
	}

	a.normalize()
}

// magnitude rounds the normalized, non-negative sum to float64.
func (a *exactSum) magnitude() float64 {
	t := a.hi
	for t >= a.lo && a.limb[t] == 0 {
		t--
	}

	if t < a.lo {
		return 0
	}

	limb := func(k int) uint64 {
		if k < a.lo {
			return 0 // never touched
		}

		return uint64(a.limb[k])
	}

	// t < hi and every limb below hi is in [0, 2^32): x holds the limbs t
	// and t-1 without loss, next the limb below them.
	x := limb(t)<<exactLimbBits | limb(t-1)
	next := limb(t - 2)

	sticky := false

	for k := t - 3; k >= a.lo; k-- {
		if a.limb[k] != 0 {
			sticky = true
			break
		}
	}

	// limb t is non-zero, so x >= 2^32 and lz <= 31.
	lz := uint(bits.LeadingZeros64(x))
	x = x<<lz | next<<lz>>exactLimbBits

	if next<<lz&exactLimbMask != 0 {
		sticky = true
	}

	// sum = (x + frac)·2^exp with 0 <= frac < 1 and the top bit of x set.
	exp := (t-1)*exactLimbBits - exactExpOffset - int(lz)

	// Round x to 53 bits, ties to even. Below 2^-1022 the exact sum, a
	// multiple of 2^-1074, has at most 52 significant bits: nothing is
	// dropped there, and math.Ldexp builds the subnormal exactly.
	mant := x >> 11
	rem := x & 0x7ff

	if rem > 0x400 || (rem == 0x400 && (sticky || mant&1 == 1)) {
		mant++
	}

	return math.Ldexp(float64(mant), exp+11)
}
