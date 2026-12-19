package signal

import (
	"fmt"
	"math"
	"math/rand"
)

// DarkVelvetPulses is the sparse form of a dark-velvet-noise sequence: one
// rectangular pulse per grid period, given by its rising edge, sign and
// width. Convolving a signal with dark velvet noise is a sum of
// len(Positions) delayed, signed copies of the signal, each filtered by a
// running sum of Widths[m] samples; there are only as many distinct running
// sums as distinct widths.
type DarkVelvetPulses struct {
	// Positions holds the sample index of each pulse's rising edge. The
	// indices are strictly increasing and the pulses do not overlap:
	// Positions[m]+Widths[m] <= Positions[m+1].
	Positions []int
	// Signs holds the sign of each pulse, exactly +1 or -1.
	Signs []float64
	// Widths holds the width of each pulse in samples, in [minWidth, maxWidth].
	Widths []int
	// Length is the length of the dense sequence in samples. Every pulse
	// lies inside it: Positions[m]+Widths[m] <= Length.
	Length int
}

// Dense renders the pulses into a zero-initialised slice of p.Length
// samples with the given pulse amplitude: out[n] = amplitude*Signs[m] for
// Positions[m] <= n < Positions[m]+Widths[m], every other sample is 0
// (eq. (11) of Fagerström et al. 2022, scaled by amplitude).
func (p DarkVelvetPulses) Dense(amplitude float64) []float64 {
	out := make([]float64, p.Length)
	for m, k := range p.Positions {
		v := amplitude * p.Signs[m]
		seg := out[k : k+p.Widths[m]]

		for n := range seg {
			seg[n] = v
		}
	}

	return out
}

// DarkVelvetNoisePulses generates the sparse form of dark velvet noise
// (DVN) as defined by Fagerström, Meyer-Kahlen, Schlecht & Välimäki, "Dark
// velvet noise", Proc. DAFx20in22, Vienna, 2022, eqs. (8)-(11):
//
//	Td   = fs / density
//	w(m) = round(r1(m)*(wmax - wmin) + wmin)        (8)
//	k(m) = round(m*Td + r2(m)*(Td - w(m)))          (9)
//	s(m) = 2*round(r3(m)) - 1                       (10)
//	h(n) = s(m) for k(m) <= n < k(m)+w(m), else 0   (11)
//
// with r1, r2, r3 uniform in [0, 1), fs the generator sample rate, density
// in pulses per second and wmin = minWidth, wmax = maxWidth in samples.
// Original velvet noise replaces each unit impulse by a rectangular pulse
// of random width; the result is lowpass (see DarkVelvetPowerSpectrum).
// Each pulse stays inside its grid period: round(m*Td) <= k(m) and
// k(m)+w(m) <= round((m+1)*Td), so pulses never overlap.
//
// Width distribution: by eq. (8) the widths minWidth+1 .. maxWidth-1 each
// have probability 1/(maxWidth-minWidth) and the two end widths half of
// that, 1/(2*(maxWidth-minWidth)); minWidth == maxWidth gives one fixed
// width.
//
// Length rule (as VelvetNoisePulses; the paper defines M pulses without
// fixing a length): the result holds one pulse for each complete grid
// period that fits into samples, floor(samples/Td) pulses. A trailing
// partial period carries no pulse and stays zero, so no pulse runs past the
// end.
//
// The random numbers come from math/rand seeded with the generator seed,
// drawn per pulse in the order r2(m) (position), r3(m) (sign), r1(m)
// (width); r1 is not drawn when minWidth == maxWidth. Equal seed, sample
// rate, parameters and length give bit-identical results. With minWidth ==
// maxWidth == 1 the result is bit-identical to VelvetNoisePulses with the
// same seed, density and length (the paper notes that w(m) == 1 reduces DVN
// to original velvet noise).
//
// density must be finite and in (0, fs]; 1 <= minWidth <= maxWidth <= Td
// (the paper's constraint that keeps a pulse inside its grid period; Td is
// allowed one ulp of roundoff, so that a density of fs/n rounded in float64
// still admits a width of n); samples must be > 0.
//
// Deviations from the paper: the random numbers are drawn in the order
// above, not r1, r2, r3, so that unit width reproduces original velvet
// noise sample for sample; the sequence length and the pulse count follow
// the length rule above; the time-varying density and width and the
// energy normalisation of the paper's §4 (eq. (13)) are not part of this
// generator.
func (g *Generator) DarkVelvetNoisePulses(density float64, minWidth, maxWidth, samples int) (DarkVelvetPulses, error) {
	td, count, err := g.velvetGrid(density, samples)
	if err != nil {
		return DarkVelvetPulses{}, err
	}

	if err := checkDarkVelvetWidths(td, minWidth, maxWidth); err != nil {
		return DarkVelvetPulses{}, err
	}

	p := DarkVelvetPulses{
		Positions: make([]int, count),
		Signs:     make([]float64, count),
		Widths:    make([]int, count),
		Length:    samples,
	}

	span := float64(maxWidth - minWidth)
	rng := rand.New(rand.NewSource(g.seed))

	for m := range count {
		r2 := rng.Float64()
		r3 := rng.Float64()

		w := minWidth
		if maxWidth > minWidth {
			w = int(math.Round(rng.Float64()*span + float64(minWidth)))
		}

		p.Widths[m] = w
		p.Positions[m] = int(math.Round(float64(m)*td + r2*(td-float64(w))))
		p.Signs[m] = 2*math.Round(r3) - 1
	}

	return p, nil
}

// DarkVelvetNoise generates dark velvet noise as a dense sequence of
// samples, each exactly 0, +amplitude or -amplitude. It is the
// sparse form of DarkVelvetNoisePulses with the same seed, parameters and
// length rendered by DarkVelvetPulses.Dense; see there for the definition
// (Fagerström et al. 2022, eqs. (8)-(11)), the length rule, the valid
// ranges and the deviations from the paper. amplitude must be finite and
// >= 0.
//
// The mean power is amplitude^2 * (minWidth+maxWidth)/2 * density/fs (see
// DarkVelvetMeanPower); the spectrum is lowpass, see
// DarkVelvetPowerSpectrum and DarkVelvetMeanPulseMagnitude.
func (g *Generator) DarkVelvetNoise(density float64, minWidth, maxWidth int, amplitude float64, samples int) ([]float64, error) {
	if err := checkDarkVelvetAmplitude(amplitude); err != nil {
		return nil, err
	}

	p, err := g.DarkVelvetNoisePulses(density, minWidth, maxWidth, samples)
	if err != nil {
		return nil, err
	}

	return p.Dense(amplitude), nil
}

// DarkVelvetMeanPower returns the expected mean power per sample of dark
// velvet noise with the given parameters (see DarkVelvetNoisePulses):
//
//	P = amplitude^2 * E[w] / Td = amplitude^2 * (minWidth+maxWidth)/2 * density/fs
//
// Each pulse contributes amplitude^2*w(m) of energy and there is one pulse
// per Td samples; E[w] = (minWidth+maxWidth)/2 because the width
// distribution of eq. (8) is symmetric. This holds over the part of the
// sequence covered by complete grid periods; the paper gives no power
// formula, this is the direct count.
func (g *Generator) DarkVelvetMeanPower(density float64, minWidth, maxWidth int, amplitude float64) (float64, error) {
	if err := checkDarkVelvetAmplitude(amplitude); err != nil {
		return 0, err
	}

	td, err := g.darkVelvetPeriod(density, minWidth, maxWidth)
	if err != nil {
		return 0, err
	}

	// The duty cycle E[w]/Td is at most 1 (up to roundoff), so multiplying it
	// in before the second amplitude factor overflows only if the result
	// does. The widths are converted separately so that their sum cannot
	// overflow int.
	duty := (float64(minWidth) + float64(maxWidth)) / 2 / td

	return amplitude * (amplitude * duty), nil
}

// DarkVelvetPowerSpectrum returns the expected power spectral density of
// dark velvet noise with amplitude 1 at the normalised angular frequency
// omega = 2*pi*f/fs (radians per sample), in power per sample, so that it
// is directly comparable with the averaged periodogram |X(omega)|^2/N:
//
//	S(omega) = E[|W_w(omega)|^2] / Td
//	         = density/fs * sum_{i=minWidth}^{maxWidth} P(w=i) * |W_i(omega)|^2
//	|W_i(omega)| = |sin(i*omega/2) / sin(omega/2)|   (|W_i(0)| = i)
//
// with P(w=i) the width distribution of eq. (8) (see DarkVelvetNoisePulses)
// and W_i the spectrum of a rectangular pulse of i samples. Original velvet
// noise is the case minWidth = maxWidth = 1: flat at density/fs. Scale by
// amplitude^2 for other amplitudes.
//
// This formula is not in Fagerström et al. 2022, which gives the mean pulse
// magnitude of eq. (12) instead (DarkVelvetMeanPulseMagnitude). It follows
// from eqs. (8)-(11): the signs are independent of each other, of the
// positions and of the widths and have zero mean, so all cross terms
// between pulses vanish in expectation and the pulse powers add. It does
// not depend on the position distribution. Eq. (12) averages magnitudes
// rather than powers, so 20*log10 of it lies below 10*log10(S*Td) by up to
// about 2 dB, varying slowly with frequency.
func (g *Generator) DarkVelvetPowerSpectrum(density float64, minWidth, maxWidth int, omega float64) (float64, error) {
	td, err := g.darkVelvetPeriod(density, minWidth, maxWidth)
	if err != nil {
		return 0, err
	}

	if math.IsNaN(omega) || math.IsInf(omega, 0) {
		return 0, fmt.Errorf("dark velvet noise frequency must be finite: %f", omega)
	}

	sum := 0.0

	// Counting j rather than w keeps the loop finite for maxWidth ==
	// math.MaxInt (minWidth >= 1, so the span cannot overflow).
	for j := range maxWidth - minWidth + 1 {
		w := minWidth + j
		a := rectPulseMagnitude(w, omega)
		sum += darkVelvetWidthProb(minWidth, maxWidth, w) * a * a
	}

	return sum / td, nil
}

// DarkVelvetMeanPulseMagnitude returns the mean magnitude spectrum of the
// rectangular pulses of dark velvet noise, eq. (12) of Fagerström et al.
// 2022, at the normalised angular frequency omega = 2*pi*f/fs (radians per
// sample):
//
//	|H(omega)| = sum_{i=minWidth}^{maxWidth} P(w=i) * |W_i(omega)|
//	|W_i(omega)| = |sin(i*omega/2) / sin(omega/2)|   (|W_i(0)| = i)
//
// The paper uses it as the spectral shape of the sequence (its Fig. 3b: a
// roll-off of about 6 dB per octave for widths 1..Td); it does not depend
// on the density. It is relative to original velvet noise of the same
// density: the DVN-to-OVN power ratio is approximately |H(omega)|^2. For
// the exact expected power spectrum use DarkVelvetPowerSpectrum.
//
// Deviation from the paper: eq. (12) weights every width equally,
// 1/(wmax-wmin+1), while the widths that eq. (8) actually draws have half
// weight at both ends (see DarkVelvetNoisePulses). P(w=i) here is the
// distribution of eq. (8), so the curve matches the generated sequence;
// the difference to equal weights is below 0.7 dB for widths 1..24.
//
// It requires 1 <= minWidth <= maxWidth and a finite omega.
func DarkVelvetMeanPulseMagnitude(minWidth, maxWidth int, omega float64) (float64, error) {
	if minWidth < 1 || minWidth > maxWidth {
		return 0, fmt.Errorf("dark velvet noise widths must satisfy 1 <= min width <= max width: %d, %d", minWidth, maxWidth)
	}

	if math.IsNaN(omega) || math.IsInf(omega, 0) {
		return 0, fmt.Errorf("dark velvet noise frequency must be finite: %f", omega)
	}

	sum := 0.0

	for j := range maxWidth - minWidth + 1 {
		w := minWidth + j
		sum += darkVelvetWidthProb(minWidth, maxWidth, w) * rectPulseMagnitude(w, omega)
	}

	return sum, nil
}

// darkVelvetWidthProb returns the probability of width w, minWidth <= w <=
// maxWidth, drawn by eq. (8), w = round(r*(maxWidth-minWidth) + minWidth)
// with r uniform in [0, 1): 1/span for inner widths, 1/(2*span) for the
// two end widths, span = maxWidth-minWidth; a single width has probability 1.
func darkVelvetWidthProb(minWidth, maxWidth, w int) float64 {
	if minWidth == maxWidth {
		return 1
	}

	p := 1 / float64(maxWidth-minWidth)
	if w == minWidth || w == maxWidth {
		p /= 2
	}

	return p
}

// rectPulseMagnitude returns |sum_{n=0}^{width-1} e^{-i*omega*n}| =
// |sin(width*omega/2) / sin(omega/2)|, with the limit width at multiples
// of 2*pi.
func rectPulseMagnitude(width int, omega float64) float64 {
	// x is the half angle reduced to [-pi/2, pi/2], so sin(x) == 0 only at x == 0.
	x := math.Remainder(omega, 2*math.Pi) / 2
	w := float64(width)

	// sin(w*x)/sin(x) = w * (1 - (w^2-1)*x^2/6 + O((w*x)^4)), so for
	// |w*x| < 1e-8 the relative error of returning w is below 2e-17, under
	// half an ulp. This also covers x == 0 and a subnormal x, where the
	// quotient would lose precision. A small sin(x) alone is not enough: a
	// wide pulse has its first null at x = pi/w.
	if math.Abs(w*x) < 1e-8 {
		return w
	}

	return math.Abs(math.Sin(w*x) / math.Sin(x))
}

// darkVelvetPeriod validates sample rate, density and widths and returns
// the grid period Td.
func (g *Generator) darkVelvetPeriod(density float64, minWidth, maxWidth int) (float64, error) {
	// One sample is enough to validate the sample rate and the density.
	td, _, err := g.velvetGrid(density, 1)
	if err != nil {
		return 0, err
	}

	if err := checkDarkVelvetWidths(td, minWidth, maxWidth); err != nil {
		return 0, err
	}

	return td, nil
}

// checkDarkVelvetWidths requires 1 <= minWidth <= maxWidth <= Td, with one
// ulp of tolerance on Td. A density given as fs/n for an integer n is
// itself rounded, and Td = fs/density can then come out an ulp below n
// (fs = 48000, n = 31: Td = 30.999999999999996), although the grid holds
// n-sample periods. Neither of velvetGrid's two exact-fit comparisons
// covers every such case (n = 79 at fs = 48000 fails both), one ulp does.
// A width n that exceeds Td by an ulp still fits: m*Td + r2*(Td-n) then
// lies within m*n*2^-51 of m*n, far less than 0.5 for any length that fits
// in memory, so the pulse positions round to multiples of n and the last
// pulse ends at the last counted period boundary.
func checkDarkVelvetWidths(td float64, minWidth, maxWidth int) error {
	if minWidth < 1 || minWidth > maxWidth || float64(maxWidth) > math.Nextafter(td, math.Inf(1)) {
		return fmt.Errorf("dark velvet noise widths must satisfy 1 <= min width <= max width <= Td = %f: %d, %d",
			td, minWidth, maxWidth)
	}

	return nil
}

func checkDarkVelvetAmplitude(amplitude float64) error {
	if math.IsNaN(amplitude) || math.IsInf(amplitude, 0) || amplitude < 0 {
		return fmt.Errorf("dark velvet noise amplitude must be finite and >= 0: %f", amplitude)
	}

	return nil
}
