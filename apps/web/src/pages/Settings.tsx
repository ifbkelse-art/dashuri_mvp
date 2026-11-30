import { useEffect, useState, type FormEvent } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { describeError } from '../lib/api';
import { useLoad } from '../lib/useLoad';
import { Async, Empty } from '../components/ui';
import type { MessagingPrivacy } from '../lib/types';

export function EditProfile() {
  const { api } = useAuth();
  const load = useLoad(() => api.profile(), [api]);
  const [name, setName] = useState('');
  const [bio, setBio] = useState('');
  const [langs, setLangs] = useState('');
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (load.data) { setName(load.data.display_name); setBio(load.data.bio ?? ''); setLangs(load.data.languages.join(', ')); } }, [load.data]);

  async function save(e: FormEvent) {
    e.preventDefault(); setBusy(true); setMsg(null);
    try {
      await api.updateProfile({ display_name: name.trim(), bio: bio.trim(), languages: langs.split(',').map((l) => l.trim()).filter(Boolean) });
      setMsg({ ok: true, text: 'Saved.' });
    } catch (x) { setMsg({ ok: false, text: describeError(x) }); } finally { setBusy(false); }
  }
  return (
    <section>
      <Link to="/profile" className="back">← Profile</Link>
      <h1 className="serif">Edit profile</h1>
      <Async load={load} rows={3}>
        {() => (
          <form className="stack" onSubmit={save}>
            <label>Display name<input value={name} maxLength={40} onChange={(e) => setName(e.target.value)} required /></label>
            <label>About you<textarea value={bio} maxLength={300} onChange={(e) => setBio(e.target.value)} /></label>
            <label>Languages (comma separated)<input value={langs} onChange={(e) => setLangs(e.target.value)} /></label>
            <p className="fine">Profile photos are added in the Android app and reviewed before they appear.</p>
            {msg && <div className={msg.ok ? 'banner info' : 'banner error'} role={msg.ok ? 'status' : 'alert'}>{msg.text}</div>}
            <button className="btn" disabled={busy || !name.trim()}>{busy ? 'Saving…' : 'Save'}</button>
          </form>
        )}
      </Async>
    </section>
  );
}

export function PrivacySettings() {
  const { api } = useAuth();
  const priv = useLoad(() => api.messagingPrivacy(), [api]);
  const con = useLoad(() => api.consents(), [api]);
  const [msg, setMsg] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  async function run(fn: () => Promise<unknown>, done: string, reload: () => void) {
    setMsg(null); setErr(null);
    try { await fn(); setMsg(done); reload(); } catch (e) { setErr(describeError(e)); }
  }
  return (
    <section>
      <Link to="/profile" className="back">← Profile</Link>
      <h1 className="serif">Privacy</h1>
      {msg && <div className="banner info" role="status">{msg}</div>}
      {err && <div className="banner error" role="alert">{err}</div>}
      <h2 className="serif">Who can message you</h2>
      <Async load={priv} rows={1}>
        {(p) => (['everyone', 'past_call_partners'] as MessagingPrivacy['who_can_message'][]).map((v) => (
          <label key={v} className="card radio">
            <input type="radio" name="wcm" checked={p.who_can_message === v}
              onChange={() => void run(() => api.setMessagingPrivacy({ who_can_message: v }), 'Saved.', priv.reload)} />
            {v === 'everyone' ? 'Everyone' : 'Only people I have had a call with'}
          </label>
        ))}
      </Async>
      <h2 className="serif">Data choices</h2>
      <Async load={con} rows={2}>
        {(c) => (
          <>
            {(['analytics', 'marketing'] as const).map((k) => (
              <label key={k} className="card radio">
                <input type="checkbox" checked={c[k]} onChange={() => void run(() => api.setConsents({ analytics: k === 'analytics' ? !c.analytics : c.analytics, marketing: k === 'marketing' ? !c.marketing : c.marketing }), 'Saved.', con.reload)} />
                {k === 'analytics' ? 'Share usage analytics to help improve Dashuri' : 'Send me offers and news'}
              </label>
            ))}
          </>
        )}
      </Async>
      <p className="fine">Read the <a href="/privacy/">Privacy Policy</a>.</p>
    </section>
  );
}

export function BlockedUsers() {
  const { api } = useAuth();
  const load = useLoad(() => api.blocks(), [api]);
  const [err, setErr] = useState<string | null>(null);
  return (
    <section>
      <Link to="/profile" className="back">← Profile</Link>
      <h1 className="serif">Blocked people</h1>
      {err && <div className="banner error" role="alert">{err}</div>}
      <Async load={load}>
        {(p) => p.items.length === 0 ? <Empty title="You haven't blocked anyone" /> : (
          <ul className="list">{p.items.map((b) => (
            <li key={b.user_id} className="card row">
              <div><strong>{b.display_name}</strong><div className="muted">Blocked {new Date(b.blocked_at).toLocaleDateString()}</div></div>
              <button className="btn ghost small" onClick={() => void api.unblock(b.user_id).then(load.reload).catch((e) => setErr(describeError(e)))}>Unblock</button>
            </li>))}
          </ul>
        )}
      </Async>
    </section>
  );
}

export function AccountSettings() {
  const { api, signOut } = useAuth();
  const [confirm, setConfirm] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [busy, setBusy] = useState(false);
  async function run(fn: () => Promise<unknown>, done: string, after?: () => void) {
    setBusy(true); setMsg(null);
    try { await fn(); setMsg({ ok: true, text: done }); after?.(); } catch (e) { setMsg({ ok: false, text: describeError(e) }); } finally { setBusy(false); }
  }
  return (
    <section>
      <Link to="/profile" className="back">← Profile</Link>
      <h1 className="serif">Account</h1>
      {msg && <div className={msg.ok ? 'banner info' : 'banner error'} role={msg.ok ? 'status' : 'alert'}>{msg.text}</div>}
      <div className="card stack">
        <strong>Download your data</strong>
        <p className="muted">We prepare a copy of your data and tell you when it is ready.</p>
        <button className="btn ghost" disabled={busy} onClick={() => void run(() => api.requestDataExport(), 'Request received.')}>Request a copy</button>
      </div>
      <div className="card stack">
        <strong>Delete your account</strong>
        <p className="muted">This removes your profile and personal data. Unused purchased Diamonds and records we must keep by law are handled as described in our <a href="/delete-account/">deletion policy</a> and <a href="/refunds/">Billing &amp; Refunds</a>.</p>
        {!confirm
          ? <button className="btn ghost" onClick={() => setConfirm(true)}>Delete my account…</button>
          : <>
              <div className="banner error" role="alert">This cannot be undone. Are you sure?</div>
              <button className="btn" disabled={busy} onClick={() => void run(() => api.requestDeletion(), 'Deletion requested. You will be signed out.', () => setTimeout(() => void signOut(), 1500))}>Yes, delete my account</button>
              <button className="link" onClick={() => setConfirm(false)}>Cancel</button>
            </>}
      </div>
    </section>
  );
}
