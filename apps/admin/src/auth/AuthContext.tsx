import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { AdminApi, ApiError, describeError } from '../lib/api';
import type { Role, StaffMe } from '../lib/types';

/**
 * Dashuri Admin sign-in (8 Dec 2026): email + password, then a code from an
 * authenticator app. Admin accounts are separate from Dashuri app accounts:
 * the API only accepts this session on /v1/admin/*, and never accepts an
 * app session there.
 */

type Status = 'loading' | 'signed_out' | 'checking' | 'ready';

export interface SetupInfo {
  email: string;
  name: string;
  role: 'owner' | 'admin';
  secret: string;
  otpauth_uri: string;
}

interface Stored {
  token: string;
  expires_at: string;
}

interface AuthState {
  status: Status;
  staff: StaffMe | null;
  /** Shown on the sign-in screen (e.g. "session ended"). */
  notice: string | null;
  api: AdminApi;
  /** Step 1: email and password. Returns the challenge for step 2. */
  signIn: (email: string, password: string) => Promise<string>;
  /** Step 2: the 6-digit authenticator code. */
  verifyCode: (challenge: string, code: string) => Promise<void>;
  setupStart: (token: string) => Promise<SetupInfo>;
  setupComplete: (token: string, password: string, code: string) => Promise<void>;
  signOut: () => Promise<void>;
  has: (...roles: Role[]) => boolean;
  isOwner: boolean;
}

const Ctx = createContext<AuthState | null>(null);

export function useAuth(): AuthState {
  const v = useContext(Ctx);
  if (!v) throw new Error('useAuth outside AuthProvider');
  return v;
}

export const STORAGE_KEY = 'dashuri-admin-session';

function load(): Stored | null {
  try {
    const s = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null') as Stored | null;
    if (s?.token && new Date(s.expires_at).getTime() > Date.now()) return s;
  } catch {
    /* ignore a corrupt value */
  }
  localStorage.removeItem(STORAGE_KEY);
  return null;
}

/** POST to a public sign-in endpoint; throws ApiError like AdminApi. */
export async function postPublic<T>(base: string, path: string, body: unknown, token?: string): Promise<T> {
  let res: Response;
  try {
    res = await fetch(base + path, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Accept: 'application/json',
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      body: JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, 'network', 'Network error');
  }
  const text = await res.text();
  const json = text ? (JSON.parse(text) as Record<string, unknown>) : null;
  if (!res.ok) {
    const p = (json ?? {}) as { code?: string; rule?: string; detail?: string; title?: string; errors?: { field: string; reason: string }[] };
    const fields: Record<string, string> = {};
    for (const f of p.errors ?? []) fields[f.field] = f.reason;
    throw new ApiError(res.status, p.rule ?? p.code ?? String(res.status), p.detail ?? p.title ?? `HTTP ${res.status}`, fields);
  }
  return json as T;
}

/** Sign-in errors in plain words. */
export function signInError(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.fields.password === 'too_short') return 'Use at least 12 characters for the password.';
    if (e.fields.password === 'same_as_email') return "The password can't be your email address.";
    if (e.status === 403 || e.status === 422 || e.status === 429) return e.message;
  }
  return describeError(e);
}

export function AuthProvider({ apiBaseUrl, children }: { apiBaseUrl: string; children: ReactNode }) {
  const [status, setStatus] = useState<Status>('loading');
  const [staff, setStaff] = useState<StaffMe | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const session = useRef<Stored | null>(load());

  const clear = useCallback((msg: string | null) => {
    session.current = null;
    localStorage.removeItem(STORAGE_KEY);
    setStaff(null);
    setNotice(msg);
    setStatus('signed_out');
  }, []);

  const api = useMemo(
    () =>
      new AdminApi(apiBaseUrl, async () => session.current?.token ?? null, async (input, init) => {
        const res = await fetch(input, init);
        // An ended session (expired, signed out elsewhere, disabled by the
        // owner) sends the app back to the sign-in screen.
        if (res.status === 401 && session.current) clear('Your session has ended. Please sign in again.');
        return res;
      }),
    [apiBaseUrl, clear],
  );

  const checkStaff = useCallback(async () => {
    setStatus('checking');
    try {
      setStaff(await api.me());
      setNotice(null);
      setStatus('ready');
    } catch (e) {
      clear(describeError(e));
    }
  }, [api, clear]);

  const begin = useCallback(
    async (s: Stored) => {
      session.current = s;
      localStorage.setItem(STORAGE_KEY, JSON.stringify(s));
      await checkStaff();
    },
    [checkStaff],
  );

  useEffect(() => {
    if (session.current) void checkStaff();
    else setStatus('signed_out');
  }, [checkStaff]);

  // Sign out when the session's 12 hours are up, even if the app is idle.
  useEffect(() => {
    if (status !== 'ready' || !session.current) return;
    const ms = new Date(session.current.expires_at).getTime() - Date.now();
    const t = setTimeout(() => clear('Your session has ended. Please sign in again.'), Math.max(ms, 0));
    return () => clearTimeout(t);
  }, [status, clear]);

  const signIn = useCallback(
    async (email: string, password: string) =>
      (await postPublic<{ challenge: string }>(apiBaseUrl, '/v1/staff/auth/login', { email, password })).challenge,
    [apiBaseUrl],
  );

  const verifyCode = useCallback(
    async (challenge: string, code: string) => {
      await begin(await postPublic<Stored>(apiBaseUrl, '/v1/staff/auth/verify', { challenge, code }));
    },
    [apiBaseUrl, begin],
  );

  const setupStart = useCallback(
    (token: string) => postPublic<SetupInfo>(apiBaseUrl, '/v1/staff/auth/setup/start', { token }),
    [apiBaseUrl],
  );

  const setupComplete = useCallback(
    async (token: string, password: string, code: string) => {
      await begin(await postPublic<Stored>(apiBaseUrl, '/v1/staff/auth/setup/complete', { token, password, code }));
    },
    [apiBaseUrl, begin],
  );

  const signOut = useCallback(async () => {
    const token = session.current?.token;
    clear(null);
    if (token) await postPublic(apiBaseUrl, '/v1/staff/auth/logout', {}, token).catch(() => undefined);
  }, [apiBaseUrl, clear]);

  const has = useCallback((...roles: Role[]) => !!staff && roles.some((r) => staff.roles.includes(r)), [staff]);
  const isOwner = staff?.staff_role === 'owner';

  const value = useMemo(
    () => ({ status, staff, notice, api, signIn, verifyCode, setupStart, setupComplete, signOut, has, isOwner }),
    [status, staff, notice, api, signIn, verifyCode, setupStart, setupComplete, signOut, has, isOwner],
  );
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}
