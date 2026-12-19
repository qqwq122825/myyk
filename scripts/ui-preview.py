#!/usr/bin/env python3
"""Local 5174 preview of the production public routing contract, not a mock API."""
import argparse
import http.client
import http.server
import pathlib
import urllib.parse

ROOT = pathlib.Path(__file__).resolve().parents[1]
STATIC = {
    "/": ("index.html", "text/html; charset=utf-8"),
    "/device": ("index.html", "text/html; charset=utf-8"),
    "/ykgo/app.js": ("app.js", "text/javascript; charset=utf-8"),
    "/ykgo/app.css": ("app.css", "text/css; charset=utf-8"),
    "/ykgo/favicon.svg": ("favicon.svg", "image/svg+xml"),
}
CSP = ("default-src 'none'; script-src 'self'; style-src 'self'; "
       "img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' ws: wss:; "
       "form-action 'none'; frame-ancestors 'none'; base-uri 'none'")
HOP = {"connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
       "te", "trailer", "transfer-encoding", "upgrade", "content-length"}


class Preview(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *_args):
        pass  # Never log credentials or request bodies.

    def empty(self, status):
        self.send_response(status)
        self.send_header("Content-Length", "0")
        self.send_header("Cache-Control", "no-store")
        self.end_headers()

    def proxy(self, path):
        if self.headers.get("Transfer-Encoding"):
            self.empty(400)
            return
        try:
            length = int(self.headers.get("Content-Length", "0"))
        except ValueError:
            self.empty(400)
            return
        if not 0 <= length <= 2 * 1024 * 1024:
            self.empty(413)
            return
        body = self.rfile.read(length) if length else None
        headers = {k: v for k, v in self.headers.items()
                   if k.lower() not in HOP | {"host", "accept-encoding"}}
        connection = http.client.HTTPConnection("127.0.0.1", self.server.api_port, timeout=15)
        try:
            connection.request(self.command, path, body=body, headers=headers)
            response = connection.getresponse()
            payload = response.read()
            self.send_response(response.status)
            for key, value in response.getheaders():
                if key.lower() not in HOP:
                    self.send_header(key, value)
            size = response.getheader("Content-Length") if self.command == "HEAD" else None
            self.send_header("Content-Length", size or str(len(payload)))
            self.end_headers()
            if self.command != "HEAD":
                self.wfile.write(payload)
        except (OSError, http.client.HTTPException):
            self.empty(502)
        finally:
            connection.close()

    def route(self):
        parsed = urllib.parse.urlsplit(self.path)
        if parsed.scheme or parsed.netloc:
            self.empty(400)
            return
        path = parsed.path
        if path.startswith("/api/v1/"):
            self.proxy(self.path)
            return
        if path == "/healthz" and self.command in ("GET", "HEAD"):
            self.proxy("/readyz")
            return
        asset = STATIC.get(path)
        if asset is None:
            self.empty(404)
            return
        if self.command not in ("GET", "HEAD"):
            self.empty(405)
            return
        file = self.server.dist / asset[0]
        if not file.is_file():
            self.empty(404)
            return
        data = file.read_bytes()
        self.send_response(200)
        self.send_header("Content-Type", asset[1])
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Security-Policy", CSP)
        self.send_header("X-Content-Type-Options", "nosniff")
        self.send_header("Referrer-Policy", "no-referrer")
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(data)

    do_GET = do_HEAD = do_POST = do_PATCH = do_DELETE = do_PUT = route


def server(dist, port=5174, api_port=9101):
    result = http.server.ThreadingHTTPServer(("127.0.0.1", port), Preview)
    result.dist = pathlib.Path(dist)
    result.api_port = api_port
    result.daemon_threads = True
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dist", type=pathlib.Path, default=ROOT / "web" / "dist")
    args = parser.parse_args()
    for name in ("index.html", "app.js", "app.css"):
        if not (args.dist / name).is_file():
            parser.error("Missing web/dist; run make ui-check first")
    try:
        app = server(args.dist)
    except OSError as error:
        parser.exit(1, "5174 is occupied; inspect its owner instead of starting another port: %s\n" % error)
    print("ykgo local UI: http://127.0.0.1:5174/ | real local API: 127.0.0.1:9101", flush=True)
    print("Exact production routes and strict CSP; unknown paths return 404. No fake login.", flush=True)
    try:
        app.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        app.server_close()
