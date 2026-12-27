"""Smoke-test a trusted Windows ZIP without using any real profile or network account."""
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time
import zipfile

from check_upgrade_roundtrip import api, environment
from verify_release import STANDALONE, verify, version


def check(out):
    verify(out)
    with tempfile.TemporaryDirectory(prefix="orbit smoke ") as tmp:
        home = Path(tmp)
        env = environment(home)
        # Empty config directories count as installed for several clients.
        for path in (home / "cfg").iterdir():
            path.rmdir()
        app = home / "Orbit"
        with zipfile.ZipFile(out / STANDALONE) as archive:
            archive.extractall(app)  # exact path allowlist checked by verify()
        exe = app / "orbit.exe"
        options = dict(cwd=app, env=env, creationflags=subprocess.CREATE_NO_WINDOW,
                       stdin=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        CLI = [exe, "serve", "--no-browser", "--no-tray", "--no-hud"]
        profile = Path(env["ORBIT_DATA_DIR"])
        descriptor = profile / "daemon.json"
        assert not any(profile.iterdir())
        for run in range(2):
            child = subprocess.Popen(CLI, stdout=subprocess.DEVNULL, **options)
            try:
                for _ in range(150):
                    assert child.poll() is None
                    if descriptor.is_file():
                        break
                    time.sleep(.1)
                info = json.loads(descriptor.read_bytes())
                assert info["pid"] == child.pid
                port, token = info["port"], info["token"]
                assert info["url"] == f"http://127.0.0.1:{port}"
                health = api(port, "health")
                assert health["ok"] and health["version"] == version() and health["pid"] == child.pid
                assert not api(port, "state", token).get("sessions")
                assert not api(port, "companion", token).get("agents")
                subprocess.run(CLI, timeout=15, check=True, stdout=subprocess.DEVNULL, **options)
                assert api(port, "health")["pid"] == child.pid
                status = json.loads(subprocess.check_output([exe, "autostart", "status"], timeout=10, **options))
                assert status["isolated"] and not status["enabled"]
                assert not any(path.is_file() for path in (home / "cfg").rglob("*"))
                assert api(port, "shutdown", token, "POST", {})["ok"]
                assert child.wait(timeout=12) == 0 and not descriptor.exists()
                with socket.socket() as probe:
                    probe.settimeout(1)
                    assert probe.connect_ex(("127.0.0.1", port)) != 0
                print("PASS", ("first launch", "restart")[run], "clean profile, single instance, no agent config or auto-start, port released")
            finally:
                if child.poll() is None:
                    child.kill()
                    child.wait(timeout=10)


if __name__ == "__main__":
    if os.name != "nt" or not __debug__ or len(sys.argv) != 2:
        raise SystemExit("python -B scripts/check_fresh_install.py <trusted release directory>")
    check(Path(sys.argv[1]).resolve(strict=True))
