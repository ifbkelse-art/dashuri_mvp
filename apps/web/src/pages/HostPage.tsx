import { useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { describeError } from '../lib/api';
import { useLoad } from '../lib/useLoad';
import { Async } from '../components/ui';
import { ReportBlock } from '../components/ReportBlock';

export function HostPage() {
  const { id = '' } = useParams();
  const { api } = useAuth();
  const nav = useNavigate();
  const load = useLoad(() => api.hostDetail(id), [api, id]);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function message() {
    setBusy(true); setErr(null);
    try { const c = await api.startConversation(id); nav(`/messages/${c.id}`); }
    catch (e) { setErr(describeError(e)); setBusy(false); }
  }

  return (
    <section>
      <Link to="/" className="back">← Discover</Link>
      <Async load={load} rows={3}>
        {(h) => (
          <>
            <div className="gallery">
              {(h.photo_urls.length ? h.photo_urls : h.photo_url ? [h.photo_url] : []).map((u) => <img key={u} src={u} alt={h.display_name} />)}
            </div>
            <h1 className="serif">{h.display_name}{h.age ? `, ${h.age}` : ''}</h1>
            <div>
              {h.is_verified && <span className="chip ok">Verified Host</span>}
              <span className="chip">{h.availability.replace(/_/g, ' ')}</span>
              <span className="chip">Level {h.level}</span>
            </div>
            <p className="muted">{[h.city, h.languages.join(', ')].filter(Boolean).join(' · ')}</p>
            {h.bio && <p>{h.bio}</p>}
            <div className="card">
              <div className="price">{h.rate_per_minute} Diamonds per minute</div>
              <p className="muted">You pay only for the time a call is connected. The rate is shown before you call.</p>
              <div className="actions-row">
                <button className="btn" disabled={busy} onClick={() => void message()}>{busy ? 'Opening…' : 'Message'}</button>
                <button className="btn ghost" disabled aria-describedby="callnote">Video call</button>
              </div>
              <p id="callnote" className="fine">Video calls are available in the Dashuri Android app.</p>
            </div>
            {err && <div className="banner error" role="alert">{err}</div>}
            <ReportBlock userId={h.user_id} name={h.display_name} onBlocked={() => nav('/')} />
          </>
        )}
      </Async>
    </section>
  );
}
