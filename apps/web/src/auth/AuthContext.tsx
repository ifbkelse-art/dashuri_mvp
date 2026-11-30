import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import type { SupabaseClient } from '@supabase/supabase-js';
import { Api, type ApiClient } from '../lib/api';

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

export function AuthProvider({ supabase, apiBaseUrl, children }: { supabase: SupabaseClient; apiBaseUrl: string; children: ReactNode }) {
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
    sendCode: async (phone) => { const { error } = await supabase.auth.signInWithOtp({ phone: toE164(phone) }); if (error) throw error; },
    verifyCode: async (phone, code) => { const { error } = await supabase.auth.verifyOtp({ phone: toE164(phone), token: code, type: 'sms' }); if (error) throw error; },
    signOut: async () => { await supabase.auth.signOut(); },
  };
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
