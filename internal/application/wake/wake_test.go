package wake

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/presence"
)

// fakeStore records the single outcome the service chose for an event.
type fakeStore struct {
	rider     Rider
	riderErr  error
	cands     []uuid.UUID
	scheduled bool
	outcome   string // "finish:<state>:<reason>", "retry:<reason>", "schedule"
	final     bool
}

func (f *fakeStore) Lease(context.Context, int, time.Duration) ([]Event, error) { return nil, nil }
func (f *fakeStore) Rider(context.Context, uuid.UUID) (Rider, error)            { return f.rider, f.riderErr }
func (f *fakeStore) Candidates(context.Context, uuid.UUID, *uuid.UUID, geo.Point, float64, int) ([]uuid.UUID, error) {
	return f.cands, nil
}
func (f *fakeStore) Schedule(_ context.Context, _ Event, _ []uuid.UUID, _ time.Duration, final bool) (ScheduleResult, error) {
	f.outcome, f.final = "schedule", final
	return ScheduleResult{Scheduled: true}, nil
}
func (f *fakeStore) Finish(_ context.Context, _ Event, state, reason string, _ error) error {
	f.outcome = "finish:" + state + ":" + reason
	return nil
}
func (f *fakeStore) Retry(_ context.Context, _ Event, _ time.Duration, reason string, _ error) error {
	f.outcome = "retry:" + reason
	return nil
}

type fakeLocator struct {
	s   presence.Sample
	now int64
	err error
}

func (l fakeLocator) Samples(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error) {
	if l.err != nil {
		return nil, 0, l.err
	}
	return map[uuid.UUID]presence.Sample{ids[0]: l.s}, l.now, nil
}

// TestWakeDecisionTable: missing presence evidence (Redis UNKNOWN) is never
// treated as offline: the wake is retried, and only past the cap is it left
// to the polling backstop. Known offline / stale fixes, full or ineligible
// riders end the hint. Errors retry, then DEAD. A wake never reassigns or
// releases anything; it only schedules an existing job.
func TestWakeDecisionTable(t *testing.T) {
	const now = int64(10_000_000)
	fresh := presence.Sample{Known: true, HeartbeatMS: now - 1000, GoodMS: now - 1000, RealPing: true}
	offline := presence.Sample{Known: true, HeartbeatMS: now - presence.OfflineAfter.Milliseconds(), GoodMS: now - 70_000}
	stale := presence.Sample{Known: true, HeartbeatMS: now - 1000, GoodMS: now - presence.DispatchFreshness.Milliseconds()}
	free := Rider{Exists: true, Eligible: true, FreeSlots: 1}
	job := []uuid.UUID{uuid.New()}
	cases := []struct {
		name     string
		rider    Rider
		riderErr error
		loc      fakeLocator
		cands    []uuid.UUID
		attempts int
		want     string
		wantErr  bool
	}{
		{"unknown presence retries", free, nil, fakeLocator{s: presence.Sample{}, now: now}, job, 1, "retry:RIDER_UNKNOWN", false},
		{"unknown presence at cap is obsolete", free, nil, fakeLocator{s: presence.Sample{}, now: now}, job, 25, "finish:OBSOLETE:RIDER_NOT_DISPATCHABLE_" + string(presence.ReasonUnknown), false},
		{"known offline is obsolete", free, nil, fakeLocator{s: offline, now: now}, job, 1, "finish:OBSOLETE:RIDER_NOT_DISPATCHABLE_" + string(presence.ReasonOffline), false},
		{"stale fix is obsolete", free, nil, fakeLocator{s: stale, now: now}, job, 1, "finish:OBSOLETE:RIDER_NOT_DISPATCHABLE_" + string(presence.ReasonStalePosition), false},
		{"rider full", Rider{Exists: true, Eligible: true}, nil, fakeLocator{s: fresh, now: now}, job, 1, "finish:OBSOLETE:RIDER_FULL", false},
		{"rider ineligible", Rider{Exists: true, FreeSlots: 1}, nil, fakeLocator{s: fresh, now: now}, job, 1, "finish:OBSOLETE:RIDER_INELIGIBLE", false},
		{"no candidate", free, nil, fakeLocator{s: fresh, now: now}, nil, 1, "finish:NO_ELIGIBLE_WORK:NO_WAITING_ORDER_IN_RADIUS", false},
		{"candidate scheduled", free, nil, fakeLocator{s: fresh, now: now}, job, 1, "schedule", false},
		{"redis error retries", free, nil, fakeLocator{err: errors.New("redis down")}, job, 1, "retry:ERROR", true},
		{"redis error at cap is dead", free, nil, fakeLocator{err: errors.New("redis down")}, job, 25, "finish:DEAD:ERROR_RETRY_CAP", true},
		{"db error retries", Rider{}, errors.New("db down"), fakeLocator{s: fresh, now: now}, job, 3, "retry:ERROR", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := &fakeStore{rider: c.rider, riderErr: c.riderErr, cands: c.cands}
			svc := &Service{Store: st, Locator: c.loc}
			err := svc.Process(context.Background(), Event{ID: uuid.New(), RiderID: uuid.New(), Attempts: c.attempts})
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if st.outcome != c.want {
				t.Fatalf("outcome = %q, want %q", st.outcome, c.want)
			}
		})
	}
}

func TestRetryDelayCappedAtPollingBound(t *testing.T) {
	want := []time.Duration{100, 200, 400, 800, 1600, 2000, 2000}
	for i, w := range want {
		if got := RetryDelay(i + 1); got != w*time.Millisecond {
			t.Fatalf("attempt %d: %v, want %v", i+1, got, w*time.Millisecond)
		}
	}
	if RetryDelay(100) != 2*time.Second {
		t.Fatal("must stay capped at 2 s")
	}
}
