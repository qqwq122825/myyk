#!/bin/bash
# Run one loopback test against a dedicated process; no tuning of system limits.
set -euo pipefail
cd "$(dirname "$0")/.."
make build
out=$(mktemp -d "${TMPDIR:-/tmp}/ykgo-bench.XXXXXXXX")
echo "Results: $out"
unset YK_CONFIG YK_REDIS YK_POSTGRES
export GOMAXPROCS=4 YK_WS=127.0.0.1:19702,127.0.0.1:19712
bin/ws 2>"$out/ws.log" & pid=$!
trap 'kill -TERM "$pid" 2>/dev/null || true' EXIT
sleep 1
kill -0 "$pid"
curl -fsS http://127.0.0.1:19702/readyz
ps -p "$pid" -o rss=,%cpu=,time= > "$out/perf"
bin/sim -ports 19702,19712 -source-first 22000 -n 20000 -qps 102000 -duration 20s -burst "${1:-1}" > "$out/result.json" 2> "$out/sim.err" & probe=$!
while kill -0 "$probe" 2>/dev/null; do
 ps -p "$pid" -o rss=,%cpu=,time= >> "$out/perf"
 curl -fsS --max-time 3 http://127.0.0.1:19702/metrics | grep -E '^(yk_connections |yk_messages_out_total |yk_pong_timeouts_total |go_goroutines |go_memstats_heap_alloc_bytes )' | tr '\n' ' ' >> "$out/stats" || echo "sample unavailable" >> "$out/stats"
 echo >> "$out/stats"
 sleep 1
done
rc=0
wait "$probe" || rc=$?
kill -TERM "$pid";wait "$pid";trap - EXIT
cat "$out/sim.err" "$out/result.json"
exit "$rc"
