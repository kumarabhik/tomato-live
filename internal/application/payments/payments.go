// Package payments holds the signed mock-payment webhook and refund use cases
// (design §9; EVAL_COMPATIBILITY A15/A16).
package payments

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/domain/money"
	"tomatolive/internal/domain/payment"
)

// MaxBodyBytes bounds the webhook body (independent of the API default).
const MaxBodyBytes = 64 << 10

// EventTypeSucceeded is the only supported event type.
const EventTypeSucceeded = "payment.succeeded"

var (
	sigPart = regexp.MustCompile(`^[0-9]{1,12}$`)
	// Hex case is not fixed by the brief ("<hex HMAC-SHA256>"): either case
	// decodes to the same 32 bytes, still compared in constant time (D44).
	hexSig   = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	errForge = apperr.New(apperr.KindUnauthenticated, "INVALID_SIGNATURE", "Webhook signature is missing or invalid.")
	errStale = apperr.New(apperr.KindUnauthenticated, "STALE_SIGNATURE", "Webhook timestamp is outside the accepted window.")
)

// VerifySignature checks X-Signature: t=<unix>,v1=<hex HMAC-SHA256(secret,
// "<t>.<raw body>")> over the exact raw bytes, with a constant-time compare,
// then checks freshness (maxAge past, futureSkew future). Signature is checked
// before freshness so an unauthenticated caller learns nothing about timing.
func VerifySignature(secret []byte, header string, body []byte, now time.Time, maxAge, futureSkew time.Duration) error {
	var ts, v1 string
	parts := strings.Split(header, ",")
	if len(parts) < 2 {
		return errForge
	}
	for _, p := range parts {
		k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
		if !ok {
			return errForge
		}
		switch k {
		case "t":
			if ts != "" {
				return errForge
			}
			ts = v
		case "v1":
			if v1 != "" {
				return errForge
			}
			v1 = v
		}
	}
	if !sigPart.MatchString(ts) || !hexSig.MatchString(v1) {
		return errForge
	}
	got, _ := hex.DecodeString(v1)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(ts))
	mac.Write([]byte("."))
	mac.Write(body)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return errForge
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return errForge
	}
	signed := time.Unix(sec, 0)
	if now.Sub(signed) > maxAge || signed.Sub(now) > futureSkew {
		return errStale
	}
	return nil
}

// Sign produces a header value (used by tests and the smoke tooling).
func Sign(secret []byte, ts int64, body []byte) string {
	t := strconv.FormatInt(ts, 10)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(t + "."))
	mac.Write(body)
	return "t=" + t + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

// Event is a validated webhook event.
type Event struct {
	ID      string
	Type    string
	OrderID uuid.UUID
	Amount  money.Amount
}

// Hash is the canonical semantic hash (event id, type, order, exact amount):
// whitespace, key order and 499 vs 499.00 do not change it.
func (e Event) Hash() string {
	s := sha256.Sum256([]byte("payment/v1|" + e.ID + "|" + e.Type + "|" + e.OrderID.String() + "|" + e.Amount.String()))
	return hex.EncodeToString(s[:])
}

// ParseEvent validates {"id","type","data":{"order_id","amount"}}. A body that
// cannot be parsed returns a 400; the event id (when readable) is returned for
// rejection auditing.
func ParseEvent(body []byte) (Event, string, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var raw struct {
		ID   *string `json:"id"`
		Type *string `json:"type"`
		Data *struct {
			OrderID *string         `json:"order_id"`
			Amount  json.RawMessage `json:"amount"`
		} `json:"data"`
	}
	if err := dec.Decode(&raw); err != nil || dec.More() {
		return Event{}, "", apperr.Invalid("body", "body must be a single JSON object")
	}
	id := ""
	if raw.ID != nil {
		id = *raw.ID
	}
	if id == "" || len(id) > 255 {
		return Event{}, "", apperr.Invalid("id", "id is required (1-255 characters)")
	}
	if raw.Type == nil || *raw.Type == "" {
		return Event{}, id, apperr.Invalid("type", "type is required")
	}
	if raw.Data == nil || raw.Data.OrderID == nil {
		return Event{}, id, apperr.Invalid("data.order_id", "data.order_id is required")
	}
	oid, err := uuid.Parse(*raw.Data.OrderID)
	if err != nil || len(*raw.Data.OrderID) != 36 {
		return Event{}, id, apperr.Invalid("data.order_id", "data.order_id must be a UUID")
	}
	if len(raw.Data.Amount) == 0 {
		return Event{}, id, apperr.Invalid("data.amount", "data.amount is required")
	}
	amt, err := money.ParseJSON(raw.Data.Amount)
	if err != nil || !amt.IsPositive() {
		return Event{}, id, apperr.New(apperr.KindUnprocessable, "INVALID_AMOUNT",
			"data.amount must be a positive JSON number with at most 2 decimals").WithDetails(map[string]any{"field": "data.amount"})
	}
	return Event{ID: id, Type: *raw.Type, OrderID: oid, Amount: amt}, id, nil
}

// RecordKind is the result of recording an event.
type RecordKind int

const (
	Recorded RecordKind = iota
	Duplicate
	IDConflict
	UnknownOrder
	AmountMismatch
)

// RecordResult is returned by Store.Record.
type RecordResult struct {
	Kind      RecordKind
	Outcome   payment.Outcome // for Recorded and Duplicate
	ReceiptID uuid.UUID
}

// Rejection is a separate audit row; it never consumes an event id.
type Rejection struct {
	RequestID string
	EventID   string
	OrderID   *uuid.UUID
	Reason    string
	BodySHA   string
}

// Store is the persistence port.
type Store interface {
	// Record processes a validated event in one transaction under the order
	// lock: dedup by event id + hash, exact amount check, classify, insert
	// event + receipt, apply or create a refund + job.
	Record(ctx context.Context, ev Event, hash string, autoCancelUnacceptedAfter time.Duration) (RecordResult, error)
	Reject(ctx context.Context, r Rejection) error
}

// Config is webhook policy.
type Config struct {
	Secret                    []byte
	MaxAge, FutureSkew        time.Duration
	AutoCancelUnacceptedAfter time.Duration // 0 = disabled
}

// Service handles webhooks.
type Service struct {
	Store Store
	Cfg   Config
	Log   *slog.Logger
	Now   func() time.Time
}

// Response is the webhook acknowledgement body.
type Response struct {
	Received  bool   `json:"received"`
	EventID   string `json:"event_id"`
	Outcome   string `json:"outcome"`
	Duplicate bool   `json:"duplicate"`
}

func bodySHA(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// Handle verifies, parses and records one webhook.
func (s *Service) Handle(ctx context.Context, requestID, signature string, body []byte) (Response, error) {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	if err := VerifySignature(s.Cfg.Secret, signature, body, now(), s.Cfg.MaxAge, s.Cfg.FutureSkew); err != nil {
		return Response{}, err // unauthenticated: no audit row, no effect
	}
	reject := func(evID string, orderID *uuid.UUID, reason string, err error) (Response, error) {
		if aerr := s.Store.Reject(ctx, Rejection{RequestID: requestID, EventID: evID, OrderID: orderID, Reason: reason, BodySHA: bodySHA(body)}); aerr != nil && s.Log != nil {
			s.Log.WarnContext(ctx, "payment rejection audit failed", "request_id", requestID, "err", aerr)
		}
		return Response{}, err
	}
	ev, evID, err := ParseEvent(body)
	if err != nil {
		reason := "MALFORMED_BODY"
		if e, ok := apperr.As(err); ok && e.Code == "INVALID_AMOUNT" {
			reason = "INVALID_AMOUNT"
		}
		return reject(evID, nil, reason, err)
	}
	if ev.Type != EventTypeSucceeded {
		return reject(ev.ID, &ev.OrderID, "UNSUPPORTED_EVENT_TYPE", apperr.New(apperr.KindUnprocessable, "UNSUPPORTED_EVENT_TYPE",
			"Only payment.succeeded events are supported."))
	}
	res, err := s.Store.Record(ctx, ev, ev.Hash(), s.Cfg.AutoCancelUnacceptedAfter)
	if err != nil {
		return Response{}, err
	}
	switch res.Kind {
	case Duplicate:
		return Response{Received: true, EventID: ev.ID, Outcome: string(res.Outcome), Duplicate: true}, nil
	case IDConflict:
		return Response{}, apperr.New(apperr.KindConflict, "EVENT_ID_CONFLICT",
			"This event id was already processed with different content.")
	case UnknownOrder:
		return reject(ev.ID, &ev.OrderID, "UNKNOWN_ORDER", apperr.New(apperr.KindNotFound, "ORDER_NOT_FOUND", "data.order_id does not identify an order."))
	case AmountMismatch:
		return reject(ev.ID, &ev.OrderID, "AMOUNT_MISMATCH", apperr.New(apperr.KindUnprocessable, "AMOUNT_MISMATCH",
			"data.amount does not equal the order total."))
	}
	return Response{Received: true, EventID: ev.ID, Outcome: string(res.Outcome)}, nil
}

// Provider is the (mock) refund provider. Refund must be idempotent on key.
type Provider interface {
	Refund(ctx context.Context, key string, amount money.Amount) error
}

// RefundRecord is the refund row as read before calling the provider.
type RefundRecord struct {
	ID        uuid.UUID
	ReceiptID uuid.UUID
	Key       string
	Amount    money.Amount
	Completed bool
}

// RefundStore persists refund progress.
type RefundStore interface {
	LoadRefund(ctx context.Context, receiptID uuid.UUID) (RefundRecord, error)
	// CompleteRefund marks the refund COMPLETED under order -> refund locks
	// and moves an applied receipt's order to REFUNDED; idempotent.
	CompleteRefund(ctx context.Context, receiptID uuid.UUID) error
	MarkRefundFailed(ctx context.Context, receiptID uuid.UUID) error
}

// ErrRefundNotFound is a permanent failure (job references no refund).
var ErrRefundNotFound = errors.New("refund not found")

// Refunder executes mock refunds. The provider call happens outside any
// business lock; completion is recorded only after the provider succeeded.
type Refunder struct {
	Store    RefundStore
	Provider Provider
}

// Process refunds one receipt. Safe to run any number of times.
func (r *Refunder) Process(ctx context.Context, receiptID uuid.UUID) error {
	rec, err := r.Store.LoadRefund(ctx, receiptID)
	if err != nil {
		return err
	}
	if rec.Completed {
		return nil
	}
	if err := r.Provider.Refund(ctx, rec.Key, rec.Amount); err != nil {
		if merr := r.Store.MarkRefundFailed(ctx, receiptID); merr != nil {
			return errors.Join(err, merr)
		}
		return err
	}
	return r.Store.CompleteRefund(ctx, receiptID)
}
