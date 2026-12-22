// Package presence classifies rider liveness and dispatch suitability from
// the latest ephemeral sample (design §6.1, D12, I12). It is pure: callers
// supply the sample and the Redis server clock reading.
//
// Two timestamps are kept apart (Traccar-inspired, ADR D29):
//   - heartbeat: the last accepted ping (any quality). Drives ONLINE/OFFLINE.
//   - good position: the last accepted ping whose fix is trustworthy. Drives
//     whether the rider may receive a NEW assignment.
//
// A stationary rider sending identical valid coordinates refreshes both; a
// rider sending only poor fixes stays ONLINE but is not dispatchable once its
// last good fix ages out. Missing data is UNKNOWN, never OFFLINE.
package presence

import "time"

// State is the logical presence state.
type State string

const (
	Online  State = "ONLINE"
	Offline State = "OFFLINE"
	Unknown State = "UNKNOWN"
)

// Contract timings (design §1, §6.1). These are not deployment knobs.
const (
	// OfflineAfter: a known sample this old or older means OFFLINE.
	OfflineAfter = 60 * time.Second
	// DispatchFreshness is the conservative near-cutoff margin for selecting
	// a rider for a new reservation (<55s), because Redis and PostgreSQL
	// cannot prove simultaneous freshness.
	DispatchFreshness = 55 * time.Second
)

// Sample is the latest stored evidence for one rider.
type Sample struct {
	Known       bool  // false when Redis has no record (flush, eviction, never pinged)
	HeartbeatMS int64 // Redis server ms of the last accepted ping
	GoodMS      int64 // Redis server ms of the last trustworthy position; 0 = none
	Lat, Lng    float64
	RealPing    bool   // false for evaluator seed samples
	Scope       string // location scope the rider pinged into
}

// Classify returns the logical state at nowMS (Redis TIME).
func Classify(s Sample, nowMS int64) State {
	if !s.Known || s.HeartbeatMS <= 0 {
		return Unknown
	}
	if nowMS-s.HeartbeatMS >= OfflineAfter.Milliseconds() {
		return Offline
	}
	return Online
}

// Reason explains why a rider is not dispatchable.
type Reason string

const (
	ReasonNone          Reason = ""
	ReasonUnknown       Reason = "UNKNOWN"
	ReasonOffline       Reason = "OFFLINE"
	ReasonStalePosition Reason = "STALE_POSITION"
)

// Dispatchable reports whether a rider may be selected for a new offer:
// ONLINE and holding a trustworthy fix younger than DispatchFreshness.
func Dispatchable(s Sample, nowMS int64) (bool, Reason) {
	switch Classify(s, nowMS) {
	case Unknown:
		return false, ReasonUnknown
	case Offline:
		return false, ReasonOffline
	}
	if s.GoodMS <= 0 || nowMS-s.GoodMS >= DispatchFreshness.Milliseconds() {
		return false, ReasonStalePosition
	}
	return true, ReasonNone
}

// KnownOfflineFor reports how long a rider has been known offline. It is
// false for UNKNOWN (missing evidence never proves offline, D12/D13).
func KnownOfflineFor(s Sample, nowMS int64) (time.Duration, bool) {
	if Classify(s, nowMS) != Offline {
		return 0, false
	}
	return time.Duration(nowMS-s.HeartbeatMS) * time.Millisecond, true
}
