package readmodel

import (
	"time"

	"github.com/google/uuid"
)

// Overview is GET /api/admin/overview: authoritative PostgreSQL aggregates
// for one time window, rider presence from Redis, and the recorded delay
// classification. Every number is measured; a section that could not be
// measured says so instead of reporting zero.
type Overview struct {
	AsOf        time.Time      `json:"as_of"`
	Window      string         `json:"window"`
	WindowStart time.Time      `json:"window_start"`
	Cohort      *uuid.UUID     `json:"cohort_id"`
	Orders      OrderCounts    `json:"orders"`
	Dispatch    DispatchCounts `json:"dispatch"`
	Riders      RiderCounts    `json:"riders"`
	Batching    BatchingCounts `json:"batching"`
	Recovery    RecoveryCounts `json:"recovery"`
	Jobs        JobCounts      `json:"jobs"`
	Delay       *DelayView     `json:"delay"`
	Features    map[string]any `json:"features"`
	Notes       []string       `json:"notes"`
}

// OrderCounts: "active" values are current; *_in_window values count events
// whose timestamp falls inside the window.
type OrderCounts struct {
	ActiveByStatus          map[string]int `json:"active_by_status"`
	UnpaidPlaced            int            `json:"unpaid_placed"`
	AwaitingAcceptance      int            `json:"awaiting_acceptance"` // PLACED and PAID
	OldestAwaitingAccS      *float64       `json:"oldest_awaiting_acceptance_seconds"`
	ReadyUnassigned         int            `json:"ready_unassigned"`
	ReadyWithPendingOffer   int            `json:"ready_with_pending_offer"`
	OldestReadyUnassignedS  *float64       `json:"oldest_ready_unassigned_seconds"`
	ActivePastPromise       int            `json:"active_past_promise"`
	CreatedInWindow         int            `json:"created_in_window"`
	DeliveredInWindow       int            `json:"delivered_in_window"`
	DeliveredLateInWindow   int            `json:"delivered_late_in_window"`
	CancelledInWindow       int            `json:"cancelled_in_window"`
	CancelReasonsInWindow   map[string]int `json:"cancel_reasons_in_window"`
	PaymentByStatusInWindow map[string]int `json:"payment_status_of_created_in_window"`
}

// DispatchCounts: assignments confirmed in the window and their READY-to-
// assignment latency (orders.ready_at to slot_claims.assigned_at).
type DispatchCounts struct {
	AssignmentsInWindow int            `json:"assignments_in_window"`
	ReadyToAssignP50S   *float64       `json:"ready_to_assignment_p50_seconds"`
	ReadyToAssignP90S   *float64       `json:"ready_to_assignment_p90_seconds"`
	ReadyToAssignP95S   *float64       `json:"ready_to_assignment_p95_seconds"`
	ReadyToAssignMaxS   *float64       `json:"ready_to_assignment_max_seconds"`
	OffersInWindow      map[string]int `json:"offers_created_in_window_by_state"`
	OfflineRevokes      int            `json:"offline_revokes_in_window"`
}

// RiderCounts: slot counts are from PostgreSQL (authoritative); presence is
// from Redis at as_of.
type RiderCounts struct {
	Total             int            `json:"total"`
	ServiceEnabled    int            `json:"service_enabled"`
	SlotsTotal        int            `json:"slots_total"`
	SlotsReserved     int            `json:"slots_reserved"`
	SlotsAssigned     int            `json:"slots_assigned"`
	SlotsFree         int            `json:"slots_free"`
	Workload          []WorkloadBin  `json:"workload"`
	Presence          map[string]int `json:"presence"`
	Dispatchable      int            `json:"dispatchable"`
	PresenceMeasured  bool           `json:"presence_measured"`
	PresenceTruncated bool           `json:"presence_truncated"`
}

// WorkloadBin counts riders by number of live claims.
type WorkloadBin struct {
	LiveClaims int `json:"live_claims"`
	Riders     int `json:"riders"`
}

// BatchingCounts are route proposals (FEATURE_BATCHING) recorded in the
// window by engine and outcome. Empty when batching is off.
type BatchingCounts struct {
	Proposals       []ProposalCount `json:"proposals_in_window"`
	EngineFallbacks int             `json:"engine_fallbacks_in_window"` // proposals whose engine answer fell back to the exact planner
	MatrixOSRM      int             `json:"matrix_osrm_in_window"`
	MatrixHeuristic int             `json:"matrix_heuristic_in_window"`
}

// ProposalCount is one (engine, outcome) bucket.
type ProposalCount struct {
	Engine  string `json:"engine"`
	Outcome string `json:"outcome"` // APPLIED, STALE_FIFO, INVALID_FIFO, PENDING (not decided yet)
	Count   int    `json:"count"`
}

// RecoveryCounts are durable recovery events in the window.
type RecoveryCounts struct {
	ReconnectWakes    int            `json:"reconnect_wakes_in_window"`
	WakeEventsByState map[string]int `json:"wake_events_in_window_by_state"`
}

// JobCounts describe the durable job queue now (not windowed).
type JobCounts struct {
	DueNow        int            `json:"due_now"`
	OldestDueLagS *float64       `json:"oldest_due_lag_seconds"`
	Running       int            `json:"running"`
	Retrying      int            `json:"retrying"` // queued with attempts > 0
	Dead          int            `json:"dead_total"`
	DueByType     map[string]int `json:"due_by_type"`
}

// DelayView is the recorded delay classification of active orders (global:
// not filtered by cohort).
type DelayView struct {
	AsOf       time.Time      `json:"as_of"`
	Scope      string         `json:"scope"`
	Classified int            `json:"orders_classified"`
	Failed     int            `json:"orders_failed"`
	Truncated  bool           `json:"truncated"`
	Limit      int            `json:"limit"`
	Counts     []DelayCount   `json:"counts"`
	ByAssess   map[string]int `json:"by_assessment"`
}

// DelayCount mirrors support.DelayCount.
type DelayCount struct {
	Reason     string `json:"reason"`
	Assessment string `json:"assessment"`
	Orders     int    `json:"orders"`
}
