"""HTTP service: POST /check measures one take, POST /lips fits recorded lines to its mouths, GET /health says that it is ready."""
import argparse
import json
import logging
import os
import re
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

from python_multipart.multipart import MultipartParser, parse_options_header

import models
from measure import Checker, Line, Person, Unreadable

log = logging.getLogger("checks")
FIELD = re.compile(r"video|spec|speech|face_\d{1,2}_\d{1,2}|voice_\d{1,2}")
MAX_SPEC = 1 << 20


class BadRequest(ValueError):
    pass


def receive(stream, length: int, content_type: str, folder: Path) -> dict[str, Path]:
    """Writes each part to a numbered file. Names from the request are only looked up, never used as paths."""
    kind, opts = parse_options_header(content_type)
    if kind != b"multipart/form-data" or not opts.get(b"boundary"):
        raise BadRequest("Send multipart/form-data.")
    parts: dict[str, Path] = {}
    head, key, out, ended = {}, bytearray(), None, False
    value = bytearray()

    def field(data, a, b):
        key.extend(data[a:b])

    def val(data, a, b):
        value.extend(data[a:b])

    def header_end():
        head[bytes(key).lower()] = bytes(value)
        key.clear()
        value.clear()

    def headers_done():
        nonlocal out
        _, o = parse_options_header(head.get(b"content-disposition", b""))
        name = o.get(b"name", b"").decode("utf-8", "replace")
        if not FIELD.fullmatch(name) or name in parts:
            raise BadRequest(f"Unexpected field {name[:40]!r}.")
        parts[name] = folder / f"part{len(parts)}"
        out = parts[name].open("wb")

    def data(chunk, a, b):
        out.write(chunk[a:b])

    def part_end():
        nonlocal out
        out.close()
        out = None

    def end():
        nonlocal ended
        ended = True

    parser = MultipartParser(opts[b"boundary"], {
        "on_part_begin": head.clear, "on_header_field": field, "on_header_value": val, "on_header_end": header_end,
        "on_headers_finished": headers_done, "on_part_data": data, "on_part_end": part_end, "on_end": end})
    try:
        while length > 0:
            chunk = stream.read(min(length, 1 << 16))
            if not chunk:
                raise BadRequest("The upload stopped early.")
            length -= len(chunk)
            parser.write(chunk)
    except BadRequest:
        raise
    except ValueError as e:  # the parser's own errors
        raise BadRequest("The form data is damaged.") from e
    finally:
        if out:
            out.close()
    if not ended:
        raise BadRequest("The form data is cut off.")
    return parts


def read_spec(parts: dict[str, Path]) -> tuple[list[Person], list[Line], str]:
    if "video" not in parts or "spec" not in parts:
        raise BadRequest("Send a video and a spec.")
    if parts["spec"].stat().st_size > MAX_SPEC:
        raise BadRequest("The spec is too long.")
    try:
        spec = json.loads(parts["spec"].read_bytes())
        people = []
        for i, p in enumerate(spec.get("people", [])):
            person = Person(str(p["name"])[:200])
            person.faces = [parts[f"face_{i}_{n}"] for n in range(int(p.get("faces", 0)))]
            if p.get("voice"):
                person.voice = parts[f"voice_{i}"]
            people.append(person)
        lines = [Line(int(x["person"]), str(x["text"])) for x in spec.get("lines", []) if str(x["text"]).strip()]
        language = str(spec.get("language", ""))
    except KeyError as e:
        raise BadRequest(f"Missing: {e.args[0]}.") from e
    except (ValueError, TypeError, AttributeError, RecursionError) as e:
        raise BadRequest("The spec has the wrong shape.") from e
    if any(not 0 <= x.person < len(people) for x in lines):
        raise BadRequest("A line names a person who isn't in the list.")
    return people, lines, language


def read_cuts(parts: dict[str, Path]) -> list[float]:
    if not {"video", "speech", "spec"} <= parts.keys() or parts["spec"].stat().st_size > MAX_SPEC:
        raise BadRequest("Send a video, the speech and a spec.")
    try:
        return [float(x) for x in json.loads(parts["spec"].read_bytes()).get("cuts") or []]
    except (ValueError, TypeError, AttributeError, RecursionError) as e:
        raise BadRequest("The spec has the wrong shape.") from e


class Handler(BaseHTTPRequestHandler):
    server_version, sys_version = "checks", ""
    timeout = 60  # a stalled upload must not hold the lock
    checker: Checker
    max_bytes: int
    one = threading.Lock()

    def answer(self, status: int, body: dict) -> None:
        b = json.dumps(body, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.send_header("Connection", "close")
        self.end_headers()
        self.wfile.write(b)
        self.close_connection = True

    def do_GET(self) -> None:
        if self.path == "/health":
            self.answer(200, {"ok": True, "checks": ["faces", "words", "voice", "motion", "lips"]})
        else:
            self.answer(404, {"error": "Not found."})

    def do_POST(self) -> None:
        if self.path not in ("/check", "/lips", "/faces"):
            return self.answer(404, {"error": "Not found."})
        try:
            length = int(self.headers.get("Content-Length", ""))
        except ValueError:
            return self.answer(411, {"error": "Send a Content-Length."})
        if length > self.max_bytes:
            return self.answer(413, {"error": f"The upload is over {self.max_bytes >> 20} MB."})
        try:
            # One at a time, uploads included: a check uses every core, and a queue of uploads would fill the disk.
            with self.one, tempfile.TemporaryDirectory(prefix="checks-") as d:
                parts = receive(self.rfile, length, self.headers.get("Content-Type", ""), Path(d))
                if self.path == "/lips":
                    cuts = read_cuts(parts)
                    result = self.checker.fit(parts["video"], parts["speech"], cuts)
                elif self.path == "/faces":
                    if "video" not in parts:
                        raise BadRequest("Send a video.")
                    result = self.checker.faces(parts["video"])
                else:
                    people, lines, language = read_spec(parts)
                    result = self.checker.check(parts["video"], people, lines, language)
        except BadRequest as e:
            return self.answer(400, {"error": str(e)})
        except Unreadable as e:
            return self.answer(422, {"error": str(e)})
        except TimeoutError:
            return self.answer(408, {"error": "The upload took too long."})
        except Exception:
            log.exception("check failed")
            return self.answer(500, {"error": "The check failed. The service log has the reason."})
        self.answer(200, result)

    def log_message(self, fmt: str, *args) -> None:
        log.info(fmt, *args)


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--host", default="127.0.0.1", help="there is no login, so keep it private")
    p.add_argument("--port", type=int, default=8090)
    p.add_argument("--models", type=Path, default=Path(os.environ.get("CHECKS_MODELS", Path(__file__).parent / "models")))
    p.add_argument("--max-mb", type=int, default=int(os.environ.get("CHECKS_MAX_MB", "256")))
    a = p.parse_args()
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(message)s")
    Handler.checker, Handler.max_bytes = Checker(models.fetch(a.models)), a.max_mb << 20
    srv = ThreadingHTTPServer((a.host, a.port), Handler)
    log.info("ready on %s:%d", a.host, a.port)
    srv.serve_forever()


if __name__ == "__main__":
    main()
