// Design B spike (LOCAL stack only): Go stays the auth authority; for
// Realtime it asks Supabase Auth (admin API, service key held only by Go)
// for a normal Supabase-issued `authenticated` session. No third-party key
// is trusted, and no user password is set or reset.
//
// Mint = admin generate_link(magiclink, synthetic email) + server-side
// POST /verify(token_hash). Prints claims shapes and statuses, never tokens.
// Run: node b_spike.mjs   (needs `supabase start` here + setup.sql)
import fs from 'node:fs';
import { execSync } from 'node:child_process';

const env = Object.fromEntries(
  execSync('supabase status -o env 2>/dev/null', { cwd: new URL('.', import.meta.url).pathname })
    .toString().trim().split('\n').filter((l) => l.includes('='))
    .map((l) => { const i = l.indexOf('='); return [l.slice(0, i), JSON.parse(l.slice(i + 1))]; }),
);
const API = env.API_URL;
const ANON = env.ANON_KEY;
const SERVICE = env.SERVICE_ROLE_KEY;
const psql = (sql) => execSync('PGPASSWORD=postgres psql -h 127.0.0.1 -p 57322 -U postgres -d postgres -Atq -v ON_ERROR_STOP=1', { input: sql }).toString().trim();

const A = '11111111-1111-4111-8111-111111111111';
const B = '22222222-2222-4222-8222-222222222222';
const C = '33333333-3333-4333-8333-333333333333';
const CALL = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const PHASE = process.env.B_PHASE || 'main';

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const results = [];
const record = (id, name, expected, actual, pass) => {
  results.push({ id, name, expected, actual, pass });
  console.log(`${pass ? 'PASS' : 'FAIL'}  ${id} ${name} — expected ${expected}, got ${actual}`);
};
const claims = (t) => JSON.parse(Buffer.from(t.split('.')[1], 'base64url'));
const header = (t) => JSON.parse(Buffer.from(t.split('.')[0], 'base64url'));

async function http(method, path, body, token = SERVICE, apikey = SERVICE) {
  const r = await fetch(`${API}${path}`, {
    method, headers: { apikey, Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined,
  });
  let j = null; try { j = await r.json(); } catch {}
  return { status: r.status, j };
}

// ---- Go side: the only code that holds the service key ----
const SYNTH = (id) => `${id}@realtime.dashuri.invalid`;
async function ensureEmail(id) {
  const u = await http('GET', `/auth/v1/admin/users/${id}`);
  if (u.status !== 200) throw new Error(`admin get ${u.status}`);
  if (u.j.email) return u.j.email;
  const p = await http('PUT', `/auth/v1/admin/users/${id}`, { email: SYNTH(id), email_confirm: true });
  if (p.status !== 200) throw new Error(`admin set email ${p.status} ${JSON.stringify(p.j).slice(0, 120)}`);
  return p.j.email;
}
async function mint(id) {
  const email = await ensureEmail(id);
  const g = await http('POST', '/auth/v1/admin/generate_link', { type: 'magiclink', email });
  if (g.status !== 200) throw new Error(`generate_link ${g.status} ${JSON.stringify(g.j).slice(0, 160)}`);
  const hash = g.j.hashed_token ?? g.j.properties?.hashed_token;
  const v = await http('POST', '/auth/v1/verify', { type: 'magiclink', token_hash: hash }, ANON, ANON);
  if (v.status !== 200) return { status: v.status, err: JSON.stringify(v.j).slice(0, 160) };
  return { status: 200, access: v.j.access_token, refresh: v.j.refresh_token, expiresIn: v.j.expires_in };
}

// ---- Realtime client (minimal Phoenix v1) ----
function join(token, topic, timeoutMs = 8000) {
  const ws = new WebSocket(`${API.replace(/^http/, 'ws')}/realtime/v1/websocket?apikey=${ANON}&vsn=1.0.0`);
  const s = { status: 'TIMEOUT', err: '', received: [], closed: '' };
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
        if (f.payload.status !== 'ok') s.err = JSON.stringify(f.payload.response).slice(0, 120);
        resolve();
      } else if (f.event === 'broadcast') s.received.push(f.payload);
      else if (f.event === 'system' && f.payload?.status === 'error') s.closed ||= `system:${String(f.payload.message).slice(0, 80)}`;
      else if (f.event === 'phx_close' || f.event === 'phx_error') s.closed ||= f.event;
    };
    ws.onclose = (e) => { s.closed ||= `socket-closed(${e.code})`; clearTimeout(t); resolve(); };
  });
  s.close = () => { try { ws.close(); } catch {} };
  return s;
}
async function publish(topic, marker) {
  const r = await fetch(`${API}/realtime/v1/api/broadcast`, {
    method: 'POST', headers: { 'Content-Type': 'application/json', apikey: SERVICE, Authorization: `Bearer ${SERVICE}` },
    body: JSON.stringify({ messages: [{ topic, event: 'spike', payload: { marker }, private: true }] }),
  });
  return r.status;
}
const got = (s, marker) => s.received.some((m) => m.payload?.marker === marker);
async function channelCase(id, name, token, topic, should) {
  const s = join(token, topic);
  await s.ready;
  const marker = `${id}:${Date.now()}`;
  await publish(topic, marker);
  await sleep(1500);
  const d = got(s, marker);
  s.close();
  record(id, name, should ? 'joined + delivered' : 'nothing delivered', `${s.status}${d ? '+delivered' : '+nothing'}${s.err ? ` [${s.err}]` : ''}`, should ? s.status === 'SUBSCRIBED' && d : !d);
}

if (PHASE === 'main') {
  // B01: existing phone-only user, never had a password.
  const pwBefore = psql(`select coalesce(nullif(encrypted_password,''),'none') = 'none' from auth.users where id='${A}'`);
  const t0 = performance.now();
  const mA = await mint(A);
  const firstMs = Math.round(performance.now() - t0);
  const pwAfter = psql(`select coalesce(nullif(encrypted_password,''),'none') = 'none' from auth.users where id='${A}'`);
  record('B01', 'mint for existing phone-only user, no password touched', '200, password still empty',
    `${mA.status}, emptyBefore=${pwBefore} emptyAfter=${pwAfter} (${firstMs} ms incl. email set)`, mA.status === 200 && pwBefore === 't' && pwAfter === 't');

  const c = claims(mA.access); const h = header(mA.access);
  const signingKids = JSON.parse(fs.readFileSync('keys/signing_keys.json', 'utf8')).map((k) => k.kid);
  record('B02', 'token is Supabase-issued authenticated', 'role=authenticated, sub=A, Supabase kid, session_id',
    `role=${c.role} aud=${c.aud} sub=${c.sub === A ? 'A' : c.sub} alg=${h.alg} supabaseKid=${signingKids.includes(h.kid)} session_id=${!!c.session_id} amr=${JSON.stringify(c.amr?.map((x) => x.method))} exp-iat=${c.exp - c.iat}s`,
    c.role === 'authenticated' && c.sub === A && signingKids.includes(h.kid) && !!c.session_id);

  // B03: latency (email already set).
  const times = [];
  for (let i = 0; i < 10; i++) { const t = performance.now(); const m = await mint(A); if (m.status !== 200) throw new Error('mint failed'); times.push(performance.now() - t); }
  times.sort((x, y) => x - y);
  record('B03', 'mint latency, 10 sequential (local stack)', 'measured', `median ${Math.round(times[5])} ms, max ${Math.round(times[9])} ms`, true);

  // B04–B07: channel restrictions with Supabase-issued tokens.
  const mB = await mint(B); const mC = await mint(C);
  await channelCase('B04', 'own user channel (A → user:A)', mA.access, `user:${A}`, true);
  await channelCase('B05', "other user's channel (A → user:B)", mA.access, `user:${B}`, false);
  await channelCase('B06', 'call channel, participant B', mB.access, `call:${CALL}`, true);
  await channelCase('B07', 'call channel, non-participant C', mC.access, `call:${CALL}`, false);

  // B08: user tries to escalate role via user_metadata / app_metadata.
  const up = await http('PUT', '/auth/v1/user', { data: { role: 'service_role' }, app_metadata: { role: 'service_role' } }, mA.access, ANON);
  const rf = await http('POST', '/auth/v1/token?grant_type=refresh_token', { refresh_token: mA.refresh }, ANON, ANON);
  const rc = rf.status === 200 ? claims(rf.j.access_token) : {};
  record('B08', 'user sets metadata role=service_role then refreshes', 'refreshed role stays authenticated',
    `update ${up.status}; refresh ${rf.status}; role=${rc.role} user_metadata.role=${rc.user_metadata?.role} app_metadata.role=${rc.app_metadata?.role ?? 'unset'}`,
    rf.status === 200 && rc.role === 'authenticated' && rc.app_metadata?.role === undefined);
  await channelCase('B09', 'refreshed token after escalation attempt → user:B', rf.j.access_token, `user:${B}`, false);
  const sr = await http('GET', '/auth/v1/admin/users?per_page=1', null, rf.j.access_token, ANON);
  record('B10', 'user token on Auth admin API', '401/403', `${sr.status}`, sr.status === 401 || sr.status === 403);
  const bk = await http('GET', '/storage/v1/bucket', null, rf.j.access_token, ANON);
  record('B11', 'user token lists Storage buckets', 'no buckets beyond RLS (empty / denied)', `${bk.status} ${Array.isArray(bk.j) ? bk.j.length + ' buckets' : JSON.stringify(bk.j).slice(0, 80)}`, !(Array.isArray(bk.j) && bk.j.length > 0));

  // B12: can the user give themself a Supabase password (side door that bypasses Go)?
  const mD = await mint(C);
  const pw = `Spike-${Math.random().toString(36).slice(2)}A1!`;
  const setpw = await http('PUT', '/auth/v1/user', { password: pw }, mD.access, ANON);
  const pg = await http('POST', '/auth/v1/token?grant_type=password', { email: SYNTH(C), password: pw }, ANON, ANON);
  record('B12', 'user sets own password, then password grant (bypasses Go)', 'FINDING if 200',
    `set ${setpw.status}; password grant ${pg.status}`, true);
  results.at(-1).finding = pg.status === 200;
  psql(`update auth.users set encrypted_password = '' where id='${C}'`); // undo for later runs

  // B13–B16: revocation. Go logout = delete the Supabase session it minted.
  const mR = await mint(A);
  const sid = claims(mR.access).session_id;
  const live = join(mR.access, `user:${A}`); await live.ready;
  psql(`delete from auth.sessions where id='${sid}'`);
  const rr = await http('POST', '/auth/v1/token?grant_type=refresh_token', { refresh_token: mR.refresh }, ANON, ANON);
  record('B13', 'refresh after Go deletes the Supabase session', '4xx', `${rr.status} ${rr.j?.error_code ?? ''}`, rr.status >= 400);
  await channelCase('B14', 'NEW join with revoked session access token (default policy)', mR.access, `user:${A}`, true);
  results.at(-1).note = 'expected: Realtime only checks signature + exp, so the token works until exp';
  const mk = `B15:${Date.now()}`; await publish(`user:${A}`, mk); await sleep(1500);
  record('B15', 'already-subscribed socket after revocation', 'still delivered (until exp)', got(live, mk) ? 'delivered' : 'nothing', true);
  live.close();
  // B16: policy variant — also require the Supabase session row to exist.
  psql(`create or replace function public.spike_session_active() returns boolean language sql stable security definer set search_path = '' as $$
    select coalesce((select not s.revoked from public.spike_sessions s where s.id::text = (auth.jwt() ->> 'sid')), true)
       and ((auth.jwt() ->> 'session_id') is null or exists (select 1 from auth.sessions s where s.id = (auth.jwt() ->> 'session_id')::uuid))
  $$`);
  await channelCase('B16', 'NEW join with revoked session (policy checks auth.sessions)', mR.access, `user:${A}`, false);
  const mOk = await mint(A);
  await channelCase('B17', 'NEW join with live session (policy checks auth.sessions)', mOk.access, `user:${A}`, true);
  // B18: subscribed socket when its session is deleted under the stricter policy.
  const live2 = join(mOk.access, `user:${A}`); await live2.ready;
  psql(`delete from auth.sessions where id='${claims(mOk.access).session_id}'`);
  const mk2 = `B18:${Date.now()}`; await publish(`user:${A}`, mk2); await sleep(1500);
  record('B18', 'subscribed socket after its session is deleted (strict policy)', 'measured', `${got(live2, mk2) ? 'still delivered' : 'stopped'} ${live2.closed}`, true);
  live2.close();

  fs.writeFileSync('results/b_spike_main.json', JSON.stringify({ at: new Date().toISOString(), results }, null, 1));
}

if (PHASE === 'ratelimit') {
  // B19: per-IP verification limit (local token_verifications = 30 / 5 min).
  const codes = {};
  for (let i = 0; i < 40; i++) {
    const m = await mint(B);
    codes[m.status] = (codes[m.status] || 0) + 1;
  }
  record('B19', '40 mints from one IP within a minute', 'measure 429s', JSON.stringify(codes), true);
  fs.writeFileSync('results/b_spike_ratelimit.json', JSON.stringify({ at: new Date().toISOString(), results }, null, 1));
}

if (PHASE === 'hook') {
  // Requires b_hook.sql + [auth.hook.custom_access_token] enabled (local).
  const grant = (id) => psql(`insert into public.spike_rt_grants values ('${id}', now() + interval '30 seconds') on conflict (user_id) do update set expires_at = excluded.expires_at`);
  const n0 = await mint(A);
  record('B20', 'mint WITHOUT a Go grant (hook on)', '403', `${n0.status} ${n0.err ?? ''}`, n0.status === 403);
  grant(A);
  const t = performance.now(); const g1 = await mint(A); const ms = Math.round(performance.now() - t);
  const sid = g1.access ? claims(g1.access).session_id : null;
  const recorded = sid ? psql(`select count(*) from public.spike_rt_sessions where session_id='${sid}'`) : '0';
  record('B21', 'mint WITH a Go grant (hook on)', '200, session recorded', `${g1.status}, recorded=${recorded}, ${ms} ms`, g1.status === 200 && recorded === '1');
  const g2 = await mint(A);
  record('B22', 'grant is single-use (second mint, no new grant)', '403', `${g2.status}`, g2.status === 403);
  await channelCase('B23', 'hook-issued token → own channel', g1.access, `user:${A}`, true);
  await channelCase('B24', "hook-issued token → user:B", g1.access, `user:${B}`, false);
  const md = await http('PUT', '/auth/v1/user', { data: { role: 'service_role' } }, g1.access, ANON);
  const rf = await http('POST', '/auth/v1/token?grant_type=refresh_token', { refresh_token: g1.refresh }, ANON, ANON);
  const rc = rf.status === 200 ? claims(rf.j.access_token) : {};
  record('B25', 'metadata role=service_role, then refresh (Go session live)', 'refresh 200, role authenticated',
    `update ${md.status}; refresh ${rf.status}; role=${rc.role} user_metadata.role=${rc.user_metadata?.role}`, rf.status === 200 && rc.role === 'authenticated');
  const pw = `Spike-${Math.random().toString(36).slice(2)}A1!`;
  const setpw = await http('PUT', '/auth/v1/user', { password: pw }, rf.j.access_token, ANON);
  const pg = await http('POST', '/auth/v1/token?grant_type=password', { email: SYNTH(A), password: pw }, ANON, ANON);
  record('B26', 'self-set password, then password grant (hook on)', 'grant refused 4xx', `set ${setpw.status}; grant ${pg.status} ${pg.j?.msg ?? pg.j?.message ?? ''}`.slice(0, 160), pg.status >= 400);
  psql(`update auth.users set encrypted_password = '' where id='${A}'`);
  const em = await http('PUT', '/auth/v1/user', { email: 'attacker@example.com' }, rf.j.access_token, ANON);
  const emailNow = psql(`select email from auth.users where id='${A}'`);
  record('B27', 'user changes email to their own address', 'not applied without confirming both addresses', `update ${em.status}; email now ${emailNow === SYNTH(A) ? 'unchanged (synthetic)' : 'CHANGED'}`, emailNow === SYNTH(A));
  psql(`update auth.users set email_change = '', email_change_token_new = '', email_change_token_current = '', email_change_confirm_status = 0 where id='${A}'`);
  // Go revokes the device session: flag in Go's table (no Supabase call needed).
  psql(`update public.spike_rt_sessions set revoked = true where session_id='${sid}'`);
  const rr = await http('POST', '/auth/v1/token?grant_type=refresh_token', { refresh_token: rf.j.refresh_token }, ANON, ANON);
  record('B28', 'refresh after Go revokes (hook on)', '4xx', `${rr.status} ${rr.j?.msg ?? rr.j?.message ?? rr.j?.error_code ?? ''}`.slice(0, 120), rr.status >= 400);
  fs.writeFileSync('results/b_spike_hook.json', JSON.stringify({ at: new Date().toISOString(), results }, null, 1));
}
console.log('DONE');
process.exit(0);
