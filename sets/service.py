"""HTTP service: POST /still and /clip render a set, POST /check only checks it, POST /fit repairs small mistakes, GET /schema has the format, GET /health says that it is ready."""
import argparse
import json
import logging
import os
import subprocess
import sys
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

from setcode import SCHEMA, BadSet, check_set, fit, read_shot

log = logging.getLogger("sets")
MAX_BYTES = 1 << 20


class RenderFailed(RuntimeError):
    pass


def render(shot: dict, limit: float) -> bytes:
    """Runs Blender in its own process, so a crash or a leak can't take the service down."""
    with tempfile.TemporaryDirectory(prefix="sets-") as d:
        folder = Path(d)
        (folder / "shot.json").write_text(json.dumps(shot))
        try:
            p = subprocess.run([sys.executable, str(Path(__file__).parent / "render.py"), d], capture_output=True, text=True, errors="replace", timeout=limit)
        except subprocess.TimeoutExpired as e:
            raise RenderFailed(f"The render took over {limit:g} s.") from e
        out = folder / ("out.mp4" if "frames" in shot else "out.png")
        if p.returncode or not out.is_file() or not out.stat().st_size:
            log.error("render failed with code %s\n%s\n%s", p.returncode, p.stdout[-2000:], p.stderr[-4000:])
            raise RenderFailed("Blender could not render this. The service log has the reason.")
        return out.read_bytes()


class Handler(BaseHTTPRequestHandler):
    server_version, sys_version = "sets", ""
    timeout = 60
    limit = 900.0
    one = threading.Lock()

    def answer(self, status: int, body, kind: str = "application/json") -> None:
        b = body if isinstance(body, bytes) else json.dumps(body, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(b)))
        self.send_header("Connection", "close")
        self.end_headers()
        self.wfile.write(b)
        self.close_connection = True

    def do_GET(self) -> None:
        if self.path == "/health":
            self.answer(200, {"ok": True, "renders": ["still", "depth", "clip"]})
        elif self.path == "/schema":
            self.answer(200, SCHEMA)
        else:
            self.answer(404, {"error": "Not found."})

    def do_POST(self) -> None:
        if self.path not in ("/check", "/fit", "/still", "/clip"):
            return self.answer(404, {"error": "Not found."})
        try:
            length = int(self.headers.get("Content-Length", ""))
        except ValueError:
            return self.answer(411, {"error": "Send a Content-Length."})
        if not 0 <= length <= MAX_BYTES:
            return self.answer(413, {"error": "The set is over 1 MB."})
        try:
            try:
                q = json.loads(self.rfile.read(length))
            except (ValueError, RecursionError) as e:
                raise BadSet("The request isn't valid JSON.") from e
            if self.path == "/check":
                check_set(q.get("set") if isinstance(q, dict) else None)
                return self.answer(200, {"ok": True})
            if self.path == "/fit":
                return self.answer(200, fit(q.get("set") if isinstance(q, dict) else None))
            shot = read_shot(q)
            clip = self.path == "/clip"
            if clip != ("frames" in shot) or (clip and shot["pass"] != "color"):
                raise BadSet("A clip needs frames, and a still takes none. Only a still can show depth.")
            with self.one:  # a render uses every core
                start = time.monotonic()
                out = render(shot, self.limit)
                log.info("%s %dx%d in %.1f s", self.path, shot["width"], shot["height"], time.monotonic() - start)
        except BadSet as e:
            return self.answer(400, {"error": str(e)})
        except RenderFailed as e:
            return self.answer(500, {"error": str(e)})
        except TimeoutError:
            return self.answer(408, {"error": "The upload took too long."})
        except Exception:
            log.exception("request failed")
            return self.answer(500, {"error": "The render failed. The service log has the reason."})
        self.answer(200, out, "video/mp4" if clip else "image/png")

    def log_message(self, fmt: str, *args) -> None:
        log.info(fmt, *args)


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--host", default="127.0.0.1", help="there is no login, so keep it private")
    p.add_argument("--port", type=int, default=8091)
    a = p.parse_args()
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(message)s")
    Handler.limit = float(os.environ.get("SETS_TIMEOUT_S", "900"))
    # Fails now rather than at the first render when Blender or one of its libraries is missing.
    subprocess.run([sys.executable, "-c", "import bpy, os; os._exit(0)"], check=True)
    srv = ThreadingHTTPServer((a.host, a.port), Handler)
    log.info("ready on %s:%d", a.host, a.port)
    srv.serve_forever()


if __name__ == "__main__":
    main()
