package smooth

import (
	"errors"
	"math"
	"testing"
)

func check(t *testing.T, got, want []float64, tolerance float64) {
	t.Helper()

	for i := range want {
		if math.Abs(got[i]-want[i]) > tolerance {
			t.Errorf("value %d = %v, want %v", i, got[i], want[i])
		}
	}
}

// The expected values come from dense solves with NumPy.
func TestMatchesDenseSolution(t *testing.T) {
	t.Parallel()

	y := []float64{0, 1.2, 1.9, 9, 4.1, math.NaN(), 5.8, 20, 21, 22.5, 23, 24.2}
	present := []bool{true, true, true, true, true, false, true, true, true, true, true, true}

	got, err := Huber(y, present, .5, Penalty{Order: 2, Strength: 4, Breaks: []int{7}})
	if err != nil {
		t.Fatal(err)
	}

	check(t, got, []float64{
		0.06995450409466697, 1.1447679708832554, 2.202092811648176, 3.2382484076449476,
		4.1740309372170445, 5.055236578708867, 5.909153776160553, 20.037826961770634,
		21.108383635144204, 22.169483568075123, 23.184574111334683, 24.1997317236754,
	}, 1e-11)

	y[5] = 5
	weights := []float64{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 3}

	got, err = Whittaker(y, weights, Penalty{Order: 1, Strength: 1.8})
	if err != nil {
		t.Fatal(err)
	}

	check(t, got, []float64{
		1.3989285022009674, 2.1761110034237268, 3.495577395437445, 5.701475673805298,
		6.074860437620537, 7.545389889002741, 10.430024834275354, 15.886895798589828,
		19.058708873231982, 21.152026877447454, 22.496470924689284, 23.561176596758482,
	}, 1e-11)
}

func TestReproducesLinesAcrossGaps(t *testing.T) {
	t.Parallel()

	y := make([]float64, 88)
	present := make([]bool, 88)
	want := make([]float64, 88)

	for i := range y {
		want[i], y[i] = float64(i), float64(i)

		present[i] = i%7 != 2
		if !present[i] {
			y[i] = math.NaN()
		}
	}

	got, err := Huber(y, present, 1, Penalty{Order: 2, Strength: 32})
	if err != nil {
		t.Fatal(err)
	}

	check(t, got, want, 1e-8)
}

func TestKeepsSectionsApart(t *testing.T) {
	t.Parallel()

	y := make([]float64, 88)
	for i := 75; i < len(y); i++ {
		y[i] = 12
	}

	for order := 1; order <= 2; order++ {
		got, err := Whittaker(y, nil, Penalty{Order: order, Strength: 32, Breaks: []int{75}})
		if err != nil {
			t.Fatal(err)
		}

		check(t, got, y, 1e-8)
	}
}

func TestRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	valid := Penalty{Order: 2, Strength: 1}

	for name, run := range map[string]func() error{
		"empty":   func() error { _, err := Whittaker(nil, nil, valid); return err },
		"order":   func() error { _, err := Whittaker([]float64{1}, nil, Penalty{Order: 3}); return err },
		"weights": func() error { _, err := Whittaker([]float64{1, 2}, []float64{1}, valid); return err },
		"NaN":     func() error { _, err := Whittaker([]float64{1, math.NaN()}, nil, valid); return err },
		"scale":   func() error { _, err := Huber([]float64{1, 2, 3}, nil, 0, valid); return err },
		"break": func() error {
			_, err := Whittaker([]float64{1}, nil, Penalty{Order: 1, Breaks: []int{4}})
			return err
		},
	} {
		if err := run(); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s: error %v, want ErrInvalidArgument", name, err)
		}
	}

	_, err := Whittaker([]float64{1, 2, 3}, []float64{1, 0, 0}, valid)
	if !errors.Is(err, ErrSingular) {
		t.Errorf("one observation: error %v, want ErrSingular", err)
	}
}
