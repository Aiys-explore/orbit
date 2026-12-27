"""Windows-only local EXE handoff and mixed-version instance tests. No network feed."""
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess as sp
import sys
import tempfile
import time
import zipfile

from check_upgrade_roundtrip import api, environment, PINS, PROBE, ZIP, EXE, sha
from check_real_clients import process_group


def wait_for(action):
    end = time.monotonic() + 10
    while time.monotonic() < end:
        try:
            if result := action():
                return result
        except (OSError, ValueError):
            pass
        time.sleep(0.08)
    raise TimeoutError("test instance did not reach expected state")


def exercise(root, new, previous, spawn):
    env = environment(root)
    descriptor = Path(env["ORBIT_DATA_DIR"]) / "daemon.json"
    app = root / "Orbit Test"
    app.mkdir()
    target, stage = app / EXE, app / "orbit.exe.new"
    helper = root / "orbit-update-helper.exe"
    opts = dict(env=env, cwd=app, stdin=sp.DEVNULL, stdout=sp.DEVNULL,
                stderr=sp.DEVNULL, creationflags=sp.CREATE_NO_WINDOW)
    legacy = PROBE / "v0.1.3" / ZIP
    assert sha(legacy.read_bytes()) == PINS[ZIP]
    with zipfile.ZipFile(legacy) as pkg:
        target.write_bytes(pkg.read(EXE))
    assert sha(target.read_bytes()) == PINS[EXE]
    digest = sha(new.read_bytes())
    shutil.copy2(new, helper)
    print("candidate SHA256", digest)
    flags = ["serve", "--no-browser", "--no-tray", "--no-hud"]

    def ready():
        info = json.loads(descriptor.read_bytes())
        assert info["url"] == f"http://127.0.0.1:{info['port']}"
        health = api(info["port"], "health")
        assert health["pid"] == info["pid"] and health["ok"]
        return info, health["version"]

    def stop(info):
        assert api(info["port"], "shutdown", info["token"], "POST", {})["ok"]
        wait_for(lambda: not descriptor.exists())
        with socket.socket() as sock:
            sock.settimeout(0.5)
            assert sock.connect_ex(("127.0.0.1", info["port"])) != 0

    def finish(*extra):
        shutil.copy2(new, stage)
        args = [helper, "update", "--finish", "--target", target, "--staged", stage, "--restart"]
        for flag in flags + list(extra):
            args += ["--restart-arg", flag]
        return spawn(args, **opts).wait(timeout=15)

    # Simulate a real bind error without touching another program's listener.
    with socket.socket() as busy:
        busy.setsockopt(socket.SOL_SOCKET, socket.SO_EXCLUSIVEADDRUSE, 1)
        busy.bind(("127.0.0.1", 0))
        busy.listen()
        assert finish("--port", str(busy.getsockname()[1])) == 1
    assert not descriptor.exists() and not stage.exists()
    assert sha(target.read_bytes()) == PINS[EXE]
    assert set(app.iterdir()) == {target}
    print("PASS occupied port, candidate exited, restored v0.1.3 byte for byte")
    old = spawn([target, *flags], **opts)
    info, version = wait_for(ready)
    assert version == "0.1.3" and info["pid"] == old.pid
    assert sp.run([new, *flags], timeout=12, **opts).returncode == 0
    assert ready()[0]["pid"] == old.pid
    stop(info)
    assert old.wait(timeout=10) == 0
    print("PASS old daemon survived new launcher, shutdown and port released")
    if previous:
        old = spawn([previous, *flags], **opts)
        info, _ = wait_for(ready)
        assert old.pid == info["pid"]
        assert sp.run([new, *flags], timeout=12, **opts).returncode == 0
        assert ready()[0]["pid"] == old.pid
        stop(info)
        assert old.wait(timeout=10) == 0
        print("PASS previous preview reused, shutdown and port released")

    assert finish() == 0
    info, version = wait_for(ready)
    assert version == "0.2.0" and sha(target.read_bytes()) == digest
    assert set(app.iterdir()) == {target}
    try:
        batch = [sp.Popen([target, *flags], **opts) for _ in range(8)]
        assert all(p.wait(timeout=18) == 0 for p in batch)
        assert ready()[0]["pid"] == info["pid"]
        # A CLI inspection must not remove staged or previous binaries.
        for suffix in (".new", ".new.part", ".old"):
            path = app / (EXE + suffix)
            path.write_bytes(b"sentinel")
            assert sp.run([target, "version"], timeout=8, **opts).returncode == 0
            assert path.read_bytes() == b"sentinel"
        print("PASS helper swapped and restarted, eight concurrent launches reused one PID, sidecars preserved")
    finally:
        stop(info)
    print("PASS final listener released")


if __name__ == "__main__":
    if not __debug__ or os.name != "nt" or len(sys.argv) not in (2, 3):
        raise SystemExit("python -B scripts/check_windows_handoff.py <candidate exe> [previous preview exe]")
    PROBE.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=PROBE) as work, process_group() as spawn:
        exercise(Path(work), Path(sys.argv[1]).resolve(strict=True),
                 Path(sys.argv[2]).resolve(strict=True) if len(sys.argv) == 3 else None, spawn)
