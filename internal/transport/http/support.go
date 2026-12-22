package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/support"
	"tomatolive/internal/application/tracking"
	"tomatolive/internal/observability"
)

// SupportRequest is the canonical support body (EVAL_COMPATIBILITY A19):
// {"order_id":"uuid","question":"..."}; order_id is optional.
type SupportRequest struct {
	OrderID  *uuid.UUID
	Question string
}

// SupportAsker answers one grounded support question (application/support).
type SupportAsker interface {
	Ask(ctx context.Context, p orders.Principal, req SupportRequest) (any, error)
}

const maxQuestionRunes = 2000

// supportAsk is POST /api/support/ask (P2-07).
func (s *Server) supportAsk(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	var raw struct {
		OrderID  *string `json:"order_id"`
		OrderID2 *string `json:"orderId"`
		Question *string `json:"question"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&raw); err != nil {
		writeError(w, r, s.log, apperr.Invalid("body", "body must be a JSON object"))
		return
	}
	if raw.Question == nil || strings.TrimSpace(*raw.Question) == "" {
		writeError(w, r, s.log, apperr.Invalid("question", "question is required"))
		return
	}
	if len([]rune(*raw.Question)) > maxQuestionRunes {
		writeError(w, r, s.log, apperr.Invalid("question", "question is too long"))
		return
	}
	idStr := raw.OrderID
	if raw.OrderID2 != nil {
		if idStr != nil && *idStr != *raw.OrderID2 {
			writeError(w, r, s.log, apperr.Invalid("order_id", "order_id and orderId disagree"))
			return
		}
		idStr = raw.OrderID2
	}
	req := SupportRequest{Question: *raw.Question}
	if idStr != nil && *idStr != "" {
		id, err := uuid.Parse(*idStr)
		if err != nil || len(*idStr) != 36 {
			writeError(w, r, s.log, apperr.Invalid("order_id", "order_id must be a UUID"))
			return
		}
		req.OrderID = &id
	}
	started := time.Now()
	ans, err := s.support.Ask(r.Context(), principalOf(r), req)
	if a, ok := ans.(support.Answer); ok && err == nil {
		fb := ""
		if a.FallbackReason != nil {
			fb = *a.FallbackReason
		}
		observability.SupportAnswer(a.Mode, string(a.Intent), time.Since(started), fb)
		for _, c := range a.ToolCalls {
			observability.SupportTool(c.Name, c.Caller, c.Outcome)
		}
	}
	if err != nil {
		if errors.Is(err, tracking.ErrUnavailable) {
			err = apperr.New(apperr.KindUnavailable, "SUPPORT_DATA_UNAVAILABLE", "Order data is unavailable; retry.").WithCause(err)
		}
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, ans)
}
