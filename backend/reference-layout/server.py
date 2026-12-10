"""Internal, single-request OCR runtime. No URLs or filesystem paths in requests."""
import base64
import json
import os
import threading
from pathlib import Path
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from rapidocr_onnxruntime import RapidOCR

from layout import analyze, analyze_generated, compose, decode, encode, finalize, validate_fit

FONT = os.environ.get("REFERENCE_LAYOUT_FONT", "/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc")
ENGINE = RapidOCR(intra_op_num_threads=1, inter_op_num_threads=1)
if not Path(FONT).is_file():
    raise RuntimeError("configured layout font unavailable")
SLOT = threading.BoundedSemaphore(1)
BODY_LIMIT = 90 << 20


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def respond(self, status, value):
        body = json.dumps(value, ensure_ascii=False, separators=(",", ":")).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        self.respond(200 if self.path == "/health" else 404, {"ready": self.path == "/health"})

    def do_POST(self):
        if self.path != "/v1/layout":
            self.respond(404, {"error": "not_found"})
            return
        self.connection.settimeout(120)
        try:
            length = int(self.headers.get("Content-Length", "0"))
        except ValueError:
            length = 0
        if not 0 < length <= BODY_LIMIT:
            self.respond(413, {"error": "invalid_size"})
            return
        if not SLOT.acquire(blocking=False):
            self.respond(503, {"error": "busy"})
            return
        try:
            raw = self.rfile.read(length)
            if len(raw) != length:
                raise ValueError("incomplete body")
            request = json.loads(raw)
            action = request["action"]
            if action == "validate":
                self.respond(200, {"issues": validate_fit(request.get("regions") or [], request.get("replacements") or [], FONT)})
                return
            source = decode(base64.b64decode(request["source"], validate=True))
            if action == "analyze":
                result = {"regions": analyze(source, ENGINE)}
            elif action == "compose":
                result = {"image": base64.b64encode(encode(compose(source, request.get("regions") or [], request.get("replacements") or [], FONT))).decode()}
            elif action == "finalize":
                generated = decode(base64.b64decode(request["generated"], validate=True))
                actual = analyze_generated(generated, ENGINE)
                output = finalize(source, generated, request.get("regions") or [], request.get("replacements") or [], actual, request.get("productTexts") or [], FONT, detail_photo_grid=request.get('detailPhotoGrid') is True)
                result = {"image": base64.b64encode(encode(output)).decode()}
            else:
                raise ValueError("invalid action")
            self.respond(200, result)
        except (ValueError, KeyError, TypeError, OSError):
            self.respond(422, {"error": "invalid_layout"})
        except Exception:
            self.respond(500, {"error": "processing_failed"})
        finally:
            SLOT.release()


if __name__ == "__main__":
    # Only the trusted backend network should expose this service. No host port
    # is published by the deployment overlay.
    ThreadingHTTPServer((os.environ.get("REFERENCE_LAYOUT_BIND", "127.0.0.1"), 8087), Handler).serve_forever()
