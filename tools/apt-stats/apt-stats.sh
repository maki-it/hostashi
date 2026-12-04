#!/bin/bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Counts Hostashi installations from the access log of get.hostashi.com
# (ADR-0091) and appends one line per day to a CSV file. Runs once a day as
# root on the maintainer's server (apt-stats.timer), because the site logs
# are root:root 0750 (ADR-0053).
#
#   apt-stats.sh LOG_DIR CSV_FILE [DAY]
#
# LOG_DIR is the site's nginx log directory (/var/log/nginx/sites/<user>);
# every access.log* in it is read, gzip or not, and only lines of DAY count.
# DAY is YYYY-MM-DD in the server's time zone, default yesterday. A day that
# is already in the CSV is not added again.
#
# Columns, all counts, never an address:
#   day        the day
#   servers    distinct client addresses with a GET of
#              /apt/dists/stable/InRelease answered 200 or 304: every
#              Hostashi server runs apt update once a day
#   installs   GETs of /install.sh answered 200
#   debs       redirects of hostashi packages per version, "1.25.0=3 1.24.0=1"
#   apt        the servers per apt version of the User-Agent, "3.0.3=5"
#
# Expects nginx's combined format, optionally followed by more fields
# (hostashi_realip adds proxy=...).
set -euo pipefail

LOG_DIR=${1:?usage: apt-stats.sh LOG_DIR CSV_FILE [DAY]}
CSV=${2:?usage: apt-stats.sh LOG_DIR CSV_FILE [DAY]}
DAY=${3:-$(date -d yesterday +%F)}

[[ "$DAY" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || { echo "apt-stats: DAY must be YYYY-MM-DD" >&2; exit 64; }
[ -d "$LOG_DIR" ] || { echo "apt-stats: no directory $LOG_DIR" >&2; exit 66; }
# nginx writes $time_local as 04/Dec/2026:23:51:08 +0100.
stamp=$(LC_ALL=C date -d "$DAY" +%d/%b/%Y)

shopt -s nullglob
logs=("$LOG_DIR"/access.log*)
[ ${#logs[@]} -gt 0 ] || { echo "apt-stats: no access.log in $LOG_DIR" >&2; exit 66; }

if [ -f "$CSV" ] && cut -d, -f1 "$CSV" | grep -x "$DAY" >/dev/null; then
  echo "apt-stats: $DAY is already in $CSV"
  exit 0
fi

line=$(zcat -f -- "${logs[@]}" | LC_ALL=C awk -v stamp="[$stamp:" -v day="$DAY" '
  # $1 address, $4 [time, $6 "METHOD, $7 path, $9 status; the user agent
  # is the sixth field when splitting on double quotes.
  index($4, stamp) != 1 { next }
  $6 != "\"GET" { next }
  {
    path = $7; status = $9
    sub(/\?.*/, "", path)
    if (path == "/apt/dists/stable/InRelease" && (status == 200 || status == 304)) {
      if (!($1 in seen)) {
        seen[$1] = 1; servers++
        split($0, q, "\"")
        ua = q[6]; v = "other"
        if (match(ua, /^Debian APT-HTTP\/[0-9.]+ \([0-9][0-9A-Za-z.~+-]*\)/)) {
          v = substr(ua, RSTART, RLENGTH); sub(/^[^(]*\(/, "", v); sub(/\)$/, "", v)
        }
        apt[v]++
      }
    } else if (path == "/install.sh" && status == 200) {
      installs++
    } else if (match(path, /^\/apt\/pool\/main\/h\/hostashi\/hostashi_[0-9]+\.[0-9]+\.[0-9]+_(amd64|arm64)\.deb$/) && status == 302) {
      v = path; sub(/^.*\/hostashi_/, "", v); sub(/_.*$/, "", v)
      debs[v]++
    }
  }
  function join(a,   k, s, n, i, j, keys) {
    n = 0
    for (k in a) keys[++n] = k
    # Insertion sort keeps the output stable without gawk.
    for (i = 2; i <= n; i++) { k = keys[i]; j = i - 1; while (j > 0 && keys[j] > k) { keys[j + 1] = keys[j]; j-- } keys[j + 1] = k }
    s = ""
    for (i = 1; i <= n; i++) s = s (i > 1 ? " " : "") keys[i] "=" a[keys[i]]
    return s
  }
  END { printf "%s,%d,%d,%s,%s\n", day, servers, installs, join(debs), join(apt) }
')

if [ ! -s "$CSV" ]; then
  echo "day,servers,installs,debs,apt" >"$CSV"
fi
echo "$line" >>"$CSV"
echo "apt-stats: $line"
