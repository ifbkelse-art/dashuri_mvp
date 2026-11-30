import { describe, expect, it } from 'vitest';
import { DemoApi } from './DemoApi';

const mem = (): Storage => { const m = new Map<string, string>(); return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => void m.set(k, v), removeItem: (k) => void m.delete(k), clear: () => m.clear(), key: () => null, length: 0 } as Storage; };

describe('frontend-only demo backend', () => {
  it('only credits the demo wallet when the demo payment succeeds', async () => {
    const api = new DemoApi(mem());
    const { order } = await api.createPayUOrder('diamonds_small');
    expect((await api.wallet()).available_diamonds).toBe(0);
    api.settleDemoOrder(order.order_id, 'failure');
    expect((await api.payuOrder(order.order_id)).state).toBe('failed');
    expect((await api.wallet()).available_diamonds).toBe(0);
    const second = (await api.createPayUOrder('diamonds_small')).order;
    api.settleDemoOrder(second.order_id, 'success');
    api.settleDemoOrder(second.order_id, 'success'); // settling twice never double-credits
    expect((await api.wallet()).available_diamonds).toBe(12500);
    expect((await api.walletEntries()).items).toHaveLength(1);
  });
  it('treats under-18 as not eligible', async () => {
    const api = new DemoApi(mem());
    const y = new Date().getFullYear() - 16;
    expect((await api.declareAge(`${y}-01-01`)).eligible).toBe(false);
    expect((await api.declareAge('1990-01-01')).eligible).toBe(true);
  });
  it('hides blocked hosts and can unblock', async () => {
    const api = new DemoApi(mem());
    const first = (await api.hosts()).items[0];
    await api.block(first.user_id);
    expect((await api.hosts()).items.some((h) => h.user_id === first.user_id)).toBe(false);
    await api.unblock(first.user_id);
    expect((await api.hosts()).items.some((h) => h.user_id === first.user_id)).toBe(true);
  });
  it('keeps chat in the one conversation per host', async () => {
    const api = new DemoApi(mem());
    const a = await api.startConversation('demo-h1');
    const b = await api.startConversation('demo-h1');
    expect(b.id).toBe(a.id);
    await api.sendMessage(a.id, 'hello');
    expect((await api.messages(a.id)).items[0].body).toBe('hello');
  });
});
