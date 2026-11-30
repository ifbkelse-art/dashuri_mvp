import { useEffect, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { describeError } from '../lib/api';
import type { PayUOrder } from '../lib/types';
import { Skeleton } from '../components/ui';

const POLL_MS = 3000;
const GIVE_UP_MS = 90_000;

/** Shows the order's real state from the server. Never decided by the URL: a lost redirect or a forged one changes nothing. */
export function BuyResult() {
  const { api } = useAuth();
  const [params] = useSearchParams();
  const orderId = params.get('order');
  const [order, setOrder] = useState<PayUOrder | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [timedOut, setTimedOut] = useState(false);

  useEffect(() => {
    if (!orderId) return;
    let alive = true;
    const started = Date.now();
    let timer: ReturnType<typeof setTimeout>;
    const tick = async () => {
      try {
        const o = await api.payuOrder(orderId);
        if (!alive) return;
        setOrder(o); setErr(null);
        if (o.state === 'created' || o.state === 'pending') {
          if (Date.now() - started > GIVE_UP_MS) setTimedOut(true);
          else timer = setTimeout(tick, POLL_MS);
        }
      } catch (e) { if (alive) setErr(describeError(e)); }
    };
    void tick();
    return () => { alive = false; clearTimeout(timer); };
  }, [api, orderId]);

  if (!orderId) return <section><h1 className="serif">Payment</h1><div className="banner error">No order to show.</div><Link className="btn" to="/buy">Back to Buy Diamonds</Link></section>;
  if (err) return <section><h1 className="serif">Payment</h1><div className="banner error" role="alert">{err}</div></section>;
  if (!order) return <section><h1 className="serif">Payment</h1><Skeleton rows={1} /></section>;

  return (
    <section>
      <h1 className="serif">Payment</h1>
      {order.state === 'credited' && <div className="banner info" role="status"><strong>{api.isDemo ? 'Demo payment completed.' : 'Payment confirmed.'}</strong> {order.diamonds_credited.toLocaleString('en-IN')} Diamonds were added to your wallet.</div>}
      {(order.state === 'created' || order.state === 'pending') && !timedOut && <div className="banner info" role="status">Waiting for PayU to confirm your payment. Please keep this page open.</div>}
      {(order.state === 'created' || order.state === 'pending') && timedOut && <div className="banner info" role="status">PayU has not confirmed yet. If money was deducted, the Diamonds are added automatically once PayU confirms. Check your Wallet later, and contact support if the Diamonds do not arrive.</div>}
      {order.state === 'failed' && <div className="banner error" role="alert">The payment did not go through, so no Diamonds were added and you were not charged for them. You can try again.</div>}
      {order.state === 'expired' && <div className="banner error" role="alert">This payment expired. No Diamonds were added. You can try again.</div>}
      {api.isDemo && <div className="banner info" role="note">Demo: no real payment was made and these Diamonds are sample balance only.</div>}
      <div className="card"><div className="muted">Order</div><div>{order.diamonds.toLocaleString('en-IN')} Diamonds · {order.order_id}</div></div>
      <Link className="btn" to="/wallet">View wallet</Link>{' '}
      {(order.state === 'failed' || order.state === 'expired') && <Link className="btn ghost" to="/buy">Try again</Link>}
    </section>
  );
}
