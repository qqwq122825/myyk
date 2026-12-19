#!/bin/bash
# Isolated loopback only. Arguments: burst profile bytes connections qps duration.
set -euo pipefail
cd "$(dirname "$0")/.."
out=$(mktemp -d "${TMPDIR:-/tmp}/ykgo-bench.XXXXXXXX")
echo "Results: $out"
unset YK_CONFIG YK_REDIS YK_POSTGRES YK_SCHEMA YK_MAILBOX YK_API YK_WORKER
if [[ -z ${BENCH_WS:-} || -z ${BENCH_SIM:-} ]]; then
 go build -trimpath -o "$out/" ./cmd/ws ./cmd/sim
fi
port=${BENCH_PORT:-19702}
port2=$((port+1))
export GOMAXPROCS=4 YK_WS=127.0.0.1:$port,127.0.0.1:$port2 YK_PING_SECONDS=${BENCH_PING:-15}
if [[ ${2:-wire} == *large-* ]]; then
 printf '%s\n' '{"modules":{"echo":{"large_echo":"true"}}}' > "$out/bench.json"
 export YK_CONFIG="$out/bench.json"
fi
"${BENCH_WS:-$out/ws}" 2>"$out/ws.log" & pid=$!
probe=
cleanup(){
 if [[ -n "$probe" ]];then kill -TERM "$probe" 2>/dev/null || :; wait "$probe" || :;fi
 kill -TERM "$pid" 2>/dev/null || :; wait "$pid" || :
}
trap cleanup EXIT
sleep 0.4
kill -0 "$pid"
base="http://127.0.0.1:$port"
curl --noproxy '*' -fsS --max-time 3 "$base/readyz"
sample(){
 ps -p "$pid" -o rss=,%cpu=,time= >> "$out/perf"
 curl --noproxy '*' -fsS --max-time 2 "$base/metrics" | grep -E '^(yk_connections |yk_messages_out_total |yk_pong_timeouts_total |yk_dropped_total |go_goroutines |go_memstats_alloc_bytes_total |go_memstats_heap_alloc_bytes )' | tr '\n' ' ' >> "$out/stats" || echo "sample unavailable" >> "$out/stats"
 echo >> "$out/stats"
}
sample
n=${4:-20000}
first=0
if ((n>=10000));then first=${BENCH_FIRST:-21000};fi
"${BENCH_SIM:-$out/sim}" -ports "$port,$port2" -source-first "$first" -n "$n" -qps "${5:-102000}" -duration "${6:-20s}" -burst "${1:-1}" -profile "${2:-wire}" -bytes "${3:-32}" > "$out/result.json" 2>"$out/sim.err" & probe=$!
while kill -0 "$probe" 2>/dev/null;do
 sample
 sleep 0.5
done
rc=0
wait "$probe" || rc=$?
probe=
sample
kill -TERM "$pid";wait "$pid";trap - EXIT
cat "$out/sim.err" "$out/result.json"
awk -v n="$n" 'NR==1 {base=$1} $1>rss {rss=$1} $2>cpu {cpu=$2} END {printf "peak_RSS_KiB=%d delta_KiB_per_requested_conn=%.3f peak_cpu_pct=%.1f\n",rss,(rss-base)/n,cpu}' "$out/perf"
exit "$rc"
