package agg

import (
	"context"
	"testing"
	"time"

	"shiyan/internal/model"
	"shiyan/internal/seed"
	"shiyan/internal/store"
)

// A rebuild is asked for by the request that changed the numbers, but it is not part of
// that request: it is meant to still be running after the caller has been told the
// write landed. So the lifetime it is carried out under cannot be the request's. Give it
// the request's context and it is cancelled at the moment the response is written, and
// the derived table it was supposed to refresh goes on answering with the numbers from
// before the write - with nothing anywhere reporting a failure.

// waitForRebuilds waits until at least want rebuilds have landed.
func waitForRebuilds(c *Cache, want int, patience time.Duration) bool {
	deadline := time.Now().Add(patience)
	for time.Now().Before(deadline) {
		if c.Rebuilds() >= want {
			return true
		}
		time.Sleep(2 * time.Millisecond)
	}
	return c.Rebuilds() >= want
}

// aRequest is a context with the lifetime of one request: it is cancelled as soon as
// the handler that owns it has answered.
func aRequest() (context.Context, context.CancelFunc) {
	return context.WithCancel(context.Background())
}

func TestRebuildOutlivesTheRequestThatAskedForIt(t *testing.T) {
	st := store.New(seed.Data())
	cache := NewCache()
	r := NewRebuilder(st, cache, 2*time.Second)

	reqCtx, answered := aRequest()
	r.Schedule(reqCtx, seed.ExpCheckout)
	// The handler answers immediately, exactly as it does in the service.
	answered()

	if !waitForRebuilds(cache, 1, 2*time.Second) {
		t.Fatalf("the rebuild never landed after the request was answered")
	}
	table, ok := cache.Table(seed.ExpCheckout)
	if !ok {
		t.Fatalf("no derived table was stored")
	}
	if len(table.Series) == 0 {
		t.Fatalf("the stored table has no series: %+v", table)
	}
}

func TestRebuildPicksUpTheWriteThatTriggeredIt(t *testing.T) {
	st := store.New(seed.Data())
	cache := NewCache()
	r := NewRebuilder(st, cache, 2*time.Second)

	// Warm once so there is something stale to compare against.
	if err := r.Warm(context.Background()); err != nil {
		t.Fatalf("warm: %v", err)
	}
	before, ok := cache.Table(seed.ExpCheckout)
	if !ok {
		t.Fatalf("no table after warming")
	}
	landed := cache.Rebuilds()

	// A write, then the rebuild it asks for, then the request ends.
	row := model.Day{
		Day: 15, VariantID: "checkout-treat", MetricID: seed.MetricOrder,
		Units: 3000, Events: 400,
	}
	if err := st.AddDay(seed.ExpCheckout, row); err != nil {
		t.Fatalf("add day: %v", err)
	}
	reqCtx, answered := aRequest()
	r.Schedule(reqCtx, seed.ExpCheckout)
	answered()

	if !waitForRebuilds(cache, landed+1, 2*time.Second) {
		t.Fatalf("the rebuild never landed: %d rebuilds, wanted %d", cache.Rebuilds(), landed+1)
	}
	after, _ := cache.Table(seed.ExpCheckout)
	if after.Generation <= before.Generation {
		t.Fatalf("the refreshed table is still built from generation %d (was %d)",
			after.Generation, before.Generation)
	}
	if after.BuiltAtDay != 15 {
		t.Fatalf("the refreshed table covers up to day %d, want 15", after.BuiltAtDay)
	}
}

func TestRebuildLandsForEveryExperimentItIsAskedAbout(t *testing.T) {
	st := store.New(seed.Data())
	cache := NewCache()
	r := NewRebuilder(st, cache, 2*time.Second)

	for _, id := range []string{seed.ExpCheckout, seed.ExpSearch, seed.ExpPrice} {
		reqCtx, answered := aRequest()
		r.Schedule(reqCtx, id)
		answered()
	}
	if !waitForRebuilds(cache, 3, 3*time.Second) {
		t.Fatalf("only %d of 3 rebuilds landed", cache.Rebuilds())
	}
	for _, id := range []string{seed.ExpCheckout, seed.ExpSearch, seed.ExpPrice} {
		if _, ok := cache.Table(id); !ok {
			t.Fatalf("no table for %s", id)
		}
	}
}

func TestRebuildOfAnUnknownExperimentLandsNothingAndSaysNothing(t *testing.T) {
	st := store.New(seed.Data())
	cache := NewCache()
	r := NewRebuilder(st, cache, time.Second)
	reqCtx, answered := aRequest()
	r.Schedule(reqCtx, "exp-nope")
	answered()
	time.Sleep(150 * time.Millisecond)
	if cache.Rebuilds() != 0 {
		t.Fatalf("rebuilds = %d, want 0", cache.Rebuilds())
	}
	if _, ok := cache.Table("exp-nope"); ok {
		t.Fatalf("a table was stored for an experiment that does not exist")
	}
}

// Building in the foreground under a live context is the control: it does not go near
// the question of whose lifetime the work belongs to.
func TestRebuildInTheForegroundIsTheControl(t *testing.T) {
	st := store.New(seed.Data())
	cache := NewCache()
	r := NewRebuilder(st, cache, 2*time.Second)
	if err := r.Warm(context.Background()); err != nil {
		t.Fatalf("warm: %v", err)
	}
	if cache.Rebuilds() != 3 {
		t.Fatalf("rebuilds = %d, want 3", cache.Rebuilds())
	}
	for _, id := range []string{seed.ExpCheckout, seed.ExpSearch, seed.ExpPrice} {
		if _, ok := cache.Table(id); !ok {
			t.Fatalf("no table for %s", id)
		}
	}
}

// A build under a context that is already over must report that rather than store a
// half built table. Also a control.
func TestRebuildUnderADeadContextStoresNothing(t *testing.T) {
	st := store.New(seed.Data())
	dead, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Build(dead, st, seed.ExpCheckout); err == nil {
		t.Fatalf("building under a cancelled context reported no failure")
	}
}
