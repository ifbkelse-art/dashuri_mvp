import { act, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { SupabaseClient } from '@supabase/supabase-js';
import { AuthProvider, toE164, useAuth } from './AuthContext';
import type { PhoneVerifier } from './firebasePhone';

function fakeSupabase(session: { access_token: string } | null) {
  return {
    auth: {
      getSession: vi.fn(async () => ({ data: { session } })),
      onAuthStateChange: vi.fn(() => ({ data: { subscription: { unsubscribe: vi.fn() } } })),
      signOut: vi.fn(async () => ({ error: null })),
      signInWithOtp: vi.fn(async () => ({ error: null })),
      verifyOtp: vi.fn(),
      setSession: vi.fn(async () => ({ error: null })),
    },
  };
}

function Probe() {
  const { status, staff, notice } = useAuth();
  return (
    <div>
      <span data-testid="status">{status}</span>
      <span data-testid="staff">{staff?.roles.join(',') ?? ''}</span>
      <span data-testid="notice">{notice ?? ''}</span>
    </div>
  );
}

describe('AuthProvider', () => {
  it('lets a staff account in', async () => {
    const sb = fakeSupabase({ access_token: 't' });
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ user_id: 'u', display_name: 'F', roles: ['customer', 'admin'] }), { status: 200 })));
    render(
      <AuthProvider supabase={sb as unknown as SupabaseClient} apiBaseUrl="https://api.test">
        <Probe />
      </AuthProvider>,
    );
    await waitFor(() => expect(screen.getByTestId('status')).toHaveTextContent('ready'));
    expect(screen.getByTestId('staff')).toHaveTextContent('customer,admin');
    vi.unstubAllGlobals();
  });

  it('signs out a non-staff account and explains why', async () => {
    const sb = fakeSupabase({ access_token: 't' });
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 'role_required' }), { status: 403 })));
    render(
      <AuthProvider supabase={sb as unknown as SupabaseClient} apiBaseUrl="https://api.test">
        <Probe />
      </AuthProvider>,
    );
    await waitFor(() => expect(screen.getByTestId('status')).toHaveTextContent('signed_out'));
    expect(screen.getByTestId('notice')).toHaveTextContent('not a staff account');
    expect(sb.auth.signOut).toHaveBeenCalled();
    vi.unstubAllGlobals();
  });

  it('starts signed out without a session', async () => {
    render(
      <AuthProvider supabase={fakeSupabase(null) as unknown as SupabaseClient} apiBaseUrl="https://api.test">
        <Probe />
      </AuthProvider>,
    );
    await waitFor(() => expect(screen.getByTestId('status')).toHaveTextContent('signed_out'));
  });

  it('signs in with Firebase: allowance, code, session exchange, then the staff check', async () => {
    const sb = fakeSupabase(null);
    const phone: PhoneVerifier = {
      send: vi.fn(async () => undefined),
      verify: vi.fn(async () => 'firebase-id-token'),
      signOut: vi.fn(async () => undefined),
    };
    const calls: string[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${url}`);
        if (url.endsWith('/v1/auth/phone/allowance')) return new Response(JSON.stringify({ allowed: true }), { status: 200 });
        if (url.endsWith('/v1/auth/phone/session')) {
          expect(JSON.parse(String(init?.body))).toEqual({ id_token: 'firebase-id-token' });
          return new Response(JSON.stringify({ access_token: 'a', refresh_token: 'r' }), { status: 200 });
        }
        return new Response(JSON.stringify({ user_id: 'u', display_name: 'F', roles: ['admin'] }), { status: 200 });
      }),
    );
    let auth: ReturnType<typeof useAuth> | null = null;
    function Grab() {
      auth = useAuth();
      return <Probe />;
    }
    render(
      <AuthProvider supabase={sb as unknown as SupabaseClient} apiBaseUrl="https://api.test" phone={phone}>
        <Grab />
      </AuthProvider>,
    );
    await waitFor(() => expect(screen.getByTestId('status')).toHaveTextContent('signed_out'));
    await act(async () => {
      await auth!.sendCode('98765 43210');
      await auth!.verifyCode('9876543210', '123456');
    });
    expect(phone.send).toHaveBeenCalledWith('+919876543210');
    expect(phone.verify).toHaveBeenCalledWith('+919876543210', '123456');
    expect(sb.auth.setSession).toHaveBeenCalledWith({ access_token: 'a', refresh_token: 'r' });
    expect(phone.signOut).toHaveBeenCalled();
    expect(sb.auth.signInWithOtp).not.toHaveBeenCalled();
    expect(calls).toEqual([
      'POST https://api.test/v1/auth/phone/allowance',
      'POST https://api.test/v1/auth/phone/session',
      'GET https://api.test/v1/admin/me',
    ]);
    await waitFor(() => expect(screen.getByTestId('status')).toHaveTextContent('ready'));
    vi.unstubAllGlobals();
  });

  it('does not text a code when the daily allowance is used up', async () => {
    const phone: PhoneVerifier = { send: vi.fn(), verify: vi.fn(), signOut: vi.fn() };
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ rule: 'otp_daily_limit', detail: 'used today' }), { status: 429 })));
    let auth: ReturnType<typeof useAuth> | null = null;
    function Grab() {
      auth = useAuth();
      return null;
    }
    render(
      <AuthProvider supabase={fakeSupabase(null) as unknown as SupabaseClient} apiBaseUrl="https://api.test" phone={phone}>
        <Grab />
      </AuthProvider>,
    );
    await waitFor(() => expect(auth).not.toBeNull());
    await expect(auth!.sendCode('9876543210')).rejects.toMatchObject({ status: 429, code: 'otp_daily_limit' });
    expect(phone.send).not.toHaveBeenCalled();
    vi.unstubAllGlobals();
  });

  it('formats Indian numbers as E.164', () => {
    expect(toE164('98765 43210')).toBe('+919876543210');
    expect(toE164('919876543210')).toBe('+919876543210');
  });
});
