/**
 * Remembers the last checkout started in this browser, so a refresh, a closed
 * tab or a lost callback can always come back to the order's real state. It
 * holds only Dashuri's order id (no payment data) and is never used to decide
 * a credit: the result page asks the server.
 */
const KEY = 'dashuri-web-pending-order';
const MAX_AGE_MS = 48 * 60 * 60 * 1000;

export interface PendingOrder { orderId: string; userId: string; at: number }

export function rememberOrder(orderId: string, userId: string, store: Storage = localStorage, now = Date.now()) {
  try { store.setItem(KEY, JSON.stringify({ orderId, userId, at: now })); } catch { /* storage full or blocked: the order is still on the server */ }
}

export function pendingOrder(userId: string, store: Storage = localStorage, now = Date.now()): PendingOrder | null {
  try {
    const v = JSON.parse(store.getItem(KEY) ?? 'null') as PendingOrder | null;
    if (!v || typeof v.orderId !== 'string' || v.userId !== userId || now - v.at > MAX_AGE_MS) return null;
    return v;
  } catch { return null; }
}

export function forgetOrder(orderId: string, store: Storage = localStorage) {
  try {
    const v = JSON.parse(store.getItem(KEY) ?? 'null') as PendingOrder | null;
    if (v?.orderId === orderId) store.removeItem(KEY);
  } catch { /* ignore */ }
}
