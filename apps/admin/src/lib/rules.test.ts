import { describe, expect, it } from 'vitest';
import { setupLink } from '../pages/Admins';
import { setupToken } from '../pages/Setup';
import { ageGender, ageOn, labelize, levelPrice, verificationActions } from './format';

describe('call price by level (Economy V2: 600/900/1,200/1,800/2,400; above L5 = L5)', () => {
  it.each([
    [0, 600],
    [1, 600],
    [2, 900],
    [3, 1200],
    [4, 1800],
    [5, 2400],
    [9, 2400],
  ])('level %i costs %i Diamonds/min', (level, price) => {
    expect(levelPrice(level)).toBe(price);
  });
});

describe('age and gender labels', () => {
  it('joins what is known and falls back to a dash', () => {
    expect(ageGender(26, 'woman')).toBe('26 · Woman');
    expect(ageGender(31, null)).toBe('31');
    expect(ageGender(null, 'non_binary')).toBe('Non-binary');
    expect(ageGender(undefined, undefined)).toBe('—');
    expect(labelize('message_rejected')).toBe('Message rejected');
  });
});

describe('verification actions mirror the backend state machine', () => {
  it('approve is only possible from under review', () => {
    for (const [status, actions] of Object.entries(verificationActions)) {
      expect(actions.includes('approve')).toBe(status === 'under_review');
    }
  });
  it('a verified host can be suspended or revoked; a suspended one reinstated', () => {
    expect(verificationActions.verified).toEqual(['suspend', 'revoke']);
    expect(verificationActions.suspended).toContain('reinstate');
  });
});

describe('setup links', () => {
  it('carry the token in the fragment, never in the path or query', () => {
    const link = setupLink('abc_DEF-123', 'https://dashuri-admin.web.app');
    expect(link).toBe('https://dashuri-admin.web.app/setup#token=abc_DEF-123');
    expect(setupToken(new URL(link).hash)).toBe('abc_DEF-123');
    expect(setupToken('')).toBe('');
  });
});

describe('age from the ID', () => {
  const today = new Date(2026, 10, 24); // 24 Nov 2026
  it('counts whole years and respects birthdays', () => {
    expect(ageOn('2008-11-24', today)).toBe(18);
    expect(ageOn('2008-11-25', today)).toBe(17);
    expect(Number.isNaN(ageOn('', today))).toBe(true);
  });
});
