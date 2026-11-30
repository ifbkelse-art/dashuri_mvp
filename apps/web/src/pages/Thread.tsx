import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { describeError } from '../lib/api';
import type { ChatMessage } from '../lib/types';
import { Skeleton } from '../components/ui';

const POLL_MS = 5000;

export function Thread() {
  const { id = '' } = useParams();
  const { api, myId } = useAuth();
  const [msgs, setMsgs] = useState<ChatMessage[] | null>(null);
  const [text, setText] = useState('');
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const end = useRef<HTMLDivElement>(null);

  const refresh = useCallback(async () => {
    try { const p = await api.messages(id); setMsgs([...p.items].reverse()); setErr(null); void api.markRead(id).catch(() => undefined); }
    catch (e) { setErr(describeError(e)); }
  }, [api, id]);

  useEffect(() => {
    void refresh();
    const t = setInterval(() => void refresh(), POLL_MS);
    return () => clearInterval(t);
  }, [refresh]);
  useEffect(() => { end.current?.scrollIntoView?.({ block: 'end' }); }, [msgs?.length]);

  async function send(e: FormEvent) {
    e.preventDefault();
    const body = text.trim();
    if (!body) return;
    setBusy(true);
    try { await api.sendMessage(id, body); setText(''); await refresh(); }
    catch (x) { setErr(describeError(x)); } finally { setBusy(false); }
  }

  return (
    <section className="thread">
      <Link to="/messages" className="back">← Messages</Link>
      {!msgs && !err && <Skeleton rows={3} />}
      {err && <div className="banner error" role="alert">{err}</div>}
      <ul className="bubbles" aria-live="polite">
        {msgs?.map((m) => (
          <li key={m.id} className={m.sender_id === myId ? 'me' : 'them'}>
            <span>{m.body}</span>
            <time dateTime={m.sent_at}>{new Date(m.sent_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</time>
          </li>
        ))}
      </ul>
      <div ref={end} />
      <form className="composer" onSubmit={send}>
        <input value={text} maxLength={1000} onChange={(e) => setText(e.target.value)} placeholder="Message" aria-label="Message" />
        <button className="btn" disabled={busy || !text.trim()}>Send</button>
      </form>
    </section>
  );
}
