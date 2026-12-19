import io
import os
import pathlib
import secrets
import socket
import subprocess
import sys
import time

import httpx
import redis
from fastapi.testclient import TestClient
from PIL import Image

D = pathlib.Path(sys.argv[1])
assert D.is_absolute() and D.name.startswith("ykgo-test.")
assert (
    os.environ["YK_POSTGRES"]
    == f"postgres://localhost:56071/postgres?host={D}&sslmode=disable"
)
assert os.environ["YK_REDIS"] == f"unix://{D}/cache.sock"
with socket.socket() as sock:
    sock.bind(("127.0.0.1", 0))
    os.environ["YK_API"] = "127.0.0.1:" + str(sock.getsockname()[1])
schema = "console_auth_test_" + secrets.token_hex(8)
os.environ.update(
    PYTHON_DOTENV_DISABLED="1",
    CONSOLE_DATABASE_URL=os.environ["YK_POSTGRES"],
    CONSOLE_DB_SCHEMA=schema,
    CONSOLE_REDIS_URL="redis://127.0.0.1:1",
    CONSOLE_OBJECT_ROOT=str(D / "pyobjects"),
)
import psycopg
from app.main import app
from app.ratelimit import _WINDOW
from app.security import hash_password, verify_password
from app.services import ADMIN_ID
from psycopg import sql

lim = app.state.rate_limit
lim.redis = redis.Redis.from_url(os.environ["YK_REDIS"], decode_responses=True)
lim.window = lim.redis.register_script(_WINDOW)
pw = secrets.token_urlsafe(20)
origin = "http://127.0.0.1:5173"


def suite(client):
    log = []

    def call(m, p, n=200, b=None, headers=None, raw=None):
        r = client.request(m, "/api/v1/" + p, headers=headers, json=b, content=raw)
        if n != r.status_code:
            raise AssertionError(
                (
                    m,
                    p,
                    n,
                    r.status_code,
                    r.json().get("error", {}).get("code")
                    if r.status_code >= 400
                    else "unexpected success",
                )
            )
        if n in (204, 304):
            assert not r.content
            v = None
        elif r.headers["content-type"].startswith("application/json"):
            a = r.json()
            assert a["ok"] == (n < 400)
            v = a.get("data") if n < 400 else a["error"]["code"]
        else:
            v = r.content
        log.append(
            (
                m,
                (
                    "enrollments/{id}"
                    if p.startswith("enrollments/")
                    else p.split("?")[0]
                )
                .replace(dev, "{id}")
                .replace(sid, "{sid}")
                .replace(usr, "{user}"),
                n,
                sorted(v)
                if isinstance(v, dict)
                else v
                if n >= 400
                else type(v).__name__,
            )
        )
        return v

    dev = sid = usr = "!none!"

    def login(name):
        auth = call("POST", "auth/login", 200, dict(username=name, password=pw))
        client.headers["X-CSRF-Token"] = auth["csrfToken"]
        assert call("GET", "auth/session") == auth
        return auth["user"]

    call("GET", "auth/session", 401)
    call("POST", "auth/login", 403, dict(username="admin", password=pw))
    client.headers["Origin"] = origin
    call("POST", "auth/login", 401, dict(username="admin", password="invalid"))
    root = login("admin")
    assert root["apkId"] == 1 and root["role"] == "superadmin"
    params = dict(username="manager", password=pw, role="admin", parentId=root["id"])
    call("POST", "users", 403, params, {"X-CSRF-Token": "wrong"})
    mgr = call("POST", "users", 201, params)
    assert mgr["userQuota"] == 5 and mgr["apkId"] == 2
    call("POST", "users", 409, params)
    call("POST", "auth/logout", 204)
    call("GET", "auth/session", 401)
    login("manager")
    call("POST", "users", 403, dict(params, username="blocked"))
    for i in range(6):
        user = call(
            "POST",
            "users",
            201 if i < 5 else 409,
            dict(
                username="owner" + str(i),
                password=pw,
                role="user",
                parentId=mgr["id"],
                validityDays=None,
            ),
        )
        if i == 0:
            usr = user["id"]
    assert len(call("GET", "users")) == 6
    assert call("GET", "users/export").startswith(b"\xef\xbb\xbf")
    call("PATCH", "users/" + usr, 200, dict(username="newname"))
    uid = "consented_demo"
    ap = call("POST", "enrollments", 201, dict(ownerId=usr, deviceUid=uid))
    body = dict(
        device_uid=uid,
        model="test",
        os="test",
        app_version="1",
        consent={"telemetry": True, "policy_version": "mdm-p1-v1"},
    )
    call("POST", "client/register", 403, body)
    reg = call(
        "POST",
        "client/register",
        200,
        body,
        {"X-Enrollment-Token": ap["enrollment_token"]},
    )
    dev = reg["device_id"]
    h = {"X-Device-Id": dev, "X-Device-Token": reg["device_token"]}
    assert call("POST", "client/register", 200, body, h)["device_token"] is None
    call("POST", "client/online", 204, dict(battery=55, network="wifi"), h)
    call("POST", "client/state", 204, dict(state={"uptime_seconds": 2**80}), h)
    call("POST", "client/state", 422, dict(state={"unknown": 1}), h)
    e = {
        "events": [
            dict(event_uid="eid", kind="health_check", at="2026-11-01T01:02:03Z")
        ]
    }
    for key, num in [("one", 1), ("one", 1), ("two", 0)]:
        assert (
            call("POST", "client/event", 202, e, {**h, "X-Idempotency-Key": key})[
                "accepted"
            ]
            == num
        )
    assert call("GET", "devices?limit=1")[0]["online"]
    dp = "devices/" + dev
    assert call("GET", dp)["ownerId"] == usr
    assert call("PATCH", dp, 200, dict(remark="ok", memo="demo"))["remark"] == "ok"
    call("POST", "devices/groups", 200, dict(group="first", deviceIds=[dev]))
    call("GET", "devices/export")
    call("POST", "devices/assign", 403, dict(ownerId=root["id"], deviceIds=[dev]))
    assert call("POST", "devices/clear-offline")["removed"] == 0
    sid = call("POST", dp + "/support", 201)["id"]
    viewer = dp + "/support/" + sid + "/viewer"
    call("POST", viewer)
    assert call("GET", "client/config", headers=h)["support_request"]["id"] == sid
    consent = call(
        "POST",
        "client/support/consent",
        200,
        dict(support_id=sid, allow=True, foreground=True, sensitive_screen=False),
        h,
    )
    f = io.BytesIO()
    Image.new("RGB", (12, 13), (100, 50, 30)).save(f, format="JPEG")
    fh = {
        **h,
        "Content-Type": "image/jpeg",
        "X-Capture-Consent": "true",
        "X-Sensitive-Screen": "false",
        "X-Support-Token": consent["support_token"],
        "X-Idempotency-Key": "a",
    }
    call(
        "POST",
        "client/frame",
        403,
        headers={**fh, "X-Sensitive-Screen": "true"},
        raw=f.getvalue(),
    )
    call("POST", "client/frame", 204, headers=fh, raw=f.getvalue())
    call("POST", "client/frame", 204, headers=fh, raw=f.getvalue())
    time.sleep(1.1)
    call(
        "POST",
        "client/frame",
        409,
        headers={**fh, "X-Idempotency-Key": "b"},
        raw=f.getvalue(),
    )
    assert Image.open(
        io.BytesIO(call("GET", dp + "/frame?support_id=" + sid))
    ).size == (12, 13)
    call("DELETE", viewer, 204)
    call("GET", dp + "/frame", 404)
    call("POST", dp + "/revoke", 204)
    call("GET", "client/config", 401, headers=h)
    call("DELETE", "users/" + usr, 204)
    call("POST", "auth/logout", 204)
    login("admin")
    call("POST", "devices/assign", 200, dict(ownerId=root["id"], deviceIds=[dev]))
    ap2 = call(
        "POST",
        "enrollments",
        201,
        dict(ownerId=root["id"], deviceUid="another_approval"),
    )
    call("DELETE", "enrollments/" + ap2["id"], 204)
    call("DELETE", dp + "/support", 204)
    call("POST", "auth/logout", 204)
    call("POST", "auth/login", 401, dict(username="newname", password=pw))
    return log


with TestClient(app) as c:
    with app.state.database.connection() as db:
        db.execute(
            "INSERT INTO users(id,username,password_hash,role,apk_id) VALUES(%s,'admin',%s,'superadmin',1)",
            (ADMIN_ID, hash_password(pw)),
        )
    a = suite(c)
    print("Python", len(a), "requests passed")
os.environ["YK_SCHEMA"] = "console_auth_test_" + secrets.token_hex(8)
for action in ["migrate", "migrate", "init-admin"]:
    subprocess.run(
        [D / "api", action],
        input=pw.encode() if action == "init-admin" else b"",
        check=True,
    )
# Verify both PHC directions with a generated, isolated test account.
with psycopg.connect(os.environ["YK_POSTGRES"]) as db:
    db.execute(
        sql.SQL("SET search_path TO {}").format(sql.Identifier(os.environ["YK_SCHEMA"]))
    )
    assert verify_password(
        pw,
        db.execute("select password_hash from users where username='admin'").fetchone()[
            0
        ],
    )
    db.execute(
        "update users set password_hash=%s where username='admin'", (hash_password(pw),)
    )
print("Python verified Go hash; using Python hash for Go login")
proc = subprocess.Popen([D / "api"], stderr=open(D / "api.log", "wb"))
try:
    with httpx.Client(
        base_url="http://" + os.environ["YK_API"], trust_env=False, timeout=10
    ) as c:
        for i in range(80):
            if proc.poll() is not None:
                raise Exception("process stopped")
            try:
                if c.get("/readyz").status_code == 200:
                    break
            except httpx.ConnectError:
                pass
            time.sleep(0.1)
        else:
            raise Exception("not ready")
        b = suite(c)
        print("Go", len(b), "requests passed")
        for i, (x, y) in enumerate(zip(a, b, strict=True)):
            if x != y:
                raise AssertionError((i, x, y))
        print(
            "MATCH: status, error code, top-level data keys/types and selected invariants"
        )
        for x in b:
            print(*x[:3])
finally:
    proc.terminate()
    print("Go SIGTERM exit", proc.wait(timeout=15))
