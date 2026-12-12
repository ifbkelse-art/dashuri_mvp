import { useState, type FormEvent } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../../auth/AuthContext';
import { Banner, EmptyState, ErrorBanner, PageHead, Pill, Skeleton } from '../../components/ui';
import { formatDateTime, formatNumber, formatRupeesFromPaise } from '../../lib/format';
import { useLoad } from '../../lib/useLoad';
import { FinanceNav, StatusPill, shortId } from './common';

const FILTERS: [string, string][] = [
  ['', 'All'],
  ['credited', 'Paid'],
  ['created', 'Not paid yet'],
  ['failed', 'Failed'],
  ['expired', 'Expired'],
  ['refunded', 'Refunded'],
  ['disputed', 'Disputed'],
];

export function Payments() {
  const { api } = useAuth();
  const [state, setState] = useState('');
  const [reporting, setReporting] = useState('');
  const [query, setQuery] = useState('');
  const [q, setQ] = useState('');
  const list = useLoad(() => api.payments({ state, q, reporting }), [api, state, q, reporting]);
  const search = (e: FormEvent) => {
    e.preventDefault();
    setQ(query.trim());
  };
  return (
    <>
      <PageHead
        title="Razorpay orders"
        lede="Older Razorpay orders (website checkout and the retired in-app flow). Sync and refund them here; Diamonds are credited only after the server confirms the capture."
      />
      <FinanceNav />
      <Banner tone="info">
        Razorpay is dormant. The Android app sells Diamonds through Google Play Billing only, and website checkout is switched off
        (RAZORPAY_WEB_CHECKOUT_ENABLED=false), so no new orders arrive here. Refunds and reconciliation of old orders still work.
      </Banner>
      <form onSubmit={search} className="row" role="search">
        <div className="field" style={{ flex: 1, minWidth: 240 }}>
          <label htmlFor="pay-q">Find an order</label>
          <input id="pay-q" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Order id, Razorpay order or payment id, or user id" />
        </div>
        <button type="submit" className="btn btn-outline" style={{ alignSelf: 'flex-end' }}>
          Search
        </button>
      </form>
      <div className="chips" role="group" aria-label="Filter by state">
        {FILTERS.map(([v, label]) => (
          <button key={v} type="button" className="chip" aria-pressed={state === v} onClick={() => setState(v)}>
            {label}
          </button>
        ))}
      </div>
      <div className="chips" role="group" aria-label="Filter by Google report">
        {[
          ['', 'Any report status'],
          ['overdue', 'Report overdue'],
          ['failed', 'Report failed'],
          ['retrying', 'Report retrying'],
          ['reported', 'Reported'],
        ].map(([v, label]) => (
          <button key={v} type="button" className="chip" aria-pressed={reporting === v} onClick={() => setReporting(v)}>
            {label}
          </button>
        ))}
      </div>
      <ErrorBanner error={list.error} onRetry={list.reload} />
      {list.loading && !list.data ? (
        <Skeleton rows={4} />
      ) : list.data?.items.length === 0 ? (
        <EmptyState title={q || state || reporting ? 'No orders match these filters.' : 'No Razorpay orders.'} hint={q || state || reporting ? 'Clear the search or pick another filter.' : 'New purchases go through Google Play; see Diamond credits.'} />
      ) : (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>Created</th>
                <th>Customer</th>
                <th>Pack</th>
                <th>Amount</th>
                <th>Fee</th>
                <th>State</th>
                <th>Google report</th>
                <th>Order</th>
              </tr>
            </thead>
            <tbody>
              {list.data?.items.map((o) => (
                <tr key={o.order_id}>
                  <td className="num">{formatDateTime(o.created_at)}</td>
                  <td>{o.display_name ?? shortId(o.user_id)}</td>
                  <td>{formatNumber(o.diamonds)} Diamonds</td>
                  <td>{formatRupeesFromPaise(o.amount_paise)}</td>
                  <td>{o.fee_paise == null ? '—' : formatRupeesFromPaise(o.fee_paise)}</td>
                  <td>
                    <span style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
                      <StatusPill value={o.state} />
                      {o.refund_state !== 'none' && <StatusPill value={o.refund_state} />}
                      {o.dispute_state !== 'none' && <Pill tone="danger">Dispute {o.dispute_state}</Pill>}
                      {o.environment === 'test' && <Pill tone="neutral">Test</Pill>}
                    </span>
                  </td>
                  <td>
                    {o.channel === 'web' ? (
                      <Pill tone="neutral">Web</Pill>
                    ) : o.report_overdue ? (
                      <Pill tone="danger">Overdue</Pill>
                    ) : (
                      <StatusPill value={o.report_status} />
                    )}
                  </td>
                  <td>
                    <Link to={`/finance/payments/${encodeURIComponent(o.order_id)}`}>{shortId(o.order_id)}</Link>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  );
}
