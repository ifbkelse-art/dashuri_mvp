package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// FinanceStore implements the verified-webhook inbox and the reconciliation
// recorder (finance.*). Embedded in PurchasesRepo and PayoutsRepo.
type FinanceStore struct {
	Pool *pgxpool.Pool
}

// BeginWebhook inserts a verified delivery. A delivery whose provider event
// was already applied or ignored is not processed again; an earlier delivery
// that ended in error is retried (attempts + 1).
func (f FinanceStore) BeginWebhook(ctx context.Context, provider, eventID, eventType, entityID string, payload []byte) (bool, error) {
	if !jsonValid(payload) {
		payload = []byte(`{}`)
	}
	tag, err := f.Pool.Exec(ctx, `
		insert into finance.webhook_events (provider, event_id, event_type, entity_id, payload)
		values ($1, $2, $3, $4, $5) on conflict (provider, event_id) do nothing`,
		provider, eventID, eventType, nullIfEmpty(entityID), payload)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 1 {
		return true, nil
	}
	var outcome *string
	err = f.Pool.QueryRow(ctx, `
		update finance.webhook_events set attempts = attempts + 1
		 where provider = $1 and event_id = $2
		returning outcome`, provider, eventID).Scan(&outcome)
	if err != nil {
		return false, err
	}
	// Applied or ignored: replay. Null (still processing elsewhere, or a crash
	// mid-way) or error: process again; every effect is idempotent.
	return outcome == nil || *outcome == "error", nil
}

func (f FinanceStore) FinishWebhook(ctx context.Context, provider, eventID, outcome, errText string) error {
	if len(errText) > 1000 {
		errText = errText[:1000]
	}
	_, err := f.Pool.Exec(ctx, `
		update finance.webhook_events set processed_at = now(), outcome = $3, error = $4
		 where provider = $1 and event_id = $2`, provider, eventID, outcome, nullIfEmpty(errText))
	return err
}

func (f FinanceStore) StartReconRun(ctx context.Context, kind string, from, to time.Time) (string, error) {
	var id string
	err := f.Pool.QueryRow(ctx, `
		insert into finance.reconciliation_runs (kind, window_start, window_end) values ($1, $2, $3) returning id::text`,
		kind, from, to).Scan(&id)
	return id, err
}

func (f FinanceStore) AddReconItem(ctx context.Context, runID, kind, provider, reference string, details map[string]any) (bool, error) {
	if details == nil {
		details = map[string]any{}
	}
	b, err := json.Marshal(details)
	if err != nil {
		return false, err
	}
	tag, err := f.Pool.Exec(ctx, `
		insert into finance.reconciliation_items (run_id, kind, provider, reference, details)
		values ($1, $2, $3, $4, $5)
		on conflict (kind, provider, reference) where resolved_at is null do nothing`,
		runID, kind, provider, reference, b)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (f FinanceStore) FinishReconRun(ctx context.Context, runID, status string, checked, discrepancies int, summary map[string]any, errText string) error {
	b, err := json.Marshal(summary)
	if err != nil {
		return err
	}
	_, err = f.Pool.Exec(ctx, `
		update finance.reconciliation_runs set finished_at = now(), status = $2, checked = $3, discrepancies = $4,
		       summary = $5, error = $6 where id = $1`, runID, status, checked, discrepancies, b, nullIfEmpty(errText))
	return err
}

// ReconItem is an open or resolved reconciliation finding.
type ReconItem struct {
	ID         int64          `json:"id"`
	RunID      string         `json:"run_id"`
	Kind       string         `json:"kind"`
	Provider   string         `json:"provider"`
	Reference  string         `json:"reference"`
	Details    map[string]any `json:"details"`
	CreatedAt  time.Time      `json:"created_at"`
	ResolvedAt *time.Time     `json:"resolved_at"`
	ResolvedBy *string        `json:"resolved_by"`
	Resolution *string        `json:"resolution"`
}

// ErrReconItemNotOpen: unknown or already resolved.
var ErrReconItemNotOpen = errors.New("finance: reconciliation item not open")

// ResolveReconItem marks a finding resolved with a note, audited in the same
// transaction.
func (f FinanceStore) ResolveReconItem(ctx context.Context, id int64, by, resolution string) error {
	tx, err := f.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var kind, ref string
	err = tx.QueryRow(ctx, `
		update finance.reconciliation_items set resolved_at = now(), resolved_by = $2, resolution = $3
		 where id = $1 and resolved_at is null returning kind, reference`, id, by, resolution).Scan(&kind, &ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrReconItemNotOpen
	}
	if err != nil {
		return err
	}
	if err := InsertAudit(ctx, tx, by, "finance.recon_item_resolved", ref, map[string]any{"item_id": id, "kind": kind, "resolution": resolution}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
