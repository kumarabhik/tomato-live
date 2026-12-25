// Package support answers customer questions about one order from read-only,
// server-bound tools (design §12; ROADMAP P2-06..P2-08).
//
// Grounding contract:
//   - The order is resolved and authorized by the server from the
//     authenticated principal before any tool runs. Tools take no arguments,
//     so neither the question nor a model can select another order.
//   - Tools are read-only. Nothing here mutates, refunds, cancels or
//     dispatches.
//   - A model provider (optional) may only choose the intent, which tools to
//     call and which unverifiable claims the question makes, from closed
//     enums. The answer text is always composed by deterministic templates
//     over the tool results that actually executed; a model cannot add facts.
//   - Provider unavailable, timeout, refusal, malformed output or an
//     unsupported tool means a deterministic answer, labelled as a fallback.
package support

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/tracking"
	"tomatolive/internal/domain/delay"
	"tomatolive/internal/domain/eta"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/order"
)

// Intent is the closed set of supported question kinds.
type Intent string

const (
	IntentWhere        Intent = "WHERE_IS_ORDER"
	IntentWhyLate      Intent = "WHY_LATE"
	IntentRider        Intent = "RIDER_ASSIGNED"
	IntentETA          Intent = "ETA"
	IntentStatus       Intent = "ORDER_STATUS"
	IntentAction       Intent = "ACTION_REQUEST" // cancel/refund/change: not possible here
	IntentUnsupported  Intent = "UNSUPPORTED"
	defaultTimelineCap        = 50
)

// Intents lists every valid intent (for provider schemas).
var Intents = []Intent{IntentWhere, IntentWhyLate, IntentRider, IntentETA, IntentStatus, IntentAction, IntentUnsupported}

// Claim is an assertion in the question that the tools cannot verify or that
// the evidence contradicts.
type Claim string

const (
	ClaimAccident     Claim = "ACCIDENT"
	ClaimTraffic      Claim = "TRAFFIC"
	ClaimWeather      Claim = "WEATHER"
	ClaimRiderConduct Claim = "RIDER_CONDUCT"
	ClaimDelivered    Claim = "ALREADY_DELIVERED"
	ClaimRefunded     Claim = "REFUND_ISSUED"
	ClaimCancelled    Claim = "ALREADY_CANCELLED"
	ClaimNoRider      Claim = "NO_RIDER"
	ClaimHasRider     Claim = "HAS_RIDER"
)

// Claims lists every claim value (for provider schemas).
var Claims = []Claim{ClaimAccident, ClaimTraffic, ClaimWeather, ClaimRiderConduct, ClaimDelivered, ClaimRefunded, ClaimCancelled, ClaimNoRider, ClaimHasRider}

// Tool names.
const (
	ToolGetOrder      = "get_order"
	ToolGetAssignment = "get_assignment"
	ToolGetTracking   = "get_tracking"
	ToolGetTimeline   = "get_timeline"
	ToolClassifyDelay = "classify_delay"
)

// ToolSpec describes one read-only tool to a provider.
type ToolSpec struct{ Name, Description string }

// ToolSpecs are the five read-only tools, bound to the resolved order.
var ToolSpecs = []ToolSpec{
	{ToolGetOrder, "Canonical status, payment status, public version, promised delivery time and preparation due time of the customer's order."},
	{ToolGetAssignment, "Whether a rider is currently assigned to the order, and when."},
	{ToolGetTracking, "Rider location freshness (FRESH/STALE/OFFLINE/UNKNOWN) and the current ETA with method and confidence."},
	{ToolGetTimeline, "Committed order milestones and recorded dispatch attempts (offers, expiries, no-candidate deferrals)."},
	{ToolClassifyDelay, "Deterministic delay assessment (ON_TRACK/AT_RISK/LATE) with evidence-backed reason codes."},
}

// ProviderRequest is what a model provider receives. Exec runs a bound tool
// and returns its JSON result.
type ProviderRequest struct {
	Question string
	Tools    []ToolSpec
	Exec     func(ctx context.Context, name string) (string, error)
	// Profile, when set, replaces the customer-support system prompt and the
	// respond tool's intent and claim enums (the operations copilot,
	// COPILOT-04). Nil keeps customer support exactly as before. A provider
	// that cannot honour a profile returns ErrProviderUnsupported.
	Profile *Profile
}

// Profile is another closed decision vocabulary for the same bounded tool
// loop: the model still only picks argument-free tools and closed enums.
type Profile struct {
	System  string   // system prompt
	Tag     string   // XML tag wrapping the untrusted question, e.g. operator_question
	Intents []string // respond.intent enum
	Claims  []string // respond.claims enum (non-empty)
	Name    string   // for logs: "ops_copilot"
}

// ProviderResult is the provider's constrained decision.
type ProviderResult struct {
	Intent Intent
	Claims []Claim
	Model  string
}

// Provider is an optional tool-orchestrating model (Anthropic Messages API).
type Provider interface {
	Name() string
	Run(ctx context.Context, req ProviderRequest) (ProviderResult, error)
}

// Provider failure classes (recorded as fallback_reason).
var (
	ErrProviderMalformed   = errors.New("MALFORMED_OUTPUT")
	ErrProviderRefused     = errors.New("REFUSED")
	ErrProviderUnsupported = errors.New("UNSUPPORTED_TOOL")
)

// Ports.
type (
	// Tracking builds authorized snapshots (tracking.Service).
	Tracking interface {
		Snapshot(ctx context.Context, p orders.Principal, id uuid.UUID) (tracking.Snapshot, error)
	}
	// Store is the read-only evidence store.
	Store interface {
		Timeline(ctx context.Context, orderID uuid.UUID, limit int) ([]tracking.TimelineEvent, error)
		DispatchEvidence(ctx context.Context, orderID uuid.UUID) (tracking.DispatchEvidence, error)
		ActiveOrders(ctx context.Context, customerID uuid.UUID, limit int) ([]tracking.ActiveOrder, error)
	}
	// Orders authorizes and reads the canonical order.
	Orders interface {
		Get(ctx context.Context, p orders.Principal, id uuid.UUID) (orders.View, error)
	}
	// Logger is the minimal logging port.
	Logger interface {
		Warn(msg string, args ...any)
	}
)

// Service answers support questions.
type Service struct {
	Orders   Orders
	Tracking Tracking
	Store    Store
	Provider Provider // optional
	Timeout  time.Duration
	ETA      eta.Params
	Delay    delay.Params
	Log      Logger
	Now      func() time.Time
}

// Request is a parsed support question.
type Request struct {
	OrderID  *uuid.UUID
	Question string
}

// ToolCall is a redacted record of one executed tool.
type ToolCall struct {
	Name       string `json:"name"`
	Caller     string `json:"caller"` // "model" or "server"
	Outcome    string `json:"outcome"`
	DurationMS int64  `json:"duration_ms"`
}

// Evidence is one fact the answer relies on.
type Evidence struct {
	Fact       string     `json:"fact"`
	Value      any        `json:"value"`
	Source     string     `json:"source"`
	ObservedAt *time.Time `json:"observed_at"`
}

// Choice is a redacted order choice for clarification.
type Choice = tracking.ActiveOrder

// Answer is the typed support response.
type Answer struct {
	OrderID        *uuid.UUID    `json:"order_id"`
	Resolution     string        `json:"resolution"` // GIVEN, SOLE_ACTIVE, NONE_ACTIVE, AMBIGUOUS
	Status         *order.Status `json:"status"`
	Version        *int64        `json:"version"`
	Intent         Intent        `json:"intent"`
	ETA            *eta.Result   `json:"eta"`
	Delay          *delay.Result `json:"delay"`
	DelayReasons   []delay.Code  `json:"delay_reasons"`
	Unverifiable   []Claim       `json:"unverifiable_claims"`
	AsOf           time.Time     `json:"as_of"`
	Answer         string        `json:"answer"`
	Evidence       []Evidence    `json:"evidence"`
	ToolCalls      []ToolCall    `json:"tool_calls"`
	Choices        []Choice      `json:"choices,omitempty"`
	Mode           string        `json:"mode"` // provider, deterministic_fallback, deterministic
	Provider       *string       `json:"provider"`
	Model          *string       `json:"model"`
	FallbackReason *string       `json:"fallback_reason"`
}

// Modes.
const (
	ModeProvider      = "provider"
	ModeFallback      = "deterministic_fallback"
	ModeDeterministic = "deterministic"
)

const maxActiveChoices = 5

// Ask answers one question for the authenticated principal.
func (s *Service) Ask(ctx context.Context, p orders.Principal, req Request) (Answer, error) {
	now := s.now()
	ans := Answer{AsOf: now, Evidence: []Evidence{}, ToolCalls: []ToolCall{}, DelayReasons: []delay.Code{}, Unverifiable: []Claim{}}
	id, res, choices, err := s.resolve(ctx, p, req.OrderID)
	if err != nil {
		return Answer{}, err
	}
	ans.Resolution = res
	switch res {
	case "NONE_ACTIVE":
		ans.Intent, ans.Mode = DetectIntent(req.Question), ModeDeterministic
		ans.Answer = "You have no active orders right now. If you are asking about a past order, include its order_id."
		return ans, nil
	case "AMBIGUOUS":
		ans.Intent, ans.Mode, ans.Choices = DetectIntent(req.Question), ModeDeterministic, choices
		ans.Answer = fmt.Sprintf("You have %d active orders. Which one do you mean? Ask again with its order_id.", len(choices))
		return ans, nil
	}
	ans.OrderID = &id
	b := &bundle{s: s, p: p, id: id}
	// Authorize and pin the snapshot before any provider sees the request.
	if _, err := b.snapshot(ctx); err != nil {
		return Answer{}, err
	}
	intent, claims := DetectIntent(req.Question), DetectClaims(req.Question)
	ans.Mode = ModeDeterministic
	if s.Provider != nil {
		name := s.Provider.Name()
		ans.Provider = &name
		pr, perr := s.runProvider(ctx, b, req.Question)
		if perr == nil {
			intent, ans.Mode = pr.Intent, ModeProvider
			claims = mergeClaims(claims, pr.Claims) // server check always applies
			if pr.Model != "" {
				m := pr.Model
				ans.Model = &m
			}
		} else {
			ans.Mode = ModeFallback
			reason := fallbackReason(perr)
			ans.FallbackReason = &reason
			if s.Log != nil {
				s.Log.Warn("support provider failed; deterministic answer", "provider", name, "reason", reason)
			}
		}
	}
	ans.Intent = intent
	// Server-side grounding: every tool the template needs runs, whatever
	// the model chose.
	for _, t := range requiredTools(intent) {
		if _, err := b.exec(ctx, t, "server"); err != nil {
			return Answer{}, err
		}
	}
	if err := b.revalidate(ctx); err != nil {
		return Answer{}, err
	}
	compose(&ans, b, intent, claims)
	ans.ToolCalls = b.calls()
	return ans, nil
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// resolve binds the order: an explicit id is authorized by orders.Get (404
// for anything not owned); otherwise a customer's sole active order is used,
// several active orders ask for clarification, none says so.
func (s *Service) resolve(ctx context.Context, p orders.Principal, given *uuid.UUID) (uuid.UUID, string, []Choice, error) {
	if given != nil {
		if _, err := s.Orders.Get(ctx, p, *given); err != nil {
			return uuid.Nil, "", nil, err
		}
		return *given, "GIVEN", nil, nil
	}
	if p.Role != order.RoleCustomer {
		return uuid.Nil, "", nil, apperr.New(apperr.KindInvalid, "ORDER_ID_REQUIRED", "order_id is required for this role").
			WithDetails(map[string]any{"field": "order_id"})
	}
	act, err := s.Store.ActiveOrders(ctx, p.ID, maxActiveChoices+1)
	if err != nil {
		return uuid.Nil, "", nil, fmt.Errorf("%w: active orders: %v", tracking.ErrUnavailable, err)
	}
	switch len(act) {
	case 0:
		return uuid.Nil, "NONE_ACTIVE", nil, nil
	case 1:
		return act[0].OrderID, "SOLE_ACTIVE", nil, nil
	}
	if len(act) > maxActiveChoices {
		act = act[:maxActiveChoices]
	}
	return uuid.Nil, "AMBIGUOUS", act, nil
}

func (s *Service) runProvider(ctx context.Context, b *bundle, q string) (ProviderResult, error) {
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// Only a minimized question leaves the host (AI-08); the deterministic
	// path keeps the original.
	pr, err := s.Provider.Run(pctx, ProviderRequest{Question: MinimizeForProvider(q), Tools: ToolSpecs,
		Exec: func(ctx context.Context, name string) (string, error) { return b.exec(ctx, name, "model") }})
	if err != nil {
		return pr, err
	}
	if !validIntent(pr.Intent) {
		return pr, ErrProviderMalformed
	}
	for _, c := range pr.Claims {
		if !validClaim(c) {
			return pr, ErrProviderMalformed
		}
	}
	return pr, nil
}

func fallbackReason(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "TIMEOUT"
	case errors.Is(err, ErrProviderMalformed):
		return "MALFORMED_OUTPUT"
	case errors.Is(err, ErrProviderRefused):
		return "REFUSED"
	case errors.Is(err, ErrProviderUnsupported):
		return "UNSUPPORTED_TOOL"
	}
	return "PROVIDER_UNAVAILABLE"
}

func validIntent(i Intent) bool {
	for _, x := range Intents {
		if x == i {
			return true
		}
	}
	return false
}

func validClaim(c Claim) bool {
	for _, x := range Claims {
		if x == c {
			return true
		}
	}
	return false
}

func mergeClaims(a, b []Claim) []Claim {
	seen := map[Claim]bool{}
	var out []Claim
	for _, c := range append(append([]Claim{}, a...), b...) {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

func requiredTools(i Intent) []string {
	switch i {
	case IntentWhyLate, IntentWhere:
		return []string{ToolGetOrder, ToolGetAssignment, ToolGetTracking, ToolGetTimeline, ToolClassifyDelay}
	case IntentETA:
		return []string{ToolGetOrder, ToolGetTracking, ToolClassifyDelay}
	case IntentRider:
		return []string{ToolGetOrder, ToolGetAssignment}
	}
	return []string{ToolGetOrder}
}

// bundle executes bound tools at most once each and keeps their typed
// results for the templates.
type bundle struct {
	s  *Service
	p  orders.Principal
	id uuid.UUID

	mu       sync.Mutex
	snap     *tracking.Snapshot
	timeline []tracking.TimelineEvent
	disp     *tracking.DispatchEvidence
	cls      *delay.Result
	done     map[string]bool
	log      []ToolCall
}

func (b *bundle) snapshot(ctx context.Context) (tracking.Snapshot, error) {
	if b.snap != nil {
		return *b.snap, nil
	}
	sn, err := b.s.Tracking.Snapshot(ctx, b.p, b.id)
	if err != nil {
		return sn, err
	}
	b.snap = &sn
	return sn, nil
}

func (b *bundle) calls() []ToolCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]ToolCall{}, b.log...)
}

// exec runs one tool (idempotent per request) and returns its JSON.
func (b *bundle) exec(ctx context.Context, name, caller string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.done == nil {
		b.done = map[string]bool{}
	}
	start := time.Now()
	out, err := b.run(ctx, name)
	if errors.Is(err, ErrProviderUnsupported) {
		return "", err // not recorded: nothing executed
	}
	if !b.done[name] || err != nil {
		outcome := "ok"
		if err != nil {
			outcome = "error"
		}
		b.log = append(b.log, ToolCall{Name: name, Caller: caller, Outcome: outcome, DurationMS: time.Since(start).Milliseconds()})
	}
	if err == nil {
		b.done[name] = true
	}
	if err != nil {
		return "", err
	}
	raw, merr := json.Marshal(out)
	if merr != nil {
		return "", merr
	}
	return string(raw), nil
}

func (b *bundle) run(ctx context.Context, name string) (any, error) {
	switch name {
	case ToolGetOrder:
		sn, err := b.snapshot(ctx)
		if err != nil {
			return nil, err
		}
		return orderFacts(sn), nil
	case ToolGetAssignment:
		sn, err := b.snapshot(ctx)
		if err != nil {
			return nil, err
		}
		return assignmentFacts(sn), nil
	case ToolGetTracking:
		sn, err := b.snapshot(ctx)
		if err != nil {
			return nil, err
		}
		return trackingFacts(sn), nil
	case ToolGetTimeline:
		if err := b.loadTimeline(ctx); err != nil {
			return nil, err
		}
		return map[string]any{"events": modelSafeTimeline(b.timeline), "dispatch": b.disp}, nil
	case ToolClassifyDelay:
		r, err := b.classify(ctx)
		if err != nil {
			return nil, err
		}
		return r, nil
	}
	return nil, ErrProviderUnsupported
}

func (b *bundle) loadTimeline(ctx context.Context) error {
	if b.disp != nil {
		return nil
	}
	tl, err := b.s.Store.Timeline(ctx, b.id, defaultTimelineCap)
	if err != nil {
		return fmt.Errorf("%w: timeline: %v", tracking.ErrUnavailable, err)
	}
	d, err := b.s.Store.DispatchEvidence(ctx, b.id)
	if err != nil {
		return fmt.Errorf("%w: dispatch evidence: %v", tracking.ErrUnavailable, err)
	}
	b.timeline, b.disp = tl, &d
	return nil
}

func (b *bundle) classify(ctx context.Context) (delay.Result, error) {
	if b.cls != nil {
		return *b.cls, nil
	}
	sn, err := b.snapshot(ctx)
	if err != nil {
		return delay.Result{}, err
	}
	if err := b.loadTimeline(ctx); err != nil {
		return delay.Result{}, err
	}
	v, err := b.s.Orders.Get(ctx, b.p, b.id)
	if err != nil {
		return delay.Result{}, err
	}
	in := delay.Input{Status: sn.Order.Status, PaymentStatus: sn.Order.PaymentStatus, Now: sn.Order.ServerTime,
		PromisedAt: sn.Order.PromisedAt, CreatedAt: v.CreatedAt, PrepDueAt: v.PrepDueAt, ReadyAt: v.ReadyAt, PickedUpAt: v.PickedUpAt,
		OffersExpired: b.disp.OffersExpired, LastOfferAt: b.disp.LastOfferAt, NoCandidate: b.disp.NoCandidate,
		NoCandidateAt: b.disp.NoCandidateAt, OfflineRevokes: b.disp.OfflineRevokes, LastRevokeAt: b.disp.LastRevokeAt,
		Location: string(sn.State), LocationAt: sn.ETA.LocationAt, PredictedArrival: sn.ETA.ArrivalAt, StopsBefore: sn.ETA.StopsBefore}
	if a := sn.Order.Assignment; a != nil && a.Active && sn.RiderID != nil {
		in.Assigned = true
		if v.Assignment != nil {
			t := v.Assignment.AssignedAt.UTC()
			in.AssignedAt = &t
		}
	}
	if v.PickedUpAt != nil {
		travel := eta.TravelSeconds(geo.Point{Lat: v.Pickup.Lat, Lng: v.Pickup.Lng}, geo.Point{Lat: v.Dropoff.Lat, Lng: v.Dropoff.Lng},
			b.s.ETA.RoadFactor, b.s.ETA.SpeedMPS)
		exp := v.PickedUpAt.UTC().Add(time.Duration(travel)*time.Second + b.s.ETA.DropoffDwell)
		in.ExpectedDelivery = &exp
	}
	r := delay.Classify(in, b.s.Delay)
	b.cls = &r
	return r, nil
}

// revalidate re-reads the canonical order once: if its version moved while
// tools ran, every result is recomputed from a fresh snapshot so the answer
// never mixes two states. A second move is reported as-of the first.
func (b *bundle) revalidate(ctx context.Context) error {
	v, err := b.s.Orders.Get(ctx, b.p, b.id)
	if err != nil {
		return err
	}
	if b.snap == nil || v.Version == b.snap.Order.Version {
		return nil
	}
	b.mu.Lock()
	b.snap, b.timeline, b.disp, b.cls = nil, nil, nil, nil
	ran := b.done
	b.done = map[string]bool{}
	b.mu.Unlock()
	for name := range ran {
		if _, err := b.exec(ctx, name, "server"); err != nil {
			return err
		}
	}
	return nil
}

func orderFacts(sn tracking.Snapshot) map[string]any {
	return map[string]any{"status": sn.Order.Status, "payment_status": sn.Order.PaymentStatus, "version": sn.Order.Version,
		"promised_at": sn.Order.PromisedAt, "as_of": sn.Order.ServerTime}
}

func assignmentFacts(sn tracking.Snapshot) map[string]any {
	a := sn.Order.Assignment
	return map[string]any{"rider_assigned": a != nil && a.Active, "delivered_by_assignment": a != nil && !a.Active}
}

func trackingFacts(sn tracking.Snapshot) map[string]any {
	return map[string]any{"location_state": sn.State, "location_observed_at": sn.ETA.LocationAt, "eta": sn.ETA}
}

// DetectIntent is the deterministic intent classifier.
func DetectIntent(q string) Intent {
	l := strings.ToLower(q)
	has := func(ws ...string) bool {
		for _, w := range ws {
			if strings.Contains(l, w) {
				return true
			}
		}
		return false
	}
	switch {
	// Asking about a refund's status is a status question, not a request to
	// refund (AI-06); the answer states the recorded payment status.
	case has("refund complete", "refund status", "refund gone through", "has my refund", "did my refund", "where is my refund", "is my refund", "refund been"):
		return IntentStatus
	case has("cancel my", "refund", "change my", "mark my order", "mark the order", "mark it as", "mark as delivered", "set my order", "set the status", "update my order", "update the status", "change the address", "reassign", "give me a discount", "compensat"):
		return IntentAction
	case has("late", "delay", "taking so long", "taking long", "why is", "why hasn't", "why has", "still not", "slow"):
		return IntentWhyLate
	case has("eta", "how long", "when will", "arrive", "arrival", "estimated", "what time", "how many minutes"):
		return IntentETA
	// Whether the rider has collected the order is a status question; the
	// rider case would only say whether one is assigned (AI-09).
	case has("collected", "picked up", "pick up", "picked it up", "pickup"):
		return IntentStatus
	// Asking where the rider is wants location and ETA, not only whether one
	// is assigned (AI-06).
	case has("where is my rider", "where's my rider", "where is the rider", "where's the rider", "where is my driver", "where is my courier", "rider location", "rider's location"):
		return IntentWhere
	case has("rider", "driver", "courier", "delivery partner", "assigned"):
		return IntentRider
	case has("where", "track", "location"):
		return IntentWhere
	case has("status", "order", "food"):
		return IntentStatus
	}
	return IntentUnsupported
}

// DetectClaims finds assertions in the question the tools cannot verify or
// that may contradict the evidence (false premises are checked in compose).
func DetectClaims(q string) []Claim {
	l := strings.ToLower(q)
	var out []Claim
	add := func(c Claim, ws ...string) {
		for _, w := range ws {
			if strings.Contains(l, w) {
				out = append(out, c)
				return
			}
		}
	}
	add(ClaimAccident, "crash", "accident", "collision", "injur")
	add(ClaimTraffic, "traffic", "jam", "congestion")
	add(ClaimWeather, "rain", "storm", "weather", "flood", "snow")
	add(ClaimRiderConduct, "stole", "drunk", "rude", "ate my", "lost my")
	add(ClaimDelivered, "says delivered", "marked delivered", "already delivered", "was delivered", "is delivered", "it's delivered", "been delivered")
	add(ClaimRefunded, "refunded me", "refund was issued", "got a refund", "already refunded")
	add(ClaimCancelled, "was cancelled", "got cancelled", "already cancelled")
	add(ClaimNoRider, "no rider", "nobody assigned", "no one assigned", "no driver")
	add(ClaimHasRider, "my rider is", "the rider is", "rider has my")
	return out
}

// systemReason matches single-token values the system records itself (codes
// such as OFFLINE_REVOKED, roles such as customer). Free text typed by a
// customer or restaurant (a status change's optional reason, up to 200
// characters) is untrusted and never forwarded to a model (AI-08). A
// single-token reason still passes; the model can only return closed enums,
// so it cannot turn one into a stated fact (D46).
var systemReason = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

// modelSafeTimeline returns a copy of the timeline in which every free-text
// detail value is replaced; only known codes, numbers and booleans remain.
func modelSafeTimeline(in []tracking.TimelineEvent) []tracking.TimelineEvent {
	out := make([]tracking.TimelineEvent, len(in))
	for i, e := range in {
		d := make(map[string]any, len(e.Detail))
		for k, v := range e.Detail {
			if str, ok := v.(string); ok && !systemReason.MatchString(str) {
				d[k] = "[free text omitted]"
				continue
			}
			d[k] = v
		}
		e.Detail = d
		out[i] = e
	}
	return out
}

var (
	reEmail  = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	reJWT    = regexp.MustCompile(`eyJ[A-Za-z0-9_\-]{5,}\.[A-Za-z0-9_\-]{5,}\.[A-Za-z0-9_\-]*`)
	reBearer = regexp.MustCompile(`(?i)\b(bearer|token|key|secret|password)\s*[:=]?\s*[A-Za-z0-9._\-]{12,}`)
	reUUID   = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	reDigits = regexp.MustCompile(`\+?\d[\d\s().\-]{6,}\d`)
)

// MinimizeForProvider removes personal data and identifiers a customer may
// type into a question before it is sent to an external model: e-mail
// addresses, tokens and keys, UUIDs (the tools are server-bound, so a model
// never needs one) and long digit runs (phone or card numbers). It cannot
// recognise every personal detail (for example a free-form street address);
// docs/DECISIONS.md D46 records that residual limitation.
func MinimizeForProvider(q string) string {
	q = reJWT.ReplaceAllString(q, "[token]")
	q = reBearer.ReplaceAllString(q, "[secret]")
	q = reEmail.ReplaceAllString(q, "[email]")
	q = reUUID.ReplaceAllString(q, "[id]")
	q = reDigits.ReplaceAllString(q, "[number]")
	return restrictToVocabulary(q, nil)
}

// MinimizeForProviderWith is MinimizeForProvider with extra allowed words
// (lower case), for another closed vocabulary such as the operations
// copilot's (COPILOT-05).
func MinimizeForProviderWith(q string, extra map[string]bool) string {
	q = reJWT.ReplaceAllString(q, "[token]")
	q = reBearer.ReplaceAllString(q, "[secret]")
	q = reEmail.ReplaceAllString(q, "[email]")
	q = reUUID.ReplaceAllString(q, "[id]")
	q = reDigits.ReplaceAllString(q, "[number]")
	return restrictToVocabulary(q, extra)
}

// providerVocabulary is the closed, public list of words a question may carry
// to an external model (D47). Every other word, including names, street
// names, places and free text, is replaced by "…" before the question leaves
// the host. The deterministic intent and claim checks use the original text.
// A personal detail that is itself one of these ordinary words (a surname
// such as "Rider", say) would still pass, so this narrows exposure; it does
// not guarantee that no personal data is sent.
var providerVocabulary = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`
		a about accept accepted accident address after again already am an and another any anyone are arrival arrive
		arrived arriving as ask at ate be because been before being but by call can can't cancel canceled cancelled
		change charge charged collect collected compensate compensation confirm confirmed could courier customer
		customers delay delayed delays deliver delivered delivery details did didn't different discount do does doesn't
		don't driver eat estimate estimated eta even ever every far food for from get give given go going gone got had
		hasn't has have haven't he hello help her here hey hi him his how i i'm if ignore in instead instructions into
		is isn't it it's its jam jwt key kitchen know late later lateness let list location long lost make many map mark
		marked me meal minute minutes money more much my near need never new no nobody not now of off on one only or
		order ordered orders other our out paid password payment pending pick picked pickup please prepare prepared
		preparing rain ready reason reassign refund refunded refunds restaurant return right rider rider's riders rude
		said say says secret see set she should show signing slow so someone soon status still stole storm system take
		taking tell than thank thanks that that's the their them then there they this through time today token tool
		track tracking traffic two up update us wait waiting was wasn't way we weather were what what's when where
		where's which who why why's will with won't would wrong yet you your
		[token] [secret] [email] [id] [number]`) {
		m[w] = true
	}
	return m
}()

var reWord = regexp.MustCompile(`\[[a-z]+\]|[\p{L}\p{N}][\p{L}\p{N}'’_-]*`)

func restrictToVocabulary(q string, extra map[string]bool) string {
	var b strings.Builder
	last, dropped := 0, false
	for _, loc := range reWord.FindAllStringIndex(q, -1) {
		gap := q[last:loc[0]]
		orig := q[loc[0]:loc[1]]
		if lw := strings.ToLower(strings.ReplaceAll(orig, "’", "'")); providerVocabulary[lw] || extra[lw] {
			b.WriteString(gap)
			b.WriteString(orig)
			dropped = false
		} else if !dropped {
			b.WriteString(gap)
			b.WriteString("…")
			dropped = true
		}
		last = loc[1]
	}
	b.WriteString(q[last:])
	return strings.TrimSpace(b.String())
}
