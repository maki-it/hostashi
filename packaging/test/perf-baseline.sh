#!/bin/bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Measures how Hostashi's resource use grows with the number of sites:
# installs Hostashi in a container with systemd as PID 1 (like
# container-test.sh), then adds PHP sites through the API in steps and, at
# each step, records memory (PSS) and idle CPU per component, the time to
# create a site, API latencies, and the time to restart the panel and the
# agent and to check and reload nginx.
#
#   perf-baseline.sh IMAGE BINARY [STEP...]   e.g. debian:trixie ./hostashi 25 50 100
#
# Default steps: 25 50 100 250 500 1000. The script stops at the first step
# it cannot reach and keeps the results so far.
#
# Environment:
#   OUT        results as CSV (default perf-baseline.csv); one row per step
#   SETTLE     seconds to wait after the last create before measuring
#              (default 60; PHP workers end after 10 s idle)
#   WINDOW     seconds over which idle CPU is measured (default 60)
#   KEEP=1     leaves the container running afterwards; the API token is
#              in /root/perf-token there
#   HOSTASHI_TEST_CA  as in container-test.sh, for a TLS-intercepting proxy
#
# Not a CI test: the full run takes about an hour and needs about 16 GB RAM
# for 1000 sites. Measures a container that shares the host kernel, so the
# numbers are the services' own use, not a whole server's (see
# docs/performance-baseline.md).
set -euo pipefail

IMG=$1
BINARY=$(realpath "$2")
shift 2
STEPS=("$@")
[ ${#STEPS[@]} -gt 0 ] || STEPS=(25 50 100 250 500 1000)
OUT=${OUT:-perf-baseline.csv}
SETTLE=${SETTLE:-60}
WINDOW=${WINDOW:-60}
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
NAME=hostashi-perf-$$
BASE=hostashi-perf-base-$$

cleanup() {
  [ -n "${KEEP:-}" ] && return
  docker rm -f "$NAME" "$NAME-prep" >/dev/null 2>&1 || true
  docker rmi -f "$BASE" >/dev/null 2>&1 || true
}
trap cleanup EXIT

step() { echo "=== $(date +%T) $*" >&2; }
fail() { echo "FAIL: $*" >&2; exit 1; }
x() { docker exec "$NAME" "$@"; }
xi() { docker exec -i "$NAME" "$@"; }

step "prepare $IMG with systemd"
docker run -d --name "$NAME-prep" --network host "$IMG" sleep infinity >/dev/null
if [ -n "${HOSTASHI_TEST_CA:-}" ]; then
  docker exec "$NAME-prep" mkdir -p /etc/ssl/certs
  docker cp "$HOSTASHI_TEST_CA" "$NAME-prep:/etc/ssl/certs/ca-certificates.crt"
  docker exec -e HTTPS_PROXY="${HTTPS_PROXY:-}" "$NAME-prep" bash -c '
    printf "Acquire::https::Proxy \"%s\";\nAcquire::https::CAInfo \"/etc/ssl/certs/ca-certificates.crt\";\n" "$HTTPS_PROXY" >/etc/apt/apt.conf.d/99test-proxy
    sed -i "s#http://#https://#g" /etc/apt/sources.list.d/*.sources'
fi
docker exec "$NAME-prep" bash -c 'apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq systemd systemd-sysv adduser curl e2fsprogs >/dev/null'
docker commit "$NAME-prep" "$BASE" >/dev/null
docker rm -f "$NAME-prep" >/dev/null

if [ "$(stat -fc %T /sys/fs/cgroup)" = cgroup2fs ]; then
  cg=(--cgroupns=private)
else
  cg=(--cgroupns=host -v /sys/fs/cgroup:/sys/fs/cgroup:rw)
fi
docker run -d --name "$NAME" --privileged --network host "${cg[@]}" \
  --tmpfs /run --tmpfs /run/lock "$BASE" /lib/systemd/systemd >/dev/null
for _ in $(seq 1 60); do
  case "$(x systemctl is-system-running 2>/dev/null || true)" in running | degraded) break;; esac
  sleep 2
done
x mount --make-rshared /
x mkdir -p /opt/hostashi
docker cp "$HERE/." "$NAME:/opt/hostashi/"
docker cp "$BINARY" "$NAME:/opt/hostashi/hostashi"
# Never ask the real Let's Encrypt for the panel name.
x mkdir -p /etc/systemd/system/hostashi.service.d
xi sh -c 'cat >/etc/systemd/system/hostashi.service.d/no-acme.conf' <<'UNIT'
[Service]
Environment=HOSTASHI_ACME_DIRECTORY=
UNIT

step "install"
x /opt/hostashi/install.sh apply --yes --binary /opt/hostashi/hostashi --no-firewall --panel-domain panel.example.com >/dev/null || {
  x tail -n 60 /var/log/hostashi-install.log >&2 || true
  fail "install failed"
}

step "admin, second factor and API token"
tok=$(x /usr/bin/hostashi setup-token -db /var/lib/hostashi/hostashi.db)
pw="perf-$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')"
cookie=""
bearer=""
# api METHOD PATH [BODY] prints the status code; the body is in /tmp/api.out (container).
api() {
  x curl -sS -o /tmp/api.out -w '%{http_code}' -X "$1" -H 'Content-Type: application/json' \
    ${cookie:+-H "Cookie: $cookie"} ${bearer:+-H "Authorization: Bearer $bearer"} \
    ${3:+--data "$3"} "http://127.0.0.1:8080$2"
}
totp() {
  python3 -c 'import base64,hashlib,hmac,struct,sys,time
s = sys.argv[1]
k = base64.b32decode(s + "=" * (-len(s) % 8))
h = hmac.new(k, struct.pack(">Q", int(time.time()) // 30), hashlib.sha1).digest()
o = h[-1] & 15
print("%06d" % ((struct.unpack(">I", h[o:o + 4])[0] & 0x7fffffff) % 1000000))' "$1"
}
[ "$(api POST /api/v1/setup "{\"token\":\"$tok\",\"username\":\"perf\",\"password\":\"$pw\"}")" = 201 ] || fail "setup: $(x cat /tmp/api.out)"
cookie=$(x curl -sS -o /dev/null -D - -H 'Content-Type: application/json' \
  --data "{\"username\":\"perf\",\"password\":\"$pw\"}" http://127.0.0.1:8080/api/v1/auth/login |
  tr -d '\r' | sed -n 's/^[Ss]et-[Cc]ookie: \(hostashi_session=[^;]*\).*/\1/p')
[ -n "$cookie" ] || fail "login gave no session cookie"
[ "$(api POST /api/v1/auth/totp/enroll)" = 200 ] || fail "TOTP enroll: $(x cat /tmp/api.out)"
secret=$(x cat /tmp/api.out | sed -n 's/.*"secret":"\([A-Z2-7]*\)".*/\1/p')
[ "$(api POST /api/v1/auth/totp/confirm "{\"code\":\"$(totp "$secret")\"}")" = 200 ] || fail "TOTP confirm: $(x cat /tmp/api.out)"
[ "$(api PUT /api/v1/settings/metrics '{"enabled":true}')" = 200 ] || fail "metrics on: $(x cat /tmp/api.out)"
[ "$(api GET /api/v1/scopes)" = 200 ] || fail "scopes: $(x cat /tmp/api.out)"
scopes=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.dumps([s["name"] for s in json.load(sys.stdin)["scopes"]]))')
[ "$(api POST /api/v1/tokens "{\"name\":\"perf\",\"scopes\":$scopes,\"expiresInDays\":2}")" = 201 ] || fail "token: $(x cat /tmp/api.out)"
bearer=$(x cat /tmp/api.out | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')
cookie=""
# For more requests in a container kept with KEEP=1.
printf '%s\n' "$bearer" | xi sh -c 'umask 077; cat >/root/perf-token'
[ "$(api GET /api/v1/php/versions)" = 200 ] || fail "php versions: $(x cat /tmp/api.out)"
ver=$(x cat /tmp/api.out | sed -n 's/.*"installed":\["\([0-9.]*\)".*/\1/p')
[ -n "$ver" ] || fail "no PHP version installed"

# The collector runs in the container. It groups every process by its
# systemd unit and prints "group pss_kib cpu_ticks" lines; cpu_ticks is
# utime+stime of the live processes (USER_HZ).
xi sh -c 'cat >/usr/local/sbin/perf-sample && chmod 755 /usr/local/sbin/perf-sample' <<'SAMPLE'
#!/bin/bash
for d in /proc/[0-9]*; do
  pid=${d#/proc/}
  [ "$pid" = "$$" ] && continue
  cg=$(sed -n 's/^\(0::\|[0-9]*:name=systemd:\)//p' "$d/cgroup" 2>/dev/null | head -n 1) || continue
  unit=${cg##*/}
  case "$unit" in
    hostashi.service) g=panel ;;
    hostashi-agent.service) g=agent ;;
    nginx.service) g=nginx ;;
    mariadb.service) g=mariadb ;;
    hostashi-php-*) g=php ;;
    *) g=other ;;
  esac
  pss=$(awk '/^Pss:/ {print $2; exit}' "$d/smaps_rollup" 2>/dev/null) || continue
  [ -n "$pss" ] || continue
  cpu=$(awk '{sub(/^.*\) /, ""); print $12 + $13}' "$d/stat" 2>/dev/null) || continue
  echo "$pid $g $pss $cpu"
done
SAMPLE

# lat PATH prints the median of 5 requests in milliseconds.
lat() {
  local i r t=()
  for i in 1 2 3 4 5; do
    r=$(x curl -sS -o /dev/null -w '%{http_code} %{time_total}' -H "Authorization: Bearer $bearer" "http://127.0.0.1:8080$1")
    [ "${r%% *}" = 200 ] || fail "GET $1: HTTP ${r%% *}"
    t+=("${r#* }")
  done
  printf '%s\n' "${t[@]}" | sort -n | sed -n 3p | awk '{printf "%.0f", $1 * 1000}'
}
# timed CMD... runs CMD in the container and prints its wall time in ms.
timed() {
  local s e
  s=$(date +%s%N)
  x "$@" >/dev/null 2>&1 || true
  e=$(date +%s%N)
  echo $(((e - s) / 1000000))
}
# ready waits until the panel answers and reaches the agent; prints ms.
ready_after() {
  local s e
  s=$(date +%s%N)
  x systemctl restart "$1"
  for _ in $(seq 1 600); do
    [ "$(x curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8080/api/v1/health)" = 200 ] && break
    sleep 0.2
  done
  e=$(date +%s%N)
  echo $(((e - s) / 1000000))
}

hdr="sites,create_ms_avg,create_ms_max,mem_panel_mib,mem_agent_mib,mem_nginx_mib,mem_mariadb_mib,mem_php_mib,mem_other_mib,mem_total_mib,cpu_panel_pct,cpu_agent_pct,cpu_nginx_pct,cpu_php_pct,cpu_other_pct,cpu_total_pct,lat_sites_ms,lat_dashboard_ms,lat_services_ms,lat_backups_ms,lat_usage_ms,lat_system_ms,lat_metrics_ms,nginx_test_ms,nginx_reload_ms,restart_agent_ms,restart_panel_ms,nginx_conf_kib,units"
echo "$hdr" >"$OUT"
hz=$(x getconf CLK_TCK)
have=0
for target in "${STEPS[@]}"; do
  step "grow to $target sites"
  sum=0 max=0 n=0
  while [ "$have" -lt "$target" ]; do
    i=$((have + 1))
    s=$(printf 's%04d' "$i")
    t0=$(date +%s%N)
    code=$(api POST /api/v1/sites "{\"name\":\"$s\",\"php\":\"$ver\",\"domains\":[\"$s.bench.example.com\"]}")
    ms=$((($(date +%s%N) - t0) / 1000000))
    if [ "$code" != 201 ]; then
      echo "site $i: HTTP $code: $(x cat /tmp/api.out)" >&2
      step "stopped at $have sites"
      exit 0
    fi
    x sh -c "printf '<?php echo \"ok\";\n' >/home/$s/htdocs/index.php"
    have=$i
    sum=$((sum + ms)) n=$((n + 1))
    [ "$ms" -gt "$max" ] && max=$ms
    [ $((i % 50)) -eq 0 ] && step "  $i sites, last create ${ms} ms"
  done
  avg=$((n > 0 ? sum / n : 0))

  step "  every site answers once (wakes a PHP worker)"
  for i in $(seq 1 "$have"); do
    s=$(printf 's%04d' "$i")
    [ "$(x curl -s -o /dev/null -w '%{http_code}' -H "Host: $s.bench.example.com" http://127.0.0.1/index.php)" = 200 ] ||
      echo "  $s did not answer 200" >&2
  done
  step "  settle ${SETTLE}s"
  sleep "$SETTLE"

  step "  idle sample over ${WINDOW}s"
  a=$(x /usr/local/sbin/perf-sample)
  sleep "$WINDOW"
  b=$(x /usr/local/sbin/perf-sample)
  # Memory from the second sample; CPU from processes alive in both.
  read -r mp ma mn mm mph mo mt cp ca cn cph co ct < <(
    awk -v hz="$hz" -v w="$WINDOW" '
      NR == FNR { cpu0[$1] = $4; next }
      { mem[$2] += $3; memt += $3; if ($1 in cpu0) { d = $4 - cpu0[$1]; cpu[$2] += d; cput += d } }
      END {
        split("panel agent nginx mariadb php other", gs, " ")
        for (i = 1; i <= 6; i++) printf "%.1f ", mem[gs[i]] / 1024
        printf "%.1f ", memt / 1024
        split("panel agent nginx php other", cs, " ")
        for (i = 1; i <= 5; i++) printf "%.2f ", cpu[cs[i]] * 100 / hz / w
        printf "%.2f\n", cput * 100 / hz / w
      }' <(echo "$a") <(echo "$b"))

  step "  API latencies"
  ls_=$(lat /api/v1/sites)
  ld=$(lat /api/v1/dashboard)
  lsv=$(lat /api/v1/services)
  lb=$(lat /api/v1/backups)
  lu=$(lat /api/v1/usage/sites)
  lsy=$(lat /api/v1/system)
  lm=$(lat /metrics)

  step "  nginx and restarts"
  nt=$(timed nginx -t)
  nr=$(timed systemctl reload nginx)
  ra=$(ready_after hostashi-agent.service)
  rp=$(ready_after hostashi.service)
  conf=$(x du -sk /var/lib/hostashi-agent/web/current/ | awk '{print $1}')
  units=$(x systemctl list-units --all --no-legend | wc -l)

  row="$have,$avg,$max,$mp,$ma,$mn,$mm,$mph,$mo,$mt,$cp,$ca,$cn,$cph,$co,$ct,$ls_,$ld,$lsv,$lb,$lu,$lsy,$lm,$nt,$nr,$ra,$rp,$conf,$units"
  echo "$row" >>"$OUT"
  step "  $row"
done
step "done: $OUT"
