// Package store keeps the experiments and their numbers in memory.
//
// Reads hand back copies, so nothing a caller does to what it was given can reach the
// stored state. A lookup either finds what was asked for and hands it back, or it
// reports that it is not there; it never hands back nothing while saying nothing went
// wrong, because a caller that checked the failure would then go on to use it.
package store

import (
	"sort"
	"sync"

	"shiyan/internal/errs"
	"shiyan/internal/model"
)

// Seed is the data a fresh store starts with.
type Seed struct {
	Metrics     []model.Metric
	Experiments []model.Experiment
	Days        []model.Day
	Segments    []model.Segment
}

// Store is a thread-safe in-memory hold of everything the service analyses.
type Store struct {
	mu          sync.RWMutex
	metrics     map[string]model.Metric
	experiments map[string]model.Experiment
	order       []string
	days        map[string][]model.Day
	segments    map[string][]model.Segment
	// generation rises every time the numbers change, so a derived table can say
	// which numbers it was built from.
	generation int
}

// New builds a store from seed data.
func New(seed Seed) *Store {
	s := &Store{
		metrics:     make(map[string]model.Metric, len(seed.Metrics)),
		experiments: make(map[string]model.Experiment, len(seed.Experiments)),
		days:        make(map[string][]model.Day),
		segments:    make(map[string][]model.Segment),
	}
	for _, m := range seed.Metrics {
		s.metrics[m.ID] = m
	}
	for _, e := range seed.Experiments {
		s.experiments[e.ID] = e.Clone()
		s.order = append(s.order, e.ID)
	}
	// Daily and segment rows are stored per experiment, worked out by which
	// experiment declares the arm the row belongs to.
	for _, d := range seed.Days {
		if id := ownerOf(seed.Experiments, d.VariantID); id != "" {
			s.days[id] = append(s.days[id], d)
		}
	}
	for _, g := range seed.Segments {
		if id := ownerOf(seed.Experiments, g.VariantID); id != "" {
			s.segments[id] = append(s.segments[id], g)
		}
	}
	for id := range s.days {
		model.SortDays(s.days[id])
	}
	for id := range s.segments {
		model.SortSegments(s.segments[id])
	}
	return s
}

// ownerOf finds which experiment declares an arm.
func ownerOf(all []model.Experiment, variantID string) string {
	for _, e := range all {
		for _, v := range e.Variants {
			if v.ID == variantID {
				return e.ID
			}
		}
	}
	return ""
}

// Generation is which version of the numbers the store currently holds.
func (s *Store) Generation() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.generation
}

// Experiment hands back a copy of one experiment.
//
// A missing id is reported as a failure. Handing back a nil experiment with no
// failure would leave every caller that checks the failure holding nothing.
func (s *Store) Experiment(id string) (*model.Experiment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.experiments[id]
	if !ok {
		return nil, errs.New(errs.CodeNotFound, "no experiment %q", id)
	}
	copied := e.Clone()
	return &copied, nil
}

// Experiments lists every experiment, in the order they were seeded.
func (s *Store) Experiments() []model.Experiment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Experiment, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, s.experiments[id].Clone())
	}
	return out
}

// Metric hands back a copy of one metric.
func (s *Store) Metric(id string) (model.Metric, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.metrics[id]
	if !ok {
		return model.Metric{}, errs.New(errs.CodeNotFound, "no metric %q", id)
	}
	return m, nil
}

// Metrics lists every metric, in id order.
func (s *Store) Metrics() []model.Metric {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Metric, 0, len(s.metrics))
	for _, m := range s.metrics {
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Days hands back copies of the daily rows of one experiment.
func (s *Store) Days(experimentID string) []model.Day {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.Day(nil), s.days[experimentID]...)
}

// Segments hands back copies of the segment rows of one experiment.
func (s *Store) Segments(experimentID string) []model.Segment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.Segment(nil), s.segments[experimentID]...)
}

// AddDay records one more daily row, replacing a row that already covers the same
// day, arm and metric.
func (s *Store) AddDay(experimentID string, row model.Day) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.experiments[experimentID]
	if !ok {
		return errs.New(errs.CodeNotFound, "no experiment %q", experimentID)
	}
	if _, ok := e.Variant(row.VariantID); !ok {
		return errs.New(errs.CodeBadRequest, "experiment %s has no arm %q", experimentID, row.VariantID)
	}
	if !e.HasMetric(row.MetricID) {
		return errs.New(errs.CodeBadRequest, "experiment %s does not collect %q", experimentID, row.MetricID)
	}
	if row.Day <= 0 {
		return errs.New(errs.CodeBadRequest, "day %d must be positive", row.Day)
	}
	if row.Units < 0 || row.Events < 0 {
		return errs.New(errs.CodeBadRequest, "units %d and events %d must not be negative", row.Units, row.Events)
	}
	if row.Events > row.Units {
		return errs.New(errs.CodeUnprocessable,
			"events %d cannot exceed units %d", row.Events, row.Units)
	}
	rows := s.days[experimentID]
	for i := range rows {
		if rows[i].Day == row.Day && rows[i].VariantID == row.VariantID && rows[i].MetricID == row.MetricID {
			rows[i] = row
			s.generation++
			return nil
		}
	}
	s.days[experimentID] = append(rows, row)
	model.SortDays(s.days[experimentID])
	s.generation++
	return nil
}

// Stop marks an experiment stopped.
func (s *Store) Stop(experimentID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.experiments[experimentID]
	if !ok {
		return errs.New(errs.CodeNotFound, "no experiment %q", experimentID)
	}
	if e.State == model.StateStopped {
		return errs.New(errs.CodeConflict, "experiment %s is already stopped", experimentID)
	}
	e.State = model.StateStopped
	e.Version++
	s.experiments[experimentID] = e
	s.generation++
	return nil
}
