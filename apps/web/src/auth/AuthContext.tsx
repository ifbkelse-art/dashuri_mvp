import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import type { SupabaseClient } from '@supabase/supabase-js';
import { Api, ApiError, type ApiClient } from '../lib/api';
import { FirebasePhone, type FirebaseWebConfig } from './firebasePhone';

type Status = 'loading' | 'signed_out' | 'ready';
interface AuthState {
  status: Status; api: ApiClient; myId: string | null;
  sendCode: (phone: string) => Promise<void>;
  verifyCode: (phone: string, code: string) => Promise<void>;
  signOut: () => Promise<void>;
}
export const AuthContext = createContext<AuthState | null>(null);
export function useAuth(): AuthState {
  const v = useContext(AuthContext);
  if (!v) throw new Error('useAuth outside AuthProvider');
  return v;
}

/** E.164 for an Indian mobile: 10 digits → +91, 12 digits starting 91 → +91…, else as typed. */
export function toE164(raw: string): string {
  const d = raw.replace(/\D/g, '');
  return d.length === 10 ? `+91${d}` : `+${d}`;
}

/** POSTs to a public (no bearer) API endpoint and throws ApiError on failure. */
export async function postPublic<T>(apiBaseUrl: string, path: string, body: unknown, http: typeof fetch = (...a) => fetch(...a)): Promise<T> {
  let res: Response;
  try {
    res = await http(apiBaseUrl + path, { method: 'POST', headers: { Accept: 'application/json', 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  } catch { throw new ApiError(0, 'network', 'Network error'); }
  let json: unknown = null;
  try { json = await res.json(); } catch { json = null; }
  if (!res.ok) {
    const p = (json ?? {}) as { rule?: string; code?: string; title?: string; detail?: string };
    throw new ApiError(res.status, p.rule ?? p.code ?? String(res.status), p.detail ?? p.title ?? `HTTP ${res.status}`);
  }
  return json as T;
}

export function AuthProvider({ supabase, apiBaseUrl, firebase, children }: { supabase: SupabaseClient; apiBaseUrl: string; firebase?: FirebaseWebConfig | null; children: ReactNode }) {
  // Firebase phone sign-in when configured (docs/auth/PHONE_OTP.md).
  const phone = useMemo(() => (firebase ? new FirebasePhone(firebase) : null), [firebase]);
  const [status, setStatus] = useState<Status>('loading');
  const [myId, setMyId] = useState<string | null>(null);
  const api = useMemo(() => new Api(apiBaseUrl, async () => (await supabase.auth.getSession()).data.session?.access_token ?? null), [supabase, apiBaseUrl]);

  useEffect(() => {
    let alive = true;
    supabase.auth.getSession().then(({ data }) => { if (alive) { setMyId(data.session?.user.id ?? null); setStatus(data.session ? 'ready' : 'signed_out'); } });
    const { data: sub } = supabase.auth.onAuthStateChange((_e, s) => { setMyId(s?.user.id ?? null); setStatus(s ? 'ready' : 'signed_out'); });
    return () => { alive = false; sub.subscription.unsubscribe(); };
  }, [supabase]);

  const value: AuthState = {
    status, api, myId,
    sendCode: async (raw) => {
      const e164 = toE164(raw);
      if (!phone) { const { error } = await supabase.auth.signInWithOtp({ phone: e164 }); if (error) throw error; return; }
      await postPublic(apiBaseUrl, '/v1/auth/phone/allowance', { phone: e164 });
      await phone.send(e164);
    },
    verifyCode: async (raw, code) => {
      const e164 = toE164(raw);
      if (!phone) { const { error } = await supabase.auth.verifyOtp({ phone: e164, token: code, type: 'sms' }); if (error) throw error; return; }
      const idToken = await phone.verify(e164, code);
      const s = await postPublic<{ access_token: string; refresh_token: string }>(apiBaseUrl, '/v1/auth/phone/session', { id_token: idToken });
      await phone.signOut();
      const { error } = await supabase.auth.setSession({ access_token: s.access_token, refresh_token: s.refresh_token });
      if (error) throw error;
    },
    signOut: async () => { await supabase.auth.signOut(); },
  };
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
