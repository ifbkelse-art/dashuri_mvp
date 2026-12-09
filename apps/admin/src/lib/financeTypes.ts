// Finance console types (Razorpay payments + RazorpayX payouts, 2026-11-30).
// Mirror backend/internal/modules/{purchases,payouts,admin} JSON.

export type OrderState = 'created' | 'credited' | 'failed' | 'expired';

export interface FinanceStatus {
  payments_enabled: boolean;
  payments_mode: '' | 'test' | 'live';
  payouts_enabled: boolean;
  payouts_mode: '' | 'test' | 'live';
  payouts_configured: boolean;
  payments_webhook_configured: boolean;
  play_billing_configured: boolean;
  user_choice_billing_enabled: boolean;
  web_checkout_enabled: boolean;
}

export interface ReconRun {
  id: string;
  kind: 'payments' | 'payouts';
  started_at: string;
  finished_at: string | null;
  status: 'running' | 'ok' | 'discrepancies' | 'error';
  checked: number;
  discrepancies: number;
  summary: Record<string, unknown>;
  error: string | null;
}

export interface FinanceSummary {
  from: string;
  to: string;
  status: FinanceStatus;
  totals: Record<string, number>;
  last_runs: ReconRun[];
}

export interface AdminOrderRow {
  order_id: string;
  provider: string;
  provider_order_id: string | null;
  user_id: string;
  display_name: string | null;
  product_id: string;
  amount_paise: number;
  diamonds: number;
  environment: 'test' | 'live';
  state: OrderState;
  failure_reason: string | null;
  paid_payment_id: string | null;
  method: string | null;
  fee_paise: number | null;
  tax_paise: number | null;
  refunded_paise: number;
  refund_state: 'none' | 'partial' | 'full';
  dispute_state: 'none' | 'open' | 'won' | 'lost' | 'closed';
  created_at: string;
  credited_at: string | null;
  channel: 'play_user_choice' | 'web';
  billing_state: string | null;
  report_status: ReportStatus | null;
  report_due_at: string | null;
  reported_at: string | null;
  report_overdue: boolean;
}

export type ReportStatus = 'pending' | 'retrying' | 'reported' | 'failed';

/** One Google Play user choice billing report (externalTransactions). */
export interface AltReport {
  id: string;
  order_id: string;
  user_id?: string;
  amount_paise?: number;
  kind: 'transaction' | 'refund';
  refund_id: string | null;
  status: ReportStatus;
  overdue: boolean;
  due_at: string;
  attempts: number;
  next_attempt_at: string;
  last_error: string | null;
  google_transaction_state: string | null;
  reported_at: string | null;
  request: Record<string, unknown>;
  response?: Record<string, unknown>;
  created_at: string;
}

/** One Diamond credit on any provider. */
export interface CreditRow {
  purchase_id: string;
  provider: 'google_play' | 'razorpay' | 'cashfree';
  user_id: string;
  display_name: string | null;
  product_id: string;
  diamonds: number;
  price_paise: number | null;
  state: string;
  provider_order_id: string | null;
  order_id: string | null;
  channel: string | null;
  report_status: ReportStatus | null;
  ledger_entry_id: string | null;
  reversed_diamonds: number | null;
  created_at: string;
  verified_at: string | null;
}

export interface AdminPayment {
  payment_id: string;
  status: string;
  method: string | null;
  amount_paise: number;
  fee_paise: number | null;
  tax_paise: number | null;
  amount_refunded_paise: number;
  error_code: string | null;
  error_reason: string | null;
  captured_at: string | null;
  last_synced_at: string;
}

export interface RefundRecord {
  refund_id: string;
  payment_id: string;
  order_id: string;
  amount_paise: number;
  status: 'pending' | 'processed' | 'failed';
  initiated_by: string;
  reason: string | null;
  created_at: string;
}

export interface WebhookEvent {
  id: number;
  provider: 'razorpay' | 'razorpayx';
  event_id: string;
  event_type: string;
  entity_id: string | null;
  received_at: string;
  processed_at: string | null;
  outcome: 'applied' | 'ignored' | 'error' | null;
  error: string | null;
  attempts: number;
}

export interface FinanceAuditEvent {
  at: string;
  actor: string;
  action: string;
  target: string | null;
  details?: Record<string, unknown>;
  actor_name?: string | null;
  reason?: string | null;
}

export interface AdminOrderDetail {
  order: AdminOrderRow;
  payments: AdminPayment[];
  refunds: RefundRecord[];
  disputes: { dispute_id: string; payment_id: string; amount_paise: number; status: string; phase: string | null; reason_code: string | null; respond_by: string | null }[];
  webhooks: WebhookEvent[];
  audit: FinanceAuditEvent[];
  ledger_entry_id: string | null;
  play_reports: AltReport[];
}

export type WithdrawalStatus = 'requested' | 'processing' | 'attention' | 'paid' | 'failed' | 'rejected' | 'cancelled' | 'approved' | 'reversed' | 'in_cycle';

export interface AdminWithdrawalRow {
  id: string;
  host_id: string;
  host_name: string | null;
  beans: number;
  amount_paise: number;
  tds_paise: number;
  /** Processing fee taken from the amount (5% by default). */
  fee_paise: number;
  status: WithdrawalStatus;
  requested_at: string;
  reviewed_by: string | null;
  reviewed_at: string | null;
  review_note: string | null;
  paid_at: string | null;
  method: 'bank_account' | 'vpa' | null;
  account_last4: string | null;
  vpa: string | null;
  payout_verified: boolean;
  kyc_state: string | null;
  verification_status?: string | null;
  host_state: string | null;
  account_status: string | null;
  last_attempt_status: string | null;
  last_failure: string | null;
}

export interface AdminAttempt {
  id: string;
  /** "razorpayx" | "manual" (finance pays by UPI and records the UTR). */
  provider?: string;
  /** Manual payouts: the exact UPI id to pay. */
  pay_to?: string | null;
  pay_to_ifsc?: string | null;
  provider_payout_id: string | null;
  status: string;
  mode: string;
  amount_paise: number;
  fees_paise: number | null;
  tax_paise: number | null;
  utr: string | null;
  failure_reason: string | null;
  initiated_by: string | null;
  created_at: string;
  settled_at: string | null;
}

export interface AdminWithdrawalDetail {
  withdrawal: AdminWithdrawalRow;
  attempts: AdminAttempt[];
  audit: FinanceAuditEvent[];
  beans_available: number;
  beans_payout_pending: number;
}

export interface AdminBeneficiaryRow {
  host_id: string;
  host_name: string | null;
  kyc_state: string | null;
  method: 'bank_account' | 'vpa' | null;
  holder_name: string | null;
  account_last4: string | null;
  ifsc: string | null;
  vpa: string | null;
  validation_status: 'not_started' | 'pending' | 'completed' | 'failed';
  account_status: 'active' | 'invalid' | null;
  registered_name: string | null;
  name_review: 'pending' | 'approved' | 'rejected';
  verified: boolean;
  status: 'active' | 'disabled';
  reviewed_by: string | null;
  reviewed_at: string | null;
  updated_at: string;
}

export interface ReconFinding {
  id: number;
  run_id: string;
  kind: string;
  provider: string;
  reference: string;
  details: Record<string, unknown> | null;
  created_at: string;
  resolved_at: string | null;
  resolved_by: string | null;
  resolution: string | null;
}

export interface FinancePage<T> {
  items: T[];
  next_cursor?: string;
}
