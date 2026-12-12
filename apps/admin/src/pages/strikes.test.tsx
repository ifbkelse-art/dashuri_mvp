import { render as rtlRender, screen, waitFor } from '@testing-library/react';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router-dom';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Role } from '../lib/types';
import type { ModerationEvent, StrikeSummary } from '../lib/moderationTypes';

const auth = {
  staff: { user_id: 'mod-1', display_name: 'Meera', roles: ['customer', 'moderator'] as Role[] },
  api: {} as Record<string, ReturnType<typeof vi.fn>>,
  has: (...r: Role[]) => r.some((x) => auth.staff.roles.includes(x)),
};
vi.mock('../auth/AuthContext', () => ({ useAuth: () => ({ ...auth, status: 'ready', signOut: vi.fn() }) }));

import { Moderation } from './Moderation';

// Moderation keeps its tab and open user in the URL.
const render = (ui: ReactElement) => rtlRender(<MemoryRouter>{ui}</MemoryRouter>);

const event = (over: Partial<ModerationEvent> = {}): ModerationEvent => ({
  id: 'ev-1', user_id: 'u-1', display_name: 'Ravi', source: 'chat', category: 'abuse', strike: true,
  provider: 'dictionary', confidence: null, details: { split: false }, enforcement: 'message_rejected',
  created_at: '2026-12-01T10:00:00Z', ...over,
});
const summary = (over: Partial<StrikeSummary> = {}): StrikeSummary => ({
  user_id: 'u-1', display_name: 'Ravi', account_status: 'suspended', active_strikes: 5, total_events: 5,
  suspension_reason: 'automatic: 5 moderation strikes (threshold 5)', ...over,
});

beforeEach(() => {
  auth.staff.roles = ['customer', 'moderator'];
  auth.api = {
    moderationEvents: vi.fn().mockResolvedValue({ items: [event(), event({ id: 'ev-2', source: 'video_call', provider: 'stream', confidence: 0.94, enforcement: 'call_ended' })] }),
    moderationUsers: vi.fn().mockResolvedValue({ items: [summary()] }),
    moderationUser: vi.fn().mockResolvedValue({ summary: summary(), events: [event()] }),
    reverseEvent: vi.fn().mockResolvedValue(event({ reversed_at: '2026-12-01T11:00:00Z' })),
    unsuspend: vi.fn().mockResolvedValue(summary({ account_status: 'active' })),
    blockedTerms: vi.fn().mockResolvedValue({ items: [] }),
    moderationPolicy: vi.fn().mockResolvedValue({ suspend_threshold: 5, chat_strikes: true, photo_strikes: true, video_strikes: true }),
    profile: vi.fn().mockResolvedValue({ user_id: 'u-1', display_name: 'Ravi', bio: null, languages: [], photo_urls: [], age: 36, gender: 'man', account_status: 'suspended' }),
  };
});

describe('Moderation', () => {
  it('lists events with source, detector and strike, without message text', async () => {
    render(<Moderation />);
    expect(await screen.findByText('Video call')).toBeTruthy();
    expect(screen.getByText(/Stream · 94%/)).toBeTruthy();
    expect(screen.getAllByText('Message rejected').length).toBe(1);
    expect(screen.getAllByText('Strike').length).toBe(3); // column header + 2 pills
  });

  it('moderators reverse a strike with a reason; only admins see unsuspend and the word list', async () => {
    const user = userEvent.setup();
    render(<Moderation />);
    expect(screen.queryByRole('tab', { name: 'Word list' })).toBeNull();
    await user.click(screen.getByRole('tab', { name: 'Suspended' }));
    await user.click(await screen.findByRole('button', { name: 'Ravi' }));
    expect(await screen.findByText(/automatic: 5 moderation strikes/)).toBeTruthy();
    // Strike count against the policy limit, plus age and gender.
    expect(await screen.findByText(/of 5 active strikes/)).toBeTruthy();
    expect(await screen.findByText('36 · Man')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Unsuspend account' })).toBeNull();
    // No reason → refused locally, nothing sent.
    await user.click(screen.getByRole('button', { name: 'Reverse strike' }));
    expect(auth.api.reverseEvent).not.toHaveBeenCalled();
    await user.type(screen.getByLabelText('Reason for your action'), 'song lyrics, not abuse');
    await user.click(screen.getByRole('button', { name: 'Reverse strike' }));
    await waitFor(() => expect(auth.api.reverseEvent).toHaveBeenCalledWith('ev-1', 'song lyrics, not abuse'));
  });

  it('admins can unsuspend with a reason', async () => {
    auth.staff.roles = ['customer', 'admin'];
    const user = userEvent.setup();
    render(<Moderation />);
    expect(screen.getByRole('tab', { name: 'Word list' })).toBeTruthy();
    await user.click(screen.getByRole('tab', { name: 'Suspended' }));
    await user.click(await screen.findByRole('button', { name: 'Ravi' }));
    await user.type(await screen.findByLabelText('Reason for your action'), 'appeal accepted');
    await user.click(screen.getByRole('button', { name: 'Unsuspend account' }));
    await waitFor(() => expect(auth.api.unsuspend).toHaveBeenCalledWith('u-1', 'appeal accepted'));
  });
});
