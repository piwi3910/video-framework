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
grep -qx "$HOSTNAME" /studio/deploy/text-bf16 2>/dev/null && export STUDIO_TEXT=bf16 # a trial, on the servers listed there
venv/bin/python /studio/deploy/comfy_patches.py ComfyUI
export MIOPEN_USER_DB_PATH=/studio/tmp/miopen-$n MIOPEN_CUSTOM_CACHE_DIR=/studio/tmp/miopen-$n # other kernels are compiled once, not at every start
mkdir -p "$MIOPEN_USER_DB_PATH"
first=$(( ${CPU_FIRST:-64} + n * 16 )) # 16 cores each, on the processor the GPUs are attached to
exec taskset -c $first-$((first + 15)) venv/bin/python ComfyUI/main.py --listen 0.0.0.0 --port 8188 \
  --models-directory /studio/models --output-directory "$out" --input-directory /studio/input --temp-directory "/tmp" \
  --disable-all-custom-nodes --enable-dynamic-vram --use-ck-attention --preview-method none
