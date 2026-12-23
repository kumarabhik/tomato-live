package httpapi_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The tracker page and its assets are served from this origin with a strict
// CSP (no inline code, no third-party origin) and the global security headers.
func TestTrackerPageAndAssetsServedWithStrictCSP(t *testing.T) {
	h := newHarness(t, false, nil, nil)
	cases := map[string]string{
		"/track":           "text/html",
		"/track/app.mjs":   "text/javascript",
		"/track/sse.mjs":   "text/javascript",
		"/track/state.mjs": "text/javascript",
		"/track/style.css": "text/css",
	}
	for p, ct := range cases {
		rec := h.do("GET", p, "", nil)
		if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), ct) || rec.Body.Len() == 0 {
			t.Fatalf("%s: %d %q", p, rec.Code, rec.Header().Get("Content-Type"))
		}
		csp := rec.Header().Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "script-src 'self'", "connect-src 'self'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, want) {
				t.Fatalf("%s: CSP %q lacks %q", p, csp, want)
			}
		}
		if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") || strings.Contains(csp, "http") {
			t.Fatalf("%s: CSP too permissive: %q", p, csp)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatalf("%s: missing global security headers", p)
		}
	}
}

func TestTrackerAssetAllowlist(t *testing.T) {
	h := newHarness(t, false, nil, nil)
	for _, p := range []string{"/track/track.html", "/track/x.js", "/track/..%2fserver.go", "/track/%2e%2e", "/track/app.mjs/x"} {
		if rec := h.do("GET", p, "", nil); rec.Code != 404 {
			t.Fatalf("%s: %d, want 404", p, rec.Code)
		}
	}
}

// Every asset the page references is served, and the page has no inline
// script or style (the CSP would block it, so the page would silently break).
func TestTrackerPageReferencesOnlyServedAssets(t *testing.T) {
	h := newHarness(t, false, nil, nil)
	html := h.do("GET", "/track", "", nil).Body.String()
	refs := regexp.MustCompile(`(?:src|href)="(/track/[^"]+)"`).FindAllStringSubmatch(html, -1)
	if len(refs) < 2 {
		t.Fatalf("page references %d assets", len(refs))
	}
	for _, m := range refs {
		if rec := h.do("GET", m[1], "", nil); rec.Code != 200 {
			t.Fatalf("referenced asset %s: %d", m[1], rec.Code)
		}
	}
	if regexp.MustCompile(`<script(?:\s[^>]*)?>\s*[^<\s]`).MatchString(html) || strings.Contains(html, "<style") ||
		strings.Contains(html, " style=") || strings.Contains(html, " on") && regexp.MustCompile(`\son[a-z]+=`).MatchString(html) {
		t.Fatal("tracker page contains inline script, style or event handlers")
	}
	// Module imports resolve to served files too.
	for _, f := range []string{"app.mjs", "state.mjs", "sse.mjs"} {
		src := h.do("GET", "/track/"+f, "", nil).Body.String()
		for _, m := range regexp.MustCompile(`from "\./([^"]+)"`).FindAllStringSubmatch(src, -1) {
			if rec := h.do("GET", "/track/"+m[1], "", nil); rec.Code != 200 {
				t.Fatalf("%s imports %s: %d", f, m[1], rec.Code)
			}
		}
	}
}

// Token hygiene and output safety, checked on the shipped source: the token
// is never persisted or put in a URL, and nothing is rendered as HTML.
func TestTrackerScriptsKeepTokenInMemoryAndNeverRenderHTML(t *testing.T) {
	for _, f := range []string{"web/app.mjs", "web/state.mjs", "web/sse.mjs"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, bad := range []string{"localStorage", "sessionStorage", "document.cookie", "innerHTML", "outerHTML",
			"insertAdjacentHTML", "eval(", "new Function", "EventSource(", "?token", "&token", "access_token=", "console.log"} {
			if strings.Contains(src, bad) {
				t.Fatalf("%s contains %q", f, bad)
			}
		}
	}
	app, _ := os.ReadFile("web/app.mjs")
	// The bearer token goes only into an Authorization header.
	if n := strings.Count(string(app), "Authorization: `Bearer ${s.token}`"); n != 2 {
		t.Fatalf("expected the token in exactly 2 Authorization headers (order read, stream), found %d", n)
	}
}
