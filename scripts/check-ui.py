#!/usr/bin/env python3
"""Read-only checks of the public UI contract; does not sign in or modify data."""
import argparse
import hashlib
import pathlib
import subprocess
import tempfile
import urllib.parse


def check(base, assets=None, loopback=False):
    origin = urllib.parse.urlsplit(base)
    if (origin.scheme not in ("http", "https") or not origin.hostname or
            origin.username or origin.password or origin.query or origin.fragment or
            origin.path not in ("", "/")):
        raise ValueError("Expected an HTTP(S) origin, without credentials or a path")
    base = base.rstrip("/")
    results = {}
    with tempfile.TemporaryDirectory(prefix="ykgo-ui-check-") as temporary:
        folder = pathlib.Path(temporary)

        def fetch(path, expected):
            output = folder / "body"
            headers_file = folder / "headers"
            args = ["curl", "--silent", "--show-error", "--max-time", "15",
                    "--output", str(output), "--dump-header", str(headers_file),
                    "--write-out", "%{http_code}"]
            if loopback:
                if origin.scheme != "https":
                    raise ValueError("--loopback requires HTTPS and keeps certificate validation")
                port = origin.port or 443
                args += ["--resolve", "%s:%s:127.0.0.1" % (origin.hostname, port)]
            response = subprocess.run(args + [base + path], capture_output=True, text=True)
            if response.returncode:
                raise RuntimeError("%s: curl exit %s: %s" %
                                   (path, response.returncode, response.stderr.strip()))
            status = int(response.stdout)
            allowed = expected if isinstance(expected, tuple) else (expected,)
            if status not in allowed:
                raise RuntimeError("%s: expected %s, got %s" % (path, allowed, status))
            data = output.read_bytes()
            results[path] = {"status": status, "bytes": len(data),
                             "sha256": hashlib.sha256(data).hexdigest()}
            if path in ("/", "/device?id=UI-PREVIEW-001"):
                policies = [line.split(":", 1)[1].strip() for line in
                            headers_file.read_text().splitlines()
                            if line.lower().startswith("content-security-policy:")]
                if not policies:
                    raise RuntimeError("%s: missing production CSP" % path)
                for policy in policies:
                    directives = {}
                    for entry in policy.split(";"):
                        pieces = entry.split()
                        if pieces:
                            directives[pieces[0]] = pieces[1:]
                    for kind in ("script", "style"):
                        sources = directives.get(kind + "-src-elem", directives.get(
                            kind + "-src", directives.get("default-src", [])))
                        if "'self'" not in sources:
                            raise RuntimeError("%s: CSP does not allow the external %s asset" % (path, kind))
            print("PASS %s HTTP=%s" % (path, status), flush=True)
            return data

        index = fetch("/", 200)
        detail = fetch("/device?id=UI-PREVIEW-001", 200)
        for path, body in (("/", index), ("/device", detail)):
            if not all(item in body for item in (b'id="root"', b"/ykgo/app.js", b"/ykgo/app.css")):
                raise RuntimeError("%s: response is not the production React entry" % path)
        for path, name in (("/ykgo/app.js", "app.js"), ("/ykgo/app.css", "app.css")):
            body = fetch(path, 200)
            if not body:
                raise RuntimeError("%s: empty asset" % path)
            if name == "app.css":
                for selector in (b".ant-input-affix-wrapper", b".ant-btn-block", b".console-login-card"):
                    if selector not in body:
                        raise RuntimeError("External component CSS missing: %s" % selector.decode())
            if assets and body != (pathlib.Path(assets) / name).read_bytes():
                raise RuntimeError("%s: public bytes differ from the active release" % path)
        fetch("/healthz", 200)
        favicon = fetch("/ykgo/favicon.svg", 200)
        if b"<svg" not in favicon:
            raise RuntimeError("Favicon response is not SVG")
        fetch("/api/v1/auth/session", 401)  # A new curl request has no account cookies.
        fetch("/__ykgo_route_must_404__", 404)
        fetch("/ykgo/no-such-file.js", 404)
        fetch("/.git/config", (403, 404))
    print("Public UI contract PASS; account/device business flows are separate checks.", flush=True)
    return results


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("base", nargs="?", default="http://127.0.0.1:5174")
    parser.add_argument("--assets-dir", type=pathlib.Path)
    parser.add_argument("--loopback", action="store_true")
    args = parser.parse_args()
    try:
        check(args.base, args.assets_dir, args.loopback)
    except (ValueError, RuntimeError, OSError) as error:
        parser.exit(1, "UI check FAILED: %s\n" % error)
