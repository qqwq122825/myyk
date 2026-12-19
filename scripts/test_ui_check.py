import contextlib
import http.server
import importlib.util
import io
import pathlib
import tempfile
import threading
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[1]


def load(name, filename):
    spec = importlib.util.spec_from_file_location(name, ROOT / "scripts" / filename)
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


preview = load("preview_check_fixture", "ui-preview.py")
checks = load("public_ui_checks", "check-ui.py")


class API(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200 if self.path == "/readyz" else 401)
        self.end_headers()
        self.wfile.write(b"ready")

    def log_message(self, *_args):
        pass


class Smoke(unittest.TestCase):
    def scenario(self, broken):
        with tempfile.TemporaryDirectory(prefix="ykgo-smoke-test-") as temporary:
            dist = pathlib.Path(temporary)
            (dist / "index.html").write_text('<div id="root"></div><script src="/ykgo/app.js"></script><link href="/ykgo/app.css">')
            (dist / "app.js").write_text("console.log('unit fixture')")
            (dist / "app.css").write_text(".ant-input-affix-wrapper{}.ant-btn-block{}.console-login-card{}")
            (dist / "favicon.svg").write_text("<svg/>")
            api = http.server.ThreadingHTTPServer(("127.0.0.1", 0), API)
            ui = preview.server(dist, 0, api.server_port)
            if broken:
                class MissingDetail(preview.Preview):
                    def route(self):
                        if self.path.startswith("/device"):
                            self.empty(404)
                        else:
                            super().route()
                    do_GET = do_HEAD = route
                ui.RequestHandlerClass = MissingDetail
            for app in (api, ui):
                threading.Thread(target=app.serve_forever, daemon=True).start()
            try:
                with contextlib.redirect_stdout(io.StringIO()):
                    result = checks.check("http://127.0.0.1:%s" % ui.server_port, dist)
                return result
            finally:
                for app in (ui, api):
                    app.shutdown()
                    app.server_close()

    def test_good_contract_passes_with_asset_hashes(self):
        result = self.scenario(False)
        self.assertEqual(result["/device?id=UI-PREVIEW-001"]["status"], 200)
        self.assertEqual(result["/api/v1/auth/session"]["status"], 401)

    def test_missing_detail_route_is_a_release_failure(self):
        with self.assertRaisesRegex(RuntimeError, "expected.*200.*got 404"):
            self.scenario(True)


if __name__ == "__main__":
    unittest.main()
