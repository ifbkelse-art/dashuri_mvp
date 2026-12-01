import { useState } from 'react';
import { useAuth } from '../auth/AuthContext';
import { Banner, ErrorBanner, PageHead, Pill, Skeleton } from '../components/ui';
import { describeError } from '../lib/api';
import { formatDateTime } from '../lib/format';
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
  const [tab, setTab] = useState<Tab>('events');
  const [user, setUser] = useState<string | null>(null);
  const tabs: [Tab, string][] = [
    ['events', 'Events'],
    ['flagged', 'Flagged users'],
    ['suspended', 'Suspended'],
    ...(isAdmin ? ([['terms', 'Word list'], ['policy', 'Policy']] as [Tab, string][]) : []),
  ];
  return (
    <>
      <PageHead
        title="Moderation"
        lede="Chat word filter, arrival photo and video-call checks, strikes and suspensions. Message text and images are never shown here."
      />
      <div className="tabs" role="tablist">
        {tabs.map(([t, label]) => (
          <button key={t} role="tab" aria-selected={tab === t} className={tab === t ? 'tab active' : 'tab'} onClick={() => { setTab(t); setUser(null); }}>
            {label}
          </button>
        ))}
      </div>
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
      <td style={{ whiteSpace: 'nowrap' }}>{formatDateTime(e.created_at)}</td>
      <td>
        {onUser ? (
          <button className="btn btn-ghost" onClick={() => onUser(e.user_id)}>{e.display_name ?? e.user_id}</button>
        ) : (e.display_name ?? e.user_id)}
      </td>
      <td>{sourceLabel(e)}</td>
      <td>{e.category}{e.details?.split ? ' (split across messages)' : ''}</td>
      <td>{e.provider ?? '—'}{e.confidence != null ? ` · ${(e.confidence * 100).toFixed(0)}%` : ''}</td>
      <td>{e.enforcement ?? '—'}</td>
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
            <button className="btn btn-ghost" onClick={() => onReverse(e)}>Reverse</button>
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
        <label htmlFor="mod-source">Source</label>
        <select id="mod-source" value={source} onChange={(e) => setSource(e.target.value)}>
          <option value="">All</option>
          {Object.entries(SOURCE_LABEL).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
        </select>
      </div>
      <ErrorBanner error={events.error} onRetry={events.reload} />
      {events.loading && !events.data ? <Skeleton rows={6} /> : (events.data?.items ?? []).length === 0 ? (
        <section className="card"><span className="muted">No moderation events yet.</span></section>
      ) : (
        <div className="table-wrap">
          <table>
            <thead><tr><th>When</th><th>User</th><th>Source</th><th>Category</th><th>Detected by</th><th>Action</th><th>Strike</th></tr></thead>
            <tbody>{events.data!.items.map((e) => <EventRow key={e.id} e={e} onUser={onUser} />)}</tbody>
          </table>
        </div>
      )}
    </>
  );
}

function statusTone(s: string) {
  return s === 'active' ? 'ok' : s === 'suspended' || s === 'banned' ? 'danger' : 'warn';
}

function Users({ suspended, onUser }: { suspended: boolean; onUser: (id: string) => void }) {
  const { api } = useAuth();
  const users = useLoad(() => api.moderationUsers(suspended), [api, suspended]);
  const rows: StrikeSummary[] = users.data?.items ?? [];
  return (
    <>
      <ErrorBanner error={users.error} onRetry={users.reload} />
      {users.loading && !users.data ? <Skeleton rows={5} /> : rows.length === 0 ? (
        <section className="card"><span className="muted">{suspended ? 'No suspended accounts.' : 'No flagged users.'}</span></section>
      ) : (
        <div className="table-wrap">
          <table>
            <thead><tr><th>User</th><th>Status</th><th>Active strikes</th><th>Events</th><th>Last event</th><th>Reason</th></tr></thead>
            <tbody>
              {rows.map((u) => (
                <tr key={u.user_id}>
                  <td><button className="btn btn-ghost" onClick={() => onUser(u.user_id)}>{u.display_name ?? u.user_id}</button></td>
                  <td><Pill tone={statusTone(u.account_status)}>{u.account_status}</Pill></td>
                  <td>{u.active_strikes}</td>
                  <td>{u.total_events}</td>
                  <td>{formatDateTime(u.last_event_at)}</td>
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
      <button className="btn btn-ghost" onClick={onBack}>← Back</button>
      <ErrorBanner error={detail.error} onRetry={detail.reload} />
      {!s ? <Skeleton rows={5} /> : (
        <>
          <section className="card">
            <h2 style={{ marginTop: 0 }}>{s.display_name ?? s.user_id}</h2>
            <p>
              <Pill tone={statusTone(s.account_status)}>{s.account_status}</Pill>{' '}
              <strong>{s.active_strikes}</strong> active strike{s.active_strikes === 1 ? '' : 's'} · {s.total_events} event{s.total_events === 1 ? '' : 's'}
            </p>
            {s.suspension_reason && <p className="muted">Suspension: {s.suspension_reason}{s.suspended_at ? ` (${formatDateTime(s.suspended_at)})` : ''}</p>}
            <div className="field">
              <label htmlFor="mod-reason">Reason for your action</label>
              <input id="mod-reason" value={reason} onChange={(e) => setReason(e.target.value)} placeholder="e.g. false positive: song lyrics" />
            </div>
            {isAdmin && s.account_status === 'suspended' && (
              <button className="btn btn-primary" disabled={busy} onClick={() => act(() => api.unsuspend(userId, reason.trim()), 'Account unsuspended.')}>
                Unsuspend account
              </button>
            )}
            {msg && <Banner tone={msg.tone}>{msg.text}</Banner>}
          </section>
          <div className="table-wrap">
            <table>
              <thead><tr><th>When</th><th>User</th><th>Source</th><th>Category</th><th>Detected by</th><th>Action</th><th>Strike</th><th /></tr></thead>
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
        <button className="btn btn-primary" disabled={term.trim().length < 2} onClick={add}>Add</button>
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
                  <td><button className="btn btn-ghost" onClick={() => toggle(t)}>{t.enabled ? 'Turn off' : 'Turn on'}</button></td>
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
