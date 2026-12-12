import { useState } from 'react';
import { useParams } from 'react-router-dom';
import { MediaThumb, guessKind, useMedia } from '../components/MediaViewer';
import { useAuth } from '../auth/AuthContext';
import { useCounts } from '../components/Layout';
import { AccountPill, Avatar, BackLink, Banner, ErrorBanner, Pill, Skeleton, useTitle, verificationTone } from '../components/ui';
import { describeError } from '../lib/api';
import {
  UNVERIFIED_CALL_LIMIT,
  evidenceLabels,
  formatDateTime,
  formatNumber,
  genderLabels,
  humanizeAction,
  levelPrice,
  reasonRequired,
  verificationActions,
  verificationLabels,
} from '../lib/format';
import type { EvidenceAccess, VerificationAction } from '../lib/types';
import { useLoad } from '../lib/useLoad';

const ACTION_COPY: Record<VerificationAction, { label: string; kind: 'primary' | 'danger' | 'plain'; reason: string; hint: string; done: string }> = {
  start_review: { label: 'Start review', kind: 'plain', reason: 'Note (optional)', hint: 'Anything for other reviewers', done: 'Marked under review. Other staff see that it is being handled.' },
  request_info: { label: 'Request info', kind: 'plain', reason: 'What should the host send again? (shown to the host)', hint: 'e.g. The face video is too dark. Please record again in good light.', done: 'Request sent. The host sees your message in the app and can resubmit.' },
  approve: { label: 'Approve', kind: 'primary', reason: 'Reason (recorded)', hint: 'e.g. Face video and live photo match the profile photos', done: `Approved. The Verified badge is live, the ${UNVERIFIED_CALL_LIMIT}-call limit no longer applies and the host can withdraw earnings.` },
  reject: { label: 'Reject', kind: 'danger', reason: 'Reason shown to the host (required)', hint: 'e.g. Face not visible in the video', done: 'Rejected. The host has been told why and can apply again.' },
  under_age: { label: 'Under 18', kind: 'danger', reason: 'What shows they are under 18? (required)', hint: 'e.g. Face video shows a child of about 15', done: 'Rejected and the account is suspended. They can appeal.' },
  suspend: { label: 'Suspend', kind: 'danger', reason: 'Why suspend? (required)', hint: 'e.g. Under investigation for a report', done: `Suspended. The badge is hidden, withdrawals are blocked and the ${UNVERIFIED_CALL_LIMIT}-call limit applies again. The host was notified.` },
  reinstate: { label: 'Reinstate', kind: 'plain', reason: 'Why reinstate? (required)', hint: 'e.g. Investigation closed, no violation', done: 'Reinstated. The badge is back and the host can withdraw again.' },
  revoke: { label: 'Revoke', kind: 'danger', reason: 'Why revoke? (required)', hint: 'e.g. The evidence belongs to someone else', done: 'Verification revoked. The badge is removed, withdrawals are blocked and the host was notified.' },
};

export function HostReview() {
  const { hostId = '' } = useParams();
  const { api, staff } = useAuth();
  const { refresh: refreshCounts } = useCounts();
  const detail = useLoad(() => api.verification(hostId), [api, hostId]);
  const profile = useLoad(() => api.profile(hostId).catch(() => null), [api, hostId]);
  const names = useLoad(async () => {
    const ids = new Set<string>();
    for (const h of detail.data?.history ?? []) if (/^[0-9a-f-]{36}$/i.test(h.actor)) ids.add(h.actor);
    const r = await api.userNames([...ids]);
    return Object.fromEntries(r.items.map((n) => [n.user_id, n.display_name]));
  }, [api, detail.data]);

  const [pick, setPick] = useState<VerificationAction | null>(null);
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null);
  const [links, setLinks] = useState<Record<string, EvidenceAccess>>({});
  const [linkError, setLinkError] = useState<string | null>(null);

  const d = detail.data;
  const name = profile.data?.display_name ?? 'Host';
  const self = staff?.user_id === hostId;
  const actions = d ? verificationActions[d.status] ?? [] : [];
  const p = profile.data;
  useTitle(p ? `${name} (verification)` : 'Verification');
  const minor = p?.age != null && p.age < 18;
  const copy = pick ? ACTION_COPY[pick] : null;
  const needsReason = pick ? reasonRequired.has(pick) || pick === 'request_info' : false;

  const confirm = async () => {
    if (!pick || !copy) return;
    if (needsReason && !reason.trim()) {
      setResult({ ok: false, text: 'Please write a reason first.' });
      return;
    }
    setBusy(true);
    setResult(null);
    try {
      const text = reason.trim();
      await api.verificationAction(hostId, pick, text, pick === 'request_info' ? text : undefined);
      setResult({ ok: true, text: copy.done });
      setPick(null);
      setReason('');
      await detail.reload();
      refreshCounts();
    } catch (e) {
      setResult({ ok: false, text: describeError(e) });
    } finally {
      setBusy(false);
    }
  };

  const showMedia = useMedia();
  const openEvidence = async (id: string, kind: string) => {
    setLinkError(null);
    try {
      // A fresh 5-minute link each time; opened inside the app.
      const a = await api.evidenceAccess(hostId, id);
      setLinks((l) => ({ ...l, [id]: a }));
      const media = kind === 'face_video' ? 'video' : kind === 'live_photo' ? 'image' : guessKind(a.url);
      showMedia([{ kind: media, url: a.url, title: `${name} · ${evidenceLabels[kind] ?? kind}` }]);
    } catch (e) {
      setLinkError(describeError(e));
    }
  };

  return (
    <>
      <BackLink to="/hosts">Verified Hosts</BackLink>
      <ErrorBanner error={detail.error} onRetry={detail.reload} />
      {detail.loading && !d ? (
        <Skeleton rows={6} />
      ) : d ? (
        <>
          <header className="detail-head">
            <Avatar name={name} large />
            <div className="detail-head-text">
              <h1>
                {name}
                {p?.age != null && <span className="detail-age">, {p.age}</span>}
              </h1>
              <span className="muted small">
                {[p?.gender ? genderLabels[p.gender] ?? p.gender : null, p?.city?.name, `Level ${d.level}`].filter(Boolean).join(' · ')}
                {d.application ? ` · requested ${formatDateTime(d.application.submitted_at)}` : ''}
              </span>
            </div>
            <div className="detail-head-pills">
              {p?.account_status && p.account_status !== 'active' && <AccountPill status={p.account_status} />}
              <Pill tone={verificationTone(d.status)}>{verificationLabels[d.status] ?? d.status}</Pill>
            </div>
          </header>
          {result && <Banner tone={result.ok ? 'ok' : 'error'}>{result.text}</Banner>}
          {self && <Banner tone="warn">This is your own account. You can't review it; another staff member must.</Banner>}
          {minor && (
            <Banner tone="error">
              The declared date of birth makes this person {p?.age}. Hosts must be 18 or older: choose Under 18 unless the evidence clearly shows an adult.
            </Banner>
          )}
          <div className="row">
            <div className="col-3">
              <section className="card">
                <h2>Profile</h2>
                {profile.data?.photo_urls.length ? (
                  <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10 }}>
                    {profile.data.photo_urls.map((u, i, all) => (
                      <MediaThumb key={u} items={all.map((url, n) => ({ kind: 'image' as const, url, title: `${name} · public photo ${n + 1}` }))} index={i} className="media-thumb-round">
                        <img src={u} alt={`${name}, public photo ${i + 1}`} style={{ width: '100%', aspectRatio: '3 / 4', objectFit: 'cover', display: 'block' }} />
                      </MediaThumb>
                    ))}
                  </div>
                ) : (
                  <p className="muted" style={{ margin: 0 }}>
                    No profile photos yet.
                  </p>
                )}
                <dl className="dl">
                  <dt>Age</dt>
                  <dd>
                    {p?.age != null ? (
                      <>
                        {p.age} <span className="muted small">(born {p.date_of_birth}, {p.age_method === 'kyc_verified' ? 'from KYC' : 'self-declared'})</span>
                      </>
                    ) : (
                      <span className="muted">Not shown by this server</span>
                    )}
                  </dd>
                  <dt>Gender</dt>
                  <dd>
                    {p?.gender ? (
                      <>
                        {genderLabels[p.gender] ?? p.gender} <span className="muted small">(set at sign-up, locked)</span>
                      </>
                    ) : (
                      <span className="muted">—</span>
                    )}
                  </dd>
                  <dt>City</dt>
                  <dd>{p?.city ? `${p.city.name}, ${p.city.state}` : '—'}</dd>
                  <dt>Bio</dt>
                  <dd>{p?.bio || '—'}</dd>
                  <dt>Languages</dt>
                  <dd>{p?.languages.join(' · ') || '—'}</dd>
                </dl>
              </section>
              <section className="card">
                <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', gap: 8, alignItems: 'center' }}>
                  <h2>Private evidence</h2>
                  <Pill tone="neutral">Staff only · every view is logged</Pill>
                </div>
                <p className="small" style={{ margin: 0, color: 'var(--text-2)', lineHeight: 1.5 }}>
                  <strong>Approve only if the same real person is in the face video, the live photo and every public photo.</strong> Reject AI-generated,
                  filtered-beyond-recognition or someone else's pictures.
                </p>
                <p className="small" style={{ margin: 0, color: 'var(--text-2)', lineHeight: 1.5 }}>
                  <strong>Check their age too.</strong> If they could be under 18, choose Under 18: it rejects the badge and suspends the account.
                </p>
                <p className="small" style={{ margin: 0, color: 'var(--text-2)', lineHeight: 1.5 }}>
                  Never shown to customers. Each Open creates a link that works for 5 minutes and is written to the audit log. Evidence is deleted after the
                  decision under the retention policy.
                </p>
                {linkError && <Banner tone="error">{linkError}</Banner>}
                {d.evidence.length === 0 ? (
                  <p className="muted" style={{ margin: 0 }}>
                    No evidence on file.
                  </p>
                ) : (
                  d.evidence.map((e) => (
                    <div key={e.id} style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 12, padding: 14, border: '1px solid var(--line-soft)', borderRadius: 14 }}>
                      <span style={{ flex: 1, minWidth: 180, display: 'flex', flexDirection: 'column', gap: 2 }}>
                        <strong>{evidenceLabels[e.kind] ?? e.kind}</strong>
                        <span className="small muted">{e.uploaded_at ? `Uploaded ${formatDateTime(e.uploaded_at)}` : 'Not uploaded'}</span>
                      </span>
                      <button type="button" className="btn btn-outline" disabled={!e.uploaded_at || self} onClick={() => void openEvidence(e.id, e.kind)}>
                        {e.kind === 'face_video' ? '▶ Play' : 'View'}
                        {links[e.id] ? ' again' : ''}
                      </button>
                    </div>
                  ))
                )}
              </section>
              <section className="card">
                <h2>History</h2>
                {d.history.length === 0 ? (
                  <p className="muted" style={{ margin: 0 }}>
                    No history yet.
                  </p>
                ) : (
                  <ol className="list">
                    {d.history.map((h, i) => (
                      <li key={i} style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                        <span>
                          <strong>{names.data?.[h.actor] ?? (h.actor === hostId ? name : h.actor.startsWith('system') ? 'System' : 'Staff')}</strong> ·{' '}
                          {humanizeAction(h.action)}
                          {typeof h.details.reason === 'string' && h.details.reason ? ` · "${h.details.reason}"` : ''}
                        </span>
                        <span className="muted">{formatDateTime(h.at)}</span>
                      </li>
                    ))}
                  </ol>
                )}
              </section>
            </div>
            <div className="col-2">
              <section className="card">
                <h2>What the badge changes</h2>
                <dl className="dl dl-right">
                  <dt>Level</dt>
                  <dd>
                    <strong>{d.level}</strong>
                  </dd>
                  <dt>Call price (set by level)</dt>
                  <dd>
                    <strong>{formatNumber(levelPrice(d.level))} Diamonds/min</strong>
                  </dd>
                  <dt>Calls without the badge</dt>
                  <dd>
                    <strong>{UNVERIFIED_CALL_LIMIT} in their lifetime</strong>
                  </dd>
                  <dt>Withdrawals</dt>
                  <dd>
                    <strong>Verified only</strong>
                  </dd>
                </dl>
                <p className="small text-2">
                  The price comes from the host's level (600 to 2,400 Diamonds/min) and doesn't change with verification. Hosts can't set their own price.
                </p>
              </section>
              <section className="card">
                <h2>Decision</h2>
                {d.application?.info_request && d.status === 'info_required' && (
                  <Banner tone="info">Waiting for the host. You asked: "{d.application.info_request}"</Banner>
                )}
                {actions.length === 0 || self ? (
                  <p className="muted" style={{ margin: 0 }}>
                    {self ? "You can't act on your own account." : 'No decision is available in this status.'}
                  </p>
                ) : (
                  <>
                    <div className="choices" role="group" aria-label="Decision">
                      {actions.map((a) => (
                        <button
                          key={a}
                          type="button"
                          className={`choice ${ACTION_COPY[a].kind === 'primary' ? 'primary' : ACTION_COPY[a].kind === 'danger' ? 'danger' : ''}`}
                          aria-pressed={pick === a}
                          onClick={() => {
                            setPick(a);
                            setResult(null);
                          }}
                        >
                          {ACTION_COPY[a].label}
                        </button>
                      ))}
                    </div>
                    {d.status === 'submitted' && (
                      <p className="small muted" style={{ margin: 0 }}>
                        Start the review first to be able to approve.
                      </p>
                    )}
                    {copy && (
                      <div className="field">
                        <label htmlFor="reason">{copy.reason}</label>
                        <textarea id="reason" rows={3} maxLength={1000} placeholder={copy.hint} value={reason} onChange={(e) => setReason(e.target.value)} />
                        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 10 }}>
                          <button type="button" className={`btn ${copy.kind === 'danger' ? 'btn-danger' : 'btn-primary'}`} disabled={busy} onClick={() => void confirm()}>
                            {busy ? 'Saving…' : `Confirm: ${copy.label}`}
                          </button>
                          <button type="button" className="btn btn-ghost" disabled={busy} onClick={() => setPick(null)}>
                            Cancel
                          </button>
                        </div>
                        <span className="small muted">Recorded in the audit log with your name, the time and this reason.</span>
                      </div>
                    )}
                  </>
                )}
              </section>
            </div>
          </div>
        </>
      ) : null}
    </>
  );
}
