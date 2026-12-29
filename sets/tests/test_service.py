"""Real renders of the example kitchen."""
import json
import struct
import threading
import urllib.error
import urllib.request
import zlib
from http.server import ThreadingHTTPServer

import pytest

from service import Handler

ACTORS = [{"name": "Mara", "mark": "at the sink", "color": "#d33a2c", "facing": "camera"}]


@pytest.fixture(scope="module")
def url():
    s = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=s.serve_forever, daemon=True).start()
    yield f"http://127.0.0.1:{s.server_port}"
    s.shutdown()
    s.server_close()


def send(url, body):
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    data = None if body is None else body if isinstance(body, bytes) else json.dumps(body).encode()
    try:
        with opener.open(urllib.request.Request(url, data)) as r:
            return r.status, r.read()
    except urllib.error.HTTPError as e:
        return e.code, json.load(e)["error"]


def pixels(png: bytes):
    """Reads an 8-bit PNG: width, height and a function that gives one pixel."""
    assert png[:8] == b"\x89PNG\r\n\x1a\n"
    at, data = 8, b""
    while at < len(png):
        n, kind = struct.unpack(">I4s", png[at:at + 8])
        if kind == b"IHDR":
            w, h, depth, color = struct.unpack(">IIBB", png[at + 8:at + 18])
        elif kind == b"IDAT":
            data += png[at + 8:at + 8 + n]
        at += n + 12
    assert depth == 8
    ch = {0: 1, 2: 3}[color]
    raw, rows, prev = zlib.decompress(data), [], bytearray(w * ch)
    for y in range(h):
        f, row = raw[y * (w * ch + 1)], bytearray(raw[y * (w * ch + 1) + 1:(y + 1) * (w * ch + 1)])
        for i in range(w * ch):
            a, b, c = row[i - ch] if i >= ch else 0, prev[i], prev[i - ch] if i >= ch else 0
            p = a + b - c
            paeth = min((a, b, c), key=lambda x: abs(p - x))
            row[i] = (row[i] + (0, a, b, (a + b) // 2, paeth)[f]) & 255
        rows.append(row)
        prev = row
    return w, h, lambda x, y: tuple(rows[y][x * ch:x * ch + ch])


def test_health_schema_and_check(url, kitchen):
    assert json.loads(send(url + "/health", None)[1])["ok"]
    assert "cameras" in json.loads(send(url + "/schema", None)[1])["properties"]
    assert send(url + "/check", {"set": kitchen})[0] == 200
    kitchen["marks"][0]["at"] = [90, 0]
    status, why = send(url + "/check", {"set": kitchen})
    assert status == 400 and "marks[0]" in why


@pytest.mark.parametrize("body, status", [(b"{", 400), (b"[]", 400), ({"set": 1}, 400), (b" " * (2 << 20), 413)])
def test_bad_requests(url, body, status):
    assert send(url + "/still", body)[0] == status


@pytest.mark.parametrize("w, h", [(448, 256), (256, 448)])
def test_still(url, kitchen, w, h):
    status, png = send(url + "/still", {"set": kitchen, "camera": "sink medium", "width": w, "height": h, "actors": ACTORS})
    assert status == 200
    gw, gh, at = pixels(png)
    assert (gw, gh) == (w, h)
    r, g, b = at(int(w * .625), int(h * .55))  # the red mannequin stands right of the middle
    assert r > 100 and r > 2 * g and r > 2 * b


def test_depth_is_brighter_near_the_camera(url, kitchen):
    q = {"set": kitchen, "camera": "wide", "width": 448, "height": 256}
    status, png = send(url + "/still", {**q, "pass": "depth"})
    assert status == 200
    _, _, at = pixels(png)
    assert at(150, 205)[0] > at(150, 60)[0] + 40  # the table, then the back wall


def test_clip(url, kitchen):
    q = {"set": kitchen, "camera": "push in to the sink", "width": 256, "height": 448, "frames": 22,
         "actors": [{**ACTORS[0], "mark": "door", "path": ["front of the table", "by the window"]}]}
    status, mp4 = send(url + "/clip", q)
    assert status == 200 and mp4[4:8] == b"ftyp"
    assert send(url + "/still", q)[0] == 400


def test_a_crash_is_reported(url, kitchen, monkeypatch):
    monkeypatch.setattr("service.sys.executable", "/bin/false")
    status, why = send(url + "/still", {"set": kitchen, "camera": "wide", "width": 64, "height": 64})
    assert status == 500 and "could not render" in why
