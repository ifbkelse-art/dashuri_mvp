#!/usr/bin/env python3
"""Host-side helper for the Android emulator E2E tests.

The app under test calls http://10.0.2.2:58080/net-off?secs=N; this turns
the emulator's Wi-Fi and mobile data off with adb, answers first, and turns
them back on N seconds later. Emulator only: refuses any non-emulator serial.
"""
import http.server
import subprocess
import sys
import threading
import time
import urllib.parse

SERIAL = sys.argv[1] if len(sys.argv) > 1 else "emulator-5554"
if not SERIAL.startswith("emulator-"):
    sys.exit("host_helper: emulator serials only")
ADB = ["adb", "-s", SERIAL, "shell"]
# The scenario to run next (written by run_auth_e2e.sh), so one app build
# serves every scenario and its stored session survives between runs.
SCENARIO_FILE = sys.argv[2] if len(sys.argv) > 2 else "/tmp/dashuri_e2e_scenario"


def net(on: bool) -> None:
    state = "enable" if on else "disable"
    subprocess.run(ADB + [f"svc wifi {state}; svc data {state}"], check=False)
    print(f"host_helper: network {'ON' if on else 'OFF'}", flush=True)


class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        u = urllib.parse.urlparse(self.path)
        if u.path == "/scenario":
            self.send_response(200)
            self.end_headers()
            with open(SCENARIO_FILE) as f:
                self.wfile.write(f.read().strip().encode())
            return
        if u.path != "/net-off":
            self.send_response(404)
            self.end_headers()
            return
        secs = min(int(urllib.parse.parse_qs(u.query).get("secs", ["20"])[0]), 120)
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"ok")

        def cut():
            time.sleep(0.5)
            net(False)
            time.sleep(secs)
            net(True)

        threading.Thread(target=cut, daemon=True).start()

    def log_message(self, *a):
        pass


net(True)
http.server.ThreadingHTTPServer(("127.0.0.1", 58080), H).serve_forever()
