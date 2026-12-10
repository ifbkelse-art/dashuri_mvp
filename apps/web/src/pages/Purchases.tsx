import { Link } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { rupees } from '../lib/money';
import type { PurchaseHistoryItem } from '../lib/types';
import { useLoad } from '../lib/useLoad';
import { Async, Empty } from '../components/ui';

const stateLabel: Record<PurchaseHistoryItem['state'], string> = {
  credited: 'Added to wallet', pending: 'Being confirmed', reversed: 'Refunded', rejected: 'Not credited',
};
const railLabel = (r: string) => (r === 'razorpay' ? 'Website (Razorpay)' : r === 'google_play' ? 'Google Play' : r);

/** Every Diamond purchase on this account, from the web and the Android app (GET /v1/purchases/history). */
export function Purchases() {
  const { api } = useAuth();
  const load = useLoad(() => api.purchaseHistory(), [api]);
  return (
    <section>
      <Link className="back" to="/wallet">← Wallet</Link>
      <h1 className="serif">Your purchases</h1>
      <Async load={load}>
        {(p) => p.items.length === 0 ? <Empty title="No purchases yet"><Link className="btn" to="/buy">Buy Diamonds</Link></Empty> : (
          <ul className="list">
            {p.items.map((x) => (
              <li key={x.purchase_id} className="card row">
                <div>
                  <strong>{x.diamonds.toLocaleString('en-IN')} Diamonds</strong>
                  <div className="muted">{new Date(x.created_at).toLocaleString('en-IN')} · {railLabel(x.rail)}</div>
                  {x.order_id && <div className="fine">Reference {x.order_id}</div>}
                </div>
                <div className="pack-side">
                  {x.price_paise != null && <div className="price">{rupees(x.price_paise)}</div>}
                  <span className={`chip${x.state === 'credited' ? ' ok' : ''}`}>{stateLabel[x.state] ?? x.state}</span>
                </div>
              </li>
            ))}
          </ul>
        )}
      </Async>
      <p className="fine">Questions about a payment? <a href="/contact/">Contact support</a> with the reference shown above.</p>
    </section>
  );
}
