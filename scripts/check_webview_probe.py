"""Isolated Go integration test for the WebView2 host, with a local JS probe."""
from pathlib import Path
import os
import subprocess
import tempfile

from check_native import run_private

ROOT = Path(__file__).resolve().parents[1]
BUILD = ROOT / ".orbit-build-c" / "round5"


if __name__ == "__main__":
    BUILD.mkdir(exist_ok=True, parents=True)
    out = Path(tempfile.mkdtemp(prefix="wv-probe-", dir=BUILD))
    print("Evidence:", out, flush=True)
    with tempfile.TemporaryDirectory(dir=out) as tmp:
        home = Path(tmp)
        exe = home / "probe.test.exe"
        subprocess.run(["go", "test", "-c", "-race", "-tags=orbit_native", "-o", str(exe),
                        "./internal/webview2"], cwd=ROOT, check=True,
                       env=dict(os.environ, TMP=tmp, TEMP=tmp, GOTMPDIR=tmp))
        run_private(exe, "TestNativeWebView", home)
        (out / "probe.log").write_bytes((home / "native.log").read_bytes())
