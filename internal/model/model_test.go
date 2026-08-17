package model

import (
	"testing"
	"time"
)

func sample() Experiment {
	return Experiment{
		ID: "exp-a", Name: "A",
		StartedOn:     time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC),
		PlannedDays:   14,
		State:         StateRunning,
		PrimaryMetric: "m-a",
		Metrics:       []string{"m-a", "m-guard"},
		Variants: []Variant{
			{ID: "a-control", Name: "control", Control: true, SplitPer10k: 4000},
			{ID: "a-one", Name: "one", SplitPer10k: 3000},
			{ID: "a-two", Name: "two", SplitPer10k: 3000},
		},
		Checkpoints: []int{7, 14},
		MinUnits:    100,
	}
}

func TestControlAndTreatments(t *testing.T) {
	e := sample()
	c, ok := e.Control()
	if !ok || c.ID != "a-control" {
		t.Fatalf("control = %+v ok=%v", c, ok)
	}
	got := e.Treatments()
	if len(got) != 2 || got[0].ID != "a-one" || got[1].ID != "a-two" {
		t.Fatalf("treatments = %+v", got)
	}
	if _, ok := (Experiment{}).Control(); ok {
		t.Fatalf("an experiment with no arms has no control")
	}
}

func TestVariantLookupAndMetrics(t *testing.T) {
	e := sample()
	if _, ok := e.Variant("a-two"); !ok {
		t.Fatalf("a-two not found")
	}
	if _, ok := e.Variant("nope"); ok {
		t.Fatalf("nope was found")
	}
	if !e.HasMetric("m-guard") || e.HasMetric("m-other") {
		t.Fatalf("metric membership is wrong")
	}
}

func TestCheckpointsAndSplit(t *testing.T) {
	e := sample()
	for _, day := range []int{7, 14} {
		if !e.IsCheckpoint(day) {
			t.Fatalf("day %d should be a checkpoint", day)
		}
	}
	for _, day := range []int{0, 1, 6, 8, 13, 15} {
		if e.IsCheckpoint(day) {
			t.Fatalf("day %d should not be a checkpoint", day)
		}
	}
	if got := e.SplitTotal(); got != 10000 {
		t.Fatalf("split total = %d", got)
	}
	if got := e.StartedOnText(); got != "2026-08-01" {
		t.Fatalf("started on = %q", got)
	}
}

func TestCloneDoesNotShareItsSlices(t *testing.T) {
	e := sample()
	copied := e.Clone()
	copied.Variants[0].Name = "changed"
	copied.Metrics[0] = "changed"
	copied.Checkpoints[0] = 99
	if e.Variants[0].Name != "control" || e.Metrics[0] != "m-a" || e.Checkpoints[0] != 7 {
		t.Fatalf("the copy shares state with the original: %+v", e)
	}
}

func TestSortDaysAndSegments(t *testing.T) {
	days := []Day{
		{Day: 2, VariantID: "b", MetricID: "m"},
		{Day: 1, VariantID: "b", MetricID: "m"},
		{Day: 1, VariantID: "a", MetricID: "n"},
		{Day: 1, VariantID: "a", MetricID: "m"},
	}
	SortDays(days)
	want := []string{"1|a|m", "1|a|n", "1|b|m", "2|b|m"}
	for i, w := range want {
		got := itoa(days[i].Day) + "|" + days[i].VariantID + "|" + days[i].MetricID
		if got != w {
			t.Fatalf("day %d sorted to %s, want %s", i, got, w)
		}
	}

	segs := []Segment{
		{Dimension: "channel", Value: "web", VariantID: "a", Day: 1},
		{Dimension: "channel", Value: "app", VariantID: "b", Day: 1},
		{Dimension: "channel", Value: "app", VariantID: "a", Day: 2},
		{Dimension: "channel", Value: "app", VariantID: "a", Day: 1},
	}
	SortSegments(segs)
	if segs[0].Value != "app" || segs[0].VariantID != "a" || segs[0].Day != 1 {
		t.Fatalf("first segment = %+v", segs[0])
	}
	if segs[3].Value != "web" {
		t.Fatalf("last segment = %+v", segs[3])
	}
}

func TestDirectionsAndStatesAreDistinct(t *testing.T) {
	if DirectionUp == DirectionDown {
		t.Fatalf("the two directions must differ")
	}
	seen := map[State]bool{}
	for _, s := range []State{StateDraft, StateRunning, StateStopped} {
		if seen[s] {
			t.Fatalf("duplicate state %q", s)
		}
		seen[s] = true
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	at := len(b)
	for n > 0 {
		at--
		b[at] = byte('0' + n%10)
		n /= 10
	}
	return string(b[at:])
}
