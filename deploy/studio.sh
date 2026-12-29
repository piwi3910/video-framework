#!/bin/bash
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq && apt-get install -y -qq --no-install-recommends ffmpeg >/dev/null
mkdir -p /studio/data && chown 1000:1000 /studio/data
exec setpriv --reuid=1000 --regid=1000 --clear-groups --no-new-privs /studio/app/studio -addr 0.0.0.0:8080 -data /studio/data -web /studio/app/web
