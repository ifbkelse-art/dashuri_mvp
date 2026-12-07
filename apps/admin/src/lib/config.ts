/** Public build-time settings (VITE_*). Never put a secret here: the browser sees them. */
export interface AdminConfig {
  apiBaseUrl: string;
  supabaseUrl: string;
  supabaseKey: string;
  /** Firebase phone sign-in; null = Supabase's built-in SMS (local only). */
  firebase: { apiKey: string; authDomain: string; projectId: string; appId: string } | null;
}

export function readConfig(env: Record<string, string | undefined> = import.meta.env): AdminConfig {
  const cfg = {
    apiBaseUrl: (env.VITE_API_BASE_URL ?? '').replace(/\/+$/, ''),
    supabaseUrl: env.VITE_SUPABASE_URL ?? '',
    supabaseKey: env.VITE_SUPABASE_PUBLISHABLE_KEY ?? '',
    firebase: env.VITE_FIREBASE_API_KEY
      ? {
          apiKey: env.VITE_FIREBASE_API_KEY,
          authDomain: env.VITE_FIREBASE_AUTH_DOMAIN ?? '',
          projectId: env.VITE_FIREBASE_PROJECT_ID ?? '',
          appId: env.VITE_FIREBASE_APP_ID ?? '',
        }
      : null,
  };
  return cfg;
}

export function missingConfig(cfg: AdminConfig): string[] {
  const missing: string[] = [];
  if (!cfg.apiBaseUrl) missing.push('VITE_API_BASE_URL');
  if (!cfg.supabaseUrl) missing.push('VITE_SUPABASE_URL');
  if (!cfg.supabaseKey) missing.push('VITE_SUPABASE_PUBLISHABLE_KEY');
  if (cfg.firebase) {
    if (!cfg.firebase.authDomain) missing.push('VITE_FIREBASE_AUTH_DOMAIN');
    if (!cfg.firebase.projectId) missing.push('VITE_FIREBASE_PROJECT_ID');
    if (!cfg.firebase.appId) missing.push('VITE_FIREBASE_APP_ID');
  }
  return missing;
}
