import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './App';
import { AuthProvider } from './auth/AuthContext';
import { missingConfig, readConfig } from './lib/config';
import './styles.css';

const root = createRoot(document.getElementById('root')!);
const cfg = readConfig();
const missing = missingConfig(cfg);

if (missing.length) {
  root.render(
    <main className="signin">
      <div className="signin-box">
        <div className="banner error" role="alert">
          Dashuri Admin is not configured. Missing: {missing.join(', ')}. Copy .env.example to .env.local and fill it in.
        </div>
      </div>
    </main>,
  );
} else {
  root.render(
    <StrictMode>
      <AuthProvider apiBaseUrl={cfg.apiBaseUrl}>
        <App />
      </AuthProvider>
    </StrictMode>,
  );
}

// Installable app (Android, Mac). The service worker caches nothing from
// the API: it only lets the browser offer "Install".
if ('serviceWorker' in navigator && import.meta.env.PROD) {
  window.addEventListener('load', () => void navigator.serviceWorker.register('/sw.js'));
}
