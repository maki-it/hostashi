#!/bin/bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Tests packaging/apt/php-restart with a stubbed systemctl and a fake /proc
# and cgroup tree: it restarts a site's PHP pool when its master or any
# worker maps a deleted file under /usr, and leaves the others alone.
# Needs no root and no systemd.
set -u
set -o pipefail
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }

R=$T/root
mkdir -p "$T/bin" "$R/run/systemd/system"
# The stub lists the units in $T/units ("unit mainpid cgroup") and logs
# every restart.
cat >"$T/bin/systemctl" <<'STUB'
#!/bin/bash
case "$1" in
  list-units) awk '{ print $1 " loaded active running PHP" }' "$T/units";;
  show)
    prop=$3 unit=$5
    while read -r u pid cg; do
      [ "$u" = "$unit" ] || continue
      case $prop in MainPID) echo "$pid";; ControlGroup) echo "$cg";; esac
    done <"$T/units";;
  restart) echo "$3" >>"$T/restarted";;
  *) exit 1;;
esac
STUB
chmod +x "$T/bin/systemctl"
export T PATH="$T/bin:$PATH" HOSTASHI_PHP_RESTART_ROOT=$R

fresh="55d0-55e0 r-xp 00000000 08:01 123      /usr/sbin/php-fpm8.4
7f00-7f10 r--p 00000000 08:01 7        /usr/lib/x86_64-linux-gnu/libc.so.6"
old_bin="55d0-55e0 r-xp 00000000 08:01 123      /usr/sbin/php-fpm8.4 (deleted)"
old_nss="$fresh
7f20-7f30 r-xp 00000000 08:01 99       /usr/lib/x86_64-linux-gnu/libnss_sss.so.2 (deleted)"
# A deleted file outside /usr (a worker's temp file) is not an update.
tmp="$fresh
7f40-7f50 rw-s 00000000 00:01 9        /tmp/sess (deleted)"

proc() { mkdir -p "$R/proc/$1"; printf '%s\n' "$2" >"$R/proc/$1/maps"; }
cgroup() { local d=$R/sys/fs/cgroup$1; shift; mkdir -p "$d"; printf '%s\n' "$@" >"$d/cgroup.procs"; }

S=/hostashi.slice/hostashi-site-shop.slice/hostashi-php-8.4@shop.service
B=/hostashi.slice/hostashi-site-blog.slice/hostashi-php-8.5@blog.service
W=/hostashi.slice/hostashi-site-wiki.slice/hostashi-php-8.6@wiki.service
cat >"$T/units" <<UNITS
hostashi-php-8.4@shop.service 10 $S
hostashi-php-8.5@blog.service 20 $B
hostashi-php-8.6@wiki.service 30 $W
UNITS
# shop: current master, a worker with an old NSS module (the web3 case).
proc 10 "$fresh"; proc 11 "$fresh"; proc 12 "$old_nss"; cgroup "$S" 10 11 12
# blog: the master's binary was replaced.
proc 20 "$old_bin"; proc 21 "$old_bin"; cgroup "$B" 20 21
# wiki: current, only a deleted temp file.
proc 30 "$fresh"; proc 31 "$tmp"; cgroup "$W" 30 31

run() { : >"$T/restarted"; "$HERE/apt/php-restart" >"$T/out" 2>&1; }
restarted() { sort "$T/restarted" | tr '\n' ' '; }

run || fail "exit $?: $(cat "$T/out")"
[ "$(restarted)" = "hostashi-php-8.4@shop.service hostashi-php-8.5@blog.service " ] || fail "restarted: $(restarted)"
grep -q 'restarting hostashi-php-8.4@shop.service' "$T/out" || fail "no note: $(cat "$T/out")"
[ "$(grep -c blog "$T/out")" = 1 ] || fail "blog restarted more than once: $(cat "$T/out")"

# Without the cgroup (no v2 tree), the master alone still counts.
rm -rf "$R/sys"
run || fail "exit $?"
[ "$(restarted)" = "hostashi-php-8.5@blog.service " ] || fail "without cgroup: $(restarted)"

# A process that ended between listing and reading is skipped.
cgroup "$S" 10 11 12 99
run || fail "exit $?"
[ "$(restarted)" = "hostashi-php-8.4@shop.service hostashi-php-8.5@blog.service " ] || fail "vanished pid: $(restarted)"

# Without systemd it does nothing and never fails apt.
rm -rf "$R/run/systemd"
run || fail "exit $? without systemd"
[ -z "$(restarted)" ] || fail "restarted without systemd: $(restarted)"

echo "php-restart: ok"
