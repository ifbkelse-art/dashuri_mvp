import { useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useAuth } from '../../auth/AuthContext';
import { Banner, ErrorBanner, PageHead, Pill, Skeleton } from '../../components/ui';
import { describeError } from '../../lib/api';
import { formatDateTime, formatNumber, formatRupeesFromPaise, humanizeAction } from '../../lib/format';
import { useLoad } from '../../lib/useLoad';
import { FinanceNav, StatusPill, shortId } from './common';

type Action = 'approve' | 'reject' | 'retry' | 'release' | 'sync';

const CONFIRM: Record<Exclude<Action, 'sync'>, string> = {
  approve: 'Approve and send this payout through RazorpayX now?',
  reject: 'Reject this withdrawal? The Beans go back to the host.',
  retry: 'Send a new payout attempt?',
  release: 'Give up on this withdrawal? The Beans go back to the host.',
};

export function WithdrawalDetail() {
  const { id = '' } = useParams();
  const { api, has, staff } = useAuth();
  const d = useLoad(() => api.withdrawal(id), [api, id]);
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const act = async (action: Action) => {
    if (action !== 'sync') {
      if (action !== 'approve' && note.trim().length < 5) return setMsg({ ok: false, text: 'Write a note (at least 5 characters). It is kept in the audit log.' });
      if (!window.confirm(CONFIRM[action])) return;
    }
    setBusy(true);
    setMsg(null);
    try {
      await api.withdrawalAction(id, action, note.trim());
      setNote('');
      setMsg({ ok: true, text: action === 'sync' ? 'Re-read from RazorpayX.' : 'Done.' });
      await d.reload();
    } catch (e) {
      setMsg({ ok: false, text: describeError(e) });
    } finally {
      setBusy(false);
    }
  };

  const w = d.data?.withdrawal;
  const own = w?.host_id === staff?.user_id;
  const canAct = has('finance') && !own;
  const blockers = w
    ? [
        w.account_status !== 'active' && `Host account is ${w.account_status}`,
        w.kyc_state !== 'approved' && 'Host KYC is not approved',
        !w.payout_verified && 'Payout method is not verified',
      ].filter(Boolean)
    : [];
  return (
    <>
      <PageHead
        title="Withdrawal"
        lede={w ? `${formatNumber(w.beans)} Beans → ${formatRupeesFromPaise(w.amount_paise - w.tds_paise)} to ${w.host_name ?? 'host'}` : undefined}
        aside={<Link to="/finance/withdrawals">All withdrawals</Link>}
      />
      <FinanceNav />
      {msg && <Banner tone={msg.ok ? 'ok' : 'error'}>{msg.text}</Banner>}
      <ErrorBanner error={d.error} onRetry={d.reload} />
      {d.loading && !d.data ? (
        <Skeleton rows={5} />
      ) : w && d.data ? (
        <>
          <section className="card">
            <div className="row" style={{ justifyContent: 'space-between' }}>
              <StatusPill value={w.status} />
              <span className="small muted">Requested {formatDateTime(w.requested_at)}</span>
            </div>
            <dl className="small" style={{ display: 'grid', gridTemplateColumns: 'max-content 1fr', gap: '6px 16px', margin: 0 }}>
              <dt className="muted">Host</dt>
              <dd style={{ margin: 0 }}>{w.host_name ?? w.host_id}</dd>
              <dt className="muted">Destination</dt>
              <dd style={{ margin: 0 }}>{w.method === 'vpa' ? `UPI ${w.vpa}` : w.account_last4 ? `Bank account ending ${w.account_last4}` : '—'}</dd>
              <dt className="muted">Gross / TDS / net</dt>
              <dd style={{ margin: 0 }}>
                {formatRupeesFromPaise(w.amount_paise)} / {formatRupeesFromPaise(w.tds_paise)} / {formatRupeesFromPaise(w.amount_paise - w.tds_paise)}
              </dd>
              <dt className="muted">Host Beans now</dt>
              <dd style={{ margin: 0 }}>
                {formatNumber(d.data.beans_available)} available · {formatNumber(d.data.beans_payout_pending)} reserved for payout
              </dd>
              {w.review_note && (
                <>
                  <dt className="muted">Review note</dt>
                  <dd style={{ margin: 0 }}>{w.review_note}</dd>
                </>
              )}
            </dl>
            {blockers.length > 0 && <Banner tone="warn">Can't pay yet: {blockers.join(' · ')}.</Banner>}
            {own && <Banner tone="info">This is your own withdrawal. Another finance reviewer must act on it.</Banner>}
            {canAct && (
              <>
                <div className="field">
                  <label htmlFor="wd-note">Note for the audit log {w.status === 'requested' ? '(required to reject)' : ''}</label>
                  <textarea id="wd-note" rows={2} maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} />
                </div>
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                  {w.status === 'requested' && (
                    <>
                      <button type="button" className="btn btn-primary" disabled={busy || blockers.length > 0} onClick={() => void act('approve')}>
                        Approve and pay
                      </button>
                      <button type="button" className="btn btn-danger-outline" disabled={busy} onClick={() => void act('reject')}>
                        Reject
                      </button>
                    </>
                  )}
                  {w.status === 'attention' && (
                    <>
                      <button type="button" className="btn btn-primary" disabled={busy || blockers.length > 0} onClick={() => void act('retry')}>
                        Retry payout
                      </button>
                      <button type="button" className="btn btn-danger-outline" disabled={busy} onClick={() => void act('release')}>
                        Release Beans to host
                      </button>
                    </>
                  )}
                  {w.status === 'processing' && (
                    <button type="button" className="btn btn-outline" disabled={busy} onClick={() => void act('sync')}>
                      Sync with RazorpayX
                    </button>
                  )}
                </div>
              </>
            )}
          </section>

          <section className="card">
            <h2>Payout attempts</h2>
            {d.data.attempts.length === 0 ? (
              <p className="muted" style={{ margin: 0 }}>Not sent to RazorpayX yet.</p>
            ) : (
              d.data.attempts.map((a) => (
                <div key={a.id} className="row small" style={{ justifyContent: 'space-between' }}>
                  <span>
                    {formatDateTime(a.created_at)} · {a.mode} · {formatRupeesFromPaise(a.amount_paise)} · {a.provider_payout_id ?? 'awaiting RazorpayX'}
                    {a.utr ? ` · UTR ${a.utr}` : ''}
                    {a.fees_paise != null ? ` · fee ${formatRupeesFromPaise(a.fees_paise)}` : ''}
                    {a.failure_reason ? ` · ${a.failure_reason}` : ''}
                  </span>
                  <StatusPill value={a.status} />
                </div>
              ))
            )}
          </section>

          <section className="card">
            <h2>History</h2>
            {d.data.audit.map((a, i) => (
              <div key={i} className="small">
                {formatDateTime(a.at)} · {humanizeAction(a.action)} ·{' '}
                {a.actor.startsWith('provider:') ? 'RazorpayX' : a.actor.startsWith('system:') ? 'system' : shortId(a.actor)}
              </div>
            ))}
            {d.data.audit.length === 0 && <Pill tone="neutral">No events</Pill>}
          </section>
        </>
      ) : null}
    </>
  );
}
