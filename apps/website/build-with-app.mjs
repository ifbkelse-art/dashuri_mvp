// One deployable folder: the static site at / and the web app at /app/.
//   node build-with-app.mjs            needs the app's public settings (see below)
//   node build-with-app.mjs --static-only   site only, no app (the /app/ links then 404)
//
// Settings come from the environment or apps/web/.env.production.local:
//   VITE_API_BASE_URL, VITE_SUPABASE_URL, VITE_SUPABASE_PUBLISHABLE_KEY,
//   VITE_FIREBASE_API_KEY, VITE_FIREBASE_AUTH_DOMAIN, VITE_FIREBASE_PROJECT_ID, VITE_FIREBASE_APP_ID
// They are public values. The script refuses to build the app without them, so a
// "Not configured" page, or one that falls back to Supabase's own SMS (which
// production does not use), can never be deployed.
import { spawnSync } from 'node:child_process';
import { appendFileSync, cpSync, existsSync, readFileSync, rmSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const webDir = join(here, '..', 'web');
const dist = join(here, 'dist');
const staticOnly = process.argv.includes('--static-only');
const demo = process.argv.includes('--demo'); // frontend-only demo: sample data in the browser, no server, no real settings needed

function run(cmd, args, cwd, env = {}) {
  const r = spawnSync(cmd, args, { cwd, stdio: 'inherit', env: { ...process.env, ...env } });
  if (r.status !== 0) { console.error(`\n✗ ${cmd} ${args.join(' ')} failed`); process.exit(r.status ?? 1); }
}

function readEnvFile(path) {
  if (!existsSync(path)) return {};
  const out = {};
  for (const line of readFileSync(path, 'utf8').split('\n')) {
    const m = line.match(/^\s*([A-Z_]+)\s*=\s*(.*?)\s*$/);
    if (m && !line.trim().startsWith('#')) out[m[1]] = m[2].replace(/^["']|["']$/g, '');
  }
  return out;
}

const KEYS = ['VITE_API_BASE_URL', 'VITE_SUPABASE_URL', 'VITE_SUPABASE_PUBLISHABLE_KEY',
  'VITE_FIREBASE_API_KEY', 'VITE_FIREBASE_AUTH_DOMAIN', 'VITE_FIREBASE_PROJECT_ID', 'VITE_FIREBASE_APP_ID'];
const fromFile = readEnvFile(join(webDir, '.env.production.local'));
const cfg = {};
for (const k of KEYS) cfg[k] = process.env[k] || fromFile[k] || '';
const missing = KEYS.filter((k) => !cfg[k]);

if (!staticOnly && !demo && missing.length) {
  console.error(`✗ The web app is not configured. Missing: ${missing.join(', ')}.\n  Put them in apps/web/.env.production.local (git-ignored) or the environment, or pass --static-only.`);
  process.exit(1);
}
// The app may call the API through this site's own /api path (Netlify proxies it to API_PROXY_TARGET),
// which needs no CORS and no backend change. Otherwise the API URL must be https and allow this origin.
const apiTarget = process.env.API_PROXY_TARGET ?? fromFile.API_PROXY_TARGET;
const viaProxy = cfg.VITE_API_BASE_URL === '/api';
if (!staticOnly && !demo && viaProxy && !(apiTarget ?? '').startsWith('https://')) { console.error('✗ VITE_API_BASE_URL=/api needs API_PROXY_TARGET (an https:// URL).'); process.exit(1); }
for (const k of viaProxy ? ['VITE_SUPABASE_URL'] : ['VITE_API_BASE_URL', 'VITE_SUPABASE_URL']) {
  if (cfg[k] && !cfg[k].startsWith('https://')) { console.error(`✗ ${k} must be an https:// URL for a deployed build.`); process.exit(1); }
}
if (!staticOnly && !demo && !/^[a-z0-9-]+\.(firebaseapp\.com|web\.app)$/.test(cfg.VITE_FIREBASE_AUTH_DOMAIN)) {
  console.error('✗ VITE_FIREBASE_AUTH_DOMAIN must be the project\'s <project>.firebaseapp.com (or .web.app) domain.'); process.exit(1);
}

const origins = staticOnly || demo ? [] : [...(viaProxy ? [] : [new URL(cfg.VITE_API_BASE_URL).origin]), new URL(cfg.VITE_SUPABASE_URL).origin, new URL(cfg.VITE_SUPABASE_URL).origin.replace('https://', 'wss://')];
run('node', ['build.mjs'], here, { WITH_APP: staticOnly ? '0' : '1', APP_CONNECT_ORIGINS: origins.join(' '), APP_FIREBASE_AUTH_DOMAIN: staticOnly || demo ? '' : cfg.VITE_FIREBASE_AUTH_DOMAIN });
run('node', ['check.mjs', '--production'], here); // the static site must pass BEFORE the app is added
if (staticOnly) process.exit(0);

// Demo: blank every real setting so none of them can be bundled into the demo build.
run('npm', ['run', 'build'], webDir, demo ? { VITE_DEMO: '1', ...Object.fromEntries(KEYS.map((k) => [k, ''])) } : cfg);
cpSync(join(webDir, 'dist'), join(dist, 'app'), { recursive: true });
// Deep links inside the app (/app/wallet, /app/buy/result) fall back to the app shell.
appendFileSync(join(dist, '_redirects'), `${viaProxy && !demo ? `/api/*  ${apiTarget.replace(/\/+$/, '')}/:splat  200\n` : ''}/app/*  /app/index.html  200\n`);

const idx = readFileSync(join(dist, 'app', 'index.html'), 'utf8');
if (!idx.includes('/app/assets/')) { rmSync(join(dist, 'app'), { recursive: true, force: true }); console.error('✗ app build has unexpected asset paths'); process.exit(1); }
console.log(`\n✓ dist/ = static site + /app/ (${demo ? 'DEMO build: sample data, no backend' : 'web app'}). Drag apps/website/dist onto the Netlify Deploys page.`);
