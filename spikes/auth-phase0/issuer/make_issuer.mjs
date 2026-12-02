// Generates the hosted-dev realtime key pair (private half stays in keys/,
// git-ignored) and writes ONLY public material into issuer/public/.
import { webcrypto as c } from 'node:crypto';
import fs from 'node:fs';
const issuer = 'https://dashuri-dev-auth.web.app';
async function gen(name) {
  const path = `keys/${name}.json`;
  if (fs.existsSync(path)) return JSON.parse(fs.readFileSync(path, 'utf8'));
  const kp = await c.subtle.generateKey({ name: 'ECDSA', namedCurve: 'P-256' }, true, ['sign', 'verify']);
  const jwk = { ...(await c.subtle.exportKey('jwk', kp.privateKey)), alg: 'ES256', use: 'sig', kid: c.randomUUID() };
  fs.writeFileSync(path, JSON.stringify(jwk), { mode: 0o600 });
  return jwk;
}
const trusted = await gen('hosted_dev_realtime');
await gen('hosted_dev_rogue'); // never published: proves unknown keys are rejected
const { kty, crv, alg, use, kid, x, y } = trusted;
const pub = { kty, crv, alg, use, kid, x, y };
fs.mkdirSync('issuer/public/.well-known', { recursive: true });
fs.writeFileSync('issuer/public/jwks.json', JSON.stringify({ keys: [pub] }, null, 1));
fs.writeFileSync('issuer/public/.well-known/openid-configuration', JSON.stringify({
  issuer, jwks_uri: `${issuer}/jwks.json`,
  id_token_signing_alg_values_supported: ['ES256'],
  response_types_supported: ['id_token'], subject_types_supported: ['public'],
}, null, 1));
console.log('kid', kid);
