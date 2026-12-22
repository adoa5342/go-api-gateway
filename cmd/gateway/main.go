package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"example.com/gateway/internal/balancer"
	"example.com/gateway/internal/config"
	"example.com/gateway/internal/dashboard"
	"example.com/gateway/internal/metrics"
	"example.com/gateway/internal/middleware"
	"example.com/gateway/internal/proxy"
	"github.com/redis/go-redis/v9"
)

func main() {
	l := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(l); err != nil {
		l.Error("gateway stopped", "error", err)
		os.Exit(1)
	}
}

func run(l *slog.Logger) error {
	c, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db := redis.NewClient(&redis.Options{
		Addr:                  c.Redis,
		Password:              os.Getenv("REDIS_PASSWORD"),
		PoolSize:              128,
		MaxActiveConns:        256,
		PoolTimeout:           50 * time.Millisecond,
		MaxRetries:            -1,
		DialTimeout:           60 * time.Millisecond,
		ReadTimeout:           60 * time.Millisecond,
		WriteTimeout:          60 * time.Millisecond,
		ContextTimeoutEnabled: true,
		DialerRetries:         1,
	})
	defer db.Close()
	t := proxy.Transport()
	defer t.CloseIdleConnections()
	p := balancer.New(ctx, c.Upstreams, c.Failures, c.Cooldown, t, l)
	m := new(metrics.Metrics)
	routes := map[string]http.Handler{}
	for _, route := range c.Routes {
		routes[route.Path] = middleware.Chain(proxy.New(t, l), m.Track, middleware.Limit(db, route, l), middleware.Cache(db, route.TTL, m), middleware.CircuitBreaker, p.Balance)
	}
	routes["/metrics"] = m
	routes["/health"] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	panel := dashboard.New(ctx, m, p)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dashboard" || strings.HasPrefix(r.URL.Path, "/dashboard/") {
			panel.ServeHTTP(w, r)
			return
		}
		h, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
		h.ServeHTTP(w, r.WithContext(ctx))
	})
	srv := &http.Server{
		Addr:              c.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32768,
		ErrorLog:          slog.NewLogLogger(l.Handler(), slog.LevelWarn),
	}
	ch := make(chan error, 1)
	go func() { l.Info("listening", "addr", c.Listen); ch <- srv.ListenAndServe() }()
	select {
	case err := <-ch:
		return err
	case <-ctx.Done():
	}
	l.Info("draining")
	drain, cancel := context.WithTimeout(context.Background(), 16*time.Second)
	defer cancel()
	if err := srv.Shutdown(drain); err != nil {
		srv.Close()
		return err
	}
	return nil
}
