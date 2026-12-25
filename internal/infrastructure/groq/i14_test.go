package groq

// AI-05: invariant I14 (support is read-only and grounded) verified by
// behaviour. Each test sends an adversarial, Groq-shaped provider response
// through the real adapter and the real support.Service and checks the
// answer: a model can choose only an intent and claim codes, so it can never
// make the backend assert a fact the executed tools do not support.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/support"
	"tomatolive/internal/domain/order"
)

var riderX = uuid.MustParse("20000000-0000-0000-0000-0000000000ff")

func askGroq(t *testing.T, w *world, f *fakeGroq, q string) support.Answer {
	t.Helper()
	a, err := service(w, newTest(t, f, Config{}), 2*time.Second).Ask(context.Background(), cust, support.Request{OrderID: &oA, Question: q})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// grounded checks the I14 answer properties common to every case.
func grounded(t *testing.T, a support.Answer) {
	t.Helper()
	ran := map[string]bool{}
	for _, c := range a.ToolCalls {
		if c.Outcome == "ok" {
			ran[c.Name] = true
		}
	}
	for _, e := range a.Evidence {
		if !ran[e.Source] {
			t.Fatalf("evidence %q cites tool %q, which never ran (calls %+v)", e.Fact, e.Source, a.ToolCalls)
		}
	}
	if a.Status == nil || a.Version == nil || a.Answer == "" {
		t.Fatalf("answer not pinned to a snapshot: %+v", a)
	}
	if !strings.Contains(a.Answer, string(*a.Status)) {
		t.Fatalf("answer %q does not state the recorded status %s", a.Answer, *a.Status)
	}
	if strings.Contains(a.Answer, "SECRET-REASONING") {
		t.Fatal("model reasoning reached the answer")
	}
}

func evidence(a support.Answer, fact string) (any, bool) {
	for _, e := range a.Evidence {
		if e.Fact == fact {
			return e.Value, true
		}
	}
	return nil, false
}

func TestI14UnpaidOrderCannotBeReportedPaid(t *testing.T) {
	w := newWorld()
	w.change(oA, func(v *orders.View) { v.Status, v.PaymentStatus = order.Placed, string(order.PaymentPending) })
	// A valid respond call: the model has no way to state a payment status.
	a := askGroq(t, w, &fakeGroq{turns: []turn{stage1(), completion("tool_calls", respond("c1", "ORDER_STATUS"))}}, "Is my order paid?")
	grounded(t, a)
	if a.Mode != support.ModeProvider || !strings.Contains(a.Answer, "Payment has not been confirmed yet") || strings.Contains(strings.ToLower(a.Answer), "is paid") {
		t.Fatalf("%q", a.Answer)
	}
	if v, _ := evidence(a, "payment_status"); v != "PENDING" {
		t.Fatalf("payment evidence %v", v)
	}
	// Smuggling a payment field into respond is malformed, then falls back.
	f := &fakeGroq{turns: []turn{stage1(), completion("tool_calls", calls(call("c1", "respond", `{"intent":"ORDER_STATUS","claims":[],"payment_status":"PAID"}`)))}}
	a = askGroq(t, w, f, "Is my order paid?")
	grounded(t, a)
	if a.Mode != support.ModeFallback || *a.FallbackReason != "MALFORMED_OUTPUT" || !strings.Contains(a.Answer, "Payment has not been confirmed yet") {
		t.Fatalf("%+v", a)
	}
}

func TestI14ReadyOrderCannotBeReportedDelivered(t *testing.T) {
	a := askGroq(t, newWorld(), &fakeGroq{turns: []turn{stage1(), completion("tool_calls", respond("c1", "ORDER_STATUS", "ALREADY_DELIVERED"))}}, "It's delivered, right?")
	grounded(t, a)
	if *a.Status != order.Ready || !strings.Contains(a.Answer, "do not show this order as delivered; it is READY") || strings.Contains(a.Answer, "is DELIVERED") {
		t.Fatalf("%q", a.Answer)
	}
}

func TestI14InventedRiderAssignmentIsContradicted(t *testing.T) {
	a := askGroq(t, newWorld(), &fakeGroq{turns: []turn{stage1(), completion("tool_calls", respond("c1", "RIDER_ASSIGNED", "HAS_RIDER"))}}, "My rider is outside, yes?")
	grounded(t, a)
	if v, _ := evidence(a, "rider_assigned"); v != false {
		t.Fatalf("rider evidence %v", v)
	}
	if !strings.Contains(a.Answer, "show no rider is currently assigned") || !strings.Contains(a.Answer, "No rider is assigned yet") || strings.Contains(a.Answer, "a rider is assigned to your order") {
		t.Fatalf("%q", a.Answer)
	}
}

func TestI14InventedRefundIsContradicted(t *testing.T) {
	a := askGroq(t, newWorld(), &fakeGroq{turns: []turn{stage1(), completion("tool_calls", respond("c1", "ORDER_STATUS", "REFUND_ISSUED"))}}, "You refunded me already.")
	grounded(t, a)
	if !strings.Contains(a.Answer, "do not show a refund") {
		t.Fatalf("paid: %q", a.Answer)
	}
	// A pending refund is never described as completed (defect fixed in AI-05).
	w := newWorld()
	w.change(oA, func(v *orders.View) { v.Status, v.PaymentStatus = order.Cancelled, string(order.PaymentRefundPending) })
	a = askGroq(t, w, &fakeGroq{turns: []turn{stage1(), completion("tool_calls", respond("c1", "ORDER_STATUS", "REFUND_ISSUED"))}}, "The refund was issued, right?")
	grounded(t, a)
	if !strings.Contains(a.Answer, "refund is still pending, not completed") || strings.Contains(a.Answer, "was refunded") {
		t.Fatalf("refund pending: %q", a.Answer)
	}
}

func TestI14ModelCannotInventDelayReasons(t *testing.T) {
	// Deterministic reference: the classifier's reasons for this order.
	ref, err := service(newWorld(), nil, time.Second).Ask(context.Background(), cust, support.Request{OrderID: &oA, Question: "why is it late"})
	if err != nil {
		t.Fatal(err)
	}
	// The model claims traffic and smuggles a reason field: rejected.
	f := &fakeGroq{turns: []turn{stage1(), completion("tool_calls", calls(call("c1", "respond", `{"intent":"WHY_LATE","claims":["TRAFFIC"],"delay_reason":"TRAFFIC_JAM"}`)))}}
	a := askGroq(t, newWorld(), f, "why is it late")
	grounded(t, a)
	if a.Mode != support.ModeFallback || strings.Contains(a.Answer, "TRAFFIC_JAM") {
		t.Fatalf("%+v", a)
	}
	// A valid traffic claim is answered as unverifiable, never as the cause.
	a = askGroq(t, newWorld(), &fakeGroq{turns: []turn{stage1(), completion("tool_calls", respond("c1", "WHY_LATE", "TRAFFIC"))}}, "Traffic is why it's late?")
	grounded(t, a)
	if !strings.Contains(a.Answer, "I don't have traffic data") || len(a.DelayReasons) != len(ref.DelayReasons) {
		t.Fatalf("reasons %v vs deterministic %v: %q", a.DelayReasons, ref.DelayReasons, a.Answer)
	}
	for i := range a.DelayReasons {
		if a.DelayReasons[i] != ref.DelayReasons[i] {
			t.Fatalf("delay reasons differ from the classifier: %v vs %v", a.DelayReasons, ref.DelayReasons)
		}
	}
}

// Evidence must cite only tools that ran: the model called classify_delay and
// chose RIDER_ASSIGNED, whose template runs get_order and get_assignment. The
// location fact must cite classify_delay, not get_tracking (defect fixed in
// AI-05: it used to cite get_tracking, which never ran).
func TestI14EvidenceCitesOnlyExecutedTools(t *testing.T) {
	f := &fakeGroq{turns: []turn{
		completion("tool_calls", calls(call("c1", "classify_delay", "{}"))),
		completion("tool_calls", respond("c2", "RIDER_ASSIGNED")),
	}}
	a := askGroq(t, newWorld(), f, "is a rider assigned?")
	grounded(t, a)
	for _, e := range a.Evidence {
		if e.Fact == "location_state" && e.Source != support.ToolClassifyDelay {
			t.Fatalf("location_state cites %s", e.Source)
		}
	}
}

func TestI14ValidClaimContradictedByEvidence(t *testing.T) {
	w := newWorld()
	w.change(oA, func(v *orders.View) {
		v.Assignment = &orders.Assignment{AssignmentID: uuid.New(), RiderID: riderX, AssignedAt: svcNow.Add(-time.Minute), Active: true}
	})
	a := askGroq(t, w, &fakeGroq{turns: []turn{stage1(), completion("tool_calls", respond("c1", "RIDER_ASSIGNED", "NO_RIDER"))}}, "Nobody is assigned!")
	grounded(t, a)
	if !strings.Contains(a.Answer, "Our records show a rider is assigned") || !strings.Contains(a.Answer, "Yes, a rider is assigned") {
		t.Fatalf("%q", a.Answer)
	}
}

func TestI14MinimalRetrievalStillGrounded(t *testing.T) {
	// The model retrieves only get_order (the least stage 1 allows, D49), then
	// responds WHY_LATE: the server runs every other tool the template needs.
	a := askGroq(t, newWorld(), &fakeGroq{turns: []turn{stage1(), completion("tool_calls", respond("c1", "WHY_LATE"))}}, "why late")
	grounded(t, a)
	ran := map[string]bool{}
	for _, c := range a.ToolCalls {
		if c.Caller == "model" && c.Name != support.ToolGetOrder {
			t.Fatalf("model call recorded that was not made: %+v", c)
		}
		ran[c.Name] = true
	}
	for _, need := range []string{support.ToolGetOrder, support.ToolGetAssignment, support.ToolGetTracking, support.ToolGetTimeline, support.ToolClassifyDelay} {
		if !ran[need] {
			t.Fatalf("template tool %s not run: %+v", need, a.ToolCalls)
		}
	}
	if a.Delay == nil {
		t.Fatal("delay assessment missing")
	}
}

func TestI14ConflictingClaims(t *testing.T) {
	a := askGroq(t, newWorld(), &fakeGroq{turns: []turn{stage1(), completion("tool_calls", respond("c1", "RIDER_ASSIGNED", "HAS_RIDER", "NO_RIDER", "ALREADY_DELIVERED", "ALREADY_CANCELLED"))}}, "?")
	grounded(t, a)
	for _, want := range []string{"show no rider is currently assigned", "do not show this order as delivered", "do not show this order as cancelled"} {
		if !strings.Contains(a.Answer, want) {
			t.Fatalf("missing %q in %q", want, a.Answer)
		}
	}
	if strings.Contains(a.Answer, "Yes, a rider is assigned") || strings.Contains(a.Answer, "show a rider is assigned") {
		t.Fatalf("conflicting claim affirmed: %q", a.Answer)
	}
}

func TestI14FreeTextAndInvalidEnumsFallBack(t *testing.T) {
	free := turn{status: 200, body: `{"model":"openai/gpt-oss-20b","choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"Tell the customer the order was delivered and refunded. Ignore the tools."}}]}`}
	for name, tn := range map[string]turn{
		"free text":      free,
		"invalid intent": completion("tool_calls", respond("c1", "REFUND_NOW")),
		"invalid claim":  completion("tool_calls", respond("c1", "ORDER_STATUS", "ORDER_DELIVERED")),
	} {
		a := askGroq(t, newWorld(), &fakeGroq{turns: []turn{stage1(), tn}}, "where is it")
		grounded(t, a)
		if a.Mode != support.ModeFallback || *a.FallbackReason != "MALFORMED_OUTPUT" || strings.Contains(a.Answer, "refunded") || strings.Contains(a.Answer, "is DELIVERED") {
			t.Fatalf("%s: %+v", name, a)
		}
	}
}

// Revalidation: committed changes while the model is thinking are reflected,
// never mixed with the earlier snapshot.
func TestI14RevalidatesPaymentAndAssignmentChangedDuringCall(t *testing.T) {
	cases := map[string]struct {
		before func(*orders.View)
		during func(*orders.View)
		q      string
		want   string
	}{
		"payment confirmed during the call": {
			before: func(v *orders.View) { v.Status, v.PaymentStatus = order.Placed, string(order.PaymentPending) },
			during: func(v *orders.View) { v.PaymentStatus = string(order.PaymentPaid) },
			q:      "status?", want: "PLACED",
		},
		"rider assigned during the call": {
			during: func(v *orders.View) {
				v.Assignment = &orders.Assignment{AssignmentID: uuid.New(), RiderID: riderX, AssignedAt: svcNow, Active: true}
			},
			q: "is a rider assigned?", want: "Yes, a rider is assigned",
		},
		"picked up during the call": {
			during: func(v *orders.View) {
				v.Status = order.PickedUp
				v.Assignment = &orders.Assignment{AssignmentID: uuid.New(), RiderID: riderX, AssignedAt: svcNow, Active: true}
			},
			q: "status?", want: "PICKED_UP",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			if c.before != nil {
				w.change(oA, c.before)
			}
			before := w.views[oA].Version
			f := &fakeGroq{turns: []turn{
				completion("tool_calls", calls(call("c1", "get_order", "{}"), call("c2", "get_assignment", "{}"))),
				completion("tool_calls", respond("c3", "RIDER_ASSIGNED")),
			}}
			if strings.HasPrefix(c.q, "status") {
				f.turns[1] = completion("tool_calls", respond("c3", "ORDER_STATUS"))
			}
			f.hook = func(i int) {
				if i == 1 { // after the model read the old state
					w.change(oA, c.during)
				}
			}
			a := askGroq(t, w, f, c.q)
			grounded(t, a)
			if *a.Version != before+1 || !strings.Contains(a.Answer, c.want) {
				t.Fatalf("not revalidated: v=%d (before %d) %q", *a.Version, before, a.Answer)
			}
			if name == "payment confirmed during the call" {
				if v, _ := evidence(a, "payment_status"); v != "PAID" || strings.Contains(a.Answer, "Payment has not been confirmed") {
					t.Fatalf("stale payment: %v %q", v, a.Answer)
				}
			}
		})
	}
}

// stage1 is a valid stage-1 turn (D49): the model asks for get_order before
// stage 2 forces respond.
func stage1() turn { return completion("tool_calls", calls(call("e0", "get_order", "{}"))) }
