import { useState } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../../auth/AuthContext';
import { EmptyState, ErrorBanner, PageHead, Pill, Skeleton } from '../../components/ui';
import { formatDateTime, formatNumber, formatRupeesFromPaise } from '../../lib/format';
import { useLoad } from '../../lib/useLoad';
import { FinanceNav, StatusPill, providerLabel, shortId } from './common';

/** Every Diamond credit, whichever provider was used. Both providers credit the same ledger. */
export function Credits() {
  const { api } = useAuth();
  const [provider, setProvider] = useState('');
  const list = useLoad(() => api.credits({ provider }), [api, provider]);
  return (
    <>
      <PageHead title="Diamond credits" lede="Every purchase that added Diamonds, with its provider ids and ledger entry. New purchases come from Google Play Billing; Razorpay rows are older orders." />
      <FinanceNav />
      <div className="chips" role="group" aria-label="Filter by provider">
        {[
          ['', 'All providers'],
          ['google_play', 'Google Play'],
          ['razorpay', 'Razorpay (older orders)'],
        ].map(([v, label]) => (
          <button key={v} type="button" className="chip" aria-pressed={provider === v} onClick={() => setProvider(v)}>
            {label}
          </button>
        ))}
      </div>
      <ErrorBanner error={list.error} onRetry={list.reload} />
      {list.loading && !list.data ? (
        <Skeleton rows={4} />
      ) : list.data?.items.length === 0 ? (
        <EmptyState title={provider ? 'No credits from this provider.' : 'No credits yet.'} hint="A credit appears here once Google Play confirms a purchase." />
      ) : (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>When</th>
                <th>Customer</th>
                <th>Provider</th>
                <th>Diamonds</th>
                <th>Price</th>
                <th>Provider id</th>
                <th>Status</th>
                <th>Ledger</th>
              </tr>
            </thead>
            <tbody>
              {list.data?.items.map((c) => (
                <tr key={c.purchase_id}>
                  <td>{formatDateTime(c.created_at)}</td>
                  <td>{c.display_name ?? shortId(c.user_id)}</td>
                  <td>
                    <Pill tone={c.provider === 'google_play' ? 'info' : 'brand'}>{providerLabel[c.provider] ?? c.provider}</Pill>
                  </td>
                  <td>{formatNumber(c.diamonds)}</td>
                  <td>{c.price_paise == null ? '—' : formatRupeesFromPaise(c.price_paise)}</td>
                  <td>
                    {c.order_id ? (
                      <Link to={`/finance/payments/${encodeURIComponent(c.order_id)}`}>{shortId(c.provider_order_id)}</Link>
                    ) : (
                      shortId(c.provider_order_id)
                    )}
                  </td>
                  <td>
                    <span style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
                      <StatusPill value={c.state === 'reversed' ? 'reversed' : 'credited'} />
                      {c.report_status && <StatusPill value={c.report_status} />}
                    </span>
                  </td>
                  <td>{shortId(c.ledger_entry_id)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  );
}
