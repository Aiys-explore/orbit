"""Verify Magpie npm install/update using a loopback registry and disposable profile."""

import base64
import hashlib
import io
import json
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlsplit

from verify_release import NAME

OLD = "0.1.99"


def packages(path, previous_path=None):
    # Change only the version in a synthetic older local tarball. The update
    # target is the actual untouched artifact with its embedded EXE.
    previous = io.BytesIO()
    with tarfile.open(path) as src:
        meta = json.load(src.extractfile("package/package.json"))
        assert meta["name"] == NAME and meta["version"] != OLD
    with tarfile.open(previous_path or path) as src, tarfile.open(fileobj=previous, mode="w:gz") as dest:
        for member in src:
            assert member.isfile()
            raw = src.extractfile(member).read()
            if member.name == "package/package.json":
                prior = json.loads(raw)
                assert prior["name"] == NAME
                raw = json.dumps({**prior, "version": OLD}).encode()
                member.size = len(raw)
            dest.addfile(member, io.BytesIO(raw))
    return meta, {OLD: previous.getvalue(), meta["version"]: path.read_bytes()}


class Registry(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        route = urlsplit(self.path).path
        state = self.server
        if route in ("/" + NAME, "/" + NAME + "/latest"):
            versions = {}
            for v, blob in state.blobs.items():
                integrity = (
                    "sha512-" + base64.b64encode(hashlib.sha512(blob).digest()).decode()
                )
                versions[v] = {
                    **state.meta,
                    "version": v,
                    "dist": {
                        "tarball": state.url + f"/{NAME}/-/{NAME}-{v}.tgz",
                        "integrity": integrity,
                        "shasum": hashlib.sha1(blob).hexdigest(),
                    },
                }
                if v == state.latest:
                    break
            index = {
                "name": NAME,
                "dist-tags": {"latest": state.latest},
                "versions": versions,
            }
            if route.endswith("/latest"):
                index = versions[state.latest]
            body = json.dumps(index).encode()
            mime = "application/json"
        else:
            v = next(
                (v for v in state.blobs if route == f"/{NAME}/-/{NAME}-{v}.tgz"), None
            )
            if not v:
                return self.send_error(404)
            body = state.blobs[v]
            state.fetched.add(v)
            mime = "application/octet-stream"
        self.send_response(200)
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Type", mime)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def exercise(home, registry, exe):
    cli = shutil.which("magpie")
    env = {
        k: v
        for k, v in os.environ.items()
        if k.upper()
        in (
            "PATH",
            "PATHEXT",
            "SYSTEMROOT",
            "WINDIR",
            "SYSTEMDRIVE",
            "COMSPEC",
            "PROCESSOR_ARCHITECTURE",
            "PROGRAMFILES",
            "PROGRAMFILES(X86)",
            "PROGRAMW6432",
            "NUMBER_OF_PROCESSORS",
        )
    }
    for name in (
        "HOME",
        "USERPROFILE",
        "APPDATA",
        "LOCALAPPDATA",
        "XDG_CONFIG_HOME",
        "TEMP",
        "TMP",
        "BUN_INSTALL_CACHE_DIR",
        "ORBIT_DATA_DIR",
    ):
        p = home if name in ("HOME", "USERPROFILE") else home / name
        p.mkdir(exist_ok=True)
        env[name] = str(p)
    env.update(
        MAGPIE_NO_ACCOUNTS="1",
        MAGPIE_PLUGIN_CATALOG="off",
        MAGPIE_BUN=shutil.which("bun"),
        ORBIT_NO_HUD="1",
        ORBIT_NO_TRAY="1",
        ORBIT_NO_BROWSER="1",
        NO_PROXY="127.0.0.1,localhost,registry.npmjs.org,api.github.com",
        HTTP_PROXY="http://127.0.0.1:1",
        HTTPS_PROXY="http://127.0.0.1:1",
        NPM_CONFIG_REGISTRY=registry.url + "/",
        BUN_CONFIG_REGISTRY=registry.url + "/",
    )

    def call(*args):
        r = subprocess.run(
            [cli, *args],
            cwd=home,
            env=env,
            capture_output=True,
            timeout=45,
            check=False,
            creationflags=subprocess.CREATE_NO_WINDOW,
        )
        if r.returncode:
            print(r.stderr.decode(errors="replace")[-800:])
            raise RuntimeError("CLI error: " + " ".join(args[:2]))
        return r.stdout

    assert str(home).encode() in call("data")
    call("plugin", "registry", registry.url + "/")
    assert registry.url.encode() in call("plugin", "registry")
    current = registry.meta["version"]
    for step, v in enumerate([OLD, current, OLD, current]):
        registry.latest = v
        if step == 2:
            call("plugin", "add", "--yes", "npm:" + NAME + "@" + OLD)
        elif step == 0:
            call("plugin", "add", "--yes", "npm:" + NAME + "@latest")
        else:
            call("plugin", "update")
        listing = call("plugin", "list", "--json")
        assert NAME.encode() in listing
        roots = [
            p
            for p in home.rglob("package.json")
            if p.parent.name == NAME
            and p.parent.parent.name == "node_modules"
            and "BUN_INSTALL_CACHE_DIR" not in p.parts
        ]
        print(
            "fetched",
            registry.fetched,
            "versions",
            [json.loads(p.read_bytes())["version"] for p in roots],
            flush=True,
        )
        assert v in registry.fetched and len(roots) == 1
        pkg = roots[0]
        assert json.loads(pkg.read_bytes())["version"] == v
        with tarfile.open(fileobj=io.BytesIO(registry.blobs[v])) as src:
            for entry in src:
                assert entry.isfile() and entry.name.startswith("package/") and ".." not in Path(entry.name).parts
                if entry.name == "package/package.json":
                    continue  # the host may rewrite install metadata
                assert (pkg.parent / entry.name[8:]).read_bytes() == src.extractfile(entry).read(), entry.name
        binary = (pkg.parent / "bin/orbit.exe").read_bytes()
        assert hashlib.sha256(binary).hexdigest() == (pkg.parent / "bin/sha256.txt").read_text().strip()
        if v == current:
            assert binary == exe.read_bytes()
        print("PASS", ["install", "upgrade", "rollback", "re-upgrade"][step], v,
              hashlib.sha256(binary).hexdigest()[:12], flush=True)


if __name__ == "__main__":
    if not __debug__ or os.name != "nt" or len(sys.argv) not in (2, 3):
        raise SystemExit(
            "python -B scripts/check_magpie_registry.py <candidate directory> [prior local tgz]"
        )
    out = Path(sys.argv[1]).resolve(strict=True)
    (tgz,) = out.glob(NAME + "-*.tgz")
    with (
        ThreadingHTTPServer(("127.0.0.1", 0), Registry) as registry,
        tempfile.TemporaryDirectory(dir=out.parent, prefix="registry-") as tmp,
    ):
        registry.meta, registry.blobs = packages(tgz, Path(sys.argv[2]).resolve(strict=True) if len(sys.argv)==3 else None)
        registry.fetched = set()
        registry.latest = OLD
        registry.url = f"http://127.0.0.1:{registry.server_port}"
        threading.Thread(target=registry.serve_forever, daemon=True).start()
        try:
            exercise(Path(tmp), registry, out / "orbit.exe")
        finally:
            registry.shutdown()
