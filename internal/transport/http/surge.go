package httpapi

import (
	"context"
	"net/http"
	"time"

	"tomatolive/internal/application/apperr"
	appsurge "tomatolive/internal/application/surge"
)

// SurgeReader serves the optional admin heatmap (P4-02).
type SurgeReader interface {
	Heatmap(ctx context.Context, now time.Time) (appsurge.Heatmap, error)
}

// adminSurge is GET /api/admin/surge (admin only). With aggregation off it
// answers enabled=false rather than inventing zones.
func (s *Server) adminSurge(w http.ResponseWriter, r *http.Request) {
	if s.surge == nil {
		writeJSON(w, http.StatusOK, appsurge.Heatmap{Enabled: false, AssignmentPolicy: "nearest", Zones: []appsurge.ZoneView{}})
		return
	}
	h, err := s.surge.Heatmap(r.Context(), time.Now())
	if err != nil {
		writeError(w, r, s.log, apperr.New(apperr.KindUnavailable, "DEPENDENCY_UNAVAILABLE", "Surge snapshot store unavailable; retry.").WithCause(err))
		return
	}
	writeJSON(w, http.StatusOK, h)
}
