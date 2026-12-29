#!/bin/bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Runs packaging/install.sh in a container with systemd as PID 1 and checks
# the result: preflight, first apply, a second apply that changes nothing,
# both units running, the panel's health check reaching the agent, file
# owners and modes, and the systemd exposure scores of the Hostashi units.
#
#   container-test.sh IMAGE BINARY      e.g. debian:trixie ./hostashi
#
# The container shares the host kernel; quota and reboots are not covered.
# HOSTASHI_TEST_CA (optional): a CA bundle to trust inside the container,
# for build sandboxes behind a TLS-intercepting proxy. CI does not need it.
# KEEP=1 leaves the container running after the test, for debugging.
# PEBBLE_DIR (optional): a directory with the pebble and pebble-challtestsrv
# binaries (v2.10.3). With it, a site gets a certificate from Pebble, a
# local test CA; the test never talks to the real Let's Encrypt.
# PART (optional): core or runtimes runs one half of the checks after the
# common setup, so CI can run the halves side by side; default all.
set -euo pipefail

PART=${PART:-all}
case "$PART" in all | core | runtimes) ;; *) echo "PART must be all, core or runtimes" >&2; exit 2;; esac
IMG=$1
BINARY=$(realpath "$2")
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
NAME=hostashi-install-test-$$
BASE=hostashi-test-base-$$

cleanup() {
  [ -n "${KEEP:-}" ] && return
  docker rm -f "$NAME" "$NAME-prep" "$NAME-pg" "$NAME-mysql" >/dev/null 2>&1 || true; docker rmi -f "$BASE" >/dev/null 2>&1 || true
}
trap cleanup EXIT

step() { echo "=== $*"; }
fail() {
  echo "FAIL: $*" >&2
  docker exec "$NAME" journalctl --no-pager -u hostashi-agent -u hostashi -u 'hostashi-dbjob@*' -n 50 >&2 || true
  # nginx says why it did not start only in its own journal.
  docker exec "$NAME" journalctl --no-pager -u nginx -n 20 >&2 || true
  # Name the listeners on 80 and 443 in the container's network, in case
  # another process holds a port that nginx cannot bind.
  echo "--- listeners on ports 80 and 443" >&2
  docker exec "$NAME" ss -Hltnp '( sport = :80 or sport = :443 )' >&2 || true
  exit 1
}

# The containers get a network of their own (Docker's default bridge),
# not the host's: on some CI runners a host process listens on
# 127.0.0.2:443, and nginx's bind to 0.0.0.0:443 then fails with "Address
# already in use". A build sandbox (HOSTASHI_TEST_CA) reaches its proxy
# only from the host's network, so there they share it.
net=()
if [ -n "${HOSTASHI_TEST_CA:-}" ]; then net=(--network host); fi

step "prepare $IMG with systemd"
"$(dirname "$0")/docker-pull.sh" "$IMG"
docker run -d --name "$NAME-prep" "${net[@]}" "$IMG" sleep infinity >/dev/null
if [ -n "${HOSTASHI_TEST_CA:-}" ]; then
  docker exec "$NAME-prep" mkdir -p /etc/ssl/certs
  docker cp "$HOSTASHI_TEST_CA" "$NAME-prep:/etc/ssl/certs/ca-certificates.crt"
  docker exec -e HTTPS_PROXY="${HTTPS_PROXY:-}" "$NAME-prep" bash -c '
    printf "Acquire::https::Proxy \"%s\";\nAcquire::https::CAInfo \"/etc/ssl/certs/ca-certificates.crt\";\n" "$HTTPS_PROXY" >/etc/apt/apt.conf.d/99test-proxy
    sed -i "s#http://#https://#g" /etc/apt/sources.list.d/*.sources'
fi
# The image keeps apt's indexes as gz only (docker-gzip-indexes); a real
# server fetches xz first. Like a real server, so apt_update's switch
# between xz and gz (php-install) is what the test sees.
docker exec "$NAME-prep" rm -f /etc/apt/apt.conf.d/docker-gzip-indexes
docker exec "$NAME-prep" bash -c 'apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq systemd systemd-sysv adduser curl e2fsprogs >/dev/null'
docker commit "$NAME-prep" "$BASE" >/dev/null
docker rm -f "$NAME-prep" >/dev/null

# systemd 258 and later (Ubuntu 26.04) need cgroup v2. On a cgroup v1 host
# only older systemd (Debian 13) can boot, through the host's hierarchy.
if [ "$(stat -fc %T /sys/fs/cgroup)" = cgroup2fs ]; then
  cg=(--cgroupns=private)
else
  cg=(--cgroupns=host -v /sys/fs/cgroup:/sys/fs/cgroup:rw)
fi
docker run -d --name "$NAME" --privileged "${net[@]}" "${cg[@]}" \
  --tmpfs /run --tmpfs /run/lock "$BASE" /lib/systemd/systemd >/dev/null
state=""
for _ in $(seq 1 60); do
  state=$(docker exec "$NAME" systemctl is-system-running 2>/dev/null || true)
  case "$state" in running | degraded) break;; esac
  sleep 2
done
echo "systemd: $state"
# On a server systemd makes / a shared mount at boot; in a container with
# --tmpfs /run it stays private, and systemd 257 (Debian 13) then mounts
# a unit's credentials (LoadCredential=, the WordPress install) where the
# unit never sees them. Make it shared, like a real server.
docker exec "$NAME" mount --make-rshared /

docker exec "$NAME" mkdir -p /opt/hostashi
docker cp "$HERE/." "$NAME:/opt/hostashi/"
docker cp "$BINARY" "$NAME:/opt/hostashi/hostashi"
x() { docker exec "$NAME" "$@"; }
xi() { docker exec -i "$NAME" "$@"; }
# exposure UNIT MAX fails when the unit's exposure score rises above MAX
# (ADR-0033): a change that weakens the sandbox shows up here.
exposure() {
  local score
  # "→ Overall exposure level for hostashi-php-8.4@wp.service: 2.4 OK :-)"
  score=$(x systemd-analyze security "$1" | tail -1 | sed -E 's/.*: ([0-9]+\.[0-9]+) .*/\1/')
  echo "$1: exposure $score"
  awk -v s="$score" -v m="$2" 'BEGIN { exit !(s <= m) }' || fail "$1: exposure $score is above $2"
}

# The panel name would otherwise go to the real Let's Encrypt at the first
# start. The Pebble part below replaces this drop-in.
x mkdir -p /etc/systemd/system/hostashi.service.d
xi sh -c 'cat >/etc/systemd/system/hostashi.service.d/pebble.conf' <<'UNIT'
[Service]
Environment=HOSTASHI_ACME_DIRECTORY=
UNIT

step "apply without --yes is refused"
if x /opt/hostashi/install.sh apply --binary /opt/hostashi/hostashi; then fail "apply ran without --yes"; fi

step "plan"
x /opt/hostashi/install.sh plan --binary /opt/hostashi/hostashi --no-firewall

step "--panel-domain takes a host name only (ADR-0042)"
for d in https://panel.example.com panel.example.com:8443 panel.example.com/ localhost 192.0.2.1 panel_x.example.com .example.com; do
  if x /opt/hostashi/install.sh plan --binary /opt/hostashi/hostashi --no-firewall --panel-domain "$d" >/dev/null 2>&1; then
    fail "--panel-domain '$d' accepted"
  fi
done
if x /opt/hostashi/install.sh plan --binary /opt/hostashi/hostashi --no-firewall --public-url https://panel.example.com >/dev/null 2>&1; then
  fail "the removed --public-url was accepted"
fi
out=$(x /opt/hostashi/install.sh plan --binary /opt/hostashi/hostashi --no-firewall --panel-domain Panel.Example.com 2>&1)
grep -q 'https://panel.example.com:8443' <<<"$out" || fail "--panel-domain not lower-cased into the public URL: $out"

# Every run passes --no-firewall. The firewall step is tested in a
# container of its own (packaging/test/firewall-test.sh).
step "apply"
x /opt/hostashi/install.sh apply --yes --binary /opt/hostashi/hostashi --no-firewall --panel-domain panel.example.com || {
  x tail -n 60 /var/log/hostashi-install.log >&2 || true
  fail "first apply failed"
}

step "second apply changes nothing"
out=$(x /opt/hostashi/install.sh apply --yes --binary /opt/hostashi/hostashi --no-firewall --panel-domain panel.example.com)
echo "$out"
grep -q 'changes=0' <<<"$out" || fail "second run changed something"
grep -Eq '^  https://panel\.example\.com:8443/#/setup/[0-9a-f]{48}$' <<<"$out" || fail "no first-login link with the setup token"
# The container's root is an overlay: the quota step must skip with a
# warning and leave the system alone (packaging/test/quota-test.sh covers ext4).
grep -q 'WARNING: disk quota is not available' <<<"$out" || fail "no warning about missing disk quota"
x test ! -e /etc/systemd/system/hostashi-quota-enforce.service || fail "quota unit installed on an overlay root"

step "shell completion for the CLI"
for f in bash-completion/completions/hostashi zsh/site-functions/_hostashi fish/vendor_completions.d/hostashi.fish; do
  [ "$(x stat -c '%a %U:%G' "/usr/local/share/$f")" = "644 root:root" ] || fail "/usr/local/share/$f missing or with wrong mode"
done
# bash-completion finds the script below /usr/local/share by itself when it
# is installed; the script itself only needs bash and the binary.
# shellcheck disable=SC2016 # expands in the container's bash
out=$(x bash -c 'source /usr/local/share/bash-completion/completions/hostashi
  COMP_WORDS=(hostashi site li) COMP_CWORD=2; _hostashi; echo "${COMPREPLY[*]}"')
[ "$out" = "list limits" ] || fail "bash completion of 'hostashi site li' gave '$out'"

step "--no-apt installs nothing and names a missing package (ADR-0050)"
out=$(x /opt/hostashi/install.sh apply --yes --no-apt --binary /opt/hostashi/hostashi --no-firewall --panel-domain panel.example.com)
grep -q 'changes=0' <<<"$out" || fail "--no-apt run on a set-up server changed something: $out"
x env DEBIAN_FRONTEND=noninteractive apt-get remove -y -qq restic >/dev/null
if out=$(x /opt/hostashi/install.sh apply --yes --no-apt --binary /opt/hostashi/hostashi --no-firewall --panel-domain panel.example.com 2>&1); then
  fail "--no-apt succeeded with restic missing"
fi
grep -q 'missing package(s) with --no-apt: restic' <<<"$out" || fail "--no-apt did not name restic: $out"
x grep -q 'missing package(s) with --no-apt: restic' /var/log/hostashi-install.log || fail "--no-apt did not log restic"
x dpkg-query -W -f "\${Status}" restic 2>/dev/null | grep 'install ok installed' >/dev/null && fail "--no-apt installed restic"
x /opt/hostashi/install.sh apply --yes --binary /opt/hostashi/hostashi --no-firewall --panel-domain panel.example.com >/dev/null || fail "apply did not bring restic back"
x dpkg-query -W -f "\${Status}" restic | grep 'install ok installed' >/dev/null || fail "restic not reinstalled"

step "apply saves its options, upgrade reuses them (ADR-0050)"
[ "$(x stat -c '%a %U:%G' /etc/hostashi/install.options)" = "600 root:root" ] || fail "install.options owner or mode"
opts=$(x grep -v '^#' /etc/hostashi/install.options)
[ "$opts" = "$(printf -- '--listen 127.0.0.1:8080\n--panel-port 8443\n--panel-domain panel.example.com\n--no-firewall')" ] ||
  fail "unexpected saved options: $opts"
out=$(x /opt/hostashi/install.sh upgrade --binary /opt/hostashi/hostashi)
grep -q 'changes=0' <<<"$out" || fail "upgrade with the saved options changed something: $out"
# A file others could have written, an unknown line, a missing file: refused, nothing runs.
x chmod 0666 /etc/hostashi/install.options
rc=0; out=$(x /opt/hostashi/install.sh upgrade --binary /opt/hostashi/hostashi 2>&1) || rc=$?
{ [ "$rc" = 2 ] && grep -q 'writable by root only' <<<"$out"; } || fail "world-writable install.options not refused (rc $rc): $out"
x chmod 0600 /etc/hostashi/install.options
x cp -p /etc/hostashi/install.options /tmp/install.options.bak
x sh -c 'echo "--binary /tmp/evil" >>/etc/hostashi/install.options'
rc=0; out=$(x /opt/hostashi/install.sh upgrade --binary /opt/hostashi/hostashi 2>&1) || rc=$?
{ [ "$rc" = 2 ] && grep -q "unknown line '--binary /tmp/evil'" <<<"$out"; } || fail "--binary in install.options not refused (rc $rc): $out"
x cp -p /tmp/install.options.bak /etc/hostashi/install.options
rc=0; out=$(x env HOSTASHI_OPTIONS_FILE=/nonexistent /opt/hostashi/install.sh upgrade --binary /opt/hostashi/hostashi 2>&1) || rc=$?
{ [ "$rc" = 2 ] && grep -q 'is missing' <<<"$out"; } || fail "upgrade without saved options not refused (rc $rc): $out"
rc=0; x /opt/hostashi/install.sh apply upgrade >/dev/null 2>&1 || rc=$?
[ "$rc" = 64 ] || fail "upgrade after another mode word not a usage error (rc $rc)"

step "security updates only, never a reboot"
# shellcheck disable=SC2016 # expanded inside the container
codename=$(x sh -c '. /etc/os-release && echo "$VERSION_CODENAME"')
origins=$(x unattended-upgrade --dry-run -d 2>&1 | sed -n 's/^Allowed origins are: //p' | head -1)
echo "allowed origins: $origins"
case "$IMG" in
  debian*) want="origin=Debian,codename=$codename-security,label=Debian-Security";;
  *) want="origin=Ubuntu,archive=$codename-security";;
esac
grep -qF "$want" <<<"$origins" || fail "security origin missing: $origins"
for o in $origins; do
  # The list is comma-separated.
  o=${o%,}
  # sury.org (more PHP versions, ADR-0019) has no security archive of its own.
  # Neither has apt.postgresql.org (PostgreSQL client tools, ADR-0051).
  # The Hostashi suite runtimes holds only the pinned runtimes (ADR-0077).
  case "$o" in *-security* | "origin=deb.sury.org,archive=$codename" | "origin=apt.postgresql.org,archive=$codename-pgdg" | "origin=Hostashi,codename=runtimes") ;; *) fail "unattended-upgrades allows a non-security origin: $o";; esac
done
[ "$(x apt-config dump --format '%v%n' Unattended-Upgrade::Automatic-Reboot)" = false ] || fail "automatic reboot is on"
for t in apt-daily.timer apt-daily-upgrade.timer; do
  x systemctl is-enabled --quiet "$t" || fail "$t not enabled"
done

step "kernel settings and no core dumps"
expect_file_mode() { [ "$(x stat -c '%a %U:%G' "$1")" = "$2" ] || fail "$1 is not $2"; }
expect_file_mode /etc/sysctl.d/90-hostashi.conf "644 root:root"
for kv in fs.suid_dumpable=0 fs.protected_regular=2 kernel.kptr_restrict=2 net.ipv4.conf.all.accept_redirects=0 net.ipv4.tcp_syncookies=1; do
  k=${kv%%=*}; got=$(x cat "/proc/sys/${k//.//}")
  [ "$got" = "${kv#*=}" ] || fail "$k is $got, want ${kv#*=}"
done
# A template has no properties of its own; an instance shows them.
for u in hostashi-agent.service hostashi.service hostashi-backup.service hostashi-backup-test.service hostashi-backup-site@probe.service hostashi-restore@probe.service hostashi-import@probe.service hostashi-cpscan@probe.service hostashi-instance-import.service hostashi-instance-files@probe.service hostashi-dbjob@probe.service; do
  [ "$(x systemctl show -p LimitCORE --value "$u")" = 0 ] || fail "$u allows core dumps"
done

step "services, health and permissions"
if x nft list table inet hostashi >/dev/null 2>&1; then fail "firewall table loaded despite --no-firewall"; fi
x test ! -e /etc/systemd/system/hostashi-firewall.service || fail "firewall unit installed despite --no-firewall"
for u in hostashi-agent.service hostashi.service hostashi-panel.socket; do
  [ "$(x systemctl is-active $u)" = active ] || fail "$u is not running"
done
x grep -qx 'HOSTASHI_PUBLIC_URL=https://panel.example.com:8443' /etc/hostashi/hostashi.env || fail "public URL without the panel port"
health=$(x curl -fsS http://127.0.0.1:8080/api/v1/health)
echo "$health"
grep -q '"agent":"ok"' <<<"$health" || fail "panel cannot reach the agent"
x /usr/bin/hostashi ping

step "hostashi doctor"
rc=0
doc=$(x /usr/bin/hostashi doctor) || rc=$?
echo "$doc"
for id in system.os system.pool service.panel service.nginx service.mariadb service.fail2ban service.dbtool; do
  grep -Eq "^  ok    $id " <<<"$doc" || fail "doctor: $id is not ok"
done
grep -Eq "^  WARN  system.quota " <<<"$doc" || fail "doctor: no quota warning on an overlay root"
# system.proc reads PID 1's mounts: the agent's own /proc has no hidepid.
for id in system.updates system.reboot system.php system.files system.sysctl system.proc system.fstab; do
  grep -Eq "^  ok    $id " <<<"$doc" || fail "doctor: $id is not ok"
done
# This test passes --no-firewall.
grep -Eq "^  WARN  system.firewall .*--no-firewall" <<<"$doc" || fail "doctor: no warning for --no-firewall"
grep -Eq "^  (ok  |WARN)  system.ssh " <<<"$doc" || fail "doctor: no SSH check"
[ "$rc" = 0 ] || fail "doctor exited $rc"
x /usr/bin/hostashi doctor -json | grep '"id": "service.nginx"' >/dev/null || fail "doctor -json"
# Failed units come from systemd's manager over D-Bus (ADR-0083): a
# reading error would mean the call or its decoding is broken.
grep -Eq "^  (ok    system.units +no failed|WARN  system.units +failed systemd units: )" <<<"$doc" || fail "doctor: system.units"
grep -Eq "^  WARN  system.backup +backups are not set up" <<<"$doc" || fail "doctor: no backup warning before a target is set"
cmk=$(x /usr/bin/hostashi doctor -checkmk) || fail "doctor -checkmk exited nonzero"
grep -Eq '^0 "Hostashi service.nginx" - ' <<<"$cmk" || fail "doctor -checkmk: $cmk"
grep -Evq '^[0-3] "Hostashi [^"]+" (-|[a-z_]+=-?[0-9]+) ' <<<"$cmk" && fail "doctor -checkmk: a line is not a local check: $cmk"

expect_mode() {
  local got
  got=$(x stat -c '%a %U:%G' "$1")
  [ "$got" = "$2" ] || fail "$1 is $got, want $2"
}
expect_mode /etc/hostashi "750 root:hostashi"
expect_mode /etc/hostashi/secret.key "400 hostashi:hostashi"
expect_mode /etc/hostashi/hostashi.env "640 root:hostashi"
expect_mode /var/lib/hostashi "750 hostashi:hostashi"
expect_mode /var/lib/hostashi/hostashi.db "600 hostashi:hostashi"
expect_mode /var/lib/hostashi-agent "700 root:root"
expect_mode /var/lib/hostashi-agent/sites.json "600 root:root"
expect_mode /run/hostashi "750 root:hostashi"
expect_mode /run/hostashi/agent.sock "660 root:hostashi"
expect_mode /run/hostashi-panel.sock "660 hostashi:www-data"
expect_mode /var/lib/hostashi-acme "755 root:root"
expect_mode /var/lib/hostashi-acme/.well-known/acme-challenge "2750 hostashi:www-data"

step "the database tool is installed (ADR-0038)"
[ "$(x systemctl is-active hostashi-adminer.service)" = active ] || fail "hostashi-adminer.service not running"
x grep -qx 'HOSTASHI_DB_TOOL_PORT=8444' /etc/hostashi/hostashi.env || fail "database tool port not in the settings"
expect_mode /usr/share/hostashi/adminer "755 root:root"
expect_mode /usr/share/hostashi/adminer/adminer.php "644 root:root"
expect_mode /usr/share/hostashi/adminer/index.php "644 root:root"
expect_mode /usr/share/hostashi/adminer/adminer.css "644 root:root"
expect_mode /usr/share/hostashi/adminer/fonts "755 root:root"
expect_mode /usr/share/hostashi/adminer/fonts/sora-latin-700-normal.woff2 "644 root:root"
expect_mode /run/hostashi-adminer/tickets "700 hostashi-adminer:hostashi-adminer"
expect_mode /run/hostashi-adminer/sessions "750 root:hostashi-adminer"
expect_mode /run/hostashi-adminer-fpm/fpm.sock "660 hostashi-adminer:www-data"
[ "$(x getent passwd hostashi-adminer | cut -d: -f7)" = /usr/sbin/nologin ] || fail "hostashi-adminer has a shell"
x sh -c 'cd /usr/share/hostashi/adminer && sha256sum --quiet -c /opt/hostashi/adminer/SHA256SUMS' || fail "installed adminer.php is not the pinned one"
# The workers run as the tool user and reach nothing of the sites.
for p in /etc/hostashi /var/lib/hostashi-agent /var/lib/hostashi; do
  if x runuser -u hostashi-adminer -- ls "$p/" >/dev/null 2>&1; then fail "hostashi-adminer can list $p"; fi
done
if x runuser -u nobody -- test -w /run/hostashi-adminer-fpm/fpm.sock; then fail "another user can write the tool socket"; fi
# A changed pinned file is refused, the server keeps the installed one.
x cp -a /opt/hostashi /opt/hostashi-bad
x sh -c 'echo "<?php // changed" >>/opt/hostashi-bad/adminer/adminer.php'
if x /opt/hostashi-bad/install.sh apply --yes --binary /opt/hostashi/hostashi --no-firewall --panel-domain panel.example.com >/dev/null 2>&1; then
  fail "a changed adminer.php was installed"
fi
x sh -c 'cd /usr/share/hostashi/adminer && sha256sum --quiet -c /opt/hostashi/adminer/SHA256SUMS' || fail "a changed adminer.php replaced the installed one"
x rm -rf /opt/hostashi-bad

step "nginx runs on the agent's generation"
[ "$(x systemctl is-active nginx.service)" = active ] || fail "nginx is not running"
# Three log files per site: the default soft limit of 1024 stopped reloads
# at about 165 sites (docs/performance-baseline.md).
lim=$(x grep '^Max open files' "/proc/$(x cat /run/nginx.pid)/limits")
grep -E '^Max open files +65536 +65536 ' <<<"$lim" >/dev/null || fail "nginx open files: $lim"
# The agent's nginx -t opens the same files.
lim=$(x grep '^Max open files' "/proc/$(x systemctl show -p MainPID --value hostashi-agent.service)/limits")
grep -E '^Max open files +[0-9]+ +65536 ' <<<"$lim" >/dev/null || fail "agent open files: $lim"
x test -L /var/lib/hostashi-agent/web/current || fail "no web generation"
code=$(x curl -s -o /dev/null -w '%{http_code}' -H 'Host: unknown.example.com' http://127.0.0.1/ || true)
[ "$code" = 000 ] || fail "unknown host answered $code, want no answer"

step "the CLI logs in to the panel with an API token (ADR-0058)"
tok=$(x /usr/bin/hostashi setup-token -db /var/lib/hostashi/hostashi.db)
pw="test-$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')"
# api METHOD PATH [BODY] prints the status code and leaves the body in /tmp/api.out (container).
api() {
  x curl -sS -o /tmp/api.out -w '%{http_code}' -X "$1" -H 'Content-Type: application/json' \
    ${cookie:+-H "Cookie: $cookie"} ${3:+--data "$3"} "http://127.0.0.1:8080$2"
}
cookie=""
[ "$(api POST /api/v1/setup "{\"token\":\"$tok\",\"username\":\"kim\",\"password\":\"$pw\"}")" = 201 ] || fail "setup: $(x cat /tmp/api.out)"
cookie=$(x curl -sS -o /dev/null -D - -H 'Content-Type: application/json' \
  --data "{\"username\":\"kim\",\"password\":\"$pw\"}" http://127.0.0.1:8080/api/v1/auth/login |
  tr -d '\r' | sed -n 's/^[Ss]et-[Cc]ookie: \(hostashi_session=[^;]*\).*/\1/p')
[ -n "$cookie" ] || fail "login gave no session cookie"
# An admin needs a second factor before anything else (ADR-0035). The
# code comes from the host, which has python3.
totp() {
  python3 -c 'import base64,hashlib,hmac,struct,sys,time
s = sys.argv[1]
k = base64.b32decode(s + "=" * (-len(s) % 8))
h = hmac.new(k, struct.pack(">Q", int(time.time()) // 30), hashlib.sha1).digest()
o = h[-1] & 15
print("%06d" % ((struct.unpack(">I", h[o:o + 4])[0] & 0x7fffffff) % 1000000))' "$1"
}
[ "$(api POST /api/v1/sites '{"name":"early","domains":["early.example.com"]}')" = 403 ] || fail "admin without a second factor: $(x cat /tmp/api.out)"
x grep -q second_factor_required /tmp/api.out || fail "no second_factor_required: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/auth/totp/enroll)" = 200 ] || fail "TOTP enroll: $(x cat /tmp/api.out)"
secret=$(x cat /tmp/api.out | sed -n 's/.*"secret":"\([A-Z2-7]*\)".*/\1/p')
[ -n "$secret" ] || fail "no TOTP secret: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/auth/totp/confirm "{\"code\":\"$(totp "$secret")\"}")" = 200 ] || fail "TOTP confirm: $(x cat /tmp/api.out)"
# The CLI's service, system, site, db and backup commands go through the
# panel's API with an ordinary token, like any other client.
[ "$(api GET /api/v1/scopes)" = 200 ] || fail "scopes: $(x cat /tmp/api.out)"
scopes=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.dumps([s["name"] for s in json.load(sys.stdin)["scopes"]]))')
[ "$(api POST /api/v1/tokens "{\"name\":\"installer test\",\"scopes\":$scopes,\"expiresInDays\":1}")" = 201 ] || fail "create token: $(x cat /tmp/api.out)"
cli_token=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')
xi /usr/bin/hostashi login -token http://127.0.0.1:8080 <<<"$cli_token" || fail "hostashi login -token"
who=$(x /usr/bin/hostashi whoami) || fail "whoami: $who"
grep -qx 'kim (admin) at http://127.0.0.1:8080' <<<"$who" || fail "whoami: $who"
expect_mode /root/.config/hostashi/credentials.json "600 root:root"

# PART=core runs everything up to here and then the panel, sites,
# databases, backups and imports; PART=runtimes the extra PHP versions,
# runtimes and app sites. Both end with the account recovery.
if [ "$PART" != runtimes ]; then

step "the locales of the panel's languages are there for sites"
have=$(x locale -a)
for l in en_US.utf8 de_DE.utf8; do
  grep -qxF "$l" <<<"$have" || fail "locale $l not generated: $have"
done
got=$(x php -r 'echo setlocale(LC_ALL, "de_DE.UTF-8") ?: "false";')
[ "$got" = de_DE.UTF-8 ] || fail "PHP setlocale de_DE.UTF-8: $got"
# A locale an admin switched off again comes back with the next run, and
# the others in locale.gen stay as they are.
x sed -i 's/^de_DE.UTF-8 UTF-8$/# de_DE.UTF-8 UTF-8/' /etc/locale.gen
x sed -i 's/^# *fr_FR.UTF-8 UTF-8$/fr_FR.UTF-8 UTF-8/' /etc/locale.gen
x locale-gen >/dev/null
out=$(x /opt/hostashi/install.sh plan --binary /opt/hostashi/hostashi --no-firewall --panel-domain panel.example.com 2>&1) || true
grep -qE '^  \[change\]  locales: de_DE.UTF-8 not enabled' <<<"$out" || fail "plan does not see the missing locale: $out"
x /opt/hostashi/install.sh apply --yes --binary /opt/hostashi/hostashi --no-firewall --panel-domain panel.example.com >/dev/null 2>&1 || fail "apply after switching de_DE off"
have=$(x locale -a)
for l in de_DE.utf8 fr_FR.utf8; do
  grep -qxF "$l" <<<"$have" || fail "locale $l missing after the run: $have"
done

step "Imagick reads only web image formats (ADR-0019 Addendum 1)"
expect_mode /usr/share/ImageMagick-7/policy.xml "644 root:root"
# shellcheck disable=SC2016 # PHP code
x php -r 'foreach (["soap", "gmp", "imagick"] as $e) { extension_loaded($e) || exit(1); }' || fail "soap, gmp or imagick missing in the distribution's PHP"
# shellcheck disable=SC2016 # PHP code
got=$(x php -r '
$r = [];
foreach (["PNG", "JPEG", "GIF", "WEBP", "AVIF", "SVG", "MVG", "MSL", "PS", "PDF", "TXT", "HTML"] as $f) {
  try {
    $i = new Imagick(); $i->newImage(8, 8, "red"); $i->setImageFormat($f);
    $j = new Imagick(); $j->readImageBlob($i->getImageBlob()); $r[] = "$f:ok";
  } catch (Throwable $e) { $r[] = "$f:no"; }
}
try { (new Imagick())->readImage("@/etc/passwd"); $r[] = "at:ok"; } catch (Throwable $e) { $r[] = "at:no"; }
try { new Imagick("text:/etc/passwd"); $r[] = "text:ok"; } catch (Throwable $e) { $r[] = "text:no"; }
$r[] = "mem:" . Imagick::getResourceLimit(Imagick::RESOURCETYPE_MEMORY);
echo implode(" ", $r);' 2>/dev/null)
[ "$got" = "PNG:ok JPEG:ok GIF:ok WEBP:ok AVIF:ok SVG:no MVG:no MSL:no PS:no PDF:no TXT:no HTML:no at:no text:no mem:268435456" ] || fail "Imagick policy: $got"
# A changed policy comes back with the next run.
x sed -i 's/256MiB/4GiB/' /usr/share/ImageMagick-7/policy.xml
out=$(x /opt/hostashi/install.sh plan --binary /opt/hostashi/hostashi --no-firewall --panel-domain panel.example.com 2>&1) || true
grep -qE '^  \[change\]  php: /usr/share/ImageMagick-7/policy.xml differs' <<<"$out" || fail "plan does not see the changed policy: $out"
x /opt/hostashi/install.sh apply --yes --binary /opt/hostashi/hostashi --no-firewall --panel-domain panel.example.com >/dev/null 2>&1 || fail "apply after changing the policy"
x grep -q '"256MiB"' /usr/share/ImageMagick-7/policy.xml || fail "the policy was not restored"

step "services and restarts (ADR-0052)"
svc=$(x /usr/bin/hostashi service list)
echo "$svc"
for id in nginx mariadb fail2ban panel agent adminer; do
  grep -Eq "^$id +- +active " <<<"$svc" || fail "service list: $id is not active"
done
x /usr/bin/hostashi service list -json | grep '"unit": "hostashi-agent.service"' >/dev/null || fail "service list -json"
for u in nginx.service mariadb.service; do
  [ "$(x systemctl show -p Restart --value $u)" = on-failure ] || fail "$u does not restart after a failure"
done
expect_mode /etc/systemd/system/mariadb.service.d/hostashi.conf "644 root:root"
x /usr/bin/hostashi service nginx reload >/dev/null || fail "nginx reload through the API"
x /usr/bin/hostashi service nginx restart | grep '"active": "active"' >/dev/null || fail "nginx restart through the API"
x /usr/bin/hostashi service mariadb restart | grep '"active": "active"' >/dev/null || fail "mariadb restart through the API"
for a in "nginx stop" "agent restart" "panel stop" "ssh stop" "firewall stop"; do
  # shellcheck disable=SC2086 # two words on purpose
  if x /usr/bin/hostashi service $a >/dev/null 2>&1; then fail "service $a was allowed"; fi
done
[ "$(x systemctl is-active nginx.service)" = active ] || fail "nginx stopped"
# A crashed MariaDB comes back by itself and systemd counts the restart.
before=$(x systemctl show -p NRestarts --value mariadb.service)
pid=$(x systemctl show -p MainPID --value mariadb.service)
x kill -KILL "$pid"
for _ in $(seq 1 60); do
  now=$(x systemctl show -p MainPID --value mariadb.service)
  [ "$now" != 0 ] && [ "$now" != "$pid" ] && [ "$(x systemctl is-active mariadb.service)" = active ] && break
  sleep 1
done
[ "$(x systemctl is-active mariadb.service)" = active ] || fail "mariadb did not come back after a crash"
after=$(x systemctl show -p NRestarts --value mariadb.service)
[ "$after" -gt "$before" ] || fail "NRestarts did not grow ($before -> $after)"
# The list reads systemd at the time of the call; MariaDB may still settle
# (a second automatic restart, a passing state), so wait for the list and
# systemd to agree instead of comparing two reads taken apart.
shown=
for _ in $(seq 1 30); do
  after=$(x systemctl show -p NRestarts --value mariadb.service)
  svc=$(x /usr/bin/hostashi service list)
  if grep -Eq "^mariadb +- +active \(running\) +$after " <<<"$svc"; then shown=1; break; fi
  sleep 1
done
if [ -z "$shown" ]; then
  echo "$svc"
  x systemctl show -p NRestarts,ActiveState,SubState,MainPID,ActiveEnterTimestamp mariadb.service || true
  x journalctl --no-pager -u mariadb -n 30 || true
  fail "service list does not show the restart (systemd counts $after)"
fi
curl_ok=$(x curl -fsS http://127.0.0.1:8080/api/v1/health) || fail "panel gone after the service actions"
grep -q '"agent":"ok"' <<<"$curl_ok" || fail "panel cannot reach the agent after the service actions"

step "time zone, hostname and reboot (ADR-0060)"
info=$(x /usr/bin/hostashi system info) || fail "system info: $info"
echo "$info"
grep -q '"timezone":' <<<"$info" || fail "system info has no time zone"
# Read the whole list first: grep -q would stop early and, with pipefail,
# the SIGPIPE of the writer fails the pipe.
zones=$(x /usr/bin/hostashi system timezones) || fail "system timezones"
grep -qx Europe/Berlin <<<"$zones" || fail "time zone list has no Europe/Berlin"
old_tz=$(x timedatectl show -p Timezone --value)
x /usr/bin/hostashi system timezone Europe/Berlin | grep '"timezone": "Europe/Berlin"' >/dev/null || fail "time zone not set"
[ "$(x readlink -f /etc/localtime)" = /usr/share/zoneinfo/Europe/Berlin ] || fail "/etc/localtime does not point to Europe/Berlin"
if x /usr/bin/hostashi system timezone Europe/Atlantis >/dev/null 2>&1; then fail "unknown time zone accepted"; fi
if x /usr/bin/hostashi system timezone ../../etc/passwd >/dev/null 2>&1; then fail "path accepted as time zone"; fi
x /usr/bin/hostashi system timezone "${old_tz:-UTC}" >/dev/null || fail "time zone not set back"
# The test sets the name the container already has: the whole path runs,
# nothing changes. Docker bind-mounts /etc/hostname and /etc/hosts; the
# agent then rewrites /etc/hosts in place.
host=$(x hostname | tr '[:upper:]' '[:lower:]')
if [[ "$host" =~ ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$ ]]; then
  x /usr/bin/hostashi system hostname "$host" | grep "\"hostname\": \"$host\"" >/dev/null || fail "hostname not set"
  [ "$(x cat /etc/hostname)" = "$host" ] || fail "/etc/hostname is not $host"
  x grep -Eq "^127\.0\.1\.1[[:space:]]+$host\$" /etc/hosts || fail "/etc/hosts has no 127.0.1.1 line for $host"
else
  echo "hostname $host is not a valid name for the panel, set skipped"
fi
if x /usr/bin/hostashi system hostname 'web;reboot' >/dev/null 2>&1; then fail "invalid hostname accepted"; fi
# The reboot itself is not run: it would end the test. A wrong
# confirmation must not reach logind.
if x /usr/bin/hostashi system reboot not-this-host >/dev/null 2>&1; then fail "reboot without the right hostname"; fi
[ "$(x systemctl is-system-running 2>/dev/null || true)" != stopping ] || fail "the container is shutting down"

step "a site is served, with brotli"
# The CLI creates the site through the panel's API (ADR-0058): account,
# domains and virtual host in one go.
x /usr/bin/hostashi site create blog blog.example.com,www.blog.example.com
x /usr/bin/hostashi site list | grep $'^blog\ttype=static\t.*\tdomains=blog.example.com,www.blog.example.com$' >/dev/null ||
  fail "site list: $(x /usr/bin/hostashi site list)"
expect_mode /home/blog "750 blog:www-data"
expect_mode /home/blog/htdocs "755 blog:blog"

step "site users log in over SSH with keys from the agent's file only"
x id -nG blog | grep -w hostashi-sites >/dev/null || fail "site user is not in hostashi-sites"
expect_mode /etc/hostashi-ssh/keys "755 root:root"
expect_mode /etc/ssh/sshd_config.d/10-hostashi.conf "644 root:root"
site_sshd=$(x /usr/sbin/sshd -T -C user=blog,host=client,addr=127.0.0.1)
root_sshd=$(x /usr/sbin/sshd -T -C user=root,host=client,addr=127.0.0.1)
grep -qx 'authorizedkeysfile /etc/hostashi-ssh/keys/%u' <<<"$site_sshd" || fail "site user's key file is not the agent's"
grep -qx 'passwordauthentication no' <<<"$site_sshd" || fail "site user may use a password"
grep -qx 'allowtcpforwarding no' <<<"$site_sshd" || fail "site user may forward ports"
grep -q '^authorizedkeysfile .ssh/authorized_keys' <<<"$root_sshd" || fail "the drop-in changed root's settings"
expect_mode /etc/ssh/sshd_config.d/11-hostashi-migrate.conf "644 root:root"
grep -qx 'authorizedkeysfile .ssh/authorized_keys .ssh/authorized_keys2 /etc/hostashi-ssh/migrate/root' <<<"$root_sshd" ||
  fail "root does not read the instance migration key file (ADR-0094)"
# A second sshd on its own port reads the same configuration. The key file
# here is written by hand in the format of internal/sshkeys.
x sh -c 'mkdir -p /run/sshd /root/t && rm -f /root/t/k /root/t/r && ssh-keygen -q -t ed25519 -N "" -f /root/t/k && ssh-keygen -q -t ed25519 -N "" -f /root/t/r'
# shellcheck disable=SC2016 # expanded inside the container
x sh -c 'printf "restrict,command=\"internal-sftp\" %s test\n" "$(cut -d" " -f1,2 /root/t/k.pub)" >/etc/hostashi-ssh/keys/blog && chmod 644 /etc/hostashi-ssh/keys/blog'
# A key the site user adds to its own home must not work.
x sh -c 'install -d -o blog -g blog -m 700 /home/blog/.ssh && install -o blog -g blog -m 600 /root/t/r.pub /home/blog/.ssh/authorized_keys'
x /usr/sbin/sshd -p 2297 -o ListenAddress=127.0.0.1
sshopt=(-o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR)
x sh -c 'echo pwd >/root/t/batch'
x sftp "${sshopt[@]}" -P 2297 -i /root/t/k -b /root/t/batch blog@127.0.0.1 | grep '/home/blog' >/dev/null || fail "SFTP with the site's key failed"
if x ssh "${sshopt[@]}" -p 2297 -i /root/t/k blog@127.0.0.1 id 2>/dev/null | grep uid= >/dev/null; then fail "an SFTP-only key ran a command"; fi
if x sftp "${sshopt[@]}" -P 2297 -i /root/t/r -b /root/t/batch blog@127.0.0.1 >/dev/null 2>&1; then fail "a key from the site's home was accepted"; fi
# Hardening that comes with SSH (ADR-0032): the pool cannot be listed, and
# /proc shows a site user only its own processes.
expect_mode /home "711 root:root"
# systemd's own tmpfiles.d/home.conf says 0755. Neither a boot (every
# file) nor an upgrade of the systemd package (home.conf by name) may
# bring that back, and a pool mounted at /srv keeps its mode.
x grep -qE '^Q /home 0755' /usr/lib/tmpfiles.d/home.conf || fail "systemd no longer ships /home 0755: is the override still needed?"
srvmode=$(x stat -c %a /srv)
x chmod 0711 /srv
for files in "" home.conf; do
  x chmod 0755 /home
  # shellcheck disable=SC2086 # no argument means every file
  x systemd-tmpfiles --create --boot --prefix=/home --prefix=/srv $files || fail "systemd-tmpfiles $files failed"
  expect_mode /home "711 root:root"
  expect_mode /srv "711 root:root"
done
x chmod "$srvmode" /srv
x findmnt -no OPTIONS /proc | tr , '\n' | grep -x hidepid=invisible >/dev/null || fail "/proc without hidepid: $(x findmnt -no OPTIONS /proc)"
x grep -qE '^proc[[:space:]]+/proc[[:space:]]+proc[[:space:]]+defaults,hidepid=invisible,gid=[0-9]+' /etc/fstab || fail "no /proc line in fstab"
x runuser -u blog -- ls /home >/dev/null 2>&1 && fail "a site user can list /home"
x runuser -u blog -- test -d /home/blog/htdocs || fail "a site user cannot reach its own home"
others=$(x runuser -u blog -- ps -eo user= | sort -u | tr '\n' ' ')
[ "$others" = "blog " ] || fail "a site user sees processes of: $others"
x systemctl is-system-running --quiet || x systemctl --failed --no-pager
x pkill -f 'sshd -p 2297' || true
# pam_systemd started a user manager for the logins; it would block the
# site's deletion later, as any process of the site user does.
x loginctl terminate-user blog 2>/dev/null || true
for _ in $(seq 1 30); do x pgrep -u blog >/dev/null || break; sleep 1; done
x pgrep -u blog >/dev/null && fail "processes of blog left after the SSH logins"
x rm -rf /etc/hostashi-ssh/keys/blog /home/blog/.ssh /root/t
step "object cache unit of a site (ADR-0045)"
# The package's own Valkey on 127.0.0.1:6379 must never run.
[ "$(x systemctl is-enabled valkey-server.service 2>/dev/null)" = masked ] || fail "valkey-server.service is not masked"
x bash -c 'exec 3<>/dev/tcp/127.0.0.1/6379' 2>/dev/null && fail "something listens on port 6379"
# The config and drop-in are written by hand here, in the format the agent
# renders; the agent's own tests cover the rendering.
x install -d -m 0700 /var/lib/hostashi-agent/valkey
xi sh -c 'umask 077; cat >/var/lib/hostashi-agent/valkey/blog.conf' <<'CONF'
port 0
unixsocket /run/hostashi-valkey/blog/valkey.sock
unixsocketperm 600
dir /run/hostashi-valkey/blog
save ""
appendonly no
maxmemory 32mb
maxmemory-policy allkeys-lru
enable-protected-configs no
enable-debug-command no
enable-module-command no
user default on nopass ~* &* +@all -@admin
CONF
x install -d -m 0755 /etc/systemd/system/hostashi-valkey@blog.service.d
x sh -c 'printf "[Service]\nSlice=hostashi-site-blog.slice\n" >/etc/systemd/system/hostashi-valkey@blog.service.d/50-hostashi-slice.conf'
x systemctl daemon-reload
x systemctl start hostashi-valkey@blog.service || { x journalctl -u hostashi-valkey@blog.service --no-pager -n 30 >&2; fail "cache unit did not start"; }
[ "$(x systemctl show -P Slice hostashi-valkey@blog.service)" = hostashi-site-blog.slice ] || fail "cache is not in the site's slice"
[ "$(x stat -c '%U' /proc/"$(x systemctl show -P MainPID hostashi-valkey@blog.service)")" = blog ] || fail "cache does not run as the site user"
expect_mode /run/hostashi-valkey/blog "700 blog:blog"
expect_mode /run/hostashi-valkey/blog/valkey.sock "600 blog:blog"
# cache.php OP: what the site's PHP sees through phpredis.
xi sh -c 'cat >/tmp/cache.php && chmod 644 /tmp/cache.php' <<'PHP'
<?php
$r = new Redis();
$r->connect('/run/hostashi-valkey/blog/valkey.sock');
switch ($argv[1]) {
case 'set': $r->set('k', 'v'); echo $r->get('k'), "\n"; break;
case 'flush': echo $r->flushAll() ? "flushed\n" : "no\n"; echo $r->dbSize(), "\n"; break;
case 'config': try { $r->config('SET', 'dir', '/tmp'); echo "config allowed\n"; } catch (RedisException $e) { echo "refused\n"; } break;
case 'info': echo $r->info('memory')['maxmemory'], "\n"; break;
}
PHP
[ "$(x runuser -u blog -- php /tmp/cache.php set)" = v ] || fail "the site cannot use its cache"
[ "$(x runuser -u blog -- php /tmp/cache.php info)" = 33554432 ] || fail "cache has the wrong maxmemory"
[ "$(x runuser -u blog -- php /tmp/cache.php config)" = refused ] || fail "the site may change the cache's config"
# Not "| head -1": with pipefail, php's SIGPIPE on the second line would fail it.
[ "$(x runuser -u blog -- php /tmp/cache.php flush)" = "$(printf 'flushed\n0')" ] || fail "the site cannot flush its cache"
x useradd -M -s /usr/sbin/nologin cacheprobe
x runuser -u cacheprobe -- php /tmp/cache.php set >/dev/null 2>&1 && fail "another user reached the site's cache"
x userdel cacheprobe
exposure hostashi-valkey@blog.service 1.0
x systemctl stop hostashi-valkey@blog.service
x rm -rf /var/lib/hostashi-agent/valkey/blog.conf /etc/systemd/system/hostashi-valkey@blog.service.d /tmp/cache.php
x systemctl daemon-reload

# shellcheck disable=SC2016 # expanded inside the container
x sh -c 'echo "hello from blog" >/home/blog/htdocs/index.html; for i in $(seq 1 200); do echo ".c$i { color: red; }"; done >/home/blog/htdocs/app.css; chown blog:blog /home/blog/htdocs/*'
body=$(x curl -fsS -H 'Host: www.blog.example.com' http://127.0.0.1/)
[ "$body" = "hello from blog" ] || fail "site answered '$body'"
enc=$(x curl -fsS -o /dev/null -D - -H 'Accept-Encoding: br' -H 'Host: blog.example.com' http://127.0.0.1/app.css | tr -d '\r' | grep -i '^content-encoding:' || true)
[ "$enc" = "Content-Encoding: br" ] || fail "no brotli response ($enc)"
# Asset cache (ADR-0054): assets get a lifetime, pages are revalidated
# (issue #802), the directory index included.
[ "$(api PUT /api/v1/sites/blog/web '{"dir":"","spa":false,"assetCache":true}')" = 200 ] || fail "asset cache on: $(x cat /tmp/api.out)"
cc() { x curl -fsS -o /dev/null -D - -H 'Host: blog.example.com' "http://127.0.0.1$1" | tr -d '\r' | grep -i '^cache-control:' || true; }
[ "$(cc /app.css)" = "Cache-Control: max-age=2592000" ] || fail "asset Cache-Control: '$(cc /app.css)'"
[ "$(cc /)" = "Cache-Control: no-cache" ] || fail "page Cache-Control: '$(cc /)'"
[ "$(cc /index.html)" = "Cache-Control: no-cache" ] || fail "index.html Cache-Control: '$(cc /index.html)'"
[ "$(api PUT /api/v1/sites/blog/web '{"dir":"","spa":false,"assetCache":false}')" = 200 ] || fail "asset cache off: $(x cat /tmp/api.out)"
[ -z "$(cc /app.css)" ] || fail "Cache-Control without the asset cache: '$(cc /app.css)'"

step "file manager helper runs as the site user (ADR-0040)"
sock=$(x /usr/bin/hostashi site files blog)
[ "$sock" = /run/hostashi-files/blog.sock ] || fail "file manager socket is '$sock'"
expect_mode "$sock" "660 root:hostashi"
expect_mode /etc/systemd/system/hostashi-files@blog.service.d/50-hostashi-site.conf "644 root:root"
fm() { x curl -fsS --unix-socket "$sock" "http://files$1" "${@:2}"; }
fm '/v1/list?path=htdocs' | grep '"name":"index.html"' >/dev/null || fail "helper does not list the web root"
[ "$(fm '/v1/file?path=htdocs/index.html')" = "hello from blog" ] || fail "helper download differs"
fm /v1/mkdir -X POST -d '{"path":"htdocs/fm"}' >/dev/null || fail "helper mkdir failed"
fm '/v1/file?path=htdocs/fm/new.txt' -X PUT --data-binary 'from the panel' >/dev/null || fail "helper write failed"
expect_mode /home/blog/htdocs/fm "755 blog:blog"
expect_mode /home/blog/htdocs/fm/new.txt "644 blog:blog"
# fchmodat2 must pass the unit's system call filter.
fm /v1/chmod -X POST -d '{"paths":["htdocs/fm/new.txt"],"mode":"0600"}' >/dev/null || fail "helper chmod failed"
expect_mode /home/blog/htdocs/fm/new.txt "600 blog:blog"
code=$(x curl -sS -o /dev/null -w '%{http_code}' --unix-socket "$sock" 'http://files/v1/file?path=../../etc/passwd')
[ "$code" = 400 ] || fail "helper path outside the home answered $code"
x ln -s /etc /home/blog/htdocs/fm/etc
code=$(x curl -sS -o /dev/null -w '%{http_code}' --unix-socket "$sock" 'http://files/v1/file?path=htdocs/fm/etc/hostname')
[ "$code" = 400 ] || fail "helper followed a symlink ($code)"
[ "$(x systemctl show -p User --value hostashi-files@blog.service)" = blog ] || fail "helper does not run as blog"
[ "$(x systemctl show -p Slice --value hostashi-files@blog.service)" = hostashi-site-blog.slice ] || fail "helper not in the site's slice"
x pgrep -u blog -f 'hostashi files-helper' >/dev/null || fail "no helper process of blog"
fm /v1/delete -X POST -d '{"paths":["htdocs/fm"]}' >/dev/null || fail "helper delete failed"
x test ! -e /home/blog/htdocs/fm || fail "helper delete left the folder"
x test -e /etc/hostname || fail "delete followed the symlink"

step "systemd exposure"
x systemd-analyze security hostashi.service | tail -1
x systemd-analyze security hostashi-agent.service | tail -1
exposure hostashi.service 2.0
exposure hostashi-agent.service 4.5
exposure hostashi-files@blog.service 1.0
exposure hostashi-scan@blog.service 1.5

step "malware scan: script and units only (ADR-0064)"
# Without --malware-scan nothing of ClamAV is installed; the panel starts
# the install unit when an admin switches the scan on.
expect_mode /usr/local/lib/hostashi/clamav-install "755 root:root"
expect_mode /var/lib/hostashi-agent/clamav-install "700 root:root"
expect_mode /var/log/hostashi/scan "700 root:root"
expect_mode /etc/systemd/system/hostashi-scan@.service "644 root:root"
expect_mode /etc/systemd/system/hostashi-scan.slice "644 root:root"
! x dpkg-query -W clamav >/dev/null 2>&1 || fail "ClamAV installed without --malware-scan"
if x systemctl start hostashi-clamav-install@purge.service 2>/dev/null; then fail "the install unit accepted the instance purge"; fi
x systemctl reset-failed hostashi-clamav-install@purge.service 2>/dev/null || true

step "malware scan: switch on, scan, quarantine and restore through the API (ADR-0064)"
# freshclam would fetch some 300 MB of signatures: it sleeps instead, and
# one test signature (the EICAR test file by MD5) is all ClamAV knows.
x mkdir -p /etc/systemd/system/clamav-freshclam.service.d
x sh -c 'printf "[Service]\nExecStart=\nExecStart=/bin/sleep infinity\n" >/etc/systemd/system/clamav-freshclam.service.d/90-test.conf'
x systemctl daemon-reload
jget() { x cat /tmp/api.out | python3 -c "import json,sys; d=json.load(sys.stdin); print($1)"; }
[ "$(api PUT /api/v1/malware-scan '{"on":true}')" = 202 ] || fail "switch the scan on: $(x cat /tmp/api.out)"
state=
for _ in $(seq 1 120); do
  [ "$(api GET /api/v1/malware-scan)" = 200 ] || fail "engine state: $(x cat /tmp/api.out)"
  state=$(jget 'd["state"]')
  case "$state" in on|failed) break;; esac
  sleep 2
done
[ "$state" = on ] || fail "ClamAV not on ($state): $(x cat /tmp/api.out)"
x dpkg-query -W clamav >/dev/null || fail "clamav not installed"
# Debian's once-a-day freshclam would race the daemon and stay failed.
for u in clamav-freshclam-once.timer clamav-freshclam-once.service; do
  [ "$(x systemctl is-enabled "$u" 2>/dev/null)" != enabled ] || fail "$u enabled beside the freshclam daemon"
  ! x systemctl is-failed --quiet "$u" || fail "$u left in the failed state"
done
x /usr/local/lib/hostashi/clamav-install check || fail "clamav-install check after switching on"
x dpkg-query -W clamav-daemon >/dev/null 2>&1 && fail "clamav-daemon installed in the base mode"
x sh -c 'echo "44d88612fea8a8f36de82e1278abb02f:68:Hostashi.Test.EICAR" >/var/lib/clamav/hostashi-test.hdb; chown clamav:clamav /var/lib/clamav/hostashi-test.hdb'
# The EICAR test file, built here so no file in the repository is flagged.
# shellcheck disable=SC2016 # the inner shell expands nothing either
x sh -c 'printf "%s%s" "X5O!P%@AP[4\PZX54(P^)7CC)7}\$EICAR-STANDARD-" "ANTIVIRUS-TEST-FILE!\$H+H*" >/home/blog/htdocs/eicar.com; chown blog:blog /home/blog/htdocs/eicar.com'
[ "$(x md5sum /home/blog/htdocs/eicar.com | cut -d' ' -f1)" = 44d88612fea8a8f36de82e1278abb02f ] || fail "EICAR file differs"
[ "$(api POST /api/v1/sites/blog/malware-scans)" = 202 ] || fail "start scan: $(x cat /tmp/api.out)"
run=
for _ in $(seq 1 60); do
  [ "$(api GET /api/v1/sites/blog/malware-scan)" = 200 ] || fail "site scan: $(x cat /tmp/api.out)"
  run=$(jget 'd["runs"][0]["state"]')
  case "$run" in succeeded|failed) break;; esac
  sleep 2
done
[ "$run" = succeeded ] || fail "scan did not succeed ($run): $(x cat /tmp/api.out)"
# A site with nothing unreadable in it scans without a note.
[ "$(jget 'd["runs"][0]["error"]')" = "" ] || fail "scan reported an error: $(x cat /tmp/api.out); log: $(x cat /var/log/hostashi/scan/blog.log)"
# ClamAV names signatures of its own databases NAME.UNOFFICIAL.
[ "$(jget '[f["path"]+" "+f["signature"].split(".UNOFFICIAL")[0]+" "+f["state"] for f in d["findings"]]')" = "['htdocs/eicar.com Hostashi.Test.EICAR open']" ] ||
  fail "findings: $(x cat /tmp/api.out)"
fid=$(jget 'd["findings"][0]["id"]')
[ "$(x stat -c %U /var/log/hostashi/scan/blog.log)" = root ] || fail "scan log not root's"
# The scan read the agent's list of files and reported each one: that is
# what the progress counts (ADR-0064, progress addendum).
expect_mode /var/lib/hostashi-scan "711 root:root"
expect_mode /var/lib/hostashi-scan/blog.list "640 root:blog"
x grep -qx '/home/blog/htdocs/eicar.com' /var/lib/hostashi-scan/blog.list || fail "eicar.com not in the scan list: $(x head -5 /var/lib/hostashi-scan/blog.list)"
x grep -q ': OK$' /var/log/hostashi/scan/blog.log || fail "scan log has no line per file: $(x head -5 /var/log/hostashi/scan/blog.log)"
[ "$(api POST "/api/v1/sites/blog/malware-findings/$fid/quarantine")" = 200 ] || fail "quarantine: $(x cat /tmp/api.out)"
x test ! -e /home/blog/htdocs/eicar.com || fail "quarantined file still in the site"
[ "$(x find /var/lib/hostashi-agent/quarantine/blog -name '*.bin' | wc -l)" = 1 ] || fail "nothing in the quarantine"
[ "$(api POST "/api/v1/sites/blog/malware-findings/$fid/restore")" = 200 ] || fail "restore: $(x cat /tmp/api.out)"
[ "$(x stat -c '%U:%G' /home/blog/htdocs/eicar.com)" = blog:blog ] || fail "restored file has the wrong owner"
x rm -f /home/blog/htdocs/eicar.com
# Without a flagged file, clamscan's exit code shows any file it could not
# read (exit 1 for a finding hides exit 2). PHP in a WordPress upload folder
# is no finding on its own (ADR-0103, addendum 1).
x sh -c 'mkdir -p /home/blog/htdocs/wp-content/uploads/2026 && cd /home/blog/htdocs/wp-content/uploads &&
  printf "<?php echo 1;\n" >2026/x.php && chown -R blog:blog /home/blog/htdocs/wp-content'
[ "$(api POST /api/v1/sites/blog/malware-scans)" = 202 ] || fail "start clean scan: $(x cat /tmp/api.out)"
for _ in $(seq 1 60); do
  [ "$(api GET /api/v1/sites/blog/malware-scan)" = 200 ] || fail "site scan: $(x cat /tmp/api.out)"
  run=$(jget 'd["runs"][0]["state"]')
  case "$run" in succeeded|failed) break;; esac
  sleep 2
done
[ "$run" = succeeded ] || fail "clean scan did not succeed ($run): $(x cat /tmp/api.out)"
[ "$(jget 'd["runs"][0]["error"]')" = "" ] || fail "clean scan reported an error: $(x cat /tmp/api.out); log: $(x cat /var/log/hostashi/scan/blog.log)"
[ "$(jget '[f["path"]+" "+f["signature"] for f in d["findings"] if f["state"]=="open"]')" = "[]" ] || fail "clean scan flagged a file: $(x cat /tmp/api.out)"
x rm -rf /home/blog/htdocs/wp-content

step "malware scan: real-time mode reports a new file (ADR-0064)"
# clamd starts only once the official signatures are there; the test has
# its one test signature, so a test drop-in drops that condition.
x mkdir -p /etc/systemd/system/clamav-daemon.service.d
x sh -c 'printf "[Unit]\nConditionPathExistsGlob=\nConditionPathExists=/etc/hostashi/clamav/clamd.conf\n" >/etc/systemd/system/clamav-daemon.service.d/90-test.conf'
[ "$(api PUT /api/v1/malware-scan '{"realtime":true}')" = 202 ] || fail "switch real-time on: $(x cat /tmp/api.out)"
for _ in $(seq 1 120); do
  [ "$(api GET /api/v1/malware-scan)" = 200 ] || fail "engine state: $(x cat /tmp/api.out)"
  [ "$(jget 'd["realtimeActive"]')" = True ] && break
  [ "$(jget 'd["realtime"]')" = failed ] && break
  sleep 2
done
[ "$(jget 'd["realtimeActive"]')" = True ] || fail "clamonacc not running: $(x cat /tmp/api.out); $(x journalctl --no-pager -n 30 -u clamav-daemon -u clamav-clamonacc)"
x grep -q '^OnAccessIncludePath /home/blog$' /etc/hostashi/clamav/clamd.conf || fail "blog not watched"
# The distribution's AppArmor profile only allows /etc/clamav/clamd.conf;
# its local include must add the agent's file (web3, Debian 13).
x grep -qxF '/etc/hostashi/clamav/clamd.conf r,' /etc/apparmor.d/local/usr.sbin.clamd || fail "clamd's AppArmor include lacks the config: $(x cat /etc/apparmor.d/local/usr.sbin.clamd)"
x env HOSTASHI_CLAMAV_STATE_DIR=/var/lib/hostashi-agent/clamav-install /usr/local/lib/hostashi/clamav-install check >/dev/null || fail "clamav-install check after real-time on"
# The daily upgrade takes only the ClamAV packages and keeps the mode
# working; the panel shows dpkg's version.
x systemctl is-enabled --quiet hostashi-clamav-upgrade.timer || fail "ClamAV upgrade timer not enabled"
[ "$(x systemctl show -p Unit --value hostashi-clamav-upgrade.timer)" = hostashi-clamav-install@upgrade.service ] || fail "upgrade timer starts the wrong unit"
x systemctl start hostashi-clamav-install@upgrade.service || fail "ClamAV upgrade: $(x cat /var/lib/hostashi-agent/clamav-install/install.log)"
x grep -q '^clamav-install: done: ClamAV ' /var/lib/hostashi-agent/clamav-install/install.log || fail "upgrade log: $(x cat /var/lib/hostashi-agent/clamav-install/install.log)"
[ "$(api GET /api/v1/malware-scan)" = 200 ] || fail "engine state after upgrade: $(x cat /tmp/api.out)"
# shellcheck disable=SC2016 # ${Version} is dpkg-query's field
[ "$(jget 'd["version"]')" = "$(x dpkg-query -W -f='${Version}' clamav)" ] || fail "panel version is not dpkg's: $(x cat /tmp/api.out)"
x cp /etc/apparmor.d/local/usr.sbin.clamd /tmp/aa.keep
x sh -c 'printf "# admin\n" >/etc/apparmor.d/local/usr.sbin.clamd'
if x env HOSTASHI_CLAMAV_STATE_DIR=/var/lib/hostashi-agent/clamav-install /usr/local/lib/hostashi/clamav-install check >/dev/null; then fail "check missed the AppArmor block"; fi
# The package's postinst runs the upgrade without apt (dpkg holds the
# lock): it must put the block back without apt and keep the admin's lines
# (web3, 0.8.0 -> 0.9.0).
out=$(x /opt/hostashi/install.sh upgrade --binary /opt/hostashi/hostashi 2>&1) || fail "upgrade without the AppArmor block: $out"
x grep -qxF '/etc/hostashi/clamav/clamd.conf r,' /etc/apparmor.d/local/usr.sbin.clamd || fail "upgrade did not put the AppArmor block back: $(x cat /etc/apparmor.d/local/usr.sbin.clamd)"
x grep -qxF '# admin' /etc/apparmor.d/local/usr.sbin.clamd || fail "upgrade dropped the admin's AppArmor lines"
x env HOSTASHI_CLAMAV_STATE_DIR=/var/lib/hostashi-agent/clamav-install /usr/local/lib/hostashi/clamav-install check >/dev/null || fail "clamav-install check after the upgrade repair"
# A missing package still needs apt: the upgrade names it.
x dpkg --remove --force-depends clamdscan >/dev/null 2>&1 || fail "cannot remove clamdscan for the test"
rc=0; out=$(x /opt/hostashi/install.sh upgrade --binary /opt/hostashi/hostashi 2>&1) || rc=$?
{ [ "$rc" != 0 ] && grep -q 'clamdscan not installed' <<<"$out"; } || fail "upgrade without clamdscan did not name it (rc $rc): $out"
x apt-get -o DPkg::Lock::Timeout=600 -y -qq --no-install-recommends install clamdscan >/dev/null || fail "cannot reinstall clamdscan"
x cp /tmp/aa.keep /etc/apparmor.d/local/usr.sbin.clamd
# The unit systemd runs, after all drop-ins, must not move files.
onacc_exec="$(x systemctl show -p ExecStart --value clamav-clamonacc.service)"
case "$onacc_exec" in *--fdpass*) ;; *) fail "clamonacc does not run from the Hostashi drop-in: $onacc_exec";; esac
case "$onacc_exec" in *--move*) fail "clamonacc would move files: $onacc_exec";; esac
# The distribution's ExecStop kills clamonacc with SIGKILL; a stop must
# still leave the unit inactive, not failed (CheckMK reported it CRIT).
x systemctl stop clamav-clamonacc.service
! x systemctl is-failed --quiet clamav-clamonacc.service || fail "stopping clamonacc left it failed: $(x systemctl status --no-pager clamav-clamonacc.service)"
x systemctl start clamav-clamonacc.service || fail "cannot start clamonacc again"
# shellcheck disable=SC2016 # the inner shell expands nothing either
x sh -c 'printf "%s%s" "X5O!P%@AP[4\PZX54(P^)7CC)7}\$EICAR-STANDARD-" "ANTIVIRUS-TEST-FILE!\$H+H*" >/home/blog/htdocs/new.com; chown blog:blog /home/blog/htdocs/new.com'
found=
for _ in $(seq 1 60); do
  [ "$(api GET /api/v1/sites/blog/malware-scan)" = 200 ] || fail "site scan: $(x cat /tmp/api.out)"
  found=$(jget '[f["state"] for f in d["findings"] if f["path"] == "htdocs/new.com"]')
  [ "$found" = "['open']" ] && break
  sleep 2
done
[ "$found" = "['open']" ] || fail "real-time mode did not report the new file: $(x cat /tmp/api.out); $(x cat /var/log/hostashi/scan/realtime.log)"
[ "$(jget 'd["runs"][0]["source"]')" = realtime ] || fail "no real-time run: $(x cat /tmp/api.out)"
x test -e /home/blog/htdocs/new.com || fail "the real-time mode moved the file"
# A scan now goes through clamd with clamdscan.
[ "$(api POST /api/v1/sites/blog/malware-scans)" = 202 ] || fail "start scan: $(x cat /tmp/api.out)"
for _ in $(seq 1 60); do
  [ "$(api GET /api/v1/sites/blog/malware-scan)" = 200 ] || fail "site scan: $(x cat /tmp/api.out)"
  run=$(jget '[r["state"] for r in d["runs"] if r["source"] == "panel"][0]')
  case "$run" in succeeded|failed) break;; esac
  sleep 2
done
[ "$run" = succeeded ] || fail "clamdscan run did not succeed ($run): $(x cat /tmp/api.out)"
[ "$(jget '[r["found"] for r in d["runs"] if r["source"] == "panel"][0]')" = 1 ] ||
  fail "clamdscan run did not flag new.com: $(x cat /tmp/api.out); log: $(x cat /var/log/hostashi/scan/blog.log)"
expect_mode /etc/hostashi-scan "711 root:root"
expect_mode /etc/hostashi-scan/blog.conf "644 root:root"
x grep -q 'clamdscan .*--stream' /etc/systemd/system/hostashi-scan@blog.service.d/60-hostashi-scan.conf || fail "scan did not stream through clamdscan"
# Without a flagged file, a scan through clamd reports no error either.
x rm -f /home/blog/htdocs/new.com
[ "$(api POST /api/v1/sites/blog/malware-scans)" = 202 ] || fail "start scan: $(x cat /tmp/api.out)"
for _ in $(seq 1 60); do
  [ "$(api GET /api/v1/sites/blog/malware-scan)" = 200 ] || fail "site scan: $(x cat /tmp/api.out)"
  run=$(jget '[r["state"] for r in d["runs"] if r["source"] == "panel"][0]')
  case "$run" in succeeded|failed) break;; esac
  sleep 2
done
[ "$run" = succeeded ] || fail "clean clamdscan run did not succeed ($run): $(x cat /tmp/api.out)"
[ "$(jget '[r["error"] for r in d["runs"] if r["source"] == "panel"][0]')" = "" ] ||
  fail "clean clamdscan run reported an error: $(x cat /tmp/api.out); log: $(x cat /var/log/hostashi/scan/blog.log)"
x rm -f /etc/systemd/system/clamav-daemon.service.d/90-test.conf
[ "$(api PUT /api/v1/malware-scan '{"on":false}')" = 202 ] || fail "switch the scan off: $(x cat /tmp/api.out)"
for _ in $(seq 1 120); do
  [ "$(api GET /api/v1/malware-scan)" = 200 ] || fail "engine state: $(x cat /tmp/api.out)"
  state=$(jget 'd["state"]')
  case "$state" in off|failed) break;; esac
  sleep 2
done
[ "$state" = off ] || fail "ClamAV not off ($state): $(x cat /tmp/api.out)"
# shellcheck disable=SC2016 # a dpkg-query format, not a shell expansion
! x dpkg-query -W -f='${Status}' clamav 2>/dev/null | grep 'install ok installed' >/dev/null || fail "clamav still installed"
# shellcheck disable=SC2016 # a dpkg-query format, not a shell expansion
! x dpkg-query -W -f='${Status}' clamav-daemon 2>/dev/null | grep 'install ok installed' >/dev/null || fail "clamav-daemon still installed"
x test ! -e /etc/systemd/system/clamav-clamonacc.service.d/50-hostashi.conf || fail "clamonacc drop-in left"
for u in clamav-clamonacc.service clamav-daemon.service; do
  ! x systemctl is-failed --quiet "$u" || fail "$u left in the failed state"
done
x rm -rf /etc/systemd/system/clamav-freshclam.service.d
x systemctl daemon-reload

step "mail: script and unit only, Postfix on demand (ADR-0097)"
expect_mode /usr/local/lib/hostashi/mail-install "755 root:root"
expect_mode /var/lib/hostashi-agent/mail-install "700 root:root"
expect_mode /etc/systemd/system/hostashi-mail-install@.service "644 root:root"
! x dpkg-query -W postfix >/dev/null 2>&1 || fail "Postfix installed before a site turned mail on"
if x systemctl start hostashi-mail-install@purge.service 2>/dev/null; then fail "the mail install unit accepted the instance purge"; fi
x systemctl reset-failed hostashi-mail-install@purge.service 2>/dev/null || true

step "mail: Postfix installs send-only and locked down (ADR-0097)"
x systemctl start hostashi-mail-install@install.service || fail "Postfix install: $(x cat /var/lib/hostashi-agent/mail-install/install.log)"
[ "$(x cat /var/lib/hostashi-agent/mail-install/state)" = on ] || fail "mail state not on"
x env HOSTASHI_MAIL_STATE_DIR=/var/lib/hostashi-agent/mail-install /usr/local/lib/hostashi/mail-install check || fail "mail-install check after install"
x systemctl is-active --quiet postfix.service || fail "postfix not running"
# One listener, on 127.0.0.1:10025; nothing on port 25 or a public address.
x bash -c 'exec 3<>/dev/tcp/127.0.0.1/10025' 2>/dev/null || fail "Postfix does not listen on 127.0.0.1:10025"
if x bash -c 'exec 3<>/dev/tcp/127.0.0.1/25' 2>/dev/null; then fail "something listens on port 25"; fi
x grep -qx 'mydestination =' /etc/postfix/main.cf || fail "Postfix delivers locally: $(x cat /etc/postfix/main.cf)"
# Nobody may use Postfix's own sendmail, root included.
if x sh -c 'printf "Subject: t\n\nt\n" | timeout 10 /usr/sbin/sendmail -t test@example.com' 2>/dev/null; then fail "Postfix's sendmail accepted mail"; fi
# A changed main.cf is put back by the installer, without apt (postinst).
x sh -c 'echo "relayhost = evil.example" >>/etc/postfix/main.cf'
if x env HOSTASHI_MAIL_STATE_DIR=/var/lib/hostashi-agent/mail-install /usr/local/lib/hostashi/mail-install check >/dev/null; then fail "check missed a changed main.cf"; fi
out=$(x /opt/hostashi/install.sh upgrade --binary /opt/hostashi/hostashi 2>&1) || fail "upgrade with a changed main.cf: $out"
x env HOSTASHI_MAIL_STATE_DIR=/var/lib/hostashi-agent/mail-install /usr/local/lib/hostashi/mail-install check || fail "upgrade did not repair main.cf"
x systemctl start hostashi-mail-install@remove.service || fail "Postfix remove: $(x cat /var/lib/hostashi-agent/mail-install/install.log)"
# shellcheck disable=SC2016 # a dpkg-query format, not a shell expansion
! x dpkg-query -W -f='${Status}' postfix 2>/dev/null | grep 'install ok installed' >/dev/null || fail "postfix still installed"
[ "$(x cat /var/lib/hostashi-agent/mail-install/state)" = off ] || fail "mail state not off"
x test ! -e /var/spool/postfix || fail "Postfix queue left behind"

step "changed setting is applied and the panel restarts"
out=$(x /opt/hostashi/install.sh apply --yes --binary /opt/hostashi/hostashi --no-firewall --panel-domain other.example.com)
echo "$out"
grep -q 'apply.*config' <<<"$out" || fail "config change not applied"
[ "$(x systemctl is-active hostashi.service)" = active ] || fail "panel did not come back after the change"
x grep -q 'HOSTASHI_PUBLIC_URL=https://other.example.com' /etc/hostashi/hostashi.env || fail "env file not updated"

body=$(x curl -fsS -H 'Host: blog.example.com' http://127.0.0.1/)
[ "$body" = "hello from blog" ] || fail "site gone after the agent restarted: '$body'"

step "remove the site"
x /usr/bin/hostashi site delete blog
x /usr/bin/hostashi site list | grep $'^blog\t' >/dev/null && fail "deleted site still listed"
body=$(x curl -sS -H 'Host: blog.example.com' http://127.0.0.1/ 2>/dev/null || true)
[ "$body" != "hello from blog" ] || fail "deleted site still served"
x test ! -e /home/blog || fail "site home still there"
x test ! -e /etc/systemd/system/hostashi-files@blog.service.d || fail "file manager drop-in left"
x test ! -e /run/hostashi-files/blog.sock || fail "file manager socket left"

step "fail2ban reads the panel's failed logins"
for j in sshd hostashi-panel hostashi-site-auth recidive; do
  x fail2ban-client status "$j" >/dev/null || fail "fail2ban jail $j is not running"
done
# No site rate-limits wp-login.php yet, so there is no WordPress login jail.
x test ! -e /etc/fail2ban/jail.d/hostashi-wp-login.local || fail "WordPress login jail without a WordPress site"
expect_mode /etc/fail2ban/jail.d/hostashi.conf "644 root:root"
expect_mode /etc/fail2ban/filter.d/hostashi-panel.conf "644 root:root"
expect_mode /etc/fail2ban/fail2ban.d/hostashi.conf "644 root:root"
expect_mode /etc/fail2ban/action.d/hostashi-nftables.conf "644 root:root"
[ "$(api POST /api/v1/auth/login '{"username":"kim","password":"not-the-password-1"}')" = 401 ] || fail "wrong password: $(x cat /tmp/api.out)"
sleep 1
x sh -c 'journalctl -u hostashi.service -o cat --no-pager | grep auth.failed' || fail "no auth.failed line in the journal"
# The filter must match exactly that line; loopback is matched here and only
# ignored by the jail (ignoreip), so the regex test sees it.
f2b=$(x fail2ban-regex systemd-journal hostashi-panel)
grep -E '^Lines: ' <<<"$f2b"
grep -Eq '^Lines: [0-9]+ lines, 0 ignored, [1-9][0-9]* matched' <<<"$f2b" || fail "fail2ban filter does not match the panel's line"
[ "$(api POST /api/v1/sites '{"name":"shop","domains":["shop.example.com"]}')" = 201 ] || fail "create site: $(x cat /tmp/api.out)"
x sh -c 'echo "hello from shop" >/home/shop/htdocs/index.html'
body=$(x curl -fsS -H 'Host: shop.example.com' http://127.0.0.1/)
[ "$body" = "hello from shop" ] || fail "API site answered '$body'"
[ "$(api PUT /api/v1/sites/shop/domains '{"domains":["www.shop.example.com"]}')" = 200 ] || fail "set domains: $(x cat /tmp/api.out)"
body=$(x curl -fsS -H 'Host: www.shop.example.com' http://127.0.0.1/)
[ "$body" = "hello from shop" ] || fail "new domain answered '$body'"
[ "$(api DELETE /api/v1/sites/shop)" = 204 ] || fail "delete site: $(x cat /tmp/api.out)"
x test ! -e /home/shop || fail "API site home still there"

step "a PHP site through the panel API"
[ "$(api GET /api/v1/php/versions)" = 200 ] || fail "php versions: $(x cat /tmp/api.out)"
ver=$(x cat /tmp/api.out | sed -n 's/.*"installed":\["\([0-9.]*\)".*/\1/p')
[ -n "$ver" ] || fail "no PHP version installed: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites "{\"name\":\"wp\",\"php\":\"$ver\",\"domains\":[\"wp.example.com\"]}")" = 201 ] ||
  fail "create PHP site: $(x cat /tmp/api.out)"
x systemctl is-active --quiet "hostashi-php-$ver@wp.service" || fail "PHP unit of the site not running"
x systemctl is-enabled --quiet "hostashi-php-$ver@wp.service" || fail "PHP unit of the site not enabled"
# The services page reads the units over the system bus.
[ "$(api GET /api/v1/services)" = 200 ] || fail "services: $(x cat /tmp/api.out)"
x cat /tmp/api.out | python3 -c '
import json, sys
rows = {(r["id"], r.get("site", "")): r for r in json.load(sys.stdin)["services"]}
php, nginx = rows[("php", "wp")], rows[("nginx", "")]
assert php["installed"] and php["active"] == "active" and php["unitFile"] == "enabled" and php["mainPid"] > 0, php
assert nginx["active"] == "active" and nginx["sub"] == "running" and nginx["activeSince"], nginx
' || fail "services list: $(x cat /tmp/api.out)"
[ "$(x stat -c '%a %U:%G' /run/hostashi-php/wp/php-fpm.sock)" = "660 wp:www-data" ] || fail "PHP socket has the wrong owner or mode"
# The master sees only its own site's home (ADR-0033); another home on the
# server stays hidden.
x install -d -m 0750 /home/probe-other
homes=$(x sh -c "ls -A /proc/\$(systemctl show -p MainPID --value hostashi-php-$ver@wp.service)/root/home")
x rmdir /home/probe-other
[ "$homes" = wp ] || fail "PHP master of wp sees these homes: $homes"
exposure "hostashi-php-$ver@wp.service" 3.0
# The worker runs as the site user and cannot read outside its home and /tmp.
xi runuser -u wp -- sh -c 'cat >/home/wp/htdocs/index.php' <<'PHP'
<?php
echo "php ", PHP_MAJOR_VERSION, ".", PHP_MINOR_VERSION, " user ", posix_getpwuid(posix_geteuid())["name"];
echo @file_get_contents("/etc/hostname") === false ? " jailed" : " open";
PHP
body=$(x curl -fsS -H 'Host: wp.example.com' http://127.0.0.1/some/pretty/url)
[ "$body" = "php $ver user wp jailed" ] || fail "PHP site answered '$body'"
# PHP settings (ADR-0049): the pool's defaults reach PHP, nginx follows
# post_max_size, and a 2 MiB upload (above nginx's 1 MiB default) arrives.
xi runuser -u wp -- sh -c 'cat >/home/wp/htdocs/ini.php' <<'PHP'
<?php
echo ini_get("memory_limit"), " ", ini_get("upload_max_filesize"), " ", ini_get("date.timezone"), " ", strlen(file_get_contents("php://input"));
PHP
x sh -c 'head -c 2097152 /dev/zero >/tmp/upload.bin'
body=$(x curl -fsS -H 'Host: wp.example.com' -H 'Content-Type: application/octet-stream' --data-binary @/tmp/upload.bin http://127.0.0.1/ini.php)
[ "$body" = "256M 64M UTC 2097152" ] || fail "PHP settings or upload: '$body'"
x rm -f /home/wp/htdocs/ini.php /tmp/upload.bin
# Site code may create setgid folders (ADR-0033 Addendum 1): TYPO3 does by
# default (folderCreateMask 2775), and RestrictSUIDSGID made mkdir and
# chmod with that mode fail with EPERM.
xi runuser -u wp -- sh -c 'cat >/home/wp/htdocs/sgid.php' <<'PHP'
<?php
umask(0002);
$d = __DIR__ . "/sgid-probe/a/b";
// mkdir drops the setgid bit itself; TYPO3 then sets it with chmod.
if (!@mkdir($d, 02775, true)) { echo "mkdir refused"; exit; }
echo @chmod($d, 02775) ? sprintf("%o", fileperms($d) & 07777) : "chmod refused";
PHP
body=$(x curl -fsS -H 'Host: wp.example.com' http://127.0.0.1/sgid.php)
[ "$body" = 2775 ] || fail "PHP could not create a setgid folder: '$body'"
x rm -rf /home/wp/htdocs/sgid.php /home/wp/htdocs/sgid-probe
# The file manager through the panel (ADR-0040): the panel, without root
# and in its own user namespace, reaches the helper's socket, and the
# helper writes as the site user.
[ "$(api GET '/api/v1/sites/wp/files?path=htdocs')" = 200 ] || fail "file list through the panel: $(x cat /tmp/api.out)"
x grep -q '"name":"index.php"' /tmp/api.out || fail "panel file list lacks index.php: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/wp/files/touch '{"path":"htdocs/from-panel.txt"}')" = 200 ] || fail "file create through the panel: $(x cat /tmp/api.out)"
expect_mode /home/wp/htdocs/from-panel.txt "644 wp:wp"
[ "$(api POST /api/v1/sites/wp/files/delete '{"paths":["htdocs/from-panel.txt"]}')" = 200 ] || fail "file delete through the panel: $(x cat /tmp/api.out)"
x test ! -e /home/wp/htdocs/from-panel.txt || fail "file deleted through the panel is still there"
# The helper runs as wp until it is idle; the SSH checks below expect no
# process of wp outside PHP, so it is stopped here.
x systemctl stop hostashi-files@wp.service
# A PHP package update replaces the binary under the running master; the
# dpkg hook (ADR-0033) restarts the site's unit, the package's own unit
# stays off.
pid=$(x systemctl show -p MainPID --value "hostashi-php-$ver@wp.service")
x env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --reinstall "php$ver-fpm" >/dev/null || fail "reinstall of php$ver-fpm failed"
new=$pid
for _ in $(seq 1 30); do
  new=$(x systemctl show -p MainPID --value "hostashi-php-$ver@wp.service")
  [ "$new" != "$pid" ] && [ "$new" != 0 ] && x systemctl is-active --quiet "hostashi-php-$ver@wp.service" && break
  sleep 1
done
[ "$new" != "$pid" ] || fail "PHP master of wp not restarted after the update (pid $pid)"
if x grep -Eq ' /usr/[^ ]+ \(deleted\)$' "/proc/$new/maps"; then fail "restarted PHP master still maps a replaced file"; fi
if x systemctl is-active --quiet "php$ver-fpm.service"; then fail "package unit php$ver-fpm started by the update"; fi
body=$(x curl -fsS -H 'Host: wp.example.com' http://127.0.0.1/some/pretty/url)
[ "$body" = "php $ver user wp jailed" ] || fail "PHP site answered '$body' after the update"
# The object cache through the panel (ADR-0045): the site's PHP-FPM, in
# its own sandbox, reaches its Valkey over the socket.
[ "$(api PUT /api/v1/sites/wp/object-cache '{"enabled":true}')" = 200 ] || fail "object cache on: $(x cat /tmp/api.out)"
x systemctl is-active --quiet hostashi-valkey@wp.service || fail "cache unit of wp not running"
[ "$(x systemctl show -P Slice hostashi-valkey@wp.service)" = hostashi-site-wp.slice ] || fail "cache of wp is not in its slice"
xi runuser -u wp -- sh -c 'cat >/home/wp/htdocs/cache.php' <<'PHP'
<?php
$r = new Redis();
$r->connect('/run/hostashi-valkey/wp/valkey.sock');
if (($_GET['op'] ?? '') === 'set') { $r->set('k', 'cached'); }
echo $r->get('k') ?: 'empty', ' ', $r->info('memory')['maxmemory'];
PHP
body=$(x curl -fsS -H 'Host: wp.example.com' 'http://127.0.0.1/cache.php?op=set')
[ "$body" = "cached 67108864" ] || fail "PHP of wp got '$body' from its cache"
[ "$(api POST /api/v1/sites/wp/object-cache/flush)" = 200 ] || fail "flush: $(x cat /tmp/api.out)"
body=$(x curl -fsS -H 'Host: wp.example.com' http://127.0.0.1/cache.php)
[ "$body" = "empty 67108864" ] || fail "cache of wp not empty after a flush: '$body'"
[ "$(api PUT /api/v1/sites/wp/object-cache/size '{"memoryMb":128}')" = 200 ] || fail "cache size: $(x cat /tmp/api.out)"
body=$(x curl -fsS -H 'Host: wp.example.com' http://127.0.0.1/cache.php)
[ "$body" = "empty 134217728" ] || fail "cache of wp not resized: '$body'"
exposure hostashi-valkey@wp.service 1.0
[ "$(api PUT /api/v1/sites/wp/object-cache '{"enabled":false}')" = 200 ] || fail "object cache off: $(x cat /tmp/api.out)"
x systemctl is-active --quiet hostashi-valkey@wp.service && fail "cache unit of wp still running after off"
x test ! -e /var/lib/hostashi-agent/valkey/wp.conf || fail "cache config of wp left after off"
x rm -f /home/wp/htdocs/cache.php
# Metrics (ADR-0022): off by default, then on with a metrics:read token.
# php_up comes from the unit's cgroup, which checks the slice path.
[ "$(x curl -sS -o /dev/null -w '%{http_code}' http://127.0.0.1:8080/metrics)" = 404 ] || fail "metrics on by default"
[ "$(api PUT /api/v1/settings/metrics '{"enabled":true}')" = 200 ] || fail "metrics on: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/tokens '{"name":"prometheus","scopes":["metrics:read"],"expiresInDays":1}')" = 201 ] || fail "metrics token: $(x cat /tmp/api.out)"
mtok=$(x sed -n 's/.*"token":"\([^"]*\)".*/\1/p' /tmp/api.out)
metrics=$(x curl -fsS -H "Authorization: Bearer $mtok" http://127.0.0.1:8080/metrics) || fail "scrape failed"
grep -qx "hostashi_site_php_up{php_version=\"$ver\",site=\"wp\"} 1" <<<"$metrics" ||
  fail "no php_up for wp: $(grep hostashi_site_ <<<"$metrics" || true)"
grep -q '^hostashi_agent_ops_total{op="web.apply",result="ok"}' <<<"$metrics" || fail "no agent op series"
grep '^hostashi_site_php_memory_bytes' <<<"$metrics" || echo "note: no PHP memory series (no memory controller here)"
[ "$(api PUT /api/v1/settings/metrics '{"enabled":false}')" = 200 ] || fail "metrics off: $(x cat /tmp/api.out)"
# The site's PHP runs in its slice, and the slice takes the limits (ADR-0015).
phpcg=$(x systemctl show -p ControlGroup --value "hostashi-php-$ver@wp.service")
[ "$phpcg" = "/hostashi.slice/hostashi-site.slice/hostashi-site-wp.slice/hostashi-php-$ver@wp.service" ] || fail "PHP unit not in the site slice: $phpcg"
# PHP of a new site cannot start programs (ADR-0033); the switch per site
# allows it and takes it back.
xi runuser -u wp -- sh -c 'cat >/home/wp/htdocs/prog.php' <<'PHP'
<?php
echo function_exists("exec") ? "exec on" : "exec off";
PHP
prog() { x curl -fsS -H 'Host: wp.example.com' http://127.0.0.1/prog.php; }
# prog_is WANT: the reload of the pool takes a moment to reach new workers.
prog_is() { local _i; for _i in $(seq 1 10); do [ "$(prog)" = "$1" ] && return 0; sleep 0.5; done; return 1; }
prog_is "exec off" || fail "new site may start programs: $(prog)"
[ "$(api PUT /api/v1/sites/wp/php-programs '{"enabled":true}')" = 200 ] || fail "allow programs: $(x cat /tmp/api.out)"
prog_is "exec on" || fail "programs still off after allowing them: $(prog)"
[ "$(api PUT /api/v1/sites/wp/php-programs '{"enabled":false}')" = 200 ] || fail "forbid programs: $(x cat /tmp/api.out)"
prog_is "exec off" || fail "programs still on after forbidding them: $(prog)"
# The panel gave the new site the default preset; custom values through
# the API reach the slice and the PHP pool.
[ "$(api GET /api/v1/sites/wp/limits)" = 200 ] || fail "site limits: $(x cat /tmp/api.out)"
x grep -q '"set":true,"preset":"small"' /tmp/api.out || fail "new site has no default preset: $(x cat /tmp/api.out)"
x grep -q '"applyError":""' /tmp/api.out || fail "default limits not applied: $(x cat /tmp/api.out)"
x grep -qx 'pm.max_children = 5' /var/lib/hostashi-agent/php/wp.conf || fail "default workers not in the pool"
[ "$(api PUT /api/v1/sites/wp/limits '{"custom":{"diskBytes":1073741824,"diskInodes":10000,"memoryBytes":536870912,"phpWorkers":7,"tasks":96,"cpuPriority":"low"}}')" = 200 ] ||
  fail "custom limits: $(x cat /tmp/api.out)"
x grep -qx 'pm.max_children = 7' /var/lib/hostashi-agent/php/wp.conf || fail "custom workers not in the pool"
x systemctl is-active --quiet "hostashi-php-$ver@wp.service" || fail "PHP unit not running after the worker change"
for p in MemoryMax=536870912 TasksMax=96 CPUWeight=50; do
  [ "$(x systemctl show -p "${p%%=*}" --value hostashi-site-wp.slice)" = "${p#*=}" ] || fail "slice ${p%%=*} not ${p#*=} after the API change"
done
# SSH sessions of the site user run in its user slice, which gets the same
# limits through a drop-in (ADR-0015, ADR-0032).
wpuid=$(x id -u wp)
expect_mode "/etc/systemd/system/user-$wpuid.slice.d/10-hostashi.conf" "644 root:root"
for p in MemoryMax=536870912 TasksMax=96 CPUWeight=50; do
  [ "$(x systemctl show -p "${p%%=*}" --value "user-$wpuid.slice")" = "${p#*=}" ] || fail "user slice ${p%%=*} not ${p#*=}"
done
# The CLI changes single values through the API; the others stay
# (ADR-0058).
x /usr/bin/hostashi site limits wp memory=268435456 tasks=64 cpu-priority=high >/dev/null || fail "limits through the CLI"
lim=$(x /usr/bin/hostashi site limits wp) || fail "limits not read back"
case "$lim" in
  "preset=custom memory=268435456 tasks=64 cpu-priority=high cpu-quota=0 disk=1073741824 inodes=10000 php-workers=7 "*) ;;
  *) fail "limits read back: $lim" ;;
esac
for p in MemoryMax=268435456 MemoryHigh=241591905 TasksMax=64 CPUWeight=200; do
  [ "$(x systemctl show -p "${p%%=*}" --value hostashi-site-wp.slice)" = "${p#*=}" ] || fail "slice ${p%%=*} not ${p#*=}"
done
sl=/sys/fs/cgroup/hostashi.slice/hostashi-site.slice/hostashi-site-wp.slice
for f in memory.max=268435456 pids.max=64 cpu.weight=200; do
  if x test -e "$sl/${f%%=*}"; then
    [ "$(x cat "$sl/${f%%=*}")" = "${f#*=}" ] || fail "$sl/${f%%=*} is $(x cat "$sl/${f%%=*}"), want ${f#*=}"
  else
    echo "note: no ${f%%=*} in the container's cgroup (controller not delegated)"
  fi
done
# PHP off: the pool goes away and PHP source is never sent.
[ "$(api PUT /api/v1/sites/wp/php '{"php":""}')" = 200 ] || fail "PHP off: $(x cat /tmp/api.out)"
! x systemctl is-active --quiet "hostashi-php-$ver@wp.service" || fail "PHP unit still running after PHP off"
code=$(x curl -sS -o /dev/null -w '%{http_code}' -H 'Host: wp.example.com' http://127.0.0.1/index.php)
[ "$code" = 403 ] || fail "index.php without PHP answered $code"
[ "$(api PUT /api/v1/sites/wp/php "{\"php\":\"$ver\"}")" = 200 ] || fail "PHP on again: $(x cat /tmp/api.out)"
body=$(x curl -fsS -H 'Host: wp.example.com' http://127.0.0.1/)
[ "$body" = "php $ver user wp jailed" ] || fail "PHP site answered '$body' after PHP on"
# The distribution's own FPM service stays off.
! x systemctl is-active --quiet "php$ver-fpm.service" || fail "distribution php$ver-fpm is running"

step "Page cache of a PHP site (ADR-0046)"
xi runuser -u wp -- sh -c 'cat >/home/wp/htdocs/now.php' <<'PHP'
<?php
echo hrtime(true);
PHP
xcache() { x curl -sS -o /dev/null -D - -H 'Host: wp.example.com' "$@" | tr -d '\r' | sed -n 's/^x-cache: //Ip'; }
[ "$(api PUT /api/v1/sites/wp/page-cache '{"enabled":true,"preset":"php","minutes":10,"exclude":["/fresh*"]}')" = 200 ] ||
  fail "page cache on: $(x cat /tmp/api.out)"
expect_mode /home/.hostashi-cache "711 root:root"
expect_mode /home/.hostashi-cache/wp "700 www-data:www-data"
[ "$(xcache http://127.0.0.1/now.php)" = MISS ] || fail "first request not a MISS"
[ "$(xcache http://127.0.0.1/now.php)" = HIT ] || fail "second request not a HIT"
a=$(x curl -fsS -H 'Host: wp.example.com' http://127.0.0.1/now.php)
b=$(x curl -fsS -H 'Host: wp.example.com' http://127.0.0.1/now.php)
[ "$a" = "$b" ] || fail "cached page changed: $a $b"
[ "$(xcache -H 'Cookie: session=1' http://127.0.0.1/now.php)" = BYPASS ] || fail "request with a cookie used the cache"
[ "$(xcache http://127.0.0.1/fresh/page)" = BYPASS ] || fail "excluded path used the cache"
# The site user can neither list nor read the cached pages.
if x runuser -u wp -- ls /home/.hostashi-cache/wp >/dev/null 2>&1; then fail "site user can list the page cache"; fi
[ "$(api POST /api/v1/sites/wp/page-cache/purge)" = 204 ] || fail "purge: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/wp/page-cache/purge)" = 429 ] || fail "second purge not rate limited"
[ "$(xcache http://127.0.0.1/now.php)" = MISS ] || fail "purged cache still answered"
expect_mode /home/.hostashi-cache/wp "700 www-data:www-data"
[ "$(api GET /api/v1/doctor)" = 200 ] || fail "doctor: $(x cat /tmp/api.out)"
if x grep -q '"site.pagecache"[^}]*"fail"' /tmp/api.out; then fail "doctor finds the page cache broken: $(x cat /tmp/api.out)"; fi
[ "$(api PUT /api/v1/sites/wp/page-cache '{"enabled":false,"preset":"php","minutes":10}')" = 200 ] ||
  fail "page cache off: $(x cat /tmp/api.out)"
if x test -e /home/.hostashi-cache/wp; then fail "cache directory left after switching off"; fi
[ -z "$(xcache http://127.0.0.1/now.php)" ] || fail "X-Cache sent without a page cache"

step "Page cache purge signal of WordPress sites (ADR-0080 part 4)"
# With the WordPress rules the agent watches ~/.hostashi/purge: a write by
# the site user empties the cache at once, a flood of writes only every
# few seconds, and a link or a directory there changes nothing for root.
[ "$(api PUT /api/v1/sites/wp/page-cache '{"enabled":true,"preset":"wordpress","minutes":10}')" = 200 ] ||
  fail "page cache with WordPress rules on: $(x cat /tmp/api.out)"
x systemctl is-active --quiet hostashi-pagecache-purge@wp.path || fail "purge path unit not running"
x grep -qx 'PathChanged=/home/wp/.hostashi/purge' /etc/systemd/system/hostashi-pagecache-purge@wp.path.d/50-hostashi-purge.conf ||
  fail "purge path unit watches the wrong file"
[ "$(xcache http://127.0.0.1/now.php)" = MISS ] || fail "first request not a MISS"
[ "$(xcache http://127.0.0.1/now.php)" = HIT ] || fail "second request not a HIT"
x runuser -u wp -- sh -c 'mkdir -p /home/wp/.hostashi && echo 1 >/home/wp/.hostashi/purge'
purged=no
for _ in $(seq 1 20); do
  [ "$(xcache http://127.0.0.1/now.php)" = MISS ] && { purged=yes; break; }
  sleep 0.5
done
[ "$purged" = yes ] || { x journalctl --no-pager -u hostashi-pagecache-purge@wp.service -n 20 || true; fail "signal did not purge the cache"; }
# A flood: many writes, few purges, and the path unit keeps watching.
# shellcheck disable=SC2016 # expands in the site user's shell
x runuser -u wp -- sh -c 'for i in $(seq 1 50); do echo $i >/home/wp/.hostashi/purge; done'
sleep 7
x systemctl is-active --quiet hostashi-pagecache-purge@wp.path || fail "purge path unit stopped after a flood"
! x systemctl is-failed --quiet hostashi-pagecache-purge@wp.service || fail "purge failed: $(x journalctl --no-pager -u hostashi-pagecache-purge@wp.service -n 20)"
runs=$(x journalctl --no-pager -o cat -u hostashi-pagecache-purge@wp.service | grep -c "^Starting" || true)
[ "$runs" -le 12 ] || fail "flood started the purge $runs times"
# A link to a root file and a directory instead of the file.
x runuser -u wp -- sh -c 'rm -f /home/wp/.hostashi/purge && ln -s /etc/shadow /home/wp/.hostashi/purge && touch -h /home/wp/.hostashi/purge'
sleep 6
x runuser -u wp -- sh -c 'rm -f /home/wp/.hostashi/purge && mkdir /home/wp/.hostashi/purge'
sleep 6
x runuser -u wp -- sh -c 'rmdir /home/wp/.hostashi/purge'
x systemctl is-active --quiet hostashi-pagecache-purge@wp.path || fail "purge path unit stopped after a link or directory"
[ "$(api PUT /api/v1/sites/wp/page-cache '{"enabled":false,"preset":"wordpress","minutes":10}')" = 200 ] ||
  fail "page cache off: $(x cat /tmp/api.out)"
! x systemctl is-active --quiet hostashi-pagecache-purge@wp.path || fail "purge path unit still running without a page cache"
x test ! -e /etc/systemd/system/hostashi-pagecache-purge@wp.path.d || fail "purge drop-in left"

step "SSH keys through the panel API (ADR-0032)"
x sh -c 'mkdir -p /run/sshd /root/t && rm -f /root/t/k && ssh-keygen -q -t ed25519 -N "" -C kim@laptop -f /root/t/k'
pub=$(x cat /root/t/k.pub)
[ "$(api POST /api/v1/sites/wp/ssh-keys "{\"label\":\"laptop\",\"access\":\"shell\",\"public\":\"$pub\"}")" = 201 ] || fail "add SSH key: $(x cat /tmp/api.out)"
keyid=$(x sed -n 's/^{"id":\([0-9]*\),.*/\1/p' /tmp/api.out)
expect_mode /etc/hostashi-ssh/keys/wp "644 root:root"
x grep -q "^restrict,pty $(cut -d' ' -f1,2 <<<"$pub") laptop\$" /etc/hostashi-ssh/keys/wp || fail "key file: $(x cat /etc/hostashi-ssh/keys/wp)"
[ "$(x getent passwd wp | cut -d: -f7)" = /bin/bash ] || fail "shell key did not give wp a login shell"
[ "$(api GET /api/v1/ssh/host-keys)" = 200 ] || fail "host keys: $(x cat /tmp/api.out)"
x grep -q '"type":"ssh-ed25519","fingerprint":"SHA256:' /tmp/api.out || fail "no ed25519 host key: $(x cat /tmp/api.out)"
x /usr/sbin/sshd -p 2297 -o ListenAddress=127.0.0.1
sshopt=(-o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR)
out=$(x ssh "${sshopt[@]}" -p 2297 -i /root/t/k wp@127.0.0.1 'id -un; cat /proc/self/cgroup') || fail "shell login with the panel's key failed"
grep -qx wp <<<"$out" || fail "shell login ran as someone else: $out"
grep -q "/user.slice/user-$wpuid.slice/" <<<"$out" || fail "SSH session not in user-$wpuid.slice: $out"
# The wp command (ADR-0069) runs WP-CLI with the site's PHP; without the
# phar it says how to get it. It never runs as root.
expect_mode /usr/local/bin/wp "755 root:root"
expect_mode /etc/hostashi-php "711 root:root"
[ "$(x cat /etc/hostashi-php/wp)" = "$ver" ] || fail "PHP version file of wp: $(x cat /etc/hostashi-php/wp)"
out=$(x ssh "${sshopt[@]}" -p 2297 -i /root/t/k wp@127.0.0.1 'wp --version 2>&1' || true)
grep -Eq '^WP-CLI [0-9]|WP-CLI is not installed' <<<"$out" || fail "wp over SSH: $out"
x /usr/local/bin/wp --version >/dev/null 2>&1 && fail "wp ran as root"
# Back to SFTP only: no shell, and commands are refused.
[ "$(api PUT "/api/v1/sites/wp/ssh-keys/$keyid" '{"label":"laptop","access":"sftp"}')" = 200 ] || fail "change SSH key: $(x cat /tmp/api.out)"
[ "$(x getent passwd wp | cut -d: -f7)" = /usr/sbin/nologin ] || fail "wp kept its login shell without a shell key"
if x ssh "${sshopt[@]}" -p 2297 -i /root/t/k wp@127.0.0.1 id 2>/dev/null | grep uid= >/dev/null; then fail "an SFTP-only key ran a command"; fi
[ "$(api DELETE "/api/v1/sites/wp/ssh-keys/$keyid")" = 204 ] || fail "delete SSH key: $(x cat /tmp/api.out)"
x grep -q '^restrict' /etc/hostashi-ssh/keys/wp && fail "deleted key still in the key file"
if x sftp "${sshopt[@]}" -P 2297 -i /root/t/k -b /dev/null wp@127.0.0.1 >/dev/null 2>&1; then fail "a deleted key still logs in"; fi
x pkill -f 'sshd -p 2297' || true
x loginctl terminate-user wp 2>/dev/null || true
for _ in $(seq 1 30); do x pgrep -u wp >/dev/null || break; sleep 1; done
x pgrep -u wp >/dev/null && fail "processes of wp left after the SSH logins"
x rm -rf /root/t

step "a database for the PHP site (MariaDB)"
[ "$(x systemctl is-active mariadb.service)" = active ] || fail "mariadb is not running"
[ "$(x mariadb -Nse 'SELECT @@bind_address')" = 127.0.0.1 ] || fail "mariadb listens on more than loopback"
[ "$(x mariadb -Nse 'SELECT @@local_infile')" = 0 ] || fail "mariadb allows LOAD DATA LOCAL"
expect_mode /etc/mysql/mariadb.conf.d/90-hostashi.cnf "644 root:root"
x /usr/bin/hostashi db create wp wp_db
xi /usr/bin/hostashi db user create wp_db wp_user <<<"Test-db-pass_12345"
x /usr/bin/hostashi db list | grep '^wp_db	site=wp	users=wp_user$' >/dev/null || fail "db list: $(x /usr/bin/hostashi db list)"
expect_mode /var/lib/hostashi-agent/databases.json "600 root:root"
if xi /usr/bin/hostashi db create wp mysql </dev/null; then fail "system database accepted"; fi
# The site's PHP reaches its database over the socket, like WordPress with DB_HOST localhost.
xi runuser -u wp -- sh -c 'cat >/home/wp/htdocs/db.php' <<'PHP'
<?php
$db = new mysqli("localhost", "wp_user", "Test-db-pass_12345", "wp_db");
$db->query("CREATE TABLE IF NOT EXISTS t (i INT)");
$db->query("INSERT INTO t VALUES (42)");
echo "db ", $db->query("SELECT SUM(i) FROM t")->fetch_row()[0];
try { $db->query("SELECT 1 FROM mysql.user"); echo " open"; } catch (mysqli_sql_exception $e) { echo " jailed"; }
PHP
body=$(x curl -fsS -H 'Host: wp.example.com' http://127.0.0.1/db.php)
[ "$body" = "db 42 jailed" ] || fail "PHP with database answered '$body'"
# Export and import a dump in the site's home, as the site user.
x /usr/bin/hostashi db export wp_db backup.sql.gz
expect_mode /home/wp/backup.sql.gz "600 wp:wp"
x mariadb -e 'DELETE FROM wp_db.t'
x /usr/bin/hostashi db import wp_db backup.sql.gz
[ "$(x mariadb -Nse 'SELECT SUM(i) FROM wp_db.t')" = 42 ] || fail "import did not restore the table"
# The agent keeps its jobs, so a restart does not forget them.
expect_mode /var/lib/hostashi-agent/database-jobs.json "600 root:root"
x grep -q '"kind":"export","database":"wp_db","path":"backup.sql.gz"' /var/lib/hostashi-agent/database-jobs.json || fail "export job not kept"
if x /usr/bin/hostashi db import wp_db ../other/backup.sql; then fail "path outside the home accepted"; fi
[ -z "$(x mariadb -Nse "SELECT 1 FROM mysql.user WHERE User LIKE 'hostashi%job%'")" ] || fail "job user left behind"
x rm -f /home/wp/backup.sql.gz
x /usr/bin/hostashi db delete wp_db
[ -z "$(x mariadb -Nse "SELECT 1 FROM mysql.user WHERE User='wp_user'")" ] || fail "database user still there"
# The same through the panel API: the generated password works once, and
# deleting the site drops its database and user.
[ "$(api POST /api/v1/sites/wp/databases '{"name":"wp_api","user":"wp_api"}')" = 201 ] ||
  fail "create database: $(x cat /tmp/api.out)"
dbpw=$(x cat /tmp/api.out | sed -n 's/.*"password":"\([A-Za-z0-9]*\)".*/\1/p')
[ ${#dbpw} = 32 ] || fail "no generated password: $(x cat /tmp/api.out)"
[ "$(x mariadb -u wp_api "-p$dbpw" -Nse 'SELECT DATABASE()' wp_api)" = wp_api ] || fail "generated password does not work"
[ "$(api GET /api/v1/sites/wp/databases)" = 200 ] || fail "list databases: $(x cat /tmp/api.out)"
! x grep -q "$dbpw" /tmp/api.out || fail "password returned by a read"
# Export and import through the API run as jobs; the client polls the job.
api_job() {
  local db=${1:-wp_api} id state _
  id=$(x cat /tmp/api.out | sed -n 's/.*"id":"\([0-9a-f]*\)".*/\1/p')
  for _ in $(seq 60); do
    [ "$(api GET "/api/v1/databases/$db/jobs/$id")" = 200 ] || fail "job status: $(x cat /tmp/api.out)"
    state=$(x cat /tmp/api.out | sed -n 's/.*"state":"\([a-z]*\)".*/\1/p')
    [ "$state" = running ] || break
    sleep 1
  done
  [ "$state" = "done" ] || fail "job $id ended as $state: $(x cat /tmp/api.out)"
}
x mariadb -e 'CREATE TABLE wp_api.t (i INT); INSERT INTO wp_api.t VALUES (7)'
[ "$(api POST /api/v1/databases/wp_api/export '{"path":"api.sql"}')" = 202 ] || fail "export: $(x cat /tmp/api.out)"
api_job
[ "$(api POST /api/v1/databases/wp_api/export '{"path":"api.sql"}')" = 409 ] || fail "export over an existing file: $(x cat /tmp/api.out)"
x mariadb -e 'DROP TABLE wp_api.t'
[ "$(api POST /api/v1/databases/wp_api/import '{"path":"api.sql"}')" = 202 ] || fail "import: $(x cat /tmp/api.out)"
api_job
[ "$(x mariadb -Nse 'SELECT i FROM wp_api.t')" = 7 ] || fail "API import did not restore the table"

step "import and export on an external database server (ADR-0041 addendum 1)"
# The local MariaDB stands in for an external server: it listens on the
# machine's own address too, and the panel adds it by that address with an
# administrator of its own. The job runs in hostashi-dbjob@<id>, which may
# reach only that address, with a temporary user the panel drops after.
ext_ip=$(x sh -c "hostname -I | tr ' ' '\n' | grep -E '^[0-9]+(\.[0-9]+){3}$' | grep -v '^127\.' | head -n1")
[ -n "$ext_ip" ] || fail "no IPv4 address for the external server test"
printf '[mariadbd]\nbind-address = 127.0.0.1,%s\n' "$ext_ip" | xi sh -c 'cat >/etc/mysql/mariadb.conf.d/95-test-external.cnf'
x systemctl restart mariadb.service
x mariadb -e "CREATE USER 'extadmin'@'$ext_ip' IDENTIFIED BY 'Ext-admin-pw-1234'; GRANT ALL ON *.* TO 'extadmin'@'$ext_ip' WITH GRANT OPTION"
[ "$(api POST /api/v1/db-servers "{\"name\":\"ext\",\"host\":\"$ext_ip\",\"adminUser\":\"extadmin\",\"adminPassword\":\"Ext-admin-pw-1234\",\"tlsMode\":\"none\"}")" = 201 ] ||
  fail "add external server: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/wp/databases '{"name":"wp_ext","server":"ext"}')" = 201 ] || fail "create external database: $(x cat /tmp/api.out)"
x mariadb -e 'CREATE TABLE wp_ext.t (i INT); INSERT INTO wp_ext.t VALUES (11)'
[ "$(api POST /api/v1/databases/wp_ext/export '{"path":"ext.sql.gz"}')" = 202 ] || fail "external export: $(x cat /tmp/api.out)"
api_job wp_ext
expect_mode /home/wp/ext.sql.gz "600 wp:wp"
# mariadb-dump 11 writes the rows of an INSERT on lines of their own.
x sh -c 'zcat /home/wp/ext.sql.gz | grep "CREATE TABLE .t." >/dev/null && zcat /home/wp/ext.sql.gz | grep "(11)" >/dev/null' ||
  fail "external export lacks the table or its row: $(x sh -c 'zcat /home/wp/ext.sql.gz | grep -v "^/\*" | head -n 40')"
x mariadb -e 'DROP TABLE wp_ext.t'
[ "$(api POST /api/v1/databases/wp_ext/import '{"path":"ext.sql.gz"}')" = 202 ] || fail "external import: $(x cat /tmp/api.out)"
api_job wp_ext
[ "$(x mariadb -Nse 'SELECT i FROM wp_ext.t')" = 11 ] || fail "external import did not restore the table"
# The job's record keeps no password, and its user is gone.
! x sh -c 'grep -rq password /var/lib/hostashi-agent/dbjobs/' || fail "a job record kept the password"
[ -z "$(x mariadb -Nse "SELECT 1 FROM mysql.user WHERE User LIKE 'hostashi\\_job\\_%'")" ] || fail "temporary job user left behind"
# The unit reached the server only through its drop-in.
x sh -c "grep -h '^IPAddressAllow=' /etc/systemd/system/hostashi-dbjob@*.service.d/job.conf | grep -x 'IPAddressAllow=$ext_ip' >/dev/null" ||
  fail "job drop-in: $(x sh -c 'cat /etc/systemd/system/hostashi-dbjob@*.service.d/job.conf')"
[ "$(api DELETE /api/v1/databases/wp_ext)" = 204 ] || fail "delete external database: $(x cat /tmp/api.out)"
[ "$(api DELETE /api/v1/db-servers/ext)" = 204 ] || fail "remove external server: $(x cat /tmp/api.out)"
x rm -f /home/wp/ext.sql.gz /etc/mysql/mariadb.conf.d/95-test-external.cnf
x mariadb -e "DROP USER 'extadmin'@'$ext_ip'"
x systemctl restart mariadb.service

step "two sites stay apart (ADR-0033 H8, 05-security 5.5)"
# A second site with PHP and a database. Everything below runs as wp, the
# way a site's shell login or its PHP code would, and must not reach shop.
[ "$(api POST /api/v1/sites "{\"name\":\"shop\",\"php\":\"$ver\",\"domains\":[\"shop.example.com\"]}")" = 201 ] ||
  fail "create site shop: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/shop/databases '{"name":"shop_db","user":"shop_db"}')" = 201 ] ||
  fail "create database of shop: $(x cat /tmp/api.out)"
xi runuser -u shop -- sh -c 'cat >/home/shop/htdocs/index.php' <<'PHP'
<?php echo "shop secret";
PHP
[ "$(x curl -fsS -H 'Host: shop.example.com' http://127.0.0.1/index.php)" = "shop secret" ] || fail "shop does not answer"
x runuser -u shop -- sh -c 'exec sleep 300' &
for _ in $(seq 10); do x pgrep -u shop -x sleep >/dev/null && break; sleep 1; done
as_wp() { x runuser -u wp -- "$@"; }
# Files: no read of shop's home. shop's own web server logs (ADR-0053),
# the server-wide ones and the journal with shop's PHP messages: wp reads
# and writes none of them.
if as_wp cat /home/shop/htdocs/index.php 2>/dev/null; then fail "wp reads shop's files"; fi
if as_wp ls /home/shop >/dev/null 2>&1; then fail "wp lists shop's home"; fi
x curl -fsS -o /dev/null -H 'Host: shop.example.com' 'http://127.0.0.1/index.php?hostashi-log-probe=shop' || fail "shop does not answer the log probe"
x grep -q 'hostashi-log-probe=shop' /var/log/nginx/sites/shop/access.log || fail "shop's request is not in its own access log"
if x grep -q 'hostashi-log-probe=shop' /var/log/nginx/sites/wp/access.log 2>/dev/null; then fail "shop's request in wp's access log"; fi
[ "$(x stat -c '%U:%G %a' /var/log/nginx/sites/shop)" = "root:root 750" ] || fail "shop's log directory: $(x stat -c '%U:%G %a' /var/log/nginx/sites/shop)"
if x runuser -u shop -- sh -c 'echo x >>/var/log/nginx/sites/shop/access.log' 2>/dev/null; then fail "shop writes its own access log"; fi
# Web traffic per site (ADR-0063): nginx flushes the compact log within 5 s;
# a line is "msec status request_length bytes_sent", without address or path.
for _ in $(seq 20); do x test -s /var/log/nginx/sites/shop/traffic.log && break; sleep 0.5; done
x grep -Eq '^[0-9]+\.[0-9]{3} 200 [0-9]+ [0-9]+$' /var/log/nginx/sites/shop/traffic.log || fail "shop's traffic log: $(x tail -n 3 /var/log/nginx/sites/shop/traffic.log 2>&1)"
if x grep -q 'hostashi-log-probe' /var/log/nginx/sites/shop/traffic.log; then fail "shop's traffic log holds a path"; fi
# PHP's errors land in shop's own file (ADR-0053).
xi runuser -u shop -- sh -c 'cat >/home/shop/htdocs/warn.php' <<'PHP'
<?php error_log("hostashi-log-probe"); echo "ok";
PHP
[ "$(x curl -fsS -H 'Host: shop.example.com' http://127.0.0.1/warn.php)" = ok ] || fail "warn.php does not answer"
for _ in $(seq 20); do x grep -q hostashi-log-probe /var/log/hostashi/php/shop/error.log 2>/dev/null && break; sleep 0.5; done
x grep -q hostashi-log-probe /var/log/hostashi/php/shop/error.log || fail "PHP error not in shop's PHP log: $(x ls -la /var/log/hostashi/php/shop 2>&1)"
[ "$(x stat -c '%U:%G %a' /var/log/hostashi/php/shop)" = "root:root 750" ] || fail "shop's PHP log directory: $(x stat -c '%U:%G %a' /var/log/hostashi/php/shop)"
if as_wp cat /var/log/hostashi/php/shop/error.log >/dev/null 2>&1; then fail "wp reads shop's PHP log"; fi
if x runuser -u shop -- sh -c 'echo x >>/var/log/hostashi/php/shop/error.log' 2>/dev/null; then fail "shop writes its PHP log directly"; fi
x logrotate --debug /etc/logrotate.d/hostashi >/tmp/logrotate.out 2>&1 || fail "logrotate rejects its file: $(x cat /tmp/logrotate.out)"
# mail() reaches Hostashi's sendmail and the panel, which refuses while the
# site has email off; the reason lands in the site's PHP log (ADR-0097).
x systemctl is-active --quiet hostashi-mail.socket || fail "hostashi-mail.socket not active"
[ "$(x readlink /usr/lib/hostashi/sendmail)" = /usr/bin/hostashi ] || fail "/usr/lib/hostashi/sendmail is not a link to the binary"
[ "$(x stat -c '%U:%G %a' /var/lib/hostashi/mail-in.sock)" = "hostashi:hostashi 600" ] || fail "panel mail socket: $(x stat -c '%U:%G %a' /var/lib/hostashi/mail-in.sock 2>&1)"
xi runuser -u shop -- sh -c 'cat >/home/shop/htdocs/mail.php' <<'PHP'
<?php var_export(mail("someone@example.com", "probe", "hostashi-mail-probe")); echo " ", ini_set("sendmail_path", "/bin/true") === false ? "locked" : "open";
PHP
out=$(x curl -fsS -H 'Host: shop.example.com' http://127.0.0.1/mail.php) || fail "mail.php does not answer"
[ "$out" = "false locked" ] || fail "mail() from shop: $out"
for _ in $(seq 20); do x grep -q 'email is turned off for this site' /var/log/hostashi/php/shop/error.log 2>/dev/null && break; sleep 0.5; done
x grep -q 'hostashi sendmail: sending email is turned off for this site' /var/log/hostashi/php/shop/error.log || fail "refusal not in shop's PHP log: $(x tail -n 5 /var/log/hostashi/php/shop/error.log)"
php_ver=$(x sh -c 'ls /etc/php | sort -V | tail -n 1')
[ "$(x php -r 'echo ini_get("sendmail_path");')" = "/usr/lib/hostashi/sendmail -t -i" ] || fail "PHP CLI sendmail_path: $(x ls /etc/php/"$php_ver"/cli/conf.d)"
rc=0; x runuser -u shop -- sh -c 'printf "To: a@example.com\n\nx\n" | /usr/lib/hostashi/sendmail -t -i' 2>/dev/null || rc=$?
[ "$rc" = 1 ] || fail "sendmail as shop exited $rc, want 1 (refused)"
rc=0; x sh -c 'printf "To: a@example.com\n\nx\n" | /usr/lib/hostashi/sendmail -t -i' 2>/dev/null || rc=$?
[ "$rc" = 1 ] || fail "sendmail as root exited $rc, want 1 (refused)"
rc=0; x runuser -u shop -- /usr/lib/hostashi/sendmail -bs </dev/null 2>/dev/null || rc=$?
[ "$rc" = 64 ] || fail "sendmail -bs exited $rc, want 64 (usage)"
# This test runs with --no-firewall: nothing would keep other users off
# Postfix's port, so the panel refuses to turn mail on (ADR-0097).
[ "$(api GET /api/v1/sites/shop/mail)" = 200 ] || fail "site mail: $(x cat /tmp/api.out)"
x grep -q '"sender":"wordpress@shop.example.com"' /tmp/api.out || fail "site mail defaults: $(x cat /tmp/api.out)"
[ "$(api PATCH /api/v1/sites/shop/mail '{"enabled":true}')" = 422 ] || fail "mail turned on without the firewall: $(x cat /tmp/api.out)"
x grep -q 'firewall' /tmp/api.out || fail "refusal does not name the firewall: $(x cat /tmp/api.out)"
[ "$(api GET /api/v1/sites/shop/mail/dns)" = 200 ] || fail "site mail DNS check: $(x cat /tmp/api.out)"
x grep -q '^    rotate 7$' /etc/logrotate.d/hostashi || fail "logrotate retention is not the default 7 days"
for log in /var/log/nginx/hostashi/access.log /var/log/nginx/hostashi/error.log /var/log/nginx/sites/shop/access.log /var/log/nginx/sites/shop/error.log /var/log/nginx/sites/shop/traffic.log; do
  x test -f "$log" || fail "no $log"
  if as_wp cat "$log" >/dev/null 2>&1; then fail "wp reads $log"; fi
  if as_wp sh -c "echo x >>$log" 2>/dev/null; then fail "wp writes $log"; fi
done
[ -z "$(as_wp journalctl -q --no-pager -t hostashi-php-shop 2>/dev/null)" ] || fail "wp reads shop's PHP messages in the journal"
# The panel reads the logs through the agent (ADR-0053) and sets the retention.
[ "$(api GET '/api/v1/sites/shop/logs/access?lines=50')" = 200 ] || fail "access log through the panel: $(x cat /tmp/api.out)"
x grep -q 'hostashi-log-probe=shop' /tmp/api.out || fail "probe not in the panel's access log: $(x cat /tmp/api.out)"
[ "$(api GET '/api/v1/sites/shop/logs/php?lines=50')" = 200 ] || fail "PHP log through the panel: $(x cat /tmp/api.out)"
x grep -q 'hostashi-log-probe' /tmp/api.out || fail "probe not in the panel's PHP log: $(x cat /tmp/api.out)"
[ "$(api GET '/api/v1/sites/shop/logs/secrets')" = 404 ] || fail "unknown log kind: $(x cat /tmp/api.out)"
[ "$(api PUT /api/v1/settings/logs '{"days":14}')" = 200 ] || fail "log retention: $(x cat /tmp/api.out)"
x grep -q '^    rotate 14$' /etc/logrotate.d/hostashi || fail "retention not written: $(x cat /etc/logrotate.d/hostashi)"
x logrotate --debug /etc/logrotate.d/hostashi >/tmp/logrotate.out 2>&1 || fail "logrotate rejects 14 days: $(x cat /tmp/logrotate.out)"
[ "$(api PUT /api/v1/settings/logs '{"days":0}')" = 422 ] || fail "retention 0 accepted: $(x cat /tmp/api.out)"
[ "$(api PUT /api/v1/settings/logs '{"days":7}')" = 200 ] || fail "log retention back: $(x cat /tmp/api.out)"
# Sockets: curl exits with 7 when it cannot connect.
for sock in /run/hostashi-php/shop/php-fpm.sock /run/hostashi-panel.sock /run/hostashi/agent.sock; do
  rc=0
  as_wp curl -sS -m 5 -o /dev/null --unix-socket "$sock" http://x/ 2>/dev/null || rc=$?
  [ "$rc" = 7 ] || fail "wp connects to $sock (curl exit $rc)"
done
# Processes: hidepid hides shop's processes from wp.
pid=$(x pgrep -o -u shop -x sleep)
[ -n "$pid" ] || fail "no process of shop to look for"
if as_wp pgrep -u shop >/dev/null; then fail "wp sees shop's processes"; fi
if as_wp test -e "/proc/$pid"; then fail "wp sees /proc/$pid of shop"; fi
# Databases: wp's own login reaches only its own database, and the socket
# does not let the system user wp in.
if x mariadb -u wp_api "-p$dbpw" -Nse 'SELECT 1' shop_db 2>/dev/null; then fail "wp's database user opens shop_db"; fi
x mariadb -u wp_api "-p$dbpw" -Nse 'SHOW DATABASES' | grep -x shop_db >/dev/null && fail "wp's database user lists shop_db"
if as_wp mariadb -Nse 'SELECT 1' 2>/dev/null; then fail "system user wp logs in to MariaDB over the socket"; fi
# The same from wp's PHP code.
xi runuser -u wp -- sh -c 'cat >/home/wp/htdocs/iso.php' <<'PHP'
<?php
$out = [];
$out[] = @file_get_contents("/home/shop/htdocs/index.php") === false ? "file:no" : "file:yes";
foreach (["php" => "/run/hostashi-php/shop/php-fpm.sock", "panel" => "/run/hostashi-panel.sock", "agent" => "/run/hostashi/agent.sock"] as $k => $s) {
  $c = @stream_socket_client("unix://" . $s, $errno, $errstr, 2);
  $out[] = $c === false ? "$k:no" : "$k:yes";
}
echo implode(" ", $out);
PHP
body=$(x curl -fsS -H 'Host: wp.example.com' http://127.0.0.1/iso.php)
[ "$body" = "file:no php:no panel:no agent:no" ] || fail "wp's PHP reaches shop or the services: $body"
x rm -f /home/wp/htdocs/iso.php
x pkill -u shop -x sleep || true
[ "$(api DELETE /api/v1/sites/shop)" = 204 ] || fail "delete site shop: $(x cat /tmp/api.out)"

step "WordPress quick install through the panel API (ADR-0069)"
# A new site with the WordPress profile: the hardening rules come with it,
# the panel creates the database, WP-CLI downloads and installs WordPress
# as the site user. Needs wordpress.org, like a real server.
[ "$(api POST /api/v1/sites "{\"name\":\"wpq\",\"php\":\"$ver\",\"profile\":\"wordpress\",\"domains\":[\"wpq.example.com\"]}")" = 201 ] ||
  fail "create WordPress site: $(x cat /tmp/api.out)"
[ "$(api GET /api/v1/sites/wpq/profile)" = 200 ] || fail "site profile: $(x cat /tmp/api.out)"
x grep -q '"profile":"wordpress"' /tmp/api.out || fail "profile not stored: $(x cat /tmp/api.out)"
[ "$(api GET /api/v1/sites/wpq/wordpress)" = 200 ] || fail "WordPress state: $(x cat /tmp/api.out)"
x grep -q '"state":"none"' /tmp/api.out || fail "new site has an install: $(x cat /tmp/api.out)"
# Refusals change nothing: the user name admin, a short own password.
[ "$(api POST /api/v1/sites/wpq/wordpress '{"locale":"en_US","title":"Quick","adminUser":"kim","adminEmail":"kim@example.com","adminPassword":"short"}')" = 422 ] ||
  fail "short admin password: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/wpq/wordpress '{"locale":"en_US","title":"Quick","adminUser":"kim","adminEmail":"kim@example.com","discourage":true}')" = 202 ] ||
  fail "start WordPress install: $(x cat /tmp/api.out)"
wppass=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["adminPassword"])')
wpdb=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["database"])')
[ "$wpdb" = wpq_wp ] || fail "database of the install: $wpdb"
[ ${#wppass} -ge 24 ] || fail "generated admin password too short: ${#wppass}"
state=running
for _ in $(seq 1 150); do
  [ "$(api GET /api/v1/sites/wpq/wordpress)" = 200 ] || fail "WordPress state: $(x cat /tmp/api.out)"
  state=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["state"])')
  [ "$state" = running ] || break
  sleep 2
done
if [ "$state" != succeeded ]; then
  x systemctl --version | head -n 1
  x journalctl --no-pager -o short-precise -u hostashi-wp@wpq.service -u hostashi-wpcli-install.service -n 60 || true
  x ls -la /run/hostashi-wp /run/hostashi-wp/wpq 2>&1 || true
  fail "WordPress install ended '$state': $(x cat /tmp/api.out)"
fi
# The pinned WP-CLI belongs to root; nobody else may change it.
phar=$(x sh -c 'ls /opt/hostashi/wp-cli/*/wp-cli.phar')
expect_mode "$phar" "644 root:root"
# WordPress belongs to the site user, with file editing off.
[ "$(x stat -c %U /home/wpq/htdocs/wp-config.php)" = wpq ] || fail "wp-config.php not owned by wpq"
[ -z "$(x find /home/wpq/htdocs ! -user wpq | head -n 5)" ] || fail "files of WordPress not owned by wpq: $(x find /home/wpq/htdocs ! -user wpq | head -n 5)"
x grep -q "define( 'DISALLOW_FILE_EDIT', true )" /home/wpq/htdocs/wp-config.php || fail "DISALLOW_FILE_EDIT missing"
[ "$(x mariadb -Nse "SELECT option_value FROM wpq_wp.wp_options WHERE option_name='blog_public'")" = 0 ] || fail "search engines not discouraged"
# The front page and the login page load through nginx and the site's PHP.
body=$(x curl -fsS -H 'Host: wpq.example.com' http://127.0.0.1/) || fail "front page of WordPress"
grep -q '<title>Quick' <<<"$body" || fail "front page without the site title: $(head -c 300 <<<"$body")"
code=$(x curl -sS -o /dev/null -w '%{http_code}' -H 'Host: wpq.example.com' http://127.0.0.1/wp-login.php)
[ "$code" = 200 ] || fail "wp-login.php answered $code"
# nginx reads the files itself: the admin folder and the style sheets.
# The install once left them 0750/0640 in the site's group, and nginx
# answered 403 for /wp-admin/.
expect_mode /home/wpq/htdocs/wp-admin "755 wpq:wpq"
expect_mode /home/wpq/htdocs/wp-includes/css/dashicons.min.css "644 wpq:wpq"
code=$(x curl -sS -o /dev/null -w '%{http_code}' -H 'Host: wpq.example.com' http://127.0.0.1/wp-admin/)
[ "$code" = 302 ] || fail "/wp-admin/ answered $code"
code=$(x curl -sS -o /dev/null -w '%{http_code}' -H 'Host: wpq.example.com' http://127.0.0.1/wp-includes/css/dashicons.min.css)
[ "$code" = 200 ] || fail "a style sheet of WordPress answered $code"
# The admin logs in with the password that was shown once.
# The login page sets WordPress's test cookie first.
x rm -f /tmp/wpq.jar
x curl -fsS -o /dev/null -c /tmp/wpq.jar -H 'Host: wpq.example.com' http://127.0.0.1/wp-login.php || fail "wp-login.php for the test cookie"
code=$(x curl -sS -o /dev/null -w '%{http_code}' -b /tmp/wpq.jar -c /tmp/wpq.jar -H 'Host: wpq.example.com' \
  --data-urlencode log=kim --data-urlencode "pwd=$wppass" --data-urlencode testcookie=1 \
  http://127.0.0.1/wp-login.php)
[ "$code" = 302 ] || fail "admin login with the generated password answered $code"
x grep -q wordpress_logged_in /tmp/wpq.jar || fail "admin login set no session cookie"
x rm -f /tmp/wpq.jar
# The WordPress login jail (ADR-0021 addendum 1): the agent wrote it for
# the site's access log, the installer's filter counts failed logins
# (200) and never the correct one above (302).
expect_mode /etc/fail2ban/filter.d/hostashi-wp-login.conf "644 root:root"
expect_mode /etc/fail2ban/jail.d/hostashi-wp-login.local "644 root:root"
x grep -q '/var/log/nginx/sites/wpq/access.log' /etc/fail2ban/jail.d/hostashi-wp-login.local || fail "jail without the site's log: $(x cat /etc/fail2ban/jail.d/hostashi-wp-login.local)"
for _ in $(seq 20); do x fail2ban-client status hostashi-wp-login >/dev/null 2>&1 && break; sleep 0.5; done
x fail2ban-client status hostashi-wp-login >/dev/null || fail "jail hostashi-wp-login is not running"
x fail2ban-client set hostashi-wp-login ignoreself false >/dev/null
x fail2ban-client set hostashi-wp-login delignoreip 127.0.0.0/8 >/dev/null
x fail2ban-client set hostashi-wp-login bantime 60 >/dev/null
f2b_wp_restore() {
  x fail2ban-client set hostashi-wp-login unbanip 127.0.0.1 >/dev/null 2>&1 || true
  x fail2ban-client reload hostashi-wp-login >/dev/null 2>&1 || true
}
for _ in $(seq 10); do
  code=$(x curl -sS -o /dev/null -w '%{http_code}' -H 'Host: wpq.example.com' \
    --data-urlencode log=kim --data-urlencode pwd=wrong-password http://127.0.0.1/wp-login.php || true)
  # WordPress shows the form again (200), or the rate limit (12 a minute,
  # burst 10) answers 429 after the requests above; the jail counts both.
  case "$code" in 200 | 429) ;; *) f2b_wp_restore; fail "failed WordPress login answered $code";; esac
done
f2b=$(x fail2ban-regex /var/log/nginx/sites/wpq/access.log hostashi-wp-login)
grep -Eq '^Lines: [0-9]+ lines, 0 ignored, 10 matched' <<<"$f2b" || { f2b_wp_restore; fail "filter does not count exactly the failed logins: $(grep -E '^Lines: ' <<<"$f2b")"; }
for _ in $(seq 30); do x fail2ban-client status hostashi-wp-login | grep 'Banned IP list:.*127\.0\.0\.1' >/dev/null && break; sleep 1; done
f2b=$(x fail2ban-client status hostashi-wp-login)
grep -q 'Banned IP list:.*127\.0\.0\.1' <<<"$f2b" || { f2b_wp_restore; fail "WordPress login jail did not ban: $f2b"; }
[ "$(api GET '/api/v1/firewall/bans?jail=hostashi-wp-login')" = 200 ] || { f2b_wp_restore; fail "WordPress login bans through the panel: $(x cat /tmp/api.out)"; }
x cat /tmp/api.out | python3 -c 'import json,sys
r = json.load(sys.stdin)
j = {x["name"]: x for x in r["jails"]}["hostashi-wp-login"]
assert j["running"] and j["totalFailed"] >= 10, j
assert r["total"] == 1 and r["addresses"][0]["address"] == "127.0.0.1", r' || { f2b_wp_restore; fail "panel does not show the WordPress login ban: $(x cat /tmp/api.out)"; }
[ "$(api DELETE /api/v1/firewall/bans/127.0.0.1)" = 200 ] || { f2b_wp_restore; fail "unblock through the panel: $(x cat /tmp/api.out)"; }
x grep -q '"hostashi-wp-login"' /tmp/api.out || { f2b_wp_restore; fail "unblock did not name the jail: $(x cat /tmp/api.out)"; }
f2b_wp_restore
x fail2ban-client get hostashi-wp-login ignoreself | grep -x True >/dev/null || fail "WordPress login jail does not ignore own addresses again"
unset f2b
# The profile's hardening: xmlrpc.php blocked, no PHP in uploads.
code=$(x curl -sS -o /dev/null -w '%{http_code}' -H 'Host: wpq.example.com' http://127.0.0.1/xmlrpc.php)
[ "$code" = 404 ] || fail "xmlrpc.php answered $code"
x runuser -u wpq -- sh -c 'mkdir -p /home/wpq/htdocs/wp-content/uploads && echo "<?php echo 1;" >/home/wpq/htdocs/wp-content/uploads/x.php'
code=$(x curl -sS -o /dev/null -w '%{http_code}' -H 'Host: wpq.example.com' http://127.0.0.1/wp-content/uploads/x.php)
[ "$code" = 404 ] || fail "PHP in wp-content/uploads answered $code"
x rm -f /home/wpq/htdocs/wp-content/uploads/x.php
# The password is in no file, log or journal of the server.
found=$(x grep -rlsF -- "$wppass" /var/lib/hostashi /var/lib/hostashi-agent /var/log/hostashi /run/hostashi-wp /etc/hostashi /etc/systemd/system || true)
[ -z "$found" ] || fail "the admin password is stored in: $found"
if x journalctl --no-pager -o cat | grep -F -- "$wppass" >/dev/null; then fail "the admin password is in the journal"; fi
# A second install never writes over the site.
[ "$(api POST /api/v1/sites/wpq/wordpress '{"locale":"en_US","title":"Again","adminUser":"kim","adminEmail":"kim@example.com"}')" = 409 ] ||
  fail "second install over WordPress: $(x cat /tmp/api.out)"
x grep -q 'not empty' /tmp/api.out || fail "second install refusal: $(x cat /tmp/api.out)"
[ "$(x mariadb -Nse "SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME LIKE 'wpq\\_wp_'")" = 0 ] || fail "a refused install left a database"

step "WordPress overview through the panel API (ADR-0080)"
# WP-CLI reads core, plugins and themes as the site user in
# hostashi-wp-task@wpq; the panel keeps the result.
[ "$(api GET /api/v1/sites/wpq/wordpress/overview)" = 200 ] || fail "WordPress overview: $(x cat /tmp/api.out)"
x grep -q '"stale":true' /tmp/api.out || fail "first overview not stale: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/wpq/wordpress/overview/refresh)" = 202 ] || fail "read WordPress overview: $(x cat /tmp/api.out)"
state=running
for _ in $(seq 1 60); do
  [ "$(api GET /api/v1/sites/wpq/wordpress/overview)" = 200 ] || fail "WordPress overview: $(x cat /tmp/api.out)"
  state=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["task"]["state"])')
  [ "$state" = running ] || break
  sleep 2
done
if [ "$state" != succeeded ]; then
  x journalctl --no-pager -o short-precise -u hostashi-wp-task@wpq.service -n 60 || true
  fail "WordPress overview ended '$state': $(x cat /tmp/api.out)"
fi
x cat /tmp/api.out | python3 -c '
import json, sys
o = json.load(sys.stdin)
ov = o["overview"]
assert not o["stale"], o
assert ov["version"].split(".")[0].isdigit(), ov
assert any(p["name"] == "akismet" for p in ov["plugins"]), ov["plugins"]
assert any(t["status"] == "active" for t in ov["themes"]), ov["themes"]
assert "wordpress overview:" not in o["task"].get("log", ""), o["task"]
' || fail "WordPress overview: $(x cat /tmp/api.out)"
# The finished task left no credentials behind.
[ ! -e /run/hostashi-wp-task/wpq ] || fail "credentials of the WordPress task left: $(x ls -la /run/hostashi-wp-task/wpq)"

step "WordPress update with a dump before it, and its restore (ADR-0080)"
# An older akismet, and a marker option that the restore brings back.
wpq_cli() {
  x runuser -u wpq -- env HOME=/home/wpq "php$ver" "$(x sh -c 'ls -d /opt/hostashi/wp-cli/*/wp-cli.phar | tail -n 1')" \
    --path=/home/wpq/htdocs --skip-plugins --skip-themes "$@"
}
out=$(wpq_cli plugin install akismet --version=5.0 --force 2>&1) || fail "install of an older akismet (from wordpress.org): $out"
wpq_cli option update hostashi_marker before >/dev/null || fail "set the marker option"
wp_wait() {
  state=running
  for _ in $(seq 1 90); do
    [ "$(api GET /api/v1/sites/wpq/wordpress/overview)" = 200 ] || fail "WordPress overview: $(x cat /tmp/api.out)"
    state=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["task"]["state"])')
    [ "$state" = running ] || break
    sleep 2
  done
  if [ "$state" != succeeded ]; then
    x journalctl --no-pager -o short-precise -u hostashi-wp-task@wpq.service -n 60 || true
    fail "WordPress $1 ended '$state': $(x cat /tmp/api.out)"
  fi
}
[ "$(api POST /api/v1/sites/wpq/wordpress/update '{"plugins":["akismet"]}')" = 202 ] || fail "start WordPress update: $(x cat /tmp/api.out)"
wp_wait update
x cat /tmp/api.out | python3 -c '
import json, sys
o = json.load(sys.stdin)
u = o["task"]["update"]
assert u["dump"].endswith("-before-update.sql"), u
it = [i for i in u["items"] if i["name"] == "akismet"]
assert it and not it[0].get("error") and it[0]["oldVersion"] == "5.0" and it[0]["newVersion"] != "5.0", u
assert [p for p in o["overview"]["plugins"] if p["name"] == "akismet"][0]["version"] != "5.0", o["overview"]
' || fail "WordPress update: $(x cat /tmp/api.out)"
[ "$(api GET /api/v1/sites/wpq/wordpress/dumps)" = 200 ] || fail "WordPress dumps: $(x cat /tmp/api.out)"
dump=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["dumps"][0]["name"])')
[ "$(x stat -c '%U %a' "/home/wpq/.hostashi/wordpress/dumps/$dump")" = "wpq 600" ] ||
  fail "dump not private to wpq: $(x stat -c '%U %a' "/home/wpq/.hostashi/wordpress/dumps/$dump")"
x grep -q hostashi_marker "/home/wpq/.hostashi/wordpress/dumps/$dump" || fail "dump without the marker option"
wpq_cli option update hostashi_marker after >/dev/null || fail "change the marker option"
[ "$(api POST "/api/v1/sites/wpq/wordpress/dumps/$dump/restore" '{"confirm":"nope"}')" = 422 ] ||
  fail "restore without confirmation: $(x cat /tmp/api.out)"
[ "$(api POST "/api/v1/sites/wpq/wordpress/dumps/$dump/restore" '{"confirm":"wpq"}')" = 202 ] || fail "start restore: $(x cat /tmp/api.out)"
wp_wait restore
[ "$(wpq_cli option get hostashi_marker)" = before ] || fail "restore did not bring the database back"
wpq_cli option delete hostashi_marker >/dev/null || true
[ ! -e /run/hostashi-wp-task/wpq ] || fail "credentials of the WordPress task left: $(x ls -la /run/hostashi-wp-task/wpq)"

step "WordPress compared with its originals, without ClamAV (ADR-0103)"
# ClamAV was removed above, so the scan compares only. Needs wordpress.org.
wp_scan() { # starts a scan of wpq and waits for its end
  local run=
  [ "$(api POST /api/v1/sites/wpq/malware-scans)" = 202 ] || fail "start scan without ClamAV: $(x cat /tmp/api.out)"
  for _ in $(seq 1 90); do
    [ "$(api GET /api/v1/sites/wpq/malware-scan)" = 200 ] || fail "site scan: $(x cat /tmp/api.out)"
    run=$(jget 'd["runs"][0]["state"]')
    case "$run" in succeeded|failed) break;; esac
    sleep 2
  done
  [ "$run" = succeeded ] || fail "comparison did not succeed ($run): $(x cat /tmp/api.out); log: $(x cat /var/log/hostashi/scan/wpq.log)"
}
wp_scan
x cat /tmp/api.out | python3 -c '
import json,sys
d=json.load(sys.stdin); r=d["runs"][0]
assert d["engine"]=="off" and d["wordpress"], d
assert r["error"]=="" and r["found"]==0 and r["wordpress"]["only"], r
state={i["plugin"]: i["state"] for i in r["wordpress"]["items"]}
assert state[""]=="compared" and state["akismet"]=="compared", state
' || fail "comparison of an untouched WordPress: $(x cat /tmp/api.out); log: $(x cat /var/log/hostashi/scan/wpq.log)"
sum=$(x sha256sum /home/wpq/htdocs/wp-includes/load.php | cut -d' ' -f1)
x sh -c 'echo "// planted" >>/home/wpq/htdocs/wp-includes/load.php && printf "<?php echo 1;\n" >/home/wpq/htdocs/wp-content/plugins/akismet/planted.php &&
  chown wpq:wpq /home/wpq/htdocs/wp-content/plugins/akismet/planted.php'
wp_scan
[ "$(jget 'sorted(f["path"]+" "+f["signature"] for f in d["findings"] if f["state"]=="open")')" = "['htdocs/wp-content/plugins/akismet/planted.php Hostashi.WordPress.Added', 'htdocs/wp-includes/load.php Hostashi.WordPress.Modified']" ] ||
  fail "planted changes: $(x cat /tmp/api.out); log: $(x cat /var/log/hostashi/scan/wpq.log)"
fid=$(jget '[f["id"] for f in d["findings"] if f["signature"]=="Hostashi.WordPress.Modified"][0]')
[ "$(api POST "/api/v1/sites/wpq/malware-findings/$fid/original")" = 200 ] || fail "restore the original: $(x cat /tmp/api.out)"
[ "$(x sha256sum /home/wpq/htdocs/wp-includes/load.php | cut -d' ' -f1)" = "$sum" ] || fail "load.php is not the original again"
[ "$(x stat -c '%U:%G' /home/wpq/htdocs/wp-includes/load.php)" = wpq:wpq ] || fail "restored original has the wrong owner"
x rm -f /home/wpq/htdocs/wp-content/plugins/akismet/planted.php
wp_scan
[ "$(jget '[f["path"] for f in d["findings"] if f["state"]=="open"]')" = "[]" ] || fail "findings after the cleanup: $(x cat /tmp/api.out)"

step "WordPress real cron (ADR-0080 part 3)"
# The quick install turned WP-Cron off; a cron job of the panel runs the
# due events instead, and follows the constant in wp-config.php.
wp_cron() {
  [ "$(api GET /api/v1/sites/wpq/wordpress)" = 200 ] || fail "WordPress state: $(x cat /tmp/api.out)"
  x cat /tmp/api.out | python3 -c 'import json,sys; c=json.load(sys.stdin)["cron"]; print(c["enabled"], c.get("jobId", 0))'
}
x grep -q "DISABLE_WP_CRON', true" /home/wpq/htdocs/wp-config.php || fail "quick install left WP-Cron on"
read -r on wcid <<<"$(wp_cron)"
[[ $on = True && $wcid != 0 ]] || fail "no cron job for WordPress: $(x cat /tmp/api.out)"
x systemctl is-active --quiet "hostashi-cron-wpq-$wcid.timer" || fail "WordPress cron timer not running"
[ "$(api DELETE "/api/v1/sites/wpq/cron/$wcid")" = 409 ] || fail "deleted the WordPress cron job: $(x cat /tmp/api.out)"
x grep -q cron_managed /tmp/api.out || fail "delete of the WordPress cron job: $(x cat /tmp/api.out)"
[ "$(api POST "/api/v1/sites/wpq/cron/$wcid/run")" = 202 ] || fail "run WordPress cron job: $(x cat /tmp/api.out)"
for _ in $(seq 1 30); do
  sleep 1
  x systemctl is-active --quiet "hostashi-cron-wpq-$wcid.service" && continue
  [ "$(api GET /api/v1/sites/wpq/cron)" = 200 ] && x grep -q '"result":"success"' /tmp/api.out && break
done
x grep -q '"result":"success"' /tmp/api.out || {
  x journalctl --no-pager -u "hostashi-cron-wpq-$wcid.service" -n 30 || true
  fail "WordPress cron job failed: $(x cat /tmp/api.out)"
}
[ "$(api PUT /api/v1/sites/wpq/wordpress/cron '{"enabled":false}')" = 202 ] || fail "turn the WordPress cron off: $(x cat /tmp/api.out)"
wp_wait cron-off
! x grep -q DISABLE_WP_CRON /home/wpq/htdocs/wp-config.php || fail "DISABLE_WP_CRON still in wp-config.php"
read -r on wcid2 <<<"$(wp_cron)"
[[ $on = False && $wcid2 = 0 ]] || fail "WordPress cron job stayed: $(x cat /tmp/api.out)"
! x systemctl is-active --quiet "hostashi-cron-wpq-$wcid.timer" || fail "WordPress cron timer still running"
[ "$(api PUT /api/v1/sites/wpq/wordpress/cron '{"enabled":true}')" = 202 ] || fail "turn the WordPress cron on: $(x cat /tmp/api.out)"
wp_wait cron-on
read -r on wcid <<<"$(wp_cron)"
[[ $on = True && $wcid != 0 ]] || fail "no cron job for WordPress again: $(x cat /tmp/api.out)"

step "WordPress empties its page cache through the must-use plugin (ADR-0080 part 4)"
# The WordPress rules put hostashi.php into mu-plugins; publishing a post
# writes the signal, and the next request is a MISS. Other rules take the
# plugin out again.
wqcache() { x curl -sS -o /dev/null -D - -H 'Host: wpq.example.com' "$@" | tr -d '\r' | sed -n 's/^x-cache: //Ip'; }
mu=/home/wpq/htdocs/wp-content/mu-plugins/hostashi.php
[ "$(api PUT /api/v1/sites/wpq/page-cache '{"enabled":true,"preset":"wordpress","minutes":10}')" = 200 ] ||
  fail "page cache with WordPress rules on wpq: $(x cat /tmp/api.out)"
wp_wait purge-on
expect_mode "$mu" "644 wpq:wpq"
x grep -q "'/home/wpq/.hostashi/purge'" "$mu" || fail "must-use plugin names the wrong signal: $(x grep SIGNAL "$mu")"
expect_mode /home/wpq/.hostashi "700 wpq:wpq"
x systemctl is-active --quiet hostashi-pagecache-purge@wpq.path || fail "purge path unit of wpq not running"
[ "$(wqcache http://127.0.0.1/)" = MISS ] || fail "first request on wpq not a MISS"
[ "$(wqcache http://127.0.0.1/)" = HIT ] || fail "second request on wpq not a HIT"
# Without --skip-plugins, so that the must-use plugin loads.
x runuser -u wpq -- env HOME=/home/wpq "php$ver" "$(x sh -c 'ls -d /opt/hostashi/wp-cli/*/wp-cli.phar | tail -n 1')" \
  --path=/home/wpq/htdocs --skip-themes post create --post_status=publish --post_title=Fresh >/dev/null ||
  fail "publish a post on wpq"
x test -f /home/wpq/.hostashi/purge || fail "publishing wrote no purge signal"
purged=no
for _ in $(seq 1 20); do
  [ "$(wqcache http://127.0.0.1/)" = MISS ] && { purged=yes; break; }
  sleep 0.5
done
[ "$purged" = yes ] || { x journalctl --no-pager -u hostashi-pagecache-purge@wpq.service -n 20 || true; fail "publishing did not purge the cache"; }
# Turning a plugin on or off changes every page (Kim, 2026-12-04).
# The steps come while the purge of the step before still waits: its
# second purge must catch them (ADR-0080 addendum 3).
for act in activate deactivate; do
  wqcache http://127.0.0.1/ >/dev/null
  [ "$(wqcache http://127.0.0.1/)" = HIT ] || fail "request on wpq before plugin $act not a HIT"
  x runuser -u wpq -- env HOME=/home/wpq "php$ver" "$(x sh -c 'ls -d /opt/hostashi/wp-cli/*/wp-cli.phar | tail -n 1')" \
    --path=/home/wpq/htdocs --skip-themes plugin "$act" hello >/dev/null || fail "plugin $act hello on wpq"
  purged=no
  for _ in $(seq 1 30); do
    [ "$(wqcache http://127.0.0.1/)" = MISS ] && { purged=yes; break; }
    sleep 0.5
  done
  [ "$purged" = yes ] || {
    x stat -c 'signal %y' /home/wpq/.hostashi/purge || true
    x journalctl --no-pager -u hostashi-pagecache-purge@wpq.service -u hostashi-pagecache-purge@wpq.path -n 20 || true
    fail "plugin $act did not purge the cache"
  }
done
[ "$(api PUT /api/v1/sites/wpq/page-cache '{"enabled":true,"preset":"php","minutes":10}')" = 200 ] ||
  fail "page cache with PHP rules on wpq: $(x cat /tmp/api.out)"
wp_wait purge-off
x test ! -e "$mu" || fail "must-use plugin left with other rules"
! x systemctl is-active --quiet hostashi-pagecache-purge@wpq.path || fail "purge path unit of wpq still running"
[ "$(api PUT /api/v1/sites/wpq/page-cache '{"enabled":false,"preset":"php","minutes":10}')" = 200 ] ||
  fail "page cache off on wpq: $(x cat /tmp/api.out)"

step "WordPress uses the object cache through Redis Object Cache (ADR-0080 part 5)"
# Turning the object cache on installs the plugin from wordpress.org, points
# it at the site's socket and puts its drop-in in place; off takes the
# drop-in out and deactivates it. A drop-in of another plugin stays.
dropin=/home/wpq/htdocs/wp-content/object-cache.php
wpq_full() {
  x runuser -u wpq -- env HOME=/home/wpq "php$ver" "$(x sh -c 'ls -d /opt/hostashi/wp-cli/*/wp-cli.phar | tail -n 1')" \
    --path=/home/wpq/htdocs --skip-themes "$@"
}
[ "$(api PUT /api/v1/sites/wpq/object-cache '{"enabled":true}')" = 200 ] || fail "object cache on wpq: $(x cat /tmp/api.out)"
wp_wait objectcache-on
expect_mode "$dropin" "644 wpq:wpq"
x grep -q "Plugin Name: Redis Object Cache Drop-In" "$dropin" || fail "drop-in is not the plugin's: $(x head -n 5 "$dropin")"
x grep -q "define( 'WP_REDIS_PATH', '/run/hostashi-valkey/wpq/valkey.sock' )" /home/wpq/htdocs/wp-config.php ||
  fail "WP_REDIS_PATH missing: $(x grep WP_REDIS /home/wpq/htdocs/wp-config.php)"
out=$(wpq_full redis status 2>&1) || fail "redis status: $out"
grep -qi '^Status: Connected' <<<"$out" || fail "WordPress not connected to its cache: $out"
[ "$(api PUT /api/v1/sites/wpq/object-cache '{"enabled":false}')" = 200 ] || fail "object cache off on wpq: $(x cat /tmp/api.out)"
wp_wait objectcache-off
x test ! -e "$dropin" || fail "drop-in left with the cache off"
! wpq_cli plugin is-active redis-cache || fail "Redis Object Cache still active with the cache off"
# Another plugin's drop-in: turning the cache on leaves it alone.
x runuser -u wpq -- sh -c "printf '<?php\n// Plugin Name: Other Cache\n' >$dropin"
[ "$(api PUT /api/v1/sites/wpq/object-cache '{"enabled":true}')" = 200 ] || fail "object cache on wpq again: $(x cat /tmp/api.out)"
sleep 3
x grep -q "Other Cache" "$dropin" || fail "another plugin's drop-in was replaced"
[ "$(api PUT /api/v1/sites/wpq/object-cache '{"enabled":false}')" = 200 ] || fail "object cache off on wpq again: $(x cat /tmp/api.out)"
x grep -q "Other Cache" "$dropin" || fail "another plugin's drop-in was removed"
x rm -f "$dropin"

step "WordPress staging copy and refresh (ADR-0070)"
# A staging copy of wpq: files and database copied, WordPress pointed at
# its own database and domain, password protection and noindex on.
[ "$(api POST /api/v1/sites/wpq/clone '{"name":"wpqs","domain":"wpqs.example.com","staging":true}')" = 202 ] ||
  fail "clone wpq: $(x cat /tmp/api.out)"
stpass=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["access"]["password"])')
stuser=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["access"]["user"])')
[ ${#stpass} -ge 20 ] || fail "generated staging password too short: ${#stpass}"
wait_clone() {
  local state=copying
  for _ in $(seq 1 150); do
    if [ "$(api GET /api/v1/sites/wpqs/clone)" != 200 ]; then
      # A first copy that fails is deleted; the reason stays in the audit log.
      api GET '/api/v1/audit?action=site.clone.failed&limit=1' >/dev/null
      fail "clone state: $(x cat /tmp/api.out)"
    fi
    state=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["state"])')
    [ "$state" = copying ] || break
    sleep 2
  done
  if [ "$state" != "done" ]; then
    x journalctl --no-pager -o short-precise -u hostashi-wp@wpqs.service -n 60 || true
    fail "clone ended '$state': $(x cat /tmp/api.out)"
  fi
  x grep -q '"config":"done"' /tmp/api.out || fail "clone without configuration step: $(x cat /tmp/api.out)"
}
wait_clone
# The copy uses its own database; the source's stays as it was.
x grep -q "define( 'DB_NAME', 'wpqs_wp' )" /home/wpqs/htdocs/wp-config.php || fail "clone's DB_NAME: $(x grep DB_NAME /home/wpqs/htdocs/wp-config.php)"
x grep -q "WP_ENVIRONMENT_TYPE', 'staging'" /home/wpqs/htdocs/wp-config.php || fail "clone without WP_ENVIRONMENT_TYPE staging"
x mariadb -Nse "SELECT option_value FROM wpqs_wp.wp_options WHERE option_name='siteurl'" | grep '//wpqs.example.com$' >/dev/null ||
  fail "clone's siteurl: $(x mariadb -Nse "SELECT option_value FROM wpqs_wp.wp_options WHERE option_name='siteurl'")"
x mariadb -Nse "SELECT option_value FROM wpq_wp.wp_options WHERE option_name='siteurl'" | grep '//wpq.example.com$' >/dev/null || fail "source's siteurl changed"
[ -z "$(x find /home/wpqs/htdocs ! -user wpqs | head -n 5)" ] || fail "files of the clone not owned by wpqs: $(x find /home/wpqs/htdocs ! -user wpqs | head -n 5)"
# Visitors need the generated login; search engines are asked to stay away.
code=$(x curl -sS -o /dev/null -w '%{http_code}' -H 'Host: wpqs.example.com' http://127.0.0.1/)
[ "$code" = 401 ] || fail "staging copy without login answered $code"
x curl -sS -D /tmp/wpqs.head -o /tmp/wpqs.body -w '%{http_code}' -u "$stuser:$stpass" -H 'Host: wpqs.example.com' http://127.0.0.1/ >/tmp/wpqs.code
[ "$(cat /tmp/wpqs.code)" = 200 ] || fail "front page of the staging copy answered $(cat /tmp/wpqs.code) (a redirect to the source?): $(x grep -i '^location' /tmp/wpqs.head)"
x grep -q '<title>Quick' /tmp/wpqs.body || fail "staging front page without the site title"
x grep -qi '^x-robots-tag: noindex, nofollow' /tmp/wpqs.head || fail "staging copy without X-Robots-Tag"
if x grep -q '//wpq\.example\.com' /tmp/wpqs.body; then fail "staging front page links to the source"; fi
# Refresh: a post written on the copy is gone, the copy works again.
x mariadb -e "UPDATE wpqs_wp.wp_options SET option_value='Changed' WHERE option_name='blogname'"
[ "$(api POST /api/v1/sites/wpqs/clone/refresh)" = 202 ] || fail "refresh clone: $(x cat /tmp/api.out)"
wait_clone
[ "$(x mariadb -Nse "SELECT option_value FROM wpqs_wp.wp_options WHERE option_name='blogname'")" = Quick ] || fail "refresh kept the copy's database"
# site_php_debug SITE prints what a hanging PHP request of SITE leaves
# behind: nginx's and PHP-FPM's logs of the site, the requests PHP-FPM
# finished, its master and the site's processes with where they wait,
# and a second request. A 504 here (nginx gave up after
# fastcgi_read_timeout) happened now and then in CI without any of it.
site_php_debug() {
  local site=$1
  echo "--- nginx error log of $site" >&2
  x tail -n 20 "/var/log/nginx/sites/$site/error.log" >&2 || true
  echo "--- PHP-FPM error log of $site" >&2
  x tail -n 30 "/var/log/hostashi/php/$site/error.log" >&2 || true
  echo "--- PHP-FPM requests of $site (time method status µs bytes cpu path)" >&2
  x tail -n 10 "/var/log/hostashi/php/$site/requests.log" >&2 || true
  echo "--- PHP-FPM units of $site" >&2
  x systemctl list-units --all --no-pager --plain "hostashi-php-*@$site.*" >&2 || true
  x journalctl --no-pager -o short-precise -u "hostashi-php-*@$site.service" -n 20 >&2 || true
  echo "--- processes of $site" >&2
  x ps -o pid,stat,etime,time,wchan:24,args -u "$site" >&2 || true
  echo "--- a second request" >&2
  x curl -sS -o /dev/null -w '%{http_code} after %{time_total} s\n' -m 80 -u "$stuser:$stpass" -H "Host: $site.example.com" http://127.0.0.1/ >&2 || true
}
code=$(x curl -sS -o /dev/null -w '%{http_code}' -u "$stuser:$stpass" -H 'Host: wpqs.example.com' http://127.0.0.1/)
[ "$code" = 200 ] || { site_php_debug wpqs; fail "staging copy after refresh answered $code"; }

step "a log rotation keeps nginx's logs and fail2ban's site-auth jail working (ADR-0053, ADR-0066)"
# A real rotation: nginx's workers must write to the new files. On USR1
# they reopened them themselves and, as www-data, could not enter the
# root-only directories; they stayed on the rotated files and the jail
# saw nothing.
out=$(x logrotate -f /etc/logrotate.d/hostashi 2>&1) || fail "logrotate run: $out"
for _ in $(seq 20); do [ -z "$(x pgrep -f 'nginx: worker process is shutting down')" ] && break; sleep 0.5; done
if x grep -h 'Permission denied' /var/log/nginx/hostashi/error.log /var/log/nginx/hostashi/error.log.1 2>/dev/null | grep -F '[emerg]' >/dev/null; then
  fail "nginx cannot reopen its logs: $(x grep -h '\[emerg\]' /var/log/nginx/hostashi/error.log /var/log/nginx/hostashi/error.log.1 | tail -n 3)"
fi
for log in /var/log/nginx/hostashi/error.log /var/log/nginx/sites/wpqs/access.log /var/log/nginx/sites/wpqs/error.log; do
  [ "$(x stat -c '%U:%G' "$log")" = root:root ] || fail "$log after the rotation: $(x stat -c '%U:%G %a' "$log")"
done
# fail2ban never bans loopback; for this check the jail takes it, and a
# ban lasts at most a minute in case the test stops before the unban.
x fail2ban-client set hostashi-site-auth ignoreself false >/dev/null
x fail2ban-client set hostashi-site-auth delignoreip 127.0.0.0/8 >/dev/null
x fail2ban-client set hostashi-site-auth bantime 60 >/dev/null
f2b_restore() {
  x fail2ban-client set hostashi-site-auth unbanip 127.0.0.1 >/dev/null 2>&1 || true
  x fail2ban-client reload hostashi-site-auth >/dev/null 2>&1 || true
}
for _ in $(seq 10); do
  code=$(x curl -sS -o /dev/null -w '%{http_code}' -u "$stuser:wrong-password" -H 'Host: wpqs.example.com' http://127.0.0.1/ || true)
  [ "$code" = 401 ] || { f2b_restore; fail "wrong staging password answered $code"; }
done
x grep -q "user \"$stuser\": password mismatch" /var/log/nginx/hostashi/error.log || { f2b_restore; fail "failed login not in the server error log after the rotation: $(x tail -n 3 /var/log/nginx/hostashi/error.log)"; }
x grep -q "user \"$stuser\": password mismatch" /var/log/nginx/sites/wpqs/error.log || { f2b_restore; fail "failed login not in the site's error log after the rotation"; }
x grep -q '" 401 ' /var/log/nginx/sites/wpqs/access.log || { f2b_restore; fail "request not in the site's access log after the rotation"; }
for _ in $(seq 30); do x fail2ban-client status hostashi-site-auth | grep 'Banned IP list:.*127\.0\.0\.1' >/dev/null && break; sleep 1; done
f2b=$(x fail2ban-client status hostashi-site-auth)
grep -Eq 'Total failed:[[:space:]]+[1-9]' <<<"$f2b" || { f2b_restore; fail "jail counted no failed login: $f2b"; }
grep -q 'Banned IP list:.*127\.0\.0\.1' <<<"$f2b" || { f2b_restore; fail "jail did not ban: $f2b"; }
# The panel shows the ban and lifts it (ADR-0078). The panel itself is on
# 127.0.0.1:8080 and not behind the site jail, so the ban does not block it.
[ "$(api GET '/api/v1/firewall/bans?jail=hostashi-site-auth&address=127.0.0.1')" = 200 ] || { f2b_restore; fail "bans through the panel: $(x cat /tmp/api.out)"; }
x cat /tmp/api.out | python3 -c 'import json,sys
r = json.load(sys.stdin)
j = {x["name"]: x for x in r["jails"]}["hostashi-site-auth"]
assert j["running"] and j["totalFailed"] > 0, j
assert r["total"] == 1 and r["addresses"][0]["address"] == "127.0.0.1", r
assert "hostashi-site-auth" in r["addresses"][0]["jails"], r' || { f2b_restore; fail "panel does not show the ban: $(x cat /tmp/api.out)"; }
[ "$(api DELETE /api/v1/firewall/bans/127.0.0.1)" = 200 ] || { f2b_restore; fail "unblock through the panel: $(x cat /tmp/api.out)"; }
x grep -q '"hostashi-site-auth"' /tmp/api.out || { f2b_restore; fail "unblock did not name the jail: $(x cat /tmp/api.out)"; }
f2b=$(x fail2ban-client status hostashi-site-auth)
grep -q 'Banned IP list:.*127\.0\.0\.1' <<<"$f2b" && { f2b_restore; fail "address still banned after the unblock: $f2b"; }
[ "$(api DELETE /api/v1/firewall/bans/127.0.0.1)" = 404 ] || { f2b_restore; fail "second unblock answered: $(x cat /tmp/api.out)"; }
f2b_restore
# Thousands of blocked addresses still list, filter and page: the agent
# answers with one page, so its answer stays within one frame (ADR-0078).
read -ra many <<<"$(python3 -c 'print(" ".join(f"198.18.{i // 250}.{i % 250 + 1}" for i in range(3000)))')"
f2b_many_restore() { x fail2ban-client set hostashi-panel unbanip "${many[@]}" >/dev/null 2>&1 || true; }
x fail2ban-client set hostashi-panel banip "${many[@]}" >/dev/null || { f2b_many_restore; fail "could not ban the test addresses"; }
[ "$(api GET '/api/v1/firewall/bans?perPage=100&page=3')" = 200 ] || { f2b_many_restore; fail "many bans through the panel: $(x cat /tmp/api.out)"; }
x cat /tmp/api.out | python3 -c 'import json,sys
r = json.load(sys.stdin)
assert r["total"] >= 3000 and len(r["addresses"]) == 100 and r["page"] == 3 and not r["truncated"], {k: r[k] for k in ("total", "page", "truncated")}' ||
  { f2b_many_restore; fail "many bans not paged: $(x head -c 300 /tmp/api.out)"; }
[ "$(api GET '/api/v1/firewall/bans?jail=hostashi-panel&address=198.18.3.0/24')" = 200 ] || { f2b_many_restore; fail "range filter: $(x cat /tmp/api.out)"; }
x cat /tmp/api.out | python3 -c 'import json,sys
r = json.load(sys.stdin)
assert r["total"] == 250 and all(a["address"].startswith("198.18.3.") for a in r["addresses"]), r["total"]' ||
  { f2b_many_restore; fail "range filter: $(x head -c 300 /tmp/api.out)"; }
f2b_many_restore
# recidive reads fail2ban's own Ban notices from the journal; the ban above
# is one. fail2ban-regex ignores ignoreip, so loopback counts here.
f2b=$(x fail2ban-regex systemd-journal recidive)
grep -Eq '^Lines: [0-9]+ lines, [0-9]+ ignored, [1-9][0-9]* matched' <<<"$f2b" || fail "recidive does not see the ban: $(grep -E '^Lines: ' <<<"$f2b")"
x fail2ban-client get hostashi-site-auth ignoreself | grep -x True >/dev/null || fail "jail does not ignore own addresses again"
[ "$(api GET '/api/v1/sites/wpqs/logs/access?lines=5')" = 200 ] || fail "access log through the panel after the rotation: $(x cat /tmp/api.out)"
unset f2b

# The staging password is in no file, log or journal of the server.
found=$(x grep -rlsF -- "$stpass" /var/lib/hostashi /var/lib/hostashi-agent /var/log/hostashi /run/hostashi-wp /etc/hostashi /etc/systemd/system || true)
[ -z "$found" ] || fail "the staging password is stored in: $found"
if x journalctl --no-pager -o cat | grep -F -- "$stpass" >/dev/null; then fail "the staging password is in the journal"; fi
x rm -f /tmp/wpqs.head /tmp/wpqs.body
rm -f /tmp/wpqs.code
[ "$(api DELETE /api/v1/databases/wpqs_wp)" = 204 ] || fail "delete clone database: $(x cat /tmp/api.out)"
[ "$(api DELETE /api/v1/sites/wpqs)" = 204 ] || fail "delete site wpqs: $(x cat /tmp/api.out)"
unset stpass stuser

step "a domain change rewrites WordPress's addresses (ADR-0080 part 6)"
# The site is on HTTP, so the change is live at once and the rewrite runs
# right after it; changing back rewrites again.
wp_siteurl() { x mariadb -Nse "SELECT option_value FROM wpq_wp.wp_options WHERE option_name='siteurl'"; }
wp_rewrite() {
  [ "$(api PUT /api/v1/sites/wpq/domains "{\"domains\":[\"$1\"],\"rewriteWordPress\":true}")" = 200 ] ||
    fail "change the domain of wpq to $1: $(x cat /tmp/api.out)"
  for _ in $(seq 1 60); do
    [ "$(wp_siteurl)" = "http://$1" ] && break
    sleep 2
  done
  [ "$(wp_siteurl)" = "http://$1" ] || {
    x journalctl --no-pager -o short-precise -u hostashi-wp-task@wpq.service -n 60 || true
    api GET /api/v1/sites/wpq/wordpress >/dev/null
    fail "siteurl after the change to $1: $(wp_siteurl) $(x cat /tmp/api.out)"
  }
  for _ in $(seq 1 30); do
    [ "$(api GET /api/v1/sites/wpq/wordpress)" = 200 ] || fail "WordPress state: $(x cat /tmp/api.out)"
    x grep -q '"rewrite"' /tmp/api.out || break
    sleep 2
  done
  ! x grep -q '"rewrite"' /tmp/api.out || fail "rewrite to $1 not finished: $(x cat /tmp/api.out)"
}
wp_rewrite wpqn.example.com
x mariadb -Nse "SELECT option_value FROM wpq_wp.wp_options WHERE option_name='home'" | grep -x 'http://wpqn.example.com' >/dev/null || fail "home not rewritten"
api GET '/api/v1/audit?action=site.wordpress.rewrite&limit=1' >/dev/null
x grep -q wpqn.example.com /tmp/api.out || fail "rewrite not in the audit log: $(x cat /tmp/api.out)"
wp_rewrite wpq.example.com

step "WordPress reinstall and a deleted WordPress (ADR-0069)"
# The panel sees the WordPress in the document root and its database.
[ "$(api GET /api/v1/sites/wpq/wordpress)" = 200 ] || fail "WordPress state: $(x cat /tmp/api.out)"
x grep -q '"installed":true' /tmp/api.out || fail "installed WordPress not seen: $(x cat /tmp/api.out)"
x grep -q '"database":"wpq_wp"' /tmp/api.out || fail "database of wp-config.php not seen: $(x cat /tmp/api.out)"
# Reinstall: only with the site's name typed; then the document root is
# emptied as the site user, WordPress gets a new database and the old one
# goes.
x runuser -u wpq -- sh -c 'echo stray >/home/wpq/htdocs/stray.txt'
[ "$(api POST /api/v1/sites/wpq/wordpress/reinstall '{"locale":"en_US","title":"Again","adminUser":"kim","adminEmail":"kim@example.com","confirm":"wpq.example.com"}')" = 422 ] ||
  fail "reinstall with a wrong confirmation: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/wpq/wordpress/reinstall '{"locale":"en_US","title":"Again","adminUser":"kim","adminEmail":"kim@example.com","confirm":"wpq"}')" = 202 ] ||
  fail "start WordPress reinstall: $(x cat /tmp/api.out)"
x grep -q '"database":"wpq_wp2"' /tmp/api.out || fail "database of the reinstall: $(x cat /tmp/api.out)"
x grep -q '"droppedDatabase":"wpq_wp"' /tmp/api.out || fail "old database not dropped: $(x cat /tmp/api.out)"
state=running
for _ in $(seq 1 150); do
  [ "$(api GET /api/v1/sites/wpq/wordpress)" = 200 ] || fail "WordPress state: $(x cat /tmp/api.out)"
  state=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["state"])')
  [ "$state" = running ] || break
  sleep 2
done
[ "$state" = succeeded ] || fail "WordPress reinstall ended '$state': $(x cat /tmp/api.out)"
x test ! -e /home/wpq/htdocs/stray.txt || fail "reinstall left the old files"
x grep -q "'DB_NAME', 'wpq_wp2'" /home/wpq/htdocs/wp-config.php || fail "wp-config.php of the reinstall"
[ "$(x mariadb -Nse "SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = 'wpq_wp'")" = 0 ] || fail "old WordPress database still there"
body=$(x curl -fsS -H 'Host: wpq.example.com' http://127.0.0.1/) || fail "front page after the reinstall"
grep -q '<title>Again' <<<"$body" || fail "front page after the reinstall: $(head -c 300 <<<"$body")"
code=$(x curl -sS -o /dev/null -w '%{http_code}' -H 'Host: wpq.example.com' http://127.0.0.1/wp-admin/)
[ "$code" = 302 ] || fail "/wp-admin/ after the reinstall answered $code"
# WordPress deleted in the file manager: the install is offered again.
x runuser -u wpq -- find /home/wpq/htdocs -mindepth 1 -delete
[ "$(api GET /api/v1/sites/wpq/wordpress)" = 200 ] || fail "WordPress state: $(x cat /tmp/api.out)"
x grep -q '"state":"none"' /tmp/api.out || fail "deleted WordPress still reported: $(x cat /tmp/api.out)"
x grep -q '"empty":true' /tmp/api.out || fail "empty document root not seen: $(x cat /tmp/api.out)"
[ "$(api DELETE /api/v1/databases/wpq_wp2)" = 204 ] || fail "delete WordPress database: $(x cat /tmp/api.out)"
[ "$(api DELETE /api/v1/sites/wpq)" = 204 ] || fail "delete site wpq: $(x cat /tmp/api.out)"
# The last site with wp-login.php rate limited took the jail with it.
x test ! -e /etc/fail2ban/jail.d/hostashi-wp-login.local || fail "WordPress login jail left without WordPress sites: $(x cat /etc/fail2ban/jail.d/hostashi-wp-login.local)"
unset wppass

step "TYPO3 commands through the panel API (ADR-0102)"
# A real TYPO3 in classic mode: the panel reads its version, and its own
# command line tool runs as the site user in hostashi-typo3-task@tq. Needs
# get.typo3.org, like a real server.
[ "$(api POST /api/v1/sites "{\"name\":\"tq\",\"php\":\"$ver\",\"profile\":\"typo3\",\"domains\":[\"tq.example.com\"]}")" = 201 ] ||
  fail "create TYPO3 site: $(x cat /tmp/api.out)"
# The profile's document root is public/; classic mode lives in it.
[ "$(api GET /api/v1/sites/tq)" = 200 ] || fail "TYPO3 site: $(x cat /tmp/api.out)"
tqdir=/home/tq/htdocs/$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin).get("webDir", ""))')
tqdir=${tqdir%/}
[ "$(api GET /api/v1/sites/tq/typo3)" = 200 ] || fail "TYPO3 state: $(x cat /tmp/api.out)"
x grep -q '"installed":false' /tmp/api.out || fail "TYPO3 seen in an empty site: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/tq/typo3/cache/flush)" = 409 ] || fail "flush without TYPO3: $(x cat /tmp/api.out)"
x /usr/bin/hostashi db create tq tq_db
xi /usr/bin/hostashi db user create tq_db tq_user <<<"Test-db-pass_12345"
xi runuser -u tq -- bash -s "$tqdir" "$ver" <<'SH' >/tmp/typo3-setup.log 2>&1 || fail "TYPO3 setup: $(tail -n 30 /tmp/typo3-setup.log)"
set -euo pipefail
export HOME=/home/tq
cd /home/tq
curl -fsSL --retry 3 -o typo3.tar.gz https://get.typo3.org/13/tar.gz
tar -xzf typo3.tar.gz -C "$1" --strip-components=1
rm typo3.tar.gz
cd "$1"
"php$2" typo3/sysext/core/bin/typo3 setup --driver=mysqli --host=localhost --port=3306 --dbname=tq_db --username=tq_user \
  --password=Test-db-pass_12345 --admin-username=kim --admin-user-password='Adm1n-Passw0rd!' --admin-email=kim@example.com \
  --project-name=Quick --server-type=other --no-interaction --force
mkdir -p typo3temp/var/cache/code/core
echo old >typo3temp/var/cache/code/core/hostashi-marker
SH
[ "$(api GET /api/v1/sites/tq/typo3)" = 200 ] || fail "TYPO3 state: $(x cat /tmp/api.out)"
x cat /tmp/api.out | python3 -c '
import json, sys
t = json.load(sys.stdin)
assert t["installed"] and t["mode"] == "classic" and t["version"].startswith("13.4."), t
assert not t["backendLocked"] and "task" not in t, t
assert t["release"]["latest"] == t["version"] and not t["release"]["security"], t
' || fail "TYPO3 state: $(x cat /tmp/api.out)"
# typo3_wait KIND waits for the end of the last task.
typo3_wait() {
  local state=running
  for _ in $(seq 1 60); do
    [ "$(api GET /api/v1/sites/tq/typo3)" = 200 ] || fail "TYPO3 state: $(x cat /tmp/api.out)"
    state=$(x cat /tmp/api.out | python3 -c 'import json,sys; t=json.load(sys.stdin)["task"]; print(t["state"] if t["kind"] == sys.argv[1] else "other")' "$1")
    [ "$state" = running ] || break
    sleep 1
  done
  if [ "$state" != succeeded ]; then
    x journalctl --no-pager -o short-precise -u hostashi-typo3-task@tq.service -n 60 || true
    fail "TYPO3 $1 ended '$state': $(x cat /tmp/api.out)"
  fi
}
[ "$(api POST /api/v1/sites/tq/typo3/cache/flush)" = 202 ] || fail "flush TYPO3 caches: $(x cat /tmp/api.out)"
typo3_wait cache-flush
x test ! -e "$tqdir/typo3temp/var/cache/code/core/hostashi-marker" || fail "the flush left TYPO3's cache"
[ -z "$(x find "$tqdir" ! -user tq -print -quit)" ] || fail "the flush left files of another user"
exposure hostashi-typo3-task@tq.service 2.8
[ "$(api PUT /api/v1/sites/tq/typo3/backend-lock '{"locked":true}')" = 202 ] || fail "lock TYPO3 backend: $(x cat /tmp/api.out)"
typo3_wait backend-lock
x grep -q '"backendLocked":true' /tmp/api.out || fail "locked backend not seen: $(x cat /tmp/api.out)"
[ "$(api PUT /api/v1/sites/tq/typo3/backend-lock '{"locked":false}')" = 202 ] || fail "unlock TYPO3 backend: $(x cat /tmp/api.out)"
typo3_wait backend-unlock
x grep -q '"backendLocked":false' /tmp/api.out || fail "unlocked backend not seen: $(x cat /tmp/api.out)"
# The scheduler: off while the extension is not active, then a cron job.
[ "$(api PUT /api/v1/sites/tq/typo3/scheduler '{"enabled":true}')" = 409 ] || fail "scheduler without its extension: $(x cat /tmp/api.out)"
out=$(x runuser -u tq -- env HOME=/home/tq bash -c "cd '$tqdir' && php$ver typo3/sysext/core/bin/typo3 extension:activate scheduler && php$ver typo3/sysext/core/bin/typo3 extension:setup" 2>&1) ||
  fail "activate TYPO3's scheduler: $out"
[ "$(api PUT /api/v1/sites/tq/typo3/scheduler '{"enabled":true}')" = 200 ] || fail "TYPO3 scheduler on: $(x cat /tmp/api.out)"
tqjob=$(x cat /tmp/api.out | python3 -c 'import json,sys; s=json.load(sys.stdin)["scheduler"]; assert s["enabled"], s; print(s["jobId"])') ||
  fail "TYPO3 scheduler not on: $(x cat /tmp/api.out)"
x systemctl is-active --quiet "hostashi-cron-tq-$tqjob.timer" || fail "TYPO3 scheduler timer not running"
x systemctl start "hostashi-cron-tq-$tqjob.service" || {
  x journalctl --no-pager -o cat -u "hostashi-cron-tq-$tqjob.service" -n 40 || true
  fail "TYPO3's scheduler failed"
}
[ "$(api PUT /api/v1/sites/tq/typo3/scheduler '{"enabled":false}')" = 200 ] || fail "TYPO3 scheduler off: $(x cat /tmp/api.out)"
x test ! -e "/etc/systemd/system/hostashi-cron-tq-$tqjob.timer" || fail "TYPO3 scheduler timer left"
[ "$(api DELETE /api/v1/databases/tq_db)" = 204 ] || fail "delete TYPO3 database: $(x cat /tmp/api.out)"
[ "$(api DELETE /api/v1/sites/tq)" = 204 ] || fail "delete site tq: $(x cat /tmp/api.out)"
x test ! -e /etc/systemd/system/hostashi-typo3-task@tq.service.d || fail "unit drop-ins of the deleted TYPO3 site left"
unset tqdir tqjob

step "a second storage pool on its own volume (ADR-0016, spike S9)"
# An ext4 file system on a loop device inside the container stands in for
# a provider volume. Hostashi never formats or mounts: the admin does.
x truncate -s 256M /var/tmp/vol1.img
loopdev=$(x losetup -f --show /var/tmp/vol1.img)
x install -d -m 0755 /srv/vol1 /srv/plain
# With project quota where the host kernel has the quota format module, as
# the wiki tells admins; without it the pool must still work, unlimited.
volopts=nosuid,nodev
volquota=off
if x mkfs.ext4 -q -O quota,project -E quotatype=prjquota "$loopdev" &&
  x mount -o nosuid,nodev,prjquota "$loopdev" /srv/vol1 2>/dev/null; then
  x umount /srv/vol1
  volopts=nosuid,nodev,prjquota
  volquota=enforced
else
  echo "no project quota on the loop volume (host lacks quota_v2), pool without disk limits"
  x mkfs.ext4 -q -F "$loopdev"
fi
if out=$(x /usr/bin/hostashi pool add vol1 /srv/vol1 2>&1); then fail "an unmounted directory became a pool: $out"; fi
grep -q 'not a mount point' <<<"$out" || fail "unmounted directory refused without the reason: $out"
x mount -o "$volopts" "$loopdev" /srv/vol1
# The container's root mount is private, so a new mount does not reach the
# agent's own mount namespace as it would on a server (shared /); a restart
# gives the agent a fresh view.
x systemctl restart hostashi-agent.service
for _ in $(seq 1 30); do x /usr/bin/hostashi ping >/dev/null 2>&1 && break; sleep 1; done
if out=$(x /usr/bin/hostashi pool add vol1 /srv/vol1 2>&1); then fail "a volume without fstab entry became a pool: $out"; fi
grep -q 'no entry in /etc/fstab' <<<"$out" || fail "missing fstab entry refused without the reason: $out"
x sh -c "echo '$loopdev /srv/vol1 ext4 $volopts,nofail 0 2' >>/etc/fstab"
x systemctl daemon-reload
for p in /etc/vol1 /srv/plain /srv; do
  if x /usr/bin/hostashi pool add bad "$p" >/dev/null 2>&1; then fail "$p became a pool"; fi
done
x /usr/bin/hostashi pool add vol1 /srv/vol1 || fail "pool add"
expect_mode /srv/vol1 "711 root:root"
expect_mode /srv/vol1/.hostashi-pool "644 root:root"
x /usr/bin/hostashi pool list | grep "^vol1	/srv/vol1	sites=0	quota=$volquota$" >/dev/null || fail "pool list: $(x /usr/bin/hostashi pool list)"
# The running PHP master of wp got the new pool hidden right away.
wpunit="hostashi-php-$ver@wp.service"
x grep -qx 'TemporaryFileSystem=/srv/vol1:ro' "/etc/systemd/system/$wpunit.d/50-hostashi-slice.conf" || fail "wp's drop-in does not hide vol1"
[ "$(api POST /api/v1/sites "{\"name\":\"big\",\"pool\":\"vol1\",\"php\":\"$ver\",\"domains\":[\"big.example.com\"]}")" = 201 ] ||
  fail "create site on vol1: $(x cat /tmp/api.out)"
expect_mode /srv/vol1/big "750 big:www-data"
[ "$(x findmnt -no SOURCE -T /srv/vol1/big)" = "$loopdev" ] || fail "big's home is not on the volume"
xi runuser -u big -- sh -c 'cat >/srv/vol1/big/htdocs/index.php' <<<'<?php echo "big on vol1";'
[ "$(x curl -fsS -H 'Host: big.example.com' http://127.0.0.1/)" = "big on vol1" ] || fail "site on vol1 does not answer"
bigunit="hostashi-php-$ver@big.service"
# A running pool gets an extension that is installed later (ADR-0019
# Addendum 1): php-install restarts the running pools of that version.
xi runuser -u big -- sh -c 'cat >/srv/vol1/big/htdocs/ext.php' <<<'<?php echo extension_loaded("imagick") ? "imagick:yes" : "imagick:no";'
[ "$(x curl -fsS -H 'Host: big.example.com' http://127.0.0.1/ext.php)" = "imagick:yes" ] || fail "imagick not loaded in big's pool"
x env DEBIAN_FRONTEND=noninteractive apt-get purge -y -qq "php$ver-imagick" >/dev/null 2>&1 || fail "purge php$ver-imagick"
got=""
for _ in $(seq 1 20); do
  got=$(x curl -fsS -H 'Host: big.example.com' http://127.0.0.1/ext.php) && [ "$got" = "imagick:no" ] && break
  sleep 1
done
[ "$got" = "imagick:no" ] || fail "big's pool still has imagick after the purge: $got"
x systemctl is-active --quiet "$bigunit" || fail "big's pool not running before the extension comes back"
out=$(x /usr/local/lib/hostashi/php-install extensions 2>&1) || { echo "$out" >&2; fail "php-install extensions"; }
grep -q "installing php$ver-imagick" <<<"$out" || fail "php-install extensions did not install php$ver-imagick: $out"
got=""
for _ in $(seq 1 20); do
  got=$(x curl -fsS -H 'Host: big.example.com' http://127.0.0.1/ext.php) && [ "$got" = "imagick:yes" ] && break
  sleep 1
done
[ "$got" = "imagick:yes" ] || fail "big's running pool did not get imagick: $got"
out=$(x /usr/local/lib/hostashi/php-install missing)
[ -z "$out" ] || fail "php-install missing after extensions: $out"
x systemctl show -p RequiresMountsFor --value "$bigunit" | grep -w /srv/vol1/big >/dev/null || fail "big's PHP unit does not require its volume"
x systemctl show -p After --value "$bigunit" | grep -w srv-vol1.mount >/dev/null || fail "big's PHP unit is not ordered after its volume"
# Each master sees only its own home, on either pool.
seen=$(x sh -c "ls -A /proc/\$(systemctl show -p MainPID --value $wpunit)/root/srv/vol1")
[ -z "$seen" ] || fail "wp's PHP master sees on vol1: $seen"
seen=$(x sh -c "ls -A /proc/\$(systemctl show -p MainPID --value $bigunit)/root/srv/vol1")
[ "$seen" = big ] || fail "big's PHP master sees on vol1: $seen"
seen=$(x sh -c "ls -A /proc/\$(systemctl show -p MainPID --value $bigunit)/root/home")
[ -z "$seen" ] || fail "big's PHP master sees in /home: $seen"
if x runuser -u wp -- ls /srv/vol1 >/dev/null 2>&1; then fail "wp lists vol1"; fi
if x /usr/bin/hostashi pool remove vol1 >/dev/null 2>&1; then fail "a pool with a site was removed"; fi
doc=$(x /usr/bin/hostashi doctor || true)
grep -Eq "^  ok    system.pool.volume +pool vol1 \(/srv/vol1\) is mounted with its marker" <<<"$doc" || fail "doctor on vol1: $doc"
grep -Eq "^  ok    system.quota +/srv/vol1: disk limits are enforced" <<<"$doc" || [ "$volquota" = off ] || fail "doctor quota on vol1: $doc"
# Rename and default (ADR-0016 addendum 2): through the API, so the
# panel's site follows; the path and the home stay.
x /usr/bin/hostashi pool rename vol1 fast >/dev/null || fail "pool rename"
pl=$(x /usr/bin/hostashi pool list)
grep "^fast	/srv/vol1	sites=1	" <<<"$pl" >/dev/null || fail "pool list after rename: $pl"
[ "$(api GET /api/v1/sites/big)" = 200 ] || fail "get big: $(x cat /tmp/api.out)"
x grep '"pool":"fast"' /tmp/api.out >/dev/null || fail "big after rename: $(x cat /tmp/api.out)"
[ "$(x curl -fsS -H 'Host: big.example.com' http://127.0.0.1/)" = "big on vol1" ] || fail "big does not answer after the rename"
x /usr/bin/hostashi pool default fast >/dev/null || fail "pool default"
pl=$(x /usr/bin/hostashi pool list)
grep "^fast	/srv/vol1	sites=1	quota=[a-z]*	default$" <<<"$pl" >/dev/null || fail "pool list after default: $pl"
[ "$(api POST /api/v1/sites '{"name":"dflt","domains":["dflt.example.com"]}')" = 201 ] || fail "create site on the default pool: $(x cat /tmp/api.out)"
x test -d /srv/vol1/dflt || fail "a site without a pool did not land on the default pool"
[ "$(api DELETE /api/v1/sites/dflt)" = 204 ] || fail "delete site dflt: $(x cat /tmp/api.out)"
x /usr/bin/hostashi pool default default >/dev/null || fail "pool default back"
[ "$(api POST /api/v1/pools/fast/rename '{"name":"vol1"}')" = 200 ] || fail "rename back: $(x cat /tmp/api.out)"
# Move big to the default pool and back (ADR-0082): two passes, the
# switch, the old home put aside below .hostashi-moved.
move_site() { # site pool
  [ "$(api POST "/api/v1/sites/$1/move" "{\"pool\":\"$2\",\"allowNoQuota\":true}")" = 202 ] || fail "move $1 to $2: $(x cat /tmp/api.out)"
  for _ in $(seq 1 120); do
    [ "$(api GET "/api/v1/sites/$1/move")" = 200 ] || fail "move state of $1: $(x cat /tmp/api.out)"
    x grep -q '"running":false' /tmp/api.out && break
    sleep 1
  done
  x grep -q '"phase":"done"' /tmp/api.out || fail "move $1 to $2: $(x cat /tmp/api.out)"
}
x runuser -u big -- sh -c 'mkdir -p /srv/vol1/big/data && echo kept >/srv/vol1/big/data/note && ln /srv/vol1/big/data/note /srv/vol1/big/data/hard'
move_site big default
expect_mode /home/big "750 big:www-data"
[ "$(x getent passwd big | cut -d: -f6)" = /home/big ] || fail "big's account home after the move: $(x getent passwd big)"
[ "$(x stat -c %h /home/big/data/note)" = 2 ] || fail "the hard link did not survive the move"
[ "$(x curl -fsS -H 'Host: big.example.com' http://127.0.0.1/)" = "big on vol1" ] || fail "big does not answer from its new pool"
x systemctl show -p RequiresMountsFor --value "$bigunit" | grep -w /home/big >/dev/null || fail "big's PHP unit does not require its new home"
x test ! -e /srv/vol1/big || fail "the old home is still in place"
x sh -c 'ls -d /srv/vol1/.hostashi-moved/big-*' >/dev/null || fail "the old home was not put aside"
{ [ "$(api GET /api/v1/sites/big)" = 200 ] && x grep -q '"pool":"default"' /tmp/api.out; } || fail "big's pool in the panel: $(x cat /tmp/api.out)"
move_site big vol1
[ "$(x curl -fsS -H 'Host: big.example.com' http://127.0.0.1/)" = "big on vol1" ] || fail "big does not answer after moving back"
[ "$(x findmnt -no SOURCE -T /srv/vol1/big)" = "$loopdev" ] || fail "big's home is not back on the volume"
[ "$(x cat /srv/vol1/big/data/note)" = kept ] || fail "big's files after moving back"
x rm -rf /srv/vol1/.hostashi-moved /srv/vol1/.hostashi-move /home/.hostashi-moved /home/.hostashi-move
[ "$(api DELETE /api/v1/sites/big)" = 204 ] || fail "delete site big: $(x cat /tmp/api.out)"
# A missing volume (as after a boot without it): doctor fails the pool and
# does not report the root disk's free space for its path.
x umount /srv/vol1
x systemctl restart hostashi-agent.service
for _ in $(seq 1 30); do x /usr/bin/hostashi ping >/dev/null 2>&1 && break; sleep 1; done
rc=0
doc=$(x /usr/bin/hostashi doctor) || rc=$?
[ "$rc" != 0 ] || fail "doctor passed with the pool's volume missing"
grep -Eq "^  FAIL  system.pool.volume +pool vol1 \(/srv/vol1\) is not available" <<<"$doc" || fail "doctor without vol1: $doc"
if grep -Eq "^  [a-zA-Z]+ +system.disk +/srv/vol1:" <<<"$doc"; then fail "doctor reports disk space below the missing volume: $doc"; fi
x mount /srv/vol1
x systemctl restart hostashi-agent.service
for _ in $(seq 1 30); do x /usr/bin/hostashi ping >/dev/null 2>&1 && break; sleep 1; done
x /usr/bin/hostashi pool remove vol1 || fail "pool remove"
x test ! -e /srv/vol1/.hostashi-pool || fail "marker left after pool remove"
x grep -q 'TemporaryFileSystem' "/etc/systemd/system/$wpunit.d/50-hostashi-slice.conf" && fail "wp still hides the removed pool"
x umount /srv/vol1
x sed -i '\#/srv/vol1#d' /etc/fstab
x systemctl daemon-reload
x losetup -d "$loopdev"
x rm -f /var/tmp/vol1.img
x rmdir /srv/vol1 /srv/plain

step "cron jobs of a site (ADR-0028)"
# The job writes who and where it runs, and whether other homes and /etc
# are hidden or read-only for it.
[ "$(api POST /api/v1/sites/wp/cron '{"schedule":"*/5 * * * *","command":"{ id -un; pwd; ls /home; touch /etc/x 2>/dev/null && echo etc-writable; echo 100%; } > cron.out 2>&1"}')" = 201 ] ||
  fail "create cron job: $(x cat /tmp/api.out)"
cid=$(x cat /tmp/api.out | sed -n 's/^{"id":\([0-9]*\),.*/\1/p')
[ -n "$cid" ] || fail "no cron job id: $(x cat /tmp/api.out)"
cunit="hostashi-cron-wp-$cid"
x systemctl is-active --quiet "$cunit.timer" || fail "cron timer not running"
x systemctl is-enabled --quiet "$cunit.timer" || fail "cron timer not enabled"
[ "$(x stat -c '%a %U:%G' "/var/lib/hostashi-cron/wp/$cid.sh")" = "640 root:wp" ] || fail "cron script has the wrong owner or mode"
[ "$(x systemctl show -P Nice "$cunit.service")" = 10 ] || fail "cron job does not run with Nice=10"
[ "$(x systemctl show -P Slice "$cunit.service")" = hostashi-site-wp.slice ] || fail "cron job is not in the site's slice"
[ "$(api POST "/api/v1/sites/wp/cron/$cid/run")" = 202 ] || fail "run cron job: $(x cat /tmp/api.out)"
for _ in $(seq 1 30); do x test -s /home/wp/cron.out && ! x systemctl is-active --quiet "$cunit.service" && break; sleep 1; done
out=$(x cat /home/wp/cron.out)
[ "$out" = "$(printf 'wp\n/home/wp\nwp\n100%%')" ] || fail "cron job wrote '$out'"
if [ "$(api GET /api/v1/sites/wp/cron)" != 200 ] || ! x grep -q '"result":"success"' /tmp/api.out || ! x grep -q '"exitStatus":0' /tmp/api.out; then
  fail "cron status: $(x cat /tmp/api.out)"
fi
# The next run comes from systemd as a Unix time, not "not planned".
x grep -q '"next":[1-9][0-9]\{9\}' /tmp/api.out || fail "cron job without a next run: $(x cat /tmp/api.out)"
# The output of the last run comes from the journal (ADR-0028 Addendum 1):
# standard output and error of this run only.
[ "$(api PUT "/api/v1/sites/wp/cron/$cid" '{"schedule":"*/5 * * * *","command":"echo cron-stdout; echo cron-stderr >&2"}')" = 200 ] || fail "change cron job: $(x cat /tmp/api.out)"
[ "$(api POST "/api/v1/sites/wp/cron/$cid/run")" = 202 ] || fail "run cron job again: $(x cat /tmp/api.out)"
for _ in $(seq 1 30); do
  [ "$(api GET "/api/v1/sites/wp/cron/$cid/output")" = 200 ] && x grep -q cron-stderr /tmp/api.out && break
  sleep 1
done
x grep -q "\"ran\":true,\"lines\":\[\"cron-stdout\",\"cron-stderr\"\]" /tmp/api.out || fail "cron job output: $(x cat /tmp/api.out)"
# journald stores a line without _SYSTEMD_INVOCATION_ID when the process
# that wrote it has exited before journald looks it up (a short command
# such as date). Such lines still belong to the run. Holding journald back
# until the job is done makes every line of the run one of them.
[ "$(api PUT "/api/v1/sites/wp/cron/$cid" '{"schedule":"*/5 * * * *","command":"echo cron-late; date -u +cron-date-%Y"}')" = 200 ] || fail "change cron job: $(x cat /tmp/api.out)"
cinv=$(x systemctl show -P InvocationID "$cunit.service")
jpid=$(x pidof systemd-journald)
[ -n "$jpid" ] || fail "no systemd-journald"
x kill -STOP "$jpid"
crun=$(api POST "/api/v1/sites/wp/cron/$cid/run")
for _ in $(seq 1 30); do
  [ "$(x systemctl show -P InvocationID "$cunit.service")" != "$cinv" ] && ! x systemctl is-active --quiet "$cunit.service" && break
  sleep 1
done
x kill -CONT "$jpid"
[ "$crun" = 202 ] || fail "run cron job a third time: $(x cat /tmp/api.out)"
for _ in $(seq 1 30); do
  [ "$(api GET "/api/v1/sites/wp/cron/$cid/output")" = 200 ] && x grep -q cron-date- /tmp/api.out && break
  sleep 1
done
x grep -q "\"ran\":true,\"lines\":\[\"cron-late\",\"cron-date-[0-9]\{4\}\"\]" /tmp/api.out || fail "cron job output without invocation ids: $(x cat /tmp/api.out)"
# The last runs come from systemd's own journal entries (ADR-0028
# Addendum 2), newest first; the output of an earlier run is that run's.
[ "$(api GET "/api/v1/sites/wp/cron/$cid/runs")" = 200 ] || fail "cron job runs: $(x cat /tmp/api.out)"
x grep -q '"runs":\[{"id":"[0-9a-f]\{32\}","start":[1-9][0-9]\{9\},"end":[1-9][0-9]\{9\},"running":false,"result":"success","exitStatus":0},{' /tmp/api.out ||
  fail "cron job runs: $(x cat /tmp/api.out)"
# The run that printed cron-stdout is an earlier one; the timer may have
# added a run in between, so every listed run is looked at.
cfound=
for crun in $(x cat /tmp/api.out | grep -o '"id":"[0-9a-f]\{32\}"' | cut -d'"' -f4); do
  [ "$(api GET "/api/v1/sites/wp/cron/$cid/output?run=$crun")" = 200 ] || fail "output of cron run $crun: $(x cat /tmp/api.out)"
  if x grep -q "\"ran\":true,\"lines\":\[\"cron-stdout\",\"cron-stderr\"\]" /tmp/api.out; then cfound=1; break; fi
done
[ -n "$cfound" ] || fail "no earlier cron run with its own output"
[ "$(api GET "/api/v1/sites/wp/cron/$cid/output?run=ffffffffffffffffffffffffffffffff")" = 404 ] || fail "output of an unknown cron run: $(x cat /tmp/api.out)"
# Pause, then a disabled site keeps the timer stopped until it is enabled.
[ "$(api PUT "/api/v1/sites/wp/cron/$cid" '{"schedule":"*/5 * * * *","command":"true","paused":true}')" = 200 ] || fail "pause: $(x cat /tmp/api.out)"
! x systemctl is-active --quiet "$cunit.timer" || fail "paused cron timer still running"
[ "$(api PUT "/api/v1/sites/wp/cron/$cid" '{"schedule":"*/5 * * * *","command":"true"}')" = 200 ] || fail "resume: $(x cat /tmp/api.out)"
x systemctl is-active --quiet "$cunit.timer" || fail "resumed cron timer not running"
[ "$(api PUT /api/v1/sites/wp/disabled '{"disabled":true}')" = 200 ] || fail "disable site: $(x cat /tmp/api.out)"
! x systemctl is-active --quiet "$cunit.timer" || fail "cron timer of a disabled site still running"
[ "$(api POST "/api/v1/sites/wp/cron/$cid/run")" = 409 ] || fail "run on a disabled site: $(x cat /tmp/api.out)"
[ "$(api PUT /api/v1/sites/wp/disabled '{"disabled":false}')" = 200 ] || fail "enable site: $(x cat /tmp/api.out)"
x systemctl is-active --quiet "$cunit.timer" || fail "cron timer not back after enabling the site"
[ "$(api DELETE /api/v1/sites/wp)" = 204 ] || fail "delete PHP site: $(x cat /tmp/api.out)"
x test ! -e "/etc/systemd/system/$cunit.timer" || fail "cron units of a deleted site still there"
x test ! -e /var/lib/hostashi-cron/wp || fail "cron scripts of a deleted site still there"
! x systemctl is-active --quiet "hostashi-php-$ver@wp.service" || fail "PHP unit still running after delete"
x test ! -e /home/wp || fail "PHP site home still there"
[ -z "$(x mariadb -Nse "SELECT 1 FROM mysql.user WHERE User='wp_api'")" ] || fail "database user of a deleted site still there"
[ -z "$(x mariadb -Nse "SHOW DATABASES LIKE 'wp\_api'")" ] || fail "database of a deleted site still there"

step "Git deploy of a site (ADR-0062)"
[ "$(api POST /api/v1/sites '{"name":"gitsite","domains":["gitsite.example.com"]}')" = 201 ] || fail "create Git site: $(x cat /tmp/api.out)"
x sh -c 'echo before > /home/gitsite/htdocs/before.txt && chown gitsite:gitsite /home/gitsite/htdocs/before.txt' || fail "seed the deploy directory"
# A small public repository on GitHub, fetched with depth 1 by go-git.
[ "$(api PUT /api/v1/sites/gitsite/git '{"url":"https://github.com/octocat/Hello-World.git","branch":"master","auth":"none","deployDir":"htdocs","keep":2,"buildTimeoutMinutes":5,"shared":[".env"],"commands":["test -f README","echo built > built.txt","cat /proc/self/cgroup > cgroup.txt"]}')" = 200 ] ||
  fail "set Git: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/gitsite/deploys)" = 202 ] || fail "start deploy: $(x cat /tmp/api.out)"
did=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
[ "$(api POST /api/v1/sites/gitsite/deploys)" = 409 ] || fail "second deploy while one runs: $(x cat /tmp/api.out)"
dstate=""
for _ in $(seq 1 90); do
  [ "$(api GET /api/v1/sites/gitsite/deploys)" = 200 ] || fail "list deploys: $(x cat /tmp/api.out)"
  dstate=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["state"])')
  case $dstate in succeeded | failed) break ;; esac
  sleep 2
done
[ "$dstate" = succeeded ] || fail "deploy $did ended $dstate: $(x cat /tmp/api.out); log: $(x cat "/var/log/hostashi/app/gitsite/deploy-$did.log")"
x grep -q '"commit":"[0-9a-f]\{40\}"' /tmp/api.out || fail "deploy without a commit: $(x cat /tmp/api.out)"
[ "$(x readlink /home/gitsite/htdocs)" = ".deploy/releases/$did" ] || fail "htdocs is not the link to release $did: $(x ls -la /home/gitsite)"
x test -f /home/gitsite/htdocs/README || fail "README not deployed"
[ "$(x stat -c '%U' "/home/gitsite/.deploy/releases/$did/built.txt")" = gitsite ] || fail "build command did not run as the site user"
# The build runs in its own unit, which has no credentials, not in the
# deploy unit that fetched with the token or key.
x grep -q 'hostashi-build@gitsite.service' "/home/gitsite/.deploy/releases/$did/cgroup.txt" ||
  fail "build did not run in hostashi-build@: $(x cat "/home/gitsite/.deploy/releases/$did/cgroup.txt")"
[ "$(x stat -c '%U' /home/gitsite/htdocs)" = gitsite ] || fail "the deploy link is not the site user's"
x test -f /home/gitsite/.deploy/releases/0-initial/before.txt || fail "the files from before the first deploy were not kept"
x test -L /home/gitsite/htdocs/.env || fail "shared .env is no link"
x test ! -e /home/gitsite/htdocs/.git || fail "release has a .git"
body=$(x curl -fsS -H 'Host: gitsite.example.com' http://127.0.0.1/built.txt) || fail "nginx does not serve the release"
[ "$body" = built ] || fail "release served '$body'"
# The web server's settings apply again with the deploy link in place.
[ "$(api PUT /api/v1/sites/gitsite/disabled '{"disabled":true}')" = 200 ] || fail "disable Git site: $(x cat /tmp/api.out)"
[ "$(api PUT /api/v1/sites/gitsite/disabled '{"disabled":false}')" = 200 ] || fail "enable Git site: $(x cat /tmp/api.out)"
expect_mode /var/lib/hostashi-deploy/gitsite/build.sh "640 root:gitsite"
x test ! -e /run/hostashi-deploy/gitsite/token || fail "credentials left after the run"
# systemd releases a unit's credentials only when it stops; the agent stops
# a finished run, which RemainAfterExit= would otherwise keep active.
[ "$(x systemctl show -p ActiveState --value hostashi-deploy@gitsite.service)" = inactive ] ||
  fail "the finished deploy unit is still $(x systemctl show -p ActiveState --value hostashi-deploy@gitsite.service)"
[ "$(x systemctl show -p ActiveState --value hostashi-build@gitsite.service)" = inactive ] ||
  fail "the finished build unit is still $(x systemctl show -p ActiveState --value hostashi-build@gitsite.service)"
[ "$(api GET "/api/v1/sites/gitsite/deploys/$did/log")" = 200 ] || fail "deploy log: $(x cat /tmp/api.out)"
x grep -q 'echo built' /tmp/api.out || fail "log without the build command: $(x cat /tmp/api.out)"
# Git's progress is written as plain lines, without the carriage returns
# that redraw a terminal line.
! x grep -q $'\r' "/var/log/hostashi/app/gitsite/deploy-$did.log" ||
  fail "deploy log with carriage returns: $(x cat -A "/var/log/hostashi/app/gitsite/deploy-$did.log")"
# Rollback to the files from before is not offered; back to the deploy
# itself is a switch without a build.
[ "$(api POST "/api/v1/sites/gitsite/deploys/$did/rollback")" = 200 ] || fail "rollback: $(x cat /tmp/api.out)"
x grep -q '"kind":"rollback"' /tmp/api.out || fail "rollback answer: $(x cat /tmp/api.out)"
[ "$(x readlink /home/gitsite/htdocs)" = ".deploy/releases/$did" ] || fail "rollback moved the link"
# The webhook: a push to the branch deploys, a wrong secret is refused and
# logged for fail2ban.
[ "$(api POST /api/v1/sites/gitsite/git/webhook)" = 200 ] || fail "webhook on: $(x cat /tmp/api.out)"
hpath=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["path"])')
hsecret=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["secret"])')
hcode=$(x curl -sS -o /tmp/hook.out -w '%{http_code}' -X POST -H 'Content-Type: application/json' -H 'X-Gitlab-Event: Push Hook' \
  -H 'X-Gitlab-Token: wrong' --data '{"ref":"refs/heads/master"}' "http://127.0.0.1:8080$hpath")
[ "$hcode" = 401 ] || fail "webhook with a wrong token: $hcode $(x cat /tmp/hook.out)"
hcode=$(x curl -sS -o /tmp/hook.out -w '%{http_code}' -X POST -H 'Content-Type: application/json' -H 'X-Gitlab-Event: Push Hook' \
  -H "X-Gitlab-Token: $hsecret" --data '{"ref":"refs/heads/master"}' "http://127.0.0.1:8080$hpath")
[ "$hcode" = 202 ] || fail "webhook push: $hcode $(x cat /tmp/hook.out)"
x grep -q '"started"' /tmp/hook.out || fail "webhook push did not start a deploy: $(x cat /tmp/hook.out)"
for _ in $(seq 1 90); do
  api GET /api/v1/sites/gitsite/deploys >/dev/null
  dstate=$(x cat /tmp/api.out | python3 -c 'import json,sys; d=json.load(sys.stdin)[0]; print(d["state"] if d["source"]=="webhook" else "none")')
  case $dstate in succeeded | failed | none) break ;; esac
  sleep 2
done
[ "$dstate" = succeeded ] || fail "webhook deploy ended $dstate: $(x cat /tmp/api.out)"
did=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["id"])')
[ "$(x readlink /home/gitsite/htdocs)" = ".deploy/releases/$did" ] || fail "the webhook deploy did not go live"
x journalctl -u hostashi.service --no-pager -o cat | grep -F '"msg":"auth.failed","kind":"webhook"' >/dev/null ||
  fail "no fail2ban line for the wrong webhook token"
# A failing build never goes live.
[ "$(api PUT /api/v1/sites/gitsite/git '{"url":"https://github.com/octocat/Hello-World.git","branch":"master","auth":"none","deployDir":"htdocs","keep":2,"buildTimeoutMinutes":5,"commands":["false"]}')" = 200 ] ||
  fail "set failing build: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/gitsite/deploys)" = 202 ] || fail "start failing deploy: $(x cat /tmp/api.out)"
for _ in $(seq 1 90); do
  api GET /api/v1/sites/gitsite/deploys >/dev/null
  dstate=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["state"])')
  case $dstate in succeeded | failed) break ;; esac
  sleep 2
done
[ "$dstate" = failed ] || fail "failing build ended $dstate"
[ "$(x readlink /home/gitsite/htdocs)" = ".deploy/releases/$did" ] || fail "a failed build went live"
# Its release is deleted right away, its log stays.
fid=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["id"])')
for _ in $(seq 1 10); do
  x test -e "/home/gitsite/.deploy/releases/$fid" || break
  sleep 1
done
x test ! -e "/home/gitsite/.deploy/releases/$fid" || fail "the release of the failed build was kept"
x test -s "/var/log/hostashi/app/gitsite/deploy-$fid.log" || fail "the log of the failed build is gone"
# The host key of an SSH repository: the panel reads what the server
# presents and pins the key the administrator confirms. It refuses the
# machine's own address, so a second sshd in a network namespace stands in
# for another machine.
gitset() {
  [ "$(api PUT /api/v1/sites/gitsite/git "{\"url\":\"ssh://git@$1:2296/acme/site.git\",\"branch\":\"master\",\"auth\":\"ssh\",\"deployDir\":\"htdocs\",\"keep\":2,\"buildTimeoutMinutes\":5}")" = 200 ] ||
    fail "set SSH Git: $(x cat /tmp/api.out)"
}
gitset "$ext_ip"
[ "$(api POST /api/v1/sites/gitsite/git/hostkey/scan)" = 422 ] || fail "scan of the machine's own address: $(x cat /tmp/api.out)"
x grep -q 'is an address of this server' /tmp/api.out || fail "scan of the machine's own address: $(x cat /tmp/api.out)"
x sh -ec 'mkdir -p /run/sshd
  ip netns add githost
  ip link add githost0 type veth peer name githost1 netns githost
  ip addr add 10.213.7.1/30 dev githost0
  ip link set githost0 up
  ip -n githost addr add 10.213.7.2/30 dev githost1
  ip -n githost link set githost1 up
  ip netns exec githost /usr/sbin/sshd -p 2296 -o ListenAddress=10.213.7.2' || fail "start the Git server's sshd"
gitset 10.213.7.2
[ "$(api POST /api/v1/sites/gitsite/deploys)" = 409 ] || fail "deploy without a confirmed host key: $(x cat /tmp/api.out)"
x grep -q host_key_unconfirmed /tmp/api.out || fail "deploy without host key: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/gitsite/git/hostkey/scan)" = 200 ] || fail "scan host key: $(x cat /tmp/api.out)"
hkfp=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["fingerprint"])')
hkey=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["key"])')
[ "$hkfp" = "$(x ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub | awk '{print $2}')" ] || fail "scanned fingerprint $hkfp is not the server's"
[ "$(api PUT /api/v1/sites/gitsite/git/hostkey "{\"key\":\"$hkey\"}")" = 200 ] || fail "confirm host key: $(x cat /tmp/api.out)"
x grep -q "\"hostKeyFingerprint\":\"$hkfp\"" /tmp/api.out || fail "confirmed host key not shown: $(x cat /tmp/api.out)"
x pkill -f 'sshd -p 2296' || true
x sh -c "ip link del githost0; ip netns del githost"
# The backup learns the deploy directory from the switches (ADR-0062
# Addendum 1); the delete forgets it.
x grep -q '"gitsite": "htdocs"' /var/lib/hostashi-agent/deploy/dirs.json || fail "deploy directory not recorded: $(x cat /var/lib/hostashi-agent/deploy/dirs.json)"
expect_mode /var/lib/hostashi-agent/deploy/dirs.json "600 root:root"
[ "$(api DELETE /api/v1/sites/gitsite)" = 204 ] || fail "delete Git site: $(x cat /tmp/api.out)"
! x grep -q gitsite /var/lib/hostashi-agent/deploy/dirs.json || fail "deploy directory left after delete"
x test ! -e /etc/systemd/system/hostashi-deploy@gitsite.service.d || fail "deploy drop-ins left after delete"
x test ! -e /etc/systemd/system/hostashi-build@gitsite.service.d || fail "build drop-ins left after delete"
x test ! -e /var/lib/hostashi-deploy/gitsite || fail "build script left after delete"

step "backups with restic (ADR-0008)"
[ "$(x restic version | cut -d' ' -f1)" = restic ] || fail "restic not installed"
[ "$(x systemctl is-enabled hostashi-backup.timer)" = disabled ] || fail "backup timer on without a target"
# Without a target the run fails and says why in the status file.
if x systemctl start hostashi-backup.service; then fail "backup without a target succeeded"; fi
x grep -q '"error": "no backup target is set up"' /var/lib/hostashi-agent/backup/status.json ||
  fail "status without a target: $(x cat /var/lib/hostashi-agent/backup/status.json)"
expect_mode /var/lib/hostashi-agent/backup "700 root:root"
# A local SFTP server stands in for the Storage Box. sftp.test resolves to it.
bk_user=u1 bk_host=sftp.test bk_port=2299 bk_path=hostashi
x sh -c 'DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends openssh-server >/dev/null'
x sh -c 'echo "127.0.0.1 sftp.test" >>/etc/hosts'
x useradd -m -s /bin/sh u1
# The agent creates the password and the SSH key with the target.
xi /usr/bin/hostashi backup set <<JSON >/tmp/bk.$$ || fail "backup set"
{"version":1,"target":{"user":"$bk_user","host":"$bk_host","port":$bk_port,"path":"$bk_path"},
 "retention":{"daily":7,"weekly":4,"monthly":6},"windowStart":2,"windowEnd":4,"readParts":12}
JSON
pub=$(sed -n 's/.*"publicKey": "\(ssh-ed25519 [^"]*\)".*/\1/p' /tmp/bk.$$)
grep -q '"ready": false' /tmp/bk.$$ || fail "ready without a host key: $(cat /tmp/bk.$$)"
[ -n "$pub" ] || fail "no public key: $(cat /tmp/bk.$$)"
expect_mode /etc/hostashi-agent/backup "700 root:root"
expect_mode /etc/hostashi-agent/backup/password "600 root:root"
expect_mode /etc/hostashi-agent/backup/id_ed25519 "600 root:root"
if xi /usr/bin/hostashi backup start </dev/null; then fail "run started without a host key"; fi
x install -d -m 0700 -o u1 -g u1 /home/u1/.ssh
xi sh -c 'cat >/home/u1/.ssh/authorized_keys && chown u1:u1 /home/u1/.ssh/authorized_keys && chmod 600 /home/u1/.ssh/authorized_keys' <<<"$pub"
x sh -c 'mkdir -p /run/sshd && /usr/sbin/sshd -p 2299 -o ListenAddress=127.0.0.1'
# The panel reads the host key; the administrator compares the fingerprint
# (here with ssh-keyscan) and confirms it.
code=""
for _ in $(seq 1 20); do code=$(api POST /api/v1/backups/hostkey/scan) && [ "$code" = 200 ] && break; sleep 1; done
[ "$code" = 200 ] || fail "host key scan: $code $(x cat /tmp/api.out)"
hk=$(x sed -n 's/.*"key":"\([^"]*\)".*/\1/p' /tmp/api.out)
fp=$(x sed -n 's/.*"fingerprint":"\([^"]*\)".*/\1/p' /tmp/api.out)
want=$(x sh -c "ssh-keyscan -p $bk_port -t ed25519 $bk_host 2>/dev/null | grep -v '^#' | ssh-keygen -lf - | cut -d' ' -f2")
[ -n "$fp" ] && [ "$fp" = "$want" ] || fail "scanned fingerprint '$fp', ssh-keyscan '$want'"
[ "$(api PUT /api/v1/backups/hostkey "{\"key\":\"$hk\"}")" = 200 ] || fail "confirm host key: $(x cat /tmp/api.out)"
x grep -q '"ready":true' /tmp/api.out || fail "not ready after the host key: $(x cat /tmp/api.out)"
rm -f /tmp/bk.$$
[ "$(x systemctl is-enabled hostashi-backup.timer)" = enabled ] || fail "backup timer not on after setup"
x systemctl cat hostashi-backup.timer | grep '^OnCalendar=\*-\*-\* 02:00:00$' >/dev/null || fail "timer window not applied"
x /usr/bin/hostashi backup key show | grep '^restic password: ' >/dev/null || fail "backup key show"
# The connection test (ADR-0081) runs in its own unit; before the first
# run the target is reachable but has no repository yet.
bk_test() {
  [ "$(api POST /api/v1/backups/test)" = 202 ] || fail "start connection test: $(x cat /tmp/api.out)"
  for _ in $(seq 1 60); do
    [ "$(api GET /api/v1/backups/test)" = 200 ] && x grep -q '"running":false' /tmp/api.out && break
    sleep 1
  done
  x grep -q "\"result\":\"$1\"" /tmp/api.out || fail "connection test: want $1, got $(x cat /tmp/api.out; x journalctl -u hostashi-backup-test.service --no-pager | tail -20)"
}
bk_test empty
r() { x env "RESTIC_REPOSITORY=sftp://$bk_user@$bk_host:$bk_port/$bk_path" RESTIC_PASSWORD_FILE=/etc/hostashi-agent/backup/password \
  restic -o 'sftp.args=-F /dev/null -i /etc/hostashi-agent/backup/id_ed25519 -o BatchMode=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=/etc/hostashi-agent/backup/known_hosts' --no-cache "$@"; }
# A site with a file and a database.
[ "$(api POST /api/v1/sites '{"name":"bk","domains":["bk.example.com"]}')" = 201 ] || fail "create site bk: $(x cat /tmp/api.out)"
xi runuser -u bk -- sh -c 'cat >/home/bk/htdocs/index.html' <<<"backed up"
# A symlink the site user planted: restored as a link, never followed.
x runuser -u bk -- ln -s /etc /home/bk/htdocs/etc-link
[ "$(api POST /api/v1/sites/bk/databases '{"name":"bk_db"}')" = 201 ] || fail "create bk_db: $(x cat /tmp/api.out)"
x mariadb -e "CREATE TABLE bk_db.t (v VARCHAR(20)); INSERT INTO bk_db.t VALUES ('from the dump');"
# Git deploy layout (ADR-0062 Addendum 1): live release 2 behind the link
# web, the initial release, an old release 1 and the Git cache. The first
# two are saved, the others left out.
for d in .deploy/releases/0-initial .deploy/releases/1 .deploy/releases/2 .deploy/repo .deploy/shared; do
  x runuser -u bk -- mkdir -p "/home/bk/$d"
  x runuser -u bk -- sh -c "echo kept > /home/bk/$d/f.txt"
done
x runuser -u bk -- ln -s .deploy/releases/2 /home/bk/web
x install -d -m 700 /var/lib/hostashi-agent/deploy
xi sh -c 'umask 077; cat >/var/lib/hostashi-agent/deploy/dirs.json' <<<'{"bk": "web"}'
x systemctl start hostashi-backup.service || fail "backup run failed: $(x cat /var/lib/hostashi-agent/backup/status.json)"
x grep -q '"ok": true' /var/lib/hostashi-agent/backup/status.json || fail "status: $(x cat /var/lib/hostashi-agent/backup/status.json)"
x grep -q '"initialized": true' /var/lib/hostashi-agent/backup/status.json || fail "first run did not create the repository"
bk_test ready
x /usr/bin/hostashi backup status | grep '"ok": true' >/dev/null || fail "backup status through the API"
if [ "$(api GET /api/v1/sites/bk/backups)" != 200 ] || ! x grep -q '"kind":"db","database":"bk_db"' /tmp/api.out; then
  fail "site snapshots through the API: $(x cat /tmp/api.out)"
fi
# grep reads the whole listing: an early exit would end restic with SIGPIPE.
r ls latest --tag kind:panel | grep '^/var/lib/hostashi/backup/panel.db$' >/dev/null || fail "panel database copy not in the backup"
[ "$(r snapshots --tag site:bk,kind:files --json | grep -o '"short_id"' | wc -l)" = 1 ] || fail "no files snapshot of bk"
[ "$(r dump latest /home/bk/htdocs/index.html --tag site:bk,kind:files)" = "backed up" ] || fail "site file not in the backup"
r dump latest bk_db.sql --tag site:bk,kind:db,db:bk_db | grep "from the dump" >/dev/null || fail "database dump not in the backup"
r ls latest --tag site:bk,kind:files >/tmp/bk-ls.txt || fail "list bk snapshot"
for f in .deploy/releases/0-initial/f.txt .deploy/releases/2/f.txt .deploy/shared/f.txt web; do
  grep -qx "/home/bk/$f" /tmp/bk-ls.txt || fail "$f not in the backup of a Git deploy site"
done
for f in .deploy/releases/1 .deploy/repo; do
  ! grep -q "^/home/bk/$f" /tmp/bk-ls.txt || fail "$f saved, a deploy brings it back"
done
r dump latest /etc/hostashi/hostashi.env --tag kind:panel | grep HOSTASHI_PUBLIC_URL >/dev/null || fail "panel state not in the backup"
if r ls latest --tag kind:panel | grep 'secret.key\|/etc/hostashi-agent' >/dev/null; then fail "secrets in the panel backup"; fi
# A run on demand through the agent returns at once.
before=$(x grep '"started"' /var/lib/hostashi-agent/backup/status.json)
[ "$(api POST /api/v1/backups/run)" = 202 ] || fail "backup run through the API: $(x cat /tmp/api.out)"
for _ in $(seq 1 90); do
  [ "$(x grep '"started"' /var/lib/hostashi-agent/backup/status.json)" != "$before" ] &&
    [ "$(x systemctl is-active hostashi-backup.service)" = inactive ] && break
  sleep 1
done
[ "$(x grep '"started"' /var/lib/hostashi-agent/backup/status.json)" != "$before" ] || fail "backup start did not run"
x grep -q '"ok": true' /var/lib/hostashi-agent/backup/status.json || fail "second run: $(x cat /var/lib/hostashi-agent/backup/status.json)"
# Retention keeps the newest snapshot per day, and restic also keeps the
# oldest one while fewer days than the policy exist: two snapshots now.
[ "$(r snapshots --tag site:bk,kind:files --json | grep -o '"short_id"' | wc -l)" = 2 ] || fail "second run made no snapshot"
# A backup of one site on demand (ADR-0008 addendum 1): its own unit, the
# site's files and databases, no retention; the status shows the new time.
[ "$(api POST /api/v1/sites/bk/backups/run)" = 202 ] || fail "site backup: $(x cat /tmp/api.out)"
site_run=$(x grep -o '"id":"[0-9a-f]\{16\}"' /tmp/api.out | cut -d'"' -f4)
for _ in $(seq 1 90); do
  api GET "/api/v1/backups/site-runs/$site_run" >/dev/null
  x grep -q '"state":"\(done\|failed\)"' /tmp/api.out && break
  sleep 1
done
x grep -q '"state":"done"' /tmp/api.out || fail "site backup: $(x cat /tmp/api.out; x journalctl -u "hostashi-backup-site@$site_run.service" --no-pager | tail -20)"
[ "$(r snapshots --tag site:bk,kind:files --json | grep -o '"short_id"' | wc -l)" = 3 ] || fail "site backup made no files snapshot"
[ "$(r snapshots --tag site:bk,kind:db,db:bk_db --json | grep -o '"short_id"' | wc -l)" = 3 ] || fail "site backup made no database snapshot"
x grep -q '"at": "' /var/lib/hostashi-agent/backup/status.json || fail "site backup not in the status: $(x cat /var/lib/hostashi-agent/backup/status.json)"
x systemd-analyze security "hostashi-backup-site@0000000000000000.service" | tail -1
# Restore into a new directory of the home, through the API.
restore() {
  [ "$(api POST "/api/v1/sites/bk/backups/$1/restore")" = 202 ] || fail "restore $1: $(x cat /tmp/api.out)"
  local id
  id=$(x grep -o '"id":"[0-9a-f]\{16\}"' /tmp/api.out | cut -d'"' -f4)
  for _ in $(seq 1 90); do
    api GET "/api/v1/backups/restores/$id" >/dev/null
    x grep -q '"state":"\(done\|failed\)"' /tmp/api.out && break
    sleep 1
  done
  x grep -q '"state":"done"' /tmp/api.out || fail "restore $1: $(x cat /tmp/api.out; x journalctl -u "hostashi-restore@$id.service" --no-pager | tail -20)"
  x grep -o '"dir":"restore-[0-9-]*"' /tmp/api.out | sed -n 1p | cut -d'"' -f4
}
[ "$(api GET /api/v1/sites/bk/backups)" = 200 ] || fail "snapshot list"
files_snap=$(x grep -o '"id":"[0-9a-f]\{64\}","time":"[^"]*","kind":"files"' /tmp/api.out | sed -n 1p | cut -d'"' -f4)
db_snap=$(x grep -o '"id":"[0-9a-f]\{64\}","time":"[^"]*","kind":"db"' /tmp/api.out | sed -n 1p | cut -d'"' -f4)
[ -n "$files_snap" ] && [ -n "$db_snap" ] || fail "no snapshot ids in $(x cat /tmp/api.out)"
dir=$(restore "$files_snap")
[ "$(x cat "/home/bk/$dir/htdocs/index.html")" = "backed up" ] || fail "restored file"
[ "$(x stat -c '%U %a' "/home/bk/$dir")" = "bk 700" ] || fail "restore directory: $(x stat -c '%U %a' "/home/bk/$dir")"
[ "$(x stat -c '%U' "/home/bk/$dir/htdocs/index.html")" = bk ] || fail "restored file owner"
[ "$(x readlink "/home/bk/$dir/htdocs/etc-link")" = /etc ] || fail "planted symlink not restored as a link"
[ "$(x cat /home/bk/htdocs/index.html)" = "backed up" ] || fail "live site changed"
sleep 1 # the next directory name has a new second
dir=$(restore "$db_snap")
x grep -q "from the dump" "/home/bk/$dir/bk_db.sql" || fail "restored dump"
restore_id=$(x grep -o '"id":"[0-9a-f]\{16\}"' /tmp/api.out | cut -d'"' -f4)
# Into the live database: refused. Into a new one of the site: imported.
[ "$(api POST "/api/v1/backups/restores/$restore_id/import" '{"database":"bk_db"}')" = 409 ] || fail "import over the live database: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/bk/databases '{"name":"bk_restored"}')" = 201 ] || fail "create bk_restored: $(x cat /tmp/api.out)"
[ "$(api POST "/api/v1/backups/restores/$restore_id/import" '{"database":"bk_restored"}')" = 202 ] || fail "import: $(x cat /tmp/api.out)"
job=$(x grep -o '"id":"[0-9a-f]\{16\}"' /tmp/api.out | cut -d'"' -f4)
for _ in $(seq 1 60); do
  api GET "/api/v1/backups/imports/$job" >/dev/null
  x grep -q '"state":"\(done\|failed\)"' /tmp/api.out && break
  sleep 1
done
x grep -q '"state":"done"' /tmp/api.out || fail "import job: $(x cat /tmp/api.out)"
[ "$(x mariadb -N -e 'SELECT v FROM bk_restored.t')" = "from the dump" ] || fail "restored database content"
# A restore in place (ADR-0008 addendum 1): a safety snapshot of the live
# state first, then the snapshot's files replace the home's and the dump
# goes over the live database.
in_place() {
  [ "$(api POST "/api/v1/sites/bk/backups/$1/restore" '{"replace":true}')" = 202 ] || fail "restore in place $1: $(x cat /tmp/api.out)"
  local id
  id=$(x grep -o '"id":"[0-9a-f]\{16\}"' /tmp/api.out | cut -d'"' -f4)
  for _ in $(seq 1 90); do
    api GET "/api/v1/backups/restores/$id" >/dev/null
    x grep -q '"state":"\(done\|failed\)"' /tmp/api.out && break
    sleep 1
  done
  x grep -q '"state":"done"' /tmp/api.out || fail "restore in place $1: $(x cat /tmp/api.out; x journalctl -u "hostashi-restore@$id.service" --no-pager | tail -20)"
  x grep -q '"safetySnapshot":"[0-9a-f]\{64\}"' /tmp/api.out || fail "no safety snapshot: $(x cat /tmp/api.out)"
  echo "$id"
}
x sh -c 'echo changed >/home/bk/htdocs/index.html && echo new >/home/bk/htdocs/new.txt && chown bk:bk /home/bk/htdocs/index.html /home/bk/htdocs/new.txt'
x install -d -o bk -g bk -m 700 /home/bk/.ssh
x sh -c 'echo key >/home/bk/.ssh/authorized_keys'
in_place "$files_snap" >/dev/null
[ "$(x cat /home/bk/htdocs/index.html)" = "backed up" ] || fail "live file not replaced"
[ "$(x stat -c '%U' /home/bk/htdocs/index.html)" = bk ] || fail "replaced file owner"
if x test -e /home/bk/htdocs/new.txt; then fail "file created after the snapshot survived the restore in place"; fi
[ "$(x cat /home/bk/.ssh/authorized_keys)" = key ] || fail ".ssh not kept"
if x sh -c 'ls -a /home/bk | grep "^\.restore-old-"' >/dev/null; then fail "old files left behind: $(x ls -a /home/bk)"; fi
safety=$(r snapshots --tag site:bk,kind:files,reason:pre-restore --json | grep -o '"id":"[0-9a-f]\{64\}"' | sed -n 1p | cut -d'"' -f4)
[ -n "$safety" ] || fail "no safety snapshot in the repository"
[ "$(r dump "$safety" /home/bk/htdocs/index.html)" = changed ] || fail "safety snapshot does not hold the live state"
[ "$(api GET /api/v1/sites/bk/backups)" = 200 ] || fail "snapshot list after the restore in place"
x grep -q '"reason":"pre-restore"' /tmp/api.out || fail "safety snapshot not listed: $(x cat /tmp/api.out)"
x mariadb -e "UPDATE bk_db.t SET v='changed'"
id=$(in_place "$db_snap")
[ "$(api POST "/api/v1/backups/restores/$id/import" '{"database":"bk_db","replace":true}')" = 202 ] || fail "import in place: $(x cat /tmp/api.out)"
job=$(x grep -o '"id":"[0-9a-f]\{16\}"' /tmp/api.out | cut -d'"' -f4)
for _ in $(seq 1 60); do
  api GET "/api/v1/backups/imports/$job" >/dev/null
  x grep -q '"state":"\(done\|failed\)"' /tmp/api.out && break
  sleep 1
done
x grep -q '"state":"done"' /tmp/api.out || fail "import in place: $(x cat /tmp/api.out)"
[ "$(x mariadb -N -e 'SELECT v FROM bk_db.t')" = "from the dump" ] || fail "live database not replaced: $(x mariadb -N -e 'SELECT v FROM bk_db.t')"
[ "$(r snapshots --tag site:bk,kind:db,db:bk_db,reason:pre-restore --json | grep -o '"short_id"' | wc -l)" = 1 ] || fail "no database safety snapshot"
# Files and database of one backup together, in place (ADR-0008 addendum
# 2): a safety snapshot of each part, the files swapped, the dump next to
# them and imported over the live database.
[ "$(api GET /api/v1/sites/bk/backups)" = 200 ] || fail "snapshot list before the combined restore"
x grep -q "\"id\":\"$db_snap\"[^}]*\"backup\":\"$files_snap\"" /tmp/api.out || fail "database snapshot not grouped with its files: $(x cat /tmp/api.out)"
x sh -c 'echo again >/home/bk/htdocs/index.html'
x mariadb -e "UPDATE bk_db.t SET v='again'"
sleep 1 # the next directory name has a new second
[ "$(api POST "/api/v1/sites/bk/backups/$files_snap/restore" "{\"replace\":true,\"include\":[\"$db_snap\"]}")" = 202 ] || fail "combined restore: $(x cat /tmp/api.out)"
id=$(x grep -o '"id":"[0-9a-f]\{16\}"' /tmp/api.out | cut -d'"' -f4)
for _ in $(seq 1 90); do
  api GET "/api/v1/backups/restores/$id" >/dev/null
  x grep -q '"state":"\(done\|failed\)"' /tmp/api.out && break
  sleep 1
done
x grep -q '"state":"done"' /tmp/api.out || fail "combined restore: $(x cat /tmp/api.out; x journalctl -u "hostashi-restore@$id.service" --no-pager | tail -20)"
[ "$(x grep -o '"safetySnapshot":"[0-9a-f]\{64\}"' /tmp/api.out | sort -u | wc -l)" = 2 ] || fail "combined restore without a safety snapshot per part: $(x cat /tmp/api.out)"
[ "$(x cat /home/bk/htdocs/index.html)" = "backed up" ] || fail "combined restore did not replace the files"
dumpdir=$(x grep -o '"dir":"restore-[0-9-]*-db"' /tmp/api.out | cut -d'"' -f4)
x grep -q "from the dump" "/home/bk/$dumpdir/bk_db.sql" || fail "combined restore: dump not next to the files: $(x ls -a /home/bk)"
if x test -e /home/bk/bk_db.sql; then fail "the dump went into the live home"; fi
[ "$(api POST "/api/v1/backups/restores/$id/import" '{"database":"bk_db","dump":"bk_db","replace":true}')" = 202 ] || fail "combined import in place: $(x cat /tmp/api.out)"
job=$(x grep -o '"id":"[0-9a-f]\{16\}"' /tmp/api.out | cut -d'"' -f4)
for _ in $(seq 1 60); do
  api GET "/api/v1/backups/imports/$job" >/dev/null
  x grep -q '"state":"\(done\|failed\)"' /tmp/api.out && break
  sleep 1
done
x grep -q '"state":"done"' /tmp/api.out || fail "combined import in place: $(x cat /tmp/api.out)"
[ "$(x mariadb -N -e 'SELECT v FROM bk_db.t')" = "from the dump" ] || fail "combined restore did not replace the database"
[ "$(r snapshots --tag site:bk,kind:db,db:bk_db,reason:pre-restore --json | grep -o '"short_id"' | wc -l)" = 2 ] || fail "no database safety snapshot of the combined restore"
# The restore unit is no more exposed than the backup run.
x systemd-analyze security "hostashi-restore@0000000000000000.service" | tail -1
for d in bk_db bk_restored; do
  [ "$(api DELETE "/api/v1/databases/$d")" = 204 ] || fail "delete $d: $(x cat /tmp/api.out)"
done
[ "$(api DELETE /api/v1/sites/bk)" = 204 ] || fail "delete site bk: $(x cat /tmp/api.out)"

step "CloudPanel import over the locked SSH key (ADR-0026)"
# The container stands in for the old server too: a CloudPanel-like site
# user with a document root, read as root over a second sshd.
x sh -c 'command -v sshd >/dev/null || DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends openssh-server >/dev/null'
x useradd -m -s /bin/sh oldsite
x install -d -o oldsite -g oldsite /home/oldsite/htdocs /home/oldsite/htdocs/example.com /home/oldsite/htdocs/example.com/wp-content
xi runuser -u oldsite -- sh -c 'cat >/home/oldsite/htdocs/example.com/index.php' <<<"<?php echo 'old';"
xi runuser -u oldsite -- sh -c 'cat >/home/oldsite/htdocs/example.com/wp-content/a.txt' <<<"upload"
x runuser -u oldsite -- sh -c 'chmod 4755 /home/oldsite/htdocs/example.com/wp-content/a.txt'
x runuser -u oldsite -- ln -s /etc/shadow /home/oldsite/htdocs/example.com/shadow-link
x sh -c 'echo secret >/home/oldsite/htdocs/example.com/root-file'
[ "$(api POST /api/v1/sites '{"name":"cpimp","domains":["cpimp.example.com"]}')" = 201 ] || fail "create site cpimp: $(x cat /tmp/api.out)"
if xi /usr/bin/hostashi cloudpanel import cpimp oldsite /home/oldsite/htdocs/example.com </dev/null >/dev/null 2>&1; then
  fail "import started without a migration source"
fi
[ "$(api PUT /api/v1/migrations/cloudpanel/source '{"host":"127.0.0.1","port":2298}')" = 200 ] || fail "set source: $(x cat /tmp/api.out)"
line=$(x sed -n 's/.*"authorizedKeysLine":"\(\([^"\\]\|\\.\)*\)".*/\1/p' /tmp/api.out | sed 's/\\"/"/g')
case "$line" in restrict,port-forwarding,*'command="/usr/lib/openssh/sftp-server -R" ssh-ed25519 '*) ;; *) fail "authorized_keys line: $line" ;; esac
# What the administrator does on the old server: one line for root.
x install -d -m 0700 /root/.ssh
xi sh -c 'cat >>/root/.ssh/authorized_keys && chmod 600 /root/.ssh/authorized_keys' <<<"$line"
x sh -c 'mkdir -p /run/sshd && /usr/sbin/sshd -p 2298 -o ListenAddress=127.0.0.1'
code=""
for _ in $(seq 1 20); do code=$(api POST /api/v1/migrations/cloudpanel/source/hostkey/scan) && [ "$code" = 200 ] && break; sleep 1; done
[ "$code" = 200 ] || fail "source host key scan: $code $(x cat /tmp/api.out)"
hk=$(x sed -n 's/.*"key":"\([^"]*\)".*/\1/p' /tmp/api.out)
[ "$(api PUT /api/v1/migrations/cloudpanel/source/hostkey "{\"key\":\"$hk\"}")" = 200 ] || fail "confirm source host key: $(x cat /tmp/api.out)"
x grep -q '"ready":true' /tmp/api.out || fail "source not ready: $(x cat /tmp/api.out)"
expect_mode /var/lib/hostashi-agent/cloudpanel/id_ed25519 "600 root:root"
# Databases on the "old server" and the read-only dump user, created by
# the SQL that the panel shows. olddb2 has a view and a trigger; their
# DEFINER clauses name a user of the old server, so the panel loads the
# dumps as the databases' owner account (ADR-0030). The trigger is created
# without a database name: mariadb-dump keeps a name written there, and a
# trigger on another database's table is refused at the load, as it should.
x mariadb -e "CREATE DATABASE olddb; CREATE TABLE olddb.t (v VARCHAR(20)); INSERT INTO olddb.t VALUES ('from web2');
  CREATE DATABASE olddb2; CREATE TABLE olddb2.t (v INT); CREATE VIEW olddb2.vt AS SELECT v FROM olddb2.t;
  USE olddb2; CREATE TRIGGER tg BEFORE INSERT ON t FOR EACH ROW SET NEW.v = NEW.v + 1;"
for d in cpimp_db cpimp_db2; do
  [ "$(api POST /api/v1/sites/cpimp/databases "{\"name\":\"$d\"}")" = 201 ] || fail "create $d: $(x cat /tmp/api.out)"
done
if xi /usr/bin/hostashi cloudpanel import cpimp oldsite /home/oldsite/htdocs/example.com olddb:cpimp_db </dev/null >/dev/null 2>&1; then
  fail "database import started without the dump user"
fi
x sh -c '/usr/bin/hostashi cloudpanel database >/tmp/cpdb.sql' || fail "cloudpanel database"
x grep -q "^CREATE OR REPLACE USER 'hostashi_import'@'127.0.0.1' IDENTIFIED BY '[A-Za-z0-9]\{32\}';$" /tmp/cpdb.sql || fail "dump user SQL: $(x cat /tmp/cpdb.sql)"
x sh -c 'mariadb </tmp/cpdb.sql && rm /tmp/cpdb.sql' || fail "create the dump user"
expect_mode /var/lib/hostashi-agent/cloudpanel/db_password "600 root:root"
[ "$(api GET /api/v1/migrations/cloudpanel/source)" = 200 ] || fail "get source: $(x cat /tmp/api.out)"
x grep -q '"dbUser":"hostashi_import"' /tmp/api.out || fail "source without dump user: $(x cat /tmp/api.out)"
cp_import() {
  local id
  id=$(x /usr/bin/hostashi cloudpanel import cpimp oldsite /home/oldsite/htdocs/example.com "$@" | sed -n 's/.*"id": "\([0-9a-f]\{16\}\)".*/\1/p')
  [ -n "$id" ] || fail "import did not start"
  for _ in $(seq 1 90); do
    x /usr/bin/hostashi cloudpanel import-status "$id" >/tmp/cp.$$ 2>&1 || true
    grep -q '"state": "\(done\|failed\)"' /tmp/cp.$$ && break
    sleep 1
  done
  grep -q '"state": "done"' /tmp/cp.$$ || fail "import: $(cat /tmp/cp.$$; x journalctl -u "hostashi-import@$id.service" --no-pager | tail -20)"
  cat /tmp/cp.$$
  rm -f /tmp/cp.$$
}
# ADR-0026 Addendum 1: the scan runs here over the same locked key and
# drops to nobody before it reads the old server's files.
scan_id=$(x /usr/bin/hostashi cloudpanel scan-remote | sed -n 's/.*"id": "\([0-9a-f]\{16\}\)".*/\1/p')
[ -n "$scan_id" ] || fail "scan did not start"
for _ in $(seq 1 90); do
  x /usr/bin/hostashi cloudpanel scan-status "$scan_id" >/tmp/cps.$$ 2>&1 || true
  grep -q '"state": "\(done\|failed\)"' /tmp/cps.$$ && break
  sleep 1
done
grep -q '"state": "done"' /tmp/cps.$$ || fail "scan: $(cat /tmp/cps.$$; x journalctl -u "hostashi-cpscan@$scan_id.service" --no-pager | tail -20)"
rm -f /tmp/cps.$$
expect_mode "/var/lib/hostashi-agent/cloudpanel/scans/scan-$scan_id.report" "600 root:root"
x grep -q '"format":"hostashi-cloudpanel-scan/' "/var/lib/hostashi-agent/cloudpanel/scans/scan-$scan_id.report" || fail "scan report"
x systemd-analyze security "hostashi-cpscan@$scan_id.service" | tail -1
out=$(cp_import olddb:cpimp_db olddb2:cpimp_db2)
grep -q '"files": 2' <<<"$out" || fail "first import: $out"
# The dump came through the tunnel and belongs to the site user; the hardened
# import of ADR-0025 loads it into the site's database.
dump=$(sed -n 's/.*"\(cloudpanel-import-db\/cpimp_db-[0-9-]*\.sql\)".*/\1/p' <<<"$out")
[ -n "$dump" ] || fail "no dump in $out"
expect_mode "/home/cpimp/$dump" "600 cpimp:cpimp"
expect_mode /home/cpimp/cloudpanel-import-db "700 cpimp:cpimp"
x /usr/bin/hostashi db import cpimp_db "$dump" || fail "db import of the dump"
[ "$(x mariadb -N -e 'SELECT v FROM cpimp_db.t')" = "from web2" ] || fail "imported content"
dump2=$(sed -n 's/.*"\(cloudpanel-import-db\/cpimp_db2-[0-9-]*\.sql\)".*/\1/p' <<<"$out")
x grep -q 'TRIGGER.*tg' "/home/cpimp/$dump2" || fail "trigger not dumped: $(x grep -i 'create\|trigger' "/home/cpimp/$dump2")"
x grep -q 'VIEW.*vt' "/home/cpimp/$dump2" || fail "view not dumped: $(x grep -i 'create\|view' "/home/cpimp/$dump2")"
# The panel loads both dumps as the databases' owners; the view and the
# trigger work afterwards, and the owner account stays locked.
imp=$(sed -n 's/.*"id": "\([0-9a-f]\{16\}\)".*/\1/p' <<<"$out" | head -1)
[ "$(api POST "/api/v1/migrations/cloudpanel/imports/$imp/load")" = 202 ] || fail "load dumps: $(x cat /tmp/api.out)"
for _ in $(seq 1 60); do
  api GET "/api/v1/migrations/cloudpanel/imports/$imp/loads" >/dev/null
  [ "$(x grep -o '"state":"done"' /tmp/api.out | wc -l)" = 2 ] && break
  x grep -q '"state":"failed"\|"error":' /tmp/api.out && break
  sleep 1
done
[ "$(x grep -o '"state":"done"' /tmp/api.out | wc -l)" = 2 ] || fail "loads: $(x cat /tmp/api.out; x journalctl -u hostashi-agent --no-pager | tail -20)"
x mariadb -e "INSERT INTO cpimp_db2.t VALUES (41)"
[ "$(x mariadb -N -e 'SELECT v FROM cpimp_db2.vt')" = 42 ] || fail "view or trigger after the load"
owner=$(x mariadb -N -e "SELECT DEFINER FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA='cpimp_db2'")
grep -q '^hostashi_own_[0-9a-f]\{16\}@localhost$' <<<"$owner" || fail "trigger definer: $owner"
locked=$(x mariadb -N -e "SELECT JSON_VALUE(Priv, '\$.account_locked') FROM mysql.global_priv WHERE User='${owner%@localhost}'")
[ "$locked" = 1 ] || [ "$locked" = true ] || fail "owner not locked: $locked"
# The dump user can read, not write.
pw=$(x cat /var/lib/hostashi-agent/cloudpanel/db_password)
if x mariadb -h 127.0.0.1 -u hostashi_import "-p$pw" -e "INSERT INTO olddb.t VALUES ('x')" 2>/dev/null; then fail "dump user could write"; fi
grep -q 'root-file: not owned by the site user' <<<"$out" || fail "root-owned file not skipped: $out"
dst=/home/cpimp/cloudpanel-import
[ "$(x cat "$dst/index.php")" = "<?php echo 'old';" ] || fail "imported file content"
expect_mode "$dst/wp-content/a.txt" "755 cpimp:cpimp"
expect_mode "$dst" "700 cpimp:cpimp"
[ "$(x readlink "$dst/shadow-link")" = /etc/shadow ] || fail "symlink not kept as a link"
x test ! -e "$dst/root-file" || fail "root-owned file copied"
# The final sync: a changed file is copied again, a removed one goes.
xi runuser -u oldsite -- sh -c 'cat >/home/oldsite/htdocs/example.com/index.php' <<<"<?php echo 'new!';"
x rm /home/oldsite/htdocs/example.com/wp-content/a.txt
out=$(cp_import)
grep -q '"files": 1' <<<"$out" || fail "final sync copied: $out"
grep -q '"deleted": 1' <<<"$out" || fail "final sync deleted: $out"
[ "$(api GET '/api/v1/migrations/cloudpanel/imports?site=cpimp')" = 200 ] || fail "list imports: $(x cat /tmp/api.out)"
[ "$(x grep -o '"state":"done"' /tmp/api.out | wc -l)" = 2 ] || fail "imports of cpimp: $(x cat /tmp/api.out)"
[ "$(x cat "$dst/index.php")" = "<?php echo 'new!';" ] || fail "synced file content"
# Activate: the imported files become the web root, the old one is kept.
x runuser -u cpimp -- sh -c 'echo before >/home/cpimp/htdocs/before.txt'
[ "$(api POST /api/v1/migrations/cloudpanel/sites/cpimp/activate)" = 200 ] || fail "activate: $(x cat /tmp/api.out)"
prev=$(x sed -n 's/.*"previous":"\(htdocs-before-import-[0-9-]*\)".*/\1/p' /tmp/api.out)
[ -n "$prev" ] || fail "no previous web root in $(x cat /tmp/api.out)"
[ "$(x cat /home/cpimp/htdocs/index.php)" = "<?php echo 'new!';" ] || fail "web root not swapped"
[ "$(x cat "/home/cpimp/$prev/before.txt")" = before ] || fail "previous web root not kept"
expect_mode /home/cpimp/htdocs "755 cpimp:cpimp"
x test ! -e "$dst" || fail "import directory still there after activate"
[ "$(api POST /api/v1/migrations/cloudpanel/sites/cpimp/activate)" = 409 ] || fail "second activate: $(x cat /tmp/api.out)"
# The old server was only read.
x test ! -e /home/oldsite/htdocs/example.com/cloudpanel-import || fail "wrote on the old side"
x systemd-analyze security "hostashi-import@0000000000000000.service" | tail -1
[ "$(api DELETE /api/v1/migrations/cloudpanel/source)" = 200 ] || fail "delete source: $(x cat /tmp/api.out)"
x test ! -e /var/lib/hostashi-agent/cloudpanel/id_ed25519 || fail "import key not removed"
x test ! -e /var/lib/hostashi-agent/cloudpanel/db_password || fail "dump user password not removed"
x mariadb -e "DROP DATABASE olddb; DROP DATABASE olddb2; DROP USER 'hostashi_import'@'127.0.0.1'"
for d in cpimp_db cpimp_db2; do
  [ "$(api DELETE "/api/v1/databases/$d")" = 204 ] || fail "delete $d: $(x cat /tmp/api.out)"
done
x pkill -f 'sshd -p 2298' || true
[ "$(api DELETE /api/v1/sites/cpimp)" = 204 ] || fail "delete site cpimp: $(x cat /tmp/api.out)"

if [ -z "${PEBBLE_DIR:-}" ]; then
  echo "PEBBLE_DIR not set, skipping the certificate test"
else
  step "a certificate from a test CA (Pebble)"
  x mkdir -p /opt/pebble
  docker cp "$PEBBLE_DIR/pebble" "$NAME:/opt/pebble/pebble"
  docker cp "$PEBBLE_DIR/pebble-challtestsrv" "$NAME:/opt/pebble/pebble-challtestsrv"
  # Pebble's own HTTPS listener: a self-signed certificate for localhost,
  # which the panel trusts through HOSTASHI_ACME_CA.
  tmp=$(mktemp -d)
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 2 -subj /CN=localhost \
    -addext subjectAltName=DNS:localhost -addext basicConstraints=critical,CA:TRUE \
    -keyout "$tmp/pebble.key" -out "$tmp/pebble.pem" 2>/dev/null
  docker cp "$tmp/pebble.key" "$NAME:/opt/pebble/key.pem"
  docker cp "$tmp/pebble.pem" "$NAME:/opt/pebble/cert.pem"
  rm -rf "$tmp"
  xi sh -c 'cat >/opt/pebble/config.json' <<'JSON'
{"pebble": {"listenAddress": "127.0.0.1:14000", "managementListenAddress": "127.0.0.1:15000",
  "certificate": "/opt/pebble/cert.pem", "privateKey": "/opt/pebble/key.pem",
  "httpPort": 80, "tlsPort": 443, "externalAccountBindingRequired": false}}
JSON
  # DNS: every name resolves to 127.0.0.1, where nginx answers the challenge.
  x systemd-run --unit pebble-dns /opt/pebble/pebble-challtestsrv -defaultIPv4 127.0.0.1 -defaultIPv6 "" \
    -dnsserver 127.0.0.1:8053 -doh "" -http01 "" -https01 "" -tlsalpn01 "" -management 127.0.0.1:8055 >/dev/null
  x systemd-run --unit pebble -E PEBBLE_VA_NOSLEEP=1 -E PEBBLE_WFE_NONCEREJECT=0 \
    /opt/pebble/pebble -config /opt/pebble/config.json -dnsserver 127.0.0.1:8053 >/dev/null
  x install -m 0640 -o root -g hostashi /opt/pebble/cert.pem /etc/hostashi/pebble-ca.pem
  x mkdir -p /etc/systemd/system/hostashi.service.d
  xi sh -c 'cat >/etc/systemd/system/hostashi.service.d/pebble.conf' <<'UNIT'
[Service]
Environment=HOSTASHI_ACME_DIRECTORY=https://localhost:14000/dir HOSTASHI_ACME_CA=/etc/hostashi/pebble-ca.pem
UNIT
  for _ in $(seq 1 30); do x curl -sfk -o /dev/null https://localhost:14000/dir && break; sleep 1; done
  x systemctl daemon-reload
  x systemctl restart hostashi.service
  for _ in $(seq 1 30); do x curl -sf -o /dev/null http://127.0.0.1:8080/api/v1/health && break; sleep 1; done

  [ "$(api POST /api/v1/sites '{"name":"secure","domains":["secure.example.com","www.secure.example.com"]}')" = 201 ] ||
    fail "create site: $(x cat /tmp/api.out)"
  x sh -c 'echo "hello over https" >/home/secure/htdocs/index.html'
  [ "$(api PUT /api/v1/sites/secure/tls '{"enabled":true}')" = 202 ] || fail "TLS on: $(x cat /tmp/api.out)"
  active=""
  for _ in $(seq 1 60); do
    [ "$(api GET /api/v1/sites/secure)" = 200 ] || fail "get site: $(x cat /tmp/api.out)"
    if x grep -q '"active":true' /tmp/api.out; then active=1; break; fi
    if x grep -q '"error":' /tmp/api.out; then fail "certificate failed: $(x cat /tmp/api.out)"; fi
    sleep 2
  done
  [ -n "$active" ] || fail "TLS not active after two minutes: $(x cat /tmp/api.out)"
  body=$(x curl -fsSk --resolve www.secure.example.com:443:127.0.0.1 https://www.secure.example.com/)
  [ "$body" = "hello over https" ] || fail "HTTPS answered '$body'"
  hdr() { x curl -fsSk -o /dev/null -D - --resolve secure.example.com:443:127.0.0.1 https://secure.example.com/ | tr -d '\r' | grep -i "^$1:" || true; }
  [ -z "$(hdr strict-transport-security)" ] || fail "HSTS sent without the setting"
  [ "$(api PUT /api/v1/sites/secure/hsts '{"enabled":true}')" = 200 ] || fail "HSTS on: $(x cat /tmp/api.out)"
  [ "$(hdr strict-transport-security)" = "strict-transport-security: max-age=31536000" ] ||
    fail "HSTS header: '$(hdr strict-transport-security)'"
  if x sh -c 'nginx -V 2>&1' | grep -- --with-http_v3_module >/dev/null; then
    [ "$(hdr alt-svc)" = 'alt-svc: h3=":443"; ma=86400' ] || fail "Alt-Svc header: '$(hdr alt-svc)'"
    if x curl -V | grep 'Features:.* HTTP3' >/dev/null; then
      out=$(x curl -fsSk --http3-only -o /tmp/h3.out -w '%{http_version}' --resolve www.secure.example.com:443:127.0.0.1 https://www.secure.example.com/)
      [ "$out" = 3 ] && [ "$(x cat /tmp/h3.out)" = "hello over https" ] || fail "HTTP/3 answered '$out' '$(x cat /tmp/h3.out)'"
      # Unknown names over QUIC get no certificate either.
      if x curl -sSk --http3-only -o /dev/null --resolve other.example.com:443:127.0.0.1 https://other.example.com/ 2>/dev/null; then
        fail "QUIC handshake for an unknown name succeeded"
      fi
    else
      echo "curl without HTTP/3, skipping the QUIC request"
    fi
  else
    fail "nginx on $IMG has no HTTP/3"
  fi
  loc=$(x curl -sS -o /dev/null -w '%{http_code} %{redirect_url}' -H 'Host: secure.example.com' http://127.0.0.1/a?b=1)
  [ "$loc" = "301 https://secure.example.com/a?b=1" ] || fail "HTTP did not redirect: '$loc'"
  # The key never leaves root; the panel cannot read it.
  expect_mode /var/lib/hostashi-agent/tls/secure/key.pem "600 root:root"
  if x runuser -u hostashi -- cat /var/lib/hostashi-agent/tls/secure/key.pem >/dev/null 2>&1; then fail "panel user can read the site key"; fi
  [ "$(api DELETE /api/v1/sites/secure)" = 204 ] || fail "delete TLS site: $(x cat /tmp/api.out)"
  x test ! -e /var/lib/hostashi-agent/tls/secure || fail "certificate of a deleted site still there"

  step "the panel over HTTPS (ADR-0023)"
  # The public URL is https://other.example.com:8443 since the settings change.
  p8443() { x curl -sSk --resolve other.example.com:8443:127.0.0.1 "$@"; }
  for _ in $(seq 1 60); do
    p8443 -f -o /dev/null https://other.example.com:8443/api/v1/health 2>/dev/null && break
    sleep 2
  done
  health=$(p8443 -f https://other.example.com:8443/api/v1/health) || fail "panel not served on 8443"
  grep -q '"agent":"ok"' <<<"$health" || fail "panel over HTTPS: $health"
  hsts=$(p8443 -f -o /dev/null -D - https://other.example.com:8443/ | tr -d '\r' | grep -i '^strict-transport-security:' || true)
  [ "$hsts" = "strict-transport-security: max-age=31536000" ] || fail "panel HSTS: '$hsts'"
  loc=$(x curl -sS -o /dev/null -w '%{http_code} %{redirect_url}' -H 'Host: other.example.com' http://127.0.0.1/login)
  [ "$loc" = "301 https://other.example.com:8443/login" ] || fail "panel HTTP did not redirect: '$loc'"
  if x curl -sSk -o /dev/null --resolve unknown.example.com:8443:127.0.0.1 https://unknown.example.com:8443/ 2>/dev/null; then
    fail "panel port answered an unknown name"
  fi
  expect_mode /var/lib/hostashi-agent/tls/_panel/key.pem "600 root:root"
  # The panel takes the client address from nginx, never from the client.
  ip=$(x hostname -I | awk '{print $1}')
  [ "$(api POST /api/v1/tokens '{"name":"probe","scopes":["sites:read"],"expiresInDays":1}')" = 201 ] || fail "token: $(x cat /tmp/api.out)"
  bearer=$(x sed -n 's/.*"token":"\([^"]*\)".*/\1/p' /tmp/api.out)
  code=$(x curl -sSk -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $bearer" -H 'X-Real-IP: 203.0.113.9' \
    -H 'X-Forwarded-For: 203.0.113.9' --resolve "other.example.com:8443:$ip" https://other.example.com:8443/api/v1/sites)
  [ "$code" = 200 ] || fail "token over HTTPS: $code"
  [ "$(api GET /api/v1/tokens)" = 200 ] || fail "list tokens: $(x cat /tmp/api.out)"
  x grep -q "\"lastUsedIp\":\"$ip\"" /tmp/api.out || fail "panel did not see the client address $ip: $(x cat /tmp/api.out)"
  # Only nginx and the panel may use the socket.
  if x runuser -u nobody -- test -w /run/hostashi-panel.sock; then fail "another user can write the panel socket"; fi

  step "the panel on port 443 next to the sites (ADR-0042)"
  if x /opt/hostashi/install.sh plan --binary /opt/hostashi/hostashi --no-firewall --panel-port 443 >/dev/null 2>&1; then
    fail "--panel-port 443 accepted without --panel-domain"
  fi
  if x /opt/hostashi/install.sh plan --binary /opt/hostashi/hostashi --no-firewall --panel-domain other.example.com --panel-port 80 >/dev/null 2>&1; then
    fail "--panel-port 80 accepted"
  fi
  out=$(x /opt/hostashi/install.sh apply --yes --binary /opt/hostashi/hostashi --no-firewall --panel-domain other.example.com --panel-port 443) || {
    x tail -n 60 /var/log/hostashi-install.log >&2 || true
    fail "apply with --panel-port 443 failed"
  }
  x grep -qx 'HOSTASHI_PUBLIC_URL=https://other.example.com' /etc/hostashi/hostashi.env || fail "public URL on 443 has a port"
  [ "$(api POST /api/v1/sites '{"name":"next","domains":["next.example.com"]}')" = 201 ] || fail "site next to the panel: $(x cat /tmp/api.out)"
  x sh -c 'echo "hello next" >/home/next/htdocs/index.html'
  [ "$(api PUT /api/v1/sites/next/tls '{"enabled":true}')" = 202 ] || fail "TLS on for next: $(x cat /tmp/api.out)"
  p443() { x curl -sSk --resolve other.example.com:443:127.0.0.1 --resolve next.example.com:443:127.0.0.1 "$@"; }
  for _ in $(seq 1 60); do
    p443 -f -o /dev/null https://other.example.com/api/v1/health 2>/dev/null && p443 -f -o /dev/null https://next.example.com/ 2>/dev/null && break
    sleep 2
  done
  health=$(p443 -f https://other.example.com/api/v1/health) || fail "panel not served on 443"
  grep -q '"agent":"ok"' <<<"$health" || fail "panel on 443: $health"
  # Browsers switch to HTTP/3 after the Alt-Svc header; those requests have
  # no Host header, and the panel answered 400 (v0.2.0).
  if x curl -V | grep 'Features:.* HTTP3' >/dev/null; then
    out=$(p443 --http3-only -o /tmp/h3.out -w '%{http_code} %{http_version}' https://other.example.com/api/v1/health) || true
    if [ "$out" != "200 3" ] || ! x grep -q '"agent":"ok"' /tmp/h3.out; then
      fail "panel over HTTP/3: '$out' '$(x cat /tmp/h3.out)'"
    fi
  else
    echo "curl without HTTP/3, skipping the panel over QUIC"
  fi
  [ "$(p443 -f https://next.example.com/)" = "hello next" ] || fail "site not served next to the panel on 443"
  loc=$(x curl -sS -o /dev/null -w '%{http_code} %{redirect_url}' -H 'Host: other.example.com' http://127.0.0.1/login)
  [ "$loc" = "301 https://other.example.com/login" ] || fail "panel HTTP redirect on 443: '$loc'"
  if x curl -sSk -o /dev/null --resolve other.example.com:8443:127.0.0.1 https://other.example.com:8443/ 2>/dev/null; then
    fail "the panel still answers on 8443"
  fi
  if x curl -sSk -o /dev/null --resolve unknown.example.com:443:127.0.0.1 https://unknown.example.com/ 2>/dev/null; then
    fail "port 443 answered an unknown name"
  fi
  [ "$(api POST /api/v1/sites '{"name":"steal","domains":["other.example.com"]}')" = 409 ] || fail "site on the panel's name: $(x cat /tmp/api.out)"
  x grep -q '"domain_reserved"' /tmp/api.out || fail "no domain_reserved: $(x cat /tmp/api.out)"
  [ "$(api DELETE /api/v1/sites/next)" = 204 ] || fail "delete site next: $(x cat /tmp/api.out)"

  step "a database in the web database tool (ADR-0038)"
  [ "$(api POST /api/v1/sites '{"name":"tooldb","domains":["tooldb.example.com"]}')" = 201 ] || fail "create site: $(x cat /tmp/api.out)"
  [ "$(api POST /api/v1/sites/tooldb/databases '{"name":"tooldb_wp"}')" = 201 ] || fail "create database: $(x cat /tmp/api.out)"
  for _ in $(seq 1 30); do
    [ "$(api GET /api/v1/dbtool)" = 200 ] && x grep -q '"available":true' /tmp/api.out && break
    sleep 2
  done
  x grep -q '"available":true' /tmp/api.out || fail "database tool not available: $(x cat /tmp/api.out)"
  [ "$(api POST /api/v1/databases/tooldb_wp/tool '{"minutes":30}')" = 201 ] || fail "open tool: $(x cat /tmp/api.out)"
  url=$(x sed -n 's/.*"url":"\([^"]*\)".*/\1/p' /tmp/api.out)
  case "$url" in https://other.example.com:8444/?ticket=*) ;; *) fail "tool address '$url'";; esac
  user=$(x mariadb -N -e "SELECT User FROM mysql.user WHERE User LIKE 'hostashi\_tool\_%'")
  [ -n "$user" ] || fail "no temporary database user"
  p8444() { x curl -sSk --resolve other.example.com:8444:127.0.0.1 -c /tmp/tool.jar -b /tmp/tool.jar "$@"; }
  page=$(p8444 -L "$url&scheme=dark&panel=443") || fail "tool did not answer"
  grep -q 'Tables and views' <<<"$page" || fail "tool did not log in: $(head -c 400 <<<"$page")"
  grep -q 'dataset.scheme = "dark"' <<<"$page" || fail "the tool ignores the panel's colour scheme"
  # The tool's own scheme button wins until the next ticket.
  p8444 -b hostashi_adminer_scheme=light "https://other.example.com:8444/?username=$user&db=tooldb_wp" | grep 'dataset.scheme = "light"' >/dev/null || fail "the tool ignores its scheme cookie"
  grep -q "href='https://other.example.com/#/databases?db=tooldb_wp'" <<<"$page" || fail "no way back to the panel"
  if grep -q 'auth\[password\]' <<<"$page"; then fail "the tool shows a login form"; fi
  [ "$(p8444 -o /dev/null -w '%{http_code}' "$url")" = 403 ] || fail "a ticket worked twice"
  # The operator's brand (ADR-0104): colours and letter from the ticket,
  # the logo through nginx from the panel. Without one, Hostashi's look.
  if grep -q -- '--accent:' <<<"$page"; then fail "the tool shows a brand nobody set"; fi
  [ "$(api PUT /api/v1/settings/branding '{"name":"Acme Hosting","color":"#7a3cc8"}')" = 200 ] || fail "set branding: $(x cat /tmp/api.out)"
  [ "$(api POST /api/v1/databases/tooldb_wp/tool '{"minutes":30}')" = 201 ] || fail "open branded tool: $(x cat /tmp/api.out)"
  burl=$(x sed -n 's/.*"url":"\([^"]*\)".*/\1/p' /tmp/api.out)
  bpage=$(x curl -sSk --resolve other.example.com:8444:127.0.0.1 -c /tmp/brand.jar -b /tmp/brand.jar -L "$burl") || fail "branded tool did not answer"
  grep -q -- '--accent:#7a3cc8' <<<"$bpage" || fail "the tool ignores the brand's colour"
  grep -qF 'content:"\41 "' <<<"$bpage" || fail "the tool does not show the brand's letter"
  [ "$(p8444 -o /tmp/logo.out -w '%{http_code}' https://other.example.com:8444/brand/logo)" = 404 ] || fail "logo without a brand: $(x cat /tmp/logo.out)"
  x grep -q 'no own logo' /tmp/logo.out || fail "the tool port does not reach the panel's logo: $(x cat /tmp/logo.out)"
  [ "$(api PUT /api/v1/settings/branding '{"name":"","color":""}')" = 200 ] || fail "reset branding: $(x cat /tmp/api.out)"
  buser=$(x mariadb -N -e "SELECT User FROM mysql.user WHERE User LIKE 'hostashi\_tool\_%' AND User <> '$user'")
  [ "$(api DELETE "/api/v1/databases/tooldb_wp/tool/sessions/$buser")" = 204 ] || fail "end branded session: $(x cat /tmp/api.out)"
  # The look: Adminer's own styles and scripts load, then adminer.css with
  # the panel's fonts and the user's colour scheme from the address.
  grep -q 'adminer\.css?v=' <<<"$page" || fail "the tool does not load adminer.css"
  grep -q 'hostashiSidebar' <<<"$page" || fail "the tool's sidebar has no resize handle"
  statics=$(grep -o '?file=[a-z]*\.\(css\|js\)&amp;version=[^"'"'"']*' <<<"$page" | sed 's/&amp;/\&/g' | sort -u)
  [ -n "$statics" ] || fail "the tool page names no styles or scripts"
  while read -r f; do
    ct=$(p8444 -o /dev/null -w '%{http_code} %{content_type}' "https://other.example.com:8444/$f")
    case "$ct" in "200 text/css"*|"200 text/javascript"*|"200 application/javascript"*) ;; *) fail "tool $f: '$ct'";; esac
  done <<<"$statics"
  [ "$(p8444 -o /dev/null -w '%{http_code}' https://other.example.com:8444/adminer.css)" = 200 ] || fail "adminer.css not served"
  [ "$(p8444 -o /dev/null -w '%{http_code}' https://other.example.com:8444/fonts/sora-latin-700-normal.woff2)" = 200 ] || fail "fonts not served"
  [ "$(p8444 -o /dev/null -w '%{http_code}' https://other.example.com:8444/tool.php)" = 404 ] || fail "tool.php reachable"
  x test -z "$(x ls -A /run/hostashi-adminer/tickets)" || fail "used ticket kept"
  [ "$(p8444 -o /dev/null -w '%{http_code}' https://other.example.com:8444/adminer.php)" = 404 ] || fail "adminer.php reachable"
  rp=$(p8444 -o /dev/null -D - "https://other.example.com:8444/?username=$user&db=tooldb_wp" | tr -d '\r' | awk 'tolower($0) ~ /^referrer-policy:/ && !n++')
  [ "$rp" = "referrer-policy: no-referrer" ] || fail "tool referrer policy: '$rp'"
  if x curl -sSk -o /dev/null --resolve unknown.example.com:8444:127.0.0.1 https://unknown.example.com:8444/ 2>/dev/null; then
    fail "tool port answered an unknown name"
  fi
  # The panel lists, extends and ends the session (ADR-0038 addendum 1);
  # an open tab learns both.
  [ "$(api GET /api/v1/databases/tooldb_wp/tool/sessions)" = 200 ] || fail "list tool sessions: $(x cat /tmp/api.out)"
  x grep -q "\"id\":\"$user\"" /tmp/api.out || fail "session not listed: $(x cat /tmp/api.out)"
  grep -q "id='hostashi-extend' href='https://other.example.com/#/databases?db=tooldb_wp&amp;tool=extend&amp;session=$user'" <<<"$page" ||
    fail "no way to extend the session from the tool: $(grep -o "id='hostashi-extend'[^>]*" <<<"$page")"
  before=$(x cat "/run/hostashi-adminer/sessions/$user") || fail "no session file"
  [ "$(api POST "/api/v1/databases/tooldb_wp/tool/sessions/$user/extend")" = 200 ] || fail "extend tool session: $(x cat /tmp/api.out)"
  after=$(x cat "/run/hostashi-adminer/sessions/$user")
  [ "$after" -eq $((before + 1800)) ] || fail "session end $before -> $after"
  page=$(p8444 "https://other.example.com:8444/?username=$user&db=tooldb_wp") || fail "tool did not answer after the extension"
  grep -q "data-expires='$after'" <<<"$page" || fail "the open tab missed the new end: $(grep -o "data-expires='[0-9]*'" <<<"$page")"
  [ "$(api DELETE "/api/v1/databases/tooldb_wp/tool/sessions/$user")" = 204 ] || fail "end tool session: $(x cat /tmp/api.out)"
  [ -z "$(x mariadb -N -e "SELECT User FROM mysql.user WHERE User = '$user'")" ] || fail "ended session kept its user"
  [ "$(p8444 -o /dev/null -w '%{http_code}' "https://other.example.com:8444/?username=$user&db=tooldb_wp")" = 403 ] || fail "the tool kept an ended session"
  # Deleting the database ends any other session: the user is gone.
  [ "$(api POST /api/v1/databases/tooldb_wp/tool '{"minutes":30}')" = 201 ] || fail "open tool again: $(x cat /tmp/api.out)"
  url=$(x sed -n 's/.*"url":"\([^"]*\)".*/\1/p' /tmp/api.out)
  user=$(x mariadb -N -e "SELECT User FROM mysql.user WHERE User LIKE 'hostashi\_tool\_%'")
  [ -n "$user" ] || fail "no temporary database user"
  # Adminer's logout sends the browser to the panel, which ends the
  # session; the tool itself forgets the login.
  p8444 -L -o /dev/null "$url&panel=443" || fail "tool did not answer the second ticket"
  loc=$(p8444 -o /dev/null -w '%{http_code} %{redirect_url}' -d logout=1 "https://other.example.com:8444/?username=$user&db=tooldb_wp")
  [ "$loc" = "303 https://other.example.com/#/databases?db=tooldb_wp&tool=end&session=$user" ] || fail "tool logout: '$loc'"
  [ "$(p8444 -o /dev/null -w '%{http_code}' "https://other.example.com:8444/?username=$user&db=tooldb_wp")" = 403 ] || fail "the tool kept the login after the logout"
  [ "$(api DELETE /api/v1/sites/tooldb)" = 204 ] || fail "delete site: $(x cat /tmp/api.out)"
  [ -z "$(x mariadb -N -e "SELECT User FROM mysql.user WHERE User = '$user'")" ] || fail "temporary user outlived its database"

  step "a database on an external server in the web database tool (ADR-0041 addendum 1)"
  # The local MariaDB on its own address stands in for the external server
  # again. The tool's pool may reach it only through the drop-in the agent
  # writes, by the address the panel sent.
  printf '[mariadbd]\nbind-address = 127.0.0.1,%s\n' "$ext_ip" | xi sh -c 'cat >/etc/mysql/mariadb.conf.d/95-test-external.cnf'
  x systemctl restart mariadb.service
  x mariadb -e "CREATE USER 'extadmin'@'$ext_ip' IDENTIFIED BY 'Ext-admin-pw-1234'; GRANT ALL ON *.* TO 'extadmin'@'$ext_ip' WITH GRANT OPTION"
  [ "$(api POST /api/v1/db-servers "{\"name\":\"ext\",\"host\":\"$ext_ip\",\"adminUser\":\"extadmin\",\"adminPassword\":\"Ext-admin-pw-1234\",\"tlsMode\":\"none\"}")" = 201 ] ||
    fail "add external server: $(x cat /tmp/api.out)"
  [ "$(api POST /api/v1/sites '{"name":"toolext","domains":["toolext.example.com"]}')" = 201 ] || fail "create site: $(x cat /tmp/api.out)"
  [ "$(api POST /api/v1/sites/toolext/databases '{"name":"toolext_wp","server":"ext"}')" = 201 ] || fail "create external database: $(x cat /tmp/api.out)"
  [ "$(api POST /api/v1/databases/toolext_wp/tool '{"minutes":30}')" = 201 ] || fail "open tool on the external server: $(x cat /tmp/api.out)"
  url=$(x sed -n 's/.*"url":"\([^"]*\)".*/\1/p' /tmp/api.out)
  drop=/etc/systemd/system/hostashi-adminer.service.d/servers.conf
  x grep -qx "IPAddressAllow=$ext_ip" "$drop" || fail "tool drop-in: $(x cat "$drop")"
  user=$(x mariadb -N -e "SELECT User FROM mysql.user WHERE User LIKE 'hostashi\_tool\_%' AND Host <> 'localhost'")
  [ -n "$user" ] || fail "no temporary user on the external server: $(x mariadb -N -e "SELECT User, Host FROM mysql.user")"
  x systemctl is-active --quiet hostashi-adminer.service || fail "tool pool not running after the restart"
  # The pool reads the servers' CAs and hosts file (the agent's umask is 077).
  expect_mode /etc/hostashi-adminer/servers "755 root:root"
  expect_mode /etc/hostashi-adminer/servers/hosts "644 root:root"
  x rm -f /tmp/tool.jar
  page=$(p8444 -L "$url") || fail "tool did not answer"
  grep -q 'Tables and views' <<<"$page" || fail "tool did not log in to the external server: $(head -c 400 <<<"$page")"
  ! x sh -c 'grep -rq Ext-admin-pw /etc/hostashi-adminer/servers/' || fail "the server list holds the admin password"
  # Deleting the database ends the session; removing the server takes the
  # pool's network away again.
  [ "$(api DELETE /api/v1/sites/toolext)" = 204 ] || fail "delete site: $(x cat /tmp/api.out)"
  [ -z "$(x mariadb -N -e "SELECT User FROM mysql.user WHERE User = '$user'")" ] || fail "temporary user outlived its external database"
  [ "$(api DELETE /api/v1/db-servers/ext)" = 204 ] || fail "remove external server: $(x cat /tmp/api.out)"
  x test ! -e "$drop" || fail "tool drop-in kept without servers"
  x rm -f /etc/mysql/mariadb.conf.d/95-test-external.cnf
  x mariadb -e "DROP USER 'extadmin'@'$ext_ip'"
  x systemctl restart mariadb.service
fi

fi # core

if [ "$PART" != core ]; then
# The container's first address that is not loopback is the
# external server address for the PostgreSQL part below.
ext_ip=${ext_ip:-$(x sh -c "hostname -I | tr ' ' '\n' | grep -E '^[0-9]+(\.[0-9]+){3}$' | grep -v '^127\.' | head -n1")}

step "more PHP versions from sury.org (ADR-0019)"
inst() { x /opt/hostashi/install.sh "$@" --binary /opt/hostashi/hostashi --no-firewall --panel-domain other.example.com; }
if inst plan --php-versions 8.0 2>/dev/null; then fail "PHP 8.0 accepted"; fi
if inst plan --php-versions '8.1;7.4' 2>/dev/null; then fail "a list with ';' accepted"; fi
# shellcheck disable=SC2016 # a dpkg-query format, not shell
def=$(x dpkg-query -W -f='${Depends}' php-fpm | sed 's/^php\([0-9.]*\)-fpm.*/\1/')
out=$(inst apply --yes --php-versions "8.1,7.4,$def") || { x tail -n 60 /var/log/hostashi-install.log >&2 || true; fail "apply with --php-versions failed"; }
echo "$out"
grep -q 'apply.*phpversions' <<<"$out" || fail "phpversions step not applied"
expect_mode /usr/share/keyrings/hostashi-sury-php.gpg "644 root:root"
expect_mode /etc/apt/preferences.d/hostashi-sury-php "644 root:root"
# The default version stays on the distribution, the extra ones and
# php-common come from sury.org (Spike S10).
origin() { x apt-cache policy "$1" | awk '/\*\*\*/ { getline; print; exit }'; }
case "$(origin "php$def-fpm")" in *packages.sury.org*) fail "php$def-fpm comes from sury.org";; esac
# PCRE2 too, because sury.org's builds need a newer one (ADR-0019 Addendum 2).
for p in php-common libpcre2-8-0 php8.1-fpm php7.4-fpm; do
  case "$(origin "$p")" in *packages.sury.org*) ;; *) fail "$p does not come from sury.org: $(origin "$p")";; esac
done
pending=$(x apt-get -s upgrade | grep -c '^Inst php' || true)
[ "$pending" = 0 ] || fail "$pending PHP packages would be upgraded: $(x apt-get -s upgrade | grep '^Inst php')"
for v in 8.1 7.4; do
  ! x systemctl is-enabled --quiet "php$v-fpm.service" || fail "package unit php$v-fpm is enabled"
  ! x systemctl is-active --quiet "php$v-fpm.service" || fail "package unit php$v-fpm is running"
done
origins=$(x unattended-upgrade --dry-run -d 2>&1 | sed -n 's/^Allowed origins are: //p' | head -1)
grep -qF "origin=deb.sury.org,archive=$codename" <<<"$origins" || fail "sury.org not in unattended-upgrades: $origins"
out=$(inst apply --yes)
grep -q 'changes=0' <<<"$out" || { echo "$out"; fail "a run without --php-versions changed something"; }
# A newer Hostashi changes the pin (1.31.4 -> 1.32.0 added PCRE2): the
# package upgrade runs without apt and rewrites the pin instead of refusing.
pin=$(x cat /etc/apt/preferences.d/hostashi-sury-php)
x sed -i 's/ libpcre2-\*//' /etc/apt/preferences.d/hostashi-sury-php
out=$(inst apply --yes --no-apt 2>&1) || { echo "$out"; x tail -n 30 /var/log/hostashi-install.log >&2 || true; fail "apply --no-apt with an old sury.org pin failed"; }
grep -q 'apply.*phpversions' <<<"$out" || { echo "$out"; fail "phpversions not applied with an old pin"; }
[ "$(x cat /etc/apt/preferences.d/hostashi-sury-php)" = "$pin" ] || fail "pin not rewritten: $(x cat /etc/apt/preferences.d/hostashi-sury-php)"
expect_mode /etc/apt/preferences.d/hostashi-sury-php "644 root:root"
# A version that is not installed still needs apt.
out=$(x env HOSTASHI_NO_APT=yes /usr/local/lib/hostashi/php-install install 8.2 2>&1) && fail "php-install installed PHP 8.2 without apt"
grep -q 'REFUSED: installing PHP .*8.2 needs apt' <<<"$out" || fail "no refusal for PHP 8.2: $out"
# New Hostashi versions automatically with --auto-update or the panel's
# switch (ADR-0050): both write 53hostashi-auto-update, which a later run
# without the option leaves as it is and the saved options do not hold.
uu_allowed() { x unattended-upgrade --dry-run -d 2>&1 | sed -n 's/^Allowed origins are: //p' | head -1; }
inst apply --yes --auto-update >/dev/null || fail "apply with --auto-update failed"
origins=$(uu_allowed)
grep -F "origin=Hostashi,codename=stable" <<<"$origins" >/dev/null || fail "--auto-update: Hostashi not in unattended-upgrades: $origins"
expect_mode /etc/apt/apt.conf.d/53hostashi-auto-update "644 root:root"
! x grep -x -- --auto-update /etc/hostashi/install.options >/dev/null || fail "--auto-update saved: $(x cat /etc/hostashi/install.options)"
inst apply --yes >/dev/null || fail "apply without --auto-update failed"
grep -F "origin=Hostashi,codename=stable" <<<"$(uu_allowed)" >/dev/null || fail "apply without --auto-update turned it off"
# The panel's switch removes the file; the installer then leaves it off.
x rm /etc/apt/apt.conf.d/53hostashi-auto-update
out=$(inst apply --yes)
grep 'changes=0' <<<"$out" >/dev/null || { echo "$out"; fail "a run after the switch went off changed something"; }
origins=$(uu_allowed)
! grep -F "origin=Hostashi,codename=stable" <<<"$origins" >/dev/null || fail "Hostashi still in unattended-upgrades after the switch went off: $origins"
# The runtime pins (ADR-0077) stay on, whatever the switch says.
grep -F "origin=Hostashi,codename=runtimes" <<<"$origins" >/dev/null || fail "the suite runtimes is not in unattended-upgrades: $origins"
# A server set up before the switch named the suite in the installer's own
# file; the next run moves it to 53hostashi-auto-update.
x sed -i 's|^\(\t"origin=apt.postgresql.org.*\)$|\1\n\t"origin=Hostashi,codename=stable";|' /etc/apt/apt.conf.d/52hostashi-unattended-upgrades
inst apply --yes >/dev/null || fail "apply on an old auto-update server failed"
x test -f /etc/apt/apt.conf.d/53hostashi-auto-update || fail "the old auto-update setting was not moved"
! x grep -F "codename=stable" /etc/apt/apt.conf.d/52hostashi-unattended-upgrades >/dev/null || fail "52hostashi-unattended-upgrades still names stable"
x rm /etc/apt/apt.conf.d/53hostashi-auto-update
# The unit the panel starts (ADR-0036): the script refuses what is not on
# its list, and installs what is.
expect_mode /usr/local/lib/hostashi/php-install "755 root:root"
if x systemctl start hostashi-php-install@8.0.service 2>/dev/null; then fail "the unit installed PHP 8.0"; fi
x systemctl start hostashi-php-install@8.2.service || { x journalctl -u hostashi-php-install@8.2.service --no-pager -n 30 >&2; fail "the unit did not install PHP 8.2"; }
x /usr/local/lib/hostashi/php-install check 8.2 || fail "PHP 8.2 not set up after the unit ran"
# The agent reads this log for the panel (ADR-0036).
expect_mode /var/lib/hostashi-agent/php-install "700 root:root"
x tail -n 1 /var/lib/hostashi-agent/php-install/8.2.log | grep '^php-install: done:' >/dev/null || fail "no final line in the unit's log: $(x tail -n 5 /var/lib/hostashi-agent/php-install/8.2.log)"
x grep -qx 'Package: php-common libpcre2-\* php7.4\* php8.1\* php8.2\*' /etc/apt/preferences.d/hostashi-sury-php || fail "pin does not cover 8.2: $(x cat /etc/apt/preferences.d/hostashi-sury-php)"
out=$(inst apply --yes)
grep -q 'changes=0' <<<"$out" || { echo "$out"; fail "a run after the panel's install changed something"; }
[ "$(api GET /api/v1/php/versions)" = 200 ] || fail "php versions: $(x cat /tmp/api.out)"
for v in 7.4 8.1 8.2 "$def"; do x grep -q "\"installed\":\\[[^]]*\"$v\"" /tmp/api.out || fail "PHP $v not listed as installed: $(x cat /tmp/api.out)"; done
# A site on each extra version, then switched between them.
[ "$(api POST /api/v1/sites '{"name":"legacy","php":"7.4","domains":["legacy.example.com"]}')" = 201 ] || fail "create 7.4 site: $(x cat /tmp/api.out)"
xi runuser -u legacy -- sh -c 'cat >/home/legacy/htdocs/index.php' <<'PHP'
<?php
echo "php ", PHP_MAJOR_VERSION, ".", PHP_MINOR_VERSION, " ", json_encode(["ok" => extension_loaded("mysqli") && extension_loaded("gd") && extension_loaded("intl") && extension_loaded("soap") && extension_loaded("gmp") && extension_loaded("imagick")]);
PHP
for v in 7.4 8.1 "$def"; do
  [ "$(api PUT /api/v1/sites/legacy/php "{\"php\":\"$v\"}")" = 200 ] || fail "switch to $v: $(x cat /tmp/api.out)"
  x systemctl is-active --quiet "hostashi-php-$v@legacy.service" || fail "PHP $v unit of the site not running"
  exposure "hostashi-php-$v@legacy.service" 3.0
  # A unit of another version never starts for the site: it would run
  # without the site's drop-in (sandbox, slice) and take over its socket.
  for o in 7.4 8.1 "$def"; do
    [ "$o" != "$v" ] || continue
    x systemctl start "hostashi-php-$o@legacy.service" 2>/dev/null || true
    ! x systemctl is-active --quiet "hostashi-php-$o@legacy.service" || fail "PHP $o unit started for a site on $v"
  done
  body=$(x curl -fsS -H 'Host: legacy.example.com' http://127.0.0.1/index.php)
  [ "$body" = "php $v {\"ok\":true}" ] || fail "PHP $v site answered '$body'"
done
[ "$(api DELETE /api/v1/sites/legacy)" = 204 ] || fail "delete legacy site: $(x cat /tmp/api.out)"
# Installing a version from the panel (ADR-0036): the API starts the unit,
# the status follows it to the script's final line. It is the newest version
# on the list, so a pull request that adds one (the weekly "PHP versions"
# workflow) tests exactly that version.
NEWEST=$(sed -n 's/^PHP_VERSIONS=(\(.*\))$/\1/p' "$HERE/install.sh" | awk '{print $NF}')
[ -n "$NEWEST" ] || fail "no PHP_VERSIONS in install.sh"
[ "$(api POST /api/v1/php/install '{"version":"8.0"}')" = 422 ] || fail "PHP 8.0 install: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/php/install "{\"version\":\"$NEWEST\"}")" = 202 ] || fail "PHP $NEWEST install: $(x cat /tmp/api.out)"
state=""
for _ in $(seq 1 150); do
  [ "$(api GET /api/v1/php/install)" = 200 ] || fail "install status: $(x cat /tmp/api.out)"
  state=$(x sed -n 's/.*"state":"\([a-z]*\)".*/\1/p' /tmp/api.out)
  [ "$state" = running ] || break
  sleep 2
done
[ "$state" = succeeded ] || fail "PHP $NEWEST from the panel: $(x cat /tmp/api.out)"
x grep -q '"repository":true' /tmp/api.out || fail "sury.org not reported: $(x cat /tmp/api.out)"
[ "$(api GET /api/v1/php/versions)" = 200 ] || fail "php versions: $(x cat /tmp/api.out)"
x grep -q "\"installed\":\\[[^]]*\"$NEWEST\"" /tmp/api.out || fail "PHP $NEWEST not installed: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/php/install "{\"version\":\"$NEWEST\"}")" = 409 ] || fail "second install of $NEWEST: $(x cat /tmp/api.out)"
# The newest version runs a site with the same extensions; Imagick only
# where sury.org has built it already (ADR-0019 Addendum 1).
[ "$(api POST /api/v1/sites "{\"name\":\"next\",\"php\":\"$NEWEST\",\"domains\":[\"next.example.com\"]}")" = 201 ] || fail "create $NEWEST site: $(x cat /tmp/api.out)"
xi runuser -u next -- sh -c 'cat >/home/next/htdocs/index.php' <<'PHP'
<?php
echo "php ", PHP_MAJOR_VERSION, ".", PHP_MINOR_VERSION, " ", json_encode(["ok" => extension_loaded("mysqli") && extension_loaded("gd") && extension_loaded("intl") && extension_loaded("soap") && extension_loaded("gmp")]);
PHP
x systemctl is-active --quiet "hostashi-php-$NEWEST@next.service" || fail "PHP $NEWEST unit of the site not running"
exposure "hostashi-php-$NEWEST@next.service" 3.0
body=$(x curl -fsS -H 'Host: next.example.com' http://127.0.0.1/index.php)
[ "$body" = "php $NEWEST {\"ok\":true}" ] || fail "PHP $NEWEST site answered '$body'"
[ "$(api POST /api/v1/php/remove "{\"version\":\"$NEWEST\"}")" = 409 ] || fail "removed PHP $NEWEST with a site on it: $(x cat /tmp/api.out)"
x grep -q '"php_in_use"' /tmp/api.out || fail "PHP $NEWEST in use: $(x cat /tmp/api.out)"
[ "$(api DELETE /api/v1/sites/next)" = 204 ] || fail "delete $NEWEST site: $(x cat /tmp/api.out)"
# Removing a version from the panel (ADR-0036): the distribution's default
# stays, a version no site uses is purged, and the pin and the record
# follow, so the installer sees nothing to do.
[ "$(api POST /api/v1/php/remove "{\"version\":\"$def\"}")" = 409 ] || fail "removed the default PHP $def: $(x cat /tmp/api.out)"
if x systemctl start "hostashi-php-remove@$def.service" 2>/dev/null; then fail "the unit removed the default PHP $def"; fi
x test -x "/usr/sbin/php-fpm$def" || fail "PHP $def gone after a refused removal"
[ "$(api POST /api/v1/php/remove "{\"version\":\"$NEWEST\"}")" = 202 ] || fail "PHP $NEWEST remove: $(x cat /tmp/api.out)"
state=""
for _ in $(seq 1 150); do
  [ "$(api GET /api/v1/php/install)" = 200 ] || fail "remove status: $(x cat /tmp/api.out)"
  state=$(x sed -n 's/.*"state":"\([a-z]*\)".*/\1/p' /tmp/api.out)
  [ "$state" = running ] || break
  sleep 2
done
[ "$state" = succeeded ] || fail "PHP $NEWEST removal: $(x cat /tmp/api.out)"
x grep -q '"action":"remove"' /tmp/api.out || fail "removal not reported as one: $(x cat /tmp/api.out)"
! x test -e "/usr/sbin/php-fpm$NEWEST" || fail "php-fpm$NEWEST left after the removal"
# shellcheck disable=SC2016 # a dpkg-query format
[ -z "$(x dpkg-query -W -f='${Package} ${db:Status-Abbrev}\n' "php$NEWEST-*" 2>/dev/null | awk '$2 ~ /^[ih]i/')" ] || fail "packages of PHP $NEWEST left: $(x dpkg -l "php$NEWEST-*")"
! x grep -q "php$NEWEST" /etc/apt/preferences.d/hostashi-sury-php || fail "pin still covers $NEWEST: $(x cat /etc/apt/preferences.d/hostashi-sury-php)"
! x grep -qx "$NEWEST" /var/lib/hostashi-installer/php-versions || fail "PHP $NEWEST still recorded"
[ "$(api GET /api/v1/php/versions)" = 200 ] || fail "php versions: $(x cat /tmp/api.out)"
! x grep -q "\"installed\":\\[[^]]*\"$NEWEST\"" /tmp/api.out || fail "PHP $NEWEST still installed: $(x cat /tmp/api.out)"
for v in 7.4 8.1 "$def"; do x test -x "/usr/sbin/php-fpm$v" || fail "PHP $v gone with $NEWEST"; done
[ "$(api POST /api/v1/php/remove "{\"version\":\"$NEWEST\"}")" = 409 ] || fail "second removal of $NEWEST: $(x cat /tmp/api.out)"
out=$(inst apply --yes)
grep -q 'changes=0' <<<"$out" || { echo "$out"; fail "a run after the panel's removal changed something"; }

step "PostgreSQL client tools from apt.postgresql.org (ADR-0051)"
# The installer only puts the script and its unit in place; nothing of
# apt.postgresql.org exists before the panel asks for the client.
expect_mode /usr/local/lib/hostashi/pg-client-install "755 root:root"
expect_mode /var/lib/hostashi-agent/pg-client-install "700 root:root"
! x test -e /etc/apt/sources.list.d/hostashi-pgdg.sources || fail "apt.postgresql.org set up without a request"
grep -qF "origin=apt.postgresql.org,archive=$codename-pgdg" <<<"$origins" || fail "apt.postgresql.org not in unattended-upgrades: $origins"
if x systemctl start hostashi-pg-client-install@13.service 2>/dev/null; then fail "the unit installed PostgreSQL client 13"; fi
PG_NEWEST=$(sed -n 's/^PG_MAJORS=(\(.*\))$/\1/p' "$HERE/postgresql/pg-client-install" | awk '{print $NF}')
[ -n "$PG_NEWEST" ] || fail "no PG_MAJORS in pg-client-install"
[ "$(api GET /api/v1/db-servers/postgresql-client)" = 200 ] || fail "pg client status: $(x cat /tmp/api.out)"
x grep -q '"installed":\[\]' /tmp/api.out || fail "a PostgreSQL client is installed already: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/db-servers/postgresql-client '{"major":"13"}')" = 422 ] || fail "pg client 13: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/db-servers/postgresql-client '{}')" = 202 ] || fail "pg client install: $(x cat /tmp/api.out)"
state=""
for _ in $(seq 1 150); do
  [ "$(api GET /api/v1/db-servers/postgresql-client)" = 200 ] || fail "pg client status: $(x cat /tmp/api.out)"
  state=$(x sed -n 's/.*"state":"\([a-z]*\)".*/\1/p' /tmp/api.out)
  [ "$state" = running ] || break
  sleep 2
done
[ "$state" = succeeded ] || fail "PostgreSQL client from the panel: $(x cat /tmp/api.out)"
x grep -q "\"installed\":\\[\"$PG_NEWEST\"\\]" /tmp/api.out || fail "PostgreSQL client $PG_NEWEST not listed: $(x cat /tmp/api.out)"
for b in pg_dump pg_restore psql; do
  x "/usr/lib/postgresql/$PG_NEWEST/bin/$b" --version | grep "(PostgreSQL) $PG_NEWEST\." >/dev/null || fail "$b is not from PostgreSQL $PG_NEWEST"
done
expect_mode /usr/share/keyrings/hostashi-pgdg.asc "644 root:root"
expect_mode /etc/apt/preferences.d/hostashi-pgdg "644 root:root"
# Only the client packages come from apt.postgresql.org.
for p in "postgresql-client-$PG_NEWEST" libpq5; do
  case "$(origin "$p")" in *apt.postgresql.org*) ;; *) fail "$p does not come from apt.postgresql.org: $(origin "$p")";; esac
done
# shellcheck disable=SC2016 # a dpkg-query format
! x dpkg-query -W -f='${Status}' "postgresql-$PG_NEWEST" 2>/dev/null | grep 'install ok installed' >/dev/null || fail "the PostgreSQL server was installed"
[ "$(api POST /api/v1/db-servers/postgresql-client '{}')" = 409 ] || fail "second pg client install: $(x cat /tmp/api.out)"
out=$(inst apply --yes)
grep -q 'changes=0' <<<"$out" || { echo "$out"; fail "a run after the PostgreSQL client install changed something"; }

step "Node.js from the official nodejs.org builds (ADR-0054)"
expect_mode /opt/hostashi/node "755 root:root"
expect_mode /var/lib/hostashi-agent/node-install "700 root:root"
if x systemctl start hostashi-node-install@25.service 2>/dev/null; then fail "the unit installed Node.js 25"; fi
[ -z "$(x ls -A /opt/hostashi/node)" ] || fail "Node.js installed without a request: $(x ls -A /opt/hostashi/node)"
[ "$(api GET /api/v1/node)" = 200 ] || fail "node status: $(x cat /tmp/api.out)"
x grep -q '"installed":\[\]' /tmp/api.out || fail "a Node.js line is installed already: $(x cat /tmp/api.out)"
release=$(x grep -o '"major":"[0-9]*","version":"[0-9.]*"' /tmp/api.out | tail -n 1)
NODE_MAJOR=$(sed -n 's/^"major":"\([0-9]*\)".*/\1/p' <<<"$release")
NODE_VERSION=$(sed -n 's/.*"version":"\([0-9.]*\)"$/\1/p' <<<"$release")
[ -n "$NODE_MAJOR" ] && [ -n "$NODE_VERSION" ] || fail "no Node.js release in: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/node/install '{"major":"25"}')" = 422 ] || fail "node 25: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/node/install "{\"major\":\"$NODE_MAJOR\"}")" = 202 ] || fail "node install: $(x cat /tmp/api.out)"
state=""
for _ in $(seq 1 150); do
  [ "$(api GET /api/v1/node)" = 200 ] || fail "node status: $(x cat /tmp/api.out)"
  state=$(x sed -n 's/.*"state":"\([a-z]*\)".*/\1/p' /tmp/api.out)
  [ "$state" = running ] || break
  sleep 2
done
[ "$state" = succeeded ] || fail "Node.js from the panel: $(x cat /tmp/api.out)"
x grep -q "\"installed\":\\[{\"major\":\"$NODE_MAJOR\",\"version\":\"$NODE_VERSION\"}\\]" /tmp/api.out || fail "Node.js $NODE_MAJOR not listed: $(x cat /tmp/api.out)"
expect_mode "/opt/hostashi/node/$NODE_MAJOR" "755 root:root"
expect_mode "/opt/hostashi/node/$NODE_MAJOR/bin/node" "755 root:root"
# Anyone may run it, nobody but root may change it.
[ "$(x runuser -u nobody -- "/opt/hostashi/node/$NODE_MAJOR/bin/node" --version)" = "v$NODE_VERSION" ] || fail "node --version as nobody"
[ "$(x runuser -u nobody -- "/opt/hostashi/node/$NODE_MAJOR/bin/node" -e 'console.log(1+1)')" = 2 ] || fail "node -e as nobody"
# npm starts with #!/usr/bin/env node.
x runuser -u nobody -- env HOME=/tmp PATH="/opt/hostashi/node/$NODE_MAJOR/bin:/usr/bin:/bin" npm --version >/dev/null || fail "npm --version as nobody"
[ -z "$(x find /opt/hostashi/node ! -type l -perm /6022)" ] || fail "setuid or writable files: $(x find /opt/hostashi/node ! -type l -perm /6022 | head)"
[ -z "$(x find /opt/hostashi/node ! -user root)" ] || fail "files not owned by root"
[ "$(api POST /api/v1/node/install "{\"major\":\"$NODE_MAJOR\"}")" = 409 ] || fail "second node install: $(x cat /tmp/api.out)"
out=$(inst apply --yes)
grep -q 'changes=0' <<<"$out" || { echo "$out"; fail "a run after the Node.js install changed something"; }

step "Python from the CPython builds of python-build-standalone (ADR-0061)"
expect_mode /opt/hostashi/python "755 root:root"
expect_mode /var/lib/hostashi-agent/python-install "700 root:root"
if x systemctl start hostashi-python-install@3.10.service 2>/dev/null; then fail "the unit installed Python 3.10"; fi
[ -z "$(x ls -A /opt/hostashi/python)" ] || fail "Python installed without a request: $(x ls -A /opt/hostashi/python)"
[ "$(api GET /api/v1/python)" = 200 ] || fail "python status: $(x cat /tmp/api.out)"
x grep -q '"installed":\[\]' /tmp/api.out || fail "a Python line is installed already: $(x cat /tmp/api.out)"
release=$(x grep -o '"line":"3\.[0-9]*","version":"[0-9.]*"' /tmp/api.out | tail -n 1)
PY_LINE=$(sed -n 's/^"line":"\(3\.[0-9]*\)".*/\1/p' <<<"$release")
PY_VERSION=$(sed -n 's/.*"version":"\([0-9.]*\)"$/\1/p' <<<"$release")
[ -n "$PY_LINE" ] && [ -n "$PY_VERSION" ] || fail "no Python release in: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/python/install '{"line":"3.10"}')" = 422 ] || fail "python 3.10: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/python/install "{\"line\":\"$PY_LINE\"}")" = 202 ] || fail "python install: $(x cat /tmp/api.out)"
state=""
for _ in $(seq 1 150); do
  [ "$(api GET /api/v1/python)" = 200 ] || fail "python status: $(x cat /tmp/api.out)"
  state=$(x sed -n 's/.*"state":"\([a-z]*\)".*/\1/p' /tmp/api.out)
  [ "$state" = running ] || break
  sleep 2
done
[ "$state" = succeeded ] || fail "Python from the panel: $(x cat /tmp/api.out)"
x grep -q "\"installed\":\\[{\"line\":\"$PY_LINE\",\"version\":\"$PY_VERSION\",\"build\":\"[0-9]*\"}\\]" /tmp/api.out || fail "Python $PY_LINE not listed: $(x cat /tmp/api.out)"
expect_mode "/opt/hostashi/python/$PY_LINE" "755 root:root"
# Anyone may run it, nobody but root may change it; TLS and SQLite come
# with the build.
[ "$(x runuser -u nobody -- "/opt/hostashi/python/$PY_LINE/bin/python3" -c 'import platform; print(platform.python_version())')" = "$PY_VERSION" ] || fail "python3 as nobody"
x runuser -u nobody -- "/opt/hostashi/python/$PY_LINE/bin/python3" -c 'import ssl, sqlite3, ctypes, venv' || fail "python3 modules as nobody"
# A virtual environment links the line's interpreter by its path, so a
# patch update of the line keeps it working (ADR-0061).
x rm -rf /tmp/py-venv
x runuser -u nobody -- "/opt/hostashi/python/$PY_LINE/bin/python3" -m venv /tmp/py-venv || fail "python3 -m venv as nobody"
[ "$(x readlink /tmp/py-venv/bin/python3)" = "/opt/hostashi/python/$PY_LINE/bin/python3" ] || fail "venv interpreter: $(x readlink /tmp/py-venv/bin/python3)"
x runuser -u nobody -- /tmp/py-venv/bin/python -m pip --version >/dev/null || fail "pip in the venv as nobody"
x rm -rf /tmp/py-venv
[ -z "$(x find /opt/hostashi/python ! -type l -perm /6022)" ] || fail "setuid or writable files: $(x find /opt/hostashi/python ! -type l -perm /6022 | head)"
[ -z "$(x find /opt/hostashi/python ! -user root)" ] || fail "files not owned by root"
[ "$(api POST /api/v1/python/install "{\"line\":\"$PY_LINE\"}")" = 409 ] || fail "second python install: $(x cat /tmp/api.out)"
out=$(inst apply --yes)
grep -q 'changes=0' <<<"$out" || { echo "$out"; fail "a run after the Python install changed something"; }

step "a Python site runs its WSGI app with gunicorn from its .venv behind nginx (ADR-0061)"
[ "$(api POST /api/v1/sites '{"name":"pyapp","domains":["pyapp.example.com"],"type":"python","python":{"version":"3.10"}}')" = 422 ] ||
  fail "python site on 3.10: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites "{\"name\":\"pyapp\",\"domains\":[\"pyapp.example.com\"],\"type\":\"python\",\"python\":{\"version\":\"$PY_LINE\",\"startKind\":\"wsgi\",\"target\":\"app:application\",\"args\":[\"--bind\",\"0.0.0.0:80\"]}}")" = 422 ] ||
  fail "bind address in the arguments: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites "{\"name\":\"pyapp\",\"domains\":[\"pyapp.example.com\"],\"type\":\"python\",\"python\":{\"version\":\"$PY_LINE\",\"startKind\":\"wsgi\",\"target\":\"app:application\",\"args\":[\"--workers\",\"2\"]}}")" = 201 ] ||
  fail "create python site: $(x cat /tmp/api.out)"
# Hostashi made .venv as the site user with the line's interpreter.
[ "$(x stat -c %U /home/pyapp/.venv)" = pyapp ] || fail ".venv owner: $(x stat -c %U /home/pyapp/.venv)"
[ "$(x readlink /home/pyapp/.venv/bin/python3)" = "/opt/hostashi/python/$PY_LINE/bin/python3" ] || fail ".venv interpreter: $(x readlink /home/pyapp/.venv/bin/python3)"
expect_mode /var/log/hostashi/app/pyapp "700 root:root"
x test -f /var/log/hostashi/app/pyapp/venv.log || fail "no venv.log"
# gunicorn is not there yet: set up, not started, and the state says why.
x systemctl is-active --quiet hostashi-python@pyapp.service && fail "app runs without gunicorn"
[ "$(api GET /api/v1/sites/pyapp/app)" = 200 ] || fail "app status: $(x cat /tmp/api.out)"
x grep -q '"problem":"gunicorn is not installed in .venv' /tmp/api.out || fail "no problem without gunicorn: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/pyapp/app/start)" = 409 ] || fail "start without gunicorn: $(x cat /tmp/api.out)"
# Packages are the site's own, installed over its shell (from PyPI).
x runuser -u pyapp -- /home/pyapp/.venv/bin/pip install --quiet --disable-pip-version-check --only-binary=:all: gunicorn ||
  fail "pip install gunicorn as the site user"
xi runuser -u pyapp -- sh -c 'cat >/home/pyapp/htdocs/app.py' <<'PY'
import os, sys

def application(environ, start_response):
    print("request " + environ["PATH_INFO"])
    start_response("200 OK", [("Content-Type", "text/plain")])
    body = "hello from python %d %s %s\n" % (os.getuid(), sys.version.split()[0], os.environ.get("VIRTUAL_ENV", ""))
    return [body.encode()]
PY
[ "$(api POST /api/v1/sites/pyapp/app/start)" = 200 ] || fail "start app: $(x cat /tmp/api.out)"
uid=$(x id -u pyapp)
want="hello from python $uid $PY_VERSION /home/pyapp/.venv"
body=""
for _ in $(seq 1 30); do
  body=$(x curl -fsS -H 'Host: pyapp.example.com' http://127.0.0.1/ 2>/dev/null || true)
  [ -n "$body" ] && break
  sleep 1
done
[ "$body" = "$want" ] || fail "python app answer: '$body' $(x journalctl -u hostashi-python@pyapp.service -n 20 --no-pager; x tail -n 20 /var/log/hostashi/app/pyapp/app.log)"
[ "$(x systemctl show -p User --value hostashi-python@pyapp.service)" = pyapp ] || fail "app unit user"
[ "$(x systemctl show -p ControlGroup --value hostashi-python@pyapp.service)" = "$(x systemctl show -p ControlGroup --value hostashi-site-pyapp.slice)/hostashi-python@pyapp.service" ] ||
  fail "app runs outside the site's slice"
# gunicorn listens on loopback only, on the site's port.
x grep -q 'ExecStart=/home/pyapp/.venv/bin/python -m gunicorn --bind 127.0.0.1:[0-9]* "--workers" "2" app:application$' /etc/systemd/system/hostashi-python@pyapp.service.d/60-hostashi-app.conf ||
  fail "gunicorn command line: $(x cat /etc/systemd/system/hostashi-python@pyapp.service.d/60-hostashi-app.conf)"
x grep -q 'request /' /var/log/hostashi/app/pyapp/app.log || fail "app log: $(x cat /var/log/hostashi/app/pyapp/app.log)"
# The line cannot go while the site runs on it.
[ "$(api POST /api/v1/python/remove "{\"line\":\"$PY_LINE\"}")" = 409 ] || fail "remove a line in use: $(x cat /tmp/api.out)"
# Recreating .venv needs the site's name; the packages go, so the app
# stops until gunicorn is installed again.
[ "$(api POST /api/v1/sites/pyapp/python/venv '{"confirm":"other"}')" = 422 ] || fail "venv without confirm: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/pyapp/python/venv '{"confirm":"pyapp"}')" = 200 ] || fail "recreate venv: $(x cat /tmp/api.out)"
x grep -q '"problem":"gunicorn is not installed in .venv' /tmp/api.out || fail "gunicorn after recreate: $(x cat /tmp/api.out)"
x systemctl is-active --quiet hostashi-python@pyapp.service && fail "app runs on a new .venv without gunicorn"
[ "$(api DELETE /api/v1/sites/pyapp)" = 204 ] || fail "delete python site: $(x cat /tmp/api.out)"
x test ! -e /etc/systemd/system/hostashi-python@pyapp.service.d || fail "app drop-ins left after delete"
x test ! -e /etc/systemd/system/hostashi-python-venv@pyapp.service.d || fail "venv drop-ins left after delete"
[ "$(api POST /api/v1/python/remove "{\"line\":\"$PY_LINE\"}")" = 200 ] || fail "python remove: $(x cat /tmp/api.out)"
x test ! -e "/opt/hostashi/python/$PY_LINE" || fail "Python $PY_LINE left after removal"
x test ! -e "/opt/hostashi/python/.old-$PY_LINE" || fail "removed tree of Python $PY_LINE left"
[ "$(api POST /api/v1/python/remove "{\"line\":\"$PY_LINE\"}")" = 409 ] || fail "second python remove: $(x cat /tmp/api.out)"

step "a Node.js site runs its app as the site user behind nginx (ADR-0054)"
other_major=22; [ "$NODE_MAJOR" != 22 ] || other_major=24
[ "$(api POST /api/v1/sites "{\"name\":\"nodeapp\",\"domains\":[\"nodeapp.example.com\"],\"type\":\"node\",\"node\":{\"version\":\"$other_major\"}}")" = 409 ] ||
  fail "node site on a line that is not installed: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites "{\"name\":\"nodeapp\",\"domains\":[\"nodeapp.example.com\"],\"type\":\"node\",\"node\":{\"version\":\"$NODE_MAJOR\"}}")" = 201 ] ||
  fail "create node site: $(x cat /tmp/api.out)"
x grep -q '"port":20000' /tmp/api.out || fail "node site port: $(x cat /tmp/api.out)"
# No start command yet: set up but stopped, nginx answers 502.
x systemctl is-active --quiet hostashi-node@nodeapp.service && fail "app runs without a start command"
[ "$(x curl -s -o /dev/null -w '%{http_code}' -H 'Host: nodeapp.example.com' http://127.0.0.1/)" = 502 ] || fail "stopped app does not answer 502"
xi runuser -u nodeapp -- sh -c 'cat >/home/nodeapp/htdocs/server.js' <<'JS'
const http = require("http");
http.createServer((req, res) => {
  console.log("request " + req.url);
  res.end("hello from node " + process.getuid() + " " + process.env.NODE_ENV + "\n");
}).listen(Number(process.env.PORT), process.env.HOST);
JS
[ "$(api PUT /api/v1/sites/nodeapp/node "{\"version\":\"$NODE_MAJOR\",\"startKind\":\"script\",\"start\":\"server.js\"}")" = 200 ] ||
  fail "set start command: $(x cat /tmp/api.out)"
[ "$(api PUT /api/v1/sites/nodeapp/node "{\"version\":\"$NODE_MAJOR\",\"startKind\":\"npm\",\"start\":\"start && id\"}")" = 422 ] ||
  fail "shell text in the start command: $(x cat /tmp/api.out)"
uid=$(x id -u nodeapp)
body=""
for _ in $(seq 1 30); do
  body=$(x curl -fsS -H 'Host: nodeapp.example.com' http://127.0.0.1/ 2>/dev/null || true)
  [ -n "$body" ] && break
  sleep 1
done
[ "$body" = "hello from node $uid production" ] || fail "node app answer: '$body' $(x journalctl -u hostashi-node@nodeapp.service -n 20 --no-pager; x tail -n 20 /var/log/hostashi/app/nodeapp/app.log)"
x systemctl is-enabled --quiet hostashi-node@nodeapp.service || fail "app unit not enabled"
[ "$(x systemctl show -p User --value hostashi-node@nodeapp.service)" = nodeapp ] || fail "app unit user"
[ "$(x systemctl show -p ControlGroup --value hostashi-node@nodeapp.service)" = "$(x systemctl show -p ControlGroup --value hostashi-site-nodeapp.slice)/hostashi-node@nodeapp.service" ] ||
  fail "app runs outside the site's slice: $(x systemctl show -p ControlGroup --value hostashi-node@nodeapp.service)"
# The app sees its own home only.
# shellcheck disable=SC2016 # expanded inside the container
homes=$(x sh -c 'nsenter -t "$(systemctl show -p MainPID --value hostashi-node@nodeapp.service)" -m ls -A /home')
[ "$homes" = nodeapp ] || fail "the app sees other homes: $homes"
expect_mode /var/log/hostashi/app/nodeapp "700 root:root"
x grep -q 'request /' /var/log/hostashi/app/nodeapp/app.log || fail "app log: $(x cat /var/log/hostashi/app/nodeapp/app.log)"
[ "$(api GET '/api/v1/sites/nodeapp/logs/app?lines=10')" = 200 ] || fail "app log over the API: $(x cat /tmp/api.out)"
x grep -q 'request /' /tmp/api.out || fail "app log over the API lacks the request: $(x cat /tmp/api.out)"
[ "$(api GET /api/v1/sites/nodeapp/app)" = 200 ] || fail "app status: $(x cat /tmp/api.out)"
x grep -q '"state":"active"' /tmp/api.out || fail "app not active: $(x cat /tmp/api.out)"
# Stop lasts: the unit is disabled and nginx answers 502.
[ "$(api POST /api/v1/sites/nodeapp/app/stop)" = 200 ] || fail "stop app: $(x cat /tmp/api.out)"
x systemctl is-active --quiet hostashi-node@nodeapp.service && fail "app still runs after stop"
x systemctl is-enabled --quiet hostashi-node@nodeapp.service && fail "stopped app stays enabled"
[ "$(x curl -s -o /dev/null -w '%{http_code}' -H 'Host: nodeapp.example.com' http://127.0.0.1/)" = 502 ] || fail "stopped app does not answer 502"
[ "$(api POST /api/v1/sites/nodeapp/app/start)" = 200 ] || fail "start app: $(x cat /tmp/api.out)"
x systemctl is-active --quiet hostashi-node@nodeapp.service || fail "app not running after start"
# A crash restarts it.
x systemctl kill -s KILL hostashi-node@nodeapp.service
for _ in $(seq 1 20); do x systemctl is-active --quiet hostashi-node@nodeapp.service && break; sleep 1; done
x systemctl is-active --quiet hostashi-node@nodeapp.service || fail "app not restarted after a crash"
# Environment variables reach the app literally, from a root-only file;
# the unit's properties, which every user can read, do not show them.
# shellcheck disable=SC2016 # literal $HOME and backticks the app must get as they are
env_body='{"variables":[{"name":"API_KEY","value":"s3cr3t $HOME `id` \"q\" \\ 100%"},{"name":"NODE_ENV","value":"staging"}]}'
[ "$(api PUT /api/v1/sites/nodeapp/app/env "$env_body")" = 200 ] || fail "set app environment: $(x cat /tmp/api.out)"
[ "$(api PUT /api/v1/sites/nodeapp/app/env '{"variables":[{"name":"PORT","value":"80"}]}')" = 422 ] || fail "reserved variable: $(x cat /tmp/api.out)"
env_file=/etc/systemd/system/hostashi-node@nodeapp.service.d/hostashi-app.env
expect_mode "$env_file" "600 root:root"
body=""
for _ in $(seq 1 30); do
  body=$(x curl -fsS -H 'Host: nodeapp.example.com' http://127.0.0.1/ 2>/dev/null || true)
  [ "$body" = "hello from node $uid staging" ] && break
  sleep 1
done
[ "$body" = "hello from node $uid staging" ] || fail "NODE_ENV from the environment: '$body'"
# shellcheck disable=SC2016 # expanded inside the container
got=$(x sh -c 'tr "\0" "\n" </proc/"$(systemctl show -p MainPID --value hostashi-node@nodeapp.service)"/environ | grep "^API_KEY="')
# shellcheck disable=SC2016 # the literal value
[ "$got" = 'API_KEY=s3cr3t $HOME `id` "q" \ 100%' ] || fail "API_KEY in the app: '$got'"
x systemctl show hostashi-node@nodeapp.service | grep s3cr3t >/dev/null && fail "variable value in the unit's properties"
x grep -rq s3cr3t /var/lib/hostashi /etc/systemd/system/hostashi-node@nodeapp.service.d/60-hostashi-app.conf && fail "variable value stored in the clear"
[ "$(api GET /api/v1/sites/nodeapp/app/env)" = 200 ] || fail "app environment names: $(x cat /tmp/api.out)"
x grep -q '"names":\["API_KEY","NODE_ENV"\]' /tmp/api.out || fail "app environment names: $(x cat /tmp/api.out)"
[ "$(api DELETE /api/v1/sites/nodeapp)" = 204 ] || fail "delete node site: $(x cat /tmp/api.out)"
x test ! -e /etc/systemd/system/hostashi-node@nodeapp.service.d || fail "app drop-ins left after delete"
x systemctl is-active --quiet hostashi-node@nodeapp.service && fail "app runs after delete"

step "an app site runs its own program with its arguments, no shell (ADR-0054 addendum 2)"
# The program is a script with a #! line to Node.js: any executable will
# do, and the test server needs no compiler.
# shellcheck disable=SC2016 # a literal $HOME the app must get as it is
args='["--name","a b","$HOME","100%",";","say \"hi\"","back\\slash"]'
[ "$(api POST /api/v1/sites '{"name":"progapp","domains":["progapp.example.com"],"type":"app","app":{"program":"/bin/sh"}}')" = 422 ] ||
  fail "absolute program: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites '{"name":"progapp","domains":["progapp.example.com"],"type":"app","app":{"program":"bin/x","args":["a\nExecStartPre=/bin/sh"]}}')" = 422 ] ||
  fail "newline in an argument: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites "{\"name\":\"progapp\",\"domains\":[\"progapp.example.com\"],\"type\":\"app\",\"app\":{\"program\":\"bin/server\",\"args\":$args}}")" = 201 ] ||
  fail "create app site: $(x cat /tmp/api.out)"
# The program is not there yet: set up, not started, and the state says why.
x systemctl is-active --quiet hostashi-app@progapp.service && fail "app runs without its program"
[ "$(api GET /api/v1/sites/progapp/app)" = 200 ] || fail "app status: $(x cat /tmp/api.out)"
x grep -q '"problem":"the program file bin/server does not exist' /tmp/api.out || fail "no problem for a missing program: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/progapp/app/start)" = 409 ] || fail "start without the program: $(x cat /tmp/api.out)"
x runuser -u progapp -- mkdir -p /home/progapp/bin
xi runuser -u progapp -- sh -c 'cat >/home/progapp/bin/server' <<JS
#!/opt/hostashi/node/$NODE_MAJOR/bin/node
const http = require("http");
http.createServer((req, res) => {
  console.log("request " + req.url);
  res.end(JSON.stringify({uid: process.getuid(), args: process.argv.slice(2), env: process.env.NODE_ENV || ""}) + "\n");
}).listen(Number(process.env.PORT), process.env.HOST);
JS
[ "$(api POST /api/v1/sites/progapp/app/start)" = 409 ] || fail "start of a program without its execute bit: $(x cat /tmp/api.out)"
x grep -q 'not executable' /tmp/api.out || fail "execute bit message: $(x cat /tmp/api.out)"
x chmod 0755 /home/progapp/bin/server
x chown root:root /home/progapp/bin/server
[ "$(api POST /api/v1/sites/progapp/app/start)" = 409 ] || fail "start of a program of root: $(x cat /tmp/api.out)"
x chown progapp:progapp /home/progapp/bin/server
[ "$(api POST /api/v1/sites/progapp/app/start)" = 200 ] || fail "start app: $(x cat /tmp/api.out)"
uid=$(x id -u progapp)
body=""
for _ in $(seq 1 30); do
  body=$(x curl -fsS -H 'Host: progapp.example.com' http://127.0.0.1/ 2>/dev/null || true)
  [ -n "$body" ] && break
  sleep 1
done
[ "$body" = "{\"uid\":$uid,\"args\":$args,\"env\":\"\"}" ] ||
  fail "app answer: '$body' $(x journalctl -u hostashi-app@progapp.service -n 20 --no-pager; x tail -n 20 /var/log/hostashi/app/progapp/app.log)"
x systemctl is-enabled --quiet hostashi-app@progapp.service || fail "app unit not enabled"
[ "$(x systemctl show -p User --value hostashi-app@progapp.service)" = progapp ] || fail "app unit user"
[ "$(x systemctl show -p ControlGroup --value hostashi-app@progapp.service)" = "$(x systemctl show -p ControlGroup --value hostashi-site-progapp.slice)/hostashi-app@progapp.service" ] ||
  fail "app runs outside the site's slice"
x test ! -e /etc/systemd/system/hostashi-node@progapp.service.d || fail "a Node.js unit for an app site"
x grep -q 'request /' /var/log/hostashi/app/progapp/app.log || fail "app log: $(x cat /var/log/hostashi/app/progapp/app.log)"
[ "$(api PUT /api/v1/sites/progapp/app '{"workdir":"htdocs","program":"bin/server","args":["--two"]}')" = 200 ] || fail "set arguments: $(x cat /tmp/api.out)"
for _ in $(seq 1 30); do
  body=$(x curl -fsS -H 'Host: progapp.example.com' http://127.0.0.1/ 2>/dev/null || true)
  [ "$body" = "{\"uid\":$uid,\"args\":[\"--two\"],\"env\":\"\"}" ] && break
  sleep 1
done
[ "$body" = "{\"uid\":$uid,\"args\":[\"--two\"],\"env\":\"\"}" ] || fail "app after new arguments: '$body'"
[ "$(api PUT /api/v1/sites/progapp/node "{\"version\":\"$NODE_MAJOR\"}")" = 409 ] || fail "Node.js settings on an app site: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/progapp/app/stop)" = 200 ] || fail "stop app: $(x cat /tmp/api.out)"
x systemctl is-active --quiet hostashi-app@progapp.service && fail "app still runs after stop"

step "a site changes its type, the account and its files stay (ADR-0054 addendum 3)"
x runuser -u progapp -- sh -c 'echo static-page >/home/progapp/htdocs/index.html'
[ "$(api POST /api/v1/sites/progapp/type '{"type":"static"}')" = 200 ] || fail "to static: $(x cat /tmp/api.out)"
x test ! -e /etc/systemd/system/hostashi-app@progapp.service.d || fail "app drop-ins left after the change to static"
[ "$(x curl -fsS -H 'Host: progapp.example.com' http://127.0.0.1/)" = static-page ] || fail "static answer after the change"
[ "$(api POST /api/v1/sites/progapp/type '{"type":"redirect","redirect":{"target":"https://example.org/moved","status":302}}')" = 200 ] ||
  fail "to redirect: $(x cat /tmp/api.out)"
x grep -q '"account":true' /tmp/api.out || fail "redirect lost the account: $(x cat /tmp/api.out)"
loc=$(x curl -sS -o /dev/null -w '%{http_code} %{redirect_url}' -H 'Host: progapp.example.com' http://127.0.0.1/a)
[ "$loc" = "302 https://example.org/moved" ] || fail "redirect after the change: $loc"
x id progapp >/dev/null || fail "account gone with the change to redirect"
x test -x /home/progapp/bin/server || fail "files gone with the change to redirect"
[ "$(api POST /api/v1/sites/progapp/type '{"type":"app","app":{"program":"bin/server","args":["--back"]}}')" = 200 ] ||
  fail "back to app: $(x cat /tmp/api.out)"
for _ in $(seq 1 30); do
  body=$(x curl -fsS -H 'Host: progapp.example.com' http://127.0.0.1/ 2>/dev/null || true)
  [ "$body" = "{\"uid\":$uid,\"args\":[\"--back\"],\"env\":\"\"}" ] && break
  sleep 1
done
[ "$body" = "{\"uid\":$uid,\"args\":[\"--back\"],\"env\":\"\"}" ] || fail "app after the change back: '$body'"
# A redirect that kept its account can drop it; the redirect stays.
[ "$(api POST /api/v1/sites/progapp/type '{"type":"redirect","redirect":{"target":"https://example.org/moved","status":302}}')" = 200 ] ||
  fail "to redirect again: $(x cat /tmp/api.out)"
[ "$(api DELETE /api/v1/sites/progapp/account)" = 200 ] || fail "remove account: $(x cat /tmp/api.out)"
x grep -q '"account":false' /tmp/api.out || fail "account still listed: $(x cat /tmp/api.out)"
x id progapp >/dev/null 2>&1 && fail "Linux user left after removing the account"
x test ! -e /home/progapp || fail "home left after removing the account"
loc=$(x curl -sS -o /dev/null -w '%{http_code} %{redirect_url}' -H 'Host: progapp.example.com' http://127.0.0.1/a)
[ "$loc" = "302 https://example.org/moved" ] || fail "redirect after removing the account: $loc"
[ "$(api DELETE /api/v1/sites/progapp)" = 204 ] || fail "delete app site: $(x cat /tmp/api.out)"
x test ! -e /etc/systemd/system/hostashi-app@progapp.service.d || fail "app drop-ins left after delete"
# A line no app runs on can be removed; one in use cannot.
[ "$(api POST /api/v1/sites "{\"name\":\"nodekeep\",\"domains\":[\"nodekeep.example.com\"],\"type\":\"node\",\"node\":{\"version\":\"$NODE_MAJOR\"}}")" = 201 ] ||
  fail "create second node site: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/node/remove "{\"major\":\"$NODE_MAJOR\"}")" = 409 ] || fail "removed Node.js $NODE_MAJOR with a site on it: $(x cat /tmp/api.out)"
x test -x "/opt/hostashi/node/$NODE_MAJOR/bin/node" || fail "Node.js $NODE_MAJOR gone after a refused removal"
[ "$(api DELETE /api/v1/sites/nodekeep)" = 204 ] || fail "delete second node site: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/node/remove "{\"major\":\"$NODE_MAJOR\"}")" = 200 ] || fail "remove Node.js $NODE_MAJOR: $(x cat /tmp/api.out)"
x grep -q '"installed":\[\]' /tmp/api.out || fail "Node.js still listed after removal: $(x cat /tmp/api.out)"
x test ! -e "/opt/hostashi/node/$NODE_MAJOR" || fail "Node.js $NODE_MAJOR left after removal"
x test ! -e "/opt/hostashi/node/.old-$NODE_MAJOR" || fail "removed tree of Node.js $NODE_MAJOR left"
[ "$(api POST /api/v1/node/remove "{\"major\":\"$NODE_MAJOR\"}")" = 409 ] || fail "second removal of Node.js $NODE_MAJOR: $(x cat /tmp/api.out)"

# The web database tool against external servers in containers. The tool
# shares the panel's certificate; this half runs without Pebble, so the
# panel gets an own (self-signed) one, and the curl helper is set up again.
tlsdir=$(mktemp -d)
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 2 -subj /CN=other.example.com \
  -addext subjectAltName=DNS:other.example.com -addext basicConstraints=critical,CA:FALSE -addext extendedKeyUsage=serverAuth -keyout "$tlsdir/key.pem" -out "$tlsdir/cert.pem" 2>/dev/null
[ "$(api PUT /api/v1/panel/tls/certificate "{\"certificate\":$(jq -Rs . <"$tlsdir/cert.pem"),\"key\":$(jq -Rs . <"$tlsdir/key.pem"),\"allowUntrusted\":true}")" = 200 ] ||
  fail "own panel certificate: $(x cat /tmp/api.out)"
rm -rf "$tlsdir"
p8444() { x curl -sSk --resolve other.example.com:8444:127.0.0.1 -c /tmp/tool.jar -b /tmp/tool.jar "$@"; }
for _ in $(seq 1 30); do
  [ "$(api GET /api/v1/dbtool)" = 200 ] && x grep -q '"available":true' /tmp/api.out && break
  sleep 2
done
x grep -q '"available":true' /tmp/api.out || fail "database tool not available: $(x cat /tmp/api.out)"

step "a database on an external PostgreSQL server in the web database tool (ADR-0051)"
# A PostgreSQL container in the test container's network stands in for the
# external server, with TLS from a test CA: Adminer's pgsql driver must
# check the certificate and the address (verify-full) against the
# server's own CA.
pgname="$NAME-pg"
pgcerts=$(mktemp -d)
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 -subj /CN=test-pg-ca \
  -keyout "$pgcerts/ca.key" -out "$pgcerts/ca.pem" 2>/dev/null
openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=$ext_ip" \
  -keyout "$pgcerts/server.key" -out "$pgcerts/server.csr" 2>/dev/null
openssl x509 -req -in "$pgcerts/server.csr" -CA "$pgcerts/ca.pem" -CAkey "$pgcerts/ca.key" -CAcreateserial -days 1 \
  -extfile <(printf 'subjectAltName=IP:%s' "$ext_ip") -out "$pgcerts/server.pem" 2>/dev/null
chmod 0644 "$pgcerts"/*
"$(dirname "$0")/docker-pull.sh" "postgres:$PG_NEWEST"
# shellcheck disable=SC2016 # expanded by the container's shell
docker run -d --name "$pgname" --network "container:$NAME" -v "$pgcerts:/certs:ro" \
  -e POSTGRES_PASSWORD=Pg-super-pw-1234 -e POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256 --entrypoint sh "postgres:$PG_NEWEST" -c '
    install -m 0600 -o postgres /certs/server.key /certs/server.pem /tmp/ &&
    exec docker-entrypoint.sh postgres -c listen_addresses="$0" -c port=55433 -c ssl=on \
      -c ssl_cert_file=/tmp/server.pem -c ssl_key_file=/tmp/server.key' "$ext_ip" >/dev/null || fail "PostgreSQL container did not start"
pgsu() { docker exec "$pgname" psql -U postgres -p 55433 -v ON_ERROR_STOP=1 -qAt "$@"; }
for _ in $(seq 1 60); do docker exec "$pgname" pg_isready -q -h "$ext_ip" -p 55433 2>/dev/null && break; sleep 1; done
pgsu -c "CREATE ROLE pgadmin LOGIN CREATEDB CREATEROLE PASSWORD 'Pg-admin-pw-1234'" || fail "PostgreSQL admin role"
# Over the network only with TLS, so a login proves the tool used it.
# shellcheck disable=SC2016 # expanded by the container's shell
docker exec "$pgname" sh -c 'sed -i "s/^host all all all /hostssl all all all /" "$PGDATA/pg_hba.conf"' || fail "pg_hba.conf"
[ "$(pgsu -c "SELECT pg_reload_conf()")" = t ] || fail "PostgreSQL reload"
[ "$(pgsu -c "SELECT count(*) FROM pg_hba_file_rules WHERE type = 'hostssl' AND address = 'all'")" = 1 ] ||
  fail "no hostssl rule: $(pgsu -c "SELECT type, address FROM pg_hba_file_rules")"
ca=$(jq -Rs . <"$pgcerts/ca.pem")
[ "$(api POST /api/v1/db-servers "{\"engine\":\"postgresql\",\"name\":\"extpg\",\"host\":\"$ext_ip\",\"port\":55433,\"adminUser\":\"pgadmin\",\"adminPassword\":\"Pg-admin-pw-1234\",\"tlsMode\":\"verify-ca\",\"caCertificate\":$ca}")" = 201 ] ||
  fail "add PostgreSQL server: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites '{"name":"toolpg","domains":["toolpg.example.com"]}')" = 201 ] || fail "create site: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/toolpg/databases '{"name":"toolpg_db","server":"extpg"}')" = 201 ] || fail "create PostgreSQL database: $(x cat /tmp/api.out)"
pgsu -d toolpg_db -c "SET ROLE $(pgsu -c "SELECT datdba::regrole FROM pg_database WHERE datname = 'toolpg_db'"); CREATE TABLE posts (title text); INSERT INTO posts VALUES ('hello from pg')" ||
  fail "PostgreSQL test table"
[ "$(api POST /api/v1/databases/toolpg_db/tool '{"minutes":30}')" = 201 ] || fail "open tool on PostgreSQL: $(x cat /tmp/api.out)"
url=$(x sed -n 's/.*"url":"\([^"]*\)".*/\1/p' /tmp/api.out)
user=$(pgsu -c "SELECT rolname FROM pg_roles WHERE rolname LIKE 'hostashi\_tool\_%'")
[ -n "$user" ] || fail "no temporary role on the PostgreSQL server"
[ "$(pgsu -c "SELECT rolconnlimit FROM pg_roles WHERE rolname = '$user'")" = 2 ] || fail "temporary role without connection limit"
[ -n "$(x find /etc/hostashi-adminer/servers -name 'ca-*.pem' -perm 0644)" ] || fail "the server's CA is not readable by the tool: $(x ls -l /etc/hostashi-adminer/servers/)"
x rm -f /tmp/tool.jar
page=$(p8444 -L "$url") || fail "tool did not answer"
if ! grep -q 'Tables and views' <<<"$page"; then
  grep -o "class='error'>[^<]*" <<<"$page" || true
  docker logs --tail 30 "$pgname" 2>&1 || true
  x journalctl -u hostashi-adminer.service --no-pager -n 30 || true
  pgca=$(x find /etc/hostashi-adminer/servers -name 'ca-*.pem' -print -quit)
  pgconn="host=$ext_ip port=55433 dbname=toolpg_db user=pgadmin sslmode=verify-full sslrootcert=$pgca gssencmode=disable"
  x env PGPASSWORD=Pg-admin-pw-1234 "/usr/lib/postgresql/$PG_NEWEST/bin/psql" "$pgconn" -c 'SELECT 1' || true
  x runuser -u hostashi-adminer -- env PGPASSWORD=Pg-admin-pw-1234 "/usr/lib/postgresql/$PG_NEWEST/bin/psql" "$pgconn" -c 'SELECT 1' || true
  x php -r 'var_dump(function_exists("pg_connect"));' || true
  x systemd-run --wait --pipe -q -p User=hostashi-adminer -p ProtectSystem=strict -p ProtectHome=yes -p PrivateDevices=yes \
    -p SystemCallFilter=@system-service -p UMask=0077 -E PGPASSWORD=Pg-admin-pw-1234 \
    "/usr/lib/postgresql/$PG_NEWEST/bin/psql" "$pgconn" -c 'SELECT 1' || true
  fail "tool did not log in to PostgreSQL"
fi
grep -q 'pgsql=&amp;username=' <<<"$page" || fail "the tool does not run the pgsql driver"
page=$(p8444 "https://other.example.com:8444/?pgsql=&username=$user&db=toolpg_db&ns=public&select=posts") || fail "tool did not answer"
grep -q 'hello from pg' <<<"$page" || fail "the tool does not show the table's rows"
# Only the session's driver, user and database: another driver's
# parameter (SQLite opens files) is sent back to the session's address.
for q in "sqlite=&username=$user&db=/etc/passwd" "server=&username=$user&db=toolpg_db" "pgsql=&ext=pdo&username=$user&db=toolpg_db" "pgsql=&username=$user&db=postgres"; do
  loc=$(p8444 -o /dev/null -w '%{http_code} %{redirect_url}' "https://other.example.com:8444/?$q")
  [ "$loc" = "303 https://other.example.com:8444/?pgsql=&username=$user&db=toolpg_db" ] || fail "tool with ?$q: '$loc'"
done
# Ending the session drops the role on the server.
[ "$(api DELETE "/api/v1/databases/toolpg_db/tool/sessions/$user")" = 204 ] || fail "end PostgreSQL tool session: $(x cat /tmp/api.out)"
[ -z "$(pgsu -c "SELECT rolname FROM pg_roles WHERE rolname = '$user'")" ] || fail "ended session kept its role"
[ "$(p8444 -o /dev/null -w '%{http_code}' "https://other.example.com:8444/?pgsql=&username=$user&db=toolpg_db")" = 403 ] || fail "the tool kept an ended PostgreSQL session"
[ "$(api DELETE /api/v1/sites/toolpg)" = 204 ] || fail "delete site: $(x cat /tmp/api.out)"
[ "$(api DELETE /api/v1/db-servers/extpg)" = 204 ] || fail "remove PostgreSQL server: $(x cat /tmp/api.out)"
docker rm -f "$pgname" >/dev/null
rm -rf "$pgcerts"

step "a database on an external MySQL 8 server with its own CA in the web database tool (ADR-0041)"
# A MySQL 8.4 container in the test container's network stands in for the external
# server. It takes only TLS connections (require_secure_transport), with a
# certificate from a test CA for a name, not an address: a login proves
# that Adminer (PHP's mysqli) checked the chain and the name against the
# server's own CA, reaching the server through the tool's hosts file.
myname="$NAME-mysql"
mycerts=$(mktemp -d)
# MySQL in the container runs as its own user and reads the files itself.
chmod 0755 "$mycerts"
for c in ca other-ca; do
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 -subj "/CN=test-mysql-$c" \
    -keyout "$mycerts/$c.key" -out "$mycerts/$c.pem" 2>/dev/null
done
mycert() { # NAME: the server's certificate for NAME, from the test CA
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=$1" \
    -keyout "$mycerts/server.key" -out "$mycerts/server.csr" 2>/dev/null
  openssl x509 -req -in "$mycerts/server.csr" -CA "$mycerts/ca.pem" -CAkey "$mycerts/ca.key" -CAcreateserial -days 1 \
    -extfile <(printf 'subjectAltName=DNS:%s' "$1") -out "$mycerts/server.pem" 2>/dev/null
  chmod 0644 "$mycerts"/*
}
mycert mysql8.test
"$(dirname "$0")/docker-pull.sh" mysql:8.4
docker run -d --name "$myname" --network "container:$NAME" -v "$mycerts:/certs:ro" -e MYSQL_ROOT_PASSWORD=My-root-pw-1234 mysql:8.4 \
  --bind-address="$ext_ip" --port=33306 --mysqlx=OFF --require-secure-transport=ON \
  --ssl-ca=/certs/ca.pem --ssl-cert=/certs/server.pem --ssl-key=/certs/server.key >/dev/null || fail "MySQL container did not start"
mysu() { docker exec "$myname" mysql -h"$ext_ip" -P33306 -uroot -pMy-root-pw-1234 --ssl-mode=REQUIRED -N -B "$@" 2>/dev/null; }
# The image first runs a temporary server on the socket only, then restarts.
for _ in $(seq 1 120); do mysu -e 'SELECT 1' >/dev/null && break; sleep 1; done
[ "$(mysu -e "SELECT @@require_secure_transport, VERSION() LIKE '8.%'")" = "$(printf '1\t1')" ] ||
  fail "MySQL 8 without require_secure_transport: $(docker logs --tail 20 "$myname" 2>&1)"
mysu -e "CREATE USER 'myadmin'@'%' IDENTIFIED BY 'My-admin-pw-1234'; GRANT ALL ON *.* TO 'myadmin'@'%' WITH GRANT OPTION" || fail "MySQL admin user"
# The server's name resolves for the panel; the agent hands it to the
# tool's pool in its own hosts file.
x sh -c "echo '$ext_ip mysql8.test' >>/etc/hosts"
ca=$(jq -Rs . <"$mycerts/ca.pem")
[ "$(api POST /api/v1/db-servers "{\"name\":\"extmy\",\"host\":\"mysql8.test\",\"port\":33306,\"adminUser\":\"myadmin\",\"adminPassword\":\"My-admin-pw-1234\",\"tlsMode\":\"verify-ca\",\"caCertificate\":$ca}")" = 201 ] ||
  fail "add MySQL server: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites '{"name":"toolmy","domains":["toolmy.example.com"]}')" = 201 ] || fail "create site: $(x cat /tmp/api.out)"
[ "$(api POST /api/v1/sites/toolmy/databases '{"name":"toolmy_db","server":"extmy"}')" = 201 ] || fail "create MySQL database: $(x cat /tmp/api.out)"
mysu toolmy_db -e "CREATE TABLE posts (title text); INSERT INTO posts VALUES ('hello from mysql')" || fail "MySQL test table"
# mytool opens a session and sets url and user; myend ends it, which drops
# the user on the server.
mytool() {
  [ "$(api POST /api/v1/databases/toolmy_db/tool '{"minutes":30}')" = 201 ] || fail "open tool on MySQL: $(x cat /tmp/api.out)"
  url=$(x sed -n 's/.*"url":"\([^"]*\)".*/\1/p' /tmp/api.out)
  user=$(mysu -e "SELECT User FROM mysql.user WHERE User LIKE 'hostashi\\_tool\\_%'")
  [ -n "$user" ] && [ "$(wc -l <<<"$user")" = 1 ] || fail "temporary users on the MySQL server: '$user'"
  x rm -f /tmp/tool.jar
}
myend() {
  [ "$(api DELETE "/api/v1/databases/toolmy_db/tool/sessions/$user")" = 204 ] || fail "end MySQL tool session: $(x cat /tmp/api.out)"
  [ -z "$(mysu -e "SELECT User FROM mysql.user WHERE User = '$user'")" ] || fail "ended session kept its user"
}
mytool
x grep -qx "IPAddressAllow=$ext_ip" /etc/systemd/system/hostashi-adminer.service.d/servers.conf || fail "tool drop-in without the MySQL server"
x grep -q "mysql8\.test" /etc/hostashi-adminer/servers/hosts || fail "tool hosts file: $(x cat /etc/hostashi-adminer/servers/hosts)"
myca=$(x find /etc/hostashi-adminer/servers -name 'ca-*.pem')
[ -n "$myca" ] && [ "$(wc -l <<<"$myca")" = 1 ] || fail "the tool's CA files: '$myca'"
page=$(p8444 -L "$url") || fail "tool did not answer"
if ! grep -q 'Tables and views' <<<"$page"; then
  grep -o "class='error'>[^<]*" <<<"$page" || true
  x journalctl -u hostashi-adminer.service --no-pager -n 30 || true
  fail "tool did not log in to MySQL with its own CA"
fi
page=$(p8444 "https://other.example.com:8444/?username=$user&db=toolmy_db&select=posts") || fail "tool did not answer"
grep -q 'hello from mysql' <<<"$page" || fail "the tool does not show the table's rows: $(head -c 400 <<<"$page")"
# The server is always the ticket's: one in the address is sent back.
loc=$(p8444 -o /dev/null -w '%{http_code} %{redirect_url}' "https://other.example.com:8444/?server=127.0.0.1&username=$user&db=toolmy_db")
[ "$loc" = "303 https://other.example.com:8444/?username=$user&db=toolmy_db" ] || fail "tool with another server: '$loc'"
myend
# A CA that did not sign the server's certificate: Adminer refuses the
# server. The test swaps the CA the agent wrote, after the ticket.
mytool
xi sh -c "cat >'$myca'" <"$mycerts/other-ca.pem"
page=$(p8444 -L "$url") || fail "tool did not answer"
if grep -q 'Tables and views' <<<"$page"; then fail "the tool logged in although the CA did not sign the server's certificate"; fi
grep -q "class='error'>[^<]*SSL" <<<"$page" || fail "no TLS error with the wrong CA: $(grep -o "class='error'>[^<]*" <<<"$page")"
xi sh -c "cat >'$myca'" <"$mycerts/ca.pem"
myend
# A certificate from the right CA for another name: refused as well. The
# panel checks the name too, so the server changes it after the ticket.
mytool
mycert wrong.test
mysu -e 'ALTER INSTANCE RELOAD TLS' || fail "MySQL TLS reload"
page=$(p8444 -L "$url") || fail "tool did not answer"
if grep -q 'Tables and views' <<<"$page"; then fail "the tool logged in although the certificate is for another name"; fi
grep -q "class='error'>[^<]*SSL" <<<"$page" || fail "no TLS error with the wrong name: $(grep -o "class='error'>[^<]*" <<<"$page")"
mycert mysql8.test
mysu -e 'ALTER INSTANCE RELOAD TLS' || fail "MySQL TLS reload"
myend
[ "$(api DELETE /api/v1/sites/toolmy)" = 204 ] || fail "delete site: $(x cat /tmp/api.out)"
[ "$(api DELETE /api/v1/db-servers/extmy)" = 204 ] || fail "remove MySQL server: $(x cat /tmp/api.out)"
docker rm -f "$myname" >/dev/null
rm -rf "$mycerts"
# /etc/hosts is a bind mount: rewritten in place, not replaced.
x sh -c 'grep -v " mysql8\.test$" /etc/hosts >/tmp/hosts && cat /tmp/hosts >/etc/hosts'

fi # runtimes

step "root gets an account back (ADR-0035)"
out=$(x /usr/bin/hostashi user recover kim) || fail "user recover: $out"
echo "$out"
inv=$(sed -n 's|^  https://[^/]*/#/invite/\([A-Za-z0-9_-]*\)$|\1|p' <<<"$out")
[ -n "$inv" ] || fail "no invitation link with the panel address"
# The command ran as the database's owner: nothing of the panel's is root's now.
owners=$(x sh -c 'stat -c %U /var/lib/hostashi/hostashi.db*' | sort -u)
[ "$owners" = hostashi ] || fail "database files owned by: $owners"
[ "$(api GET /api/v1/auth/me)" = 401 ] || fail "the old session still works: $(x cat /tmp/api.out)"
cookie=""
[ "$(api POST /api/v1/invitations/accept "{\"token\":\"$inv\",\"password\":\"$pw-new\"}")" = 200 ] || fail "accept: $(x cat /tmp/api.out)"
x grep -q '"secondFactorRequired":true' /tmp/api.out || fail "recovered admin without the second factor demand: $(x cat /tmp/api.out)"

echo "PASS: installer test on $IMG ($PART)"
