package band

import (
	"math"
	"math/cmplx"

	"github.com/cwbudde/algo-dsp/internal/ellipticmath"
)

// The analog prototypes are lowpass shelves normalized to G0 = 1 with
//
//	|H(jw)|² = (Gt² + ε²·F_N²(w)) / (1 + ε²·F_N²(w)),
//
// where F_N is the family's characteristic function (w^N, T_N(w),
// 1/T_N(1/w) or the elliptic rational function) and Gt is the prototype's
// top gain. Every root is known in closed form, so no polynomial is ever
// factored numerically.
//
// The prototype reaches a level L where ε·F_N(w) = e(L) with
// e(L)² = (Gt² − L²)/(L² − 1), i.e. at w = x_L = F_N⁻¹(e(L)/ε). Scaling the
// prototype by WB = tan(Δw/2)/x_L therefore puts level L exactly on the band
// edges of the requested width.

// ellipticTol is the convergence tolerance for the elliptic-function helpers.
const ellipticTol = 2.2e-16

// protoSection is one analog section with its pole and zero in the closed
// upper half plane. A pair section stands for (s−q)(s−q̄)/((s−p)(s−p̄)), a
// real section for (s−q)/(s−p).
type protoSection struct {
	pole, zero complex128
	real       bool
}

// prototype is a normalized analog prototype (WB = 1) together with the
// normalized frequency x_L at which it crosses the requested width level.
//
// centerDB is the prototype's gain at s = 0 (the band centre) in dB. It
// equals deltaDB unless an even-order rippled plateau is anchored at its
// extreme, where the centre sits one plateau ripple lower.
type prototype struct {
	xL       float64
	centerDB float64
	sections []protoSection
}

// eSq returns e(L)² = (Gt² − L²)/(L² − 1) for a top gain topDB and a level
// levelDB, both in dB above the reference. It stays accurate when both
// gains approach 0 dB.
func eSq(topDB, levelDB float64) float64 {
	a := 2 * ln10over20 * topDB
	b := 2 * ln10over20 * levelDB

	return math.Exp(b) * math.Expm1(a-b) / math.Expm1(b)
}

// rippleSlack absorbs rounding when an explicit level sits exactly on a
// ripple bound (as the legacy wrappers request).
const rippleSlack = 1e-9

func buildPrototype(p resolvedPeak) (prototype, error) {
	var (
		proto prototype
		err   error
	)

	switch p.family {
	case FamilyButterworth:
		proto = butterworthPrototype(p)
	case FamilyChebyshev1:
		proto, err = chebyshev1Prototype(p)
	case FamilyChebyshev2:
		proto, err = chebyshev2Prototype(p)
	case FamilyElliptic:
		proto, err = ellipticPrototype(p)
	default:
		return proto, ErrInvalidParams
	}

	if err != nil {
		return proto, err
	}

	if !isFinite(proto.xL) || proto.xL <= 0 {
		return proto, ErrInvalidParams
	}

	for i, s := range proto.sections {
		if !cmplxFinite(s.pole) || !cmplxFinite(s.zero) || real(s.pole) >= 0 || real(s.zero) >= 0 {
			return proto, ErrInvalidParams
		}

		// Keep every root in the upper half plane so the poles and zeros of a
		// section take the same square-root branch in bandQuadraticRoots.
		if imag(s.pole) < 0 {
			proto.sections[i].pole = cmplx.Conj(s.pole)
		}

		if imag(s.zero) < 0 {
			proto.sections[i].zero = cmplx.Conj(s.zero)
		}
	}

	return proto, nil
}

func cmplxFinite(c complex128) bool {
	return isFinite(real(c)) && isFinite(imag(c))
}

// angles returns sin and cos of θ_i = (2i−1)π/(2N).
func angles(i, n int) (float64, float64) {
	return math.Sincos(float64(2*i-1) * math.Pi / float64(2*n))
}

// rippleTops returns the prototype top gain and the plateau ripple bound in
// dB for a plateau-ripple family. F_N(0) = 0 for odd N, so f0 sits at the top
// and the bound lies ripple dB below it; for even N |F_N(0)| = 1 puts f0 on the
// bound. With the centre anchor the top is then raised by the ripple so that
// |H(f0)| = G still holds; with the peak anchor the top stays at G and f0
// sits on the bound below it.
func rippleTops(p resolvedPeak) (topDB, boundDB float64) {
	if p.order%2 == 1 || p.anchorPeak {
		return p.deltaDB, p.deltaDB - p.plateauDB
	}

	return p.deltaDB + p.plateauDB, p.deltaDB
}

// rippleCenter returns the gain at f0 for a plateau-ripple family: the top
// for odd N, the ripple bound for even N.
func rippleCenter(p resolvedPeak) float64 {
	topDB, boundDB := rippleTops(p)
	if p.order%2 == 1 {
		return topDB
	}

	return boundDB
}

// Butterworth: F_N(w) = w^N with ε = 1. Poles on the unit circle, zeros on the
// circle of radius g^(1/N), x_L = e(L)^(1/N); at the midpoint e(L)² = G, so
// x_L = G^(1/(2N)) with no singularity at any gain.
func butterworthPrototype(p resolvedPeak) prototype {
	n := float64(p.order)

	var xL float64
	if p.explicit {
		xL = math.Pow(eSq(p.deltaDB, p.levelDB), 1/(2*n))
	} else {
		xL = math.Exp(ln10over20 * p.deltaDB / (2 * n))
	}

	radius := math.Exp(ln10over20 * p.deltaDB / n)
	proto := prototype{xL: xL, centerDB: p.deltaDB}

	for i := 1; i <= p.order/2; i++ {
		si, ci := angles(i, p.order)
		pole := complex(-si, ci)
		proto.sections = append(proto.sections, protoSection{pole: pole, zero: pole * complex(radius, 0)})
	}

	if p.order%2 == 1 {
		proto.sections = append(proto.sections, protoSection{pole: -1, zero: complex(-radius, 0), real: true})
	}

	return proto
}

// Chebyshev I: F_N = T_N. Poles solve T_N = ±j/ε, zeros T_N = ±j·Gt/ε:
// −sinh(a)·sin θ_i + j·cosh(a)·cos θ_i with a = asinh(1/ε)/N or asinh(Gt/ε)/N.
// Beyond the plateau T_N(x) = cosh(N·acosh x), so x_L = cosh(acosh(e(L)/ε)/N).
func chebyshev1Prototype(p resolvedPeak) (prototype, error) {
	topDB, boundDB := rippleTops(p)
	epsSq := eSq(topDB, boundDB)
	eps := math.Sqrt(epsSq)

	f := math.Sqrt(eSq(topDB, p.levelDB) / epsSq)
	if f < 1-rippleSlack {
		return prototype{}, ErrInvalidParams // level inside the plateau ripple
	}

	n := float64(p.order)
	proto := prototype{xL: math.Cosh(math.Acosh(math.Max(f, 1)) / n), centerDB: rippleCenter(p)}
	a := math.Asinh(1/eps) / n
	b := math.Asinh(db2Lin(topDB)/eps) / n

	root := func(u, s, c float64) complex128 {
		return complex(-math.Sinh(u)*s, math.Cosh(u)*c)
	}

	for i := 1; i <= p.order/2; i++ {
		si, ci := angles(i, p.order)
		proto.sections = append(proto.sections, protoSection{pole: root(a, si, ci), zero: root(b, si, ci)})
	}

	if p.order%2 == 1 {
		proto.sections = append(proto.sections, protoSection{
			pole: complex(-math.Sinh(a), 0), zero: complex(-math.Sinh(b), 0), real: true,
		})
	}

	return proto, nil
}

// Chebyshev II: F_N(w) = 1/T_N(1/w). With σ = 1/s the poles solve
// T_N = ±jε and the zeros T_N = ±jε/Gt, the Chebyshev I root pattern with
// a = asinh(ε)/N or asinh(ε/Gt)/N; the roots in s are 1/σ.
// x_L = 1/cosh(acosh(ε/e(L))/N).
func chebyshev2Prototype(p resolvedPeak) (prototype, error) {
	topDB := p.deltaDB
	epsSq := eSq(topDB, p.floorDB)
	eps := math.Sqrt(epsSq)

	f := math.Sqrt(eSq(topDB, p.levelDB) / epsSq)
	if f > 1+rippleSlack {
		return prototype{}, ErrInvalidParams // level inside the floor ripple
	}

	n := float64(p.order)
	proto := prototype{xL: 1 / math.Cosh(math.Acosh(1/math.Min(f, 1))/n), centerDB: p.deltaDB}
	a := math.Asinh(eps) / n
	b := math.Asinh(eps/db2Lin(topDB)) / n

	root := func(u, s, c float64) complex128 {
		return 1 / complex(-math.Sinh(u)*s, math.Cosh(u)*c)
	}

	for i := 1; i <= p.order/2; i++ {
		si, ci := angles(i, p.order)
		proto.sections = append(proto.sections, protoSection{pole: root(a, si, ci), zero: root(b, si, ci)})
	}

	if p.order%2 == 1 {
		proto.sections = append(proto.sections, protoSection{
			pole: complex(-1/math.Sinh(a), 0), zero: complex(-1/math.Sinh(b), 0), real: true,
		})
	}

	return proto, nil
}

// MinEllipticModulus is the smallest complementary modulus k′ = sqrt(1 − k²)
// the elliptic prototype may have; 1/k is the ratio between the edges of its
// transition band. k′ shrinks exponentially with the order, and below about
// this value the poles sit so close to the jΩ axis that a narrow band puts
// them on the unit circle in double precision. DesignPeak reduces both
// elliptic ripples by a common factor until k′ >= MinEllipticModulus.
const MinEllipticModulus = 1e-3

// ellipticK1 returns the selectivity k1 = ε/ε_s of the elliptic prototype.
func ellipticK1(p resolvedPeak) float64 {
	topDB, boundDB := rippleTops(p)

	return math.Sqrt(eSq(topDB, boundDB) / eSq(topDB, p.floorDB))
}

// ellipticComplement returns k′ for the elliptic degree equation of order n
// with selectivity k1, computed directly as k1′^N·Π sn(u_i·K′, k1′)⁴ (the
// product EllipDeg forms) so that it keeps its precision when k → 1.
func ellipticComplement(n int, k1 float64) float64 {
	if k1 < 1e-6 {
		k := ellipticmath.EllipDeg(n, k1, ellipticTol)
		return math.Sqrt((1 - k) * (1 + k))
	}

	kc := math.Sqrt((1 - k1) * (1 + k1))
	ui := make([]float64, 0, n/2)

	for i := 1; i <= n/2; i++ {
		ui = append(ui, float64(2*i-1)/float64(n))
	}

	kp := math.Pow(kc, float64(n))
	for _, w := range ellipticmath.SNE(ui, kc, ellipticTol) {
		kp *= w * w * w * w
	}

	return kp
}

// limitEllipticSelectivity scales both ripples by the largest common factor
// in (0, 1] that keeps k′ >= MinEllipticModulus. Smaller ripples lower k1,
// which widens the transition band monotonically.
func limitEllipticSelectivity(p resolvedPeak) resolvedPeak {
	scaled := func(s float64) resolvedPeak {
		q := p
		q.plateauDB *= s
		q.floorDB *= s

		return q
	}

	ok := func(s float64) bool {
		return ellipticComplement(p.order, ellipticK1(scaled(s))) >= MinEllipticModulus
	}

	if ok(1) {
		return p
	}

	// Bisect on log(s); s = 1e-12 always satisfies the bound for MaxOrder.
	lo, hi := -12.0, 0.0
	for range 60 {
		mid := 0.5 * (lo + hi)
		if ok(math.Pow(10, mid)) {
			lo = mid
		} else {
			hi = mid
		}
	}

	return scaled(math.Pow(10, lo))
}

// Elliptic: F_N(w) = cd(N·u·K1, k1) with w = cd(u·K, k) (Orfanidis), where
// k1 = ε/ε_s and k follows from the degree equation. Zeros and poles are
// j·cd((u_i − j·u0)K, k) and j·cd((u_i − j·v0)K, k) with
// j·u0 = asn(j·Gt/ε, k1)/N and j·v0 = asn(j/ε, k1)/N. In the transition band
// F_N(w) = cd(N·u·K1, k1) with u purely imaginary, so
// x_L = cd(acd(e(L)/ε, k1)/N · K, k).
func ellipticPrototype(p resolvedPeak) (prototype, error) {
	p = limitEllipticSelectivity(p)
	topDB, boundDB := rippleTops(p)
	epsSq := eSq(topDB, boundDB)
	eps := math.Sqrt(epsSq)
	k1 := ellipticK1(p)

	if !(k1 > 0 && k1 < 1) {
		return prototype{}, ErrInvalidParams
	}

	f := math.Sqrt(eSq(topDB, p.levelDB) / epsSq)
	if f < 1-rippleSlack || f*k1 > 1+rippleSlack {
		return prototype{}, ErrInvalidParams // level inside a ripple band
	}

	f = math.Min(math.Max(f, 1), 1/k1)

	k := ellipticmath.EllipDeg(p.order, k1, ellipticTol)
	if !(k > 0 && k < 1) {
		return prototype{}, ErrInvalidParams
	}

	n := complex(float64(p.order), 0)
	u := ellipticmath.ACDE(complex(f, 0), k1, ellipticTol) / n
	proto := prototype{
		xL:       real(ellipticmath.CDE(complex(0, imag(u)), k, ellipticTol)),
		centerDB: rippleCenter(p),
	}

	j := complex(0, 1)
	ju0 := ellipticmath.ASNE(j*complex(db2Lin(topDB)/eps, 0), k1, ellipticTol) / n
	jv0 := ellipticmath.ASNE(j*complex(1/eps, 0), k1, ellipticTol) / n

	for i := 1; i <= p.order/2; i++ {
		ui := complex(float64(2*i-1)/float64(p.order), 0)
		proto.sections = append(proto.sections, protoSection{
			pole: j * ellipticmath.CDE(ui-jv0, k, ellipticTol),
			zero: j * ellipticmath.CDE(ui-ju0, k, ellipticTol),
		})
	}

	if p.order%2 == 1 {
		proto.sections = append(proto.sections, protoSection{
			pole: complex(real(j*ellipticmath.CDE(-1+jv0, k, ellipticTol)), 0),
			zero: complex(real(j*ellipticmath.CDE(-1+ju0, k, ellipticTol)), 0),
			real: true,
		})
	}

	return proto, nil
}
