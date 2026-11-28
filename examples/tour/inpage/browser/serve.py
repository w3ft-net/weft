"""Serves site/ for local development, with the fallback a single-page app needs:
a path that is not a file gets index.html, so /dashboards works on reload."""
import http.server
import os
import sys

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "site")


class Handler(http.server.SimpleHTTPRequestHandler):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=ROOT, **kwargs)

    def send_head(self):
        path = self.translate_path(self.path)
        if not os.path.exists(path) and not self.path.startswith("/api/"):
            self.path = "/index.html"
        return super().send_head()

    def end_headers(self):
        # Always revalidate: the wasm and the glue are rebuilt while this runs.
        self.send_header("Cache-Control", "no-cache")
        # SharedArrayBuffer, which the shell's blocking requests ride on, needs the
        # page cross-origin isolated. credentialless keeps Google Fonts and the CDN.
        self.send_header("Cross-Origin-Opener-Policy", "same-origin")
        self.send_header("Cross-Origin-Embedder-Policy", "credentialless")
        super().end_headers()


if __name__ == "__main__":
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 8100
    http.server.ThreadingHTTPServer(("127.0.0.1", port), Handler).serve_forever()
