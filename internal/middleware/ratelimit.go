package middleware

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"example.com/gateway/internal/config"
	"github.com/redis/go-redis/v9"
)

const bucket = `
local t=redis.call('TIME')
local now=tonumber(t[1])+tonumber(t[2])/1000000
local rate,cap=tonumber(ARGV[1]),tonumber(ARGV[2])
local s=redis.call('HMGET',KEYS[1],'tokens','ts')
local tokens=math.min(cap,(tonumber(s[1]) or cap)+math.max(0,now-(tonumber(s[2]) or now))*rate)
local retry=0
if tokens>=1 then tokens=tokens-1 else retry=math.ceil((1-tokens)/rate) end
redis.call('HSET',KEYS[1],'tokens',tokens,'ts',now)
redis.call('EXPIRE',KEYS[1],math.ceil(cap/rate)+1)
return {math.floor(tokens),retry}
`

func Limit(db *redis.Client, c config.Route, l *slog.Logger) Middleware {
	script := redis.NewScript(bucket)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				ip = r.RemoteAddr
			}
			ctx, cancel := context.WithTimeout(r.Context(), 75*time.Millisecond)
			result, e := script.Run(ctx, db, []string{"bucket:" + c.Path + ":" + ip}, c.Rate, c.Burst).Int64Slice()
			cancel()
			if e != nil || len(result) != 2 {
				l.Warn("rate limiter failed open", "error", e)
			} else {
				w.Header().Set("X-RateLimit-Remaining", strconv.FormatInt(result[0], 10))
				if result[1] > 0 {
					w.Header().Set("Retry-After", strconv.FormatInt(result[1], 10))
					http.Error(w, "too many requests", 429)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
