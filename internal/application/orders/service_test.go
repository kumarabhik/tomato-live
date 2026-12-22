package orders

import (
	"strings"
	"testing"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/domain/order"
)

func TestValidIdempotencyKey(t *testing.T) {
	for _, k := range []string{"a", "order-123", "key with spaces", strings.Repeat("x", 255)} {
		if !ValidIdempotencyKey(k) {
			t.Errorf("%q should be valid", k)
		}
	}
	for _, k := range []string{"", " lead", "trail ", strings.Repeat("x", 256), "tab\tkey", "ünïcode"} {
		if ValidIdempotencyKey(k) {
			t.Errorf("%q should be invalid", k)
		}
	}
}

func TestParseStatus(t *testing.T) {
	r, err := ParseStatus([]byte(`{"status":" accepted "}`), false)
	if err != nil || r.Target != order.Accepted {
		t.Fatalf("%v %v", r, err)
	}
	code := func(err error) string { e, _ := apperr.As(err); return e.Code }
	if _, err := ParseStatus([]byte(`{"new_status":"ACCEPTED"}`), false); err == nil {
		t.Fatal("aliases are eval-only")
	}
	if r, err := ParseStatus([]byte(`{"newStatus":"READY"}`), true); err != nil || r.Target != order.Ready {
		t.Fatalf("eval alias: %v %v", r, err)
	}
	if _, err := ParseStatus([]byte(`{"status":"READY","new_status":"ACCEPTED"}`), true); code(err) != "CONTRADICTORY_ALIASES" {
		t.Fatalf("contradiction: %v", err)
	}
	for _, b := range []string{`{"status":"PLACED"}`, `{"status":"OFFERED"}`, `{"status":"ASSIGNED"}`, `{"status":5}`} {
		if _, err := ParseStatus([]byte(b), true); err == nil {
			t.Errorf("%s should be rejected", b)
		}
	}
	if _, err := ParseStatus([]byte(`{}`), true); err == nil {
		t.Fatal("status required")
	}
	r, err = ParseStatus([]byte(`{"status":"CANCELLED","reason":"changed my mind","assignment_id":"7d3c0d2e-8a0e-4a8a-9b2e-2b0a7f9b1c11"}`), false)
	if err != nil || r.Reason != "changed my mind" || r.AssignmentID == nil {
		t.Fatalf("%v %v", r, err)
	}
	if _, err := ParseStatus([]byte(`{"status":"CANCELLED","reason":"`+strings.Repeat("r", 201)+`"}`), false); err == nil {
		t.Fatal("reason length bounded")
	}
}

func TestMapRuleError(t *testing.T) {
	_, err := order.Decide(order.Snapshot{Status: order.Accepted, PaymentStatus: order.PaymentPaid},
		order.Request{Target: order.Ready, Role: order.RoleAdmin})
	if e, _ := apperr.As(MapRuleError(err)); e == nil || e.Kind != apperr.KindForbidden {
		t.Fatalf("admin READY: %v", err)
	}
	_, err = order.Decide(order.Snapshot{Status: order.Accepted, PaymentStatus: order.PaymentPaid},
		order.Request{Target: order.Ready, Role: order.RoleRestaurant})
	if e, _ := apperr.As(MapRuleError(err)); e == nil || e.Kind != apperr.KindNotImplemented || e.Code != "DISPATCH_NOT_READY" {
		t.Fatalf("READY without dispatcher: %v", err)
	}
}
