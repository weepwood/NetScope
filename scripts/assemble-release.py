#!/usr/bin/env python3
"""Join the independently verified Windows and macOS packages in a new directory."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import shutil

ROOT = Path(__file__).resolve().parents[1]


def checked_files(folder, expected, manifest):
    names = {p.name for p in folder.iterdir()}
    if names != expected | {manifest}:
        raise ValueError(f"unexpected contents of {folder.name}: {names}")
    lines = (folder / manifest).read_text(encoding="utf-8").splitlines()
    if len(lines) != len(expected):
        raise ValueError("incorrect checksum count")
    for name in sorted(expected):
        source = folder / name
        if source.is_symlink() or not source.is_file() or source.stat().st_size < 1024**2:
            raise ValueError(f"invalid installer: {name}")
        with source.open("rb") as f:
            digest = hashlib.file_digest(f, "sha256").hexdigest()
        entry = f"{digest}  {name}"
        if entry not in lines:
            raise ValueError(f"checksum mismatch: {name}")
        yield source, entry


def assemble(mac, windows, output):
    version = json.loads((ROOT / "mygo.json").read_text())["version"]
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
        raise ValueError("invalid version")
    mac_files = {f"NetScope-{version}-macOS-{kind}" for kind in (
        "arm64.dmg", "universal.dmg", "universal.zip",
    )}
    win_files = {f"netscope-setup-{version}-amd64.exe"}
    verified = list(checked_files(mac, mac_files, "SHA256SUMS.txt"))
    verified.extend(checked_files(windows, win_files, "windows.sha256"))
    output.mkdir()
    with (output / "SHA256SUMS.txt").open("x", encoding="utf-8", newline="\n") as manifest:
        for path, entry in verified:
            print(entry, file=manifest)
            shutil.copyfile(path, output / path.name)
    print(f"Validated four v{version} packages from both native builds.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mac", type=Path)
    parser.add_argument("windows", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    assemble(args.mac, args.windows, args.output)
