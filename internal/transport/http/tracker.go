package httpapi

import (
	"embed"
	"net/http"
	"path"
)

// The optional customer tracker page (P2-09 "minimal HTML/CSS/JS tracker"):
// plain static files embedded in the binary and served from this origin. The
// page reads only the real API (GET /api/orders/{id}, the SSE stream at
// GET /api/orders/{id}/track and, for operators, POST /api/auth/login); it has
// no server-side state, adds no data and never receives a token in its URL.
//
//go:embed web/track.html web/app.mjs web/sse.mjs web/state.mjs web/style.css
var trackerFS embed.FS

// trackerCSP allows only same-origin scripts, styles and API calls: no inline
// script or style, no third-party origin, no framing.
const trackerCSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// trackerAssets is the closed set of files under /track/ and their types.
var trackerAssets = map[string]string{
	"app.mjs":   "text/javascript; charset=utf-8",
	"sse.mjs":   "text/javascript; charset=utf-8",
	"state.mjs": "text/javascript; charset=utf-8",
	"style.css": "text/css; charset=utf-8",
}

func (s *Server) trackerPage(w http.ResponseWriter, _ *http.Request) {
	serveTrackerFile(w, "track.html", "text/html; charset=utf-8")
}

func (s *Server) trackerAsset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	ct, ok := trackerAssets[name]
	if !ok || path.Base(name) != name {
		writeEnvelope(w, r, http.StatusNotFound, "NOT_FOUND", "No such resource.", nil)
		return
	}
	serveTrackerFile(w, name, ct)
}

func serveTrackerFile(w http.ResponseWriter, name, contentType string) {
	b, err := trackerFS.ReadFile("web/" + name)
	if err != nil { // unreachable: the embed list and the allowlist match (tested)
		http.Error(w, "missing asset", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Security-Policy", trackerCSP)
	h.Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}
