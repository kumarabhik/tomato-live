package support

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/orders"
	"tomatolive/internal/domain/delay"
	"tomatolive/internal/domain/order"
)

// ActiveOrderLister lists non-terminal orders for the operations delay
// aggregate (bounded, oldest first).
type ActiveOrderLister interface {
	ActiveOrderIDs(ctx context.Context, limit int) ([]uuid.UUID, error)
}

// DelayCount is the number of active orders with one (reason, assessment)
// pair. Reason "NONE" means the classifier found no delay reason.
type DelayCount struct {
	Reason     string `json:"reason"`
	Assessment string `json:"assessment"`
	Orders     int    `json:"orders"`
}

// DelaySummary aggregates the recorded delay evidence of active orders
// (design §12; P3-07). Each order is classified from the same tools the
// support answers use, so the aggregate never invents a cause.
type DelaySummary struct {
	AsOf      time.Time      `json:"as_of"`
	Orders    int            `json:"orders_classified"`
	Failed    int            `json:"orders_failed"`
	Truncated bool           `json:"truncated"`
	Limit     int            `json:"limit"`
	Counts    []DelayCount   `json:"counts"`
	ByAssess  map[string]int `json:"by_assessment"`
}

// DelaySummary classifies up to limit active orders with a system principal.
// Orders that change state or vanish mid-run count as failed, not guessed.
func (s *Service) DelaySummary(ctx context.Context, list ActiveOrderLister, limit int) (DelaySummary, error) {
	if limit <= 0 || limit > 5000 {
		return DelaySummary{}, fmt.Errorf("delay summary: limit %d out of range", limit)
	}
	ids, err := list.ActiveOrderIDs(ctx, limit+1)
	if err != nil {
		return DelaySummary{}, err
	}
	out := DelaySummary{AsOf: s.now().UTC(), Limit: limit, Counts: []DelayCount{}, ByAssess: map[string]int{}}
	if len(ids) > limit {
		ids, out.Truncated = ids[:limit], true
	}
	type key struct{ reason, assess string }
	counts := map[key]int{}
	sys := orders.Principal{ID: uuid.Nil, Role: order.RoleSystem}
	for _, id := range ids {
		if ctx.Err() != nil {
			return DelaySummary{}, ctx.Err()
		}
		b := &bundle{s: s, p: sys, id: id}
		r, err := b.classify(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return DelaySummary{}, err
			}
			out.Failed++
			continue
		}
		out.Orders++
		a := string(r.Assessment)
		out.ByAssess[a]++
		if len(r.Reasons) == 0 {
			counts[key{"NONE", a}]++
			continue
		}
		seen := map[delay.Code]bool{}
		for _, rs := range r.Reasons {
			if !seen[rs.Code] {
				seen[rs.Code] = true
				counts[key{string(rs.Code), a}]++
			}
		}
	}
	for k, n := range counts {
		out.Counts = append(out.Counts, DelayCount{Reason: k.reason, Assessment: k.assess, Orders: n})
	}
	sort.Slice(out.Counts, func(i, j int) bool {
		if out.Counts[i].Orders != out.Counts[j].Orders {
			return out.Counts[i].Orders > out.Counts[j].Orders
		}
		if out.Counts[i].Reason != out.Counts[j].Reason {
			return out.Counts[i].Reason < out.Counts[j].Reason
		}
		return out.Counts[i].Assessment < out.Counts[j].Assessment
	})
	return out, nil
}
