package chat

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"dashuri/backend/internal/platform/apperr"
)

// Deps are the ports this module needs. Repo is nil without a database.
type Deps struct {
	Repo     Repository
	Realtime Publisher     // optional
	Photos   PhotoSigner   // optional
	Push     MessagePusher // optional
	// MessageContext stores in-call metadata (context, call_id,
	// client_message_id). Needs migration 20261123000200; config
	// CHAT_MESSAGE_CONTEXT_ENABLED, default off.
	MessageContext bool
	// Screen is the deterministic prohibited-term check (moderation
	// dictionary, docs/safety/MODERATION.md). nil: not screened.
	Screen TextScreen
	// RecentBodies returns the sender's latest message bodies in the
	// conversation since a time, oldest first (split-word check). Optional.
	RecentBodies func(ctx context.Context, conversationID, senderID string, since time.Time, limit int) ([]string, error)
	// OnViolation records a rejected message as a moderation incident
	// (strike policy). Called before the rejection is returned.
	OnViolation func(ctx context.Context, v TextViolation)
	// Now is the clock for the split window (tests); default time.Now.
	Now func() time.Time
}

// TextScreen checks message text against the server-side dictionary. The
// dictionary never leaves the server.
type TextScreen interface {
	Check(body string) (category string, hit bool)
	CheckSplit(prev []string, body string) (category string, hit bool)
}

// TextViolation is a rejected message, for the strike system. It never
// carries the message text.
type TextViolation struct {
	SenderID       string
	ConversationID string
	CallID         *string
	Source         string // chat | in_call_chat
	Category       string
	Split          bool // matched only across the sender's recent messages
	DedupeKey      string
}

// SplitWindow and SplitMessages bound the across-messages check.
const (
	SplitWindow   = 2 * time.Minute
	SplitMessages = 4
)

// PageRequest is a parsed cursor page request.
type PageRequest struct {
	Cursor string
	Limit  int
	// CallID selects one call's session chat (messages only).
	CallID *string
}

// Page is the list envelope {items, next_cursor}.
type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor,omitempty"`
}

func parsePage(r *http.Request) (PageRequest, error) {
	p := PageRequest{Cursor: r.URL.Query().Get("cursor"), Limit: 20}
	if v := r.URL.Query().Get("call_id"); v != "" {
		p.CallID = &v
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			return p, apperr.Validation(map[string]string{"limit": "must_be_1_to_100"})
		}
		p.Limit = n
	}
	return p, nil
}

func validationError(errs map[string]string) error { return apperr.Validation(errs) }

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func isUUID(s string) bool { return uuidRE.MatchString(s) }
