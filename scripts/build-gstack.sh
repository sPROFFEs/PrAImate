#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

out="${OUT:-$PWD/dist/managed-tools}"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
scripts/vendor-tool.sh export gstack "$stage/gstack"

# The upstream legacy alias is a directory symlink. Carry an ordinary copy
# so the same verified archive can be unpacked on Windows and POSIX systems.
if [ -L "$stage/gstack/connect-chrome" ]; then
  target="$(readlink "$stage/gstack/connect-chrome")"
  test "$target" = open-gstack-browser
  unlink "$stage/gstack/connect-chrome"
  cp -R "$stage/gstack/$target" "$stage/gstack/connect-chrome"
fi
test -z "$(find "$stage/gstack" -type l -print)"
python3 - "$stage/gstack/VERSION" <<'PY'
import json, sys
from pathlib import Path
manifest = json.loads(Path('internal/installer/manifests/gstack.json').read_text())
assert Path(sys.argv[1]).read_text().strip() == manifest['version']
PY
bash -n "$stage/gstack/setup"
mkdir "$stage/licenses"
cp "$stage/gstack/LICENSE" "$stage/licenses/gstack-MIT.txt"
python3 scripts/package-managed-tool.py gstack "$stage" "$out" --platform any
