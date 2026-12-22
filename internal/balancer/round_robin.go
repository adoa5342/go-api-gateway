package balancer

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"example.com/gateway/internal/middleware"
)

type node struct {
	target  *url.URL
	healthy atomic.Bool
	breaker *middleware.Breaker
}

type Pool struct {
	cursor uint64
	nodes  []*node
}

func New(ctx context.Context, origins []string, n int, d time.Duration, t http.RoundTripper, log *slog.Logger) *Pool {
	p := new(Pool)
	client := &http.Client{
		Transport:     t,
		Timeout:       time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for _, s := range origins {
		u, _ := url.Parse(s)
		x := &node{target: u, breaker: middleware.NewBreaker(n, d)}
		x.healthy.Store(true)
		p.nodes = append(p.nodes, x)
		go func() {
			tick := time.NewTicker(5 * time.Second)
			defer tick.Stop()
			for {
				req, _ := http.NewRequestWithContext(ctx, "GET", u.ResolveReference(&url.URL{Path: "/health"}).String(), nil)
				res, err := client.Do(req)
				ok := err == nil && res.StatusCode/100 == 2
				if res != nil {
					res.Body.Close()
				}
				if x.healthy.Swap(ok) != ok && ctx.Err() == nil {
					log.Info("health changed", "origin", s, "healthy", ok)
				}
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
			}
		}()
	}
	return p
}

type targetKey struct{}

func Selected(r *http.Request) *url.URL { return r.Context().Value(targetKey{}).(*url.URL) }
func (p *Pool) Balance(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		permit := middleware.RequestPermit(r.Context())
		start := atomic.AddUint64(&p.cursor, 1) - 1
		for i := range p.nodes {
			x := p.nodes[(start+uint64(i))%uint64(len(p.nodes))]
			if !x.healthy.Load() {
				continue
			}
			if permit.Try(x.breaker) {
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), targetKey{}, x.target)))
				return
			}
		}
		http.Error(w, "no available upstream", 503)
	})
}

type Status struct {
	Host    string
	Healthy bool
	Circuit string
}

func (p *Pool) Status() []Status {
	result := make([]Status, 0, len(p.nodes))
	for _, n := range p.nodes {
		result = append(result, Status{n.target.Host, n.healthy.Load(), n.breaker.State()})
	}
	return result
}
