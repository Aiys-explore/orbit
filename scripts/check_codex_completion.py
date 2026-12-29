"""Exercise Codex completion in an isolated Windows profile.

Run python -B scripts/check_codex_completion.py <path-to-orbit.exe>.
"""
import datetime
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time
import uuid

import requests


def fixture_id():
    # UUIDv7 timestamps tell Orbit which daily rollout directory to check.
    stamp = int(time.time() * 1000) << 80
    return str(uuid.UUID(int=stamp | (7 << 76) | (uuid.uuid4().int & ((1 << 76) - 1))))


def write_rollout(home, sid, terminal, failed):
    folder = home / "sessions" / datetime.datetime.now().strftime("%Y/%m/%d")
    folder.mkdir(parents=True, exist_ok=True)
    path = folder / f"rollout-fixture-{sid}.jsonl"
    events = [{"type": "session_meta", "payload": {"id": sid}}]
    for kind in ("task_started", terminal, "item_completed"):
        if not kind:
            continue
        payload = {"type": kind, "turn_id": "a", "root_turn_id": "a"}
        if failed and kind == "task_complete":
            payload["error"] = {"message": "fixture-error-do-not-display"}
        events.append({
            "type": "event_msg",
            "timestamp": datetime.datetime.now(datetime.timezone.utc).isoformat(),
            "payload": payload,
        })
    path.write_text("".join(json.dumps(event) + "\n" for event in events), encoding="utf-8")


def exercise(client, root, home):
    terminals = ["task_complete", None, "task_complete", "task_complete", "turn_aborted"]
    ids = [fixture_id() for _ in terminals]

    def post(sid, name):
        hook = {"session_id": sid, "hook_event_name": name, "prompt": "fixture"}
        client.post(root + "hooks/codex", json=hook, timeout=4).raise_for_status()

    def state():
        response = client.get(root + "state", timeout=4)
        response.raise_for_status()
        assert "fixture-error-do-not-display" not in response.text
        sessions = {x["sessionId"]: x for x in response.json()["sessions"]}
        return [sessions[sid]["status"] for sid in ids]

    for sid in ids:
        post(sid, "UserPromptSubmit")
    time.sleep(0.15)
    for i, (sid, terminal) in enumerate(zip(ids, terminals)):
        write_rollout(home, sid, terminal, failed=i == 3)
    post(ids[2], "Stop")
    print("initial", state())
    expected = ["done", "working", "done", "error", "idle"]
    for _ in range(40):
        time.sleep(0.2)
        if state() == expected:
            break
    print("completion only, active, normal Stop, error, aborted:", state())
    assert state() == expected, "terminal turn still working"
    post(ids[0], "UserPromptSubmit")
    time.sleep(3.5)
    assert state()[0] == "working", "old completion overrode newer prompt"
    print("PASS newer prompt preserved")


def run(binary, profile):
    home, data = profile / ".codex", profile / "orbit"
    home.mkdir()
    data.mkdir()
    (home / "config.toml").write_text("")
    (data / "hud.json").write_text('{"hidden":true}')
    keep = {"SYSTEMROOT", "WINDIR", "SYSTEMDRIVE", "COMSPEC", "PATHEXT", "PROCESSOR_ARCHITECTURE"}
    env = {k: v for k, v in os.environ.items() if k.upper() in keep}
    for key in ("USERPROFILE", "HOME", "APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "XDG_CONFIG_HOME"):
        env[key] = str(profile)
    env.update(CODEX_HOME=str(home), ORBIT_DATA_DIR=str(data), PATH=env["SYSTEMROOT"] + "\\System32")
    proc = subprocess.Popen(
        [str(binary), "serve", "--no-tray", "--no-browser"],
        cwd=profile, env=env, creationflags=subprocess.CREATE_NO_WINDOW,
    )
    with requests.Session() as client:
        client.trust_env = False
        root = None
        try:
            daemon = data / "daemon.json"
            for _ in range(100):
                if daemon.exists():
                    break
                time.sleep(0.05)
            info = json.loads(daemon.read_bytes())
            assert info["pid"] == proc.pid
            assert info["url"] == "http://127.0.0.1:" + str(info["port"])
            root = info["url"] + "/api/"
            client.headers["X-Orbit-Token"] = info["token"]
            exercise(client, root, home)
        finally:
            try:
                if root:
                    client.post(root + "shutdown", timeout=4)
                    proc.wait(timeout=10)
            finally:
                if proc.poll() is None:
                    proc.terminate()
                    proc.wait(timeout=10)


if __name__ == "__main__":
    work = Path(__file__).resolve().parents[1] / ".orbit-build-c"
    work.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(dir=work) as tmp:
        run(Path(sys.argv[1]).resolve(strict=True), Path(tmp))
