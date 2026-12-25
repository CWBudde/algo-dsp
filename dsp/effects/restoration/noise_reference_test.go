package restoration

import (
	"fmt"
	"math"
	"math/cmplx"
	"math/rand/v2"
	"testing"
)

// referenceNoiseReducer is NoiseReducer as it was up to v0.19.0, before its
// gain rules moved into gainCore. It is kept unchanged as the reference of
// TestNoiseReducerMatchesReference; do not edit it together with noise.go.
type referenceNoiseReducer struct {
	profile                 []float64
	gain, previous, scratch []float64
	floor                   float64
	method                  string
}

func newReferenceNoiseReducer(profile *NoiseProfile, reductionDB float64, method string) *referenceNoiseReducer {
	n := len(profile.power)

	r := &referenceNoiseReducer{profile: profile.Powers(), gain: make([]float64, n), previous: make([]float64, n), scratch: make([]float64, n), floor: math.Pow(10, -reductionDB/20), method: method}
	for i := range r.gain {
		r.gain[i] = r.floor
	}

	return r
}

func (r *referenceNoiseReducer) processSpectrum(bins []complex128) error {
	if r == nil || len(bins) != len(r.profile) {
		return fmt.Errorf("restoration.reduce: invalid bins")
	}

	for _, b := range bins {
		if !finite(real(b)) || !finite(imag(b)) || !finite(cmplx.Abs(b)*cmplx.Abs(b)) {
			return fmt.Errorf("restoration.reduce: nonfinite bins")
		}
	}

	for k, b := range bins {
		power := real(b)*real(b) + imag(b)*imag(b)
		noise := math.Max(r.profile[k], 1e-24)
		gamma := power / noise
		gain := 1.0

		switch r.method {
		case "wiener":
			xi := 0.96*r.previous[k]/noise + 0.04*math.Max(gamma-1, 0)
			gain = xi / (1 + xi)
		case "subtraction":
			gain = math.Sqrt(math.Max(0, 1-1.5/math.Max(gamma, 1e-24)))
		case "gate":
			if gamma < 2 {
				gain = r.floor
			}
		}

		r.scratch[k] = math.Max(r.floor, math.Min(1, gain))
	}

	for k, b := range bins {
		sum, weight := 0.0, 0.0

		for j := max(0, k-2); j <= min(len(bins)-1, k+2); j++ {
			w := float64(3 - absInt(j-k))
			sum += r.scratch[j] * w
			weight += w
		}

		target := 0.9*r.scratch[k] + 0.1*sum/weight

		coefficient := 0.18
		if target < r.gain[k] {
			coefficient = 0.08
		}

		r.gain[k] += coefficient * (target - r.gain[k])
		bins[k] = b * complex(r.gain[k], 0)
		r.previous[k] = real(bins[k])*real(bins[k]) + imag(bins[k])*imag(bins[k])
	}

	return nil
}

// sameBits compares bit patterns, except that every NaN equals every other:
// the payload of a NaN is not specified by Go.
func sameBits(a, b float64) bool {
	return math.Float64bits(a) == math.Float64bits(b) || (math.IsNaN(a) && math.IsNaN(b))
}

// referenceProfile captures one frame whose bins have powers of 10^[lo,hi];
// every 16th bin stays silent.
func referenceProfile(t *testing.T, rng *rand.Rand, lo, hi float64) *NoiseProfile {
	t.Helper()

	p, err := NewNoiseProfile(256, 48000)
	if err != nil {
		t.Fatal(err)
	}

	bins := make([]complex128, 129)
	for k := range bins {
		if k%16 != 7 {
			bins[k] = cmplx.Rect(math.Pow(10, (lo+(hi-lo)*rng.Float64())/2), 2*math.Pi*rng.Float64())
		}
	}

	if err := p.AddSpectrum(bins); err != nil {
		t.Fatal(err)
	}

	return p
}

// TestNoiseReducerMatchesReference pins the output of NoiseReducer bit for bit
// to its implementation up to v0.19.0. Three level ranges: bins within ±30 dB
// of the profile, where the gains move; powers of 1e-40 to 1e40; and powers up
// to 1e306 over silent profile bins, where the ratio to the 1e-24 floor
// overflows and the "wiener" rule of both returns NaN.
func TestNoiseReducerMatchesReference(t *testing.T) {
	ranges := []struct {
		name             string
		profLo, profHi   float64 // exponent of the profile power
		frameLo, frameHi float64 // exponent of the bin power
		relative         bool    // frame exponents relative to the profile
		wantNaN          bool
	}{
		{"near the profile", -8, 4, -3, 3, true, false},
		{"wide", -30, 30, -40, 40, false, false},
		{"extreme", -300, 300, -306, 306, false, true},
	}

	for _, method := range []string{"wiener", "subtraction", "gate"} {
		for _, r := range ranges {
			for _, reduction := range []float64{0, 7.3, 24, 60} {
				t.Run(fmt.Sprintf("%s/%s/%gdB", method, r.name, reduction), func(t *testing.T) {
					rng := rand.New(rand.NewPCG(41, uint64(reduction)))
					profile := referenceProfile(t, rng, r.profLo, r.profHi)
					powers := profile.Powers()
					want := newReferenceNoiseReducer(profile, reduction, method)

					got, err := NewNoiseReducer(profile, reduction, method)
					if err != nil {
						t.Fatal(err)
					}

					a, b := make([]complex128, len(powers)), make([]complex128, len(powers))
					nans, moving := 0, 0

					for frame := range 1500 {
						for k := range a {
							level := r.frameLo + (r.frameHi-r.frameLo)*rng.Float64()
							if r.relative && powers[k] > 0 {
								level += math.Log10(powers[k])
							}

							a[k] = cmplx.Rect(math.Pow(10, level/2), 2*math.Pi*rng.Float64())
							if rng.IntN(50) == 0 {
								a[k] = 0
							}
						}

						copy(b, a)

						if err := want.processSpectrum(a); err != nil {
							t.Fatal(err)
						}

						if err := got.ProcessSpectrum(b); err != nil {
							t.Fatal(err)
						}

						for k := range a {
							if !sameBits(real(a[k]), real(b[k])) || !sameBits(imag(a[k]), imag(b[k])) || !sameBits(want.gain[k], got.gain[k]) {
								t.Fatalf("frame %d bin %d: %v gain %v, reference %v gain %v", frame, k, b[k], got.gain[k], a[k], want.gain[k])
							}

							if math.IsNaN(want.gain[k]) {
								nans++
							} else if want.gain[k] > want.floor*1.01 && want.gain[k] < 0.99 {
								moving++
							}
						}
					}

					if wantNaN := r.wantNaN && method == "wiener"; (nans > 0) != wantNaN {
						t.Fatalf("%d NaN gains, want some: %t", nans, wantNaN)
					}

					if reduction > 0 && moving == 0 {
						t.Fatal("no gain between the floor and 1: the comparison shows nothing")
					}
				})
			}
		}
	}
}
