import { useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { AccountPill, Banner, EmptyState, ErrorBanner, PageHead, Pill, Skeleton, TabList } from '../components/ui';
import { describeError } from '../lib/api';
import { ageGender, formatDateTime, labelize } from '../lib/format';
import { SOURCE_LABEL, type BlockedTerm, type ModerationEvent, type StrikeSummary } from '../lib/moderationTypes';
import { useLoad } from '../lib/useLoad';

type Tab = 'events' | 'flagged' | 'suspended' | 'terms' | 'policy';

/**
 * Moderation (moderators and admins; the server enforces roles again):
 * every incident (chat word filter, arrival photos, video checks), strike
 * counts, suspensions, strike reversal, unsuspension (admin), the chat word
 * list (admin) and the strike policy (admin).
 */
export function Moderation() {
  const { has } = useAuth();
  const isAdmin = has('admin');
  // Tab and open user live in the URL, so Reports can link straight to a
  // user's strikes and the browser Back button works.
  const [params, setParams] = useSearchParams();
  const tabParam = params.get('tab') as Tab | null;
  const tab: Tab = tabParam && ['events', 'flagged', 'suspended', 'terms', 'policy'].includes(tabParam) ? tabParam : 'events';
  const user = params.get('user');
  const setTab = (t: Tab) => setParams(t === 'events' ? {} : { tab: t });
  const setUser = (id: string | null) => setParams(id ? { ...(tab !== 'events' ? { tab } : {}), user: id } : tab !== 'events' ? { tab } : {});
  const tabs: [Tab, string][] = [
    ['events', 'Events'],
    ['flagged', 'Flagged users'],
    ['suspended', 'Suspended'],
    ...(isAdmin ? ([['terms', 'Word list'], ['policy', 'Policy']] as [Tab, string][]) : []),
  ];
  return (
    <>
      <PageHead
        title="Strikes & suspensions"
        lede="Chat word filter, arrival photo and video-call checks. Each violation is a strike; at the policy limit (5 by default) the account is suspended automatically. Message text and images are never shown here."
      />
      <TabList<Tab> label="Moderation sections" value={tab} onChange={setTab} tabs={tabs.map(([id, label]) => ({ id, label }))} />
      {user ? (
        <UserDetail userId={user} onBack={() => setUser(null)} isAdmin={isAdmin} />
      ) : tab === 'events' ? (
        <Events onUser={setUser} />
      ) : tab === 'flagged' ? (
        <Users suspended={false} onUser={setUser} />
      ) : tab === 'suspended' ? (
        <Users suspended onUser={setUser} />
      ) : tab === 'terms' ? (
        <Terms />
      ) : (
        <Policy />
      )}
    </>
  );
}

function sourceLabel(e: ModerationEvent) {
  return SOURCE_LABEL[e.source] ?? e.source;
}

function EventRow({ e, onUser, onReverse }: { e: ModerationEvent; onUser?: (id: string) => void; onReverse?: (e: ModerationEvent) => void }) {
  return (
    <tr>
      <td className="num">{formatDateTime(e.created_at)}</td>
      <td>
        {onUser ? (
          <button type="button" className="link-btn" onClick={() => onUser(e.user_id)}>{e.display_name ?? e.user_id}</button>
        ) : (e.display_name ?? e.user_id)}
      </td>
      <td>{sourceLabel(e)}</td>
      <td>{labelize(e.category)}{e.details?.split ? ' (split across messages)' : ''}</td>
      <td>{labelize(e.provider)}{e.confidence != null ? ` · ${(e.confidence * 100).toFixed(0)}%` : ''}</td>
      <td>{labelize(e.enforcement)}</td>
      <td>
        {e.reversed_at ? (
          <Pill tone="neutral">Reversed</Pill>
        ) : e.strike ? (
          <Pill tone="danger">Strike</Pill>
        ) : (
          <Pill tone="info">No strike</Pill>
        )}
      </td>
      {onReverse && (
        <td>
          {e.strike && !e.reversed_at && e.source !== 'admin' ? (
            <button type="button" className="btn btn-ghost btn-sm" onClick={() => onReverse(e)}>Reverse strike</button>
          ) : null}
        </td>
      )}
    </tr>
  );
}

function Events({ onUser }: { onUser: (id: string) => void }) {
  const { api } = useAuth();
  const [source, setSource] = useState('');
  const events = useLoad(() => api.moderationEvents({ source }), [api, source]);
  return (
    <>
      <div className="field" style={{ maxWidth: 280 }}>
        <label htmlFor="mod-source">Filter by source</label>
        <select id="mod-source" value={source} onChange={(e) => setSource(e.target.value)}>
          <option value="">All</option>
          {Object.entries(SOURCE_LABEL).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
        </select>
      </div>
      <ErrorBanner error={events.error} onRetry={events.reload} />
      {events.loading && !events.data ? <Skeleton rows={6} /> : (events.data?.items ?? []).length === 0 ? (
        <EmptyState title={source ? 'No events from this source.' : 'No moderation events yet.'} hint="Rejected chat messages, arrival photos and video-call violations appear here." />
      ) : (
        <div className="table-wrap">
          <table>
            <caption className="sr-only">Moderation events, newest first</caption>
            <thead><tr><th scope="col">When</th><th scope="col">User</th><th scope="col">Source</th><th scope="col">Category</th><th scope="col">Detected by</th><th scope="col">Action taken</th><th scope="col">Strike</th></tr></thead>
            <tbody>{events.data!.items.map((e) => <EventRow key={e.id} e={e} onUser={onUser} />)}</tbody>
          </table>
        </div>
      )}
    </>
  );
}

function Users({ suspended, onUser }: { suspended: boolean; onUser: (id: string) => void }) {
  const { api } = useAuth();
  const users = useLoad(() => api.moderationUsers(suspended), [api, suspended]);
  const policy = useLoad(() => api.moderationPolicy().catch(() => null), [api]);
  const limit = policy.data?.suspend_threshold;
  const rows: StrikeSummary[] = users.data?.items ?? [];
  return (
    <>
      <ErrorBanner error={users.error} onRetry={users.reload} />
      {users.loading && !users.data ? <Skeleton rows={5} /> : rows.length === 0 ? (
        <EmptyState title={suspended ? 'No suspended accounts.' : 'No flagged users.'} hint={suspended ? 'Accounts suspended by strikes or by staff appear here.' : 'Users with at least one strike appear here.'} />
      ) : (
        <div className="table-wrap">
          <table>
            <caption className="sr-only">{suspended ? 'Suspended accounts' : 'Flagged users'}</caption>
            <thead><tr><th scope="col">User</th><th scope="col">Status</th><th scope="col" className="num">Active strikes</th><th scope="col" className="num">Events</th><th scope="col">Last event</th><th scope="col">Suspension reason</th></tr></thead>
            <tbody>
              {rows.map((u) => (
                <tr key={u.user_id}>
                  <td><button type="button" className="link-btn" onClick={() => onUser(u.user_id)}>{u.display_name ?? u.user_id}</button></td>
                  <td><AccountPill status={u.account_status} /></td>
                  <td className="num">{u.active_strikes}{limit ? <span className="muted"> / {limit}</span> : null}</td>
                  <td className="num">{u.total_events}</td>
                  <td className="num">{formatDateTime(u.last_event_at)}</td>
                  <td>{u.suspension_reason ?? '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  );
}

function UserDetail({ userId, onBack, isAdmin }: { userId: string; onBack: () => void; isAdmin: boolean }) {
  const { api } = useAuth();
  const detail = useLoad(() => api.moderationUser(userId), [api, userId]);
  // Staff profile: age, gender and city help judge a report. Optional: older
  // servers 404 for suspended accounts.
  const profile = useLoad(() => api.profile(userId).catch(() => null), [api, userId]);
  const policy = useLoad(() => api.moderationPolicy().catch(() => null), [api]);
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ tone: 'ok' | 'error'; text: string } | null>(null);

  async function act(run: () => Promise<unknown>, ok: string) {
    if (reason.trim().length < 3) {
      setMsg({ tone: 'error', text: 'Write a reason (at least 3 characters). It is saved in the audit log.' });
      return;
    }
    setBusy(true);
    setMsg(null);
    try {
      await run();
      setMsg({ tone: 'ok', text: ok });
      setReason('');
      detail.reload();
    } catch (e) {
      setMsg({ tone: 'error', text: describeError(e) });
    } finally {
      setBusy(false);
    }
  }

  const s = detail.data?.summary;
  return (
    <>
      <button type="button" className="back-link link-btn" onClick={onBack}>
        <span aria-hidden="true">←</span> Back to the list
      </button>
      <ErrorBanner error={detail.error} onRetry={detail.reload} />
      {!s ? <Skeleton rows={5} /> : (
        <>
          <section className="card">
            <div className="card-head">
              <h2>{s.display_name ?? s.user_id}</h2>
              <AccountPill status={s.account_status} />
            </div>
            <div className="facts">
              <span>
                <strong>{s.active_strikes}</strong>
                {policy.data ? ` of ${policy.data.suspend_threshold}` : ''} active strike{s.active_strikes === 1 ? '' : 's'}
              </span>
              <span>
                <strong>{s.total_events}</strong> event{s.total_events === 1 ? '' : 's'}
              </span>
              <span>Age · gender: <strong>{ageGender(profile.data?.age, profile.data?.gender)}</strong></span>
              {profile.data?.city && <span>City: <strong>{profile.data.city.name}</strong></span>}
              {profile.data?.is_host && <span><strong>Host</strong> · level {profile.data.level}</span>}
            </div>
            {s.suspension_reason && <p className="muted" style={{ margin: 0 }}>Suspension: {s.suspension_reason}{s.suspended_at ? ` (${formatDateTime(s.suspended_at)})` : ''}</p>}
            <div className="field">
              <label htmlFor="mod-reason">Reason for your action</label>
              <input id="mod-reason" value={reason} onChange={(e) => setReason(e.target.value)} placeholder="e.g. false positive: song lyrics" />
            </div>
            {isAdmin && s.account_status === 'suspended' && (
              <button type="button" className="btn btn-primary" style={{ alignSelf: 'flex-start' }} disabled={busy} onClick={() => act(() => api.unsuspend(userId, reason.trim()), 'Account unsuspended.')}>
                Unsuspend account
              </button>
            )}
            {msg && <Banner tone={msg.tone}>{msg.text}</Banner>}
          </section>
          <div className="table-wrap">
            <table>
              <caption className="sr-only">This user's moderation events</caption>
              <thead><tr><th scope="col">When</th><th scope="col">User</th><th scope="col">Source</th><th scope="col">Category</th><th scope="col">Detected by</th><th scope="col">Action taken</th><th scope="col">Strike</th><th scope="col"><span className="sr-only">Action</span></th></tr></thead>
              <tbody>
                {detail.data!.events.map((e) => (
                  <EventRow key={e.id} e={e} onReverse={(ev) => act(() => api.reverseEvent(ev.id, reason.trim()), 'Strike reversed.')} />
                ))}
              </tbody>
            </table>
          </div>
          <p className="muted">Reversing a strike lowers the count; it does not lift a suspension on its own. Only admins can unsuspend.</p>
        </>
      )}
    </>
  );
}

function Terms() {
  const { api } = useAuth();
  const terms = useLoad(() => api.blockedTerms(), [api]);
  const [term, setTerm] = useState('');
  const [match, setMatch] = useState('word');
  const [category, setCategory] = useState('abuse');
  const [err, setErr] = useState<string | null>(null);

  async function add() {
    setErr(null);
    try {
      await api.addBlockedTerm({ term, match, category });
      setTerm('');
      terms.reload();
    } catch (e) {
      setErr(describeError(e));
    }
  }
  async function toggle(t: BlockedTerm) {
    try {
      await api.setBlockedTermEnabled(t.id, !t.enabled);
      terms.reload();
    } catch (e) {
      setErr(describeError(e));
    }
  }
  return (
    <>
      <Banner tone="info">
        Server-side only: the app never receives this list. "Word" matches whole words; "phrase" consecutive words;
        "strong" also catches the term split by spaces or symbols, or across a sender's messages (use for distinctive words only).
      </Banner>
      <section className="card">
        <div className="two">
          <div className="field"><label htmlFor="term">Word or phrase</label><input id="term" value={term} onChange={(e) => setTerm(e.target.value)} /></div>
          <div className="field">
            <label htmlFor="match">Match</label>
            <select id="match" value={match} onChange={(e) => setMatch(e.target.value)}>
              <option value="word">Word</option><option value="phrase">Phrase</option><option value="strong">Strong</option>
            </select>
          </div>
          <div className="field">
            <label htmlFor="cat">Category</label>
            <select id="cat" value={category} onChange={(e) => setCategory(e.target.value)}>
              {['abuse', 'sexual', 'solicitation', 'hate', 'violence', 'other'].map((c) => <option key={c} value={c}>{c}</option>)}
            </select>
          </div>
        </div>
        <button type="button" className="btn btn-primary" style={{ alignSelf: 'flex-start' }} disabled={term.trim().length < 2} onClick={add}>Add to the list</button>
        {err && <Banner tone="error">{err}</Banner>}
      </section>
      <ErrorBanner error={terms.error} onRetry={terms.reload} />
      {terms.loading && !terms.data ? <Skeleton rows={6} /> : (
        <div className="table-wrap">
          <table>
            <thead><tr><th>Term</th><th>Match</th><th>Category</th><th>Status</th><th /></tr></thead>
            <tbody>
              {(terms.data?.items ?? []).map((t) => (
                <tr key={t.id}>
                  <td>{t.term}</td><td>{t.match}</td><td>{t.category}</td>
                  <td>{t.enabled ? <Pill tone="ok">On</Pill> : <Pill tone="neutral">Off</Pill>}</td>
                  <td className="col-action"><button type="button" className="btn btn-ghost btn-sm" onClick={() => toggle(t)}>{t.enabled ? 'Turn off' : 'Turn on'}<span className="sr-only"> {t.term}</span></button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  );
}

function Policy() {
  const { api } = useAuth();
  const policy = useLoad(() => api.moderationPolicy(), [api]);
  const [msg, setMsg] = useState<{ tone: 'ok' | 'error'; text: string } | null>(null);
  if (!policy.data) return <><ErrorBanner error={policy.error} onRetry={policy.reload} /><Skeleton rows={4} /></>;
  const p = policy.data;
  async function save(next: typeof p) {
    setMsg(null);
    try {
      await api.updateModerationPolicy(next);
      setMsg({ tone: 'ok', text: 'Policy saved (audited).' });
      policy.reload();
    } catch (e) {
      setMsg({ tone: 'error', text: describeError(e) });
    }
  }
  return (
    <section className="card" style={{ maxWidth: 520 }}>
      <div className="field">
        <label htmlFor="threshold">Suspend after this many active strikes</label>
        <input id="threshold" type="number" min={1} max={100} defaultValue={p.suspend_threshold}
          onBlur={(e) => { const n = Number(e.target.value); if (n !== p.suspend_threshold) void save({ ...p, suspend_threshold: n }); }} />
      </div>
      {([['chat_strikes', 'Rejected chat messages give a strike'], ['photo_strikes', 'Rejected arrival photos give a strike'], ['video_strikes', 'Video-call violations give a strike']] as const).map(([k, label]) => (
        <label key={k} style={{ display: 'flex', gap: 8, alignItems: 'center', minHeight: 44 }}>
          <input type="checkbox" checked={p[k]} onChange={(e) => void save({ ...p, [k]: e.target.checked })} /> {label}
        </label>
      ))}
      {p.updated_at && <p className="muted">Last changed {formatDateTime(p.updated_at)}</p>}
      {msg && <Banner tone={msg.tone}>{msg.text}</Banner>}
    </section>
  );
}
