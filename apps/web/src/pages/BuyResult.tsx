import { useCallback, useEffect, useState } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { ApiError, describeError } from '../lib/api';
import { rupees } from '../lib/money';
import { forgetOrder } from '../lib/pendingOrder';
import type { GatewayOrder } from '../lib/types';
import { Skeleton } from '../components/ui';

export const POLL_MS = 3000;
export const GIVE_UP_MS = 120_000;

interface ResultState { dismissed?: boolean; lastError?: string | null }

/** A 4xx (other than timeout / rate limit) will not change by asking again: stop polling. */
export function isDefinitive(e: unknown): boolean {
  return e instanceof ApiError && e.status >= 400 && e.status < 500 && e.status !== 408 && e.status !== 429;
}

/**
 * Shows the order's real state from the server, which re-checks Razorpay for
 * an open order on every read. Nothing here is decided by the URL or by
 * Razorpay's browser callback: a refresh, a lost callback or a forged URL
 * changes nothing, and opening this page again later always shows the truth.
 */
export function BuyResult() {
  const { api } = useAuth();
  const [params] = useSearchParams();
  const { state } = useLocation() as { state: ResultState | null };
  const orderId = params.get('order');
  const [order, setOrder] = useState<GatewayOrder | null>(null);
  const [err, setErr] = useState<string | null>(null);
  // stopped: no further automatic checks (timed out, or a definitive error). "Check again" restarts them.
  const [stopped, setStopped] = useState(false);
  const [round, setRound] = useState(0);

  const checkAgain = useCallback(() => { setStopped(false); setErr(null); setRound((r) => r + 1); }, []);

  useEffect(() => {
    if (!orderId) return;
    let alive = true;
    const started = Date.now();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const tick = async () => {
      try {
        const o = await api.order(orderId);
        if (!alive) return;
        setOrder(o); setErr(null);
        if (o.state === 'created') {
          if (Date.now() - started > GIVE_UP_MS) setStopped(true);
          else timer = setTimeout(tick, POLL_MS);
        } else {
          forgetOrder(o.order_id);
        }
      } catch (e) {
        if (!alive) return;
        setErr(describeError(e));
        // Network blips and 5xx: keep trying for a while. Not found / not allowed: stop now.
        if (!isDefinitive(e) && Date.now() - started <= GIVE_UP_MS) timer = setTimeout(tick, POLL_MS);
        else setStopped(true);
      }
    };
    void tick();
    return () => { alive = false; clearTimeout(timer); };
  }, [api, orderId, round]);

  if (!orderId) {
    return <section><h1 className="serif">Payment</h1><div className="banner error">No order to show.</div><Link className="btn" to="/buy">Back to Buy Diamonds</Link></section>;
  }
  if (!order) {
    return (
      <section>
        <h1 className="serif">Payment</h1>
        {err ? <div className="banner error" role="alert">{err}{stopped ? '' : " We'll keep checking."}</div> : <Skeleton rows={1} />}
        {stopped && (
          <>
            <button className="btn" onClick={checkAgain}>Check again</button>{' '}
            <Link className="btn ghost" to="/purchases">Your purchases</Link>{' '}
            <Link className="btn ghost" to="/buy">Back to Buy Diamonds</Link>
          </>
        )}
      </section>
    );
  }

  const open = order.state === 'created';
  return (
    <section>
      <h1 className="serif">Payment</h1>
      {order.state === 'credited' && (
        <div className="banner info ok" role="status">
          <strong>Payment confirmed.</strong> {order.diamonds_credited.toLocaleString('en-IN')} Diamonds were added to your wallet. They are already available in the Dashuri Android app too.
        </div>
      )}
      {open && state?.dismissed && !stopped && (
        <div className="banner info" role="status">
          The payment window was closed{state.lastError ? ` (${state.lastError})` : ''}. If you finished paying in your UPI or bank app, this page updates by itself. Otherwise no money was taken. Don't start another payment while a UPI payment is still pending, or you could be charged twice.
        </div>
      )}
      {open && !state?.dismissed && !stopped && <div className="banner info" role="status">Confirming your payment with Razorpay… Please keep this page open.</div>}
      {open && stopped && (
        <div className="banner info" role="status">
          Razorpay has not confirmed this payment yet. If money was deducted, the Diamonds are added automatically as soon as Razorpay confirms it, even if you close this page. You can check again here or in your Wallet, and contact support if they do not arrive within 24 hours.
        </div>
      )}
      {order.state === 'failed' && <div className="banner error" role="alert">The payment did not go through, so no Diamonds were added. If money was deducted, Razorpay returns it to you automatically. You can try again.</div>}
      {order.state === 'expired' && <div className="banner error" role="alert">This payment was not completed in time, so no Diamonds were added. You can start a new one.</div>}
      {order.refund_state && order.refund_state !== 'none' && <div className="banner info" role="status">This payment has a refund ({order.refund_state}).</div>}
      {err && <div className="banner error" role="alert">{err}{stopped ? '' : " We'll keep checking."}</div>}
      <div className="card">
        <div className="muted">Order</div>
        <div><strong>{order.diamonds.toLocaleString('en-IN')} Diamonds</strong> · {rupees(order.amount_paise)}</div>
        <div className="fine">Reference {order.order_id}</div>
      </div>
      <Link className="btn" to="/wallet">View wallet</Link>{' '}
      {open && stopped && <button className="btn ghost" onClick={checkAgain}>Check again</button>}{' '}
      {(order.state === 'failed' || order.state === 'expired') && <Link className="btn ghost" to="/buy">Try again</Link>}
      {open && state?.dismissed && <Link className="btn ghost" to="/buy">Start a new payment</Link>}
    </section>
  );
}
