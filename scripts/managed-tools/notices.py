#!/usr/bin/env python3
"""Record distributed dependency identities and gather available license texts."""

from email import message_from_bytes
import json
from pathlib import Path
import sys
import zipfile

directory, kind = sys.argv[1:]
stage = Path(directory)
licenses = stage / "licenses"
inventory = {}
if kind == "wheels":
    for wheel in sorted((stage / "wheels").glob("*.whl")):
        with zipfile.ZipFile(wheel) as archive:
            for filename in archive.namelist():
                if filename.endswith(".dist-info/METADATA"):
                    name = message_from_bytes(archive.read(filename))
                    inventory[name["Name"]] = {"version": name["Version"], "license": name["License-Expression"] or name["License"]}
                elif ".dist-info/licenses/" in filename:
                    rel = Path(filename)
                    dest = licenses / (rel.parts[0] + "-" + rel.name)
                    dest.write_bytes(archive.read(filename))
else:
    for package in sorted((stage / "node_modules").rglob("package.json")):
        if package.is_symlink() or package.parent.name in {".cache", ".bin"}:
            continue
        data = json.loads(package.read_text())
        if not (data.get("name") and data.get("version")):
            continue
        key = f"{data['name']}@{data['version']}"
        inventory[key] = {"license": data.get("license")}
        for notice in package.parent.iterdir():
            if notice.is_file() and notice.name.upper().startswith(("LICENSE", "NOTICE", "COPYING")):
                dest = licenses / (key.replace("/", "-") + "-" + notice.name)
                dest.write_bytes(notice.read_bytes())
(licenses / "dependency-inventory.json").write_text(json.dumps(inventory, indent=2, sort_keys=True) + "\n")
