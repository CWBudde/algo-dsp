package pass

import (
	"errors"
	"math"
	"math/rand/v2"
	"testing"
)

// TestDesigners_RandomParameters throws seeded random, often extreme,
// arguments at every designer. Each call must either fail with
// ErrInvalidParams and nil sections, or return finite, stable sections. No
// combination may panic or return NaN coefficients with a nil error.
func TestDesigners_RandomParameters(t *testing.T) {
	rng := rand.New(rand.NewPCG(41, 4))

	pick := func(vals ...float64) float64 { return vals[rng.IntN(len(vals))] }
	logUniform := func(lo, hi float64) float64 {
		return math.Exp(math.Log(lo) + rng.Float64()*(math.Log(hi)-math.Log(lo)))
	}

	for _, d := range allDesigners() {
		for range 400 {
			sr := pick(8000, 44100, 48000, 192000, 768000, logUniform(1, 1e7))
			freq := pick(logUniform(1e-3, sr/2), sr/2*(1-1e-12), sr/2, 1e-9, math.NaN(), -1)
			ripple := pick(logUniform(1e-6, 30), 1e-12, 0, math.Inf(1))
			stop := pick(logUniform(1, 400), ripple*(1+1e-9), 1e4)
			order := rng.IntN(d.maxOrder+4) - 2

			sections, err := d.design(freq, order, ripple, stop, sr)
			if err != nil {
				if !errors.Is(err, ErrInvalidParams) || sections != nil {
					t.Fatalf("%s(%v, %d, %v, %v, %v): sections %d, err %v", d.name, freq, order, ripple, stop, sr, len(sections), err)
				}

				continue
			}

			for _, s := range sections {
				for _, v := range [...]float64{s.B0, s.B1, s.B2, s.A1, s.A2} {
					if math.IsNaN(v) || math.IsInf(v, 0) {
						t.Fatalf("%s(%v, %d, %v, %v, %v): non-finite coefficients %+v", d.name, freq, order, ripple, stop, sr, s)
					}
				}

				r1, r2 := sectionRoots(s)
				if math.Hypot(real(r1), imag(r1)) > 1 || math.Hypot(real(r2), imag(r2)) > 1 {
					t.Fatalf("%s(%v, %d, %v, %v, %v): pole outside the unit circle %+v", d.name, freq, order, ripple, stop, sr, s)
				}
			}
		}
	}
}
