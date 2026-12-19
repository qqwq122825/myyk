import http.server
import importlib.util
import pathlib
import tempfile
import threading
import unittest
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("ui_preview", ROOT / "scripts/ui-preview.py")
preview = importlib.util.module_from_spec(spec)
spec.loader.exec_module(preview)


class API(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200 if self.path == "/readyz" else 401)
        self.send_header("Set-Cookie", "test_a=a; HttpOnly")
        self.send_header("Set-Cookie", "test_b=b")
        self.end_headers()
        self.wfile.write(b"ready" if self.path == "/readyz" else b'{"ok":false}')

    def log_message(self, *_args):
        pass


class Routing(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.temp = tempfile.TemporaryDirectory(prefix="ykgo-route-test-")
        cls.dist = pathlib.Path(cls.temp.name)
        for name, value in {"index.html": b"<div id=\"root\"></div>", "app.js": b"console.log(1)",
                            "app.css": b".brand{}", "favicon.svg": b"<svg/>"}.items():
            (cls.dist / name).write_bytes(value)
        cls.api = http.server.ThreadingHTTPServer(("127.0.0.1", 0), API)
        cls.ui = preview.server(cls.dist, 0, cls.api.server_port)
        cls.threads = []
        for app in (cls.api, cls.ui):
            thread = threading.Thread(target=app.serve_forever, daemon=True)
            thread.start()
            cls.threads.append(thread)

    @classmethod
    def tearDownClass(cls):
        for app in (cls.ui, cls.api):
            app.shutdown()
            app.server_close()
        cls.temp.cleanup()

    def request(self, path, method="GET"):
        request = urllib.request.Request("http://127.0.0.1:%s%s" % (self.ui.server_port, path), method=method)
        try:
            return urllib.request.urlopen(request, timeout=3)
        except urllib.error.HTTPError as error:
            return error

    def test_root_and_detail_use_identical_entry(self):
        with self.request("/") as root, self.request("/device?id=UI-PREVIEW-001") as detail:
            self.assertEqual(root.status, 200)
            self.assertEqual(root.read(), detail.read())
            self.assertIn("style-src 'self';", detail.headers["Content-Security-Policy"])
            self.assertNotIn("unsafe-inline", detail.headers["Content-Security-Policy"])

    def test_unknown_paths_are_not_fake_successes(self):
        for path in ("/unpublished", "/ykgo/missing.js", "/.git/config", "/install", "/api/other", "/metrics"):
            with self.request(path) as response:
                self.assertEqual(response.code, 404, path)

    def test_head_and_method_contract(self):
        with self.request("/device?id=UI-PREVIEW-001", "HEAD") as response:
            self.assertEqual(response.code, 200)
            self.assertEqual(response.read(), b"")
        with self.request("/device", "POST") as response:
            self.assertEqual(response.code, 405)

    def test_real_api_status_and_multiple_cookies_are_preserved(self):
        with self.request("/api/v1/auth/session") as response:
            self.assertEqual(response.code, 401)
            self.assertEqual(len(response.headers.get_all("Set-Cookie")), 2)
        with self.request("/healthz") as response:
            self.assertEqual(response.code, 200)
            self.assertEqual(response.read(), b"ready")

    def test_versioned_nginx_example_has_the_same_public_entries(self):
        config = (ROOT / "deploy/bt/web.conf.example").read_text()
        self.assertIn("location = /device {", config)
        self.assertIn("proxy_pass http://127.0.0.1:9110/;", config)
        self.assertIn("location = /healthz {", config)
        self.assertIn("proxy_pass http://127.0.0.1:9101/readyz;", config)
        self.assertNotIn("try_files", config)


if __name__ == "__main__":
    unittest.main()
