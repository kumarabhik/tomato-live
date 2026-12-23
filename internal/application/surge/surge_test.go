package surge

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/presence"
	dom "tomatolive/internal/domain/surge"
)

type emptyStore struct{}

func (emptyStore) SurgeDemand(context.Context, int) ([]dom.DemandOrder, error) { return nil, nil }
func (emptyStore) SurgeSupply(context.Context, int) ([]SupplyRow, error)       { return nil, nil }

type noPresence struct{}

func (noPresence) Samples(context.Context, []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error) {
	return map[uuid.UUID]presence.Sample{}, time.Now().UnixMilli(), nil
}

// lockedSnapshots never grants the tick (another worker holds it), or fails.
type lockedSnapshots struct {
	err   error
	saves atomic.Int32
}

func (l *lockedSnapshots) Load(context.Context) (Snapshot, bool, error) {
	return Snapshot{}, false, nil
}
func (l *lockedSnapshots) Save(context.Context, Snapshot, time.Duration) error {
	l.saves.Add(1)
	return nil
}
func (l *lockedSnapshots) TryTick(context.Context, time.Duration) (bool, error) { return false, l.err }

func runOnce(t *testing.T, snaps *lockedSnapshots) (skips, errs int32) {
	t.Helper()
	var sk, er atomic.Int32
	s := &Service{Store: emptyStore{}, Presence: noPresence{}, Snapshots: snaps, Params: dom.DefaultParams(),
		Interval: time.Hour, OnSkip: func() { sk.Add(1) }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx, func(error) { er.Add(1) })
	}()
	// Run ticks immediately once, then waits for the (hour-long) ticker.
	deadline := time.Now().Add(2 * time.Second)
	for sk.Load()+er.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	return sk.Load(), er.Load()
}

func TestRunReportsTickHeldByAnotherWorker(t *testing.T) {
	snaps := &lockedSnapshots{}
	skips, errs := runOnce(t, snaps)
	if skips != 1 || errs != 0 || snaps.saves.Load() != 0 {
		t.Fatalf("skips=%d errs=%d saves=%d, want 1/0/0", skips, errs, snaps.saves.Load())
	}
}

func TestRunReportsTickErrorNotSkip(t *testing.T) {
	snaps := &lockedSnapshots{err: errors.New("redis down")}
	skips, errs := runOnce(t, snaps)
	if skips != 0 || errs != 1 {
		t.Fatalf("skips=%d errs=%d, want 0/1", skips, errs)
	}
}
