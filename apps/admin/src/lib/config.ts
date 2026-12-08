/** Public build-time settings (VITE_*). Never put a secret here: the browser sees them. */
export interface AdminConfig {
  apiBaseUrl: string;
}

export function readConfig(env: Record<string, string | undefined> = import.meta.env): AdminConfig {
  return { apiBaseUrl: (env.VITE_API_BASE_URL ?? '').replace(/\/+$/, '') };
}

export function missingConfig(cfg: AdminConfig): string[] {
  return cfg.apiBaseUrl ? [] : ['VITE_API_BASE_URL'];
}
