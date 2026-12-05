#!/usr/bin/env bash
# Build "praimate-graphify" — a self-contained, zero-dependency
# standalone binary of graphify (graphifyy on PyPI, Apache-2.0), the same
# bundling model as PrAImate Code: ship a known-good build as a release
# asset so our RAG feature keeps working even if the user's PATH
# graphify changes/breaks or they don't have uv/Python.
#
# graphify is a pure-Python tool; we freeze it with PyInstaller into one
# executable that carries its own CPython + deps (incl. the openai
# client for the OpenAI / Local-LLM backends). The binary lands at
# $OUT/praimate-graphify (default: dist/<goos>-<goarch>/).
#
# LICENSE / ATTRIBUTION: graphify is third-party; we redistribute a
# version-pinned build under a praimate- prefix and keep the upstream
# notice next to it. We do NOT modify graphify's behavior.
#
# Requires: uv (>=0.4), ~500MB disk, network. PyInstaller can't
# cross-compile — run on each native host (matches build-praimate-code).
#
# Usage:
#   scripts/build-graphify.sh                  # native target → dist/<triplet>/
#   OUT=/some/dir scripts/build-graphify.sh    # custom output dir

set -euo pipefail
cd "$(dirname "$0")/.."
REPO_ROOT="$(pwd)"

read -r GRAPHIFY_PIN SOURCE_TAG SOURCE_COMMIT < <(python3 -c '
import json
with open("internal/installer/manifests/graphify.json") as f:
    m=json.load(f)
print(m["version"], m["source"]["vendor_tag"], m["source"]["vendor_commit"])
')
GOOS="$(go env GOOS 2>/dev/null || uname -s | tr '[:upper:]' '[:lower:]')"
GOARCH="$(go env GOARCH 2>/dev/null || echo amd64)"
OUT="${OUT:-$REPO_ROOT/dist/$GOOS-$GOARCH}"
# Ensure OUT is absolute before we cd to $WORK
if [[ "$OUT" != /* ]]; then
  OUT="$REPO_ROOT/$OUT"
fi
EXT=""
[ "$GOOS" = "windows" ] && EXT=".exe"

command -v uv >/dev/null 2>&1 || { echo "error: uv not found on PATH (install from https://astral.sh/uv)"; exit 1; }

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
fallback=()
if [ "${PRAIMATE_REQUIRE_VENDOR:-0}" != 1 ]; then fallback=(--bundled-fallback); fi
bash "$REPO_ROOT/scripts/vendor-tool.sh" export graphify "$WORK/source" "${fallback[@]}"
cd "$WORK"

uv venv --python 3.13.9 .venv
# shellcheck disable=SC1091
if [ -f .venv/bin/activate ]; then
  . .venv/bin/activate
elif [ -f .venv/Scripts/activate ]; then
  . .venv/Scripts/activate
fi
# Install verified build dependencies, then the preserved source above.
awk '/^[^#[:space:]]/ { skip = ($0 ~ /^graphifyy==/) } !skip' \
  "$REPO_ROOT/scripts/managed-tools/graphify.lock" > dependencies.lock
uv pip install --require-hashes --only-binary=:all: -r dependencies.lock
uv pip install --no-deps --no-build-isolation ./source

cat > entry.py <<'EOF'
import os
from graphify.__main__ import main

if __name__ == "__main__":
    # PyInstaller pins the seed at interpreter startup. Tell Graphify it
    # already has one so it never restarts this executable as python -m.
    os.environ.setdefault("PYTHONHASHSEED", "0")
    main()
EOF

pyinstaller --onefile --python-option hash_seed=0 --name praimate-graphify \
  --collect-all graphify --collect-submodules graphify \
  --collect-submodules openai \
  entry.py

BUILT="dist/praimate-graphify$EXT"
[ -f "$BUILT" ] || { echo "error: PyInstaller produced no binary at $BUILT"; exit 1; }

# Smoke-test in a clean env (no Python on PATH) before shipping.
if [ "$GOOS" != "windows" ]; then
  env -i PATH=/usr/bin:/bin "$PWD/$BUILT" --version >/dev/null 2>&1 \
    || { echo "error: frozen graphify failed its --version smoke test"; exit 1; }
fi

# Exercise the offline CLI path used for actual indexes. --version alone
# does not exercise Graphify's deterministic restart or frozen grammars.
mkdir smoke
printf 'def praimate_fixture():\n    return "scope"\n' > smoke/source.py
EXE="$PWD/$BUILT"
(cd smoke && env -u PYTHONHASHSEED "$EXE" update . && "$EXE" query "praimate_fixture" --budget 512 > answer.txt)
grep -Fq 'praimate_fixture' smoke/answer.txt

mkdir -p "$OUT"
cp -f "$BUILT" "$OUT/praimate-graphify$EXT"
chmod 755 "$OUT/praimate-graphify$EXT" 2>/dev/null || true
cp source/LICENSE "$OUT/PRAIMATE-GRAPHIFY-LICENSE"
if [ -f source/LICENSE-MIT ]; then cp source/LICENSE-MIT "$OUT/PRAIMATE-GRAPHIFY-LEGACY-LICENSE"; fi
if [ -f source/NOTICE ]; then cp source/NOTICE "$OUT/PRAIMATE-GRAPHIFY-UPSTREAM-NOTICE"; fi
cat > "$OUT/PRAIMATE-GRAPHIFY-NOTICE" <<EOF
praimate-graphify is a version-pinned, self-contained build of graphify
(graphifyy on PyPI), redistributed by PrAImate so its RAG feature has a
known-good fallback independent of the user's Python/uv/PATH.

Pinned version: $GRAPHIFY_PIN
Source: $SOURCE_TAG ($SOURCE_COMMIT)
Built with PyInstaller (carries its own CPython + dependencies).

graphify is the work of its authors; PrAImate ships a frozen build
under a praimate- prefix without modifying its behavior.
EOF

echo
echo "✓ built $OUT/praimate-graphify$EXT"
ls -lh "$OUT/praimate-graphify$EXT"
