package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/modules/chat"
	"dashuri/backend/internal/modules/moderation"
	"dashuri/backend/internal/modules/textfilter"
	"dashuri/backend/internal/wiring"
)

// termsTTL bounds how stale another instance's dictionary can be after an
// admin edit (the instance that made the edit refreshes at once).
const termsTTL = 60 * time.Second

// termScreen is the chat dictionary: compiled from moderation.blocked_terms,
// cached per process, refreshed in the background of the first check after
// the TTL. A failed refresh keeps the last good list (fails "open" only for
// the very first load, which is logged as an error).
type termScreen struct {
	load func(ctx context.Context) ([]textfilter.Term, error)

	mu      sync.Mutex
	m       *textfilter.Matcher
	loaded  time.Time
	loading bool
}

var (
	screenOnce   sync.Once
	sharedScreen *termScreen
)

// textScreen returns the process-wide dictionary screen (nil without a DB).
func textScreen(env wiring.Env) *termScreen {
	if env.Pool == nil {
		return nil
	}
	screenOnce.Do(func() {
		repo := postgres.StrikesRepo{Pool: env.Pool, Tx: env.Tx}
		sharedScreen = &termScreen{load: repo.EnabledTerms}
	})
	return sharedScreen
}

func (t *termScreen) matcher() *textfilter.Matcher {
	t.mu.Lock()
	m, stale, first := t.m, time.Since(t.loaded) > termsTTL, t.m == nil
	if stale && !t.loading {
		t.loading = true
		t.mu.Unlock()
		if first {
			t.refresh() // the first message waits for the list
		} else {
			go t.refresh()
		}
		t.mu.Lock()
		m = t.m
	}
	t.mu.Unlock()
	return m
}

func (t *termScreen) refresh() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	terms, err := t.load(ctx)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.loading = false
	if err != nil {
		slog.Error("moderation dictionary load failed; keeping the previous list", "err", err)
		if t.m == nil {
			t.loaded = time.Now().Add(-termsTTL + 5*time.Second) // retry soon
		}
		return
	}
	t.m, t.loaded = textfilter.NewMatcher(terms), time.Now()
}

// invalidate forces a reload on the next check (admin edited the list).
func (t *termScreen) invalidate() {
	t.mu.Lock()
	t.loaded = time.Time{}
	t.mu.Unlock()
	t.refresh()
}

func (t *termScreen) Check(body string) (string, bool) {
	h, ok := t.matcher().Check(body)
	return h.Category, ok
}

func (t *termScreen) CheckSplit(prev []string, body string) (string, bool) {
	h, ok := t.matcher().CheckSplit(prev, body)
	return h.Category, ok
}

var _ chat.TextScreen = (*termScreen)(nil)

// chatViolationRecorder records a refused chat message as a moderation
// incident (strike policy). It never stores the message text.
func chatViolationRecorder(env wiring.Env) func(ctx context.Context, v chat.TextViolation) {
	mod := BuildModeration(env)
	return func(ctx context.Context, v chat.TextViolation) {
		relType, relID := "conversation", v.ConversationID
		details := map[string]any{"split": v.Split}
		if v.CallID != nil {
			details["call_id"] = *v.CallID
		}
		if _, err := mod.RecordIncident(ctx, moderation.Incident{
			UserID: v.SenderID, Source: v.Source, Category: v.Category, RelatedType: relType, RelatedID: relID,
			DedupeKey: v.DedupeKey, Provider: "dictionary", Details: details, Enforcement: "message_rejected",
		}); err != nil {
			// The message is still refused; the missing strike is logged.
			slog.ErrorContext(ctx, "chat violation not recorded", "err", err)
		}
	}
}
