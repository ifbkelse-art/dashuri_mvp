// Design B check — one-off script, no deployed endpoint.
// B_TARGET=dev   → hosted dashuri-dev (aesecwotyjtmmrexogiy) ONLY; refuses any other project.
// B_TARGET=local → the local spike stack (dry run).
//
// Secret handling:
//  - The dev secret key is read from a 0600 file (B_KEY_FILE, default
//    ~/.dashuri/dev-b-spike.key) that the founder creates; never from argv/env.
//  - Every line printed or saved goes through redact(): the key and anything
//    JWT-shaped are replaced. Tokens are never printed, only claim shapes.
//  - Nothing is written inside the repo except results/*.txt|json (redacted).
//
// Accounts: three NEW isolated users b-spike-{1,2,3}@b-spike.dashuri.invalid
// (no phone, no password). Cleanup deletes them. No real or shared accounts.
//
// Phases: B_PHASE=test (default) | cleanup | ratelimit (optional, separate approval)
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { execSync } from 'node:child_process';

const TARGET = process.env.B_TARGET;
const PHASE = process.env.B_PHASE || 'test';
const DEV_REF = 'aesecwotyjtmmrexogiy';
const here = path.dirname(new URL(import.meta.url).pathname);
let API, PUB, KEY, CALL;

if (TARGET === 'dev') {
  const cfg = JSON.parse(fs.readFileSync(path.join(here, '../../../apps/mobile/config/phone.json'), 'utf8'));
  API = cfg.DASHURI_SUPABASE_URL.replace(/\/$/, '');
  if (API !== `https://${DEV_REF}.supabase.co`) throw new Error('refusing: config is not the dashuri-dev project');
  PUB = cfg.DASHURI_SUPABASE_PUBLISHABLE_KEY;
  const kf = process.env.B_KEY_FILE || path.join(os.homedir(), '.dashuri/dev-b-spike.key');
  const st = fs.statSync(kf);
  if ((st.mode & 0o077) !== 0) throw new Error('refusing: key file must be mode 0600');
  KEY = fs.readFileSync(kf, 'utf8').trim();
  if (!KEY.startsWith('sb_secret_')) throw new Error('refusing: key file does not hold an sb_secret_ key');
  CALL = crypto.randomUUID(); // random, nonexistent call: nothing is published to any real topic
} else if (TARGET === 'local') {
  const env = Object.fromEntries(execSync('supabase status -o env 2>/dev/null', { cwd: path.join(here, '..') })
    .toString().trim().split('\n').filter((l) => l.includes('='))
    .map((l) => { const i = l.indexOf('='); return [l.slice(0, i), JSON.parse(l.slice(i + 1))]; }));
  API = env.API_URL; PUB = env.PUBLISHABLE_KEY; KEY = env.SECRET_KEY;
  CALL = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
} else throw new Error('set B_TARGET=dev or B_TARGET=local');

const redact = (s) => String(s).split(KEY).join('[REDACTED]').replace(/eyJ[\w-]+\.[\w-]+\.[\w-]*/g, '[JWT]').replace(/sb_secret_[\w-]+/g, '[REDACTED]');
const log = (s) => console.log(redact(s));
const results = [];
const record = (id, name, expected, actual, pass) => {
  results.push({ id, name, expected, actual: redact(actual), pass });
  log(`${pass ? 'PASS' : 'FAIL'}  ${id} ${name} — expected ${expected}, got ${actual}`);
};
const save = (tag) => {
  const lines = results.map((r) => `${r.pass ? 'PASS' : 'FAIL'}  ${r.id} ${r.name} — expected ${r.expected}, got ${r.actual}`);
  fs.mkdirSync(path.join(here, 'results'), { recursive: true });
  fs.writeFileSync(path.join(here, `results/${TARGET}_${tag}.txt`), redact(`# ${TARGET} ${tag} ${new Date().toISOString()}\n${lines.join('\n')}\n`));
};
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const claims = (t) => JSON.parse(Buffer.from(t.split('.')[1], 'base64url'));
const header = (t) => JSON.parse(Buffer.from(t.split('.')[0], 'base64url'));
const msg = (j) => redact(j?.msg ?? j?.message ?? j?.error_code ?? j?.error ?? '').slice(0, 100);

// Server ("Go") calls: secret key in apikey only. User calls: publishable + user JWT.
async function admin(method, p, body) {
  const r = await fetch(`${API}${p}`, { method, headers: { apikey: KEY, 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined });
  let j = null; try { j = await r.json(); } catch {}
  return { status: r.status, j };
}
async function asUser(method, p, body, token) {
  const h = { apikey: PUB, 'Content-Type': 'application/json' };
  if (token) h.Authorization = `Bearer ${token}`;
  const r = await fetch(`${API}${p}`, { method, headers: h, body: body ? JSON.stringify(body) : undefined });
  let j = null; try { j = await r.json(); } catch {}
  return { status: r.status, j };
}

const EMAIL = (n) => `b-spike-${n}@b-spike.dashuri.invalid`;
// The admin "list users" endpoint fails on dev (pre-existing NULL token
// columns in other users' rows), so ids are kept in a local file instead.
const IDS = path.join(here, `results/${TARGET}_test_user_ids.json`);
const loadIds = () => { try { return JSON.parse(fs.readFileSync(IDS, 'utf8')); } catch { return {}; } };
async function findUser(email) {
  const id = loadIds()[email];
  if (!id) return null;
  const r = await admin('GET', `/auth/v1/admin/users/${id}`);
  return r.status === 200 && r.j?.email === email ? id : null;
}
async function ensureUser(n) {
  const existing = await findUser(EMAIL(n));
  if (existing) return existing;
  const r = await admin('POST', '/auth/v1/admin/users', { email: EMAIL(n), email_confirm: true });
  if (r.status !== 200) throw new Error(`create test user ${r.status} ${msg(r.j)}`);
  fs.mkdirSync(path.dirname(IDS), { recursive: true });
  fs.writeFileSync(IDS, JSON.stringify({ ...loadIds(), [EMAIL(n)]: r.j.id }, null, 1));
  return r.j.id;
}
const goGrant = async (uid) => {
  const r = await admin('POST', '/rest/v1/rpc/b_spike_grant', { p_user: uid });
  if (r.status >= 300) throw new Error(`grant ${r.status} ${msg(r.j)}`);
};
const goRevoke = async (sid) => {
  const r = await admin('POST', '/rest/v1/rpc/b_spike_revoke', { p_session: sid });
  if (r.status >= 300) throw new Error(`revoke ${r.status} ${msg(r.j)}`);
};
let verifies = 0;
async function mint(email) {
  const g = await admin('POST', '/auth/v1/admin/generate_link', { type: 'magiclink', email });
  if (g.status !== 200) return { status: g.status, err: `generate_link: ${msg(g.j)}` };
  const hash = g.j.hashed_token ?? g.j.properties?.hashed_token;
  verifies++;
  const v = await asUser('POST', '/auth/v1/verify', { type: 'magiclink', token_hash: hash });
  if (v.status !== 200) return { status: v.status, err: msg(v.j) };
  return { status: 200, access: v.j.access_token, refresh: v.j.refresh_token };
}

function join(token, topic, timeoutMs = 10000) {
  const ws = new WebSocket(`${API.replace(/^http/, 'ws')}/realtime/v1/websocket?apikey=${PUB}&vsn=1.0.0`);
  const s = { status: 'TIMEOUT', err: '', received: [] };
  let ref = 0;
  const send = (event, payload) => ws.send(JSON.stringify({ topic: `realtime:${topic}`, event, payload, ref: String(++ref) }));
  s.ready = new Promise((resolve) => {
    const t = setTimeout(resolve, timeoutMs);
    ws.onopen = () => send('phx_join', { config: { broadcast: { self: false, ack: false }, presence: { key: '' }, postgres_changes: [], private: true }, access_token: token });
    ws.onmessage = (m) => {
      const f = JSON.parse(String(m.data));
      if (f.event === 'phx_reply' && f.ref === '1') {
        clearTimeout(t);
        s.status = f.payload.status === 'ok' ? 'SUBSCRIBED' : 'CHANNEL_ERROR';
        if (f.payload.status !== 'ok') s.err = JSON.stringify(f.payload.response).slice(0, 90);
        resolve();
      } else if (f.event === 'broadcast') s.received.push(f.payload);
    };
    ws.onclose = () => { clearTimeout(t); resolve(); };
  });
  s.close = () => { try { ws.close(); } catch {} };
  return s;
}
async function publish(topic, marker) {
  const r = await fetch(`${API}/realtime/v1/api/broadcast`, {
    method: 'POST', headers: { apikey: KEY, 'Content-Type': 'application/json' },
    body: JSON.stringify({ messages: [{ topic, event: 'b-spike', payload: { marker }, private: true }] }),
  });
  return r.status;
}
async function channelCase(id, name, token, topic, should) {
  const s = join(token, topic); await s.ready;
  const marker = `${id}:${Date.now()}`;
  const ps = await publish(topic, marker);
  await sleep(2500);
  const d = s.received.some((m) => m.payload?.marker === marker);
  s.close();
  record(id, name, should ? 'joined + delivered' : 'nothing delivered',
    `${s.status}${d ? '+delivered' : '+nothing'} (publish ${ps})${s.err ? ` [${s.err}]` : ''}`, should ? s.status === 'SUBSCRIBED' && d : !d);
}

if (PHASE === 'test') {
  // HB00: secret key works server-side; test users are isolated.
  const U1 = await ensureUser(1), U2 = await ensureUser(2), U3 = await ensureUser(3);
  record('HB00', 'isolated test users ready', '3 users, test domain only', `3 users (${[U1, U2, U3].every(Boolean) ? 'ok' : 'missing'})`, [U1, U2, U3].every(Boolean));

  const n0 = await mint(EMAIL(1));
  record('HB01', 'mint WITHOUT a Go grant (scoped hook on)', '403', `${n0.status} ${n0.err ?? ''}`, n0.status === 403);

  await goGrant(U1);
  const t0 = performance.now(); const m1 = await mint(EMAIL(1)); const ms1 = Math.round(performance.now() - t0);
  if (m1.status !== 200) { record('HB02', 'mint WITH a Go grant', '200', `${m1.status} ${m1.err}`, false); save('test'); process.exit(1); }
  const c = claims(m1.access), h = header(m1.access);
  const jwks = await (await fetch(`${API}/auth/v1/.well-known/jwks.json`)).json();
  const supaKid = (jwks.keys || []).some((k) => k.kid === h.kid);
  record('HB02', 'mint WITH a Go grant: token shape', 'authenticated, sub=U1, Supabase kid, session_id',
    `role=${c.role} aud=${c.aud} sub=${c.sub === U1 ? 'U1' : 'other'} alg=${h.alg} supabaseKid=${supaKid} session_id=${!!c.session_id} amr=${JSON.stringify(c.amr?.map((x) => x.method))} lifetime=${c.exp - c.iat}s ${ms1} ms`,
    c.role === 'authenticated' && c.sub === U1 && supaKid && !!c.session_id);

  const times = [];
  for (let i = 0; i < 8; i++) { await goGrant(U2); const t = performance.now(); const m = await mint(EMAIL(2)); times.push(performance.now() - t); if (m.status !== 200) throw new Error(`latency mint ${m.status}`); }
  times.sort((a, b) => a - b);
  record('HB03', 'mint latency, 8 sequential (this Mac → hosted dev)', 'measured', `median ${Math.round(times[4])} ms, max ${Math.round(times[7])} ms`, true);

  await goGrant(U2); const m2 = await mint(EMAIL(2));
  await goGrant(U3); const m3 = await mint(EMAIL(3));
  await channelCase('HB04', 'own user channel (U1 → user:U1)', m1.access, `user:${U1}`, true);
  await channelCase('HB05', "other test user's channel (U1 → user:U2)", m1.access, `user:${U2}`, false);
  await channelCase('HB06', 'call channel as non-participant (U3 → call:<random id>)', m3.access, `call:${CALL}`, false);

  const up = await asUser('PUT', '/auth/v1/user', { data: { role: 'service_role' } }, m1.access);
  const rf = await asUser('POST', '/auth/v1/token?grant_type=refresh_token', { refresh_token: m1.refresh });
  const rc = rf.status === 200 ? claims(rf.j.access_token) : {};
  record('HB07', 'user sets metadata role=service_role, then refresh', 'refresh 200, role authenticated',
    `update ${up.status}; refresh ${rf.status}; role=${rc.role}`, rf.status === 200 && rc.role === 'authenticated');
  const tok = rf.j?.access_token ?? m1.access;
  await channelCase('HB08', 'refreshed token after escalation attempt → user:U2', tok, `user:${U2}`, false);
  const ad = await asUser('GET', '/auth/v1/admin/users?per_page=1', null, tok);
  record('HB09', 'user token on Auth admin API', '401/403', `${ad.status}`, ad.status === 401 || ad.status === 403);
  const bk = await asUser('GET', '/storage/v1/bucket', null, tok);
  record('HB10', 'user token lists Storage buckets', '0 buckets or denied', `${bk.status} ${Array.isArray(bk.j) ? bk.j.length + ' buckets' : msg(bk.j)}`, !(Array.isArray(bk.j) && bk.j.length > 0));

  const pw = `Bspike-${Math.random().toString(36).slice(2)}A1!`;
  const sp = await asUser('PUT', '/auth/v1/user', { password: pw }, m2.access);
  const pg = await asUser('POST', '/auth/v1/token?grant_type=password', { email: EMAIL(2), password: pw });
  record('HB11', 'self-set password, then password grant (B12 side door)', 'grant refused (403)', `set ${sp.status}; grant ${pg.status} ${msg(pg.j)}`, pg.status >= 400);

  const em = await asUser('PUT', '/auth/v1/user', { email: 'b-spike-other@b-spike.dashuri.invalid' }, m3.access);
  const after = await admin('GET', `/auth/v1/admin/users/${U3}`);
  record('HB12', 'user changes own email', 'email unchanged', `update ${em.status}; email ${after.j?.email === EMAIL(3) ? 'unchanged' : 'CHANGED'}`, after.j?.email === EMAIL(3));

  await goRevoke(c.session_id);
  const rr = await asUser('POST', '/auth/v1/token?grant_type=refresh_token', { refresh_token: rf.j?.refresh_token ?? m1.refresh });
  record('HB13', 'refresh after Go revokes the session', '403', `${rr.status} ${msg(rr.j)}`, rr.status >= 400);
  const g2 = await mint(EMAIL(1));
  record('HB14', 'grant is single-use (mint again, no new grant)', '403', `${g2.status}`, g2.status === 403);
  log(`verify calls used: ${verifies} (hosted burst budget is 30 per IP)`);
  save('test');
}

if (PHASE === 'cleanup') {
  let deleted = 0;
  for (const n of [1, 2, 3]) {
    const id = await findUser(EMAIL(n));
    if (!id) continue;
    const r = await admin('DELETE', `/auth/v1/admin/users/${id}`);
    if (r.status === 200) deleted++; else log(`delete test user ${n}: ${r.status}`);
  }
  const left = (await Promise.all([1, 2, 3].map((n) => findUser(EMAIL(n))))).filter(Boolean).length;
  record('HBC', 'delete isolated test users', '0 left', `deleted ${deleted}, left ${left}`, left === 0);
  save('cleanup');
}

if (PHASE === 'ratelimit') {
  // OPTIONAL, separate approval: may block /verify from this Mac's IP on dev for a few minutes.
  const U2 = await ensureUser(2);
  const codes = {};
  for (let i = 0; i < 35; i++) { await goGrant(U2); const m = await mint(EMAIL(2)); codes[m.status] = (codes[m.status] || 0) + 1; }
  record('HBR', '35 verifies from one IP in ~1 min', 'see 429 after burst', JSON.stringify(codes), true);
  save('ratelimit');
}

if (PHASE === 'hookcheck') {
  // After the founder deletes the hook: a test-domain mint WITHOUT a grant must now succeed.
  await ensureUser(1);
  const m = await mint(EMAIL(1));
  record('HBH', 'hook removed: test-domain mint without grant', '200 (hook no longer consulted)', `${m.status} ${m.err ?? ''}`, m.status === 200);
  save('hookcheck');
}
process.exit(0);
