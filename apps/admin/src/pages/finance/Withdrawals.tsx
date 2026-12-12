import { useState } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../../auth/AuthContext';
import { EmptyState, ErrorBanner, PageHead, Pill, Skeleton } from '../../components/ui';
import { PAYOUT_FEE_PERCENT, formatDateTime, formatNumber, formatRupeesFromPaise } from '../../lib/format';
import { useLoad } from '../../lib/useLoad';
import { FinanceNav, StatusPill } from './common';

const FILTERS: [string, string][] = [
  ['requested', 'Awaiting review'],
  ['attention', 'Needs attention'],
  ['processing', 'Processing'],
  ['paid', 'Paid'],
  ['', 'All'],
];

export function Withdrawals() {
  const { api } = useAuth();
  const [status, setStatus] = useState('requested');
  const list = useLoad(() => api.withdrawals({ status }), [api, status]);
  return (
    <>
      <PageHead
        title="Withdrawals"
        lede={`Only Verified Hosts can withdraw. Beans are reserved when the host asks; after approval, finance pays the net amount by UPI or bank transfer and records the UTR. A ${PAYOUT_FEE_PERCENT}% processing fee is kept; no TDS.`}
      />
      <FinanceNav />
      <div className="chips" role="group" aria-label="Filter by status">
        {FILTERS.map(([v, label]) => (
          <button key={v} type="button" className="chip" aria-pressed={status === v} onClick={() => setStatus(v)}>
            {label}
          </button>
        ))}
      </div>
      <ErrorBanner error={list.error} onRetry={list.reload} />
      {list.loading && !list.data ? (
        <Skeleton rows={4} />
      ) : list.data?.items.length === 0 ? (
        <EmptyState title={status ? 'No withdrawals with this status.' : 'No withdrawals yet.'} />
      ) : (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>Requested</th>
                <th>Host</th>
                <th className="num">Beans</th>
                <th className="num">Gross</th>
                <th className="num">Fee ({PAYOUT_FEE_PERCENT}%)</th>
                <th className="num">Pay (net)</th>
                <th>Destination</th>
                <th>Checks</th>
                <th>Status</th>
              </tr>
            </thead>
            <tbody>
              {list.data?.items.map((w) => (
                <tr key={w.id}>
                  <td>
                    <Link to={`/finance/withdrawals/${w.id}`}>{formatDateTime(w.requested_at)}</Link>
                  </td>
                  <td>{w.host_name ?? w.host_id}</td>
                  <td className="num">{formatNumber(w.beans)}</td>
                  <td className="num">{formatRupeesFromPaise(w.amount_paise)}</td>
                  <td className="num">{formatRupeesFromPaise(w.fee_paise)}</td>
                  <td className="num">
                    <strong>{formatRupeesFromPaise(w.amount_paise - w.tds_paise - w.fee_paise)}</strong>
                  </td>
                  <td>{w.method === 'vpa' ? w.vpa : w.account_last4 ? `Bank ••${w.account_last4}` : '—'}</td>
                  <td>
                    <span style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
                      <Pill tone={w.payout_verified ? 'ok' : 'danger'}>{w.payout_verified ? 'Bank verified' : 'Bank not verified'}</Pill>
                      {w.account_status !== 'active' && <Pill tone="danger">Account {w.account_status}</Pill>}
                    </span>
                  </td>
                  <td>
                    <StatusPill value={w.status} />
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
