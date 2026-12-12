package postgres

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"dashuri/backend/internal/modules/accounts"
	"dashuri/backend/internal/modules/keyset"
)

// AccountsRepo implements accounts.Repository on identity.*.
type AccountsRepo struct{ Pool *pgxpool.Pool }

var _ accounts.Repository = AccountsRepo{}

func (r AccountsRepo) Account(ctx context.Context, userID string) (accounts.AccountRow, error) {
	var a accounts.AccountRow
	err := r.Pool.QueryRow(ctx, `
		select a.id, a.status, a.age_eligible, a.age_method, a.date_of_birth, a.rules_accepted_version,
		       h.state, p.display_name, p.gender, a.created_at
		  from identity.accounts a
		  left join hosting.hosts h on h.user_id = a.id
		  left join identity.profiles p on p.user_id = a.id
		 where a.id = $1`, userID).
		Scan(&a.UserID, &a.Status, &a.AgeEligible, &a.AgeMethod, &a.DateOfBirth, &a.RulesVersion,
			&a.HostState, &a.DisplayName, &a.Gender, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, accounts.ErrNotFound
	}
	return a, err
}

const idProfileSelect = `
	select p.user_id, p.display_name, p.bio, p.languages, p.gender, c.id, c.name, c.state, h.state,
	       %XP%,
	       array(select ph.storage_path from identity.profile_photos ph
	              where ph.user_id = p.user_id and ph.status = any($2::text[])
	              order by ph.position, ph.created_at)
	  from identity.profiles p
	  join identity.accounts a on a.id = p.user_id
	  left join identity.cities c on c.id = p.city_id
	  left join hosting.hosts h on h.user_id = p.user_id
	 where p.user_id = $1`

func idScanProfile(row pgx.Row) (accounts.ProfileRow, error) {
	var p accounts.ProfileRow
	var cityID, cityName, cityState *string
	err := row.Scan(&p.UserID, &p.DisplayName, &p.Bio, &p.Languages, &p.Gender, &cityID, &cityName, &cityState,
		&p.HostState, &p.LifetimeXP, &p.PhotoPaths)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, accounts.ErrNotFound
	}
	if cityID != nil {
		p.City = &accounts.City{Id: *cityID, Name: idDeref(cityName), State: idDeref(cityState)}
	}
	return p, err
}

func idDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func idProfileSQL(extra string) string {
	q := strings.Replace(idProfileSelect, "%XP%", idLifetimeXP("p.user_id"), 1)
	return q + extra
}

func (r AccountsRepo) OwnProfile(ctx context.Context, userID string) (accounts.ProfileRow, error) {
	return idScanProfile(r.Pool.QueryRow(ctx, idProfileSQL(""), userID, []string{"approved", "pending_review"}))
}

func (r AccountsRepo) PublicProfile(ctx context.Context, viewerID, userID string) (accounts.ProfileRow, error) {
	return idScanProfile(r.Pool.QueryRow(ctx, idProfileSQL(`
	   and a.status in ('active','restricted')
	   and not `+idBlockedEither("$3::uuid", "p.user_id")),
		userID, []string{"approved"}, viewerID))
}

func (r AccountsRepo) UpdateProfile(ctx context.Context, userID string, u accounts.ProfileUpdate) error {
	return idTx(ctx, r.Pool, func(tx pgx.Tx) error {
		if u.SetCity && u.CityID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `select exists (select 1 from identity.cities where id = $1 and active)`, *u.CityID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return accounts.ErrUnknownCity
			}
		}
		var cur struct {
			name      string
			bio       *string
			languages []string
			gender    *string
			city      *string
		}
		err := tx.QueryRow(ctx, `select display_name, bio, languages, gender, city_id from identity.profiles where user_id = $1 for update`, userID).
			Scan(&cur.name, &cur.bio, &cur.languages, &cur.gender, &cur.city)
		exists := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !exists {
			if u.DisplayName == nil {
				return accounts.ErrDisplayNameRequired
			}
			cur.languages = []string{}
		}
		if u.DisplayName != nil {
			cur.name = *u.DisplayName
		}
		if u.SetBio {
			cur.bio = u.Bio
		}
		if u.Languages != nil {
			cur.languages = u.Languages
		}
		if u.Gender != nil {
			if cur.gender != nil && *cur.gender != *u.Gender {
				return accounts.ErrGenderLocked
			}
			cur.gender = u.Gender
		}
		if u.SetCity {
			cur.city = u.CityID
		}
		_, err = tx.Exec(ctx, `
			insert into identity.profiles (user_id, display_name, bio, languages, gender, city_id)
			values ($1, $2, $3, $4, $5, $6)
			on conflict (user_id) do update set display_name = excluded.display_name, bio = excluded.bio,
			   languages = excluded.languages, gender = excluded.gender, city_id = excluded.city_id`,
			userID, cur.name, cur.bio, cur.languages, cur.gender, cur.city)
		return err
	})
}

func (r AccountsRepo) AcceptRules(ctx context.Context, userID, version string) error {
	_, err := r.Pool.Exec(ctx, `update identity.accounts set rules_accepted_version = $2, rules_accepted_at = now() where id = $1`, userID, version)
	return err
}

func (r AccountsRepo) CreatePhoto(ctx context.Context, userID, photoID, path string, max int, pol accounts.SlotPolicy, sign func(string) (string, error)) (string, error) {
	var url string
	err := idTx(ctx, r.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select 1 from identity.accounts where id = $1 for update`, userID); err != nil {
			return err
		}
		if pol.Uploaded != nil {
			// Abandoned tickets: expired and never uploaded. They free their slot.
			uploaded := make([]string, 0, len(pol.Uploaded))
			for p := range pol.Uploaded {
				uploaded = append(uploaded, p)
			}
			if _, err := tx.Exec(ctx, `
				delete from identity.profile_photos
				 where user_id = $1 and status = 'pending_review'
				   and created_at < now() - make_interval(secs => $2)
				   and not (storage_path = any($3::text[]))`, userID, pol.TicketTTL.Seconds(), uploaded); err != nil {
				return err
			}
		}
		var n, nextPos int
		if err := tx.QueryRow(ctx, `
			select count(*) filter (where status in ('pending_review','approved')), coalesce(max(position) + 1, 0)
			  from identity.profile_photos where user_id = $1`, userID).Scan(&n, &nextPos); err != nil {
			return err
		}
		if n >= max {
			return accounts.ErrPhotoLimit
		}
		u, err := sign(path)
		if err != nil {
			return err
		}
		url = u
		_, err = tx.Exec(ctx, `insert into identity.profile_photos (id, user_id, storage_path, status, position) values ($1, $2, $3, 'pending_review', $4)`,
			photoID, userID, path, nextPos)
		return err
	})
	return url, err
}

// DeletePhoto deletes one of the owner's photos, keeping at least one
// approved photo (accounts.ErrLastPhoto). The owner's approved rows are
// locked first, so two deletes at once can't remove the last two together.
func (r AccountsRepo) DeletePhoto(ctx context.Context, userID, photoID string) (string, error) {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `select id from identity.profile_photos where user_id = $1 and status = 'approved' for update`, userID)
	if err != nil {
		return "", err
	}
	approved := 0
	for rows.Next() {
		approved++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	var status, path string
	err = tx.QueryRow(ctx, `select status, storage_path from identity.profile_photos where id = $1 and user_id = $2 for update`, photoID, userID).Scan(&status, &path)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", accounts.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if status == "approved" && approved <= 1 {
		return "", accounts.ErrLastPhoto
	}
	if _, err := tx.Exec(ctx, `delete from identity.profile_photos where id = $1 and user_id = $2`, photoID, userID); err != nil {
		return "", err
	}
	return path, tx.Commit(ctx)
}

func (r AccountsRepo) ListPendingPhotos(ctx context.Context, after *keyset.Cursor, limit int) ([]accounts.PendingPhoto, error) {
	var at *time.Time
	afterID := "00000000-0000-0000-0000-000000000000"
	if after != nil {
		at, afterID = &after.At, after.ID
	}
	rows, err := r.Pool.Query(ctx, `
		select ph.id, ph.user_id, ph.storage_path, ph.created_at
		  from identity.profile_photos ph join identity.accounts a on a.id = ph.user_id
		 where ph.status = 'pending_review' and a.status <> 'deleted'
		   and ($1::timestamptz is null or (ph.created_at, ph.id) > ($1::timestamptz, $2::uuid))
		 order by ph.created_at, ph.id limit $3`, at, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []accounts.PendingPhoto
	for rows.Next() {
		var p accounts.PendingPhoto
		if err := rows.Scan(&p.PhotoID, &p.UserID, &p.Path, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r AccountsRepo) PendingPhoto(ctx context.Context, photoID string) (accounts.PendingPhoto, error) {
	var p accounts.PendingPhoto
	var status string
	err := r.Pool.QueryRow(ctx, `select id, user_id, storage_path, created_at, status from identity.profile_photos where id = $1`, photoID).
		Scan(&p.PhotoID, &p.UserID, &p.Path, &p.CreatedAt, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, accounts.ErrNotFound
	}
	if err == nil && status != "pending_review" {
		return p, accounts.ErrPhotoNotPending
	}
	return p, err
}

func (r AccountsRepo) DecidePhoto(ctx context.Context, moderatorID, photoID string, approve bool, reason *string) error {
	status := "rejected"
	if approve {
		status = "approved"
	}
	return idTx(ctx, r.Pool, func(tx pgx.Tx) error {
		var owner string
		err := tx.QueryRow(ctx, `
			update identity.profile_photos set status = $2
			 where id = $1 and status = 'pending_review' returning user_id`, photoID, status).Scan(&owner)
		if errors.Is(err, pgx.ErrNoRows) {
			var exists bool
			if err := tx.QueryRow(ctx, `select exists (select 1 from identity.profile_photos where id = $1)`, photoID).Scan(&exists); err != nil {
				return err
			}
			if exists {
				return accounts.ErrPhotoNotPending
			}
			return accounts.ErrNotFound
		}
		if err != nil {
			return err
		}
		details := map[string]any{"owner_user_id": owner}
		if reason != nil {
			details["reason"] = *reason
		}
		return idAudit(ctx, tx, moderatorID, "photo."+status, photoID, details)
	})
}

func (r AccountsRepo) Audit(ctx context.Context, actor, action, target string) error {
	return idAudit(ctx, r.Pool, actor, action, target, nil)
}

func (r AccountsRepo) DeclareAge(ctx context.Context, userID string, dob time.Time, eligible bool) error {
	return idTx(ctx, r.Pool, func(tx pgx.Tx) error {
		var locked bool
		if err := tx.QueryRow(ctx, `select date_of_birth is not null or age_method is not null from identity.accounts where id = $1 for update`, userID).Scan(&locked); err != nil {
			return err
		}
		if locked {
			return accounts.ErrDeclarationLocked
		}
		if _, err := tx.Exec(ctx, `
			update identity.accounts
			   set date_of_birth = $2, age_method = 'self_declared', age_eligible = $3,
			       status = case when not $3 and status = 'active' then 'restricted' else status end
			 where id = $1`, userID, dob, eligible); err != nil {
			return err
		}
		if !eligible {
			return idAudit(ctx, tx, userID, "account.restricted_under_18", userID, nil)
		}
		return nil
	})
}

func (r AccountsRepo) Consents(ctx context.Context, userID string) (accounts.ConsentState, error) {
	var c accounts.ConsentState
	err := r.Pool.QueryRow(ctx, `
		select coalesce(c.analytics, false), coalesce(c.marketing, false), coalesce(c.updated_at, a.created_at)
		  from identity.accounts a left join identity.consents c on c.user_id = a.id
		 where a.id = $1`, userID).Scan(&c.Analytics, &c.Marketing, &c.UpdatedAt)
	return c, err
}

func (r AccountsRepo) SetConsents(ctx context.Context, userID string, analytics, marketing bool) (accounts.ConsentState, error) {
	var c accounts.ConsentState
	err := r.Pool.QueryRow(ctx, `
		insert into identity.consents (user_id, analytics, marketing, updated_at) values ($1, $2, $3, now())
		on conflict (user_id) do update set analytics = excluded.analytics, marketing = excluded.marketing, updated_at = now()
		returning analytics, marketing, updated_at`, userID, analytics, marketing).Scan(&c.Analytics, &c.Marketing, &c.UpdatedAt)
	return c, err
}

// idHeldBeans returns Beans held, available or pending payout for a user.
func idHeldBeans(ctx context.Context, q Querier, userID string) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, `
		select coalesce(sum(b.balance), 0)
		  from ledger.accounts la join ledger.balances b on b.account_id = la.id
		 where la.owner_user_id = $1 and la.kind in ('bean_held','bean_available','bean_payout_pending')`, userID).Scan(&n)
	return n, err
}

func (r AccountsRepo) RequestDeletion(ctx context.Context, userID string, scheduledFor time.Time) (accounts.DeletionRequest, error) {
	var d accounts.DeletionRequest
	err := idTx(ctx, r.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select 1 from identity.accounts where id = $1 for update`, userID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			select id, status, scheduled_for from identity.data_requests
			 where user_id = $1 and kind = 'deletion' and status in ('received','processing')
			 order by created_at desc limit 1`, userID).Scan(&d.RequestId, &d.Status, &d.ScheduledFor)
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		beans, err := idHeldBeans(ctx, tx, userID)
		if err != nil {
			return err
		}
		var blocked bool
		if err := tx.QueryRow(ctx, `select `+idInLiveCall("$1::uuid")+` or exists (
			select 1 from payouts.withdrawals w where w.host_id = $1 and w.status in ('requested','in_cycle'))`, userID).Scan(&blocked); err != nil {
			return err
		}
		if beans > 0 || blocked {
			return accounts.ErrPendingBalance
		}
		if err := tx.QueryRow(ctx, `
			insert into identity.data_requests (user_id, kind, status, scheduled_for) values ($1, 'deletion', 'received', $2)
			returning id, status, scheduled_for`, userID, scheduledFor).Scan(&d.RequestId, &d.Status, &d.ScheduledFor); err != nil {
			return err
		}
		return idAudit(ctx, tx, userID, "account.deletion_requested", d.RequestId, nil)
	})
	return d, err
}

// CancelDeletion closes the open request without executing it. The status
// enum has no "cancelled", so the row becomes 'rejected' and the audit event
// records that the user withdrew it.
func (r AccountsRepo) CancelDeletion(ctx context.Context, userID string) error {
	return idTx(ctx, r.Pool, func(tx pgx.Tx) error {
		var requestID string
		err := tx.QueryRow(ctx, `
			update identity.data_requests set status = 'rejected', completed_at = now()
			 where user_id = $1 and kind = 'deletion' and status = 'received'
			 returning id`, userID).Scan(&requestID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return idAudit(ctx, tx, userID, "account.deletion_cancelled", requestID, nil)
	})
}

func (r AccountsRepo) RequestExport(ctx context.Context, userID string) (accounts.DataExportRequest, error) {
	var d accounts.DataExportRequest
	err := idTx(ctx, r.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select 1 from identity.accounts where id = $1 for update`, userID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			select id, status from identity.data_requests
			 where user_id = $1 and kind = 'export' and status in ('received','processing')
			 order by created_at desc limit 1`, userID).Scan(&d.RequestId, &d.Status)
		if err == nil || !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return tx.QueryRow(ctx, `insert into identity.data_requests (user_id, kind) values ($1, 'export') returning id, status`, userID).
			Scan(&d.RequestId, &d.Status)
	})
	return d, err
}

// PhotoReadSigner signs read URLs for the private profile-photos bucket.
type PhotoReadSigner interface {
	SignRead(ctx context.Context, paths []string, ttl time.Duration) map[string]string
}

// ProfilePhotoURLs resolves signed URLs of users' first approved photo
// (calls.PeerPhotos and similar ports).
type ProfilePhotoURLs struct {
	Pool   *pgxpool.Pool
	Signer PhotoReadSigner
	TTL    time.Duration // default 1 hour
}

func (p ProfilePhotoURLs) FirstPhotoURLs(ctx context.Context, userIDs []string) map[string]string {
	out := map[string]string{}
	if p.Pool == nil || p.Signer == nil || len(userIDs) == 0 {
		return out
	}
	rows, err := p.Pool.Query(ctx, `
		select distinct on (user_id) user_id::text, storage_path from identity.profile_photos
		 where user_id = any($1::uuid[]) and status = 'approved'
		 order by user_id, position, created_at`, userIDs)
	if err != nil {
		return out
	}
	defer rows.Close()
	byPath := map[string]string{}
	var paths []string
	for rows.Next() {
		var uid, path string
		if rows.Scan(&uid, &path) == nil {
			byPath[path] = uid
			paths = append(paths, path)
		}
	}
	if rows.Err() != nil || len(paths) == 0 {
		return out
	}
	ttl := p.TTL
	if ttl == 0 {
		ttl = time.Hour
	}
	for path, u := range p.Signer.SignRead(ctx, paths, ttl) {
		out[byPath[path]] = u
	}
	return out
}
