// Command shiyan runs the online experiment analysis service.
//
// It loads a fixed dataset of experiments and their daily counts, warms the derived
// tables once, and serves the read-mostly analysis API on the configured port
// (default 55317). There is nothing else to run: this is a backend, and every answer
// it gives is worked out from the numbers it is holding.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"shiyan/internal/agg"
	"shiyan/internal/httpapi"
	"shiyan/internal/seed"
	"shiyan/internal/store"
)

const (
	defaultPort    = "55317"
	shutdownWindow = 10 * time.Second
	rebuildWait    = 5 * time.Second
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}

	st := store.New(seed.Data())
	cache := agg.NewCache()
	rebuilder := agg.NewRebuilder(st, cache, rebuildWait)

	warmCtx, cancelWarm := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelWarm()
	if err := rebuilder.Warm(warmCtx); err != nil {
		log.Printf("warming the derived tables failed: %v", err)
		os.Exit(1)
	}

	server := &http.Server{
		Addr:         ":" + port,
		Handler:      httpapi.New(st, cache, rebuilder),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("shiyan listening on :%s", port)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		log.Printf("server error: %v", err)
		_ = server.Close()
		os.Exit(1)
	case sig := <-sigCh:
		log.Printf("received signal %s, shutting down", sig)
		ctx, cancel := context.WithTimeout(context.Background(), shutdownWindow)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("graceful shutdown failed: %v", err)
		}
	}
}
