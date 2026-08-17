package num

import "testing"

func TestDivRoundsHalfAwayFromZero(t *testing.T) {
	cases := []struct {
		top, bottom, want int64
	}{
		{10, 4, 3}, {-10, 4, -3}, {10, -4, -3}, {-10, -4, 3},
		{6, 4, 2}, {-6, 4, -2},
		{2, 4, 1}, {1, 4, 0},
		{7, 2, 4}, {-7, 2, -4},
		{0, 5, 0}, {5, 0, 0},
		{9999, 10000, 1}, {4999, 10000, 0},
	}
	for _, one := range cases {
		if got := Div(one.top, one.bottom); got != one.want {
			t.Fatalf("Div(%d, %d) = %d, want %d", one.top, one.bottom, got, one.want)
		}
	}
}

func TestRateIsTenThousandths(t *testing.T) {
	cases := []struct {
		events, units, want int64
	}{
		{300, 3000, 1000},
		{285, 3000, 950},
		{1, 3, 3333},
		{2, 3, 6667},
		{0, 100, 0},
		{50, 0, 0},
		{100, 100, 10000},
	}
	for _, one := range cases {
		if got := Rate(one.events, one.units); got != one.want {
			t.Fatalf("Rate(%d, %d) = %d, want %d", one.events, one.units, got, one.want)
		}
	}
}

func TestLiftsAreDifferencesOfRates(t *testing.T) {
	if got := AbsLift(950, 1000); got != -50 {
		t.Fatalf("AbsLift = %d, want -50", got)
	}
	if got := RelLift(950, 1000); got != -500 {
		t.Fatalf("RelLift = %d, want -500", got)
	}
	if got := RelLift(1500, 1200); got != 2500 {
		t.Fatalf("RelLift = %d, want 2500", got)
	}
	if got := RelLift(100, 0); got != 0 {
		t.Fatalf("a control that converted nobody has no share: %d", got)
	}
}

func TestTextAndPercent(t *testing.T) {
	cases := map[int64]string{
		1000: "10.00", 950: "9.50", -50: "-0.50", 0: "0.00",
		5: "0.05", -5: "-0.05", 10000: "100.00", 1234: "12.34",
	}
	for value, want := range cases {
		if got := Text(value); got != want {
			t.Fatalf("Text(%d) = %q, want %q", value, got, want)
		}
		if got := Percent(value); got != want+"%" {
			t.Fatalf("Percent(%d) = %q", value, got)
		}
	}
}

func TestSumAndMean(t *testing.T) {
	if got := Sum([]int64{1, 2, 3}); got != 6 {
		t.Fatalf("Sum = %d", got)
	}
	if got := Sum(nil); got != 0 {
		t.Fatalf("Sum(nil) = %d", got)
	}
	if got := Mean([]int64{1, 2, 3}); got != 2 {
		t.Fatalf("Mean = %d", got)
	}
	if got := Mean([]int64{1, 2}); got != 2 {
		t.Fatalf("Mean rounds half away from zero: %d, want 2", got)
	}
	if got := Mean(nil); got != 0 {
		t.Fatalf("Mean(nil) = %d", got)
	}
}

func TestShare(t *testing.T) {
	if got := Share(42000, 84000); got != 5000 {
		t.Fatalf("Share = %d, want 5000", got)
	}
	if got := Share(1, 0); got != 0 {
		t.Fatalf("Share of nothing = %d", got)
	}
}

func TestRollingMeanRefusesANonPositiveWindow(t *testing.T) {
	for _, w := range []int{0, -1} {
		if _, err := RollingMean([]int64{1, 2, 3}, w); err == nil {
			t.Fatalf("window %d was accepted", w)
		}
	}
}
