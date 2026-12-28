#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Tests docker-pull.sh with a fake docker that fails a set number of times.
#
#   packaging/test/docker-pull-test.sh
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT

fail() { echo "FAIL: $*" >&2; cat "$T/out" >&2 || true; exit 1; }

mkdir "$T/bin"
cat >"$T/bin/docker" <<'EOF'
#!/usr/bin/env bash
# Knows the image "local:1"; every pull fails while $T/failures is above 0.
case "$1" in
  image) [ "$3" = local:1 ] ;;
  pull)
    echo "${*: -1}" >>"$T/pulls"
    left=$(cat "$T/failures")
    [ "$left" -gt 0 ] || exit 0
    echo $((left - 1)) >"$T/failures"
    echo "unexpected status from GET request: 502 Bad Gateway" >&2
    exit 1
    ;;
  *) echo "unexpected: docker $*" >&2; exit 64 ;;
esac
EOF
chmod +x "$T/bin/docker"
export T PATH="$T/bin:$PATH" HOSTASHI_TEST_PULL_WAIT=0

# run FAILURES IMAGE... sets rc and the number of pulls.
run() {
  echo "$1" >"$T/failures"
  : >"$T/pulls"
  shift
  rc=0
  "$here/docker-pull.sh" "$@" >"$T/out" 2>&1 || rc=$?
  pulls=$(wc -l <"$T/pulls")
}

run 0 a:1 b:1
[ "$rc" = 0 ] && [ "$pulls" = 2 ] || fail "two images: exit $rc, $pulls pulls"

run 0 local:1
[ "$rc" = 0 ] && [ "$pulls" = 0 ] || fail "local image: exit $rc, $pulls pulls"

run 2 a:1
[ "$rc" = 0 ] && [ "$pulls" = 3 ] || fail "two failures: exit $rc, $pulls pulls"
grep '502 Bad Gateway' "$T/out" >/dev/null || fail "the registry's error is not shown"

run 99 a:1 b:1
[ "$rc" = 1 ] && [ "$pulls" = 5 ] || fail "registry down: exit $rc, $pulls pulls"
grep 'a:1: giving up after 5 tries' "$T/out" >/dev/null || fail "no message on giving up"

run 0
[ "$rc" = 2 ] || fail "no image: exit $rc"

echo "docker-pull: all checks passed"
