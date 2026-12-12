import type { BlockedTerm, ModerationEvent, StrikePolicy, StrikeSummary } from './moderationTypes';
import type {
  AdminGift,
  AdminGiftTransaction,
  ArrivalQueueItem,
  CreateGiftInput,
  GiftPerformance,
  GiftPriceChange,
  AdjustmentItem,
  AdminVerificationDetail,
  AppealItem,
  AuditItem,
  EvidenceAccess,
  HostApplication,
  Items,
  ModerationAction,
  ModerationCase,
  Page,
  PendingPhoto,
  PublicProfile,
  ReelDecision,
  ReelQueueItem,
  ReconciliationReport,
  StaffInvite,
  StaffMe,
  StaffMember,
  UserName,
  VerificationAction,
  VerificationQueueItem,
  VerificationStatus,
} from './types';
import type {
  AdminBeneficiaryRow,
  AdminOrderDetail,
  AdminOrderRow,
  AdminWithdrawalDetail,
  AdminWithdrawalRow,
  AltReport,
  CreditRow,
  FinanceAuditEvent,
  FinancePage,
  FinanceSummary,
  RefundRecord,
  ReconFinding,
  WebhookEvent,
} from './financeTypes';

/** A problem+json error from the API, or a network failure (status 0). */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly fields: Record<string, string> = {},
  ) {
    super(message);
  }
}

type TokenSource = () => Promise<string | null>;
type Fetch = typeof fetch;

function idempotencyKey(): string {
  return crypto.randomUUID();
}

/** Plain-language message for an API error, for banners and toasts. */
export function describeError(e: unknown): string {
  if (!(e instanceof ApiError)) return 'Something went wrong. Please try again.';
  if (e.status === 0) return "Can't reach the server. Check your connection and try again.";
  if (e.status === 401) return 'Your session has ended. Please sign in again.';
  if (e.code === 'role_required') return "Your account doesn't have permission for this.";
  if (e.code === 'owner_required') return 'Only the owner can manage admins.';
  if (e.code === 'self_review') return "You can't review your own account or content.";
  if (e.code === 'conflict_of_interest') return "You can't act on your own proposal or account.";
  if (e.code === 'own_withdrawal' || e.code === 'own_order') return "You can't act on your own payout, payout method or purchase.";
  if (e.code === 'withdrawal_state') return 'This withdrawal has already moved on. Reload to see its current state.';
  if (e.code === 'payouts_not_enabled') return 'Payouts are switched off on the server (PAYOUTS_ENABLED).';
  if (e.code === 'payouts_not_configured') return 'RazorpayX credentials are not configured on the server.';
  if (e.code === 'payout_provider_unavailable' || e.code === 'gateway_unavailable')
    return 'Razorpay could not be reached. Nothing was lost; try again or press Sync.';
  const fields = Object.entries(e.fields);
  if (fields.length) return 'Please check: ' + fields.map(([f, r]) => `${f.replace(/_/g, ' ')} (${r.replace(/_/g, ' ')})`).join(', ');
  return e.message || 'Request failed.';
}

export class AdminApi {
  constructor(
    private readonly baseUrl: string,
    private readonly token: TokenSource,
    private readonly http: Fetch = (...a) => fetch(...a),
  ) {}

  private async request<T>(method: string, path: string, body?: unknown, idempotent = false): Promise<T> {
    const headers: Record<string, string> = { Accept: 'application/json' };
    const token = await this.token();
    if (token) headers.Authorization = `Bearer ${token}`;
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    if (idempotent) headers['Idempotency-Key'] = idempotencyKey();
    let res: Response;
    try {
      res = await this.http(this.baseUrl + path, {
        method,
        headers,
        body: body === undefined ? undefined : JSON.stringify(body),
      });
    } catch {
      throw new ApiError(0, 'network', 'Network error');
    }
    const text = await res.text();
    const json = text ? safeJson(text) : null;
    if (!res.ok) {
      const p = (json ?? {}) as { code?: string; rule?: string; title?: string; detail?: string; errors?: { field: string; reason: string }[] };
      const fields: Record<string, string> = {};
      for (const f of p.errors ?? []) fields[f.field] = f.reason;
      throw new ApiError(res.status, p.rule ?? p.code ?? String(res.status), p.detail ?? p.title ?? `HTTP ${res.status}`, fields);
    }
    return json as T;
  }

  // Staff identity.
  me = () => this.request<StaffMe>('GET', '/v1/admin/me');
  userNames = (ids: string[]) =>
    ids.length === 0
      ? Promise.resolve<Items<UserName>>({ items: [] })
      : this.request<Items<UserName>>('GET', `/v1/admin/users?ids=${ids.map(encodeURIComponent).join(',')}`);

  // Staff profile: name, bio, photos, city, plus account status, gender,
  // declared date of birth and age (staff only; older servers omit those).
  profile = (userId: string) => this.request<PublicProfile>('GET', `/v1/admin/profiles/${encodeURIComponent(userId)}`);

  // Admins (owner only).
  staffMembers = () => this.request<Items<StaffMember>>('GET', '/v1/admin/staff');
  inviteStaff = (email: string, name: string) => this.request<StaffInvite>('POST', '/v1/admin/staff', { email, name });
  resetStaff = (id: string) => this.request<StaffInvite>('POST', `/v1/admin/staff/${encodeURIComponent(id)}/reset`);
  staffAction = (id: string, action: 'disable' | 'enable' | 'remove') =>
    this.request<StaffMember>('POST', `/v1/admin/staff/${encodeURIComponent(id)}/${action}`);

  // Verified Host review.
  verificationQueue = (status?: VerificationStatus) =>
    this.request<Items<VerificationQueueItem>>('GET', `/v1/admin/host-verifications?limit=100${status ? `&status=${status}` : ''}`);
  verification = (hostId: string) =>
    this.request<AdminVerificationDetail>('GET', `/v1/admin/hosts/${encodeURIComponent(hostId)}/verification`);
  verificationAction = (hostId: string, action: VerificationAction, reason: string, infoRequest?: string) =>
    this.request<AdminVerificationDetail>(
      'POST',
      `/v1/admin/hosts/${encodeURIComponent(hostId)}/verification/actions`,
      { action, reason, ...(infoRequest ? { info_request: infoRequest } : {}) },
      true,
    );
  evidenceAccess = (hostId: string, evidenceId: string) =>
    this.request<EvidenceAccess>(
      'POST',
      `/v1/admin/hosts/${encodeURIComponent(hostId)}/verification/evidence/${encodeURIComponent(evidenceId)}/access`,
    );

  // Basic host activation.
  hostApplications = () => this.request<Items<HostApplication>>('GET', '/v1/admin/host-applications?limit=100');
  kycDecision = (userId: string, decision: 'approve' | 'reject', reason: string, dateOfBirth?: string) =>
    this.request<unknown>('POST', `/v1/admin/hosts/${encodeURIComponent(userId)}/kyc-decision`, {
      decision,
      reason,
      ...(dateOfBirth ? { date_of_birth: dateOfBirth } : {}),
    });

  // Photos.
  pendingPhotos = () => this.request<Page<PendingPhoto>>('GET', '/v1/admin/photos/pending?limit=50');
  decidePhoto = (photoId: string, decision: 'approve' | 'reject', reason?: string) =>
    this.request<unknown>('POST', `/v1/admin/photos/${encodeURIComponent(photoId)}/decision`, {
      decision,
      reason: reason ?? null,
    });

  // Reports and appeals.
  moderationQueue = () => this.request<Page<ModerationCase>>('GET', '/v1/admin/moderation/queue?limit=50');
  decideReport = (reportId: string, action: ModerationAction, reason: string) =>
    this.request<unknown>('POST', `/v1/admin/reports/${encodeURIComponent(reportId)}/decisions`, { action, reason }, true);
  appeals = (status: 'open' | 'all' = 'open') => this.request<Items<AppealItem>>('GET', `/v1/admin/appeals?status=${status}&limit=100`);
  decideAppeal = (appealId: string, outcome: 'upheld' | 'overturned', reason: string) =>
    this.request<unknown>('POST', `/v1/admin/appeals/${encodeURIComponent(appealId)}/decisions`, { outcome, reason }, true);

  // Finance.
  reconciliation = () => this.request<ReconciliationReport>('GET', '/v1/admin/ledger/reconciliation');
  adjustments = (status: 'awaiting_second_approval' | 'all' = 'awaiting_second_approval') =>
    this.request<Items<AdjustmentItem>>('GET', `/v1/admin/ledger/adjustments?status=${status}&limit=100`);
  proposeAdjustment = (account: string, currency: 'DIAMOND' | 'BEAN', amount: number, reason: string) =>
    this.request<unknown>('POST', '/v1/admin/ledger/adjustments', { account, currency, amount, reason }, true);
  approveAdjustment = (id: string) =>
    this.request<unknown>('POST', `/v1/admin/ledger/adjustments/${encodeURIComponent(id)}/approve`, undefined, true);
  rejectAdjustment = (id: string) =>
    this.request<unknown>('POST', `/v1/admin/ledger/adjustments/${encodeURIComponent(id)}/reject`, undefined, true);

  // Payments and payouts. Purchases come from Google Play Billing; Razorpay is
  // dormant (old orders still sync and refund) and payouts are manual UPI/bank
  // transfers with a UTR. Every action that moves money is idempotent, needs
  // the finance role and is audited.
  financeSummary = (days = 30) => this.request<FinanceSummary>('GET', `/v1/admin/finance/summary?days=${days}`);
  payments = (opts: { state?: string; q?: string; cursor?: string; channel?: string; reporting?: string } = {}) =>
    this.request<FinancePage<AdminOrderRow>>('GET', `/v1/admin/finance/payments?limit=50${qs(opts)}`);
  payment = (orderId: string) => this.request<AdminOrderDetail>('GET', `/v1/admin/finance/payments/${encodeURIComponent(orderId)}`);
  syncPayment = (orderId: string) =>
    this.request<unknown>('POST', `/v1/admin/finance/payments/${encodeURIComponent(orderId)}/sync`, undefined, true);
  refundPayment = (orderId: string, reason: string, amountPaise = 0) =>
    this.request<RefundRecord>('POST', `/v1/admin/finance/payments/${encodeURIComponent(orderId)}/refunds`, { amount_paise: amountPaise, reason }, true);
  withdrawals = (opts: { status?: string; host_id?: string; cursor?: string } = {}) =>
    this.request<FinancePage<AdminWithdrawalRow>>('GET', `/v1/admin/finance/withdrawals?limit=50${qs(opts)}`);
  withdrawal = (id: string) => this.request<AdminWithdrawalDetail>('GET', `/v1/admin/finance/withdrawals/${encodeURIComponent(id)}`);
  withdrawalAction = (id: string, action: 'approve' | 'reject' | 'retry' | 'release' | 'sync', note = '') =>
    this.request<AdminWithdrawalDetail>(
      'POST',
      `/v1/admin/finance/withdrawals/${encodeURIComponent(id)}/${action}`,
      action === 'sync' ? undefined : { note },
      true,
    );
  /** Manual payouts: record the bank transfer (UTR) or its failure (reason). */
  manualSettlement = (id: string, outcome: 'mark-paid' | 'mark-failed', body: { utr?: string; reason?: string; note?: string }) =>
    this.request<AdminWithdrawalDetail>('POST', `/v1/admin/finance/withdrawals/${encodeURIComponent(id)}/${outcome}`, body, true);
  beneficiaries = (status = '') => this.request<FinancePage<AdminBeneficiaryRow>>('GET', `/v1/admin/finance/beneficiaries?limit=100${qs({ status })}`);
  reviewBeneficiary = (hostId: string, decision: 'approve' | 'reject', note: string) =>
    this.request<AdminBeneficiaryRow>('POST', `/v1/admin/finance/beneficiaries/${encodeURIComponent(hostId)}/review`, { decision, note }, true);
  reconFindings = (status: 'open' | 'resolved' = 'open') =>
    this.request<Items<ReconFinding>>('GET', `/v1/admin/finance/reconciliation?status=${status}&limit=100`);
  resolveFinding = (id: number, resolution: string) =>
    this.request<unknown>('POST', `/v1/admin/finance/reconciliation/${id}/resolve`, { resolution }, true);
  webhookEvents = (opts: { provider?: string; outcome?: string } = {}) =>
    this.request<Items<WebhookEvent>>('GET', `/v1/admin/finance/webhooks?limit=100${qs(opts)}`);
  credits = (opts: { provider?: string; cursor?: string } = {}) =>
    this.request<FinancePage<CreditRow>>('GET', `/v1/admin/finance/purchases?limit=50${qs(opts)}`);
  playReports = (status = '') => this.request<Items<AltReport>>('GET', `/v1/admin/finance/play-reports?limit=100${qs({ status })}`);
  retryPlayReport = (id: string, note: string) =>
    this.request<unknown>('POST', `/v1/admin/finance/play-reports/${encodeURIComponent(id)}/retry`, { note }, true);
  financeAudit = () => this.request<Items<FinanceAuditEvent>>('GET', '/v1/admin/finance/audit?limit=100');

  // Virtual gifts (2026-11-26). Prices change only through changeGiftPrice
  // (admin role; reason required; audited).
  gifts = () => this.request<Items<AdminGift>>('GET', '/v1/admin/gifts');
  createGift = (input: CreateGiftInput) => this.request<AdminGift>('POST', '/v1/admin/gifts', input, true);
  updateGift = (id: string, patch: Partial<Omit<AdminGift, 'id' | 'diamond_price'>> & { retire?: boolean; clear_schedule?: boolean }) =>
    this.request<AdminGift>('PATCH', `/v1/admin/gifts/${encodeURIComponent(id)}`, patch);
  changeGiftPrice = (id: string, diamondPrice: number, reason: string) =>
    this.request<AdminGift>('POST', `/v1/admin/gifts/${encodeURIComponent(id)}/price`, { diamond_price: diamondPrice, reason }, true);
  giftPriceHistory = (id: string) => this.request<Items<GiftPriceChange>>('GET', `/v1/admin/gifts/${encodeURIComponent(id)}/price-history`);
  giftPerformance = (days = 30) => this.request<Items<GiftPerformance> & { days: number }>('GET', `/v1/admin/gifts/performance?days=${days}`);
  giftTransactions = (opts: { userId?: string; flagged?: boolean } = {}) =>
    this.request<Page<AdminGiftTransaction>>(
      'GET',
      `/v1/admin/gifts/transactions?limit=50${opts.userId ? `&user_id=${encodeURIComponent(opts.userId)}` : ''}${opts.flagged ? '&flagged=true' : ''}`,
    );

  // Arrival photos (2026-11-26). Opening the queue is an audited view.
  // Moderation strikes, suspensions, word list, policy.
  moderationEvents = (filter: { userId?: string; source?: string } = {}) => {
    const q = new URLSearchParams();
    if (filter.userId) q.set('user_id', filter.userId);
    if (filter.source) q.set('source', filter.source);
    const qs = q.toString();
    return this.request<Items<ModerationEvent>>('GET', `/v1/admin/moderation/events${qs ? `?${qs}` : ''}`);
  };
  moderationUsers = (suspended = false) =>
    this.request<Items<StrikeSummary>>('GET', `/v1/admin/moderation/users${suspended ? '?suspended=true' : ''}`);
  moderationUser = (userId: string) =>
    this.request<{ summary: StrikeSummary; events: ModerationEvent[] }>('GET', `/v1/admin/moderation/users/${encodeURIComponent(userId)}`);
  reverseEvent = (eventId: string, reason: string) =>
    this.request<ModerationEvent>('POST', `/v1/admin/moderation/events/${encodeURIComponent(eventId)}/reverse`, { reason }, true);
  unsuspend = (userId: string, reason: string) =>
    this.request<StrikeSummary>('POST', `/v1/admin/moderation/users/${encodeURIComponent(userId)}/unsuspend`, { reason }, true);
  moderationPolicy = () => this.request<StrikePolicy>('GET', '/v1/admin/moderation/policy');
  updateModerationPolicy = (p: StrikePolicy) => this.request<StrikePolicy>('PUT', '/v1/admin/moderation/policy', p, true);
  blockedTerms = () => this.request<Items<BlockedTerm>>('GET', '/v1/admin/moderation/terms');
  addBlockedTerm = (t: { term: string; match: string; category: string }) =>
    this.request<BlockedTerm>('POST', '/v1/admin/moderation/terms', t, true);
  setBlockedTermEnabled = (id: string, enabled: boolean) =>
    this.request<BlockedTerm>('POST', `/v1/admin/moderation/terms/${encodeURIComponent(id)}/enabled`, { enabled }, true);

  arrivalQueue = () => this.request<Items<ArrivalQueueItem>>('GET', '/v1/admin/arrival-photos?limit=50');
  decideArrival = (photoId: string, decision: 'approve' | 'reject' | 'remove', reason?: string) =>
    this.request<ArrivalQueueItem>('POST', `/v1/admin/arrival-photos/${encodeURIComponent(photoId)}/decision`, { decision, reason: reason ?? '' }, true);

  // Reels moderation. Playback links in the queue are short-lived (15 min).
  reelsQueue = (cursor?: string) =>
    this.request<Page<ReelQueueItem>>('GET', `/v1/admin/reels/queue?limit=20${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`);
  decideReel = (reelId: string, decision: ReelDecision, reasonCode: string, note?: string) =>
    this.request<{ reel_id: string; status: string }>(
      'POST',
      `/v1/admin/reels/${encodeURIComponent(reelId)}/decision`,
      { decision, reason_code: reasonCode, ...(note ? { note } : {}) },
      true,
    );

  // Audit.
  audit = (limit = 30) => this.request<Items<AuditItem>>('GET', `/v1/admin/audit?limit=${limit}`);
}

function qs(opts: Record<string, string | undefined>): string {
  return Object.entries(opts)
    .filter(([, v]) => v)
    .map(([k, v]) => `&${k}=${encodeURIComponent(v as string)}`)
    .join('');
}

function safeJson(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return null;
  }
}
