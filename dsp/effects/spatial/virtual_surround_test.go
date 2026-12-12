package spatial

import (
	"fmt"
	"math"
	"testing"
)

func ExampleVirtualSurround() {
	s, err := NewVirtualSurround(48000)
	if err != nil {
		panic(err)
	}

	s.SetAmount(.75)
	left, right := s.ProcessSample(1, 0)
	fmt.Println(left > 1, right < 0)
	s.Reset()
	fmt.Println(s.ProcessSample(.25, .25))
	// Output:
	// true true
	// 0.25 0.25
}

func TestVirtualSurround(t *testing.T) {
	for _, rate := range []float64{0, -1, math.NaN(), math.Inf(1), 1000001} {
		if _, err := NewVirtualSurround(rate); err == nil {
			t.Fatalf("accepted rate %g", rate)
		}
	}

	for _, rate := range []float64{44100, 48000, 96000, 192000} {
		s, err := NewVirtualSurround(rate)
		if err != nil {
			t.Fatal(err)
		}

		s.SetAmount(2)

		for i := range 256 {
			x := math.Sin(float64(i))
			if l, r := s.ProcessSample(x, x); l != x || r != x {
				t.Fatal("mono changed")
			}
		}

		s.Reset()
		l, r := s.ProcessSample(1, 0)
		// At time zero all delay taps are empty.
		want := .5 * math.Exp(-2*math.Pi*180/rate) * (1 - math.Exp(-2*math.Pi*7000/rate)) * (.4 + .3*.55*.5*.45)
		if math.Abs(l-1-want) > 1e-14 || math.Abs(r+want) > 1e-14 {
			t.Fatalf("first frame %g %g", l, r)
		}

		var peak, tail float64

		for i := range int(rate / 4) {
			l, r = s.ProcessSample(0, 0)
			if l != -r {
				t.Fatal("reflection leaked into sum")
			}

			if float64(i) > rate*.01 {
				peak = max(peak, math.Abs(l))
			}

			if float64(i) > rate*.2 {
				tail = max(tail, math.Abs(l))
			}
		}

		if peak < .001 || tail > 1e-8 {
			t.Fatalf("reflection peak %g tail %g", peak, tail)
		}

		s.Reset()

		for _, freq := range []float64{30, 1000} {
			s.Reset()

			var energy float64

			for i := range int(rate) {
				x := math.Sin(2 * math.Pi * freq * float64(i) / rate)

				l, r = s.ProcessSample(x, 0)
				if math.Abs(l+r-x) > 1e-14 {
					t.Fatal("sum changed")
				}

				energy += (l - r) * (l - r)
			}

			gain := math.Sqrt(2 * energy / rate)
			if !(gain <= 1.7 && ((freq == 30 && gain < 1.12) || (freq == 1000 && gain > 1.08))) {
				t.Fatalf("rate %g freq %g side gain %g", rate, freq, gain)
			}
		}
	}
}

func TestVirtualSurroundAutomation(t *testing.T) {
	s, err := NewVirtualSurround(48000)
	if err != nil {
		t.Fatal(err)
	}

	s.SetAmount(1)
	s.ProcessSample(1, 0)

	for i := range 240 {
		s.SetAmount(math.NaN())

		l, r := s.ProcessSample(.25, 0)
		if math.Abs(s.mix-float64(239-i)/240) > 1e-14 {
			t.Fatal("ramp", i, s.mix)
		}

		if i == 239 && (l != .25 || r != 0) {
			t.Fatal("bypass not exact")
		}
	}

	s.Reset()
	s.SetAmount(1)

	if l, r := s.ProcessSample(0, 0); l != 0 || r != 0 {
		t.Fatal("stale tail")
	}

	if n := testing.AllocsPerRun(1000, func() { s.ProcessSample(.1, -.2) }); n != 0 {
		t.Fatal(n)
	}
}

func BenchmarkVirtualSurround(b *testing.B) {
	s, err := NewVirtualSurround(48000)
	if err != nil {
		b.Fatal(err)
	}

	s.SetAmount(1)
	b.ReportAllocs()

	for b.Loop() {
		s.ProcessSample(.1, -.2)
	}
}
