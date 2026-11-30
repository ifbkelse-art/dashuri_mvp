import { describe, expect, it } from 'vitest';
import { postPublic } from '../auth/AuthContext';
import { firebaseError } from '../auth/firebasePhone';
import { readConfig } from '../lib/config';
import { ApiError } from '../lib/api';
import { signInError } from '../pages/SignIn';

const fakeFetch = (status: number, body: unknown) => (async () =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })) as unknown as typeof fetch;

describe('phone sign-in through Firebase and the API', () => {
  it('returns the JSON body on success', async () => {
    const r = await postPublic<{ remaining_today: number }>('https://api', '/v1/auth/phone/allowance', { phone: '+919876543210' }, fakeFetch(200, { allowed: true, remaining_today: 2, daily_limit: 3 }));
    expect(r.remaining_today).toBe(2);
  });

  it('turns problem+json into ApiError with the code', async () => {
    const err = await postPublic('https://api', '/v1/auth/phone/allowance', {}, fakeFetch(429, { code: 'otp_daily_limit', detail: 'limit' })).catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe('otp_daily_limit');
  });

  it('maps Firebase errors to API codes', () => {
    expect(firebaseError({ code: 'auth/invalid-verification-code' }).code).toBe('otp_invalid');
    expect(firebaseError({ code: 'auth/code-expired' }).code).toBe('otp_expired');
    expect(firebaseError({ code: 'auth/too-many-requests' }).status).toBe(429);
    expect(firebaseError({ code: 'auth/network-request-failed' }).status).toBe(0);
    expect(firebaseError(new Error('x')).code).toBe('otp_provider_unavailable');
  });

  it('maps errors to customer messages', () => {
    expect(signInError(new ApiError(429, 'otp_daily_limit', 'x'), false)).toMatch(/today's sign-in codes/);
    expect(signInError(new ApiError(429, 'rate_limited', 'x'), false)).toMatch(/Too many/);
    expect(signInError(new ApiError(409, 'otp_expired', 'x'), true)).toMatch(/expired/);
    expect(signInError(new ApiError(409, 'otp_invalid', 'x'), true)).toMatch(/not right/);
    expect(signInError(new ApiError(0, 'network', 'x'), false)).toMatch(/reach the server/);
  });

  it('uses Firebase only when every setting is present', () => {
    const base = { VITE_API_BASE_URL: 'a', VITE_SUPABASE_URL: 'b', VITE_SUPABASE_PUBLISHABLE_KEY: 'c' };
    expect(readConfig(base).firebase).toBeNull();
    expect(readConfig({ ...base, VITE_FIREBASE_API_KEY: 'k', VITE_FIREBASE_AUTH_DOMAIN: 'd', VITE_FIREBASE_PROJECT_ID: 'p' }).firebase).toBeNull();
    expect(readConfig({ ...base, VITE_FIREBASE_API_KEY: 'k', VITE_FIREBASE_AUTH_DOMAIN: 'd', VITE_FIREBASE_PROJECT_ID: 'p', VITE_FIREBASE_APP_ID: 'i' }).firebase?.projectId).toBe('p');
  });
});
