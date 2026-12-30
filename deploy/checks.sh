#!/bin/bash
# The checks service, on the CPU. Its packages and models stay in the studio folder.
set -euo pipefail
bash /studio/deploy/ffmpeg.sh
# The face marks need these, also on the CPU.
ldconfig -p | grep -q libEGL.so.1 && ldconfig -p | grep -q libGLESv2.so.2 || { apt-get update -qq && apt-get install -y -qq --no-install-recommends libegl1 libgles2 >/dev/null; }
D=/studio/checks
mkdir -p $D/models $D/home && chown -R 1000:1000 $D
exec setpriv --reuid=1000 --regid=1000 --clear-groups --no-new-privs env HOME=$D/home CHECKS_MODELS=$D/models PYTHONUNBUFFERED=1 bash -c "
  set -e; cd /studio/deploy/checks
  [ -x $D/venv/bin/python ] || python3 -m venv $D/venv
  $D/venv/bin/pip install -q --disable-pip-version-check -r requirements.txt
  $D/venv/bin/python models.py $D/models
  exec $D/venv/bin/python service.py --host 0.0.0.0"
