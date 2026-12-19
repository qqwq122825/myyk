#!/usr/bin/env python3
"""Real HTTP installation with a throwaway cluster. Never use the operator's lock."""
import concurrent.futures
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
import urllib.parse
import urllib.request

ROOT = Path(__file__).resolve().parents[1]


def main():
    env = {k: v for k, v in os.environ.items() if not k.startswith(("YK_", "PG", "REDIS_"))}
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="ykweb.") as tmp:
        work = Path(tmp)
        for name in ("cmd", "internal", "pkg", "deploy", "scripts"):
            shutil.copytree(ROOT / name, work / name, ignore=shutil.ignore_patterns("__pycache__"))
        for name in ("go.mod", "go.sum", "Makefile", "install"):
            shutil.copy2(ROOT / name, work / name)
        ports = set()
        while len(ports) < 3:
            with socket.socket() as sock:
                sock.bind(("127.0.0.1", 0))
                ports.add(sock.getsockname()[1])
        for role, port in zip(("API", "WORKER", "WS"), ports):
            env["YK_" + role] = f"127.0.0.1:{port}"
        origin = "http://" + env["YK_API"]
        state = work / ".local"
        lock, token = state / "install.lock", state / "install.key"
        password = secrets.token_urlsafe(25)
        # Exercise an existing CLI pending configuration, too.
        subprocess.run(["./install", "configure"], cwd=work, env=env, check=True)

        def call(data=None, source=origin, login=False, step=""):
            headers = {"Origin": source}
            body = None
            path = "/install" + ("?step=" + step if step else "")
            if login:
                path = "/api/v1/auth/login"
                headers["Content-Type"] = "application/json"
                body = json.dumps(data).encode()
            elif data is not None:
                body = urllib.parse.urlencode(data).encode()
            request = urllib.request.Request(origin + path, data=body, headers=headers)
            op = urllib.request.build_opener(urllib.request.ProxyHandler({}))
            try:
                response = op.open(request, timeout=15)
            except urllib.error.HTTPError as exc:
                response = exc
            with response:
                text = response.read().decode()
                if not login:
                    assert response.headers["Cache-Control"] == "no-store"
                    assert "frame-ancestors 'none'" in response.headers["Content-Security-Policy"]
                assert password not in text
                return response.status, text

        def start(log):
            proc = subprocess.Popen(["./install", "web"], env=env, cwd=work,
                                    stdin=subprocess.DEVNULL, stdout=log, stderr=log)
            try:
                for _ in range(1200):
                    if proc.poll() is not None:
                        raise RuntimeError("web process stopped")
                    if "网页安装入口" in (work / "run.log").read_text():
                        return proc
                    time.sleep(.1)
                raise TimeoutError("did not become ready")
            except BaseException:
                proc.terminate()
                proc.wait(timeout=30)
                raise

        with (work / "run.log").open("w") as log:
            proc = start(log)
            try:
                assert not token.exists()
                for step, title, details in [
                    ("", "环境检测", ("Go 服务", "Redis 缓存", "已连接", "可写", "/install?step=database")),
                    ("database", "确认数据库", ("PostgreSQL ", "本机连接", "postgres", "ykgo", "已就绪", "/install?step=admin")),
                    ("admin", "创建超级管理员", ('name="username"', 'name="password"', 'name="confirm"', "完成安装")),
                ]:
                    status, html = call(step=step)
                    assert status == 200 and f"<h1>{title}</h1>" in html, (step, status)
                    assert all(text in html for text in details)
                    assert "安装码" not in html and 'name="key"' not in html and "postgres://" not in html
                    assert ("<form" in html) == (step == "admin")
                    print("GET", title, status, "no manual key")
                fields = dict(username="Web.Owner", password=password, confirm=password)
                state.chmod(0o755)
                try:
                    assert call(step="admin")[0] == 503 and call(fields)[0] == 503
                    print("directory permissions not private: blocked GET and POST")
                finally:
                    state.chmod(0o700)
                pg = ["psql", "-X", "-h", str(state), "-p", "56071", "-d", "postgres", "-v", "ON_ERROR_STOP=1", "-c"]
                def sql(statement):
                    subprocess.run(pg + [statement], env=env, check=True, stdout=subprocess.DEVNULL)
                sql("ALTER TABLE ykgo.sessions RENAME TO sessions_offline")
                try:
                    status, html = call(step="database")
                    assert status == 503 and "未就绪" in html and "创建管理员 →" not in html
                    assert call(fields)[0] == 503
                    print("missing required table: blocked database step and final submission")
                finally:
                    sql("ALTER TABLE ykgo.sessions_offline RENAME TO sessions")
                for label, form, source, expected in [
                    ("origin", fields, "https://other.invalid", 403),
                    ("password confirmation", dict(fields, confirm=""), origin, 422),
                    ("reserved name", dict(fields, username="constructor"), origin, 422),
                ]:
                    code, page = call(form, source)
                    assert code == expected and password not in page and not token.exists()
                    assert "state=pending" in lock.read_text()
                    print(label, code)
                with concurrent.futures.ThreadPoolExecutor(2) as pool:
                    results = sorted(pool.map(call, [fields, fields]))
                assert [s for s, _ in results] == [201, 409]
                assert "超级管理员已创建" in results[0][1] and "系统已安装" in results[1][1]
                print("concurrent installation: 201 + 409")
                record = lock.read_text()
                assert "state=ready" in record and "username=Web.Owner" in record
                assert lock.stat().st_mode & 0o777 == 0o600 and not token.exists()
                assert password not in record and not token.exists()
                print("install.lock ready, 0600, no install.key generated")
                status, message = call()
                assert status == 200 and "系统已安装" in message and "移除" in message
                assert "<form" not in message and "Web.Owner" not in message
                assert call(fields)[0] == 409
                print("revisit: 200 locked, cleanup notice, no form; POST 409")
                code, response = call(dict(username=fields["username"], password=password), login=True)
                assert code == 200 and json.loads(response)["data"]["user"]["role"] == "superadmin"
                print("superadmin login 200")
                lock.unlink()  # Deliberately remove only the disposable test lock.
                assert "系统已安装" in call()[1] and call(fields)[0] == 409
                print("database alone blocks reinstall after lock loss")
            finally:
                proc.terminate()
                proc.wait(timeout=30)
        logs = (work / "run.log").read_text()
        assert password not in logs
        assert not (state / "running").exists()


if __name__ == "__main__":
    main()
