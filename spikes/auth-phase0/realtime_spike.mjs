// Phase 0 spike: can Supabase Realtime trust Go-issued JWTs?
// Local Supabase stack only (spikes/auth-phase0/supabase, ports 573xx).
// Run: node realtime_spike.mjs   (needs `supabase start` here + setup.sql)
import crypto from 'node:crypto';
import fs from 'node:fs';
import { execSync } from 'node:child_process';

const WebSocket = globalThis.WebSocket;

const env = Object.fromEntries(
  execSync('supabase status -o env 2>/dev/null', { cwd: new URL('.', import.meta.url).pathname })
    .toString().trim().split('\n').filter((l) => l.includes('='))
    .map((l) => { const i = l.indexOf('='); return [l.slice(0, i), JSON.parse(l.slice(i + 1))]; }),
);
const API = env.API_URL;
const ANON = env.ANON_KEY;
const SERVICE = env.SERVICE_ROLE_KEY;

const A = '11111111-1111-4111-8111-111111111111';
const B = '22222222-2222-4222-8222-222222222222';
const C = '33333333-3333-4333-8333-333333333333';
const CALL = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const SID_OK = '5e5e5e5e-0000-4000-8000-000000000001';
const SID_REVOKED = '5e5e5e5e-0000-4000-8000-000000000002';

const key = (f) => { const k = JSON.parse(fs.readFileSync(`keys/${f}.json`)); return Array.isArray(k) ? k[0] : k; };
const b64u = (b) => Buffer.from(b).toString('base64url');
function sign(keyName, claims, { alg = 'ES256' } = {}) {
  const jwk = key(keyName);
  const header = { alg, typ: 'JWT', kid: jwk.kid };
  const now = Math.floor(Date.now() / 1000);
  const body = { iat: now, exp: now + 300, aud: 'authenticated', role: 'authenticated',
    iss: 'https://api.dashuri.test/realtime', ...claims };
  const input = `${b64u(JSON.stringify(header))}.${b64u(JSON.stringify(body))}`;
  if (alg === 'none') return `${input}.`;
  const pk = crypto.createPrivateKey({ key: jwk, format: 'jwk' });
  const sig = crypto.sign('sha256', Buffer.from(input), { key: pk, dsaEncoding: 'ieee-p1363' });
  return `${input}.${b64u(sig)}`;
}

async function publish(topic, event, payload) {
  const r = await fetch(`${API}/realtime/v1/api/broadcast`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', apikey: SERVICE, Authorization: `Bearer ${SERVICE}` },
    body: JSON.stringify({ messages: [{ topic, event, payload, private: true }] }),
  });
  return r.status;
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// Minimal Phoenix (Realtime v1 protocol) client over Node's WebSocket, so
// every frame is visible. Joins a private channel with `token`.
async function join(token, topic, { timeoutMs = 8000 } = {}) {
  const url = `${API.replace(/^http/, 'ws')}/realtime/v1/websocket?apikey=${ANON}&vsn=1.0.0`;
  const ws = new WebSocket(url);
  const received = [];
  const frames = [];
  let ref = 0;
  const state = { value: 'connecting' };
  const send = (event, payload) => ws.send(JSON.stringify({ topic: `realtime:${topic}`, event, payload, ref: String(++ref) }));
  const hb = setInterval(() => {
    if (ws.readyState === 1) ws.send(JSON.stringify({ topic: 'phoenix', event: 'heartbeat', payload: {}, ref: String(++ref) }));
  }, 20000);
  const status = await new Promise((resolve) => {
    const t = setTimeout(() => resolve({ status: 'TIMEOUT' }), timeoutMs);
    ws.onopen = () => send('phx_join', {
      config: { broadcast: { self: false, ack: false }, presence: { key: '' }, postgres_changes: [], private: true },
      access_token: token,
    });
    ws.onmessage = (m) => {
      const f = JSON.parse(String(m.data));
      frames.push(f);
      if (f.event === 'phx_reply' && f.ref === '1') {
        clearTimeout(t);
        if (f.payload.status === 'ok') { state.value = 'joined'; resolve({ status: 'SUBSCRIBED' }); }
        else { state.value = 'errored'; resolve({ status: 'CHANNEL_ERROR', err: JSON.stringify(f.payload.response).slice(0, 140) }); }
      } else if (f.event === 'broadcast') {
        received.push(f.payload);
      } else if (f.event === 'phx_close' || f.event === 'phx_error') {
        state.value = f.event;
      }
    };
    ws.onclose = (e) => { state.value = `socket-closed(${e.code})`; clearTimeout(t); resolve({ status: 'CLOSED' }); };
  });
  return {
    status, received, frames,
    get state() { return state.value; },
    setAuth: (t) => send('access_token', { access_token: t }),
    close: async () => { clearInterval(hb); try { send('phx_leave', {}); ws.close(); } catch {} },
  };
}

const results = [];
function record(id, name, expected, actual, pass, note = '') {
  results.push({ id, name, expected, actual, pass, note });
  console.log(`${pass ? 'PASS' : 'FAIL'}  ${id} ${name} — expected ${expected}, got ${actual}${note ? ` (${note})` : ''}`);
}

async function expectJoin(id, name, token, topic, shouldJoin) {
  const j = await join(token, topic);
  let actual = j.status.status;
  let delivered = false;
  if (actual === 'SUBSCRIBED') {
    const marker = crypto.randomUUID();
    await publish(topic, 'spike', { marker });
    await sleep(1500);
    delivered = j.received.some((m) => m.payload?.marker === marker);
    actual += delivered ? '+delivered' : '+not-delivered';
  }
  await j.close();
  const ok = shouldJoin ? actual === 'SUBSCRIBED+delivered' : !actual.startsWith('SUBSCRIBED') || actual === 'SUBSCRIBED+not-delivered';
  record(id, name, shouldJoin ? 'SUBSCRIBED+delivered' : 'denied / nothing delivered', actual + (j.status.err ? ` [${j.status.err}]` : ''), ok);
}

// ---- Authentication & channel authorisation ----
await expectJoin('R01', 'Go key, own user channel (existing UUID A)', sign('go_realtime', { sub: A }), `user:${A}`, true);
await expectJoin('R02', 'Go key, someone else\'s user channel', sign('go_realtime', { sub: A }), `user:${B}`, false);
await expectJoin('R03', 'Go key, call participant (caller A)', sign('go_realtime', { sub: A }), `call:${CALL}`, true);
await expectJoin('R04', 'Go key, call participant (receiver B)', sign('go_realtime', { sub: B }), `call:${CALL}`, true);
await expectJoin('R05', 'Go key, non-participant C on the call', sign('go_realtime', { sub: C }), `call:${CALL}`, false);
await expectJoin('R06', 'Untrusted (rogue) key', sign('rogue', { sub: A }), `user:${A}`, false);
await expectJoin('R07', 'Go API key (deliberately NOT trusted by Supabase)', sign('go_api', { sub: A }), `user:${A}`, false);
await expectJoin('R08', 'alg=none token', sign('go_realtime', { sub: A }, { alg: 'none' }), `user:${A}`, false);
await expectJoin('R09', 'Expired Go token', sign('go_realtime', { sub: A, iat: Math.floor(Date.now() / 1000) - 600, exp: Math.floor(Date.now() / 1000) - 60 }), `user:${A}`, false);
await expectJoin('R10', 'role=anon claim', sign('go_realtime', { sub: A, role: 'anon' }), `user:${A}`, false);
await expectJoin('R11', 'Supabase-issued style token (backward compatibility)', sign('supabase_own', { sub: A, iss: `${API}/auth/v1` }), `user:${A}`, true);
await expectJoin('R12', 'Tampered payload (sub swapped after signing)', (() => {
  const [h, , s] = sign('go_realtime', { sub: A }).split('.');
  return `${h}.${b64u(JSON.stringify({ sub: B, role: 'authenticated', aud: 'authenticated', exp: Math.floor(Date.now() / 1000) + 300 }))}.${s}`;
})(), `user:${B}`, false);
await expectJoin('R13', 'Go-only user id with no auth.users row', sign('go_realtime', { sub: '44444444-4444-4444-8444-444444444444' }), 'user:44444444-4444-4444-8444-444444444444', true);

// ---- Revocation via a session claim checked in RLS ----
await expectJoin('R14', 'Active session id (sid) in token', sign('go_realtime', { sub: A, sid: SID_OK }), `user:${A}`, true);
await expectJoin('R15', 'Revoked session id (sid) in token', sign('go_realtime', { sub: A, sid: SID_REVOKED }), `user:${A}`, false);

// Revoke while subscribed: does an already-joined channel keep receiving?
{
  const psql = (sql) => execSync(`PGPASSWORD=postgres psql -h 127.0.0.1 -p 57322 -U postgres -d postgres -Atqc "${sql}"`);
  psql(`update public.spike_sessions set revoked=false where id='${SID_OK}'`);
  const j = await join(sign('go_realtime', { sub: A, sid: SID_OK }), `user:${A}`);
  psql(`update public.spike_sessions set revoked=true where id='${SID_OK}'`);
  await sleep(500);
  const marker = crypto.randomUUID();
  await publish(`user:${A}`, 'spike', { marker });
  await sleep(1500);
  const after = j.received.some((m) => m.payload?.marker === marker);
  record('R16', 'Session revoked AFTER join: still delivered on open channel?', 'observe', after ? 'still delivered' : 'stopped', true,
    after ? 'RLS is evaluated at join; bound exposure by token TTL / force rejoin' : 'RLS re-evaluated per message');
  await j.close();
  psql(`update public.spike_sessions set revoked=false where id='${SID_OK}'`);
}

// ---- Expiry while subscribed ----
{
  const now = Math.floor(Date.now() / 1000);
  const j = await join(sign('go_realtime', { sub: A, exp: now + 12 }), `user:${A}`);
  await sleep(17000);
  const marker = crypto.randomUUID();
  await publish(`user:${A}`, 'spike', { marker });
  await sleep(1500);
  const after = j.received.some((m) => m.payload?.marker === marker);
  record('R17', 'Token expires while subscribed', 'no delivery after exp', after ? `still delivered (state ${j.state})` : `stopped (state ${j.state})`, !after,
    j.frames.filter((f) => f.event !== 'phx_reply' || f.ref !== '1').map((f) => `${f.event}:${JSON.stringify(f.payload).slice(0, 90)}`).join(' | ').slice(0, 300));
  await j.close();
}

// ---- Token refresh keeps the channel alive ----
{
  const now = Math.floor(Date.now() / 1000);
  const j = await join(sign('go_realtime', { sub: A, exp: now + 12 }), `user:${A}`);
  await sleep(5000);
  j.setAuth(sign('go_realtime', { sub: A, exp: Math.floor(Date.now() / 1000) + 300 }));
  await sleep(12000);
  const marker = crypto.randomUUID();
  await publish(`user:${A}`, 'spike', { marker });
  await sleep(1500);
  const after = j.received.some((m) => m.payload?.marker === marker);
  record('R18', 'setAuth(new token) before expiry keeps channel alive', 'delivered', after ? 'delivered' : `not delivered (state ${j.state})`, after);
  await j.close();
}

// ---- The trusted Go key must not open the database ----
for (const [id, path, profile] of [
  ['R19', '/rest/v1/accounts?select=id', 'identity'],
  ['R20', '/rest/v1/calls?select=id', 'calls'],
  ['R21', '/rest/v1/spike_sessions?select=id', 'public'],
]) {
  const r = await fetch(`${API}${path}`, {
    headers: { apikey: ANON, Authorization: `Bearer ${sign('go_realtime', { sub: A })}`, 'Accept-Profile': profile },
  });
  const text = await r.text();
  const leaked = r.status === 200 && text.trim() !== '[]';
  record(id, `PostgREST ${profile} with Go realtime token`, 'no rows', `${r.status} ${text.slice(0, 70).replace(/\s+/g, ' ')}`, !leaked);
}

fs.writeFileSync('results/realtime.json', JSON.stringify(results, null, 2));
const failed = results.filter((r) => !r.pass);
console.log(`\n${results.length - failed.length}/${results.length} passed`);
process.exit(failed.length ? 1 : 0);
