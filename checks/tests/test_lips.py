import numpy as np

from lips import align, phrases

FPS = 24


def mouth(seconds, *spoken):
    g = np.full(int(seconds * FPS), 0.3)
    for a, b in spoken:
        g[int(a * FPS) : int(b * FPS)] = 5
    return g


def test_phrases():
    a = np.zeros(16000 * 3, np.float32)
    for s, e in ((0.8, 1.5), (2.1, 2.7)):
        a[int(s * 16000) : int(e * 16000)] = 0.2
    assert phrases(a) == [(0.8, 1.5), (2.1, 2.7)]
    assert phrases(np.zeros(0, np.float32)) == []


def test_a_late_mouth_moves_its_phrase():
    first, second = align(mouth(6, (0.8, 1.5), (3.1, 3.8)), FPS, [(0.8, 1.5), (2.1, 2.7)], [0, 4])
    assert first["to"] == 0.8 and not first["off"]
    assert abs(second["to"] - 3.12) < 0.06 and not second["off"]


def test_what_must_not_move():
    said = [(1.0, 1.6)]
    # In time, unseen, and closed with no movement near.
    assert align(mouth(4, (1.0, 1.6)), FPS, said, [])[0]["to"] == 1.0
    unseen = align(np.full(96, np.nan), FPS, said, [])[0]
    assert unseen["to"] == 1.0 and unseen["open"] is None and not unseen["off"]
    closed = align(mouth(4), FPS, said, [])[0]
    assert closed["to"] == 1.0 and closed["off"]
    # Somebody else speaks after the cut.
    assert align(mouth(4, (2.1, 2.8)), FPS, said, [0, 2.0])[0]["off"]
