package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"dashuri/backend/internal/modules/discovery"
)

// DiscoveryRepo implements discovery.Repository (reads hosting, identity,
// safety.blocks, calls and ledger.user_xp).
type DiscoveryRepo struct {
	Pool *pgxpool.Pool
	// ArrivalPhotos reads the current approved arrival photo of an open
	// online session (migration 20261126000100).
	ArrivalPhotos bool
	// UnverifiedCallLimit hides hosts who are not verified once they have
	// taken that many calls. 0 means no limit.
	UnverifiedCallLimit int
}

// within is the discovery condition for the unverified call limit.
func (r DiscoveryRepo) within() string {
	if r.UnverifiedCallLimit <= 0 {
		return ``
	}
	return fmt.Sprintf(` and (h.verification_status = 'verified' or %s < %d)`, connectedCallsSQL("h.user_id"), r.UnverifiedCallLimit)
}

var _ discovery.Repository = DiscoveryRepo{}

// idHostCandidates selects approved hosts of active accounts with a profile,
// excluding blocks either way with the viewer ($1). where adds filters.
func idHostCandidates(where string, arrival bool) string {
	arrivalCols := `null::text as arrival_path, null::timestamptz as arrival_at, null::text as arrival_id`
	if arrival {
		// Only an APPROVED photo of the host's OPEN session; never a photo
		// from an earlier session.
		arrivalCols = `ap.storage_path as arrival_path, ap.captured_at as arrival_at, ap.id::text as arrival_id`
	}
	return fmt.Sprintf(`
	select h.user_id, p.display_name, p.bio, p.languages,
	       (select ph.storage_path from identity.profile_photos ph
	         where ph.user_id = h.user_id and ph.status = 'approved'
	         order by ph.position, ph.created_at limit 1) as photo,
	       c.id as city_id, c.name as city_name, c.state as city_state,
	       h.rate_per_minute, h.kyc_state = 'approved' as kyc, h.verification_status = 'verified' as verified,
	       a.date_of_birth as dob,
	       case when p.gender in ('man','woman','non_binary') then p.gender end as gender,
	       %s as xp,
	       (h.is_available and h.last_heartbeat_at > now() - make_interval(secs => %d)) as online,
	       %s as busy,
	       `+arrivalCols+`
	  from hosting.hosts h
	  join identity.accounts a on a.id = h.user_id
	  join identity.profiles p on p.user_id = h.user_id
	  left join identity.cities c on c.id = p.city_id
	  `+arrivalJoin(arrival)+`
	 where h.state = 'approved' and a.status = 'active'
	   and not %s
	   %s`,
		idLifetimeXP("h.user_id"), discovery.HeartbeatWindowSeconds, idInLiveCall("h.user_id"),
		idBlockedEither("$1::uuid", "h.user_id"), where)
}

func arrivalJoin(arrival bool) string {
	if !arrival {
		return ``
	}
	return `left join lateral (
	    select ap.id, ap.storage_path, ap.captured_at from hosting.arrival_photos ap
	      join hosting.online_sessions os on os.id = ap.session_id and os.ended_at is null
	     where ap.host_id = h.user_id and ap.status = 'approved' and h.is_available
	     order by ap.captured_at desc limit 1) ap on true`
}

const idHostColumns = `user_id, display_name, bio, languages, photo, city_id, city_name, city_state, rate_per_minute, kyc, verified, dob, gender, xp, online, busy, arrival_path, arrival_at, arrival_id`

func idScanHost(row pgx.Row) (discovery.HostRow, error) {
	var h discovery.HostRow
	var cityID, cityName, cityState *string
	err := row.Scan(&h.UserID, &h.DisplayName, &h.Bio, &h.Languages, &h.PhotoPath, &cityID, &cityName, &cityState,
		&h.RatePerMinute, &h.KYCApproved, &h.Verified, &h.DOB, &h.Gender, &h.LifetimeXP, &h.Online, &h.Busy,
		&h.ArrivalPhotoPath, &h.ArrivalCapturedAt, &h.ArrivalPhotoID)
	if cityID != nil {
		h.City = &discovery.City{Id: *cityID, Name: idDeref(cityName), State: idDeref(cityState)}
	}
	return h, err
}

// idSortKeySQL mirrors discovery.SortKeys. Only whitelisted expressions.
func idSortKeySQL(sort string) (string, string) {
	switch sort {
	case discovery.SortRateLow:
		return "rate_per_minute", "0::bigint"
	case discovery.SortRateHigh:
		return "-rate_per_minute", "0::bigint"
	default:
		// $9 is the Verified Host ranking boost (XP-equivalent).
		return "case when busy then 1::bigint else 0::bigint end", "-(xp + case when verified then $9::bigint else 0::bigint end)"
	}
}

func (r DiscoveryRepo) ListHosts(ctx context.Context, q discovery.ListQuery) ([]discovery.HostRow, error) {
	k1, k2 := idSortKeySQL(q.Sort)
	sql := fmt.Sprintf(`
	with cand as (%s), keyed as (
	  select *, %s as k1, %s as k2 from cand where online or busy
	)
	select %s from keyed
	 where (not $4::boolean or (k1, k2, user_id) > ($5::bigint, $6::bigint, $7::uuid))
	 order by k1, k2, user_id
	 limit $8`,
		idHostCandidates(`and h.user_id <> $1::uuid
	   and ($2::text = '' or $2::text = any(p.languages))
	   and ($3::text = '' or p.city_id = $3::text)
	   and ($10::text = '' or ($10::text = 'verified') = (h.verification_status = 'verified'))
	   and $9::bigint >= 0`+r.within(), r.ArrivalPhotos), k1, k2, idHostColumns)
	var after bool
	var a1, a2 int64
	afterID := "00000000-0000-0000-0000-000000000000"
	if q.After != nil {
		after, a1, a2, afterID = true, q.After.K1, q.After.K2, q.After.ID
	}
	rows, err := r.Pool.Query(ctx, sql, q.ViewerID, q.Language, q.CityID, after, a1, a2, afterID, q.Limit, q.VerifiedBoost, q.Verification)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []discovery.HostRow
	for rows.Next() {
		h, err := idScanHost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (r DiscoveryRepo) Host(ctx context.Context, viewerID, hostID string) (discovery.HostRow, error) {
	h, err := idScanHost(r.Pool.QueryRow(ctx, `select `+idHostColumns+` from (`+idHostCandidates(`and h.user_id = $2::uuid`+r.within(), r.ArrivalPhotos)+`) x`, viewerID, hostID))
	if errors.Is(err, pgx.ErrNoRows) {
		return h, discovery.ErrNotFound
	}
	if err != nil {
		return h, err
	}
	err = r.Pool.QueryRow(ctx, `
		select coalesce(array_agg(storage_path order by position, created_at), '{}')
		  from identity.profile_photos where user_id = $1 and status = 'approved'`, hostID).Scan(&h.PhotoPaths)
	return h, err
}

func (r DiscoveryRepo) OnlineCount(ctx context.Context, viewerID string) (int, error) {
	var n int
	err := r.Pool.QueryRow(ctx, `select count(*) from (`+idHostCandidates(`and h.user_id <> $1::uuid`+r.within(), false)+`) x where online or busy`, viewerID).Scan(&n)
	return n, err
}

func (r DiscoveryRepo) IsFavourite(ctx context.Context, viewerID, hostID string) (bool, error) {
	var ok bool
	err := r.Pool.QueryRow(ctx, `select exists (select 1 from hosting.favourites
		where customer_id = $1 and host_id = $2)`, viewerID, hostID).Scan(&ok)
	return ok, err
}

// SaveFavourite locks the viewer's account row so the cap holds under
// concurrent saves.
func (r DiscoveryRepo) SaveFavourite(ctx context.Context, viewerID, hostID string, notify bool) error {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `select 1 from identity.accounts where id = $1 for update`, viewerID); err != nil {
		return err
	}
	var others int
	if err := tx.QueryRow(ctx, `select count(*) from hosting.favourites where customer_id = $1 and host_id <> $2`,
		viewerID, hostID).Scan(&others); err != nil {
		return err
	}
	if others >= discovery.MaxFavourites {
		return discovery.ErrTooManyFavourites
	}
	if _, err := tx.Exec(ctx, `insert into hosting.favourites (customer_id, host_id, notify) values ($1, $2, $3)
		on conflict (customer_id, host_id) do update set notify = excluded.notify`, viewerID, hostID, notify); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r DiscoveryRepo) RemoveFavourite(ctx context.Context, viewerID, hostID string) error {
	_, err := r.Pool.Exec(ctx, `delete from hosting.favourites where customer_id = $1 and host_id = $2`, viewerID, hostID)
	return err
}

func (r DiscoveryRepo) Favourites(ctx context.Context, viewerID string) ([]discovery.FavouriteRow, error) {
	rows, err := r.Pool.Query(ctx, `
	select `+idHostColumns+`, f.notify from (`+idHostCandidates(`and h.user_id <> $1::uuid`, r.ArrivalPhotos)+`) x
	  join hosting.favourites f on f.customer_id = $1::uuid and f.host_id = x.user_id
	 order by (x.online and not x.busy) desc, x.busy desc, f.created_at desc
	 limit $2`, viewerID, discovery.MaxFavourites)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []discovery.FavouriteRow
	for rows.Next() {
		var f discovery.FavouriteRow
		var cityID, cityName, cityState *string
		h := &f.Host
		if err := rows.Scan(&h.UserID, &h.DisplayName, &h.Bio, &h.Languages, &h.PhotoPath, &cityID, &cityName, &cityState,
			&h.RatePerMinute, &h.KYCApproved, &h.Verified, &h.DOB, &h.Gender, &h.LifetimeXP, &h.Online, &h.Busy,
			&h.ArrivalPhotoPath, &h.ArrivalCapturedAt, &h.ArrivalPhotoID, &f.Notify); err != nil {
			return nil, err
		}
		if cityID != nil {
			h.City = &discovery.City{Id: *cityID, Name: idDeref(cityName), State: idDeref(cityState)}
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ClaimFavouriteAlerts: see discovery.Repository. One statement, so two
// overlapping runs never send the same alert twice (skip locked).
func (r DiscoveryRepo) ClaimFavouriteAlerts(ctx context.Context, limit int) ([]discovery.FavouriteAlert, error) {
	rows, err := r.Pool.Query(ctx, `
	with due as (
	  select f.customer_id, f.host_id from hosting.favourites f
	    join hosting.online_sessions os on os.host_id = f.host_id and os.ended_at is null
	    join hosting.hosts h on h.user_id = f.host_id and h.state = 'approved' and h.is_available
	    join identity.accounts ha on ha.id = f.host_id and ha.status = 'active'
	    join identity.accounts ca on ca.id = f.customer_id and ca.status = 'active'
	   where f.notify
	     and os.started_at > now() - make_interval(secs => $1)
	     and f.created_at < os.started_at
	     and (f.last_notified_at is null or f.last_notified_at < now() - make_interval(secs => $2))
	     and not `+idBlockedEither("f.customer_id", "f.host_id")+`
	   order by os.started_at
	   limit $3
	   for update of f skip locked)
	update hosting.favourites f set last_notified_at = now()
	  from due where f.customer_id = due.customer_id and f.host_id = due.host_id
	returning f.customer_id::text, f.host_id::text`,
		discovery.AlertWindow.Seconds(), discovery.AlertGap.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []discovery.FavouriteAlert
	for rows.Next() {
		var a discovery.FavouriteAlert
		if err := rows.Scan(&a.CustomerID, &a.HostID); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
