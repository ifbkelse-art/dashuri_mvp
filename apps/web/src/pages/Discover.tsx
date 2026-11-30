import { useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { useLoad } from '../lib/useLoad';
import { Async, Empty } from '../components/ui';

type Filter = 'all' | 'verified' | 'non_verified';

export function Discover() {
  const { api } = useAuth();
  const [filter, setFilter] = useState<Filter>('all');
  const [q, setQ] = useState('');
  const load = useLoad(() => api.hosts({ verification: filter }), [api, filter]);
  const sum = useLoad(() => api.summary(), [api]);
  const match = (name: string, langs: string[], city: string | null) => {
    const t = q.trim().toLowerCase();
    return !t || [name, city ?? '', ...langs].join(' ').toLowerCase().includes(t);
  };
  const filters: [Filter, string][] = [['all', 'All'], ['verified', 'Verified Hosts'], ['non_verified', 'Others']];
  const online = useMemo(() => sum.data?.online_count, [sum.data]);

  return (
    <section>
      <h1 className="serif">Discover</h1>
      {typeof online === 'number' && <p className="muted">{online} host{online === 1 ? '' : 's'} online now</p>}
      <div className="toolbar">
        <input type="search" aria-label="Search hosts" placeholder="Search by name, city or language" value={q} onChange={(e) => setQ(e.target.value)} />
        <div className="seg" role="group" aria-label="Filter">
          {filters.map(([v, l]) => <button key={v} className={filter === v ? 'on' : ''} aria-pressed={filter === v} onClick={() => setFilter(v)}>{l}</button>)}
        </div>
      </div>
      <Async load={load} rows={4}>
        {(p) => {
          const items = p.items.filter((h) => match(h.display_name, h.languages, h.city));
          return items.length === 0 ? <Empty title={q ? 'No matches' : 'No hosts online right now'}>{q ? 'Try a different search.' : 'Check back in a little while.'}</Empty> : (
            <ul className="grid">
              {items.map((h) => (
                <li key={h.user_id}>
                  <Link to={`/host/${h.user_id}`} className="card host linkcard">
                    {h.photo_url ? <img src={h.photo_url} alt="" loading="lazy" /> : <div className="ph" aria-hidden="true" />}
                    <div className="info">
                      <div className="name"><strong>{h.display_name}{h.age ? `, ${h.age}` : ''}</strong></div>
                      {h.is_verified && <span className="chip ok">Verified Host</span>}
                      <div className="muted">{[h.city, h.languages.join(', ')].filter(Boolean).join(' · ')}</div>
                      <div className="rate"><span className={`dot ${h.availability}`} aria-hidden="true" /><span className="avail">{h.availability.replace(/_/g, ' ')}</span><span className="price">{h.rate_per_minute} Diamonds / min</span></div>
                    </div>
                  </Link>
                </li>
              ))}
            </ul>
          );
        }}
      </Async>
    </section>
  );
}
