#!/usr/bin/env bash
# Resolve a deliberately selected upstream release and prepare local refs for review.
set -euo pipefail
cd "$(dirname "$0")/.."
if [ "$#" != 2 ] || ! [[ "$2" =~ ^v?[0-9]+\.[0-9]+\.[0-9]+(\.[0-9]+)?$ ]]; then
  echo "Usage: $0 TOOL VERSION" >&2
  exit 2
fi
tool="$1"
version="${2#v}"
case "$tool" in
  praimate-code) repo=https://github.com/anomalyco/opencode; tag="v$version" ;;
  graphify) repo=https://github.com/Graphify-Labs/graphify; tag="v$version" ;;
  rea) repo=https://github.com/morluto/rea; tag="rea-agents-$version" ;;
  scrapling) repo=https://github.com/D4Vinci/Scrapling; tag="v$version" ;;
  gstack) repo=https://github.com/garrytan/gstack; tag="v$version" ;;
  *) exit 2 ;;
esac
git fetch --depth=1 --no-tags "$repo" "refs/tags/$tag"
upstream="$(git rev-parse 'FETCH_HEAD^{commit}')"
scripts/vendor-tool.sh capture "$tool" "$version" "$upstream"
printf '%s\n' "Candidate prepared. Review the diff, update source pins and lockfiles, build and test before promoting an asset pin."
