#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
repo="$(pwd)"
out="${OUT:-$repo/dist/managed-tools}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
[[ "$(uname -s)-$(uname -m)" == Linux-x86_64 ]] || { echo "Validated Scrapling packaging target: Linux amd64" >&2; exit 1; }

read -r scrapling_version python_version < <(python3 -c '
import json
with open("internal/installer/manifests/scrapling.json") as f:
    m=json.load(f)
print(m["version"], m["runtime"])
')
[ "${TOOL_VERSION:-$scrapling_version}" = "$scrapling_version" ] || { echo "Select a reviewed Scrapling version in the manifest first" >&2; exit 2; }
scripts/vendor-tool.sh export scrapling "$work/source"
mkdir -p "$work/stage/licenses" "$work/stage/wheels"
export UV_PYTHON_INSTALL_DIR="$work/python"
export UV_CACHE_DIR="$work/cache"
uv python install "$python_version"
py="$(uv python find --managed-python "$python_version")"
runtime="$(dirname "$(dirname "$py")")"
cp -a "$runtime" "$work/stage/python-runtime"
cp "$work/source/LICENSE" "$work/stage/licenses/Scrapling-LICENSE"
cp scripts/managed-tools/scrapling.lock "$work/stage/requirements.lock"
cp scripts/managed-tools/scrapling-mcp.py "$work/stage/praimate-mcp.py"
"$py" -I -m pip --isolated --disable-pip-version-check download --only-binary=:all: \
  --require-hashes -r "$work/stage/requirements.lock" -d "$work/stage/wheels"
"$py" -I -m venv "$work/test-venv"
pvenv="$work/test-venv/bin/python"
"$pvenv" -I -m pip --isolated --disable-pip-version-check install --no-index --only-binary=:all: \
  --require-hashes --find-links "$work/stage/wheels" -r "$work/stage/requirements.lock"
"$pvenv" -I - "$work/source" <<'PY'
from pathlib import Path
import scrapling
import sys
source = Path(sys.argv[1], "scrapling")
installed = Path(scrapling.__file__).parent
for expected in source.rglob("*.py"):
    actual = installed / expected.relative_to(source)
    if expected.read_bytes() != actual.read_bytes():
        raise SystemExit(f"Scrapling wheel does not match preserved source: {actual.name}")
PY
PLAYWRIGHT_BROWSERS_PATH="$work/stage/browsers" "$pvenv" -I -m playwright install chromium --only-shell
"$pvenv" -I "$work/stage/praimate-mcp.py" --version | grep -Fx "$scrapling_version"
"$pvenv" -I "$work/stage/praimate-mcp.py" --check
python3 scripts/managed-tools/smoke-mcp.py scrapling "$pvenv" -I "$work/stage/praimate-mcp.py"
python3 scripts/managed-tools/notices.py "$work/stage" wheels
python3 scripts/package-managed-tool.py scrapling "$work/stage" "$out" --platform linux-amd64
