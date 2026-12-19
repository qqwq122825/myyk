#!/bin/bash
# Reviewed, root-owned control script outside the Git worktree. No repository hooks.
set -euo pipefail
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
export HOME=/var/cache/ykgo-sync GIT_CONFIG_NOSYSTEM=1 GIT_TERMINAL_PROMPT=0
exec 9>/run/ykgo-sync.lock
flock -n 9 || { echo 'Another sync is running'; exit 0; }
cd /opt/ykgo
target=unknown
result=failed
record_status() {
    local code=$?
    trap - EXIT
    python3 - "$target" "$result" "$code" <<'PY'
import datetime,json,os,sys
from pathlib import Path
path=Path('/opt/ykgo/deploy/sync-status.json')
data={'target_revision':sys.argv[1],'result':sys.argv[2],'exit':int(sys.argv[3]),
      'active_release':os.readlink('/opt/ykgo/bin') if Path('/opt/ykgo/bin').is_symlink() else None,
      'checked_at':datetime.datetime.now(datetime.timezone.utc).isoformat()}
tmp=path.with_suffix('.json.tmp');tmp.write_text(json.dumps(data,indent=2)+'\n');tmp.replace(path)
PY
    exit "$code"
}
trap record_status EXIT
[[ $(systemctl is-active ykgo-deploy.path || true) != active ]] || { echo 'Disable legacy path watcher before using sync.timer' >&2; exit 1; }
gitmain() {
    git -c core.hooksPath=/dev/null -c core.fsmonitor=false -c submodule.recurse=false \
        -c protocol.file.allow=never -c protocol.ext.allow=never -C /opt/ykgo/src "$@"
}
[[ $(gitmain symbolic-ref HEAD) == refs/heads/main ]] || { echo 'Not on main' >&2; exit 1; }
[[ -z $(gitmain status --porcelain) ]] || { echo 'Worktree has local changes; refusing to overwrite them' >&2; exit 1; }
expected_origin=$(cat /etc/ykgo/source-origin)
[[ "$expected_origin" =~ ^https://github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || { echo 'Unsupported pinned origin' >&2; exit 1; }
[[ $(gitmain remote get-url origin) == "$expected_origin" ]] || { echo 'Origin differs from the reviewed pin' >&2; exit 1; }
gitmain fetch --no-tags origin refs/heads/main:refs/remotes/origin/main
target=$(gitmain rev-parse --verify refs/remotes/origin/main)
gitmain merge-base --is-ancestor HEAD "$target" || { echo 'Non-fast-forward update refused' >&2; exit 1; }
exec 8>/run/ykgo-release.lock
flock -n 8 || { echo 'A release is busy; retry on the next timer tick'; result=busy; exit 0; }
gitmain merge --ff-only "$target"
flock -u 8
# There is exactly one deployment trigger; the legacy path watcher is disabled.
systemctl start ykgo-deploy.service
[[ $(readlink bin) == "releases/$target" ]] || { echo 'Active release differs from requested commit' >&2; exit 1; }
result=verified
echo "Synchronized and verified UI/API/services: $target"
