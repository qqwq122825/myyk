#!/bin/bash
# Paste this reviewed script into a DISABLED BaoTa Shell task; click Execute manually.
# Uses the existing reviewed control scripts outside the Git worktree.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin SYSTEMD_PAGER=cat
if [[ "${1:-}" == --help ]]; then
    echo 'BaoTa manual publish: fetch main, build, restart UI/API/WS/Worker, verify.'
    echo 'Keep the task schedule disabled. Never start the legacy /opt/ykgo/web binary.'
    exit 0
fi
# BaoTa supplies runtime task arguments. They are deliberately ignored, never evaluated.
[[ $EUID == 0 ]] || { echo 'Run through the authorized server administrator/panel' >&2; exit 1; }
[[ -f /etc/ykgo/ui-origin && -x /opt/ykgo/deploy/check-ui.py && -x /opt/ykgo/deploy/sync.sh ]] || {
    echo 'Reviewed deployment/public UI configuration is missing; nothing changed.' >&2; exit 1;
}
exec 9>/run/ykgo-panel-publish.lock
flock -n 9 || { echo 'Another panel publish is running; wait for its log.' >&2; exit 1; }
trap 'code=$?; if (( code )); then echo "PUBLISH FAILED exit=$code; do not treat this as a successful deployment" >&2; journalctl -u ykgo-sync -u ykgo-deploy -n 25 --no-pager -o cat >&2; fi' EXIT
cd /opt/ykgo
echo "BEFORE: $(readlink bin)"
# Manual and periodic release modes are mutually exclusive. This does not stop the app.
systemctl disable --now ykgo-sync.timer
systemctl start ykgo-sync.service
python3 - <<'PY'
import json,os,subprocess
from pathlib import Path
s=json.loads(Path('/opt/ykgo/deploy/sync-status.json').read_text())
head=subprocess.check_output(['git','-C','/opt/ykgo/src','rev-parse','HEAD'],text=True).strip()
assert s['result']=='verified' and s['exit']==0, 'Sync did not finish verified'
assert s['target_revision']==head and os.readlink('/opt/ykgo/bin')=='releases/'+head, 'Source/release mismatch'
print('FETCH/BUILD VERIFIED: '+head)
PY
# Explicit restart also works when there was no new commit; never restarts PostgreSQL.
systemctl restart ykgo@api.service ykgo@ws.service ykgo@worker.service ykgo-web.service
# Re-run the installed release gate: includes actual /proc/PID/exe SHA comparisons.
systemctl start ykgo-deploy.service
systemctl is-active ykgo@api.service ykgo@ws.service ykgo@worker.service ykgo-web.service
python3 /opt/ykgo/deploy/check-ui.py "$(cat /etc/ykgo/ui-origin)" --assets-dir /opt/ykgo/bin/site --loopback
echo "PUBLISH SUCCESS: $(readlink bin)"
echo 'UI/API/WS/Worker restarted and checked. Database and account passwords were not replaced.'
