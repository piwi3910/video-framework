#!/bin/bash
# Starts one ComfyUI for an AMD GPU. The first start builds the environment under /studio.
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive TMPDIR=/studio/tmp PIP_CACHE_DIR=/studio/tmp/pip
n=${HOSTNAME##*-}; out=/studio/output/$HOSTNAME
mkdir -p "$TMPDIR" "$out" /studio/input
apt-get update -qq && apt-get install -y -qq --no-install-recommends git libnuma1 libnuma-dev libsndfile1 libgl1 libglib2.0-0 >/dev/null
cd /studio
( flock 9 # the renderers share one environment, and only the first builds it
  if [ ! -f venv/.ready ]; then
    python -m venv venv
    venv/bin/pip install -q -U pip
    venv/bin/pip install -q torch==2.16.0 torchvision --index-url https://download.pytorch.org/whl/rocm10.1
    [ -d ComfyUI ] || git clone -q --depth 1 -b v0.50.0 https://github.com/comfyanonymous/ComfyUI
    venv/bin/pip install -q -r ComfyUI/requirements.txt
    touch venv/.ready
  fi ) 9>/studio/tmp/build.lock
export TORCH_BLAS_PREFER_HIPBLASLT=1
# AMD's library compiles a new kernel for every number of picture patches, 3 to 12 s each time. Patches don't overlap,
# so a matrix product gives the same numbers at once.
venv/bin/python - <<'PY'
import pathlib
f = pathlib.Path("ComfyUI/comfy/text_encoders/qwen35.py")
s = f.read_text()
at = "self.proj = ops.Conv3d(self.in_channels, self.embed_dim, kernel_size=kernel_size, stride=kernel_size, bias=True, device=device, dtype=dtype)\n"
new = "        self.proj._conv_forward = lambda x, w, b, *a, **k: F.linear(x.flatten(1), w.flatten(1), b)  # studio\n"
if "# studio" not in s:
    assert at in s, "ComfyUI changed: look at the patch in render.sh again"
    t = f.with_suffix(f".{__import__('os').getpid()}.tmp")
    t.write_text(s.replace(at, at + new, 1))
    t.replace(f)
PY
export MIOPEN_USER_DB_PATH=/studio/tmp/miopen-$n MIOPEN_CUSTOM_CACHE_DIR=/studio/tmp/miopen-$n # other kernels are compiled once, not at every start
mkdir -p "$MIOPEN_USER_DB_PATH"
first=$(( ${CPU_FIRST:-64} + n * 16 )) # 16 cores each, on the processor the GPUs are attached to
exec taskset -c $first-$((first + 15)) venv/bin/python ComfyUI/main.py --listen 0.0.0.0 --port 8188 \
  --models-directory /studio/models --output-directory "$out" --input-directory /studio/input --temp-directory "/tmp" \
  --disable-all-custom-nodes --enable-dynamic-vram --use-ck-attention --preview-method none
