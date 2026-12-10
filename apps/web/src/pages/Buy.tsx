import { useEffect, useRef, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { ApiError, describeError } from '../lib/api';
import { rupees } from '../lib/money';
import { forgetOrder, pendingOrder, rememberOrder } from '../lib/pendingOrder';
import { openCheckout as defaultOpenCheckout, type CheckoutOutcome } from '../lib/razorpay';
import type { DiamondPackageItem, GatewayOrder } from '../lib/types';
import { useLoad } from '../lib/useLoad';
import { Async } from '../components/ui';

/** What the website credits for a pack: always the server's direct_diamonds (Economy V2). */
const webDiamonds = (p: DiamondPackageItem) => p.direct_diamonds ?? p.diamonds;

/**
 * Display only: each pack's bonus compared with the smallest pack's rate,
 * worked out from the server's own catalogue. The server alone decides what
 * an order credits.
 */
export function bonusPercent(p: DiamondPackageItem, all: DiamondPackageItem[]): number {
  const base = [...all].sort((a, b) => a.price_paise - b.price_paise)[0];
  if (!base || base.price_paise <= 0 || p.price_paise <= 0) return 0;
  const baseRate = webDiamonds(base) / base.price_paise;
  const pct = Math.round((webDiamonds(p) / (p.price_paise * baseRate) - 1) * 100);
  return pct > 0 ? pct : 0;
}

type Open = (o: GatewayOrder) => Promise<CheckoutOutcome>;

/**
 * Whether a failed order request may be sent again with the SAME idempotency
 * key. The server stores every answer below 500 for 24 h under the key, so a
 * definitive refusal (switched off, too many attempts, unknown pack) would be
 * replayed forever: those need a new key. A network failure (the request may
 * or may not have reached the server), a 5xx (not stored) or "still running"
 * must keep the key, so the server returns the first order instead of a second.
 */
export function keepKeyAfter(e: unknown): boolean {
  if (!(e instanceof ApiError)) return true; // e.g. the sign-in token could not be read: nothing was sent
  return e.status === 0 || e.status >= 500 || e.code === 'request_in_progress';
}

export const NOT_OPENED =
  "Razorpay's payment window didn't open, so no payment was started and you have not been charged. Check your connection or ad blocker, then try again.";

export function Buy({ openCheckout = defaultOpenCheckout }: { openCheckout?: Open }) {
  const { api, myId } = useAuth();
  const load = useLoad(() => api.packages(), [api]);
  const wallet = useLoad(() => api.wallet(), [api]);
  const nav = useNavigate();
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  // One idempotency key per checkout attempt (see keepKeyAfter).
  const attempt = useRef<{ productId: string; key: string } | null>(null);
  // Synchronous guard: a second click can arrive before React re-renders the disabled buttons.
  const running = useRef(false);
  const [last, setLast] = useState(() => (myId ? pendingOrder(myId) : null));
  // An earlier order that the SERVER still reports as open (e.g. UPI pending).
  const [stillOpen, setStillOpen] = useState(false);
  const [confirmFor, setConfirmFor] = useState<string | null>(null);

  useEffect(() => {
    if (!last) return;
    let alive = true;
    api.order(last.orderId).then((o) => {
      if (!alive) return;
      if (o.state === 'created') setStillOpen(true);
      else { forgetOrder(o.order_id); setLast(null); }
    }).catch((e) => {
      if (!alive) return;
      // Not found / not yours: nothing to recover. Network trouble: keep the plain reminder.
      if (e instanceof ApiError && e.status >= 400 && e.status < 500) { forgetOrder(last.orderId); setLast(null); }
    });
    return () => { alive = false; };
  }, [api, last]);

  async function buy(productId: string, confirmed = false) {
    if (running.current) return;
    if (stillOpen && !confirmed) { setConfirmFor(productId); return; }
    running.current = true;
    setConfirmFor(null); setBusy(productId); setErr(null);
    try {
      await attemptPurchase(productId);
    } finally {
      running.current = false;
    }
  }

  async function attemptPurchase(productId: string) {
    if (attempt.current?.productId !== productId) attempt.current = { productId, key: crypto.randomUUID() };
    let order: GatewayOrder;
    try {
      order = await api.createOrder(productId, attempt.current.key);
    } catch (e) {
      if (!keepKeyAfter(e)) attempt.current = null;
      setErr(e instanceof ApiError && e.code === 'alternative_billing_required'
        ? 'Website payments are paused. Diamonds are sold in the Dashuri Android app through Google Play.'
        : describeError(e));
      setBusy(null);
      return;
    }
    attempt.current = null; // the next press is a new attempt
    if (myId) rememberOrder(order.order_id, myId);
    const result = `/buy/result?order=${encodeURIComponent(order.order_id)}`;

    let outcome: CheckoutOutcome;
    try {
      outcome = await openCheckout(order);
    } catch {
      // Checkout never opened, so nothing can have been paid on this order.
      forgetOrder(order.order_id);
      setErr(NOT_OPENED);
      setBusy(null);
      return;
    }
    if (outcome.kind === 'dismissed') {
      // Closed without a success callback. A UPI payment can still complete
      // after this, so the result page keeps checking the order with the server.
      nav(result, { state: { dismissed: true, lastError: outcome.lastError } });
      return;
    }
    try {
      const o = await api.verifyOrder(order.order_id, outcome.response, crypto.randomUUID());
      if (o.state === 'credited') forgetOrder(o.order_id);
    } catch {
      // A lost or failed verify call never loses a payment: the webhook and the
      // server's own polling credit a captured payment, and the result page re-checks.
    }
    nav(result);
  }

  return (
    <section>
      <h1 className="serif">Buy Diamonds</h1>
      <p className="muted">Diamonds are Dashuri's in-app currency. You spend them per minute on video calls with hosts and on gifts. They are added to your wallet only after Razorpay confirms your payment to our server. They are not money and cannot be withdrawn.</p>
      <Async load={wallet} rows={1}>
        {(w) => <div className="card balances"><div className="big">{w.available_diamonds.toLocaleString('en-IN')}</div><div className="muted">Diamonds in your wallet, on the web and in the Android app</div></div>}
      </Async>
      {last && !stillOpen && (
        <div className="banner info" role="status">
          You started a payment recently. <Link to={`/buy/result?order=${encodeURIComponent(last.orderId)}`}>Check its status</Link> before paying again.
        </div>
      )}
      {last && stillOpen && (
        <div className="banner info" role="status">
          <strong>A payment you started is still being confirmed.</strong> If you already paid in your UPI or bank app, don't pay again: the Diamonds are added automatically once Razorpay confirms it. <Link to={`/buy/result?order=${encodeURIComponent(last.orderId)}`}>Check its status</Link>.
          {confirmFor && (
            <div>
              <button className="btn" onClick={() => void buy(confirmFor, true)}>Pay again anyway</button>{' '}
              <button className="btn ghost" onClick={() => setConfirmFor(null)}>Cancel</button>
            </div>
          )}
        </div>
      )}
      {err && <div className="banner error" role="alert">{err}</div>}
      <Async load={load}>
        {(p) => {
          const open = p.rails.includes('razorpay') && !!p.direct_checkout;
          return (
            <>
              {!open && <div className="banner info" role="status">Website payments are paused. Diamonds are sold in the Dashuri Android app through Google Play.</div>}
              <ul className="grid packs">
                {p.items.map((i) => {
                  const bonus = bonusPercent(i, p.items);
                  return (
                    <li key={i.product_id} className="card pack">
                      <div className="pack-head">
                        <span className="muted">{i.label}</span>
                        {i.badge && <span className="chip">{i.badge}</span>}
                        {bonus > 0 && <span className="chip ok">+{bonus}% bonus</span>}
                      </div>
                      <strong className="pack-diamonds">{webDiamonds(i).toLocaleString('en-IN')} Diamonds</strong>
                      <div className="price">{rupees(i.price_paise)} <span className="fine">incl. GST</span></div>
                      {i.provisional && <div className="fine">Introductory price</div>}
                      {open && (
                        <button className="btn" disabled={busy !== null} onClick={() => void buy(i.product_id)}
                          aria-label={`Buy ${webDiamonds(i).toLocaleString('en-IN')} Diamonds for ${rupees(i.price_paise)}`}>
                          {busy === i.product_id ? 'Opening Razorpay…' : `Pay ${rupees(i.price_paise)}`}
                        </button>
                      )}
                    </li>
                  );
                })}
              </ul>
              {open && <p className="fine">Payments are processed by Razorpay (UPI, cards, net banking and wallets, as Razorpay offers them). Dashuri never sees your card or bank details. Bonus percentages compare each pack with the {rupees([...p.items].sort((a, b) => a.price_paise - b.price_paise)[0]?.price_paise ?? 0)} pack.</p>}
            </>
          );
        }}
      </Async>
      <p className="fine">See our <a href="/refunds/">Refunds</a>, <a href="/cancellation/">Cancellation</a> and <a href="/shipping/">Delivery</a> policies. <Link to="/purchases">Your purchases</Link>. Support: <a href="/contact/">Contact us</a>.</p>
    </section>
  );
}
