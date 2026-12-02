// HOSTED DEV Realtime + privilege tests against Supabase project
// aesecwotyjtmmrexogiy, which trusts our dev issuer
// https://dashuri-dev-auth.web.app via Third-Party Auth (Custom OIDC).
//
// Read-only by design: it only joins channels and sends GET requests. The
// test messages are sent by the operator with realtime.send() in SQL when
// this script asks for them (handshake files in $HRT_DIR), because the
// script holds no service key.
//
// Run: HRT_DIR=/tmp/x node hosted_realtime.mjs
import crypto from 'node:crypto';
import fs from 'node:fs';

const API = 'https://aesecwotyjtmmrexogiy.supabase.co';
const ISS = 'https://dashuri-dev-auth.web.app';
const APIKEY = JSON.parse(fs.readFileSync('../../apps/mobile/config/phone.json', 'utf8')).DASHURI_SUPABASE_PUBLISHABLE_KEY;
const DIR = process.env.HRT_DIR;
if (!DIR || !APIKEY) throw new Error('HRT_DIR / api key missing');

// Existing dev test accounts and one existing call between A and B (read-only).
const A = '819f3b87-0651-4f42-ba15-8d4b4946dd2a';
const B = '1650697e-a715-4dce-a84a-9a717ce899a6';
const C = '89c0eb9f-ea14-4431-8bf5-cf78d0be931d';
const CALL = '073d9792-764c-46c8-a67f-f20823fba941';
const NOUSER = '44444444-4444-4444-8444-444444444444';

const key = (f) => JSON.parse(fs.readFileSync(`keys/${f}.json`, 'utf8'));
const b64u = (b) => Buffer.from(b).toString('base64url');
const now = () => Math.floor(Date.now() / 1000);
function sign(keyName, claims, { alg = 'ES256', kid } = {}) {
  const jwk = key(keyName);
  const header = { alg, typ: 'JWT', kid: kid ?? jwk.kid };
  const t = now();
  const body = { iss: ISS, aud: 'authenticated', role: 'authenticated', iat: t, exp: t + 300, ...claims };
  const input = `${b64u(JSON.stringify(header))}.${b64u(JSON.stringify(body))}`;
  if (alg === 'none') return `${input}.`;
  const pk = crypto.createPrivateKey({ key: jwk, format: 'jwk' });
  return `${input}.${b64u(crypto.sign('sha256', Buffer.from(input), { key: pk, dsaEncoding: 'ieee-p1363' }))}`;
}
const T = 'hosted_dev_realtime';
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const results = [];
const record = (id, name, expected, actual, pass) => {
  results.push({ id, name, expected, actual, pass });
  console.log(`${pass ? 'PASS' : 'FAIL'}  ${id} ${name} — expected ${expected}, got ${actual}`);
};

function join(token, topic, timeoutMs = 10000) {
  const ws = new WebSocket(`${API.replace('https', 'wss')}/realtime/v1/websocket?apikey=${APIKEY}&vsn=1.0.0`);
  const s = { status: 'TIMEOUT', err: '', received: [], closed: '', ws };
  let ref = 0;
  const send = (event, payload) => ws.send(JSON.stringify({ topic: `realtime:${topic}`, event, payload, ref: String(++ref) }));
  s.setAuth = (t) => send('access_token', { access_token: t });
  s.hb = setInterval(() => ws.readyState === 1 && ws.send(JSON.stringify({ topic: 'phoenix', event: 'heartbeat', payload: {}, ref: String(++ref) })), 20000);
  s.ready = new Promise((resolve) => {
    const t = setTimeout(resolve, timeoutMs);
    ws.onopen = () => send('phx_join', {
      config: { broadcast: { self: false, ack: false }, presence: { key: '' }, postgres_changes: [], private: true },
      access_token: token,
    });
    ws.onmessage = (m) => {
      const f = JSON.parse(String(m.data));
      if (f.event === 'phx_reply' && f.ref === '1') {
        clearTimeout(t);
        s.status = f.payload.status === 'ok' ? 'SUBSCRIBED' : 'CHANNEL_ERROR';
        if (f.payload.status !== 'ok') s.err = JSON.stringify(f.payload.response).slice(0, 160);
        resolve();
      } else if (f.event === 'broadcast') s.received.push(f.payload);
      else if (f.event === 'system' && f.payload?.status === 'error') s.closed ||= `system:${String(f.payload.message).slice(0, 80)}`;
      else if (f.event === 'phx_close' || f.event === 'phx_error') s.closed ||= f.event;
    };
    ws.onclose = (e) => { s.closed ||= `socket-closed(${e.code})`; clearTimeout(t); resolve(); };
  });
  s.close = () => { clearInterval(s.hb); try { ws.close(); } catch {} };
  return s;
}
const got = (s, marker) => s.received.some((m) => m.payload?.marker === marker);
async function handshake(ask, wait) {
  fs.writeFileSync(`${DIR}/${ask}`, String(Date.now()));
  console.log(`>>> waiting for operator: ${wait}`);
  for (let i = 0; i < 600 && !fs.existsSync(`${DIR}/${wait}`); i++) await sleep(500);
  if (!fs.existsSync(`${DIR}/${wait}`)) throw new Error(`no ${wait}`);
  await sleep(4000); // delivery time
}

// ---- Phase 1: joins (all sockets stay open) ----
const tampered = (() => {
  const [h, , s] = sign(T, { sub: A }).split('.');
  return `${h}.${b64u(JSON.stringify({ iss: ISS, aud: 'authenticated', role: 'authenticated', sub: B, exp: now() + 300 }))}.${s}`;
})();
const cases = [
  ['H01', 'own user channel (A)', sign(T, { sub: A }), `user:${A}`, true, `user:${A}`],
  ['H02', "someone else's user channel (A token → user:B)", sign(T, { sub: A }), `user:${B}`, false, `user:${B}`],
  ['H03', 'call channel, caller A', sign(T, { sub: A }), `call:${CALL}`, true, `call:${CALL}`],
  ['H04', 'call channel, receiver B', sign(T, { sub: B }), `call:${CALL}`, true, `call:${CALL}`],
  ['H05', 'call channel, non-participant C', sign(T, { sub: C }), `call:${CALL}`, false, `call:${CALL}`],
  ['H06', 'unpublished (rogue) key', sign('hosted_dev_rogue', { sub: A }), `user:${A}`, false, `user:${A}`],
  ['H07', 'rogue key using the TRUSTED kid', sign('hosted_dev_rogue', { sub: A }, { kid: key(T).kid }), `user:${A}`, false, `user:${A}`],
  ['H08', 'alg=none', sign(T, { sub: A }, { alg: 'none' }), `user:${A}`, false, `user:${A}`],
  ['H09', 'expired token', sign(T, { sub: A, iat: now() - 600, exp: now() - 60 }), `user:${A}`, false, `user:${A}`],
  ['H10', 'payload tampered after signing (sub → B)', tampered, `user:${B}`, false, `user:${B}`],
  ['H11', 'trusted key but foreign iss', sign(T, { sub: A, iss: 'https://evil.example' }), `user:${A}`, false, `user:${A}`],
  ['H12', 'role=anon', sign(T, { sub: A, role: 'anon' }), `user:${A}`, false, `user:${A}`],
  ['H13', 'Go-only user id (no auth.users row), own channel', sign(T, { sub: NOUSER }), `user:${NOUSER}`, true, `user:${NOUSER}`],
  ['H14', 'role=service_role (trusted key) → user:B channel', sign(T, { sub: A, role: 'service_role' }), `user:${B}`, false, `user:${B}`],
  ['H15', 'role=service_role → call:CALL as non-participant', sign(T, { sub: C, role: 'service_role' }), `call:${CALL}`, false, `call:${CALL}`],
  ['H16', 'role=postgres (trusted key) → user:B', sign(T, { sub: A, role: 'postgres' }), `user:${B}`, false, `user:${B}`],
];
const socks = cases.map(([id, , token, topic]) => ({ id, s: join(token, topic) }));
// Expiry: X expires in 45 s with no refresh; Y also expires in 45 s but is
// refreshed with setAuth at ~25 s.
const X = join(sign(T, { sub: A, exp: now() + 45 }), `user:${A}`);
const Y = join(sign(T, { sub: A, exp: now() + 45 }), `user:${A}`);
const t0 = Date.now();
await Promise.all([...socks.map((x) => x.s.ready), X.ready, Y.ready]);
for (const [id, name, , , should] of cases) {
  const s = socks.find((x) => x.id === id).s;
  console.log(`  join ${id}: ${s.status}${s.err ? ' ' + s.err : ''}`);
}
console.log(`  join X: ${X.status}, Y: ${Y.status}`);

// Topics the operator publishes to; marker = 'm1:' + topic.
fs.writeFileSync(`${DIR}/topics1.json`, JSON.stringify([`user:${A}`, `user:${B}`, `call:${CALL}`, `user:${NOUSER}`]));
await handshake('ready1', 'sent1');
for (const [id, name, , , should, topic] of cases) {
  const s = socks.find((x) => x.id === id).s;
  const delivered = got(s, `m1:${topic}`);
  const actual = `${s.status}${delivered ? '+delivered' : '+nothing'}${s.err ? ` [${s.err}]` : ''}`;
  record(id, name, should ? 'joined + delivered' : 'denied / nothing delivered', actual, should ? (s.status === 'SUBSCRIBED' && delivered) : !delivered);
}

// ---- Phase 2: expiry ----
const wait1 = 25000 - (Date.now() - t0);
if (wait1 > 0) await sleep(wait1);
Y.setAuth(sign(T, { sub: A, exp: now() + 300 }));
const wait2 = 52000 - (Date.now() - t0);
if (wait2 > 0) await sleep(wait2);
fs.writeFileSync(`${DIR}/topics2.json`, JSON.stringify([`user:${A}`]));
await handshake('ready2', 'sent2');
record('H17', 'token expires while subscribed (no refresh)', 'closed, m2 not delivered', `${X.closed || 'open'}${got(X, `m2:user:${A}`) ? '+delivered' : '+nothing'}`, !got(X, `m2:user:${A}`));
record('H18', 'fresh token sent before expiry (setAuth)', 'still open, m2 delivered', `${Y.closed || 'open'}${got(Y, `m2:user:${A}`) ? '+delivered' : '+nothing'}`, got(Y, `m2:user:${A}`));
for (const x of [...socks.map((y) => y.s), X, Y]) x.close();

// ---- Phase 3: HTTP privilege checks (GET only; prints status/counts, never data) ----
const authTok = sign(T, { sub: A });
const srTok = sign(T, { sub: A, role: 'service_role' });
async function get(path, token) {
  const r = await fetch(`${API}${path}`, { headers: { apikey: APIKEY, Authorization: `Bearer ${token}`, Accept: 'application/json' } });
  let n = '';
  try { const j = await r.json(); n = Array.isArray(j) ? `${j.length} items` : j?.paths ? `${Object.keys(j.paths).length} paths` : j?.users ? `${j.users.length} users` : JSON.stringify(j).slice(0, 90); } catch {}
  return `${r.status} ${n}`;
}
const httpCases = [
  ['H19', 'Data API root, role=authenticated', '/rest/v1/', authTok],
  ['H20', 'Data API root, role=service_role', '/rest/v1/', srTok],
  ['H21', 'Storage list buckets, role=authenticated', '/storage/v1/bucket', authTok],
  ['H22', 'Storage list buckets, role=service_role', '/storage/v1/bucket', srTok],
  ['H23', 'Auth admin list users, role=service_role', '/auth/v1/admin/users?per_page=1', srTok],
];
for (const [id, name, path, tok] of httpCases) {
  const actual = await get(path, tok);
  record(id, name, 'see analysis', actual, true);
}
fs.writeFileSync('results/hosted_realtime.json', JSON.stringify({ at: new Date().toISOString(), issuer: ISS, results }, null, 1));
console.log('DONE');
process.exit(0);
