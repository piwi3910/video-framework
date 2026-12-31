import subprocess

import numpy as np
import pytest

from measure import Faces, Line, Motion, Person, Unreadable, Word, frames, probe, sound, spoken, word_times


def codes(finds):
    return [(f["code"], f["severity"]) for f in finds]


def clip(path, *filters, seconds=4):
    vf = ",".join(["testsrc2=size=336x192:rate=24", *filters])
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", vf, "-t", str(seconds), "-pix_fmt", "yuv420p", str(path)], check=True)
    m = Motion()
    for im in frames(path):
        m.add(im)
    return m.result(24)


def test_motion(tmp_path):
    assert clip(tmp_path / "a.mp4")[1] == []
    assert codes(clip(tmp_path / "b.mp4", "loop=loop=20:size=1:start=20")[1]) == [("F-FREEZE", "fail")]
    assert clip(tmp_path / "c.mp4", "trim=end_frame=73,tpad=stop_mode=clone:stop=23")[1] == []  # a held pose at the end
    n, f = clip(tmp_path / "d.mp4", "drawbox=c=black:t=fill:enable='between(n,30,33)'")
    assert ("F-BLACK", "fail") in codes(f) and "4 black frames" in f[0]["detail"] and n["hard_cuts"] == 2
    assert codes(clip(tmp_path / "e.mp4", "negate=enable='gte(n,40)'")[1]) == [("F-CUT", "fail")]


def test_a_playlist_is_not_opened(tmp_path):
    (tmp_path / "secret.txt").write_text("x")
    p = tmp_path / "x.mp4"
    p.write_text(f"#EXTM3U\n#EXTINF:1,\nfile://{tmp_path}/secret.txt\n")
    for f in (probe, sound):
        with pytest.raises(Unreadable):
            f(p)
    p.write_text(f"ffconcat version 1.0\nfile {tmp_path}/secret.txt\n")
    with pytest.raises(Unreadable):
        probe(p)


def cosine(a, b):
    return float(np.dot(a, b))


def run_faces(people, refs, seen):
    f = Faces(people, refs)
    for s in seen:
        f.add(s, cosine)
    return f.result()


A, B, C = np.eye(3)


def test_faces_are_matched_to_people():
    two = [Person("Ann", ["a"]), Person("Bea", ["b"])]
    n, f = run_faces(two, [[A], [B]], [[B, A]] * 3)
    assert f == [] and [p["face_median"] for p in n["people"]] == [1, 1]
    assert codes(run_faces(two, [[A], [B]], [[A, C]] * 3)[1]) == [("F-FACE", "fail")]
    assert codes(run_faces(two, [[A], [B]], [[A, B, C]] * 3)[1]) == [("F-COUNT", "fail")]


def test_faces_that_cannot_be_judged():
    ann = [Person("Ann", ["a"])]
    assert codes(run_faces(ann, [[A]], [[]] * 3)[1]) == [("F-FACE", "warn")]
    assert codes(run_faces(ann, [[]], [[C]] * 3)[1]) == [("F-FACE", "warn")]
    # Bea has no pictures, so an unknown face may be hers and must not count against Ann.
    n, f = run_faces([*ann, Person("Bea")], [[A], []], [[C]] * 3)
    assert codes(f) == [("F-FACE", "warn")] and n["people"][0]["face_median"] is None


def test_spoken():
    w = [Word("Come", 1, 1.3), Word("back.", 1.3, 1.9)]
    line = [Line(0, "Come back!")]
    assert spoken(w, line, "en", 3) == []
    assert codes(spoken(w, line, "en", 2)) == [("F-TAIL", "warn")]
    assert codes(spoken(w, [], "en", 3)) == codes(spoken([], line, "en", 3)) == [("F-WORDS", "fail")]
    assert spoken([], [], "en", 3) == []
    f = spoken(w, [Line(0, "Go home.")], "en", 3)
    assert '"Come back."' in f[0]["detail"] and '"Go home."' in f[0]["detail"]


LINES = ["I told you I would come back.", "You never asked me what I wanted.", "This is where it ends."]


@pytest.mark.parametrize("name, line, want", [
    ("ref_s1_v2_00001_", 0, []), ("ref_s2_v2_00001_", 1, []), ("ref_s3_v2_00001_", 2, []), ("real_take1", 1, []), ("real_take2", 1, []),
    ("ref_s1_4st_00001_", 0, ["F-WORDS"]), ("ref_s2_4st_00001_", 1, ["F-WORDS"]), ("ref_s3_4st_00001_", 2, ["F-WORDS"]),
])
def test_real_takes(checker, media, name, line, want):
    her = Person("Vanessa", [media / "cast_front_00001_.png", media / "cast_side_00001_.png"], media / "tts/ref.wav")
    r = checker.check(media / f"{name}.mp4", [her], [Line(0, LINES[line])], "English")
    assert [f["code"] for f in r["findings"]] == want


def test_word_times():
    heard = [Word("Come", -0.1, 0.4), Word("back.", 0.4, 2.31)]
    assert word_times(heard, 2.0) == [{"word": "Come", "start": 0, "end": 0.4}, {"word": "back.", "start": 0.4, "end": 2.0}]


def test_faces_of_a_real_video(tmp_path):
    """No model needed: every frame has one face in its upper left quarter."""
    import numpy as np

    from measure import Checker

    v = tmp_path / "v.mp4"
    subprocess.run(["ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=200x400:r=24:d=1", "-pix_fmt", "yuv420p", str(v)], check=True)
    c = Checker.__new__(Checker)
    c.find_faces = lambda im: (im, [np.array([0, 0, im.shape[1] / 2, im.shape[0] / 2, 0.9])])
    got = c.faces(v)["faces"]
    assert [f["at"] for f in got] == [0, 0.25, 0.5, 0.75] and got[0] == {"at": 0, "x": 0, "y": 0, "w": 0.5, "h": 0.5}
