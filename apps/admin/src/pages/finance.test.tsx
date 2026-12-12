import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Role } from '../lib/types';
import type { AdminWithdrawalDetail, AdminOrderDetail } from '../lib/financeTypes';

const auth = {
  staff: { user_id: 'fin-1', display_name: 'Asha', roles: ['customer', 'finance'] as Role[] },
  api: {} as Record<string, ReturnType<typeof vi.fn>>,
  has: (...r: Role[]) => r.some((x) => auth.staff.roles.includes(x)),
};
vi.mock('../auth/AuthContext', () => ({ useAuth: () => ({ ...auth, status: 'ready', signOut: vi.fn() }) }));

import { AdminApi } from '../lib/api';
import { Credits } from './finance/Credits';
import { PaymentDetail } from './finance/PaymentDetail';
import { PlayReports } from './finance/PlayReports';
import { PayoutMethods } from './finance/PayoutMethods';
import { WithdrawalDetail } from './finance/WithdrawalDetail';

function withdrawal(status: AdminWithdrawalDetail['withdrawal']['status'], hostId = 'h1'): AdminWithdrawalDetail {
  return {
    withdrawal: {
      id: 'w1', host_id: hostId, host_name: 'Rita', beans: 200000, amount_paise: 100000, tds_paise: 0, fee_paise: 5000, status,
      requested_at: '2026-11-30T10:00:00Z', reviewed_by: null, reviewed_at: null, review_note: null, paid_at: null,
      method: 'bank_account', account_last4: '9012', vpa: null, payout_verified: true, kyc_state: 'approved', verification_status: 'verified',
      host_state: 'approved', account_status: 'active', last_attempt_status: null, last_failure: null,
    },
    attempts: [],
    audit: [],
    beans_available: 0,
    beans_payout_pending: 200000,
  };
}

function order(): AdminOrderDetail {
  return {
    order: {
      order_id: 'dsh_1', provider: 'razorpay', provider_order_id: 'order_1', user_id: 'u1', display_name: 'Kiran', product_id: 'diamonds_54000',
      amount_paise: 119900, diamonds: 54000, environment: 'test', state: 'credited', failure_reason: null, paid_payment_id: 'pay_1',
      method: 'upi', fee_paise: 236, tax_paise: 36, refunded_paise: 0, refund_state: 'none', dispute_state: 'none',
      created_at: '2026-11-30T10:00:00Z', credited_at: '2026-11-30T10:01:00Z',
      channel: 'play_user_choice', billing_state: 'KERALA', report_status: 'reported', report_due_at: '2026-12-01T10:00:00Z',
      reported_at: '2026-11-30T10:02:00Z', report_overdue: false,
    },
    payments: [], refunds: [], disputes: [], webhooks: [], audit: [], ledger_entry_id: 'e1',
    play_reports: [{
      id: 'r1', order_id: 'dsh_1', kind: 'transaction', refund_id: null, status: 'reported', overdue: false,
      due_at: '2026-12-01T10:00:00Z', attempts: 1, next_attempt_at: '2026-11-30T10:01:00Z', last_error: null,
      google_transaction_state: 'TRANSACTION_REPORTED', reported_at: '2026-11-30T10:02:00Z', request: {}, created_at: '2026-11-30T10:01:00Z',
    }],
  };
}

function at(path: string, route: string, el: JSX.Element) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path={route} element={el} />
      </Routes>
    </MemoryRouter>,
  );
}

beforeEach(() => {
  auth.staff = { user_id: 'fin-1', display_name: 'Asha', roles: ['customer', 'finance'] };
  vi.spyOn(window, 'confirm').mockReturnValue(true);
});

describe('withdrawal review', () => {
  it('finance approves a requested withdrawal', async () => {
    auth.api = { withdrawal: vi.fn(async () => withdrawal('requested')), withdrawalAction: vi.fn(async () => withdrawal('processing')) };
    at('/finance/withdrawals/w1', '/finance/withdrawals/:id', <WithdrawalDetail />);
    await userEvent.click(await screen.findByRole('button', { name: 'Approve and pay' }));
    await waitFor(() => expect(auth.api.withdrawalAction).toHaveBeenCalledWith('w1', 'approve', ''));
  });

  it('manual payout: shows the UPI id and records the UTR', async () => {
    const manual = (): AdminWithdrawalDetail => {
      const d = withdrawal('processing');
      d.withdrawal.method = 'vpa';
      d.withdrawal.vpa = 'ri***@oksbi';
      d.attempts = [{ id: 'a1', provider: 'manual', pay_to: 'rita@oksbi', provider_payout_id: 'manual_a1', status: 'queued', mode: 'UPI',
        amount_paise: 100000, fees_paise: null, tax_paise: null, utr: null, failure_reason: null, initiated_by: 'fin-2',
        created_at: '2026-12-02T10:00:00Z', settled_at: null }];
      return d;
    };
    auth.api = { withdrawal: vi.fn(async () => manual()), manualSettlement: vi.fn(async () => withdrawal('paid')), withdrawalAction: vi.fn() };
    at('/finance/withdrawals/w1', '/finance/withdrawals/:id', <WithdrawalDetail />);
    expect(await screen.findByText('rita@oksbi')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Sync with RazorpayX' })).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Mark paid' }));
    expect(await screen.findByText(/Enter the UTR/)).toBeInTheDocument();
    expect(auth.api.manualSettlement).not.toHaveBeenCalled();
    await userEvent.type(screen.getByLabelText('UTR / transaction reference'), '412345678901');
    await userEvent.click(screen.getByRole('button', { name: 'Mark paid' }));
    await waitFor(() => expect(auth.api.manualSettlement).toHaveBeenCalledWith('w1', 'mark-paid', { utr: '412345678901', note: '' }));
  });

  it('manual payout: marking failed needs a reason', async () => {
    const d = withdrawal('processing');
    d.attempts = [{ id: 'a1', provider: 'manual', pay_to: 'rita@oksbi', provider_payout_id: 'manual_a1', status: 'queued', mode: 'UPI',
      amount_paise: 100000, fees_paise: null, tax_paise: null, utr: null, failure_reason: null, initiated_by: 'fin-2',
      created_at: '2026-12-02T10:00:00Z', settled_at: null }];
    auth.api = { withdrawal: vi.fn(async () => d), manualSettlement: vi.fn(async () => withdrawal('attention')) };
    at('/finance/withdrawals/w1', '/finance/withdrawals/:id', <WithdrawalDetail />);
    await userEvent.click(await screen.findByRole('button', { name: 'Mark failed' }));
    expect(await screen.findByText(/why the transfer failed/)).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText('If the transfer failed: why'), 'UPI id not found');
    await userEvent.click(screen.getByRole('button', { name: 'Mark failed' }));
    await waitFor(() => expect(auth.api.manualSettlement).toHaveBeenCalledWith('w1', 'mark-failed', { reason: 'UPI id not found', note: '' }));
  });

  it('rejecting needs a written note', async () => {
    auth.api = { withdrawal: vi.fn(async () => withdrawal('requested')), withdrawalAction: vi.fn() };
    at('/finance/withdrawals/w1', '/finance/withdrawals/:id', <WithdrawalDetail />);
    await userEvent.click(await screen.findByRole('button', { name: 'Reject' }));
    expect(await screen.findByText(/Write a note/)).toBeInTheDocument();
    expect(auth.api.withdrawalAction).not.toHaveBeenCalled();
  });

  it('nobody can act on their own withdrawal', async () => {
    auth.api = { withdrawal: vi.fn(async () => withdrawal('requested', 'fin-1')), withdrawalAction: vi.fn() };
    at('/finance/withdrawals/w1', '/finance/withdrawals/:id', <WithdrawalDetail />);
    expect(await screen.findByText(/your own withdrawal/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Approve and pay' })).toBeNull();
  });

  it('admin without finance role can view but not pay', async () => {
    auth.staff = { user_id: 'adm-1', display_name: 'Ravi', roles: ['customer', 'admin'] };
    auth.api = { withdrawal: vi.fn(async () => withdrawal('attention')) };
    at('/finance/withdrawals/w1', '/finance/withdrawals/:id', <WithdrawalDetail />);
    expect(await screen.findByText(/2,00,000 Beans →/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Retry payout' })).toBeNull();
  });

  it('approval is blocked while the payout method is unverified', async () => {
    const w = withdrawal('requested');
    w.withdrawal.payout_verified = false;
    auth.api = { withdrawal: vi.fn(async () => w) };
    at('/finance/withdrawals/w1', '/finance/withdrawals/:id', <WithdrawalDetail />);
    expect(await screen.findByRole('button', { name: 'Approve and pay' })).toBeDisabled();
    expect(screen.getByText(/Payout method is not verified/)).toBeInTheDocument();
  });
});

describe('payments', () => {
  it('a refund needs a reason and sends the amount in paise', async () => {
    auth.api = { payment: vi.fn(async () => order()), refundPayment: vi.fn(async () => ({})) };
    at('/finance/payments/dsh_1', '/finance/payments/:orderId', <PaymentDetail />);
    await userEvent.click(await screen.findByRole('button', { name: 'Refund' }));
    await userEvent.click(screen.getByRole('button', { name: 'Send refund' }));
    expect(await screen.findByText(/Write the reason/)).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText(/Amount in ₹/), '100.50');
    await userEvent.type(screen.getByLabelText(/Reason/), 'customer asked');
    await userEvent.click(screen.getByRole('button', { name: 'Send refund' }));
    await waitFor(() => expect(auth.api.refundPayment).toHaveBeenCalledWith('dsh_1', 'customer asked', 10050));
  });

  it('admin without finance role sees no refund button', async () => {
    auth.staff = { user_id: 'adm-1', display_name: 'Ravi', roles: ['customer', 'admin'] };
    auth.api = { payment: vi.fn(async () => order()) };
    at('/finance/payments/dsh_1', '/finance/payments/:orderId', <PaymentDetail />);
    expect(await screen.findByText('dsh_1')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Refund' })).toBeNull();
  });
});

describe('payout methods', () => {
  it('name approval waits for an active validated account', async () => {
    auth.api = {
      beneficiaries: vi.fn(async () => ({
        items: [{
          host_id: 'h1', host_name: 'Rita', kyc_state: 'approved', verification_status: 'verified', method: 'bank_account', holder_name: 'Rita K', account_last4: '9012',
          ifsc: 'HDFC0001234', vpa: null, validation_status: 'pending', account_status: null, registered_name: null, name_review: 'pending',
          verified: false, status: 'active', reviewed_by: null, reviewed_at: null, updated_at: '2026-11-30T10:00:00Z',
        }],
      })),
    };
    at('/finance/payout-methods', '/finance/payout-methods', <PayoutMethods />);
    expect(await screen.findByRole('button', { name: 'Name matches' })).toBeDisabled();
  });
});

describe('api client', () => {
  it('sends an idempotency key on every money action', async () => {
    const http = vi.fn(async () => new Response('{}', { status: 200 }));
    const api = new AdminApi('https://api.test', async () => 'tok', http as unknown as typeof fetch);
    await api.withdrawalAction('w1', 'approve', 'ok');
    await api.refundPayment('dsh_1', 'reason here');
    await api.reviewBeneficiary('h1', 'approve', 'matches id');
    for (const call of http.mock.calls as unknown as [string, RequestInit][]) {
      expect((call[1].headers as Record<string, string>)['Idempotency-Key']).toMatch(/[0-9a-f-]{36}/);
    }
    expect((http.mock.calls[0] as unknown as [string])[0]).toBe('https://api.test/v1/admin/finance/withdrawals/w1/approve');
  });
});

describe('Approach B: both providers', () => {
  it('a failed Google report can be re-sent only with a note', async () => {
    const report = {
      id: 'r9', order_id: 'dsh_9', kind: 'transaction', refund_id: null, status: 'failed', overdue: true,
      due_at: '2026-11-29T10:00:00Z', attempts: 3, next_attempt_at: '2026-11-29T10:00:00Z', last_error: 'bad administrativeArea',
      google_transaction_state: null, reported_at: null, request: {}, created_at: '2026-11-29T09:00:00Z', amount_paise: 119900,
    };
    auth.api = { playReports: vi.fn(async () => ({ items: [report] })), retryPlayReport: vi.fn(async () => ({})) };
    at('/finance/play-reports', '/finance/play-reports', <PlayReports />);
    expect(await screen.findByText('bad administrativeArea')).toBeInTheDocument();
    expect(screen.getByText('Overdue', { selector: '.pill' })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Send again' }));
    expect(await screen.findByText(/Write what you fixed/)).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText('What did you fix?'), 'added the state');
    await userEvent.click(screen.getByRole('button', { name: 'Send again' }));
    await waitFor(() => expect(auth.api.retryPlayReport).toHaveBeenCalledWith('r9', 'added the state'));
  });

  it('the payment detail shows the Google report for a user-choice order', async () => {
    auth.api = { payment: vi.fn(async () => order()) };
    at('/finance/payments/dsh_1', '/finance/payments/:orderId', <PaymentDetail />);
    expect(await screen.findByText('Google Play user choice reports')).toBeInTheDocument();
    expect(screen.getByText(/Billing state: KERALA/)).toBeInTheDocument();
  });

  it('credits list names the provider of every credit', async () => {
    auth.api = {
      credits: vi.fn(async () => ({
        items: [
          { purchase_id: 'p1', provider: 'google_play', user_id: 'u1', display_name: 'Kiran', product_id: 'diamonds_4000', diamonds: 4000,
            price_paise: 9900, state: 'credited', provider_order_id: 'GPA.1', order_id: null, channel: null, report_status: null,
            ledger_entry_id: 'e1', reversed_diamonds: null, created_at: '2026-11-30T10:00:00Z', verified_at: null },
          { purchase_id: 'p2', provider: 'razorpay', user_id: 'u1', display_name: 'Kiran', product_id: 'diamonds_54000', diamonds: 54000,
            price_paise: 119900, state: 'credited', provider_order_id: 'order_1', order_id: 'dsh_1', channel: 'play_user_choice',
            report_status: 'reported', ledger_entry_id: 'e2', reversed_diamonds: null, created_at: '2026-11-30T10:00:00Z', verified_at: null },
        ],
      })),
    };
    at('/finance/credits', '/finance/credits', <Credits />);
    expect(await screen.findByText('Google Play', { selector: '.pill' })).toBeInTheDocument();
    expect(screen.getByText('Razorpay (dormant)', { selector: '.pill' })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Google Play' }));
    await waitFor(() => expect(auth.api.credits).toHaveBeenLastCalledWith({ provider: 'google_play' }));
  });
});
