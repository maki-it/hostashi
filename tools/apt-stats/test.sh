#!/bin/bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Tests apt-stats.sh with a fixed log: two days, a rotated and a gzipped
# file, repeated and failed requests, other paths and methods.
#
#   tools/apt-stats/test.sh
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
fail() { echo "FAIL: $*" >&2; exit 1; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/logs"

deb='Debian APT-HTTP/1.3 (3.0.3)'
ubu='Debian APT-HTTP/1.3 (3.1.11) non-interactive'
log() { printf '%s - - [%s +0100] "%s HTTP/1.1" %s 123 "-" "%s"\n' "$@"; }

{
  # Day 1, three servers (one twice, one with a 304, one IPv6).
  log 192.0.2.1 "03/Dec/2026:06:00:00" "GET /apt/dists/stable/InRelease" 200 "$deb"
  log 192.0.2.1 "03/Dec/2026:18:00:00" "GET /apt/dists/stable/InRelease" 304 "$deb"
  log 192.0.2.2 "03/Dec/2026:07:00:00" "GET /apt/dists/stable/InRelease" 304 "$ubu"
  log 2001:db8::1 "03/Dec/2026:08:00:00" "GET /apt/dists/stable/InRelease" 200 "$deb"
  # Not counted: an error, a HEAD, another suite, a query that is not a server.
  log 192.0.2.9 "03/Dec/2026:09:00:00" "GET /apt/dists/stable/InRelease" 404 "$deb"
  log 192.0.2.8 "03/Dec/2026:09:00:00" "HEAD /apt/dists/stable/InRelease" 200 "curl/8.0"
  log 192.0.2.7 "03/Dec/2026:09:00:00" "GET /apt/dists/runtimes/InRelease" 200 "$deb"
  log 192.0.2.6 "03/Dec/2026:09:00:00" "GET /apt/dists/stable/Release" 200 "$deb"
  # Hostashi's CI.
  log 203.0.113.9 "03/Dec/2026:09:00:00" "GET /apt/dists/stable/InRelease" 200 "Debian APT-HTTP/1.3 (3.0.4) hostashi-ci"
  log 203.0.113.9 "03/Dec/2026:09:00:01" "GET /install.sh" 200 "curl/8.14.1 hostashi-ci"
  log 203.0.113.9 "03/Dec/2026:09:00:02" "GET /apt/pool/main/h/hostashi/hostashi_1.25.0_amd64.deb" 302 "Debian APT-HTTP/1.3 (3.0.4) hostashi-ci"
} | gzip >"$work/logs/access.log.2.gz"

{
  # Day 1 again: the rotated file overlaps midnight.
  log 192.0.2.3 "03/Dec/2026:23:59:00" "GET /apt/dists/stable/InRelease?x=1" 200 "curl/8.0"
  log 192.0.2.3 "03/Dec/2026:23:59:30" "GET /install.sh" 200 "curl/8.0"
  log 192.0.2.3 "03/Dec/2026:23:59:40" "GET /apt/pool/main/h/hostashi/hostashi_1.25.0_amd64.deb" 302 "$deb"
  log 192.0.2.1 "03/Dec/2026:23:59:50" "GET /apt/pool/main/h/hostashi/hostashi_1.24.0_arm64.deb" 302 "$deb"
  log 192.0.2.4 "03/Dec/2026:23:59:55" "GET /apt/pool/main/h/hostashi/hostashi_1.25.0_arm64.deb" 302 "$ubu"
  log 192.0.2.4 "03/Dec/2026:23:59:56" "GET /apt/pool/main/h/hostashi-runtimes/hostashi-runtimes_1_all.deb" 200 "$ubu"
  log 192.0.2.4 "03/Dec/2026:23:59:57" "GET /install.sh" 404 "curl/8.0"
  # Day 2.
  log 192.0.2.1 "04/Dec/2026:06:00:00" "GET /apt/dists/stable/InRelease" 304 "$deb"
} >"$work/logs/access.log.1"
{
  log 192.0.2.2 "04/Dec/2026:07:00:00" "GET /apt/dists/stable/InRelease" 200 "$ubu"
  # Day 3 so far.
  log 192.0.2.5 "05/Dec/2026:06:00:00" "GET /apt/dists/stable/InRelease" 200 "$deb"
  log 192.0.2.5 "05/Dec/2026:06:00:10" "GET /apt/pool/main/h/hostashi/hostashi_1.25.0_amd64.deb" 302 "$deb"
} >"$work/logs/access.log"

csv=$work/out/stats.csv
mkdir "$work/out"
"$here/apt-stats.sh" "$work/logs" "$csv" 2026-12-03 2026-12-05 >/dev/null
"$here/apt-stats.sh" "$work/logs" "$csv" 2026-12-04 2026-12-05 >/dev/null
# The same day again changes nothing.
"$here/apt-stats.sh" "$work/logs" "$csv" 2026-12-04 2026-12-05 >/dev/null

want='day,servers,installs,debs,apt
2026-12-03,4,1,1.24.0=1 1.25.0=2,3.0.3=2 3.1.11=1 other=1
2026-12-04,2,0,,3.0.3=1 3.1.11=1'
got=$(cat "$csv")
[ "$got" = "$want" ] || fail "unexpected CSV:
$got
want:
$want"
if grep -E '192\.0\.2|2001:db8' "$csv" >/dev/null; then fail "an address in the CSV"; fi

# The JSON next to the CSV, with a line that does not belong there.
json=$work/out/stats.json
echo 'x,"<b>",1,a=b,' >>"$csv"
"$here/apt-stats.sh" "$work/logs" "$csv" 2026-12-04 2026-12-05 >/dev/null
got=$(sed 1d "$json")
want='  {"day": "2026-12-03", "servers": 4, "installs": 1, "debs": {"1.24.0": 1, "1.25.0": 2}, "apt": {"3.0.3": 2, "3.1.11": 1, "other": 1}},
  {"day": "2026-12-04", "servers": 2, "installs": 0, "debs": {}, "apt": {"3.0.3": 1, "3.1.11": 1}}
],
"today": {"day": "2026-12-05", "servers": 1, "installs": 0, "debs": {"1.25.0": 1}, "apt": {"3.0.3": 1}}}'
[ "$got" = "$want" ] || fail "unexpected JSON:
$got
want:
$want"
head -1 "$json" | grep -E '^\{"generated": "[0-9]{4}-[0-9]{2}-[0-9]{2}T[^"]+", "days": \[$' >/dev/null || fail "unexpected JSON head: $(head -1 "$json")"
if command -v python3 >/dev/null; then python3 -I -c 'import json,sys; json.load(open(sys.argv[1]))' "$json" || fail "JSON does not parse"; fi
[ "$(stat -c %a "$json")" = 644 ] || fail "JSON mode $(stat -c %a "$json")"
# A TODAY that is already in the CSV is not counted again.
"$here/apt-stats.sh" "$work/logs" "$csv" 2026-12-04 2026-12-04 >/dev/null
if grep '"today"' "$json" >/dev/null; then fail "today although the day is in the CSV"; fi
"$here/apt-stats.sh" "$work/logs" "$csv" 2026-12-04 2026-12-05 >/dev/null
leftover=("$work"/out/stats.json.*)
[ ! -e "${leftover[0]}" ] || fail "temporary file left: ${leftover[*]}"

# Publishing copies it into a new directory below the target.
"$here/apt-stats-publish.sh" "$json" "$work/site/stats/data" >/dev/null
cmp -s "$json" "$work/site/stats/data/stats.json" || fail "published JSON differs"
[ "$(stat -c %a "$work/site/stats/data/stats.json")" = 644 ] || fail "published JSON mode"
if "$here/apt-stats-publish.sh" "$work/nope.json" "$work/site/stats/data" >/dev/null 2>&1; then fail "published a missing file"; fi
leftover=("$work"/site/stats/data/.stats.json.*)
[ ! -e "${leftover[0]}" ] || fail "temporary file left in the site"

# Bad input.
if "$here/apt-stats.sh" "$work/logs" "$csv" 3.12.2026 >/dev/null 2>&1; then fail "accepted a bad day"; fi
if "$here/apt-stats.sh" "$work/logs" "$csv" 2026-12-04 today >/dev/null 2>&1; then fail "accepted a bad today"; fi
if "$here/apt-stats.sh" "$work/nope" "$csv" 2026-12-03 >/dev/null 2>&1; then fail "accepted a missing directory"; fi
mkdir "$work/empty"
if "$here/apt-stats.sh" "$work/empty" "$csv" 2026-12-03 >/dev/null 2>&1; then fail "accepted a directory without logs"; fi

echo "OK: apt-stats"
