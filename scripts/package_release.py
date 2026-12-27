"""Build and validate fresh Windows x64 distributions locally. Never publish."""
import argparse
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import uuid
import zipfile

sys.dont_write_bytecode = True
import verify_release as release

ROOT = release.ROOT
BUILD = ROOT / ".orbit-build-c"


def destination(out, ver):
    if out is None:
        out = BUILD / "candidates" / f"{ver}-{uuid.uuid4().hex[:12]}"
    out = out.resolve()
    for protected in (BUILD / "release", ROOT / "magpie", ROOT / "video-intro", ROOT / ".git"):
        if out.is_relative_to(protected.resolve()):
            raise ValueError("Choose a new output directory outside release, magpie, video-intro and .git")
    if out.exists():
        raise FileExistsError("Output already exists. Choose a new directory with --out")
    return out


def build(target, folder, ver, env):
    binary = folder / (target + ".exe")
    subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-mod=readonly",
                    "-ldflags", f"-s -w -H=windowsgui -X orbit/internal/version.Version={ver}",
                    "-o", binary, "./cmd/" + target],
                   cwd=ROOT, env=env, check=True)
    flag = "version" if target == "orbit" else "--version"
    actual = subprocess.check_output([binary, flag], cwd=folder, env=env, timeout=15).strip()
    release.require(actual == f"{target} {ver}".encode(), f"Unexpected {target} version")
    return binary.read_bytes()


def write_zip(path, files):
    with zipfile.ZipFile(path, "x") as archive:
        for name, data in sorted(files.items()):
            info = zipfile.ZipInfo(name, (1980, 1, 1, 0, 0, 0))
            info.create_system = 3
            info.external_attr = 0o100644 << 16
            archive.writestr(info, data, compress_type=zipfile.ZIP_DEFLATED, compresslevel=9)


def package(out=None, video=None, *, tag=None):
    ver = release.version(tag)
    out = destination(out, ver)
    release.require(os.name == "nt", "Windows x64 required")
    npm = shutil.which("npm.cmd")
    release.require(npm, "npm.cmd required")
    if video is not None:
        release.require(video.suffix.lower() == ".mp4" and video.is_file(), "Supply an existing MP4")
    notice = release.notices()
    out.parent.mkdir(parents=True, exist_ok=True)
    # npm cache keys can push cleanup beyond MAX_PATH even for a short --out.
    parent = str(out.parent)
    if parent.startswith("\\\\") and not parent.startswith("\\\\?\\"):
        parent = "\\\\?\\UNC\\" + parent[2:]
    elif not parent.startswith("\\\\?\\"):
        parent = "\\\\?\\" + parent
    with tempfile.TemporaryDirectory(prefix=".orbit-pack-", dir=parent) as tmp:
        work = out.parent / Path(tmp).name
        dist = work / "dist"
        dist.mkdir()
        env = dict(os.environ, GOOS="windows", GOARCH="amd64", GOAMD64="v1", CGO_ENABLED="0",
                   GOWORK="off", GOFLAGS="", GOTOOLCHAIN="local", GOPROXY="off",
                   ORBIT_DATA_DIR=str(work / "data"), TEMP=str(work), TMP=str(work))
        exe = build("orbit", dist, ver, env)
        uninstall = build("orbit-uninstall", dist, ver, env)
        for name, data in {**release.rights(), "NOTICE.txt": notice}.items():
            (dist / name).write_bytes(data)
        write_zip(dist / release.STANDALONE, {"orbit.exe": exe, "orbit-uninstall.exe": uninstall,
                                             "README.txt": release.guide(ver), "NOTICE.txt": notice, **release.rights(), **release.extras()})
        files = release.plugin_files(exe, notice)
        stage = work / "plugin"
        for name, data in files.items():
            path = stage / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(data)
        # npm sees only the staged allowlist. Keep its cache and logs local.
        env.update(NPM_CONFIG_CACHE=str(work / "cache"), NPM_CONFIG_USERCONFIG=str(work / "empty.npmrc"))
        subprocess.run([npm, "pack", "--ignore-scripts", "--offline", "--silent",
                        "--pack-destination", "../dist"], cwd=stage, check=True, env=env)
        write_zip(dist / release.COMPANION, release.companion_zip(files))
        if video is not None:
            shutil.copyfile(video, dist / f"orbit-{ver}.mp4")
        names = release.filenames(ver, video is not None)
        (dist / release.SUMS).write_bytes(release.manifest(dist, names))
        release.verify(dist, video, tag=tag)
        # Windows rename fails if another builder claimed the destination.
        dist.rename(out)
    return out


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--out", type=Path, help="New directory (default: .orbit-build-c/candidates/<version>-<id>)")
    cli.add_argument("--video", "--copy-video", type=Path, help="Copy this MP4 unchanged and checksum it")
    cli.add_argument("--tag", help="Require the exact v<version> tag from magpie/package.json")
    args = cli.parse_args()
    try:
        result = package(args.out, args.video, tag=args.tag)
    except (ValueError, OSError, subprocess.SubprocessError) as exc:
        cli.error(str(exc))
    print("Verified:", os.path.relpath(result) if result.drive == Path.cwd().drive else result)
