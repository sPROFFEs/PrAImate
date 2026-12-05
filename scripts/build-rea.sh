#!/usr/bin/env bash
# Build the supported REA package from the checked upstream publication and local source pin.
set -euo pipefail
cd "$(dirname "$0")/.."
repo="$(pwd)"
out="${OUT:-$repo/dist/managed-tools}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
[[ "$(uname -s)-$(uname -m)" == Linux-x86_64 ]] || { echo "Validated REA packaging target: Linux amd64" >&2; exit 1; }

read -r rea_version node_version integrity < <(python3 -c '
import json
with open("internal/installer/manifests/rea.json") as f:
    m=json.load(f)
print(m["version"], m["runtime"], m["upstream_package_sha512"])
')
[ "${TOOL_VERSION:-$rea_version}" = "$rea_version" ] || { echo "Select a reviewed REA version in the manifest first" >&2; exit 2; }
scripts/vendor-tool.sh export rea "$work/source"
node_name="node-v$node_version-linux-x64.tar.xz"
node_sha="$(awk -v file="$node_name" '$2 == file { print $1 }' scripts/managed-tools/node-runtime.sha256)"
[ -n "$node_sha" ]
archive="$work/$node_name"
curl --fail --silent --show-error --location "https://nodejs.org/dist/v$node_version/$node_name" -o "$archive"
printf '%s  %s\n' "$node_sha" "$archive" | sha256sum -c -
mkdir -p "$work/node" "$work/stage/node-runtime/bin" "$work/stage/licenses"
tar -xf "$archive" --strip-components=1 -C "$work/node"
install -m 755 "$work/node/bin/node" "$work/stage/node-runtime/bin/node"
cp "$work/node/LICENSE" "$work/stage/licenses/Node-LICENSE"
cp "$work/source/LICENSE" "$work/stage/licenses/REA-LICENSE"

tarball="$work/rea-agents-$rea_version.tgz"
curl --fail --silent --show-error --location "https://registry.npmjs.org/rea-agents/-/rea-agents-$rea_version.tgz" -o "$tarball"
python3 - "$tarball" "$integrity" <<'PY'
import base64, hashlib, sys
with open(sys.argv[1], "rb") as file:
    digest = base64.b64encode(hashlib.file_digest(file, "sha512").digest()).decode()
if digest != sys.argv[2]:
    sys.exit("REA npm package failed pinned SHA-512 verification")
PY
tar -xOf "$tarball" package/scripts/rea.mjs | cmp - "$work/source/scripts/rea.mjs"
tar -xOf "$tarball" package/LICENSE | cmp - "$work/source/LICENSE"

# The published shrinkwrap and integrity bind the npm-side dependencies.
PATH="$work/node/bin:$PATH" npm --cache "$work/npm-cache" install --prefix "$work/stage" \
  --omit=dev --ignore-scripts --engine-strict --no-audit --no-fund --save-exact "$tarball"
rm -rf "$work/stage/node_modules/.bin"
cp scripts/managed-tools/rea-mcp.mjs "$work/stage/praimate-mcp.mjs"
"$work/stage/node-runtime/bin/node" "$work/stage/node_modules/rea-agents/scripts/rea.mjs" --version | grep -Fx "$rea_version"
python3 scripts/managed-tools/smoke-mcp.py rea "$work/stage/node-runtime/bin/node" "$work/stage/praimate-mcp.mjs"
python3 scripts/managed-tools/notices.py "$work/stage" npm
python3 scripts/package-managed-tool.py rea "$work/stage" "$out" --platform linux-amd64
