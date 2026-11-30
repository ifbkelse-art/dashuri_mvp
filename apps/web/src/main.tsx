import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { createClient } from '@supabase/supabase-js';
import { App } from './App';
import { AuthProvider } from './auth/AuthContext';
import { missingConfig, readConfig } from './lib/config';
import { DemoAuthProvider } from './demo/DemoAuth';
import './styles.css';

const root = createRoot(document.getElementById('root')!);
const cfg = readConfig();
const missing = missingConfig(cfg);

if (import.meta.env.VITE_DEMO === '1') {
  // Frontend-only demo build: sample data in the browser, no server.
  root.render(<StrictMode><DemoAuthProvider><App /></DemoAuthProvider></StrictMode>);
} else if (missing.length) {
  root.render(<main className="signin"><div className="banner error" role="alert">Not configured. Missing: {missing.join(', ')}. Copy .env.example to .env.local.</div></main>);
} else {
  const supabase = createClient(cfg.supabaseUrl, cfg.supabaseKey, { auth: { persistSession: true, autoRefreshToken: true, storageKey: 'dashuri-web-auth' } });
  root.render(<StrictMode><AuthProvider supabase={supabase} apiBaseUrl={cfg.apiBaseUrl} firebase={cfg.firebase}><App /></AuthProvider></StrictMode>);
}
