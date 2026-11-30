import { useState } from 'react';
import { useAuth } from '../../auth/AuthContext';
import { Banner, ErrorBanner, PageHead, Skeleton } from '../../components/ui';
import { describeError } from '../../lib/api';
import { formatDateTime } from '../../lib/format';
import { useLoad } from '../../lib/useLoad';
import { FinanceNav, StatusPill } from './common';

/** Plain-language meaning of each finding the daily jobs record. */
export const FINDING_HELP: Record<string, string> = {
  captured_not_credited: 'Razorpay captured the money but the customer has no Diamonds. Sync the order; if it stays, refund or adjust.',
  unknown_order_payment: 'Razorpay captured a payment for an order Dashuri did not create (e.g. a payment link).',
  duplicate_capture: 'More than one payment was captured for one order. Only one was credited: refund the extra one.',
  credited_not_captured: 'Diamonds were credited but Razorpay does not show the payment captured. Investigate before anything else.',
  partial_refund_review: 'A partial refund was made. Diamonds were not changed automatically; decide whether to adjust.',
  open_dispute: 'A chargeback is open. Respond in the Razorpay dashboard before the deadline.',
  ledger_mismatch: 'The ledger credit for this order is missing or has the wrong amount.',
  credited_without_payment: 'An order is credited with no recorded payment id.',
  payout_status_mismatch: 'RazorpayX reports a different payout status than Dashuri after a re-sync.',
  pending_balance_mismatch: "The host's reserved Beans do not equal their open withdrawals.",
  paid_without_ledger_entry: 'A withdrawal is marked paid without a ledger entry.',
  payout_stuck_creating: 'A payout attempt never reached RazorpayX. Check the API key, IP allowlist and balance.',
  payout_amount_mismatch: 'RazorpayX paid a different amount than requested.',
};

export function Reconciliation() {
  const { api, has } = useAuth();
  const [status, setStatus] = useState<'open' | 'resolved'>('open');
  const list = useLoad(() => api.reconFindings(status), [api, status]);
  const [text, setText] = useState<Record<number, string>>({});
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const resolve = async (id: number) => {
    const r = (text[id] ?? '').trim();
    if (r.length < 5) return setMsg({ ok: false, text: 'Write what was done (at least 5 characters).' });
    try {
      await api.resolveFinding(id, r);
      setMsg({ ok: true, text: 'Marked resolved.' });
      await list.reload();
    } catch (e) {
      setMsg({ ok: false, text: describeError(e) });
    }
  };

  return (
    <>
      <PageHead title="Reconciliation" lede="Daily comparison of Razorpay, RazorpayX, Dashuri's order tables and the ledger. Safe repairs happen automatically; the rest is listed here." />
      <FinanceNav />
      {msg && <Banner tone={msg.ok ? 'ok' : 'error'}>{msg.text}</Banner>}
      <div className="chips" role="group" aria-label="Filter">
        {(['open', 'resolved'] as const).map((s) => (
          <button key={s} type="button" className="chip" aria-pressed={status === s} onClick={() => setStatus(s)}>
            {s === 'open' ? 'Open' : 'Resolved'}
          </button>
        ))}
      </div>
      <ErrorBanner error={list.error} onRetry={list.reload} />
      {list.loading && !list.data ? (
        <Skeleton rows={3} />
      ) : list.data?.items.length === 0 ? (
        <Banner tone="ok">{status === 'open' ? 'No open findings.' : 'Nothing resolved yet.'}</Banner>
      ) : (
        list.data?.items.map((f) => (
          <section key={f.id} className="card">
            <div className="row" style={{ justifyContent: 'space-between' }}>
              <strong>{f.kind.replace(/_/g, ' ')}</strong>
              <span className="small muted">
                {f.provider} · {formatDateTime(f.created_at)}
              </span>
            </div>
            <p className="small" style={{ margin: 0 }}>{FINDING_HELP[f.kind] ?? 'See details.'}</p>
            <code className="small" style={{ wordBreak: 'break-all' }}>
              {f.reference} {f.details && Object.keys(f.details).length > 0 ? JSON.stringify(f.details) : ''}
            </code>
            {f.resolved_at ? (
              <span className="small">
                <StatusPill value="completed" /> {f.resolution} · {formatDateTime(f.resolved_at)}
              </span>
            ) : (
              has('finance') && (
                <div className="row">
                  <div className="field" style={{ flex: 1, minWidth: 220 }}>
                    <label htmlFor={`rs-${f.id}`}>Resolution</label>
                    <input id={`rs-${f.id}`} value={text[f.id] ?? ''} onChange={(e) => setText({ ...text, [f.id]: e.target.value })} />
                  </div>
                  <button type="button" className="btn btn-outline" style={{ alignSelf: 'flex-end' }} onClick={() => void resolve(f.id)}>
                    Mark resolved
                  </button>
                </div>
              )
            )}
          </section>
        ))
      )}
    </>
  );
}
