import { useState, type FormEvent } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useAuth } from '../../auth/AuthContext';
import { Banner, ErrorBanner, PageHead, Pill, Skeleton } from '../../components/ui';
import { describeError } from '../../lib/api';
import { formatDateTime, formatNumber, formatRupeesFromPaise, humanizeAction } from '../../lib/format';
import { useLoad } from '../../lib/useLoad';
import { FinanceNav, StatusPill, shortId } from './common';

export function PaymentDetail() {
  const { orderId = '' } = useParams();
  const { api, has } = useAuth();
  const d = useLoad(() => api.payment(orderId), [api, orderId]);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [showRefund, setShowRefund] = useState(false);
  const [rupees, setRupees] = useState('');
  const [reason, setReason] = useState('');
  const canAct = has('finance');

  const run = async (fn: () => Promise<unknown>, ok: string) => {
    setBusy(true);
    setMsg(null);
    try {
      await fn();
      setMsg({ ok: true, text: ok });
      await d.reload();
    } catch (e) {
      setMsg({ ok: false, text: describeError(e) });
    } finally {
      setBusy(false);
    }
  };

  const refund = (e: FormEvent) => {
    e.preventDefault();
    const paise = rupees.trim() === '' ? 0 : Math.round(Number(rupees) * 100);
    if (Number.isNaN(paise) || paise < 0) return setMsg({ ok: false, text: 'Enter an amount in rupees, or leave it empty for a full refund.' });
    if (reason.trim().length < 5) return setMsg({ ok: false, text: 'Write the reason for the refund (at least 5 characters).' });
    void run(async () => {
      await api.refundPayment(orderId, reason.trim(), paise);
      setShowRefund(false);
      setRupees('');
      setReason('');
    }, 'Refund sent to Razorpay. Unspent Diamonds are removed once Razorpay reports it processed.');
  };

  const o = d.data?.order;
  return (
    <>
      <PageHead title="Payment" lede={o ? `${formatNumber(o.diamonds)} Diamonds for ${formatRupeesFromPaise(o.amount_paise)}` : undefined} aside={<Link to="/finance/payments">All payments</Link>} />
      <FinanceNav />
      {msg && <Banner tone={msg.ok ? 'ok' : 'error'}>{msg.text}</Banner>}
      <ErrorBanner error={d.error} onRetry={d.reload} />
      {d.loading && !d.data ? (
        <Skeleton rows={5} />
      ) : o && d.data ? (
        <>
          <section className="card">
            <div className="row" style={{ justifyContent: 'space-between' }}>
              <span style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                <StatusPill value={o.state} />
                {o.refund_state !== 'none' && <StatusPill value={o.refund_state} />}
                {o.dispute_state !== 'none' && <Pill tone="danger">Dispute {o.dispute_state}</Pill>}
                <Pill tone="neutral">{o.environment === 'live' ? 'Live' : 'Test mode'}</Pill>
                <Pill tone="info">{o.channel === 'play_user_choice' ? 'Play user choice' : 'Web'}</Pill>
              </span>
              {canAct && (
                <span style={{ display: 'flex', gap: 8 }}>
                  <button type="button" className="btn btn-outline" disabled={busy} onClick={() => void run(() => api.syncPayment(orderId), 'Re-read from Razorpay.')}>
                    Sync with Razorpay
                  </button>
                  {o.state === 'credited' && o.refund_state !== 'full' && (
                    <button type="button" className="btn btn-danger-outline" disabled={busy} onClick={() => setShowRefund((v) => !v)} aria-expanded={showRefund}>
                      Refund
                    </button>
                  )}
                </span>
              )}
            </div>
            <dl className="small" style={{ display: 'grid', gridTemplateColumns: 'max-content 1fr', gap: '6px 16px', margin: 0 }}>
              <dt className="muted">Customer</dt>
              <dd style={{ margin: 0 }}>{o.display_name ?? o.user_id}</dd>
              <dt className="muted">Our order</dt>
              <dd style={{ margin: 0 }}>{o.order_id}</dd>
              <dt className="muted">Razorpay order</dt>
              <dd style={{ margin: 0 }}>{o.provider_order_id ?? '—'}</dd>
              <dt className="muted">Paid by</dt>
              <dd style={{ margin: 0 }}>{o.paid_payment_id ?? '—'} {o.method ? `(${o.method})` : ''}</dd>
              <dt className="muted">Gateway fee</dt>
              <dd style={{ margin: 0 }}>
                {o.fee_paise == null ? '—' : `${formatRupeesFromPaise(o.fee_paise)} (incl. GST ${formatRupeesFromPaise(o.tax_paise ?? 0)})`}
              </dd>
              <dt className="muted">Refunded</dt>
              <dd style={{ margin: 0 }}>{formatRupeesFromPaise(o.refunded_paise)}</dd>
              <dt className="muted">Ledger entry</dt>
              <dd style={{ margin: 0 }}>{d.data.ledger_entry_id ?? 'not credited'}</dd>
              <dt className="muted">Created / credited</dt>
              <dd style={{ margin: 0 }}>
                {formatDateTime(o.created_at)} / {formatDateTime(o.credited_at)}
              </dd>
              {o.failure_reason && (
                <>
                  <dt className="muted">Failure</dt>
                  <dd style={{ margin: 0 }}>{o.failure_reason.replace(/_/g, ' ')}</dd>
                </>
              )}
            </dl>
            {showRefund && (
              <form onSubmit={refund} className="card" style={{ background: 'var(--muted-surface)', border: 0 }} noValidate>
                <p className="small" style={{ margin: 0 }}>
                  Refunds go back to the customer's payment method. Diamonds still unspent are removed when Razorpay confirms the refund; Diamonds already spent
                  can't be taken back and are recorded as a shortfall. Partial refunds don't change Diamonds automatically.
                </p>
                <div className="field">
                  <label htmlFor="rf-amount">Amount in ₹ (empty = everything not yet refunded)</label>
                  <input id="rf-amount" inputMode="decimal" value={rupees} onChange={(e) => setRupees(e.target.value)} />
                </div>
                <div className="field">
                  <label htmlFor="rf-reason">Reason (kept in the audit log)</label>
                  <textarea id="rf-reason" rows={2} maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)} />
                </div>
                <button type="submit" className="btn btn-primary" style={{ alignSelf: 'flex-start' }} disabled={busy}>
                  {busy ? 'Sending…' : 'Send refund'}
                </button>
              </form>
            )}
          </section>

          <section className="card">
            <h2>Payment attempts</h2>
            {d.data.payments.length === 0 ? (
              <p className="muted" style={{ margin: 0 }}>Razorpay has no payment for this order yet.</p>
            ) : (
              d.data.payments.map((p) => (
                <div key={p.payment_id} className="row small" style={{ justifyContent: 'space-between' }}>
                  <span>
                    {p.payment_id} · {p.method ?? '—'} · {formatRupeesFromPaise(p.amount_paise)}
                    {p.error_reason ? ` · ${p.error_reason.replace(/_/g, ' ')}` : ''}
                  </span>
                  <StatusPill value={p.status} />
                </div>
              ))
            )}
          </section>

          {o.channel === 'play_user_choice' && (
            <section className="card">
              <h2>Google Play user choice reports</h2>
              <p className="small muted" style={{ margin: 0 }}>
                Billing state: {o.billing_state ?? '—'}. Google must receive each transaction within 24 hours of payment, and each refund.
              </p>
              {d.data.play_reports.length === 0 ? (
                <p className="muted" style={{ margin: 0 }}>Nothing queued yet (the order is not paid).</p>
              ) : (
                d.data.play_reports.map((r) => (
                  <div key={r.id} className="row small" style={{ justifyContent: 'space-between' }}>
                    <span>
                      {r.kind === 'refund' ? `Refund ${r.refund_id}` : 'Transaction'} · due {formatDateTime(r.due_at)} · {r.attempts} attempt
                      {r.attempts === 1 ? '' : 's'}
                      {r.reported_at ? ` · reported ${formatDateTime(r.reported_at)}` : ''}
                      {r.last_error ? ` · ${r.last_error}` : ''}
                    </span>
                    {r.overdue ? <Pill tone="danger">Overdue</Pill> : <StatusPill value={r.status} />}
                  </div>
                ))
              )}
            </section>
          )}

          {(d.data.refunds.length > 0 || d.data.disputes.length > 0) && (
            <section className="card">
              <h2>Refunds and disputes</h2>
              {d.data.refunds.map((r) => (
                <div key={r.refund_id} className="row small" style={{ justifyContent: 'space-between' }}>
                  <span>
                    Refund {formatRupeesFromPaise(r.amount_paise)} · {r.initiated_by === 'provider' ? 'from Razorpay dashboard' : 'by staff'} ·{' '}
                    {formatDateTime(r.created_at)} {r.reason ? `· ${r.reason}` : ''}
                  </span>
                  <StatusPill value={r.status} />
                </div>
              ))}
              {d.data.disputes.map((x) => (
                <div key={x.dispute_id} className="row small" style={{ justifyContent: 'space-between' }}>
                  <span>
                    Dispute {formatRupeesFromPaise(x.amount_paise)} · {x.reason_code ?? '—'} · respond by {formatDateTime(x.respond_by)}
                  </span>
                  <StatusPill value={x.status} />
                </div>
              ))}
            </section>
          )}

          <section className="card">
            <h2>History</h2>
            {[...d.data.audit].map((a, i) => (
              <div key={`a${i}`} className="small">
                {formatDateTime(a.at)} · {humanizeAction(a.action)} · {a.actor.startsWith('provider:') ? 'Razorpay' : a.actor.startsWith('system:') ? 'system' : shortId(a.actor)}
              </div>
            ))}
            {d.data.webhooks.map((w) => (
              <div key={`w${w.id}`} className="small muted">
                {formatDateTime(w.received_at)} · webhook {w.event_type} · {w.outcome ?? 'processing'}
                {w.attempts > 1 ? ` · ${w.attempts} deliveries` : ''}
              </div>
            ))}
          </section>
        </>
      ) : null}
    </>
  );
}
