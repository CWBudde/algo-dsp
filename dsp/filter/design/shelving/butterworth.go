package shelving

import (
	"math"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

// ButterworthLowShelf designs an M-th order Butterworth low-shelving filter.
//
// freqHz is the cutoff frequency in Hz, where the response passes the
// midpoint gainDB/2. gainDB is the shelf gain in dB (positive for boost,
// negative for cut), reached exactly at DC; the response is 0 dB at Nyquist
// and monotonic in between. order must be in [1, MaxOrder].
//
// The result has ⌈order/2⌉ sections, the last one first order when order is
// odd. Each second-order section carries 2·gainDB/order dB at DC and the
// first-order one gainDB/order dB. gainDB == 0 returns identity sections.
func ButterworthLowShelf(sampleRate, freqHz, gainDB float64, order int) ([]biquad.Coefficients, error) {
	return butterworthShelf(sampleRate, freqHz, gainDB, order, false)
}

// ButterworthHighShelf designs an M-th order Butterworth high-shelving filter.
//
// Parameters follow ButterworthLowShelf; the shelf gain is reached exactly at
// Nyquist and the response is 0 dB at DC.
func ButterworthHighShelf(sampleRate, freqHz, gainDB float64, order int) ([]biquad.Coefficients, error) {
	return butterworthShelf(sampleRate, freqHz, gainDB, order, true)
}

// butterworthShelf builds the Holters–Zölzer shelf
//
//	|H|² = (Ω^(2M) + (P·Kd)^(2M)) / (Ω^(2M) + Kd^(2M)),  P = g^(1/M),
//
// with the denominator corner Kd = K·g^(−1/(2M)) and the numerator corner
// P·Kd = K·g^(+1/(2M)), which puts |H(K)|² = g exactly.
func butterworthShelf(sampleRate, freqHz, gainDB float64, order int, high bool) ([]biquad.Coefficients, error) {
	if err := validateParams(sampleRate, freqHz, gainDB, order); err != nil {
		return nil, err
	}

	if isUnity(gainDB) {
		return unitySections(order), nil
	}

	logP := gainDB * ln10over20 / float64(order)
	P := math.Exp(logP)
	Kd := prewarp(sampleRate, freqHz, high) * math.Exp(-0.5*logP)
	pairs, realSigma := butterworthPoles(order)

	return finalize(lowShelfSections(Kd, P, pairs, realSigma), high)
}
