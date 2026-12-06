#!/usr/bin/env python3
"""Build a link-free package and a reviewable asset pin from a staged runtime."""

import argparse
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import stat
import shutil
import tarfile

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("tool", choices=("praimate-code", "graphify", "rea", "scrapling", "gstack"))
parser.add_argument("stage", type=Path)
parser.add_argument("output", type=Path)
parser.add_argument("--platform", required=True, choices=("linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64", "windows-amd64", "windows-arm64", "linux-amd64-baseline", "darwin-amd64-baseline", "windows-amd64-baseline", "any"))
args = parser.parse_args()
if (args.tool == "gstack") != (args.platform == "any"):
    parser.error("only the gstack source package uses --platform any")
root = Path(__file__).resolve().parents[1]
manifest = json.loads((root / "internal/installer/manifests" / f"{args.tool}.json").read_text())
windows = args.platform.startswith("windows-")

if args.tool in {"praimate-code", "graphify"}:
    base = args.tool if args.tool == "praimate-code" else "praimate-graphify"
    suffix = ".exe" if windows else ""
    variant = "-baseline" if args.platform.endswith("-baseline") else ""
    source = args.stage / f"{base}{variant}{suffix}"
    asset = args.output / f"{base}-{args.platform}{suffix}"
    args.output.mkdir(parents=True, exist_ok=True)
    shutil.copy2(source, asset)
    with asset.open("rb") as file:
        digest = hashlib.file_digest(file, "sha256").hexdigest()
    pin = {
        "name": asset.name,
        "size": asset.stat().st_size,
        "sha256": digest,
        "format": "binary",
        "entry": base + suffix,
    }
    (args.output / f"{args.tool}-{args.platform}.asset.json").write_text(json.dumps({args.platform: pin}, indent=2) + "\n")
    print(f"{digest}  {asset}")
    raise SystemExit(0)
entry = {
    "gstack": "gstack/setup",
    "rea": "node-runtime/node.exe" if windows else "node-runtime/bin/node",
    "scrapling": "python-runtime/python.exe" if windows else "python-runtime/bin/python3.12",
}[args.tool]
stage = args.stage.resolve(strict=True)
if not (stage / entry).is_file() or not (stage / "licenses").is_dir():
    parser.error("stage is missing the runtime entry point or licenses")
name = f"praimate-{args.tool}-{manifest['version']}-{args.platform}.tar.gz"
args.output.mkdir(parents=True, exist_ok=True)
asset = args.output / name
identity = {
    "schema_version": manifest["schema_version"],
    "id": manifest["id"],
    "version": manifest["version"],
    "package_revision": manifest["package_revision"],
    "vendor_commit": manifest["source"]["vendor_commit"],
    "platform": args.platform,
    "entry": entry,
}
with asset.with_suffix(".tmp").open("xb") as file:
    try:
        with gzip.GzipFile(filename="", fileobj=file, mode="wb", compresslevel=3, mtime=0) as compressed:
            with tarfile.open(fileobj=compressed, mode="w") as archive:
                metadata = json.dumps(identity, sort_keys=True).encode()
                header = tarfile.TarInfo("manifest.json")
                header.size = len(metadata)
                archive.addfile(header, io.BytesIO(metadata))
                spellings = {}
                for directory, folders, files in os.walk(stage):
                    excluded = {".git", "__pycache__", ".links", ".bin"}
                    if Path(directory) == stage / "python-runtime" / "share":
                        # The MCP uses no terminal database. CPython's standalone
                        # terminfo includes names that only differ by case.
                        excluded.add("terminfo")
                    folders[:] = sorted(f for f in folders if f not in excluded)
                    for filename in sorted(files):
                        original = Path(directory) / filename
                        relative = original.relative_to(stage).as_posix()
                        if relative == "manifest.json" or filename.endswith(".pyc"):
                            continue
                        for part in (Path(relative), *Path(relative).parents):
                            part_name = part.as_posix()
                            if spellings.setdefault(part_name.casefold(), part_name) != part_name:
                                raise ValueError(f"case-colliding staged path: {relative}")
                        value = original.resolve(strict=True)
                        if not value.is_relative_to(stage) or not value.is_file():
                            raise ValueError(f"unsafe staged file: {relative}")
                        info = tarfile.TarInfo(relative)
                        info.size = value.stat().st_size
                        info.mode = 0o755 if value.stat().st_mode & stat.S_IXUSR else 0o644
                        with value.open("rb") as source:
                            archive.addfile(info, source)
        file.close()
        os.replace(file.name, asset)
    finally:
        if os.path.exists(file.name):
            os.unlink(file.name)
with asset.open("rb") as file:
    digest = hashlib.file_digest(file, "sha256").hexdigest()
pin = {"name": asset.name, "size": asset.stat().st_size, "sha256": digest, "format": "tar.gz", "entry": entry}
(asset.parent / f"{args.tool}-{args.platform}.asset.json").write_text(json.dumps({args.platform: pin}, indent=2) + "\n")
print(f"{digest}  {asset}")
