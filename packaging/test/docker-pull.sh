#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Pulls images for the container tests and tries again when the registry
# fails. Docker Hub answers with a 502 now and then, and docker run gives
# up on the first one. An image that is already there is not pulled again.
#
#   packaging/test/docker-pull.sh IMAGE...
#
# HOSTASHI_TEST_PULL_WAIT is the wait in seconds after the first failed
# try (default 10); it doubles after each one.
set -euo pipefail

[ $# -gt 0 ] || { echo "usage: $0 IMAGE..." >&2; exit 2; }

tries=5

for image in "$@"; do
  if docker image inspect "$image" >/dev/null 2>&1; then continue; fi

  wait=${HOSTASHI_TEST_PULL_WAIT:-10}
  for ((try = 1; ; try++)); do
    if docker pull --quiet "$image" >/dev/null; then break; fi
    if [ "$try" -ge "$tries" ]; then
      echo "docker-pull: $image: giving up after $tries tries" >&2
      exit 1
    fi
    echo "docker-pull: $image: try $try of $tries failed, trying again in ${wait}s" >&2
    sleep "$wait"
    wait=$((wait * 2))
  done
done
