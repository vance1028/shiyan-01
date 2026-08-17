package store

import (
	"testing"

	"shiyan/internal/errs"
	"shiyan/internal/model"
)

// A lookup has two outcomes: it found the thing and hands it back, or it did not and
// says so. Handing back nothing while reporting no failure is a third outcome nobody
// checks for: a caller that has already asked "did this fail" and been told no goes
// straight on to use what it was given.

func testStore() *Store {
	return New(Seed{
		Metrics: []model.Metric{
			{ID: "m-a", Name: "A", Direction: model.DirectionUp},
		},
		Experiments: []model.Experiment{
			{
				ID: "exp-a", Name: "A", PrimaryMetric: "m-a", Metrics: []string{"m-a"},
				Variants: []model.Variant{
					{ID: "a-control", Name: "control", Control: true, SplitPer10k: 5000},
					{ID: "a-treat", Name: "treat", SplitPer10k: 5000},
				},
				Checkpoints: []int{7}, MinUnits: 10, State: model.StateRunning,
			},
		},
		Days: []model.Day{
			{Day: 1, VariantID: "a-control", MetricID: "m-a", Units: 100, Events: 10},
			{Day: 1, VariantID: "a-treat", MetricID: "m-a", Units: 100, Events: 12},
		},
	})
}

func TestLookupHandsBackWhatItFound(t *testing.T) {
	st := testStore()
	got, err := st.Experiment("exp-a")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil {
		t.Fatalf("no experiment handed back and no failure reported")
	}
	if got.ID != "exp-a" || len(got.Variants) != 2 {
		t.Fatalf("experiment = %+v", got)
	}
}

func TestLookupOfSomethingAbsentReportsIt(t *testing.T) {
	st := testStore()
	for _, id := range []string{"nope", "", "exp-b", "EXP-A"} {
		got, err := st.Experiment(id)
		if err == nil {
			t.Fatalf("id %q: no failure reported", id)
		}
		if got != nil {
			t.Fatalf("id %q: an experiment was handed back alongside the failure: %+v", id, got)
		}
		if !errs.NotFound(err) {
			t.Fatalf("id %q: failure is %v, want a not-found", id, err)
		}
	}
}

// The shape every caller relies on: exactly one of the two outcomes, never neither.
func TestLookupNeverHandsBackNothingWithoutAFailure(t *testing.T) {
	st := testStore()
	for _, id := range []string{"exp-a", "nope", "", "a-control", "m-a"} {
		got, err := st.Experiment(id)
		if err == nil && got == nil {
			t.Fatalf("id %q: nothing handed back and nothing reported wrong", id)
		}
		if err != nil && got != nil {
			t.Fatalf("id %q: something handed back alongside a failure", id)
		}
	}
}

// What a caller actually does with it: check the failure, then use the value.
func TestLookupIsSafeToUseAfterCheckingTheFailure(t *testing.T) {
	st := testStore()
	for _, id := range []string{"exp-a", "nope"} {
		exp, err := st.Experiment(id)
		if err != nil {
			continue
		}
		// Reached only when no failure was reported, so this must be usable.
		if exp.PrimaryMetric == "" {
			t.Fatalf("id %q: handed back an experiment with no primary metric", id)
		}
		if _, ok := exp.Control(); !ok {
			t.Fatalf("id %q: handed back an experiment with no control arm", id)
		}
	}
}

func TestLookupHandsBackACopy(t *testing.T) {
	st := testStore()
	first, err := st.Experiment("exp-a")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	first.Name = "changed"
	first.Variants[0].Name = "changed"
	second, err := st.Experiment("exp-a")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if second.Name != "A" || second.Variants[0].Name != "control" {
		t.Fatalf("changing what was handed back reached the store: %+v", second)
	}
}

// The other lookups keep the same shape, and metrics are the control here: they hand
// back a value rather than a pointer, so the question cannot even arise.
func TestLookupOfAMetricKeepsTheSameShape(t *testing.T) {
	st := testStore()
	if _, err := st.Metric("m-a"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := st.Metric("nope"); err == nil {
		t.Fatalf("a missing metric reported no failure")
	} else if !errs.NotFound(err) {
		t.Fatalf("failure is %v, want a not-found", err)
	}
}
