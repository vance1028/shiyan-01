// Package agg keeps the derived tables: the daily series every board reads, and the
// segment cuts underneath them.
//
// Rebuilding them takes long enough that it is not done inside a request. A write
// hands the work to a rebuilder that runs on its own, and the lifetime of that work is
// the service's, not the request's: a context that ends when the response is written
// cannot be the one the rebuild is carried out under, or the rebuild is cancelled the
// moment the caller is told the write succeeded and the tables it was supposed to
// refresh keep answering with yesterday's numbers.
package agg

import (
	"context"
	"sort"
	"sync"
	"time"

	"shiyan/internal/model"
	"shiyan/internal/num"
	"shiyan/internal/store"
)

// Point is one day of one arm's series for one metric.
type Point struct {
	Day        int   `json:"day"`
	Units      int64 `json:"units"`
	Events     int64 `json:"events"`
	RatePer10k int64 `json:"rate_per_10k"`
	// RollingPer10k is the trailing average of the rate over the rolling window.
	RollingPer10k int64 `json:"rolling_per_10k"`
	// CumulativeRatePer10k is the rate over every day up to and including this one.
	CumulativeRatePer10k int64 `json:"cumulative_rate_per_10k"`
}

// Series is one arm's daily series for one metric.
type Series struct {
	VariantID string  `json:"variant_id"`
	MetricID  string  `json:"metric_id"`
	Points    []Point `json:"points"`
}

// Cut is one segment's totals for one arm.
type Cut struct {
	Dimension  string `json:"dimension"`
	Value      string `json:"value"`
	VariantID  string `json:"variant_id"`
	Units      int64  `json:"units"`
	Events     int64  `json:"events"`
	RatePer10k int64  `json:"rate_per_10k"`
}

// Table is everything derived for one experiment.
type Table struct {
	ExperimentID string   `json:"experiment_id"`
	Generation   int      `json:"generation"`
	Series       []Series `json:"series"`
	Cuts         []Cut    `json:"cuts"`
	// SegmentsAddUp reports whether every dimension's cuts sum to the arm's total.
	// A cut that does not add up means the numbers were assembled from two different
	// readings and nothing built on them can be trusted.
	SegmentsAddUp bool `json:"segments_add_up"`
	// BuiltAtDay is the highest day offset the table covers.
	BuiltAtDay int `json:"built_at_day"`
}

// RollingWindow is how many days the trailing average covers.
const RollingWindow = 7

// Debounce is how long a scheduled rebuild waits before it starts, so that a burst of
// writes to the same experiment coalesces into one rebuild rather than one each. It is
// also why the rebuild cannot borrow the lifetime of the request that asked for it: by
// the time the work begins that request has long been answered.
const Debounce = 40 * time.Millisecond

// Cache holds the derived tables and the rebuilder that refreshes them.
type Cache struct {
	mu     sync.RWMutex
	tables map[string]Table
	// done counts completed rebuilds, so a caller can wait for one to land.
	done int
}

// NewCache builds an empty cache.
func NewCache() *Cache {
	return &Cache{tables: map[string]Table{}}
}

// Table hands back the derived table of one experiment, and whether it has one.
func (c *Cache) Table(experimentID string) (Table, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	t, ok := c.tables[experimentID]
	return t, ok
}

// Rebuilds is how many rebuilds have finished.
func (c *Cache) Rebuilds() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.done
}

// put stores a finished table.
func (c *Cache) put(t Table) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tables[t.ExperimentID] = t
	c.done++
}

// Build works out the derived table of one experiment from the numbers it is holding.
//
// It is done in steps, and the context is honoured between steps so that a service
// shutting down does not leave a half built table behind.
func Build(ctx context.Context, st *store.Store, experimentID string) (Table, error) {
	exp, err := st.Experiment(experimentID)
	if err != nil {
		return Table{}, err
	}
	if err := ctx.Err(); err != nil {
		return Table{}, err
	}
	days := st.Days(experimentID)
	segments := st.Segments(experimentID)
	out := Table{ExperimentID: experimentID, Generation: st.Generation(), SegmentsAddUp: true}

	// Step one: the daily series, one per arm per metric.
	for _, metricID := range exp.Metrics {
		if err := ctx.Err(); err != nil {
			return Table{}, err
		}
		for _, v := range exp.Variants {
			s, high := series(days, v.ID, metricID)
			if len(s.Points) == 0 {
				continue
			}
			out.Series = append(out.Series, s)
			if high > out.BuiltAtDay {
				out.BuiltAtDay = high
			}
		}
	}

	// Step two: the segment cuts, and the check that they add up to their arm.
	if err := ctx.Err(); err != nil {
		return Table{}, err
	}
	out.Cuts = cuts(segments, exp.PrimaryMetric)
	out.SegmentsAddUp = addUp(out.Cuts, days, exp.PrimaryMetric)
	return out, nil
}

// series builds one arm's daily series for one metric.
func series(days []model.Day, variantID, metricID string) (Series, int) {
	rows := make([]model.Day, 0, len(days))
	for _, d := range days {
		if d.VariantID == variantID && d.MetricID == metricID {
			rows = append(rows, d)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Day < rows[j].Day })
	out := Series{VariantID: variantID, MetricID: metricID}
	rates := make([]int64, 0, len(rows))
	var cumUnits, cumEvents int64
	high := 0
	for _, r := range rows {
		cumUnits += r.Units
		cumEvents += r.Events
		rates = append(rates, num.Rate(r.Events, r.Units))
		out.Points = append(out.Points, Point{
			Day:                  r.Day,
			Units:                r.Units,
			Events:               r.Events,
			RatePer10k:           num.Rate(r.Events, r.Units),
			CumulativeRatePer10k: num.Rate(cumEvents, cumUnits),
		})
		if r.Day > high {
			high = r.Day
		}
	}
	rolling, err := num.RollingMean(rates, RollingWindow)
	if err != nil {
		return out, high
	}
	for i := range out.Points {
		out.Points[i].RollingPer10k = rolling[i]
	}
	return out, high
}

// cuts adds up the segment rows of one metric.
func cuts(segments []model.Segment, metricID string) []Cut {
	type key struct {
		dim, val, variant string
	}
	totals := map[key]*Cut{}
	order := make([]key, 0, len(segments))
	for _, g := range segments {
		if g.MetricID != metricID {
			continue
		}
		k := key{g.Dimension, g.Value, g.VariantID}
		if _, ok := totals[k]; !ok {
			totals[k] = &Cut{Dimension: g.Dimension, Value: g.Value, VariantID: g.VariantID}
			order = append(order, k)
		}
		totals[k].Units += g.Units
		totals[k].Events += g.Events
	}
	out := make([]Cut, 0, len(order))
	for _, k := range order {
		c := *totals[k]
		c.RatePer10k = num.Rate(c.Events, c.Units)
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dimension != out[j].Dimension {
			return out[i].Dimension < out[j].Dimension
		}
		if out[i].VariantID != out[j].VariantID {
			return out[i].VariantID < out[j].VariantID
		}
		return out[i].Value < out[j].Value
	})
	return out
}

// addUp reports whether every dimension's cuts sum to their arm's daily total.
func addUp(all []Cut, days []model.Day, metricID string) bool {
	perArm := map[string]int64{}
	for _, d := range days {
		if d.MetricID == metricID {
			perArm[d.VariantID] += d.Units
		}
	}
	type key struct{ dim, variant string }
	perCut := map[key]int64{}
	for _, c := range all {
		perCut[key{c.Dimension, c.VariantID}] += c.Units
	}
	for k, units := range perCut {
		if perArm[k.variant] != units {
			return false
		}
	}
	return true
}

// Rebuilder refreshes the derived tables in the background.
type Rebuilder struct {
	store *store.Store
	cache *Cache
	// wait is how long a rebuild may take before it is given up on.
	wait time.Duration
}

// NewRebuilder builds a rebuilder.
func NewRebuilder(st *store.Store, cache *Cache, wait time.Duration) *Rebuilder {
	if wait <= 0 {
		wait = 5 * time.Second
	}
	return &Rebuilder{store: st, cache: cache, wait: wait}
}

// Schedule asks for one experiment's table to be rebuilt, off the back of the request
// that changed its numbers.
//
// The request's context is kept only for what it carries, not for how long it lasts:
// it is stripped of cancellation before the deadline for this rebuild is put on. A
// rebuild that inherited the request's lifetime would be cancelled the moment the
// caller was told the write succeeded, and the tables it was supposed to refresh would
// go on answering with the numbers from before the write - with nothing anywhere
// reporting a failure, because a cancelled build is not a broken one.
func (r *Rebuilder) Schedule(reqCtx context.Context, experimentID string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), r.wait)
		defer cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(Debounce):
		}
		t, err := Build(ctx, r.store, experimentID)
		if err != nil {
			return
		}
		r.cache.put(t)
	}()
}

// Warm builds every experiment's table once, in the foreground.
func (r *Rebuilder) Warm(ctx context.Context) error {
	for _, e := range r.store.Experiments() {
		t, err := Build(ctx, r.store, e.ID)
		if err != nil {
			return err
		}
		r.cache.put(t)
	}
	return nil
}
