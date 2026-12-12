package discovery

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound: no such approved host visible to the viewer.
var ErrNotFound = errors.New("discovery: not found")

// HostRow is one host as read for discovery.
type HostRow struct {
	UserID        string
	DisplayName   string
	Bio           *string
	Languages     []string
	PhotoPath     *string  // first approved photo
	PhotoPaths    []string // all approved photos in order (Host only)
	City          *City
	RatePerMinute int64
	KYCApproved   bool
	Verified      bool       // ACTIVE Verified Host (hosting.hosts.verification_status = verified)
	DOB           *time.Time // date of birth from the 18+ check (self-declared, or KYC)
	Gender        *string    // man | woman | non_binary; nil when unset or "prefer not to say"
	LifetimeXP    int64
	Online        bool // is_available with a heartbeat in the last 90 s
	Busy          bool // in a live call
	// Current approved arrival photo of the open online session (2026-11-26).
	ArrivalPhotoPath  *string
	ArrivalCapturedAt *time.Time
	ArrivalPhotoID    *string
}

// ListQuery filters and positions a host listing.
type ListQuery struct {
	ViewerID string
	Language string
	CityID   string
	Sort     string
	// Verification filters: "" (all), "verified", "non_verified".
	Verification string
	// VerifiedBoost is added to a verified host's XP for the recommended
	// sort (ranking signal; never excludes anyone).
	VerifiedBoost int64
	After         *Cursor
	Limit         int // the repository returns up to Limit rows
}

// Repository reads hosting.hosts with profiles, blocks and calls.
type Repository interface {
	// ListHosts returns approved, active hosts that are online or busy,
	// excluding the viewer and blocks either way, ordered by SortKeys.
	ListHosts(ctx context.Context, q ListQuery) ([]HostRow, error)
	// Host returns one approved host (also offline); ErrNotFound when
	// missing, not approved, inactive or blocked either way.
	Host(ctx context.Context, viewerID, hostID string) (HostRow, error)
	// OnlineCount counts the hosts ListHosts would return without filters.
	OnlineCount(ctx context.Context, viewerID string) (int, error)

	// IsFavourite: the viewer has saved this host.
	IsFavourite(ctx context.Context, viewerID, hostID string) (bool, error)
	// SaveFavourite saves the host (or updates notify). ErrTooManyFavourites
	// when the viewer already has MaxFavourites others.
	SaveFavourite(ctx context.Context, viewerID, hostID string, notify bool) error
	// RemoveFavourite is a no-op when the host is not saved.
	RemoveFavourite(ctx context.Context, viewerID, hostID string) error
	// Favourites returns the viewer's saved hosts that are still visible to
	// them (approved, active, not blocked either way), online first.
	Favourites(ctx context.Context, viewerID string) ([]FavouriteRow, error)
	// ClaimFavouriteAlerts marks up to limit due alerts as sent and returns
	// them: the host started an online session in the last AlertWindow,
	// after the favourite was saved, and this customer was not alerted
	// about this host in the last AlertGap.
	ClaimFavouriteAlerts(ctx context.Context, limit int) ([]FavouriteAlert, error)
}

// FavouriteRow is a saved host with its alert setting.
type FavouriteRow struct {
	Host   HostRow
	Notify bool
}

// FavouriteAlert is one "a host you saved is online" push to send.
type FavouriteAlert struct {
	CustomerID string
	HostID     string
}

// ErrTooManyFavourites: the viewer reached MaxFavourites.
var ErrTooManyFavourites = errors.New("discovery: too many favourites")

const (
	// MaxFavourites is how many hosts one customer can save.
	MaxFavourites = 100
	// AlertWindow: only sessions that started this recently alert.
	AlertWindow = 10 * time.Minute
	// AlertGap: at most one alert per host per customer in this time.
	AlertGap = 6 * time.Hour
)

// PhotoSigner signs read URLs for the private profile-photos bucket.
type PhotoSigner interface {
	SignRead(ctx context.Context, paths []string, ttl time.Duration) map[string]string
}
