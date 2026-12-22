#!/usr/bin/env bash
# Check the running stack without stopping services or clearing Redis.
set -euo pipefail
base=${BASE_URL:-http://127.0.0.1:8080}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

curl -fsS "$base/health" -o /dev/null
echo "PASS  Gateway responds"

# A fresh query string avoids an existing cache entry from earlier runs.
url="$base/api/v1/users?check=$(date +%s)-$$-$RANDOM"
for expected in MISS HIT; do
  curl -fsS -D "$tmp/headers" -o "$tmp/$expected" "$url"
  if ! grep -qi "^X-Cache: $expected[[:space:]]*$" "$tmp/headers"; then
    echo "Expected X-Cache: $expected. Check Redis and the route TTL." >&2
    cat "$tmp/headers" >&2
    exit 1
  fi
done
cmp "$tmp/MISS" "$tmp/HIT"
echo "PASS  Cache returned the same body on the second request"

curl -fsS "$base/metrics" -o "$tmp/metrics"
grep -q '^gateway_requests_total{code="200"} ' "$tmp/metrics"
echo "PASS  Metrics include successful requests"
