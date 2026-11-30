// Frontend-only DEMO backend. It is used only when the app is built with VITE_DEMO=1.
// Everything here is sample data kept in this browser's localStorage: no server, no
// real account, no real payment and no real money. The UI labels it as a demo everywhere.
import type { ApiClient } from '../lib/api';
import { ApiError } from '../lib/api';
import type {
  AccountStatus, BlockedUser, ChatMessage, Consents, Conversation, HostDetail, MessagingPrivacy, PayUOrder, Profile, WalletEntry,
} from '../lib/types';

export const DEMO_CODE = '123456';
const KEY = 'dashuri-demo-state-v1';

const photo = (n: number) => `data:image/svg+xml;utf8,${encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 150"><rect width="120" height="150" fill="hsl(${n * 47},35%,82%)"/><circle cx="60" cy="58" r="26" fill="hsl(${n * 47},30%,62%)"/><rect x="24" y="94" width="72" height="60" rx="30" fill="hsl(${n * 47},30%,62%)"/></svg>`)}`;

const HOSTS: HostDetail[] = [
  { user_id: 'demo-h1', display_name: 'Ananya', photo_url: photo(1), photo_urls: [photo(1)], languages: ['Hindi', 'English'], level: 7, rate_per_minute: 60, availability: 'online', city: 'Mumbai', age: 26, is_verified: true, bio: 'Sample host. I enjoy talking about books, travel and food.' },
  { user_id: 'demo-h2', display_name: 'Meera', photo_url: photo(2), photo_urls: [photo(2)], languages: ['Tamil', 'English'], level: 5, rate_per_minute: 45, availability: 'online', city: 'Chennai', age: 24, is_verified: true, bio: 'Sample host. Music, movies and good conversation.' },
  { user_id: 'demo-h3', display_name: 'Kavya', photo_url: photo(3), photo_urls: [photo(3)], languages: ['Kannada', 'Hindi', 'English'], level: 4, rate_per_minute: 40, availability: 'online', city: 'Bengaluru', age: 27, is_verified: false, bio: 'Sample host. Happy to chat about tech and startups.' },
  { user_id: 'demo-h4', display_name: 'Riya', photo_url: photo(4), photo_urls: [photo(4)], languages: ['Hindi'], level: 3, rate_per_minute: 35, availability: 'online', city: 'Delhi', age: 25, is_verified: false, bio: 'Sample host. Fitness, cooking and festivals.' },
  { user_id: 'demo-h5', display_name: 'Sneha', photo_url: photo(5), photo_urls: [photo(5)], languages: ['Telugu', 'English'], level: 6, rate_per_minute: 55, availability: 'online', city: 'Hyderabad', age: 28, is_verified: true, bio: 'Sample host. Art, design and travel stories.' },
];

/** Same packs as the public Pricing page. Prices are in paise. */
export const DEMO_PACKS = [
  { product_id: 'diamonds_starter', diamonds: 4000, price_paise: 9900, label: 'Starter' },
  { product_id: 'diamonds_small', diamonds: 12500, price_paise: 29900, label: 'Small' },
  { product_id: 'diamonds_medium', diamonds: 26000, price_paise: 59900, label: 'Medium' },
  { product_id: 'diamonds_popular', diamonds: 54000, price_paise: 119900, label: 'Popular', badge: 'Popular' },
  { product_id: 'diamonds_large', diamonds: 140000, price_paise: 299900, label: 'Large' },
  { product_id: 'diamonds_premium', diamonds: 290000, price_paise: 599900, label: 'Premium' },
];

interface Conv { id: string; peer: string; peerName: string; messages: ChatMessage[]; unread: number }
interface State {
  signedIn: boolean; ageEligible: boolean; profile: Profile | null; rulesAccepted: boolean;
  diamonds: number; entries: WalletEntry[]; orders: Record<string, PayUOrder>;
  convs: Conv[]; blocked: BlockedUser[]; privacy: MessagingPrivacy; consents: Consents; deletionRequested: boolean;
}

const fresh = (): State => ({
  signedIn: false, ageEligible: false, profile: null, rulesAccepted: false, diamonds: 0, entries: [], orders: {},
  convs: [], blocked: [], privacy: { who_can_message: 'everyone' }, consents: { analytics: false, marketing: false }, deletionRequested: false,
});

const uid = () => crypto.randomUUID();
const wait = () => new Promise<void>((r) => setTimeout(r, 120));

export class DemoApi implements ApiClient {
  readonly isDemo = true;
  private s: State;
  constructor(private readonly store: Storage | null = (() => { try { return localStorage; } catch { return null; } })()) {
    let loaded: State | null = null;
    try { loaded = this.store ? (JSON.parse(this.store.getItem(KEY) ?? 'null') as State | null) : null; } catch { loaded = null; }
    this.s = loaded ?? fresh();
  }
  private save() { try { this.store?.setItem(KEY, JSON.stringify(this.s)); } catch { /* private mode: state lasts for this page only */ } }
  private async tick<T>(v: () => T): Promise<T> { await wait(); const out = v(); this.save(); return out; }

  // --- demo session helpers (used by DemoAuth) ---
  isSignedIn() { return this.s.signedIn; }
  signIn() { this.s.signedIn = true; this.save(); }
  signOut() { this.s.signedIn = false; this.save(); }
  reset() { this.s = fresh(); this.save(); }

  me = () => this.tick<AccountStatus>(() => ({
    user_id: 'demo-user', age_eligible: this.s.ageEligible, is_host: false, restriction: null,
    profile_complete: this.s.profile !== null, rules_accepted: this.s.rulesAccepted,
  }));
  profile = () => this.tick<Profile>(() => this.s.profile ?? { user_id: 'demo-user', display_name: '', bio: null, languages: [], photo_urls: [], is_host: false, level: 1 });
  updateProfile: ApiClient['updateProfile'] = (u) => this.tick(() => {
    const p = this.s.profile ?? { user_id: 'demo-user', display_name: '', bio: null, languages: [], photo_urls: [], is_host: false, level: 1 };
    this.s.profile = {
      ...p, display_name: u.display_name ?? p.display_name, bio: u.bio ?? p.bio, languages: u.languages ?? p.languages,
      gender: u.gender ?? p.gender, city: u.city_id ? { id: u.city_id, name: CITIES.find((c) => c.id === u.city_id)?.name ?? '', state: CITIES.find((c) => c.id === u.city_id)?.state ?? '' } : p.city,
    };
    return this.s.profile;
  });
  ageStatus = () => this.tick(() => ({ eligible: this.s.ageEligible }));
  declareAge: ApiClient['declareAge'] = (dob) => this.tick(() => {
    const d = new Date(dob); const now = new Date();
    let age = now.getFullYear() - d.getFullYear();
    if (now < new Date(now.getFullYear(), d.getMonth(), d.getDate())) age -= 1;
    this.s.ageEligible = Number.isFinite(age) && age >= 18;
    return { eligible: this.s.ageEligible };
  });
  acceptRules: ApiClient['acceptRules'] = () => this.tick(() => { this.s.rulesAccepted = true; return { user_id: 'demo-user', age_eligible: true, is_host: false, restriction: null, profile_complete: true, rules_accepted: true }; });
  cities: ApiClient['cities'] = (q = '') => this.tick(() => ({ items: CITIES.filter((c) => c.name.toLowerCase().includes(q.toLowerCase())) }));
  consents = () => this.tick(() => this.s.consents);
  setConsents: ApiClient['setConsents'] = (c) => this.tick(() => { this.s.consents = { ...c }; return this.s.consents; });
  messagingPrivacy = () => this.tick(() => this.s.privacy);
  setMessagingPrivacy: ApiClient['setMessagingPrivacy'] = (m) => this.tick(() => { this.s.privacy = m; return m; });
  requestDataExport = () => this.tick(() => undefined);
  requestDeletion = () => this.tick(() => { this.s.deletionRequested = true; });

  hosts: ApiClient['hosts'] = (o = {}) => this.tick(() => {
    const blocked = new Set(this.s.blocked.map((b) => b.user_id));
    const v = o.verification ?? 'all';
    return { items: HOSTS.filter((h) => !blocked.has(h.user_id) && (v === 'all' || (v === 'verified') === h.is_verified)), next_cursor: null };
  });
  summary = () => this.tick(() => ({ online_count: HOSTS.length - this.s.blocked.length }));
  hostDetail: ApiClient['hostDetail'] = (id) => this.tick(() => {
    const h = HOSTS.find((x) => x.user_id === id);
    if (!h) throw new ApiError(404, 'not_found', 'Host not found');
    return h;
  });

  conversations = () => this.tick(() => ({
    items: this.s.convs.map<Conversation>((c) => ({
      id: c.id, peer_user_id: c.peer, peer_display_name: c.peerName, last_message_preview: c.messages.at(-1)?.body ?? null,
      unread_count: c.unread, updated_at: c.messages.at(-1)?.sent_at ?? new Date().toISOString(),
    })).reverse(),
  }));
  startConversation: ApiClient['startConversation'] = (peer) => this.tick(() => {
    const h = HOSTS.find((x) => x.user_id === peer);
    if (!h) throw new ApiError(404, 'not_found', 'Host not found');
    let c = this.s.convs.find((x) => x.peer === peer);
    if (!c) { c = { id: uid(), peer, peerName: h.display_name, messages: [], unread: 0 }; this.s.convs.push(c); }
    return { id: c.id, peer_user_id: peer, peer_display_name: h.display_name, last_message_preview: null, unread_count: 0, updated_at: new Date().toISOString() };
  });
  messages: ApiClient['messages'] = (id) => this.tick(() => ({ items: [...(this.s.convs.find((c) => c.id === id)?.messages ?? [])].reverse(), next_cursor: null }));
  sendMessage: ApiClient['sendMessage'] = (id, body) => this.tick(() => {
    const c = this.s.convs.find((x) => x.id === id);
    if (!c) throw new ApiError(404, 'not_found', 'Conversation not found');
    const m: ChatMessage = { id: uid(), conversation_id: id, sender_id: 'demo-user', body, sent_at: new Date().toISOString(), kind: 'text', context: 'chat' };
    c.messages.push(m);
    return m;
  });
  markRead: ApiClient['markRead'] = (id) => this.tick(() => { const c = this.s.convs.find((x) => x.id === id); if (c) c.unread = 0; });

  blocks = () => this.tick(() => ({ items: this.s.blocked }));
  block: ApiClient['block'] = (userId) => this.tick(() => {
    const b: BlockedUser = { user_id: userId, display_name: HOSTS.find((h) => h.user_id === userId)?.display_name ?? 'Member', blocked_at: new Date().toISOString() };
    this.s.blocked = [...this.s.blocked.filter((x) => x.user_id !== userId), b];
    return b;
  });
  unblock: ApiClient['unblock'] = (userId) => this.tick(() => { this.s.blocked = this.s.blocked.filter((b) => b.user_id !== userId); });
  report: ApiClient['report'] = () => this.tick(() => ({ id: uid() }));

  wallet = () => this.tick(() => ({
    purchased_diamonds: this.s.diamonds, promotional_diamonds: 0, reserved_diamonds: 0, available_diamonds: this.s.diamonds,
    beans_on_hold: 0, beans_available: 0, beans_pending_payout: 0,
  }));
  walletEntries: ApiClient['walletEntries'] = () => this.tick(() => ({ items: [...this.s.entries].reverse(), next_cursor: null }));
  packages = () => this.tick(() => ({ items: DEMO_PACKS, rails: ['demo'] }));

  /** Demo checkout: creates a demo order. No payment provider is contacted. */
  createPayUOrder: ApiClient['createPayUOrder'] = (productId) => this.tick(() => {
    const p = DEMO_PACKS.find((x) => x.product_id === productId);
    if (!p) throw new ApiError(404, 'product_unknown', 'Unknown package');
    const order: PayUOrder = { order_id: `demo_${uid().slice(0, 12)}`, product_id: p.product_id, amount_paise: p.price_paise, diamonds: p.diamonds, state: 'created', diamonds_credited: 0 };
    this.s.orders[order.order_id] = order;
    return { order, action_url: '', fields: {} };
  });
  payuOrder: ApiClient['payuOrder'] = (id) => this.tick(() => {
    const o = this.s.orders[id];
    if (!o) throw new ApiError(404, 'not_found', 'Order not found');
    return o;
  });
  /** Settles a demo order in the chosen state, the way the server would after the provider confirms. */
  settleDemoOrder(id: string, outcome: 'success' | 'failure' | 'cancel') {
    const o = this.s.orders[id];
    if (!o || o.state === 'credited') return;
    if (outcome === 'success') {
      o.state = 'credited'; o.diamonds_credited = o.diamonds; this.s.diamonds += o.diamonds;
      this.s.entries.push({ id: uid(), currency: 'DIAMOND', kind: 'purchase_credit', amount: o.diamonds, created_at: new Date().toISOString(), reference: o.order_id });
    } else o.state = outcome === 'cancel' ? 'expired' : 'failed';
    this.save();
  }
}

const CITIES = [
  { id: 'c-mum', name: 'Mumbai', state: 'Maharashtra' }, { id: 'c-del', name: 'Delhi', state: 'Delhi' }, { id: 'c-blr', name: 'Bengaluru', state: 'Karnataka' },
  { id: 'c-che', name: 'Chennai', state: 'Tamil Nadu' }, { id: 'c-hyd', name: 'Hyderabad', state: 'Telangana' }, { id: 'c-pal', name: 'Palani', state: 'Tamil Nadu' },
];
