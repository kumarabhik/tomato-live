package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
)

// docsHTML renders interactive docs from /openapi.json with a pinned Swagger
// UI build loaded from a CDN with Subresource Integrity. If the CDN is
// unreachable or blocked, a small same-page fallback renders the operation
// list from /openapi.json so /docs stays useful. The spec itself is always
// available at /openapi.json.
const docsHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Tomato Live API</title>
<link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5.17.14/swagger-ui.css"
  integrity="sha384-wxLW6kwyHktdDGr6Pv1zgm/VGJh99lfUbzSn6HNHBENZlCN7W602k9VkGdxuFvPn" crossorigin="anonymous">
<style>#fallback{font-family:system-ui,sans-serif;max-width:60rem;margin:1rem auto;padding:0 1rem}
#fallback code{background:#f2f2f2;padding:0 .25rem}#fallback li{margin:.4rem 0}</style>
</head>
<body>
<noscript>Interactive docs need JavaScript. The machine-readable spec is at <a href="/openapi.json">/openapi.json</a>.</noscript>
<div id="swagger-ui"></div>
<main id="fallback" hidden aria-live="polite"></main>
<script src="https://unpkg.com/swagger-ui-dist@5.17.14/swagger-ui-bundle.js"
  integrity="sha384-wmyclcVGX/WhUkdkATwhaK1X1JtiNrr2EoYJ+diV3vj4v6OC5yCeSu+yW13SYJep" crossorigin="anonymous"></script>
<script>
function renderFallback() {
  var root = document.getElementById("fallback");
  root.hidden = false;
  root.textContent = "Loading /openapi.json ...";
  fetch("/openapi.json").then(function (r) { return r.json(); }).then(function (spec) {
    root.textContent = "";
    var h = document.createElement("h1"); h.textContent = spec.info.title + " " + spec.info.version; root.appendChild(h);
    var p = document.createElement("p");
    p.textContent = "Interactive Swagger UI could not load (CDN unreachable), so this is a plain listing. Full spec: ";
    var a = document.createElement("a"); a.href = "/openapi.json"; a.textContent = "/openapi.json"; p.appendChild(a); root.appendChild(p);
    var ul = document.createElement("ul");
    Object.keys(spec.paths).forEach(function (path) {
      Object.keys(spec.paths[path]).forEach(function (m) {
        var op = spec.paths[path][m]; if (typeof op !== "object" || !op.responses) return;
        var li = document.createElement("li"); var c = document.createElement("code");
        c.textContent = m.toUpperCase() + " " + path; li.appendChild(c);
        li.appendChild(document.createTextNode(" - " + (op.summary || "") + " [" + (op["x-implementation-status"] || "") + "]"));
        ul.appendChild(li);
      });
    });
    root.appendChild(ul);
  }).catch(function () { root.textContent = "Could not load /openapi.json."; });
}
window.onload = function () {
  if (typeof SwaggerUIBundle === "undefined") { renderFallback(); return; }
  window.ui = SwaggerUIBundle({ url: "/openapi.json", dom_id: "#swagger-ui" });
};
</script>
</body>
</html>
`

func (s *Server) docs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline' https://unpkg.com; style-src 'self' 'unsafe-inline' https://unpkg.com; img-src 'self' data: https://unpkg.com; connect-src 'self'")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(docsHTML))
}

func (s *Server) openapiJSON(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.openapi)
}

// decodeStrict decodes a single JSON object, rejecting unknown fields.
func decodeStrict(body []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errTrailing
	}
	return nil
}

type trailingErr struct{}

func (trailingErr) Error() string { return "trailing data after JSON object" }

var errTrailing error = trailingErr{}
