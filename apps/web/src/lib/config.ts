/** Public build-time settings (VITE_*). Never put a secret here: the browser sees them. */
export interface WebConfig { apiBaseUrl: string; supabaseUrl: string; supabaseKey: string }

export function readConfig(env: Record<string, string | undefined> = import.meta.env): WebConfig {
  return {
    apiBaseUrl: (env.VITE_API_BASE_URL ?? '').replace(/\/+$/, ''),
    supabaseUrl: env.VITE_SUPABASE_URL ?? '',
    supabaseKey: env.VITE_SUPABASE_PUBLISHABLE_KEY ?? '',
  };
}

export function missingConfig(c: WebConfig): string[] {
  const m: string[] = [];
  if (!c.apiBaseUrl) m.push('VITE_API_BASE_URL');
  if (!c.supabaseUrl) m.push('VITE_SUPABASE_URL');
  if (!c.supabaseKey) m.push('VITE_SUPABASE_PUBLISHABLE_KEY');
  return m;
}
