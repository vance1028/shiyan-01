// Package httpapi is the read-mostly HTTP surface of the analysis service.
//
// Every handler is a thin shell: it reads the request, asks a package below for an
// answer, and turns a failure into the status its code stands for. Nothing below this
// package knows about HTTP.
package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"shiyan/internal/agg"
	"shiyan/internal/analysis"
	"shiyan/internal/decide"
	"shiyan/internal/errs"
	"shiyan/internal/model"
	"shiyan/internal/store"
)

// Server wires the store and the derived tables to HTTP endpoints.
type Server struct {
	store     *store.Store
	cache     *agg.Cache
	rebuilder *agg.Rebuilder
	mux       *http.ServeMux
}

// New builds the server and registers routes.
func New(st *store.Store, cache *agg.Cache, rebuilder *agg.Rebuilder) *Server {
	s := &Server{store: st, cache: cache, rebuilder: rebuilder, mux: http.NewServeMux()}
	s.routes()
	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.healthz)
	s.mux.HandleFunc("GET /api/codes", s.codes)
	s.mux.HandleFunc("GET /api/metrics", s.metrics)
	s.mux.HandleFunc("GET /api/overview", s.overview)
	s.mux.HandleFunc("GET /api/experiments", s.experiments)
	s.mux.HandleFunc("GET /api/experiments/{id}", s.experiment)
	s.mux.HandleFunc("GET /api/experiments/{id}/daily", s.daily)
	s.mux.HandleFunc("GET /api/experiments/{id}/segments", s.segments)
	s.mux.HandleFunc("GET /api/experiments/{id}/analysis", s.analysis)
	s.mux.HandleFunc("GET /api/experiments/{id}/srm", s.srm)
	s.mux.HandleFunc("GET /api/experiments/{id}/table", s.table)
	s.mux.HandleFunc("POST /api/experiments/{id}/days", s.addDay)
	s.mux.HandleFunc("POST /api/experiments/{id}/stop", s.stop)
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type errorResponse struct {
	Code  string `json:"code"`
	Error string `json:"error"`
}

// statusFor maps a failure's code onto the status the API answers with.
func statusFor(err error) int {
	switch errs.CodeOf(err) {
	case errs.CodeNotFound:
		return http.StatusNotFound
	case errs.CodeBadRequest:
		return http.StatusBadRequest
	case errs.CodeConflict:
		return http.StatusConflict
	case errs.CodeUnprocessable:
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

func writeError(w http.ResponseWriter, err error) {
	writeJSON(w, statusFor(err), errorResponse{Code: string(errs.CodeOf(err)), Error: err.Error()})
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errs.Wrap(errs.CodeBadRequest, err, "body cannot be read")
	}
	return nil
}

// intQuery reads a whole-number query parameter, falling back when it is absent.
func intQuery(r *http.Request, name string, fallback int) (int, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, errs.Wrap(errs.CodeBadRequest, err, "%s=%q is not a whole number", name, raw)
	}
	return n, nil
}

// metricsByID reads every metric into a lookup.
func (s *Server) metricsByID() map[string]model.Metric {
	out := map[string]model.Metric{}
	for _, m := range s.store.Metrics() {
		out[m.ID] = m
	}
	return out
}

// --- read handlers ---

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) codes(w http.ResponseWriter, r *http.Request) {
	type row struct {
		Code   string `json:"code"`
		Status int    `json:"status"`
	}
	out := make([]row, 0, len(errs.Codes()))
	for _, c := range errs.Codes() {
		out = append(out, row{Code: string(c), Status: statusFor(errs.Sentinel(c))})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.Metrics())
}

func (s *Server) experiments(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.Experiments())
}

func (s *Server) experiment(w http.ResponseWriter, r *http.Request) {
	exp, err := s.store.Experiment(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

// overview is the headline board: one line per experiment with where it stands.
func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	type row struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		State       string `json:"state"`
		StartedOn   string `json:"started_on"`
		Arms        int    `json:"arms"`
		Days        int    `json:"days"`
		PrimaryRate int64  `json:"primary_control_rate_per_10k"`
		SplitTotal  int64  `json:"split_total_per_10k"`
	}
	out := make([]row, 0, 4)
	for _, e := range s.store.Experiments() {
		days := s.store.Days(e.ID)
		arms := analysis.Totals(e, days, e.PrimaryMetric)
		var controlRate int64
		high := 0
		for _, a := range arms {
			if a.Control {
				controlRate = a.RatePer10k
			}
		}
		for _, d := range days {
			if d.Day > high {
				high = d.Day
			}
		}
		out = append(out, row{
			ID: e.ID, Name: e.Name, State: string(e.State), StartedOn: e.StartedOnText(),
			Arms: len(e.Variants), Days: high, PrimaryRate: controlRate,
			SplitTotal: e.SplitTotal(),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// daily answers with one arm's series, or every arm's when none is named.
func (s *Server) daily(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	exp, err := s.store.Experiment(id)
	if err != nil {
		writeError(w, err)
		return
	}
	table, err := agg.Build(r.Context(), s.store, id)
	if err != nil {
		writeError(w, errs.Wrap(errs.CodeInternal, err, "cannot build the daily table"))
		return
	}
	metric := r.URL.Query().Get("metric")
	if metric == "" {
		metric = exp.PrimaryMetric
	}
	variant := r.URL.Query().Get("variant")
	out := make([]agg.Series, 0, len(table.Series))
	for _, one := range table.Series {
		if one.MetricID != metric {
			continue
		}
		if variant != "" && one.VariantID != variant {
			continue
		}
		out = append(out, one)
	}
	if len(out) == 0 {
		writeError(w, errs.New(errs.CodeNotFound,
			"experiment %s has no series for metric %q", id, metric))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) segments(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.Experiment(id); err != nil {
		writeError(w, err)
		return
	}
	table, err := agg.Build(r.Context(), s.store, id)
	if err != nil {
		writeError(w, errs.Wrap(errs.CodeInternal, err, "cannot build the segment cuts"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cuts":            table.Cuts,
		"segments_add_up": table.SegmentsAddUp,
	})
}

// analysis answers with the verdict on every treatment on a given day.
func (s *Server) analysis(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	exp, err := s.store.Experiment(id)
	if err != nil {
		writeError(w, err)
		return
	}
	days := s.store.Days(id)
	high := 0
	for _, d := range days {
		if d.Day > high {
			high = d.Day
		}
	}
	day, err := intQuery(r, "day", high)
	if err != nil {
		writeError(w, err)
		return
	}
	if day <= 0 {
		writeError(w, errs.New(errs.CodeBadRequest, "day %d must be positive", day))
		return
	}
	result := decide.Run(decide.Input{
		Experiment: *exp,
		Metrics:    s.metricsByID(),
		Days:       days,
		Day:        day,
	})
	status := http.StatusOK
	if !result.Clean() {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, result)
}

func (s *Server) srm(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	exp, err := s.store.Experiment(id)
	if err != nil {
		writeError(w, err)
		return
	}
	arms := analysis.Totals(*exp, s.store.Days(id), exp.PrimaryMetric)
	writeJSON(w, http.StatusOK, analysis.CheckSRM(*exp, arms))
}

// table answers with the derived table as the cache is holding it, which is what a
// reader sees between a write and the rebuild that follows it.
func (s *Server) table(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.Experiment(id); err != nil {
		writeError(w, err)
		return
	}
	t, ok := s.cache.Table(id)
	if !ok {
		writeError(w, errs.New(errs.CodeNotFound, "experiment %s has no derived table yet", id))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"table":              t,
		"store_generation":   s.store.Generation(),
		"rebuilds_completed": s.cache.Rebuilds(),
	})
}

// --- write handlers ---

// addDay records one more day of counts and asks for the derived table to be rebuilt.
func (s *Server) addDay(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Day       int    `json:"day"`
		VariantID string `json:"variant_id"`
		MetricID  string `json:"metric_id"`
		Units     int64  `json:"units"`
		Events    int64  `json:"events"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	row := model.Day{
		Day: req.Day, VariantID: req.VariantID, MetricID: req.MetricID,
		Units: req.Units, Events: req.Events,
	}
	if err := s.store.AddDay(id, row); err != nil {
		writeError(w, err)
		return
	}
	// The rebuild outlives this request on purpose.
	s.rebuilder.Schedule(r.Context(), id)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"experiment_id":    id,
		"store_generation": s.store.Generation(),
		"rebuild":          "scheduled",
	})
}

func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.Stop(id); err != nil {
		writeError(w, err)
		return
	}
	exp, err := s.store.Experiment(id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

// WaitForRebuild waits until at least want rebuilds have finished, or the patience
// runs out. It is here so that a caller which has just written can read the refreshed
// table without guessing at a sleep.
func (s *Server) WaitForRebuild(want int, patience time.Duration) bool {
	deadline := time.Now().Add(patience)
	for time.Now().Before(deadline) {
		if s.cache.Rebuilds() >= want {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return s.cache.Rebuilds() >= want
}
