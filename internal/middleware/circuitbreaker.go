package middleware

import (
	"context"
	"net/http"
	"sync"
	"time"
)

type state uint8

const (
	closed state = iota
	open
	halfOpen
)

type Breaker struct {
	mu              sync.Mutex
	mode            state
	generation      uint64
	failures, limit int
	until           time.Time
	cooldown        time.Duration
}

func NewBreaker(n int, d time.Duration) *Breaker { return &Breaker{limit: n, cooldown: d} }

// A generation prevents late responses from changing a newer circuit.
func (b *Breaker) Admit() func(bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.mode {
	case open:
		if time.Now().Before(b.until) {
			return nil
		}
		b.mode = halfOpen
	case halfOpen:
		return nil
	}
	gen := b.generation
	return func(failed bool) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if gen != b.generation {
			return
		}
		if !failed {
			if b.mode == halfOpen {
				b.generation++
			}
			b.mode = closed
			b.failures = 0
			return
		}
		b.failures++
		if b.mode == halfOpen || b.failures >= b.limit {
			b.mode = open
			b.generation++
			b.until = time.Now().Add(b.cooldown)
		}
	}
}

// Each request owns a single permit. The balancer reserves it only for a
// healthy candidate. The outer middleware observes completion of the body.
type permitKey struct{}
type Permit struct {
	finish func(bool)
	failed bool
}

func (p *Permit) Try(b *Breaker) bool {
	p.finish = b.Admit()
	return p.finish != nil
}

func RequestPermit(ctx context.Context) *Permit { return ctx.Value(permitKey{}).(*Permit) }

type observed struct {
	http.ResponseWriter
	permit *Permit
}

func (w *observed) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *observed) WriteHeader(status int) {
	if status >= 500 {
		w.permit.failed = true
	}
	w.ResponseWriter.WriteHeader(status)
}

func CircuitBreaker(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := new(Permit)
		completed := false
		defer func() {
			if p.finish != nil {
				p.finish((p.failed || !completed) && r.Context().Err() != context.Canceled)
			}
		}()
		ctx := context.WithValue(r.Context(), permitKey{}, p)
		next.ServeHTTP(&observed{w, p}, r.WithContext(ctx))
		completed = true
	})
}

// State reports the current circuit without attempting a recovery probe.
func (b *Breaker) State() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return [...]string{"Closed", "Open", "Half-open"}[b.mode]
}
