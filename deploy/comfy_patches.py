"""Changes to ComfyUI that make it usable on AMD cards. AMD's library runs 3D convolutions badly: it compiles for every
new size, for up to 12 s, and asks for tens of GB of work memory. The same sums as 2D convolutions have neither problem."""
import os
import sys
from pathlib import Path

MARK = "# studio"
CONV3D = '''

def _conv3d(x, weight, bias=None, stride=(1, 1, 1)):  # studio
    """F.conv3d as a sum of 2D convolutions, a few frames at a time. Unpadded, one group."""
    if not torch.version.hip:
        return F.conv3d(x, weight, bias, stride=stride)
    b, c, t, h, w = x.shape
    kt, sd, step = weight.size(2), stride[0], 4
    zt = (t - kt) // sd + 1
    out = None
    for z in range(0, zt, step):
        n = min(step, zt - z)
        part = None
        for k in range(kt):
            frames = x[:, :, z * sd + k:(z + n - 1) * sd + k + 1:sd].transpose(1, 2).reshape(b * n, c, h, w)
            y = F.conv2d(frames, weight[:, :, k].contiguous(), bias if k == 0 else None, stride=stride[1:])
            part = y if part is None else part.add_(y)
        if out is None:
            out = torch.empty((b, part.size(1), zt, *part.shape[2:]), dtype=part.dtype, device=part.device, memory_format=torch.channels_last_3d)
        out[:, :, z:z + n] = part.view(b, n, *part.shape[1:]).transpose(1, 2)
    return out
'''


def patch(file: Path, change) -> None:
    s = file.read_text()
    if MARK in s:
        return
    new = change(s)
    if new == s or MARK not in new:
        sys.exit(f"{file.name} changed in ComfyUI: look at deploy/comfy_patches.py")
    tmp = file.with_suffix(f".{os.getpid()}.tmp")  # the renderers start at the same time
    tmp.write_text(new)
    tmp.replace(file)


def pictures(s: str) -> str:
    # The patches of a picture don't overlap, so this is a matrix product.
    at = "self.proj = ops.Conv3d(self.in_channels, self.embed_dim, kernel_size=kernel_size, stride=kernel_size, bias=True, device=device, dtype=dtype)\n"
    return s.replace(at, at + "        self.proj._conv_forward = lambda x, w, b, *a, **k: F.linear(x.flatten(1), w.flatten(1), b)  # studio\n", 1)


TE = "(torch.bfloat16 if __import__('os').environ.get('STUDIO_TEXT') == 'bf16' else torch.float32)"


def reader(s: str) -> str:
    # The language model that reads the prompt computes in the format of its input, and that was always float32. With
    # nine pictures it takes minutes.
    at = "outputs = self.transformer(None, attention_mask_model, embeds=embeds, "
    return s.replace(at, at.replace("embeds=embeds,", f"embeds=embeds.to({TE}),"), 1).replace("import torch\n", "import torch  # studio\n", 1)


def eyes(s: str) -> str:
    at = "self.visual(image.to(device, dtype=torch.float32), grid)"
    return s.replace(at, at.replace("torch.float32", TE) + "  # studio", 1)


def upscaler(s: str) -> str:
    at = "_CL = torch.channels_last_3d\n"
    if at not in s or "F.conv3d(" not in s:
        return s
    return s.replace("F.conv3d(", "_conv3d(").replace(at, at + CONV3D, 1)


if __name__ == "__main__":
    root = Path(sys.argv[1])
    patch(root / "comfy/text_encoders/qwen35.py", pictures)
    patch(root / "comfy/ldm/seedvr/vae.py", upscaler)
    patch(root / "comfy/sd1_clip.py", reader)
    patch(root / "comfy/text_encoders/qwen3vl.py", eyes)
