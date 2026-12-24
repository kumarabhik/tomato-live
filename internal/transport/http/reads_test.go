package httpapi_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"tomatolive/internal/application/auth"
)

// Authorization and validation of the F2-02 read routes. These run before
// any store access; real reads are covered in tests/integration/reads_test.go.
func TestReadRoutesRequireAuthAndRole(t *testing.T) {
	h := newHarness(t, true, nil, nil)
	riderA, riderB := uuid.New(), uuid.New()
	tokA := h.token(t, riderA, auth.RoleRider)
	cust := h.token(t, uuid.New(), auth.RoleCustomer)
	rest := h.token(t, uuid.New(), auth.RoleRestaurant)

	for _, p := range []string{"/api/orders", "/api/riders/" + riderA.String() + "/overview", "/api/riders/" + riderA.String() + "/route",
		"/api/admin/riders", "/api/admin/overview", "/api/admin/metrics"} {
		assertEnvelope(t, h.do("GET", p, "", nil), 401, "UNAUTHENTICATED")
	}
	// Rider overview: same rider only.
	assertEnvelope(t, h.do("GET", "/api/riders/"+riderB.String()+"/overview", tokA, nil), 403, "FORBIDDEN")
	assertEnvelope(t, h.do("GET", "/api/riders/"+riderA.String()+"/overview", cust, nil), 403, "FORBIDDEN")
	// Rider route: rider itself or admin only.
	assertEnvelope(t, h.do("GET", "/api/riders/"+riderA.String()+"/route", cust, nil), 403, "FORBIDDEN")
	assertEnvelope(t, h.do("GET", "/api/riders/"+riderA.String()+"/route", rest, nil), 403, "FORBIDDEN")
	assertEnvelope(t, h.do("GET", "/api/riders/"+riderB.String()+"/route", tokA, nil), 403, "FORBIDDEN")
	assertEnvelope(t, h.do("GET", "/api/riders/not-a-uuid/route", tokA, nil), 400, "INVALID_REQUEST")
	// Admin views: admin only.
	for _, tok := range []string{tokA, cust, rest} {
		for _, p := range []string{"/api/admin/riders", "/api/admin/overview", "/api/admin/metrics"} {
			assertEnvelope(t, h.do("GET", p, tok, nil), 403, "FORBIDDEN")
		}
	}
}

func TestReadRoutesValidateQueries(t *testing.T) {
	h := newHarness(t, true, nil, nil)
	cust := h.token(t, uuid.New(), auth.RoleCustomer)
	rider := uuid.New()
	tok := h.token(t, rider, auth.RoleRider)
	adm := h.token(t, uuid.New(), auth.RoleAdmin)

	assertEnvelope(t, h.do("GET", "/api/orders?limit=1000", cust, nil), 400, "INVALID_REQUEST")
	assertEnvelope(t, h.do("GET", "/api/orders?status=LOST", cust, nil), 400, "INVALID_REQUEST")
	assertEnvelope(t, h.do("GET", "/api/orders?cursor=garbage", cust, nil), 400, "INVALID_REQUEST")
	// Malformed encoding is rejected, never silently dropped as "no filter".
	assertEnvelope(t, h.do("GET", "/api/orders?cursor=%%%", cust, nil), 400, "INVALID_REQUEST")
	assertEnvelope(t, h.do("GET", "/api/orders?status=%zz", cust, nil), 400, "INVALID_REQUEST")
	assertEnvelope(t, h.do("GET", "/api/orders?cohort="+uuid.NewString(), cust, nil), 403, "FORBIDDEN")
	// Tokens are never read from URLs; unknown parameters are rejected.
	assertEnvelope(t, h.do("GET", "/api/orders?access_token=x", cust, nil), 400, "INVALID_REQUEST")
	assertEnvelope(t, h.do("GET", "/api/riders/"+rider.String()+"/overview?token=x", tok, nil), 400, "INVALID_REQUEST")
	assertEnvelope(t, h.do("GET", "/api/admin/overview?window=7d", adm, nil), 400, "INVALID_REQUEST")
	assertEnvelope(t, h.do("GET", "/api/admin/riders?limit=0", adm, nil), 400, "INVALID_REQUEST")
	assertEnvelope(t, h.do("GET", "/api/admin/metrics?x=1", adm, nil), 400, "INVALID_REQUEST")
}

func TestAdminMetricsIsSanitized(t *testing.T) {
	h := newHarness(t, true, nil, nil)
	adm := h.token(t, uuid.New(), auth.RoleAdmin)
	rec := h.do("GET", "/api/admin/metrics", adm, nil)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, bad := range []string{"# HELP", "go_gc", "process_", "route\"", "/api/"} {
		if strings.Contains(body, bad) {
			t.Fatalf("metrics view leaked %q: %s", bad, body)
		}
	}
	if !strings.Contains(body, `"configured":false`) || !strings.Contains(body, `"source":"api_process"`) {
		t.Fatalf("metrics view must label its sources: %s", body)
	}
}
