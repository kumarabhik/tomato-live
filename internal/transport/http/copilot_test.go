package httpapi_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/opscopilot"
	httpapi "tomatolive/internal/transport/http"
)

type fakeCopilot struct {
	n   int
	got opscopilot.Request
}

func (f *fakeCopilot) Ask(_ context.Context, p auth.Principal, r opscopilot.Request) (opscopilot.Answer, error) {
	f.n++
	f.got = r
	return opscopilot.Answer{Intent: opscopilot.IntentQueueHealth, Mode: "deterministic", Answer: "ok", Facts: []opscopilot.Fact{}}, nil
}

// COPILOT-05: admin only; 404 when not wired and always in EVAL_MODE; strict
// body validation; nothing reaches the copilot otherwise.
func TestAdminCopilotRoute(t *testing.T) {
	fc := &fakeCopilot{}
	h := newHarness(t, false, nil, nil, func(d *httpapi.Deps) { d.Copilot = fc })
	adm := h.token(t, uuid.New(), auth.RoleAdmin)
	body := []byte(`{"question":"Are workers failing?","window":"15m","cohort_id":"c0000000-0000-0000-0000-000000000001"}`)
	for role, want := range map[auth.Role]int{auth.RoleCustomer: 403, auth.RoleRider: 403, auth.RoleRestaurant: 403} {
		if rr := h.do("POST", "/api/admin/copilot/ask", h.token(t, uuid.New(), role), body); rr.Code != want {
			t.Fatalf("%s: %d %s", role, rr.Code, rr.Body)
		}
	}
	if rr := h.do("POST", "/api/admin/copilot/ask", "", body); rr.Code != 401 {
		t.Fatalf("anonymous: %d", rr.Code)
	}
	if fc.n != 0 {
		t.Fatalf("non-admin reached the copilot %d times", fc.n)
	}
	for _, bad := range []string{`{"question":"x","sql":"select 1"}`, `{"question":"x","cohort_id":"nope"}`, `{"window":"1h"}`, `[]`} {
		if rr := h.do("POST", "/api/admin/copilot/ask", adm, []byte(bad)); rr.Code != 400 {
			t.Fatalf("%s: %d %s", bad, rr.Code, rr.Body)
		}
	}
	rr := h.do("POST", "/api/admin/copilot/ask", adm, body)
	if rr.Code != 200 || fc.n != 1 || fc.got.Window != "15m" || fc.got.Cohort == nil {
		t.Fatalf("%d %s %+v", rr.Code, rr.Body, fc.got)
	}
	var a map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &a)
	if a["intent"] != "QUEUE_HEALTH" {
		t.Fatalf("%v", a)
	}

	// Not wired: 404 envelope, like an unknown path.
	h2 := newHarness(t, false, nil, nil)
	if rr := h2.do("POST", "/api/admin/copilot/ask", h2.token(t, uuid.New(), auth.RoleAdmin), body); rr.Code != 404 || !strings.Contains(rr.Body.String(), "NOT_FOUND") {
		t.Fatalf("unwired: %d %s", rr.Code, rr.Body)
	}
	// EVAL_MODE: never enabled, even when wired.
	fe := &fakeCopilot{}
	h3 := newHarness(t, true, nil, nil, func(d *httpapi.Deps) { d.Copilot = fe })
	if rr := h3.do("POST", "/api/admin/copilot/ask", h3.token(t, uuid.New(), auth.RoleAdmin), body); rr.Code != 404 || fe.n != 0 {
		t.Fatalf("eval mode: %d calls=%d", rr.Code, fe.n)
	}
}
