package dashboard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/gateway/internal/balancer"
	"example.com/gateway/internal/metrics"
)

func TestDashboard(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := new(metrics.Metrics)
	panel := New(ctx, m, new(balancer.Pool))
	for _, path := range []string{"/dashboard", "/dashboard/", "/dashboard/app.js", "/dashboard/chart.js", "/dashboard/style.css"} {
		w := httptest.NewRecorder()
		panel.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Body.Len() == 0 {
			t.Fatalf("%s returned %d (%d bytes)", path, w.Code, w.Body.Len())
		}
	}
	m.Track(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) })).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/limited", nil))
	w := httptest.NewRecorder()
	panel.ServeHTTP(w, httptest.NewRequest("GET", "/dashboard/stats", nil))
	var got metrics.Summary
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Total != 1 || got.Codes[429] != 1 {
		t.Fatalf("unexpected stats: %+v", got)
	}
}
