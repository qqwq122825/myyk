#!/bin/sh
# Disposable PG and Redis, accessible only via Unix sockets inside a private tempdir.
set -eu
cd "$(dirname "$0")/.."
legacy=${1:?usage: scripts/compare.sh path/to/legacy/backend}
legacy=$(cd "$legacy" && pwd -P)
python="$legacy/.venv/bin/python"
test -x "$python"
umask 077
d=$(mktemp -d /tmp/ykgo-test.XXXXXXXX)
d=$(cd "$d" && pwd -P)
cleanup(){
 redis-cli -s "$d/cache.sock" shutdown nosave >/dev/null 2>&1 || :
 if test -f "$d/pg/postmaster.pid"; then pg_ctl -D "$d/pg" -m fast -w stop >/dev/null || return; fi
 rm -rf "$d"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
go build -o "$d/api" ./cmd/api
initdb -D "$d/pg" --auth-local=trust --auth-host=reject --no-locale -E UTF8 >/dev/null
pg_ctl -D "$d/pg" -l "$d/pg.log" -o "-k $d -h '' -p 56071" -w start
redis-server --port 0 --unixsocket "$d/cache.sock" --unixsocketperm 700 --dir "$d" --daemonize yes --pidfile "$d/redis.pid" --logfile "$d/cache.log" --save ""
mkdir "$d/objects"
unset YK_CONFIG YK_DEMO_UI YK_ORIGINS YK_SECURE_COOKIES CONSOLE_ALLOWED_ORIGINS CONSOLE_COOKIE_SECURE CONSOLE_ENV
export YK_POSTGRES="postgres://localhost:56071/postgres?host=$d&sslmode=disable"
export YK_REDIS="unix://$d/cache.sock" YK_OBJECT_ROOT="$d/objects"
export PYTHONPATH="$legacy" PYTHON_DOTENV_DISABLED=1
"$python" -B tests/replay.py "$d"
YK_TEMP_TEST_CLUSTER="$d" go test -race -count=1 -v -run '^TestDemo' ./internal/console
