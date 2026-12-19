package restoration

import (
	"fmt"
	"math"
)

// Minimum-statistics noise PSD tracking after
//
//	R. Martin, "Noise power spectral density estimation based on optimal
//	smoothing and minimum statistics", IEEE Trans. Speech Audio Process.
//	9(5), pp. 504–512, July 2001.
//
// Equation, table and figure numbers in the comments below refer to that paper.
// The paper states its constants for fs = 8 kHz and a hop of R = 128 samples
// (16 ms, Sec. II-A, Sec. VI). Per-frame recursion constants are converted to
// other hops so that their time constants in seconds stay the same; window
// lengths are given in seconds and converted to frames. The cap 0.3 of α_min
// is the exception and stays 0.3 at every hop (see MinSmoothing).

const (
	// minStatRefHop is the hop of the paper, R/fs = 128/8000 s (Sec. II-A).
	minStatRefHop = 0.016
	// minStatWindow is D·R/fs = 96·16 ms, the search window of Sec. VI
	// (U = 8 subwindows of V = 12 frames).
	minStatWindow = 1.536
	// minStatSubwindows is U of Sec. VI.
	minStatSubwindows = 8
	// minStatAlphaMax is α_max of Sec. III-B at the reference hop.
	minStatAlphaMax = 0.96
	// minStatAlphaC is the recursion weight of (10) at the reference hop.
	minStatAlphaC = 0.7
	// minStatAlphaCFloor is the lower limit of α̃_c in (10).
	minStatAlphaCFloor = 0.7
	// minStatBetaMax is the upper limit of β = α̂² below (22), reference hop.
	minStatBetaMax = 0.8
	// minStatQInvMax limits 1/Q_eq to 0.5 (Q_eq ≥ 2) below (23).
	minStatQInvMax = 0.5
	// minStatAv is a_v of B_c below (23).
	minStatAv = 2.12
	// minStatStaleNoiseRatio is not from the paper. (23) normalises var{P}
	// by σ̂⁴_N(λ−1). After the noise floor has risen, σ̂²_N(λ−1) keeps the old
	// level for about one search window, so 1/Q_eq sits at its limit 0.5 in
	// every frame, B_min = D and B_c is at its maximum. Every stored minimum
	// is then overcompensated, and the first frame after the last old minimum
	// has left the window reads far too high. (23) therefore uses
	// max(σ̂²_N(λ−1), P̄/4) with the first moment P̄ of (20). In stationary
	// noise P̄ ≈ σ̂²_N and the bound is rarely active: the stationary means of
	// the package tests move by less than 0.1 %.
	//
	// Measured with white noise, 50 % overlap, hops of 8 to 64 ms, a +20 dB
	// step or silence followed by noise: the largest single-bin estimate
	// after the step is 2.5–6.5× the new level, against 21–94× without the
	// bound. The ratio trades this against the rise: the overcompensation
	// also lifted the first steps after a rise, and with 4 a +10 dB step at
	// 16 ms reads 0.68 of the new level at D+2V frames, against 0.72 without
	// the bound; with 2 it reads 0.58.
	minStatStaleNoiseRatio = 4
	// minStatMinSmoothingMax is the largest α_min of Sec. III-B and (12), at
	// every hop.
	minStatMinSmoothingMax = 0.3
	// minStatFloor keeps the divisions by σ̂²_N in (11) and (23) finite for
	// silent bins. It also sets the lower end of the scale invariance: noise
	// below it is not tracked in proportion (P² of (21) turns subnormal
	// below ~1.5e-154 as well).
	minStatFloor = 1e-150
)

// minStatTableD, minStatTableM and minStatTableH are Table III (Appendix II):
// M(D) and H(D) of (15)–(17).
var (
	minStatTableD = [...]float64{1, 2, 5, 8, 10, 15, 20, 30, 40, 60, 80, 120, 140, 160}
	minStatTableM = [...]float64{0, 0.26, 0.48, 0.58, 0.61, 0.668, 0.705, 0.762, 0.8, 0.841, 0.865, 0.89, 0.9, 0.91}
	minStatTableH = [...]float64{0, 0.15, 0.48, 0.78, 0.98, 1.55, 2.0, 2.3, 2.52, 2.9, 3.25, 4.0, 4.1, 4.1}
)

// MinimumStatisticsConfig configures [NewMinimumStatistics]. Zero optional
// fields select the values of the paper.
type MinimumStatisticsConfig struct {
	// Bins is the number of power values per frame, for example FFTSize/2+1.
	Bins int
	// HopSeconds is the frame advance R/fs in seconds. It converts the
	// paper's per-frame constants (stated for 16 ms) and window lengths.
	HopSeconds float64
	// WindowSeconds is the length D·R/fs of the minimum search window. Zero
	// selects 1.536 s (D = 96 at 16 ms, Martin 2001 Sec. VI). It must exceed
	// the longest stretch without a noise-only pause.
	WindowSeconds float64
	// Subwindows is U, the number of subwindows the search window is split
	// into (Sec. VI). Zero selects 8. Each subwindow must hold at least three
	// frames, V = round(WindowSeconds/(Subwindows·HopSeconds)) ≥ 3: Fig. 5
	// updates the estimate only in the inner frames of a subwindow.
	Subwindows int
	// MinSmoothing is the lower limit α_min of the smoothing parameter
	// (Sec. III-B, (12)), in (0, 0.3]. Zero selects 0.3, the paper's choice
	// for an overall SNR of 20.8 dB or less at its 16 ms hop.
	// [MinSmoothingForSNR] computes (12) for a known SNR.
	//
	// The paper gives one configuration (16 ms); that the cap 0.3 does not
	// depend on the hop is this implementation's choice. The cap limits the
	// variance of P per frame and thus of the bias compensation (Sec. III-B),
	// a per-frame property, whereas (12) already carries the hop as a time
	// constant. A cap converted like the time constants, 0.3^(hop/16 ms),
	// measured with a +10 dB step of exponential periodograms: 70 % of the new
	// floor after ~3.2 s at a 32 ms hop and ~10–11 s at 64 ms (90 % not within
	// 20 s), against ~1.6–1.7 s with the cap 0.3 at both hops, which also
	// reads 1–5 % closer to the stationary level there.
	//
	// The limit also keeps the tracker able to follow a rising noise floor.
	// After a rise, (11) drives α̂ towards zero, and with it β = α̂² of
	// (20)–(22): the variance estimate collapses, the bias compensation (15)
	// falls to 1 although P is then an unsmoothed periodogram, and the
	// estimate drops far below the floor. Measured at a 16 ms hop with a
	// +10 dB step of white noise: limits of 0.2 and above follow the step
	// within the search window, 0.1 needs about 5 s, 0.05 about 10 s, and
	// 0.01 has reached half the new level after 29 s.
	MinSmoothing float64
}

// MinimumStatistics tracks the noise power spectral density of a stream of
// short-time power spectra without a speech/noise detector, by bias-compensated
// minimum tracking of an optimally smoothed periodogram (Martin 2001).
//
// Input per frame is one periodogram |Y(λ,k)|² per bin; the estimate σ̂²_N(λ,k)
// is in the same units. The bias compensation assumes the paper's model:
// periodogram bins that are exponentially distributed, which holds for
// k ∉ {0, L/2} of a windowed FFT (Sec. II-A); DC and Nyquist bins are tracked
// but come out biased low. The estimate settles once the first search window
// (WindowSeconds) has passed; before that it is the bias-compensated minimum
// of the frames seen so far. Scaling the input scales the estimate by the same
// factor while the noise PSD lies between about 1e-150 and the largest
// accepted power (~1.3e154); below that range the estimate is not
// proportional to the input.
//
// A rising noise floor is followed after about one search window. Deviation
// from the paper: the normaliser of (23) is bounded from below, which keeps
// the first estimate after that window from reading many times too high (see
// minStatStaleNoiseRatio); single bins can still read up to about 6.5× the new
// level in that frame.
//
// Martin 2001, Table I, reports an average error of about 1 % for stationary
// white noise; this implementation measures 2–8 % low in the package tests,
// within the stated accuracy of the closed-form bias (15) (Sec. IV-A).
//
// Update is allocation-free. One caller owns a tracker.
type MinimumStatistics struct {
	bins   int
	frames int64

	d, v, u        int
	md, hd, mv, hv float64 // Table III at D and at V
	alphaMax       float64
	alphaCWeight   float64
	alphaMin       float64
	betaMax        float64
	alphaC         float64 // α_c(λ−1) of (10)
	subwc, ring    int     // subwindow counter of Fig. 5, next stored slot
	p, pBar, p2Bar []float64
	noise          []float64 // σ̂²_N(λ−1,k), then σ̂²_N(λ,k)
	actmin, actSub []float64
	pminU          []float64
	bmin, bminSub  []float64 // per-frame scratch
	kMod, lminFlag []bool
	stored         []float64 // U stored subwindow minima per bin, slot-major
	initialised    bool
}

// NewMinimumStatistics validates cfg and allocates all state.
func NewMinimumStatistics(cfg MinimumStatisticsConfig) (*MinimumStatistics, error) {
	window := cfg.WindowSeconds
	if window == 0 {
		window = minStatWindow
	}

	u := cfg.Subwindows
	if u == 0 {
		u = minStatSubwindows
	}

	if cfg.Bins < 1 || cfg.Bins > 1<<20 || !finite(cfg.HopSeconds) || cfg.HopSeconds <= 0 ||
		!finite(window) || window <= 0 || u < 1 || u > 256 || !finite(cfg.MinSmoothing) || cfg.MinSmoothing < 0 {
		return nil, fmt.Errorf("restoration.minstat: invalid configuration")
	}

	scale := cfg.HopSeconds / minStatRefHop

	alphaMin := cfg.MinSmoothing
	if alphaMin == 0 {
		alphaMin = minStatMinSmoothingMax
	} else if alphaMin > minStatMinSmoothingMax {
		return nil, fmt.Errorf("restoration.minstat: MinSmoothing %g above %g", alphaMin, minStatMinSmoothingMax)
	}

	// Sec. VI: D = U·V frames. V is rounded so that D is closest to the
	// requested window. Fig. 5 assigns σ̂²_N only in frames with
	// 1 < subwc < V, so V ≥ 3 is needed for the estimate to move at all
	// (and for a subwindow to have an inner frame that can hold a local
	// minimum, Sec. VI).
	// The count is checked before the int conversion, whose result for a
	// float64 beyond the int range depends on the architecture.
	perSubwindow := math.Round(window / cfg.HopSeconds / float64(u))
	if perSubwindow < 3 || perSubwindow > 1<<16 {
		return nil, fmt.Errorf("restoration.minstat: search window gives %g frames per subwindow, need 3 to 65536", perSubwindow)
	}

	v := int(perSubwindow)
	d := u * v
	n := cfg.Bins

	m := &MinimumStatistics{
		bins: n, d: d, v: v, u: u,
		// Constant time constants: a per-frame factor a at the reference
		// hop becomes a^(hop/16 ms).
		alphaMax:     math.Pow(minStatAlphaMax, scale),
		alphaCWeight: math.Pow(minStatAlphaC, scale),
		betaMax:      math.Pow(minStatBetaMax, scale),
		alphaMin:     alphaMin,
		p:            make([]float64, n), pBar: make([]float64, n), p2Bar: make([]float64, n),
		noise:  make([]float64, n),
		actmin: make([]float64, n), actSub: make([]float64, n), pminU: make([]float64, n),
		bmin: make([]float64, n), bminSub: make([]float64, n),
		kMod: make([]bool, n), lminFlag: make([]bool, n),
		stored: make([]float64, u*n),
	}
	m.md, m.hd = minStatTable(float64(d))
	m.mv, m.hv = minStatTable(float64(v))

	return m, nil
}

// MinSmoothingForSNR returns α_min of (12), min(0.3, SNR^(−R/(0.064·fs))),
// for an overall SNR in dB (taken as a power ratio) and a hop R/fs in seconds.
// The hop enters through (12) only: the cap 0.3 is the same at every hop
// (this implementation's choice, see [MinimumStatisticsConfig].MinSmoothing).
// It returns 0, which selects the cap in
// [MinimumStatisticsConfig], for nonfinite arguments or a nonpositive hop.
func MinSmoothingForSNR(snrDB, hopSeconds float64) float64 {
	if !finite(snrDB) || !finite(hopSeconds) || hopSeconds <= 0 {
		return 0
	}

	return math.Min(minStatMinSmoothingMax, math.Pow(10, -snrDB/10*hopSeconds/0.064))
}

// Frames returns the number of accepted frames.
func (m *MinimumStatistics) Frames() int64 {
	if m == nil {
		return 0
	}

	return m.frames
}

// NoiseInto copies the current noise PSD estimate σ̂²_N(λ,k) into dst, which
// must hold Bins values. It fails before the first frame.
func (m *MinimumStatistics) NoiseInto(dst []float64) error {
	if m == nil || len(dst) != m.bins || m.frames == 0 {
		return fmt.Errorf("restoration.minstat: invalid destination or no frame yet")
	}

	copy(dst, m.noise)

	return nil
}

// Update consumes one periodogram |Y(λ,k)|². Every bin must be finite,
// nonnegative and have a finite square; a rejected frame changes no state.
func (m *MinimumStatistics) Update(power []float64) error {
	if m == nil || len(power) != m.bins {
		return fmt.Errorf("restoration.minstat: invalid frame length")
	}

	for _, y := range power {
		if !finite(y) || y < 0 || !finite(y*y) {
			return fmt.Errorf("restoration.minstat: invalid power")
		}
	}

	if !m.initialised {
		m.start(power)
	}

	m.frames++

	// Pass 1: smoothing (4), (9)–(11), variance (20)–(23), bias (15), (16).
	sumP, sumY := 0.0, 0.0
	for k, y := range power {
		sumP += m.p[k]
		sumY += y
	}

	// (9): soft comparison of the previous smoothed PSD with the periodogram,
	// both summed over frequency. Deviation: a frame of zeros against a
	// nonzero P counts as an unbounded tracking error (α̃_c = 0).
	alphaTilde := 1.0

	if sumY > 0 {
		r := sumP/sumY - 1
		alphaTilde = 1 / (1 + r*r)
	} else if sumP > 0 {
		alphaTilde = 0
	}

	// (10), with the weight 0.7 rescaled to the hop.
	m.alphaC = m.alphaCWeight*m.alphaC + (1-m.alphaCWeight)*math.Max(alphaTilde, minStatAlphaCFloor)

	qSum := 0.0

	for k, y := range power {
		noise := math.Max(m.noise[k], minStatFloor) // σ̂²_N(λ−1,k)

		// (11): α̂ = α_max·α_c / (1 + (P(λ−1)/σ̂²_N(λ−1) − 1)²), then the
		// lower limit α_min of Sec. III-B.
		g := m.p[k]/noise - 1
		alpha := math.Max(m.alphaMax*m.alphaC/(1+g*g), m.alphaMin)

		// (4).
		p := alpha*m.p[k] + (1-alpha)*y
		m.p[k] = p

		// (20)–(22) with β = α̂², limited to 0.8 (rescaled to the hop).
		beta := math.Min(alpha*alpha, m.betaMax)
		m.pBar[k] = beta*m.pBar[k] + (1-beta)*p
		m.p2Bar[k] = beta*m.p2Bar[k] + (1-beta)*p*p
		variance := math.Max(m.p2Bar[k]-m.pBar[k]*m.pBar[k], 0)

		// (23): 1/Q_eq ≈ var/(2σ̂⁴_N(λ−1)), limited to 0.5. Dividing by σ̂²_N
		// twice avoids the overflow of σ̂⁴_N for σ̂²_N above ~1e154.
		// Deviation: σ̂²_N(λ−1) is replaced by P̄/4 while it lies below that
		// (see minStatStaleNoiseRatio).
		norm := math.Max(noise, m.pBar[k]/minStatStaleNoiseRatio)
		qInv := math.Min(variance/norm/norm/2, minStatQInvMax)
		qSum += qInv

		q := math.Inf(1)
		if qInv > 0 {
			q = 1 / qInv
		}

		// (15) with (16), for the window D and for a subwindow V (Sec. VI).
		m.bmin[k] = minStatBias(float64(m.d), m.md, m.hd, q)
		m.bminSub[k] = minStatBias(float64(m.v), m.mv, m.hv, q)
	}

	// B_c = 1 + a_v·sqrt(mean 1/Q_eq), below (23); Fig. 5 averages over bins.
	qMean := qSum / float64(m.bins)
	bc := 1 + minStatAv*math.Sqrt(qMean)

	// Pass 2: minimum search of Fig. 5.
	for k := range power {
		m.kMod[k] = false

		if biased := m.p[k] * m.bmin[k] * bc; biased < m.actmin[k] {
			m.actmin[k] = biased
			m.actSub[k] = m.p[k] * m.bminSub[k] * bc
			m.kMod[k] = true
		}
	}

	if m.subwc == m.v {
		m.endSubwindow(noiseSlopeMax(qMean))

		return nil
	}

	if m.subwc > 1 {
		for k := range power {
			if m.kMod[k] {
				m.lminFlag[k] = true
			}

			// Fig. 5: σ̂²_N = min(actmin_sub, P_min_u); P_min_u = σ̂²_N.
			m.noise[k] = math.Min(m.actSub[k], m.pminU[k])
			m.pminU[k] = m.noise[k]
		}
	}

	m.subwc++

	return nil
}

// endSubwindow is the "subwc == V" branch of Fig. 5. Fig. 5 assigns no new
// σ̂²_N in this branch and in the first frame of a subwindow; the previous
// estimate is kept there.
func (m *MinimumStatistics) endSubwindow(slope float64) {
	slot := m.ring * m.bins
	m.ring = (m.ring + 1) % m.u

	for k := range m.bins {
		// A minimum in the last frame of a subwindow is not local.
		if m.kMod[k] {
			m.lminFlag[k] = false
		}

		// Store actmin; P_min_u is the minimum of the last U stored values.
		m.stored[slot+k] = m.actmin[k]

		pmin := math.MaxFloat64
		for j := range m.u {
			pmin = math.Min(pmin, m.stored[j*m.bins+k])
		}

		m.pminU[k] = pmin

		// A local minimum above P_min_u but within noise_slope_max of it
		// replaces all stored minima: fast tracking of a rising floor.
		if m.lminFlag[k] && m.actSub[k] < slope*pmin && m.actSub[k] > pmin {
			m.pminU[k] = m.actSub[k]
			for j := range m.u {
				m.stored[j*m.bins+k] = m.actSub[k]
			}
		}

		m.lminFlag[k] = false
		m.actmin[k] = math.MaxFloat64
		m.actSub[k] = math.MaxFloat64
	}

	m.subwc = 1
}

// start sets the state before the first frame. The paper gives the start
// values of subwc (= V) and actmin (a preset maximum) only (Sec. VI); the
// other recursions start from the first periodogram, so that P(λ−1)/σ̂²_N(λ−1)
// = 1, and α_c(−1) = 1. Stored minima and P_min_u start at the maximum too.
func (m *MinimumStatistics) start(power []float64) {
	for k, y := range power {
		m.p[k], m.pBar[k], m.p2Bar[k], m.noise[k] = y, y, y*y, y
		m.actmin[k], m.actSub[k], m.pminU[k] = math.MaxFloat64, math.MaxFloat64, math.MaxFloat64
	}

	for i := range m.stored {
		m.stored[i] = math.MaxFloat64
	}

	m.alphaC = 1
	m.subwc = m.v
	m.initialised = true
}

// noiseSlopeMax is the search range for local minima of Fig. 5 as a function
// of the mean 1/Q_eq: 8, 4, 2 or 1.2 (Sec. VI: within 0.8 to 9 dB).
func noiseSlopeMax(qMean float64) float64 {
	switch {
	case qMean < 0.03:
		return 8
	case qMean < 0.05:
		return 4
	case qMean < 0.06:
		return 2
	default:
		return 1.2
	}
}

// minStatTable interpolates M(D) and H(D) of Table III linearly in D
// (Appendix II). Deviation: the table ends at D = 160; longer windows use the
// values at 160 (both columns are flat there, Fig. 3).
func minStatTable(d float64) (float64, float64) {
	last := len(minStatTableD) - 1
	if d >= minStatTableD[last] {
		return minStatTableM[last], minStatTableH[last]
	}

	if d <= minStatTableD[0] {
		return minStatTableM[0], minStatTableH[0]
	}

	i := 1
	for minStatTableD[i] < d {
		i++
	}

	t := (d - minStatTableD[i-1]) / (minStatTableD[i] - minStatTableD[i-1])

	return minStatTableM[i-1] + t*(minStatTableM[i]-minStatTableM[i-1]),
		minStatTableH[i-1] + t*(minStatTableH[i]-minStatTableH[i-1])
}

// minStatBias is B_min(D, Q_eq) of (15) with Q̃_eq of (16):
// 1 + (D−1)·(2/Q̃_eq)·Γ(1 + 2/Q_eq)^H(D), Q̃_eq = (Q_eq − 2M(D))/(1 − M(D)).
// Q_eq ≥ 2 (limit below (23)) keeps Q̃_eq ≥ 2.
func minStatBias(d, md, hd, q float64) float64 {
	if math.IsInf(q, 1) {
		return 1
	}

	qTilde := (q - 2*md) / (1 - md)

	return 1 + (d-1)*2/qTilde*math.Pow(math.Gamma(1+2/q), hd)
}
