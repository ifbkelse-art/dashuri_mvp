import { useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { Avatar, Banner, EmptyState, ErrorBanner, PageHead, Pill, Skeleton, TabList, verificationTone } from '../components/ui';
import { UNVERIFIED_CALL_LIMIT, ageGender, formatDateTime, formatNumber, levelPrice, verificationLabels } from '../lib/format';
import type { VerificationStatus } from '../lib/types';
import { useLoad } from '../lib/useLoad';

type Tab = 'verified' | 'new';
type Filter = 'open' | 'approved' | 'rejected' | 'suspended' | 'all';

const OPEN: VerificationStatus[] = ['submitted', 'under_review', 'info_required'];
const FILTERS: [Filter, string][] = [
  ['open', 'Needs a decision'],
  ['approved', 'Verified'],
  ['rejected', 'Rejected'],
  ['suspended', 'Suspended or revoked'],
  ['all', 'All'],
];
const EMPTY: Record<Filter, string> = {
  open: 'No verification requests are waiting.',
  approved: 'No Verified Hosts yet.',
  rejected: 'No rejected requests.',
  suspended: 'No suspended or revoked hosts.',
  all: 'No verification requests yet.',
};

/**
 * Verified Hosts. Hosting is open: anyone 18+ can host without approval.
 * The Verified badge needs a face video and an in-app live photo; it lifts
 * the 5-call limit and allows withdrawals. The legacy approval queue
 * (HOST_APPROVAL_REQUIRED) only appears if it has entries.
 */
export function Hosts() {
  const { api } = useAuth();
  const [params, setParams] = useSearchParams();
  const [filter, setFilter] = useState<Filter>('open');

  const verifications = useLoad(async () => {
    if (filter === 'open') {
      const r = await api.verificationQueue();
      return r.items.filter((i) => OPEN.includes(i.status));
    }
    if (filter === 'suspended') {
      const [s, r] = await Promise.all([api.verificationQueue('suspended'), api.verificationQueue('revoked')]);
      return [...s.items, ...r.items];
    }
    if (filter === 'all') {
      const all = await Promise.all(
        (['submitted', 'under_review', 'info_required', 'approved', 'rejected', 'suspended', 'revoked'] as VerificationStatus[]).map((s) =>
          api.verificationQueue(s),
        ),
      );
      return all.flatMap((r) => r.items);
    }
    return (await api.verificationQueue(filter)).items;
  }, [api, filter]);
  const applications = useLoad(() => api.hostApplications(), [api]);
  const legacy = applications.data?.items ?? [];
  const tab: Tab = params.get('tab') === 'new' && legacy.length > 0 ? 'new' : 'verified';

  const setTab = (t: Tab) => setParams(t === 'new' ? { tab: 'new' } : {});
  const vCount = verifications.data && filter === 'open' ? verifications.data.length : undefined;

  return (
    <>
      <PageHead
        title="Verified Hosts"
        lede={`Anyone 18+ can host without approval. Unverified hosts get ${UNVERIFIED_CALL_LIMIT} connected calls in their lifetime, then are hidden until verified. Verified Hosts have no call limit and can withdraw earnings.`}
      />
      {legacy.length > 0 && (
        <TabList<Tab>
          label="Request type"
          value={tab}
          onChange={setTab}
          tabs={[
            { id: 'verified', label: <>Verification requests{vCount !== undefined && <span className="tab-count">{vCount}</span>}</> },
            { id: 'new', label: <>Legacy approvals<span className="tab-count">{legacy.filter((a) => a.state === 'kyc_pending').length}</span></> },
          ]}
        />
      )}

      {tab === 'verified' ? (
        <>
          <div className="toolbar">
            <div className="chips" role="group" aria-label="Filter by status">
              {FILTERS.map(([id, label]) => (
                <button key={id} type="button" className="chip" aria-pressed={filter === id} onClick={() => setFilter(id)}>
                  {label}
                </button>
              ))}
            </div>
            <span className="small muted">Oldest first · the badge needs a face video and a live photo</span>
          </div>
          <ErrorBanner error={verifications.error} onRetry={verifications.reload} />
          <div className="table-wrap">
            {verifications.loading && !verifications.data ? (
              <div className="pad">
                <Skeleton rows={4} />
              </div>
            ) : verifications.data && verifications.data.length === 0 ? (
              <EmptyState bare title={EMPTY[filter]} hint={filter === 'open' ? 'New requests appear here when a host submits a face video and live photo.' : undefined} />
            ) : verifications.data ? (
              <table>
                <caption className="sr-only">Verification requests</caption>
                <thead>
                  <tr>
                    <th scope="col">Host</th>
                    <th scope="col">Age · gender</th>
                    <th scope="col">Level · price</th>
                    <th scope="col">Status</th>
                    <th scope="col">Submitted</th>
                    <th scope="col" className="col-action">
                      <span className="sr-only">Action</span>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {verifications.data.map((v) => (
                    <tr key={v.application_id}>
                      <td>
                        <div className="person">
                          <Avatar name={v.display_name} />
                          <strong>{v.display_name || 'Unnamed host'}</strong>
                        </div>
                      </td>
                      <td>
                        {v.age != null && v.age < 18 ? <Pill tone="danger">{ageGender(v.age, v.gender)} · under 18</Pill> : ageGender(v.age, v.gender)}
                      </td>
                      <td className="num">
                        L{v.level} · {formatNumber(levelPrice(v.level))}/min
                      </td>
                      <td>
                        <Pill tone={verificationTone(v.status)}>{verificationLabels[v.status] ?? v.status}</Pill>
                      </td>
                      <td className="muted">{formatDateTime(v.submitted_at)}</td>
                      <td className="col-action">
                        <Link className="btn btn-outline btn-sm" to={`/hosts/${v.host_id}/verification`}>
                          Review<span className="sr-only"> {v.display_name}</span>
                        </Link>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            ) : null}
          </div>
        </>
      ) : (
        <>
          <Banner tone="info">
            Legacy host approvals. Hosting is open now, so this queue only fills if host approval is switched back on (HOST_APPROVAL_REQUIRED). No ID
            proof is collected.
          </Banner>
          <ErrorBanner error={applications.error} onRetry={applications.reload} />
          <div className="table-wrap">
            <table>
              <caption className="sr-only">Legacy host approvals</caption>
              <thead>
                <tr>
                  <th scope="col">Applicant</th>
                  <th scope="col">City</th>
                  <th scope="col">Stage</th>
                  <th scope="col">Applied</th>
                  <th scope="col" className="col-action">
                    <span className="sr-only">Action</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {legacy.map((a) => (
                  <tr key={a.user_id}>
                    <td>
                      <div className="person">
                        <Avatar name={a.display_name} />
                        <strong>{a.display_name ?? 'Unnamed'}</strong>
                      </div>
                    </td>
                    <td>{a.city ?? '—'}</td>
                    <td>
                      <Pill tone={a.state === 'kyc_pending' ? 'brand' : 'neutral'}>{a.state === 'kyc_pending' ? 'Ready to decide' : 'Not started'}</Pill>
                    </td>
                    <td className="muted">{formatDateTime(a.applied_at)}</td>
                    <td className="col-action">
                      <Link className="btn btn-outline btn-sm" to={`/hosts/${a.user_id}/activation`}>
                        Review<span className="sr-only"> {a.display_name}</span>
                      </Link>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </>
  );
}
