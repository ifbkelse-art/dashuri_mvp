import { Link } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { useLoad } from '../lib/useLoad';
import { Async } from '../components/ui';

import { policyLinks as policies } from '../lib/company';

export function Profile() {
  const { api, signOut } = useAuth();
  const me = useLoad(() => api.me(), [api]);
  const prof = useLoad(() => api.profile(), [api]);
  return (
    <section>
      <h1 className="serif">Profile</h1>
      <Async load={prof} rows={1}>
        {(p) => (
          <div className="card">
            <strong>{p.display_name}</strong> <span className="chip">Level {p.level}</span>
            {p.city && <div className="muted">{p.city.name}, {p.city.state}</div>}
            {p.bio && <p>{p.bio}</p>}
            <Link className="btn ghost small" to="/profile/edit">Edit profile</Link>
          </div>
        )}
      </Async>
      <Async load={me} rows={1}>
        {(m) => (
          <div className="card">
            <div className="muted">Account</div>
            <div>{m.is_host ? 'Host account' : 'Customer account'} · {m.age_eligible ? '18+ confirmed' : 'Age not confirmed'}</div>
            <div className="muted">Verification: {m.is_host ? (m.host_state ?? 'not started').replace(/_/g, ' ') : 'Hosts are ID-checked before they can take calls. Customers are age-confirmed.'}</div>
          </div>
        )}
      </Async>
      <h2 className="serif">Settings</h2>
      <ul className="list">
        <li><Link className="card row linkcard" to="/profile/privacy">Privacy and data choices</Link></li>
        <li><Link className="card row linkcard" to="/profile/blocked">Blocked people</Link></li>
        <li><Link className="card row linkcard" to="/profile/account">Account: data copy and deletion</Link></li>
      </ul>
      <h2 className="serif">Policies and support</h2>
      <p className="muted">Safety: you can report or block anyone from their profile or chat.</p>
      <ul className="list">{policies.map(([h, t]) => <li key={h}><a className="card row" href={h}>{t}</a></li>)}</ul>
      <button className="btn ghost" onClick={() => void signOut()}>Sign out</button>
    </section>
  );
}
