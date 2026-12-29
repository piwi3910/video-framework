"""The set code: a plain JSON description of a place. Nothing in it is ever run."""
import json
import math
import re
from pathlib import Path

SCHEMA = json.loads((Path(__file__).parent / "schema.json").read_text())
TYPES = {"object": dict, "array": list, "string": str, "boolean": bool, "number": (int, float)}
WALLS = ("back", "front", "left", "right")
SLACK = 0.05  # how far furniture may stick into a wall


class BadSet(ValueError):
    pass


def check_shape(v, s: dict, where: str) -> None:
    """Checks v against the part of JSON Schema that schema.json uses."""
    s = {**SCHEMA["$defs"][s["$ref"].split("/")[-1]], **s} if "$ref" in s else s
    kind = s["type"]
    if not isinstance(v, TYPES[kind]) or (kind == "number" and (isinstance(v, bool) or not math.isfinite(v))):
        raise BadSet(f"{where} must be {'an' if kind[0] in 'ao' else 'a'} {kind}.")
    if kind == "object":
        if extra := [k for k in v if k not in s["properties"]]:
            raise BadSet(f"{where} has an unknown field {str(extra[0])[:40]!r}. It takes: {', '.join(s['properties'])}.")
        if missing := [k for k in s["required"] if k not in v]:
            raise BadSet(f"{where} needs {missing[0]!r}.")
        for k, x in v.items():
            check_shape(x, s["properties"][k], f"{where}.{k}" if where != "The set" else k)
    elif kind == "array":
        lo, hi = s.get("minItems", 0), s.get("maxItems", 1000)
        if not lo <= len(v) <= hi:
            raise BadSet(f"{where} must have {lo if lo == hi else f'{lo} to {hi}'} entries, not {len(v)}.")
        for i, x in enumerate(v):
            check_shape(x, s["items"], f"{where}[{i}]")
    elif kind == "string":
        if "enum" in s and v not in s["enum"]:
            raise BadSet(f"{where} must be one of: {', '.join(s['enum'])}.")
        if "pattern" in s and not re.fullmatch(s["pattern"], v):
            raise BadSet(f"{where} must be a colour such as #c8a165.")
        if not s.get("minLength", 0) <= len(v.strip()) or len(v) > s.get("maxLength", 1000):
            raise BadSet(f"{where} must have {s.get('minLength', 0)} to {s.get('maxLength', 1000)} characters.")
    elif kind == "number" and not s.get("minimum", v) <= v <= s.get("maximum", v):
        raise BadSet(f"{where} must be {s['minimum']} to {s['maximum']}, not {v:g}.")


def footprint(o: dict) -> tuple[float, float]:
    """Half the width and depth that an object takes along x and y after its turn."""
    a = math.radians(o.get("turn", 0))
    w, d = o["size"][0] / 2, o["size"][1] / 2
    return abs(w * math.cos(a)) + abs(d * math.sin(a)), abs(w * math.sin(a)) + abs(d * math.cos(a))


def inside(o: dict, x: float, y: float) -> bool:
    a = -math.radians(o.get("turn", 0))
    dx, dy = x - o["at"][0], y - o["at"][1]
    return abs(dx * math.cos(a) - dy * math.sin(a)) < o["size"][0] / 2 and abs(dx * math.sin(a) + dy * math.cos(a)) < o["size"][1] / 2


def check_set(s) -> dict:
    """Raises BadSet with one sentence that a person or a model can act on."""
    check_shape(s, SCHEMA, "The set")
    room = s["room"]
    w, d, h = room["width"], room["depth"], room["height"]
    walls = room.get("walls", WALLS)
    for part in ("openings", "objects", "lights", "marks", "cameras"):
        seen = set()
        for x in s[part]:
            if (n := x["name"].strip().lower()) in seen:
                raise BadSet(f"Two {part} are called {x['name']!r}. Give each its own name.")
            seen.add(n)
    for i, o in enumerate(s["openings"]):
        name, length = o["name"], w if o["wall"] in ("back", "front") else d
        if o["wall"] not in walls:
            raise BadSet(f"{name} is in the {o['wall']} wall, which this place doesn't have.")
        if o["center"] - o["width"] / 2 < -1e-6 or o["center"] + o["width"] / 2 > length + 1e-6:
            raise BadSet(f"{name} sticks out of the {o['wall']} wall, which is {length:g} m long.")
        if o["bottom"] + o["height"] > h + 1e-6:
            raise BadSet(f"{name} is higher than the room, which is {h:g} m high.")
        for p in s["openings"][:i]:
            if p["wall"] == o["wall"] and abs(p["center"] - o["center"]) < (p["width"] + o["width"]) / 2 and p["bottom"] < o["bottom"] + o["height"] and o["bottom"] < p["bottom"] + p["height"]:
                raise BadSet(f"{name} overlaps {p['name']} in the {o['wall']} wall.")
    for t in room.get("tiles", []):
        if t["wall"] not in walls:
            raise BadSet(f"There are tiles on the {t['wall']} wall, which this place doesn't have.")
        if not 0 <= t["from"] < t["to"] <= (w if t["wall"] in ("back", "front") else d) + 1e-6 or not 0 <= t["bottom"] < t["top"] <= h + 1e-6:
            raise BadSet(f"The tiles on the {t['wall']} wall don't fit on it. from is less than to, and bottom is less than top.")
    if "floor_accent" in room and w * d > 200:
        raise BadSet("floor_accent is for rooms of up to 200 square metres.")
    for o in s["objects"]:
        x, y, z = o["at"]
        fx, fy = footprint(o)
        for bad, side in ((("left" in walls and x - fx < -SLACK), "left wall"), (("right" in walls and x + fx > w + SLACK), "right wall"),
                          (("front" in walls and y - fy < -SLACK), "front wall"), (("back" in walls and y + fy > d + SLACK), "back wall"),
                          (z < -SLACK, "floor"), (room.get("ceiling", True) and z + o["size"][2] > h + SLACK, "ceiling")):
            if bad:
                raise BadSet(f"{o['name']} goes through the {side}. 'at' is the middle of its underside, and the room is {w:g} x {d:g} x {h:g} m.")
    for x in s["lights"]:
        if x["kind"] == "sun" and ("look_at" not in x or math.dist(x["at"], x["look_at"]) < 0.01):
            raise BadSet(f"The sun {x['name']!r} needs a look_at that differs from at.")
    for m in s["marks"]:
        x, y = m["at"]
        if (walls and not (0 <= x <= w and 0 <= y <= d)):
            raise BadSet(f"The mark {m['name']!r} is outside the room.")
        if math.dist(m["at"], m["look_at"]) < 0.01:
            raise BadSet(f"The mark {m['name']!r} looks at its own spot. Give it another look_at.")
        if m["pose"] == "stand":
            for o in s["objects"]:
                if inside(o, x, y) and o["at"][2] < 1.6 and o["at"][2] + o["size"][2] > 0.25:
                    raise BadSet(f"The mark {m['name']!r} is inside {o['name']}.")
    for c in s["cameras"]:
        check_camera(c, s, f"The camera {c['name']!r}")
    return s


def overlap(o: dict, p: dict) -> float:
    """The part of o, 0 to 1, that is inside p. Two things in the same place are one thing described twice."""
    (ax, ay), (bx, by), part = footprint(o), footprint(p), 1.0
    for (a, x), (b, y) in (((o["at"][0], ax), (p["at"][0], bx)), ((o["at"][1], ay), (p["at"][1], by)),
                           ((o["at"][2] + o["size"][2] / 2, o["size"][2] / 2), (p["at"][2] + p["size"][2] / 2, p["size"][2] / 2))):
        part *= max(0.0, min(a + x, b + y) - max(a - x, b - y)) / (2 * x)
    return part


def fit(s) -> dict:
    """Repairs what a language model gets wrong by a little: things that stick out are moved back into the room or made
    smaller, and an extra that still doesn't fit is left out. What stays wrong is refused by check_set, as always."""
    check_shape(s, SCHEMA, "The set")
    s = json.loads(json.dumps(s))
    room = s["room"]
    w, d, h = room["width"], room["depth"], room["height"]
    walls = room.get("walls", WALLS)
    keep = lambda v, lo, hi: (lo + hi) / 2 if lo > hi else min(max(v, lo), hi)
    for part in ("openings", "objects", "lights", "marks", "cameras"):
        seen: dict[str, int] = {}
        for x in s[part]:
            n = x["name"].strip().lower()
            seen[n] = seen.get(n, 0) + 1
            if seen[n] > 1:
                x["name"] = f"{x['name'].strip()[:55]} {seen[n]}"
    good = []
    for o in s["openings"]:
        if o["wall"] not in walls:
            continue
        length = w if o["wall"] in ("back", "front") else d
        o["width"], o["height"] = min(o["width"], length), min(o["height"], h)
        o["center"], o["bottom"] = keep(o["center"], o["width"] / 2, length - o["width"] / 2), keep(o["bottom"], 0, h - o["height"])
        if not any(p["wall"] == o["wall"] and abs(p["center"] - o["center"]) < (p["width"] + o["width"]) / 2 and p["bottom"] < o["bottom"] + o["height"] and o["bottom"] < p["bottom"] + p["height"] for p in good):
            good.append(o)
    s["openings"] = good
    for o in s["objects"]:
        fx, fy = footprint(o)
        for i, (half, room_size, a, b) in enumerate(((fx, w, "left", "right"), (fy, d, "front", "back"))):
            if a in walls and b in walls and 2 * half > room_size:
                o["size"][0] *= room_size / (2 * half)
                o["size"][1] *= room_size / (2 * half)
                half = room_size / 2
            o["at"][i] = keep(o["at"][i], half if a in walls else -1e9, room_size - half if b in walls else 1e9)
        if room.get("ceiling", True):
            o["size"][2] = min(o["size"][2], h)
            o["at"][2] = min(o["at"][2], h - o["size"][2])
        o["at"][2] = max(o["at"][2], 0)
    s["objects"] = [o for i, o in enumerate(s["objects"]) if not any(overlap(o, p) > 0.6 for p in s["objects"][:i])]
    tiles = []
    for t in room.pop("tiles", []):
        length = w if t["wall"] in ("back", "front") else d
        t["from"], t["to"], t["bottom"], t["top"] = min(t["from"], length), min(t["to"], length), min(t["bottom"], h), min(t["top"], h)
        if t["wall"] in walls and t["from"] < t["to"] and t["bottom"] < t["top"]:
            tiles.append(t)
    if tiles:
        room["tiles"] = tiles
    if w * d > 200:
        room.pop("floor_accent", None)
    for m in s["marks"]:
        if walls:
            m["at"] = [keep(m["at"][0], 0.3, w - 0.3), keep(m["at"][1], 0.3, d - 0.3)]
        if m["pose"] == "stand":
            stands = lambda x, y: any(inside(o, x, y) and o["at"][2] < 1.6 and o["at"][2] + o["size"][2] > 0.25 for o in s["objects"])
            if stands(*m["at"]):  # the nearest free spot
                spots = [(math.dist((x / 10, y / 10), m["at"]), x / 10, y / 10) for x in range(3, int(w * 10) - 2) for y in range(3, int(d * 10) - 2) if not stands(x / 10, y / 10)]
                if spots:
                    m["at"] = list(min(spots)[1:])
        if math.dist(m["at"], m["look_at"]) < 0.01:
            m["look_at"] = [m["at"][0], m["at"][1] - 1]
    for part, least in (("cameras", 1), ("lights", 0)):
        for x in list(s[part]):
            if part == "cameras":
                try:
                    check_camera(x, s, x["name"])
                    continue
                except BadSet:
                    x.pop("move", None)
                    try:
                        check_camera(x, s, x["name"])
                        continue
                    except BadSet:
                        pass
            elif x["kind"] != "sun" or ("look_at" in x and math.dist(x["at"], x["look_at"]) >= 0.01):
                continue
            if len(s[part]) > least:
                s[part].remove(x)
    return check_set(s)


def check_camera(c: dict, s: dict, who: str) -> None:
    for p in (c, c.get("move")):
        if p is None:
            continue
        if math.dist(p["at"], p["look_at"]) < 0.01:
            raise BadSet(f"{who} looks at its own spot. Give it another look_at.")
        if p["at"][2] < 0.02:
            raise BadSet(f"{who} is below the floor.")
        for o in s["objects"]:
            if inside(o, *p["at"][:2]) and o["at"][2] <= p["at"][2] <= o["at"][2] + o["size"][2]:
                raise BadSet(f"{who} is inside {o['name']}.")


def find(s: dict, part: str, name: str) -> dict | None:
    return next((x for x in s[part] if x["name"].strip().lower() == name.strip().lower()), None)


def read_shot(q: dict) -> dict:
    """Turns a render request into plain numbers: size, camera and where each actor is."""
    if not isinstance(q, dict) or (extra := [k for k in q if k not in ("set", "camera", "width", "height", "actors", "pass", "frames")]):
        raise BadSet("The request has an unknown field." if isinstance(q, dict) else "Send a JSON object.")
    s = check_set(q.get("set"))
    size = {"type": "number", "minimum": 64, "maximum": 2048}
    for k in ("width", "height"):
        check_shape(q.get(k), size, k)
        if q[k] % 2:
            raise BadSet(f"{k} must be an even whole number.")
    cam = q.get("camera")
    if isinstance(cam, str):
        if (found := find(s, "cameras", cam)) is None:
            raise BadSet(f"The set has no camera called {cam[:60]!r}. It has: {', '.join(c['name'] for c in s['cameras'])}.")
        cam = found
    else:
        cam = {"name": "custom", **cam} if isinstance(cam, dict) else cam
        check_shape(cam, SCHEMA["properties"]["cameras"]["items"], "camera")
        check_camera(cam, s, "The custom camera")
    actors = q.get("actors", [])
    if not isinstance(actors, list) or len(actors) > 8:
        raise BadSet("A shot takes up to 8 actors.")
    out = []
    for i, a in enumerate(actors):
        check_shape(a, ACTOR, f"actors[{i}]")
        mark = need_mark(s, a["mark"])
        out.append({"name": a["name"], "color": a["color"], "height": a.get("height", 1.7), "pose": mark["pose"], "seat": mark.get("seat", 0.45),
                    "at": mark["at"], "facing": a.get("facing", ""), "look_at": mark["look_at"], "path": [need_mark(s, p)["at"] for p in a.get("path", [])]})
    for a in out:
        if target := a["facing"].strip().lower():
            other = next((b for b in out if b is not a and b["name"].strip().lower() == target), None)
            if target == "camera":
                a["look_at"] = cam["at"][:2]
            elif other:
                a["look_at"] = other["path"][-1] if other["path"] else other["at"]
            else:
                a["look_at"] = place_of(s, a["facing"])
        blocked(s, a)
    shot = {"set": s, "camera": cam, "width": int(q["width"]), "height": int(q["height"]), "actors": out}
    if "frames" in q:
        n = q["frames"]
        if not isinstance(n, int) or isinstance(n, bool) or not 5 <= n <= 362 or n % 17 != 5:
            raise BadSet("frames must be 17k+5 and at most 362, such as 124.")
        shot["frames"] = n
    if q.get("pass", "color") not in ("color", "depth"):
        raise BadSet("pass must be color or depth.")
    shot["pass"] = q.get("pass", "color")
    return shot


def blocked(s: dict, a: dict) -> None:
    """Refuses a walk that goes through furniture."""
    if a["path"] and a["pose"] == "sit":
        raise BadSet(f"{a['name']} sits, so there is no path to walk. Start from a mark where people stand.")
    points = [a["at"], *a["path"]]
    for p, q in zip(points, points[1:]):
        steps = max(1, round(math.dist(p, q) / 0.05))
        for i in range(steps):
            x, y = (u + (v - u) * i / steps for u, v in zip(p, q))
            for o in s["objects"]:
                if inside(o, x, y) and o["at"][2] < 1.6 and o["at"][2] + o["size"][2] > 0.25:
                    raise BadSet(f"{a['name']} would walk through {o['name']}. Add a mark beside it and lead the path over that mark.")


ACTOR = {"type": "object", "required": ["name", "mark", "color"], "properties": {
    "name": {"$ref": "#/$defs/name"}, "mark": {"$ref": "#/$defs/name"}, "color": {"$ref": "#/$defs/color"}, "facing": {"type": "string", "maxLength": 60},
    "height": {"type": "number", "minimum": 0.5, "maximum": 2.5}, "path": {"type": "array", "maxItems": 8, "items": {"$ref": "#/$defs/name"}}}}


def need_mark(s: dict, name: str) -> dict:
    if (m := find(s, "marks", name)) is None:
        raise BadSet(f"The set has no mark called {name[:60]!r}. It has: {', '.join(m['name'] for m in s['marks'])}.")
    return m


def place_of(s: dict, name: str) -> list[float]:
    for part in ("marks", "objects"):
        if x := find(s, part, name):
            return x["at"][:2]
    if o := find(s, "openings", name):
        w, d = s["room"]["width"], s["room"]["depth"]
        return {"back": [o["center"], d], "front": [o["center"], 0], "left": [0, o["center"]], "right": [w, o["center"]]}[o["wall"]]
    raise BadSet(f"Nobody can face {name[:60]!r}: it is not camera, another actor, a mark, an object or an opening.")
