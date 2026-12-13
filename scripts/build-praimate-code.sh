#!/usr/bin/env bash
# Build "PrAImate Code" — our version-pinned, rebranded build of
# OpenCode (https://github.com/sst/opencode, MIT). Produces a single
# self-contained executable (Bun runtime + web UI + agent all baked in)
# named `praimate-code`, dropped into the directory given by $OUT
# (default: dist/<goos>-<goarch>/).
#
# LICENSE / ATTRIBUTION (important): OpenCode is MIT licensed, which
# permits forking, modifying and redistributing — INCLUDING under a
# different product name — provided the original copyright notice is
# retained. This script therefore copies OpenCode's LICENSE next to the
# binary and writes a NOTICE recording the upstream source + commit.
# Do NOT remove those. We rebrand the product NAME, not the attribution.
#
# Requires: the Bun version in the manifest, available scratch space, and build dependencies.
# The compiler uses a pinned PrAImate vendor snapshot. Bun resolves
# dependencies using the snapshot's lockfile.
#
# Usage:
#   scripts/build-praimate-code.sh                 # native target → dist/<triplet>/
#   OUT=/some/dir scripts/build-praimate-code.sh    # custom output dir
#   OPENCODE_SRC=/path/to/opencode scripts/build-praimate-code.sh  # source override
#   PRAIMATE_CODE_TARGET=windows-amd64 scripts/build-praimate-code.sh
#   BASELINE=1 scripts/build-praimate-code.sh       # no-AVX2 build → praimate-code-baseline
#   BASELINE=both scripts/build-praimate-code.sh    # both x64 binaries
#
# Bun 1.4 builds all x64 release binaries for baseline CPUs. Keep the
# `-baseline` name for existing installers on x64 hosts without AVX2.

set -euo pipefail
cd "$(dirname "$0")/.."
REPO_ROOT="$(pwd)"

if [ -n "${OPENCODE_REF:-}" ]; then
  echo "Use scripts/update-praimate-code.sh to prepare an explicit vendor snapshot" >&2
  exit 2
fi
read -r upstream source_tag source_commit runtime_version bun_version < <(python3 -c '
import json
with open("internal/installer/manifests/praimate-code.json") as f:
    m=json.load(f)
s=m["source"]
print(s["upstream"], s["vendor_tag"], s["vendor_commit"], m["runtime_version"], m["runtime"])
' | tr -d '\r')
export OPENCODE_VERSION="${OPENCODE_VERSION:-$runtime_version}"
export OPENCODE_CHANNEL="${OPENCODE_CHANNEL:-latest}"

NATIVE_GOOS="$(go env GOOS 2>/dev/null || uname -s | tr '[:upper:]' '[:lower:]')"
NATIVE_GOARCH="$(go env GOARCH 2>/dev/null || echo amd64)"
TARGET="${PRAIMATE_CODE_TARGET:-$NATIVE_GOOS-$NATIVE_GOARCH}"
GOOS="${TARGET%-*}"
GOARCH="${TARGET#*-}"
case "$GOOS-$GOARCH" in
  linux-amd64|linux-arm64|windows-amd64|windows-arm64|darwin-arm64|darwin-amd64) ;;
  *) echo "error: unsupported PRAIMATE_CODE_TARGET: $TARGET" >&2; exit 2 ;;
esac
OUT="${OUT:-$REPO_ROOT/dist/$GOOS-$GOARCH}"
EXT=""
[ "$GOOS" = "windows" ] && EXT=".exe"

command -v bun >/dev/null 2>&1 || { echo "error: bun not found on PATH (install from https://bun.sh)"; exit 1; }
if [ "$(bun --version | tr -d '\r')" != "$bun_version" ]; then
  echo "error: PrAImate Code $runtime_version requires Bun $bun_version" >&2
  exit 1
fi

# Exercise the actual Bun transport on the Linux release host, where OpenSSL
# is available for ephemeral CA fixtures. Other targets use the same helper.
if [ "$NATIVE_GOOS" = "linux" ]; then
  bun test scripts/praimate-code/host-tls.test.mjs
fi

resolve_work_parent() {
  if [ -n "${PRAIMATE_BUILD_DIR:-}" ]; then
    printf '%s\n' "$PRAIMATE_BUILD_DIR"
    return
  fi
  # MSBuild's native dependency builds still have a 260-character path limit.
  # GitHub's short runner temp avoids nesting them below the Windows profile.
  if [ "$NATIVE_GOOS" = "windows" ] && [ -n "${RUNNER_TEMP:-}" ]; then
    cygpath -u "$RUNNER_TEMP/p"
    return
  fi
  printf '%s\n' "${XDG_CONFIG_HOME:-$HOME/.config}/praimate/build"
}

require_work_space() {
  local dir="$1"
  local min_kib=$((4 * 1024 * 1024))
  local avail_kib
  avail_kib="$(df -Pk "$dir" | awk 'NR==2 {print $4}')"
  if [ -n "$avail_kib" ] && [ "$avail_kib" -lt "$min_kib" ]; then
    echo "error: not enough free space for PrAImate Code build under $dir" >&2
    echo "       available: $((avail_kib / 1024)) MiB; required: $((min_kib / 1024)) MiB" >&2
    echo "       set PRAIMATE_BUILD_DIR=/path/on/a/larger/disk and retry" >&2
    exit 1
  fi
}

WORK_PARENT="$(resolve_work_parent)"
mkdir -p "$WORK_PARENT"
require_work_space "$WORK_PARENT"
WORK_PATTERN="praimate-code-XXXXXX"
SRC_NAME="opencode"
if [ "$NATIVE_GOOS" = "windows" ]; then
  WORK_PATTERN="p-XXXXXX"
  SRC_NAME="s"
fi
WORK="$(mktemp -d "$WORK_PARENT/$WORK_PATTERN")"
trap 'rm -rf "$WORK"' EXIT
SRC="$WORK/$SRC_NAME"
mkdir -p "$WORK/tmp"
export TMPDIR="$WORK/tmp"
echo "→ scratch dir: $WORK"

# bun install mutates the tree, so always build from a scratch copy —
# never touch the committed vendored source in place.
if [ -n "${OPENCODE_SRC:-}" ]; then
  echo "→ using explicit developer source tree: $OPENCODE_SRC"
  cp -a "$OPENCODE_SRC" "$SRC"
  find "$SRC" -name node_modules -type d -prune -exec rm -rf {} +
else
  fallback=()
  if [ "${PRAIMATE_REQUIRE_VENDOR:-0}" != 1 ]; then fallback=(--bundled-fallback); fi
  bash "$REPO_ROOT/scripts/vendor-tool.sh" export praimate-code "$SRC" "${fallback[@]}"
fi
git init -q "$SRC"

# The vendored app/public directory is expected to contain copies of the
# shared UI favicon and social-preview assets. Some archive tools preserve
# their contents as malformed symlinks, which makes Vite fail while copying
# its public directory. Restore them in the disposable build copy from the
# canonical assets already vendored alongside the app.
restore_app_public_assets() {
  local public="$SRC/packages/app/public"
  local favicon="$SRC/packages/ui/src/assets/favicon"
  local images="$SRC/packages/ui/src/assets/images"
  local asset

  for asset in \
    apple-touch-icon-v3.png apple-touch-icon.png \
    favicon-96x96-v3.png favicon-96x96.png \
    favicon-v3.ico favicon-v3.svg favicon.ico favicon.svg \
    site.webmanifest web-app-manifest-192x192.png web-app-manifest-512x512.png
  do
    if [ -L "$public/$asset" ]; then unlink "$public/$asset"; fi
    if [ ! -f "$public/$asset" ]; then
      install -m 0644 "$favicon/$asset" "$public/$asset"
    fi
  done
  for asset in social-share.png social-share-zen.png; do
    if [ -L "$public/$asset" ]; then unlink "$public/$asset"; fi
    if [ ! -f "$public/$asset" ]; then
      install -m 0644 "$images/$asset" "$public/$asset"
    fi
  done
}

restore_app_public_assets

echo "→ bun install (this is the heavy step)"
( cd "$SRC" && bun install --frozen-lockfile )

# --- Rebrand pass (name-level, functionally safe) ----------------------
# We rename the produced binary and replace the most visible product
# name in the CLI package's user-facing strings. We deliberately do NOT
# rewrite internal identifiers, package names, config-dir paths, or the
# server's API contracts — a blind global rename would break the build
# and the agent. Deeper cosmetic rebranding is incremental follow-up.
echo "→ applying name-level rebrand"
bash "$REPO_ROOT/scripts/praimate-code-rebrand.sh" "$SRC"

# Runtime and TLS support are required patches, separate from cosmetic rebranding.
# Fail if upstream changed the transport rather than shipping ignored consent.
bun "$REPO_ROOT/scripts/praimate-code-runtime.mjs" "$SRC"
bun "$REPO_ROOT/scripts/praimate-code-tls.mjs" "$SRC"

BASELINE="${BASELINE:-0}"
BUN_ARCH="$GOARCH"
[ "$GOARCH" = amd64 ] && BUN_ARCH=x64
COMPILE_TARGET="$GOOS-$BUN_ARCH"
case "$BASELINE:$GOARCH" in
  0:*|both:amd64) OUTNAME="praimate-code$EXT" ;;
  1:amd64) OUTNAME="praimate-code-baseline$EXT" ;;
  *) echo "error: BASELINE must be 0, or 1 or both on amd64" >&2; exit 2 ;;
esac

echo "→ building standalone binary ($COMPILE_TARGET)"
if [ "$NATIVE_GOOS" = "windows" ]; then
  # Resolve the same Python used above for the manifest, rather than asking
  # Bun's Windows shell to resolve Git Bash aliases or shims.
  PRAIMATE_BUILD_PYTHON="$(python3 -c 'import sys; print(sys.executable)' | tr -d '\r')"
  export PRAIMATE_BUILD_PYTHON
fi
# The upstream builder verifies the versioned Bun runtime's archive hash.
( cd "$SRC/packages/cli" && BUN_COMPILE_RELEASE="bun-v$bun_version" OPENCODE_TARGET="$COMPILE_TARGET" bun run build --skip-install )
BUILT="$SRC/packages/cli/dist/cli-$COMPILE_TARGET/bin/opencode$EXT"
if [ ! -f "$BUILT" ]; then
  echo "error: expected compiled CLI is missing: $BUILT" >&2
  exit 1
fi

# Verify a real completion against an isolated fixture on native builds.
bun "$REPO_ROOT/scripts/praimate-code/smoke.mjs" "$BUILT" "$TARGET"
mkdir -p "$OUT"
install -m 0755 "$BUILT" "$OUT/$OUTNAME"
echo "✓ built $OUT/$OUTNAME"
if [ "$BASELINE" = both ]; then
  install -m 0755 "$BUILT" "$OUT/praimate-code-baseline$EXT"
  echo "✓ created $OUT/praimate-code-baseline$EXT"
fi

cp "$SRC/LICENSE" "$OUT/PRAIMATE-CODE-LICENSE"
cat > "$OUT/PRAIMATE-CODE-NOTICE" <<EOF
PrAImate Code is a rebranded build of OpenCode.

Upstream:  $upstream
Source:    ${OPENCODE_SRC:-$source_tag ($source_commit)}
License:   MIT (see PRAIMATE-CODE-LICENSE)

OpenCode is the work of its authors; PrAImate ships a version-pinned
build under a different product name as permitted by the MIT license.
The original copyright notice is retained in PRAIMATE-CODE-LICENSE.
EOF
