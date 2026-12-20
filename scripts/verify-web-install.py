#!/usr/bin/env python3
"""Real HTTP installation with a throwaway cluster. Never use the operator's lock."""
import concurrent.futures
import base64
from contextlib import ExitStack
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

ROOT = Path(__file__).resolve().parents[1]


def main():
    env = {k: v for k, v in os.environ.items() if not k.startswith(("YK_", "PG", "REDIS_"))}
    bootstrap = "--bootstrap-token" in sys.argv[1:]
    if bootstrap:
        env["YK_INSTALL_ACCESS"] = "bootstrap-token"
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="ykweb.") as tmp, ExitStack() as cleanup:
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
        access_file = state / "install-access.token"
        password = secrets.token_urlsafe(25)
        # A disposable external PostgreSQL instance stands in for the panel.
        dbpass = secrets.token_urlsafe(25) + ":@#+%/ ?"
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = str(sock.getsockname()[1])
        env["YK_PG_ENDPOINTS"] = "127.0.0.1:" + port
        def run(*args):
            subprocess.run(args, env=env, check=True, stdout=subprocess.DEVNULL)
        run("initdb", "-D", work/"db", "--auth-local=peer", "--auth-host=scram-sha-256", "--no-locale", "-E", "UTF8")
        run("pg_ctl", "-D", work/"db", "-l", work/"db.log", "-o", f"-k {work} -h 127.0.0.1 -p {port}", "-w", "start")
        cleanup.callback(run, "pg_ctl", "-D", work/"db", "-m", "fast", "-w", "stop")

        def sql(statement, target="panel_test"):
            result = subprocess.run(["psql", "-X", "-h", str(work), "-p", port, "-d", target,
                                     "-v", "ON_ERROR_STOP=1", "-Atq"], env=env, input=statement,
                                    text=True, check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            return result.stdout.strip()
        sql(f"CREATE ROLE panel_user LOGIN PASSWORD '{dbpass}'; CREATE DATABASE panel_test OWNER panel_user;", "postgres")
        config = state/"database.json"
        # Exercise an existing CLI pending configuration, too.
        subprocess.run(["./install", "configure"], cwd=work, env=env, check=True)

        def call(data=None, source=origin, login=False, step="", access="auto"):
            headers = {"Origin": source}
            if bootstrap and not login and access is not None:
                value = access_file.read_text().strip() if access == "auto" else access
                headers["Authorization"] = "Basic " + base64.b64encode(("install:"+value).encode()).decode()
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
                assert password not in text and dbpass not in text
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
                if bootstrap:
                    assert access_file.stat().st_mode & 0o777 == 0o600
                    assert call(access=None)[0] == 401
                    assert call(access="incorrect")[0] == 401
                    print("first-deployment route: missing/wrong installation credential 401; correct credential opens real setup")
                assert not (state/"pg").exists()
                assert "下一步配置" in call()[1]
                code, page = call(step="database")
                assert code == 200 and "测试连接" in page and "安装码" not in page
                assert all(f'name="{k}"' in page for k in ("host","port","user","database","dbpassword"))
                assert "创建超级管理员" not in call(step="admin")[1]
                print("web starts without a private database; five panel fields; cannot skip setup")
                pgform = dict(action="test", host="127.0.0.1", port=port, database="panel_test",
                              user="panel_user", dbpassword=dbpass)
                assert call(pgform, source="https://other.invalid")[0] == 403
                assert call(dict(pgform, host="not-approved.invalid"))[0] == 422
                assert call(dict(pgform, dbpassword="incorrect"))[0] == 422
                assert call(dict(pgform, database="postgres"))[0] == 422
                sql("CREATE TABLE public.preserve_me(k int)")
                assert call(dict(pgform, action="initialize"))[0] == 409
                assert sql("SELECT count(*) FROM public.preserve_me") == "0"
                sql("DROP TABLE public.preserve_me")
                print("foreign origin, disallowed endpoint, wrong password, system and nonempty DB rejected")
                check = call(pgform)
                assert check[0] == 200 and "连接成功" in check[1], check[0]
                assert not config.exists() and sql("SELECT count(*) FROM pg_namespace WHERE nspname='ykgo'") == "0"
                print("test connection: 200, no configuration or schema written")
                code, result = call(dict(pgform, action="initialize"))
                assert code == 200 and "数据库已就绪" in result, code
                assert config.stat().st_mode & 0o777 == 0o600
                assert sql("SELECT count(*) FROM ykgo.users") == "0"
                for role in ("API", "WS", "WORKER"):
                    run("sh", work/"deploy/ready.sh", role.lower())
                assert "创建超级管理员" in call(step="admin")[1]
                assert call(dict(pgform, action="initialize"))[0] == 409
                print("panel schema installed, config 0600; API/WS/worker ready; replacement blocked")
                fields = dict(username="Web.Owner", password=password, confirm=password)
                state.chmod(0o755)
                try:
                    assert call(step="admin")[0] == 503 and call(fields)[0] == 503
                    print("directory permissions not private: blocked GET and POST")
                finally:
                    state.chmod(0o700)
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
                assert status == 200 and "系统已安装" in message and "首次安装流程已关闭" in message
                assert "<form" not in message and "Web.Owner" not in message
                assert call(fields)[0] == 409
                print("revisit: 200 locked, cleanup notice, no form; POST 409")
                code, response = call(dict(username=fields["username"], password=password), login=True)
                assert code == 200 and json.loads(response)["data"]["user"]["role"] == "superadmin"
                print("superadmin login 200")
                proc.terminate()
                proc.wait(timeout=30)
                with (work/"db.dump").open("wb") as backup:
                    subprocess.run([work/"bin/api", "pg-backup"], env=dict(env, YK_PG_FILE=str(config)),
                                   check=True, stdout=backup)
                run("pg_restore","-l", work/"db.dump")
                sql("CREATE DATABASE panel_restore OWNER panel_user", "postgres")
                run("pg_restore", "-e", "-h", str(work), "-p", port, "-d", "panel_restore", work/"db.dump")
                assert sql("SELECT username FROM ykgo.users", "panel_restore") == "Web.Owner"
                print("backup/restore: administrator present in isolated restored DB")
                first_log = (work/"run.log").read_text()
                assert dbpass not in first_log and password not in first_log
                log.seek(0)
                log.truncate()
                proc = start(log)
                assert "系统已安装" in call()[1]
                assert call(dict(username=fields["username"], password=password), login=True)[0] == 200
                print("restart and repeat migration: login 200, installer still locked")
                if bootstrap:
                    access_file.unlink()  # Only this disposable test environment.
                    assert call(access=None)[0] == 200
                    assert call(fields, access=None)[0] == 409
                    print("completed install: public locked status 200, POST409, missing access file cannot reopen setup")
                lock.unlink()  # Deliberately remove only the disposable test lock.
                assert "系统已安装" in call(access=None if bootstrap else "auto")[1] and call(fields, access=None if bootstrap else "auto")[0] == 409
                print("database alone blocks reinstall after lock loss")
            finally:
                proc.terminate()
                proc.wait(timeout=30)
        logs = (work / "run.log").read_text()
        assert password not in logs and dbpass not in logs
        assert not (state / "running").exists()


if __name__ == "__main__":
    main()
