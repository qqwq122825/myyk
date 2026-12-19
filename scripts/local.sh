#!/bin/bash
# Start only this project's local development stack. Never read the old .env.
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
schema=ykgo
base="$(pwd -P)/.local"
unset YK_DEMO_UI
if [[ "${1:-}" == --demo ]]; then
 base="$(pwd -P)/.demo"
 schema=ykgo_demo
 export YK_API=127.0.0.1:9180 YK_WS=127.0.0.1:9182 YK_WORKER=127.0.0.1:9183
 export YK_ORIGINS=http://127.0.0.1:9180,http://localhost:9180 YK_SECURE_COOKIES=false
 export YK_DEMO_UI="$base/ui"
elif [[ $# -ne 0 ]]; then
 echo "Usage: $0 [--demo]" >&2; exit 2
fi
if [[ -L "$base" ]]; then echo "Refusing a symlinked data directory" >&2; exit 1; fi
mkdir -p "$base/objects"
chmod 700 "$base" "$base/objects"
if [[ "$base" =~ [^a-zA-Z0-9/._-] || ${#base} -gt 78 ]]; then
 echo "Use a short ASCII project path without spaces for local Unix sockets" >&2; exit 1
fi
if ! mkdir "$base/running" 2>/dev/null; then
 echo "Local stack lock exists; check running processes before removing it." >&2; exit 1
fi
children=()
started_pg=no
started_cache=no
cleanup(){
 trap - EXIT INT TERM
 if (( ${#children[@]} )); then
   for p in "${children[@]}"; do kill -TERM "$p" 2>/dev/null || :; done
   for p in "${children[@]}"; do wait "$p" 2>/dev/null || :; done
 fi
 if [[ "$started_cache" == yes ]]; then redis-cli -s "$base/cache.sock" shutdown nosave >/dev/null || :; fi
 if [[ "$started_pg" == yes ]]; then pg_ctl -D "$base/pg" -m fast -w stop >/dev/null || :; fi
 rm -f "$base/running/pid"
 rmdir "$base/running"
}
trap cleanup EXIT
trap 'exit 0' TERM INT
unset YK_CONFIG
export YK_SCHEMA="$schema" YK_OBJECT_ROOT="$base/objects"
export YK_POSTGRES="postgres://localhost:56071/postgres?host=$base&sslmode=disable"
export YK_REDIS="unix://$base/cache.sock"
if [[ "$schema" == ykgo_demo ]]; then
 ./scripts/build-demo.sh
fi
make build
if [[ ! -d "$base/pg" ]]; then
 initdb -D "$base/pg" --auth-local=peer --auth-host=reject --no-locale -E UTF8 >/dev/null
fi
pg_ctl -D "$base/pg" -l "$base/pg.log" -o "-k $base -h '' -p 56071" -w start
started_pg=yes
redis-server --port 0 --unixsocket "$base/cache.sock" --unixsocketperm 700 --dir "$base" --daemonize yes --pidfile "$base/cache.pid" --logfile "$base/cache.log" --save ""
started_cache=yes
bin/api migrate
if [[ "$(psql -X -h "$base" -p 56071 -d postgres -Atc "select count(*) from $schema.users where username='admin'")" == 0 ]]; then
 if [[ -t 0 ]]; then
   read -rs -p 'Set local admin password (8-128 characters): ' password
   echo
   printf '%s\n' "$password" | bin/api init-admin
   unset password
 else
   bin/api init-admin
 fi
fi
if [[ "$schema" == ykgo_demo ]]; then bin/api seed-demo; fi
printf '%s\n' "$$" >"$base/running/pid"
for role in api ws worker; do "bin/$role" & children+=("$!"); done
while true; do
 for p in "${children[@]}"; do
   if ! kill -0 "$p" 2>/dev/null; then echo "Service exited, stopping local stack" >&2; exit 1; fi
 done
 sleep 1
done
