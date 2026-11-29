package band

import (
	"math"
	"testing"

	"github.com/cwbudde/algo-dsp/internal/ellipticmath"
)

func TestEllipticComplementMatchesDegreeEquation(t *testing.T) {
	for _, n := range []int{1, 2, 3, 4, 7, 12} {
		for _, k1 := range []float64{1e-7, 1e-3, 0.05, 0.3, 0.7} {
			k := ellipticmath.EllipDeg(n, k1, ellipticTol)

			want := math.Sqrt((1 - k) * (1 + k))
			if want < 1e-6 {
				continue // k rounds towards 1; sqrt(1 − k²) has no digits left
			}

			if got := ellipticComplement(n, k1); !relEqual(got, want, 1e-6) {
				t.Errorf("N=%d k1=%g: k' = %.12g, want %.12g", n, k1, got, want)
			}
		}
	}
}

// High-order elliptic designs whose ripples are a large fraction of the gain
// would need a transition band narrower than double precision can hold. The
// ripples are reduced until k' >= MinEllipticModulus, so every such design
// succeeds and still hits GainDB at f0.
func TestDesignPeakEllipticSelectivityLimit(t *testing.T) {
	for _, order := range []int{12, 16, 24, 32} {
		for _, gain := range []float64{0.001, 0.01, 1, 12} {
			for _, sr := range []float64{48000, 384000} {
				s := PeakSpec{
					SampleRate: sr, FreqHz: 31.5, GainDB: gain, Width: Width{Q: 30},
					Family: FamilyElliptic, Order: order, PlateauRippleDB: 1, FloorRippleDB: 1,
				}
				sections := mustDesign(t, s)

				if got := cascadeMagnitude(sections, 31.5, sr); !relEqual(got, db2Lin(gain), coefficientTol(sections, 31.5, sr)) {
					t.Errorf("N=%d %g dB sr=%g: |H(f0)| = %.12g dB", order, gain, sr, 20*math.Log10(got))
				}

				p, err := resolvePeak(s)
				if err != nil {
					t.Fatal(err)
				}

				limited := limitEllipticSelectivity(p)
				kp := ellipticComplement(order, ellipticK1(limited))
				reduced := limited.plateauDB < p.plateauDB

				if kp < MinEllipticModulus*(1-1e-9) || (reduced && kp > 1.01*MinEllipticModulus) {
					t.Errorf("N=%d %g dB: k' = %g after limiting", order, gain, kp)
				}

				if limited.plateauDB > p.plateauDB || limited.floorDB > p.floorDB ||
					!relEqual(limited.plateauDB/p.plateauDB, limited.floorDB/p.floorDB, 1e-12) {
					t.Errorf("N=%d %g dB: ripples %g/%g not scaled in common from %g/%g",
						order, gain, limited.plateauDB, limited.floorDB, p.plateauDB, p.floorDB)
				}
			}
		}
	}
}

// Sweep of the parameter space every caller can reach: no family may fail
// for any finite gain, order, Q or centre frequency.
func TestDesignPeakNeverFailsForValidSpecs(t *testing.T) {
	for _, family := range allFamilies {
		for _, sr := range []float64{44100, 384000} {
			for _, f0 := range []float64{20, 1000, 0.45 * sr} {
				for _, q := range []float64{0.3, 5, 100} {
					for n := 1; n <= MaxOrder; n += 3 {
						for _, g := range []float64{-48, -3, -0.001, 0.001, 0.1, 12} {
							s := PeakSpec{SampleRate: sr, FreqHz: f0, GainDB: g, Width: Width{Q: q}, Family: family, Order: n}
							if _, err := DesignPeak(s); err != nil {
								t.Errorf("%s sr=%g f0=%g Q=%g N=%d %g dB: %v", family, sr, f0, q, n, g, err)
							}
						}
					}
				}
			}
		}
	}
}

// Low centre frequencies at high sample rates and narrow bands put the
// poles within ~1e-5 of z = 1, where a numerically factored quartic loses
// most of its digits. The closed-form roots must hold the gain at f0 and at
// the endpoints for every family up to N = 32, to within what the stored
// direct-form coefficients can represent (coefficientTol, 1e-9 wherever that
// is achievable at all).
func TestDesignPeakLowFrequencyAndNarrowBands(t *testing.T) {
	for _, sr := range []float64{48000, 96000, 192000, 384000} {
		for _, q := range []float64{0.7, 30} {
			for _, family := range allFamilies {
				for _, order := range []int{1, 2, 3, 7, 12, 16, 23, 32} {
					for _, gain := range []float64{-48, -3, -0.01, 0.01, 3, 48} {
						s := PeakSpec{
							SampleRate: sr, FreqHz: 31.5, GainDB: gain,
							Width: Width{Q: q}, Family: family, Order: order,
						}
						sections := mustDesign(t, s)

						if got := cascadeMagnitude(sections, 31.5, sr); !relEqual(got, db2Lin(gain), coefficientTol(sections, 31.5, sr)) {
							t.Errorf("sr=%g Q=%g %s N=%d %+g dB: |H(f0)| off by %.3g dB",
								sr, q, family, order, gain, 20*math.Log10(got)-gain)
						}

						floorDB := endpointDB(t, s)

						// The gain is anchored at f0, so the endpoints also carry
						// f0's representation error.
						for _, f := range []float64{0, sr / 2} {
							tol := coefficientTol(sections, f, sr) + coefficientTol(sections, 31.5, sr)
							if got := cascadeMagnitude(sections, f, sr); !relEqual(got, db2Lin(floorDB), tol) {
								t.Errorf("sr=%g Q=%g %s N=%d %+g dB: |H(%g)| = %.3g dB, want %g",
									sr, q, family, order, gain, f, 20*math.Log10(got), floorDB)
							}
						}
					}
				}
			}
		}
	}
}

// endpointDB returns the documented DC/Nyquist gain of s: RefGainDB, or the
// floor ripple bound for even-order Chebyshev II and elliptic designs, using
// the ripple DesignPeak actually applies (clamped, and for the elliptic
// family limited by MinEllipticModulus).
func endpointDB(t *testing.T, s PeakSpec) float64 {
	t.Helper()

	if s.Order%2 == 1 || (s.Family != FamilyChebyshev2 && s.Family != FamilyElliptic) {
		return s.RefGainDB
	}

	p, err := resolvePeak(s)
	if err != nil {
		t.Fatal(err)
	}

	if s.Family == FamilyElliptic {
		p = limitEllipticSelectivity(p)
	}

	return s.RefGainDB + math.Copysign(p.floorDB, s.GainDB-s.RefGainDB)
}

// Bands reaching close to DC or Nyquist and extreme widths. A band from 5 Hz
// up to nearly Nyquist is left out: its lower edge sits ~1e-4 Hz above DC,
// where the pole distance from z = 1 (~1e-8) squared is below double
// precision, and DesignPeak correctly rejects such designs instead of
// returning poles on the unit circle.
func TestDesignPeakNearNyquistAndWide(t *testing.T) {
	for _, family := range allFamilies {
		for _, order := range []int{1, 4, 9} {
			for _, f0 := range []float64{5, 1000, 23900} {
				for _, width := range []Width{{Hz: 23000}, {Hz: 10}, {Octaves: 8}, {Octaves: 0.01}, {Q: 0.05}, {Q: 200}} {
					if f0 != 1000 && (width.Hz == 23000 || width.Octaves == 8 || width.Q == 0.05) {
						continue
					}

					s := PeakSpec{SampleRate: testSR, FreqHz: f0, GainDB: 12, Width: width, Family: family, Order: order}
					sections := mustDesign(t, s)

					if got := cascadeMagnitude(sections, f0, testSR); !relEqual(got, db2Lin(12), coefficientTol(sections, f0, testSR)) {
						t.Errorf("%s N=%d f0=%g %+v: |H(f0)| = %.12g dB", family, order, f0, width, 20*math.Log10(got))
					}
				}
			}
		}
	}
}

func TestDesignPeakFlat(t *testing.T) {
	for _, family := range allFamilies {
		for _, order := range []int{1, 2, 5} {
			for _, ref := range []float64{0, -6, 12} {
				for _, level := range []WidthLevel{LevelMidpoint, LevelBelowPeak, LevelAboveRef} {
					s := peakSpec(family, order, ref)
					s.RefGainDB = ref
					s.Width.Level = level

					if level != LevelMidpoint {
						s.Width.LevelDB = 3
					}

					sections := mustDesign(t, s)

					for _, sec := range sections {
						if sec.B1 != 0 || sec.B2 != 0 || sec.A1 != 0 || sec.A2 != 0 {
							t.Fatalf("flat section is not a gain: %+v", sec)
						}
					}

					if got := cascadeMagnitude(sections, 123, testSR); !relEqual(got, db2Lin(ref), 1e-12) {
						t.Errorf("%s N=%d ref=%g: flat gain %g", family, order, ref, 20*math.Log10(got))
					}

					if ref == 0 && sections[0].B0 != 1 {
						t.Errorf("0 dB flat design is not identity: %+v", sections[0])
					}
				}
			}
		}
	}
}

// Gains that differ from the reference by much less than any default ripple
// stay designable and do not lose precision.
func TestDesignPeakTinyGains(t *testing.T) {
	for _, family := range allFamilies {
		for _, order := range []int{1, 4, 5} {
			for _, gain := range []float64{1e-9, -1e-6, 1e-3} {
				sections := mustDesign(t, peakSpec(family, order, gain))

				if got := cascadeMagnitude(sections, 1000, testSR); !absEqual(20*math.Log10(got), gain, 1e-12) {
					t.Errorf("%s N=%d %g dB: |H(f0)| = %.6g dB", family, order, gain, 20*math.Log10(got))
				}

				width := measuredWidth(sections, 1000, testSR, math.Sqrt(db2Lin(gain)))
				if gain >= 1e-6 && !relEqual(width, 500, 1e-3) {
					t.Errorf("%s N=%d %g dB: midpoint width %g Hz", family, order, gain, width)
				}
			}
		}
	}
}

func TestDesignPeakRejectsInvalidSpecs(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	valid := func() PeakSpec { return peakSpec(FamilyElliptic, 4, 12) }

	cases := map[string]func(*PeakSpec){
		"sampleRate NaN":     func(s *PeakSpec) { s.SampleRate = nan },
		"sampleRate Inf":     func(s *PeakSpec) { s.SampleRate = inf },
		"sampleRate 0":       func(s *PeakSpec) { s.SampleRate = 0 },
		"freq NaN":           func(s *PeakSpec) { s.FreqHz = nan },
		"freq 0":             func(s *PeakSpec) { s.FreqHz = 0 },
		"freq Nyquist":       func(s *PeakSpec) { s.FreqHz = testSR / 2 },
		"gain NaN":           func(s *PeakSpec) { s.GainDB = nan },
		"gain -Inf":          func(s *PeakSpec) { s.GainDB = -inf },
		"gain too high":      func(s *PeakSpec) { s.GainDB = MaxGainDB + 1 },
		"ref NaN":            func(s *PeakSpec) { s.RefGainDB = nan },
		"ref too low":        func(s *PeakSpec) { s.RefGainDB = -MaxGainDB - 1 },
		"order 0":            func(s *PeakSpec) { s.Order = 0 },
		"order too high":     func(s *PeakSpec) { s.Order = MaxOrder + 1 },
		"family":             func(s *PeakSpec) { s.Family = FamilyElliptic + 1 },
		"no width":           func(s *PeakSpec) { s.Width.Hz = 0 },
		"two widths":         func(s *PeakSpec) { s.Width.Q = 1 },
		"negative width":     func(s *PeakSpec) { s.Width.Hz = -1 },
		"width Hz Nyquist":   func(s *PeakSpec) { s.Width.Hz = testSR / 2 },
		"width Q NaN":        func(s *PeakSpec) { s.Width = Width{Q: nan} },
		"width Octaves Inf":  func(s *PeakSpec) { s.Width = Width{Octaves: inf} },
		"width Hz NaN":       func(s *PeakSpec) { s.Width.Hz = nan },
		"level unknown":      func(s *PeakSpec) { s.Width.Level = LevelAboveRef + 1 },
		"levelDB NaN":        func(s *PeakSpec) { s.Width.LevelDB = nan },
		"levelDB 0":          func(s *PeakSpec) { s.Width.Level = LevelBelowPeak },
		"levelDB >= gain":    func(s *PeakSpec) { s.Width.Level, s.Width.LevelDB = LevelAboveRef, 12 },
		"plateau negative":   func(s *PeakSpec) { s.PlateauRippleDB = -0.1 },
		"plateau NaN":        func(s *PeakSpec) { s.PlateauRippleDB = nan },
		"floor Inf":          func(s *PeakSpec) { s.FloorRippleDB = inf },
		"flat but NaN width": func(s *PeakSpec) { s.GainDB = 0; s.Width.Hz = nan },
		"flat but bad order": func(s *PeakSpec) { s.GainDB = 0; s.Order = 0 },
		"flat but bad level": func(s *PeakSpec) { s.GainDB = 0; s.Width.Level = 9 },
		"level inside plateau": func(s *PeakSpec) {
			s.Order = 5 // for even N the plateau lies beyond GainDB
			s.PlateauRippleDB = 1
			s.Width.Level, s.Width.LevelDB = LevelBelowPeak, 0.5
		},
		"level inside floor": func(s *PeakSpec) {
			s.FloorRippleDB = 1
			s.Width.Level, s.Width.LevelDB = LevelAboveRef, 0.5
		},
	}

	for name, mutate := range cases {
		s := valid()
		mutate(&s)

		if sections, err := DesignPeak(s); err == nil {
			t.Errorf("%s: accepted, %d sections", name, len(sections))
		}
	}

	// Butterworth ignores the ripple values but still rejects non-finite ones.
	s := peakSpec(FamilyButterworth, 2, 6)
	s.PlateauRippleDB = nan

	if _, err := DesignPeak(s); err == nil {
		t.Error("Butterworth accepted NaN ripple")
	}
}

// A ripple larger than MaxRippleFraction of the gain is clamped, never an
// error, and the default applies when the field is zero.
func TestDesignPeakRippleClampAndDefault(t *testing.T) {
	for _, family := range []Family{FamilyChebyshev1, FamilyElliptic} {
		for _, order := range []int{3, 4} {
			s := peakSpec(family, order, 2)
			s.PlateauRippleDB, s.FloorRippleDB = 10, 10
			clamped := mustDesign(t, s)

			s.PlateauRippleDB, s.FloorRippleDB = 0.5, 0.5
			explicit := mustDesign(t, s)

			for i := range clamped {
				if !relEqual(clamped[i].B1, explicit[i].B1, 1e-12) || !relEqual(clamped[i].A1, explicit[i].A1, 1e-12) {
					t.Fatalf("%s N=%d: ripple 10 dB is not clamped to 0.5 dB", family, order)
				}
			}

			s.PlateauRippleDB, s.FloorRippleDB = 0, 0
			def := mustDesign(t, s)

			s.PlateauRippleDB, s.FloorRippleDB = DefaultRippleDB, DefaultRippleDB
			explicitDefault := mustDesign(t, s)

			if def[0] != explicitDefault[0] {
				t.Fatalf("%s N=%d: zero ripple does not select DefaultRippleDB", family, order)
			}
		}
	}
}

func TestFamilyString(t *testing.T) {
	for f, want := range map[Family]string{
		FamilyButterworth: "butterworth", FamilyChebyshev1: "chebyshev1",
		FamilyChebyshev2: "chebyshev2", FamilyElliptic: "elliptic", 42: "unknown",
	} {
		if got := f.String(); got != want {
			t.Errorf("%d: %q, want %q", f, got, want)
		}
	}
}

// TestDesignPeak_HighContrastElliptic is the regression test for a floor that
// came out 12 dB too high: at 96 dB of contrast with a tiny plateau ripple the
// elliptic zeros need asn(j·w, k1) for w around 1e8.
func TestDesignPeak_HighContrastElliptic(t *testing.T) {
	const sampleRate = 48000.0

	for _, ripple := range []float64{1e-6, 1e-3, 0.1} {
		for _, order := range []int{1, 3, 5} {
			sections, err := DesignPeak(PeakSpec{
				SampleRate: sampleRate, FreqHz: 1000, GainDB: 48, RefGainDB: -48,
				Width: Width{Q: 2}, Family: FamilyElliptic, Order: order,
				PlateauRippleDB: ripple, FloorRippleDB: 0.1,
			})
			if err != nil {
				t.Fatalf("ripple %g N=%d: %v", ripple, order, err)
			}

			assertStable(t, sections)

			if db := cascadeMagnitudeDB(sections, 1000, sampleRate); !absEqual(db, 48, 1e-9) {
				t.Errorf("ripple %g N=%d: centre %.12g dB, want 48", ripple, order, db)
			}

			// Odd orders reach the reference gain at DC and Nyquist.
			for _, f := range []float64{1e-3, sampleRate/2 - 1e-3} {
				if db := cascadeMagnitudeDB(sections, f, sampleRate); !absEqual(db, -48, 1e-6) {
					t.Errorf("ripple %g N=%d: %.12g dB at %g Hz, want -48", ripple, order, db, f)
				}
			}
		}
	}
}
