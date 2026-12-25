package opscopilot

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"tomatolive/internal/application/readmodel"
)

// compose writes the answer from facts of tools that actually ran. A value
// that was not measured is listed in Unknowns and never stated. Advisory
// recommendations say so and never claim a measured cause.
func compose(a *Answer, b *bundle, intent string, claims []string) {
	ov := b.ov
	at := ov.AsOf
	fact := func(name string, v any, src string, obs *time.Time) {
		if obs == nil {
			obs = &at
		}
		a.Facts = append(a.Facts, Fact{Name: name, Value: v, Source: src, ObservedAt: obs})
	}
	unknown := func(s string) { a.Unknowns = append(a.Unknowns, s) }
	advise := func(s string) { a.Recommendations = append(a.Recommendations, "Advisory: "+s) }
	var parts []string
	secs := func(p *float64) string {
		if p == nil {
			return ""
		}
		return fmt.Sprintf("%.0f s", *p)
	}

	o, d, r, j := ov.Orders, ov.Dispatch, ov.Riders, ov.Jobs
	if b.done[ToolDispatch] {
		fact("ready_unassigned", o.ReadyUnassigned, ToolDispatch, nil)
		fact("ready_with_pending_offer", o.ReadyWithPendingOffer, ToolDispatch, nil)
		fact("awaiting_acceptance", o.AwaitingAcceptance, ToolDispatch, nil)
		fact("unpaid_placed", o.UnpaidPlaced, ToolDispatch, nil)
		fact("assignments_in_window", d.AssignmentsInWindow, ToolDispatch, nil)
		if o.OldestReadyUnassignedS != nil {
			fact("oldest_ready_unassigned_seconds", *o.OldestReadyUnassignedS, ToolDispatch, nil)
		}
		if d.ReadyToAssignP95S != nil {
			fact("ready_to_assignment_p95_seconds", *d.ReadyToAssignP95S, ToolDispatch, nil)
		} else {
			unknown("READY-to-assignment latency: no assignments in the window")
		}
	}
	if b.done[ToolSupply] {
		fact("riders_total", r.Total, ToolSupply, nil)
		fact("slots_free", r.SlotsFree, ToolSupply, nil)
		fact("slots_total", r.SlotsTotal, ToolSupply, nil)
		if r.PresenceMeasured {
			fact("presence_online", r.Presence["ONLINE"], ToolSupply, nil)
			fact("presence_offline", r.Presence["OFFLINE"], ToolSupply, nil)
			fact("presence_unknown", r.Presence["UNKNOWN"], ToolSupply, nil)
			fact("dispatchable_riders", r.Dispatchable, ToolSupply, nil)
		} else {
			unknown("rider presence: Redis could not be read, so online/offline/unknown counts are not measured")
		}
		if r.PresenceTruncated {
			unknown("rider presence covers only the first riders sampled (truncated)")
		}
	}
	if b.done[ToolQueue] {
		fact("jobs_due_now", j.DueNow, ToolQueue, nil)
		fact("jobs_running", j.Running, ToolQueue, nil)
		fact("jobs_retrying", j.Retrying, ToolQueue, nil)
		fact("jobs_dead_total", j.Dead, ToolQueue, nil)
		if j.OldestDueLagS != nil {
			fact("oldest_due_lag_seconds", *j.OldestDueLagS, ToolQueue, nil)
		}
		ps := b.promSnap(context.Background())
		if !ps.Configured {
			unknown("worker-side Prometheus series: private Prometheus is not configured")
		} else if !ps.Reachable {
			unknown("worker-side Prometheus series: Prometheus was not reachable")
		}
	}
	if b.done[ToolDelay] {
		fact("active_past_promise", o.ActivePastPromise, ToolDelay, nil)
		fact("delivered_late_in_window", o.DeliveredLateInWindow, ToolDelay, nil)
		if ov.Delay != nil {
			obs := ov.Delay.AsOf
			for _, c := range ov.Delay.Counts {
				fact("delay_reason:"+c.Reason, c.Orders, ToolDelay, &obs)
			}
		} else {
			unknown("delay classification: not available in this request")
		}
	}
	var hot []zone
	if b.done[ToolSurge] {
		h := b.heat
		switch {
		case h == nil && b.heatE:
			unknown("surge zones: the heatmap could not be read")
		case h == nil || !h.Enabled:
			unknown("surge zones: surge aggregation is not enabled")
		default:
			fact("surge_fresh", h.Fresh, ToolSurge, h.AsOf)
			hot = topZones(h.Zones)
			for _, z := range hot {
				if z.ZeroSupply || z.Level > 0 {
					fact("surge_zone:"+z.Cell, fmt.Sprintf("demand %d, free slots %d, level %d", z.Demand, z.FreeSlots, z.Level), ToolSurge, h.AsOf)
				}
			}
			if !h.Fresh {
				unknown("surge zones: the snapshot is stale")
			}
		}
	}
	if b.done[ToolSystem] {
		ps := b.promSnap(context.Background())
		fact("prometheus_configured", ps.Configured, ToolSystem, nil)
		if pr := b.proc; pr != nil {
			fact("api_http_5xx_since_start", pr.HTTPByClass["5xx"], ToolSystem, &pr.ReadAt)
		}
	}

	scope := "all cohorts"
	if ov.Cohort != nil {
		scope = "cohort " + ov.Cohort.String()
	}
	parts = append(parts, fmt.Sprintf("Window %s, %s, as of %s.", ov.Window, scope, at.Format(time.RFC3339)))
	switch intent {
	case IntentDispatchHealth:
		parts = append(parts, fmt.Sprintf("%d orders are READY without a rider (%d with a pending offer); %d paid orders await restaurant acceptance; %d assignments were confirmed in the window.",
			o.ReadyUnassigned, o.ReadyWithPendingOffer, o.AwaitingAcceptance, d.AssignmentsInWindow))
		if d.ReadyToAssignP95S != nil {
			parts = append(parts, "READY-to-assignment p95 is "+secs(d.ReadyToAssignP95S)+".")
		}
		parts = append(parts, fmt.Sprintf("%d of %d capacity slots are free.", r.SlotsFree, r.SlotsTotal))
		parts = append(parts, fmt.Sprintf("The job queue has %d due, %d retrying and %d dead jobs.", j.DueNow, j.Retrying, j.Dead))
	case IntentOrdersWaiting:
		parts = append(parts, fmt.Sprintf("%d orders are READY without a rider (%d already have a pending offer); %d paid orders await restaurant acceptance; %d placed orders are unpaid.",
			o.ReadyUnassigned, o.ReadyWithPendingOffer, o.AwaitingAcceptance, o.UnpaidPlaced))
		if o.OldestReadyUnassignedS != nil {
			parts = append(parts, "The oldest READY order has waited "+secs(o.OldestReadyUnassignedS)+".")
		}
		if r.PresenceMeasured {
			parts = append(parts, fmt.Sprintf("%d riders are dispatchable now; %d capacity slots are free.", r.Dispatchable, r.SlotsFree))
		}
		parts = append(parts, delaySentence(ov))
	case IntentRiderShortage:
		if r.PresenceMeasured {
			parts = append(parts, fmt.Sprintf("%d riders are dispatchable (%d online, %d offline, %d unknown) and %d of %d slots are free, while %d READY orders have no rider.",
				r.Dispatchable, r.Presence["ONLINE"], r.Presence["OFFLINE"], r.Presence["UNKNOWN"], r.SlotsFree, r.SlotsTotal, o.ReadyUnassigned))
		} else {
			parts = append(parts, fmt.Sprintf("Rider presence is not measured right now; %d of %d slots are free and %d READY orders have no rider.", r.SlotsFree, r.SlotsTotal, o.ReadyUnassigned))
		}
		if n := zeroSupply(hot); n > 0 {
			parts = append(parts, fmt.Sprintf("%d surge zones record demand with zero free slots.", n))
		}
	case IntentDelayed:
		parts = append(parts, fmt.Sprintf("%d active orders are past their promised time; %d of %d deliveries in the window were late.", o.ActivePastPromise, o.DeliveredLateInWindow, o.DeliveredInWindow))
		parts = append(parts, delaySentence(ov))
	case IntentQueueHealth:
		parts = append(parts, fmt.Sprintf("The durable job queue has %d due now, %d running, %d retrying and %d dead jobs.", j.DueNow, j.Running, j.Retrying, j.Dead))
		if j.OldestDueLagS != nil {
			parts = append(parts, "The oldest due job is "+secs(j.OldestDueLagS)+" late.")
		}
	case IntentRiderPresence:
		if r.PresenceMeasured {
			parts = append(parts, fmt.Sprintf("Of %d riders sampled, %d are ONLINE, %d OFFLINE (explicitly offline or past the offline grace) and %d UNKNOWN (no presence record in Redis; this is not the same as offline). %d are dispatchable.",
				r.Presence["ONLINE"]+r.Presence["OFFLINE"]+r.Presence["UNKNOWN"], r.Presence["ONLINE"], r.Presence["OFFLINE"], r.Presence["UNKNOWN"], r.Dispatchable))
		} else {
			parts = append(parts, "Rider presence could not be read from Redis, so ONLINE, OFFLINE and UNKNOWN counts are not measured.")
		}
	case IntentSurge:
		if b.heat != nil && b.heat.Enabled {
			parts = append(parts, fmt.Sprintf("The surge heatmap lists %d zones; %d have a raised level and %d record demand with zero free slots.", len(b.heat.Zones), raised(hot), zeroSupply(hot)))
		} else {
			parts = append(parts, "Surge aggregation is not enabled, so there are no surge regions to report.")
		}
	default:
		parts = append(parts, "I can summarize dispatch health, waiting orders, rider supply and presence, delays, the job queue and surge zones from recorded data.")
		parts = append(parts, fmt.Sprintf("%d orders are READY without a rider.", o.ReadyUnassigned))
	}
	for _, c := range claims {
		switch c {
		case ClaimCause:
			parts = append(parts, "Your question states a cause; the recorded data shows the counts above but does not establish a cause.")
		case ClaimOutage:
			parts = append(parts, "Your question states that a component is down; the data above does not confirm an outage (check the health endpoints).")
		}
	}
	a.Claims = append(a.Claims, claims...)

	// Advisory recommendations, only from measured facts.
	if b.done[ToolSupply] && b.done[ToolDispatch] && r.PresenceMeasured && o.ReadyUnassigned > 0 && r.Dispatchable == 0 {
		advise(fmt.Sprintf("%d READY orders wait and no rider is dispatchable; bringing riders online in the affected cohort may help. This is a suggestion, not a measured cause.", o.ReadyUnassigned))
	}
	if b.done[ToolSupply] && r.PresenceMeasured && r.Presence["UNKNOWN"] > 0 {
		advise(fmt.Sprintf("%d riders have UNKNOWN presence; they are not revoked automatically. Ask them to reopen the app if they should be working.", r.Presence["UNKNOWN"]))
	}
	if b.done[ToolQueue] && j.Dead > 0 {
		advise(fmt.Sprintf("%d jobs are dead-lettered; review the worker logs for their job types.", j.Dead))
	}
	if b.done[ToolQueue] && j.OldestDueLagS != nil && *j.OldestDueLagS > 30 {
		advise("Due jobs are lagging by more than 30 s; check that the worker process is running and healthy.")
	}
	if n := zeroSupply(hot); n > 0 {
		advise(fmt.Sprintf("%d zones show demand with no free slots; consider rebalancing riders toward them.", n))
	}
	a.Answer = strings.Join(nonEmpty(parts), " ")
}

// delaySentence names the most frequent recorded delay reasons (classifier
// output, not a cause analysis).
func delaySentence(ov *readmodel.Overview) string {
	if ov.Delay == nil || len(ov.Delay.Counts) == 0 {
		return "No recorded delay classification is available."
	}
	c := append([]readmodel.DelayCount{}, ov.Delay.Counts...)
	sort.SliceStable(c, func(i, j int) bool { return c[i].Orders > c[j].Orders })
	if len(c) > 3 {
		c = c[:3]
	}
	var xs []string
	for _, v := range c {
		xs = append(xs, fmt.Sprintf("%s (%d)", v.Reason, v.Orders))
	}
	return "Most frequent recorded delay classifications: " + strings.Join(xs, ", ") + "."
}

func zeroSupply(z []zone) int {
	n := 0
	for _, v := range z {
		if v.ZeroSupply {
			n++
		}
	}
	return n
}

func raised(z []zone) int {
	n := 0
	for _, v := range z {
		if v.Level > 0 {
			n++
		}
	}
	return n
}

func nonEmpty(in []string) []string {
	out := []string{}
	for _, s := range in {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}
