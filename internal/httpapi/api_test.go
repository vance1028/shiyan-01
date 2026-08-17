package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"shiyan/internal/agg"
	"shiyan/internal/decide"
	"shiyan/internal/seed"
	"shiyan/internal/store"
)

func newTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	st := store.New(seed.Data())
	cache := agg.NewCache()
	rebuilder := agg.NewRebuilder(st, cache, 2*time.Second)
	if err := rebuilder.Warm(context.Background()); err != nil {
		t.Fatalf("warm: %v", err)
	}
	srv := New(st, cache, rebuilder)
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return srv, ts
}

func do(t *testing.T, ts *httptest.Server, method, path string, body any) *http.Response {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, ts.URL+path, r)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	return resp
}

func decodeBody(t *testing.T, resp *http.Response, v any) {
	t.Helper()
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("decode body: %v", err)
	}
}

func assertStatus(t *testing.T, resp *http.Response, want int) {
	t.Helper()
	if resp.StatusCode != want {
		t.Fatalf("status = %d, want %d", resp.StatusCode, want)
	}
}

func TestHealthz(t *testing.T) {
	_, ts := newTestServer(t)
	resp := do(t, ts, http.MethodGet, "/healthz", nil)
	assertStatus(t, resp, http.StatusOK)
	var body map[string]string
	decodeBody(t, resp, &body)
	if body["status"] != "ok" {
		t.Fatalf("status field = %q", body["status"])
	}
}

func TestCodesMapOntoStatuses(t *testing.T) {
	_, ts := newTestServer(t)
	resp := do(t, ts, http.MethodGet, "/api/codes", nil)
	assertStatus(t, resp, http.StatusOK)
	var rows []struct {
		Code   string `json:"code"`
		Status int    `json:"status"`
	}
	decodeBody(t, resp, &rows)
	want := map[string]int{
		"NOT_FOUND": 404, "BAD_REQUEST": 400, "CONFLICT": 409,
		"UNPROCESSABLE": 422, "INTERNAL": 500,
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(rows), len(want))
	}
	for _, r := range rows {
		if want[r.Code] != r.Status {
			t.Fatalf("%s maps to %d, want %d", r.Code, r.Status, want[r.Code])
		}
	}
}

func TestOverviewListsEveryExperiment(t *testing.T) {
	_, ts := newTestServer(t)
	resp := do(t, ts, http.MethodGet, "/api/overview", nil)
	assertStatus(t, resp, http.StatusOK)
	var rows []struct {
		ID         string `json:"id"`
		Days       int    `json:"days"`
		Arms       int    `json:"arms"`
		SplitTotal int64  `json:"split_total_per_10k"`
	}
	decodeBody(t, resp, &rows)
	if len(rows) != 3 {
		t.Fatalf("experiments = %d, want 3", len(rows))
	}
	for _, r := range rows {
		if r.SplitTotal != 10000 {
			t.Fatalf("%s: configured split adds up to %d", r.ID, r.SplitTotal)
		}
		if r.Days == 0 || r.Arms < 2 {
			t.Fatalf("%s: days=%d arms=%d", r.ID, r.Days, r.Arms)
		}
	}
}

func TestExperimentNotFound(t *testing.T) {
	_, ts := newTestServer(t)
	for _, path := range []string{
		"/api/experiments/nope",
		"/api/experiments/nope/daily",
		"/api/experiments/nope/segments",
		"/api/experiments/nope/analysis",
		"/api/experiments/nope/srm",
		"/api/experiments/nope/table",
	} {
		resp := do(t, ts, http.MethodGet, path, nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: status = %d, want 404", path, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func TestAnalysisOfTheLosingTreatment(t *testing.T) {
	_, ts := newTestServer(t)
	resp := do(t, ts, http.MethodGet, "/api/experiments/exp-checkout/analysis", nil)
	assertStatus(t, resp, http.StatusOK)
	var got decide.Result
	decodeBody(t, resp, &got)
	if got.Day != 14 || !got.Checkpoint {
		t.Fatalf("day = %d checkpoint = %v", got.Day, got.Checkpoint)
	}
	if len(got.Calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(got.Calls))
	}
	call := got.Calls[0]
	if call.Verdict != decide.VerdictLoss {
		t.Fatalf("verdict = %q, want %q", call.Verdict, decide.VerdictLoss)
	}
	if !call.Primary.Large || call.Primary.Significant {
		t.Fatalf("large = %v significant = %v, want true/false",
			call.Primary.Large, call.Primary.Significant)
	}
	if call.Primary.AbsLiftPer10k != -50 {
		t.Fatalf("abs lift = %d, want -50", call.Primary.AbsLiftPer10k)
	}
	if len(call.Blockers) != 0 {
		t.Fatalf("blockers = %v, want none", call.Blockers)
	}
}

func TestAnalysisOfTheWinningTreatment(t *testing.T) {
	_, ts := newTestServer(t)
	resp := do(t, ts, http.MethodGet, "/api/experiments/exp-search/analysis", nil)
	assertStatus(t, resp, http.StatusOK)
	var got decide.Result
	decodeBody(t, resp, &got)
	verdicts := map[string]decide.Verdict{}
	for _, c := range got.Calls {
		verdicts[c.VariantID] = c.Verdict
	}
	if verdicts["search-a"] != decide.VerdictWin {
		t.Fatalf("search-a = %q, want %q", verdicts["search-a"], decide.VerdictWin)
	}
	if verdicts["search-b"] != decide.VerdictFlat {
		t.Fatalf("search-b = %q, want %q", verdicts["search-b"], decide.VerdictFlat)
	}
}

func TestAnalysisIsBlockedWhereTheSplitOrAGuardrailSaysSo(t *testing.T) {
	_, ts := newTestServer(t)
	resp := do(t, ts, http.MethodGet, "/api/experiments/exp-price/analysis?day=7", nil)
	assertStatus(t, resp, http.StatusOK)
	var got decide.Result
	decodeBody(t, resp, &got)
	if len(got.Calls) != 1 {
		t.Fatalf("calls = %d", len(got.Calls))
	}
	if got.Calls[0].Verdict != decide.VerdictBlocked {
		t.Fatalf("verdict = %q, want %q", got.Calls[0].Verdict, decide.VerdictBlocked)
	}
	if len(got.Calls[0].Blockers) < 2 {
		t.Fatalf("blockers = %v, want the split and the guardrail", got.Calls[0].Blockers)
	}
}

func TestAnalysisOffACheckpointIsBlocked(t *testing.T) {
	_, ts := newTestServer(t)
	resp := do(t, ts, http.MethodGet, "/api/experiments/exp-checkout/analysis?day=9", nil)
	assertStatus(t, resp, http.StatusOK)
	var got decide.Result
	decodeBody(t, resp, &got)
	if got.Checkpoint {
		t.Fatalf("day 9 is not a registered checkpoint")
	}
	if got.Calls[0].Verdict != decide.VerdictBlocked {
		t.Fatalf("verdict = %q, want %q", got.Calls[0].Verdict, decide.VerdictBlocked)
	}
}

func TestAnalysisRefusesABadDay(t *testing.T) {
	_, ts := newTestServer(t)
	for _, q := range []string{"?day=0", "?day=-3", "?day=abc"} {
		resp := do(t, ts, http.MethodGet, "/api/experiments/exp-checkout/analysis"+q, nil)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400", q, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func TestSRMReportsAMismatchOnlyWhereThereIsOne(t *testing.T) {
	_, ts := newTestServer(t)
	cases := map[string]bool{"exp-checkout": false, "exp-search": false, "exp-price": true}
	for id, want := range cases {
		resp := do(t, ts, http.MethodGet, "/api/experiments/"+id+"/srm", nil)
		assertStatus(t, resp, http.StatusOK)
		var got struct {
			TotalUnits int64 `json:"total_units"`
			Mismatch   bool  `json:"mismatch"`
		}
		decodeBody(t, resp, &got)
		if got.Mismatch != want {
			t.Fatalf("%s: mismatch = %v, want %v", id, got.Mismatch, want)
		}
		if got.TotalUnits == 0 {
			t.Fatalf("%s: total units = 0", id)
		}
	}
}

func TestDailySeriesCoverEveryDay(t *testing.T) {
	_, ts := newTestServer(t)
	resp := do(t, ts, http.MethodGet, "/api/experiments/exp-checkout/daily", nil)
	assertStatus(t, resp, http.StatusOK)
	var got []agg.Series
	decodeBody(t, resp, &got)
	if len(got) != 2 {
		t.Fatalf("series = %d, want 2", len(got))
	}
	for _, s := range got {
		if len(s.Points) != 14 {
			t.Fatalf("%s: points = %d, want 14", s.VariantID, len(s.Points))
		}
		if s.Points[0].RollingPer10k != s.Points[0].RatePer10k {
			t.Fatalf("%s: the first trailing average is %d, want the first rate %d",
				s.VariantID, s.Points[0].RollingPer10k, s.Points[0].RatePer10k)
		}
	}
}

func TestDailyRefusesAMetricTheExperimentDoesNotCollect(t *testing.T) {
	_, ts := newTestServer(t)
	resp := do(t, ts, http.MethodGet, "/api/experiments/exp-checkout/daily?metric=m-ctr", nil)
	assertStatus(t, resp, http.StatusNotFound)
}

func TestSegmentsAddUpToTheirArm(t *testing.T) {
	_, ts := newTestServer(t)
	resp := do(t, ts, http.MethodGet, "/api/experiments/exp-checkout/segments", nil)
	assertStatus(t, resp, http.StatusOK)
	var got struct {
		Cuts          []agg.Cut `json:"cuts"`
		SegmentsAddUp bool      `json:"segments_add_up"`
	}
	decodeBody(t, resp, &got)
	if !got.SegmentsAddUp {
		t.Fatalf("the segment cuts do not add up to their arms")
	}
	if len(got.Cuts) != 4 {
		t.Fatalf("cuts = %d, want 4", len(got.Cuts))
	}
}

func TestAddDayThenTheTableCatchesUp(t *testing.T) {
	srv, ts := newTestServer(t)
	before, ok := srv.cache.Table("exp-checkout")
	if !ok {
		t.Fatalf("no table after warming")
	}
	landed := srv.cache.Rebuilds()

	resp := do(t, ts, http.MethodPost, "/api/experiments/exp-checkout/days", map[string]any{
		"day": 15, "variant_id": "checkout-treat", "metric_id": "m-order",
		"units": 3000, "events": 400,
	})
	assertStatus(t, resp, http.StatusAccepted)
	resp.Body.Close()

	if !srv.WaitForRebuild(landed+1, 2*time.Second) {
		t.Fatalf("the rebuild never landed after the write")
	}
	after, _ := srv.cache.Table("exp-checkout")
	if after.Generation <= before.Generation {
		t.Fatalf("the table is still built from generation %d (was %d)",
			after.Generation, before.Generation)
	}
	if after.BuiltAtDay != 15 {
		t.Fatalf("the table covers up to day %d, want 15", after.BuiltAtDay)
	}
}

func TestAddDayRefusesWhatItCannotRecord(t *testing.T) {
	_, ts := newTestServer(t)
	cases := []struct {
		what string
		body map[string]any
		want int
	}{
		{"unknown arm", map[string]any{"day": 15, "variant_id": "nope", "metric_id": "m-order", "units": 10, "events": 1}, 400},
		{"metric not collected", map[string]any{"day": 15, "variant_id": "checkout-treat", "metric_id": "m-ctr", "units": 10, "events": 1}, 400},
		{"day zero", map[string]any{"day": 0, "variant_id": "checkout-treat", "metric_id": "m-order", "units": 10, "events": 1}, 400},
		{"negative units", map[string]any{"day": 15, "variant_id": "checkout-treat", "metric_id": "m-order", "units": -1, "events": 0}, 400},
		{"more events than units", map[string]any{"day": 15, "variant_id": "checkout-treat", "metric_id": "m-order", "units": 10, "events": 11}, 422},
	}
	for _, one := range cases {
		resp := do(t, ts, http.MethodPost, "/api/experiments/exp-checkout/days", one.body)
		if resp.StatusCode != one.want {
			t.Fatalf("%s: status = %d, want %d", one.what, resp.StatusCode, one.want)
		}
		resp.Body.Close()
	}
}

func TestStopIsIdempotentOnlyOnce(t *testing.T) {
	_, ts := newTestServer(t)
	resp := do(t, ts, http.MethodPost, "/api/experiments/exp-checkout/stop", nil)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = do(t, ts, http.MethodPost, "/api/experiments/exp-checkout/stop", nil)
	assertStatus(t, resp, http.StatusConflict)
	resp.Body.Close()
}
