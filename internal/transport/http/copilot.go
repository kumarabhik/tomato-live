package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/opscopilot"
)

// CopilotAsker is the optional operations copilot (COPILOT-04).
type CopilotAsker interface {
	Ask(ctx context.Context, p auth.Principal, req opscopilot.Request) (opscopilot.Answer, error)
}

// adminCopilotAsk is POST /api/admin/copilot/ask (admin only). The route is
// always registered so the contract is stable; it answers 404 NOT_FOUND, as
// for an unknown path, when the copilot is not enabled (the default, and
// always in EVAL_MODE).
func (s *Server) adminCopilotAsk(w http.ResponseWriter, r *http.Request) {
	if s.copilot == nil {
		writeEnvelope(w, r, http.StatusNotFound, "NOT_FOUND", "No such resource.", nil)
		return
	}
	body, err := readBody(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	var raw struct {
		Question *string `json:"question"`
		Window   *string `json:"window"`
		Cohort   *string `json:"cohort_id"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil || dec.More() {
		writeError(w, r, s.log, apperr.Invalid("body", "body must be a JSON object with question, optional window and cohort_id"))
		return
	}
	if raw.Question == nil {
		writeError(w, r, s.log, apperr.Invalid("question", "question is required"))
		return
	}
	req := opscopilot.Request{Question: *raw.Question}
	if raw.Window != nil {
		req.Window = *raw.Window
	}
	if raw.Cohort != nil {
		id, err := uuid.Parse(*raw.Cohort)
		if err != nil {
			writeError(w, r, s.log, apperr.Invalid("cohort_id", "cohort_id must be a UUID"))
			return
		}
		req.Cohort = &id
	}
	p, _ := PrincipalFrom(r.Context())
	a, err := s.copilot.Ask(r.Context(), p, req)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}
