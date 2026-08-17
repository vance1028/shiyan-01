// Package seed is the dataset the service ships with.
//
// Three experiments, pinned to fixed start days and fixed daily counts, so every board
// prints the same digits on every machine. The numbers are chosen so that each of the
// service's decisions has a case that exercises it:
//
//   - exp-checkout is a treatment that lost, and lost by a margin large enough to
//     believe. It is the case that separates "the difference is large" from "the
//     treatment won", because those two are the same number once the statistic is
//     squared.
//   - exp-search is a three-arm test where one treatment won clearly and the other
//     moved the metric by too little to believe, on a split that matches what was
//     configured.
//   - exp-price split its traffic nowhere near the way it was configured and made a
//     guardrail worse, so it is refused twice over however its primary metric reads.
//
// Daily counts vary day to day, which is what makes a trailing average worth printing
// and worth checking.
package seed

import (
	"time"

	"shiyan/internal/model"
	"shiyan/internal/store"
)

// The metric ids the dataset uses.
const (
	MetricOrder   = "m-order"
	MetricCTR     = "m-ctr"
	MetricCrash   = "m-crash"
	MetricLatency = "m-latency"
)

// The experiment ids the dataset uses.
const (
	ExpCheckout = "exp-checkout"
	ExpSearch   = "exp-search"
	ExpPrice    = "exp-price"
)

// day builds a date without dragging a location through every call site.
func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Metrics is every metric the dataset defines.
func Metrics() []model.Metric {
	return []model.Metric{
		{ID: MetricOrder, Name: "下单转化", EventName: "order_placed", Direction: model.DirectionUp},
		{ID: MetricCTR, Name: "搜索点击率", EventName: "search_click", Direction: model.DirectionUp},
		{ID: MetricCrash, Name: "崩溃率", EventName: "app_crash", Direction: model.DirectionDown,
			Guardrail: true, Tolerance: 5},
		{ID: MetricLatency, Name: "慢查询率", EventName: "slow_query", Direction: model.DirectionDown,
			Guardrail: true, Tolerance: 10},
	}
}

// Experiments is every experiment the dataset defines.
func Experiments() []model.Experiment {
	return []model.Experiment{
		{
			ID:            ExpCheckout,
			Name:          "新版收银台",
			StartedOn:     day(2026, time.August, 1),
			PlannedDays:   14,
			State:         model.StateRunning,
			PrimaryMetric: MetricOrder,
			Metrics:       []string{MetricOrder, MetricCrash},
			Variants: []model.Variant{
				{ID: "checkout-control", Name: "现版收银台", Control: true, SplitPer10k: 5000},
				{ID: "checkout-treat", Name: "新版收银台", SplitPer10k: 5000},
			},
			Checkpoints: []int{7, 14},
			MinUnits:    20000,
		},
		{
			ID:            ExpSearch,
			Name:          "搜索排序模型 v3",
			StartedOn:     day(2026, time.August, 5),
			PlannedDays:   14,
			State:         model.StateRunning,
			PrimaryMetric: MetricCTR,
			Metrics:       []string{MetricCTR, MetricLatency},
			Variants: []model.Variant{
				{ID: "search-control", Name: "线上模型 v2", Control: true, SplitPer10k: 3334},
				{ID: "search-a", Name: "模型 v3 全量特征", SplitPer10k: 3333},
				{ID: "search-b", Name: "模型 v3 精简特征", SplitPer10k: 3333},
			},
			Checkpoints: []int{7, 14},
			MinUnits:    15000,
		},
		{
			ID:            ExpPrice,
			Name:          "定价文案改写",
			StartedOn:     day(2026, time.July, 20),
			PlannedDays:   14,
			State:         model.StateStopped,
			PrimaryMetric: MetricOrder,
			Metrics:       []string{MetricOrder, MetricCrash},
			Variants: []model.Variant{
				{ID: "price-control", Name: "原文案", Control: true, SplitPer10k: 5000},
				{ID: "price-treat", Name: "新文案", SplitPer10k: 5000},
			},
			Checkpoints: []int{7, 14},
			MinUnits:    10000,
		},
	}
}

// arm describes one arm's daily counts for one metric.
type arm struct {
	experiment string
	variant    string
	metric     string
	units      []int64
	events     []int64
}

// flat repeats one number for n days.
func flat(n int, v int64) []int64 {
	out := make([]int64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

// arms is every arm's daily counts.
//
// exp-checkout: both arms took the same traffic. The control converted 4200 of 42000
// and the treatment 3990 of 42000, so the treatment lost by 50 ten-thousandths on a
// base of 1000 - a margin this much traffic is enough to believe.
//
// exp-search: the winner converted 4200 of 28000 against the control's 3360, and the
// other treatment 3416, which is a difference far too small to believe.
//
// exp-price: the arms took 14000 and 18200 units against a configured half-and-half
// split, and the treatment's crash rate went from 100 to 150 ten-thousandths.
func arms() []arm {
	return []arm{
		{ExpCheckout, "checkout-control", MetricOrder, flat(14, 3000),
			[]int64{270, 290, 310, 300, 320, 300, 310, 290, 300, 310, 300, 290, 310, 300}},
		{ExpCheckout, "checkout-treat", MetricOrder, flat(14, 3000),
			[]int64{270, 275, 285, 290, 295, 285, 280, 285, 290, 285, 280, 285, 290, 295}},
		{ExpCheckout, "checkout-control", MetricCrash, flat(14, 3000), flat(14, 30)},
		{ExpCheckout, "checkout-treat", MetricCrash, flat(14, 3000), flat(14, 30)},

		{ExpSearch, "search-control", MetricCTR, flat(14, 2000),
			[]int64{230, 235, 240, 245, 240, 235, 245, 240, 240, 245, 240, 235, 245, 246}},
		{ExpSearch, "search-a", MetricCTR, flat(14, 2000),
			[]int64{290, 295, 300, 305, 300, 295, 305, 300, 300, 305, 300, 295, 305, 306}},
		{ExpSearch, "search-b", MetricCTR, flat(14, 2000),
			[]int64{235, 240, 244, 248, 244, 240, 248, 244, 244, 248, 244, 240, 248, 249}},
		{ExpSearch, "search-control", MetricLatency, flat(14, 2000), flat(14, 40)},
		{ExpSearch, "search-a", MetricLatency, flat(14, 2000), flat(14, 42)},
		{ExpSearch, "search-b", MetricLatency, flat(14, 2000), flat(14, 40)},

		{ExpPrice, "price-control", MetricOrder, flat(7, 2000),
			[]int64{190, 200, 210, 200, 205, 195, 200}},
		{ExpPrice, "price-treat", MetricOrder, flat(7, 2600),
			[]int64{250, 260, 270, 260, 265, 255, 260}},
		{ExpPrice, "price-control", MetricCrash, flat(7, 2000), flat(7, 20)},
		{ExpPrice, "price-treat", MetricCrash, flat(7, 2600), flat(7, 39)},
	}
}

// Days expands the arm tables into daily rows.
func Days() []model.Day {
	out := make([]model.Day, 0, 256)
	for _, a := range arms() {
		for i := range a.units {
			out = append(out, model.Day{
				Day:       i + 1,
				VariantID: a.variant,
				MetricID:  a.metric,
				Units:     a.units[i],
				Events:    a.events[i],
			})
		}
	}
	return out
}

// channel describes one channel's share of one arm's daily counts.
type channel struct {
	variant string
	value   string
	units   int64
	events  []int64
}

// Segments cuts exp-checkout's primary metric by channel.
//
// The two channels of each arm add up to that arm's daily total, which is what the
// derived table checks: a cut that does not add up means the pieces were read at two
// different moments.
func Segments() []model.Segment {
	channels := []channel{
		{"checkout-control", "app", 1800, []int64{170, 180, 195, 190, 200, 190, 195, 180, 190, 195, 190, 180, 195, 190}},
		{"checkout-control", "web", 1200, []int64{100, 110, 115, 110, 120, 110, 115, 110, 110, 115, 110, 110, 115, 110}},
		{"checkout-treat", "app", 1750, []int64{170, 175, 180, 185, 185, 180, 175, 180, 185, 180, 175, 180, 185, 190}},
		{"checkout-treat", "web", 1250, []int64{100, 100, 105, 105, 110, 105, 105, 105, 105, 105, 105, 105, 105, 105}},
	}
	out := make([]model.Segment, 0, 64)
	for _, c := range channels {
		for i, e := range c.events {
			out = append(out, model.Segment{
				Day:       i + 1,
				VariantID: c.variant,
				MetricID:  MetricOrder,
				Dimension: "channel",
				Value:     c.value,
				Units:     c.units,
				Events:    e,
			})
		}
	}
	return out
}

// Data is the whole dataset.
func Data() store.Seed {
	return store.Seed{
		Metrics:     Metrics(),
		Experiments: Experiments(),
		Days:        Days(),
		Segments:    Segments(),
	}
}
