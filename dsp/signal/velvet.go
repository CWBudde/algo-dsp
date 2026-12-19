package signal

import (
	"fmt"
	"math"
	"math/rand"
)

// VelvetPulses is the sparse form of an original velvet-noise sequence: the
// positions and signs of its non-zero samples. Convolving a signal with
// velvet noise is a sum of len(Positions) delayed copies of that signal,
// each multiplied by its sign, which is why the sparse form is the useful
// one for filtering.
type VelvetPulses struct {
	// Positions holds the sample index of each pulse. The indices are
	// strictly increasing and lie in [0, Length).
	Positions []int
	// Signs holds the sign of each pulse, exactly +1 or -1, with
	// len(Signs) == len(Positions).
	Signs []float64
	// Length is the length of the dense sequence in samples.
	Length int
}

// Dense scatters the pulses into a zero-initialised slice of p.Length
// samples with the given pulse amplitude: out[Positions[m]] =
// amplitude*Signs[m], every other sample is 0.
func (p VelvetPulses) Dense(amplitude float64) []float64 {
	out := make([]float64, p.Length)
	for m, k := range p.Positions {
		out[k] = amplitude * p.Signs[m]
	}

	return out
}

// VelvetNoisePulses generates the sparse form of original velvet noise
// (Karjalainen & Järveläinen 2007), as defined by Välimäki,
// Holm-Rasmussen, Alary & Lehtonen, "Late reverberation synthesis using
// filtered velvet noise", Applied Sciences 7(5), 2017, eqs. (1)-(3):
//
//	Td   = fs / density
//	k(m) = round(m*Td + r1(m)*(Td - 1))
//	s(m) = 2*round(r2(m)) - 1
//
// with r1, r2 uniform in [0, 1), fs the generator sample rate and density
// in pulses per second. Td need not be an integer. Every grid period
// [m*Td, (m+1)*Td) holds exactly one pulse, so pulses never coincide.
//
// Length rule (the paper defines an open-ended sequence): the result holds
// one pulse for each complete grid period that fits into samples, that is
// floor(samples/Td) pulses. A trailing partial period carries no pulse and
// stays zero; a sequence shorter than Td has no pulse at all.
//
// The random numbers come from math/rand seeded with the generator seed,
// drawn in the order r1(0), r2(0), r1(1), r2(1), ...; equal seed, sample
// rate, density and length give bit-identical results.
//
// density must be finite and in (0, fs]; density == fs gives Td = 1, a pulse
// on every sample. samples must be > 0.
func (g *Generator) VelvetNoisePulses(density float64, samples int) (VelvetPulses, error) {
	td, count, err := g.velvetGrid(density, samples)
	if err != nil {
		return VelvetPulses{}, err
	}

	p := VelvetPulses{
		Positions: make([]int, count),
		Signs:     make([]float64, count),
		Length:    samples,
	}

	rng := rand.New(rand.NewSource(g.seed))
	for m := range count {
		r1 := rng.Float64()
		r2 := rng.Float64()

		p.Positions[m] = int(math.Round(float64(m)*td + r1*(td-1)))
		p.Signs[m] = 2*math.Round(r2) - 1
	}

	return p, nil
}

// VelvetNoise generates original velvet noise as a dense sequence of samples
// values, each exactly 0, +amplitude or -amplitude. It is the sparse form of
// VelvetNoisePulses with the same seed, density and length scattered into
// zeros; see there for the definition (Välimäki et al. 2017), the length
// rule and the valid ranges. amplitude must be finite and >= 0.
//
// The mean power is amplitude^2 * density / fs; the spectrum is flat because
// the signs are independent and zero-mean.
func (g *Generator) VelvetNoise(density, amplitude float64, samples int) ([]float64, error) {
	if math.IsNaN(amplitude) || math.IsInf(amplitude, 0) || amplitude < 0 {
		return nil, fmt.Errorf("velvet noise amplitude must be finite and >= 0: %f", amplitude)
	}

	p, err := g.VelvetNoisePulses(density, samples)
	if err != nil {
		return nil, err
	}

	return p.Dense(amplitude), nil
}

// velvetGrid validates the parameters and returns the grid period Td and
// the number of complete grid periods in samples.
func (g *Generator) velvetGrid(density float64, samples int) (float64, int, error) {
	fs := g.cfg.SampleRate
	if math.IsNaN(fs) || math.IsInf(fs, 0) || fs <= 0 {
		return 0, 0, fmt.Errorf("velvet noise sample rate must be finite and > 0: %f", fs)
	}

	if math.IsNaN(density) || math.IsInf(density, 0) || density <= 0 || density > fs {
		return 0, 0, fmt.Errorf("velvet noise density must be finite and in (0, %f]: %f", fs, density)
	}

	if samples <= 0 {
		return 0, 0, fmt.Errorf("velvet noise samples must be > 0: %d", samples)
	}

	td := fs / density

	// floor(samples/Td), corrected for roundoff. n periods fit if
	// n*Td <= samples or, equivalently, n*fs <= samples*density. Either
	// float64 comparison alone can miss an exact fit: the first if Td was
	// rounded up, the second if density was itself rounded, as in fs/49.
	// Accepting both overshoots samples by a few ulp at most, which cannot
	// push a rounded pulse position out of range.
	length := float64(samples)
	total := length * density
	fits := func(n int) bool {
		return float64(n)*td <= length ||
			(!math.IsInf(total, 0) && float64(n)*fs <= total)
	}

	count := int(math.Floor(length / td))
	for count > 0 && !fits(count) {
		count--
	}

	for fits(count + 1) {
		count++
	}

	return td, count, nil
}
