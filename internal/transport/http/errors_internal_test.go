package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tomatolive/internal/application/apperr"
)

// A request abandoned by its client is not a server fault: it must not be
// logged at ERROR as "internal error" (P3 scenario B evidence), while a real
// unclassified error with a live client still is.
func TestWriteErrorClientClosedIsNotInternal(t *testing.T) {
	cases := []struct {
		name       string
		cancel     bool
		err        error
		wantStatus int
		wantLevel  string
		wantMsg    string
	}{
		{"client gone, raw cancel", true, context.Canceled, StatusClientClosedRequest, "INFO", "client closed request"},
		{"client gone, wrapped dependency cancel", true,
			apperr.New(apperr.KindUnavailable, "DEPENDENCY_UNAVAILABLE", "x").WithCause(fmt.Errorf("load actor: %w", context.Canceled)), StatusClientClosedRequest, "INFO", "client closed request"},
		{"client present, cancel from elsewhere", false, context.Canceled, http.StatusInternalServerError, "ERROR", "internal error"},
		{"client gone, unrelated failure", true, errors.New("boom"), http.StatusInternalServerError, "ERROR", "internal error"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var buf bytes.Buffer
			log := slog.New(slog.NewTextHandler(&buf, nil))
			ctx, cancel := context.WithCancel(context.Background())
			if c.cancel {
				cancel()
			} else {
				defer cancel()
			}
			r := httptest.NewRequest(http.MethodGet, "/x", nil).WithContext(ctx)
			w := httptest.NewRecorder()
			writeError(w, r, log, c.err)
			if w.Code != c.wantStatus {
				t.Fatalf("status %d, want %d", w.Code, c.wantStatus)
			}
			out := buf.String()
			if !strings.Contains(out, "level="+c.wantLevel) || !strings.Contains(out, c.wantMsg) {
				t.Fatalf("log %q, want level %s msg %q", out, c.wantLevel, c.wantMsg)
			}
		})
	}
}
