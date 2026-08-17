package store

import (
	"sync"
	"testing"

	"shiyan/internal/errs"
	"shiyan/internal/model"
)

func TestExperimentsComeBackInTheOrderTheyWereSeeded(t *testing.T) {
	st := New(Seed{
		Experiments: []model.Experiment{
			{ID: "z"}, {ID: "a"}, {ID: "m"},
		},
	})
	got := st.Experiments()
	want := []string{"z", "a", "m"}
	if len(got) != len(want) {
		t.Fatalf("experiments = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].ID != want[i] {
			t.Fatalf("experiment %d = %q, want %q", i, got[i].ID, want[i])
		}
	}
}

func TestMetricsComeBackInIDOrder(t *testing.T) {
	st := New(Seed{
		Metrics: []model.Metric{{ID: "m-z"}, {ID: "m-a"}, {ID: "m-k"}},
	})
	got := st.Metrics()
	want := []string{"m-a", "m-k", "m-z"}
	for i := range want {
		if got[i].ID != want[i] {
			t.Fatalf("metric %d = %q, want %q (%v)", i, got[i].ID, want[i], got)
		}
	}
}

func TestDaysAreFiledUnderTheExperimentThatDeclaresTheArm(t *testing.T) {
	st := testStore()
	rows := st.Days("exp-a")
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if len(st.Days("exp-nope")) != 0 {
		t.Fatalf("rows came back for an experiment that does not exist")
	}
	// A row naming an arm nobody declares is filed nowhere at all rather than under
	// an experiment it does not belong to.
	other := New(Seed{
		Experiments: []model.Experiment{{ID: "exp-a", Variants: []model.Variant{{ID: "a-control"}}}},
		Days: []model.Day{
			{Day: 1, VariantID: "a-control", MetricID: "m-a", Units: 10, Events: 1},
			{Day: 1, VariantID: "orphan", MetricID: "m-a", Units: 10, Events: 1},
		},
	})
	if got := len(other.Days("exp-a")); got != 1 {
		t.Fatalf("rows = %d, want 1", got)
	}
}

func TestDaysHandBackACopy(t *testing.T) {
	st := testStore()
	first := st.Days("exp-a")
	first[0].Units = 999999
	second := st.Days("exp-a")
	if second[0].Units == 999999 {
		t.Fatalf("changing the rows that were handed back reached the store")
	}
}

func TestSegmentsHandBackACopy(t *testing.T) {
	st := New(Seed{
		Experiments: []model.Experiment{
			{ID: "exp-a", Variants: []model.Variant{{ID: "a-control", Control: true}}},
		},
		Segments: []model.Segment{
			{Day: 1, VariantID: "a-control", MetricID: "m-a", Dimension: "channel",
				Value: "app", Units: 100, Events: 10},
		},
	})
	first := st.Segments("exp-a")
	if len(first) != 1 {
		t.Fatalf("segments = %d, want 1", len(first))
	}
	first[0].Units = 999999
	if st.Segments("exp-a")[0].Units == 999999 {
		t.Fatalf("changing the segments that were handed back reached the store")
	}
}

func TestAddDayRecordsAndRaisesTheGeneration(t *testing.T) {
	st := testStore()
	before := st.Generation()
	row := model.Day{Day: 2, VariantID: "a-treat", MetricID: "m-a", Units: 100, Events: 20}
	if err := st.AddDay("exp-a", row); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if st.Generation() != before+1 {
		t.Fatalf("generation = %d, want %d", st.Generation(), before+1)
	}
	rows := st.Days("exp-a")
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	// The rows stay in the order the boards list them.
	for i := 1; i < len(rows); i++ {
		if rows[i-1].Day > rows[i].Day {
			t.Fatalf("rows out of order: %+v", rows)
		}
	}
}

func TestAddDayReplacesTheRowItCovers(t *testing.T) {
	st := testStore()
	row := model.Day{Day: 1, VariantID: "a-treat", MetricID: "m-a", Units: 500, Events: 60}
	if err := st.AddDay("exp-a", row); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	rows := st.Days("exp-a")
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2: the row for day 1 was replaced, not added", len(rows))
	}
	found := false
	for _, r := range rows {
		if r.VariantID == "a-treat" {
			found = true
			if r.Units != 500 || r.Events != 60 {
				t.Fatalf("row = %+v, want the replacement", r)
			}
		}
	}
	if !found {
		t.Fatalf("the replaced row is gone: %+v", rows)
	}
}

func TestAddDayRefusesWhatItCannotFile(t *testing.T) {
	cases := []struct {
		what string
		exp  string
		row  model.Day
		code errs.Code
	}{
		{"unknown experiment", "exp-nope",
			model.Day{Day: 1, VariantID: "a-treat", MetricID: "m-a", Units: 10, Events: 1},
			errs.CodeNotFound},
		{"unknown arm", "exp-a",
			model.Day{Day: 1, VariantID: "nope", MetricID: "m-a", Units: 10, Events: 1},
			errs.CodeBadRequest},
		{"metric the experiment does not collect", "exp-a",
			model.Day{Day: 1, VariantID: "a-treat", MetricID: "m-nope", Units: 10, Events: 1},
			errs.CodeBadRequest},
		{"day zero", "exp-a",
			model.Day{Day: 0, VariantID: "a-treat", MetricID: "m-a", Units: 10, Events: 1},
			errs.CodeBadRequest},
		{"negative units", "exp-a",
			model.Day{Day: 3, VariantID: "a-treat", MetricID: "m-a", Units: -1, Events: 0},
			errs.CodeBadRequest},
		{"more events than units", "exp-a",
			model.Day{Day: 3, VariantID: "a-treat", MetricID: "m-a", Units: 10, Events: 11},
			errs.CodeUnprocessable},
	}
	for _, c := range cases {
		st := testStore()
		before := st.Generation()
		err := st.AddDay(c.exp, c.row)
		if err == nil {
			t.Fatalf("%s: no failure reported", c.what)
		}
		if got := errs.CodeOf(err); got != c.code {
			t.Fatalf("%s: code = %q, want %q (%v)", c.what, got, c.code, err)
		}
		if st.Generation() != before {
			t.Fatalf("%s: a refused write still moved the generation", c.what)
		}
		if len(st.Days("exp-a")) != 2 {
			t.Fatalf("%s: a refused write still landed a row", c.what)
		}
	}
}

func TestStopMarksTheExperimentAndRefusesASecondTime(t *testing.T) {
	st := testStore()
	if err := st.Stop("exp-a"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	exp, err := st.Experiment("exp-a")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exp.State != model.StateStopped {
		t.Fatalf("state = %q, want %q", exp.State, model.StateStopped)
	}
	if exp.Version != 1 {
		t.Fatalf("version = %d, want 1", exp.Version)
	}
	err = st.Stop("exp-a")
	if err == nil {
		t.Fatalf("stopping a stopped experiment reported no failure")
	}
	if got := errs.CodeOf(err); got != errs.CodeConflict {
		t.Fatalf("code = %q, want %q", got, errs.CodeConflict)
	}
	if err := st.Stop("exp-nope"); !errs.NotFound(err) {
		t.Fatalf("stopping an unknown experiment reported %v", err)
	}
}

func TestConcurrentReadsAndWritesDoNotRace(t *testing.T) {
	st := testStore()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for k := 0; k < 40; k++ {
				_ = st.AddDay("exp-a", model.Day{
					Day: n*40 + k + 2, VariantID: "a-treat", MetricID: "m-a",
					Units: 100, Events: int64(k % 100),
				})
			}
		}(i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := 0; k < 40; k++ {
				_, _ = st.Experiment("exp-a")
				_ = st.Days("exp-a")
				_ = st.Metrics()
				_ = st.Generation()
			}
		}()
	}
	wg.Wait()
	if got := st.Generation(); got != 8*40 {
		t.Fatalf("generation = %d, want %d", got, 8*40)
	}
}
