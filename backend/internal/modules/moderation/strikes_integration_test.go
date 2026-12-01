//go:build integration

package moderation_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/modules/chat"
	"dashuri/backend/internal/modules/moderation"
	"dashuri/backend/internal/modules/textfilter"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/platform/db"
	"dashuri/backend/internal/testsupport/callstest"
	"dashuri/backend/internal/testsupport/identitytest"
	"dashuri/backend/internal/testsupport/pgtest"
)

func strikeService(api *pgxpool.Pool, calls moderation.CallEnder) *moderation.Service {
	tx := db.TxManager{Pool: api}
	return moderation.NewService(moderation.Deps{Enabled: true, Calls: calls,
		Repo:    postgres.ModerationRepo{Pool: api, Tx: tx},
		Strikes: postgres.StrikesRepo{Pool: api, Tx: tx}})
}

func incident(user, key string) moderation.Incident {
	return moderation.Incident{UserID: user, Source: moderation.SourceChat, Category: "abuse", DedupeKey: key,
		Provider: "dictionary", Enforcement: "message_rejected"}
}

func status(t *testing.T, api *pgxpool.Pool, user string) string {
	t.Helper()
	var s string
	if err := api.QueryRow(context.Background(), `select status from identity.accounts where id = $1`, user).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFiveStrikesSuspendOnceAndDuplicatesNeverCount(t *testing.T) {
	api, admin := pgtest.Pools(t)
	ctx := context.Background()
	svc := strikeService(api, callstest.Calls(api, &callstest.Video{}))
	host := callstest.Host(t, admin, 1000) // a host, so going offline is checked too
	_, _ = admin.Exec(ctx, `update hosting.hosts set is_available = true, last_heartbeat_at = now() where user_id = $1`, host)

	for i := 1; i <= 4; i++ {
		out, err := svc.RecordIncident(ctx, incident(host, fmt.Sprintf("k-%s-%d", host, i)))
		if err != nil || !out.Recorded || !out.Strike || out.ActiveStrikes != i || out.Suspended {
			t.Fatalf("strike %d: %+v %v", i, out, err)
		}
		if s := status(t, api, host); s != "active" {
			t.Fatalf("suspended early at %d: %s", i, s)
		}
	}
	// The same incident again (retry): no new event, no strike.
	dup, err := svc.RecordIncident(ctx, incident(host, fmt.Sprintf("k-%s-%d", host, 4)))
	if err != nil || dup.Recorded || dup.ActiveStrikes != 4 {
		t.Fatalf("duplicate: %+v %v", dup, err)
	}
	fifth, err := svc.RecordIncident(ctx, incident(host, fmt.Sprintf("k-%s-5", host)))
	if err != nil || !fifth.Suspended || fifth.ActiveStrikes != 5 || fifth.Threshold != 5 {
		t.Fatalf("fifth: %+v %v", fifth, err)
	}
	if s := status(t, api, host); s != "suspended" {
		t.Fatalf("status %s", s)
	}
	var enforcement int
	var available bool
	_ = api.QueryRow(ctx, `select count(*) from safety.enforcement_actions where user_id = $1 and action = 'suspend'`, host).Scan(&enforcement)
	_ = api.QueryRow(ctx, `select is_available from hosting.hosts where user_id = $1`, host).Scan(&available)
	if enforcement != 1 || available {
		t.Fatalf("enforcement %d, host still available %v", enforcement, available)
	}
	var audits int
	_ = admin.QueryRow(ctx, `select count(*) from audit.events where target = $1 and action = 'moderation.auto_suspended'`, host).Scan(&audits)
	if audits != 1 {
		t.Fatalf("auto-suspension audits %d", audits)
	}
	// A sixth strike counts but does not suspend twice.
	sixth, _ := svc.RecordIncident(ctx, incident(host, fmt.Sprintf("k-%s-6", host)))
	_ = api.QueryRow(ctx, `select count(*) from safety.enforcement_actions where user_id = $1 and action = 'suspend'`, host).Scan(&enforcement)
	if sixth.Suspended || sixth.ActiveStrikes != 6 || enforcement != 1 {
		t.Fatalf("sixth: %+v enforcement %d", sixth, enforcement)
	}
	// The event row is immutable except for reversal.
	if _, err := api.Exec(ctx, `update moderation.events set category = 'x' where user_id = $1`, host); err == nil {
		t.Fatal("event category changed")
	}
	if _, err := api.Exec(ctx, `delete from moderation.events where user_id = $1`, host); err == nil {
		t.Fatal("event deleted")
	}
}

func TestConcurrentIncidentsCountExactlyOnce(t *testing.T) {
	api, admin := pgtest.Pools(t)
	ctx := context.Background()
	svc := strikeService(api, nil)
	adminUser := pgtest.NewUser(t, admin, true, "customer", "admin")
	if _, err := svc.UpdatePolicy(ctx, callstest.Principal(adminUser, auth.RoleAdmin),
		moderation.StrikePolicy{SuspendThreshold: 100, ChatStrikes: true, PhotoStrikes: true, VideoStrikes: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = svc.UpdatePolicy(ctx, callstest.Principal(adminUser, auth.RoleAdmin),
			moderation.StrikePolicy{SuspendThreshold: 5, ChatStrikes: true, PhotoStrikes: true, VideoStrikes: true})
	})
	user := pgtest.NewUser(t, admin, true)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func(i int) { // 20 different incidents
			defer wg.Done()
			if _, err := svc.RecordIncident(ctx, incident(user, fmt.Sprintf("c-%s-%d", user, i))); err != nil {
				t.Error(err)
			}
		}(i)
		go func() { // the same incident 20 times
			defer wg.Done()
			if _, err := svc.RecordIncident(ctx, incident(user, "same-"+user)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var active, events int
	_ = api.QueryRow(ctx, `select active_strikes from moderation.user_strikes where user_id = $1`, user).Scan(&active)
	_ = api.QueryRow(ctx, `select count(*) from moderation.events where user_id = $1`, user).Scan(&events)
	if active != 21 || events != 21 {
		t.Fatalf("active %d events %d, want 21/21", active, events)
	}
}

func TestReversalAndUnsuspendAreAuthorizedAndAudited(t *testing.T) {
	api, admin := pgtest.Pools(t)
	ctx := context.Background()
	svc := strikeService(api, nil)
	user := pgtest.NewUser(t, admin, true)
	mod := pgtest.NewUser(t, admin, true, "customer", "moderator")
	adm := pgtest.NewUser(t, admin, true, "customer", "admin")
	var last moderation.IncidentOutcome
	for i := 0; i < 5; i++ {
		last, _ = svc.RecordIncident(ctx, incident(user, fmt.Sprintf("r-%s-%d", user, i)))
	}
	if !last.Suspended {
		t.Fatalf("not suspended: %+v", last)
	}
	// Reverse one strike: 4 active; the suspension stays until an admin lifts it.
	if _, err := svc.ReverseEvent(ctx, callstest.Principal(user), last.EventID, "my own"); callstest.Rule(err) != "self_review" {
		t.Fatalf("self reversal: %v", err)
	}
	ev, err := svc.ReverseEvent(ctx, callstest.Principal(mod, auth.RoleModerator), last.EventID, "false positive")
	if err != nil || ev.ReversedAt == nil || ev.ReversalReason == nil {
		t.Fatalf("reverse: %+v %v", ev, err)
	}
	if _, err := svc.ReverseEvent(ctx, callstest.Principal(adm, auth.RoleAdmin), last.EventID, "again"); callstest.Rule(err) != "already_reversed" {
		t.Fatalf("double reversal: %v", err)
	}
	sum, events, err := svc.UserStrikes(ctx, user)
	if err != nil || sum.ActiveStrikes != 4 || sum.AccountStatus != "suspended" || len(events) != 5 || sum.SuspensionReason == nil {
		t.Fatalf("summary %+v events %d %v", sum, len(events), err)
	}
	if _, err := svc.Unsuspend(ctx, callstest.Principal(adm, auth.RoleAdmin), user, "x"); callstest.Rule(err) != "validation_failed" {
		t.Fatalf("short reason: %v", err)
	}
	got, err := svc.Unsuspend(ctx, callstest.Principal(adm, auth.RoleAdmin), user, "reviewed: false positives")
	if err != nil || got.AccountStatus != "active" || got.SuspendedAt != nil {
		t.Fatalf("unsuspend %+v %v", got, err)
	}
	if _, err := svc.Unsuspend(ctx, callstest.Principal(adm, auth.RoleAdmin), user, "again please"); callstest.Rule(err) != "not_suspended" {
		t.Fatalf("second unsuspend: %v", err)
	}
	var audits int
	_ = admin.QueryRow(ctx, `select count(*) from audit.events where action in ('moderation.event_reversed','moderation.unsuspended') and (target = $1 or target = $2)`,
		last.EventID, user).Scan(&audits)
	if audits != 2 {
		t.Fatalf("audits %d", audits)
	}
	// The next qualifying strike (5 active again) suspends again.
	again, _ := svc.RecordIncident(ctx, incident(user, "r-after-"+user))
	if !again.Suspended || status(t, api, user) != "suspended" {
		t.Fatalf("re-suspension: %+v", again)
	}
}

// screen adapts a textfilter.Matcher to chat.TextScreen.
type screen struct{ m *textfilter.Matcher }

func (s screen) Check(b string) (string, bool) { h, ok := s.m.Check(b); return h.Category, ok }
func (s screen) CheckSplit(p []string, b string) (string, bool) {
	h, ok := s.m.CheckSplit(p, b)
	return h.Category, ok
}

func TestChatProhibitedTermsRejectedRecordedAndCountedOnce(t *testing.T) {
	api, admin := pgtest.Pools(t)
	ctx := context.Background()
	mod := strikeService(api, nil)
	repo := postgres.ChatRepo{Pool: api}
	m := textfilter.NewMatcher([]textfilter.Term{{Text: "fuck", Match: "strong", Category: "abuse"}, {Text: "send nudes", Match: "phrase", Category: "solicitation"}})
	var delivered int
	s := chat.NewService(chat.Deps{Repo: repo, Screen: screen{m}, RecentBodies: repo.RecentBodies,
		Push: func(context.Context, string, string) { delivered++ },
		OnViolation: func(ctx context.Context, v chat.TextViolation) {
			if _, err := mod.RecordIncident(ctx, moderation.Incident{UserID: v.SenderID, Source: v.Source, Category: v.Category,
				RelatedType: "conversation", RelatedID: v.ConversationID, DedupeKey: v.DedupeKey, Provider: "dictionary",
				Details: map[string]any{"split": v.Split}, Enforcement: "message_rejected"}); err != nil {
				t.Error(err)
			}
		}})
	a, b := pgtest.NewUser(t, admin, true), pgtest.NewUser(t, admin, true)
	pa := identitytest.Principal(a)
	conv, err := s.StartConversation(ctx, pa, chat.StartConversationRequest{PeerUserId: b})
	if err != nil {
		t.Fatal(err)
	}
	count := func() (msgs, events int) {
		_ = api.QueryRow(ctx, `select count(*) from chat.messages where conversation_id = $1`, conv.Id).Scan(&msgs)
		_ = api.QueryRow(ctx, `select count(*) from moderation.events where user_id = $1`, a).Scan(&events)
		return
	}
	// Obfuscated term: refused with the neutral reason, nothing stored or pushed.
	_, err = s.SendMessage(ctx, pa, conv.Id, chat.SendMessageRequest{Body: "F.U.C.K you"})
	if callstest.Rule(err) != "message_rejected" || fmt.Sprint(err) == "" {
		t.Fatalf("not rejected: %v", err)
	}
	if msgs, events := count(); msgs != 0 || events != 1 || delivered != 0 {
		t.Fatalf("after rejection: msgs %d events %d pushes %d", msgs, events, delivered)
	}
	// The same client message retried: still one incident.
	cid := pgtest.UUID()
	for i := 0; i < 3; i++ {
		_, _ = s.SendMessage(ctx, pa, conv.Id, chat.SendMessageRequest{Body: "pls send   nuuudes", ClientMessageId: &cid})
	}
	if _, events := count(); events != 2 {
		t.Fatalf("retries counted: events %d", events)
	}
	// Ordinary messages pass; a word split across two messages is caught.
	for _, body := range []string{"hello there", "fu"} {
		if _, err := s.SendMessage(ctx, pa, conv.Id, chat.SendMessageRequest{Body: body}); err != nil {
			t.Fatalf("%q: %v", body, err)
		}
	}
	if _, err := s.SendMessage(ctx, pa, conv.Id, chat.SendMessageRequest{Body: "ck off"}); callstest.Rule(err) != "message_rejected" {
		t.Fatalf("split not caught: %v", err)
	}
	var splitEvents int
	_ = api.QueryRow(ctx, `select count(*) from moderation.events where user_id = $1 and (details->>'split')::boolean`, a).Scan(&splitEvents)
	if msgs, events := count(); msgs != 2 || events != 3 || splitEvents != 1 {
		t.Fatalf("after split: msgs %d events %d split %d", msgs, events, splitEvents)
	}
	// No message text in the incident record.
	var details string
	_ = api.QueryRow(ctx, `select string_agg(details::text, ' ') from moderation.events where user_id = $1`, a).Scan(&details)
	for _, bad := range []string{"fuck", "nudes", "ck off"} {
		if containsFold(details, bad) {
			t.Fatalf("event details leak message text: %s", details)
		}
	}
	// Contact details keep their own reason and give no strike.
	if _, err := s.SendMessage(ctx, pa, conv.Id, chat.SendMessageRequest{Body: "call me 9876543210"}); callstest.Rule(err) != "message_rejected" {
		t.Fatalf("contact: %v", err)
	}
	if _, events := count(); events != 3 {
		t.Fatalf("contact details gave a strike: %d", events)
	}
}

func containsFold(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if equalFold(s[i:i+len(sub)], sub) {
				return true
			}
		}
		return false
	})()
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		ca, cb := a[i], b[i]
		if 'A' <= ca && ca <= 'Z' {
			ca += 32
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 32
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func TestVideoViolationEndsCallOnceWithOneStrikeAndOneSettlement(t *testing.T) {
	api, admin := pgtest.Pools(t)
	ctx := context.Background()
	video := &callstest.Video{}
	callSvc := callstest.Calls(api, video)
	tx := db.TxManager{Pool: api}
	svc := moderation.NewService(moderation.Deps{Enabled: true, Calls: callSvc,
		Repo:       postgres.ModerationRepo{Pool: api, Tx: tx},
		Strikes:    postgres.StrikesRepo{Pool: api, Tx: tx},
		Classifier: fakeClassifier{moderation.NudityScore{Vendor: "stream", SexualDisplay: 0.97}}})
	host := callstest.Host(t, admin, 1000)
	cust := pgtest.NewUser(t, admin, true)
	callstest.Fund(t, api, cust, 100000)
	// Live for 60 s before the detection (inside the 180 s window).
	callID := activeCall(t, callSvc, cust, host, time.Now().UTC().Add(-60*time.Second))

	// The host's own camera frame is flagged: the host is the violator.
	if _, err := svc.SubmitFrame(ctx, callstest.Principal(host), callID, moderation.ModerationFrameRequest{ImageBase64: frame, CapturedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	got, _ := callSvc.GetCall(ctx, callstest.Principal(cust), callID)
	if got.Phase != "ended" || got.EndReason == nil || *got.EndReason != "moderation_violation" {
		t.Fatalf("call %+v", got)
	}
	ended := 0
	for _, id := range video.Ended {
		if id == callID {
			ended++
		}
	}
	if ended == 0 {
		t.Fatal("provider call not ended for both users")
	}
	// A second detection (e.g. the other participant's in-flight frame) and a
	// repeated end are no-ops: one strike, one settlement.
	_ = callSvc.EndCallForViolation(ctx, callID)
	_, _ = svc.RecordIncident(ctx, moderation.Incident{UserID: host, Source: moderation.SourceVideoCall, Category: "explicit",
		DedupeKey: "video:" + callID + ":" + host, Provider: "stream"})
	var strikes, settlements int
	var provider string
	var conf float64
	_ = api.QueryRow(ctx, `select count(*), max(provider), max(confidence)::float8 from moderation.events
		where related_id = $1 and user_id = $2 and source = 'video_call' and strike`, callID, host).Scan(&strikes, &provider, &conf)
	_ = api.QueryRow(ctx, `select count(*) from ledger.entries where idempotency_key like '%' || $1 || '%'`, callID).Scan(&settlements)
	if strikes != 1 || provider != "stream" || conf < 0.9 {
		t.Fatalf("strikes %d provider %s conf %.2f", strikes, provider, conf)
	}
	if settlements > 1 {
		t.Fatalf("ledger entries for the call: %d", settlements)
	}
	var billed int64
	_ = api.QueryRow(ctx, `select coalesce(billed_seconds, 0) from calls.calls where id = $1`, callID).Scan(&billed)
	if billed > 75 {
		t.Fatalf("billed %d s for ~60 s connected", billed)
	}
	// The customer was not the violator: no strike for them.
	var custStrikes int
	_ = api.QueryRow(ctx, `select count(*) from moderation.events where user_id = $1`, cust).Scan(&custStrikes)
	if custStrikes != 0 {
		t.Fatalf("customer got %d events", custStrikes)
	}

	// After the 180 s window a frame is refused (the window is the server's).
	late := activeCall(t, callSvc, cust, host, time.Now().UTC().Add(-200*time.Second))
	if _, err := svc.SubmitFrame(ctx, callstest.Principal(cust), late, moderation.ModerationFrameRequest{ImageBase64: frame, CapturedAt: time.Now()}); callstest.Rule(err) != "moderation_window_closed" {
		t.Fatalf("late frame: %v", err)
	}
}
