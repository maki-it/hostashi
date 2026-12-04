#!/bin/bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Copies the JSON of apt-stats.sh into the hostashi.com site for the
# statistics page (ADR-0091 addendum 1). Runs as the site's user
# (apt-stats-publish@.service), so root never writes into a site's home.
#
#   apt-stats-publish.sh SOURCE_JSON TARGET_DIR
#
# TARGET_DIR is created if needed; the file becomes TARGET_DIR/stats.json,
# written to a temporary name in TARGET_DIR and renamed, so nginx never
# serves half of it.
set -euo pipefail

SRC=${1:?usage: apt-stats-publish.sh SOURCE_JSON TARGET_DIR}
DIR=${2:?usage: apt-stats-publish.sh SOURCE_JSON TARGET_DIR}

[ -f "$SRC" ] || { echo "apt-stats-publish: no file $SRC" >&2; exit 66; }
mkdir -p -- "$DIR"
tmp=$(mktemp "$DIR/.stats.json.XXXXXX")
cat -- "$SRC" >"$tmp" || { rm -f "$tmp"; exit 1; }
chmod 0644 "$tmp"
mv -f "$tmp" "$DIR/stats.json"
echo "apt-stats-publish: $DIR/stats.json"
