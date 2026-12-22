// Package dashboard serves an embedded monitoring page and a read-only JSON feed.
package dashboard

import (
	"context"
	"embed"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"example.com/gateway/internal/balancer"
	"example.com/gateway/internal/metrics"
)

//go:embed static/*
var assets embed.FS

type sample struct {
	Time int64
	RPS  float64
}

// Keep the latest minute even if nobody has the dashboard open.
type history struct {
	mu     sync.Mutex
	points []sample
}

func (h *history) record(ctx context.Context, m *metrics.Metrics) {
	last, previous := time.Now(), m.Total()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			total := m.Total()
			rate := float64(total-previous) / now.Sub(last).Seconds()
			h.mu.Lock()
			h.points = append(h.points, sample{now.UnixMilli(), rate})
			for len(h.points) > 0 && h.points[0].Time < now.Add(-time.Minute).UnixMilli() {
				h.points = h.points[1:]
			}
			h.mu.Unlock()
			last, previous = now, total
		}
	}
}

func New(ctx context.Context, m *metrics.Metrics, p *balancer.Pool) http.Handler {
	var h history
	go h.record(ctx, m)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /dashboard/stats", func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		samples := append([]sample{}, h.points...)
		h.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(struct {
			metrics.Summary
			Nodes   []balancer.Status
			Traffic []sample
		}{m.Summary(), p.Status(), samples})
	})
	for path, file := range map[string]string{"/dashboard": "index.html", "/dashboard/{$}": "index.html", "/dashboard/style.css": "style.css", "/dashboard/app.js": "app.js", "/dashboard/chart.js": "chart.js"} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'")
			http.ServeFileFS(w, r, assets, "static/"+file)
		})
	}
	return mux
}
