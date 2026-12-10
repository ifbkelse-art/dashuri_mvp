import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { Gate } from './components/Gate';
import { ReportBlock } from './components/ReportBlock';
import { rupees } from './lib/money';
import { withAuth } from './test/helpers';
import type { AccountStatus } from './lib/types';

const ok: AccountStatus = { user_id: 'u', age_eligible: true, is_host: false, restriction: null, profile_complete: true, rules_accepted: true };
const gate = (me: Partial<AccountStatus>) => render(withAuth({ me: async () => ({ ...ok, ...me }), cities: async () => ({ items: [] }) }, <Gate><p>HOME</p></Gate>));

describe('onboarding gate follows the app order', () => {
  it('age first', async () => { gate({ age_eligible: false, profile_complete: false }); expect(await screen.findByText('Confirm your age')).toBeInTheDocument(); });
  it('then profile', async () => { gate({ profile_complete: false, rules_accepted: false }); expect(await screen.findByText('Create your profile')).toBeInTheDocument(); });
  it('then community rules', async () => { gate({ rules_accepted: false }); expect(await screen.findByText('Our promise to each other')).toBeInTheDocument(); });
  it('then the app', async () => { gate({}); expect(await screen.findByText('HOME')).toBeInTheDocument(); });
  it('locks out a suspended account', async () => {
    gate({ restriction: 'suspended' });
    expect(await screen.findByText(/Account suspended/)).toBeInTheDocument();
    expect(screen.queryByText('HOME')).toBeNull();
  });
});

describe('money format', () => {
  it('formats rupees', () => { expect(rupees(49900)).toBe('₹499'); expect(rupees(4950)).toBe('₹49.50'); });
});

describe('report and block', () => {
  it('sends a report with the chosen category', async () => {
    const report = vi.fn().mockResolvedValue({});
    render(withAuth({ report }, <ReportBlock userId="h1" name="Asha" />));
    await userEvent.click(screen.getByRole('button', { name: 'Report' }));
    await userEvent.selectOptions(screen.getByLabelText(/what is the problem/i), 'spam_or_scam');
    await userEvent.click(screen.getByRole('button', { name: /send report/i }));
    await waitFor(() => expect(report).toHaveBeenCalledWith('h1', 'spam_or_scam', undefined));
    expect(await screen.findByText(/Thanks/)).toBeInTheDocument();
  });
  it('blocks after confirmation', async () => {
    const block = vi.fn().mockResolvedValue({});
    render(withAuth({ block }, <ReportBlock userId="h1" name="Asha" />));
    await userEvent.click(screen.getByRole('button', { name: 'Block' }));
    const confirmButtons = screen.getAllByRole('button', { name: 'Block' });
    await userEvent.click(confirmButtons[confirmButtons.length - 1]);
    await waitFor(() => expect(block).toHaveBeenCalledWith('h1'));
  });
});
