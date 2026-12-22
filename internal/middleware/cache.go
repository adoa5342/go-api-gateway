package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"example.com/gateway/internal/metrics"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

type entry struct {
	Status  int
	Headers http.Header
	Body    []byte
}

func (e *entry) send(w http.ResponseWriter, kind string) {
	for k, v := range e.Headers {
		w.Header()[k] = v
	}
	w.Header().Set("X-Cache", kind)
	w.WriteHeader(e.Status)
	w.Write(e.Body)
}

// Stream the leader's response even when capture exceeds the memory budget.
type capture struct {
	http.ResponseWriter
	item *entry
}

func (w *capture) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *capture) WriteHeader(code int) {
	if code >= 200 {
		h := w.Header()
		if code == 200 && len(h.Values("Set-Cookie")) == 0 && len(h.Values("Vary")) == 0 && len(h.Values("Cache-Control")) <= 1 && h.Get("Trailer") == "" && h.Get("Expires") == "" &&
			(h.Get("Cache-Control") == "" || strings.EqualFold(h.Get("Cache-Control"), "public")) {
			headers := h.Clone()
			headers.Del("X-Cache")
			headers.Del("X-RateLimit-Remaining")
			w.item = &entry{Status: code, Headers: headers}
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *capture) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if w.item != nil {
		if err != nil || n != len(p) || len(w.item.Body)+n > 1<<20 {
			w.item = nil
		} else {
			w.item.Body = append(w.item.Body, p...)
		}
	}
	return n, err
}

func eligible(r *http.Request) bool {
	if r.Method != "GET" || r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		return false
	}
	for _, h := range []string{"Authorization", "Cookie", "Range", "Upgrade", "Cache-Control", "Pragma", "If-None-Match", "If-Modified-Since", "If-Match", "If-Unmodified-Since", "X-Api-Key"} {
		if _, ok := r.Header[h]; ok {
			return false
		}
	}
	return true
}

func Cache(db *redis.Client, ttl time.Duration, stats *metrics.Metrics) Middleware {
	var group singleflight.Group
	slots := make(chan struct{}, 16)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Cache", "MISS")
			if ttl == 0 || !eligible(r) {
				next.ServeHTTP(w, r)
				return
			}
			key := fmt.Sprintf("cache:v1:%x", sha256.Sum256([]byte(r.Host+"\n"+r.URL.RequestURI()+"\n"+r.Header.Get("Accept")+"\n"+r.Header.Get("Accept-Encoding")+"\n"+r.Header.Get("Accept-Language"))))
			read := func() (*entry, error) {
				ctx, cancel := context.WithTimeout(r.Context(), 75*time.Millisecond)
				defer cancel()
				raw, err := db.Get(ctx, key).Bytes()
				if err != nil {
					return nil, err
				}
				var e entry
				if json.Unmarshal(raw, &e) != nil || e.Status != 200 || e.Headers == nil {
					return nil, redis.Nil
				}
				return &e, nil
			}
			if hit, err := read(); hit != nil {
				stats.Hits.Add(1)
				hit.send(w, "HIT")
				return
			} else if err != redis.Nil {
				next.ServeHTTP(w, r)
				return
			}
			stats.Misses.Add(1)
			leader := false
			value, _, _ := group.Do(key, func() (any, error) {
				leader = true
				if hit, _ := read(); hit != nil {
					hit.send(w, "HIT")
					return hit, nil
				}
				select {
				case slots <- struct{}{}:
					defer func() { <-slots }()
				default:
					next.ServeHTTP(w, r)
					return (*entry)(nil), nil
				}
				out := &capture{ResponseWriter: w}
				next.ServeHTTP(out, r)
				if out.item != nil {
					if raw, err := json.Marshal(out.item); err == nil {
						ctx, cancel := context.WithTimeout(r.Context(), 75*time.Millisecond)
						defer cancel()
						db.Set(ctx, key, raw, ttl)
					}
				}
				return out.item, nil
			})
			if !leader && r.Context().Err() == nil {
				if e := value.(*entry); e != nil {
					e.send(w, "MISS")
				} else {
					next.ServeHTTP(w, r)
				}
			}
		})
	}
}
