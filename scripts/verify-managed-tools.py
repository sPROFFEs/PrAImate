#!/usr/bin/env python3
"""Verify managed asset files against the hashes embedded in the application."""

import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("tool", choices=("praimate-code", "graphify", "rea", "scrapling", "gstack"))
parser.add_argument("--assets", type=Path)
parser.add_argument("--platform")
parser.add_argument("--require-ref", action="store_true")
parser.add_argument("--release-tag", action="store_true")
parser.add_argument("--published", action="store_true")
args = parser.parse_args()
root = Path(__file__).resolve().parents[1]
manifest = json.loads((root / "internal/installer/manifests" / f"{args.tool}.json").read_text())
source = manifest["source"]
if not re.fullmatch(r"[a-f0-9]{40}", source["vendor_commit"]):
    parser.error("invalid vendor commit")
if args.require_ref:
    found = subprocess.check_output(
        ["git", "rev-parse", f"refs/tags/{source['vendor_tag']}^{{commit}}"], cwd=root, text=True
    ).strip()
    if found != source["vendor_commit"]:
        raise SystemExit(f"Vendor tag {source['vendor_tag']} does not match {source['vendor_commit']}")
if args.release_tag:
    print(manifest["distribution"]["release_tag"])
if args.assets:
    platform = args.platform or ("any" if args.tool == "gstack" else "linux-amd64")
    pin = manifest["platforms"].get(platform)
    if not pin:
        raise SystemExit(f"No approved pin for {args.tool} on {platform}")
    asset = args.assets / pin["name"]
    if not asset.is_file() or asset.stat().st_size != pin["size"]:
        raise SystemExit(f"Wrong size: {asset}")
    with asset.open("rb") as file:
        sha256 = hashlib.file_digest(file, "sha256").hexdigest()
    if sha256 != pin["sha256"]:
        raise SystemExit(f"SHA-256 does not match the compiled-in pin: {asset}")
    print(f"{sha256}  {asset.name}")

if args.published:
    distribution = manifest["distribution"]
    tag = distribution["release_tag"]
    repo = distribution["repository"]
    release = json.loads(subprocess.check_output(
        ["gh", "release", "view", tag, "-R", repo, "--json", "isDraft,assets"],
        text=True,
    ))
    if release["isDraft"]:
        raise SystemExit(f"{tag} is still a draft")
    available = {asset["name"]: asset for asset in release["assets"]}
    checksums = subprocess.check_output(
        ["gh", "release", "download", tag, "-R", repo, "--pattern", "SHA256SUMS", "--output", "-"],
        text=True,
    )
    hashes = {}
    for line in checksums.splitlines():
        digest, name = line.split(maxsplit=1)
        hashes[name.strip().removeprefix("./")] = digest
    for platform, expected in manifest["platforms"].items():
        name = expected["name"]
        found = available.get(name, {})
        if found.get("size") != expected["size"] or hashes.get(name) != expected["sha256"]:
            raise SystemExit(f"{tag} does not publish the pinned {platform} asset {name}")
        digest = found.get("digest")
        if digest and digest != "sha256:" + expected["sha256"]:
            raise SystemExit(f"GitHub's asset digest for {name} differs from its pin")
    print(f"{tag}: {len(manifest['platforms'])} published {args.tool} asset pins verified")
