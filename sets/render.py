"""Builds a checked set in Blender and renders it: python render.py <folder>, which holds shot.json. Run once per picture."""
import json
import math
import os
import sys
from pathlib import Path

os.environ.setdefault("LIBGL_ALWAYS_SOFTWARE", "1")
import bpy
from mathutils import Vector

FPS = 24
WALL = 0.12  # thickness
SKY = "#d5e3ec"
WALK = 1.3  # metres per second
STRIDE = 1.4  # metres for two steps


def linear(color: str) -> tuple[float, float, float, float]:
    c = [int(color[i:i + 2], 16) / 255 for i in (1, 3, 5)]
    return (*(x / 12.92 if x <= 0.04045 else ((x + 0.055) / 1.055) ** 2.4 for x in c), 1.0)


def shade(color: str, k: float) -> str:
    return "#" + "".join(f"{min(255, round(int(color[i:i + 2], 16) * k)):02x}" for i in (1, 3, 5))


def material(color: str, glow: float = 0):
    name = f"{color}{glow or ''}"
    if m := bpy.data.materials.get(name):
        return m
    m = bpy.data.materials.new(name)
    m.diffuse_color, m.roughness, m.specular_intensity = linear(color), 0.9, 0.1
    b = m.node_tree.nodes["Principled BSDF"]
    b.inputs["Base Color"].default_value = linear(color)
    b.inputs["Roughness"].default_value = 0.85
    if glow:
        b.inputs["Emission Color"].default_value = linear(color)
        b.inputs["Emission Strength"].default_value = glow
    return m


def mesh(name: str, shape: str):
    """Unit shapes: 1 wide, deep and high, with the origin in the middle of the underside."""
    if m := bpy.data.meshes.get(shape):
        return m
    n, verts, faces = 32, [], []
    if shape == "box":
        verts = [(x, y, z) for z in (0, 1) for x, y in ((-.5, -.5), (.5, -.5), (.5, .5), (-.5, .5))]
        faces = [(3, 2, 1, 0), (4, 5, 6, 7), (0, 1, 5, 4), (1, 2, 6, 5), (2, 3, 7, 6), (3, 0, 4, 7)]
    else:  # turned around the z axis from a profile of (radius, height)
        profile = {
            "cylinder": [(.5, 0), (.5, 1)],
            "sphere": [(.5 * math.sin(math.pi * i / 16), .5 - .5 * math.cos(math.pi * i / 16)) for i in range(17)],
            "bowl": [(.22, 0), (.36, .3), (.46, .65), (.5, 1), (.46, 1), (.4, .65), (.3, .35), (.1, .15)],
        }[shape]
        for r, z in profile:
            verts += [(r * math.cos(math.tau * i / n), r * math.sin(math.tau * i / n), z) for i in range(n)]
        for k in range(len(profile) - 1):
            faces += [(k * n + i, k * n + (i + 1) % n, (k + 1) * n + (i + 1) % n, (k + 1) * n + i) for i in range(n)]
        faces += [tuple(reversed(range(n))), tuple(range(len(verts) - n, len(verts)))]
    m = bpy.data.meshes.new(shape)
    m.from_pydata(verts, [], faces)
    if shape != "box":
        for p in m.polygons:
            p.use_smooth = len(p.vertices) == 4
    m.materials.append(None)
    m.validate()
    return m


class Builder:
    def __init__(self, shot: dict):
        self.shot, self.set, self.room = shot, shot["set"], shot["set"]["room"]
        self.n = 0

    def empty(self, at, turn=0.0, parent=None):
        o = bpy.data.objects.new("pivot", None)
        bpy.context.collection.objects.link(o)
        o.location, o.rotation_euler, o.parent = at, (0, 0, math.radians(turn)), parent
        return o

    def solid(self, shape, at, size, color, parent=None, glow=0.0, tilt=(0, 0, 0)):
        o = bpy.data.objects.new(shape, mesh(shape, shape))
        bpy.context.collection.objects.link(o)
        self.n += 1
        grow = self.n % 9 * 0.0002  # two faces in exactly the same plane would render black
        o.location, o.scale, o.parent, o.rotation_euler = at, [x + grow for x in size], parent, tilt
        o.material_slots[0].link = "OBJECT"
        o.material_slots[0].material = material(color, glow)
        return o

    # --- Room

    def build(self):
        r, w, d, h = self.room, self.room["width"], self.room["depth"], self.room["height"]
        walls, ceiling = r.get("walls", ["back", "front", "left", "right"]), r.get("ceiling", True)
        if walls:
            self.solid("box", (w / 2, d / 2, -WALL), (w + 2 * WALL, d + 2 * WALL, WALL), r["floor_color"])
        else:  # outdoors the ground goes on
            self.solid("box", (w / 2, d / 2, -WALL), (400, 400, WALL), r["floor_color"])
        eyes = [self.shot["camera"]["at"]] + ([self.shot["camera"]["move"]["at"]] if "frames" in self.shot and "move" in self.shot["camera"] else [])
        out = {"back": lambda e: e[1] > d, "front": lambda e: e[1] < 0, "left": lambda e: e[0] < 0, "right": lambda e: e[0] > w}
        for side in walls:  # a wall between the camera and the room is left out, as on a film set
            if not any(out[side](e) for e in eyes):
                self.wall(side)
        if ceiling and not any(e[2] > h for e in eyes):
            self.solid("box", (w / 2, d / 2, h), (w + 2 * WALL, d + 2 * WALL, WALL), r["ceiling_color"])
        if walls and "floor_accent" in r:
            self.floor()
        for o in self.set["objects"]:
            self.object(o)

    def wall(self, side: str):
        w, d, h = self.room["width"], self.room["depth"], self.room["height"]
        length = w if side in ("back", "front") else d
        # Local x runs along the wall as its center values do, and local y points out of the room.
        at, turn, flip = {"back": ((0, d, 0), 0, 1), "front": ((0, 0, 0), 0, -1), "right": ((w, 0, 0), 90, -1), "left": ((0, 0, 0), 90, 1)}[side]
        p = self.empty(at, turn)
        holes = [o for o in self.set["openings"] if o["wall"] == side]
        ends = (-WALL, length + WALL) if side in ("back", "front") else (0, length)
        cuts = sorted({*ends, *(x for o in holes for x in (o["center"] - o["width"] / 2, o["center"] + o["width"] / 2))})
        for a, b in zip(cuts, cuts[1:]):
            if b - a < 1e-6:
                continue
            z = 0.0
            for o in sorted((o for o in holes if abs(o["center"] - (a + b) / 2) < o["width"] / 2), key=lambda o: o["bottom"]):
                self.panel(p, a, b, z, o["bottom"], flip)
                z = o["bottom"] + o["height"]
            self.panel(p, a, b, z, h, flip)
        for o in holes:
            self.opening(p, o, flip)
        for t in self.room.get("tiles", []):
            if t["wall"] == side:
                self.tiles(p, t, flip)

    def panel(self, parent, a, b, low, high, flip):
        if high - low > 1e-4:
            self.solid("box", ((a + b) / 2, flip * WALL / 2, low), (b - a, WALL, high - low), self.room["wall_color"], parent)

    def opening(self, parent, o, flip):
        c, z, w, h, color = o["center"], o["bottom"], o["width"], o["height"], o.get("color", "#f4f1ea")
        t, deep, y = min(0.07, w / 6, h / 6), WALL + 0.04, flip * (WALL / 2 - 0.01)

        def bar(x, low, bw, bh, by=y, bd=deep, col=color):
            self.solid("box", (x, by, low), (bw, bd, bh), col, parent)

        bar(c - w / 2 + t / 2, z, t, h)
        bar(c + w / 2 - t / 2, z, t, h)
        bar(c, z + h - t, w - 2 * t, t)
        if o["kind"] == "door":
            bar(c, z, w - 2 * t, h - t, flip * WALL / 2, 0.04)
            for low, high in ((0.12, 0.42), (0.5, 0.92)):
                bar(c, z + h * low, w * 0.6, h * (high - low), flip * (WALL / 2 - 0.025), 0.02, shade(color, 0.9))
            self.solid("sphere", (c + w / 2 - t - 0.07, -flip * 0.03, z + min(1.0, h / 2)), (0.06, 0.06, 0.06), "#b08d3c", parent)
        elif o["kind"] != "opening":
            bar(c, z, w - 2 * t, t)
            bar(c, z - 0.03, w + 0.1, 0.03, -flip * 0.02, 0.14)  # sill
            thin = t * 0.45
            if o["kind"] == "sash_window":
                bar(c, z + h / 2 - t / 3, w - 2 * t, t * 0.7, bd=0.06)
                bar(c, z + t, thin, h - 2 * t, bd=0.04)
            elif w > 0.9:
                bar(c, z + t, thin, h - 2 * t, bd=0.04)

        if o["kind"] != "opening" and "curtains" in o:
            each, rail = w * 0.24, z + h + 0.06
            self.solid("cylinder", (c, -flip * 0.09, rail), (0.02, 0.02, 0.02), "#8a6a3a", parent)
            bar(c, rail + 0.03, w + 0.24, 0.02, -flip * 0.09, 0.02, "#8a6a3a")
            for s in (-1, 1):  # folds, so it reads as cloth
                for i in range(5):
                    bar(c + s * (w / 2 + 0.06 - each * (i + 0.5) / 5), max(0.02, z - 0.08), each / 5, rail + 0.03 - max(0.02, z - 0.08), -flip * (0.07 + 0.03 * (i % 2)), 0.03, o["curtains"])

    def tiles(self, parent, t, flip):
        a, b, low, high, size = t["from"], t["to"], t["bottom"], t["top"], 0.15
        self.solid("box", ((a + b) / 2, -flip * 0.004, low), (b - a, 0.008, high - low), t["color"], parent)
        joint = shade(t["color"], 0.82)
        for i in range(1, min(80, math.ceil((high - low) / size))):
            self.solid("box", ((a + b) / 2, -flip * 0.009, low + i * size), (b - a, 0.002, 0.005), joint, parent)
        for i in range(1, min(80, math.ceil((b - a) / size))):
            self.solid("box", (a + i * size, -flip * 0.009, low), (0.005, 0.002, high - low), joint, parent)

    def floor(self):
        w, d, size, color = self.room["width"], self.room["depth"], 0.4, self.room["floor_accent"]
        joint = shade(self.room["floor_color"], 0.85)
        for i in range(1, math.ceil(w / size)):
            self.solid("box", (i * size, d / 2, 0), (0.006, d, 0.001), joint)
        for i in range(1, math.ceil(d / size)):
            self.solid("box", (w / 2, i * size, 0), (w, 0.006, 0.001), joint)
            for k in range(1, math.ceil(w / size)):
                self.solid("box", (k * size, i * size, 0), (0.09, 0.09, 0.002), color, tilt=(0, 0, math.pi / 4))

    # --- Furniture. In every preset the front is towards -y and the origin is in the middle of the underside.

    def object(self, o):
        p = self.empty(o["at"], o.get("turn", 0))
        w, d, h = o["size"]
        c = o["color"]
        a = o.get("accent")
        make = getattr(self, "make_" + o["shape"], None)
        if make:
            make(p, w, d, h, c, a)
        else:
            self.solid(o["shape"], (0, 0, 0), (w, d, h), c, p)
        for x in o.get("parts", []):
            self.solid(x["shape"], x["at"], x["size"], x["color"], p)

    def doors(self, p, w, d, low, h, color, knob):
        n = max(1, round(w / 0.55))
        each = w / n
        for i in range(n):
            x = -w / 2 + each * (i + 0.5)
            self.solid("box", (x, -d / 2 - 0.008, low + 0.015), (each - 0.025, 0.018, h - 0.03), color, p)
            self.solid("box", (x, -d / 2 - 0.018, low + 0.075), (each - 0.15, 0.006, h - 0.15), shade(color, 0.93), p)
            side = (1 if i % 2 == 0 else -1) * (each / 2 - 0.045)
            self.solid("sphere", (x + side, -d / 2 - 0.03, low + h * (0.85 if low < 0.8 and p.location.z < 0.8 else 0.12)), (0.035, 0.035, 0.035), knob, p)

    def make_counter(self, p, w, d, h, c, a):
        top = min(0.04, h / 4)
        kick = min(0.1, h / 4)
        self.solid("box", (0, 0.03, 0), (w, d - 0.06, kick), shade(c, 0.6), p)
        self.solid("box", (0, 0.015, kick), (w, d - 0.03, h - top - kick), c, p)
        self.doors(p, w, d - 0.06, kick, h - top - kick, c, "#b08d3c")
        self.solid("box", (0, 0, h - top), (w, d, top), a or "#b98a56", p)

    def make_cupboard(self, p, w, d, h, c, a):
        self.solid("box", (0, 0.01, 0), (w, d - 0.02, h), c, p)
        self.doors(p, w, d - 0.02, 0, h, c, a or "#b08d3c")

    def make_sink(self, p, w, d, h, c, a):
        """The basin lies on a worktop, and h is the height of the tap."""
        a, rim = a or "#b08d3c", 0.035
        self.solid("box", (0, 0, 0), (w - 0.01, d - 0.01, 0.008), shade(c, 0.55), p)
        for x, y, sx, sy in ((0, d / 2 - rim, w, rim * 2), (0, -d / 2 + rim / 2, w, rim), (-w / 2 + rim / 2, -rim / 2, rim, d - 3 * rim), (w / 2 - rim / 2, -rim / 2, rim, d - 3 * rim)):
            self.solid("box", (x, y, 0), (sx, sy, 0.03), c, p)
        y, r = d / 2 - rim, 0.028
        self.solid("cylinder", (0, y, 0.03), (r, r, h - 0.03), a, p)
        self.solid("box", (0, y - d * 0.22, h - r), (r, d * 0.44 + r, r), a, p)
        self.solid("cylinder", (0, y - d * 0.44, h - 0.07), (r, r, 0.06), a, p)
        for x in (-0.1, 0.1):
            self.solid("cylinder", (x, y, 0.03), (0.03, 0.03, 0.05), a, p)
            self.solid("box", (x, y, 0.08), (0.07, 0.02, 0.015), a, p)

    def legs(self, p, w, d, h, t, c):
        for x in (-1, 1):
            for y in (-1, 1):
                self.solid("box", (x * (w / 2 - t), y * (d / 2 - t), 0), (t, t, h), c, p)

    def make_table(self, p, w, d, h, c, a):
        top = min(0.04, h / 4)
        self.legs(p, w, d, h - top, 0.06, a or c)
        self.solid("box", (0, 0, h - top - 0.08), (w - 0.12, d - 0.12, 0.08), a or c, p)
        self.solid("box", (0, 0, h - top), (w, d, top), c, p)

    def make_chair(self, p, w, d, h, c, a):
        seat = h * 0.5
        self.legs(p, w, d, seat - 0.04, 0.04, c)
        self.solid("box", (0, 0, seat - 0.04), (w, d, 0.04), a or c, p)
        for x in (-1, 1):
            self.solid("box", (x * (w / 2 - 0.02), d / 2 - 0.02, seat), (0.04, 0.04, h - seat), c, p)
        for k in (0.45, 0.8):
            self.solid("box", (0, d / 2 - 0.02, seat + (h - seat) * k), (w - 0.08, 0.02, (h - seat) * 0.18), c, p)

    def make_shelf(self, p, w, d, h, c, a):
        t = 0.03
        if h < 0.15:  # one board on two brackets
            self.solid("box", (0, 0, h - t), (w, d, t), c, p)
            for x in (-1, 1):
                self.solid("box", (x * w * 0.38, d * 0.1, 0), (0.025, d * 0.8, h - t), a or shade(c, 0.8), p)
            return
        for x in (-1, 1):
            self.solid("box", (x * (w / 2 - t / 2), 0, 0), (t, d, h), c, p)
        self.solid("box", (0, d / 2 - 0.005, 0), (w, 0.01, h), shade(c, 0.85), p)
        n = max(1, round(h / 0.38))
        for i in range(n + 1):
            self.solid("box", (0, 0, (h - t) * i / n), (w - 2 * t, d - 0.01, t), c, p)

    def make_bed(self, p, w, d, h, c, a):
        a, base = a or "#eeeae2", min(0.3, h * 0.4)
        self.solid("box", (0, d / 2 - 0.03, 0), (w, 0.06, h), c, p)
        self.solid("box", (0, -0.03, 0.06), (w, d - 0.06, base - 0.06), c, p)
        self.solid("box", (0, -0.03, base), (w - 0.06, d - 0.1, 0.2), a, p)
        n = 2 if w > 1.2 else 1
        for i in range(n):
            self.solid("box", ((i - (n - 1) / 2) * w / 2, d / 2 - 0.3, base + 0.2), (w / n * 0.8, 0.38, 0.11), shade(a, 1.06), p)

    def make_sofa(self, p, w, d, h, c, a):
        arm, seat = min(0.18, w / 6), min(0.42, h * 0.55)
        self.solid("box", (0, -0.1, 0.06), (w - 2 * arm, d - 0.21, seat - 0.18), c, p)
        self.solid("box", (0, d / 2 - 0.1, 0.06), (w, 0.2, h - 0.06), c, p)
        for x in (-1, 1):
            self.solid("box", (x * (w / 2 - arm / 2), -0.1, 0.06), (arm, d - 0.2, seat + 0.12), c, p)
        n = max(1, round((w - 2 * arm) / 0.7))
        each = (w - 2 * arm) / n
        for i in range(n):
            x = -w / 2 + arm + each * (i + 0.5)
            self.solid("box", (x, -0.1, seat - 0.12), (each - 0.015, d - 0.2, 0.12), a or shade(c, 1.12), p)
            self.solid("box", (x, d / 2 - 0.26, seat), (each - 0.02, 0.12, h - seat - 0.06), a or shade(c, 1.12), p)

    def make_lamp(self, p, w, d, h, c, a):
        top = min(h * 0.35, w)
        self.solid("cylinder", (0, 0, 0), (w * 0.6, d * 0.6, 0.02), c, p)
        self.solid("cylinder", (0, 0, 0.02), (0.025, 0.025, h - top), c, p)
        self.solid("cylinder", (0, 0, h - top), (w, d, top), a or "#f3e6c4", p, glow=0.6)

    # --- People

    def actor(self, a):
        """A plain mannequin that faces -y. Returns its root and the pivots of its arms and legs."""
        h, c, sit = a["height"], a["color"], a["pose"] == "sit"
        root = self.empty((*a["at"], 0), turn_to(a["at"], a["look_at"]))
        hip = a["seat"] + 0.045 * h if sit else 0.52 * h
        skin = shade(c, 1.25) if max(linear(c)[:3]) < 0.8 else shade(c, 0.8)
        body = self.empty((0, 0, hip), 0, root)

        def part(shape, at, size, color=c, parent=body, tilt=(0, 0, 0)):
            return self.solid(shape, tuple(x * h for x in at), tuple(x * h for x in size), color, parent, tilt=tilt)

        part("sphere", (0, 0, -0.06), (0.19, 0.125, 0.14))
        part("cylinder", (0, 0, -0.01), (0.15, 0.1, 0.2))
        part("sphere", (0, 0, 0.08), (0.215, 0.13, 0.24))
        part("cylinder", (0, 0, 0.28), (0.055, 0.055, 0.08))
        part("sphere", (0, -0.005, 0.345), (0.1, 0.12, 0.135))
        part("sphere", (0, -0.034, 0.355), (0.08, 0.07, 0.1), skin)  # the face is another shade, and has a nose
        part("sphere", (0, -0.072, 0.39), (0.02, 0.03, 0.035), skin)
        limbs = []
        for x in (-1, 1):
            shoulder = self.empty((x * 0.118 * h, 0, 0.27 * h), 0, body)
            part("sphere", (0, 0, -0.03), (0.058, 0.06, 0.06), parent=shoulder)
            part("cylinder", (0, 0, -0.17), (0.05, 0.055, 0.17), parent=shoulder)
            elbow = self.empty((0, 0, -0.17 * h), 0, shoulder)
            part("sphere", (0, 0, -0.024), (0.048, 0.048, 0.048), parent=elbow)
            part("cylinder", (0, 0, -0.15), (0.04, 0.042, 0.15), parent=elbow)
            part("sphere", (0, -0.005, -0.215), (0.035, 0.05, 0.085), skin, elbow)
            hipj = self.empty((x * 0.05 * h, 0, 0), 0, body)
            part("cylinder", (0, 0, -0.25), (0.075, 0.08, 0.26), parent=hipj)
            knee = self.empty((0, 0, -0.25 * h), 0, hipj)
            part("sphere", (0, 0, -0.035), (0.07, 0.07, 0.07), parent=knee)
            part("cylinder", (0, 0, -0.245), (0.055, 0.06, 0.245), parent=knee)
            part("sphere", (0, -0.035, -0.272), (0.055, 0.145, 0.055), shade(c, 0.6), knee)
            elbow.rotation_euler.x = math.radians(-42 if sit else -12)
            if sit:
                hipj.rotation_euler.x = math.radians(-88)
                knee.rotation_euler.x = math.radians(88)
                shoulder.rotation_euler.x = math.radians(-46)  # hands above a table
            limbs.append((x, shoulder, hipj, knee))
        return root, body, hip, limbs

    # --- Light

    def lights(self):
        r = self.room
        for x in self.set["lights"]:
            sun = x["kind"] == "sun"
            light = bpy.data.lights.new(x["name"], "SUN" if sun else "POINT")
            light.color = linear(x["color"])[:3]
            light.energy = x["strength"] * (4 if sun else 20)
            if sun:
                light.angle = 0.03
            else:
                light.shadow_soft_size = 0.08
            o = bpy.data.objects.new(x["name"], light)
            bpy.context.collection.objects.link(o)
            o.location = x["at"]
            if sun:
                o.rotation_euler = (Vector(x["look_at"]) - Vector(x["at"])).to_track_quat("-Z", "Y").to_euler()
        if r.get("ceiling", True) and r.get("walls") != []:  # light that would come from the rest of the film set
            light = bpy.data.lights.new("fill", "AREA")
            light.shape, light.size, light.size_y = "RECTANGLE", r["width"] * 0.8, r["depth"] * 0.8
            light.energy = 3.2 * r["width"] * r["depth"]
            light.color = (1.0, 0.98, 0.95)
            o = bpy.data.objects.new("fill", light)
            bpy.context.collection.objects.link(o)
            o.location = (r["width"] / 2, r["depth"] / 2, r["height"] - 0.03)
            o.visible_camera = False


def turn_to(a, b) -> float:
    """Degrees that turn something facing -y at a towards b."""
    return math.degrees(math.atan2(b[0] - a[0], -(b[1] - a[1])))


def aim(at, look_at):
    return (Vector(look_at) - Vector(at)).to_track_quat("-Z", "Y")


def ease(t: float) -> float:
    return t * t * (3 - 2 * t)


def walk(a: dict, seconds: float, t: float) -> tuple[list[float], float, float]:
    """Where an actor is after t seconds: position, turn and metres walked."""
    pts = [a["at"], *a["path"]]
    legs = [math.dist(p, q) for p, q in zip(pts, pts[1:])]
    total = sum(legs)
    if total < 0.01:
        return a["at"], turn_to(a["at"], a["look_at"]), 0
    wait = 0.4
    speed = max(WALK, total / max(seconds - 2 * wait, 0.5))  # hurries when the way is long
    gone = min(max(t - wait, 0) * speed, total)
    left, at, turn = gone, pts[-1], 0.0
    for p, q, n in zip(pts, pts[1:], legs):
        if n < 0.01:
            continue
        turn = turn_to(p, q)
        if left <= n:
            at = [p[0] + (q[0] - p[0]) * left / n, p[1] + (q[1] - p[1]) * left / n]
            break
        left -= n
    end = max(t - wait - total / speed, 0) / wait
    if end > 0 and math.dist(pts[-1], a["look_at"]) > 0.01:
        want = turn_to(pts[-1], a["look_at"])
        turn += ((want - turn + 180) % 360 - 180) * min(end, 1)
    return at, turn, gone


def animate(shot, cam, people):
    n = shot["frames"]
    c = shot["camera"]
    end = c.get("move", c)
    last = None
    turns = {}
    for f in range(n):
        k = ease(f / (n - 1))
        at = [x + (y - x) * k for x, y in zip(c["at"], end["at"])]
        look = [x + (y - x) * k for x, y in zip(c["look_at"], end["look_at"])]
        q = aim(at, look)
        if last and q.dot(last) < 0:
            q.negate()
        last = q.copy()
        cam.location, cam.rotation_quaternion = at, q
        cam.keyframe_insert("location", frame=f + 1)
        cam.keyframe_insert("rotation_quaternion", frame=f + 1)
        for i, (a, (root, _, _, limbs)) in enumerate(people):
            if a["pose"] == "sit" or not a["path"]:
                continue
            (x, y), turn, gone = walk(a, n / FPS, f / FPS)
            if i in turns:  # the short way round
                turn = turns[i] + min(max((turn - turns[i] + 180) % 360 - 180, -15), 15)
            turns[i] = turn
            total = sum(math.dist(p, q) for p, q in zip([a["at"], *a["path"]], a["path"]))
            swing = math.sin(math.tau * gone / STRIDE) * 24 * min(1, gone / 0.2, max(total - gone, 0) / 0.2)
            root.location, root.rotation_euler = (x, y, 0), (0, 0, math.radians(turn))
            root.keyframe_insert("location", frame=f + 1)
            root.keyframe_insert("rotation_euler", frame=f + 1)
            for side, shoulder, hip, knee in limbs:
                for o, deg in ((hip, side * swing), (shoulder, -side * swing * 0.8), (knee, max(-side * swing, 0) * -0.9)):
                    o.rotation_euler.x = math.radians(-deg)
                    o.keyframe_insert("rotation_euler", index=0, frame=f + 1)


def render(shot: dict, folder: Path):
    bpy.ops.wm.read_factory_settings(use_empty=True)
    scene = bpy.context.scene
    b = Builder(shot)
    b.build()
    people = [(a, b.actor(a)) for a in shot["actors"]]

    data = bpy.data.cameras.new("camera")
    data.lens, data.sensor_width, data.sensor_fit = shot["camera"]["lens"], 36, "AUTO"
    data.clip_start, data.clip_end = 0.02, 300
    cam = bpy.data.objects.new("camera", data)
    bpy.context.collection.objects.link(cam)
    cam.rotation_mode = "QUATERNION"
    cam.location, cam.rotation_quaternion = shot["camera"]["at"], aim(shot["camera"]["at"], shot["camera"]["look_at"])
    scene.camera = cam

    world = bpy.data.worlds.new("sky")
    world.color = linear(SKY)[:3]
    scene.world = world
    r = scene.render
    r.resolution_x, r.resolution_y, r.resolution_percentage, r.fps = shot["width"], shot["height"], 100, FPS
    r.threads_mode, r.threads = "FIXED", int(os.environ.get("SETS_THREADS") or os.process_cpu_count())
    scene.view_settings.view_transform = "Standard"
    if "frames" in shot:
        animate(shot, cam, people)
        workbench(scene)
        scene.frame_start, scene.frame_end = 1, shot["frames"]
        r.image_settings.media_type = "VIDEO"
        r.image_settings.file_format = "FFMPEG"
        r.ffmpeg.format, r.ffmpeg.codec, r.ffmpeg.constant_rate_factor, r.ffmpeg.ffmpeg_preset = "MPEG4", "H264", "HIGH", "GOOD"
        r.ffmpeg.audio_codec = "NONE"
        r.use_file_extension = False
        r.filepath = str(folder / "out.mp4")
        bpy.ops.render.render(animation=True)
        return
    if shot["pass"] == "depth":
        depth(scene, shot)
    else:
        b.lights()
        cycles(scene, 10)
    r.image_settings.file_format, r.image_settings.color_mode = "PNG", "BW" if shot["pass"] == "depth" else "RGB"
    r.filepath = str(folder / "out.png")
    bpy.ops.render.render(write_still=True)


def cycles(scene, samples: int):
    scene.render.engine = "CYCLES"
    c = scene.cycles
    c.device, c.samples, c.use_adaptive_sampling, c.use_denoising = "CPU", samples, False, samples > 1
    c.max_bounces, c.diffuse_bounces, c.glossy_bounces, c.caustics_reflective, c.caustics_refractive = 2, 2, 0, False, False
    n = world_nodes(scene.world)
    n.inputs["Color"].default_value, n.inputs["Strength"].default_value = linear(SKY), 1.0


def world_nodes(world):
    return world.node_tree.nodes.get("Background") or world.node_tree.nodes.new("ShaderNodeBackground")


def workbench(scene):
    """A clip has over 100 frames, so it uses the viewport engine: flat light and no shadows. It only guides movement."""
    scene.render.engine = "BLENDER_WORKBENCH"
    sh = scene.display.shading
    scene.display.render_aa = "FXAA"  # 8 samples take four times as long
    sh.light, sh.color_type, sh.show_specular_highlight = "STUDIO", "MATERIAL", False
    sh.show_cavity, sh.cavity_type = True, "SCREEN"
    sh.background_type = "WORLD"
    scene.view_settings.exposure = 0.7


def depth(scene, shot):
    """Near is white and far is black, measured straight ahead from the camera."""
    r = shot["set"]["room"]
    at = Vector(shot["camera"]["at"])
    far = max((Vector((x, y, z)) - at).length for x in (0, r["width"]) for y in (0, r["depth"]) for z in (0, r["height"]))
    m = bpy.data.materials.new("depth")
    t = m.node_tree
    t.nodes.clear()
    info, scale = t.nodes.new("ShaderNodeCameraData"), t.nodes.new("ShaderNodeMapRange")
    glow, out = t.nodes.new("ShaderNodeEmission"), t.nodes.new("ShaderNodeOutputMaterial")
    for i, v in ((1, 0.3), (2, far), (3, 1.0), (4, 0.02)):
        scale.inputs[i].default_value = v
    t.links.new(info.outputs["View Z Depth"], scale.inputs[0])
    t.links.new(scale.outputs[0], glow.inputs["Color"])
    t.links.new(glow.outputs[0], out.inputs["Surface"])
    bpy.context.view_layer.material_override = m
    cycles(scene, 1)
    world_nodes(scene.world).inputs["Strength"].default_value = 0
    scene.view_settings.view_transform = "Raw"


if __name__ == "__main__":
    where = Path(sys.argv[1])
    render(json.loads((where / "shot.json").read_text()), where)
    sys.stdout.flush()
    os._exit(0)  # Blender's own shutdown can crash after the file is written
