"""Model files: official sources, each checked against a known SHA-256."""
import hashlib
import os
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

ZOO = "https://media.githubusercontent.com/media/opencv/opencv_zoo/main/models"
HF = "https://huggingface.co/Systran"
SMALL = f"{HF}/faster-whisper-small/resolve/536b0662742c02347bc0e980a01041f333bce120"
SMALL_EN = f"{HF}/faster-whisper-small.en/resolve/d1d751a5f8271d482d14ca55d9e2deeebbae577f"

YUNET, SFACE, SPEAKER = "yunet.onnx", "sface.onnx", "wespeaker-resnet34-lm.onnx"
FACEMARKS = "face_landmarker.task"
WHISPER, WHISPER_EN = "whisper-small", "whisper-small.en"

FILES = {
    YUNET: (f"{ZOO}/face_detection_yunet/face_detection_yunet_2023mar.onnx", "8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4"),
    SFACE: (f"{ZOO}/face_recognition_sface/face_recognition_sface_2021dec.onnx", "0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79"),
    FACEMARKS: ("https://storage.googleapis.com/mediapipe-models/face_landmarker/face_landmarker/float16/1/face_landmarker.task", "64184e229b263107bc2b804c6625db1341ff2bb731874b0bcc2fe6544e0bc9ff"),
    # The release tag really is spelled this way.
    SPEAKER: ("https://github.com/k2-fsa/sherpa-onnx/releases/download/speaker-recongition-models/wespeaker_en_voxceleb_resnet34_LM.onnx", "ce2c5db3fb2c438f1d58de35577c951bc27ea0d41ef74968de4a480a1a59e39b"),
    f"{WHISPER}/config.json": (f"{SMALL}/config.json", "b55496ac7940a7ae47d2c01eab40edfd8701feec1229d9cce3b40014383fb828"),
    f"{WHISPER}/tokenizer.json": (f"{SMALL}/tokenizer.json", "fb7b63191e9bb045082c79fd742a3106a12c99513ab30df4a0d47fa6cb6fd0ab"),
    f"{WHISPER}/vocabulary.txt": (f"{SMALL}/vocabulary.txt", "34ce3fe1c5041027b3f8d42912270993f986dbc4bb34cf27f951e34a1e453913"),
    f"{WHISPER}/model.bin": (f"{SMALL}/model.bin", "3e305921506d8872816023e4c273e75d2419fb89b24da97b4fe7bce14170d671"),
    f"{WHISPER_EN}/config.json": (f"{SMALL_EN}/config.json", "666a9605530ac1f61fa8177f3702b4dacec9966749e42610839fcc32661d5fae"),
    f"{WHISPER_EN}/tokenizer.json": (f"{SMALL_EN}/tokenizer.json", "929c5252409436dce1b38a75d1abbcb5e132d170d8e324e4e04ed915fa2d22df"),
    f"{WHISPER_EN}/vocabulary.txt": (f"{SMALL_EN}/vocabulary.txt", "ff77588746d3a2595d32ab5b69ffd7b95ce2441ac57533cb66fc3eb575a115cf"),
    f"{WHISPER_EN}/model.bin": (f"{SMALL_EN}/model.bin", "62b2a45b05ee59acb4a5341b33ee35e041395d378d418a18acfe4c9e768ee37a"),
}


def sha256(path: Path) -> str:
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def get(url: str, tries: int = 5):
    """Opens a URL. A busy server says how long to wait, so do that."""
    for left in range(tries - 1, -1, -1):
        try:
            return urllib.request.urlopen(url, timeout=60)
        except urllib.error.HTTPError as e:
            if left == 0 or e.code not in (429, 502, 503, 504):
                raise SystemExit(f"{url} answered {e.code}. Files that are already here are kept, so try again later.") from e
            wait = e.headers.get("Retry-After", "")
            time.sleep(min(int(wait) if wait.isdigit() else 30, 300))


def fetch(folder: Path) -> Path:
    """Downloads what is missing. A file with the wrong checksum is never kept or used."""
    for name, (url, want) in FILES.items():
        path = folder / name
        if path.exists():
            if sha256(path) != want:
                raise SystemExit(f"{path} has the wrong checksum. Delete it to download it again.")
            continue
        path.parent.mkdir(parents=True, exist_ok=True)
        print(f"download {name}", flush=True)
        part = path.with_name(path.name + ".part")
        with get(url) as r, part.open("wb") as f:
            while chunk := r.read(1 << 20):
                f.write(chunk)
        if (got := sha256(part)) != want:
            part.unlink()
            raise SystemExit(f"{url} has checksum {got}, expected {want}")
        os.replace(part, path)
    return folder


if __name__ == "__main__":
    fetch(Path(sys.argv[1] if len(sys.argv) > 1 else "models"))
