"""Offline checks against this checkout. Never extract or run files under review."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import tarfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
PLUGIN = ROOT / "magpie"
NAME = "orbit-desktop-companion"
STANDALONE = "orbit-windows-amd64.zip"
COMPANION = "orbit-magpie-windows-amd64.zip"
SUMS = "SHA256SUMS.txt"
# Limit enforced by internal/update/github.go for each downloaded asset.
UPDATE_MAX_BYTES = 64 << 20
CORE = r"(?:0|[1-9][0-9]*)"
PRE = r"(?:0|[1-9][0-9]*|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*)"
VERSION = re.compile(rf"{CORE}\.{CORE}\.{CORE}(?:-{PRE}(?:\.{PRE})*)?")
SOURCES = (
    "package.json", "README.md", "index.mjs",
    "launch/index.html", "launch/boot.js", "launch/icon.svg",
    "lib/desktop.mjs", "lib/quotas.mjs", "lib/service.mjs",
    "page/bridge.js", "page/crew.png", "page/monitors.svg", "page/icon.svg", "page/index.html",
    "page/style.css", "page/ui.js",
)
# Pinned by content (LF). Review updated attributions before changing these hashes.
NOTICES = {
    "internal/agentlogo/NOTICE.md": "aa729feeb077039e9e664a3bcb22714d26b01f4a9290030316d991ea751cc912",
    "internal/agentlogo/LobeIcons-LICENSE.txt": "add9d7531d1b21646317a8958e38fc727506fa39d24bdecb44154d943c82753a",
    "internal/agentlogo/THIRD_PARTY_NOTICES.txt": "3ff7855edf0acf4794cf78505b4299e25d57aae0ffcd9ff5906ba855aedefb38",
    "internal/webview2/NOTICE.md": "eb9f0cf65e1bdba4d05e9ef0396a756d59e93b2a49320edf8ef00a249a035760",
    "internal/agentlogo/AgentHUD-LICENSE.txt": "c71d239df91726fc519c6eb72d318ec65820627232b2f796219e87dcf35d0ab4",
    "internal/webview2/SDK-LICENSE.txt": "0af8f1b807512aae39c2ac1aa4d0cae65cabecb6fd554b8439a5162a0d6eca55",
    "internal/webview2/SDK-NOTICE.txt": "106423785c5b7eba0a8e61d1837f2132e9c828e20ad530f565d981c1df60dd90",
}
LOGOS = {
    "chatgpt.png": "8a33312f6bb17c1edddf8f9d7fbac09ce1d1d697d6601f37227afa879e94c52e",
    "claude.png": "97b53fb85b3bf401ffeb8ee7c5ebad734ce9f6edc3038f242021c53bcc18e23d",
    "deepseek.png": "f98596fd7802ca0c5290c498fec578fa823988646332ee36c43b7920dc4936eb",
    "minimax.png": "9e596627348deb4030938a948243cc94e96cc1548d645ce4faf1de0e51b9043a",
    "zcode.png": "1ba9dd5232d711f8c3e7100556dcd3618b98cdddfb85269d193e72f171346c8f",
}
LOADER = "eb5335edeaa6f2122c044e82aab2351dc8c9b4e0fe5e578c71922fb61be285e7"


def require(ok, message):
    if not ok:
        raise ValueError(message)


def sha(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def regular(path):
    return path.is_file() and not path.is_symlink() and path.resolve() == path.absolute()


def version(tag=None):
    marker = ROOT / "magpie-plugin.json"
    require(regular(marker) and json.loads(marker.read_bytes()) == {"path": "magpie"},
            "Magpie discovery must point to the magpie directory")
    package = PLUGIN / "package.json"
    require(regular(package), "Missing or linked magpie/package.json")
    meta = json.loads(package.read_bytes())
    require(meta.get("repository", {}).get("url") == "git+https://github.com/Aiys-explore/orbit.git"
            and meta["repository"].get("directory") == "magpie" and "magpie-plugin" in meta.get("keywords", []),
            "Review Magpie repository, directory and discovery keyword")
    require(meta.get("license") == "MIT" and meta.get("author") == "Aiys Explore"
            and {"LICENSE", "BRANDING.md"} <= set(meta.get("files", [])), "Review project licensing")
    ver = meta.get("version")
    require(meta.get("name") == NAME and isinstance(ver, str) and VERSION.fullmatch(ver),
            "Unexpected plugin name or version")
    if tag is not None:
        require(tag == f"v{ver}", f"Release tag must match magpie/package.json: v{ver}")
    require(meta["magpie"]["permissions"] == ["usage:summary"], "Review changed plugin permissions")
    return ver


def notices():
    parts = []
    for name, digest in NOTICES.items():
        path = ROOT / name
        require(regular(path), f"Missing notice or linked input: {name}")
        content = path.read_text(encoding="utf-8").encode()
        require(hashlib.sha256(content).hexdigest() == digest, f"Review changed notice: {name}")
        parts.append(content)
    require(sha(ROOT / "internal/webview2/WebView2Loader.dll") == LOADER, "Review updated WebView2 loader")
    logos = {p.name: sha(p) for p in (ROOT / "internal/agentlogo/png").glob("*.png") if regular(p)}
    require(logos == LOGOS, "Review changed provider artwork")
    parts.insert(0, b"Agent artwork: https://github.com/jazzenchen/agent-hud-open/tree/"
                 b"69b255649e0ecba19426f862c5215fd7ebe4a3c3/src/packages/hud/src/assets\n"
                 b"WebView2Loader.dll: Microsoft.Web.WebView2 1.0.3856.49 (Windows x64)")
    goroot = subprocess.check_output(["go", "env", "GOROOT"], cwd=ROOT, encoding="utf-8",
                                     env=dict(os.environ, GOTOOLCHAIN="local", GOWORK="off")).strip()
    license_text = (Path(goroot) / "LICENSE").read_text(encoding="utf-8")
    require("The Go Authors" in license_text and "THIS SOFTWARE IS PROVIDED" in license_text,
            "Go license missing or incomplete")
    parts.insert(3, b"The following notices are inherited from the upstream asset collection.\n"
                    b"References in that file describe upstream and do not inventory Orbit's contents.")
    parts.append(b"Go runtime and standard library\n\n" + license_text.encode())
    return b"\n\n".join(parts)


def extras():
    files = {}
    for name in ("docs/hooks-harness.html", "examples/status-bridges/README.md",
                 "examples/status-bridges/opencode.js.example", "examples/status-bridges/copilot.json.example"):
        path = ROOT / name
        require(regular(path), f"Missing or linked guide: {name}")
        files[name] = path.read_bytes()
    return files


def guide(ver):
    return f"""Orbit {ver} · Windows 10 / 11 x64

首次运行
请先核对下载来源和 SHA256SUMS.txt。程序未签名。完整解压到固定目录，双击 orbit.exe。
在工作台「接入与设置」选择要接入的 Agent。首次启动不会自动安装 hooks 或 MCP。
离线图解见 docs/hooks-harness.html。OpenCode 和 GitHub Copilot CLI 的手动示例见 examples/status-bridges。
卸载或移动前请自行撤回手动桥接。
右键胶囊切换桌面形态。穿透时按住 Alt 临时操作，或右键托盘图标恢复显示与交互。

升级与回退
独立版和 Magpie 插件共用一个实例和数据。先结束任务、停用插件并从托盘退出旧版。
保留旧程序和数据备份，再启动新版。回退前也请退出当前实例。若路径改变，请核对 Agent 接入。
数据默认保存在 %LOCALAPPDATA%\\Orbit。请勿分享配置、访问令牌或备份。

卸载
只停用插件时可直接在 Magpie 中操作。完整卸载前先停用插件，备份需要保留的数据。
双击 orbit-uninstall.exe。「是」删除共享数据，「否」保留数据，两者均会移除程序和 Agent 接入。
要放弃卸载，请选「取消」。

代码许可见 LICENSE。品牌、Logo 和原创角色美术单独保留权利，详见 BRANDING.md。第三方声明见 NOTICE.txt。
项目 https://github.com/Aiys-explore/orbit
""".encode("utf-8-sig")


def rights():
    result = {}
    for name, digest in {
        "LICENSE": "c47be90d1c5abbaeecc9ebd907a803b2b01d1247fd71cbe6b1b4dc2c0f17a067",
        "BRANDING.md": "a432578663c8270231bf563660a249ca821af2ab1fde95dda3089c98ab53ecc1",
    }.items():
        path = ROOT / name
        require(regular(path) and sha(path) == digest, f"Review project licensing: {name}")
        result[name] = path.read_bytes()
    return result


def plugin_files(exe, notice):
    files = {}
    for name in SOURCES:
        path = PLUGIN / name
        require(regular(path), f"Missing plugin file or linked input: {name}")
        files[name] = path.read_bytes()
    files.update(rights())
    files["NOTICE.txt"] = notice
    files["bin/orbit.exe"] = exe
    files["bin/sha256.txt"] = (hashlib.sha256(exe).hexdigest() + "\n").encode()
    return files


def filenames(ver, video):
    names = [STANDALONE, COMPANION, f"{NAME}-{ver}.tgz", "orbit.exe", "orbit-uninstall.exe",
             "LICENSE", "BRANDING.md", "NOTICE.txt"]
    if video:
        names.append(f"orbit-{ver}.mp4")
    return names


def manifest(out, names):
    return "".join(f"{sha(out / name)}  {name}\n" for name in names).encode()


def companion_zip(files):
    entries = {NAME + "/" + k: v for k, v in files.items()}
    installer = Path(__file__).with_name("Install-Orbit.cmd")
    require(regular(installer.resolve()) and not installer.is_symlink(), "Missing or linked installer")
    entries["Install-Orbit.cmd"] = installer.read_text(encoding="ascii").replace("\n", "\r\n").encode("ascii")
    entries.update(extras())
    return entries


def check_zip(path, expected):
    with zipfile.ZipFile(path) as z:
        require(sorted(z.namelist()) == sorted(expected), f"Unexpected or duplicate entries in {path.name}")
        for item in z.infolist():
            data = expected[item.filename]
            require(item.orig_filename == item.filename and stat.S_IFMT(item.external_attr >> 16) in (0, stat.S_IFREG)
                    and item.file_size == len(data) and z.read(item) == data, f"ZIP mismatch: {item.filename}")


def check_tar(path, expected):
    pending = {"package/" + name: data for name, data in expected.items()}
    with tarfile.open(path, "r:gz") as archive:
        for item in archive:
            require(item.isfile() and item.name in pending, "Unexpected, linked or duplicate TGZ entry")
            data = pending.pop(item.name)
            require(item.size == len(data) and archive.extractfile(item).read() == data,
                    f"TGZ mismatch: {item.name}")
    require(not pending, "Incomplete TGZ")


def verify(out, video=None, *, tag=None):
    ver = version(tag)
    out = out.resolve()
    movie = out / f"orbit-{ver}.mp4"
    names = filenames(ver, movie.exists())
    require(sorted(p.name for p in out.iterdir()) == sorted([*names, SUMS]), "Unexpected release directory contents")
    require(all(regular(out / n) for n in [*names, SUMS]), "Linked or non-file release entry")
    for name in ("orbit.exe", SUMS):
        require((out / name).stat().st_size <= UPDATE_MAX_BYTES, f"Updater download limit exceeded: {name}")
    require((out / SUMS).read_bytes() == manifest(out, names), "SHA256SUMS.txt mismatch")
    if video is not None:
        require(movie.is_file() and sha(movie) == sha(video), "Video absent or differs from source")
    if movie.exists():
        with movie.open("rb") as stream:
            require(stream.read(12)[4:8] == b"ftyp", "Expected MP4 header")
    notice = notices()
    for name, data in {**rights(), "NOTICE.txt": notice}.items():
        require((out / name).read_bytes() == data, f"Distribution notice mismatch: {name}")
    exe = (out / "orbit.exe").read_bytes()
    uninstall = (out / "orbit-uninstall.exe").read_bytes()
    require(exe.startswith(b"MZ") and uninstall.startswith(b"MZ") and exe != uninstall, "Invalid EXE inputs")
    check_zip(out / STANDALONE, {"orbit.exe": exe, "orbit-uninstall.exe": uninstall,
                                 "README.txt": guide(ver), "NOTICE.txt": notice, **rights(), **extras()})
    files = plugin_files(exe, notice)
    check_zip(out / COMPANION, companion_zip(files))
    check_tar(out / f"{NAME}-{ver}.tgz", files)


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("directory", nargs="?", type=Path)
    cli.add_argument("--out", type=Path)
    cli.add_argument("--video", type=Path, help="Require an exact copy of this MP4")
    cli.add_argument("--tag", help="Require the exact v<version> tag from magpie/package.json")
    args = cli.parse_args()
    if bool(args.directory) == bool(args.out):
        cli.error("Provide one release directory (positional or --out)")
    try:
        verify(args.directory or args.out, args.video, tag=args.tag)
    except (ValueError, OSError, KeyError, tarfile.TarError, zipfile.BadZipFile, subprocess.CalledProcessError) as exc:
        cli.error(str(exc))
    print("OK: manifest, Windows ZIP, Magpie ZIP, npm TGZ, binaries and notices")
