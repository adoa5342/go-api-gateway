package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ms, e := strconv.Atoi(env("LATENCY_MS", "10"))
	rate, err := strconv.ParseFloat(env("ERROR_RATE", "0"), 64)
	if e != nil || ms < 0 || ms > 3600000 || err != nil || math.IsNaN(rate) || rate < 0 || rate > 1 {
		log.Error("invalid latency or error rate")
		os.Exit(1)
	}
	id := env("INSTANCE_ID", "local")
	data, _ := json.Marshal(map[string]any{"instance": id, "users": []string{"Ada", "Grace", "Linus"}})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	users := func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(time.Duration(ms) * time.Millisecond):
		case <-r.Context().Done():
			return
		}
		w.Header().Set("X-Upstream", id)
		if rand.Float64() < rate {
			http.Error(w, "injected failure", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public")
		w.Write(data)
	}
	for _, path := range []string{"/api/v1/users", "/baseline", "/limited"} {
		mux.HandleFunc("GET "+path, users)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{
		Addr:              ":" + env("PORT", "8081"),
		Handler:           mux,
		ReadHeaderTimeout: 3 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	ch := make(chan error, 1)
	go func() { ch <- srv.ListenAndServe() }()
	select {
	case err := <-ch:
		log.Error("listen", "error", err)
		os.Exit(1)
	case <-ctx.Done():
	}
	drain, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := srv.Shutdown(drain); err != nil {
		log.Warn("shutdown", "error", err)
		srv.Close()
	}
}
