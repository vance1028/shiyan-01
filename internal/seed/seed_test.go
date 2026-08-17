package seed

import (
	"testing"

	"shiyan/internal/analysis"
	"shiyan/internal/model"
	"shiyan/internal/num"
)

// expOf finds one experiment in the dataset.
func expOf(t *testing.T, id string) model.Experiment {
	t.Helper()
	for _, e := range Experiments() {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("no experiment %s", id)
	return model.Experiment{}
}

func TestDatasetShape(t *testing.T) {
	if got := len(Metrics()); got != 4 {
		t.Fatalf("metrics = %d, want 4", got)
	}
	if got := len(Experiments()); got != 3 {
		t.Fatalf("experiments = %d, want 3", got)
	}
	if got := len(Days()); got != 168 {
		t.Fatalf("daily rows = %d, want 168", got)
	}
	if got := len(Segments()); got != 56 {
		t.Fatalf("segment rows = %d, want 56", got)
	}
}

func TestEveryArmIdIsUniqueAcrossTheDataset(t *testing.T) {
	seen := map[string]string{}
	for _, e := range Experiments() {
		for _, v := range e.Variants {
			if other, ok := seen[v.ID]; ok {
				t.Fatalf("arm %q is declared by both %s and %s", v.ID, other, e.ID)
			}
			seen[v.ID] = e.ID
		}
	}
}

func TestEverySplitAddsUpToTheWhole(t *testing.T) {
	for _, e := range Experiments() {
		if got := e.SplitTotal(); got != num.Scale {
			t.Fatalf("%s: configured split adds up to %d, want %d", e.ID, got, num.Scale)
		}
		if _, ok := e.Control(); !ok {
			t.Fatalf("%s: no control arm", e.ID)
		}
	}
}

func TestEveryDailyRowBelongsToADeclaredArmAndMetric(t *testing.T) {
	arms := map[string]model.Experiment{}
	for _, e := range Experiments() {
		for _, v := range e.Variants {
			arms[v.ID] = e
		}
	}
	metrics := map[string]bool{}
	for _, m := range Metrics() {
		metrics[m.ID] = true
	}
	for _, d := range Days() {
		e, ok := arms[d.VariantID]
		if !ok {
			t.Fatalf("daily row on undeclared arm %q", d.VariantID)
		}
		if !e.HasMetric(d.MetricID) {
			t.Fatalf("%s does not collect %q", e.ID, d.MetricID)
		}
		if !metrics[d.MetricID] {
			t.Fatalf("undefined metric %q", d.MetricID)
		}
		if d.Events > d.Units {
			t.Fatalf("row %+v has more events than units", d)
		}
	}
}

func TestSegmentsAddUpToTheirArm(t *testing.T) {
	perArm := map[string]int64{}
	for _, d := range Days() {
		if d.MetricID == MetricOrder {
			perArm[d.VariantID] += d.Units
		}
	}
	perCut := map[string]int64{}
	perCutEvents := map[string]int64{}
	for _, g := range Segments() {
		perCut[g.VariantID] += g.Units
		perCutEvents[g.VariantID] += g.Events
	}
	perArmEvents := map[string]int64{}
	for _, d := range Days() {
		if d.MetricID == MetricOrder {
			perArmEvents[d.VariantID] += d.Events
		}
	}
	for arm, units := range perCut {
		if perArm[arm] != units {
			t.Fatalf("arm %s: cuts hold %d units, the arm holds %d", arm, units, perArm[arm])
		}
		if perCutEvents[arm] != perArmEvents[arm] {
			t.Fatalf("arm %s: cuts hold %d events, the arm holds %d",
				arm, perCutEvents[arm], perArmEvents[arm])
		}
	}
}

// The three cases the dataset exists to carry.
func TestCheckoutIsALargeLossOnTheMainMetric(t *testing.T) {
	e := expOf(t, ExpCheckout)
	arms := analysis.Totals(e, Days(), MetricOrder)
	var control, treat analysis.Arm
	for _, a := range arms {
		if a.Control {
			control = a
		} else {
			treat = a
		}
	}
	if control.Units != 42000 || treat.Units != 42000 {
		t.Fatalf("units = %d and %d, want 42000 each", control.Units, treat.Units)
	}
	if control.RatePer10k != 1000 || treat.RatePer10k != 950 {
		t.Fatalf("rates = %d and %d, want 1000 and 950", control.RatePer10k, treat.RatePer10k)
	}
	if !analysis.Large(treat, control) {
		t.Fatalf("this is meant to be a difference large enough to believe")
	}
	if got := analysis.SignOfDifference(treat, control); got != -1 {
		t.Fatalf("sign = %d, want -1", got)
	}
}

func TestSearchHasOneClearWinnerAndOneTooSmallToBelieve(t *testing.T) {
	e := expOf(t, ExpSearch)
	arms := analysis.Totals(e, Days(), MetricCTR)
	byID := map[string]analysis.Arm{}
	for _, a := range arms {
		byID[a.VariantID] = a
	}
	control := byID["search-control"]
	if control.RatePer10k != 1200 {
		t.Fatalf("control rate = %d, want 1200", control.RatePer10k)
	}
	if got := byID["search-a"].RatePer10k; got != 1500 {
		t.Fatalf("search-a rate = %d, want 1500", got)
	}
	if got := byID["search-b"].RatePer10k; got != 1220 {
		t.Fatalf("search-b rate = %d, want 1220", got)
	}
	if !analysis.Large(byID["search-a"], control) {
		t.Fatalf("search-a is meant to be a clear winner")
	}
	if analysis.Large(byID["search-b"], control) {
		t.Fatalf("search-b is meant to be too small to believe")
	}
}

func TestPriceSplitTheTrafficNowhereNearTheConfiguration(t *testing.T) {
	e := expOf(t, ExpPrice)
	arms := analysis.Totals(e, Days(), MetricOrder)
	if got := analysis.CheckSRM(e, arms); !got.Mismatch {
		t.Fatalf("exp-price is meant to have a sample ratio mismatch: %+v", got)
	}
	crash := analysis.Totals(e, Days(), MetricCrash)
	byID := map[string]analysis.Arm{}
	for _, a := range crash {
		byID[a.VariantID] = a
	}
	if byID["price-control"].RatePer10k != 100 || byID["price-treat"].RatePer10k != 150 {
		t.Fatalf("crash rates = %d and %d, want 100 and 150",
			byID["price-control"].RatePer10k, byID["price-treat"].RatePer10k)
	}
}
