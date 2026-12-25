package opscopilot

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/readmodel"
	"tomatolive/internal/application/support"
	appsurge "tomatolive/internal/application/surge"
	"tomatolive/internal/observability"
)

var (
	asOf   = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	admin  = auth.Principal{ID: uuid.MustParse("00000000-0000-0000-0000-0000000000ad"), Role: auth.RoleAdmin}
	cohort = uuid.MustParse("c0000000-0000-0000-0000-000000000001")
)

func f(v float64) *float64 { return &v }

type fakeOverview struct {
	mu    sync.Mutex
	ov    readmodel.Overview
	reads int
	last  readmodel.OverviewQuery
}

func (o *fakeOverview) AdminOverview(_ context.Context, p auth.Principal, q readmodel.OverviewQuery) (readmodel.Overview, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if p.Role != auth.RoleAdmin {
		return readmodel.Overview{}, apperr.New(apperr.KindForbidden, "FORBIDDEN", "admin only")
	}
	o.reads++
	o.last = q
	v := o.ov
	v.Window, v.Cohort = q.Window, q.Cohort
	return v, nil
}

func overview() *fakeOverview {
	return &fakeOverview{ov: readmodel.Overview{
		AsOf:     asOf,
		Orders:   readmodel.OrderCounts{ReadyUnassigned: 7, ReadyWithPendingOffer: 2, AwaitingAcceptance: 3, UnpaidPlaced: 1, OldestReadyUnassignedS: f(412), ActivePastPromise: 4, DeliveredInWindow: 20, DeliveredLateInWindow: 5},
		Dispatch: readmodel.DispatchCounts{AssignmentsInWindow: 18, ReadyToAssignP95S: f(95)},
		Riders:   readmodel.RiderCounts{Total: 10, SlotsTotal: 20, SlotsFree: 0, Presence: map[string]int{"ONLINE": 2, "OFFLINE": 5, "UNKNOWN": 3}, Dispatchable: 0, PresenceMeasured: true},
		Jobs:     readmodel.JobCounts{DueNow: 12, Running: 1, Retrying: 4, Dead: 2, OldestDueLagS: f(61)},
		Delay:    &readmodel.DelayView{AsOf: asOf, Counts: []readmodel.DelayCount{{Reason: "NO_ELIGIBLE_RIDER", Orders: 5}, {Reason: "KITCHEN_BEHIND", Orders: 2}}},
		Features: map[string]any{"eval_mode": false},
	}}
}

type fakeSurge struct{ err error }

func (s fakeSurge) Heatmap(context.Context, time.Time) (appsurge.Heatmap, error) {
	if s.err != nil {
		return appsurge.Heatmap{}, s.err
	}
	return appsurge.Heatmap{Enabled: true, Fresh: true, AsOf: &asOf, Zones: []appsurge.ZoneView{
		{Cell: "8a2a1072b59ffff", Center: &appsurge.LatLng{Lat: 12.97161, Lng: 77.59461}, Demand: 4, FreeSlots: 0, Smoothed: 9, Level: 2, ZeroSupply: true},
		{Cell: "8a2a1072b5bffff", Demand: 1, FreeSlots: 3, Smoothed: 0.3},
	}}, nil
}

type fakeProm struct{}

func (fakeProm) Snapshot(context.Context) observability.PromSnapshot {
	return observability.PromSnapshot{Configured: true, Reachable: true, Error: "dial tcp 10.0.0.5:9090: secret-host", Series: []observability.PromSeries{{Query: "queue_lag_p95_5m", Value: f(3.5)}}}
}

// scripted provider: executes the named tools via Exec, then returns res.
type fakeProvider struct {
	calls []string
	res   support.ProviderResult
	err   error
	block bool
	saw   support.ProviderRequest
	outs  []string
	n     int
}

func (p *fakeProvider) Name() string { return "groq" }

func (p *fakeProvider) Run(ctx context.Context, req support.ProviderRequest) (support.ProviderResult, error) {
	p.n++
	p.saw = req
	if p.block {
		<-ctx.Done()
		return support.ProviderResult{}, ctx.Err()
	}
	for _, c := range p.calls {
		out, err := req.Exec(ctx, c)
		if err != nil {
			return support.ProviderResult{}, err
		}
		p.outs = append(p.outs, out)
	}
	return p.res, p.err
}

func svc(o *fakeOverview, p support.Provider) *Service {
	return &Service{Overview: o, Surge: fakeSurge{}, Prom: fakeProm{}, Provider: p, Timeout: time.Second,
		Process: func() (observability.ProcessSummary, error) {
			return observability.ProcessSummary{ReadAt: asOf, HTTPByClass: map[string]int{"5xx": 1}}, nil
		}}
}

func TestNonAdminRefusedBeforeAnyRead(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleCustomer, auth.RoleRider, auth.RoleRestaurant, ""} {
		o, p := overview(), &fakeProvider{}
		_, err := svc(o, p).Ask(context.Background(), auth.Principal{ID: uuid.New(), Role: role}, Request{Question: "Summarize dispatch health"})
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Kind != apperr.KindForbidden || o.reads != 0 || p.n != 0 {
			t.Fatalf("%q: %v reads=%d provider=%d", role, err, o.reads, p.n)
		}
	}
}

func TestBoundsValidated(t *testing.T) {
	s := svc(overview(), nil)
	for _, r := range []Request{{Question: ""}, {Question: strings.Repeat("x", MaxQuestionRunes+1)}, {Question: "health", Window: "7d"}, {Question: "health", Window: "1h; DROP TABLE"}} {
		if _, err := s.Ask(context.Background(), admin, r); err == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
}

func TestSuggestedQuestionIntents(t *testing.T) {
	for q, want := range map[string]string{
		"Why are orders waiting?":                 IntentOrdersWaiting,
		"Summarize dispatch health.":              IntentDispatchHealth,
		"Which regions have a rider shortage?":    IntentRiderShortage,
		"Are workers experiencing failures?":      IntentQueueHealth,
		"Explain current delay reasons.":          IntentDelayed,
		"How many riders are offline or unknown?": IntentRiderPresence,
		"Summarize current surge regions":         IntentSurge,
	} {
		if got := DetectIntent(q); got != want {
			t.Fatalf("%q -> %s want %s", q, got, want)
		}
	}
}

func TestDeterministicAnswerIsGroundedWithUnknownsAndAdvice(t *testing.T) {
	o := overview()
	a, err := svc(o, nil).Ask(context.Background(), admin, Request{Question: "Why are orders waiting?", Window: "15m", Cohort: &cohort})
	if err != nil {
		t.Fatal(err)
	}
	if a.Mode != "deterministic" || a.Intent != IntentOrdersWaiting || o.last.Window != "15m" || o.last.Cohort == nil || *o.last.Cohort != cohort {
		t.Fatalf("%+v %+v", a, o.last)
	}
	for _, want := range []string{"7 orders are READY without a rider", "412 s", "0 riders are dispatchable", "NO_ELIGIBLE_RIDER (5)"} {
		if !strings.Contains(a.Answer, want) {
			t.Fatalf("missing %q in %q", want, a.Answer)
		}
	}
	ran := map[string]bool{}
	for _, c := range a.ToolCalls {
		ran[c.Name] = true
	}
	for _, fc := range a.Facts {
		if !ran[fc.Source] || fc.ObservedAt == nil {
			t.Fatalf("fact %+v cites a tool that did not run (%v) or has no time", fc, ran)
		}
	}
	if len(a.Recommendations) == 0 {
		t.Fatal("no advice")
	}
	for _, r := range a.Recommendations {
		if !strings.HasPrefix(r, "Advisory: ") || strings.Contains(strings.ToLower(r), "bottleneck is") {
			t.Fatalf("recommendation %q", r)
		}
	}
}

func TestUnmeasuredValuesAreUnknownNotInvented(t *testing.T) {
	o := overview()
	o.ov.Riders.PresenceMeasured, o.ov.Riders.Presence, o.ov.Delay = false, nil, nil
	o.ov.Dispatch.ReadyToAssignP95S = nil
	s := svc(o, nil)
	s.Surge, s.Prom = fakeSurge{err: errors.New("down")}, nil
	for _, q := range []string{"Which regions have a rider shortage?", "Explain current delay reasons.", "Are workers experiencing failures?"} {
		a, err := s.Ask(context.Background(), admin, Request{Question: q})
		if err != nil {
			t.Fatal(err)
		}
		if len(a.Unknowns) == 0 {
			t.Fatalf("%q: no unknowns", q)
		}
		for _, fc := range a.Facts {
			if strings.HasPrefix(fc.Name, "presence_") || fc.Name == "dispatchable_riders" || strings.HasPrefix(fc.Name, "delay_reason:") || strings.HasPrefix(fc.Name, "surge_zone:") {
				t.Fatalf("%q: unmeasured fact stated: %+v", q, fc)
			}
		}
		if strings.Contains(a.Answer, "dispatchable (") {
			t.Fatalf("%q: presence stated: %s", q, a.Answer)
		}
	}
}

func TestProviderPathUsesProfileAndServerStillGrounds(t *testing.T) {
	o := overview()
	p := &fakeProvider{calls: []string{ToolQueue}, res: support.ProviderResult{Intent: IntentQueueHealth, Model: "openai/gpt-oss-20b"}}
	a, err := svc(o, p).Ask(context.Background(), admin, Request{Question: "Are workers failing? I'm Priya from 221B Baker Street"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Mode != "provider" || a.Model == nil || *a.Provider != "groq" || a.Intent != IntentQueueHealth {
		t.Fatalf("%+v", a)
	}
	pr := p.saw.Profile
	if pr == nil || pr.Tag != "operator_question" || len(pr.Intents) != len(Intents) || !strings.Contains(pr.System, "operations administrator") {
		t.Fatalf("profile %+v", pr)
	}
	if strings.Contains(p.saw.Question, "Priya") || strings.Contains(p.saw.Question, "Baker") || !strings.Contains(p.saw.Question, "workers") {
		t.Fatalf("question sent: %q", p.saw.Question)
	}
	if !strings.Contains(a.Answer, "12 due now") || !strings.Contains(a.Answer, "2 dead") {
		t.Fatalf("%s", a.Answer)
	}
	callers := map[string]string{}
	for _, c := range a.ToolCalls {
		callers[c.Name] = c.Caller
	}
	if callers[ToolQueue] != "model" || callers[ToolSystem] != "server" {
		t.Fatalf("%v", callers)
	}
	// Model-facing tool output: no upstream error text, no cohort ids.
	if strings.Contains(p.outs[0], "secret-host") || strings.Contains(p.outs[0], "10.0.0.5") {
		t.Fatalf("tool output leaked: %s", p.outs[0])
	}
}

func TestSurgeToolOmitsCoordinatesAndCapsZones(t *testing.T) {
	p := &fakeProvider{calls: []string{ToolSurge}, res: support.ProviderResult{Intent: IntentSurge}}
	a, err := svc(overview(), p).Ask(context.Background(), admin, Request{Question: "surge regions?"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.outs[0], "12.9716") || strings.Contains(p.outs[0], "lat") {
		t.Fatalf("coordinates sent: %s", p.outs[0])
	}
	if !strings.Contains(a.Answer, "1 record demand with zero free slots") {
		t.Fatalf("%s", a.Answer)
	}
	many := make([]appsurge.ZoneView, 40)
	if len(topZones(many)) != MaxZones {
		t.Fatal("zones not capped")
	}
}

func TestProviderFailuresFallBack(t *testing.T) {
	cases := map[string]struct {
		p    *fakeProvider
		want string
	}{
		"invalid intent":   {&fakeProvider{res: support.ProviderResult{Intent: "DISPATCH_ALL_RIDERS"}}, "MALFORMED_OUTPUT"},
		"invalid claim":    {&fakeProvider{res: support.ProviderResult{Intent: IntentQueueHealth, Claims: []support.Claim{"DELIVERED"}}}, "MALFORMED_OUTPUT"},
		"unknown tool":     {&fakeProvider{calls: []string{"run_sql"}, res: support.ProviderResult{Intent: IntentQueueHealth}}, "UNSUPPORTED_TOOL"},
		"provider outage":  {&fakeProvider{err: errors.New("groq api status 503")}, "PROVIDER_UNAVAILABLE"},
		"timeout (budget)": {&fakeProvider{block: true}, "TIMEOUT"},
	}
	for name, c := range cases {
		s := svc(overview(), c.p)
		s.Timeout = 50 * time.Millisecond
		start := time.Now()
		a, err := s.Ask(context.Background(), admin, Request{Question: "Are workers experiencing failures?"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if a.Mode != "deterministic_fallback" || a.FallbackReason == nil || *a.FallbackReason != c.want || a.Intent != IntentQueueHealth || !strings.Contains(a.Answer, "12 due now") {
			t.Fatalf("%s: %+v", name, a)
		}
		if time.Since(start) > 2*time.Second {
			t.Fatalf("%s: not bounded", name)
		}
	}
}

func TestAssertedCauseOrOutageIsNotConfirmed(t *testing.T) {
	a, err := svc(overview(), nil).Ask(context.Background(), admin, Request{Question: "Orders are waiting because the worker is down, right?"})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Claims) != 2 || !strings.Contains(a.Answer, "does not establish a cause") || !strings.Contains(a.Answer, "does not confirm an outage") {
		t.Fatalf("%+v", a)
	}
}
