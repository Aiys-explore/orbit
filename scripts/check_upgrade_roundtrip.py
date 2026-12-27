"""Windows x64 standalone upgrade rehearsal, Python 3.11+ and Go.

Run from the project root (also works in .orbit-build-c/round10/<checkout>):
    python -I -B scripts/check_upgrade_roundtrip.py --fetch-old
    python -I -B scripts/check_upgrade_roundtrip.py
    python -I -B scripts/check_upgrade_roundtrip.py --candidate .orbit-build-c/round10/merged-dist --version 0.2.0

Evidence goes to .orbit-build-c/round10/upgrade-probe/run-*/result.json.
Only --fetch-old can contact GitHub. The default candidate is the round9
RC9 release. A custom directory must be a trusted local build with a
standalone ZIP and SHA256SUMS.txt. The probe runs real copies, including
headless daemons. It never invokes the uninstaller or the public update CLI.
"""
import argparse
import hashlib
import http.client
import io
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import time
import zipfile

def build_root(root):
    if root.parent.name == "round10" and root.parent.parent.name == ".orbit-build-c":
        return root.parent.parent
    return root / ".orbit-build-c"


ROOT = Path(__file__).resolve().parents[1]
BUILD = build_root(ROOT)
PROBE = BUILD / "round10" / "upgrade-probe"
RC9 = BUILD / "round9" / "Orbit-0.2.0-rc9"
SOURCE = "https://github.com/Aiys-explore/orbit/releases/download/v0.1.3/"
ZIP = "orbit-windows-amd64.zip"
SUMS = "SHA256SUMS.txt"
EXE = "orbit.exe"
UNINSTALL = "orbit-uninstall.exe"
# GitHub Releases API, Aiys-explore/orbit/releases/tags/v0.1.3, asset digests.
PINS = {
    ZIP: "ce3e44982264b352f9afda2da71d8c87a82093005d63d339031eb0b328cf0abb",
    SUMS: "58c17feb1aae61b8f48c0525e8568fbe5f65adbae454c7c31e26bf38e022b94d",
    EXE: "f0730aa153571420206f8c25d1c8861daaa2430cbaa6b15e4eb59564847e79d2",
    UNINSTALL: "cc76d3ad5d54be5d2175710c01e46c307e4745245aac6e9408170afad61198cf",
}
RC9_ZIP = "fc8debce3fa8d21b5c6b3a35ef3ccc37703849ea0d2d01997127b287dc9f5ac4"
AGENTS = ("claude", "codex", "zcode", "minimax-code")
CONFIGS = ("claude/settings.json", "codex/config.toml", "codex/hooks.json",
           "zcode/config.json", "minimax/hooks.json", "minimax/mcp.json")
SESSION = "claude:upgrade-fixture"
HELPER = ROOT / "scripts" / "upgrade_roundtrip_probe.go"


def require(ok, reason):
    if not ok:
        raise RuntimeError(reason)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def dump(path, obj):
    with path.open("x", encoding="utf-8") as out:
        json.dump(obj, out, indent=2, ensure_ascii=False)


def environment(work):
    env = {k: os.environ[k] for k in ("SYSTEMROOT", "WINDIR", "SYSTEMDRIVE", "COMSPEC",
                                    "PATHEXT", "PROCESSOR_ARCHITECTURE") if k in os.environ}
    env.update(PATH=str(Path(env["SYSTEMROOT"]) / "System32"),
               ORBIT_NO_BROWSER="1", ORBIT_NO_HUD="1", ORBIT_NO_TRAY="1",
               GOENV="off", GOWORK="off", GOPROXY="off", GOTOOLCHAIN="local",
               GOOS="windows", GOARCH="amd64", CGO_ENABLED="0", GOTELEMETRY="off",
               GOPATH=str(PROBE / "gopath"), GOCACHE=str(PROBE / "gocache"))
    for key, name in {
        "HOME": "home", "USERPROFILE": "home", "LOCALAPPDATA": "local", "APPDATA": "roaming",
        "TEMP": "tmp", "TMP": "tmp", "TMPDIR": "tmp", "ORBIT_DATA_DIR": "data",
        "CLAUDE_CONFIG_DIR": "cfg/claude", "CODEX_HOME": "cfg/codex",
        "ZCODE_CONFIG_DIR": "cfg/zcode", "MINIMAX_DATA_DIR": "cfg/minimax",
        "DSH_HOME": "cfg/dsh", "XDG_CONFIG_HOME": "cfg/xdg", "QWEN_HOME": "cfg/qwen",
        "GEMINI_CLI_HOME": "cfg/gemini", "COPILOT_HOME": "cfg/copilot",
        "WEBVIEW2_USER_DATA_FOLDER": "wv",
    }.items():
        path = work / name
        path.mkdir(parents=True, exist_ok=True)
        env[key] = str(path)
    return env


def command(env, *args, timeout=30):
    result = subprocess.run(args, cwd=ROOT, env=env, stdin=subprocess.DEVNULL,
                            capture_output=True, timeout=timeout,
                            creationflags=subprocess.CREATE_NO_WINDOW)
    if result.returncode:
        raise RuntimeError(f"{Path(args[0]).name} exited {result.returncode}: "
                           + result.stderr.decode("utf-8", "replace")[-1200:])
    return result.stdout


def fetch_old(env):
    dest = PROBE / "v0.1.3"
    require(dest.resolve() == dest, "Linked old-package directory")
    dest.mkdir(exist_ok=True)
    for name in (SUMS, ZIP):
        path = dest / name
        if path.exists():
            continue
        data = command(env, Path(env["SYSTEMROOT"]) / "System32/curl.exe", "-q",
                       "--proto", "=https", "-fsSL", "--max-time", "90",
                       "--max-filesize", "20000000", SOURCE + name, timeout=100)
        require(sha(data) == PINS[name], "GitHub asset digest mismatch: " + name)
        with path.open("xb") as out:
            out.write(data)


def package(folder, target, old=False):
    # Verify the exact bytes subsequently extracted. Never extract arbitrary
    # paths, junctions or symlinks supplied by the ZIP.
    for name in (SUMS, ZIP):
        path = folder / name
        require(path.is_file() and path.resolve() == path, f"Missing or linked {path}")
    sums = (folder / SUMS).read_bytes()
    blob = (folder / ZIP).read_bytes()
    hashes = {SUMS: sha(sums), ZIP: sha(blob)}
    if old:
        require(all(hashes[k] == PINS[k] for k in hashes), "Untrusted v0.1.3 assets")
    elif folder == RC9:
        require(hashes[ZIP] == RC9_ZIP, "Unexpected RC9 ZIP")
    expected = {}
    for line in sums.decode("utf-8-sig").splitlines():
        if not line.strip() or line.startswith("#"):
            continue
        match = re.fullmatch(r"([0-9a-fA-F]{64}) +\*?([^\\/]+)", line)
        require(match and match[2] not in expected, "Invalid or duplicate checksum entry")
        expected[match[2]] = match[1].lower()
    require(hashes[ZIP] == expected.get(ZIP), "ZIP checksum mismatch")
    allowed = {EXE, UNINSTALL, "README.txt", "NOTICE.txt", "LICENSE", "BRANDING.md", "docs/hooks-harness.html",
               "examples/status-bridges/README.md", "examples/status-bridges/opencode.js.example",
               "examples/status-bridges/copilot.json.example"}
    with zipfile.ZipFile(io.BytesIO(blob)) as z:
        names = set(z.namelist())
        require({EXE, UNINSTALL, "README.txt"} <= names <= allowed and len(names) == len(z.namelist()),
                "Unexpected or duplicate standalone ZIP entries")
        require(sum(i.file_size for i in z.infolist()) <= 100 << 20, "Oversized archive")
        files = {name: z.read(name) for name in names}
    for name in (EXE, UNINSTALL):
        hashes[name] = sha(files[name])
        require(hashes[name] == expected.get(name) and (not old or hashes[name] == PINS[name]),
                "Executable checksum mismatch: " + name)
    target.mkdir()
    for name, data in files.items():
        path = target / name
        path.parent.mkdir(parents=True, exist_ok=True)
        with path.open("xb") as out:
            out.write(data)
    return hashes, sums


def api(port, route, token=None, method="GET", body=None):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        headers = {"X-Orbit-Token": token} if token else {}
        if body is not None:
            headers["Content-Type"] = "application/json"
            body = json.dumps(body).encode()
        conn.request(method, "/api/" + route, headers=headers, body=body)
        response = conn.getresponse()
        require(response.status == 200, f"{route} HTTP {response.status}")
        return json.loads(response.read())
    finally:
        conn.close()


def boot(env, exe, version, expected_cwd, save_cwd):
    descriptor = Path(env["ORBIT_DATA_DIR"]) / "daemon.json"
    require(not descriptor.exists(), "Unexpected pre-existing daemon")
    proc = subprocess.Popen([exe, "serve", "--no-hud", "--no-tray", "--no-browser", "--port", "0"],
                            cwd=ROOT, env=env, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                            stderr=subprocess.DEVNULL, creationflags=subprocess.CREATE_NO_WINDOW)
    try:
        deadline = time.monotonic() + 15
        while not descriptor.exists() and time.monotonic() < deadline and proc.poll() is None:
            time.sleep(.05)
        require(descriptor.is_file() and proc.poll() is None, "Private startup failed")
        info = json.loads(descriptor.read_bytes())
        port = info["port"]
        require(info["pid"] == proc.pid and 0 < port <= 65535 and info["url"] == f"http://127.0.0.1:{port}",
                "Unexpected daemon descriptor")
        health = api(port, "health")
        require(health["ok"] and health["pid"] == proc.pid and health["version"] == version,
                "Private daemon PID/version mismatch")
        state = api(port, "state", info["token"])
        settings = api(port, "settings", info["token"])
        if save_cwd:
            changed = api(port, "settings", info["token"], "POST", {"acpCwd": save_cwd})
            require(changed["acpCwd"] == save_cwd, "Candidate failed to save private settings")
        require(api(port, "shutdown", info["token"], "POST")["ok"], "Private shutdown failed")
        require(proc.wait(12) == 0 and not descriptor.exists(), "Unclean private shutdown")
    finally:
        if proc.poll() is None:
            proc.kill()  # Only this Popen child, never a discovered PID.
            proc.wait(10)
    require(settings["acpCwd"] == expected_cwd, "Settings lost")
    require(any(s["key"] == SESSION and s["title"] == "synthetic" for s in state["sessions"]),
            "Synthetic session lost")
    clients = {c["agent"]: c for c in state["clients"]}
    for agent in AGENTS:
        c = clients[agent]
        require(c["hooksInstalled"] and (agent == "claude" or c.get("mcpInstalled")),
                "Hook/MCP path no longer recognized: " + agent)
        for key in ("configPath", "mcpConfigPath"):
            if c.get(key):
                require(Path(c[key]).resolve().is_relative_to(exe.parents[1] / "cfg"), "Unexpected config path")
    return {"version": version, "pid_checked": True, "shutdown": True, "session": True,
            "settings_read": Path(expected_cwd).name, "settings_write": Path(save_cwd).name if save_cwd else None,
            "hooks": 4, "mcp": 3}


def snapshot(directory):
    return {p.relative_to(directory).as_posix(): sha(p.read_bytes())
            for p in sorted(directory.rglob("*")) if p.is_file()}


def updater_sources(env, go):
    """Record active Windows sources, including indirect local dependencies."""
    listing = command(env, go, "list", "-mod=readonly", "-buildvcs=false", "-deps",
                      "-f", '{{.ImportPath}} {{join .GoFiles ","}}', "./internal/update", timeout=90)
    packages = {}
    for line in listing.decode().splitlines():
        if line.startswith("orbit/"):
            package_name, files = line.split(" ", 1)
            folder = ROOT / package_name.removeprefix("orbit/")
            packages[package_name] = {name: sha((folder / name).read_bytes()) for name in files.split(",")}
    require("orbit/internal/update" in packages and "orbit/internal/instance" in packages,
            "Missing Windows updater or instance dependency")
    return packages


def exercise(args, work, report):
    env = environment(work)
    if args.fetch_old:
        fetch_old(env)
    app, candidate, cfg, data = (work / n for n in ("app", "candidate", "cfg", "data"))
    exe = app / EXE
    old, _ = package(PROBE / "v0.1.3", app, old=True)
    new, sums = package(args.candidate, candidate)
    require(old[EXE] != new[EXE], "Candidate equals old binary")
    (work / "sums.txt").write_bytes(sums)
    report.update(old=old, candidate=new, version=args.version, source=SOURCE,
                  candidate_directory=args.candidate.name, feed="simulated loopback GitHub Releases",
                  updater="checkout internal/update via Go probe, not packaged update CLI",
                  module_sha256=sha((ROOT / "go.mod").read_bytes()),
                  driver_sha256=sha(Path(__file__).read_bytes()), helper_sha256=sha(HELPER.read_bytes()))
    go = shutil.which("go.exe")
    require(go, "Go required")
    report["updater_sources"] = updater_sources(env, go)
    helper = work / "probe.exe"
    command(env, go, "build", "-buildvcs=false", "-mod=readonly", "-o", helper, HELPER, timeout=240)
    require(report["updater_sources"] == updater_sources(env, go), "Updater changed during build")
    report["probe_sha256"] = sha(helper.read_bytes())
    report["go_version"] = command(env, go, "version").decode().strip()
    report["windows"] = list(sys.getwindowsversion()[:3])

    def passed(name, **facts):
        report["checks"].append(dict(name=name, **facts))
        print("PASS", name, flush=True)

    def version(binary, wanted):
        require(command(env, binary, "version").strip() == ("orbit " + wanted).encode(),
                "Unexpected executable version for " + wanted)

    version(exe, "0.1.3")
    version(candidate / EXE, args.version)
    passed("source, hashes, extracted executable versions")
    old_files, new_files = snapshot(app), snapshot(candidate)
    for name in CONFIGS:
        path = cfg / name
        if path.suffix == ".toml":
            path.write_text('probe = "preserve"\n', encoding="utf-8")
        else:
            dump(path, {"probe": "preserve"})
    for agent in AGENTS:
        command(env, exe, "install", "--agent", agent)
    for name in CONFIGS:
        content = (cfg / name).read_text(encoding="utf-8-sig")
        require("preserve" in content and str(exe) in content.replace("\\\\", "\\"),
                f"Missing installation path or sentinel: {name}")
    installed = snapshot(cfg)
    report["config_hashes"] = installed
    stamp = int(time.time() * 1000)
    dump(data / "state.json", {"sessions": {SESSION: {
        "agent": "claude", "sessionId": "upgrade-fixture", "title": "synthetic",
        "key": SESSION, "status": "idle", "lastEventAt": stamp, "updatedAt": stamp,
    }}, "messages": []})
    dump(data / "settings.json", {"acpCwd": env["HOME"], "updatedAt": stamp})
    dump(data / "hud.json", {"probe": "preserve"})
    dump(data / "tasks.json", {"tasks": []})
    dump(work / "busy-state.json", {"messages": [{"status": "delivering"}]})
    dump(work / "busy-tasks.json", {"tasks": [{"state": "running"}]})
    passed("v0.1.3 CLI install in private profile", configs=len(CONFIGS))

    legacy_cwd, changed_cwd = env["HOME"], env["LOCALAPPDATA"]

    def verify_boot(phase, wanted, files, expected_cwd=legacy_cwd, save_cwd=None):
        require(snapshot(app) == files, "Unexpected installation before " + phase)
        result = boot(env, exe, wanted, expected_cwd, save_cwd)
        require(json.loads((data / "settings.json").read_bytes())["acpCwd"] == (save_cwd or expected_cwd),
                "Unexpected persisted settings")
        require(json.loads((data / "hud.json").read_bytes()) == {"probe": "preserve"}, "HUD data lost")
        require(json.loads((data / "tasks.json").read_bytes())["tasks"] == [], "Task data changed")
        require(snapshot(cfg) == installed, "Configuration drift during " + phase)
        require(snapshot(app) == files, "Unexpected installation after " + phase)
        saved = json.loads((data / "state.json").read_bytes())
        require(saved["sessions"][SESSION]["title"] == "synthetic", "State lost")
        passed(phase, **result, files=files, data_hashes=snapshot(data))

    verify_boot("baseline", "0.1.3", old_files)
    shutil.copytree(data, work / "backup-data")
    shutil.copytree(app, work / "backup-app")
    backup = snapshot(data)
    report["backup_hashes"] = backup
    for mode in ("pending", "busy", "offline", "interrupted", "bad-hash", "pid-timeout", "mutex", "locked", "restart", "rollback", "commit"):
        evidence = command(env, helper, mode, args.version, old[EXE], new[EXE], timeout=45)
        detail = evidence.decode().strip().replace(str(work), "<run>")
        current = dict(old_files)
        if mode == "commit":
            current.update({EXE: new[EXE], EXE+".old": old[EXE]})
        require(snapshot(app) == current, f"{mode}: unexpected target, backup or staging residue")
        require(not list((work / "tmp").glob("orbit-SHA256SUMS-*")), f"{mode}: leaked checksum files")
        require(snapshot(data) == backup and snapshot(cfg) == installed, f"{mode}: changed data or config")
        if mode != "commit":
            version(exe, "0.1.3")
        passed(mode, observation=detail, exe_sha256=current[EXE], data_and_config_unchanged=True)

    # A newer main() may clean .old before any CLI action. Preserve the
    # updater sidecar independently to exercise a post-boot file restore.
    (app / (EXE + ".old")).rename(work / "previous.exe")
    current.pop(EXE + ".old")
    verify_boot("in-place upgrade", args.version, current, save_cwd=changed_cwd)
    require(sha((work / "previous.exe").read_bytes()) == old[EXE], "Backup damaged")
    exe.rename(work / "tested.exe")
    (work / "previous.exe").rename(exe)
    verify_boot("manual EXE rollback with upgraded data", "0.1.3", old_files, changed_cwd)

    # Full-package switch at the same absolute path, with the old folder
    # held aside. Exercise the backup restore separately from schema reuse.
    app.rename(work / "previous-app")
    candidate.rename(app)
    verify_boot("full ZIP switch", args.version, new_files, changed_cwd)
    app.rename(work / "tested-app")
    (work / "previous-app").rename(app)
    require(sha((data / "settings.json").read_bytes()) != backup["settings.json"], "No settings change to restore")
    data.rename(work / "after-upgrade")
    shutil.copytree(work / "backup-data", data)
    require(snapshot(data) == backup and snapshot(work / "backup-app") == old_files,
            "Backup restore mismatch")
    verify_boot("full ZIP and data rollback", "0.1.3", old_files)
    require(snapshot(data) == backup, "Restored legacy data changed")
    require(report["updater_sources"] == updater_sources(env, go)
            and report["helper_sha256"] == sha(HELPER.read_bytes())
            and report["module_sha256"] == sha((ROOT / "go.mod").read_bytes()), "Updater changed during run")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--fetch-old", action="store_true", help="Download missing pinned v0.1.3 assets")
    parser.add_argument("--candidate", type=Path, default=RC9, help="Trusted local standalone package directory")
    parser.add_argument("--version", default="0.2.0", help="Expected candidate version")
    args = parser.parse_args()
    require(os.name == "nt" and Path.cwd() == ROOT and (ROOT / "go.mod").is_file(),
            "Run from the Orbit project root on Windows")
    require(PROBE.resolve() == PROBE, "Linked probe root")
    PROBE.mkdir(parents=True, exist_ok=True)
    for name in ("gocache", "gopath"):
        require((PROBE / name).resolve() == PROBE / name, "Linked build cache")
    args.candidate = args.candidate.resolve()
    work = Path(tempfile.mkdtemp(prefix="run-", dir=PROBE))
    print("Evidence", work / "result.json", flush=True)
    report = {"checks": [], "passed": False, "started_unix": time.time()}
    try:
        exercise(args, work, report)
        report["passed"] = True
    except Exception as exc:
        report["error"] = str(exc)
        print("FAIL", exc, file=sys.stderr)
        return 1
    finally:
        report["elapsed_seconds"] = round(time.time() - report["started_unix"], 3)
        dump(work / "result.json", report)
    print("PASS", len(report["checks"]), "checks")
    return 0


if __name__ == "__main__":
    sys.exit(main())
