import { useState } from 'react';
import { useAuth } from '../../auth/AuthContext';
import { ErrorBanner, PageHead, Skeleton } from '../../components/ui';
import { formatDateTime, humanizeAction } from '../../lib/format';
import { useLoad } from '../../lib/useLoad';
import { FinanceNav, StatusPill, shortId } from './common';

export function Activity() {
  const { api } = useAuth();
  const [outcome, setOutcome] = useState('');
  const hooks = useLoad(() => api.webhookEvents({ outcome }), [api, outcome]);
  const audit = useLoad(() => api.financeAudit(), [api]);
  return (
    <>
      <PageHead title="Webhooks and audit" lede="Every verified webhook from Razorpay and RazorpayX, and every money-related action by staff, providers and jobs." />
      <FinanceNav />
      <section className="card">
        <h2>Webhooks</h2>
        <div className="chips" role="group" aria-label="Filter by outcome">
          {[
            ['', 'All'],
            ['error', 'Errors'],
            ['pending', 'Not finished'],
            ['applied', 'Applied'],
            ['ignored', 'Ignored'],
          ].map(([v, label]) => (
            <button key={v} type="button" className="chip" aria-pressed={outcome === v} onClick={() => setOutcome(v)}>
              {label}
            </button>
          ))}
        </div>
        <ErrorBanner error={hooks.error} onRetry={hooks.reload} />
        {hooks.loading && !hooks.data ? (
          <Skeleton rows={3} />
        ) : hooks.data?.items.length === 0 ? (
          <p className="muted" style={{ margin: 0 }}>No webhooks yet.</p>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Received</th>
                  <th>Provider</th>
                  <th>Event</th>
                  <th>Entity</th>
                  <th>Deliveries</th>
                  <th>Outcome</th>
                </tr>
              </thead>
              <tbody>
                {hooks.data?.items.map((w) => (
                  <tr key={w.id}>
                    <td>{formatDateTime(w.received_at)}</td>
                    <td>{w.provider === 'razorpayx' ? 'RazorpayX' : 'Razorpay'}</td>
                    <td>{w.event_type}</td>
                    <td>{shortId(w.entity_id)}</td>
                    <td>{w.attempts}</td>
                    <td title={w.error ?? undefined}>
                      <StatusPill value={w.outcome ?? 'pending'} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
      <section className="card">
        <h2>Finance audit log</h2>
        <ErrorBanner error={audit.error} onRetry={audit.reload} />
        {audit.loading && !audit.data ? (
          <Skeleton rows={4} />
        ) : (
          audit.data?.items.map((a, i) => (
            <div key={i} className="small" style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <span className="muted">{formatDateTime(a.at)}</span>
              <strong>{humanizeAction(a.action)}</strong>
              <span>
                by {a.actor_name ?? (a.actor.startsWith('provider:') ? a.actor.slice(9) : a.actor.startsWith('system:') ? 'system' : shortId(a.actor))}
              </span>
              {a.target && <span className="muted">on {shortId(a.target)}</span>}
              {a.reason && <span>“{a.reason}”</span>}
            </div>
          ))
        )}
      </section>
    </>
  );
}
