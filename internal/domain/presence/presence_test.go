package presence

import (
	"testing"
	"time"
)

const now = int64(1_000_000_000)

func ms(d time.Duration) int64 { return d.Milliseconds() }

func TestClassifyBoundaries(t *testing.T) {
	cases := []struct {
		name string
		s    Sample
		want State
	}{
		{"missing is unknown", Sample{}, Unknown},
		{"known without heartbeat is unknown", Sample{Known: true}, Unknown},
		{"fresh", Sample{Known: true, HeartbeatMS: now - ms(time.Second)}, Online},
		{"59.999s online", Sample{Known: true, HeartbeatMS: now - ms(60*time.Second) + 1}, Online},
		{"exactly 60s offline", Sample{Known: true, HeartbeatMS: now - ms(60*time.Second)}, Offline},
		{"old offline", Sample{Known: true, HeartbeatMS: now - ms(time.Hour)}, Offline},
	}
	for _, c := range cases {
		if got := Classify(c.s, now); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

func TestDispatchableSeparatesHeartbeatFromGoodPosition(t *testing.T) {
	// Heartbeats keep arriving (poor fixes) but the last good fix is old:
	// online, yet not eligible for a new assignment.
	s := Sample{Known: true, HeartbeatMS: now - 1000, GoodMS: now - ms(55*time.Second)}
	if Classify(s, now) != Online {
		t.Fatal("poor-fix rider must stay online")
	}
	if ok, r := Dispatchable(s, now); ok || r != ReasonStalePosition {
		t.Fatalf("stale good fix must not be dispatchable: %v %s", ok, r)
	}
	s.GoodMS = now - ms(55*time.Second) + 1
	if ok, _ := Dispatchable(s, now); !ok {
		t.Fatal("good fix just under the 55s margin is dispatchable")
	}
	if ok, r := Dispatchable(Sample{Known: true, HeartbeatMS: now}, now); ok || r != ReasonStalePosition {
		t.Fatalf("no good fix ever: %v %s", ok, r)
	}
	if ok, r := Dispatchable(Sample{}, now); ok || r != ReasonUnknown {
		t.Fatalf("unknown: %v %s", ok, r)
	}
	if ok, r := Dispatchable(Sample{Known: true, HeartbeatMS: now - ms(61*time.Second), GoodMS: now - ms(61*time.Second)}, now); ok || r != ReasonOffline {
		t.Fatalf("offline: %v %s", ok, r)
	}
}

func TestKnownOfflineNeverFromMissingData(t *testing.T) {
	if _, ok := KnownOfflineFor(Sample{}, now); ok {
		t.Fatal("missing data must never count as known offline")
	}
	d, ok := KnownOfflineFor(Sample{Known: true, HeartbeatMS: now - ms(700*time.Second)}, now)
	if !ok || d != 700*time.Second {
		t.Fatalf("got %v %v", d, ok)
	}
	if _, ok := KnownOfflineFor(Sample{Known: true, HeartbeatMS: now - 10}, now); ok {
		t.Fatal("online rider is not offline")
	}
}
