package band

import (
	"math"
	"math/cmplx"
	"testing"

	"github.com/cwbudde/algo-dsp/dsp/filter/biquad"
)

var allFamilies = []Family{FamilyButterworth, FamilyChebyshev1, FamilyChebyshev2, FamilyElliptic}

func peakSpec(family Family, order int, gainDB float64) PeakSpec {
	return PeakSpec{
		SampleRate: testSR, FreqHz: 1000, GainDB: gainDB,
		Width: Width{Hz: 500}, Family: family, Order: order,
	}
}

func mustDesign(t *testing.T, s PeakSpec) []biquad.Coefficients {
	t.Helper()

	sections, err := DesignPeak(s)
	if err != nil {
		t.Fatalf("%s N=%d G=%g G0=%g width=%+v: %v", s.Family, s.Order, s.GainDB, s.RefGainDB, s.Width, err)
	}

	if len(sections) != s.Order {
		t.Fatalf("%s N=%d: %d sections", s.Family, s.Order, len(sections))
	}

	assertStable(t, sections)

	return sections
}

// denseGrid returns log-spaced frequencies over (0, fs/2) plus a fine linear
// grid around f0.
func denseGrid(f0, sampleRate float64) []float64 {
	var out []float64

	for i := range 4001 {
		out = append(out, 1e-3*sampleRate*math.Pow(0.4999/1e-3, float64(i)/4000))
	}

	for i := range 4001 {
		out = append(out, f0*(0.5+float64(i)/4000))
	}

	return out
}

func TestDesignPeakGainAtCenterIsExact(t *testing.T) {
	for _, family := range allFamilies {
		for _, order := range []int{1, 2, 3, 4, 5, 8, 12, 16} {
			for _, gain := range []float64{-48, -12, -3, -0.1, -0.01, 0.01, 0.1, 3, 12, 48} {
				sections := mustDesign(t, peakSpec(family, order, gain))

				if got := cascadeMagnitude(sections, 1000, testSR); !relEqual(got, db2Lin(gain), 1e-9) {
					t.Errorf("%s N=%d %+g dB: |H(f0)| off by %.3g dB", family, order, gain, 20*math.Log10(got)-gain)
				}
			}
		}
	}
}

func TestDesignPeakEdgesAtLevel(t *testing.T) {
	w0 := 2 * math.Pi * 1000 / testSR

	widths := []struct {
		name  string
		width Width
		dw    float64
	}{
		{"Hz", Width{Hz: 500}, 2 * math.Pi * 500 / testSR},
		{"Q", Width{Q: 2}, 2 * math.Atan(math.Sin(w0)/4)},
		{"Octaves", Width{Octaves: 1}, 0}, // edges checked below
	}

	levels := []struct {
		level  WidthLevel
		offset float64
		want   func(g float64) float64 // level in dB for a boost of g dB
	}{
		{LevelMidpoint, 0, func(g float64) float64 { return g / 2 }},
		{LevelBelowPeak, 2, func(g float64) float64 { return g - 2 }},
		{LevelAboveRef, 4, func(g float64) float64 { return 4 }},
	}

	for _, family := range allFamilies {
		for _, order := range []int{1, 2, 3, 4, 7, 10} {
			for _, w := range widths {
				for _, l := range levels {
					for _, gain := range []float64{12, -12} {
						s := peakSpec(family, order, gain)
						s.Width = w.width
						s.Width.Level, s.Width.LevelDB = l.level, l.offset
						sections := mustDesign(t, s)

						var w1, w2 float64
						if w.width.Octaves > 0 {
							w1 = 2 * math.Pi * crossing(sections, testSR, 1000, 1e-9, db2Lin(math.Copysign(l.want(12), gain))) / testSR
							w2 = 2 * w1
						} else {
							w1, w2 = geometricEdges(w0, w.dw)
						}

						want := db2Lin(math.Copysign(l.want(12), gain))

						for _, edge := range []float64{w1, w2} {
							got := cascadeMagnitude(sections, edge*testSR/(2*math.Pi), testSR)
							if !relEqual(got, want, 1e-9) {
								t.Errorf("%s N=%d %s level=%d %+g dB: edge %.10g dB, want %.10g",
									family, order, w.name, l.level, gain, 20*math.Log10(got), 20*math.Log10(want))
							}
						}
					}
				}
			}
		}
	}
}

// With the midpoint level, order and family only change the skirts: the
// measured midpoint width is the same for every design.
func TestDesignPeakMidpointWidthIndependentOfOrderAndFamily(t *testing.T) {
	for _, gain := range []float64{12, -6, 0.5} {
		var ref float64

		for _, family := range allFamilies {
			for _, order := range []int{1, 2, 3, 4, 6, 8, 12, 16} {
				sections := mustDesign(t, peakSpec(family, order, gain))
				width := measuredWidth(sections, 1000, testSR, math.Sqrt(db2Lin(gain)))

				if ref == 0 {
					ref = width
				}

				if !relEqual(width, ref, 1e-6) {
					t.Errorf("%+g dB %s N=%d: midpoint width %.9g Hz, reference %.9g Hz", gain, family, order, width, ref)
				}
			}
		}

		if !relEqual(ref, 500, 1e-6) {
			t.Errorf("%+g dB: midpoint width %.9g Hz, want 500", gain, ref)
		}
	}
}

// rippleBounds returns the documented magnitude envelope in dB of a boost of
// g dB and whether the plateau and floor are equiripple.
func rippleBounds(family Family, order int, g, plateau float64) (lo, hi float64, eqPlateau, eqFloor bool) {
	lo, hi = 0, g

	if family == FamilyChebyshev1 || family == FamilyElliptic {
		eqPlateau = true

		if order%2 == 0 {
			hi = g + plateau
		}
	}

	if family == FamilyChebyshev2 || family == FamilyElliptic {
		eqFloor = true
	}

	return lo, hi, eqPlateau, eqFloor
}

func TestDesignPeakRippleEnvelope(t *testing.T) {
	const plateau, floor = 0.5, 0.25

	for _, family := range allFamilies {
		for _, order := range []int{2, 3, 4, 5, 8} {
			for _, gain := range []float64{12, -12} {
				s := peakSpec(family, order, gain)
				s.PlateauRippleDB, s.FloorRippleDB = plateau, floor
				sections := mustDesign(t, s)

				lo, hi, eqPlateau, eqFloor := rippleBounds(family, order, 12, plateau)
				sign := math.Copysign(1, gain)

				maxDB, minDB := math.Inf(-1), math.Inf(1)
				floorMax := math.Inf(-1)

				for _, f := range denseGrid(1000, testSR) {
					db := sign * cascadeMagnitudeDB(sections, f, testSR)
					maxDB = math.Max(maxDB, db)
					minDB = math.Min(minDB, db)

					if f < 300 || f > 3000 {
						floorMax = math.Max(floorMax, db)
					}

					if db > hi+1e-9 || db < lo-1e-9 {
						t.Fatalf("%s N=%d %+g dB: %.12g dB at %g Hz outside [%g, %g]", family, order, gain, db, f, lo, hi)
					}
				}

				// The extremes of each ripple band are actually reached.
				if eqPlateau && maxDB < hi-0.02*plateau {
					t.Errorf("%s N=%d %+g dB: plateau peaks at %g dB, want %g", family, order, gain, maxDB, hi)
				}

				if eqFloor {
					// Away from the band the floor stays within its ripple. Odd
					// orders reach the bound only close to the band (checked
					// analytically below); even orders reach it at DC.
					if floorMax > floor+1e-9 || (order%2 == 0 && floorMax < floor*(1-1e-6)) {
						t.Errorf("%s N=%d %+g dB: floor peaks at %g dB, want %g", family, order, gain, floorMax, floor)
					}

					if minDB > 1e-3*floor {
						t.Errorf("%s N=%d %+g dB: floor never reaches 0 dB (min %g)", family, order, gain, minDB)
					}
				}
			}
		}
	}
}

// prototypeHz maps a normalized prototype frequency w (in units of the
// design's WB) to the two digital frequencies in Hz that the bandpass
// transform assigns to Ω = ±WB·w: tan(ω/2) solves
// (1 + cos w0)t² − 2Ωt + (cos w0 − 1) = 0.
func prototypeHz(t *testing.T, s PeakSpec, w float64) (float64, float64) {
	t.Helper()

	p, err := resolvePeak(s)
	if err != nil {
		t.Fatal(err)
	}

	proto, err := buildPrototype(p)
	if err != nil {
		t.Fatal(err)
	}

	omega := w * p.tanHalfWidth / proto.xL
	c0, s0 := math.Cos(p.w0), math.Sin(p.w0)
	root := math.Sqrt(omega*omega + s0*s0)
	hz := func(tn float64) float64 { return 2 * math.Atan(tn) * s.SampleRate / (2 * math.Pi) }

	return hz((root - omega) / (1 + c0)), hz((root + omega) / (1 + c0))
}

// The Chebyshev extrema sit exactly where T_N predicts: the plateau
// alternates between its top and its bound at w = cos(kπ/(2N)), the floor
// between its bound and 0 dB at w = 1/cos(kπ/(2N)).
func TestDesignPeakChebyshevExtremaAreExact(t *testing.T) {
	const ripple = 0.4

	for _, family := range []Family{FamilyChebyshev1, FamilyChebyshev2} {
		for _, order := range []int{1, 2, 3, 4, 5, 8, 13} {
			for _, gain := range []float64{10, -10} {
				s := peakSpec(family, order, gain)
				s.PlateauRippleDB, s.FloorRippleDB = ripple, ripple
				sections := mustDesign(t, s)

				for k := 0; k < order; k++ {
					c := math.Cos(float64(k) * math.Pi / float64(2*order))
					if c < 1e-9 {
						continue
					}

					var w, wantDB float64

					if family == FamilyChebyshev1 {
						// |T_N| = 1 for even k (bound), T_N = 0 for odd k (top).
						w = c
						top, bound := 10.0, 10-ripple

						if order%2 == 0 {
							top, bound = 10+ripple, 10
						}

						wantDB = bound
						if k%2 == 1 {
							wantDB = top
						}
					} else {
						w = 1 / c
						wantDB = ripple

						if k%2 == 1 {
							wantDB = 0
						}
					}

					f1, f2 := prototypeHz(t, s, w)
					for _, f := range []float64{f1, f2} {
						got := cascadeMagnitude(sections, f, testSR)
						if !relEqual(got, db2Lin(math.Copysign(wantDB, gain)), 1e-9) {
							t.Errorf("%s N=%d %+g dB k=%d: %.12g dB at %g Hz, want %g",
								family, order, gain, k, 20*math.Log10(got), f, math.Copysign(wantDB, gain))
						}
					}
				}
			}
		}
	}
}

// DC and Nyquist reach RefGainDB except for even-order families with an
// equiripple floor, which sit on the floor's ripple bound there.
func TestDesignPeakDCAndNyquist(t *testing.T) {
	const floor = 0.2

	for _, family := range allFamilies {
		for _, order := range []int{1, 2, 3, 4, 9, 16} {
			for _, gain := range []float64{12, -12} {
				for _, ref := range []float64{0, -6} {
					s := peakSpec(family, order, gain)
					s.RefGainDB = ref
					s.FloorRippleDB = floor
					sections := mustDesign(t, s)

					want := ref
					if order%2 == 0 && (family == FamilyChebyshev2 || family == FamilyElliptic) {
						want += math.Copysign(floor, gain-ref)
					}

					for _, f := range []float64{0, testSR / 2} {
						if got := cascadeMagnitude(sections, f, testSR); !relEqual(got, db2Lin(want), 1e-9) {
							t.Errorf("%s N=%d G=%g G0=%g: |H(%g Hz)| = %.12g dB, want %g",
								family, order, gain, ref, f, 20*math.Log10(got), want)
						}
					}

					if got := cascadeMagnitude(sections, 1000, testSR); !relEqual(got, db2Lin(gain), 1e-9) {
						t.Errorf("%s N=%d G=%g G0=%g: |H(f0)| = %g dB", family, order, gain, ref, 20*math.Log10(got))
					}
				}
			}
		}
	}
}

func TestDesignPeakBoostTimesCutIsOne(t *testing.T) {
	for _, family := range allFamilies {
		for _, order := range []int{1, 2, 3, 6, 16} {
			for _, gain := range []float64{0.01, 3, 12, 48} {
				for _, level := range []WidthLevel{LevelMidpoint, LevelBelowPeak, LevelAboveRef} {
					boostSpec := peakSpec(family, order, gain)
					boostSpec.Width.Level = level

					if level != LevelMidpoint {
						boostSpec.Width.LevelDB = gain / 3
					}

					cutSpec := boostSpec
					cutSpec.GainDB = -gain

					boost := mustDesign(t, boostSpec)
					cut := mustDesign(t, cutSpec)

					grid := denseGrid(1000, testSR)
					for i := 0; i < len(grid); i += 8 {
						f := grid[i]

						h := cascadeResponse(boost, f, testSR) * cascadeResponse(cut, f, testSR)
						if cmplx.Abs(h-1) > 1e-9 {
							t.Fatalf("%s N=%d %g dB level %d: boost·cut = %v at %g Hz", family, order, gain, level, h, f)
						}
					}
				}
			}
		}
	}
}
