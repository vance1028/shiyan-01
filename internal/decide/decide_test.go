package decide

import (
	"testing"

	"shiyan/internal/analysis"
	"shiyan/internal/seed"
)

// callFor picks one treatment's verdict out of a result.
func callFor(t *testing.T, r Result, variantID string) Call {
	t.Helper()
	for _, c := range r.Calls {
		if c.VariantID == variantID {
			return c
		}
	}
	t.Fatalf("no call for %s in %+v", variantID, r.Calls)
	return Call{}
}

func TestRunCallsALargeDropALoss(t *testing.T) {
	got := Run(inputFor(t, seed.ExpCheckout, 14))
	if !got.Checkpoint {
		t.Fatalf("day 14 is a registered checkpoint of %s", seed.ExpCheckout)
	}
	call := callFor(t, got, "checkout-treat")
	if len(call.Blockers) != 0 {
		t.Fatalf("blockers = %v, want none", call.Blockers)
	}
	if call.Verdict != VerdictLoss {
		t.Fatalf("verdict = %q, want %q (%+v)", call.Verdict, VerdictLoss, call.Primary)
	}
	if call.Primary.AbsLiftPer10k != -50 {
		t.Fatalf("AbsLiftPer10k = %d, want -50", call.Primary.AbsLiftPer10k)
	}
	if call.Primary.Direction != analysis.DirectionDown {
		t.Fatalf("direction = %q, want %q", call.Primary.Direction, analysis.DirectionDown)
	}
}

func TestRunNeverCallsTheControl(t *testing.T) {
	for _, one := range []struct {
		id   string
		day  int
		want int
	}{
		{seed.ExpCheckout, 14, 1},
		{seed.ExpSearch, 14, 2},
		{seed.ExpPrice, 7, 1},
	} {
		got := Run(inputFor(t, one.id, one.day))
		if len(got.Calls) != one.want {
			t.Fatalf("%s: calls = %d, want %d", one.id, len(got.Calls), one.want)
		}
		for _, c := range got.Calls {
			if c.Primary.Control.VariantID == c.VariantID {
				t.Fatalf("%s: %s was compared against itself", one.id, c.VariantID)
			}
			if !c.Primary.Control.Control {
				t.Fatalf("%s: %s was not compared against the control: %+v",
					one.id, c.VariantID, c.Primary.Control)
			}
		}
	}
}

func TestRunSeparatesAWinFromADifferenceTooSmallToBelieve(t *testing.T) {
	got := Run(inputFor(t, seed.ExpSearch, 14))
	win := callFor(t, got, "search-a")
	if len(win.Blockers) != 0 {
		t.Fatalf("search-a blockers = %v, want none", win.Blockers)
	}
	if win.Verdict != VerdictWin {
		t.Fatalf("search-a verdict = %q, want %q (%+v)", win.Verdict, VerdictWin, win.Primary)
	}
	if win.Primary.AbsLiftPer10k != 300 {
		t.Fatalf("search-a lift = %d, want 300", win.Primary.AbsLiftPer10k)
	}

	flat := callFor(t, got, "search-b")
	if flat.Verdict != VerdictFlat {
		t.Fatalf("search-b verdict = %q, want %q (%+v)", flat.Verdict, VerdictFlat, flat.Primary)
	}
	if flat.Primary.Large {
		t.Fatalf("search-b moved the metric by too little to believe: %+v", flat.Primary)
	}
	if flat.Primary.Direction != analysis.DirectionUp {
		t.Fatalf("search-b direction = %q, want %q", flat.Primary.Direction, analysis.DirectionUp)
	}
}

func TestRunRefusesAnExperimentThatSplitWronglyAndBrokeAGuardrail(t *testing.T) {
	got := Run(inputFor(t, seed.ExpPrice, 7))
	call := callFor(t, got, "price-treat")
	if call.Verdict != VerdictBlocked {
		t.Fatalf("verdict = %q, want %q", call.Verdict, VerdictBlocked)
	}
	if len(call.Blockers) != 2 {
		t.Fatalf("blockers = %v, want exactly two", call.Blockers)
	}
	if call.Blockers[0] != "traffic did not split as configured" {
		t.Fatalf("first blocker = %q", call.Blockers[0])
	}
	if call.Blockers[1] != "guardrail "+seed.MetricCrash+" got worse" {
		t.Fatalf("second blocker = %q", call.Blockers[1])
	}
}

func TestRunRefusesADayThatIsNotACheckpoint(t *testing.T) {
	got := Run(inputFor(t, seed.ExpCheckout, 13))
	if got.Checkpoint {
		t.Fatalf("day 13 is not a registered checkpoint")
	}
	call := callFor(t, got, "checkout-treat")
	if call.Verdict != VerdictBlocked {
		t.Fatalf("verdict = %q, want %q", call.Verdict, VerdictBlocked)
	}
	if len(call.Blockers) == 0 || call.Blockers[0] != "day is not a registered checkpoint" {
		t.Fatalf("blockers = %v", call.Blockers)
	}
}

func TestRunRefusesAnArmThatHasNotCollectedEnoughUnits(t *testing.T) {
	// Day 7 is a checkpoint of exp-search, but each arm has taken 14000 units by then
	// against a minimum of 15000, so there is nothing to call yet.
	got := Run(inputFor(t, seed.ExpSearch, 7))
	if !got.Checkpoint {
		t.Fatalf("day 7 is a registered checkpoint")
	}
	call := callFor(t, got, "search-a")
	if call.Verdict != VerdictBlocked {
		t.Fatalf("verdict = %q, want %q (%+v)", call.Verdict, VerdictBlocked, call)
	}
	found := false
	for _, b := range call.Blockers {
		if b == "arm has not reached the minimum units" {
			found = true
		}
	}
	if !found {
		t.Fatalf("blockers = %v, want the minimum units among them", call.Blockers)
	}
}

func TestRunReportsGuardrailsEvenWhenNoneWasBreached(t *testing.T) {
	got := Run(inputFor(t, seed.ExpSearch, 14))
	call := callFor(t, got, "search-a")
	if len(call.Guardrails) != 1 {
		t.Fatalf("guardrails = %+v, want one", call.Guardrails)
	}
	g := call.Guardrails[0]
	if g.MetricID != seed.MetricLatency {
		t.Fatalf("guardrail = %q, want %q", g.MetricID, seed.MetricLatency)
	}
	// The latency guardrail sits exactly on its tolerance, which is allowed.
	if g.DriftPer10k != 10 || g.TolerancePer10k != 10 {
		t.Fatalf("drift/tolerance = %d/%d, want 10/10", g.DriftPer10k, g.TolerancePer10k)
	}
	if g.Breached {
		t.Fatalf("a guardrail exactly on its tolerance has not been breached: %+v", g)
	}
}

func TestRunGuardrailsComeInIDOrder(t *testing.T) {
	got := Run(inputFor(t, seed.ExpCheckout, 14))
	call := callFor(t, got, "checkout-treat")
	for i := 1; i < len(call.Guardrails); i++ {
		if call.Guardrails[i-1].MetricID >= call.Guardrails[i].MetricID {
			t.Fatalf("guardrails out of order: %+v", call.Guardrails)
		}
	}
	if len(call.Guardrails) != 1 || call.Guardrails[0].MetricID != seed.MetricCrash {
		t.Fatalf("guardrails = %+v, want just %s", call.Guardrails, seed.MetricCrash)
	}
	if call.Guardrails[0].DriftPer10k != 0 || call.Guardrails[0].Breached {
		t.Fatalf("the crash rate did not move on this experiment: %+v", call.Guardrails[0])
	}
}

func TestRunOnlyCountsTheDaysUpToTheOneBeingRead(t *testing.T) {
	seven := Run(inputFor(t, seed.ExpCheckout, 7))
	fourteen := Run(inputFor(t, seed.ExpCheckout, 14))
	early := callFor(t, seven, "checkout-treat").Primary.Treatment.Units
	late := callFor(t, fourteen, "checkout-treat").Primary.Treatment.Units
	if early != 21000 {
		t.Fatalf("units up to day 7 = %d, want 21000", early)
	}
	if late != 42000 {
		t.Fatalf("units up to day 14 = %d, want 42000", late)
	}
}

func TestRunWithNoControlArmRefusesEveryTreatment(t *testing.T) {
	in := inputFor(t, seed.ExpCheckout, 14)
	for i := range in.Experiment.Variants {
		in.Experiment.Variants[i].Control = false
	}
	got := Run(in)
	if len(got.Calls) != 2 {
		t.Fatalf("calls = %d, want 2 now that no arm is the control", len(got.Calls))
	}
	for _, c := range got.Calls {
		if c.Verdict != VerdictBlocked {
			t.Fatalf("%s: verdict = %q, want %q", c.VariantID, c.Verdict, VerdictBlocked)
		}
		if len(c.Blockers) != 1 || c.Blockers[0] != "no control arm is declared" {
			t.Fatalf("%s: blockers = %v", c.VariantID, c.Blockers)
		}
	}
}

func TestFaultedMetricsAreListedInIDOrder(t *testing.T) {
	got := Run(inputFor(t, seed.ExpCheckout, 0))
	list := got.FaultedMetrics()
	if len(list) != 2 {
		t.Fatalf("faulted metrics = %v, want two", list)
	}
	for i := 1; i < len(list); i++ {
		if list[i-1] >= list[i] {
			t.Fatalf("faulted metrics out of order: %v", list)
		}
	}
}
