import type { CheckoutSuccess, GatewayOrder } from './types';

/**
 * Razorpay Checkout (https://razorpay.com/docs/payments/payment-gateway/web-integration/standard/).
 * The script is Razorpay's own, loaded from its domain only when the customer
 * presses Buy. Card, UPI and bank details are typed into Razorpay's frame, never
 * into Dashuri's page. The success response is only a hint: the server
 * verifies the signature and the captured payment before crediting.
 */
export const CHECKOUT_SCRIPT = 'https://checkout.razorpay.com/v1/checkout.js';

interface RazorpayResponse { razorpay_order_id: string; razorpay_payment_id: string; razorpay_signature: string }
interface RazorpayFailure { error?: { description?: string; reason?: string } }
interface RazorpayInstance { open(): void; on(event: 'payment.failed', cb: (r: RazorpayFailure) => void): void }
type RazorpayCtor = new (options: Record<string, unknown>) => RazorpayInstance;
declare global { interface Window { Razorpay?: RazorpayCtor } }

export type CheckoutOutcome =
  | { kind: 'paid'; response: CheckoutSuccess }
  /** Closed without a successful payment. lastError is Razorpay's message for the last failed attempt, if any. */
  | { kind: 'dismissed'; lastError: string | null };

/** How long to wait for checkout.js before telling the customer the window could not open. */
export const CHECKOUT_LOAD_TIMEOUT_MS = 15_000;

export class CheckoutLoadError extends Error {
  constructor(readonly reason: 'timeout' | 'failed') { super(`Razorpay Checkout did not load (${reason})`); }
}

let loading: Promise<RazorpayCtor> | null = null;

/**
 * Loads checkout.js once. Rejects with CheckoutLoadError if it fails (ad
 * blocker, network, CSP) or takes longer than timeoutMs. On failure the
 * script tag, its handlers and the timer are removed, so the next attempt
 * starts clean and a late load from the abandoned tag can resolve nothing.
 */
export function loadCheckout(doc: Document = document, timeoutMs = CHECKOUT_LOAD_TIMEOUT_MS): Promise<RazorpayCtor> {
  if (window.Razorpay) return Promise.resolve(window.Razorpay);
  if (loading) return loading;
  loading = new Promise<RazorpayCtor>((resolve, reject) => {
    const s = doc.createElement('script');
    s.src = CHECKOUT_SCRIPT;
    s.async = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const settle = (ok: boolean, reason: 'timeout' | 'failed' = 'failed') => {
      clearTimeout(timer);
      s.onload = null; s.onerror = null;
      if (ok && window.Razorpay) { resolve(window.Razorpay); return; }
      s.remove();
      reject(new CheckoutLoadError(reason));
    };
    s.onload = () => settle(true);
    s.onerror = () => settle(false);
    timer = setTimeout(() => settle(false, 'timeout'), timeoutMs);
    doc.head.appendChild(s);
  }).then(
    // Settled: later calls use window.Razorpay (success) or start a clean attempt (failure).
    (r) => { loading = null; return r; },
    (e) => { loading = null; throw e; },
  );
  return loading;
}

/** Opens Razorpay Checkout for a server-created order and resolves when the customer is done. */
export async function openCheckout(order: GatewayOrder, ctor?: RazorpayCtor): Promise<CheckoutOutcome> {
  const Razorpay = ctor ?? (await loadCheckout());
  return new Promise<CheckoutOutcome>((resolve) => {
    let lastError: string | null = null;
    let done = false;
    const finish = (o: CheckoutOutcome) => { if (!done) { done = true; resolve(o); } };
    const rzp = new Razorpay({
      key: order.key_id,
      order_id: order.provider_order_id,
      // Display only: Razorpay charges what the server put on the order.
      amount: order.amount_paise,
      currency: order.currency,
      name: order.checkout_name || 'Dashuri',
      description: order.description,
      prefill: order.contact ? { contact: order.contact } : {},
      notes: { dashuri_order_id: order.order_id },
      theme: { color: '#761c3b' },
      retry: { enabled: true },
      modal: { confirm_close: true, ondismiss: () => finish({ kind: 'dismissed', lastError }) },
      handler: (r: RazorpayResponse) => finish({
        kind: 'paid',
        response: { provider_order_id: r.razorpay_order_id, provider_payment_id: r.razorpay_payment_id, provider_signature: r.razorpay_signature },
      }),
    });
    rzp.on('payment.failed', (r) => { lastError = r.error?.description ?? 'The payment did not go through.'; });
    rzp.open();
  });
}
