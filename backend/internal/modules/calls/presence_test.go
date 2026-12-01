package calls

import (
	"testing"
	"time"
)

// Production QA, 2 Dec 2026: with the host's Wi-Fi off, Stream noticed the
// host had gone only ~50 s later and the customer was billed for a frozen
// screen. App check-ins now bound that to PresenceTimeout.

func billed(es []MediaEvent, end int) int64 {
	return BillableSeconds(Timeline(es, "a", "b"), at(end), 10*time.Second)
}

func TestPresenceLostStopsBillingBeforeTheProviderNotices(t *testing.T) {
	es := []MediaEvent{
		ev("a", EventJoined, 0), ev("b", EventJoined, 0),
		ev("b", EventVideoPublished, 0),
		// Host's Wi-Fi goes off at 20 s: last check-in 20 s, lost at 35 s.
		{UserID: "b", Kind: EventPresenceLost, At: at(35)},
		// Stream only notices at 70 s.
		ev("b", EventLeft, 70),
	}
	if got := billed(es, 100); got != 35 {
		t.Fatalf("billed %d s, want 35 (until presence was lost)", got)
	}
}

func TestPresenceBackResumesBilling(t *testing.T) {
	es := []MediaEvent{
		ev("a", EventJoined, 0), ev("b", EventJoined, 0), ev("b", EventVideoPublished, 0),
		{UserID: "b", Kind: EventPresenceLost, At: at(30)},
		{UserID: "b", Kind: EventPresenceOK, At: at(60)},
	}
	if got := billed(es, 90); got != 60 {
		t.Fatalf("billed %d, want 30 + 30", got)
	}
}

func TestHostCameraOffIsNotBilledButCustomerCameraIs(t *testing.T) {
	es := []MediaEvent{
		ev("a", EventJoined, 0), ev("b", EventJoined, 0),
		ev("a", EventVideoPublished, 0), ev("b", EventVideoPublished, 0),
		// Host app in the background 20–50 s: camera off.
		ev("b", EventVideoUnpublished, 20), ev("b", EventVideoPublished, 50),
		// Customer app in the background 60–90 s: still billed.
		ev("a", EventVideoUnpublished, 60), ev("a", EventVideoPublished, 90),
	}
	if got := billed(es, 100); got != 70 {
		t.Fatalf("billed %d, want 100 - 30 (host off)", got)
	}
}

func TestCustomerPresenceLostStopsBillingToo(t *testing.T) {
	es := []MediaEvent{
		ev("a", EventJoined, 0), ev("b", EventJoined, 0),
		{UserID: "a", Kind: EventPresenceLost, At: at(40)},
	}
	if got := billed(es, 100); got != 40 {
		t.Fatalf("billed %d, want 40", got)
	}
}

func TestNoCheckInsKeepsTheProviderOnlyRule(t *testing.T) {
	// Older app builds never check in: unchanged behaviour.
	es := []MediaEvent{ev("a", EventJoined, 0), ev("b", EventJoined, 0), ev("b", EventLeft, 70)}
	if got := billed(es, 100); got != 70 {
		t.Fatalf("billed %d, want 70", got)
	}
}

func TestHeartbeatEvents(t *testing.T) {
	now := at(100)
	first := HeartbeatEvents("c1", "u1", nil, true, now)
	if len(first) != 1 || first[0].Kind != EventVideoPublished || !first[0].At.Equal(now) {
		t.Fatalf("first check-in: %+v", first)
	}
	// Regular check-in, nothing changed: no events.
	if got := HeartbeatEvents("c1", "u1", &Presence{LastSeenAt: at(95), VideoOn: true}, true, now); len(got) != 0 {
		t.Fatalf("steady: %+v", got)
	}
	// Camera turned off.
	got := HeartbeatEvents("c1", "u1", &Presence{LastSeenAt: at(95), VideoOn: true}, false, now)
	if len(got) != 1 || got[0].Kind != EventVideoUnpublished {
		t.Fatalf("camera off: %+v", got)
	}
	// Back after a 40 s gap: lost at last check-in + timeout, back now.
	got = HeartbeatEvents("c1", "u1", &Presence{LastSeenAt: at(60), VideoOn: true}, true, now)
	if len(got) != 2 || got[0].Kind != EventPresenceLost || !got[0].At.Equal(at(75)) ||
		got[1].Kind != EventPresenceOK || !got[1].At.Equal(now) {
		t.Fatalf("gap: %+v", got)
	}
	// Event ids are unique per kind and moment (deduplicated on retry).
	if got[0].EventID == got[1].EventID {
		t.Fatal("ids collide")
	}
}

func TestStalePresence(t *testing.T) {
	ps := []Presence{
		{UserID: "fresh", LastSeenAt: at(90)},
		{UserID: "gone", LastSeenAt: at(60)},
	}
	got := StalePresence(ps, at(100))
	if len(got) != 1 || got[0].UserID != "gone" || got[0].Kind != EventPresenceLost || !got[0].At.Equal(at(75)) {
		t.Fatalf("%+v", got)
	}
}
