//go:build live

// Live GroqCloud check of the operations copilot (owner-authorized, synthetic
// data only). It runs the real opscopilot.Service and the real production
// GroqCloud adapter in-process over a SYNTHETIC admin overview (no database,
// no real orders, riders or customers). One question = exactly two provider
// requests (D49). The key is read from GROQ_API_KEY and never printed.
//
//	GROQ_API_KEY=... go run -tags live ./artifacts/ai/reliability/tools/opslive "<question>"
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/opscopilot"
	"tomatolive/internal/application/readmodel"
	groqx "tomatolive/internal/infrastructure/groq"
)

type synthetic struct{}

func f(v float64) *float64 { return &v }

func (synthetic) AdminOverview(_ context.Context, _ auth.Principal, q readmodel.OverviewQuery) (readmodel.Overview, error) {
	now := time.Now().UTC()
	return readmodel.Overview{
		AsOf: now, Window: q.Window, Cohort: q.Cohort,
		Orders:   readmodel.OrderCounts{ReadyUnassigned: 7, ReadyWithPendingOffer: 2, AwaitingAcceptance: 3, UnpaidPlaced: 1, OldestReadyUnassignedS: f(412), ActivePastPromise: 4, DeliveredInWindow: 20, DeliveredLateInWindow: 5},
		Dispatch: readmodel.DispatchCounts{AssignmentsInWindow: 18, ReadyToAssignP95S: f(95)},
		Riders:   readmodel.RiderCounts{Total: 10, SlotsTotal: 20, SlotsFree: 0, Presence: map[string]int{"ONLINE": 2, "OFFLINE": 5, "UNKNOWN": 3}, Dispatchable: 0, PresenceMeasured: true},
		Jobs:     readmodel.JobCounts{DueNow: 12, Running: 1, Retrying: 4, Dead: 2, OldestDueLagS: f(61)},
		Delay:    &readmodel.DelayView{AsOf: now, Counts: []readmodel.DelayCount{{Reason: "NO_ELIGIBLE_RIDER", Orders: 5}, {Reason: "KITCHEN_BEHIND", Orders: 2}}},
		Features: map[string]any{"eval_mode": false},
	}, nil
}

func main() {
	key := os.Getenv("GROQ_API_KEY")
	if key == "" || len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: GROQ_API_KEY=... opslive <question> [model]")
		os.Exit(2)
	}
	model := groqx.DefaultModel
	if len(os.Args) > 2 {
		model = os.Args[2]
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil)) // usage line: counts only
	p := groqx.New(groqx.Config{APIKey: key, Model: model, Timeout: groqx.DefaultTimeout, Log: log})
	svc := &opscopilot.Service{Overview: synthetic{}, Provider: p, Timeout: groqx.DefaultTimeout, Log: log}
	admin := auth.Principal{ID: uuid.New(), Role: auth.RoleAdmin}
	start := time.Now()
	a, err := svc.Ask(context.Background(), admin, opscopilot.Request{Question: os.Args[1], Window: "1h"})
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	out := map[string]any{"question": os.Args[1], "client_ms": time.Since(start).Milliseconds(), "answer": a}
	b, _ := json.MarshalIndent(out, "", " ")
	fmt.Println(string(b))
}
