import { useState, type FormEvent } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { Banner, EmptyState, ErrorBanner, PageHead, Pill, Skeleton } from '../components/ui';
import { describeError } from '../lib/api';
import { PAYOUT_FEE_PERCENT, formatDateTime, formatNumber, formatRupeesFromPaise } from '../lib/format';
import { useLoad } from '../lib/useLoad';
import { FinanceNav } from './finance/common';

const BUCKETS: { kind: string; label: string; currency: 'DIAMOND' | 'BEAN' }[] = [
  { kind: 'diamond_promotional', label: 'Promotional Diamonds', currency: 'DIAMOND' },
  { kind: 'diamond_purchased', label: 'Purchased Diamonds', currency: 'DIAMOND' },
  { kind: 'bean_held', label: 'Beans on hold', currency: 'BEAN' },
  { kind: 'bean_available', label: 'Beans available', currency: 'BEAN' },
];

export function Finance() {
  const { api } = useAuth();
  const recon = useLoad(() => api.reconciliation(), [api]);
  const adjustments = useLoad(() => api.adjustments('all'), [api]);
  const summary = useLoad(() => api.financeSummary(30), [api]);
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [showForm, setShowForm] = useState(false);
  const [userId, setUserId] = useState('');
  const [bucket, setBucket] = useState(BUCKETS[0].kind);
  const [amount, setAmount] = useState('');
  const [reason, setReason] = useState('');

  const decide = async (id: string, approve: boolean) => {
    setBusy(id);
    setMsg(null);
    try {
      if (approve) await api.approveAdjustment(id);
      else await api.rejectAdjustment(id);
      setMsg({ ok: true, text: approve ? 'Approved and posted to the ledger.' : 'Rejected. Nothing was posted.' });
      await Promise.all([adjustments.reload(), recon.reload()]);
    } catch (e) {
      setMsg({ ok: false, text: describeError(e) });
    } finally {
      setBusy(null);
    }
  };

  const propose = async (e: FormEvent) => {
    e.preventDefault();
    setMsg(null);
    const n = Number(amount);
    if (!/^[0-9a-f-]{36}$/i.test(userId.trim())) return setMsg({ ok: false, text: 'Enter the user id (a UUID) of the account to adjust.' });
    if (!Number.isInteger(n) || n === 0) return setMsg({ ok: false, text: 'Amount must be a whole number, positive to add or negative to remove.' });
    if (!reason.trim()) return setMsg({ ok: false, text: 'Please write a reason.' });
    const b = BUCKETS.find((x) => x.kind === bucket)!;
    setBusy('propose');
    try {
      await api.proposeAdjustment(`user:${userId.trim()}:${b.kind}`, b.currency, n, reason.trim());
      setMsg({ ok: true, text: 'Proposed. A second finance or admin user must approve it before anything is posted.' });
      setShowForm(false);
      setUserId('');
      setAmount('');
      setReason('');
      await adjustments.reload();
    } catch (err) {
      setMsg({ ok: false, text: describeError(err) });
    } finally {
      setBusy(null);
    }
  };

  const r = recon.data;
  return (
    <>
      <PageHead
        title="Finance"
        lede="Purchases, host payouts and the books. Diamonds are sold through Google Play Billing only; the ledger is the source of truth and is reconciled daily."
      />
      <FinanceNav />
      {msg && <Banner tone={msg.ok ? 'ok' : 'error'}>{msg.text}</Banner>}
      <FinanceOverview summary={summary.data} error={summary.error} reload={summary.reload} loading={summary.loading} />
      <section className="card">
        <div className="card-head">
          <h2>Reconciliation</h2>
          {r && (r.discrepancies === 0 ? <Pill tone="ok">Books balance · 0 discrepancies</Pill> : <Pill tone="danger">{r.discrepancies} discrepancies</Pill>)}
        </div>
        <ErrorBanner error={recon.error} onRetry={recon.reload} />
        {recon.loading && !r ? (
          <Skeleton rows={2} />
        ) : r ? (
          <>
            <div className="grid-stats">
              <div className="stat-card">
                <span className="small muted">Purchased Diamonds held</span>
                <strong className="value">{formatNumber(r.customer_diamond_liability)}</strong>
                <span className="small muted">owed to customers (real money)</span>
              </div>
              <div className="stat-card">
                <span className="small muted">Promotional Diamonds held</span>
                <strong className="value">{formatNumber(r.promotional_diamond_liability ?? 0)}</strong>
                <span className="small muted">free grants, expire after 30 days</span>
              </div>
              <div className="stat-card">
                <span className="small muted">Host Beans owed</span>
                <strong className="value">{formatNumber(r.host_bean_liability)}</strong>
                <span className="small muted">≈ {formatRupeesFromPaise(r.host_bean_liability_paise ?? 0)}</span>
              </div>
            </div>
            <span className="small muted">As of {formatDateTime(r.as_of)}</span>
          </>
        ) : null}
      </section>

      <section className="card">
        <div className="card-head">
          <h2>Ledger adjustments</h2>
          <button type="button" className="btn btn-outline" onClick={() => setShowForm((v) => !v)} aria-expanded={showForm}>
            {showForm ? 'Close' : 'Propose adjustment'}
          </button>
        </div>
        <p className="small" style={{ margin: 0, color: 'var(--text-2)', lineHeight: 1.5 }}>
          For corrections and goodwill grants. Two different staff members are needed: the person who proposes can't approve, and nobody can adjust
          their own account.
        </p>
        {showForm && (
          <form onSubmit={propose} className="card" style={{ background: 'var(--muted-surface)', border: 0 }} noValidate>
            <div className="field">
              <label htmlFor="adj-user">User id</label>
              <input id="adj-user" value={userId} onChange={(e) => setUserId(e.target.value)} placeholder="e.g. 819f3b87-…" autoComplete="off" />
            </div>
            <div className="field">
              <label htmlFor="adj-bucket">Wallet</label>
              <select id="adj-bucket" value={bucket} onChange={(e) => setBucket(e.target.value)}>
                {BUCKETS.map((b) => (
                  <option key={b.kind} value={b.kind}>
                    {b.label}
                  </option>
                ))}
              </select>
            </div>
            <div className="field">
              <label htmlFor="adj-amount">Amount (negative to remove)</label>
              <input id="adj-amount" inputMode="numeric" value={amount} onChange={(e) => setAmount(e.target.value)} />
            </div>
            <div className="field">
              <label htmlFor="adj-reason">Reason</label>
              <textarea id="adj-reason" rows={2} maxLength={2000} value={reason} onChange={(e) => setReason(e.target.value)} />
            </div>
            <button type="submit" className="btn btn-primary" style={{ alignSelf: 'flex-start' }} disabled={busy === 'propose'}>
              {busy === 'propose' ? 'Saving…' : 'Propose'}
            </button>
          </form>
        )}
        <ErrorBanner error={adjustments.error} onRetry={adjustments.reload} />
        {adjustments.loading && !adjustments.data ? (
          <Skeleton rows={3} />
        ) : adjustments.data?.items.length === 0 ? (
          <EmptyState title="No adjustments yet." hint="Proposals waiting for a second approver appear here." />
        ) : (
          adjustments.data?.items
            .slice()
            .reverse()
            .map((j) => (
              <div key={j.proposal_id} style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 12, padding: 14, border: '1px solid var(--line-soft)', borderRadius: 14 }}>
                <span style={{ flex: 1, minWidth: 220, display: 'flex', flexDirection: 'column', gap: 2 }}>
                  <strong>
                    {j.amount > 0 ? '+' : '−'}
                    {formatNumber(Math.abs(j.amount))} {j.currency === 'DIAMOND' ? 'Diamonds' : 'Beans'} · {j.owner_display_name ?? 'Unknown user'}
                  </strong>
                  <span className="small muted">
                    {j.reason} · proposed by {j.proposed_by_me ? 'you' : j.proposed_by_name ?? 'staff'} · {formatDateTime(j.created_at)}
                  </span>
                </span>
                {j.status === 'awaiting_second_approval' ? (
                  j.proposed_by_me ? (
                    <Pill tone="warn">Waiting for a second approver</Pill>
                  ) : (
                    <div style={{ display: 'flex', gap: 8 }}>
                      <button type="button" className="btn btn-primary" disabled={busy === j.proposal_id} onClick={() => void decide(j.proposal_id, true)}>
                        Approve
                      </button>
                      <button type="button" className="btn btn-danger-outline" disabled={busy === j.proposal_id} onClick={() => void decide(j.proposal_id, false)}>
                        Reject
                      </button>
                    </div>
                  )
                ) : (
                  <Pill tone={j.status === 'posted' ? 'ok' : 'neutral'}>{j.status === 'posted' ? 'Posted' : 'Rejected'}</Pill>
                )}
              </div>
            ))
        )}
      </section>

    </>
  );
}

/** Razorpay is dormant in production: no new purchases, refunds and reconciliation only. */
function razorpayLabel(s: import('../lib/financeTypes').FinanceStatus): string {
  if (!s.payments_enabled) return 'Razorpay off';
  if (s.web_checkout_enabled || s.user_choice_billing_enabled) return `Razorpay taking payments (${s.payments_mode || 'no keys'})`;
  return 'Razorpay dormant (refunds only)';
}

function Stat({ label, value, hint, to }: { label: string; value: string; hint?: string; to?: string }) {
  const body = (
    <>
      <span className="small muted">{label}</span>
      <span className="value">{value}</span>
      {hint && <span className="small muted">{hint}</span>}
    </>
  );
  return to ? (
    <Link to={to} className="stat-card">
      {body}
    </Link>
  ) : (
    <div className="stat-card">{body}</div>
  );
}

function FinanceOverview({
  summary,
  error,
  reload,
  loading,
}: {
  summary: import('../lib/financeTypes').FinanceSummary | undefined;
  error: unknown;
  reload: () => Promise<void>;
  loading: boolean;
}) {
  if (loading && !summary) return <Skeleton rows={3} />;
  if (error) return <ErrorBanner error={error} onRetry={reload} />;
  if (!summary) return null;
  const t = summary.totals;
  const s = summary.status;
  const rupees = (k: string) => formatRupeesFromPaise(t[k] ?? 0);
  return (
    <section className="card">
      <div className="card-head">
        <h2>Last 30 days</h2>
        <span style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          <Pill tone={s.play_billing_configured ? 'ok' : 'danger'}>Google Play Billing {s.play_billing_configured ? 'on' : 'not configured'}</Pill>
          <Pill tone="neutral">{razorpayLabel(s)}</Pill>
          {s.user_choice_billing_enabled && <Pill tone="warn">User choice billing on</Pill>}
          <Pill tone={s.payouts_enabled ? 'ok' : 'neutral'}>
            Payouts {s.payouts_enabled ? (s.payouts_mode ? `on (RazorpayX ${s.payouts_mode})` : 'on (manual UPI/bank)') : 'off'}
          </Pill>
          {s.payments_enabled && !s.payments_webhook_configured && <Pill tone="danger">Razorpay webhook secret missing</Pill>}
        </span>
      </div>
      <div className="grid-stats">
        <Stat
          label="Google Play sales"
          value={rupees('google_play_purchases_paise')}
          hint={`${formatNumber(t.google_play_purchases ?? 0)} purchases${t.estimated_google_fee_play_billing_paise != null ? ` · est. fee ${rupees('estimated_google_fee_play_billing_paise')}` : ''}`}
          to="/finance/credits"
        />
        <Stat label="Paid to hosts" value={rupees('payouts_processed_paise')} hint={`${PAYOUT_FEE_PERCENT}% processing fee kept: ${rupees('payout_fees_paise')}`} />
        <Stat
          label="Withdrawals to review"
          value={formatNumber(t.withdrawals_awaiting_review ?? 0)}
          hint={`${rupees('withdrawals_awaiting_review_paise')} · ${formatNumber(t.withdrawals_needing_attention ?? 0)} need attention`}
          to="/finance/withdrawals"
        />
        <Stat label="Payout methods to check" value={formatNumber(t.payout_methods_awaiting_review ?? 0)} to="/finance/payout-methods" />
        <Stat
          label="Open findings"
          value={formatNumber(t.reconciliation_open_findings ?? 0)}
          hint={`${formatNumber(t.webhook_errors ?? 0)} webhook errors`}
          to="/finance/reconciliation"
        />
        <Stat label="Refunded (Razorpay)" value={rupees('refunds_processed_paise')} hint={`${formatNumber(t.disputes_open ?? 0)} open disputes · Play refunds are in Play Console`} />
        {(s.user_choice_billing_enabled || s.web_checkout_enabled || (t.razorpay_user_choice_purchases ?? 0) > 0) && (
          <>
            <Stat
              label="Razorpay sales"
              value={rupees('razorpay_user_choice_purchases_paise')}
              hint={`${formatNumber(t.razorpay_user_choice_purchases ?? 0)} purchases · fees ${rupees('gateway_fees_paise')}`}
              to="/finance/payments"
            />
            <Stat
              label="User-choice reports"
              value={`${formatNumber(t.play_reports_overdue ?? 0)} overdue`}
              hint={`${formatNumber(t.play_reports_failed ?? 0)} failed · ${formatNumber(t.play_reports_pending ?? 0)} waiting`}
              to="/finance/play-reports"
            />
          </>
        )}
      </div>
      {summary.last_runs.length > 0 && (
        <span className="small muted">
          Last reconciliation:{' '}
          {summary.last_runs.map((r) => `${r.kind} ${r.status} (${formatDateTime(r.finished_at ?? r.started_at)})`).join(' · ')}
        </span>
      )}
    </section>
  );
}
