package num

import "testing"

// A trailing average over a window ending at day i covers days i-window+1 through i
// inclusive: it includes the day it is reported against, and it never reaches back
// past the start of the run. The first entry therefore has only one day behind it and
// is that day's own value, and the result is exactly as long as the run it came from.
// A window that excludes the current day, or that starts one day earlier than it
// should, prints a plausible looking series that is nowhere near the numbers it claims
// to average.

func TestRollingIncludesTheDayItIsReportedAgainst(t *testing.T) {
	values := []int64{10, 20, 30, 40}
	got, err := RollingMean(values, 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []int64{10, 15, 25, 35}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entry %d = %d, want %d (whole series %v)", i, got[i], want[i], got)
		}
	}
}

func TestRollingFirstEntryIsTheFirstValue(t *testing.T) {
	for _, window := range []int{1, 2, 3, 7, 14, 30} {
		got, err := RollingMean([]int64{1000, 950, 900}, window)
		if err != nil {
			t.Fatalf("window %d: unexpected error: %v", window, err)
		}
		if len(got) != 3 {
			t.Fatalf("window %d: got %d entries, want 3", window, len(got))
		}
		if got[0] != 1000 {
			t.Fatalf("window %d: first entry = %d, want 1000 (the first value itself)", window, got[0])
		}
	}
}

func TestRollingIsAsLongAsTheRun(t *testing.T) {
	for n := 0; n <= 20; n++ {
		values := make([]int64, n)
		for i := range values {
			values[i] = int64(100 + i)
		}
		got, err := RollingMean(values, 7)
		if err != nil {
			t.Fatalf("n=%d: unexpected error: %v", n, err)
		}
		if len(got) != n {
			t.Fatalf("n=%d: got %d entries, want %d", n, len(got), n)
		}
	}
}

func TestRollingNeverReachesPastTheStart(t *testing.T) {
	// Every entry before the window is full is the average of everything so far, so
	// it must sit between the smallest and the largest value seen up to that point.
	values := []int64{100, 300, 200, 400, 150, 350, 250, 500}
	got, err := RollingMean(values, 7)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for i := range values {
		lo, hi := values[0], values[0]
		for j := 0; j <= i; j++ {
			if values[j] < lo {
				lo = values[j]
			}
			if values[j] > hi {
				hi = values[j]
			}
		}
		if got[i] < lo || got[i] > hi {
			t.Fatalf("entry %d = %d, outside the values seen so far [%d, %d] (series %v)",
				i, got[i], lo, hi, got)
		}
	}
}

func TestRollingOnAFullWindowAveragesExactlyThatWindow(t *testing.T) {
	values := []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	got, err := RollingMean(values, 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// From the third entry on the window is full: entry i averages i-2, i-1, i.
	for i := 2; i < len(values); i++ {
		want := Mean(values[i-2 : i+1])
		if got[i] != want {
			t.Fatalf("entry %d = %d, want %d (the average of %v)", i, got[i], want, values[i-2:i+1])
		}
	}
}

// A window of one asks for no averaging at all, so the answer is the series itself.
func TestRollingWithAWindowOfOneIsTheSeriesItself(t *testing.T) {
	values := []int64{7, 8, 9}
	got, err := RollingMean(values, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for i := range values {
		if got[i] != values[i] {
			t.Fatalf("entry %d = %d, want %d", i, got[i], values[i])
		}
	}
}

// A flat run has the same average whatever days the window covers, so every entry is
// that value - unless the window has room in it for days that are not there.
func TestRollingOverAFlatRunIsFlat(t *testing.T) {
	values := []int64{500, 500, 500, 500, 500}
	got, err := RollingMean(values, 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for i := range got {
		if got[i] != 500 {
			t.Fatalf("entry %d = %d, want 500", i, got[i])
		}
	}
}

// A window has to be a positive number of days; this is about the argument rather than
// about which days the window covers, so it passes either way and is the control.
func TestRollingRefusesAWindowThatIsNotPositive(t *testing.T) {
	for _, window := range []int{0, -1, -7} {
		got, err := RollingMean([]int64{1, 2, 3}, window)
		if err == nil {
			t.Fatalf("window %d: no failure reported", window)
		}
		if got != nil {
			t.Fatalf("window %d: a series was handed back alongside the failure: %v", window, got)
		}
	}

	// And an empty run with a sound window is an empty answer rather than a failure.
	got, err := RollingMean(nil, 7)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("entries = %d, want none", len(got))
	}
}
