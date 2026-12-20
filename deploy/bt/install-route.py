#!/usr/bin/env python3
"""Upgrade only the managed ykgo site's installer route; never edit global nginx."""
import base64
import difflib
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import urllib.error
import urllib.request


def plan(site, unit):
    include = "include /opt/ykgo/deploy/nginx-install.conf;"
    marker = r"(?ms)^# BEGIN one-time installer[^\n]*\n.*?^# END one-time installer[^\n]*(?:\n|$)"
    blocks = list(re.finditer(marker, site))
    if len(blocks) == 1 and include not in site:
        site = re.sub(marker, "# BEGIN ykgo installer\n" + include + "\n# END ykgo installer\n", site)
    elif len(blocks) != 0 or site.count(include) != 1:
        raise ValueError("Expected exactly one known installer block in the managed site's include; refusing an unknown layout")
    old = "Environment=YK_INSTALL_ACCESS=restricted-proxy"
    new = "Environment=YK_INSTALL_ACCESS=bootstrap-token"
    if unit.count(old) == 1 and new not in unit:
        unit = unit.replace(old, new)
    elif old in unit or unit.count(new) != 1:
        raise ValueError("Unknown installer service configuration")
    return site, unit


def main():
    if os.geteuid() != 0:
        raise SystemExit("Run in the authorized server administrator terminal")
    os.umask(0o077)
    host = Path('/etc/ykgo/managed-v1').read_text().strip()
    if not re.fullmatch(r'[a-z0-9][a-z0-9.-]+\.[a-z]{2,63}', host):
        raise SystemExit('Invalid managed host')
    # Fixed to this app's one registered virtual-host include, never nginx.conf.
    site = Path('/www/server/panel/vhost/nginx/extension') / host / 'ykgo.conf'
    unit = Path('/etc/systemd/system/ykgo@api.service.d/installer.conf')
    canonical = Path('/opt/ykgo/deploy/nginx-install.conf')
    template = Path(__file__).with_name('installer.conf.example').read_bytes()
    baseline = {}
    for p in (site, unit, canonical):
        if p.exists() or p.is_symlink():
            st = p.lstat()
            if p.is_symlink() or not p.is_file() or st.st_uid != 0 or st.st_mode & 0o022:
                raise SystemExit('Refusing untrusted config: ' + str(p))
            baseline[str(p)] = (p.read_bytes(), st.st_mode & 0o777)
        else:
            baseline[str(p)] = None
    if baseline[str(site)] is None or baseline[str(unit)] is None:
        raise SystemExit('Managed site/installer configuration missing; use first-deployment instructions')
    if baseline[str(canonical)] and baseline[str(canonical)][0] != template:
        raise SystemExit('Existing app-local installer include differs; review it before replacement')
    new_site, new_unit = plan(baseline[str(site)][0].decode(), baseline[str(unit)][0].decode())
    audit = Path(tempfile.mkdtemp(prefix='ykgo-install-route-', dir='/var/tmp'))
    ledger = []
    nginx = ['/www/server/nginx/sbin/nginx']
    config = ['-c', '/www/server/nginx/conf/nginx.conf']

    def run(args):
        p = subprocess.run(args, capture_output=True, text=True)
        ledger.append('$ ' + ' '.join(args) + '\nstdout=' + p.stdout + 'stderr=' + p.stderr + 'exit=' + str(p.returncode))
        p.check_returncode()
        return p.stdout.strip()

    def locked(marker, method='GET'):
        headers = {'Host': host, 'Origin': 'https://' + host, 'X-YK-Install-Access': marker}
        q = urllib.request.Request('http://127.0.0.1:9101/install', data=b'' if method == 'POST' else None, headers=headers, method=method)
        try:
            response = urllib.request.build_opener(urllib.request.ProxyHandler({})).open(q, timeout=15)
        except urllib.error.HTTPError as e:
            response = e
        with response:
            body = response.read().decode()
            ledger.append('%s /install via local app, marker=%s HTTP=%s no_form=%s' % (method, marker, response.status, '<form' not in body))
            if response.status != (409 if method == 'POST' else 200) or '系统已安装' not in body or '<form' in body:
                raise RuntimeError('Expected an already-installed, locked system. No initialization or unlock will be attempted.')

    old_marker = 'bootstrap-token' if 'Environment=YK_INSTALL_ACCESS=bootstrap-token' in baseline[str(unit)][0].decode() else 'restricted'
    locked(old_marker)  # Upgrade is only for an existing locked installation.
    pid = run(['systemctl', 'show', 'ykgo@api.service', '-p', 'MainPID', '--value'])
    if hashlib.sha256(Path('/proc/' + pid + '/exe').read_bytes()).digest() != hashlib.sha256(Path('/opt/ykgo/bin/api').read_bytes()).digest():
        raise SystemExit('Running API differs from the active release; publish reviewed code first')
    (audit/'MODIFIED_FILE.conf').write_text(new_site)
    (audit/'DIFF_FILE.patch').write_text(''.join(difflib.unified_diff(baseline[str(site)][0].decode().splitlines(True), new_site.splitlines(True), fromfile='ykgo.conf', tofile='ykgo.conf')))
    encoded = base64.b64encode(baseline[str(site)][0]).decode()
    rollback = audit/'ROLLBACK.sh'
    rollback.write_text('#!/bin/sh\nset -eu\n[ "$#" -eq 1 ] || exit 2\npython3 - "$1" <<\'RESTORE\'\nimport base64,sys\nfrom pathlib import Path\nPath(sys.argv[1]).write_bytes(base64.b64decode("' + encoded + '"))\nRESTORE\n')
    rollback.chmod(0o700)
    copy = audit/'ROLLBACK_CHECK.conf'
    copy.write_text(new_site)
    run([str(rollback), str(copy)])
    assert copy.read_bytes() == baseline[str(site)][0]
    ledger.append('Separate-copy rollback SHA equals pristine site include: ' + hashlib.sha256(copy.read_bytes()).hexdigest())
    (audit/'BASELINE.json').write_text(json.dumps({n: None if v is None else {'bytes':base64.b64encode(v[0]).decode(), 'mode':v[1]} for n,v in baseline.items()}, indent=2)+'\n')
    try:
        canonical.write_bytes(template); canonical.chmod(0o644)
        unit.write_text(new_unit); unit.chmod(baseline[str(unit)][1])
        run(['systemctl', 'daemon-reload'])
        run(['systemctl', 'restart', 'ykgo@api.service'])
        locked('bootstrap-token'); locked('bootstrap-token', 'POST')
        site.write_text(new_site); site.chmod(baseline[str(site)][1])
        run(nginx + ['-t'] + config)
        run(nginx + ['-s', 'reload'] + config)
        print('Installer route upgraded for ONLY ' + host + '; GET locked status, POST409, no database/account changes.')
    except BaseException:
        for name, value in baseline.items():
            p = Path(name)
            if value is None:
                if p.exists(): p.unlink()
            else:
                p.write_bytes(value[0]); p.chmod(value[1])
        run(['systemctl', 'daemon-reload']); run(['systemctl', 'restart', 'ykgo@api.service'])
        run(nginx + ['-t'] + config); run(nginx + ['-s', 'reload'] + config)
        ledger.append('Failure: restored all three app-local config baselines; no global config edited.')
        raise
    finally:
        (audit/'VERIFICATION.txt').write_text('\n\n'.join(ledger)+'\n')
        for name in ('MODIFIED_FILE.conf', 'DIFF_FILE.patch', 'VERIFICATION.txt', 'ROLLBACK.sh'):
            p = audit/name
            print(str(p), hashlib.sha256(p.read_bytes()).hexdigest())


if __name__ == '__main__':
    main()
