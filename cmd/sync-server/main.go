package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"astraia-todo/pkg/protocol"
	"astraia-todo/pkg/server"
)

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	var (
		addr          = flag.String("addr", envOrDefault("ASTRAIA_ADDR", ":8080"), "HTTP listen address")
		dbPath        = flag.String("db", envOrDefault("ASTRAIA_DB", "astraia-server.db"), "SQLite database path")
		token         = flag.String("token", os.Getenv("ASTRAIA_TOKEN"), "Pre-shared Bearer auth token (required)")
		maxDriftStr   = flag.String("max-drift", envOrDefault("ASTRAIA_MAX_DRIFT", "5m"), "Maximum allowed client clock drift")
		compactRetain = flag.Int64("compact-retain", 0, "Auto-compact deltas older than base_seq - retain (0 disables)")
	)
	if envRetain := os.Getenv("ASTRAIA_COMPACT_RETAIN"); envRetain != "" {
		if n, err := strconv.ParseInt(envRetain, 10, 64); err == nil {
			*compactRetain = n
		}
	}
	flag.Parse()

	if *token == "" {
		log.Fatal("refusing to start: -token or ASTRAIA_TOKEN must be non-empty")
	}
	maxDrift, err := time.ParseDuration(*maxDriftStr)
	if err != nil || maxDrift <= 0 {
		maxDrift = protocol.DefaultMaxClockDrift
	}

	store, err := server.NewSQLiteStore(*dbPath)
	if err != nil {
		log.Fatalf("open server store: %v", err)
	}
	defer store.Close()

	h := server.NewHandler(store, server.Config{
		AuthToken:            *token,
		MaxClockDrift:        maxDrift,
		AutoCompactRetainSeq: *compactRetain,
	})

	srv := &http.Server{
		Addr:              *addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("astraia sync-server listening on %s (db=%s)", *addr, *dbPath)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down sync-server...")
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
}
