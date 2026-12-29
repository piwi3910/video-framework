#!/bin/bash
# Puts ffmpeg in the studio folder once, so a restart doesn't need the internet. Prints nothing.
set -euo pipefail
D=/studio/tools/ffmpeg
if [ ! -x $D/usr/bin/ffmpeg ]; then
  export DEBIAN_FRONTEND=noninteractive
  T=$(mktemp -d)
  apt-get update -qq
  # The packages of ffmpeg that this image doesn't have yet, unpacked next to each other.
  apt-get install -y -qq --no-install-recommends --download-only -o Dir::Cache::archives=$T ffmpeg >/dev/null
  rm -rf $D.new && mkdir -p $D.new
  for f in $T/*.deb; do dpkg -x "$f" $D.new; done
  rm -rf $D && mv $D.new $D
  rm -rf $T
fi
for b in ffmpeg ffprobe; do ln -sf $D/usr/bin/$b /usr/local/bin/$b; done
find $D/usr/lib -name '*.so*' -printf '%h\n' | sort -u > /etc/ld.so.conf.d/studio-ffmpeg.conf
ldconfig
ffmpeg -v error -f lavfi -i "sine=duration=0.1" -f null -
