import { useState } from 'react';
import { useAuth } from '../auth/AuthContext';
import { describeError } from '../lib/api';
import type { ReportCategory } from '../lib/types';

const categories: [ReportCategory, string][] = [
  ['nudity', 'Nudity'], ['sexual_content', 'Sexual content'], ['minor_safety', 'Someone who seems under 18'],
  ['harassment', 'Harassment or abuse'], ['spam_or_scam', 'Spam or scam'], ['fake_profile', 'Fake profile'], ['other', 'Something else'],
];

/** Report and block, the same safety actions as the app. */
export function ReportBlock({ userId, name, onBlocked }: { userId: string; name: string; onBlocked?: () => void }) {
  const { api } = useAuth();
  const [open, setOpen] = useState<'report' | 'block' | null>(null);
  const [category, setCategory] = useState<ReportCategory>('harassment');
  const [details, setDetails] = useState('');
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  async function run(fn: () => Promise<unknown>, done: string, after?: () => void) {
    setBusy(true); setMsg(null);
    try { await fn(); setMsg({ ok: true, text: done }); setOpen(null); after?.(); }
    catch (e) { setMsg({ ok: false, text: describeError(e) }); }
    finally { setBusy(false); }
  }

  return (
    <div className="safety">
      <div className="actions-row">
        <button className="btn ghost small" onClick={() => setOpen(open === 'report' ? null : 'report')}>Report</button>
        <button className="btn ghost small" onClick={() => setOpen(open === 'block' ? null : 'block')}>Block</button>
      </div>
      {open === 'report' && (
        <form className="card stack" onSubmit={(e) => { e.preventDefault(); void run(() => api.report(userId, category, details.trim() || undefined), 'Thanks. Our team will review your report.'); }}>
          <strong>Report {name}</strong>
          <label>What is the problem?
            <select value={category} onChange={(e) => setCategory(e.target.value as ReportCategory)}>
              {categories.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
            </select>
          </label>
          <label>Details (optional)
            <textarea maxLength={1000} value={details} onChange={(e) => setDetails(e.target.value)} />
          </label>
          <button className="btn" disabled={busy}>{busy ? 'Sending…' : 'Send report'}</button>
        </form>
      )}
      {open === 'block' && (
        <div className="card stack">
          <strong>Block {name}?</strong>
          <p className="muted">They won't appear for you and can't message you. You can unblock them any time in Settings.</p>
          <button className="btn" disabled={busy} onClick={() => void run(() => api.block(userId), `${name} is blocked.`, onBlocked)}>{busy ? 'Blocking…' : 'Block'}</button>
        </div>
      )}
      {msg && <div className={msg.ok ? 'banner info' : 'banner error'} role={msg.ok ? 'status' : 'alert'}>{msg.text}</div>}
    </div>
  );
}
