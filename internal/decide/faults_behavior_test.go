package decide

import (
	"testing"

	"shiyan/internal/model"
	"shiyan/internal/seed"
	"shiyan/internal/store"
)

// The collection of faults is counted, not read: a run is sound when there is nothing
// in it. So a metric that analysed cleanly must put nothing there. Recording the
// outcome of every metric, including the metrics that were fine, turns every run into a
// faulted one and gives the caller a list of problems none of which can be named.

func inputFor(t *testing.T, experimentID string, day int) Input {
	t.Helper()
	st := store.New(seed.Data())
	exp, err := st.Experiment(experimentID)
	if err != nil {
		t.Fatalf("experiment %s: %v", experimentID, err)
	}
	metrics := map[string]model.Metric{}
	for _, m := range st.Metrics() {
		metrics[m.ID] = m
	}
	return Input{Experiment: *exp, Metrics: metrics, Days: st.Days(experimentID), Day: day}
}

func TestFaultsAreEmptyWhenEveryMetricAnalyses(t *testing.T) {
	for _, one := range []struct {
		id  string
		day int
	}{
		{seed.ExpCheckout, 14},
		{seed.ExpSearch, 14},
		{seed.ExpPrice, 7},
	} {
		got := Run(inputFor(t, one.id, one.day))
		if len(got.Faults) != 0 {
			t.Fatalf("%s day %d: %d faults recorded on a sound run: %v",
				one.id, one.day, len(got.Faults), got.Faults)
		}
		if !got.Clean() {
			t.Fatalf("%s day %d: run reported as not clean while nothing is wrong", one.id, one.day)
		}
		if len(got.FaultedMetrics()) != 0 {
			t.Fatalf("%s day %d: faulted metrics = %v", one.id, one.day, got.FaultedMetrics())
		}
	}
}

func TestFaultsCarryAReasonForEveryEntry(t *testing.T) {
	// Day zero has no traffic at all behind it, so every metric really is unanalysable
	// and every entry must say why.
	got := Run(inputFor(t, seed.ExpCheckout, 0))
	if len(got.Faults) == 0 {
		t.Fatalf("a day with no traffic must record faults")
	}
	for id, reason := range got.Faults {
		if reason == "" {
			t.Fatalf("metric %q was recorded as faulted with nothing to say", id)
		}
	}
	if got.Clean() {
		t.Fatalf("a run with faults is not clean")
	}
}

func TestFaultsNameOnlyTheMetricsThatFailed(t *testing.T) {
	// One metric the experiment collects is not defined at all, so exactly that one
	// must be recorded and the other must not.
	in := inputFor(t, seed.ExpCheckout, 14)
	in.Experiment.Metrics = append(in.Experiment.Metrics, "m-missing")
	got := Run(in)
	if len(got.Faults) != 1 {
		t.Fatalf("faults = %v, want exactly one entry for m-missing", got.Faults)
	}
	if _, ok := got.Faults["m-missing"]; !ok {
		t.Fatalf("faults = %v, want an entry for m-missing", got.Faults)
	}
	if reason := got.Faults["m-missing"]; reason == "" {
		t.Fatalf("m-missing was recorded with nothing to say")
	}
	if _, ok := got.Faults[seed.MetricOrder]; ok {
		t.Fatalf("the primary metric analysed cleanly and must not be recorded: %v", got.Faults)
	}
}

func TestFaultsDoNotDependOnHowManyMetricsAreCollected(t *testing.T) {
	// Adding a second metric that is fine must not add anything to the collection.
	one := Run(inputFor(t, seed.ExpCheckout, 14))
	other := Run(inputFor(t, seed.ExpSearch, 14))
	if len(one.Faults) != 0 || len(other.Faults) != 0 {
		t.Fatalf("faults: checkout %v, search %v", one.Faults, other.Faults)
	}
	in := inputFor(t, seed.ExpCheckout, 14)
	in.Experiment.Metrics = []string{seed.MetricOrder}
	fewer := Run(in)
	if len(fewer.Faults) != 0 {
		t.Fatalf("with one metric the faults are %v", fewer.Faults)
	}
}

// A verdict is still reached on a sound run: this passes either way and is the control
// for everything above.
func TestFaultsCleanRunStillReachesAVerdict(t *testing.T) {
	got := Run(inputFor(t, seed.ExpCheckout, 14))
	if len(got.Calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(got.Calls))
	}
	if got.Calls[0].Verdict != VerdictLoss {
		t.Fatalf("verdict = %q, want %q", got.Calls[0].Verdict, VerdictLoss)
	}
}
