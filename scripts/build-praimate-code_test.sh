#!/usr/bin/env bash

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TEST_TMP="$(mktemp -d)"
trap 'rm -rf "$TEST_TMP"' EXIT
mkdir -p "$TEST_TMP/bin"

cat > "$TEST_TMP/bin/bun" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

case "$1" in
  --version)
    if [ "${PRAIMATE_TEST_CRLF:-0}" = 1 ]; then
      printf '%s\r\n' "$PRAIMATE_TEST_BUN_VERSION"
    else
      printf '%s\n' "$PRAIMATE_TEST_BUN_VERSION"
    fi
    ;;
  install)
    if [ -n "${PRAIMATE_TEST_WORKSPACE_RECORD:-}" ]; then
      printf '%s\n' "$PWD" > "$PRAIMATE_TEST_WORKSPACE_RECORD"
    fi
    for asset in apple-touch-icon-v3.png favicon-v3.ico site.webmanifest social-share.png; do
      test -f "packages/app/public/$asset"
      test ! -L "packages/app/public/$asset"
    done
    ;;
  run)
    test "$BUN_COMPILE_RELEASE" = "bun-v$PRAIMATE_TEST_BUN_VERSION"
    if [ "${PRAIMATE_TEST_CRLF:-0}" = 1 ]; then
      test "$PRAIMATE_BUILD_PYTHON" = "$(python3 -c 'import sys; print(sys.executable)')"
      grep -Fq 'await $`${python} -m zipfile -e ${archive} ${cache}`' script/build.ts
    fi
    grep -q 'praimate:host-tls' src/server-process.ts
    grep -Fq '<text selectable={false}>' ../tui/src/routes/home.tsx
    target="$OPENCODE_TARGET"
    ext=''
    case "$target" in windows-*) ext='.exe' ;; esac
    mkdir -p "dist/cli-$target/bin"
    printf '%s\n' "$target" > "dist/cli-$target/bin/opencode$ext"
    chmod +x "dist/cli-$target/bin/opencode$ext"
    mkdir -p dist/cli-linux-x64-baseline-musl/bin
    printf '%s\n' 'wrong-musl-ABI' > dist/cli-linux-x64-baseline-musl/bin/opencode
    ;;
  */praimate-code-tls.mjs|*/praimate-code-runtime.mjs)
    exec node "$@"
    ;;
esac
EOF
chmod +x "$TEST_TMP/bin/bun"

cat > "$TEST_TMP/bin/df" <<'EOF'
#!/usr/bin/env bash
printf 'Filesystem 1024-blocks Used Available Capacity Mounted on\n'
printf 'testfs 20971520 0 20971520 0%% /tmp\n'
EOF
chmod +x "$TEST_TMP/bin/df"

export PRAIMATE_TEST_BUN_VERSION
PRAIMATE_TEST_BUN_VERSION="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["runtime"])' "$REPO_ROOT/internal/installer/manifests/praimate-code.json")"

PATH="$TEST_TMP/bin:$PATH" XDG_CONFIG_HOME="$TEST_TMP/config" OUT="$TEST_TMP/out" \
  bash "$REPO_ROOT/scripts/build-praimate-code.sh" >/dev/null

test -x "$TEST_TMP/out/praimate-code"
echo "praimate-code public assets: ok"

# Bun 1.4's standard x64 binary is also the compatible baseline asset.
PATH="$TEST_TMP/bin:$PATH" PRAIMATE_CODE_TARGET=linux-amd64 XDG_CONFIG_HOME="$TEST_TMP/config" OUT="$TEST_TMP/baseline-out" BASELINE=both \
  bash "$REPO_ROOT/scripts/build-praimate-code.sh" >/dev/null
test "$(cat "$TEST_TMP/baseline-out/praimate-code")" = 'linux-x64'
cmp "$TEST_TMP/baseline-out/praimate-code" "$TEST_TMP/baseline-out/praimate-code-baseline"
echo "praimate-code baseline ABI selection: ok"

cat > "$TEST_TMP/bin/go" <<'EOF'
#!/usr/bin/env bash
case "$*" in
  'env GOOS') printf 'windows\n' ;;
  'env GOARCH') printf 'amd64\n' ;;
  *) exit 1 ;;
esac
EOF
cat > "$TEST_TMP/bin/cygpath" <<'EOF'
#!/usr/bin/env bash
test "$1" = -u
printf '%s\n' "$2"
EOF
chmod +x "$TEST_TMP/bin/go" "$TEST_TMP/bin/cygpath"
mkdir -p "$TEST_TMP/runner"
PATH="$TEST_TMP/bin:$PATH" RUNNER_TEMP="$TEST_TMP/runner" PRAIMATE_TEST_CRLF=1 \
  PRAIMATE_TEST_WORKSPACE_RECORD="$TEST_TMP/workspace" \
  PRAIMATE_BUILD_DIR='' XDG_CONFIG_HOME="$TEST_TMP/long-windows-user-config-directory" OUT="$TEST_TMP/windows-out" \
  bash "$REPO_ROOT/scripts/build-praimate-code.sh" >/dev/null
test -x "$TEST_TMP/windows-out/praimate-code.exe"
test "$(cat "$TEST_TMP/windows-out/praimate-code.exe")" = 'windows-x64'
workspace="$(cat "$TEST_TMP/workspace")"
case "$workspace" in
  "$TEST_TMP/runner/"*) ;;
  *) echo "Windows CI build used the long user profile instead of runner temp: $workspace" >&2; exit 1 ;;
esac
test "${#workspace}" -lt "$((${#TEST_TMP} + 30))"
echo "praimate-code Windows build path: ok"
