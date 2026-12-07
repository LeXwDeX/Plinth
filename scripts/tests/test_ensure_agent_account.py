"""#883: scripts/smoke/ensure-agent-account.sh against a local stand-in server (no real stack, no credentials)."""
import http.server
import json
import os
from pathlib import Path
import shutil
import subprocess
import threading
import unittest

SCRIPT = Path(__file__).parents[1] / "smoke" / "ensure-agent-account.sh"


def server(logins, create_status):
    """A server whose /api/auth/login answers by username (logins), and /api/admin/users with create_status."""
    seen = []

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_POST(self):
            body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
            seen.append(self.path)
            if self.path == "/api/auth/login":
                status = logins.get(body.get("username"), 401)
            else:
                status = create_status
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(b"{}")

        def log_message(self, *args):
            pass

    httpd = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=httpd.serve_forever, daemon=True).start()
    return httpd, seen


@unittest.skipUnless(shutil.which("bash") and shutil.which("curl"), "needs bash and curl")
class EnsureAgentAccountTests(unittest.TestCase):
    def run_script(self, logins, create_status=409):
        httpd, seen = server(logins, create_status)
        self.addCleanup(httpd.server_close)
        self.addCleanup(httpd.shutdown)
        env = dict(os.environ, BASE=f"http://127.0.0.1:{httpd.server_address[1]}", ADMIN_USERNAME="admin",
                   ADMIN_PASSWORD="not-a-secret", AGENT_TEST_USERNAME="agent", AGENT_TEST_PASSWORD="not-a-secret",
                   # curl must reach the local stand-in directly even when the shell has a proxy configured.
                   NO_PROXY="127.0.0.1,localhost", no_proxy="127.0.0.1,localhost")
        result = subprocess.run(["bash", str(SCRIPT)], env=env, capture_output=True, text=True, timeout=60)
        return result, seen

    def test_both_log_in_and_the_account_exists(self):
        result, seen = self.run_script({"admin": 200, "agent": 200})
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("agent account already exists", result.stdout)
        self.assertIn("PASS: agent account logs in", result.stdout)
        self.assertIn("/api/admin/users", seen)

    def test_a_failing_admin_login_only_warns_while_the_agent_logs_in(self):
        result, seen = self.run_script({"admin": 401, "agent": 200})
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("WARN: admin login (401) failed, agent account logs in (200)", result.stdout)
        self.assertNotIn("FAIL", result.stdout)
        self.assertNotIn("/api/admin/users", seen)

    def test_neither_login_works_fails(self):
        result, _ = self.run_script({"admin": 401, "agent": 401})
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("FAIL: admin login (401) and agent login (401)", result.stdout)

    def test_admin_logs_in_but_the_agent_does_not_still_fails(self):
        result, _ = self.run_script({"admin": 200, "agent": 401}, create_status=409)
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("FAIL: agent login (401)", result.stdout)


if __name__ == "__main__":
    unittest.main()
