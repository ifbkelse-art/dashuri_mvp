/** Public build-time settings (VITE_*). Never put a secret here: the browser sees them. */
import type { FirebaseWebConfig } from '../auth/firebasePhone';

export interface WebConfig { apiBaseUrl: string; supabaseUrl: string; supabaseKey: string; firebase: FirebaseWebConfig | null }

export function readConfig(env: Record<string, string | undefined> = import.meta.env): WebConfig {
  return {
    apiBaseUrl: (env.VITE_API_BASE_URL ?? '').replace(/\/+$/, ''),
    supabaseUrl: env.VITE_SUPABASE_URL ?? '',
    supabaseKey: env.VITE_SUPABASE_PUBLISHABLE_KEY ?? '',
    firebase: readFirebase(env),
  };
}

export function missingConfig(c: WebConfig): string[] {
  const m: string[] = [];
  if (!c.apiBaseUrl) m.push('VITE_API_BASE_URL');
  if (!c.supabaseUrl) m.push('VITE_SUPABASE_URL');
  if (!c.supabaseKey) m.push('VITE_SUPABASE_PUBLISHABLE_KEY');
  return m;
}

/** Firebase phone sign-in settings; null unless all are set (then Supabase's own SMS is used). */
function readFirebase(env: Record<string, string | undefined>): FirebaseWebConfig | null {
  const c = {
    apiKey: env.VITE_FIREBASE_API_KEY ?? '', authDomain: env.VITE_FIREBASE_AUTH_DOMAIN ?? '',
    projectId: env.VITE_FIREBASE_PROJECT_ID ?? '', appId: env.VITE_FIREBASE_APP_ID ?? '',
  };
  return Object.values(c).every(Boolean) ? c : null;
}
