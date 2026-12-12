import { useState } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../../auth/AuthContext';
import { Banner, EmptyState, ErrorBanner, PageHead, Pill, Skeleton } from '../../components/ui';
import { describeError } from '../../lib/api';
import { formatDateTime, formatRupeesFromPaise } from '../../lib/format';
import { useLoad } from '../../lib/useLoad';
import { FinanceNav, StatusPill, shortId } from './common';

/**
 * Google Play user choice billing: every Razorpay transaction from the app must
 * be reported to Google within 24 hours (externalTransactions), and refunds too.
 * Transient Google errors retry automatically; rejected reports need a person.
 */
export function PlayReports() {
  const { api, has } = useAuth();
  const [status, setStatus] = useState('overdue');
  const list = useLoad(() => api.playReports(status), [api, status]);
  const [notes, setNotes] = useState<Record<string, string>>({});
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const retry = async (id: string) => {
    const note = (notes[id] ?? '').trim();
    if (note.length < 5) return setMsg({ ok: false, text: 'Write what you fixed (at least 5 characters).' });
    try {
      await api.retryPlayReport(id, note);
      setMsg({ ok: true, text: 'Re-queued and sent again.' });
      await list.reload();
    } catch (e) {
      setMsg({ ok: false, text: describeError(e) });
    }
  };

  return (
    <>
      <PageHead
        title="User-choice reports"
        lede="Razorpay sales made through Google Play's user choice screen must be reported to Google within 24 hours. A sale is fully compliant only once its report is done."
      />
      <FinanceNav />
      <Banner tone="info">
        User choice billing is off (PLAY_ALT_BILLING_ENABLED=false): the app uses Google Play Billing only, so nothing new is reported here. It needs an
        organisation Play account (D-U-N-S) before it can be switched on.
      </Banner>
      {msg && <Banner tone={msg.ok ? 'ok' : 'error'}>{msg.text}</Banner>}
      <div className="chips" role="group" aria-label="Filter">
        {[
          ['overdue', 'Overdue'],
          ['failed', 'Failed'],
          ['retrying', 'Retrying'],
          ['pending', 'Pending'],
          ['reported', 'Reported'],
          ['', 'All'],
        ].map(([v, label]) => (
          <button key={v} type="button" className="chip" aria-pressed={status === v} onClick={() => setStatus(v)}>
            {label}
          </button>
        ))}
      </div>
      <ErrorBanner error={list.error} onRetry={list.reload} />
      {list.loading && !list.data ? (
        <Skeleton rows={3} />
      ) : list.data?.items.length === 0 ? (
        <EmptyState title="Nothing to report." hint={status ? 'No reports with this status.' : undefined} />
      ) : (
        list.data?.items.map((r) => (
          <section key={r.id} className="card">
            <div className="row" style={{ justifyContent: 'space-between' }}>
              <strong>
                {r.kind === 'refund' ? `Refund ${r.refund_id}` : 'Transaction'} ·{' '}
                <Link to={`/finance/payments/${encodeURIComponent(r.order_id)}`}>{shortId(r.order_id)}</Link>
                {r.amount_paise != null ? ` · ${formatRupeesFromPaise(r.amount_paise)}` : ''}
              </strong>
              <span style={{ display: 'flex', gap: 4 }}>
                {r.overdue && <Pill tone="danger">Overdue</Pill>}
                <StatusPill value={r.status} />
              </span>
            </div>
            <span className="small muted">
              Due {formatDateTime(r.due_at)} · {r.attempts} attempt{r.attempts === 1 ? '' : 's'}
              {r.status === 'retrying' ? ` · next try ${formatDateTime(r.next_attempt_at)}` : ''}
              {r.reported_at ? ` · reported ${formatDateTime(r.reported_at)}` : ''}
              {r.google_transaction_state ? ` · Google: ${r.google_transaction_state}` : ''}
            </span>
            {r.last_error && <code className="small" style={{ wordBreak: 'break-all' }}>{r.last_error}</code>}
            {r.status === 'failed' && has('finance') && (
              <div className="row">
                <div className="field" style={{ flex: 1, minWidth: 220 }}>
                  <label htmlFor={`pr-${r.id}`}>What did you fix?</label>
                  <input id={`pr-${r.id}`} value={notes[r.id] ?? ''} onChange={(e) => setNotes({ ...notes, [r.id]: e.target.value })} />
                </div>
                <button type="button" className="btn btn-primary" style={{ alignSelf: 'flex-end' }} onClick={() => void retry(r.id)}>
                  Send again
                </button>
              </div>
            )}
          </section>
        ))
      )}
    </>
  );
}
