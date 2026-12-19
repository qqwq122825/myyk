#!/bin/bash
# Install this reviewed copy outside src. Never execute tracked hooks as root.
set -euo pipefail
umask 022
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
cd /opt/ykgo
exec 9>/run/ykgo-release.lock
flock -n 9 || { echo 'A release is in progress' >&2; exit 1; }
app=(ykgo@api ykgo@ws ykgo@worker)
if systemctl cat ykgo-web.service >/dev/null 2>&1; then
    app+=(ykgo-web.service)
fi
check_running_programs() {
    local role unit path pid running expected
    for role in api ws worker web; do
        if [[ "$role" == web ]]; then
            unit=ykgo-web.service
            path=/opt/ykgo/bin/site/ykgo-web
        else
            unit=ykgo@$role.service
            path=/opt/ykgo/bin/$role
        fi
        pid=$(systemctl show "$unit" -p MainPID --value)
        [[ "$pid" =~ ^[1-9][0-9]*$ && -r "/proc/$pid/exe" ]] || { echo "$unit is not running" >&2; return 1; }
        running=$(sha256sum "/proc/$pid/exe"); running=${running%% *}
        expected=$(sha256sum "$path"); expected=${expected%% *}
        [[ "$running" == "$expected" ]] || { echo "$unit is running a different executable" >&2; return 1; }
        echo "Program verified: $unit sha256=$running"
    done
}
check_public_ui() {
    if [[ ! -f /etc/ykgo/ui-origin ]]; then
        echo 'Public UI verification is NOT configured; this is not UI acceptance.'
        return 0
    fi
    local origin
    origin=$(cat /etc/ykgo/ui-origin)
    [[ -x /opt/ykgo/deploy/check-ui.py ]] || { echo 'Reviewed check-ui.py is missing' >&2; return 1; }
    check_running_programs || return 1
    runuser -u ykgo -- env -i PATH=/usr/bin:/bin python3 /opt/ykgo/deploy/check-ui.py \
        "$origin" --assets-dir /opt/ykgo/bin/site --loopback
}
activate() {
    ln -s "$1" ".next.$$"
    mv -Tf ".next.$$" bin
}
previous=$(readlink bin || :)
if [[ "${1:-}" == rollback ]]; then
    target=$(readlink previous)
    [[ "$target" =~ ^releases/[a-f0-9]{40}$ && -x "$target/api" ]]
    activate "$target"
    systemctl restart "${app[@]}"
    exit
fi
gitmain() { git -C src "$@"; }
revision=$(gitmain rev-parse --verify refs/heads/main)
[[ "$revision" =~ ^[a-f0-9]{40}$ && $(gitmain symbolic-ref HEAD) == refs/heads/main ]]
[[ $(gitmain rev-parse refs/remotes/origin/main) == "$revision" ]]
dest="releases/$revision"
if [[ "$previous" == "$dest" ]]; then
    check_public_ui
    echo "Already active: $revision"
    exit
fi
if [[ -n "$previous" ]]; then
    [[ "$previous" =~ ^releases/[a-f0-9]{40}$ ]]
    gitmain merge-base --is-ancestor "${previous#releases/}" "$revision"
fi
# A frontend-only pull must not migrate the DB or restart the active Go roles.
# Compare against the running revision, not HEAD^ (one pull can span commits).
backend=1
frontend=1
if [[ -n "$previous" && -x "$previous/site/ykgo-web" ]]; then
    old=${previous#releases/}
    if gitmain diff --quiet "$old" "$revision" -- go.mod go.sum cmd pkg internal \
        ':(exclude)cmd/web/site/**' ':(exclude,glob)**/*_test.go'; then
        backend=0
    fi
    if gitmain diff --quiet "$old" "$revision" -- web; then
        frontend=0
    fi
    # Older releases did not publish the favicon; rebuild instead of copying a missing asset.
    if [[ ! -s "$previous/site/favicon.svg" ]]; then
        frontend=1
    fi
fi
stage=$(mktemp -d /opt/ykgo/build.XXXXXXXX)
tmp=
cleanup() {
    rm -rf -- "$stage"
    if [[ -n "$tmp" ]]; then rm -rf -- "$tmp"; fi
}
trap cleanup EXIT
chown ykbuild "$stage"
build=(runuser -u ykbuild -- env -i HOME=/var/cache/ykbuild PATH=/usr/bin:/bin GOTOOLCHAIN=local GOMAXPROCS=2 CGO_ENABLED=0)
if [[ ! -d "$dest" ]]; then
    tmp=$(mktemp -d releases/.incoming.XXXXXXXX)
    install -d -m 755 "$tmp/site"
    if (( backend )); then
        sdk=$(cat /etc/ykgo/go-bin)
        gitmain archive "$revision" -- go.mod go.sum cmd pkg internal | "${build[@]}" tar -x -C "$stage"
        "${build[@]}" "$sdk" -C "$stage" build -p 2 -mod=readonly -buildvcs=false -trimpath -o "$stage/out/" ./cmd/api ./cmd/ws ./cmd/worker ./cmd/web
        for role in api ws worker; do
            "${build[@]}" cat "$stage/out/$role" > "$tmp/$role"
        done
        "${build[@]}" cat "$stage/out/web" > "$tmp/site/ykgo-web"
    else
        cp "$previous"/{api,ws,worker} "$tmp/"
        cp "$previous/site/ykgo-web" "$tmp/site/"
    fi
    chmod 755 "$tmp"/{api,ws,worker,site/ykgo-web}
    if (( frontend )); then
        # npm and all project scripts run in a clean, unprivileged snapshot.
        node_dir=/usr/bin
        if [[ -f /etc/ykgo/node-dir ]]; then node_dir=$(cat /etc/ykgo/node-dir); fi
        gitmain archive "$revision" -- web | "${build[@]}" tar -x -C "$stage"
        "${build[@]}" PATH="$node_dir:/usr/bin:/bin" /bin/bash -euc '
            cd "$1/web"
            node -e "process.exit(parseInt(process.versions.node, 10) >= 22 ? 0 : 1)"
            npm ci --include=dev --ignore-scripts --no-audit --no-fund --prefer-offline
            npm run build
        ' build "$stage"
    fi
    for asset in index.html app.js app.css favicon.svg; do
        if (( frontend )); then
            "${build[@]}" cat "$stage/web/dist/$asset" > "$tmp/site/$asset"
        else
            cp "$previous/site/$asset" "$tmp/site/$asset"
        fi
        test -s "$tmp/site/$asset"
        chmod 644 "$tmp/site/$asset"
    done
    chmod 755 "$tmp"
    mv -T "$tmp" "$dest"
    tmp=
fi
[[ $(gitmain rev-parse refs/heads/main) == "$revision" ]] || { echo 'Revision changed, retry deployment'; exit 1; }
if (( ! backend )); then
    ln -sfnT "$previous" previous
    activate "$dest"
    if ! check_public_ui; then
        activate "$previous"
        echo 'Public UI verification failed; previous assets restored.' >&2
        exit 1
    fi
    echo "Published $revision (assets only; no database or service changes)"
    exit 0
fi
umask 077
backup=/var/backups/ykgo/$(date -u +%Y%m%dT%H%M%S)-$revision.dump
if grep -q '^YK_PG_FILE=' /etc/ykgo/stack.env; then
    file=/var/lib/ykgo/install/database.json
    if [[ -f "$file" ]]; then
        endpoints=$(sed -n 's/^YK_PG_ENDPOINTS=//p' /etc/ykgo/stack.env)
        dbcmd=(runuser -u ykgo -- env -i PATH="$PATH" YK_PG_FILE="$file" YK_PG_ENDPOINTS="$endpoints" YK_SCHEMA=ykgo "$PWD/$dest/api")
        "${dbcmd[@]}" pg-backup > "$backup.partial"
        pg_restore -l "$backup.partial" >/dev/null
        mv "$backup.partial" "$backup"
        "${dbcmd[@]}" migrate
    elif [[ -e /var/lib/ykgo/install/install.lock ]]; then
        echo "Missing database configuration; restore it before upgrading." >&2
        exit 1
    else
        echo "Waiting for database setup in /install"
    fi
else
    runuser -u ykgo -- pg_dump -h /run/ykgo-pg -Fc ykgo > "$backup"
    pg_restore -l "$backup" >/dev/null
    runuser -u ykgo -- env -i YK_POSTGRES='postgres://ykgo@localhost/ykgo?host=/run/ykgo-pg&sslmode=disable' YK_SCHEMA=ykgo "$PWD/$dest/api" migrate
fi
if [[ -n "$previous" ]]; then ln -sfnT "$previous" previous; fi
activate "$dest"
if ! systemctl restart "${app[@]}"; then
    if [[ -n "$previous" ]]; then
        activate "$previous"
        systemctl restart "${app[@]}"
    else
        systemctl stop "${app[@]}"
        unlink bin
    fi
    echo 'Startup failed. Check logs; database was NOT rolled back.' >&2
    exit 1
fi
if ! check_public_ui; then
    if [[ -n "$previous" ]]; then
        activate "$previous"
        systemctl restart "${app[@]}"
    else
        systemctl stop "${app[@]}"
        unlink bin
    fi
    echo 'Public UI verification failed; program rollback attempted, database was NOT rolled back.' >&2
    exit 1
fi
echo "Published $revision"
