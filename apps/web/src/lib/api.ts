import type {
  AccountStatus, AgeStatus, BlockedUser, ChatMessage, City, Consents, Conversation, HostCard, HostDetail, MessagingPrivacy, Page,
  CheckoutSuccess, GatewayOrder, PackageList, Profile, PurchaseHistoryItem, ProfileUpdate, ReportCategory, WalletEntry, WalletSummary,
} from './types';

/** A problem+json error from the API, or a network failure (status 0). */
export class ApiError extends Error {
  constructor(readonly status: number, readonly code: string, message: string) { super(message); }
}

export function describeError(e: unknown): string {
  if (!(e instanceof ApiError)) return 'Something went wrong. Please try again.';
  if (e.status === 0) return "Can't reach the server. Check your connection and try again.";
  if (e.status === 401) return 'Your session has ended. Please sign in again.';
  if (e.status === 429) return 'Too many requests. Please wait a moment.';
  return e.message || 'Request failed.';
}

type TokenSource = () => Promise<string | null>;

export class Api {
  constructor(private readonly baseUrl: string, private readonly token: TokenSource, private readonly http: typeof fetch = (...a) => fetch(...a)) {}

  private get<T>(path: string): Promise<T> { return this.request<T>('GET', path); }

  /**
   * idempotencyKey: pass the same key when retrying the same action (e.g. a
   * checkout attempt after a network error) so the server replays its first
   * answer instead of acting twice. Otherwise each write gets a fresh key.
   */
  private async request<T>(method: string, path: string, body?: unknown, idempotencyKey?: string): Promise<T> {
    const headers: Record<string, string> = { Accept: 'application/json' };
    if (body !== undefined) { headers['Content-Type'] = 'application/json'; headers['Idempotency-Key'] = idempotencyKey ?? crypto.randomUUID(); }
    const t = await this.token();
    if (t) headers.Authorization = `Bearer ${t}`;
    let res: Response;
    try { res = await this.http(this.baseUrl + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) }); } catch { throw new ApiError(0, 'network', 'Network error'); }
    if (res.status === 204) return undefined as T;
    const text = await res.text();
    let json: unknown = null;
    try { json = text ? JSON.parse(text) : null; } catch { json = null; }
    if (!res.ok) {
      const p = (json ?? {}) as { rule?: string; code?: string; title?: string; detail?: string };
      throw new ApiError(res.status, p.rule ?? p.code ?? String(res.status), p.detail ?? p.title ?? `HTTP ${res.status}`);
    }
    return json as T;
  }

  me = () => this.get<AccountStatus>('/v1/me');
  profile = () => this.get<Profile>('/v1/me/profile');
  updateProfile = (u: ProfileUpdate) => this.request<Profile>('PATCH', '/v1/me/profile', u);
  ageStatus = () => this.get<AgeStatus>('/v1/me/age');
  declareAge = (dateOfBirth: string) => this.request<AgeStatus>('POST', '/v1/me/age/declaration', { date_of_birth: dateOfBirth });
  acceptRules = (version: string) => this.request<AccountStatus>('POST', '/v1/me/rules-acceptance', { version });
  cities = (query = '') => this.get<{ items: City[] }>(`/v1/locations/cities${query ? `?query=${encodeURIComponent(query)}` : ''}`);
  consents = () => this.get<Consents>('/v1/me/consents');
  setConsents = (c: Pick<Consents, 'analytics' | 'marketing'>) => this.request<Consents>('PUT', '/v1/me/consents', c);
  messagingPrivacy = () => this.get<MessagingPrivacy>('/v1/me/messaging-privacy');
  setMessagingPrivacy = (m: MessagingPrivacy) => this.request<MessagingPrivacy>('PUT', '/v1/me/messaging-privacy', m);
  requestDataExport = () => this.request<void>('POST', '/v1/me/data-exports', {});
  requestDeletion = () => this.request<void>('POST', '/v1/me/deletion-requests', {});
  hostDetail = (id: string) => this.get<HostDetail>(`/v1/discovery/hosts/${encodeURIComponent(id)}`);
  startConversation = (peerUserId: string) => this.request<Conversation>('POST', '/v1/conversations', { peer_user_id: peerUserId });
  messages = (conversationId: string) => this.get<Page<ChatMessage>>(`/v1/conversations/${encodeURIComponent(conversationId)}/messages?limit=50`);
  sendMessage = (conversationId: string, body: string) =>
    this.request<ChatMessage>('POST', `/v1/conversations/${encodeURIComponent(conversationId)}/messages`, { body, context: 'chat' });
  markRead = (conversationId: string) => this.request<void>('POST', `/v1/conversations/${encodeURIComponent(conversationId)}/read`, {});
  blocks = () => this.get<Page<BlockedUser>>('/v1/blocks');
  block = (userId: string) => this.request<BlockedUser>('POST', '/v1/blocks', { user_id: userId });
  unblock = (userId: string) => this.request<void>('DELETE', `/v1/blocks/${encodeURIComponent(userId)}`);
  report = (targetUserId: string, category: ReportCategory, details?: string) =>
    this.request<{ id?: string }>('POST', '/v1/reports', { target_user_id: targetUserId, category, ...(details ? { details } : {}) });
  hosts = (opts: { cursor?: string; verification?: 'all' | 'verified' | 'non_verified' } = {}) =>
    this.get<Page<HostCard>>(`/v1/discovery/hosts?limit=20&verification=${opts.verification ?? 'all'}${opts.cursor ? `&cursor=${encodeURIComponent(opts.cursor)}` : ''}`);
  summary = () => this.get<{ online_count: number }>('/v1/discovery/summary');
  wallet = () => this.get<WalletSummary>('/v1/wallet');
  walletEntries = (cursor?: string) => this.get<Page<WalletEntry>>(`/v1/wallet/entries?limit=20${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`);
  packages = () => this.get<PackageList>('/v1/purchases/packages');
  /** Website checkout: the server prices the pack and decides the Diamonds (channel `web`, the pack's direct_diamonds). */
  createOrder = (productId: string, idempotencyKey: string) =>
    this.request<GatewayOrder>('POST', '/v1/purchases/orders', { product_id: productId, channel: 'web' }, idempotencyKey);
  /** The order's authoritative state; an open order is re-checked with Razorpay by the server. */
  order = (orderId: string) => this.get<GatewayOrder>(`/v1/purchases/orders/${encodeURIComponent(orderId)}`);
  /** Hands Razorpay's success response to the server, which verifies the signature and the captured payment itself. */
  verifyOrder = (orderId: string, r: CheckoutSuccess, idempotencyKey: string) =>
    this.request<GatewayOrder>('POST', `/v1/purchases/orders/${encodeURIComponent(orderId)}/verify`, r, idempotencyKey);
  purchaseHistory = (cursor?: string) =>
    this.get<Page<PurchaseHistoryItem>>(`/v1/purchases/history?limit=20${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`);
  conversations = () => this.get<Page<Conversation>>('/v1/conversations?limit=50');
}

/** What the screens use. The real Api and the frontend-only DemoApi both satisfy it. */
export type ApiClient = Pick<Api, keyof Api> & { readonly isDemo?: boolean };
