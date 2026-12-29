"""Exercise the actual Orbit workbench on a private desktop, Windows x64 + pywin32.

python -B scripts/check_webview.py PATH_TO_TRUSTED_ORBIT_EXE --cycles 30
Add --handles --idle 30 90 --owner child to require a direct Orbit child.
--rapid reopens as soon as the old HWND is destroyed, before waiting for
browser processes to exit. Add --no-refocus to omit duplicate open requests.
--crash-parent stops only this harness's new
daemon while its own direct child has a live panel. No PID input is accepted.
Control requests use the isolated daemon's authenticated IPv4 loopback API.
Only test metrics and test IDs are retained. Never log daemon.json.
"""
import argparse
import ctypes as C
import hashlib
import http.client
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
import uuid

import win32api
import win32event
import win32gui
import win32job
import win32process
import win32service
import pywintypes

ROOT = Path(__file__).resolve().parents[1]
BUILD = ROOT / ".orbit-build-c" / "webview-tests"
K = C.WinDLL("kernel32", use_last_error=True)
U = C.WinDLL("user32", use_last_error=True)


def require(value, msg):
    if not value:
        raise RuntimeError(msg)
    return value


def wait_for(fn, label, timeout=12):
    deadline = time.monotonic() + timeout
    while True:
        value = fn()
        if value:
            return value
        if time.monotonic() > deadline:
            raise TimeoutError(label)
        time.sleep(.04)


def counters(proc):
    handle = C.c_void_p(int(proc))
    count = C.c_uint()
    require(K.GetProcessHandleCount(handle, C.byref(count)), "handle count")
    # PROCESS_MEMORY_COUNTERS_EX, two DWORDs and nine SIZE_Ts on x64.
    data = (C.c_size_t * 10)()
    require(K.K32GetProcessMemoryInfo(handle, data, C.sizeof(data)), "private bytes")
    return dict(handles=count.value, gdi=U.GetGuiResources(handle, 0),
                user=U.GetGuiResources(handle, 1), private_bytes=data[9], working_bytes=data[2])


def child_names(job, pid):
    result = []
    for child in win32job.QueryInformationJobObject(job, 3):
        if child == pid:
            continue
        try:
            h = win32api.OpenProcess(0x1000, False, child)
        except Exception:
            continue  # exited during enumeration
        try:
            buf, n = C.create_unicode_buffer(1024), C.c_uint(1024)
            if K.QueryFullProcessImageNameW(C.c_void_p(int(h)), 0, buf, C.byref(n)):
                result.append(Path(buf.value).name.lower())
        finally:
            h.Close()
    return result


def open_panel_owner(job, owner, pid, exe, *, sample=False):
    """Only allow another instance of the same executable parented by this daemon."""
    require(owner != pid and owner in win32job.QueryInformationJobObject(job, 3),
            "panel owner outside test job")
    process = win32api.OpenProcess(0x101400 | (0x40 if sample else 0), False, owner)
    try:
        require(win32job.IsProcessInJob(process, job), "invalid worker job")
        handle = C.c_void_p(int(process))
        path, size = C.create_unicode_buffer(32768), C.c_uint(32768)
        require(K.QueryFullProcessImageNameW(handle, 0, path, C.byref(size))
                and os.path.samefile(path.value, exe), "unexpected panel image")
        # PROCESS_BASIC_INFORMATION on Windows x64, unique and parent PID.
        basic = (C.c_size_t * 6)()
        status = C.WinDLL("ntdll").NtQueryInformationProcess(handle, 0, basic, C.sizeof(basic), None)
        require(status == 0 and basic[4] == owner and basic[5] == pid, "not a direct daemon child")
        return process
    except BaseException:
        process.Close()
        raise


def verify_private_desktop(name, desktop, window):
    """Require actual HWND membership in the newly created non-input desktop."""
    def desktop_name(handle):
        buf, n = C.create_unicode_buffer(256), C.c_uint()
        require(handle and U.GetUserObjectInformationW(C.c_void_p(int(handle)), 2, buf,
                                                       C.sizeof(buf), C.byref(n)),
                "desktop identity unavailable")
        return buf.value

    U.OpenInputDesktop.restype = C.c_void_p
    require(name.startswith("OrbitWV") and desktop_name(desktop) == name
            and window in {int(w) for w in desktop.EnumDesktopWindows()}, "wrong window desktop")
    active = U.OpenInputDesktop(0, False, 1)  # DESKTOP_READOBJECTS only
    require(active, "input desktop unavailable")
    try:
        require(desktop_name(active).casefold() != name.casefold(), "test desktop is active")
    finally:
        U.CloseDesktop(C.c_void_p(active))


def run(exe, cycles, out, home, *, profile_handles=False, idle=(), owner_mode="auto",
        rapid=False, crash_parent=False, refocus=True, minimize=False):
    exe_hash = hashlib.sha256(exe.read_bytes()).hexdigest()
    name = "OrbitWV" + uuid.uuid4().hex
    desktop = win32service.CreateDesktop(name, 0, 0x1ff, None)
    job = win32job.CreateJobObject(None, name + "Job")
    limits = win32job.QueryInformationJobObject(job, 9)
    limits["BasicLimitInformation"]["LimitFlags"] |= 0x2000
    win32job.SetInformationJobObject(job, 9, limits)
    env = {k:v for k,v in os.environ.items() if k.upper() in
           ("SYSTEMROOT","WINDIR","SYSTEMDRIVE","COMSPEC","PATHEXT","PROCESSOR_ARCHITECTURE",
            "PROGRAMFILES","PROGRAMFILES(X86)","PROGRAMW6432","PROGRAMDATA")}
    env["PATH"] = str(Path(os.environ["SYSTEMROOT"]) / "System32")
    for key in ("USERPROFILE","HOME","APPDATA","LOCALAPPDATA","TEMP","TMP","XDG_CONFIG_HOME"):
        env[key] = str(home)
    data = home / "data"
    udf = data / "panel-webview2"
    udf.mkdir(parents=True)
    env.update(ORBIT_DATA_DIR=str(data), WEBVIEW2_USER_DATA_FOLDER=str(udf),
               ORBIT_PANEL_ENGINE="webview2", MAGPIE_NO_ACCOUNTS="1", MAGPIE_PLUGIN_CATALOG="off")
    si = win32process.STARTUPINFO()
    si.lpDesktop = name
    cmd = subprocess.list2cmdline([str(exe), "serve", "--no-tray", "--no-browser", "--no-hud"])
    proc, thread, pid, _ = win32process.CreateProcess(str(exe), cmd, None, None, False, 0x08000004,
                                                       env, str(home), si)
    rows = []
    pending = {}
    crash_started = False
    try:
        win32job.AssignProcessToJobObject(job, proc)
        probe = None
        if profile_handles:
            from check_webview_handles import PrivateJobCounters
            probe = PrivateJobCounters(job, proc)
        win32process.ResumeThread(thread)
        path = data / "daemon.json"
        wait_for(path.is_file, "isolated daemon startup")
        info = json.loads(path.read_text(encoding="utf-8"))
        require(info["pid"] == pid, "unexpected daemon")
        port = info["port"]
        require(info["url"] == "http://127.0.0.1:%d" % port, "unexpected daemon URL")

        def post(route):
            conn = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
            try:
                conn.request("POST", "/api/" + route, b"{}", {"X-Orbit-Token": info["token"]})
                resp = conn.getresponse()
                require(resp.status == 200, "daemon HTTP error")
                resp.read()
            finally:
                conn.close()

        def panels():
            try:
                windows = desktop.EnumDesktopWindows()
            except pywintypes.error as err:
                if err.winerror == 0:  # no top-level windows on this private desktop
                    return []
                raise
            result = []
            members = set(win32job.QueryInformationJobObject(job, 3))
            for w in windows:
                try:
                    owner = win32process.GetWindowThreadProcessId(w)[1]
                    if owner in members and win32gui.GetClassName(w) == "OrbitPanelWindow":
                        if owner != pid:
                            open_panel_owner(job, owner, pid, exe).Close()
                        result.append(int(w))
                except pywintypes.error:
                    if win32gui.IsWindow(w):
                        raise
            return result

        def ready():
            if win32event.WaitForSingleObject(proc, 0) == 0:
                raise RuntimeError("Orbit exited before showing panel: %08x" %
                                   win32process.GetExitCodeProcess(proc))
            windows = panels()
            require(len(windows) <= 1, "duplicate panel HWND")
            if windows and win32gui.IsWindowVisible(windows[0]):
                return windows[0]

        def active():
            return win32job.QueryInformationJobObject(job, 1)["ActiveProcesses"]

        def total():
            return win32job.QueryInformationJobObject(job, 1)["TotalProcesses"]

        origin = time.monotonic()

        def record(i, state, **extra):
            if "hwnd" in extra:
                tid, owner = win32process.GetWindowThreadProcessId(extra["hwnd"])
                scope = "daemon" if owner == pid else "child"
                require(owner_mode in ("auto", scope), "unexpected panel owner: " + scope)
                extra.update(panel_owner=scope, owner_pid=owner)
                if scope == "child":
                    worker = open_panel_owner(job, owner, pid, exe, sample=profile_handles)
                    try:
                        extra["worker"] = counters(worker)
                        if probe:
                            extra["worker"].update(PrivateJobCounters(job, worker).sample(tid))
                    finally:
                        worker.Close()
                    tid = None
            else:
                tid = None
            if probe:
                extra.update(probe.sample(tid))
            row = dict(cycle=i, state=state, panels=len(panels()), children=active()-1,
                       seconds=round(time.monotonic()-origin, 3), **counters(proc), **extra)
            rows.append(row)
            with (out / "samples.jsonl").open("a", encoding="utf-8") as log:
                print(json.dumps(row), file=log)
            if state == "idle" or state == "closed" and (i <= 2 or i % 10 == 0):
                print(i, row, flush=True)

        initial = child_names(job, pid)
        print("Initial job children:", initial, flush=True)
        require(all(n == "conhost.exe" for n in initial), "unexpected startup process")
        record(0, "start")
        def drained():
            return active() == 1 or (active() == 1+len(initial) and child_names(job, pid) == initial)

        destroyed_at = None
        prior_owner = None
        for i in range(1, cycles+1):
            prior_live = prior_owner is not None and prior_owner != pid and prior_owner in (
                win32job.QueryInformationJobObject(job, 3))
            started = time.monotonic()
            pending = dict(cycle=i, prior_worker_live=prior_live, job_total_before=total(),
                           stage="open", refocus=refocus,
                           reopen_gap_ms=round((started-destroyed_at)*1000, 2) if destroyed_at else None)
            post("panel/open")
            pending.update(open_http=200, stage="wait_for_panel")
            w = wait_for(ready, "native OrbitPanelWindow not visible", 28)
            pending.update(stage="verify_panel", visible_ms=round((time.monotonic()-started)*1000))
            if i == 1:
                verify_private_desktop(name, desktop, w)
            time.sleep(.025 if rapid else .45)
            names = child_names(job, pid)
            require("msedgewebview2.exe" in names and "msedge.exe" not in names, "no native WebView2")
            require(any(udf.iterdir()) and not (data / "panel-edge").exists(), "unexpected profile")
            if minimize:
                verify_private_desktop(name, desktop, w)
                # The native host may still be handling the initial focus
                # request after the window is visible. Minimize only once
                # startup has settled, on this verified private desktop.
                time.sleep(.55)
                win32gui.SendMessageTimeout(w, 0x112, 0xF020, 0, 3, 5000)  # SC_MINIMIZE
                wait_for(lambda: win32gui.IsIconic(w), "panel did not minimize")
                time.sleep(.25)
                post("panel/open")
                wait_for(lambda: not win32gui.IsIconic(w) and ready() == w, "panel did not restore")
            if refocus and (rapid or i in (1, cycles)):
                post("panel/open")
                time.sleep(.025 if rapid else .15)
            require(panels() == [w] and ready() == w, "focus did not reuse panel")
            record(i, "open", hwnd=w, webview_processes=names.count("msedgewebview2.exe"),
                   prior_worker_live=prior_live, visible_ms=pending["visible_ms"],
                   reopen_gap_ms=pending["reopen_gap_ms"], new_job_processes=total()-pending["job_total_before"])
            prior_owner = rows[-1]["owner_pid"]
            pending.update(stage="close")
            require(panels() == [w] and win32process.GetWindowThreadProcessId(w)[1] == rows[-1]["owner_pid"],
                    "panel changed before close")
            if rapid:
                win32gui.SendMessageTimeout(w, 0x10, 0, 0, 3, 5000)
            else:
                win32gui.PostMessage(w, 0x10, 0, 0)
            wait_for(lambda: not panels() and not win32gui.IsWindow(w), "HWND not destroyed")
            destroyed_at = time.monotonic()
            if not rapid or i == cycles:
                wait_for(drained, "WebView2 subprocesses not released")
                time.sleep(.12)
            record(i, "closed", elapsed_ms=round((time.monotonic()-started)*1000),
                   waited_for_children=not rapid or i == cycles)
            pending = {}
        last_close = time.monotonic()
        for seconds in sorted(set(idle) | {2}):
            time.sleep(max(0, last_close+seconds-time.monotonic()))
            require(active() == 1 + len(initial) and not panels(), "unexpected activity during idle")
            record(cycles, "settled" if seconds == 2 else "idle",
                   idle_s=round(time.monotonic()-last_close, 3))
        # Exercise application shutdown with another live WebView2 controller.
        post("panel/open")
        final_window = wait_for(ready, "final panel", 28)
        time.sleep(.4)
        require("msedgewebview2.exe" in child_names(job, pid) and not (data/"panel-edge").exists(),
                "shutdown test requires native WebView2")
        record(cycles+1, "exit-open", hwnd=final_window)
        worker_exit = worker_ms = None
        if crash_parent:
            # Never select the target by PID. Keep the job open and observe
            # the worker's EOF shutdown before any failure cleanup can run.
            verify_private_desktop(name, desktop, final_window)
            require(win32process.GetProcessId(proc) == info["pid"] == pid
                    and win32job.IsProcessInJob(proc, job) and pid in win32job.QueryInformationJobObject(job, 3)
                    and win32event.WaitForSingleObject(proc, 0) != 0
                    and home.resolve().parent == out.resolve() and out.resolve().parent == BUILD.resolve(),
                    "refusing crash test outside new private instance")
            worker = open_panel_owner(job, rows[-1]["owner_pid"], pid, exe)
            try:
                require(ready() == final_window and win32event.WaitForSingleObject(worker, 0) != 0,
                        "no live direct child")
                stop_started = time.monotonic()
                win32api.TerminateProcess(proc, 93)
                crash_started = True
                require(win32event.WaitForSingleObject(worker, 10000) == 0, "orphaned worker")
                worker_ms = round((time.monotonic()-stop_started)*1000)
                worker_exit = win32process.GetExitCodeProcess(worker)
                require(worker_exit == 0, "worker did not exit cleanly on EOF")
            finally:
                worker.Close()
        else:
            stop_started = time.monotonic()
            post("shutdown")
        require(win32event.WaitForSingleObject(proc, 10000) == 0, "daemon shutdown timeout")
        exit_code = win32process.GetExitCodeProcess(proc)
        require(exit_code == (93 if crash_parent else 0), "unexpected daemon exit")
        wait_for(lambda: active() == 0, "job not empty after shutdown")
        empty_ms = round((time.monotonic()-stop_started)*1000)
        with socket.socket() as sock:
            sock.settimeout(.5)
            require(sock.connect_ex(("127.0.0.1", port)) != 0, "port still listening")
        require(not panels() and not win32gui.IsWindow(final_window), "surviving panel")
        closed = [r for r in rows if r["state"] == "closed"]
        opened = [r for r in rows if r["state"] == "open"]
        gaps = [r["reopen_gap_ms"] for r in opened[1:]]
        report = dict(exe_sha256=exe_hash, cycles=cycles, rapid=rapid,
                      refocus=refocus,
                      crash_parent=crash_parent, daemon_exit_code=exit_code,
                      worker_exit_code=worker_exit, worker_exit_ms=worker_ms, job_empty_ms=empty_ms,
                      prior_worker_live=sum(r["prior_worker_live"] for r in opened),
                      max_reopen_gap_ms=max(gaps, default=None),
                      # Windows can reuse a PID after the previous worker exits.
                      unique_panel_pids=len({r["owner_pid"] for r in opened if r["panel_owner"]=="child"}),
                      owners=sorted({r["panel_owner"] for r in rows if "panel_owner" in r}),
                      first=closed[0], warm=closed[min(4,cycles-1)], last=closed[-1],
                      settled=next(r for r in rows if r["state"]=="settled"),
                      idle=[r for r in rows if r["state"]=="idle"],
                      exit_processes=active(), port_released=True,
                      exit_panels=0, job_total=win32job.QueryInformationJobObject(job,1)["TotalProcesses"])
        (out/"summary.json").write_text(json.dumps(report, indent=2), encoding="utf-8")
        print("PASS", report, flush=True)
    except Exception as err:
        failure = dict(exe_sha256=exe_hash, rapid=rapid, crash_parent=crash_parent,
                       crash_started=crash_started, refocus=refocus, cycles=cycles,
                       completed=sum(r["state"]=="closed" for r in rows),
                       kind=type(err).__name__, edge_fallback=(data/"panel-edge").exists())
        if pending:
            failure.update(pending, new_job_processes=total()-pending["job_total_before"],
                           job_active=active(), daemon_alive=win32event.WaitForSingleObject(proc,0)!=0,
                           elapsed_ms=round((time.monotonic()-started)*1000))
        if type(err) in (RuntimeError, TimeoutError):
            failure["check"] = str(err)
        (out/"failure.json").write_text(json.dumps(failure, indent=2), encoding="utf-8")
        print("Diagnostic: private job children", child_names(job, pid),
              "Edge fallback", (data/"panel-edge").exists(), flush=True)
        raise
    finally:
        if win32event.WaitForSingleObject(proc, 0) != 0:
            win32api.TerminateProcess(proc, 1)  # Only this new private process.
            win32event.WaitForSingleObject(proc, 5000)
        if win32job.QueryInformationJobObject(job, 1)["ActiveProcesses"]:
            win32job.TerminateJobObject(job, 1)
            wait_for(lambda: not win32job.QueryInformationJobObject(job, 1)["ActiveProcesses"],
                     "private job cleanup")
        time.sleep(.3)
        job.Close()
        thread.Close()
        proc.Close()
        desktop.CloseDesktop()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("exe", type=Path)
    parser.add_argument("--cycles", type=int, default=30)
    parser.add_argument("--handles", action="store_true", help="sample object types and threads")
    parser.add_argument("--idle", nargs="+", type=int, default=[], help="seconds after last close")
    parser.add_argument("--owner", choices=("auto","daemon","child"), default="auto")
    parser.add_argument("--rapid", action="store_true", help="reopen immediately after destroying each HWND")
    parser.add_argument("--no-refocus", action="store_true", help="omit the extra open while the window is visible")
    parser.add_argument("--crash-parent", action="store_true", help="abruptly stop only the new test parent")
    parser.add_argument("--minimize", action="store_true", help="minimize and restore the same panel before closing")
    args = parser.parse_args()
    require(args.cycles > 0 and C.sizeof(C.c_void_p) == 8, "requires positive cycles and x64")
    require(not args.crash_parent or args.owner != "daemon", "crash test requires child ownership")
    BUILD.mkdir(exist_ok=True, parents=True)
    out = Path(tempfile.mkdtemp(prefix="webview-", dir=BUILD))
    print("Evidence:", out, flush=True)
    with tempfile.TemporaryDirectory(prefix="profile-", dir=out) as temp:
        run(args.exe.resolve(strict=True), args.cycles, out, Path(temp),
            profile_handles=args.handles, idle=args.idle, owner_mode=args.owner,
            rapid=args.rapid, crash_parent=args.crash_parent, refocus=not args.no_refocus, minimize=args.minimize)
