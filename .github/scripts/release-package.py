"""Create and check Subtitle Shift v1.0.0 candidate archives."""
import argparse
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import platform
import shutil
import stat
import struct
import subprocess
import sys
import tarfile
import tempfile
import zipfile
import zlib

VERSION = "v1.0.0"
TOOLCHAIN = "go1.27.4"
STAMP = "github.com/k-dawg23/subtitle-shift/internal/cli.Version"
TARGETS = {
    "linux-amd64": ("linux", "amd64", "Linux", {"x86_64", "amd64"}, "ELF64 x86-64"),
    "windows-amd64": ("windows", "amd64", "Windows", {"x86_64", "amd64"}, "PE32+ x86-64"),
    "darwin-arm64": ("darwin", "arm64", "Darwin", {"arm64", "aarch64"}, "Mach-O 64-bit arm64"),
}
FIXTURES = {
    "sample.srt": b"1\r\n00:00:01,000 --> 00:00:02,500\r\nSynthetic SRT cue.\r\n\r\n",
    "positive.srt": b"1\r\n00:00:03,000 --> 00:00:04,500\r\nSynthetic SRT cue.\r\n\r\n",
    "sample.vtt": (
        b"WEBVTT\n\nNOTE Synthetic metadata\n\n00:00:00.500 --> 00:00:01.250 align:start\n"
        b"Synthetic early cue.\n\n00:00:02.000 --> 00:00:03.000\nSynthetic later cue.\n"
    ),
    "negative.vtt": (
        b"WEBVTT\n\nNOTE Synthetic metadata\n\n00:00:00.000 --> 00:00:00.500 align:start\n"
        b"Synthetic early cue.\n\n00:00:01.250 --> 00:00:02.250\nSynthetic later cue.\n"
    ),
    "sentinel.txt": b"Existing destination sentinel.\n",
}


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def describe(data):
    return {"size": len(data), "sha256": digest(data)}


def layout(target):
    root = f"subtitle-shift-{VERSION}-{target}"
    if target == "windows-amd64":
        return root, "subtitle-shift.exe", root + ".zip"
    return root, "subtitle-shift", root + ".tar.gz"


def executable_format(data, target):
    if target == "linux-amd64":
        ok = data[:6] == b"\x7fELF\x02\x01" and struct.unpack_from("<H", data, 18)[0] == 0x3E
    elif target == "windows-amd64":
        pe = struct.unpack_from("<I", data, 0x3C)[0]
        ok = (
            data[:2] == b"MZ" and data[pe:pe + 6] == b"PE\x00\x00\x64\x86"
            and struct.unpack_from("<H", data, pe + 24)[0] == 0x20B
        )
    else:
        ok = data[:8] == b"\xcf\xfa\xed\xfe\x0c\x00\x00\x01"
    require(ok, f"Unexpected executable header for {target}")
    return TARGETS[target][4]


def write_archive(path, root, binary, files):
    if binary.endswith(".exe"):
        with zipfile.ZipFile(path, "x", zipfile.ZIP_DEFLATED, compresslevel=9) as archive:
            for name, data in files.items():
                item = zipfile.ZipInfo(f"{root}/{name}", date_time=(1980, 1, 1, 0, 0, 0))
                item.create_system = 3
                item.external_attr = (stat.S_IFREG | 0o644) << 16
                archive.writestr(item, data, zipfile.ZIP_DEFLATED, compresslevel=9)
    else:
        with path.open("xb") as raw, gzip.GzipFile(filename="", fileobj=raw, mtime=0) as stream:
            with tarfile.open(fileobj=stream, mode="w", format=tarfile.USTAR_FORMAT) as archive:
                directory = tarfile.TarInfo(root)
                directory.type = tarfile.DIRTYPE
                directory.mode = 0o755
                archive.addfile(directory)
                for name, data in files.items():
                    item = tarfile.TarInfo(f"{root}/{name}")
                    item.size = len(data)
                    item.mode = 0o755 if name == binary else 0o644
                    archive.addfile(item, io.BytesIO(data))


def check_archive(path, identity, output=None):
    target = identity["target"]
    root, binary, archive_name = layout(target)
    require(path.name == archive_name, "Unexpected archive filename")
    require(describe(path.read_bytes()) == identity["archive"], "Archive identity mismatch")
    expected = {f"{root}/{name}": name for name in (binary, "README.md", "LICENSE")}
    files = {}
    if binary.endswith(".exe"):
        with zipfile.ZipFile(path) as archive:
            members = archive.infolist()
            require(sorted(member.filename for member in members) == sorted(expected),
                    "Unexpected or duplicate ZIP members")
            for member in members:
                require(stat.S_IFMT(member.external_attr >> 16) == stat.S_IFREG
                        and not (member.flag_bits & 1), f"Unexpected ZIP type: {member.filename}")
                files[expected[member.filename]] = archive.read(member)
    else:
        with tarfile.open(path, "r:gz") as archive:
            members = archive.getmembers()
            require(sorted(member.name for member in members) == sorted([root, *expected]),
                    "Unexpected or duplicate tar members")
            for member in members:
                if member.name == root:
                    require(member.isdir() and member.mode == 0o755, "Unexpected tar directory")
                    continue
                name = expected[member.name]
                mode = 0o755 if name == binary else 0o644
                require(member.isfile() and not member.linkname and member.mode == mode,
                        f"Unexpected tar type or mode: {member.name}")
                with archive.extractfile(member) as stream:
                    files[name] = stream.read()
    for name, data in files.items():
        require(describe(data) == identity["files"][name], f"Identity mismatch: {name}")
        print(f"{root}/{name}: {len(data)} bytes SHA-256 {digest(data)}")
    require(executable_format(files[binary], target) == identity["executable_format"],
            "Unexpected executable architecture")
    if output is not None:
        folder = output / root
        folder.mkdir()
        for name, data in files.items():
            path = folder / name
            path.write_bytes(data)
            if not binary.endswith(".exe"):
                path.chmod(0o755 if name == binary else 0o644)
        require(sorted(p.name for p in folder.iterdir()) == sorted(files), "Extraction inventory mismatch")
        executable = folder / binary
        if not binary.endswith(".exe"):
            require(stat.S_IMODE(executable.stat().st_mode) == 0o755, "Extracted executable mode mismatch")
        for name in files:
            require(describe((folder / name).read_bytes()) == identity["files"][name],
                    f"Extracted file identity mismatch: {name}")
        return executable


def call(exe, work, arguments, expected_status, diagnostic=None, output_lines=()):
    result = subprocess.run([str(exe), *arguments], cwd=work, capture_output=True, timeout=15)
    stdout = result.stdout.decode()
    stderr = result.stderr.decode()
    print(f"{exe.name} {' '.join(arguments)} | exit {result.returncode}")
    print(f"stdout ({len(result.stdout)} bytes):\n{stdout}")
    print(f"stderr ({len(result.stderr)} bytes):\n{stderr}")
    require(result.returncode == expected_status, "Unexpected CLI exit status")
    if expected_status == 0:
        require(not stderr and stdout, "Unexpected success streams")
        require(all(line in stdout.splitlines() for line in output_lines), "Unexpected stdout")
    else:
        require(not stdout and diagnostic in stderr, "Unexpected failure streams")
    return result.stdout


def check_step(step, exe, work):
    if step == "A3":
        version = call(exe, work, ["--version"], 0)
        require(version == f"subtitle-shift {VERSION}\n".encode(), "Version output mismatch")
        call(exe, work, ["--help"], 0, output_lines=(
            "Subtitle Shift - Move subtitles earlier or later in a video.", "Usage:", "Exit codes:",
        ))
        return version.decode().strip()

    cases = {
        "A4": (["--offset=2s", "--output=positive-output.srt", "sample.srt"],
               "positive-output.srt", "positive.srt", "Subtitles moved 2 seconds later (+2000 ms).", "SRT", (1, 1, 0, 0)),
        "A5": (["--offset=-750ms", "--output=negative-output.vtt", "sample.vtt"],
               "negative-output.vtt", "negative.vtt", "Subtitles moved 0.75 seconds earlier (-750 ms).", "WebVTT", (2, 2, 1, 0)),
        "A6": (["--offset=0", "--output=zero-output.srt", "sample.srt"],
               "zero-output.srt", "sample.srt", "No timing change (0 ms). The output is an identical copy.", "SRT", (1, 1, 0, 0)),
        "A8": (["--force", "--offset=2s", "--output=existing.srt", "sample.srt"],
               "existing.srt", "positive.srt", "Subtitles moved 2 seconds later (+2000 ms).", "SRT", (1, 1, 0, 0)),
    }
    if step in cases:
        arguments, output, expected, timing, fmt, counts = cases[step]
        if step == "A8":
            require((work / output).read_bytes() == FIXTURES["sentinel.txt"], "A7 sentinel missing")
        else:
            require(not (work / output).exists(), f"Output path already in use: {output}")
        labels = ("Total entries in original file: ", "Entries kept:                   ",
                  "Entries shortened:              ", "Entries removed:                ")
        lines = (
            "Subtitle Shift - Completed successfully", f"  Format:        {fmt}", "  " + timing,
            *(f"  {label}{value}" for label, value in zip(labels, counts)),
            "The original file was not changed.",
        )
        call(exe, work, arguments, 0, output_lines=lines)
        require((work / output).read_bytes() == FIXTURES[expected], f"Unexpected output: {output}")
        print(f"{output} SHA-256 {digest(FIXTURES[expected])}")
    elif step == "A7":
        output = work / "existing.srt"
        with output.open("xb") as stream:
            stream.write(FIXTURES["sentinel.txt"])
        call(exe, work, ["--offset=2s", "--output=existing.srt", "sample.srt"], 1, "already exists.")
        require(output.read_bytes() == FIXTURES["sentinel.txt"], "Existing output changed")
        print(f"existing.srt SHA-256 {digest(FIXTURES['sentinel.txt'])}")
    elif step == "A9":
        call(exe, work, ["--offset=0", "--force", "--output=./sample.srt", "sample.srt"],
             1, "refers to the original input file.")
        call(exe, work, ["--offset=bad", "--output=invalid-output.srt", "sample.srt"],
             2, "Invalid timing adjustment.")
        require(not (work / "invalid-output.srt").exists(), "Invalid command created output")
    check_inputs(work)


def check_inputs(work):
    for name in ("sample.srt", "sample.vtt"):
        require((work / name).read_bytes() == FIXTURES[name], f"Original input changed: {name}")
        print(f"{name} SHA-256 {digest(FIXTURES[name])}")
    require(not list(work.rglob(".subtitle-shift-*")), "Staging files remain")


def check_native(target):
    _, _, os_name, machines, _ = TARGETS[target]
    require(platform.system() == os_name and platform.machine().lower() in machines,
            f"Expected native {target}, found {platform.system()}/{platform.machine()}")


def build(args):
    target = args.target
    check_native(target)
    goos, goarch, _, _, _ = TARGETS[target]
    env = dict(os.environ, GOTOOLCHAIN="local", CGO_ENABLED="0", GOOS=goos, GOARCH=goarch)
    go = shutil.which(args.go)
    require(go is not None, f"Missing Go executable: {args.go}")
    go_version = subprocess.check_output([go, "version"], env=env, text=True).strip()
    require(go_version == f"go version {TOOLCHAIN} {goos}/{goarch}", "Wrong Go toolchain")
    git = ["git", "-c", "core.quotepath=false"]
    source = subprocess.check_output([*git, "rev-parse", "HEAD"], text=True).strip()
    require(source == args.commit, f"Source commit mismatch: {source}")
    require(not subprocess.check_output([*git, "status", "--porcelain"]), "Working tree is dirty")
    root, binary, archive_name = layout(target)
    assets = args.destination.resolve()
    assets.mkdir()
    with tempfile.TemporaryDirectory(prefix="subtitle-shift-build-") as directory:
        result = Path(directory) / binary
        command = [go, "build", "-trimpath", "-buildvcs=true", "-ldflags", f"-X {STAMP}={VERSION}",
                   "-o", str(result), "./cmd/subtitle-shift"]
        subprocess.run(command, env=env, check=True)
        metadata = subprocess.check_output([go, "version", "-m", str(result)], env=env, text=True)
        for setting in (f"vcs.revision={source}", "vcs.modified=false", f"GOOS={goos}",
                        f"GOARCH={goarch}", "CGO_ENABLED=0", "-trimpath=true"):
            require(setting in metadata, f"Missing embedded build setting: {setting}")
        files = {binary: result.read_bytes()}
        for name in ("README.md", "LICENSE"):
            files[name] = subprocess.check_output([*git, "show", f"{source}:{name}"])
        exe_format = executable_format(files[binary], target)
        archive = assets / archive_name
        write_archive(archive, root, binary, files)
    identity = {
        "version": VERSION, "source_commit": source, "target": target, "go_version": go_version,
        "environment": platform.platform(), "machine": platform.machine(), "build_environment": {
            name: env[name] for name in ("GOTOOLCHAIN", "CGO_ENABLED", "GOOS", "GOARCH")
        },
        "filesystem": args.filesystem, "github_run_id": os.environ.get("GITHUB_RUN_ID"),
        "github_run_attempt": os.environ.get("GITHUB_RUN_ATTEMPT"),
        "github_job_key": os.environ.get("GITHUB_JOB"),
        "build_command": command, "embedded_build_info": metadata,
        "archive_name": archive_name, "archive": describe(archive.read_bytes()),
        "archive_layout": [f"{root}/{name}" for name in files],
        "packaging": f"Python {platform.python_version()}, zlib {zlib.ZLIB_RUNTIME_VERSION}",
        "executable_name": binary, "executable_format": exe_format,
        "files": {name: describe(data) for name, data in files.items()},
    }
    with tempfile.TemporaryDirectory(prefix="subtitle-shift-exact-") as directory:
        work = Path(directory)
        exe = check_archive(archive, identity, work)
        identity["version_output"] = check_step("A3", exe, work)
        if target != "windows-amd64":
            for name in ("sample.srt", "sample.vtt"):
                (work / name).write_bytes(FIXTURES[name])
            for step in ("A4", "A5", "A6", "A7", "A8", "A9"):
                check_step(step, exe, work)
                print(f"{step} PASS")
            check_inputs(work)
            require(describe(archive.read_bytes()) == identity["archive"], "Archive changed during verification")
            print("A10 PASS")
    print(f"{identity['archive']['sha256']}  {archive_name}")
    (assets / "SHA256SUMS.txt").write_bytes(f"{identity['archive']['sha256']}  {archive_name}\n".encode())
    (assets / "identity.json").write_bytes((json.dumps(identity, indent=2) + "\n").encode())
    print(json.dumps(identity, indent=2))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    make = commands.add_parser("build")
    make.add_argument("target", choices=TARGETS)
    make.add_argument("commit")
    make.add_argument("destination", type=Path)
    make.add_argument("--go", default="go")
    make.add_argument("--filesystem", required=True)
    inspect = commands.add_parser("inspect")
    inspect.add_argument("identity", type=Path)
    inspect.add_argument("archive", type=Path)
    args = parser.parse_args()
    if args.command == "build":
        build(args)
    else:
        check_archive(args.archive, json.loads(args.identity.read_text(encoding="utf-8")))


if __name__ == "__main__":
    main()
