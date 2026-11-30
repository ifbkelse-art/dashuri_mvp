import { Link, useNavigate, useParams } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { rupees } from '../lib/money';
import { useLoad } from '../lib/useLoad';
import { Async } from '../components/ui';
import type { DemoApi } from '../demo/DemoApi';

/** Stand-in for PayU's hosted page in the demo build. It contacts no payment provider and moves no money. */
export function DemoCheckout() {
  const { orderId = '' } = useParams();
  const { api } = useAuth();
  const nav = useNavigate();
  const load = useLoad(() => api.payuOrder(orderId), [api, orderId]);
  const settle = (outcome: 'success' | 'failure' | 'cancel') => { (api as unknown as DemoApi).settleDemoOrder(orderId, outcome); nav(`/buy/result?order=${encodeURIComponent(orderId)}`); };
  return (
    <section>
      <h1 className="serif">Demo checkout</h1>
      <div className="banner info" role="note"><strong>This is a demo screen, not PayU.</strong> No payment provider is contacted and no money moves. In the live service this step is PayU's secure hosted page. Choose an outcome to see how the app handles it.</div>
      <Async load={load} rows={1}>
        {(o) => (
          <div className="card stack">
            <div><strong>{o.diamonds.toLocaleString('en-IN')} Diamonds</strong></div>
            <div className="price">{rupees(o.amount_paise)}</div>
            <div className="fine">Order {o.order_id}</div>
            <button className="btn" onClick={() => settle('success')}>Simulate a successful payment</button>
            <button className="btn ghost" onClick={() => settle('failure')}>Simulate a failed payment</button>
            <Link className="link" to="/buy" onClick={() => settle('cancel')}>Cancel</Link>
          </div>
        )}
      </Async>
    </section>
  );
}
