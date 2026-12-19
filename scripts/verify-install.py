#!/usr/bin/env python3
"""Smoke-test the installer in a disposable source tree, never the operator's data."""
import http.cookiejar
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request


def main():
    root = Path(__file__).resolve().parents[1]
    env = {k: v for k, v in os.environ.items() if not k.startswith(("YK_", "PG", "REDIS_"))}
    with tempfile.TemporaryDirectory(prefix="yksetup.", dir="/tmp") as tmp:
        work = Path(tmp)
        for name in ("cmd", "internal", "pkg", "deploy", "scripts"):
            shutil.copytree(root / name, work / name, ignore=shutil.ignore_patterns("__pycache__"))
        for name in ("go.mod", "go.sum", "Makefile", "install"):
            shutil.copy2(root / name, work / name)
        roles = ("API", "WS", "WORKER")
        ports = set()
        for role in roles:
            while True:
                with socket.socket() as sock:
                    sock.bind(("127.0.0.1", 0))
                    port = sock.getsockname()[1]
                if port not in ports:
                    break
            ports.add(port)
            env["YK_" + role] = f"127.0.0.1:{port}"
        password = secrets.token_urlsafe(24)

        def run(*args, expect=0):
            proc = subprocess.run(["./install", *args], cwd=work, env=env, input="",
                                  text=True, capture_output=True, timeout=240)
            assert password not in proc.stdout + proc.stderr
            print("install", *args, "exit", proc.returncode, flush=True)
            if proc.returncode != expect:
                raise RuntimeError(proc.stderr[-500:])

        run("configure")
        lock = work / ".local/install.lock"
        lock.write_text("state=pending\nusername=First.Owner\npassword_file=install.password\n")
        key = lock.with_name("install.password")
        key.write_text(password + "\n")
        key.chmod(0o644)
        run(expect=1)
        assert "state=pending" in lock.read_text()
        key.chmod(0o600)
        run()
        assert not key.exists() and (lock.stat().st_mode & 0o777) == 0o600
        before = lock.read_text()
        assert password not in before and "username=First.Owner" in before and "state=ready" in before
        run()
        assert lock.read_text() == before
        run("status")
        lock.unlink()
        run()
        assert "username=First.Owner" in lock.read_text()
        print("password file consumed, lock 0600, repeat and recovery OK", flush=True)

        with (work / "start.log").open("w") as log:
            proc = subprocess.Popen(["./install", "start"], cwd=work, env=env,
                                    stdin=subprocess.DEVNULL, stdout=log, stderr=log)
            try:
                client = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                    urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
                for role in roles:
                    for _ in range(300):
                        if proc.poll() is not None:
                            raise RuntimeError("local stack exited")
                        try:
                            with client.open("http://" + env["YK_" + role] + "/readyz", timeout=2) as res:
                                assert res.status == 200
                                print(role, "readyz", res.status, flush=True)
                                break
                        except OSError:
                            time.sleep(0.1)
                    else:
                        raise TimeoutError(role)
                url = "http://" + env["YK_API"] + "/api/v1/"
                headers = {"Content-Type": "application/json", "Origin": "http://127.0.0.1:5173"}
                body = json.dumps({"username": "first.owner", "password": password}).encode()
                with client.open(urllib.request.Request(url + "auth/login", body, headers), timeout=5) as res:
                    data = json.load(res)["data"]
                    assert data["user"]["role"] == "superadmin"
                    print("custom superadmin login after recovery", res.status)
                headers["X-CSRF-Token"] = data["csrfToken"]
                path = url + "users/" + data["user"]["id"]
                try:
                    client.open(urllib.request.Request(path, b'{"username":"renamed"}', headers,
                                                       method="PATCH"), timeout=5)
                except urllib.error.HTTPError as err:
                    assert err.code == 403 and b"PROTECTED_ADMIN" in err.read()
                    print("protected administrator rename", err.code)
                else:
                    raise AssertionError("administrator rename allowed")
            finally:
                proc.terminate()
                proc.wait(timeout=30)
        assert not (work / ".local/running").exists()
        assert password not in (work / "start.log").read_text()


if __name__ == "__main__":
    main()
