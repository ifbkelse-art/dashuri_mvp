import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes, useLocation } from 'react-router-dom';
import { Buy, NOT_OPENED, bonusPercent, keepKeyAfter } from './pages/Buy';
import { BuyResult, GIVE_UP_MS, POLL_MS, isDefinitive } from './pages/BuyResult';
import { Purchases } from './pages/Purchases';
import { rupees } from './lib/money';
import { forgetOrder, pendingOrder, rememberOrder } from './lib/pendingOrder';
import { CHECKOUT_SCRIPT, CheckoutLoadError, loadCheckout, openCheckout } from './lib/razorpay';
import { ApiError } from './lib/api';
import type { ApiClient } from './lib/api';
import type { DiamondPackageItem, GatewayOrder, PackageList } from './lib/types';
import { withAuth } from './test/helpers';

// The eight Economy V2 packs, exactly as GET /v1/purchases/packages returns them.
const V2: DiamondPackageItem[] = [
  ['diamonds_1020', 1020, 1200, 1900], ['diamonds_2680', 2680, 3150, 4900], ['diamonds_5570', 5570, 6550, 9900],
  ['diamonds_14400', 14400, 16940, 24900], ['diamonds_29395', 29395, 34580, 49900], ['diamonds_59915', 59915, 70490, 99900],
  ['diamonds_152560', 152560, 179480, 249900], ['diamonds_307855', 307855, 362180, 499900],
].map(([product_id, diamonds, direct_diamonds, price_paise]) => ({ product_id, diamonds, direct_diamonds, price_paise, label: String(direct_diamonds) } as DiamondPackageItem));
const ON: PackageList = { items: V2, rails: ['google_play', 'razorpay'], direct_checkout: { bonus_bps: 0 } };

const order = (o: Partial<GatewayOrder> = {}): GatewayOrder => ({
  order_id: 'ord_1', provider: 'razorpay', provider_order_id: 'order_RZP1', key_id: 'rzp_test_public', product_id: 'diamonds_59915',
  amount_paise: 99900, currency: 'INR', diamonds: 70490, environment: 'test', state: 'created', refund_state: 'none', channel: 'web',
  diamonds_credited: 0, checkout_name: 'Dashuri', description: '70,490 Diamonds', ...o,
});
const wallet = async () => ({ purchased_diamonds: 0, promotional_diamonds: 0, reserved_diamonds: 0, available_diamonds: 0, beans_on_hold: 0, beans_available: 0, beans_pending_payout: 0 });
const paid = { kind: 'paid' as const, response: { provider_order_id: 'order_RZP1', provider_payment_id: 'pay_1', provider_signature: 'sig' } };

function Where() { const l = useLocation(); return <p data-testid="where">{l.pathname + l.search}</p>; }
const buyPage = (api: Partial<ApiClient>, open = vi.fn()) => render(withAuth({ packages: async () => ON, wallet, ...api },
  <Routes><Route path="/buy" element={<Buy openCheckout={open} />} /><Route path="/buy/result" element={<Where />} /></Routes>, '/buy'));

beforeEach(() => localStorage.clear());

describe('Buy Diamonds (website, Razorpay)', () => {
  it('lists all eight Economy V2 packs with the direct Diamonds, price and bonus', async () => {
    buyPage({});
    for (const p of V2) {
      expect(await screen.findByText(`${p.direct_diamonds!.toLocaleString('en-IN')} Diamonds`)).toBeInTheDocument();
      expect(screen.getByRole('button', { name: `Buy ${p.direct_diamonds!.toLocaleString('en-IN')} Diamonds for ${rupees(p.price_paise)}` })).toBeEnabled();
    }
    expect(bonusPercent(V2[0], V2)).toBe(0);
    expect(bonusPercent(V2[7], V2)).toBeGreaterThan(bonusPercent(V2[3], V2));
  });
  it('offers no payment when the server has website checkout off', async () => {
    buyPage({ packages: async () => ({ ...ON, direct_checkout: null }) });
    expect(await screen.findByText(/Website payments are paused/i)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Buy / })).toBeNull();
    expect(screen.queryByText(/Payments are processed by Razorpay/)).toBeNull();
  });
  it('offers no payment when Razorpay is not a rail', async () => {
    buyPage({ packages: async () => ({ ...ON, rails: ['google_play'] }) });
    expect(await screen.findByText(/Website payments are paused/i)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Buy / })).toBeNull();
  });
  it('success: creates a web order, opens Checkout, has the server verify, then shows the result', async () => {
    const createOrder = vi.fn().mockResolvedValue(order());
    const verifyOrder = vi.fn().mockResolvedValue(order({ state: 'credited', diamonds_credited: 70490 }));
    const open = vi.fn().mockResolvedValue(paid);
    buyPage({ createOrder, verifyOrder }, open);
    await userEvent.click(await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ }));
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('/buy/result?order=ord_1'));
    expect(createOrder).toHaveBeenCalledWith('diamonds_59915', expect.any(String));
    expect(createOrder.mock.calls[0][1].length).toBeGreaterThanOrEqual(16);
    expect(open).toHaveBeenCalledWith(order());
    expect(verifyOrder).toHaveBeenCalledWith('ord_1', paid.response, expect.any(String));
    expect(pendingOrder('me')).toBeNull(); // credited: nothing left to recover
  });
  it('cancelled: closing Checkout goes to the result page, which asks the server', async () => {
    const verifyOrder = vi.fn();
    buyPage({ createOrder: vi.fn().mockResolvedValue(order()), verifyOrder }, vi.fn().mockResolvedValue({ kind: 'dismissed', lastError: null }));
    await userEvent.click(await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ }));
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('order=ord_1'));
    expect(verifyOrder).not.toHaveBeenCalled();
    expect(pendingOrder('me')?.orderId).toBe('ord_1'); // kept so a late UPI payment can be found again
  });
  it('callback failure: a failed verify call still goes to the result page (server decides)', async () => {
    buyPage({ createOrder: vi.fn().mockResolvedValue(order()), verifyOrder: vi.fn().mockRejectedValue(new Error('network')) }, vi.fn().mockResolvedValue(paid));
    await userEvent.click(await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ }));
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('order=ord_1'));
    expect(pendingOrder('me')?.orderId).toBe('ord_1');
  });
  it('network loss creating the order: shows an error and retries with the same idempotency key', async () => {
    const createOrder = vi.fn().mockRejectedValueOnce(new ApiError(0, 'network', 'offline')).mockResolvedValue(order());
    buyPage({ createOrder, verifyOrder: vi.fn().mockResolvedValue(order({ state: 'credited' })) }, vi.fn().mockResolvedValue(paid));
    const btn = await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ });
    await userEvent.click(btn);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    await userEvent.click(btn);
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(2));
    expect(createOrder.mock.calls[1][1]).toBe(createOrder.mock.calls[0][1]);
  });
  it('a new attempt after a completed one gets a new idempotency key', async () => {
    const createOrder = vi.fn().mockResolvedValue(order());
    const expired = async () => order({ state: 'expired' }); // the remembered first order is finished
    const { unmount } = buyPage({ createOrder, order: expired }, vi.fn().mockResolvedValue({ kind: 'dismissed', lastError: null }));
    await userEvent.click(await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(1));
    unmount();
    buyPage({ createOrder, order: expired }, vi.fn().mockResolvedValue({ kind: 'dismissed', lastError: null }));
    await userEvent.click(await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(2));
    expect(createOrder.mock.calls[1][1]).not.toBe(createOrder.mock.calls[0][1]);
  });
  it('blocks double submits while an attempt is running', async () => {
    let release: (o: GatewayOrder) => void = () => {};
    const createOrder = vi.fn(() => new Promise<GatewayOrder>((r) => { release = r; }));
    buyPage({ createOrder }, vi.fn().mockResolvedValue({ kind: 'dismissed', lastError: null }));
    const btn = await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ });
    fireEvent.click(btn); fireEvent.click(btn); // same tick: the second must be ignored
    await userEvent.click(btn);
    fireEvent.click(screen.getByRole('button', { name: /Buy 1,200 Diamonds/ })); // another pack too
    for (const b of screen.getAllByRole('button', { name: /^Buy / })) expect(b).toBeDisabled();
    expect(createOrder).toHaveBeenCalledTimes(1);
    release(order());
    await waitFor(() => expect(screen.getByTestId('where')).toBeInTheDocument());
  });
  it('Checkout script blocked: tells the customer they were not charged', async () => {
    buyPage({ createOrder: vi.fn().mockResolvedValue(order()) }, vi.fn().mockRejectedValue(new Error('blocked')));
    await userEvent.click(await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ }));
    expect(await screen.findByText(NOT_OPENED)).toBeInTheDocument();
    expect(pendingOrder('me')).toBeNull(); // nothing to recover: the window never opened
    expect(screen.getByRole('button', { name: /Buy 70,490 Diamonds/ })).toBeEnabled(); // can retry
  });
  it('server switched web checkout off between page load and click', async () => {
    buyPage({ createOrder: vi.fn().mockRejectedValue(new ApiError(409, 'alternative_billing_required', 'x')) });
    await userEvent.click(await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ }));
    expect(await screen.findByText(/Website payments are paused/)).toBeInTheDocument();
  });
  it('page refresh: a remembered order is offered for a status check', async () => {
    rememberOrder('ord_9', 'me');
    buyPage({ order: async () => { throw new ApiError(0, 'network', 'offline'); } });
    expect(await screen.findByRole('link', { name: /check its status/i })).toHaveAttribute('href', '/buy/result?order=ord_9');
  });
});

describe('payment result comes only from the server', () => {
  afterEach(() => vi.useRealTimers());
  const page = (orderFn: ApiClient['order'], state?: object) => render(withAuth({ order: orderFn },
    <Routes><Route path="/buy/result" element={<BuyResult />} /></Routes>, state ? { pathname: '/buy/result', search: '?order=ord_1', state } as never : '/buy/result?order=ord_1'));

  it('credited', async () => {
    rememberOrder('ord_1', 'me');
    page(async () => order({ state: 'credited', diamonds_credited: 70490 }));
    expect(await screen.findByText(/70,490 Diamonds were added/)).toBeInTheDocument();
    expect(pendingOrder('me')).toBeNull();
  });
  it('failed: no credit and a retry', async () => {
    page(async () => order({ state: 'failed' }));
    expect(await screen.findByText(/did not go through/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /try again/i })).toHaveAttribute('href', '/buy');
  });
  it('expired: no credit and a retry', async () => {
    page(async () => order({ state: 'expired' }));
    expect(await screen.findByText(/not completed in time/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /try again/i })).toBeInTheDocument();
  });
  it('pending → captured: keeps polling until the server credits', async () => {
    const fn = vi.fn().mockResolvedValueOnce(order()).mockResolvedValueOnce(order()).mockResolvedValue(order({ state: 'credited', diamonds_credited: 70490 }));
    vi.useFakeTimers({ shouldAdvanceTime: true });
    page(fn);
    expect(await screen.findByText(/Confirming your payment/)).toBeInTheDocument();
    await act(async () => { await vi.advanceTimersByTimeAsync(POLL_MS * 2 + 10); });
    expect(await screen.findByText(/70,490 Diamonds were added/)).toBeInTheDocument();
    expect(fn).toHaveBeenCalledTimes(3);
  });
  it('closed Checkout but paid in the UPI app: explains, warns against paying twice, never shows success', async () => {
    page(async () => order(), { dismissed: true, lastError: 'Payment declined by bank' });
    expect(await screen.findByText(/payment window was closed \(Payment declined by bank\)/)).toBeInTheDocument();
    expect(screen.getByText(/charged twice/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /start a new payment/i })).toHaveAttribute('href', '/buy');
    expect(screen.queryByText(/Payment confirmed|were added/)).toBeNull();
  });
  it('still pending after the wait: says it will be credited automatically and can check again', async () => {
    const fn = vi.fn().mockResolvedValue(order());
    vi.useFakeTimers({ shouldAdvanceTime: true });
    page(fn);
    await screen.findByText(/Confirming your payment/);
    await act(async () => { await vi.advanceTimersByTimeAsync(GIVE_UP_MS + POLL_MS * 2); });
    expect(await screen.findByText(/added automatically/)).toBeInTheDocument();
    const calls = fn.mock.calls.length;
    await userEvent.click(screen.getByRole('button', { name: /check again/i }));
    await waitFor(() => expect(fn.mock.calls.length).toBeGreaterThan(calls));
  });
  it('network loss while checking: shows the error and keeps trying', async () => {
    const fn = vi.fn().mockRejectedValueOnce(new ApiError(0, 'network', 'offline')).mockResolvedValue(order({ state: 'credited', diamonds_credited: 70490 }));
    vi.useFakeTimers({ shouldAdvanceTime: true });
    page(fn);
    expect(await screen.findByText(/keep checking/)).toBeInTheDocument();
    await act(async () => { await vi.advanceTimersByTimeAsync(POLL_MS + 10); });
    expect(await screen.findByText(/70,490 Diamonds were added/)).toBeInTheDocument();
  });
  it('a forged or foreign order id: stops at once, never shows success, offers recovery', async () => {
    const fn = vi.fn().mockRejectedValue(new ApiError(404, 'not_found', 'Order not found'));
    vi.useFakeTimers({ shouldAdvanceTime: true });
    page(fn);
    expect(await screen.findByRole('alert')).toHaveTextContent('Order not found');
    await act(async () => { await vi.advanceTimersByTimeAsync(POLL_MS * 5); });
    expect(fn).toHaveBeenCalledTimes(1); // no polling after a definitive error
    expect(screen.queryByText(/keep checking/)).toBeNull();
    expect(screen.queryByText(/were added/)).toBeNull();
    expect(screen.getByRole('link', { name: /back to buy diamonds/i })).toHaveAttribute('href', '/buy');
    await userEvent.click(screen.getByRole('button', { name: /check again/i }));
    await waitFor(() => expect(fn).toHaveBeenCalledTimes(2));
  });
  it('network errors until the time limit: stops, stops promising to keep checking, offers Check again', async () => {
    const fn = vi.fn().mockRejectedValueOnce(new ApiError(0, 'network', 'offline'));
    vi.useFakeTimers({ shouldAdvanceTime: true });
    fn.mockRejectedValue(new ApiError(0, 'network', 'offline'));
    page(fn);
    expect(await screen.findByText(/keep checking/)).toBeInTheDocument();
    await act(async () => { await vi.advanceTimersByTimeAsync(GIVE_UP_MS + POLL_MS * 2); });
    await waitFor(() => expect(screen.queryByText(/keep checking/)).toBeNull());
    const calls = fn.mock.calls.length;
    await act(async () => { await vi.advanceTimersByTimeAsync(POLL_MS * 3); });
    expect(fn.mock.calls.length).toBe(calls); // really stopped
    fn.mockResolvedValue(order({ state: 'credited', diamonds_credited: 70490 }));
    await userEvent.click(screen.getByRole('button', { name: /check again/i }));
    expect(await screen.findByText(/70,490 Diamonds were added/)).toBeInTheDocument();
  });
  it('classifies definitive errors', () => {
    expect(isDefinitive(new ApiError(404, 'not_found', ''))).toBe(true);
    expect(isDefinitive(new ApiError(403, 'forbidden', ''))).toBe(true);
    expect(isDefinitive(new ApiError(0, 'network', ''))).toBe(false);
    expect(isDefinitive(new ApiError(503, 'unavailable', ''))).toBe(false);
    expect(isDefinitive(new ApiError(429, 'rate_limited', ''))).toBe(false);
  });
});

describe('purchase history', () => {
  it('shows web and Play purchases with their state', async () => {
    render(withAuth({ purchaseHistory: async () => ({ next_cursor: null, items: [
      { purchase_id: 'p1', product_id: 'diamonds_59915', diamonds: 70490, price_paise: 99900, rail: 'razorpay', state: 'credited', order_id: 'ord_1', created_at: '2026-12-10T10:00:00Z', refund_state: null },
      { purchase_id: 'p2', product_id: 'diamonds_1020', diamonds: 1020, price_paise: null, rail: 'google_play', state: 'reversed', order_id: null, created_at: '2026-12-09T10:00:00Z', refund_state: null },
    ] }) }, <Purchases />));
    expect(await screen.findByText('70,490 Diamonds')).toBeInTheDocument();
    expect(screen.getByText(/Website \(Razorpay\)/)).toBeInTheDocument();
    expect(screen.getByText('Refunded')).toBeInTheDocument();
    expect(screen.getByText('Added to wallet')).toBeInTheDocument();
  });
  it('empty', async () => {
    render(withAuth({ purchaseHistory: async () => ({ items: [], next_cursor: null }) }, <Purchases />));
    expect(await screen.findByText('No purchases yet')).toBeInTheDocument();
  });
});

describe('pending order memory', () => {
  it('is per user, expires, and is forgotten only for its own order', () => {
    const now = Date.now();
    rememberOrder('o1', 'u1', localStorage, now);
    expect(pendingOrder('u2')).toBeNull();
    expect(pendingOrder('u1', localStorage, now + 49 * 3600_000)).toBeNull();
    forgetOrder('other');
    expect(pendingOrder('u1', localStorage, now)?.orderId).toBe('o1');
    forgetOrder('o1');
    expect(pendingOrder('u1', localStorage, now)).toBeNull();
  });
});

describe('Razorpay Checkout wrapper', () => {
  type Opts = { key: string; order_id: string; amount: number; handler: (r: object) => void; modal: { ondismiss: () => void } };
  const fake = () => {
    const inst = { opts: null as Opts | null, failed: null as ((r: object) => void) | null, open: vi.fn() };
    const Ctor = vi.fn(function (this: unknown, o: Opts) { inst.opts = o; return { open: inst.open, on: (_: string, cb: (r: object) => void) => { inst.failed = cb; } }; });
    return { inst, Ctor: Ctor as never };
  };
  it('passes only the server order (public key, provider order id) and maps the success response', async () => {
    const { inst, Ctor } = fake();
    const p = openCheckout(order(), Ctor);
    expect(inst.opts!.key).toBe('rzp_test_public');
    expect(inst.opts!.order_id).toBe('order_RZP1');
    expect(inst.open).toHaveBeenCalled();
    inst.opts!.handler({ razorpay_order_id: 'order_RZP1', razorpay_payment_id: 'pay_1', razorpay_signature: 'sig' });
    await expect(p).resolves.toEqual(paid);
  });
  it('a failed attempt then closing reports the failure as dismissed', async () => {
    const { inst, Ctor } = fake();
    const p = openCheckout(order(), Ctor);
    inst.failed!({ error: { description: 'Payment declined by bank' } });
    inst.opts!.modal.ondismiss();
    await expect(p).resolves.toEqual({ kind: 'dismissed', lastError: 'Payment declined by bank' });
  });
});

describe('idempotency key lifecycle', () => {
  it('keeps the key only when the same request may safely be sent again', () => {
    expect(keepKeyAfter(new ApiError(0, 'network', ''))).toBe(true);
    expect(keepKeyAfter(new ApiError(503, 'unavailable', ''))).toBe(true);
    expect(keepKeyAfter(new ApiError(409, 'request_in_progress', ''))).toBe(true);
    expect(keepKeyAfter(new Error('token'))).toBe(true);
    expect(keepKeyAfter(new ApiError(422, 'alternative_billing_required', ''))).toBe(false);
    expect(keepKeyAfter(new ApiError(429, 'too_many_orders', ''))).toBe(false);
    expect(keepKeyAfter(new ApiError(404, 'product_unknown', ''))).toBe(false);
  });
  const twoPresses = async (first: Error) => {
    const createOrder = vi.fn().mockRejectedValueOnce(first).mockResolvedValue(order());
    buyPage({ createOrder, verifyOrder: vi.fn().mockResolvedValue(order({ state: 'credited' })) }, vi.fn().mockResolvedValue(paid));
    const btn = await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ });
    await userEvent.click(btn);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    await userEvent.click(btn);
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(2));
    return createOrder.mock.calls.map((c) => c[1] as string);
  };
  it('a definitive refusal (too many attempts) gets a NEW key, so the stored refusal is not replayed', async () => {
    const [a, b] = await twoPresses(new ApiError(429, 'too_many_orders', 'too many checkout attempts'));
    expect(b).not.toBe(a);
  });
  it('payments switched off: shows the message and the next press uses a new key', async () => {
    const [a, b] = await twoPresses(new ApiError(422, 'alternative_billing_required', 'x'));
    expect(b).not.toBe(a);
  });
  it('a server error (5xx, not stored by the server) keeps the key', async () => {
    const [a, b] = await twoPresses(new ApiError(503, 'unavailable', 'down'));
    expect(b).toBe(a);
  });
  it('a different pack after a failure gets its own key', async () => {
    const createOrder = vi.fn().mockRejectedValueOnce(new ApiError(0, 'network', 'offline')).mockResolvedValue(order());
    buyPage({ createOrder }, vi.fn().mockResolvedValue({ kind: 'dismissed', lastError: null }));
    await userEvent.click(await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ }));
    await screen.findByRole('alert');
    await userEvent.click(screen.getByRole('button', { name: /Buy 1,200 Diamonds/ }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(2));
    expect(createOrder.mock.calls[1][1]).not.toBe(createOrder.mock.calls[0][1]);
  });
});

describe('a payment still pending (UPI) is not paid twice by accident', () => {
  it('warns and asks for confirmation before starting another payment', async () => {
    rememberOrder('ord_9', 'me');
    const createOrder = vi.fn().mockResolvedValue(order());
    buyPage({ order: async () => order({ order_id: 'ord_9' }), createOrder }, vi.fn().mockResolvedValue({ kind: 'dismissed', lastError: null }));
    expect(await screen.findByText(/still being confirmed/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /Buy 70,490 Diamonds/ }));
    expect(createOrder).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: /cancel/i }));
    expect(screen.queryByRole('button', { name: /pay again anyway/i })).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: /Buy 70,490 Diamonds/ }));
    await userEvent.click(screen.getByRole('button', { name: /pay again anyway/i }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(1));
  });
  it('a remembered order the server reports finished is forgotten and does not block', async () => {
    rememberOrder('ord_9', 'me');
    const createOrder = vi.fn().mockResolvedValue(order());
    buyPage({ order: async () => order({ order_id: 'ord_9', state: 'credited' }), createOrder }, vi.fn().mockResolvedValue({ kind: 'dismissed', lastError: null }));
    await waitFor(() => expect(screen.queryByText(/started a payment recently/)).toBeNull());
    expect(screen.queryByText(/still being confirmed/)).toBeNull();
    await userEvent.click(await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ }));
    await waitFor(() => expect(createOrder).toHaveBeenCalledTimes(1));
  });
});

describe('dismissed checkout end to end (Buy → result page)', () => {
  it('never shows payment success while the server says the order is open', async () => {
    render(withAuth({ packages: async () => ON, wallet, createOrder: vi.fn().mockResolvedValue(order()), order: async () => order(), verifyOrder: vi.fn() },
      <Routes><Route path="/buy" element={<Buy openCheckout={vi.fn().mockResolvedValue({ kind: 'dismissed', lastError: null })} />} /><Route path="/buy/result" element={<BuyResult />} /></Routes>, '/buy'));
    await userEvent.click(await screen.findByRole('button', { name: /Buy 70,490 Diamonds/ }));
    expect(await screen.findByText(/payment window was closed/)).toBeInTheDocument();
    expect(screen.queryByText(/Payment confirmed|were added/)).toBeNull();
  });
});

describe('Razorpay script loading', () => {
  const scripts = () => Array.from(document.head.querySelectorAll(`script[src="${CHECKOUT_SCRIPT}"]`)) as HTMLScriptElement[];
  afterEach(() => { vi.useRealTimers(); delete window.Razorpay; scripts().forEach((s) => s.remove()); });

  it('a load failure rejects, removes the tag, and a retry starts clean with one tag', async () => {
    const p = loadCheckout(document, 1000);
    expect(scripts()).toHaveLength(1);
    scripts()[0].dispatchEvent(new Event('error'));
    await expect(p).rejects.toMatchObject({ reason: 'failed' });
    expect(scripts()).toHaveLength(0);
    const retry = loadCheckout(document, 1000);
    expect(scripts()).toHaveLength(1);
    window.Razorpay = vi.fn() as never;
    scripts()[0].dispatchEvent(new Event('load'));
    await expect(retry).resolves.toBe(window.Razorpay);
  });
  it('times out after the limit, cleans up, and a late load of the abandoned tag does nothing', async () => {
    vi.useFakeTimers();
    const p = loadCheckout(document, 15_000);
    const tag = scripts()[0];
    const settled = expect(p).rejects.toBeInstanceOf(CheckoutLoadError);
    await vi.advanceTimersByTimeAsync(14_999);
    expect(scripts()).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    await settled;
    await expect(p).rejects.toMatchObject({ reason: 'timeout' });
    expect(scripts()).toHaveLength(0);
    expect(tag.onload).toBeNull();
    expect(tag.onerror).toBeNull();
    expect(vi.getTimerCount()).toBe(0);
  });
  it('a successful load clears its timer and is reused', async () => {
    vi.useFakeTimers();
    const p = loadCheckout(document, 15_000);
    window.Razorpay = vi.fn() as never;
    scripts()[0].dispatchEvent(new Event('load'));
    await expect(p).resolves.toBe(window.Razorpay);
    expect(vi.getTimerCount()).toBe(0);
    await expect(loadCheckout(document)).resolves.toBe(window.Razorpay);
    expect(scripts()).toHaveLength(1);
  });
  it('a script that loads but defines no Razorpay is a failure', async () => {
    const p = loadCheckout(document, 1000);
    scripts()[0].dispatchEvent(new Event('load'));
    await expect(p).rejects.toMatchObject({ reason: 'failed' });
    expect(scripts()).toHaveLength(0);
  });
});
