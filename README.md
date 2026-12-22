# Go API gateway

A Go reverse proxy that distributes requests across three upstream servers. Redis handles response caching and per-client rate limits. The built-in dashboard shows traffic, latency and server health every two seconds.

![Gateway dashboard showing 100 HTTP 200 responses, 13 ms average latency and three healthy upstreams](1.png)

_All 100 demo requests returned HTTP 200. The traffic graph shows the burst ending as the request rate returns to zero._

## Start

Use Docker with Compose v2, Bash, curl and hey. To build locally or install hey, use Go 1.22 or later with a toolchain compatible with your chosen hey version.

```bash
go install github.com/rakyll/hey@latest
export PATH="$(go env GOPATH)/bin:$PATH"
docker compose config
docker compose up --build -d
docker compose ps
curl -i http://127.0.0.1:8080/api/v1/users
curl -i http://127.0.0.1:8080/api/v1/users
curl -s http://127.0.0.1:8080/metrics
```

Wait for the gateway to be healthy. The first request to a fresh key should report MISS and the second HIT. The gateway binds to host loopback. Only the Compose network can reach the mocks and Redis directly.

## Live dashboard

Open [the dashboard](http://127.0.0.1:8080/dashboard) once the gateway is healthy. Go embeds the HTML, CSS, JavaScript and Chart.js 4.4.9 directly in the binary. The page needs no Node installation or external scripts.

If another copy of this project already owns port 8080, run `docker compose down` in the folder that started it first. Then run `docker compose up --build -d` in this folder. Rebuild after editing the embedded files.

### Upstream health and failover

![All three upstream servers are healthy and their circuit breakers are closed](2.png)s

Each server has a health check and a circuit breaker. **Healthy** means the server passed its latest check. **Closed** means the circuit allows requests through. With all three available, the gateway sends uncached requests to each server in turn.

1. Click **Send 100 requests**. The browser sends 25 uncached reads to /baseline and 75 reads to one fresh /api/v1/users URL over about ten seconds. With Redis available and the default settings, expect 74 hits and one miss. If both counters stay at zero, check Redis with `docker compose exec redis redis-cli ping` and review `docker compose logs --tail=30 gateway`. This demo is separate from the benchmark.
2. Run `docker compose stop upstream3`. Allow about eight seconds for health detection and the next screen refresh. Click the button again to see requests continue through the two healthy servers.
3. Run `docker compose start upstream3` and watch the server recover. A failed health check removes a node from rotation. Its circuit can still be closed because the circuit counts failures on actual proxied requests.
4. Run `./scripts/benchmark.sh` to see larger spikes and HTTP 429 responses.

**How the numbers work.** The browser fetches /dashboard/stats every two seconds. The gateway stores a rolling minute of two-second request rates. Short peaks will be averaged over each interval. Average latency, cache counts and HTTP statuses cover the current gateway process since startup. The hit ratio counts initial Redis lookup hits divided by hits plus misses. Bypasses and failed Redis reads are excluded. Dashboard, health and metrics requests do not contribute to traffic. The counters can change during a refresh.

**Where to read the code.** Start with the render function in internal/dashboard/static/app.js. Follow the JSON fields back to internal/dashboard/dashboard.go and internal/metrics/metrics.go. The page uses the same health and breaker state as the load balancer. Chart.js is bundled under its MIT licence in internal/dashboard/static/LICENSE.md.

This unauthenticated demo exposes upstream hostnames. Keep the default loopback binding and restrict /dashboard and /metrics before exposing the gateway externally.

## Follow one request

Try the commands below in the project folder. The Go tests run without Docker. The smoke test sends requests to an already running gateway and checks its health, cache and metrics.

```bash
go test -v ./...
bash scripts/smoke.sh
```

Start with a question from the example below. Why did the first uncached request after two cache hits go to server two?

1. Open `cmd/gateway/main.go` and find `middleware.Chain`. Read the handlers left to right. Each one can answer immediately or call the next one.
2. In `internal/middleware/cache.go`, find `hit.send(w, "HIT")`. Notice the return directly below it. A hit counts towards the rate limit but never reaches the load balancer.
3. In `internal/balancer/round_robin.go`, find `atomic.AddUint64`. Only requests that reach this line advance the shared counter. With all servers healthy, the first miss picked one, two hits reused that response, and the next uncached request picked two.

**Try changing one line.** In `internal/balancer/round_robin_test.go`, change the last expected host in the sequence from `one` to `two`. Run `go test -v ./internal/balancer`, read the failure, then undo the change and rerun. The test uses an in-memory HTTP request and records the selected host without contacting real servers.

The other tests check when the circuit opens, how it recovers and which requests can use the cache. In `circuitbreaker_test.go`, passing true to the completion function records a failure. A success resets the count, so the order of responses matters.

GitHub Actions runs the build, static checks, race-enabled tests and a Docker Compose smoke test on pushes and pull requests. See `.github/workflows/ci.yml`. Run `go test -race ./...` locally to check for unsafe memory access on the paths exercised by the tests.

## Request flow

```mermaid
flowchart TD
  Client --> Metrics --> Limiter --> Cache
  Limiter <-->|Lua| Redis
  Cache <-->|GET and SET| Redis
  Cache -->|miss or bypass| Circuit[Per-node circuit policy]
  Circuit --> Balancer[Atomic round robin]
  Balancer --> Proxy[Reverse proxy]
  Proxy --> A[Mock 1]
  Proxy --> B[Mock 2]
  Proxy --> C[Mock 3]
```

The circuit middleware observes the response. The balancer checks the circuit before committing to a healthy candidate. Five consecutive 5xx or transport failures open that node for 10 seconds. Only one half-open request can probe it. A successful probe closes the circuit. Late responses from older generations cannot reset it. If no node qualifies, the gateway returns 503. A failed upstream exchange can return 502. The gateway never deliberately replays a failed mutation on another node.

Independent GET /health probes run every five seconds with a one-second timeout. Health probes do not reset circuits. Gateway /health indicates liveness. The /metrics endpoint exposes in-flight requests, response counts by status and a latency histogram in seconds. Both administrative paths bypass route middleware.

## Routes and settings

Edit config.yaml and restart the gateway. Paths match exactly and preserve the original path and query. All routes share the configured origin pool.

| Path          | Tokens per second | Burst |  Cache TTL |
| ------------- | ----------------: | ----: | ---------: |
| /api/v1/users |             50000 | 50000 | 60 seconds |
| /baseline     |             50000 | 50000 |   Disabled |
| /limited      |                10 |    20 |   Disabled |

Gateway overrides include CONFIG_PATH, LISTEN_ADDR, REDIS_ADDR, REDIS_PASSWORD and UPSTREAMS (comma-separated HTTP or HTTPS origins). Set these on the gateway process or add them to its Compose environment. Mock settings include PORT, INSTANCE_ID, LATENCY_MS and ERROR_RATE. The last two are shared Compose overrides.

Redis server time drives an atomic bucket per route and socket peer IP. The gateway rebuilds forwarding headers from the incoming connection and discards spoofable forwarded chains. If deployed behind another proxy, configure a trusted peer policy before using these quotas for end clients. A depleted bucket returns 429 with Retry-After in seconds and X-RateLimit-Remaining. Redis failure logs a warning and permits traffic. Redis eviction or restart can reset quotas. Use isolated capacity and monitoring for stricter quotas.

Enable caching only for public data. The key covers host, request URI, Accept, Accept-Encoding and Accept-Language. The gateway bypasses credentials, cookies, conditional and range requests. Custom identity headers and client IP are outside the key. Disable caching for personalised routes. The cache captures up to 1 MiB per response with 16 concurrent captures per route. Larger responses stream through. Responses with cookies, Vary, expiration headers or restrictive cache directives bypass storage. Followers of a shared miss report MISS. Singleflight coalescing is local to one gateway. Redis outages bypass caching.

## Benchmark

```bash
./scripts/benchmark.sh
N=20000 C=200 CHAOS=0 ./scripts/benchmark.sh
LATENCY_MS=40 ERROR_RATE=0.05 docker compose up -d
curl -i http://127.0.0.1:8080/baseline
docker compose up -d
docker compose logs --tail=30 gateway
docker compose down
```

Run the benchmark with the default error rate of zero. N must be a positive multiple of C. The default run uses 10,000 requests and 100 workers. The cold burst uses one request per worker against a fresh shared key. Some arrivals may hit a completed fill. The script verifies HIT before measuring warm traffic. The limited route intentionally yields 429 responses. RPS includes all completed HTTP statuses. Percentiles use nearest ranks over hey CSV timings in milliseconds. Compare error counts alongside throughput.

By default the final test stops upstream3, waits six seconds for health detection, measures the uncached path and restarts the mock on exit. Run only against a disposable stack. Set CHAOS=0 to leave containers untouched or to use BASE_URL with a separate deployment.

## Example results from one MacBook Air run

Docker Desktop, 100 workers, 10 ms configured mock latency. The gateway container was capped at two CPUs and 256 MiB. All three runs below returned 10,000 successful responses each.

| Scenario                      | Requests/s |     p50 |     p95 |     p99 |
| ----------------------------- | ---------: | ------: | ------: | ------: |
| Uncached                      |      5,574 | 15.4 ms | 23.6 ms | 66.2 ms |
| Warm cache                    |     10,605 |  8.6 ms | 15.0 ms | 22.9 ms |
| One backend offline, uncached |      5,498 | 16.4 ms | 25.8 ms | 34.3 ms |

The warm run handled about 1.9 times as many requests per second. Its p99 of 22.9 ms means about 99 in 100 requests finished within that time. A cache hit skips the mock server's artificial delay, which helps explain the improvement.

The separate rate-limit run returned 27 successes and 9,973 HTTP 429 responses. Counting those quick rejections as successful user lookups would overstate throughput. The one-backend-offline measurement started after a six-second wait, so it gives no evidence about errors during that wait. Treat these numbers as observations from a single local run.

## Local verification

```bash
go mod tidy
go build ./...
go vet ./...
bash -n scripts/benchmark.sh
docker compose config --quiet
```

SIGINT and SIGTERM allow up to 16 seconds for the gateway to drain. Before public deployment, terminate TLS, restrict metrics access, configure authentication, tune quotas and validate resource limits under the intended workload. The supplied Redis service is ephemeral and has no failover replica.
