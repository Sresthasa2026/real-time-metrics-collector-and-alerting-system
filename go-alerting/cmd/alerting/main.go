package main

import (
	"context"
	"flag"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/yourorg/metrics-alerting/internal/alertengine"
	"github.com/yourorg/metrics-alerting/internal/collector"
	"github.com/yourorg/metrics-alerting/internal/dashboard"
	"github.com/yourorg/metrics-alerting/internal/store"
)

func main() {
	addr := flag.String("addr", envOrDefault("LISTEN_ADDR", ":8080"), "HTTP listen address")
	logLevel := flag.String("log-level", envOrDefault("LOG_LEVEL", "info"), "Log level: debug|info|warn|error")
	flag.Parse()

	// ── Logging ──────────────────────────────────────────────────────────
	lvl, err := zerolog.ParseLevel(*logLevel)
	if err != nil {
		lvl = zerolog.InfoLevel
	}
	zerolog.SetGlobalLevel(lvl)
	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC3339})

	log.Info().Str("listen", *addr).Msg("starting metrics-alerting")

	// ── Core components ──────────────────────────────────────────────────
	s := store.New()

	// Shared sources list — updated by the collector goroutine, read by the engine.
	sources := []string{}
	sourceSet := make(map[string]struct{})

	engine := alertengine.New(s, sources)

	// ── Background goroutines ─────────────────────────────────────────────
	stop := make(chan struct{})
	var wg sync.WaitGroup

	// 1. Read NDJSON metric stream from stdin (piped from Rust collector)
	wg.Add(1)
	go func() {
		defer wg.Done()
		log.Info().Msg("reading metric stream from stdin")
		collector.ReadNDJSON(os.Stdin, s, &sources, sourceSet)
	}()

	// 2. Alert evaluation loop
	wg.Add(1)
	go func() {
		defer wg.Done()
		engine.Run(stop)
	}()

	// ── HTTP Server ───────────────────────────────────────────────────────
	srv := &http.Server{
		Addr:         *addr,
		Handler:      dashboard.New(s, engine).Handler(),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		log.Info().Str("addr", *addr).Msg("HTTP dashboard listening")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal().Err(err).Msg("HTTP server failed")
		}
	}()

	// ── Graceful shutdown ─────────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info().Msg("shutting down…")
	close(stop)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv.Shutdown(ctx) //nolint:errcheck

	wg.Wait()
	log.Info().
		Int64("total_samples", s.TotalSamples()).
		Int("active_alerts", len(engine.ActiveAlerts())).
		Msg("shutdown complete")
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
