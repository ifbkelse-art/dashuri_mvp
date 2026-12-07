package hosts

import (
	"net/http"
	"regexp"
	"strconv"
	"time"

	"dashuri/backend/internal/modules/economy"
	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/clock"
)

// Deps are the ports this module needs. Add repository and provider
// interfaces here as the module is implemented; wire them in internal/app.
type Deps struct {
	// UnverifiedCallLimit: calls a host may take before they must be
	// verified. 0 means no limit.
	UnverifiedCallLimit int
	Rules               economy.Rules
	KYC                 KYCProvider
	Repo                Repository // nil without a database → 503
	Clock               clock.Clock
	// Evidence is the private verification-evidence bucket; nil or
	// unconfigured: evidence uploads and admin access return 503.
	Evidence EvidenceStore
	// EvidenceRetention is how long private evidence is kept after a final
	// decision (approved, rejected, revoked). Default 90 days.
	EvidenceRetention time.Duration
	// OrphanEvidenceRetention removes uploads never submitted. Default 48 h.
	OrphanEvidenceRetention time.Duration
	// ApprovalRequired (HOST_APPROVAL_REQUIRED): a moderator must approve a
	// host before they can go online. Off since 7 Dec 2026 (founder): any
	// adult who accepts the host agreement can host; impersonation is
	// handled by the Verified Host badge (face video + live photo).
	ApprovalRequired bool
	// Arrival configures arrival photos (ARRIVAL_PHOTOS_ENABLED; off by default).
	Arrival ArrivalConfig
}

// PageRequest is a parsed cursor page request.
type PageRequest struct {
	Cursor string
	Limit  int
}

// Page is the list envelope {items, next_cursor}.
type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor,omitempty"`
}

func parsePage(r *http.Request) (PageRequest, error) {
	p := PageRequest{Cursor: r.URL.Query().Get("cursor"), Limit: 20}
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
