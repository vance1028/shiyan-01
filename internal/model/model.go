// Package model is what an online experiment holds.
//
// Nothing here reads a clock. An experiment is pinned to the day it started and every
// window is counted in days from there, so a run over the same numbers produces the
// same answer on every machine.
package model

import (
	"sort"
	"time"
)

// State is where an experiment stands.
type State string

const (
	StateDraft   State = "draft"
	StateRunning State = "running"
	StateStopped State = "stopped"
)

// Direction says which way a metric is supposed to move.
type Direction string

const (
	// DirectionUp is a metric a treatment is meant to raise, such as a conversion.
	DirectionUp Direction = "up"
	// DirectionDown is a metric a treatment is meant to lower, such as an error rate.
	DirectionDown Direction = "down"
)

// Metric is what an experiment measures.
type Metric struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	EventName string    `json:"event_name"`
	Direction Direction `json:"direction"`
	// Guardrail marks a metric nobody is trying to move: it may not get worse, and a
	// treatment that makes it worse is refused however well it did on the main metric.
	Guardrail bool `json:"guardrail"`
	// Tolerance is how far a guardrail may drift before it counts as worse, in
	// ten-thousandths.
	Tolerance int64 `json:"tolerance"`
}

// Variant is one arm of an experiment.
type Variant struct {
	ID string `json:"id"`
	// Name is what the arm is called on a board.
	Name string `json:"name"`
	// Control marks the arm everything else is compared against.
	Control bool `json:"control"`
	// SplitPer10k is the share of traffic this arm was configured to receive.
	SplitPer10k int64 `json:"split_per_10k"`
}

// Day is one day of one arm of one metric.
type Day struct {
	// Day is the day offset from the experiment's start, counted from 1.
	Day int `json:"day"`
	// VariantID says which arm this row belongs to.
	VariantID string `json:"variant_id"`
	// MetricID says which metric this row counts.
	MetricID string `json:"metric_id"`
	// Units is how many units of analysis were exposed.
	Units int64 `json:"units"`
	// Events is how many of them produced the event.
	Events int64 `json:"events"`
}

// Segment is a cut of one arm's traffic on one day.
type Segment struct {
	Day       int    `json:"day"`
	VariantID string `json:"variant_id"`
	MetricID  string `json:"metric_id"`
	// Dimension is what the cut is by, such as the channel.
	Dimension string `json:"dimension"`
	// Value is which side of the cut this row is.
	Value  string `json:"value"`
	Units  int64  `json:"units"`
	Events int64  `json:"events"`
}

// Experiment is one online experiment.
type Experiment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// StartedOn is the day the experiment began; every day offset counts from it.
	StartedOn time.Time `json:"started_on"`
	// PlannedDays is how long the experiment was registered to run.
	PlannedDays int `json:"planned_days"`
	State       State
	// PrimaryMetric is the metric the decision is made on.
	PrimaryMetric string `json:"primary_metric"`
	// Metrics are every metric this experiment collects, primary and guardrail alike.
	Metrics []string `json:"metrics"`
	// Variants are the arms, control first.
	Variants []Variant `json:"variants"`
	// Checkpoints are the day offsets at which the experiment may be read for a
	// decision. Reading it on any other day is peeking, and peeking is what makes a
	// result that looks significant mean nothing.
	Checkpoints []int `json:"checkpoints"`
	// MinUnits is how many units an arm must have before a decision may be made.
	MinUnits int64 `json:"min_units"`
	// Version rises with every change.
	Version int `json:"version"`
}

// Control is the arm everything else is compared against.
func (e Experiment) Control() (Variant, bool) {
	for _, v := range e.Variants {
		if v.Control {
			return v, true
		}
	}
	return Variant{}, false
}

// Treatments are the arms that are not the control, in the order they are declared.
func (e Experiment) Treatments() []Variant {
	out := make([]Variant, 0, len(e.Variants))
	for _, v := range e.Variants {
		if !v.Control {
			out = append(out, v)
		}
	}
	return out
}

// Variant looks one arm up by id.
func (e Experiment) Variant(id string) (Variant, bool) {
	for _, v := range e.Variants {
		if v.ID == id {
			return v, true
		}
	}
	return Variant{}, false
}

// HasMetric reports whether the experiment collects a metric.
func (e Experiment) HasMetric(id string) bool {
	for _, m := range e.Metrics {
		if m == id {
			return true
		}
	}
	return false
}

// IsCheckpoint reports whether a day offset is one the experiment may be read on.
func (e Experiment) IsCheckpoint(day int) bool {
	for _, c := range e.Checkpoints {
		if c == day {
			return true
		}
	}
	return false
}

// StartedOnText writes the start day the way the boards print it.
func (e Experiment) StartedOnText() string {
	return e.StartedOn.Format("2006-01-02")
}

// SplitTotal is what the configured shares add up to; a sound experiment adds up to
// the whole.
func (e Experiment) SplitTotal() int64 {
	var total int64
	for _, v := range e.Variants {
		total += v.SplitPer10k
	}
	return total
}

// Clone copies the experiment and the slices hanging off it.
func (e Experiment) Clone() Experiment {
	out := e
	out.Metrics = append([]string(nil), e.Metrics...)
	out.Variants = append([]Variant(nil), e.Variants...)
	out.Checkpoints = append([]int(nil), e.Checkpoints...)
	return out
}

// SortDays puts a run of daily rows in the order the boards list them: by day, then
// by arm, then by metric.
func SortDays(all []Day) {
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Day != all[j].Day {
			return all[i].Day < all[j].Day
		}
		if all[i].VariantID != all[j].VariantID {
			return all[i].VariantID < all[j].VariantID
		}
		return all[i].MetricID < all[j].MetricID
	})
}

// SortSegments puts a run of segment rows in the order the boards list them.
func SortSegments(all []Segment) {
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Dimension != all[j].Dimension {
			return all[i].Dimension < all[j].Dimension
		}
		if all[i].Value != all[j].Value {
			return all[i].Value < all[j].Value
		}
		if all[i].VariantID != all[j].VariantID {
			return all[i].VariantID < all[j].VariantID
		}
		return all[i].Day < all[j].Day
	})
}
