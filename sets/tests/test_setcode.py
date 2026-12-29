import json
from pathlib import Path

import pytest

from setcode import BadSet, check_set, fit, read_shot


def shot(kitchen, **q):
    return read_shot({"set": kitchen, "camera": "wide", "width": 640, "height": 360, **q})


def actor(**x):
    return {"name": "Mara", "mark": "at the sink", "color": "#d33a2c", **x}


def test_the_example_is_valid(kitchen):
    assert check_set(kitchen) is kitchen


@pytest.mark.parametrize("change, says", [
    (lambda s: s.pop("room"), "needs 'room'"),
    (lambda s: s.update(code="import os"), "unknown field 'code'"),
    (lambda s: s["objects"][0].update(shape="__import__"), "must be one of"),
    (lambda s: s["objects"][0].update(color="red"), "objects[0].color must be a colour"),
    (lambda s: s["objects"][0].update(size=[1, 1, float("nan")]), "must be a number"),
    (lambda s: s["objects"][0].update(size=[1, 1, True]), "must be a number"),
    (lambda s: s["objects"][0].update(at=[0, 3.3, 0]), "goes through the left wall"),
    (lambda s: s["objects"][0].update(size=[3.6, 0.6, 3]), "goes through the ceiling"),
    (lambda s: s["objects"][1].update(name="Counter"), "Two objects are called"),
    (lambda s: s["openings"][0].update(center=3.5), "sticks out of the right wall"),
    (lambda s: s["openings"].append({**s["openings"][0], "name": "b", "center": 2.6}), "overlaps tall window"),
    (lambda s: s["marks"][0].update(at=[1.5, 1.45]), "is inside table"),
    (lambda s: s["marks"][0].update(at=[9, 1]), "outside the room"),
    (lambda s: s["cameras"][0].update(at=[0.3, 3.25, 1]), "is inside fridge"),
    (lambda s: s["cameras"][0].update(look_at=s["cameras"][0]["at"]), "looks at its own spot"),
    (lambda s: s["lights"][0].pop("look_at"), "needs a look_at"),
    (lambda s: s.update(cameras=[]), "1 to 12 entries"),
])
def test_mistakes_get_a_plain_reason(kitchen, change, says):
    change(kitchen)
    with pytest.raises(BadSet) as e:
        check_set(kitchen)
    assert says in str(e.value)


def test_facing_and_path(kitchen):
    q = shot(kitchen, actors=[actor(facing="camera", path=["by the window"]), actor(name="Tom", mark="Left Chair", facing="mara")])
    mara, tom = q["actors"]
    assert mara["look_at"] == [1.2, -1.2] and mara["path"] == [[3.55, 1.7]]
    assert tom["look_at"] == [3.55, 1.7] and tom["pose"] == "sit"


@pytest.mark.parametrize("q, says", [
    ({"camera": "roof"}, "no camera called 'roof'"),
    ({"actors": [actor(mark="moon")]}, "no mark called 'moon'"),
    ({"actors": [actor(facing="nobody")]}, "Nobody can face"),
    ({"actors": [actor(path=["left chair"])]}, "would walk through"),
    ({"actors": [actor(mark="left chair", path=["door"])]}, "sits, so"),
    ({"frames": 120}, "17k+5"),
    ({"width": 641}, "even"),
    ({"width": 9000}, "64 to 2048"),
    ({"script": "x"}, "unknown field"),
])
def test_bad_shots(kitchen, q, says):
    with pytest.raises(BadSet) as e:
        shot(kitchen, **q)
    assert says in str(e.value)


def test_outdoors(kitchen):
    kitchen["room"].update(walls=[], ceiling=False, tiles=[])
    kitchen["openings"] = []
    check_set(kitchen)


def test_fit_moves_things_back_into_the_room():
    s = json.loads((Path(__file__).parent.parent / "examples" / "kitchen.json").read_text())
    room, o, m = s["room"], s["objects"][0], s["marks"][0]
    o["at"][1] = room["depth"] + 0.1
    s["objects"].append({**json.loads(json.dumps(o)), "at": [room["width"] / 2, 0.5, room["height"]]})
    m["at"] = [30, 30]
    with pytest.raises(BadSet):
        check_set(s)
    out = fit(s)
    check_set(out)
    assert len(out["objects"]) == len(s["objects"]) and out["objects"][-1]["name"].endswith(" 2")
    assert s["marks"][0]["at"] == [30, 30], "the input stays as it was"


def test_fit_leaves_out_what_is_there_twice(kitchen):
    twin = {**kitchen["objects"][0], "name": "lower cupboards", "shape": "cupboard"}
    kitchen["objects"].append(twin)
    kitchen["room"]["tiles"].append({"wall": "back", "from": 3, "to": 1, "bottom": 0, "top": 1, "color": "#ffffff"})
    out = fit(kitchen)
    assert "lower cupboards" not in [o["name"] for o in out["objects"]] and "sink" in [o["name"] for o in out["objects"]]
    assert len(out["room"]["tiles"]) == 1
