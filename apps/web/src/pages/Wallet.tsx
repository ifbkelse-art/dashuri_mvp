import { Link } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { useLoad } from '../lib/useLoad';
import { Async, Empty } from '../components/ui';

const kindLabel: Record<string, string> = {
  purchase_credit: 'Diamonds purchased', purchase_reversal: 'Purchase refunded', call_charge: 'Video call', gift_sent: 'Gift sent',
  promo_credit: 'Bonus Diamonds', adjustment: 'Adjustment',
};
const unit = (c: string) => (c.toUpperCase() === 'BEAN' ? 'Beans' : 'Diamonds');

export function Wallet() {
  const { api } = useAuth();
  const w = useLoad(() => api.wallet(), [api]);
  const e = useLoad(() => api.walletEntries(), [api]);
  return (
    <section>
      <h1 className="serif">Wallet</h1>
      <Async load={w} rows={1}>
        {(s) => (
          <div className="card balances">
            <div><div className="big">{s.available_diamonds.toLocaleString('en-IN')}</div><div className="muted">Diamonds available</div></div>
            {s.reserved_diamonds > 0 && <div className="muted">{s.reserved_diamonds} held for a call in progress</div>}
            <Link className="btn" to="/buy">Buy Diamonds</Link>
            <Link className="fine wallet-link" to="/purchases">Purchase history</Link>
          </div>
        )}
      </Async>
      <h2 className="serif">Activity</h2>
      <Async load={e}>
        {(p) => p.items.length === 0 ? <Empty title="No activity yet" /> : (
          <ul className="list">
            {p.items.map((x) => (
              <li key={x.id} className="card row">
                <div><strong>{kindLabel[x.kind] ?? x.kind.replace(/_/g, ' ')}</strong><div className="muted">{new Date(x.created_at).toLocaleString()}</div></div>
                <div className={x.amount < 0 ? 'neg' : 'pos'}>{x.amount > 0 ? '+' : ''}{x.amount.toLocaleString('en-IN')} {unit(x.currency)}</div>
              </li>
            ))}
          </ul>
        )}
      </Async>
    </section>
  );
}
