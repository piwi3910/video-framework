"""Measures one take. Every number comes from a model or from pixels, and a plain rule turns it into a finding."""
import json
import os
import subprocess
import time
from dataclasses import dataclass, field
from pathlib import Path
from typing import Iterator

os.environ.setdefault("OPENCV_IO_MAX_IMAGE_PIXELS", str(1 << 26))
import cv2
import numpy as np

import models
from words import language_code, lines_of, same

RATE = 16000
STEP = 6  # faces are looked for in every sixth frame
MAX_SECONDS = 120
MAX_PIXELS = 4096 * 2304

FACE_SCORE, FACE_MIN = 0.88, 40  # least detector confidence, and width in pixels, to count as a person
FACE_SAME = 0.363  # SFace's own limit for the same person
VOICE_FAIL, VOICE_WARN = 0.25, 0.35
VOICE_SECONDS = 0.8
TAIL_SECONDS = 0.2
FREEZE_DIFF, FREEZE_FRAMES = 0.05, 12
CUT_DIFF, BLACK_LEVEL = 28, 4

# A take could be a playlist that points at other files or addresses, so only plain containers are opened.
SAFE_INPUT = ["-protocol_whitelist", "file", "-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,avi,wav,flac,mp3,ogg,aac"]


class Unreadable(ValueError):
    """The caller sent something that can't be measured."""


@dataclass
class Person:
    name: str
    faces: list[Path] = field(default_factory=list)
    voice: Path | None = None


@dataclass
class Line:
    person: int
    text: str


@dataclass
class Word:
    text: str
    start: float
    end: float


def probe(path: Path) -> dict:
    r = subprocess.run(["ffprobe", "-v", "error", *SAFE_INPUT, "-show_entries", "stream=codec_type,avg_frame_rate,width,height:format=duration", "-of", "json", str(path)], capture_output=True, timeout=60)
    if r.returncode:
        raise Unreadable("The file can't be read as video or sound.")
    out = json.loads(r.stdout)
    out.setdefault("streams", [])
    return out


def frames(path: Path) -> Iterator[np.ndarray]:
    """Yields each frame as BGR. PPM has the size in its header, so a rotated video works too."""
    p = subprocess.Popen(["ffmpeg", "-v", "error", "-nostdin", *SAFE_INPUT, "-i", str(path), "-map", "0:v:0", "-t", str(MAX_SECONDS), "-fps_mode", "passthrough", "-f", "image2pipe", "-c:v", "ppm", "pipe:1"], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    try:
        while p.stdout.readline().strip() == b"P6":
            w, h = map(int, p.stdout.readline().split())
            p.stdout.readline()
            data = p.stdout.read(w * h * 3)
            if len(data) < w * h * 3:
                break
            yield cv2.cvtColor(np.frombuffer(data, np.uint8).reshape(h, w, 3), cv2.COLOR_RGB2BGR)
        if p.wait(30):
            raise Unreadable("The video is damaged.")
    finally:
        p.kill()
        p.stdout.close()
        p.wait()


def sound(path: Path) -> np.ndarray:
    if not any(s.get("codec_type") == "audio" for s in probe(path)["streams"]):
        return np.zeros(0, np.float32)
    r = subprocess.run(["ffmpeg", "-v", "error", "-nostdin", *SAFE_INPUT, "-i", str(path), "-vn", "-t", str(MAX_SECONDS), "-ac", "1", "-ar", str(RATE), "-f", "s16le", "pipe:1"], capture_output=True, timeout=300)
    if r.returncode:
        raise Unreadable("The sound can't be read.")
    return np.frombuffer(r.stdout, np.int16).astype(np.float32) / 32768


def finding(code: str, severity: str, detail: str) -> dict:
    return {"code": code, "severity": severity, "detail": detail}


class Motion:
    """Freezes, cuts and black frames, from small grey copies of each frame."""

    def __init__(self) -> None:
        self.last, self.diffs, self.levels = None, [], []

    def add(self, im: np.ndarray) -> None:
        g = cv2.cvtColor(cv2.resize(im, (336, 192)), cv2.COLOR_BGR2GRAY).astype(float)
        if self.last is not None:
            self.diffs.append(float(np.abs(g - self.last).mean()))
        self.levels.append(float(g.mean()))
        self.last = g

    def result(self, fps: float) -> tuple[dict, list[dict]]:
        # Prompts ask for a held pose at the end, so the last second may stand still.
        run = longest = 0
        for d in self.diffs[: max(0, len(self.levels) - round(fps))]:
            run = run + 1 if d < FREEZE_DIFF else 0
            longest = max(longest, run)
        cuts = [i + 1 for i, d in enumerate(self.diffs) if d > CUT_DIFF]
        black = [i for i, x in enumerate(self.levels) if x < BLACK_LEVEL]
        out = []
        if longest > FREEZE_FRAMES:
            out.append(finding("F-FREEZE", "fail", f"The picture stands still for {longest} frames in a row ({longest / fps:.1f} s) before the last second."))
        if black:
            out.append(finding("F-BLACK", "fail", f"{len(black)} black {'frame' if len(black) == 1 else 'frames'}, the first at {black[0] / fps:.1f} s."))
        if cuts:
            out.append(finding("F-CUT", "fail", f"The picture cuts at {', '.join(f'{c / fps:.1f} s' for c in cuts[:5])}. A shot is one take."))
        return {"longest_freeze": longest, "hard_cuts": len(cuts), "darkest": round(min(self.levels), 1)}, out


class Faces:
    """Matches the faces in each frame to the people of the shot. One person can be only one face in a frame."""

    def __init__(self, people: list[Person], refs: list[list]) -> None:
        self.people, self.refs = people, refs
        self.sims: list[list[float]] = [[] for _ in people]
        self.sampled = self.with_face = self.most = 0

    def add(self, embeddings: list, cosine) -> None:
        self.sampled += 1
        self.with_face += bool(embeddings)
        self.most = max(self.most, len(embeddings))
        pairs = sorted(((max(cosine(e, r) for r in refs), f, p) for f, e in enumerate(embeddings) for p, refs in enumerate(self.refs) if refs), reverse=True)
        # Someone without pictures can't be recognised, so a face that matches nobody may be theirs.
        unknown = sum(not r for r in self.refs)
        used_f, used_p = set(), set()
        for s, f, p in pairs:
            if f in used_f or p in used_p:
                continue
            used_f.add(f)
            if s < FACE_SAME and unknown:
                unknown -= 1
                continue
            used_p.add(p)
            self.sims[p].append(float(s))

    def result(self) -> tuple[dict, list[dict]]:
        out, rows = [], []
        for person, refs, sims in zip(self.people, self.refs, self.sims):
            rows.append({"name": person.name, "face_median": round(float(np.median(sims)), 3) if sims else None, "face_worst": round(min(sims), 3) if sims else None, "frames_seen": len(sims)})
            if person.faces and not refs:
                out.append(finding("F-FACE", "warn", f"No reference picture of {person.name} shows a face, so the face was not compared."))
            elif refs and not sims:
                out.append(finding("F-FACE", "warn", f"The face of {person.name} is never recognisable. That is fine if they face away."))
            elif sims and np.median(sims) < FACE_SAME:
                out.append(finding("F-FACE", "fail", f"The face does not match the pictures of {person.name}: likeness {np.median(sims):.2f}, at least {FACE_SAME} is needed."))
        if self.most > len(self.people):
            out.append(finding("F-COUNT", "fail", f"{self.most} faces are visible at once, and the shot has {len(self.people)} {'person' if len(self.people) == 1 else 'people'}."))
        return {"faces_most": self.most, "frames_sampled": self.sampled, "frames_with_face": self.with_face, "people": rows}, out


def spoken(heard: list[Word], lines: list[Line], lang: str | None, seconds: float) -> list[dict]:
    said, script = " ".join(w.text for w in heard), " ".join(x.text for x in lines)
    if not lines:
        return [finding("F-WORDS", "fail", f'Nobody speaks in this shot, but this was heard: "{said}"')] if heard else []
    if not heard:
        return [finding("F-WORDS", "fail", f'No speech was heard. Expected "{script}"')]
    out = []
    if not same(said, script, lang):
        out.append(finding("F-WORDS", "fail", f'Heard "{said}" Expected "{script}"'))
    if seconds - heard[-1].end < TAIL_SECONDS:
        out.append(finding("F-TAIL", "warn", f"Speech ends {max(0.0, seconds - heard[-1].end):.2f} s before the clip does, so the line may be cut off."))
    return out


def word_times(heard: list[Word], seconds: float) -> list[dict]:
    """When each word is said, for captions. Whisper can place the last word past the end."""
    out = []
    for w in heard:
        start = min(max(0.0, float(w.start)), seconds)
        out.append({"word": w.text, "start": round(start, 2), "end": round(min(max(start, float(w.end)), seconds), 2)})
    return out


def video_fps(info: dict) -> float:
    v = next((s for s in info["streams"] if s.get("codec_type") == "video"), None)
    if not v:
        raise Unreadable("The file has no picture.")
    if v["width"] * v["height"] > MAX_PIXELS or float(info.get("format", {}).get("duration", 0)) > MAX_SECONDS:
        raise Unreadable(f"The video is too large. The limit is {MAX_SECONDS} s at 4K.")
    num, den = map(int, v.get("avg_frame_rate", "0/0").split("/"))
    return num / den if num and den else 24.0


class Checker:
    def __init__(self, folder: Path) -> None:
        import sherpa_onnx
        from faster_whisper import WhisperModel

        from lips import Lips

        self.lips = Lips(folder)
        self.detector = cv2.FaceDetectorYN.create(str(folder / models.YUNET), "", (320, 320), 0.8)
        self.recogniser = cv2.FaceRecognizerSF.create(str(folder / models.SFACE), "")
        cfg = sherpa_onnx.SpeakerEmbeddingExtractorConfig(model=str(folder / models.SPEAKER), num_threads=min(4, os.cpu_count() or 1))
        self.speaker = sherpa_onnx.SpeakerEmbeddingExtractor(cfg)
        self.whisper = {n: WhisperModel(str(folder / n), device="cpu", compute_type="int8") for n in (models.WHISPER_EN, models.WHISPER)}

    def find_faces(self, im: np.ndarray) -> tuple[np.ndarray, list]:
        s = min(1, 1280 / max(im.shape[:2]))
        im = cv2.resize(im, None, fx=s, fy=s)
        self.detector.setInputSize((im.shape[1], im.shape[0]))
        _, f = self.detector.detect(im)
        return im, [] if f is None else list(f)

    def faces(self, video: Path) -> dict:
        """Where faces are, four times a second, in parts of the frame."""
        info = next((s for s in probe(video)["streams"] if s.get("codec_type") == "video"), None)
        if info is None:
            raise Unreadable("The file has no picture.")
        fps, out = video_fps(info), []
        step = max(1, round(fps / 4))
        for n, im in enumerate(frames(video)):
            if n % step:
                continue
            small, found = self.find_faces(im)
            h, w = small.shape[:2]
            out += [{"at": round(n / fps, 2), **{k: round(float(v) / d, 4) for k, v, d in zip("xywh", f[:4], (w, h, w, h))}} for f in found]
        return {"faces": out}

    def embed_face(self, im: np.ndarray, f) -> np.ndarray:
        return self.recogniser.feature(self.recogniser.alignCrop(im, f)).copy()

    def cosine(self, a, b) -> float:
        return self.recogniser.match(a, b, cv2.FaceRecognizerSF_FR_COSINE)

    def face_refs(self, pictures: list[Path]) -> list:
        out = []
        for p in pictures:
            try:
                im = cv2.imdecode(np.fromfile(p, np.uint8), cv2.IMREAD_COLOR)
            except cv2.error:
                im = None
            if im is None:
                raise Unreadable("A reference picture can't be read.")
            im, f = self.find_faces(im)
            if f:
                out.append(self.embed_face(im, max(f, key=lambda x: x[2] * x[3])))
        return out

    def transcribe(self, a: np.ndarray, lang: str | None, expected: bool) -> list[Word]:
        if len(a) < RATE // 10:
            return []
        w = self.whisper[models.WHISPER_EN if lang == "en" else models.WHISPER]
        # Where nobody should speak, the voice filter keeps Whisper from inventing words over wind or music.
        # Where somebody does, it could drop a whispered line.
        segments, _ = w.transcribe(a, language=lang, word_timestamps=True, condition_on_previous_text=False, vad_filter=not expected)
        return [Word(x.word.strip(), x.start, x.end) for s in segments for x in s.words]

    def embed_voice(self, a: np.ndarray) -> np.ndarray:
        s = self.speaker.create_stream()
        s.accept_waveform(RATE, a)
        s.input_finished()
        e = np.array(self.speaker.compute(s))
        return e / np.linalg.norm(e)

    def voice_ref(self, path: Path) -> np.ndarray | None:
        from faster_whisper.vad import collect_chunks, get_speech_timestamps

        a = sound(path)[: RATE * 30]
        a = np.concatenate([np.zeros(0, np.float32), *collect_chunks(a, get_speech_timestamps(a))[0]])
        return self.embed_voice(a) if len(a) >= VOICE_SECONDS * RATE else None

    def voices(self, a: np.ndarray, heard: list[Word], people: list[Person], lines: list[Line], lang: str | None) -> tuple[list[dict], list[dict]]:
        rows, out = [], []
        speakers = {x.person for x in lines}
        if len(speakers) == 1:  # one speaker: the longer the sample, the surer the score
            parts = [(lines[0].person, None, heard)]
        else:
            of = lines_of([w.text for w in heard], [x.text for x in lines], lang)
            parts = [(x.person, i, [w for w, o in zip(heard, of) if o == i]) for i, x in enumerate(lines)]
        refs: dict[int, np.ndarray | None] = {}
        for person, line, ws in parts:
            p = people[person]
            if not p.voice or not ws:
                continue
            if person not in refs:
                refs[person] = self.voice_ref(p.voice)
                if refs[person] is None:
                    out.append(finding("F-VOICE", "warn", f"The voice sample of {p.name} has less than {VOICE_SECONDS} s of speech, so the voice was not compared."))
            if refs[person] is None:
                continue
            speech = np.concatenate([a[int(w.start * RATE) : int(w.end * RATE)] for w in ws])
            seconds = len(speech) / RATE
            score = float(self.embed_voice(speech) @ refs[person]) if seconds >= VOICE_SECONDS else None
            rows.append({"name": p.name, "line": None if line is None else line + 1, "score": None if score is None else round(score, 2), "seconds": round(seconds, 2)})
            if score is not None and score < VOICE_WARN:
                where = "" if line is None else f" in line {line + 1}"
                bad = score < VOICE_FAIL
                out.append(finding("F-VOICE", "fail" if bad else "warn", f"The voice{where} {'does not match' if bad else 'may not match'} the sample of {p.name}: likeness {score:.2f}, {VOICE_WARN} or more is a match."))
        return rows, out

    def fit(self, video: Path, speech: Path, cuts: list[float]) -> dict:
        return self.lips.fit(video, speech, cuts)

    def check(self, video: Path, people: list[Person], lines: list[Line], language: str) -> dict:
        began = time.monotonic()
        fps = video_fps(probe(video))

        motion, faces, n = Motion(), Faces(people, [self.face_refs(p.faces) for p in people]), 0
        for im in frames(video):
            motion.add(im)
            if n % STEP == 0:
                small, found = self.find_faces(im)
                faces.add([self.embed_face(small, f) for f in found if f[2] > FACE_MIN and f[14] > FACE_SCORE], self.cosine)
            n += 1
        if not n:
            raise Unreadable("The video has no frames.")

        lang, a = language_code(language), sound(video)
        heard = self.transcribe(a, lang, bool(lines))
        voice_rows, voice_finds = self.voices(a, heard, people, lines, lang) if lines else ([], [])
        face_nums, face_finds = faces.result()
        motion_nums, motion_finds = motion.result(fps)
        return {
            "measured": {
                "frames": n, "seconds": round(n / fps, 2), **face_nums, "heard": " ".join(w.text for w in heard),
                "words": word_times(heard, n / fps),
                "speech_ends": round(heard[-1].end, 2) if heard else None, "voices": voice_rows, **motion_nums, "took_s": round(time.monotonic() - began, 1),
            },
            "findings": face_finds + spoken(heard, lines, lang, n / fps) + voice_finds + motion_finds,
        }
