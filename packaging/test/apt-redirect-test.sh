#!/bin/bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# get.hostashi.com on the maintainer's server redirects the hostashi
# packages to the GitHub release assets, which redirect again to GitHub's
# object storage (ADR-0091). This test builds the signed repository from
# the snapshot packages inside a throwaway container and serves it with the
# same chain on two local ports:
#
#   :8000/apt/pool/main/h/hostashi/<file>  302  :8000/releases/download/<file>
#   :8000/releases/download/<file>         302  :8001/objects/<file>
#
# apt must follow both redirects and install the package, and must refuse a
# redirect target whose content does not match the signed index.
#
# It also checks what internal/updates relies on to tell when apt last
# checked the repository: the change time of InRelease in apt's lists.
#
#   docker run --rm -v "$PWD/dist:/dist:ro" -v "$PWD:/src:ro" IMAGE \
#     /src/packaging/test/apt-redirect-test.sh /dist
set -euo pipefail

DIST=${1:?usage: apt-redirect-test.sh DIST_DIR}
fail() { echo "FAIL: $*" >&2; exit 1; }
export DEBIAN_FRONTEND=noninteractive

apt-get update -qq >/dev/null
apt-get install -y -qq --no-install-recommends apt-utils gnupg xz-utils python3 >/dev/null

work=$(mktemp -d)
trap 'kill $(jobs -p) 2>/dev/null || true' EXIT
chmod 0755 "$work"
mkdir "$work/debs"
cp "$DIST"/hostashi_*.deb "$work/debs/"

mkdir -m 0700 "$work/gpg"
export GNUPGHOME=$work/gpg
gpg --batch --quiet --trust-model always --passphrase '' \
  --quick-gen-key "Hostashi test <test@example.invalid>" ed25519 sign 1d 2>/dev/null
/src/packaging/apt-repo/build.sh "$work/debs" "$work/www/apt" >/dev/null
unset GNUPGHOME

# The packages leave the repository tree, as on the get branch; the object
# store holds them, and a second store holds a tampered copy.
mkdir -p "$work/objects/objects" "$work/bad/objects"
mv "$work"/www/apt/pool/main/h/hostashi/hostashi_*.deb "$work/objects/objects/"
for f in "$work"/objects/objects/*.deb; do
  cp "$f" "$work/bad/objects/"
  printf 'x' | dd of="$work/bad/objects/${f##*/}" bs=1 seek=4096 conv=notrunc status=none
done
[ -z "$(find "$work/www" -name 'hostashi_*.deb' -print -quit)" ] || fail "packages left in the repository tree"

cat >"$work/redirect.py" <<'PY'
import http.server, os, re, sys

root = sys.argv[1]
pool = re.compile(r"^/apt/pool/main/h/hostashi/(hostashi_[^/]+\.deb)$")
release = re.compile(r"^/releases/download/(hostashi_[^/]+\.deb)$")

class Handler(http.server.SimpleHTTPRequestHandler):
    def __init__(self, *a, **k):
        super().__init__(*a, directory=root, **k)

    def redirect(self, to):
        self.send_response(302)
        self.send_header("Location", to)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def do_GET(self):
        m = pool.match(self.path)
        if m:
            return self.redirect("/releases/download/" + m[1])
        m = release.match(self.path)
        if m:
            return self.redirect("http://127.0.0.1:8001/objects/" + m[1])
        return super().do_GET()

    def log_message(self, *a):
        pass

http.server.ThreadingHTTPServer(("127.0.0.1", 8000), Handler).serve_forever()
PY

serve_objects() {
  (cd "$1" && exec python3 -m http.server 8001 --bind 127.0.0.1 >/dev/null 2>&1) &
  objects_pid=$!
}
wait_for() {
  for _ in $(seq 1 30); do
    python3 -c "import urllib.request; urllib.request.urlopen('$1')" 2>/dev/null && return 0
    sleep 0.5
  done
  fail "nothing answers $1"
}

python3 "$work/redirect.py" "$work/www" >/dev/null 2>&1 &
repo_pid=$!
serve_objects "$work/objects"
wait_for http://127.0.0.1:8000/apt/dists/stable/InRelease

arch=$(dpkg --print-architecture)
debs=("$work"/objects/objects/hostashi_*_"$arch".deb)
deb=${debs[0]}
[ -f "$deb" ] || fail "no $arch package in $DIST"
wait_for "http://127.0.0.1:8001/objects/${deb##*/}"

cp "$work/www/apt/hostashi.asc" /usr/share/keyrings/hostashi-test.asc
cat >/etc/apt/sources.list.d/hostashi.sources <<EOF
Types: deb
URIs: http://127.0.0.1:8000/apt
Suites: stable
Components: main
Signed-By: /usr/share/keyrings/hostashi-test.asc
EOF

apt-get update -qq >/dev/null || fail "apt-get update failed"

# The package through both redirects, checked against the signed index.
# apt-get download fetches it as the unprivileged _apt user, without the
# dependencies, into the current directory.
mkdir -m 0777 "$work/get1" "$work/get2"
(cd "$work/get1" && apt-get download -qq hostashi >/dev/null) || fail "apt did not fetch the package through the redirects"
got=("$work"/get1/hostashi_*_"$arch".deb)
cmp -s "${got[0]}" "$deb" || fail "the fetched package differs from the release asset"

# A redirect target with other content must fail on the hash.
kill "$objects_pid"
wait "$objects_pid" 2>/dev/null || true
serve_objects "$work/bad"
wait_for "http://127.0.0.1:8001/objects/${deb##*/}"
if out=$(cd "$work/get2" && apt-get download hostashi 2>&1); then fail "apt accepted a tampered package: $out"; fi
[ -z "$(find "$work/get2" -name '*.deb' -print -quit)" ] || fail "a tampered package was kept"
grep -qiE 'hash sum mismatch|hashes|unexpected size' <<<"$out" || fail "unexpected error for a tampered package: $out"

# An update without news keeps the modification time but moves the change
# time; an update that fails moves neither.
inrelease=/var/lib/apt/lists/127.0.0.1:8000_apt_dists_stable_InRelease
times() { stat -c '%Y %Z' "$inrelease"; }
read -r mtime0 ctime0 <<<"$(times)"
sleep 2
apt-get update -qq >/dev/null || fail "second apt-get update failed"
read -r mtime1 ctime1 <<<"$(times)"
[ "$mtime1" = "$mtime0" ] || fail "an update without news changed the modification time of InRelease"
[ "$ctime1" -gt "$ctime0" ] || fail "an update without news left the change time of InRelease"
kill "$repo_pid"
wait "$repo_pid" 2>/dev/null || true
sleep 2
if apt-get update -qq -o APT::Update::Error-Mode=any >/dev/null 2>&1; then fail "apt-get update succeeded without a server"; fi
[ "$(times)" = "$mtime1 $ctime1" ] || fail "a failed update touched InRelease"

echo "OK: apt followed the redirects to the release asset on $(. /etc/os-release && echo "$PRETTY_NAME") ($arch, $(apt-get --version | head -n 1)) and refused a tampered one"
