"""Serves this folder and the TV app's shaders on localhost, and saves what the bench posts to ./out.

    python apps/tools/hearth/serve.py        then open http://localhost:8765/
"""
import http.server
import pathlib
import re

HERE = pathlib.Path(__file__).resolve().parent
RAW = HERE.parent.parent / "tv/src/main/res/raw"
OUT = HERE / "out"


class Handler(http.server.SimpleHTTPRequestHandler):
    def translate_path(self, path):
        name = path.split("?")[0].lstrip("/")
        if name.startswith("raw/"):
            return str(RAW / pathlib.PurePosixPath(name[4:]).name)
        return str(HERE / (name or "index.html")) if ".." not in name else str(HERE / "404")

    def end_headers(self):
        self.send_header("Cache-Control", "no-store")
        super().end_headers()

    def do_POST(self):
        name = self.path.split("/")[-1]
        if not re.fullmatch(r"[\w.-]+", name) or name.startswith("."):
            return self.send_error(400)
        OUT.mkdir(exist_ok=True)
        (OUT / name).write_bytes(self.rfile.read(int(self.headers["Content-Length"])))
        self.send_response(204)
        self.end_headers()

    def log_message(self, *a):
        pass


class Server(http.server.ThreadingHTTPServer):
    request_queue_size = 128


Server(("127.0.0.1", 8765), Handler).serve_forever()
