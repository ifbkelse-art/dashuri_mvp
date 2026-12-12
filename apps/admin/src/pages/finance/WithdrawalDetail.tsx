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
  approve: 'Approve this payout? Then pay the net amount by UPI or bank transfer and record the UTR here. (With RazorpayX, if it is ever switched on, it is sent at once.)',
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
  const [utr, setUtr] = useState('');
  const [reason, setReason] = useState('');

  const settle = async (outcome: 'mark-paid' | 'mark-failed') => {
    if (outcome === 'mark-paid' && !/^[A-Za-z0-9]{6,35}$/.test(utr.trim())) {
      return setMsg({ ok: false, text: 'Enter the UTR / transaction reference from your bank (6–35 letters or digits).' });
    }
    if (outcome === 'mark-failed' && reason.trim().length < 3) {
      return setMsg({ ok: false, text: 'Write why the transfer failed (at least 3 characters).' });
    }
    const confirmText =
      outcome === 'mark-paid'
        ? `Record this payout as PAID with UTR ${utr.trim()}? Only do this after the money has left the bank account.`
        : 'Record this transfer as FAILED? You can then retry or release the Beans.';
    if (!window.confirm(confirmText)) return;
    setBusy(true);
    setMsg(null);
    try {
      await api.manualSettlement(id, outcome, outcome === 'mark-paid' ? { utr: utr.trim(), note: note.trim() } : { reason: reason.trim(), note: note.trim() });
      setUtr('');
      setReason('');
      setNote('');
      setMsg({ ok: true, text: outcome === 'mark-paid' ? 'Recorded as paid.' : 'Recorded as failed.' });
      await d.reload();
    } catch (e) {
      setMsg({ ok: false, text: describeError(e) });
    } finally {
      setBusy(false);
    }
  };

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
  const live = d.data?.attempts.find((a) => ['creating', 'queued', 'pending', 'processing'].includes(a.status));
  const manualLive = live?.provider === 'manual' ? live : undefined;
  const own = w?.host_id === staff?.user_id;
  const canAct = has('finance') && !own;
  const blockers = w
    ? [
        w.account_status !== 'active' && `Host account is ${w.account_status}`,
        !w.payout_verified && 'Payout method is not verified',
        w.verification_status !== 'verified' && 'Host is not a Verified Host',
      ].filter(Boolean)
    : [];
  return (
    <>
      <PageHead
        title="Withdrawal"
        lede={w ? `${formatNumber(w.beans)} Beans → ${formatRupeesFromPaise(w.amount_paise - w.tds_paise - w.fee_paise)} to ${w.host_name ?? 'host'}` : undefined}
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
              <dt className="muted">Gross / fee / net (pay this)</dt>
              <dd style={{ margin: 0 }}>
                {formatRupeesFromPaise(w.amount_paise)} / {formatRupeesFromPaise(w.fee_paise)} / {formatRupeesFromPaise(w.amount_paise - w.tds_paise - w.fee_paise)}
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
                  {w.status === 'processing' && !manualLive && (
                    <button type="button" className="btn btn-outline" disabled={busy} onClick={() => void act('sync')}>
                      Sync with RazorpayX
                    </button>
                  )}
                </div>
              </>
            )}
          </section>

          {manualLive && (
            <section className="card" aria-labelledby="pay-by-upi">
              <h2 id="pay-by-upi">{manualLive.pay_to_ifsc ? 'Pay by bank transfer' : 'Pay by UPI'}</h2>
              <ol className="small" style={{ margin: 0, paddingLeft: 18 }}>
                <li>
                  In your bank app (SBI), pay <strong>{formatRupeesFromPaise(manualLive.amount_paise)}</strong> to {manualLive.pay_to_ifsc ? 'account number' : 'UPI id'}{' '}
                  <strong>{manualLive.pay_to ?? '—'}</strong>
                  {manualLive.pay_to_ifsc && (
                    <>
                      {' '}
                      with IFSC <strong>{manualLive.pay_to_ifsc}</strong>
                    </>
                  )}{' '}
                  {manualLive.pay_to && (
                    <button type="button" className="btn btn-outline" onClick={() => void navigator.clipboard?.writeText(manualLive.pay_to ?? '')}>
                      {manualLive.pay_to_ifsc ? 'Copy account number' : 'Copy UPI id'}
                    </button>
                  )}
                </li>
                <li>Check the name your bank or UPI app shows matches {w.host_name ?? 'the host'} before you pay.</li>
                <li>Copy the UTR / transaction reference from the bank's receipt and record it below.</li>
              </ol>
              {canAct ? (
                <>
                  <div className="field">
                    <label htmlFor="wd-utr">UTR / transaction reference</label>
                    <input id="wd-utr" value={utr} maxLength={35} onChange={(e) => setUtr(e.target.value)} autoComplete="off" />
                  </div>
                  <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void settle('mark-paid')}>
                    Mark paid
                  </button>
                  <div className="field">
                    <label htmlFor="wd-reason">If the transfer failed: why</label>
                    <input id="wd-reason" value={reason} maxLength={300} onChange={(e) => setReason(e.target.value)} />
                  </div>
                  <button type="button" className="btn btn-danger-outline" disabled={busy} onClick={() => void settle('mark-failed')}>
                    Mark failed
                  </button>
                </>
              ) : (
                own && <Banner tone="info">Another finance reviewer must record this payout.</Banner>
              )}
            </section>
          )}

          <section className="card">
            <h2>Payout attempts</h2>
            {d.data.attempts.length === 0 ? (
              <p className="muted" style={{ margin: 0 }}>No payout attempt yet.</p>
            ) : (
              d.data.attempts.map((a) => (
                <div key={a.id} className="row small" style={{ justifyContent: 'space-between' }}>
                  <span>
                    {formatDateTime(a.created_at)} · {a.mode} · {formatRupeesFromPaise(a.amount_paise)} · {a.provider === 'manual' ? `manual${a.pay_to ? ` to ${a.pay_to}${a.pay_to_ifsc ? ` (${a.pay_to_ifsc})` : ''}` : ''}` : (a.provider_payout_id ?? 'awaiting RazorpayX')}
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
