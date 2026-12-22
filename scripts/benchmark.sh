#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
base=${BASE_URL:-http://127.0.0.1:8080}
n=${N:-10000}
c=${C:-100}
command -v hey >/dev/null || { echo "Install hey with go install github.com/rakyll/hey@latest" >&2; exit 1; }
(( c >= 2 && n >= c && n % c == 0 )) || { echo 'Use C >= 2 and N a positive multiple of C' >&2; exit 1; }
curl -fsS "$base/health" >/dev/null
printf '%-16s %10s %10s %10s %10s  %s\n' scenario RPS p50-ms p95-ms p99-ms statuses
run(){
  hey -H "Accept: application/json" -H "Accept-Encoding: identity" -o csv -n "$2" -c "$c" "$base$3" | tail -n +2 | LC_ALL=C sort -t, -k1,1n | awk -F, -v label="$1" -v expected="$2" '
    {times[NR]=$1*1000; codes[$7]++; if($1+$8>elapsed) elapsed=$1+$8}
    END {
      if(NR!=expected || elapsed<=0){print label " incomplete: " NR "/" expected " responses" >"/dev/stderr"; exit 1}
      printf "%-16s %10.1f %10.2f %10.2f %10.2f  ",label,NR/elapsed,times[int((NR*50+99)/100)],times[int((NR*95+99)/100)],times[int((NR*99+99)/100)]
      for(code in codes) printf "%s=%d ",code,codes[code]
      print ""
    }'
}
url="/api/v1/users?bench=$(date +%s)-$$-$RANDOM"
run baseline "$n" /baseline
run cold-burst "$c" "$url"
curl -H "Accept: application/json" -H "Accept-Encoding: identity" -fsS -D - -o /dev/null "$base$url" | grep -i '^x-cache: HIT' >/dev/null || { echo "Cache did not warm" >&2; exit 1; }
run warm "$n" "$url"
run rate-limit "$n" /limited
if [[ ${CHAOS:-1} == 1 ]]; then
  [[ $base == http://127.0.0.1:8080 ]] || { echo 'Set CHAOS=0 for a custom endpoint' >&2; exit 1; }
  docker compose ps --status running --services | grep -x upstream3 >/dev/null
  trap 'docker compose start upstream3' EXIT
  docker compose stop upstream3
  sleep 6
  run one-down "$n" /baseline
fi
