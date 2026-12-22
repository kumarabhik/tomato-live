package httpapi_test

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"tomatolive/api"
)

type spec struct {
	OpenAPI    string                                `json:"openapi"`
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components map[string]map[string]json.RawMessage `json:"components"`
}

type operation struct {
	Status    string                     `json:"x-implementation-status"`
	Responses map[string]json.RawMessage `json:"responses"`
	Security  []map[string][]string      `json:"security"`
}

func loadSpec(t *testing.T) spec {
	t.Helper()
	var s spec
	if err := json.Unmarshal(api.OpenAPI, &s); err != nil {
		t.Fatalf("openapi.json is not valid JSON: %v", err)
	}
	if !strings.HasPrefix(s.OpenAPI, "3.1") {
		t.Fatalf("openapi version %q", s.OpenAPI)
	}
	return s
}

// The fixed contract routes from the brief (EVAL_COMPATIBILITY §1). Their
// presence is asserted independently of the route table.
var briefRoutes = []string{
	"POST /api/orders",
	"POST /api/orders/{id}/status",
	"POST /api/riders/{id}/location",
	"POST /api/riders/{id}/offers/{offerId}/accept",
	"GET /api/riders/{id}/offers",
	"GET /api/orders/{id}",
	"GET /api/orders/{id}/track",
	"POST /api/payments/webhook",
	"POST /api/support/ask",
	"POST /api/eval/actors",
	"GET /docs",
}

func TestOpenAPIMatchesRouteTable(t *testing.T) {
	s := loadSpec(t)
	h := newHarness(t, true, nil, nil) // eval mode registers every route
	registered := map[string]bool{}
	for _, r := range h.srv.Routes() {
		k := r.Method + " " + r.Path
		registered[k] = true
		raw, ok := s.Paths[r.Path][strings.ToLower(r.Method)]
		if !ok {
			t.Fatalf("route %s is not documented in openapi.json", k)
		}
		var op operation
		if err := json.Unmarshal(raw, &op); err != nil {
			t.Fatal(err)
		}
		want := "not-implemented"
		if r.Implemented {
			want = "implemented"
		}
		if op.Status != want {
			t.Fatalf("%s: x-implementation-status %q, route table says %q", k, op.Status, want)
		}
		if !r.Implemented {
			if _, ok := op.Responses["501"]; !ok {
				t.Fatalf("%s: unimplemented route must document its 501 response", k)
			}
		}
	}
	var documented []string
	for path, ops := range s.Paths {
		for m := range ops {
			k := strings.ToUpper(m) + " " + path
			documented = append(documented, k)
			if !registered[k] {
				t.Fatalf("openapi documents %s but no route is registered", k)
			}
		}
	}
	for _, k := range briefRoutes {
		if !registered[k] {
			t.Fatalf("brief route %s missing", k)
		}
	}
	sort.Strings(documented)
	t.Logf("documented operations: %d", len(documented))
}

func TestOpenAPIRefsResolveAndErrorsUseEnvelope(t *testing.T) {
	s := loadSpec(t)
	var walk func(v any)
	refs := map[string]bool{}
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, vv := range x {
				if k == "$ref" {
					refs[vv.(string)] = true
				}
				walk(vv)
			}
		case []any:
			for _, vv := range x {
				walk(vv)
			}
		}
	}
	var all any
	_ = json.Unmarshal(api.OpenAPI, &all)
	walk(all)
	for ref := range refs {
		parts := strings.Split(strings.TrimPrefix(ref, "#/components/"), "/")
		if len(parts) != 2 || !strings.HasPrefix(ref, "#/components/") {
			t.Fatalf("unsupported ref %s", ref)
		}
		if _, ok := s.Components[parts[0]][parts[1]]; !ok {
			t.Fatalf("dangling ref %s", ref)
		}
	}
	for path, ops := range s.Paths {
		for m, raw := range ops {
			var op operation
			_ = json.Unmarshal(raw, &op)
			if len(op.Responses) == 0 {
				t.Fatalf("%s %s has no responses", m, path)
			}
			for code, resp := range op.Responses {
				if code[0] == '4' || code[0] == '5' {
					if path == "/health/ready" {
						continue // readiness body is the Ready schema by design
					}
					if !strings.Contains(string(resp), "#/components/responses/") && !strings.Contains(string(resp), "ErrorEnvelope") {
						t.Fatalf("%s %s %s does not use the error envelope", m, path, code)
					}
				}
			}
		}
	}
	// Exact offers shape: {"offers":[{"offer_id","order_id"}]} and nothing else.
	var offers struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(s.Components["schemas"]["OffersResponse"], &offers)
	var compact bytes.Buffer
	_ = json.Compact(&compact, offers.Properties["offers"])
	if len(offers.Properties) != 1 || offers.Required[0] != "offers" || !strings.Contains(compact.String(), `"required":["offer_id","order_id"]`) {
		t.Fatalf("offers schema drifted: %s", s.Components["schemas"]["OffersResponse"])
	}
}
