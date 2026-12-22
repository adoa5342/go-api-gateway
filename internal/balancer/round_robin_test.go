package balancer

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"example.com/gateway/internal/middleware"
)

func TestRoundRobin(t *testing.T) {
	// Build a small pool directly so no background health checks change the test.
	pool := &Pool{}
	for _, name := range []string{"one", "two", "three"} {
		backend := &node{target: &url.URL{Host: name}, breaker: middleware.NewBreaker(2, time.Minute)}
		backend.healthy.Store(true)
		pool.nodes = append(pool.nodes, backend)
	}
	// Return the chosen host instead of opening a network connection.
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Upstream", Selected(r).Host)
		w.WriteHeader(http.StatusOK)
	})
	handler := middleware.CircuitBreaker(pool.Balance(echo))
	check := func(status int, host string) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/baseline", nil))
		if w.Code != status || w.Header().Get("X-Upstream") != host {
			t.Fatalf("got %d %q, want %d %q", w.Code, w.Header().Get("X-Upstream"), status, host)
		}
	}
	for _, name := range []string{"one", "two", "three", "one"} {
		check(200, name)
	}
	pool.nodes[1].healthy.Store(false)
	check(200, "three")
	for _, backend := range pool.nodes {
		backend.healthy.Store(false)
	}
	check(503, "")
}
