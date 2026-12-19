#!/bin/bash
# Operates on this instance only, not processes found by scanning ports.
set -euo pipefail
cd "$(dirname "$0")/.."
case "${1:-status}" in
 start) exec ./scripts/local.sh --demo ;;
 status|stop) ;;
 *) echo "Usage: $0 {start|status|stop}" >&2; exit 2 ;;
esac
file=.demo/running/pid
if [[ ! -f "$file" ]]; then echo "Local demo is not running" >&2; exit 1; fi
pid=$(cat "$file")
if ! [[ "$pid" =~ ^[1-9][0-9]+$ ]] || [[ "$pid" == 1 ]] ||
   ! ps -p "$pid" -o command= | grep -Eq '(^|/)bash (\./)?scripts/local.sh --demo$' ||
   ! lsof -a -p "$pid" -d cwd -Fn | grep -Fxq "n$(pwd -P)"; then
 echo "Unable to verify the demo supervisor. No signal sent." >&2
 exit 1
fi
if [[ "${1:-status}" == stop ]]; then
 kill -TERM "$pid"
 for n in {1..25}; do [[ ! -f "$file" ]] && { echo "Demo stopped"; exit 0; }; sleep 1; done
 echo "Shutdown still pending" >&2; exit 1
fi
for port in 9180 9182 9183; do
 printf '127.0.0.1:%s ' "$port"
 curl --noproxy '*' -fsS --max-time 3 "http://127.0.0.1:$port/readyz"
done
