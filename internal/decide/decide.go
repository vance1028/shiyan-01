// Package decide turns an experiment's numbers into a verdict.
//
// A verdict is refused for reasons that have nothing to do with the numbers: the day
// being read is not one of the pre-registered checkpoints, an arm has not collected
// enough units yet, the traffic did not split the way it was configured to, or a
// guardrail metric got worse. Those refusals are collected per metric, and a run is
// clean when there is nothing in that collection - so nothing may be put into it
// unless something is actually wrong. An entry that holds no failure still counts as
// an entry, and a collection that is counted rather than read will then report
// trouble that nobody can name.
package decide

import (
	"sort"

	"shiyan/internal/analysis"
	"shiyan/internal/errs"
	"shiyan/internal/model"
)

// Verdict is what an experiment is called once the numbers are in.
type Verdict string

const (
	// VerdictWin is a treatment that moved the primary metric the right way by more
	// than chance would explain.
	VerdictWin Verdict = "win"
	// VerdictLoss is a treatment that moved it the wrong way by more than chance
	// would explain.
	VerdictLoss Verdict = "loss"
	// VerdictFlat is a difference chance would explain.
	VerdictFlat Verdict = "flat"
	// VerdictBlocked is a treatment that may not be called at all yet.
	VerdictBlocked Verdict = "blocked"
)

// Guardrail is one guardrail metric's standing for one treatment.
type Guardrail struct {
	MetricID string `json:"metric_id"`
	Name     string `json:"name"`
	// DriftPer10k is how far the treatment moved the metric, in ten-thousandths.
	DriftPer10k int64 `json:"drift_per_10k"`
	// TolerancePer10k is how far it was allowed to move.
	TolerancePer10k int64 `json:"tolerance_per_10k"`
	// Breached reports a guardrail that moved further the wrong way than allowed.
	Breached bool `json:"breached"`
}

// Call is the verdict on one treatment.
type Call struct {
	VariantID  string              `json:"variant_id"`
	Name       string              `json:"name"`
	Verdict    Verdict             `json:"verdict"`
	Primary    analysis.Comparison `json:"primary"`
	Guardrails []Guardrail         `json:"guardrails"`
	// Blockers are the reasons a verdict could not be reached, in the order they are
	// checked. An empty list means nothing stood in the way.
	Blockers []string `json:"blockers"`
}

// Result is the verdict on a whole experiment on one day.
type Result struct {
	ExperimentID string `json:"experiment_id"`
	Day          int    `json:"day"`
	Checkpoint   bool   `json:"checkpoint"`
	Calls        []Call `json:"calls"`
	// Faults are the metrics whose numbers could not be analysed at all, by metric
	// id. A sound run leaves this empty.
	Faults map[string]string `json:"faults,omitempty"`
}

// Clean reports whether the run turned up nothing that stops it being read.
func (r Result) Clean() bool {
	return len(r.Faults) == 0
}

// FaultedMetrics lists the metrics that could not be analysed, in id order.
func (r Result) FaultedMetrics() []string {
	out := make([]string, 0, len(r.Faults))
	for id := range r.Faults {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Input is everything a verdict is worked out from.
type Input struct {
	Experiment model.Experiment
	Metrics    map[string]model.Metric
	Days       []model.Day
	// Day is the day offset being read.
	Day int
}

// Run works out the verdict on every treatment.
//
// Every metric the experiment collects is analysed. A metric that cannot be analysed
// is recorded in Faults; a metric that analyses cleanly puts nothing there, because
// Faults is counted to decide whether the run is sound.
func Run(in Input) Result {
	out := Result{
		ExperimentID: in.Experiment.ID,
		Day:          in.Day,
		Checkpoint:   in.Experiment.IsCheckpoint(in.Day),
		Faults:       map[string]string{},
	}
	upTo := daysUpTo(in.Days, in.Day)

	for _, metricID := range in.Experiment.Metrics {
		if err := checkMetric(in, upTo, metricID); err != nil {
			out.Faults[metricID] = err.Error()
		}
	}

	primary := in.Metrics[in.Experiment.PrimaryMetric]
	primaryArms := analysis.Totals(in.Experiment, upTo, in.Experiment.PrimaryMetric)
	control, hasControl := controlArm(primaryArms)
	srm := analysis.CheckSRM(in.Experiment, primaryArms)

	for _, arm := range primaryArms {
		if arm.Control {
			continue
		}
		call := Call{VariantID: arm.VariantID, Name: arm.Name, Blockers: []string{}}
		if !hasControl {
			call.Verdict = VerdictBlocked
			call.Blockers = append(call.Blockers, "no control arm is declared")
			out.Calls = append(out.Calls, call)
			continue
		}
		call.Primary = analysis.Compare(arm, control, primary.Direction)
		call.Guardrails = guardrails(in, upTo, arm.VariantID)

		if !out.Checkpoint {
			call.Blockers = append(call.Blockers,
				"day is not a registered checkpoint")
		}
		if arm.Units < in.Experiment.MinUnits || control.Units < in.Experiment.MinUnits {
			call.Blockers = append(call.Blockers, "arm has not reached the minimum units")
		}
		if srm.Mismatch {
			call.Blockers = append(call.Blockers, "traffic did not split as configured")
		}
		for _, g := range call.Guardrails {
			if g.Breached {
				call.Blockers = append(call.Blockers, "guardrail "+g.MetricID+" got worse")
			}
		}

		switch {
		case len(call.Blockers) > 0:
			call.Verdict = VerdictBlocked
		case call.Primary.Significant:
			call.Verdict = VerdictWin
		case call.Primary.Large:
			// Large but pointing the wrong way is exactly what a loss is.
			call.Verdict = VerdictLoss
		default:
			call.Verdict = VerdictFlat
		}
		out.Calls = append(out.Calls, call)
	}
	return out
}

// checkMetric reports why a metric cannot be analysed, or nil when it can.
func checkMetric(in Input, days []model.Day, metricID string) error {
	if _, ok := in.Metrics[metricID]; !ok {
		return errs.New(errs.CodeUnprocessable, "metric %q is not defined", metricID)
	}
	arms := analysis.Totals(in.Experiment, days, metricID)
	seen := 0
	for _, a := range arms {
		if a.Units > 0 {
			seen++
		}
	}
	if seen == 0 {
		return errs.New(errs.CodeUnprocessable, "metric %q has no traffic yet", metricID)
	}
	if seen < len(arms) {
		return errs.New(errs.CodeUnprocessable,
			"metric %q is missing traffic on %d of %d arms", metricID, len(arms)-seen, len(arms))
	}
	return nil
}

// guardrails works out where every guardrail metric stands for one treatment.
func guardrails(in Input, days []model.Day, variantID string) []Guardrail {
	out := make([]Guardrail, 0, 2)
	ids := append([]string(nil), in.Experiment.Metrics...)
	sort.Strings(ids)
	for _, id := range ids {
		m, ok := in.Metrics[id]
		if !ok || !m.Guardrail {
			continue
		}
		arms := analysis.Totals(in.Experiment, days, id)
		control, hasControl := controlArm(arms)
		var treat analysis.Arm
		for _, a := range arms {
			if a.VariantID == variantID {
				treat = a
			}
		}
		if !hasControl || treat.Units == 0 {
			continue
		}
		cmp := analysis.Compare(treat, control, m.Direction)
		// A guardrail is worse when it moved against its own direction by more than
		// the tolerance allows.
		drift := cmp.AbsLiftPer10k
		worse := drift
		if m.Direction == model.DirectionUp {
			worse = -drift
		}
		out = append(out, Guardrail{
			MetricID:        id,
			Name:            m.Name,
			DriftPer10k:     drift,
			TolerancePer10k: m.Tolerance,
			Breached:        worse > m.Tolerance,
		})
	}
	return out
}

// controlArm picks the control out of a run of arms.
func controlArm(arms []analysis.Arm) (analysis.Arm, bool) {
	for _, a := range arms {
		if a.Control {
			return a, true
		}
	}
	return analysis.Arm{}, false
}

// daysUpTo keeps the rows on or before a day offset.
func daysUpTo(all []model.Day, day int) []model.Day {
	out := make([]model.Day, 0, len(all))
	for _, d := range all {
		if d.Day <= day {
			out = append(out, d)
		}
	}
	return out
}
