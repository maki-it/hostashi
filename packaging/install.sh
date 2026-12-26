#!/bin/bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Hostashi installer: sets up the panel itself (account, directories, key,
# binary, systemd units) on a FRESH Debian 13 or Ubuntu 26.04 server.
# It follows the step model of spike S5: every step has a read-only check
# and an apply, apply runs only if the check fails, and the check must pass
# afterwards. Running it twice changes nothing.
#
#   install.sh [plan] [options]          read-only: preflight and the steps that would change
#   install.sh apply --yes [options]     apply
#   install.sh upgrade [--binary PATH]   apply again with the options of the last apply, installing
#                                        no packages (--no-apt); for the hostashi package (ADR-0050)
#
# Options:
#   --binary PATH        the hostashi binary to install (required for apply)
#   --panel-domain NAME  host name users open the panel at, e.g. panel.example.com (enables
#                        passkeys). nginx serves the panel there over HTTPS on the panel port with
#                        a Let's Encrypt certificate (ADR-0023, ADR-0042). Without it, the panel is
#                        reachable only through an SSH tunnel to --listen.
#   --panel-port PORT    HTTPS port of the panel, default 8443 (TCP and UDP must be open). 443
#                        shares the sites' port by host name and needs --panel-domain (ADR-0042)
#   --listen ADDR        panel listen address, default 127.0.0.1:8080 (loopback only: SSH tunnel)
#   --allow-untested     accept an OS release that is not on the supported list
#   --no-quota           do not enable disk quota (sites then get no disk limit)
#   --firewall-allow P   also open port P to the internet, as PORT/tcp or PORT/udp (repeatable)
#   --no-firewall        no Hostashi firewall (only behind a provider firewall); removes it if present
#   --no-db-tool         no web database tool (Adminer on port 8444, ADR-0038); removes it if present
#   --php-versions LIST  more PHP versions from sury.org next to the distribution's, comma-separated
#                        from 7.4, 8.1, 8.2, 8.3, 8.4, 8.5, 8.6 (7.4, 8.1 and 8.2 are legacy). Kept for later runs
#   --auto-update        also install new Hostashi versions from its apt repository automatically,
#                        with the daily security updates (ADR-0050); off by default. The panel
#                        switches it on and off later, so the option is not kept for later runs
#   --malware-scan       install ClamAV from the distribution for the malware scan (ADR-0064); the panel
#                        switches it on and off later, so the option is not kept for later runs
#   --no-apt             install no packages; a step that needs a missing one fails and names it.
#                        For runs from the hostashi package, whose dependencies are installed (ADR-0050)
#
# nginx comes from the distribution with its brotli modules (ADR-0020) and
# runs on the configuration the agent renders. PHP is the distribution's
# (ADR-0019); each site gets its own FPM master, so the package's own FPM
# service stays off. MariaDB is the distribution's (ADR-0024); the agent
# talks to it as root over its Unix socket. Disk quota per site needs ext4
# project quota on the root filesystem (ADR-0015); the quota step prepares it
# and asks for ONE reboot, it never reboots by itself. fail2ban from the
# distribution guards SSH and the panel logins (ADR-0021). Site users log in
# over SSH and SFTP with keys only (ADR-0032). An nftables firewall lets in
# only SSH, the web and the panel, and security updates are installed
# every day without a reboot (ADR-0033); with --auto-update also new
# Hostashi versions (ADR-0050). More PHP versions come from
# sury.org only with --php-versions, with the distribution's PHP pinned as
# the default (ADR-0019).
#
# The web database tool is Adminer, pinned by SHA-256 (packaging/adminer),
# in a PHP-FPM pool of its own under the system user hostashi-adminer;
# nginx serves it on port 8444 for the panel's host name (ADR-0038).
#
# Every successful apply saves its options (not --binary, --yes, --no-apt)
# to /etc/hostashi/install.options, one per line, which upgrade reads back.
# The file must be owned by root and writable by root only.
#
# Exit codes: 0 ok, 2 refused by preflight (server unchanged), 3 a step
# failed (re-running is safe), 64 usage.
#
# Test hooks (environment): HOSTASHI_OS_RELEASE (file), HOSTASHI_ARCH,
# HOSTASHI_ETC (directory instead of /etc for the quota step),
# HOSTASHI_STATE_DIR, HOSTASHI_BOOT_ID (file), HOSTASHI_DRACUT_MODULES
# (directory instead of /usr/lib/dracut/modules.d), HOSTASHI_LIB=1 (define the
# functions only, for packaging/test/quota-test.sh).

# The chk_*/do_* step functions are called by name from run_steps.
# shellcheck disable=SC2329
set -u
set -o pipefail
umask 077

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
UNIT_DIR=${HOSTASHI_UNIT_SRC:-$HERE/systemd}
STATE_DIR=${HOSTASHI_STATE_DIR:-/var/lib/hostashi-installer}
ACME_DIR=/var/lib/hostashi-acme
STATE_FILE=$STATE_DIR/state
LOG=/var/log/hostashi-install.log
OS_RELEASE=${HOSTASHI_OS_RELEASE:-/etc/os-release}
# The binary the units start: the one of the hostashi package (ADR-0050).
# Without the package, apply copies --binary here.
BIN=/usr/bin/hostashi
# Where installers before 1.0 put the binary; the oldbinary step removes it.
OLD_BIN=/usr/local/bin/hostashi
# The checksum of the binary that agent and panel were last restarted for:
# dpkg replaces BIN itself, so comparing --binary with BIN does not show a
# new version.
BIN_SUM=$STATE_DIR/binary.sha256
OPTIONS_FILE=${HOSTASHI_OPTIONS_FILE:-/etc/hostashi/install.options}
# The binary of the hostashi package, the default for upgrade.
PKG_BIN=${HOSTASHI_PKG_BIN:-/usr/bin/hostashi}

PHP_REQUEST=""
MODE=plan YES=no BINARY="" PANEL_DOMAIN="" PUBLIC_URL="" LISTEN=127.0.0.1:8080 PANEL_PORT=8443 ALLOW_UNTESTED=no NO_QUOTA=no NO_FIREWALL=no AUTO_UPDATE=no MALWARE_SCAN=no
FW_ALLOW=()
NO_DB_TOOL=no DB_TOOL_PORT=8444 NO_APT=no
PHP_REQUEST_SET=no
CHANGES=0 BINARY_CHANGED=no CONFIG_CHANGED=no NGINX_DROPIN_CHANGED=no

log()    { echo "install: $*" >&2; }
# apt_update is apt-get update with php-install's wait for sury.org's CDN
# (ADR-0019): once --php-versions added the source, every later step's
# update reads its indexes too.
apt_update() { HOSTASHI_LIB="" "$PHP_INSTALL_SRC" update; }
note()   { printf '%s %s\n' "$(date -u +%FT%TZ)" "$*" >>"$LOG" 2>/dev/null || true; }
refuse() { log "REFUSED: $*"; log "server left unchanged"; exit 2; }

detect() {
  # shellcheck source=/dev/null
  OS_ID=$(. "$OS_RELEASE" && echo "${ID:-}")
  # shellcheck source=/dev/null
  OS_VER=$(. "$OS_RELEASE" && echo "${VERSION_ID:-}")
  RAW_ARCH=${HOSTASHI_ARCH:-$(uname -m)}
  case "$RAW_ARCH" in x86_64|amd64) ARCH=amd64;; aarch64|arm64) ARCH=arm64;; *) ARCH=unsupported;; esac
}

# pkg_installed PKG: the package is configured. "triggers-pending" and
# "triggers-awaited" count: dpkg sets them on a configured package when
# another one in the same run touched its files (php8.5-igbinary marks
# php8.5-fpm), and runs the triggers at the end. While dpkg runs the
# hostashi package's postinst (HOSTASHI_NO_APT=yes), "unpacked" and
# "half-configured" count too: dpkg configures them later in that run,
# and apt could not help anyway since dpkg holds its lock.
pkg_installed() {
  case "$(dpkg-query -W -f='${Status}' "$1" 2>/dev/null)" in
    'install ok installed' | 'install ok triggers-pending' | 'install ok triggers-awaited') return 0;;
    'install ok unpacked' | 'install ok half-configured') [ "${HOSTASHI_NO_APT:-}" = yes ];;
    *) return 1;;
  esac
}

# apt_install PKG... installs the packages that are missing, without
# recommends, and does nothing if all are there. With --no-apt (a package
# upgrade runs the installer from dpkg, which holds the apt lock, ADR-0050)
# it installs nothing and fails with the names of the missing packages.
apt_install() {
  local p missing=()
  for p in "$@"; do pkg_installed "$p" || missing+=("$p"); done
  [ ${#missing[@]} -gt 0 ] || return 0
  if [ "$NO_APT" = yes ]; then
    log "missing package(s) with --no-apt: ${missing[*]} (install them with apt-get install ${missing[*]})"
    note "missing package(s) with --no-apt: ${missing[*]}"
    return 1
  fi
  apt_update >>"$LOG" 2>&1 &&
  DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends "${missing[@]}" >>"$LOG" 2>&1
}

# write_file PATH MODE OWNER:GROUP < content. Returns 0 if the file changed.
write_file() {
  local path=$1 mode=$2 owner=$3 tmp
  tmp=$(mktemp "$path.XXXXXX") || return 2
  cat >"$tmp"
  if ! chmod "$mode" "$tmp" || ! chown "$owner" "$tmp"; then rm -f "$tmp"; return 2; fi
  if [ -f "$path" ] && [ ! -L "$path" ] && cmp -s "$tmp" "$path" &&
     [ "$(stat -c '%a %U:%G' "$path")" = "${mode#0} $owner" ]; then
    rm -f "$tmp"; return 1
  fi
  mv -f "$tmp" "$path"
}

# file_matches PATH MODE OWNER:GROUP < expected content (read-only twin of write_file).
file_matches() {
  local path=$1 mode=$2 owner=$3 tmp rc
  tmp=$(mktemp) || return 1
  cat >"$tmp"
  [ -f "$path" ] && [ ! -L "$path" ] && cmp -s "$tmp" "$path" && [ "$(stat -c '%a %U:%G' "$path")" = "${mode#0} $owner" ]
  rc=$?
  rm -f "$tmp"
  return "$rc"
}

dir_ok() { [ -d "$1" ] && [ ! -L "$1" ] && [ "$(stat -c '%a %U:%G' "$1")" = "$2 $3" ]; }

# ------------------------------------------------------------- preflight
# valid_domain NAME: a host name as agentapi.ValidateDomain accepts it, in
# lower case: at least two labels of letters, digits and inner hyphens,
# at most 253 characters, and a top-level label that is not all digits.
valid_domain() {
  local d=$1 l
  [ ${#d} -ge 3 ] && [ ${#d} -le 253 ] || return 1
  [[ "$d" == *.* ]] || return 1
  [[ "$d" =~ ^[a-z0-9.-]+$ ]] || return 1
  local IFS=.
  # shellcheck disable=SC2086 # split on dots on purpose
  set -- $d
  [ "${d: -1}" != . ] || return 1
  for l in "$@"; do
    [[ "$l" =~ ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$ ]] || return 1
  done
  ! [[ "${!#}" =~ ^[0-9]+$ ]]
}

preflight() {
  local problems=0
  fail() { log "preflight: FAIL: $*"; problems=$((problems + 1)); }
  detect

  [ "$(id -u)" = 0 ] || fail "must run as root"

  case "$OS_ID-$OS_VER" in
    debian-13 | ubuntu-26.04) ;;   # ADR-0020
    *) [ "$ALLOW_UNTESTED" = yes ] || fail "unsupported OS '$OS_ID $OS_VER' (supported: Debian 13, Ubuntu 26.04; --allow-untested to try anyway)";;
  esac
  [ "$ARCH" != unsupported ] || fail "unsupported architecture '$RAW_ARCH' (amd64 and arm64 only)"
  [ -d /run/systemd/system ] || fail "systemd is not running as PID 1"
  [ -d "$UNIT_DIR" ] && [ -f "$UNIT_DIR/hostashi.service" ] && [ -f "$UNIT_DIR/hostashi-agent.service" ] &&
    [ -f "$UNIT_DIR/hostashi-php@.service" ] && [ -f "$UNIT_DIR/hostashi-php@.socket" ] && [ -f "$UNIT_DIR/hostashi-panel.socket" ] ||
    fail "systemd units not found in $UNIT_DIR"

  case "$LISTEN" in
    127.0.0.1:[0-9]* | localhost:[0-9]* | \[::1\]:[0-9]*) ;;
    *) fail "--listen '$LISTEN' must be a loopback address (nginx serves the panel over HTTPS)";;
  esac
  case "$PANEL_PORT" in
    80) fail "--panel-port 80 is taken by the sites";;
    [1-9] | [1-9][0-9] | [1-9][0-9][0-9] | [1-9][0-9][0-9][0-9] | [1-9][0-9][0-9][0-9][0-9]) ;;
    *) fail "--panel-port '$PANEL_PORT' is not a port";;
  esac
  [ "$PANEL_PORT" -le 65535 ] || fail "--panel-port '$PANEL_PORT' is not a port"
  [ "$NO_DB_TOOL" = yes ] || [ "$PANEL_PORT" != "$DB_TOOL_PORT" ] ||
    fail "--panel-port $PANEL_PORT is the port of the database tool; choose another or add --no-db-tool"
  if [ -n "$PANEL_DOMAIN" ]; then
    PANEL_DOMAIN=$(printf '%s' "$PANEL_DOMAIN" | tr '[:upper:]' '[:lower:]')
    valid_domain "$PANEL_DOMAIN" ||
      fail "--panel-domain '$PANEL_DOMAIN' must be a host name like panel.example.com (no scheme, port or path)"
    PUBLIC_URL=https://$PANEL_DOMAIN
    [ "$PANEL_PORT" = 443 ] || PUBLIC_URL=$PUBLIC_URL:$PANEL_PORT
    log "the panel is served at $PUBLIC_URL"
  elif [ "$PANEL_PORT" = 443 ]; then
    # nginx tells the panel from the sites on 443 by its name only.
    fail "--panel-port 443 needs --panel-domain"
  fi

  local a
  for a in "${FW_ALLOW[@]}"; do
    fw_valid "$a" || fail "--firewall-allow '$a' must be PORT/tcp or PORT/udp with a port from 1 to 65535"
  done
  [ "$NO_FIREWALL" = no ] || [ ${#FW_ALLOW[@]} -eq 0 ] || fail "--firewall-allow and --no-firewall exclude each other"

  if [ "$PHP_REQUEST_SET" = yes ]; then
    local v
    [ -n "$PHP_REQUEST" ] || fail "--php-versions needs a list such as 8.1,7.4"
    for v in $(tr ',' ' ' <<<"$PHP_REQUEST"); do
      php_allowed "$v" || fail "--php-versions: '$v' is not one of ${PHP_VERSIONS[*]}"
    done
    printf '%s' "$PHP_REQUEST" | grep -E '^[0-9.]+(,[0-9.]+)*$' >/dev/null || fail "--php-versions '$PHP_REQUEST' must be a comma-separated list such as 8.1,7.4"
  fi

  if [ "$MODE" = apply ]; then
    [ -n "$BINARY" ] || fail "--binary PATH is required for apply"
  fi
  if [ -n "$BINARY" ]; then
    if [ ! -f "$BINARY" ] || [ ! -x "$BINARY" ]; then
      fail "--binary '$BINARY' is not an executable file"
    elif ! "$BINARY" version >/dev/null 2>&1; then
      fail "--binary '$BINARY' does not run on this system (wrong architecture?)"
    fi
  fi

  # Fresh servers only, unless this installer was here before (re-run after a failure).
  if [ ! -f "$STATE_FILE" ]; then
    local p found=""
    for p in apache2 caddy lighttpd mysql-server; do pkg_installed "$p" && found="$found $p"; done
    [ -z "$found" ] || fail "not a fresh server, found installed:$found"
    if getent passwd hostashi >/dev/null && [ ! -x "$BIN" ] && [ ! -x "$OLD_BIN" ]; then
      fail "a user 'hostashi' exists that this installer did not create"
    fi
  fi

  [ $problems -eq 0 ] || refuse "$problems preflight problem(s)"
  log "preflight: ok ($OS_ID $OS_VER $ARCH)"
  quota_detect
  [ "$QUOTA" != unsupported ] || log "WARNING: disk quota is not available: $QUOTA_WHY. Sites get no disk limit."
}

# ------------------------------------------------------------- steps
# chk_<step> returns 0 if the step is satisfied and prints why not otherwise.
STEPS="account dirs key binary completion config ssh harden sysctl system locales nginx php phpversions pgclient malwarescan mail node python valkey mariadb dbtool backup units service oldbinary fail2ban firewall updates runtimes quota"

chk_account() {
  getent passwd hostashi >/dev/null || { echo "user hostashi missing"; return 1; }
  [ "$(getent passwd hostashi | cut -d: -f7)" = /usr/sbin/nologin ] || { echo "hostashi has a login shell"; return 1; }
  [ "$(id -u hostashi)" != 0 ] || { echo "hostashi has uid 0"; return 1; }
}
do_account() {
  adduser --system --group --no-create-home --home /var/lib/hostashi --shell /usr/sbin/nologin hostashi >>"$LOG" 2>&1
}

chk_dirs() {
  dir_ok /etc/hostashi 750 root:hostashi || { echo "/etc/hostashi"; return 1; }
  dir_ok /var/lib/hostashi 750 hostashi:hostashi || { echo "/var/lib/hostashi"; return 1; }
  dir_ok /var/lib/hostashi-agent 700 root:root || { echo "/var/lib/hostashi-agent"; return 1; }
  dir_ok "$STATE_DIR" 700 root:root || { echo "$STATE_DIR"; return 1; }
  dir_ok "$ACME_DIR" 755 root:root || { echo "$ACME_DIR"; return 1; }
  dir_ok "$ACME_DIR/.well-known" 755 root:root || { echo "$ACME_DIR/.well-known"; return 1; }
  dir_ok "$ACME_DIR/.well-known/acme-challenge" 2750 hostashi:www-data || { echo "$ACME_DIR/.well-known/acme-challenge"; return 1; }
}
# HTTP-01 challenge files: the panel writes them, nginx (www-data) serves
# them; they are public anyway. The setgid bit gives every file the group
# www-data.
do_dirs() {
  install -d -m 0750 -o root -g hostashi /etc/hostashi &&
  install -d -m 0750 -o hostashi -g hostashi /var/lib/hostashi &&
  install -d -m 0700 -o root -g root /var/lib/hostashi-agent "$STATE_DIR" &&
  install -d -m 0755 -o root -g root "$ACME_DIR" "$ACME_DIR/.well-known" &&
  install -d -m 2750 -o hostashi -g www-data "$ACME_DIR/.well-known/acme-challenge"
}

# The encryption key for stored secrets (TOTP seeds): 32 random bytes, read
# only by the panel. It is never replaced, because losing it makes every
# stored secret unreadable. Keep it out of the database backup.
chk_key() {
  [ -f /etc/hostashi/secret.key ] && [ ! -L /etc/hostashi/secret.key ] || { echo "key missing"; return 1; }
  [ "$(stat -c '%a %U:%G %s' /etc/hostashi/secret.key)" = "400 hostashi:hostashi 32" ] || { echo "key has wrong owner, mode or size"; return 1; }
}
do_key() {
  if [ -e /etc/hostashi/secret.key ]; then
    # Never overwrite an existing key; only fix owner and mode of a proper one.
    [ "$(stat -c %s /etc/hostashi/secret.key)" = 32 ] || { log "existing /etc/hostashi/secret.key has the wrong size, not touching it"; return 1; }
    chown hostashi:hostashi /etc/hostashi/secret.key && chmod 0400 /etc/hostashi/secret.key
    return
  fi
  local tmp
  tmp=$(mktemp /etc/hostashi/.secret.key.XXXXXX) || return 1
  head -c 32 /dev/urandom >"$tmp" && chown hostashi:hostashi "$tmp" && chmod 0400 "$tmp" && mv -n "$tmp" /etc/hostashi/secret.key
}

# With the package, --binary is BIN itself and nothing is copied; the
# checksum in BIN_SUM tells whether dpkg put a new version there since the
# last restart.
bin_sum() { sha256sum <"$BIN" | cut -d' ' -f1; }
chk_binary() {
  [ -x "$BIN" ] || { echo "binary missing"; return 1; }
  [ -z "$BINARY" ] || [ "$BINARY" -ef "$BIN" ] || cmp -s "$BINARY" "$BIN" || { echo "binary differs"; return 1; }
  [ "$(stat -c '%a %U:%G' "$BIN")" = "755 root:root" ] || { echo "binary has wrong owner or mode"; return 1; }
  [ "$(bin_sum)" = "$(cat "$BIN_SUM" 2>/dev/null)" ] || { echo "new binary, services not restarted for it yet"; return 1; }
}
do_binary() {
  if [ "$BINARY" -ef "$BIN" ]; then
    chown root:root "$BIN" && chmod 0755 "$BIN" || return 1
  else
    install -m 0755 -o root -g root "$BINARY" "$BIN.new" && mv -f "$BIN.new" "$BIN" || return 1
  fi
  bin_sum | write_file "$BIN_SUM" 0600 root:root
  [ $? -le 1 ] || return 1
  BINARY_CHANGED=yes
}

# Installers before 1.0 copied the binary to /usr/local/bin. The units
# start BIN now; a copy left there would come first in PATH and stay at
# its old version, so it goes once agent and panel run from BIN. No
# symlink is left behind: nothing of Hostashi calls the old path.
chk_oldbinary() {
  [ ! -e "$OLD_BIN" ] && [ ! -L "$OLD_BIN" ] || { echo "$OLD_BIN from an older installer"; return 1; }
}
do_oldbinary() {
  rm -f "$OLD_BIN"
}

# Shell completion for the CLI. The scripts come from the installed binary
# ("hostashi completion SHELL") and go next to it below /usr/local/share,
# where bash-completion, zsh and fish look by default. They only call
# "hostashi __complete", which reads the embedded API description and calls
# nothing, so they need neither the panel nor a login.
COMPLETION_FILES="bash:/usr/local/share/bash-completion/completions/hostashi zsh:/usr/local/share/zsh/site-functions/_hostashi fish:/usr/local/share/fish/vendor_completions.d/hostashi.fish"
chk_completion() {
  local f
  for f in $COMPLETION_FILES; do
    "$BIN" completion "${f%%:*}" 2>/dev/null | file_matches "${f#*:}" 0644 root:root || { echo "${f#*:} missing or differs"; return 1; }
  done
}
do_completion() {
  local f out
  for f in $COMPLETION_FILES; do
    out=$("$BIN" completion "${f%%:*}") || return 1
    install -d -m 0755 -o root -g root "$(dirname "${f#*:}")" || return 1
    printf '%s\n' "$out" | write_file "${f#*:}" 0644 root:root
    [ $? -le 1 ] || return 1
  done
}

env_file() {
  echo "# Managed by the Hostashi installer. Re-run it with other options to change these."
  echo "HOSTASHI_LISTEN=$LISTEN"
  echo "HOSTASHI_PUBLIC_URL=$PUBLIC_URL"
  echo "HOSTASHI_PANEL_PORT=$PANEL_PORT"
  echo "HOSTASHI_DB_TOOL_PORT=$(db_tool_port)"
}
chk_config() { env_file | file_matches /etc/hostashi/hostashi.env 0640 root:hostashi || { echo "settings differ"; return 1; }; }
do_config() { env_file | write_file /etc/hostashi/hostashi.env 0640 root:hostashi; [ $? -le 1 ] && CONFIG_CHANGED=yes; }

# SSH and SFTP per site (ADR-0032). Every site user is in the group
# hostashi-sites (internal/sysuser). One static Match block for that group
# allows only keys from the root-owned file the agent writes per site, no
# passwords and no forwarding. The block ends with its file, so root and the
# admin's own sshd settings stay as they are. sshd -t checks the result
# before sshd is reloaded; a file that fails the test is removed again, so
# a later reload cannot lock anyone out. The step also installs the site
# users' wp command (ADR-0069), a root-owned wrapper that runs the pinned
# WP-CLI phar with the PHP version of the caller's site.
SSH_GROUP=hostashi-sites
SSH_KEYS_DIR=/etc/hostashi-ssh/keys
SSH_DROPIN=/etc/ssh/sshd_config.d/10-hostashi.conf
SSH_MIGRATE_DROPIN=/etc/ssh/sshd_config.d/11-hostashi-migrate.conf
SSH_SRC=${HOSTASHI_SSH_SRC:-$HERE/ssh}
SSH_CHANGED=no
WP_CMD=/usr/local/bin/wp

chk_ssh() {
  pkg_installed openssh-server || { echo "openssh-server not installed"; return 1; }
  getent group "$SSH_GROUP" >/dev/null || { echo "group $SSH_GROUP missing"; return 1; }
  dir_ok /etc/hostashi-ssh 755 root:root || { echo "/etc/hostashi-ssh"; return 1; }
  dir_ok "$SSH_KEYS_DIR" 755 root:root || { echo "$SSH_KEYS_DIR"; return 1; }
  file_matches "$SSH_DROPIN" 0644 root:root <"$SSH_SRC/10-hostashi.conf" || { echo "sshd drop-in differs"; return 1; }
  file_matches "$SSH_MIGRATE_DROPIN" 0644 root:root <"$SSH_SRC/11-hostashi-migrate.conf" || { echo "sshd migration drop-in differs"; return 1; }
  file_matches "$WP_CMD" 0755 root:root <"$SSH_SRC/wp" || { echo "$WP_CMD differs"; return 1; }
  [ "$SSH_CHANGED" = no ] || { echo "sshd reload needed after a change"; return 1; }
}
do_ssh() {
  local rc
  apt_install openssh-server || return 1
  getent group "$SSH_GROUP" >/dev/null || groupadd --system "$SSH_GROUP" >>"$LOG" 2>&1 || return 1
  install -d -m 0755 -o root -g root /etc/hostashi-ssh "$SSH_KEYS_DIR" /etc/ssh/sshd_config.d "${WP_CMD%/*}" || return 1
  write_file "$WP_CMD" 0755 root:root <"$SSH_SRC/wp"
  [ $? -le 1 ] || return 1
  write_file "$SSH_DROPIN" 0644 root:root <"$SSH_SRC/10-hostashi.conf"; rc=$?
  [ "$rc" -le 1 ] || return 1
  [ "$rc" = 0 ] && SSH_CHANGED=yes
  write_file "$SSH_MIGRATE_DROPIN" 0644 root:root <"$SSH_SRC/11-hostashi-migrate.conf"; rc=$?
  [ "$rc" -le 1 ] || return 1
  [ "$rc" = 0 ] && SSH_CHANGED=yes
  if ! /usr/sbin/sshd -t >>"$LOG" 2>&1; then
    rm -f "$SSH_DROPIN" "$SSH_MIGRATE_DROPIN"
    log "sshd configuration test failed, the drop-ins were removed"
    return 1
  fi
  if [ "$SSH_CHANGED" = yes ]; then
    systemctl try-reload-or-restart ssh.service >>"$LOG" 2>&1 || return 1
  fi
  SSH_CHANGED=no
}

# Two leaks that SSH logins make easier (ADR-0032), closed without a
# chroot. The pool of homes is root 0711: a site user reaches its own home
# by path but cannot list the others. /proc is mounted with
# hidepid=invisible: every user sees only their own processes; root keeps
# the full view, and so do the members of the group hostashi-proc (empty,
# for a monitoring agent that needs all processes). The /proc line in fstab
# makes systemd-remount-fs apply the options at every boot; the step also
# remounts /proc now.
#
# systemd ships tmpfiles.d/home.conf, which sets /home and /srv back to
# 0755 at every boot and whenever its package is upgraded. A file of the
# same name in /etc replaces it in both cases; a file with another name
# would not, because the package's maintainer script names home.conf.
PROC_GROUP=hostashi-proc
POOL_DIRS=(/home)
HOME_TMPFILES=/etc/tmpfiles.d/home.conf

home_tmpfiles() {
  cat <<'EOF'
# Managed by Hostashi (ADR-0032); the installer overwrites changes.
# Replaces /usr/lib/tmpfiles.d/home.conf of systemd, which would set /home
# back to 0755 at every boot and let site users list each other's homes.
Q /home 0711 root root -
# The colon: the mode only applies when /srv is created, so a storage pool
# mounted there keeps its own.
q /srv :0755 - - -
EOF
}

proc_opts() { echo "hidepid=invisible,gid=$(getent group "$PROC_GROUP" | cut -d: -f3)"; }
proc_fstab_line() { printf 'proc\t/proc\tproc\tdefaults,%s\t0\t0\n' "$(proc_opts)"; }
proc_mounted_ok() {
  local opts
  opts=$(findmnt -no OPTIONS /proc 2>/dev/null | tr , '\n')
  grep -qx 'hidepid=invisible' <<<"$opts" && grep -qx "gid=$(getent group "$PROC_GROUP" | cut -d: -f3)" <<<"$opts"
}

chk_harden() {
  local d
  for d in "${POOL_DIRS[@]}"; do dir_ok "$d" 711 root:root || { echo "$d is not root 0711"; return 1; }; done
  home_tmpfiles | file_matches "$HOME_TMPFILES" 0644 root:root || { echo "$HOME_TMPFILES differs"; return 1; }
  getent group "$PROC_GROUP" >/dev/null || { echo "group $PROC_GROUP missing"; return 1; }
  grep -qxF "$(proc_fstab_line)" "$FSTAB" 2>/dev/null || { echo "/proc line in $FSTAB differs"; return 1; }
  proc_mounted_ok || { echo "/proc is not mounted with hidepid"; return 1; }
}
do_harden() {
  local d backup
  install -d -m 0755 -o root -g root "${HOME_TMPFILES%/*}" || return 1
  # An admin's own file of that name is kept as a copy.
  if [ -f "$HOME_TMPFILES" ] && ! grep -q '^# Managed by Hostashi' "$HOME_TMPFILES"; then
    backup="$STATE_DIR/tmpfiles-home.conf.$(date -u +%Y%m%dT%H%M%SZ)"
    cp -p "$HOME_TMPFILES" "$backup" || { log "harden: cannot back up $HOME_TMPFILES"; return 1; }
    note "harden: $HOME_TMPFILES backup $backup"
  fi
  home_tmpfiles | write_file "$HOME_TMPFILES" 0644 root:root
  [ $? -le 1 ] || return 1
  for d in "${POOL_DIRS[@]}"; do chown root:root "$d" && chmod 0711 "$d" || return 1; done
  getent group "$PROC_GROUP" >/dev/null || groupadd --system "$PROC_GROUP" >>"$LOG" 2>&1 || return 1
  if ! grep -qxF "$(proc_fstab_line)" "$FSTAB" 2>/dev/null; then
    [ -e "$FSTAB" ] || : >"$FSTAB"
    backup="$STATE_DIR/fstab.$(date -u +%Y%m%dT%H%M%SZ)"
    cp -p "$FSTAB" "$backup" || { log "harden: cannot back up $FSTAB"; return 1; }
    note "harden: fstab backup $backup"
    # Any other /proc line goes; the new one is appended.
    if ! { awk '!($2 == "/proc" && $1 !~ /^#/)' "$FSTAB" >"$FSTAB.hostashi-new" &&
      proc_fstab_line >>"$FSTAB.hostashi-new" &&
      chmod 0644 "$FSTAB.hostashi-new" && mv -f "$FSTAB.hostashi-new" "$FSTAB"; }; then
      rm -f "$FSTAB.hostashi-new"; return 1
    fi
    if ! findmnt --verify --tab-file "$FSTAB" >>"$LOG" 2>&1; then
      log "harden: findmnt --verify rejects the new $FSTAB, restoring it"
      cp -p "$backup" "$FSTAB"; return 1
    fi
  fi
  proc_mounted_ok || mount -o "remount,$(proc_opts)" /proc >>"$LOG" 2>&1
}

# Kernel settings of the hardening baseline (ADR-0033): see
# packaging/sysctl. systemd-sysctl loads the file at every boot; the step
# also applies it now. A key this kernel does not have (no Yama, no IPv6)
# is skipped, here and in hostashi doctor.
SYSCTL_SRC=${HOSTASHI_SYSCTL_SRC:-$HERE/sysctl}
SYSCTL_FILE=/etc/sysctl.d/90-hostashi.conf
SYSCTL_PROC=${HOSTASHI_SYSCTL_PROC:-/proc/sys}

# sysctl_each CMD runs CMD KEY VALUE FILE for every key of the file that
# this kernel has (FILE is its path under /proc/sys).
sysctl_each() {
  local key val f
  while IFS='=' read -r key val; do
    key=$(echo "$key" | tr -d '[:space:]'); val=$(echo "$val" | xargs)
    case "$key" in ''|'#'*) continue;; esac
    f="$SYSCTL_PROC/${key//./\/}"
    [ -e "$f" ] || continue
    "$@" "$key" "$val" "$f" || return 1
  done <"$SYSCTL_SRC/90-hostashi.conf"
}
sysctl_diff() { local live; live=$(xargs <"$3" 2>/dev/null); [ "$live" = "$2" ] || echo "$1: $live, want $2"; }
sysctl_set() { echo "$2" >"$3" 2>>"$LOG" || { log "sysctl: cannot set $1"; return 1; }; }
# sysctl_drift prints "key: live value, want value" for every key whose
# live value differs from the file.
sysctl_drift() { sysctl_each sysctl_diff; }

chk_sysctl() {
  local drift
  file_matches "$SYSCTL_FILE" 0644 root:root <"$SYSCTL_SRC/90-hostashi.conf" || { echo "$SYSCTL_FILE differs"; return 1; }
  drift=$(sysctl_drift)
  [ -z "$drift" ] || { echo "live values differ: ${drift//$'\n'/; }"; return 1; }
}
do_sysctl() {
  local drift
  install -d -m 0755 -o root -g root "${SYSCTL_FILE%/*}" || return 1
  write_file "$SYSCTL_FILE" 0644 root:root <"$SYSCTL_SRC/90-hostashi.conf"
  [ $? -le 1 ] || return 1
  # Written straight to /proc/sys: the sysctl tool (procps) may be missing.
  sysctl_each sysctl_set || return 1
  drift=$(sysctl_drift)
  [ -z "$drift" ] || { log "sysctl: values did not take: $drift"; return 1; }
}

# Time zone, hostname and reboot from the panel (ADR-0060): the agent asks
# systemd-timedated, systemd-hostnamed and systemd-logind over the system
# bus, so the bus must be there; timedated lists the zones from tzdata.
SYSTEM_PKGS=(dbus tzdata)

chk_system() {
  local p
  for p in "${SYSTEM_PKGS[@]}"; do pkg_installed "$p" || { echo "$p not installed"; return 1; }; done
}
do_system() { apt_install "${SYSTEM_PKGS[@]}"; }

# The locales of the panel's languages (ADR-0071), so that site code can
# use them too: TYPO3 and PHP's setlocale() warn or fall back to C when
# de_DE.UTF-8 is missing, and container images and minimal installs ship
# none. Debian 13 and Ubuntu 26.04 both generate what /etc/locale.gen
# lists; --keep-existing leaves the locales already there in place.
# Other locales an admin enables stay untouched.
LOCALE_PKGS=(locales)
LOCALE_GEN=/etc/locale.gen
SYSTEM_LOCALES=(en_US.UTF-8 de_DE.UTF-8)

# locale_listed NAME: locale.gen has "NAME UTF-8" without a comment.
locale_listed() { grep -qxF "$1 UTF-8" "$LOCALE_GEN" 2>/dev/null; }
# locale_present NAME: locale -a knows it, spelled en_US.utf8 there.
locale_present() {
  local have n=${1%.UTF-8}.utf8
  have=$(locale -a 2>/dev/null) || return 1
  grep -qxF "$n" <<<"$have"
}

chk_locales() {
  local l
  pkg_installed locales || { echo "locales not installed"; return 1; }
  for l in "${SYSTEM_LOCALES[@]}"; do
    locale_listed "$l" || { echo "$l not enabled in $LOCALE_GEN"; return 1; }
    locale_present "$l" || { echo "$l not generated"; return 1; }
  done
}
do_locales() {
  local l re
  apt_install "${LOCALE_PKGS[@]}" || return 1
  [ -f "$LOCALE_GEN" ] || { log "$LOCALE_GEN is missing (reinstall the locales package)"; return 1; }
  for l in "${SYSTEM_LOCALES[@]}"; do
    locale_listed "$l" && continue
    re=${l//./\\.}
    if grep -qE "^#[[:space:]]*$re UTF-8$" "$LOCALE_GEN"; then
      sed -i -E "s/^#[[:space:]]*($re UTF-8)$/\\1/" "$LOCALE_GEN" || return 1
    else
      printf '%s UTF-8\n' "$l" >>"$LOCALE_GEN" || return 1
    fi
  done
  locale-gen --keep-existing >>"$LOG" 2>&1
}

# nginx and its brotli modules from the distribution (ADR-0020). The agent
# renders the whole config; the package's default site is never used.
# logrotate rotates the per-site logs with the panel's retention (ADR-0053).
NGINX_PKGS=(nginx libnginx-mod-http-brotli-filter libnginx-mod-http-brotli-static logrotate)
NGINX_DROPIN=/etc/systemd/system/nginx.service.d/hostashi.conf
# Restart after a failure for the distribution's MariaDB (ADR-0052); the
# units step installs it with the other units.
MARIADB_DROPIN=/etc/systemd/system/mariadb.service.d/hostashi.conf

chk_nginx() {
  local p
  for p in "${NGINX_PKGS[@]}"; do pkg_installed "$p" || { echo "$p not installed"; return 1; }; done
}
do_nginx() { apt_install "${NGINX_PKGS[@]}"; }

# PHP from the distribution (Debian 13: 8.4, Ubuntu 26.04: 8.5) with the
# extensions of spike S5, SOAP and GMP (ADR-0019 Addendum 1), phpredis for
# the object cache (ADR-0045) and Imagick. libheif-plugin-aomenc lets
# ImageMagick write AVIF, which WordPress uses when the editor supports it.
# The agent runs one FPM master per site.
PHP_PKGS=(php-fpm php-cli php-mysql php-curl php-gd php-mbstring php-xml php-zip php-intl php-bcmath php-soap php-gmp libheif-plugin-aomenc)
# Extensions by their versioned name: sury.org's php<version>-redis and
# php<version>-imagick provide php-redis and php-imagick and make apt
# remove the distribution's metapackages, while php<distro version>-<ext>
# stays (ADR-0036).
PHP_VERSIONED_EXTS=(redis imagick)
distro_php_ext() {
  local dep
  dep=$(dpkg-query -W -f='${Depends}' php-fpm 2>/dev/null) || return 1
  case "$dep" in php[0-9].[0-9]-fpm) dep=${dep#php}; echo "php${dep%-fpm}-$1";; *) return 1;; esac
}
# ImageMagick's policy for Imagick (ADR-0019 Addendum 1): only the image
# formats web apps need, no delegates, lower resource limits. ImageMagick
# applies every policy.xml on its path; this one is not a conffile, so
# security updates of ImageMagick never stop at a conffile prompt.
IM_POLICY_SRC=${HOSTASHI_PHP_SRC:-$HERE/php}/imagemagick-policy.xml
IM_POLICY=/usr/share/ImageMagick-7/policy.xml
# Every version the agent may run a site on (agentapi.PHPVersions); a unit
# template is installed for each, whether the version is installed or not.
PHP_VERSIONS=(7.4 8.1 8.2 8.3 8.4 8.5 8.6)

# distro_fpm_units prints the package FPM units (php8.4-fpm.service, ...).
distro_fpm_units() {
  local v
  for v in "${PHP_VERSIONS[@]}"; do
    [ -e "/usr/lib/systemd/system/php$v-fpm.service" ] && echo "php$v-fpm.service"
  done
  return 0
}

chk_php() {
  local p u
  for p in "${PHP_PKGS[@]}"; do pkg_installed "$p" || { echo "$p not installed"; return 1; }; done
  # With --no-apt (a package upgrade) php_later installs them afterwards.
  for u in "${PHP_VERSIONED_EXTS[@]}"; do
    p=$(distro_php_ext "$u") || { echo "cannot tell the PHP version of php-fpm"; return 1; }
    pkg_installed "$p" || [ "$NO_APT" = yes ] || { echo "$p not installed"; return 1; }
  done
  file_matches "$IM_POLICY" 0644 root:root <"$IM_POLICY_SRC" || { echo "$IM_POLICY differs"; return 1; }
  for u in $(distro_fpm_units); do
    [ "$(systemctl is-enabled "$u" 2>/dev/null)" != enabled ] || { echo "$u is enabled"; return 1; }
    [ "$(systemctl is-active "$u" 2>/dev/null)" != active ] || { echo "$u is running"; return 1; }
  done
}
do_php() {
  apt_install "${PHP_PKGS[@]}" || return 1
  local u r
  for u in "${PHP_VERSIONED_EXTS[@]}"; do
    r=$(distro_php_ext "$u") || return 1
    ! pkg_installed "$r" || continue
    [ "$NO_APT" = no ] || continue
    apt_install "$r" || return 1
    # Running site pools load the new extension only when they start.
    HOSTASHI_LIB=1 bash -c 'source "$1" && restart_pools "$2"' _ "$PHP_INSTALL_SRC" "$r" >>"$LOG" 2>&1 || true
  done
  # The directory comes with ImageMagick, which php_later may install only
  # after this run.
  install -d -m 0755 -o root -g root "${IM_POLICY%/*}" || return 1
  write_file "$IM_POLICY" 0644 root:root <"$IM_POLICY_SRC"; [ $? -le 1 ] || return 1
  for u in $(distro_fpm_units); do
    systemctl disable --now "$u" >>"$LOG" 2>&1 || return 1
  done
}

# More PHP versions from sury.org (ADR-0019, ADR-0036). The step always
# installs the script packaging/php/php-install and its units
# hostashi-php-install@.service and hostashi-php-remove@.service, which the
# panel starts to install or remove a version; with --php-versions it also
# runs the script for those versions.
# The script keeps the requested versions, so a later run without the
# option keeps them, and pins the distribution's PHP as the default.
PHP_INSTALL_SRC=${HOSTASHI_PHP_SRC:-$HERE/php}/php-install
PHP_INSTALL_BIN=/usr/local/lib/hostashi/php-install
PHP_INSTALL_UNIT=hostashi-php-install@.service
PHP_REMOVE_UNIT=hostashi-php-remove@.service
PHP_EXT_UNIT=hostashi-php-extensions.service
PHP_INSTALL_LOGS=/var/lib/hostashi-agent/php-install

php_allowed() { local v; for v in "${PHP_VERSIONS[@]}"; do [ "$v" = "$1" ] && return 0; done; return 1; }
php_requested() { tr ',' ' ' <<<"$PHP_REQUEST"; }

chk_phpversions() {
  local why d=${PHP_INSTALL_BIN%/*}
  dir_ok "$d" 755 root:root || { echo "$d"; return 1; }
  dir_ok "$PHP_INSTALL_LOGS" 700 root:root || { echo "$PHP_INSTALL_LOGS"; return 1; }
  file_matches "$PHP_INSTALL_BIN" 0755 root:root <"$PHP_INSTALL_SRC" || { echo "php-install differs"; return 1; }
  file_matches "/etc/systemd/system/$PHP_INSTALL_UNIT" 0644 root:root <"$UNIT_DIR/$PHP_INSTALL_UNIT" || { echo "$PHP_INSTALL_UNIT differs"; return 1; }
  file_matches "/etc/systemd/system/$PHP_REMOVE_UNIT" 0644 root:root <"$UNIT_DIR/$PHP_REMOVE_UNIT" || { echo "$PHP_REMOVE_UNIT differs"; return 1; }
  file_matches "/etc/systemd/system/$PHP_EXT_UNIT" 0644 root:root <"$UNIT_DIR/$PHP_EXT_UNIT" || { echo "$PHP_EXT_UNIT differs"; return 1; }
  # shellcheck disable=SC2046 # one version per word
  why=$(HOSTASHI_STATE_DIR=$STATE_DIR HOSTASHI_OS_RELEASE=$OS_RELEASE "$PHP_INSTALL_SRC" check $(php_requested)) || { echo "$why"; return 1; }
}
do_phpversions() {
  local rc rc2 rc3
  install -d -m 0755 -o root -g root "${PHP_INSTALL_BIN%/*}" || return 1
  install -d -m 0700 -o root -g root "$PHP_INSTALL_LOGS" || return 1
  write_file "$PHP_INSTALL_BIN" 0755 root:root <"$PHP_INSTALL_SRC"; [ $? -le 1 ] || return 1
  write_file "/etc/systemd/system/$PHP_INSTALL_UNIT" 0644 root:root <"$UNIT_DIR/$PHP_INSTALL_UNIT"; rc=$?
  [ "$rc" -le 1 ] || return 1
  write_file "/etc/systemd/system/$PHP_REMOVE_UNIT" 0644 root:root <"$UNIT_DIR/$PHP_REMOVE_UNIT"; rc2=$?
  [ "$rc2" -le 1 ] || return 1
  write_file "/etc/systemd/system/$PHP_EXT_UNIT" 0644 root:root <"$UNIT_DIR/$PHP_EXT_UNIT"; rc3=$?
  [ "$rc3" -le 1 ] || return 1
  if [ "$rc" = 0 ] || [ "$rc2" = 0 ] || [ "$rc3" = 0 ]; then systemctl daemon-reload >>"$LOG" 2>&1 || return 1; fi
  # shellcheck disable=SC2046 # one version per word
  if ! HOSTASHI_STATE_DIR=$STATE_DIR HOSTASHI_OS_RELEASE=$OS_RELEASE "$PHP_INSTALL_BIN" check $(php_requested) >/dev/null; then
    [ -n "$PHP_REQUEST" ] || set -- $(cat "$STATE_DIR/php-versions" 2>/dev/null)
    # shellcheck disable=SC2046 # one version per word
    HOSTASHI_STATE_DIR=$STATE_DIR HOSTASHI_OS_RELEASE=$OS_RELEASE "$PHP_INSTALL_BIN" install $(php_requested) "$@" 2>&1 | tee -a "$LOG" | grep -E 'WARNING|REFUSED|cannot' >&2
    [ "${PIPESTATUS[0]}" = 0 ] || return 1
  fi
}

# PostgreSQL client tools from apt.postgresql.org for external PostgreSQL
# servers (ADR-0051). The step installs only the script
# packaging/postgresql/pg-client-install and its unit
# hostashi-pg-client-install@.service; the panel starts the unit when the
# first PostgreSQL server is added. A major the script installed earlier is
# checked (and installed again if missing) on every run.
PG_CLIENT_SRC=${HOSTASHI_PG_SRC:-$HERE/postgresql}/pg-client-install
PG_CLIENT_BIN=/usr/local/lib/hostashi/pg-client-install
PG_CLIENT_UNIT=hostashi-pg-client-install@.service
PG_CLIENT_LOGS=/var/lib/hostashi-agent/pg-client-install

pg_client() { HOSTASHI_PHP_LIB=$PHP_INSTALL_SRC HOSTASHI_STATE_DIR=$STATE_DIR HOSTASHI_OS_RELEASE=$OS_RELEASE "$@"; }

chk_pgclient() {
  local why
  dir_ok "$PG_CLIENT_LOGS" 700 root:root || { echo "$PG_CLIENT_LOGS"; return 1; }
  file_matches "$PG_CLIENT_BIN" 0755 root:root <"$PG_CLIENT_SRC" || { echo "pg-client-install differs"; return 1; }
  file_matches "/etc/systemd/system/$PG_CLIENT_UNIT" 0644 root:root <"$UNIT_DIR/$PG_CLIENT_UNIT" || { echo "$PG_CLIENT_UNIT differs"; return 1; }
  why=$(pg_client "$PG_CLIENT_SRC" check) || { echo "$why"; return 1; }
}
do_pgclient() {
  local rc
  install -d -m 0755 -o root -g root "${PG_CLIENT_BIN%/*}" || return 1
  install -d -m 0700 -o root -g root "$PG_CLIENT_LOGS" || return 1
  write_file "$PG_CLIENT_BIN" 0755 root:root <"$PG_CLIENT_SRC"; [ $? -le 1 ] || return 1
  write_file "/etc/systemd/system/$PG_CLIENT_UNIT" 0644 root:root <"$UNIT_DIR/$PG_CLIENT_UNIT"; rc=$?
  [ "$rc" -le 1 ] || return 1
  if [ "$rc" = 0 ]; then systemctl daemon-reload >>"$LOG" 2>&1 || return 1; fi
  if ! pg_client "$PG_CLIENT_BIN" check >/dev/null; then
    # shellcheck disable=SC2046 # one major per word
    set -- $(cat "$STATE_DIR/pg-client-majors" 2>/dev/null)
    [ $# -gt 0 ] || return 0
    pg_client "$PG_CLIENT_BIN" install "$@" 2>&1 | tee -a "$LOG" | grep -E 'REFUSED|cannot' >&2
    [ "${PIPESTATUS[0]}" = 0 ] || return 1
  fi
}

# The malware scan (ADR-0064). The step installs the script
# packaging/clamav/clamav-install and its unit
# hostashi-clamav-install@.service; the panel starts the unit when an admin
# switches the scan on or off. With --malware-scan it installs ClamAV now.
# A server the script set up earlier is checked (and repaired) on every
# run; the scan units themselves come with step units.
CLAMAV_SRC=${HOSTASHI_CLAMAV_SRC:-$HERE/clamav}/clamav-install
CLAMAV_BIN=/usr/local/lib/hostashi/clamav-install
CLAMAV_UNIT=hostashi-clamav-install@.service
# Daily `clamav-install upgrade`: the ClamAV packages from all of the
# distribution's sources, which unattended-upgrades does not take.
CLAMAV_TIMER=hostashi-clamav-upgrade.timer
CLAMAV_STATE=/var/lib/hostashi-agent/clamav-install
SCAN_LOGS=/var/log/hostashi/scan

clamav_state() { cat "$CLAMAV_STATE/state" 2>/dev/null || echo off; }

chk_malwarescan() {
  local why
  dir_ok "$CLAMAV_STATE" 700 root:root || { echo "$CLAMAV_STATE"; return 1; }
  dir_ok "$SCAN_LOGS" 700 root:root || { echo "$SCAN_LOGS"; return 1; }
  file_matches "$CLAMAV_BIN" 0755 root:root <"$CLAMAV_SRC" || { echo "clamav-install differs"; return 1; }
  file_matches "/etc/systemd/system/$CLAMAV_UNIT" 0644 root:root <"$UNIT_DIR/$CLAMAV_UNIT" || { echo "$CLAMAV_UNIT differs"; return 1; }
  file_matches "/etc/systemd/system/$CLAMAV_TIMER" 0644 root:root <"$UNIT_DIR/$CLAMAV_TIMER" || { echo "$CLAMAV_TIMER differs"; return 1; }
  [ "$(systemctl is-enabled "$CLAMAV_TIMER" 2>/dev/null)" = enabled ] || { echo "$CLAMAV_TIMER not enabled"; return 1; }
  [ "$MALWARE_SCAN" = no ] || [ "$(clamav_state)" = on ] || { echo "ClamAV not installed"; return 1; }
  why=$(HOSTASHI_CLAMAV_STATE_DIR=$CLAMAV_STATE "$CLAMAV_SRC" check) || { echo "$why"; return 1; }
}
do_malwarescan() {
  local rc
  install -d -m 0755 -o root -g root "${CLAMAV_BIN%/*}" || return 1
  install -d -m 0700 -o root -g root "$CLAMAV_STATE" || return 1
  install -d -m 0755 -o root -g root "${SCAN_LOGS%/*}" || return 1
  install -d -m 0700 -o root -g root "$SCAN_LOGS" || return 1
  write_file "$CLAMAV_BIN" 0755 root:root <"$CLAMAV_SRC"; [ $? -le 1 ] || return 1
  local reload=no
  write_file "/etc/systemd/system/$CLAMAV_UNIT" 0644 root:root <"$UNIT_DIR/$CLAMAV_UNIT"; rc=$?
  [ "$rc" -le 1 ] || return 1
  [ "$rc" = 1 ] || reload=yes
  write_file "/etc/systemd/system/$CLAMAV_TIMER" 0644 root:root <"$UNIT_DIR/$CLAMAV_TIMER"; rc=$?
  [ "$rc" -le 1 ] || return 1
  [ "$rc" = 1 ] || reload=yes
  if [ "$reload" = yes ]; then systemctl daemon-reload >>"$LOG" 2>&1 || return 1; fi
  systemctl enable --now "$CLAMAV_TIMER" >>"$LOG" 2>&1 || return 1
  local need=no why
  if [ "$(clamav_state)" = on ]; then
    HOSTASHI_CLAMAV_STATE_DIR=$CLAMAV_STATE "$CLAMAV_BIN" check >/dev/null || need=yes
    # Most gaps (a new AppArmor block, a drop-in, a disabled unit) need no
    # package: repair them without apt first, since an upgrade from the
    # hostashi package runs with --no-apt while dpkg holds the lock.
    if [ "$need" = yes ]; then
      HOSTASHI_CLAMAV_STATE_DIR=$CLAMAV_STATE "$CLAMAV_BIN" repair >>"$LOG" 2>&1 || true
      why=$(HOSTASHI_CLAMAV_STATE_DIR=$CLAMAV_STATE "$CLAMAV_BIN" check) && need=no
    fi
  elif [ "$MALWARE_SCAN" = yes ]; then
    need=yes why="ClamAV is not installed"
  fi
  if [ "$need" = yes ]; then
    [ "$NO_APT" = no ] || { log "ClamAV needs packages ($why) and --no-apt is set: install them with apt-get, then run the installer again"; return 1; }
    HOSTASHI_CLAMAV_STATE_DIR=$CLAMAV_STATE "$CLAMAV_BIN" install 2>&1 | tee -a "$LOG" | grep -E 'cannot' >&2
    [ "${PIPESTATUS[0]}" = 0 ] || return 1
  fi
}

# Mail from PHP (ADR-0097). The step installs the script
# packaging/mail/mail-install and its unit hostashi-mail-install@.service;
# the agent starts the unit when the first site turns mail on (Postfix,
# send-only) or the last one turns it off. A server the script set up
# earlier is checked (and repaired) on every run, which also follows a new
# host name.
MAIL_SRC=${HOSTASHI_MAIL_SRC:-$HERE/mail}/mail-install
MAIL_BIN=/usr/local/lib/hostashi/mail-install
MAIL_UNIT=hostashi-mail-install@.service
MAIL_STATE=/var/lib/hostashi-agent/mail-install
# PHP's mail() runs this program (the hostashi binary under another name);
# it hands the message to the panel through hostashi-mail.socket. The CLI
# of every PHP version (cron jobs, wp-cli) gets it from conf.d; the pools
# set it as php_admin_value.
MAIL_LINK=/usr/lib/hostashi/sendmail
MAIL_INI=90-hostashi-mail.ini

mail_state() { cat "$MAIL_STATE/state" 2>/dev/null || echo off; }
mail_ini() {
  echo "; Written by the Hostashi installer (ADR-0097); changes are overwritten."
  echo "; mail() hands the message to Hostashi, which sends it when the site has email on."
  echo "sendmail_path = $MAIL_LINK -t -i"
}
# mail_ini_dirs prints the conf.d directory of every installed PHP CLI.
mail_ini_dirs() {
  local d
  for d in /etc/php/*/cli/conf.d; do [ -d "$d" ] && echo "$d"; done
  return 0
}

chk_mail() {
  local why d
  [ -L "$MAIL_LINK" ] && [ "$(readlink "$MAIL_LINK")" = "$BIN" ] || { echo "$MAIL_LINK is not a link to $BIN"; return 1; }
  for d in $(mail_ini_dirs); do
    mail_ini | file_matches "$d/$MAIL_INI" 0644 root:root || { echo "$d/$MAIL_INI differs"; return 1; }
  done
  dir_ok "$MAIL_STATE" 700 root:root || { echo "$MAIL_STATE"; return 1; }
  file_matches "$MAIL_BIN" 0755 root:root <"$MAIL_SRC" || { echo "mail-install differs"; return 1; }
  file_matches "/etc/systemd/system/$MAIL_UNIT" 0644 root:root <"$UNIT_DIR/$MAIL_UNIT" || { echo "$MAIL_UNIT differs"; return 1; }
  why=$(HOSTASHI_MAIL_STATE_DIR=$MAIL_STATE "$MAIL_SRC" check) || { echo "$why"; return 1; }
}
do_mail() {
  local rc why d
  install -d -m 0755 -o root -g root "${MAIL_LINK%/*}" || return 1
  ln -sfn "$BIN" "$MAIL_LINK" || return 1
  for d in $(mail_ini_dirs); do
    mail_ini | write_file "$d/$MAIL_INI" 0644 root:root
    [ $? -le 1 ] || return 1
  done
  install -d -m 0755 -o root -g root "${MAIL_BIN%/*}" || return 1
  install -d -m 0700 -o root -g root "$MAIL_STATE" || return 1
  write_file "$MAIL_BIN" 0755 root:root <"$MAIL_SRC"; [ $? -le 1 ] || return 1
  write_file "/etc/systemd/system/$MAIL_UNIT" 0644 root:root <"$UNIT_DIR/$MAIL_UNIT"; rc=$?
  [ "$rc" -le 1 ] || return 1
  if [ "$rc" != 1 ]; then systemctl daemon-reload >>"$LOG" 2>&1 || return 1; fi
  [ "$(mail_state)" = on ] || return 0
  HOSTASHI_MAIL_STATE_DIR=$MAIL_STATE "$MAIL_BIN" check >/dev/null && return 0
  # A changed main.cf or host name needs no package: repair without apt
  # first, since an upgrade of the hostashi package runs with --no-apt
  # while dpkg holds the lock.
  HOSTASHI_MAIL_STATE_DIR=$MAIL_STATE "$MAIL_BIN" repair >>"$LOG" 2>&1 || true
  why=$(HOSTASHI_MAIL_STATE_DIR=$MAIL_STATE "$MAIL_BIN" check) && return 0
  [ "$NO_APT" = no ] || { log "Postfix needs packages ($why) and --no-apt is set: install them with apt-get, then run the installer again"; return 1; }
  HOSTASHI_MAIL_STATE_DIR=$MAIL_STATE "$MAIL_BIN" install 2>&1 | tee -a "$LOG" | grep -E 'cannot' >&2
  [ "${PIPESTATUS[0]}" = 0 ] || return 1
}

# Node.js from the official nodejs.org builds (ADR-0054). The step only
# sets up the unit hostashi-node-install@.service, its log directory and
# /opt/hostashi/node; the panel starts the unit when an admin installs a
# line, and `hostashi node-install` checks the pinned SHA-256.
NODE_DIR=/opt/hostashi/node
NODE_UNIT=hostashi-node-install@.service
NODE_LOGS=/var/lib/hostashi-agent/node-install
# The apps' output, <site>/app.log, opened by systemd for the units
# hostashi-node@<site>, hostashi-app@<site> (ADR-0054) and hostashi-python@<site>
# (ADR-0061); venv.log of hostashi-python-venv@<site>.
APP_LOGS=/var/log/hostashi/app
# The pinned WP-CLI phar (ADR-0069): hostashi-wpcli-install.service writes
# /opt/hostashi/wp-cli/<version>/wp-cli.phar when a site installs WordPress.
WPCLI_DIR=/opt/hostashi/wp-cli

chk_node() {
  dir_ok "${NODE_DIR%/*}" 755 root:root || { echo "${NODE_DIR%/*}"; return 1; }
  dir_ok "$NODE_DIR" 755 root:root || { echo "$NODE_DIR"; return 1; }
  dir_ok "$NODE_LOGS" 700 root:root || { echo "$NODE_LOGS"; return 1; }
  dir_ok "$APP_LOGS" 750 root:root || { echo "$APP_LOGS"; return 1; }
  dir_ok "$WPCLI_DIR" 755 root:root || { echo "$WPCLI_DIR"; return 1; }
  file_matches "/etc/systemd/system/$NODE_UNIT" 0644 root:root <"$UNIT_DIR/$NODE_UNIT" || { echo "$NODE_UNIT differs"; return 1; }
}
do_node() {
  local rc
  install -d -m 0755 -o root -g root "${NODE_DIR%/*}" "$NODE_DIR" || return 1
  install -d -m 0700 -o root -g root "$NODE_LOGS" || return 1
  install -d -m 0755 -o root -g root "${APP_LOGS%/*}" || return 1
  install -d -m 0750 -o root -g root "$APP_LOGS" || return 1
  install -d -m 0755 -o root -g root "$WPCLI_DIR" || return 1
  write_file "/etc/systemd/system/$NODE_UNIT" 0644 root:root <"$UNIT_DIR/$NODE_UNIT"; rc=$?
  [ "$rc" -le 1 ] || return 1
  if [ "$rc" = 0 ]; then systemctl daemon-reload >>"$LOG" 2>&1 || return 1; fi
}

# Python from the CPython builds of python-build-standalone (ADR-0061).
# Like Node.js, the step only sets up the unit
# hostashi-python-install@.service, its log directory and
# /opt/hostashi/python; the panel starts the unit when an admin installs a
# line, and `hostashi python-install` checks the pinned SHA-256.
PYTHON_DIR=/opt/hostashi/python
PYTHON_UNIT=hostashi-python-install@.service
PYTHON_LOGS=/var/lib/hostashi-agent/python-install

chk_python() {
  dir_ok "$PYTHON_DIR" 755 root:root || { echo "$PYTHON_DIR"; return 1; }
  dir_ok "$PYTHON_LOGS" 700 root:root || { echo "$PYTHON_LOGS"; return 1; }
  file_matches "/etc/systemd/system/$PYTHON_UNIT" 0644 root:root <"$UNIT_DIR/$PYTHON_UNIT" || { echo "$PYTHON_UNIT differs"; return 1; }
}
do_python() {
  local rc
  install -d -m 0755 -o root -g root "${PYTHON_DIR%/*}" "$PYTHON_DIR" || return 1
  install -d -m 0700 -o root -g root "$PYTHON_LOGS" || return 1
  write_file "/etc/systemd/system/$PYTHON_UNIT" 0644 root:root <"$UNIT_DIR/$PYTHON_UNIT"; rc=$?
  [ "$rc" -le 1 ] || return 1
  if [ "$rc" = 0 ]; then systemctl daemon-reload >>"$LOG" 2>&1 || return 1; fi
}

# Valkey from the distribution for the sites' object caches (ADR-0045). The
# agent runs one instance per site that turns the cache on, through the
# template hostashi-valkey@.service (step units). The package's own service
# would listen on 127.0.0.1:6379 for everyone: it is stopped and masked, so
# a package update cannot start it again.
VALKEY_PKGS=(valkey-server)
VALKEY_DEFAULT_UNIT=valkey-server.service

chk_valkey() {
  local p
  for p in "${VALKEY_PKGS[@]}"; do pkg_installed "$p" || { echo "$p not installed"; return 1; }; done
  [ "$(systemctl is-enabled "$VALKEY_DEFAULT_UNIT" 2>/dev/null)" = masked ] || { echo "$VALKEY_DEFAULT_UNIT is not masked"; return 1; }
  [ "$(systemctl is-active "$VALKEY_DEFAULT_UNIT" 2>/dev/null)" != active ] || { echo "$VALKEY_DEFAULT_UNIT is running"; return 1; }
}
do_valkey() {
  apt_install "${VALKEY_PKGS[@]}" || return 1
  systemctl disable --now "$VALKEY_DEFAULT_UNIT" >>"$LOG" 2>&1 || return 1
  systemctl mask "$VALKEY_DEFAULT_UNIT" >>"$LOG" 2>&1
}

# MariaDB from the distribution (ADR-0024). The package defaults stay: it
# listens on 127.0.0.1 only and root logs in only through the Unix socket
# (unix_socket), which is how the agent connects. No password is set. One
# file of ours turns LOAD DATA LOCAL off (ADR-0033); a change to it
# restarts MariaDB.
MARIADB_PKGS=(mariadb-server)
MARIADB_SRC=${HOSTASHI_MARIADB_SRC:-$HERE/mariadb}
MARIADB_CNF=/etc/mysql/mariadb.conf.d/90-hostashi.cnf

chk_mariadb() {
  local p
  for p in "${MARIADB_PKGS[@]}"; do pkg_installed "$p" || { echo "$p not installed"; return 1; }; done
  file_matches "$MARIADB_CNF" 0644 root:root <"$MARIADB_SRC/90-hostashi.cnf" || { echo "$MARIADB_CNF differs"; return 1; }
  [ "$(systemctl is-enabled mariadb.service 2>/dev/null)" = enabled ] || { echo "mariadb not enabled"; return 1; }
  [ "$(systemctl is-active mariadb.service 2>/dev/null)" = active ] || { echo "mariadb not running"; return 1; }
}
do_mariadb() {
  local rc
  apt_install "${MARIADB_PKGS[@]}" || return 1
  install -d -m 0755 -o root -g root "${MARIADB_CNF%/*}" || return 1
  write_file "$MARIADB_CNF" 0644 root:root <"$MARIADB_SRC/90-hostashi.cnf"
  rc=$?
  [ "$rc" -le 1 ] || return 1
  systemctl enable mariadb.service >>"$LOG" 2>&1 || return 1
  # write_file returns 0 when it changed the file.
  if [ "$rc" = 0 ]; then
    systemctl restart mariadb.service >>"$LOG" 2>&1
  else
    systemctl start mariadb.service >>"$LOG" 2>&1
  fi
}

# The web database tool (ADR-0038): Adminer's single file with all its
# drivers, pinned by its SHA-256 in packaging/adminer/SHA256SUMS, with
# Hostashi's index.php and tool.php that allow only one-time ticket logins
# and only the MySQL and PostgreSQL drivers (ADR-0051), and
# adminer.css with the panel's fonts for the panel's look. Its own
# PHP-FPM runs the distribution's PHP under hostashi-adminer, a system user
# without home and shell; the agent writes the tickets into a directory
# that systemd-tmpfiles creates at boot. nginx serves it on DB_TOOL_PORT.
DBTOOL_SRC=${HOSTASHI_DBTOOL_SRC:-$HERE/adminer}
DBTOOL_USER=hostashi-adminer
DBTOOL_DIR=/usr/share/hostashi/adminer
DBTOOL_FILES=(adminer.php index.php tool.php adminer.css
  fonts/sora-latin-600-normal.woff2 fonts/sora-latin-700-normal.woff2
  fonts/ibm-plex-sans-latin-400-normal.woff2 fonts/ibm-plex-sans-latin-500-normal.woff2
  fonts/ibm-plex-sans-latin-600-normal.woff2 fonts/ibm-plex-mono-latin-400-normal.woff2
  fonts/ibm-plex-mono-latin-500-normal.woff2)
DBTOOL_CONF=/etc/hostashi-adminer/php-fpm.conf
DBTOOL_TMPFILES=/etc/tmpfiles.d/hostashi-adminer.conf
DBTOOL_TICKETS=/run/hostashi-adminer/tickets
DBTOOL_SESSIONS=/run/hostashi-adminer/sessions
DBTOOL_UNIT=hostashi-adminer.service
DBTOOL_CHANGED=no

db_tool_port() { if [ "$NO_DB_TOOL" = yes ]; then echo 0; else echo "$DB_TOOL_PORT"; fi; }

# dbtool_php prints the distribution's PHP version, from the php-fpm
# package's dependency (php8.4-fpm on Debian 13, php8.5-fpm on Ubuntu 26.04).
dbtool_php() {
  dpkg-query -W -f='${Depends}' php-fpm 2>/dev/null | grep -oE 'php[0-9]+\.[0-9]+-fpm' | head -n1 | sed -e 's/^php//' -e 's/-fpm$//'
}
dbtool_unit() {
  local v
  v=$(dbtool_php)
  [ -n "$v" ] || { echo "no PHP-FPM version found (php-fpm package)" >&2; return 1; }
  sed "s/@VERSION@/$v/g" "$DBTOOL_SRC/$DBTOOL_UNIT"
}
# dbtool_pkgs prints the PHP extensions the tool needs beyond PHP_PKGS:
# pgsql for PostgreSQL servers (ADR-0051), by its versioned name like
# phpredis, so sury.org's php-pgsql never replaces the distribution's.
dbtool_pkgs() {
  local v
  v=$(dbtool_php)
  [ -n "$v" ] || { echo "no PHP-FPM version found (php-fpm package)" >&2; return 1; }
  echo "php$v-pgsql"
}
dbtool_pinned() { (cd "$DBTOOL_SRC" && sha256sum --quiet --strict -c SHA256SUMS) >/dev/null 2>&1; }

chk_dbtool() {
  local f unit
  if [ "$NO_DB_TOOL" = yes ]; then
    [ ! -e "/etc/systemd/system/$DBTOOL_UNIT" ] || { echo "$DBTOOL_UNIT installed, --no-db-tool given"; return 1; }
    [ ! -e "$DBTOOL_DIR" ] || { echo "$DBTOOL_DIR present, --no-db-tool given"; return 1; }
    return 0
  fi
  dbtool_pinned || { echo "adminer.php does not match its pinned SHA-256"; return 1; }
  f=$(dbtool_pkgs 2>&1) || { echo "$f"; return 1; }
  pkg_installed "$f" || { echo "$f not installed"; return 1; }
  getent passwd "$DBTOOL_USER" >/dev/null || { echo "user $DBTOOL_USER missing"; return 1; }
  [ "$(getent passwd "$DBTOOL_USER" | cut -d: -f7)" = /usr/sbin/nologin ] || { echo "$DBTOOL_USER has a login shell"; return 1; }
  dir_ok /usr/share/hostashi 755 root:root || { echo "/usr/share/hostashi"; return 1; }
  dir_ok "$DBTOOL_DIR" 755 root:root || { echo "$DBTOOL_DIR"; return 1; }
  dir_ok "$DBTOOL_DIR/fonts" 755 root:root || { echo "$DBTOOL_DIR/fonts"; return 1; }
  for f in "${DBTOOL_FILES[@]}"; do
    file_matches "$DBTOOL_DIR/$f" 0644 root:root <"$DBTOOL_SRC/$f" || { echo "$DBTOOL_DIR/$f differs"; return 1; }
  done
  dir_ok "${DBTOOL_CONF%/*}" 755 root:root || { echo "${DBTOOL_CONF%/*}"; return 1; }
  file_matches "$DBTOOL_CONF" 0644 root:root <"$DBTOOL_SRC/php-fpm.conf" || { echo "$DBTOOL_CONF differs"; return 1; }
  file_matches "$DBTOOL_TMPFILES" 0644 root:root <"$DBTOOL_SRC/hostashi-adminer.tmpfiles" || { echo "$DBTOOL_TMPFILES differs"; return 1; }
  dir_ok "$DBTOOL_TICKETS" 700 "$DBTOOL_USER:$DBTOOL_USER" || { echo "$DBTOOL_TICKETS"; return 1; }
  dir_ok "$DBTOOL_SESSIONS" 750 "root:$DBTOOL_USER" || { echo "$DBTOOL_SESSIONS"; return 1; }
  unit=$(dbtool_unit 2>&1) || { echo "$unit"; return 1; }
  printf '%s\n' "$unit" | file_matches "/etc/systemd/system/$DBTOOL_UNIT" 0644 root:root || { echo "$DBTOOL_UNIT differs"; return 1; }
  [ "$DBTOOL_CHANGED" = no ] || { echo "restart needed after a change"; return 1; }
  [ "$(systemctl is-enabled "$DBTOOL_UNIT" 2>/dev/null)" = enabled ] || { echo "$DBTOOL_UNIT not enabled"; return 1; }
  [ "$(systemctl is-active "$DBTOOL_UNIT" 2>/dev/null)" = active ] || { echo "$DBTOOL_UNIT not running"; return 1; }
}
do_dbtool() {
  local f unit rc
  if [ "$NO_DB_TOOL" = yes ]; then
    systemctl disable --now "$DBTOOL_UNIT" >>"$LOG" 2>&1
    rm -f "/etc/systemd/system/$DBTOOL_UNIT" "$DBTOOL_TMPFILES" "$DBTOOL_CONF" || return 1
    # The agent's files for external database servers (ADR-0041 addendum 1).
    rm -rf "$DBTOOL_DIR" /run/hostashi-adminer "${DBTOOL_CONF%/*}/servers" "/etc/systemd/system/$DBTOOL_UNIT.d" || return 1
    rmdir "${DBTOOL_CONF%/*}" 2>/dev/null
    systemctl daemon-reload >>"$LOG" 2>&1
    return 0
  fi
  dbtool_pinned || { log "dbtool: $DBTOOL_SRC/adminer.php does not match SHA256SUMS, not installing it"; return 1; }
  unit=$(dbtool_unit) || return 1
  f=$(dbtool_pkgs) || return 1
  if ! pkg_installed "$f"; then
    apt_install "$f" || return 1
    DBTOOL_CHANGED=yes
  fi
  if ! getent passwd "$DBTOOL_USER" >/dev/null; then
    adduser --system --group --no-create-home --home /nonexistent --shell /usr/sbin/nologin "$DBTOOL_USER" >>"$LOG" 2>&1 || return 1
  fi
  install -d -m 0755 -o root -g root /usr/share/hostashi "$DBTOOL_DIR" "$DBTOOL_DIR/fonts" "${DBTOOL_CONF%/*}" || return 1
  for f in "${DBTOOL_FILES[@]}"; do
    write_file "$DBTOOL_DIR/$f" 0644 root:root <"$DBTOOL_SRC/$f"; rc=$?
    [ "$rc" -le 1 ] || return 1
    [ "$rc" = 1 ] || DBTOOL_CHANGED=yes
  done
  write_file "$DBTOOL_CONF" 0644 root:root <"$DBTOOL_SRC/php-fpm.conf"; rc=$?
  [ "$rc" -le 1 ] || return 1
  [ "$rc" = 1 ] || DBTOOL_CHANGED=yes
  write_file "$DBTOOL_TMPFILES" 0644 root:root <"$DBTOOL_SRC/hostashi-adminer.tmpfiles"
  [ $? -le 1 ] || return 1
  systemd-tmpfiles --create "$DBTOOL_TMPFILES" >>"$LOG" 2>&1 || return 1
  printf '%s\n' "$unit" | write_file "/etc/systemd/system/$DBTOOL_UNIT" 0644 root:root; rc=$?
  [ "$rc" -le 1 ] || return 1
  [ "$rc" = 1 ] || DBTOOL_CHANGED=yes
  systemctl daemon-reload >>"$LOG" 2>&1 || return 1
  systemctl enable "$DBTOOL_UNIT" >>"$LOG" 2>&1 || return 1
  if [ "$DBTOOL_CHANGED" = yes ]; then
    systemctl restart "$DBTOOL_UNIT" >>"$LOG" 2>&1 || return 1
  else
    systemctl start "$DBTOOL_UNIT" >>"$LOG" 2>&1 || return 1
  fi
  DBTOOL_CHANGED=no
}

# restic from the distribution for the backups (ADR-0008), and the ssh
# client its SFTP backend starts. The backup timer is installed with the
# units but stays off until a backup target is set up.
BACKUP_PKGS=(restic openssh-client)

chk_backup() {
  local p
  for p in "${BACKUP_PKGS[@]}"; do pkg_installed "$p" || { echo "$p not installed"; return 1; }; done
}
do_backup() { apt_install "${BACKUP_PKGS[@]}"; }

# fail2ban from the distribution, on by default (ADR-0021): jails sshd,
# hostashi-panel (the panel's auth.failed lines) and recidive, all reading
# the journal, and hostashi-site-auth (failed site passwords, ADR-0066)
# reading nginx's server error log, banning through nftables (an IPv6
# address with its /64, unless the /64 holds an address of this server).
# python3-systemd is its journal backend, nftables its ban action; neither
# is pulled in without recommends.
F2B_SRC=${HOSTASHI_F2B_SRC:-$HERE/fail2ban}
F2B_PKGS=(fail2ban python3-systemd nftables)
F2B_FILES=(
  "fail2ban-hostashi.conf:/etc/fail2ban/fail2ban.d/hostashi.conf"
  "hostashi.conf:/etc/fail2ban/jail.d/hostashi.conf"
  "hostashi-panel.conf:/etc/fail2ban/filter.d/hostashi-panel.conf"
  "hostashi-wp-login.conf:/etc/fail2ban/filter.d/hostashi-wp-login.conf"
  "hostashi-nftables.conf:/etc/fail2ban/action.d/hostashi-nftables.conf"
)
F2B_JAILS=(sshd hostashi-panel hostashi-site-auth recidive)
F2B_CHANGED=no

chk_fail2ban() {
  local p f j jails
  for p in "${F2B_PKGS[@]}"; do pkg_installed "$p" || { echo "$p not installed"; return 1; }; done
  for f in "${F2B_FILES[@]}"; do
    file_matches "${f#*:}" 0644 root:root <"$F2B_SRC/${f%%:*}" || { echo "${f#*:} differs"; return 1; }
  done
  [ "$F2B_CHANGED" = no ] || { echo "reload needed after a change"; return 1; }
  [ "$(systemctl is-enabled fail2ban.service 2>/dev/null)" = enabled ] || { echo "fail2ban not enabled"; return 1; }
  [ "$(systemctl is-active fail2ban.service 2>/dev/null)" = active ] || { echo "fail2ban not running"; return 1; }
  jails=$(fail2ban-client status 2>/dev/null | sed -n 's/.*Jail list:[[:space:]]*//p') || { echo "fail2ban does not answer"; return 1; }
  for j in "${F2B_JAILS[@]}"; do
    grep -qE "(^|[ ,])$j(,|$)" <<<"$jails" || { echo "jail $j not running"; return 1; }
  done
}
do_fail2ban() {
  local f rc
  apt_install "${F2B_PKGS[@]}" || return 1
  for f in "${F2B_FILES[@]}"; do
    write_file "${f#*:}" 0644 root:root <"$F2B_SRC/${f%%:*}"; rc=$?
    [ "$rc" -le 1 ] || return 1
    [ "$rc" = 0 ] && F2B_CHANGED=yes
  done
  # hostashi-site-auth needs its log before nginx first writes to it.
  if [ ! -e /var/log/nginx/hostashi/error.log ]; then
    install -d -m 0750 -o root -g root /var/log/nginx/hostashi && install -m 0640 -o root -g root /dev/null /var/log/nginx/hostashi/error.log || return 1
  fi
  # A broken file must not take down a running fail2ban.
  fail2ban-client -t >>"$LOG" 2>&1 || { log "fail2ban configuration test failed"; return 1; }
  systemctl enable fail2ban.service >>"$LOG" 2>&1 || return 1
  if [ "$F2B_CHANGED" = yes ] && [ "$(systemctl is-active fail2ban.service 2>/dev/null)" = active ]; then
    systemctl restart fail2ban.service >>"$LOG" 2>&1 || return 1
  else
    systemctl start fail2ban.service >>"$LOG" 2>&1 || return 1
  fi
  F2B_CHANGED=no
  # The server needs a moment before it answers on its socket.
  local _i
  for _i in $(seq 1 20); do fail2ban-client ping >/dev/null 2>&1 && break; sleep 0.5; done
}

# nftables firewall, on by default (ADR-0033). Hostashi owns one table,
# inet hostashi, and touches nothing else (see packaging/firewall). Inbound
# is dropped except established traffic, loopback, the ICMP that IPv4 and
# IPv6 need, DHCP replies, every SSH port, the web (TCP 80, TCP and UDP 443)
# and the panel port (TCP and UDP for HTTP/3). Outbound stays open.
#
# Lockout protection: the SSH ports are the ones `sshd -T` names, plus the
# local port of every SSH session that is open right now (ss) and of the
# session running this installer (SSH_CONNECTION), so the admin's own
# session is never cut off. Without any SSH port the step refuses.
# --firewall-allow opens more ports. Like the other options it has to be
# given on every run; a run without it closes the port again.
# --no-firewall removes the table, the rules file and the unit.
FW_SRC=${HOSTASHI_FW_SRC:-$HERE/firewall}
FW_FILE=/etc/hostashi/firewall.nft
FW_UNIT=hostashi-firewall.service
FW_CHANGED=no
# The panel's rules (ADR-0034): the agent owns this file, the installer only
# creates it empty once, so a re-run keeps the panel's rules.
FW_PANEL_DIR=${HOSTASHI_FW_PANEL_DIR:-/var/lib/hostashi-agent/firewall}
FW_PANEL_FILE=$FW_PANEL_DIR/panel.nft
# The apps' loopback ports and their users (ADR-0054), also the agent's.
FW_APPS_FILE=$FW_PANEL_DIR/apps.nft

# fw_valid PORT/PROTO: a port from 1 to 65535 and tcp or udp.
fw_valid() {
  [[ "$1" =~ ^([1-9][0-9]{0,4})/(tcp|udp)$ ]] && [ "${BASH_REMATCH[1]}" -le 65535 ]
}

# fw_ssh_ports prints every port SSH must stay reachable on, one per line.
fw_ssh_ports() {
  /usr/sbin/sshd -T 2>/dev/null | awk '$1 == "port" { print $2 }'
  # Local address of each established connection of an sshd process
  # (sshd-session since OpenSSH 10), e.g. 192.0.2.1:22 or [2001:db8::1]:22.
  ss -Htnp state established 2>/dev/null | awk '/"sshd/ { n = split($3, a, ":"); print a[n] }'
  if [ -n "${SSH_CONNECTION:-}" ]; then
    # shellcheck disable=SC2086 # four fields: client ip, client port, server ip, server port
    set -- $SSH_CONNECTION
    [ $# -eq 4 ] && echo "$4"
  fi
}

# fw_ports PROTO prints the open ports of PROTO, sorted and comma-separated.
fw_ports() {
  local a
  {
    if [ "$1" = tcp ]; then fw_ssh_ports; echo 80; fi
    echo 443
    echo "$PANEL_PORT"
    if [ "$1" = tcp ] && [ "$NO_DB_TOOL" = no ]; then echo "$DB_TOOL_PORT"; fi
    for a in "${FW_ALLOW[@]}"; do [ "${a#*/}" = "$1" ] && echo "${a%/*}"; done
  } | grep -E '^[0-9]+$' | sort -nu | paste -sd, - | sed 's/,/, /g'
}

# fw_panel_ports prints the ports of the panel allowlist: the panel and the
# database tool, which is served for the same users (ADR-0038).
fw_panel_ports() {
  {
    [ "$PANEL_PORT" = 443 ] || echo "$PANEL_PORT"
    [ "$NO_DB_TOOL" = yes ] || echo "$DB_TOOL_PORT"
  } | paste -sd, - | sed 's/,/, /g'
}

# fw_render prints the rules file; it fails without an SSH port.
fw_render() {
  local ssh
  ssh=$(fw_ssh_ports | grep -E '^[0-9]+$' | sort -nu | paste -sd, - | sed 's/,/, /g')
  [ -n "$ssh" ] || { echo "no SSH port found (sshd -T), refusing to lock SSH out" >&2; return 1; }
  # On 443 the panel shares the sites' port: the packet filter cannot tell
  # them apart, so panel_ports stays empty and nginx enforces the panel
  # allowlist (ADR-0042). The database tool keeps its own port there.
  local ports panel
  ports=$(fw_panel_ports)
  panel=(-e "s/@PANEL@/$ports/")
  [ -n "$ports" ] || panel=(-e "/@PANEL@/d")
  sed -e "s/@TCP@/$(fw_ports tcp)/" -e "s/@UDP@/$(fw_ports udp)/" -e "s/@SSH@/$ssh/" \
    "${panel[@]}" -e "s#@PANEL_FILE@#$FW_PANEL_FILE#" -e "s#@APPS_FILE@#$FW_APPS_FILE#" "$FW_SRC/hostashi.nft"
}

# fw_panel_file creates the panel's rules file if it is missing.
fw_panel_file() {
  install -d -m 0700 -o root -g root "$FW_PANEL_DIR" || return 1
  if [ ! -f "$FW_APPS_FILE" ]; then
    printf '# Written by the Hostashi agent: the apps of Node.js sites (ADR-0054).\n' >"$FW_APPS_FILE.new" &&
      chmod 0600 "$FW_APPS_FILE.new" && mv -f "$FW_APPS_FILE.new" "$FW_APPS_FILE" || return 1
  fi
  [ -f "$FW_PANEL_FILE" ] && return 0
  printf '# Written by the Hostashi agent from the panel (ADR-0034).\n' >"$FW_PANEL_FILE.new" &&
    chmod 0600 "$FW_PANEL_FILE.new" && mv -f "$FW_PANEL_FILE.new" "$FW_PANEL_FILE"
}

chk_firewall() {
  local rules
  if [ "$NO_FIREWALL" = yes ]; then
    [ ! -e "/etc/systemd/system/$FW_UNIT" ] || { echo "firewall unit installed, --no-firewall given"; return 1; }
    [ ! -e "$FW_FILE" ] || { echo "firewall rules present, --no-firewall given"; return 1; }
    ! nft list table inet hostashi >/dev/null 2>&1 || { echo "table inet hostashi loaded, --no-firewall given"; return 1; }
    return 0
  fi
  pkg_installed nftables || { echo "nftables not installed"; return 1; }
  rules=$(fw_render 2>&1) || { echo "$rules"; return 1; }
  [ -f "$FW_PANEL_FILE" ] || { echo "$FW_PANEL_FILE missing"; return 1; }
  [ -f "$FW_APPS_FILE" ] || { echo "$FW_APPS_FILE missing"; return 1; }
  file_matches "/etc/systemd/system/$FW_UNIT" 0644 root:root <"$FW_SRC/$FW_UNIT" || { echo "firewall unit differs"; return 1; }
  printf '%s\n' "$rules" | file_matches "$FW_FILE" 0644 root:root || { echo "firewall rules differ"; return 1; }
  [ "$FW_CHANGED" = no ] || { echo "reload needed after a change"; return 1; }
  [ "$(systemctl is-enabled "$FW_UNIT" 2>/dev/null)" = enabled ] || { echo "firewall not enabled"; return 1; }
  [ "$(systemctl is-active "$FW_UNIT" 2>/dev/null)" = active ] || { echo "firewall not running"; return 1; }
  nft list table inet hostashi >/dev/null 2>&1 || { echo "table inet hostashi not loaded"; return 1; }
}
do_firewall() {
  local rules rc tmp
  if [ "$NO_FIREWALL" = yes ]; then
    # Stopping the unit deletes the table (ExecStop).
    systemctl disable --now "$FW_UNIT" >>"$LOG" 2>&1
    rm -f "/etc/systemd/system/$FW_UNIT" "$FW_FILE" || return 1
    systemctl daemon-reload >>"$LOG" 2>&1 || return 1
    if nft list table inet hostashi >/dev/null 2>&1; then nft delete table inet hostashi >>"$LOG" 2>&1 || return 1; fi
    return 0
  fi
  apt_install nftables || return 1
  rules=$(fw_render 2>>"$LOG") || { log "no SSH port found, the firewall was not set up"; return 1; }
  fw_panel_file || return 1
  # nft checks the rules before anything is written or loaded.
  tmp=$(mktemp) || return 1
  printf '%s\n' "$rules" >"$tmp"
  if ! nft -c -f "$tmp" >>"$LOG" 2>&1; then rm -f "$tmp"; log "firewall rules do not load"; return 1; fi
  rm -f "$tmp"
  write_file "/etc/systemd/system/$FW_UNIT" 0644 root:root <"$FW_SRC/$FW_UNIT"; rc=$?
  [ "$rc" -le 1 ] || return 1
  if [ "$rc" = 0 ]; then FW_CHANGED=yes; systemctl daemon-reload >>"$LOG" 2>&1 || return 1; fi
  printf '%s\n' "$rules" | write_file "$FW_FILE" 0644 root:root; rc=$?
  [ "$rc" -le 1 ] || return 1
  [ "$rc" = 0 ] && FW_CHANGED=yes
  systemctl enable "$FW_UNIT" >>"$LOG" 2>&1 || return 1
  if [ "$FW_CHANGED" = yes ] && [ "$(systemctl is-active "$FW_UNIT" 2>/dev/null)" = active ]; then
    systemctl reload "$FW_UNIT" >>"$LOG" 2>&1 || return 1
  else
    systemctl start "$FW_UNIT" >>"$LOG" 2>&1 || return 1
  fi
  # A flushed ruleset leaves the unit active without the table.
  nft list table inet hostashi >/dev/null 2>&1 || systemctl restart "$FW_UNIT" >>"$LOG" 2>&1 || return 1
  FW_CHANGED=no
}

# Security updates, on by default (ADR-0033): unattended-upgrades from the
# distribution installs updates from the security archive only, every day,
# and never reboots. The package's own files stay; ours sorts after them and
# replaces the origin list (see packaging/apt). The per-site PHP masters
# are not restarted by the PHP package, so a dpkg hook restarts the ones
# that still run a replaced binary or library.
APT_SRC=${HOSTASHI_APT_SRC:-$HERE/apt}
UU_FILE=/etc/apt/apt.conf.d/52hostashi-unattended-upgrades
PHP_HOOK_FILE=/etc/apt/apt.conf.d/80hostashi-php-restart
PHP_HOOK_BIN=/usr/local/lib/hostashi/php-restart
UU_TIMERS=(apt-daily.timer apt-daily-upgrade.timer)
# AUTO_FILE adds the suite stable of the Hostashi repository to the origins
# (internal/updates.AutoFile). The pin lets this repository provide the
# hostashi package only; the package's postinst keeps a database copy, sets
# up and waits for the panel.
AUTO_FILE=/etc/apt/apt.conf.d/53hostashi-auto-update

# auto_wanted: --auto-update, or a server set up before the panel's switch
# whose UU_FILE still names the suite stable; do_updates moves it to
# AUTO_FILE.
auto_wanted() { [ "$AUTO_UPDATE" = yes ] || grep -F '"origin=Hostashi,codename=stable"' "$UU_FILE" >/dev/null 2>&1; }

# uu_origins prints the security origins of the running distribution.
# shellcheck disable=SC2016 # ${distro_codename} is for unattended-upgrades
uu_origins() {
  case "$OS_ID" in
    debian) printf '\t"origin=Debian,codename=${distro_codename}-security,label=Debian-Security";\n';;
    ubuntu) printf '\t"origin=Ubuntu,archive=${distro_codename}-security";\n'
            printf '\t"origin=UbuntuESMApps,archive=${distro_codename}-apps-security";\n'
            printf '\t"origin=UbuntuESM,archive=${distro_codename}-infra-security";\n';;
    *) return 1;;
  esac
  # More PHP versions come from sury.org (ADR-0019), which has no separate
  # security archive: every update there is a fix of an installed version.
  # The pin keeps the default PHP on the distribution, also for
  # unattended-upgrades. Without the source this origin matches nothing.
  printf '\t"origin=deb.sury.org,archive=${distro_codename}";\n'
  # The PostgreSQL client tools from apt.postgresql.org (ADR-0051): the same,
  # and the pin keeps everything but the client packages away.
  printf '\t"origin=apt.postgresql.org,archive=${distro_codename}-pgdg";\n'
  # The pinned Node.js and CPython releases (ADR-0077): data only, signed
  # with their own key, always on. Without the source it matches nothing.
  printf '\t"origin=Hostashi,codename=runtimes";\n'
  # New Hostashi versions come from AUTO_FILE, which --auto-update writes
  # and the panel's switch writes or removes (ADR-0050).
}
uu_render() {
  local origins
  origins=$(uu_origins) || return 1
  awk -v o="$origins" '$0 == "@ORIGINS@" { print o; next } { print }' "$APT_SRC/52hostashi-unattended-upgrades"
}

chk_updates() {
  local t
  pkg_installed unattended-upgrades || { echo "unattended-upgrades not installed"; return 1; }
  uu_render | file_matches "$UU_FILE" 0644 root:root || { echo "unattended-upgrades settings differ"; return 1; }
  [ "$AUTO_UPDATE" = no ] || file_matches "$AUTO_FILE" 0644 root:root <"$APT_SRC/53hostashi-auto-update" || { echo "automatic Hostashi updates are off"; return 1; }
  file_matches "$PHP_HOOK_FILE" 0644 root:root <"$APT_SRC/80hostashi-php-restart" || { echo "PHP restart hook differs"; return 1; }
  local d=${PHP_HOOK_BIN%/*}
  dir_ok "$d" 755 root:root || { echo "$d"; return 1; }
  file_matches "$PHP_HOOK_BIN" 0755 root:root <"$APT_SRC/php-restart" || { echo "PHP restart script differs"; return 1; }
  for t in "${UU_TIMERS[@]}"; do
    [ "$(systemctl is-enabled "$t" 2>/dev/null)" = enabled ] || { echo "$t not enabled"; return 1; }
  done
}
do_updates() {
  local t
  apt_install unattended-upgrades || return 1
  if auto_wanted; then
    write_file "$AUTO_FILE" 0644 root:root <"$APT_SRC/53hostashi-auto-update"
    [ $? -le 1 ] || return 1
  fi
  uu_render | write_file "$UU_FILE" 0644 root:root
  [ $? -le 1 ] || return 1
  install -d -m 0755 -o root -g root "${PHP_HOOK_BIN%/*}" || return 1
  write_file "$PHP_HOOK_BIN" 0755 root:root <"$APT_SRC/php-restart"
  [ $? -le 1 ] || return 1
  write_file "$PHP_HOOK_FILE" 0644 root:root <"$APT_SRC/80hostashi-php-restart"
  [ $? -le 1 ] || return 1
  for t in "${UU_TIMERS[@]}"; do systemctl enable --now "$t" >>"$LOG" 2>&1 || return 1; done
}

# The apt suite runtimes (ADR-0077): the package hostashi-runtimes brings
# newer patch releases of the pinned Node.js and CPython lines as signed
# data, /usr/share/hostashi/runtimes.json. Only on servers set up from the
# hostashi package (HOSTASHI_SOURCES, written by packaging/get/install.sh):
# the source uses the same address with the suite runtimes and the key the
# package ships; the pin lets the suite provide hostashi-runtimes only.
# unattended-upgrades upgrades it (uu_origins). An upgrade from the package
# runs with --no-apt and cannot install it: runtimes_later starts
# RUNTIMES_UNIT, which installs it once dpkg is done, and the daily
# RUNTIMES_TIMER tries again where that failed.
HOSTASHI_SOURCES=/etc/apt/sources.list.d/hostashi.sources
RUNTIMES_SOURCES=/etc/apt/sources.list.d/hostashi-runtimes.sources
RUNTIMES_PIN=/etc/apt/preferences.d/00hostashi-runtimes
RUNTIMES_KEYRING=/usr/share/keyrings/hostashi-runtimes-keyring.asc
RUNTIMES_UNIT=hostashi-runtimes-install.service
RUNTIMES_TIMER=hostashi-runtimes-install.timer

runtimes_uri() { awk '$1 == "URIs:" { print $2; exit }' "$HOSTASHI_SOURCES" 2>/dev/null; }
runtimes_sources() {
  local uri
  uri=$(runtimes_uri)
  [ -n "$uri" ] || return 1
  printf '# Hostashi runtime pins (ADR-0077), signed with their own key.\nTypes: deb\nURIs: %s\nSuites: runtimes\nComponents: main\nSigned-By: %s\n' "$uri" "$RUNTIMES_KEYRING"
}

chk_runtimes() {
  [ -f "$HOSTASHI_SOURCES" ] || return 0
  [ -f "$RUNTIMES_KEYRING" ] || { echo "$RUNTIMES_KEYRING missing (upgrade the hostashi package)"; return 1; }
  runtimes_sources | file_matches "$RUNTIMES_SOURCES" 0644 root:root || { echo "runtimes source differs"; return 1; }
  file_matches "$RUNTIMES_PIN" 0644 root:root <"$APT_SRC/00hostashi-runtimes" || { echo "runtimes pin differs"; return 1; }
  file_matches "/etc/systemd/system/$RUNTIMES_UNIT" 0644 root:root <"$UNIT_DIR/$RUNTIMES_UNIT" || { echo "$RUNTIMES_UNIT differs"; return 1; }
  file_matches "/etc/systemd/system/$RUNTIMES_TIMER" 0644 root:root <"$UNIT_DIR/$RUNTIMES_TIMER" || { echo "$RUNTIMES_TIMER differs"; return 1; }
  [ "$(systemctl is-enabled "$RUNTIMES_TIMER" 2>/dev/null)" = enabled ] || { echo "$RUNTIMES_TIMER not enabled"; return 1; }
  # With --no-apt the timer installs the package later.
  [ "$NO_APT" = yes ] || pkg_installed hostashi-runtimes || { echo "hostashi-runtimes not installed"; return 1; }
}

# runtimes_later starts RUNTIMES_UNIT without waiting for it when apt was
# not allowed (an upgrade of the hostashi package) and hostashi-runtimes is
# missing. The unit fetches the suite's list, and its apt-get waits for
# the lock that dpkg holds, so the package arrives right after the upgrade
# instead of at the next run of RUNTIMES_TIMER. The step itself passes with
# --no-apt, so this runs after the steps, on every upgrade until it is there.
runtimes_later() {
  [ "$NO_APT" = yes ] && [ -f "$RUNTIMES_SOURCES" ] && [ -f "/etc/systemd/system/$RUNTIMES_UNIT" ] || return 0
  ! pkg_installed hostashi-runtimes || return 0
  if systemctl start --no-block "$RUNTIMES_UNIT" >>"$LOG" 2>&1; then
    echo "hostashi-runtimes: installing it in the background (journalctl -u $RUNTIMES_UNIT)"
  else
    log "WARNING: could not start $RUNTIMES_UNIT; $RUNTIMES_TIMER installs hostashi-runtimes later"
  fi
}
do_runtimes() {
  local rc reload=no
  [ -f "$RUNTIMES_KEYRING" ] || { log "$RUNTIMES_KEYRING is missing: upgrade the hostashi package first"; return 1; }
  runtimes_sources | write_file "$RUNTIMES_SOURCES" 0644 root:root
  [ $? -le 1 ] || return 1
  write_file "$RUNTIMES_PIN" 0644 root:root <"$APT_SRC/00hostashi-runtimes"
  [ $? -le 1 ] || return 1
  write_file "/etc/systemd/system/$RUNTIMES_UNIT" 0644 root:root <"$UNIT_DIR/$RUNTIMES_UNIT"; rc=$?
  [ "$rc" -le 1 ] || return 1
  [ "$rc" = 1 ] || reload=yes
  write_file "/etc/systemd/system/$RUNTIMES_TIMER" 0644 root:root <"$UNIT_DIR/$RUNTIMES_TIMER"; rc=$?
  [ "$rc" -le 1 ] || return 1
  [ "$rc" = 1 ] || reload=yes
  if [ "$reload" = yes ]; then systemctl daemon-reload >>"$LOG" 2>&1 || return 1; fi
  systemctl enable --now "$RUNTIMES_TIMER" >>"$LOG" 2>&1 || return 1
  [ "$NO_APT" = yes ] || apt_install hostashi-runtimes
}

# php_later starts PHP_EXT_UNIT without waiting for it when apt was not
# allowed (an upgrade of the hostashi package) and PHP extension packages
# are missing that this Hostashi added (ADR-0019 Addendum 1): Imagick for
# the distribution's PHP, new packages for the versions from sury.org. Its
# apt-get waits for the lock that dpkg holds. The steps pass with
# --no-apt, so this runs after them, on every upgrade until nothing is
# missing.
php_later() {
  local miss
  [ "$NO_APT" = yes ] && [ -x "$PHP_INSTALL_BIN" ] && [ -f "/etc/systemd/system/$PHP_EXT_UNIT" ] || return 0
  miss=$(HOSTASHI_STATE_DIR=$STATE_DIR "$PHP_INSTALL_BIN" missing 2>/dev/null)
  [ -n "$miss" ] || return 0
  if systemctl start --no-block "$PHP_EXT_UNIT" >>"$LOG" 2>&1; then
    echo "PHP extensions: installing $(tr '\n' ' ' <<<"$miss")in the background (journalctl -u $PHP_EXT_UNIT)"
  else
    log "WARNING: could not start $PHP_EXT_UNIT; run it once apt is done: systemctl start $PHP_EXT_UNIT"
  fi
}

php_unit() { sed "s/@VERSION@/$1/g" "$UNIT_DIR/hostashi-php@.service"; }
php_socket() { sed "s/@VERSION@/$1/g" "$UNIT_DIR/hostashi-php@.socket"; }

chk_units() {
  local u
  for u in hostashi-agent.service hostashi.service hostashi-panel.socket hostashi-backup.service hostashi-backup.timer hostashi-backup-test.service hostashi-backup-site@.service hostashi-restore@.service hostashi-import@.service hostashi-cpscan@.service hostashi-instance-import.service hostashi-instance-files@.service hostashi-dbjob@.service hostashi-valkey@.service hostashi-node@.service hostashi-app@.service hostashi-python@.service hostashi-python-venv@.service hostashi-deploy@.service hostashi-build@.service hostashi-scan@.service hostashi-scan.slice hostashi-files@.service hostashi-files@.socket hostashi-wpcli-install.service hostashi-wp@.service hostashi-wp-task@.service hostashi-typo3-task@.service hostashi-pagecache-purge@.path hostashi-pagecache-purge@.service hostashi-mail.socket hostashi-mail@.service; do
    file_matches "/etc/systemd/system/$u" 0644 root:root <"$UNIT_DIR/$u" || { echo "$u differs"; return 1; }
  done
  dir_ok "$(dirname "$NGINX_DROPIN")" 755 root:root || { echo "nginx drop-in directory"; return 1; }
  file_matches "$NGINX_DROPIN" 0644 root:root <"$UNIT_DIR/nginx-hostashi.conf" || { echo "nginx drop-in differs"; return 1; }
  dir_ok "$(dirname "$MARIADB_DROPIN")" 755 root:root || { echo "mariadb drop-in directory"; return 1; }
  file_matches "$MARIADB_DROPIN" 0644 root:root <"$UNIT_DIR/mariadb-hostashi.conf" || { echo "mariadb drop-in differs"; return 1; }
  local v
  for v in "${PHP_VERSIONS[@]}"; do
    php_unit "$v" | file_matches "/etc/systemd/system/hostashi-php-$v@.service" 0644 root:root || { echo "PHP $v unit differs"; return 1; }
    php_socket "$v" | file_matches "/etc/systemd/system/hostashi-php-$v@.socket" 0644 root:root || { echo "PHP $v socket differs"; return 1; }
  done
}
do_units() {
  local u
  for u in hostashi-agent.service hostashi.service hostashi-panel.socket hostashi-backup.service hostashi-backup.timer hostashi-backup-test.service hostashi-backup-site@.service hostashi-restore@.service hostashi-import@.service hostashi-cpscan@.service hostashi-instance-import.service hostashi-instance-files@.service hostashi-dbjob@.service hostashi-valkey@.service hostashi-node@.service hostashi-app@.service hostashi-python@.service hostashi-python-venv@.service hostashi-deploy@.service hostashi-build@.service hostashi-scan@.service hostashi-scan.slice hostashi-files@.service hostashi-files@.socket hostashi-wpcli-install.service hostashi-wp@.service hostashi-wp-task@.service hostashi-typo3-task@.service hostashi-pagecache-purge@.path hostashi-pagecache-purge@.service hostashi-mail.socket hostashi-mail@.service; do
    write_file "/etc/systemd/system/$u" 0644 root:root <"$UNIT_DIR/$u"
    [ $? -le 1 ] || return 1
  done
  install -d -m 0755 -o root -g root "$(dirname "$NGINX_DROPIN")" || return 1
  write_file "$NGINX_DROPIN" 0644 root:root <"$UNIT_DIR/nginx-hostashi.conf"
  case $? in
    0) NGINX_DROPIN_CHANGED=yes ;;
    1) ;;
    *) return 1 ;;
  esac
  install -d -m 0755 -o root -g root "$(dirname "$MARIADB_DROPIN")" || return 1
  write_file "$MARIADB_DROPIN" 0644 root:root <"$UNIT_DIR/mariadb-hostashi.conf"
  [ $? -le 1 ] || return 1
  local v
  for v in "${PHP_VERSIONS[@]}"; do
    php_unit "$v" | write_file "/etc/systemd/system/hostashi-php-$v@.service" 0644 root:root
    [ $? -le 1 ] || return 1
    php_socket "$v" | write_file "/etc/systemd/system/hostashi-php-$v@.socket" 0644 root:root
    [ $? -le 1 ] || return 1
  done
  CONFIG_CHANGED=yes
  systemctl daemon-reload >>"$LOG" 2>&1
}

# unit_state prints a unit's state once it has settled. The agent reloads
# nginx when it starts and again when the panel sends the sites, and systemd
# reports such a unit as "reloading" (or "activating" during a restart) for
# a moment; read at that moment, a healthy nginx failed the upgrade
# (1.10.0 -> 1.11.0). A unit that stays in a transition is reported as is.
unit_state() {
  local s _i
  for _i in $(seq 1 "${HOSTASHI_SETTLE_SECONDS:-30}"); do
    s=$(systemctl is-active "$1" 2>/dev/null)
    case $s in
      activating | deactivating | reloading | refreshing) sleep 1 ;;
      *) break ;;
    esac
  done
  echo "$s"
}

chk_service() {
  local u
  for u in hostashi-agent.service hostashi.service nginx.service hostashi-panel.socket hostashi-mail.socket; do
    [ "$(systemctl is-enabled "$u" 2>/dev/null)" = enabled ] || { echo "$u not enabled"; return 1; }
    [ "$(unit_state "$u")" = active ] || { echo "$u not running"; return 1; }
  done
  # The agent puts nginx on its own config at start (first generation).
  [ -L /var/lib/hostashi-agent/web/current ] || { echo "nginx not on a Hostashi generation yet"; return 1; }
  [ "$BINARY_CHANGED" = no ] && [ "$CONFIG_CHANGED" = no ] || { echo "restart needed after a change"; return 1; }
}
do_service() {
  systemctl enable nginx.service hostashi-agent.service hostashi-panel.socket hostashi-mail.socket hostashi.service >>"$LOG" 2>&1 || return 1
  # A changed drop-in (such as LimitNOFILE) applies only when nginx starts
  # again; a reload keeps the old limits. Only an nginx that already runs on
  # a generation: on a first install the agent's first generation restarts
  # it anyway. This comes before the agent restarts: an agent that starts
  # while nginx restarts finds no live generation and restarts nginx a
  # second time.
  if [ "$NGINX_DROPIN_CHANGED" = yes ] && [ -L /var/lib/hostashi-agent/web/current ]; then
    systemctl try-restart nginx.service >>"$LOG" 2>&1 || return 1
  fi
  NGINX_DROPIN_CHANGED=no
  if [ "$BINARY_CHANGED" = yes ] || [ "$CONFIG_CHANGED" = yes ]; then
    systemctl stop hostashi.service >>"$LOG" 2>&1
    systemctl restart hostashi-panel.socket hostashi-mail.socket hostashi-agent.service >>"$LOG" 2>&1 || return 1
    systemctl start hostashi.service >>"$LOG" 2>&1 || return 1
  else
    systemctl start hostashi-panel.socket hostashi-mail.socket hostashi-agent.service hostashi.service >>"$LOG" 2>&1 || return 1
  fi
  BINARY_CHANGED=no CONFIG_CHANGED=no
  # Give the units a moment (the agent's first generation restarts nginx),
  # then the check verifies they stayed up.
  local _i
  for _i in 1 2 3 4 5 6 7 8 9 10; do
    [ -L /var/lib/hostashi-agent/web/current ] && break
    sleep 1
  done
  sleep 2
}

# ------------------------------------------------------------- quota
# Project quota on the root filesystem (ADR-0015, spike S8). A stock ext4
# root has neither the "project" nor the "quota" feature, and both can only
# be set while it is unmounted. So this step prepares the next boot: an
# initramfs hook runs e2fsck and tune2fs before the root is mounted, fstab and
# the kernel command line mount it with prjquota, and a unit switches on
# enforcement after boot (mounting alone may only count usage, S8 finding 3).
# One reboot; the installer never reboots by itself. Where this is not
# possible (another filesystem, no quota_v2 module, no known initramfs
# generator) the step changes nothing and warns: sites then get no disk limit.
#
# Two initramfs generators are supported: initramfs-tools (Debian 13) gets a
# hook and a local-premount script, dracut (the default since Ubuntu 25.10)
# gets a module whose pre-mount hook runs the same script. The script runs
# before the root is mounted and never blocks the boot.
#
# The initramfs must contain quota_v2 once the feature is set, otherwise the
# root mount fails (S8 finding 2). Both add it for every kernel and fail the
# initramfs build of a kernel that lacks it, so a kernel update stops with an
# error instead of producing an unbootable server.
ETC=${HOSTASHI_ETC:-/etc}
FSTAB=$ETC/fstab
QUOTA_HOOK=$ETC/initramfs-tools/hooks/hostashi-quota
QUOTA_PREMOUNT=$ETC/initramfs-tools/scripts/local-premount/hostashi-quota
QUOTA_UNIT=$ETC/systemd/system/hostashi-quota-enforce.service
QUOTA_GRUB=$ETC/default/grub.d/hostashi-quota.cfg
# dracut reads modules only from its own directory; the device to change is
# in the configuration under /etc, so the module itself never changes.
QUOTA_DRACUT_DIR=${HOSTASHI_DRACUT_MODULES:-/usr/lib/dracut/modules.d}/90hostashi-quota
QUOTA_DRACUT_SETUP=$QUOTA_DRACUT_DIR/module-setup.sh
QUOTA_DRACUT_HOOK=$QUOTA_DRACUT_DIR/hostashi-quota.sh
QUOTA_DRACUT_CONF=$ETC/dracut.conf.d/90-hostashi-quota.conf
BOOT_ID_FILE=${HOSTASHI_BOOT_ID:-/proc/sys/kernel/random/boot_id}
BOOT_DIR=${HOSTASHI_BOOT:-/boot}
QUOTA_PKGS=(quota)
# QUOTA: active, pending (prepared, reboot needed), needed, failed (prepared
# but not active after a reboot), unsupported, off (--no-quota).
# Q_INITRD: the initramfs generator, initramfs-tools or dracut ("" if none).
QUOTA="" QUOTA_WHY="" Q_DEV="" Q_FEATURES=no Q_MOUNTED=no Q_FSTAB=no Q_INITRD=""

has_quota_v2() {
  modinfo -k "$1" quota_v2 >/dev/null 2>&1 || grep -qw quota_v2 "/lib/modules/$1/modules.builtin" 2>/dev/null
}

# dracut conflicts with initramfs-tools, so at most one of them is installed.
# Ubuntu's dracut package ships an update-initramfs wrapper, which is why
# initramfs-tools is recognized by lsinitramfs as well.
quota_initrd() {
  if command -v dracut >/dev/null && command -v lsinitrd >/dev/null; then
    Q_INITRD=dracut
  elif command -v update-initramfs >/dev/null && command -v lsinitramfs >/dev/null; then
    Q_INITRD=initramfs-tools
  else
    Q_INITRD=""
  fi
}

# quota_boot_files: the files that make the initramfs set the features.
quota_boot_files() {
  case "$Q_INITRD" in
    dracut) echo "$QUOTA_DRACUT_SETUP" "$QUOTA_DRACUT_HOOK" "$QUOTA_DRACUT_CONF";;
    initramfs-tools) echo "$QUOTA_HOOK" "$QUOTA_PREMOUNT";;
  esac
}

quota_boot_files_present() {
  local f n=0
  for f in $(quota_boot_files); do [ -f "$f" ] || return 1; n=$((n + 1)); done
  [ "$n" -gt 0 ]
}

quota_detect() {
  QUOTA="" QUOTA_WHY="" Q_DEV="" Q_FEATURES=no Q_MOUNTED=no Q_FSTAB=no
  quota_initrd
  if [ "$NO_QUOTA" = yes ]; then QUOTA=off QUOTA_WHY="switched off with --no-quota"; return 0; fi
  local src fstype opts head feats inode kver prepared rootopts home hometarget
  # The sites live in /home (the default pool). The step prepares the root
  # file system only, so a /home of its own needs project quota by hand;
  # once it is mounted with it, the agent enforces the limits.
  home=${POOL_DIRS[0]}
  hometarget=$(findmnt -no TARGET -T "$home" 2>/dev/null)
  if [ -n "$hometarget" ] && [ "$hometarget" != / ]; then
    case ",$(findmnt -no OPTIONS "$hometarget" 2>/dev/null)," in
      *,prjquota,*) QUOTA=active QUOTA_WHY="$hometarget has project quota"; return 0;;
    esac
    QUOTA=unsupported
    QUOTA_WHY="$home is on its own file system ($hometarget, $(findmnt -no FSTYPE "$hometarget" 2>/dev/null || echo unknown)) without project quota; the installer prepares quota only on the root file system. Enable it by hand: https://hostashi.com/docs/Command-line/#storage-pools (ext4: tune2fs -O project,quota -Q prjquota while unmounted, then prjquota in /etc/fstab)"
    return 0
  fi
  src=$(findmnt -no SOURCE / 2>/dev/null) fstype=$(findmnt -no FSTYPE / 2>/dev/null) opts=$(findmnt -no OPTIONS / 2>/dev/null)
  if [ "$fstype" != ext4 ]; then
    QUOTA=unsupported QUOTA_WHY="the root filesystem is '${fstype:-unknown}', only ext4 is supported"; return 0
  fi
  Q_DEV=$(readlink -f "$src" 2>/dev/null || echo "$src")
  if [ ! -b "$Q_DEV" ]; then QUOTA=unsupported QUOTA_WHY="the root device '$src' is not a block device"; return 0; fi
  head=$(dumpe2fs -h "$Q_DEV" 2>/dev/null)
  feats=$(printf '%s\n' "$head" | sed -n 's/^Filesystem features: *//p')
  inode=$(printf '%s\n' "$head" | sed -n 's/^Inode size: *//p')
  case " $feats " in *" project "*) case " $feats " in *" quota "*) Q_FEATURES=yes;; esac;; esac
  case ",$opts," in *,prjquota,*) Q_MOUNTED=yes;; esac
  rootopts=$(awk '$2 == "/" && $1 !~ /^#/ {print $4}' "$FSTAB" 2>/dev/null)
  case ",$rootopts," in *,prjquota,*) Q_FSTAB=yes;; esac

  if [ "$Q_FEATURES" = yes ] && [ "$Q_MOUNTED" = yes ] && [ "$Q_FSTAB" = yes ] &&
    quota_boot_files_present && [ -f "$QUOTA_UNIT" ] && pkg_installed quota &&
    [ "$(systemctl is-enabled hostashi-quota-enforce.service 2>/dev/null)" = enabled ]; then
    QUOTA=active; return 0
  fi
  prepared=$(sed -n 's/^quota_prepared_boot=//p' "$STATE_FILE" 2>/dev/null | tail -n 1)
  if [ -n "$prepared" ]; then
    if [ "$prepared" = "$(cat "$BOOT_ID_FILE" 2>/dev/null)" ]; then
      QUOTA=pending QUOTA_WHY="prepared, a reboot activates it"; return 0
    fi
    if [ "$Q_FEATURES" = no ] || [ "$Q_MOUNTED" = no ]; then
      QUOTA=failed QUOTA_WHY="project quota was prepared but is not active after the reboot (features set: $Q_FEATURES, mounted with prjquota: $Q_MOUNTED). Check the boot messages of hostashi-quota (journalctl -b -k), or re-run with --no-quota"
      return 0
    fi
  fi

  kver=$(uname -r)
  if ! [ "${inode:-0}" -ge 256 ] 2>/dev/null; then
    QUOTA=unsupported QUOTA_WHY="the inode size of $Q_DEV is ${inode:-unknown}, project quota needs 256"; return 0
  fi
  if ! has_quota_v2 "$kver"; then
    QUOTA=unsupported QUOTA_WHY="kernel $kver has no quota_v2 module (Ubuntu: apt install linux-modules-extra-$kver)"; return 0
  fi
  if [ -z "$Q_INITRD" ]; then
    QUOTA=unsupported QUOTA_WHY="neither initramfs-tools nor dracut is installed"; return 0
  fi
  if [ "$(awk '$2 == "/" && $1 !~ /^#/' "$FSTAB" 2>/dev/null | wc -l)" != 1 ]; then
    QUOTA=unsupported QUOTA_WHY="expected exactly one entry for / in $FSTAB"; return 0
  fi
  QUOTA=needed
  if [ "$Q_FEATURES" = yes ] && [ "$Q_MOUNTED" = yes ]; then
    QUOTA_WHY="project quota is on, enforcement and the initramfs hook are not set up"
  else
    QUOTA_WHY="enable ext4 project quota on $Q_DEV (needs ONE reboot afterwards)"
  fi
}

quota_hook() {
  cat <<'H'
#!/bin/sh
# Managed by the Hostashi installer (ADR-0015). The root filesystem uses the
# ext4 quota feature and cannot be mounted without quota_v2.
case "$1" in prereqs) echo ""; exit 0;; esac
if ! modinfo -k "$version" quota_v2 >/dev/null 2>&1 &&
  ! grep -qw quota_v2 "/lib/modules/$version/modules.builtin" 2>/dev/null; then
  echo "hostashi-quota: kernel $version has no quota_v2 module, the root filesystem needs it (Ubuntu: linux-modules-extra-$version)" >&2
  exit 1
fi
. /usr/share/initramfs-tools/hook-functions
manual_add_modules quota_v2
copy_exec /sbin/tune2fs
copy_exec /sbin/e2fsck
copy_exec /sbin/dumpe2fs
mkdir -p "$DESTDIR/etc"
H
  printf "echo 'DEVICE=%s' >\"\$DESTDIR/etc/hostashi-quota.conf\"\n" "$1"
}

# quota_premount_body defines hostashi_quota, the part that runs before the
# root filesystem is mounted. It sets the ext4 project and quota features and
# never blocks the boot: every problem leaves the filesystem as it was. It
# returns instead of exiting, because dracut sources its hooks.
quota_premount_body() {
  cat <<'S'
hostashi_quota() {
  local DEVICE features rc
  [ -f /etc/hostashi-quota.conf ] || return 0
  # shellcheck disable=SC1091 # written into the initramfs by the hook or module
  . /etc/hostashi-quota.conf
  [ -b "$DEVICE" ] || return 0
  features=$(dumpe2fs -h "$DEVICE" 2>/dev/null | sed -n 's/^Filesystem features: *//p')
  case " $features " in *" project "*) case " $features " in *" quota "*) return 0;; esac;; esac
  # The module must load before the feature is set, or the root mount fails.
  modprobe quota_v2 2>/dev/null || { echo "hostashi-quota: quota_v2 not loadable, filesystem unchanged" >/dev/kmsg; return 0; }
  echo "hostashi-quota: enabling project quota on $DEVICE" >/dev/kmsg
  e2fsck -fp "$DEVICE" >/dev/console 2>&1
  rc=$?
  [ "$rc" -le 1 ] || { echo "hostashi-quota: e2fsck exit $rc, filesystem unchanged" >/dev/kmsg; return 0; }
  if tune2fs -O project,quota "$DEVICE" >/dev/console 2>&1; then
    echo "hostashi-quota: done" >/dev/kmsg
  else
    echo "hostashi-quota: tune2fs failed" >/dev/kmsg
  fi
  return 0
}
S
}

# quota_premount: the initramfs-tools local-premount script.
quota_premount() {
  cat <<'S'
#!/bin/sh
# Managed by the Hostashi installer (ADR-0015). Sets the ext4 project and
# quota features before the root filesystem is mounted.
case "$1" in prereqs) echo udev; exit 0;; esac
S
  quota_premount_body
  echo 'hostashi_quota'
  echo 'exit 0'
}

# quota_dracut_hook: the dracut pre-mount hook. dracut sources it, so it
# must not exit and must not leave anything behind.
quota_dracut_hook() {
  cat <<'S'
#!/bin/sh
# Managed by the Hostashi installer (ADR-0015). Sets the ext4 project and
# quota features before the root filesystem is mounted.
S
  quota_premount_body
  echo 'hostashi_quota'
  echo 'unset -f hostashi_quota'
}

# quota_dracut_setup: the dracut module. check returns 255, so dracut only
# includes it when the configuration adds it. installkernel fails the build
# of a kernel without quota_v2, which dracut treats as fatal.
quota_dracut_setup() {
  cat <<'M'
#!/bin/bash
# Managed by the Hostashi installer (ADR-0015). The root filesystem uses the
# ext4 quota feature and cannot be mounted without quota_v2.
# shellcheck disable=SC2154 # kernel, moddir and initdir come from dracut

check() {
    return 255
}

depends() {
    return 0
}

installkernel() {
    # Not host-only: quota_v2 is not loaded before the first reboot.
    hostonly='' instmods -c quota_v2 && return 0
    dfatal "hostashi-quota: kernel $kernel has no quota_v2 module, the root filesystem needs it (Ubuntu: linux-modules-extra-$kernel)"
    return 1
}

install() {
    if [[ -z ${hostashi_quota_device-} ]]; then
        dfatal "hostashi-quota: hostashi_quota_device is not set in /etc/dracut.conf.d"
        return 1
    fi
    inst_multiple tune2fs e2fsck dumpe2fs sed modprobe
    inst_hook pre-mount 10 "$moddir/hostashi-quota.sh"
    mkdir -p "$initdir/etc"
    printf 'DEVICE=%s\n' "$hostashi_quota_device" > "$initdir/etc/hostashi-quota.conf"
}
M
}

# quota_dracut_conf: adds the module to every initramfs dracut builds.
quota_dracut_conf() {
  echo '# Managed by the Hostashi installer (ADR-0015).'
  echo 'add_dracutmodules+=" hostashi-quota "'
  printf 'hostashi_quota_device="%s"\n' "$1"
}

quota_unit() {
  cat <<'U'
# Managed by the Hostashi installer (ADR-0015).
[Unit]
Description=Hostashi: enforce project quota limits on /
ConditionPathExists=/usr/sbin/quotaon
After=local-fs.target
Before=hostashi-agent.service multi-user.target

[Service]
Type=oneshot
RemainAfterExit=yes
# "-": a non-zero exit with "File exists" means enforcement is already on
# (seen on the Hetzner Debian 13 cloud kernel, spike S8).
ExecStart=-/usr/sbin/quotaon -P /

[Install]
WantedBy=multi-user.target
U
}

chk_quota() {
  quota_detect
  case "$QUOTA" in
    active | pending | off | unsupported) return 0;;
    *) echo "$QUOTA_WHY"; return 1;;
  esac
}

quota_rebuild_initrd() {
  case "$Q_INITRD" in
    dracut) dracut --force --regenerate-all;;
    initramfs-tools) update-initramfs -u -k all;;
    *) return 1;;
  esac
}

# quota_initrd_ok checks that an initramfs carries quota_v2 and the hook.
quota_initrd_ok() {
  local list hook
  case "$Q_INITRD" in
    dracut) list=$(lsinitrd "$1" 2>/dev/null) hook='hooks/pre-mount/[0-9]*-hostashi-quota\.sh$';;
    *) list=$(lsinitramfs "$1" 2>/dev/null) hook='scripts/local-premount/hostashi-quota$';;
  esac
  # A built-in quota_v2 (modules.builtin) has no file in the initramfs.
  { grep -q '/quota_v2\.ko' <<<"$list" || grep -qw quota_v2 "/lib/modules/${1##*/initrd.img-}/modules.builtin" 2>/dev/null; } &&
    grep -q "$hook" <<<"$list" && grep -q 'etc/hostashi-quota\.conf$' <<<"$list"
}

do_quota() {
  quota_detect
  [ "$QUOTA" = needed ] || { log "quota: $QUOTA_WHY"; return 1; }
  local backup created=() devref f k ok list
  quota_rollback() {
    log "quota: step failed, rolling back"
    [ -z "${backup:-}" ] || cp -p "$backup" "$FSTAB"
    systemctl disable hostashi-quota-enforce.service >>"$LOG" 2>&1
    for f in "${created[@]}"; do rm -f "$f"; done
    rmdir "$QUOTA_DRACUT_DIR" 2>/dev/null
    systemctl daemon-reload >>"$LOG" 2>&1
    [ ! -e "$QUOTA_GRUB" ] && command -v update-grub >/dev/null && update-grub >>"$LOG" 2>&1
    quota_rebuild_initrd >>"$LOG" 2>&1
    return 1
  }
  apt_install "${QUOTA_PKGS[@]}" || return 1

  backup="$STATE_DIR/fstab.$(date -u +%Y%m%dT%H%M%SZ)"
  cp -p "$FSTAB" "$backup" || { log "quota: cannot back up $FSTAB"; return 1; }
  note "quota: fstab backup $backup"
  if [ "$Q_FSTAB" = no ]; then
    if ! { awk -v OFS='\t' '$2 == "/" && $1 !~ /^#/ { $4 = $4 ",prjquota" } { print }' "$FSTAB" >"$FSTAB.hostashi-new" &&
      chmod 0644 "$FSTAB.hostashi-new" && mv -f "$FSTAB.hostashi-new" "$FSTAB"; }; then
      rm -f "$FSTAB.hostashi-new"; quota_rollback; return 1
    fi
    findmnt --verify --tab-file "$FSTAB" >>"$LOG" 2>&1 || { log "quota: findmnt --verify rejects the new $FSTAB"; quota_rollback; return 1; }
  fi

  devref=$(blkid -s UUID -o value "$Q_DEV" 2>/dev/null)
  if [ -n "$devref" ]; then devref=/dev/disk/by-uuid/$devref; else devref=$Q_DEV; fi
  for f in $(quota_boot_files) "$QUOTA_UNIT"; do
    install -d -m 0755 "$(dirname "$f")" || { quota_rollback; return 1; }
    [ -e "$f" ] || created+=("$f")
  done
  if [ "$Q_INITRD" = dracut ]; then
    quota_dracut_setup | write_file "$QUOTA_DRACUT_SETUP" 0755 root:root; [ $? -le 1 ] || { quota_rollback; return 1; }
    quota_dracut_hook | write_file "$QUOTA_DRACUT_HOOK" 0755 root:root; [ $? -le 1 ] || { quota_rollback; return 1; }
    quota_dracut_conf "$devref" | write_file "$QUOTA_DRACUT_CONF" 0644 root:root; [ $? -le 1 ] || { quota_rollback; return 1; }
  else
    quota_hook "$devref" | write_file "$QUOTA_HOOK" 0755 root:root; [ $? -le 1 ] || { quota_rollback; return 1; }
    quota_premount | write_file "$QUOTA_PREMOUNT" 0755 root:root; [ $? -le 1 ] || { quota_rollback; return 1; }
  fi
  quota_unit | write_file "$QUOTA_UNIT" 0644 root:root; [ $? -le 1 ] || { quota_rollback; return 1; }
  if ! { systemctl daemon-reload >>"$LOG" 2>&1 && systemctl enable hostashi-quota-enforce.service >>"$LOG" 2>&1; }; then
    quota_rollback; return 1
  fi

  if command -v update-grub >/dev/null; then
    install -d -m 0755 "$(dirname "$QUOTA_GRUB")" || { quota_rollback; return 1; }
    [ -e "$QUOTA_GRUB" ] || created+=("$QUOTA_GRUB")
    # shellcheck disable=SC2016 # expanded by GRUB, not here
    echo 'GRUB_CMDLINE_LINUX="$GRUB_CMDLINE_LINUX rootflags=prjquota"' | write_file "$QUOTA_GRUB" 0644 root:root
    [ $? -le 1 ] || { quota_rollback; return 1; }
    update-grub >>"$LOG" 2>&1 || { log "quota: update-grub failed"; quota_rollback; return 1; }
  fi

  quota_rebuild_initrd >>"$LOG" 2>&1 || { log "quota: rebuilding the initramfs ($Q_INITRD) failed"; quota_rollback; return 1; }
  # Every initramfs GRUB may boot must carry the module and the hook before
  # anyone reboots.
  ok=0
  for k in "$BOOT_DIR"/initrd.img-*; do
    [ -e "$k" ] || continue
    if ! quota_initrd_ok "$k"; then
      log "quota: $k lacks quota_v2 or the hook"; quota_rollback; return 1
    fi
    ok=$((ok + 1))
  done
  [ "$ok" -gt 0 ] || { log "quota: no initramfs found in $BOOT_DIR"; quota_rollback; return 1; }

  if [ "$Q_FEATURES" = yes ] && [ "$Q_MOUNTED" = yes ]; then
    systemctl start hostashi-quota-enforce.service >>"$LOG" 2>&1 || { quota_rollback; return 1; }
  else
    printf 'quota_prepared_boot=%s\n' "$(cat "$BOOT_ID_FILE")" >>"$STATE_FILE" || { quota_rollback; return 1; }
  fi
}

# secs_since START prints the seconds since START ($EPOCHREALTIME) with
# one decimal.
secs_since() {
  local us=$(( ${EPOCHREALTIME/./} - ${1/./} ))
  printf '%d.%d' $((us / 1000000)) $((us % 1000000 / 100000))
}

run_steps() {
  local s why t0 all
  all=$EPOCHREALTIME
  for s in $STEPS; do
    if why=$(chk_"$s" 2>&1); then
      printf '  [ok]      %s\n' "$s"
      continue
    fi
    if [ "$MODE" = plan ]; then
      printf '  [change]  %s: %s\n' "$s" "$why"
      CHANGES=$((CHANGES + 1))
      continue
    fi
    printf '  [apply]   %s: %s\n' "$s" "$why"
    note "step $s: $why"
    t0=$EPOCHREALTIME
    if ! do_"$s" || ! why=$(chk_"$s" 2>&1); then
      log "step '$s' FAILED after $(secs_since "$t0") s${why:+ ($why)}, see $LOG. Re-running the installer is safe."
      return 3
    fi
    printf '  [done]    %s (%s s)\n' "$s" "$(secs_since "$t0")"
    CHANGES=$((CHANGES + 1))
  done
  [ "$MODE" = plan ] || printf '  [steps]   %d changed in %s s\n' "$CHANGES" "$(secs_since "$all")"
}

# no_apt_path puts stand-ins for apt-get, apt and aptitude first in PATH
# for an upgrade (the hostashi package's postinst): dpkg holds the lock,
# so any of them would wait for it until DPkg::Lock::Timeout. The
# stand-ins fail at once and say so, for this script and every helper it
# starts. apt-cache and dpkg-query only read and stay.
NO_APT_DIR=""
no_apt_path() {
  local c
  NO_APT_DIR=$(mktemp -d /tmp/hostashi-noapt.XXXXXX) || { log "cannot create a directory for the apt stand-ins"; exit 1; }
  trap 'rm -rf "$NO_APT_DIR"' EXIT
  for c in apt-get apt aptitude; do
    printf '#!/bin/sh\necho "install: REFUSED: %s $*: dpkg holds the apt lock during a package upgrade; run it once apt is done" >&2\nexit 100\n' "$c" >"$NO_APT_DIR/$c"
    chmod 0755 "$NO_APT_DIR/$c"
  done
  PATH=$NO_APT_DIR:$PATH
  export PATH
}

# parse_args sets the option variables. Mode words only come from the
# command line; the options file holds options only.
parse_args() {
  while [ $# -gt 0 ]; do
    case "$1" in
      plan) MODE=plan;;
      apply) MODE=apply;;
      upgrade) MODE=upgrade;;
      --yes) YES=yes;;
      --allow-untested) ALLOW_UNTESTED=yes;;
      --binary) shift; BINARY=${1:-};;
      --panel-domain) shift; PANEL_DOMAIN=${1:-};;
      --listen) shift; LISTEN=${1:-};;
      --panel-port) shift; PANEL_PORT=${1:-};;
      --no-quota) NO_QUOTA=yes;;
      --no-firewall) NO_FIREWALL=yes;;
      --firewall-allow) shift; FW_ALLOW+=("${1:-}");;
      --no-db-tool) NO_DB_TOOL=yes;;
      --no-apt) NO_APT=yes;;
      --auto-update) AUTO_UPDATE=yes;;
      --malware-scan) MALWARE_SCAN=yes;;
      --php-versions) shift; PHP_REQUEST=${1:-}; PHP_REQUEST_SET=yes;;
      *) echo "usage: $0 [plan | apply --yes | upgrade] --binary PATH [--no-apt] [--panel-domain NAME] [--panel-port PORT] [--listen ADDR] [--allow-untested] [--no-quota] [--firewall-allow PORT/PROTO]... [--no-firewall] [--no-db-tool] [--php-versions LIST] [--auto-update] [--malware-scan]" >&2; exit 64;;
    esac
    shift
  done
}

# saved_options prints the options of this run for OPTIONS_FILE: one
# option per line, a value after one space. Values never hold spaces
# (preflight checks host names, ports, addresses and lists).
saved_options() {
  local a
  echo "# Written by the Hostashi installer after each successful apply (ADR-0050)."
  echo "# 'install.sh upgrade' reads it back. Re-run the installer to change it."
  echo "--listen $LISTEN"
  echo "--panel-port $PANEL_PORT"
  [ -z "$PANEL_DOMAIN" ] || echo "--panel-domain $PANEL_DOMAIN"
  [ "$ALLOW_UNTESTED" = no ] || echo "--allow-untested"
  [ "$NO_QUOTA" = no ] || echo "--no-quota"
  [ "$NO_FIREWALL" = no ] || echo "--no-firewall"
  for a in "${FW_ALLOW[@]}"; do echo "--firewall-allow $a"; done
  [ "$NO_DB_TOOL" = no ] || echo "--no-db-tool"
  [ "$PHP_REQUEST_SET" = no ] || echo "--php-versions $PHP_REQUEST"
}

# load_options reads OPTIONS_FILE into SAVED_ARGS. It refuses a file that
# someone other than root could have written, and any line that is not a
# known option: upgrade runs as root from the package's maintainer scripts.
SAVED_ARGS=()
load_options() {
  local line opt val
  [ -f "$OPTIONS_FILE" ] && [ ! -L "$OPTIONS_FILE" ] ||
    { log "REFUSED: $OPTIONS_FILE is missing: set the server up with 'install.sh apply --yes' first"; exit 2; }
  case "$(stat -c '%U:%G %a' "$OPTIONS_FILE")" in
    root:root\ 600|root:root\ 640|root:root\ 644) ;;
    *) log "REFUSED: $OPTIONS_FILE must be owned by root:root and writable by root only"; exit 2;;
  esac
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in ''|'#'*) continue;; esac
    opt=${line%% *}
    val=""
    [ "$opt" = "$line" ] || val=${line#* }
    case "$opt" in
      --allow-untested|--no-quota|--no-firewall|--no-db-tool)
        [ -z "$val" ] || { log "REFUSED: $OPTIONS_FILE: '$opt' takes no value"; exit 2; }
        SAVED_ARGS+=("$opt");;
      # Saved before the panel's switch (ADR-0050): the server keeps the
      # setting in AUTO_FILE now, so an upgrade does not turn it on again.
      --auto-update) [ -z "$val" ] || { log "REFUSED: $OPTIONS_FILE: '$opt' takes no value"; exit 2; };;
      --listen|--panel-port|--panel-domain|--firewall-allow|--php-versions)
        [ -n "$val" ] && [ "${val#* }" = "$val" ] || { log "REFUSED: $OPTIONS_FILE: '$opt' needs one value"; exit 2; }
        SAVED_ARGS+=("$opt" "$val");;
      *) log "REFUSED: $OPTIONS_FILE: unknown line '$line'"; exit 2;;
    esac
  done <"$OPTIONS_FILE"
}

main() {
  if [ "${1:-}" = upgrade ]; then
    shift
    load_options
    parse_args "${SAVED_ARGS[@]}"
    parse_args "$@"
    MODE=apply YES=yes NO_APT=yes
    no_apt_path
    [ -n "$BINARY" ] || BINARY=$PKG_BIN
  else
    parse_args "$@"
    [ "$MODE" != upgrade ] || { echo "usage: upgrade comes first: $0 upgrade [--binary PATH]" >&2; exit 64; }
  fi
  # The helper scripts (php-install, pg-client-install, clamav-install,
  # mail-install)
  # read it: no apt while dpkg holds the lock, see pkg_installed.
  [ "$NO_APT" = no ] || export HOSTASHI_NO_APT=yes
  if [ "$MODE" = apply ] && [ "$YES" != yes ]; then
    log "refusing to change anything without --yes (run 'plan' first)"
    exit 2
  fi

  preflight

  if [ "$MODE" = apply ]; then
    touch "$LOG" && chmod 600 "$LOG"
    if [ ! -f "$STATE_FILE" ]; then
      install -d -m 0700 -o root -g root "$STATE_DIR"
      printf 'started=%s\nos=%s-%s\narch=%s\n' "$(date -u +%FT%TZ)" "$OS_ID" "$OS_VER" "$ARCH" >"$STATE_FILE"
    fi
  fi

  run_steps || exit $?

  if [ "$MODE" = plan ]; then
    [ "$QUOTA" != pending ] || echo "Disk quota is prepared and waits for a reboot."
    if [ $CHANGES -eq 0 ]; then echo "Nothing to do."; else echo "$CHANGES step(s) would change something. Apply with: $0 apply --yes --binary PATH"; fi
    exit 0
  fi

  if [ $CHANGES -eq 0 ]; then echo "Nothing to do. (changes=0)"; else echo "Done. changes=$CHANGES"; fi
  runtimes_later
  php_later
  quota_detect
  case "$QUOTA" in
    pending) echo "REBOOT REQUIRED: disk quota is prepared and becomes active after one reboot. Re-run the installer afterwards to check it.";;
    unsupported) echo "WARNING: disk quota is not available ($QUOTA_WHY). Sites get no disk limit.";;
  esac
  grep -q '^completed=' "$STATE_FILE" 2>/dev/null || printf 'completed=%s\n' "$(date -u +%FT%TZ)" >>"$STATE_FILE"
  # The directory exists after the dirs step; write_file leaves its mode alone.
  saved_options | write_file "$OPTIONS_FILE" 0600 root:root
  [ $? -le 1 ] || log "WARNING: could not save the options to $OPTIONS_FILE; 'install.sh upgrade' needs them"

  # The panel writes the setup token on its first start; wait briefly for it.
  local tok=""
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    tok=$("$BIN" setup-token -db /var/lib/hostashi/hostashi.db 2>/dev/null) && [ -n "$tok" ] && break
    tok=""
    sleep 1
  done
  [ -z "$tok" ] || setup_link "$tok"
  exit 0
}

# setup_link prints the first-login link. The token goes in the fragment
# (#/setup/TOKEN): browsers never send it, so it stays out of nginx's logs
# and the Referer header, and the panel removes it from the address bar.
setup_link() {
  echo "First login: open this link to create the administrator (one-time, valid 24 hours):"
  if [ -n "$PUBLIC_URL" ]; then
    echo "  $PUBLIC_URL/#/setup/$1"
  else
    echo "  http://localhost:${LISTEN##*:}/#/setup/$1"
    echo "  The panel listens on $LISTEN only; open an SSH tunnel first: ssh -L ${LISTEN##*:}:$LISTEN <user>@<this server>"
  fi
  echo "Setup token on its own: $1"
}

[ "${HOSTASHI_LIB:-}" = 1 ] || main "$@"
