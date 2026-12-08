import { act, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AuthProvider, STORAGE_KEY, useAuth } from './AuthContext';

const ME = { user_id: 'u1', display_name: 'Bala', roles: ['admin', 'moderator', 'finance'], staff_role: 'owner', email: 'o@x.test' };

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

let auth: ReturnType<typeof useAuth>;
function Probe() {
  auth = useAuth();
  return (
    <div>
      <span data-testid="status">{auth.status}</span>
      <span data-testid="owner">{String(auth.isOwner)}</span>
      <span data-testid="notice">{auth.notice ?? ''}</span>
    </div>
  );
}

const renderAuth = () =>
  render(
    <AuthProvider apiBaseUrl="https://api.test">
      <Probe />
    </AuthProvider>,
  );

const future = () => new Date(Date.now() + 3_600_000).toISOString();

beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

describe('Dashuri Admin sign-in', () => {
  it('starts signed out without a stored session', async () => {
    const fetch = vi.fn();
    vi.stubGlobal('fetch', fetch);
    renderAuth();
    await waitFor(() => expect(screen.getByTestId('status')).toHaveTextContent('signed_out'));
    expect(fetch).not.toHaveBeenCalled();
  });

  it('password, then authenticator code, then the staff profile', async () => {
    const calls: { url: string; body: unknown; auth: string | null }[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init: RequestInit) => {
        calls.push({ url, body: init.body ? JSON.parse(String(init.body)) : null, auth: new Headers(init.headers).get('Authorization') });
        if (url.endsWith('/v1/staff/auth/login')) return json({ challenge: 'ch1', expires_at: future() });
        if (url.endsWith('/v1/staff/auth/verify')) return json({ token: 'tok1', expires_at: future() });
        if (url.endsWith('/v1/admin/me')) return json(ME);
        return json({}, 404);
      }),
    );
    renderAuth();
    await waitFor(() => expect(screen.getByTestId('status')).toHaveTextContent('signed_out'));
    let challenge = '';
    await act(async () => {
      challenge = await auth.signIn('o@x.test', 'a long password');
    });
    expect(challenge).toBe('ch1');
    await act(async () => auth.verifyCode(challenge, '123456'));
    await waitFor(() => expect(screen.getByTestId('status')).toHaveTextContent('ready'));
    expect(screen.getByTestId('owner')).toHaveTextContent('true');
    expect(calls.map((c) => c.url.replace('https://api.test', ''))).toEqual(['/v1/staff/auth/login', '/v1/staff/auth/verify', '/v1/admin/me']);
    expect(calls[1].body).toEqual({ challenge: 'ch1', code: '123456' });
    expect(calls[2].auth).toBe('Bearer tok1');
    expect(JSON.parse(localStorage.getItem(STORAGE_KEY)!).token).toBe('tok1');
  });

  it('shows the server message for a wrong password', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json({ code: 'invalid_credentials', detail: 'The email or password is wrong.' }, 403)));
    renderAuth();
    await waitFor(() => expect(screen.getByTestId('status')).toHaveTextContent('signed_out'));
    await expect(auth.signIn('o@x.test', 'nope')).rejects.toMatchObject({ code: 'invalid_credentials', message: 'The email or password is wrong.' });
  });

  it('restores a stored session and signs out on 401', async () => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ token: 'old', expires_at: future() }));
    vi.stubGlobal('fetch', vi.fn(async () => json({ code: 'unauthenticated' }, 401)));
    renderAuth();
    await waitFor(() => expect(screen.getByTestId('status')).toHaveTextContent('signed_out'));
    expect(screen.getByTestId('notice')).toHaveTextContent('Your session has ended');
    expect(localStorage.getItem(STORAGE_KEY)).toBeNull();
  });

  it('ignores an expired stored session', async () => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ token: 'old', expires_at: new Date(Date.now() - 1000).toISOString() }));
    const fetch = vi.fn();
    vi.stubGlobal('fetch', fetch);
    renderAuth();
    await waitFor(() => expect(screen.getByTestId('status')).toHaveTextContent('signed_out'));
    expect(fetch).not.toHaveBeenCalled();
  });

  it('sign out revokes the session on the server', async () => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ token: 'tok', expires_at: future() }));
    const fetch = vi.fn(async (url: string, _init?: RequestInit) => (url.endsWith('/logout') ? new Response(null, { status: 204 }) : json(ME)));
    vi.stubGlobal('fetch', fetch);
    renderAuth();
    await waitFor(() => expect(screen.getByTestId('status')).toHaveTextContent('ready'));
    await act(async () => auth.signOut());
    expect(screen.getByTestId('status')).toHaveTextContent('signed_out');
    const logout = fetch.mock.calls.find(([u]) => String(u).endsWith('/v1/staff/auth/logout'));
    expect(new Headers((logout![1] as RequestInit).headers).get('Authorization')).toBe('Bearer tok');
  });
});
