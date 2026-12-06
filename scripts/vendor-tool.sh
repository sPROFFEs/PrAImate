#!/usr/bin/env bash
# Prepare local, immutable vendor refs without switching or editing a worktree.
set -euo pipefail
cd "$(dirname "$0")/.."

usage() {
  echo "Usage: $0 capture TOOL VERSION UPSTREAM_COMMIT [EXISTING_TREE] | export TOOL DIRECTORY [--bundled-fallback]" >&2
  exit 2
}

[ "$#" -ge 3 ] || usage
operation="$1"
tool="$2"
case "$tool" in
  praimate-code) upstream=https://github.com/anomalyco/opencode; legacy=third_party/opencode ;;
  graphify) upstream=https://github.com/Graphify-Labs/graphify; legacy=third_party/graphify ;;
  rea) upstream=https://github.com/morluto/rea; legacy= ;;
  scrapling) upstream=https://github.com/D4Vinci/Scrapling; legacy= ;;
  gstack) upstream=https://github.com/garrytan/gstack; legacy= ;;
  *) usage ;;
esac
branch="refs/heads/vendor/$tool"
case "$operation" in
  capture)
    [ "$#" -le 5 ] && [ "$#" -ge 4 ] || usage
    ver="$3"
    upstream_commit="$4"
    [[ "$ver" =~ ^[0-9]+\.[0-9]+\.[0-9]+(\.[0-9]+)?$ && "$upstream_commit" =~ ^[0-9a-f]{40}$ ]] || usage
    tag="refs/tags/vendor/$tool/v$ver"
    if git show-ref --verify --quiet "$tag"; then
      echo "$tag already exists. Inspect it before changing the version pin." >&2
      exit 1
    fi
    previous="$(git rev-parse --verify -q "$branch" || true)"
    if [ -n "$previous" ]; then
      git log -1 --format='Current vendor head: %h %s' "$previous" >&2
      git log -1 --format=%B "$previous" | grep -Fx "Vendor-Tool: $tool" >/dev/null || {
        echo "Existing $branch has unrecognized provenance" >&2
        exit 1
      }
    fi

    if [ "$#" = 5 ]; then
      # Bootstrap with the exact source already shipped by PrAImate.
      [ -n "$legacy" ] && [ "$5" = "HEAD:$legacy" ] && [ -z "$previous" ] || usage
      git diff --quiet HEAD -- "$legacy" || {
        echo "Commit or preserve local changes to $legacy first" >&2
        exit 1
      }
      tree="$(git rev-parse --verify "$5")"
    else
      if ! git cat-file -e "$upstream_commit^{commit}" 2>/dev/null; then
        git fetch --no-tags --depth=1 "$upstream" "$upstream_commit"
      fi
      scratch="$(mktemp -d)"
      trap 'rm -rf "$scratch"' EXIT
      export GIT_INDEX_FILE="$scratch/index"
      git read-tree "$upstream_commit"
      # Git links require separate upstream checkouts. Preserve their absence in
      # this snapshot. Package builders declare or bundle optional runtimes.
      git ls-files --stage -z | python3 -c '
import sys
entries = sys.stdin.buffer.read().split(b"\0")
for entry in entries:
    if entry.startswith(b"160000 ") or entry.endswith(b"\t.gitmodules"):
        sys.stdout.buffer.write(entry.split(b"\t", 1)[1] + b"\0")
' | git update-index --force-remove -z --stdin
      tree="$(git write-tree)"
    fi
    git cat-file -e "$tree:LICENSE" || {
      echo "Snapshot is missing the upstream license" >&2
      exit 1
    }
    parents=()
    if [ -n "$previous" ]; then parents=(-p "$previous"); fi
    commit="$(git commit-tree "$tree" "${parents[@]}" <<EOF
Vendor $tool $ver

Vendor-Tool: $tool
Upstream: $upstream
Upstream-Commit: $upstream_commit
EOF
)"
    zero=0000000000000000000000000000000000000000
    git update-ref --stdin <<EOF
start
update $branch $commit ${previous:-$zero}
create $tag $commit
prepare
commit
EOF
    printf '%s %s\n' "$tag" "$commit"
    ;;
  export)
    [ "$#" -le 4 ] || usage
    manifest="internal/installer/manifests/$tool.json"
    values="$(python3 - "$manifest" <<'PY'
import json, re, sys
with open(sys.argv[1]) as file:
    source = json.load(file)["source"]
commit = source["vendor_commit"]
ref = source["vendor_tag"]
if not re.fullmatch(r"[a-f0-9]{40}", commit) or not re.fullmatch(r"vendor/[a-z-]+/v[0-9]+\.[0-9]+\.[0-9]+(?:\.[0-9]+)?", ref):
    sys.exit("Invalid vendor source pin")
print(commit, ref, source.get("bootstrap_tree", "-"))
PY
)"
    read -r expected tag tree <<<"$values"
    dest="$3"
    if [ -e "$dest" ]; then
      echo "Refusing to overwrite $dest" >&2
      exit 1
    fi
    ref="refs/tags/$tag"
    if git show-ref --verify --quiet "$ref"; then
      actual="$(git rev-parse "$ref^{commit}")"
    elif [ "${4:-}" = --bundled-fallback ] && [ -n "$legacy" ] &&
      [ "$(git rev-parse HEAD:"$legacy")" = "$tree" ]; then
      echo "→ using retained, pinned source tree $legacy" >&2
      mkdir -p "$dest"
      git archive "$tree" | tar -xf - -C "$dest"
      exit
    else
      git fetch --no-tags origin "$ref"
      actual="$(git rev-parse 'FETCH_HEAD^{commit}')"
    fi
    if [ "$actual" != "$expected" ]; then
      echo "$tag resolved to $actual, expected $expected" >&2
      exit 1
    fi
    mkdir -p "$dest"
    git archive "$expected" | tar -xf - -C "$dest"
    ;;
  *) usage ;;
esac
