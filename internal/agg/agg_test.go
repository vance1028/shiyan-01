package agg

import (
	"context"
	"testing"
	"time"

	"shiyan/internal/model"
	"shiyan/internal/num"
	"shiyan/internal/seed"
	"shiyan/internal/store"
)

// seriesOf picks one arm's series for one metric out of a table.
func seriesOf(t *testing.T, table Table, variantID, metricID string) Series {
	t.Helper()
	for _, s := range table.Series {
		if s.VariantID == variantID && s.MetricID == metricID {
			return s
		}
	}
	t.Fatalf("no series for %s/%s in %+v", variantID, metricID, table.Series)
	return Series{}
}

func TestBuildCoversEveryArmOfEveryMetric(t *testing.T) {
	st := store.New(seed.Data())
	table, err := Build(context.Background(), st, seed.ExpCheckout)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Two metrics, two arms.
	if len(table.Series) != 4 {
		t.Fatalf("series = %d, want 4", len(table.Series))
	}
	if table.BuiltAtDay != 14 {
		t.Fatalf("BuiltAtDay = %d, want 14", table.BuiltAtDay)
	}
	if table.ExperimentID != seed.ExpCheckout {
		t.Fatalf("ExperimentID = %q", table.ExperimentID)
	}
	if table.Generation != st.Generation() {
		t.Fatalf("Generation = %d, want %d", table.Generation, st.Generation())
	}
	for _, s := range table.Series {
		if len(s.Points) != 14 {
			t.Fatalf("%s/%s has %d points, want 14", s.VariantID, s.MetricID, len(s.Points))
		}
	}
}

func TestBuildSeriesAreInDayOrderWithTheirOwnRates(t *testing.T) {
	st := store.New(seed.Data())
	table, err := Build(context.Background(), st, seed.ExpCheckout)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	s := seriesOf(t, table, "checkout-control", seed.MetricOrder)
	for i, p := range s.Points {
		if p.Day != i+1 {
			t.Fatalf("point %d is day %d", i, p.Day)
		}
		if p.RatePer10k != num.Rate(p.Events, p.Units) {
			t.Fatalf("day %d: rate = %d, want %d", p.Day, p.RatePer10k, num.Rate(p.Events, p.Units))
		}
	}
}

func TestBuildCumulativeRateIsTheRateOverEverythingSoFar(t *testing.T) {
	st := store.New(seed.Data())
	table, err := Build(context.Background(), st, seed.ExpCheckout)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	s := seriesOf(t, table, "checkout-treat", seed.MetricOrder)
	var units, events int64
	for _, p := range s.Points {
		units += p.Units
		events += p.Events
		if want := num.Rate(events, units); p.CumulativeRatePer10k != want {
			t.Fatalf("day %d: cumulative = %d, want %d", p.Day, p.CumulativeRatePer10k, want)
		}
	}
	// The last cumulative rate is the arm's whole-run rate, which is what the
	// analysis reads.
	last := s.Points[len(s.Points)-1]
	if last.CumulativeRatePer10k != 950 {
		t.Fatalf("whole-run rate = %d, want 950", last.CumulativeRatePer10k)
	}
}

func TestBuildRollingIsTheTrailingAverageOfTheDailyRates(t *testing.T) {
	st := store.New(seed.Data())
	table, err := Build(context.Background(), st, seed.ExpCheckout)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	s := seriesOf(t, table, "checkout-control", seed.MetricOrder)
	rates := make([]int64, 0, len(s.Points))
	for _, p := range s.Points {
		rates = append(rates, p.RatePer10k)
	}
	want, err := num.RollingMean(rates, RollingWindow)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for i, p := range s.Points {
		if p.RollingPer10k != want[i] {
			t.Fatalf("day %d: rolling = %d, want %d (series %v)",
				p.Day, p.RollingPer10k, want[i], want)
		}
	}
	if s.Points[0].RollingPer10k != s.Points[0].RatePer10k {
		t.Fatalf("the first rolling entry is %d against a first rate of %d",
			s.Points[0].RollingPer10k, s.Points[0].RatePer10k)
	}
}

func TestBuildCutsAddUpToTheirArm(t *testing.T) {
	st := store.New(seed.Data())
	table, err := Build(context.Background(), st, seed.ExpCheckout)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !table.SegmentsAddUp {
		t.Fatalf("the shipped cuts add up to their arms: %+v", table.Cuts)
	}
	if len(table.Cuts) != 4 {
		t.Fatalf("cuts = %d, want 4", len(table.Cuts))
	}
	// Sorted by dimension, then arm, then value.
	want := []struct{ variant, value string }{
		{"checkout-control", "app"},
		{"checkout-control", "web"},
		{"checkout-treat", "app"},
		{"checkout-treat", "web"},
	}
	for i, w := range want {
		got := table.Cuts[i]
		if got.Dimension != "channel" || got.VariantID != w.variant || got.Value != w.value {
			t.Fatalf("cut %d = %+v, want %s/%s", i, got, w.variant, w.value)
		}
		if got.RatePer10k != num.Rate(got.Events, got.Units) {
			t.Fatalf("cut %d: rate = %d, want %d", i, got.RatePer10k, num.Rate(got.Events, got.Units))
		}
	}
	var units, events int64
	for _, c := range table.Cuts {
		units += c.Units
		events += c.Events
	}
	if units != 84000 || events != 8190 {
		t.Fatalf("the cuts total %d units and %d events, want 84000 and 8190", units, events)
	}
}

func TestBuildNoticesCutsThatDoNotAddUp(t *testing.T) {
	data := seed.Data()
	// One channel row loses some of its units, so that arm's cuts no longer come to
	// the arm's own total.
	touched := false
	for i := range data.Segments {
		if data.Segments[i].VariantID == "checkout-control" && data.Segments[i].Value == "app" {
			data.Segments[i].Units -= 100
			touched = true
			break
		}
	}
	if !touched {
		t.Fatalf("the dataset has no channel cut to touch")
	}
	table, err := Build(context.Background(), store.New(data), seed.ExpCheckout)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if table.SegmentsAddUp {
		t.Fatalf("a cut that is 100 units short was reported as adding up")
	}
}

func TestBuildAnExperimentWithNoSegmentsStillAddsUp(t *testing.T) {
	st := store.New(seed.Data())
	table, err := Build(context.Background(), st, seed.ExpSearch)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(table.Cuts) != 0 {
		t.Fatalf("cuts = %+v, want none", table.Cuts)
	}
	if !table.SegmentsAddUp {
		t.Fatalf("no cuts at all cannot fail to add up")
	}
	// Three arms, two metrics.
	if len(table.Series) != 6 {
		t.Fatalf("series = %d, want 6", len(table.Series))
	}
}

func TestBuildOfAnUnknownExperimentReportsIt(t *testing.T) {
	st := store.New(seed.Data())
	if _, err := Build(context.Background(), st, "exp-nope"); err == nil {
		t.Fatalf("building an experiment that does not exist reported no failure")
	}
}

func TestBuildPicksUpARowThatWasJustAdded(t *testing.T) {
	st := store.New(seed.Data())
	before, err := Build(context.Background(), st, seed.ExpCheckout)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	row := model.Day{
		Day: 15, VariantID: "checkout-control", MetricID: seed.MetricOrder,
		Units: 3000, Events: 320,
	}
	if err := st.AddDay(seed.ExpCheckout, row); err != nil {
		t.Fatalf("add day: %v", err)
	}
	after, err := Build(context.Background(), st, seed.ExpCheckout)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if after.BuiltAtDay != 15 || before.BuiltAtDay != 14 {
		t.Fatalf("BuiltAtDay went from %d to %d, want 14 to 15",
			before.BuiltAtDay, after.BuiltAtDay)
	}
	if after.Generation <= before.Generation {
		t.Fatalf("generation went from %d to %d", before.Generation, after.Generation)
	}
	s := seriesOf(t, after, "checkout-control", seed.MetricOrder)
	if len(s.Points) != 15 {
		t.Fatalf("points = %d, want 15", len(s.Points))
	}
}

func TestCacheHandsBackNothingForAnExperimentItNeverBuilt(t *testing.T) {
	c := NewCache()
	if _, ok := c.Table(seed.ExpCheckout); ok {
		t.Fatalf("a fresh cache is holding a table")
	}
	if c.Rebuilds() != 0 {
		t.Fatalf("rebuilds = %d, want 0", c.Rebuilds())
	}
}

func TestWarmBuildsEveryExperimentOnce(t *testing.T) {
	st := store.New(seed.Data())
	cache := NewCache()
	r := NewRebuilder(st, cache, time.Second)
	if err := r.Warm(context.Background()); err != nil {
		t.Fatalf("warm: %v", err)
	}
	if cache.Rebuilds() != 3 {
		t.Fatalf("rebuilds = %d, want 3", cache.Rebuilds())
	}
	if err := r.Warm(context.Background()); err != nil {
		t.Fatalf("second warm: %v", err)
	}
	if cache.Rebuilds() != 6 {
		t.Fatalf("rebuilds = %d, want 6", cache.Rebuilds())
	}
}

func TestWarmUnderADeadContextReportsIt(t *testing.T) {
	st := store.New(seed.Data())
	dead, cancel := context.WithCancel(context.Background())
	cancel()
	r := NewRebuilder(st, NewCache(), time.Second)
	if err := r.Warm(dead); err == nil {
		t.Fatalf("warming under a cancelled context reported no failure")
	}
}

func TestNewRebuilderFallsBackToAWaitOfItsOwn(t *testing.T) {
	st := store.New(seed.Data())
	cache := NewCache()
	r := NewRebuilder(st, cache, 0)
	reqCtx, answered := aRequest()
	r.Schedule(reqCtx, seed.ExpCheckout)
	answered()
	if !waitForRebuilds(cache, 1, 2*time.Second) {
		t.Fatalf("a rebuilder given no wait at all never landed a rebuild")
	}
}
