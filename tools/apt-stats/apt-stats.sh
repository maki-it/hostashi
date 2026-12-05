#!/bin/bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Counts Hostashi installations from the access log of get.hostashi.com
# (ADR-0091) and appends one line per day to a CSV file. Runs every hour as
# root on the maintainer's server (apt-stats.timer), because the site logs
# are root:root 0750 (ADR-0053).
#
#   apt-stats.sh LOG_DIR CSV_FILE [DAY [TODAY]]
#
# LOG_DIR is the site's nginx log directory (/var/log/nginx/sites/<user>);
# every access.log* in it is read, gzip or not, and only lines of DAY count.
# DAY is YYYY-MM-DD in the server's time zone, default yesterday. A day that
# is already in the CSV is not added again.
#
# After that it writes the whole CSV as JSON next to it (CSV_FILE with .json
# instead of .csv, mode 0644) for the statistics page (ADR-0091 addendum 1):
#   {"generated": "2026-12-05T00:30:00+01:00", "days": [{"day": "2026-12-04",
#    "servers": 4, "installs": 1, "debs": {"1.25.0": 2}, "apt": {"3.0.3": 2}}],
#    "today": {"day": "2026-12-05", ...}}
# "today" counts TODAY (default the current day) so far; it only grows during
# the day and never goes into the CSV.
# The file is written to a temporary name and renamed, so a reader never
# sees half of it. apt-stats-publish.sh copies it into the site.
#
# Requests whose User-Agent contains "hostashi-ci" are Hostashi's own CI
# and do not count.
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

usage='usage: apt-stats.sh LOG_DIR CSV_FILE [DAY [TODAY]]'
LOG_DIR=${1:?$usage}
CSV=${2:?$usage}
DAY=${3:-$(date -d yesterday +%F)}
TODAY=${4:-$(date +%F)}

for d in "$DAY" "$TODAY"; do
  [[ "$d" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || { echo "apt-stats: DAY and TODAY must be YYYY-MM-DD" >&2; exit 64; }
done
[ -d "$LOG_DIR" ] || { echo "apt-stats: no directory $LOG_DIR" >&2; exit 66; }
shopt -s nullglob
logs=("$LOG_DIR"/access.log*)
[ ${#logs[@]} -gt 0 ] || { echo "apt-stats: no access.log in $LOG_DIR" >&2; exit 66; }

# write_json turns the CSV into JSON. Keys and numbers are checked again,
# so a hand-edited line cannot break the page.
write_json() {
  local json=${CSV%.csv}.json tmp
  tmp=$(mktemp "$json.XXXXXX")
  LC_ALL=C awk -F, -v generated="$(date --iso-8601=seconds)" -v today="$1" '
    function pairs(s,   n, i, a, kv, out, k) {
      out = ""; k = 0
      n = split(s, a, " ")
      for (i = 1; i <= n; i++) {
        if (split(a[i], kv, "=") != 2 || kv[1] !~ /^[0-9A-Za-z.~+-]+$/ || kv[2] !~ /^[0-9]+$/) continue
        out = out (k++ ? ", " : "") "\"" kv[1] "\": " kv[2]
      }
      return "{" out "}"
    }
    function entry(f1, f2, f3, f4, f5) {
      if (f1 !~ /^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]$/ || f2 !~ /^[0-9]+$/ || f3 !~ /^[0-9]+$/) return ""
      return sprintf("{\"day\": \"%s\", \"servers\": %d, \"installs\": %d, \"debs\": %s, \"apt\": %s}", f1, f2, f3, pairs(f4), pairs(f5))
    }
    BEGIN { printf "{\"generated\": \"%s\", \"days\": [", generated }
    NR == 1 { next }
    {
      e = entry($1, $2, $3, $4, $5)
      if (e != "") printf "%s\n  %s", (n++ ? "," : ""), e
    }
    END {
      printf "\n]"
      split(today, t, ",")
      e = entry(t[1], t[2], t[3], t[4], t[5])
      if (e != "") printf ",\n\"today\": %s", e
      print "}"
    }
  ' "$CSV" >"$tmp" || { rm -f "$tmp"; return 1; }
  chmod 0644 "$tmp"
  mv -f "$tmp" "$json"
}

count() {
  local stamp
  # nginx writes $time_local as 04/Dec/2026:23:51:08 +0100.
  stamp=$(LC_ALL=C date -d "$1" +%d/%b/%Y)
  zcat -f -- "${logs[@]}" | LC_ALL=C awk -v stamp="[$stamp:" -v day="$1" '
  # $1 address, $4 [time, $6 "METHOD, $7 path, $9 status; the user agent
  # is the sixth field when splitting on double quotes.
  index($4, stamp) != 1 { next }
  $6 != "\"GET" { next }
  # Hostashi'"'"'s own CI marks its requests (release-upgrade-test.sh).
  { split($0, q, "\""); if (index(q[6], "hostashi-ci")) next }
  {
    path = $7; status = $9
    sub(/\?.*/, "", path)
    if (path == "/apt/dists/stable/InRelease" && (status == 200 || status == 304)) {
      if (!($1 in seen)) {
        seen[$1] = 1; servers++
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
'
}

# in_csv reports whether a day is already in the CSV.
in_csv() { [ -f "$CSV" ] && cut -d, -f1 "$CSV" | grep -x "$1" >/dev/null; }

if in_csv "$DAY"; then
  echo "apt-stats: $DAY is already in $CSV"
else
  line=$(count "$DAY")
  if [ ! -s "$CSV" ]; then
    echo "day,servers,installs,debs,apt" >"$CSV"
  fi
  echo "$line" >>"$CSV"
  echo "apt-stats: $line"
fi

today=""
if ! in_csv "$TODAY"; then
  today=$(count "$TODAY")
  echo "apt-stats: so far $today"
fi
write_json "$today"
