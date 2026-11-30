import { Link } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { useLoad } from '../lib/useLoad';
import { Async, Empty } from '../components/ui';

export function Messages() {
  const { api } = useAuth();
  const load = useLoad(() => api.conversations(), [api]);
  return (
    <section>
      <h1 className="serif">Messages</h1>
      <Async load={load}>
        {(p) => p.items.length === 0 ? <Empty title="No conversations yet">Message a host from their profile in Discover.</Empty> : (
          <ul className="list">
            {p.items.map((c) => (
              <li key={c.id}>
                <Link to={`/messages/${c.id}`} className="card row linkcard">
                  <div><strong>{c.peer_display_name}</strong><div className="muted">{c.last_message_preview ?? 'No messages yet'}</div></div>
                  <div className="end">{c.unread_count > 0 && <span className="chip">{c.unread_count}</span>}<time className="fine" dateTime={c.updated_at}>{new Date(c.updated_at).toLocaleDateString()}</time></div>
                </Link>
              </li>
            ))}
          </ul>
        )}
      </Async>
    </section>
  );
}
