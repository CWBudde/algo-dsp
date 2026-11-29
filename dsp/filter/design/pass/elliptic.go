package pass

import (
	"fmt"
	"math"
	"math/cmplx"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
	"github.com/cwbudde/algo-dsp/internal/ellipticmath"
)

const (
	ellipticTol       = 2.2e-16
	ellipticEpsilon   = 2.220446049250313e-16
	arcJacSNMaxIter   = 10
	arcJacImagCheck   = 1e-7
	ellipticSeriesLen = 7
)

// MaxEllipticOrder is the highest order accepted by the elliptic designers.
const MaxEllipticOrder = 20

// EllipticLP designs a lowpass elliptic (Cauer) cascade.
//
// freq is the passband ripple edge: the gain stays within [−rippleDB, 0] dB
// from DC up to freq and |H(freq)| = −rippleDB dB. From the stopband edge (see
// [EllipticLPStopbandEdge]) up to Nyquist the gain stays at or below
// −stopbandDB dB, touching it at every stopband ripple maximum. Odd orders
// reach 0 dB at DC, even orders −rippleDB dB.
//
// rippleDB is the peak-to-peak passband ripple and stopbandDB the minimum
// stopband attenuation, both in dB; they must be finite with
// 0 < rippleDB < stopbandDB. The order must lie in [1, [MaxEllipticOrder]].
// Each zero pair shares a section with the pole pair nearest to it, and each
// section has unity DC gain except the first, which also carries the overall
// passband gain. Sections are ordered by ascending Q; for odd orders the last
// section is first-order. Errors wrap [ErrInvalidParams].
func EllipticLP(freq float64, order int, rippleDB, stopbandDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return elliptic("EllipticLP", freq, order, rippleDB, stopbandDB, sampleRate, false)
}

// EllipticHP designs a highpass elliptic (Cauer) cascade.
//
// freq is the passband ripple edge: the gain stays within [−rippleDB, 0] dB
// from freq up to Nyquist, and at or below −stopbandDB dB from DC up to the
// stopband edge (see [EllipticHPStopbandEdge]). Odd orders reach 0 dB at
// Nyquist, even orders −rippleDB dB. Everything else is as for [EllipticLP].
func EllipticHP(freq float64, order int, rippleDB, stopbandDB, sampleRate float64) ([]biquad.Coefficients, error) {
	return elliptic("EllipticHP", freq, order, rippleDB, stopbandDB, sampleRate, true)
}

// EllipticLPStopbandEdge returns the stopband edge in Hz of the filter that
// [EllipticLP] designs for the same arguments: the lowest frequency from which
// on the gain stays at or below −stopbandDB dB.
func EllipticLPStopbandEdge(freq float64, order int, rippleDB, stopbandDB, sampleRate float64) (float64, error) {
	proto, err := validateElliptic("EllipticLPStopbandEdge", freq, order, rippleDB, stopbandDB, sampleRate)
	if err != nil {
		return 0, err
	}

	return math.Atan(prewarp(freq, sampleRate)*proto.stopEdge) * sampleRate / math.Pi, nil
}

// EllipticHPStopbandEdge returns the stopband edge in Hz of the filter that
// [EllipticHP] designs for the same arguments: the highest frequency up to
// which the gain stays at or below −stopbandDB dB.
func EllipticHPStopbandEdge(freq float64, order int, rippleDB, stopbandDB, sampleRate float64) (float64, error) {
	proto, err := validateElliptic("EllipticHPStopbandEdge", freq, order, rippleDB, stopbandDB, sampleRate)
	if err != nil {
		return 0, err
	}

	return math.Atan(prewarp(freq, sampleRate)/proto.stopEdge) * sampleRate / math.Pi, nil
}

func elliptic(name string, freq float64, order int, rippleDB, stopbandDB, sampleRate float64, highpass bool) ([]biquad.Coefficients, error) {
	proto, err := validateElliptic(name, freq, order, rippleDB, stopbandDB, sampleRate)
	if err != nil {
		return nil, err
	}

	sections, err := proto.digital(prewarp(freq, sampleRate), highpass)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	return sections, nil
}

func validateElliptic(name string, freq float64, order int, rippleDB, stopbandDB, sampleRate float64) (ellipticProto, error) {
	if err := validateDesign(freq, order, 1, MaxEllipticOrder, sampleRate); err != nil {
		return ellipticProto{}, fmt.Errorf("%s: %w", name, err)
	}

	if err := validatePositiveDB("ripple", rippleDB); err != nil {
		return ellipticProto{}, fmt.Errorf("%s: %w", name, err)
	}

	if err := validatePositiveDB("stopband attenuation", stopbandDB); err != nil {
		return ellipticProto{}, fmt.Errorf("%s: %w", name, err)
	}

	if !(stopbandDB > rippleDB) {
		return ellipticProto{}, fmt.Errorf("%s: %w: stopband attenuation %v dB must exceed ripple %v dB",
			name, ErrInvalidParams, stopbandDB, rippleDB)
	}

	proto, ok := ellipticPrototype(order, rippleDB, stopbandDB)
	if !ok {
		return ellipticProto{}, fmt.Errorf("%s: %w: no elliptic prototype for order %d, ripple %v dB, stopband %v dB",
			name, ErrInvalidParams, order, rippleDB, stopbandDB)
	}

	return proto, nil
}

// ellipticProto is a normalised elliptic lowpass prototype with its passband
// ripple edge at ω = 1 and its stopband edge at ω = stopEdge = 1/k, k being
// the selectivity modulus.
type ellipticProto struct {
	prototype

	stopEdge float64
}

// ellipticPrototype ports scipy's ellipap: zeros ±j/(k·sn(u_j, k)), poles from
// the Jacobi functions at v0 = K·sc⁻¹(1/ε, k1)/(N·K(k1)), with k from the
// degree equation. The overall DC gain is 1 for odd N and 1/sqrt(1+ε²) for
// even N.
func ellipticPrototype(order int, rippleDB, stopbandDB float64) (ellipticProto, bool) {
	epsSq := dbToMinusOne(rippleDB)

	stopSq := dbToMinusOne(stopbandDB)
	if !(epsSq > 0) || !(stopSq > 0) {
		return ellipticProto{}, false
	}

	ck1Sq := epsSq / stopSq
	if !(ck1Sq > 0 && ck1Sq < 1) {
		return ellipticProto{}, false
	}

	if order == 1 {
		// First order: H(s) = (1/ε)/(s + 1/ε); |H|² = 1/(1 + ε²ω²) reaches the
		// stopband level 1/(1 + ε²/k1²) at ω = 1/k1.
		return ellipticProto{
			prototype: prototype{sections: []protoSection{{pole: complex(-1/math.Sqrt(epsSq), 0)}}, gain: 1},
			stopEdge:  1 / math.Sqrt(ck1Sq),
		}, true
	}

	m := ellipdegParam(order, ck1Sq)
	if !(m > 0 && m < 1) {
		return ellipticProto{}, false
	}

	kmod := math.Sqrt(m)
	capk, _ := ellipticmath.EllipK(kmod, ellipticTol)
	ck1 := math.Sqrt(ck1Sq)

	val0, _ := ellipticmath.EllipK(ck1, ellipticTol)
	if !isFinitePositive(capk) || !isFinitePositive(val0) {
		return ellipticProto{}, false
	}

	start := 1 - order%2
	svals := make([]float64, 0, (order+1)/2)
	cvals := make([]float64, 0, (order+1)/2)
	dvals := make([]float64, 0, (order+1)/2)
	zeros := make([]float64, 0, order/2)

	for j := start; j < order; j += 2 {
		u := float64(j) * capk / float64(order)

		sn, cn, dn, ok := jacobiSCDFloat(u, kmod, ellipticTol)
		if !ok {
			return ellipticProto{}, false
		}

		svals = append(svals, sn)
		cvals = append(cvals, cn)
		dvals = append(dvals, dn)

		if math.Abs(sn) > ellipticEpsilon {
			zeros = append(zeros, 1/(kmod*sn))
		}
	}

	if len(zeros) != order/2 {
		return ellipticProto{}, false
	}

	eps := math.Sqrt(epsSq)

	r := arcJacSC1(1.0/eps, ck1Sq, ellipticTol)
	if !isFinitePositive(r) {
		return ellipticProto{}, false
	}

	v0 := capk * r / (float64(order) * val0)

	sv, cv, dv, ok := jacobiSCDFloat(v0, math.Sqrt(1.0-m), ellipticTol)
	if !ok {
		return ellipticProto{}, false
	}

	poles := make([]complex128, len(svals))
	for i := range svals {
		den := 1.0 - (dvals[i]*sv)*(dvals[i]*sv)
		if math.Abs(den) <= ellipticEpsilon {
			return ellipticProto{}, false
		}

		// scipy's formula gives the lower-half-plane member of each pair;
		// keep its conjugate. For odd N, u = 0 (the first entry) gives the
		// real pole, whose imaginary part is exactly zero because sn(0) = 0.
		re := -cvals[i] * dvals[i] * sv * cv / den
		im := svals[i] * dv / den

		if !(re < 0) || math.IsNaN(im) || math.IsInf(im, 0) {
			return ellipticProto{}, false
		}

		poles[i] = complex(re, im)
	}

	proto := ellipticProto{
		prototype: prototype{sections: pairZeros(poles, zeros), gain: 1},
		stopEdge:  1 / kmod,
	}
	if order%2 == 0 {
		proto.gain = 1 / math.Sqrt(1+epsSq)
	}

	return proto, true
}

func isFinitePositive(v float64) bool {
	return v > 0 && !math.IsInf(v, 0)
}

func jacobiSCDFloat(uAbs, k, tol float64) (float64, float64, float64, bool) {
	if !(k >= 0 && k < 1) {
		return 0, 0, 0, false
	}

	K, _ := ellipticmath.EllipK(k, tol)
	if K == 0 || math.IsNaN(K) || math.IsInf(K, 0) {
		return 0, 0, 0, false
	}

	uNorm := uAbs / K

	sn := ellipticmath.SNE([]float64{uNorm}, k, tol)[0]
	if math.IsNaN(sn) || math.IsInf(sn, 0) {
		return 0, 0, 0, false
	}

	dn2 := 1.0 - k*k*sn*sn
	if dn2 < -1e-12 {
		return 0, 0, 0, false
	}

	if dn2 < 0 {
		dn2 = 0
	}

	dn := math.Sqrt(dn2)
	cd := real(ellipticmath.CDE(complex(uNorm, 0), k, tol))
	cn := cd * dn

	return sn, cn, dn, true
}

func arcJacSC1(w, m, tol float64) float64 {
	z := arcJacSN(complex(0, w), m, tol)
	if math.Abs(real(z)) > arcJacImagCheck*math.Max(1.0, math.Abs(imag(z))) {
		return math.NaN()
	}

	return imag(z)
}

func jacobiComplement(k complex128) complex128 {
	return cmplx.Sqrt((1.0 - k) * (1.0 + k))
}

func arcJacSN(w complex128, m, tol float64) complex128 {
	if m < 0 || m > 1 {
		return complex(math.NaN(), math.NaN())
	}

	k := complex(math.Sqrt(m), 0)
	if real(k) == 1 {
		return cmplx.Atanh(w)
	}

	ks := []complex128{k}
	for i := 0; i < arcJacSNMaxIter-1; i++ {
		kn := ks[len(ks)-1]
		if cmplx.Abs(kn) == 0 {
			break
		}

		kp := jacobiComplement(kn)
		ks = append(ks, (1.0-kp)/(1.0+kp))
	}

	K := 1.0
	for i := 1; i < len(ks); i++ {
		K *= real(1.0 + ks[i])
	}

	K *= math.Pi * 0.5

	wn := w

	for i := 0; i < len(ks)-1; i++ {
		kn := ks[i]
		knext := ks[i+1]

		den := (1.0 + knext) * (1.0 + jacobiComplement(kn*wn))
		if den == 0 {
			return complex(math.NaN(), math.NaN())
		}

		wn = 2.0 * wn / den
	}

	u := (2.0 / math.Pi) * cmplx.Asin(wn)

	return complex(K, 0) * u
}

func ellipdegParam(n int, m1 float64) float64 {
	if n <= 0 || !(m1 > 0 && m1 < 1) {
		return math.NaN()
	}

	// K(k1) and K'(k1) = K(sqrt(1−m1)) by the arithmetic-geometric mean,
	// K(k) = π / (2·AGM(1, k')), which needs only the moduli themselves and
	// stays accurate to rounding for every k1. The former K(sqrt(1−m1)) via
	// Landen rounded sqrt(1−m1) to 1 for selective specs (K' = ∞, nil
	// design), and ellipticmath.EllipK's K' rebuilds k1 from its complement,
	// which loses about eps/k1² relative accuracy for 1e-6 < k1 < 1e-2
	// (4e-8 at R = 1 dB, As = 80 dB).
	k1 := math.Sqrt(m1)
	k1c := math.Sqrt((1 - k1) * (1 + k1))
	K1 := math.Pi / (2 * agm(1, k1c))
	K1p := math.Pi / (2 * agm(1, k1))

	if !isFinitePositive(K1) || !isFinitePositive(K1p) {
		return math.NaN()
	}

	// Nome q = q1^(1/n) with q1 = exp(−π·K'/K), formed directly so that q1
	// cannot underflow for very selective specs.
	q := math.Exp(-math.Pi * K1p / (K1 * float64(n)))

	num := 0.0
	for mnum := 0; mnum < ellipticSeriesLen; mnum++ {
		num += math.Pow(q, float64(mnum*(mnum+1)))
	}

	den := 1.0
	for mnum := 1; mnum < ellipticSeriesLen; mnum++ {
		den += 2.0 * math.Pow(q, float64(mnum*mnum))
	}

	return 16.0 * q * math.Pow(num/den, 4.0)
}

// agm returns the arithmetic-geometric mean of a and b > 0.
func agm(a, b float64) float64 {
	for range 64 {
		if math.Abs(a-b) <= 1e-16*a {
			break
		}

		a, b = (a+b)/2, math.Sqrt(a*b)
	}

	return (a + b) / 2
}
