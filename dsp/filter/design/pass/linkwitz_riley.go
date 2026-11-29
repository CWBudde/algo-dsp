package pass

import (
	"fmt"
	"sort"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// LinkwitzRileyLP designs a lowpass Linkwitz-Riley cascade of the given order.
//
// For even order 2N, the cascade uses two identical Butterworth filters of
// order N. For odd order 2N+1, it uses adjacent Butterworth orders N and N+1.
// In both cases the response is -6.02 dB at the crossover frequency freq.
//
// The order must lie in [2, [MaxOrder]]. Sections are ordered by ascending Q
// with any first-order sections last, as in every designer of this package.
// Errors wrap [ErrInvalidParams].
//
// When used in a crossover with [LinkwitzRileyHP] at the same frequency and
// order, the lowpass and highpass outputs can be summed to produce an allpass
// response only for even orders. For orders divisible by 4 (LR4, LR8, …) the
// outputs are in-phase and sum directly. For orders ≡ 2 mod 4 (LR2, LR6, …)
// the highpass output must be inverted before summing (see
// [LinkwitzRileyHPInverted]). Odd orders do not provide exact allpass summation
// with a polarity flip alone.
func LinkwitzRileyLP(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	return linkwitzRiley("LinkwitzRileyLP", freq, order, sampleRate, false)
}

// LinkwitzRileyHP designs a highpass Linkwitz-Riley cascade of the given order.
//
// For even order 2N, the cascade uses two identical Butterworth filters of
// order N. For odd order 2N+1, it uses adjacent Butterworth orders N and N+1.
// In both cases the response is -6.02 dB at the crossover frequency freq.
// Order limits, section order and errors are as for [LinkwitzRileyLP].
//
// For even orders divisible by 4, this output is in-phase with
// [LinkwitzRileyLP] and their sum is allpass. For even orders ≡ 2 mod 4, the
// highpass output is 180° out of phase at the crossover; use
// [LinkwitzRileyHPInverted] or apply a polarity flip when summing. Odd orders
// do not provide exact allpass summation with a polarity flip alone.
func LinkwitzRileyHP(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	return linkwitzRiley("LinkwitzRileyHP", freq, order, sampleRate, true)
}

// LinkwitzRileyHPInverted designs a highpass Linkwitz-Riley cascade with
// inverted polarity. For even orders ≡ 2 mod 4 (LR2, LR6, LR10, …), this
// makes the HP output sum allpass with [LinkwitzRileyLP].
//
// For orders divisible by 4, this function is equivalent to
// [LinkwitzRileyHP] with negated B coefficients (unnecessary in practice).
// For odd orders, this applies a polarity inversion but does not guarantee
// allpass summation with [LinkwitzRileyLP].
func LinkwitzRileyHPInverted(freq float64, order int, sampleRate float64) ([]biquad.Coefficients, error) {
	sections, err := linkwitzRiley("LinkwitzRileyHPInverted", freq, order, sampleRate, true)
	if err != nil {
		return nil, err
	}
	// Invert polarity by negating the first section's B coefficients.
	// Negating one section is sufficient since gain is multiplicative.
	sections[0].B0 = -sections[0].B0
	sections[0].B1 = -sections[0].B1
	sections[0].B2 = -sections[0].B2

	return sections, nil
}

// LinkwitzRileyNeedsHPInvert reports whether the given Linkwitz-Riley order
// requires HP polarity inversion for allpass summation. Returns true for
// even orders ≡ 2 mod 4 (LR2, LR6, LR10, …). For odd orders this returns
// false because simple polarity inversion is not sufficient for exact allpass
// summation.
func LinkwitzRileyNeedsHPInvert(order int) bool {
	return order > 0 && order%2 == 0 && order%4 == 2
}

func linkwitzRiley(name string, freq float64, order int, sampleRate float64, highpass bool) ([]biquad.Coefficients, error) {
	if err := validateDesign(freq, order, 2, MaxOrder, sampleRate); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	type qSection struct {
		q float64 // 0 for first-order sections
		c biquad.Coefficients
	}

	var secs []qSection

	for _, n := range [2]int{order / 2, (order + 1) / 2} {
		for i := n/2 - 1; i >= 0; i-- {
			q := butterworthQ(n, i)

			c := LowpassRBJ(freq, q, sampleRate)
			if highpass {
				c = HighpassRBJ(freq, q, sampleRate)
			}

			secs = append(secs, qSection{q: q, c: c})
		}

		if n%2 != 0 {
			c := butterworthFirstOrderLP(freq, sampleRate)
			if highpass {
				c = butterworthFirstOrderHP(freq, sampleRate)
			}

			secs = append(secs, qSection{c: c})
		}
	}

	sort.SliceStable(secs, func(i, j int) bool {
		if (secs[i].q == 0) != (secs[j].q == 0) {
			return secs[j].q == 0
		}

		return secs[i].q < secs[j].q
	})

	out := make([]biquad.Coefficients, len(secs))
	for i, s := range secs {
		out[i] = s.c
	}

	if err := checkDesign(out); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	return out, nil
}
