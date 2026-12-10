import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { describeError } from '../lib/api';
import { rupees } from '../lib/money';
import { useLoad } from '../lib/useLoad';
import { Async } from '../components/ui';

/** Posts the server-signed fields to PayU's hosted checkout. The browser never sees the merchant salt. */
function submitToPayU(actionUrl: string, fields: Record<string, string>) {
  const f = document.createElement('form');
  f.method = 'POST'; f.action = actionUrl;
  for (const [k, v] of Object.entries(fields)) {
    const i = document.createElement('input');
    i.type = 'hidden'; i.name = k; i.value = v; f.appendChild(i);
  }
  document.body.appendChild(f);
  f.submit();
}

export function Buy() {
  const { api } = useAuth();
  const load = useLoad(() => api.packages(), [api]);
  const nav = useNavigate();
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);

  async function buy(productId: string) {
    setBusy(productId); setErr(null);
    try {
      const c = await api.createPayUOrder(productId);
      if (api.isDemo) nav(`/buy/demo/${encodeURIComponent(c.order.order_id)}`);
      else submitToPayU(c.action_url, c.fields);
    } catch (e) { setErr(describeError(e)); setBusy(null); }
  }

  return (
    <section>
      <h1 className="serif">Buy Diamonds</h1>
      <p className="muted">Diamonds are Dashuri's in-app currency. You spend them per minute on video calls with hosts and on gifts. They are added to your wallet only after PayU confirms your payment. They are not money and cannot be withdrawn.</p>
      {err && <div className="banner error" role="alert">{err}</div>}
      <Async load={load}>
        {(p) => {
          const payu = p.rails.includes('payu') || (!!api.isDemo && p.rails.includes('demo'));
          return (
            <>
              {!payu && <div className="banner info" role="status">Online payment is not available right now. Diamonds can be bought in the Android app.</div>}
              <ul className="grid">
                {p.items.map((i) => (
                  <li key={i.product_id} className="card">
                    <strong>{(i.direct_diamonds ?? i.diamonds).toLocaleString("en-IN")} Diamonds</strong>{i.badge && <span className="chip">{i.badge}</span>}
                    <div className="price">{rupees(i.price_paise)}</div>
                    {i.provisional && <div className="fine">Introductory price</div>}
                    {payu && <button className="btn" disabled={busy !== null} onClick={() => void buy(i.product_id)}>{busy === i.product_id ? 'Opening…' : api.isDemo ? 'Continue to demo checkout' : 'Pay with PayU'}</button>}
                  </li>
                ))}
              </ul>
              {payu && !api.isDemo && <p className="fine">You will pay on PayU's secure page (UPI, cards, net banking and wallets as PayU offers them). Dashuri never sees your card or bank details.</p>}
            </>
          );
        }}
      </Async>
      <p className="fine">See our <a href="/refunds/">Refunds</a>, <a href="/cancellation/">Cancellation</a> and <a href="/shipping/">Delivery</a> policies. Support: <a href="/contact/">Contact us</a>.</p>
    </section>
  );
}
