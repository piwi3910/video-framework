import json
import threading
import urllib.error
import urllib.request
from http.server import ThreadingHTTPServer

import pytest

import models
from measure import Unreadable
from service import Handler

SPEC = {"people": [{"name": "Ann", "faces": 2, "voice": True}], "lines": [{"person": 0, "text": "Hi."}], "language": "English"}
FILES = {"video": b"v" * 200_000, "face_0_0": b"f0", "face_0_1": b"f1", "voice_0": b"\r\n--x\r\n"}


class Stub:
    def check(self, video, people, lines, language):
        data = video.read_bytes()
        if data == b"bad":
            raise Unreadable("no")
        if data == b"boom":
            raise RuntimeError("secret")
        p = people[0]
        self.folder = video.parent
        self.got = len(data), p.name, [f.read_bytes() for f in p.faces], p.voice.read_bytes(), lines[0].text, language
        return {"measured": {}, "findings": []}


    def faces(self, video):
        return {"faces": []}

    def fit(self, video, speech, cuts):
        return {"phrases": [], "got": [speech.read_bytes().decode(), cuts]}


@pytest.fixture
def server():
    class H(Handler):
        checker, max_bytes, one = Stub(), 1 << 20, threading.Lock()

    s = ThreadingHTTPServer(("127.0.0.1", 0), H)
    threading.Thread(target=s.serve_forever, daemon=True).start()
    yield f"http://127.0.0.1:{s.server_port}", H.checker
    s.shutdown()
    s.server_close()


def send(url, parts, kind="multipart/form-data; boundary=BOUND", end=b"--BOUND--\r\n", path="/check"):
    body = b"".join(b'--BOUND\r\nContent-Disposition: form-data; name="' + k.encode() + b'"; filename="../../etc/x"\r\nContent-Type: a/b\r\n\r\n' + v + b"\r\n" for k, v in parts) + end
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        with opener.open(urllib.request.Request(url + path, body, {"Content-Type": kind})) as r:
            return r.status, json.load(r)
    except urllib.error.HTTPError as e:
        return e.code, json.load(e)


def spec(**changes):
    return [("spec", json.dumps({**SPEC, **changes}).encode()), *FILES.items()]


def test_check(server):
    url, stub = server
    assert send(url, spec()) == (200, {"measured": {}, "findings": []})
    assert stub.got == (200_000, "Ann", [b"f0", b"f1"], b"\r\n--x\r\n", "Hi.", "English")
    assert not stub.folder.exists()


@pytest.mark.parametrize("parts, status", [
    ([("video", b"v")], 400),
    ([("../x", b"v")], 400),
    ([("video", b"a"), ("video", b"b")], 400),
    (spec(people=[{"name": "Ann", "faces": 3}]), 400),
    (spec(lines=[{"person": -1, "text": "x"}]), 400),
    (spec(people="x"), 400),
    ([("spec", b"not json"), ("video", b"v")], 400),
    ([("video", b"x" * (1 << 20))], 413),
    ([("spec", b"{}"), ("video", b"bad")], 422),
    ([("spec", b"{}"), ("video", b"boom")], 500),
])
def test_bad_uploads(server, parts, status):
    got, body = send(server[0], parts)
    assert got == status and "secret" not in body["error"]


def test_damaged_form(server):
    assert send(server[0], spec(), end=b"")[0] == 400
    assert send(server[0], spec(), kind="application/json")[0] == 400


def test_a_wrong_checksum_is_refused(tmp_path, monkeypatch):
    src = tmp_path / "src"
    src.write_bytes(b"model")
    good = models.sha256(src)
    monkeypatch.setattr(models, "FILES", {"a/m.onnx": (src.as_uri(), "0" * 64)})
    with pytest.raises(SystemExit, match="expected"):
        models.fetch(tmp_path / "out")
    assert not [p for p in (tmp_path / "out").rglob("*") if p.is_file()]
    monkeypatch.setattr(models, "FILES", {"a/m.onnx": (src.as_uri(), good)})
    assert (models.fetch(tmp_path / "out") / "a/m.onnx").read_bytes() == b"model"


def test_lips(server):
    url, _ = server
    parts = [("video", b"v"), ("speech", b"s"), ("spec", b'{"cuts": [0, 4]}')]
    assert send(url, parts, path="/lips") == (200, {"phrases": [], "got": ["s", [0.0, 4.0]]})
    assert send(url, parts[:1], path="/lips")[0] == 400
    assert send(url, parts[:2] + [("spec", b'{"cuts": ["x"]}')], path="/lips")[0] == 400


def test_faces(server):
    url, _ = server
    assert send(url, [("video", b"v")], path="/faces") == (200, {"faces": []})
    assert send(url, [("spec", b"{}")], path="/faces")[0] == 400
