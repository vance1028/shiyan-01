package analysis

import (
	"testing"

	"shiyan/internal/model"
	"shiyan/internal/seed"
)

// experimentByID pulls one experiment out of the shipped dataset.
func experimentByID(t *testing.T, id string) model.Experiment {
	t.Helper()
	for _, e := range seed.Experiments() {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("the dataset has no experiment %s", id)
	return model.Experiment{}
}

func TestTotalsAddUpEveryDayOfTheNamedMetric(t *testing.T) {
	exp := experimentByID(t, seed.ExpCheckout)
	arms := Totals(exp, seed.Days(), seed.MetricOrder)
	if len(arms) != 2 {
		t.Fatalf("arms = %d, want 2", len(arms))
	}
	want := map[string]struct {
		units, events, rate int64
		control             bool
	}{
		"checkout-control": {42000, 4200, 1000, true},
		"checkout-treat":   {42000, 3990, 950, false},
	}
	for _, a := range arms {
		w, ok := want[a.VariantID]
		if !ok {
			t.Fatalf("unexpected arm %q", a.VariantID)
		}
		if a.Units != w.units || a.Events != w.events {
			t.Fatalf("%s: units/events = %d/%d, want %d/%d",
				a.VariantID, a.Units, a.Events, w.units, w.events)
		}
		if a.RatePer10k != w.rate {
			t.Fatalf("%s: rate = %d, want %d", a.VariantID, a.RatePer10k, w.rate)
		}
		if a.Control != w.control {
			t.Fatalf("%s: control = %v, want %v", a.VariantID, a.Control, w.control)
		}
	}
}

func TestTotalsKeepTheArmsInTheOrderTheyWereDeclared(t *testing.T) {
	exp := experimentByID(t, seed.ExpSearch)
	arms := Totals(exp, seed.Days(), seed.MetricCTR)
	want := []string{"search-control", "search-a", "search-b"}
	if len(arms) != len(want) {
		t.Fatalf("arms = %d, want %d", len(arms), len(want))
	}
	for i := range want {
		if arms[i].VariantID != want[i] {
			t.Fatalf("arm %d = %q, want %q", i, arms[i].VariantID, want[i])
		}
	}
}

func TestTotalsIgnoreRowsOfOtherMetricsAndOtherExperiments(t *testing.T) {
	exp := experimentByID(t, seed.ExpCheckout)
	// The whole dataset is handed in, including the other experiments' rows.
	arms := Totals(exp, seed.Days(), seed.MetricCrash)
	for _, a := range arms {
		if a.Units != 42000 || a.Events != 420 {
			t.Fatalf("%s: units/events = %d/%d, want 42000/420",
				a.VariantID, a.Units, a.Events)
		}
		if a.RatePer10k != 100 {
			t.Fatalf("%s: crash rate = %d, want 100", a.VariantID, a.RatePer10k)
		}
	}
}

func TestTotalsOfAMetricNobodyCollectedAreEmptyArms(t *testing.T) {
	exp := experimentByID(t, seed.ExpCheckout)
	arms := Totals(exp, seed.Days(), "m-nope")
	if len(arms) != 2 {
		t.Fatalf("arms = %d, want 2", len(arms))
	}
	for _, a := range arms {
		if a.Units != 0 || a.Events != 0 || a.RatePer10k != 0 {
			t.Fatalf("%s: %+v, want an empty arm", a.VariantID, a)
		}
	}
}

func TestCompareReportsBothLifts(t *testing.T) {
	treat := armOf("treat", false, 4201, 28000)
	control := armOf("control", true, 3361, 28000)
	got := Compare(treat, control, model.DirectionUp)
	if got.Treatment.RatePer10k != 1500 || got.Control.RatePer10k != 1200 {
		t.Fatalf("rates = %d and %d, want 1500 and 1200",
			got.Treatment.RatePer10k, got.Control.RatePer10k)
	}
	if got.AbsLiftPer10k != 300 {
		t.Fatalf("AbsLiftPer10k = %d, want 300", got.AbsLiftPer10k)
	}
	// 300 out of a control of 1200 is a quarter, that is 2500 ten-thousandths.
	if got.RelLiftPer10k != 2500 {
		t.Fatalf("RelLiftPer10k = %d, want 2500", got.RelLiftPer10k)
	}
	if !got.Large || !got.Significant || got.Direction != DirectionUp {
		t.Fatalf("comparison = %+v", got)
	}
}

func TestCompareAgainstAControlThatConvertedNobody(t *testing.T) {
	treat := armOf("treat", false, 100, 1000)
	control := armOf("control", true, 0, 1000)
	got := Compare(treat, control, model.DirectionUp)
	if got.RelLiftPer10k != 0 {
		t.Fatalf("RelLiftPer10k = %d, want 0 when the control has no rate to be a share of",
			got.RelLiftPer10k)
	}
	if got.AbsLiftPer10k != 1000 {
		t.Fatalf("AbsLiftPer10k = %d, want 1000", got.AbsLiftPer10k)
	}
	if got.Direction != DirectionUp {
		t.Fatalf("Direction = %q, want %q", got.Direction, DirectionUp)
	}
}

func TestLargeIsFalseWhenNobodyConvertedAtAll(t *testing.T) {
	a := armOf("a", false, 0, 1000)
	b := armOf("b", true, 0, 1000)
	if Large(a, b) {
		t.Fatalf("two arms with no events cannot make a large difference")
	}
	// And when everybody converted, which is the other degenerate end.
	c := armOf("c", false, 1000, 1000)
	d := armOf("d", true, 1000, 1000)
	if Large(c, d) {
		t.Fatalf("two arms that both converted everyone cannot differ")
	}
}

func TestLargeGrowsWithTheTrafficBehindTheSameRates(t *testing.T) {
	// The same pair of rates, 10.00 per cent against 9.50, at four sizes: the
	// magnitude has to cross the threshold somewhere and stay across it.
	crossed := false
	for _, units := range []int64{1000, 5000, 20000, 42000, 200000} {
		treat := armOf("treat", false, units*95/1000, units)
		control := armOf("control", true, units*100/1000, units)
		large := Large(treat, control)
		if large {
			crossed = true
		} else if crossed {
			t.Fatalf("units %d: the difference stopped being large as traffic grew", units)
		}
	}
	if !crossed {
		t.Fatalf("a fifty point drop never became large, even at 200000 units per arm")
	}
}

func TestCheckSRMOnASplitThatMatches(t *testing.T) {
	exp := experimentByID(t, seed.ExpCheckout)
	arms := Totals(exp, seed.Days(), seed.MetricOrder)
	got := CheckSRM(exp, arms)
	if got.TotalUnits != 84000 {
		t.Fatalf("TotalUnits = %d, want 84000", got.TotalUnits)
	}
	if got.Mismatch {
		t.Fatalf("an even split of even traffic is not a mismatch: %+v", got)
	}
	if len(got.Arms) != 2 {
		t.Fatalf("arms = %d, want 2", len(got.Arms))
	}
	for _, a := range got.Arms {
		if a.ExpectedUnits != 42000 || a.ObservedUnits != 42000 {
			t.Fatalf("%s: observed/expected = %d/%d, want 42000/42000",
				a.VariantID, a.ObservedUnits, a.ExpectedUnits)
		}
		if a.DriftPer10k != 0 {
			t.Fatalf("%s: drift = %d, want 0", a.VariantID, a.DriftPer10k)
		}
	}
	if got.Threshold != [2]int64{ConfidenceNum, ConfidenceDen} {
		t.Fatalf("threshold = %v", got.Threshold)
	}
}

func TestCheckSRMOnASplitThatDoesNot(t *testing.T) {
	exp := experimentByID(t, seed.ExpPrice)
	arms := Totals(exp, seed.Days(), seed.MetricOrder)
	got := CheckSRM(exp, arms)
	if !got.Mismatch {
		t.Fatalf("14000 against 18200 on a half-and-half split is a mismatch: %+v", got)
	}
	if got.TotalUnits != 32200 {
		t.Fatalf("TotalUnits = %d, want 32200", got.TotalUnits)
	}
	// The worst arm is the one furthest from its configured share, and both are the
	// same distance out here, so it is enough that one of them was picked.
	if got.Worst.VariantID == "" {
		t.Fatalf("no worst arm was reported: %+v", got)
	}
	if got.Worst.DriftPer10k == 0 {
		t.Fatalf("the worst arm drifted by nothing: %+v", got.Worst)
	}
}

func TestCheckSRMOfAThreeArmSplitThatMatches(t *testing.T) {
	exp := experimentByID(t, seed.ExpSearch)
	arms := Totals(exp, seed.Days(), seed.MetricCTR)
	got := CheckSRM(exp, arms)
	if got.Mismatch {
		t.Fatalf("an even three-way split is not a mismatch: %+v", got)
	}
	if len(got.Arms) != 3 {
		t.Fatalf("arms = %d, want 3", len(got.Arms))
	}
	var total int64
	for _, a := range got.Arms {
		total += a.ObservedUnits
	}
	if total != got.TotalUnits {
		t.Fatalf("the arms observed %d units against a total of %d", total, got.TotalUnits)
	}
}

func TestCheckSRMWithNoTrafficAtAll(t *testing.T) {
	exp := experimentByID(t, seed.ExpCheckout)
	got := CheckSRM(exp, Totals(exp, nil, seed.MetricOrder))
	if got.TotalUnits != 0 {
		t.Fatalf("TotalUnits = %d, want 0", got.TotalUnits)
	}
	if got.Mismatch {
		t.Fatalf("no traffic cannot have split wrongly: %+v", got)
	}
	if len(got.Arms) != 0 {
		t.Fatalf("arms = %d, want none", len(got.Arms))
	}
}
