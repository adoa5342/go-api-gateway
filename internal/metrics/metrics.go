package metrics

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"time"
)

type Metrics struct {
	Hits, Misses    atomic.Uint64
	active          atomic.Int64
	requests, nanos atomic.Uint64
	codes           [600]atomic.Uint64
	buckets         [10]atomic.Uint64
}

func bounds() [10]int64 { return [10]int64{1, 2, 5, 10, 20, 50, 100, 250, 500, 1000} }

type writer struct {
	http.ResponseWriter
	code int
}

func (w *writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *writer) WriteHeader(code int) {
	if code >= 200 && w.code == 0 {
		w.code = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (m *Metrics) Track(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		m.active.Add(1)
		out := &writer{ResponseWriter: w}
		defer func() {
			m.active.Add(-1)
			ns := time.Since(start).Nanoseconds()
			m.nanos.Add(uint64(ns))
			m.requests.Add(1)
			if out.code == 0 {
				out.code = 200
			}
			if out.code < len(m.codes) {
				m.codes[out.code].Add(1)
			}
			for i, ms := range bounds() {
				if ns <= ms*1e6 {
					m.buckets[i].Add(1)
					break
				}
			}
		}()
		next.ServeHTTP(out, r)
	})
}

func (m *Metrics) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	fmt.Fprintf(w, "gateway_inflight %d\n", m.active.Load())
	for i := range m.codes {
		if n := m.codes[i].Load(); n > 0 {
			fmt.Fprintf(w, "gateway_requests_total{code=%q} %d\n", fmt.Sprint(i), n)
		}
	}
	fmt.Fprintln(w, "# TYPE gateway_duration_seconds histogram")
	var sum uint64
	for i, ms := range bounds() {
		sum += m.buckets[i].Load()
		fmt.Fprintf(w, "gateway_duration_seconds_bucket{le=\"%g\"} %d\n", float64(ms)/1000, sum)
	}
	n := m.requests.Load()
	fmt.Fprintf(w, "gateway_duration_seconds_bucket{le=\"+Inf\"} %d\ngateway_duration_seconds_count %d\ngateway_duration_seconds_sum %g\n", n, n, float64(m.nanos.Load())/1e9)
}

type Summary struct {
	Total        uint64
	AverageMS    float64
	Hits, Misses uint64
	Codes        map[int]uint64
}

func (m *Metrics) Total() uint64 { return m.requests.Load() }

func (m *Metrics) Summary() Summary {
	s := Summary{Total: m.Total(), Hits: m.Hits.Load(), Misses: m.Misses.Load(), Codes: make(map[int]uint64)}
	if s.Total > 0 {
		s.AverageMS = float64(m.nanos.Load()) / float64(s.Total) / 1e6
	}
	for i := range m.codes {
		if n := m.codes[i].Load(); n > 0 {
			s.Codes[i] = n
		}
	}
	return s
}
