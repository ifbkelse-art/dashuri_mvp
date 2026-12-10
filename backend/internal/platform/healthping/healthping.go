// Package healthping sends dead-man-switch pings to Healthchecks.io: a
// monitoring path outside Google Cloud, so a broken Cloud Monitoring alert
// or a lost email does not hide a stopped scheduler, failing jobs or new
// reconciliation findings (docs/release/PRODUCTION_DEPLOY_CHECKLIST_2026-12-10.md).
//
// Each check is addressed by slug under the project's ping key
// (https://hc-ping.com/<ping-key>/<slug>). The ping key is a secret
// (Secret Manager: healthchecks-ping-key); it is never logged. Ping bodies
// carry job names and counts only: never user, payment or account data.
package healthping

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// The checks Dashuri reports. Each must exist in the Healthchecks project
// with exactly this slug (pings to an unknown slug are ignored: create=0).
const (
	// SchedulerTick: every authenticated Cloud Scheduler tick reached the
	// API. Proves only that the scheduler and API run, not that jobs passed.
	SchedulerTick = "dashuri-scheduler-tick"
	// Jobs: the latest run of every scheduled job succeeded.
	Jobs = "dashuri-jobs"
	// Reconciliation results, one check each so one run cannot clear
	// another's alarm. Fail = NEW findings (or ledger drift).
	ReconPayments = "dashuri-recon-payments"
	ReconPayouts  = "dashuri-recon-payouts"
	ReconLedger   = "dashuri-recon-ledger"
)

// DefaultBase is the Healthchecks.io ping host.
const DefaultBase = "https://hc-ping.com"

// Pinger sends pings. The zero value and a nil *Pinger do nothing, so
// development and tests need no configuration.
type Pinger struct {
	Base    string // default DefaultBase
	PingKey string // secret
	HTTP    *http.Client
}

// New returns nil (pings off) when pingKey is empty.
func New(pingKey string) *Pinger {
	if strings.TrimSpace(pingKey) == "" {
		return nil
	}
	return &Pinger{Base: DefaultBase, PingKey: strings.TrimSpace(pingKey), HTTP: &http.Client{Timeout: 5 * time.Second}}
}

// Success reports the check as up.
func (p *Pinger) Success(ctx context.Context, slug, body string) { p.send(ctx, slug, "", body) }

// Fail reports the check as down.
func (p *Pinger) Fail(ctx context.Context, slug, body string) { p.send(ctx, slug, "/fail", body) }

func (p *Pinger) send(ctx context.Context, slug, suffix, body string) {
	if p == nil || p.PingKey == "" {
		return
	}
	base := p.Base
	if base == "" {
		base = DefaultBase
	}
	client := p.HTTP
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	// Detached from the caller's cancellation, bounded by its own timeout.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	url := base + "/" + p.PingKey + "/" + slug + suffix + "?create=0"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		slog.WarnContext(ctx, "health ping failed", "check", slug, "err", "bad request")
		return
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	resp, err := client.Do(req)
	if err != nil {
		// The error text contains the URL (and so the key): log only its kind.
		slog.WarnContext(ctx, "health ping failed", "check", slug, "err", "network")
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		slog.WarnContext(ctx, "health ping failed", "check", slug, "status", resp.StatusCode)
	}
}
