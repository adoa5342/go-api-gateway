package proxy

import (
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"time"

	"example.com/gateway/internal/balancer"
)

func Transport() *http.Transport {
	return &http.Transport{
		MaxIdleConns:        1000,
		MaxIdleConnsPerHost: 250,
		MaxConnsPerHost:     500,
		IdleConnTimeout:     90 * time.Second,
		DialContext: (&net.Dialer{Timeout: 2 * time.Second,
			KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   3 * time.Second,
		ResponseHeaderTimeout: 4 * time.Second,
		ExpectContinueTimeout: time.Second,
		ForceAttemptHTTP2:     true,
	}
}

func New(t *http.Transport, l *slog.Logger) http.Handler {
	return &httputil.ReverseProxy{Transport: t, ErrorLog: slog.NewLogLogger(l.Handler(), slog.LevelWarn),
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(balancer.Selected(p.In))
			p.SetXForwarded()
		},
		ModifyResponse: func(res *http.Response) error {
			res.Header.Del("X-Cache")
			res.Header.Del("X-RateLimit-Remaining")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			l.Warn("upstream error", "error", err)
			http.Error(w, "bad gateway", 502)
		}}
}
