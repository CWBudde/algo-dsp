package orfanidis

import "math"

// Chebyshev1Prototype builds the analog prototype sections of a Chebyshev
// Type I parametric equalizer of order Spec.Order (Orfanidis 2005, type 1).
//
// Type I is equiripple on the active (G) side and monotonic on the reference
// (G0) side, so only Spec.Gb is used; Spec.Gs is ignored. The magnitude is
//
//	|H(jΩ)|² = (G² + G0²·e²·T_M²(Ω/WB)) / (1 + e²·T_M²(Ω/WB)),
//	e = sqrt((G² − Gb²)/(Gb² − G0²)),
//
// so the response stays between G and Gb for Ω ≤ WB, crosses Gb at Ω = WB and
// approaches G0 monotonically above. With g0 = G0^(1/M),
//
//	α = (1/e + sqrt(1 + 1/e²))^(1/M),     A = (α − 1/α)/2
//	β = (G/e + Gb·sqrt(1 + 1/e²))^(1/M),  B = (β − g0²/β)/2
//
// and for u_i = (2i−1)/M, c_i = cos(π·u_i/2), s_i = sin(π·u_i/2), each
// conjugate pair contributes
//
//	num: B0 = (B² + g0²·c_i²)·WB²,  B1 = 2·g0·B·s_i·WB,  B2 = g0²
//	den: A0 = (A² + c_i²)·WB²,      A1 = 2·A·s_i·WB,     A2 = 1
//
// For odd orders the unpaired term (c = 0, s = 1) is a perfect square and is
// replaced by its square root, (B·WB + g0·s)/(A·WB + s).
func Chebyshev1Prototype(s Spec) ([]Section, error) {
	if s.Order < 1 || s.WB <= 0 {
		return nil, ErrInvalidParams
	}

	G0, G, Gb := s.G0, s.G, s.Gb

	den := Gb*Gb - G0*G0
	if IsZero(den) {
		return nil, ErrInvalidParams
	}

	ratio := (G*G - Gb*Gb) / den
	if ratio <= 0 || !isFinite(ratio) {
		return nil, ErrInvalidParams
	}

	return chebyshev1Sections(s.Order, G0, G, Gb, math.Sqrt(ratio), s.WB)
}

// chebyshev1Sections builds the Type I sections from a precomputed
// e = sqrt((G² − Gb²)/(Gb² − G0²)); see Chebyshev1Prototype.
func chebyshev1Sections(order int, G0, G, Gb, e, wb float64) ([]Section, error) {
	if order < 1 || wb <= 0 || !isFinite(e) || e <= 0 {
		return nil, ErrInvalidParams
	}

	m := float64(order)
	g0 := math.Pow(G0, 1.0/m)
	root := math.Sqrt(1 + 1/(e*e))
	alpha := math.Pow(1/e+root, 1.0/m)
	beta := math.Pow(G/e+Gb*root, 1.0/m)

	if IsZero(alpha) || IsZero(beta) {
		return nil, ErrInvalidParams
	}

	a := (alpha - 1/alpha) * 0.5
	b := (beta - g0*g0/beta) * 0.5

	if !isFinite(a) || !isFinite(b) {
		return nil, ErrInvalidParams
	}

	r := order % 2
	L := (order - r) / 2

	secs := make([]Section, 0, L+r)

	if r == 1 {
		secs = append(secs, Section{
			B0: b * wb, B1: g0,
			A0: a * wb, A1: 1,
		})
	}

	for i := 1; i <= L; i++ {
		ui := (2.0*float64(i) - 1.0) / m
		ci := math.Cos(math.Pi * ui * 0.5)
		si := math.Sin(math.Pi * ui * 0.5)

		secs = append(secs, Section{
			B0: (b*b + g0*g0*ci*ci) * wb * wb, B1: 2 * g0 * b * si * wb, B2: g0 * g0,
			A0: (a*a + ci*ci) * wb * wb, A1: 2 * a * si * wb, A2: 1,
		})
	}

	for _, sec := range secs {
		if !sectionIsFinite(sec) {
			return nil, ErrInvalidParams
		}
	}

	return secs, nil
}
