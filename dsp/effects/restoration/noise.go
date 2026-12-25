package restoration

import (
	"fmt"
	"math"
	"math/cmplx"
)

// NoiseProfile owns average, unnormalised FFT powers for one channel. Capture
// uses the same FFT size, window and hop as subsequent reduction.
type NoiseProfile struct {
	FFTSize    int
	SampleRate float64
	power      []float64
	count      int64
}

// NewNoiseProfile constructs an empty capture. FFTSize must be a power of two
// in [256,8192], and sampleRate must be finite and positive.
func NewNoiseProfile(fftSize int, sampleRate float64) (*NoiseProfile, error) {
	if fftSize < 256 || fftSize > 8192 || fftSize&(fftSize-1) != 0 || !finite(sampleRate) || sampleRate <= 0 {
		return nil, fmt.Errorf("restoration.profile: invalid format")
	}

	return &NoiseProfile{FFTSize: fftSize, SampleRate: sampleRate, power: make([]float64, fftSize/2+1)}, nil
}

// AddSpectrum updates the running mean atomically after checking every bin.
func (p *NoiseProfile) AddSpectrum(bins []complex128) error {
	if p == nil || len(bins) != len(p.power) || p.count >= 1<<52 {
		return fmt.Errorf("restoration.profile: invalid bins or count")
	}

	for _, b := range bins {
		if !finite(real(b)) || !finite(imag(b)) || !finite(real(b)*real(b)+imag(b)*imag(b)) {
			return fmt.Errorf("restoration.profile: nonfinite spectrum")
		}
	}

	p.count++

	for i, b := range bins {
		power := real(b)*real(b) + imag(b)*imag(b)
		p.power[i] += (power - p.power[i]) / float64(p.count)
	}

	return nil
}

// Frames returns the number of captured spectral frames.
func (p *NoiseProfile) Frames() int64 {
	if p == nil {
		return 0
	}

	return p.count
}

// Powers returns a defensive copy of the captured noise powers.
func (p *NoiseProfile) Powers() []float64 { return append([]float64(nil), p.power...) }

// NoiseReducer applies profile-based Wiener, subtraction or gate gains. Scratch
// is owned by one caller; ProcessSpectrum is allocation-free. [SpectralGain] has
// the same rules for a noise power that changes, with their constants as
// settings.
type NoiseReducer struct {
	gainCore
	profile, power []float64
}

// NewNoiseReducer freezes a profile. reductionDB is the maximum attenuation
// [0,60]; method is "wiener", "subtraction", or "gate".
func NewNoiseReducer(profile *NoiseProfile, reductionDB float64, method string) (*NoiseReducer, error) {
	if profile == nil || profile.count < 1 || !finite(reductionDB) || reductionDB < 0 || reductionDB > 60 || (method != "wiener" && method != "subtraction" && method != "gate") {
		return nil, fmt.Errorf("restoration.reduce: invalid profile or settings")
	}

	rule := GainWiener

	switch method {
	case "subtraction":
		rule = GainSubtraction
	case "gate":
		rule = GainGate
	}

	r := &NoiseReducer{
		gainCore: gainCore{
			rule:            rule,
			overSubtraction: 1.5,
			gateThreshold:   2,
			floor:           math.Pow(10, -reductionDB/20),
			decisionWeight:  0.96,
			instantWeight:   0.04,
			rise:            0.18,
			fall:            0.08,
			neighbourWeight: 0.1,
			ownWeight:       0.9,
			low:             0,
			high:            math.Inf(1),
			maxPrioriSNR:    math.Inf(1),
		},
		profile: profile.Powers(),
		power:   make([]float64, len(profile.power)),
	}
	for k := range r.profile {
		r.profile[k] = math.Max(r.profile[k], 1e-24)
	}

	r.allocate(len(r.profile))
	r.reset(r.floor)

	return r, nil
}

// ProcessSpectrum modifies finite bins in place; invalid input changes no state.
func (r *NoiseReducer) ProcessSpectrum(bins []complex128) error {
	if r == nil || len(bins) != len(r.profile) {
		return fmt.Errorf("restoration.reduce: invalid bins")
	}

	for _, b := range bins {
		if !finite(real(b)) || !finite(imag(b)) || !finite(cmplx.Abs(b)*cmplx.Abs(b)) {
			return fmt.Errorf("restoration.reduce: nonfinite bins")
		}
	}

	for k, b := range bins {
		r.power[k] = real(b)*real(b) + imag(b)*imag(b)
	}

	r.update(r.power, r.profile)

	// The estimate for the next frame is the power of the rounded output bin,
	// where SpectralGain takes G²·|Y|².
	for k, gain := range r.gain {
		bins[k] *= complex(gain, 0)
		r.decide(k, real(bins[k])*real(bins[k])+imag(bins[k])*imag(bins[k]), r.profile[k])
	}

	return nil
}
