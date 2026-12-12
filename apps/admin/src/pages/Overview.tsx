import { Link } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { useCounts } from '../components/Layout';
import { EmptyState, ErrorBanner, PageHead, Skeleton } from '../components/ui';
import { PAYOUT_FEE_PERCENT, UNVERIFIED_CALL_LIMIT, formatDateTime, humanizeAction } from '../lib/format';
import { useLoad } from '../lib/useLoad';

function greeting(d = new Date()): string {
  const h = Number(d.toLocaleString('en-IN', { timeZone: 'Asia/Kolkata', hour: 'numeric', hour12: false }));
  return h < 12 ? 'Good morning' : h < 17 ? 'Good afternoon' : 'Good evening';
}

export function Overview() {
  const { api, has } = useAuth();
  const { counts } = useCounts();
  const reviewer = has('moderator', 'admin');
  const finance = has('finance', 'admin');
  const isAdmin = has('admin');
  const audit = useLoad(() => (isAdmin ? api.audit(12) : Promise.resolve({ items: [] })), [api, isAdmin]);
  // Suspended accounts (strikes or staff). A failure just leaves the card empty.
  const suspended = useLoad(() => (reviewer ? api.moderationUsers(true).then((r) => r.items.length).catch(() => null) : Promise.resolve(null)), [api, reviewer]);

  const stat = (to: string, label: string, value: number | null, hint: string) => (
    <Link to={to} className="stat">
      <span className="label">{label}</span>
      <span className="value">{value ?? '—'}</span>
      <span className="hint">{hint}</span>
    </Link>
  );

  return (
    <>
      <PageHead title={greeting()} lede="What needs a decision. Counts update when you open a page or decide something." />
      {reviewer && (
        <section aria-label="Queues" className="grid-stats">
          {stat('/hosts', 'Verification requests', counts.hosts, 'Face video and live photo to check')}
          {stat('/photos', 'Profile photos to review', counts.photos, counts.photos === null ? 'Open the queue to see new photos' : 'Hidden from customers until approved')}
          {stat('/reports', 'Open reports and appeals', counts.reports, 'Highest severity first')}
          {stat('/moderation?tab=suspended', 'Suspended accounts', suspended.data ?? null, 'By strikes or by staff')}
        </section>
      )}
      <div className="row">
        <section className="card col-2">
          <h2>How Dashuri works now</h2>
          <ul className="list rules-list">
            <li>
              <strong>Buying:</strong> Google Play Billing only. Razorpay is dormant (old orders can still be refunded).
            </li>
            <li>
              <strong>Hosting:</strong> open to anyone 18+, no approval. Unverified hosts get {UNVERIFIED_CALL_LIMIT} calls; the Verified badge needs a face
              video and a live photo.
            </li>
            <li>
              <strong>Prices:</strong> set by level, 600 to 2,400 Diamonds/min. Hosts can't change them.
            </li>
            <li>
              <strong>Safety:</strong> every violation is a strike; 5 active strikes suspend the account automatically.
            </li>
            <li>
              <strong>Payouts:</strong> Verified Hosts only, paid by UPI or bank with a UTR. {PAYOUT_FEE_PERCENT}% processing fee, no TDS.
            </li>
            <li>
              <strong>Profiles:</strong> age comes from the declared date of birth; gender is set at sign-up and can't be changed.
            </li>
          </ul>
          {finance && (
            <Link to="/finance" className="small" style={{ fontWeight: 700 }}>
              Open Finance →
            </Link>
          )}
        </section>
        {isAdmin && (
          <section className="card col-3">
            <h2>Recent decisions (audit log)</h2>
            {audit.loading && !audit.data ? (
              <Skeleton rows={4} />
            ) : audit.error ? (
              <ErrorBanner error={audit.error} onRetry={audit.reload} />
            ) : audit.data && audit.data.items.length === 0 ? (
              <EmptyState bare title="Nothing recorded yet." hint="Staff decisions appear here with the reason given." />
            ) : (
              <ul className="list">
                {audit.data?.items.map((e, i) => (
                  <li key={i} style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                    <span>
                      <strong>{e.actor_name ?? e.actor}</strong> · {humanizeAction(e.action)}
                      {e.target_name ? (
                        <>
                          {' '}
                          · <strong>{e.target_name}</strong>
                        </>
                      ) : null}
                    </span>
                    <span className="muted">
                      {formatDateTime(e.at)}
                      {e.reason ? ` · reason: ${e.reason}` : ''}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </section>
        )}
      </div>
    </>
  );
}
