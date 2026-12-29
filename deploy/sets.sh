#!/bin/bash
# The sets service, on the CPU. Blender comes from pip and stays in the studio folder.
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq && apt-get install -y -qq --no-install-recommends libegl1 libgl1 libgl1-mesa-dri libsm6 libxfixes3 libxi6 libxkbcommon0 libxrender1 libxt6 >/dev/null
D=/studio/sets
mkdir -p $D/home && chown -R 1000:1000 $D
exec setpriv --reuid=1000 --regid=1000 --clear-groups --no-new-privs env HOME=$D/home SETS_THREADS="${SETS_THREADS:-16}" LP_NUM_THREADS="${SETS_THREADS:-16}" PYTHONUNBUFFERED=1 bash -c "
  set -e; cd /studio/deploy/sets
  [ -x $D/venv/bin/python ] || python3 -m venv $D/venv
  $D/venv/bin/pip install -q --disable-pip-version-check -r requirements.txt
  exec $D/venv/bin/python service.py --host 0.0.0.0"
