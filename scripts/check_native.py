"""Run Orbit's native tests on a new, non-input desktop (Windows, pywin32).

    python -B scripts/check_native.py [--race]

Only the two test binaries run there. No daemon, ports or account access.
"""
import argparse
import os
from pathlib import Path
import subprocess
import tempfile
import time
import uuid
import msvcrt

import win32api
import win32event
import win32process
import win32service

ROOT = Path(__file__).resolve().parents[1]


def run_private(exe, test, home):
    name = "OrbitNative" + uuid.uuid4().hex
    desktop = win32service.CreateDesktop(name, 0, 0x1FF, None)
    try:
        env = {k: v for k, v in os.environ.items() if k.upper() in (
            "SYSTEMROOT", "WINDIR", "SYSTEMDRIVE", "PATH", "COMSPEC", "PATHEXT", "PROCESSOR_ARCHITECTURE")}
        for key in ("HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "TEMP", "TMP",
                    "XDG_CONFIG_HOME", "WEBVIEW2_USER_DATA_FOLDER", "ORBIT_DATA_DIR"):
            env[key] = str(home)
        env.update(ORBIT_TEST_DESKTOP=name, MAGPIE_NO_ACCOUNTS="1", MAGPIE_PLUGIN_CATALOG="off")
        si = win32process.STARTUPINFO()
        si.lpDesktop = name
        si.dwFlags = win32process.STARTF_USESTDHANDLES
        with (home / "native.log").open("w+b") as log, open(os.devnull, "rb") as null:
            si.hStdInput = msvcrt.get_osfhandle(null.fileno())
            si.hStdOutput = si.hStdError = msvcrt.get_osfhandle(log.fileno())
            for handle in (si.hStdInput, si.hStdOutput):
                os.set_handle_inheritable(int(handle), True)
            args = [str(exe), "-test.v", "-test.timeout=25s", "-test.run=^" + test + "$"]
            proc, thread, _, _ = win32process.CreateProcess(
                str(exe), subprocess.list2cmdline(args), None, None, True,
                0x08000000, env, str(home), si)
            try:
                if win32event.WaitForSingleObject(proc, 32000) != 0:
                    win32api.TerminateProcess(proc, 1)  # Only the child created above.
                    win32event.WaitForSingleObject(proc, 5000)
                    raise TimeoutError(test)
                log.seek(0)
                result = log.read().decode("utf-8", "replace")
                print(result, end="", flush=True)
                if win32process.GetExitCodeProcess(proc) or "--- PASS: " + test + " " not in result:
                    raise RuntimeError(test + " failed or did not run")
            finally:
                thread.Close()
                proc.Close()
    finally:
        desktop.CloseDesktop()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--race", action="store_true")
    options = parser.parse_args()
    build = ROOT / ".orbit-build-c"
    build.mkdir(exist_ok=True)
    for package, test in [("hud", "TestNativeDesktop"), ("hud", "TestNativeHotkeys"), ("tray", "TestNativeTray")]:
        with tempfile.TemporaryDirectory(prefix="native-", dir=build) as tmp:
            exe = Path(tmp) / (package + ".test.exe")
            args = ["go", "test", "-c", "-tags=orbit_native"]
            if options.race:
                args.append("-race")
            subprocess.run([*args, "-o", str(exe), "./internal/" + package], cwd=ROOT, check=True)
            run_private(exe, test, Path(tmp))
            # On Windows the image can still be mapped immediately after
            # process exit. Retry only this freshly built test executable.
            for attempt in range(31):
                try:
                    exe.unlink()
                    break
                except PermissionError as err:
                    if err.winerror != 32 or attempt == 30:
                        raise
                    time.sleep(.1)
    print("PASS test processes exited, private desktops closed")
