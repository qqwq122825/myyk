#!/bin/bash
# Start only this project's local development stack. Never read the old .env.
set +x
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
schema=ykgo
base="$(pwd -P)/.local"
unset YK_DEMO_UI YK_INIT_USERNAME YK_INSTALL_DIR YK_INSTALL_ORIGIN YK_PG_FILE
web=no
install_only=no
if [[ "${1:-}" == --demo ]]; then
 base="$(pwd -P)/.demo"
 schema=ykgo_demo
 export YK_API=127.0.0.1:9180 YK_WS=127.0.0.1:9182 YK_WORKER=127.0.0.1:9183
 export YK_ORIGINS=http://127.0.0.1:9180,http://localhost:9180 YK_SECURE_COOKIES=false
 export YK_DEMO_UI="$base/ui"
elif [[ "${1:-}" == --web ]]; then
 web=yes
 export YK_INSTALL_DIR="$base" YK_INSTALL_ORIGIN="http://${YK_API:-127.0.0.1:9101}"
 export YK_ORIGINS="$YK_INSTALL_ORIGIN" YK_SECURE_COOKIES=false
 unset YK_ROUTING YK_OBJECT_BACKEND YK_TEST_POSTGRES
elif [[ "${1:-}" == --install ]]; then
 install_only=yes
 unset YK_ROUTING YK_OBJECT_BACKEND YK_TEST_POSTGRES
elif [[ $# -ne 0 ]]; then
 echo "Usage: $0 [--demo|--install|--web]" >&2; exit 2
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
panel=no
if [[ "$schema" == ykgo && ( "$web" == yes || -e "$base/database.json" ) ]]; then
 panel=yes
 unset YK_POSTGRES
 export YK_PG_FILE="$base/database.json"
 if [[ "$web" != yes && ! -f "$base/install.lock" ]]; then
   echo '请先使用 ./install web 完成网页安装。' >&2; exit 1
 fi
else
 export YK_POSTGRES="postgres://localhost:56071/postgres?host=$base&sslmode=disable"
fi
export YK_REDIS="unix://$base/cache.sock"
if [[ "$schema" == ykgo_demo ]]; then
 ./scripts/build-demo.sh
fi
make build
if [[ "$panel" == no ]]; then
 if [[ ! -d "$base/pg" ]]; then
  initdb -D "$base/pg" --auth-local=peer --auth-host=reject --no-locale -E UTF8 >/dev/null
 fi
 pg_ctl -D "$base/pg" -l "$base/pg.log" -o "-k $base -h '' -p 56071" -w start
 started_pg=yes
fi
redis-server --port 0 --unixsocket "$base/cache.sock" --unixsocketperm 700 --dir "$base" --daemonize yes --pidfile "$base/cache.pid" --logfile "$base/cache.log" --save ""
started_cache=yes
if [[ "$panel" == yes ]]; then
 if [[ -f "$base/database.json" ]]; then bin/api migrate; fi
 if [[ "$web" != yes ]]; then
   source scripts/install-lib.sh
   lock="$base/install.lock"
   read_lock
   [[ "$state" == ready ]] || die '请先使用 ./install web 完成网页安装。'
 fi
else
 bin/api migrate
 existing=$(psql -X -v ON_ERROR_STOP=1 -h "$base" -p 56071 -d postgres -Atc "SELECT username FROM $schema.users WHERE id='00000000-0000-0000-0000-000000000001' AND role='superadmin'")
 if [[ "$schema" == ykgo_demo ]]; then
  if [[ -z "$existing" ]]; then
    if [[ -t 0 ]]; then
      IFS= read -rs -p 'Set demo admin password: ' password; echo
      printf '%s\n' "$password" | bin/api init-admin
      unset password
    else
      bin/api init-admin
    fi
  fi
 else
  source scripts/install-lib.sh
  lock="$base/install.lock"
  create_admin() { YK_INIT_USERNAME="$name" bin/api init-admin; }
  ensure_admin "$existing"
 fi
 if [[ "$schema" == ykgo_demo ]]; then bin/api seed-demo; fi
fi
printf '%s\n' "$$" >"$base/running/pid"
for role in api ws worker; do "bin/$role" & children+=("$!"); done
if [[ "$schema" != ykgo_demo ]]; then
 for role in api ws worker; do ./deploy/ready.sh "$role"; done
 for p in "${children[@]}"; do kill -0 "$p"; done
 if [[ "$web" == yes ]]; then
   echo "网页安装入口：$YK_INSTALL_ORIGIN/install"
 elif [[ ! -f "$lock" || "${state:-}" != ready ]]; then
   finish_lock
 fi
 if [[ "$install_only" == yes ]]; then echo '本地初始化完成，服务自检通过。用 ./install start 前台启动。'; exit 0; fi
fi
while true; do
 for p in "${children[@]}"; do
   if ! kill -0 "$p" 2>/dev/null; then echo "Service exited, stopping local stack" >&2; exit 1; fi
 done
 sleep 1
done
