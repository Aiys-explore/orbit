"""Windows integration with installed Codex and MiniMax, isolated profiles and a loopback model fixture."""

import hashlib
import json
import os
import queue
import re
import subprocess as sp
import sys
import tempfile
import threading
import time
import uuid
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path as P
from typing import ClassVar

import requests
import win32job


def log(*args):
    print(*args, flush=True)


class Model(BaseHTTPRequestHandler):
    seen: ClassVar[set[str]] = set()
    target = None

    def log_message(self, *args):
        pass

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        tools = [
            t.get("name", t.get("function", {}).get("name", ""))
            for t in body.get("tools", [])
        ]
        data = json.dumps(body.get("messages", body.get("input", "")))
        if self.path.endswith("/responses"):
            for token in ("orbit-pong-9", "orbit-hello-9"):
                if token in data:
                    self.seen.add(token)
        if self.path.endswith("/input_tokens"):
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b'{"input_tokens":127}')
            return
        if self.path.endswith("/responses"):
            model = body.get("model")
            resp = {
                "id": "resp_test",
                "object": "response",
                "model": model,
                "status": "completed",
                "output": [],
                "usage": {"input_tokens": 1, "output_tokens": 1, "total_tokens": 2},
            }
            item = {
                "id": "msg_01",
                "type": "message",
                "role": "assistant",
                "content": [
                    {"type": "output_text", "text": "ready", "annotations": []}
                ],
                "status": "completed",
            }
            events = [
                {
                    "type": "response.created",
                    "response": dict(resp, status="in_progress"),
                },
                {
                    "type": "response.output_item.added",
                    "output_index": 0,
                    "item": dict(item, content=[], status="in_progress"),
                },
                {
                    "type": "response.output_text.delta",
                    "item_id": "msg_01",
                    "output_index": 0,
                    "content_index": 0,
                    "delta": "ready",
                },
                {"type": "response.output_item.done", "output_index": 0, "item": item},
                {"type": "response.completed", "response": dict(resp, output=[item])},
            ]
            return self.emit(events, True)
        if not self.path.endswith("/chat/completions"):
            return self.send_error(404)
        base = {"id": "test", "model": body["model"], "created": int(time.time())}
        msg = {"role": "assistant", "content": "OK"}
        finish = "stop"
        if "mcp__orbit__send_message" in tools:
            actual = json.dumps(body["messages"], ensure_ascii=False)
            hit = re.search(r"reply_to: ([A-Za-z0-9_-]+)", actual)
            if "orbit-ack-9" in actual:
                self.seen.add("orbit-ack-9")
            elif "orbit-probe-start" in actual and "orbit-hello-9" not in actual:
                msg = {
                    "role": "assistant",
                    "tool_calls": [
                        {
                            "index": 0,
                            "id": "call_hello",
                            "type": "function",
                            "function": {
                                "name": "mcp__orbit__send_message",
                                "arguments": json.dumps(
                                    {"to": self.target, "text": "orbit-hello-9"}
                                ),
                            },
                        }
                    ],
                }
                finish = "tool_calls"
            elif hit and "orbit-ping-9" in actual and "orbit-pong-9" not in actual:
                msg = {
                    "role": "assistant",
                    "tool_calls": [
                        {
                            "index": 0,
                            "id": "call_pong",
                            "type": "function",
                            "function": {
                                "name": "mcp__orbit__send_message",
                                "arguments": json.dumps(
                                    {"reply_to": hit[1], "text": "orbit-pong-9"}
                                ),
                            },
                        }
                    ],
                }
                finish = "tool_calls"
        if body.get("stream"):
            return self.emit(
                [
                    dict(
                        base,
                        object="chat.completion.chunk",
                        choices=[{"index": 0, "delta": msg, "finish_reason": None}],
                    ),
                    dict(
                        base,
                        object="chat.completion.chunk",
                        choices=[{"index": 0, "delta": {}, "finish_reason": finish}],
                        usage={
                            "prompt_tokens": 5,
                            "completion_tokens": 2,
                            "total_tokens": 7,
                        },
                    ),
                ]
            )
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(
            json.dumps(
                dict(
                    base,
                    object="chat.completion",
                    choices=[{"index": 0, "message": msg, "finish_reason": finish}],
                )
            ).encode()
        )

    def emit(self, events, responses=False):
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        for event in events:
            if responses:
                self.wfile.write(("event: " + event["type"] + "\n").encode())
            self.wfile.write(("data: " + json.dumps(event) + "\n\n").encode())
        if not responses:
            self.wfile.write(b"data: [DONE]\n\n")


class Codex:
    def __init__(self, proc):
        self.proc = proc
        self.q = queue.Queue()
        self.seq = 0

        def read():
            for l in proc.stdout:
                self.q.put(json.loads(l))
            self.q.put(None)

        threading.Thread(target=read, daemon=True).start()
        self.rpc(
            "initialize",
            {
                "clientInfo": {"name": "orbit-check", "version": "1.0"},
                "capabilities": {"experimentalApi": True},
            },
        )
        self.write({"method": "initialized"})

    def write(self, msg):
        self.proc.stdin.write((json.dumps(dict(msg, jsonrpc="2.0")) + "\n").encode())
        self.proc.stdin.flush()

    def rpc(self, method, params):
        self.seq += 1
        self.write({"id": self.seq, "method": method, "params": params})
        while True:
            obj = self.q.get(timeout=14)
            assert obj is not None, method
            if obj.get("method"):
                if "id" in obj:
                    raise RuntimeError(obj["method"])
                continue
            assert obj["id"] == self.seq
            if "error" in obj:
                raise RuntimeError(method, obj["error"]["code"])
            return obj["result"]


@contextmanager
def process_group():
    # Only test children are attached. Let the clients release stdio workers
    # and SQLite file handles before TemporaryDirectory removes this profile.
    job = win32job.CreateJobObject(None, "OrbitRealTest" + uuid.uuid4().hex)
    limits = win32job.QueryInformationJobObject(job, 9)
    limits["BasicLimitInformation"]["LimitFlags"] |= (
        win32job.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
    )
    win32job.SetInformationJobObject(job, 9, limits)

    def spawn(*args, **kwargs):
        child = sp.Popen(*args, **kwargs)
        try:
            win32job.AssignProcessToJobObject(job, int(child._handle))
        except Exception:
            child.kill()
            child.wait()
            raise
        return child

    try:
        yield spawn
    finally:

        def active():
            return win32job.QueryInformationJobObject(job, 1)["ActiveProcesses"]

        try:
            for _ in range(80):
                if not active():
                    break
                time.sleep(0.05)
            if active():
                win32job.TerminateJobObject(job, 1)
                for _ in range(80):
                    if not active():
                        break
                    time.sleep(0.05)
            assert not active()
            log("PASS test process group empty")
        finally:
            job.Close()


def check(root, model, spawn):
    exe, c, node, m = [str(P(x).resolve(strict=True)) for x in sys.argv[1:5]]
    assert P(exe).name.lower() == "orbit.exe"
    env = {
        k: v
        for k, v in os.environ.items()
        if k.upper()
        in (
            "PATH",
            "WINDIR",
            "SYSTEMROOT",
            "COMSPEC",
            "PATHEXT",
            "PROCESSOR_ARCHITECTURE",
            "SYSTEMDRIVE",
            "PROGRAMFILES",
            "PROGRAMFILES(X86)",
        )
    }
    for key in ["HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME"]:
        env[key] = str(root)
    for key in [
        "TEMP",
        "CODEX_HOME",
        "MINIMAX_DATA_DIR",
        "MAVIS_DATA_DIR",
        "ORBIT_DATA_DIR",
    ]:
        env[key] = str(root / key)
        (root / key).mkdir()
    env["TMP"] = env["TEMP"]
    # Discard parent credentials, settings and active session IDs. Both model
    # endpoints serve fixed responses on loopback, never a paid provider.
    env.update(
        HTTP_PROXY="http://127.0.0.1:1",
        HTTPS_PROXY="http://127.0.0.1:1",
        NO_PROXY="localhost,127.0.0.1",
        DISABLE_TELEMETRY="1",
        NODE_USE_ENV_PROXY="1",
        DO_NOT_TRACK="1",
        ORBIT_FIXTURE_KEY="fixture",
    )
    cwd = root / "work"
    cwd.mkdir()
    options = {"env": env, "cwd": cwd, "creationflags": sp.CREATE_NO_WINDOW}

    def run(*args):
        a = sp.run(
            args, check=False, timeout=25, stdout=sp.PIPE, stderr=sp.STDOUT, **options
        )
        if a.returncode:
            raise RuntimeError("client setup failed", P(args[0]).name, a.returncode)
        return a.stdout.decode(errors="replace").strip()

    log("Orbit SHA256", hashlib.sha256(P(exe).read_bytes()).hexdigest())
    log("versions", run(c, "--version")[-45:], run(node, m, "--version"))
    url = f"http://127.0.0.1:{model.server_port}/v1"
    run(
        node,
        m,
        "provider",
        "add",
        "--name",
        "OrbitFixture",
        "--api-format",
        "openai-completions",
        "--model",
        "orbit-local",
        "--base-url",
        url,
        "--api-key-env",
        "ORBIT_FIXTURE_KEY",
        "--use",
    )
    conf = root / "CODEX_HOME" / "config.toml"
    conf.write_text(
        f"""model = "orbit-local"
model_provider = "fixture"
approval_policy = "never"
sandbox_mode = "read-only"
[analytics]
enabled = false
[model_providers.fixture]
name = "OrbitFixture"
base_url = "{url}"
wire_api = "responses"
[mcp_servers.orbit]
command = {json.dumps(exe)}
args = ["mcp", "--client=codex"]
[mcp_servers.orbit.env]
ORBIT_DATA_DIR = {json.dumps(env["ORBIT_DATA_DIR"])}
""",
        encoding="utf8",
    )
    desc = root / "ORBIT_DATA_DIR" / "daemon.json"
    http = requests.Session()
    http.trust_env = False
    daemon = spawn(
        [exe, "serve", "--no-tray", "--no-hud", "--no-browser"],
        stdout=sp.DEVNULL,
        stderr=sp.DEVNULL,
        **options,
    )

    def api(route, data=None):
        r = http.request(
            "GET" if data is None else "POST",
            base + "/api/" + route,
            json=data,
            timeout=32,
            allow_redirects=False,
        )
        if not r.ok:
            raise RuntimeError(route, r.status_code)
        if r.content:
            return r.json()

    proc = None
    base = None
    try:
        for _ in range(100):
            if desc.is_file():
                break
            time.sleep(0.05)
        info = json.loads(desc.read_bytes())
        assert info["pid"] == daemon.pid
        base = f"http://127.0.0.1:{info['port']}"
        http.headers["X-Orbit-Token"] = info["token"]
        api("clients/minimax-code/install", {})
        mini = api(
            "acp/start",
            {
                "cwd": str(cwd),
                "command": f'"{P(node).as_posix()}" "{P(m).as_posix()}" acp --no-ptc',
            },
        )["sessionKey"]
        second = api("acp/start", {"cwd": str(cwd)})["sessionKey"]
        assert mini != second and second.startswith("minimax-code:")
        log("PASS two MiniMax ACP sessions")
        proc = spawn(
            [c, "app-server"],
            stdin=sp.PIPE,
            stdout=sp.PIPE,
            stderr=sp.DEVNULL,
            **options,
        )
        cli = Codex(proc)
        tid = cli.rpc(
            "thread/start",
            {
                "cwd": str(cwd),
                "modelProvider": "fixture",
                "model": "orbit-local",
                "sandbox": "read-only",
                "approvalPolicy": "never",
            },
        )["thread"]["id"]

        def tool(name, args):
            res = cli.rpc(
                "mcpServer/tool/call",
                {"threadId": tid, "server": "orbit", "tool": name, "arguments": args},
            )
            assert not res.get("isError"), name
            return json.loads(res["content"][0]["text"])

        for _ in range(20):
            rows = cli.rpc(
                "mcpServerStatus/list", {"threadId": tid, "serverName": "orbit"}
            )["data"]
            if rows and rows[0]["tools"]:
                break
            time.sleep(0.35)
        log("MCP discovery", list(rows[0]["tools"]) if rows else [])
        listing = tool("list_sessions", {})
        assert {
            s["address"]
            for s in listing["sessions"]
            if s["client"] == "minimax-code" and s["reachable"]
        } == {mini, second}
        Model.target = "codex:" + tid
        me = [s for s in listing["sessions"] if s["self"]]
        assert len(me) == 1 and me[0]["sessionId"] == tid
        assert me[0]["client"] == "codex" and me[0]["id"] == me[0]["address"] == Model.target
        log("PASS self identity, qualified address and raw session ID")
        cli.rpc(
            "turn/start",
            {"threadId": tid, "input": [{"type": "text", "text": "orbit-ready"}]},
        )
        while True:
            ev = cli.q.get(timeout=15)
            if ev.get("method") == "turn/completed":
                assert ev["params"]["turn"]["status"] == "completed"
                break
        out = tool("send_message", {"to": mini, "text": "orbit-ping-9"})

        def wait_queue(count):
            until = time.monotonic() + 16
            while time.monotonic() < until:
                rows = [
                    a
                    for a in api("state")["messages"]
                    if a.get("delivery") == "codex-queue"
                ]
                if len(rows) == count and all(a["status"] == "delivered" for a in rows):
                    return
                time.sleep(0.15)
            raise RuntimeError("queue", count, [a["status"] for a in rows])

        # A successful queue process is not proof of receipt. Reopen the
        # same thread; do not supply any extra prompt. Check its next model input.
        def resume(token):
            nonlocal proc, cli
            proc.stdin.close()
            proc.wait(timeout=8)
            proc = spawn(
                [c, "app-server"],
                stdin=sp.PIPE,
                stdout=sp.PIPE,
                stderr=sp.DEVNULL,
                **options,
            )
            cli = Codex(proc)
            cli.rpc(
                "thread/resume",
                {
                    "threadId": tid,
                    "cwd": str(cwd),
                    "modelProvider": "fixture",
                    "model": "orbit-local",
                    "sandbox": "read-only",
                    "approvalPolicy": "never",
                },
            )
            while True:
                ev = cli.q.get(timeout=16)
                if ev.get("method") == "turn/completed":
                    assert ev["params"]["turn"]["status"] == "completed"
                    break
            assert token in Model.seen
            log(
                "PASS Codex resumed into a new turn without another prompt and saw",
                token,
            )

        assert out["state"] == "queued"
        wait_queue(1)
        resume("orbit-pong-9")
        assert tool("get_replies", {"id": out["id"]})["messages"][0]["state"] == "read"
        log("PASS Codex -> MiniMax A -> Codex and no duplicate reply")
        api("messages", {"sessionKey": second, "text": "orbit-probe-start"})
        wait_queue(2)
        resume("orbit-hello-9")
        rows = api("state")["agentMessages"]
        hello = next(a for a in rows if a.get("text") == "orbit-hello-9")
        assert hello["fromKey"] == second and hello["toKey"] == Model.target
        back = tool("send_message", {"reply_to": hello["id"], "text": "orbit-ack-9"})
        assert back["state"] == "queued"
        for _ in range(60):
            # Seeing the model request precedes the ACP completion event.
            if "orbit-ack-9" in Model.seen and all(
                a["status"] == "delivered" for a in api("state")["messages"]
            ):
                break
            time.sleep(0.2)
        assert "orbit-ack-9" in Model.seen
        state = api("state")
        assert not state.get("approvals")
        assert len(state["agentMessages"]) == 2
        assert (
            sorted(a["delivery"] for a in state["messages"])
            == ["acp:prompt"] * 3 + ["codex-queue"] * 2
        )
        assert all(a["status"] == "delivered" for a in state["messages"])
        assert "orbit-acp:" not in json.dumps(state)
        log("PASS MiniMax B -> Codex -> MiniMax B")
    finally:
        if proc is not None:
            proc.stdin.close()
            try:
                proc.wait(timeout=7)
            except sp.TimeoutExpired:
                proc.kill()
                proc.wait()
        if base and daemon.poll() is None:
            api("shutdown", {})
        try:
            daemon.wait(timeout=8)
        except sp.TimeoutExpired:
            daemon.kill()
            daemon.wait()


if __name__ == "__main__":
    if os.name != "nt" or not __debug__ or len(sys.argv) != 5:
        raise SystemExit(
            "python scripts/check_real_clients.py ORBIT.EXE CODEX.EXE NODE.EXE MCODE_CLI.JS"
        )
    with (
        tempfile.TemporaryDirectory(prefix="orbit-clients-") as tmp,
        ThreadingHTTPServer(("127.0.0.1", 0), Model) as model,
    ):
        threading.Thread(target=model.serve_forever, daemon=True).start()
        try:
            with process_group() as spawn:
                check(P(tmp), model, spawn)
        finally:
            model.shutdown()
