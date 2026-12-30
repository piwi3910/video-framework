"""Compares the recorded lines with the mouths in the picture, phrase by phrase.

The renderer gets the recording and mostly follows it. After a pause it sometimes speaks the next words later, and
then the sound has to move, because the picture can't.
"""
from pathlib import Path

import cv2
import numpy as np

import models
from measure import RATE, frames, probe, sound, video_fps

PAUSE, LOUD = 0.25, 0.01  # seconds of quiet that part two phrases, and the level that counts as speech
OPEN = 1.2  # gap between the lips in percent of the height of the face. Closed lips measure 0.1 to 0.8
SEEN, FITS = 0.8, 0.25  # share of a phrase in which a face must be seen, and in which the mouth must be open
GAP, LONG = 0.2, 0.4  # seconds of closed lips inside words, and the least length of the movement for a phrase
FAR, ONSET = 3.0, 0.04  # seconds a phrase may move, and how much earlier lips open than a sound starts


def phrases(a: np.ndarray) -> list[tuple[float, float]]:
    """The stretches of speech in a clean recording."""
    n = RATE // 100
    level = np.sqrt((a[: len(a) // n * n].reshape(-1, n) ** 2).mean(1)) if len(a) >= n else np.zeros(0)
    return runs(level > LOUD, 100, PAUSE, 0.06)


def runs(on: np.ndarray, rate: float, gap: float, least: float) -> list[tuple[float, float]]:
    out: list[list[int]] = []
    for i in np.flatnonzero(on):
        if out and i - out[-1][1] <= gap * rate:
            out[-1][1] = i + 1
        else:
            out.append([i, i + 1])
    return [(a / rate, b / rate) for a, b in out if b - a >= least * rate]


def align(gap: np.ndarray, fps: float, said: list[tuple[float, float]], cuts: list[float]) -> list[dict]:
    """Says for each phrase where the lips speak it. gap has one value per frame, NaN where no face is seen."""
    seen = gap[~np.isnan(gap)]
    limit = max(OPEN, 0.2 * float(np.percentile(seen, 95))) if len(seen) else OPEN
    on = np.nan_to_num(gap) > limit
    edges = sorted({0.0, *cuts}) + [len(gap) / fps]
    out = []
    for s, e in said:
        x = gap[int(s * fps) : max(int(s * fps) + 1, round(e * fps))]
        known = ~np.isnan(x)
        fit = float((x[known] > limit).mean()) if known.any() else 0.0
        judged = known.mean() >= SEEN if len(x) else False
        out.append({"start": round(s, 3), "end": round(e, 3), "to": round(s, 3), "open": round(fit, 2) if judged else None, "off": bool(judged and fit < FITS)})
    for i, p in enumerate(out):
        if not p["off"]:
            continue
        s, e = p["start"], p["end"]
        lo, hi = next(((a, b) for a, b in zip(edges, edges[1:]) if a <= (s + e) / 2 < b), (0.0, edges[-1]))
        if i:
            lo = max(lo, out[i - 1]["to"] + out[i - 1]["end"] - out[i - 1]["start"] + 0.05)
        if i + 1 < len(out):
            hi = min(hi, out[i + 1]["start"] - 0.05)
        best = None
        part = np.zeros_like(on)
        part[int(np.ceil(lo * fps)) : int(hi * fps)] = True
        for a, b in runs(on & part, fps, GAP, LONG * (e - s)):
            to = max(a + ONSET, lo)
            if abs(to - s) <= FAR and to + e - s <= hi and (best is None or abs(to - s) < abs(best - s)):
                best = to
        if best is not None:
            p["to"], p["off"] = round(best, 3), False
    return out


class Lips:
    def __init__(self, folder: Path) -> None:
        from mediapipe.tasks.python import BaseOptions, vision

        self.vision = vision
        self.marks = vision.FaceLandmarker.create_from_options(vision.FaceLandmarkerOptions(
            base_options=BaseOptions(model_asset_path=str(folder / models.FACEMARKS)), num_faces=2, min_face_detection_confidence=0.3))

    def gap(self, im: np.ndarray) -> float:
        """How far the lips of the largest face are apart, in percent of its height."""
        import mediapipe as mp

        s = min(1, 672 / max(im.shape[:2]))
        im = cv2.resize(im, None, fx=s, fy=s, interpolation=cv2.INTER_AREA)
        # A face that fills the picture is only found with room around it.
        im = cv2.copyMakeBorder(im, 160, 160, 160, 160, cv2.BORDER_CONSTANT)
        h, w = im.shape[:2]
        found = self.marks.detect(mp.Image(image_format=mp.ImageFormat.SRGB, data=cv2.cvtColor(im, cv2.COLOR_BGR2RGB))).face_landmarks
        at = lambda f, i: np.array([f[i].x * w, f[i].y * h])
        tall = [(float(np.linalg.norm(at(f, 10) - at(f, 152))), f) for f in found]
        if not tall:
            return float("nan")
        t, f = max(tall, key=lambda x: x[0])
        return 100 * float(np.linalg.norm(at(f, 13) - at(f, 14))) / t if t else float("nan")

    def fit(self, video: Path, speech: Path, cuts: list[float]) -> dict:
        fps = video_fps(probe(video))
        gap = np.array([self.gap(im) for im in frames(video)])
        return {"phrases": align(gap, fps, phrases(sound(speech)), cuts)}
