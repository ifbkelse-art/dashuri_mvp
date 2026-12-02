// R22–R24: what can a token signed with the Supabase-trusted Go key do
// beyond Realtime? (local stack only)
import crypto from 'node:crypto';
import fs from 'node:fs';
import { execSync } from 'node:child_process';
const env = Object.fromEntries(execSync('supabase status -o env 2>/dev/null').toString().trim().split('\n').filter(l=>l.includes('=')).map(l=>{const i=l.indexOf('=');return [l.slice(0,i),JSON.parse(l.slice(i+1))]}));
const b64u = (b) => Buffer.from(b).toString('base64url');
const jwk = JSON.parse(fs.readFileSync('keys/go_realtime.json')); const k = Array.isArray(jwk)?jwk[0]:jwk;
function sign(claims){ const now=Math.floor(Date.now()/1000); const h={alg:'ES256',typ:'JWT',kid:k.kid}; const b={iat:now,exp:now+300,...claims};
  const input=`${b64u(JSON.stringify(h))}.${b64u(JSON.stringify(b))}`; const sig=crypto.sign('sha256',Buffer.from(input),{key:crypto.createPrivateKey({key:k,format:'jwk'}),dsaEncoding:'ieee-p1363'}); return `${input}.${b64u(sig)}`;}
const out=[];
async function probe(id, name, token, url, headers={}) {
  const r = await fetch(env.API_URL+url, {headers:{apikey:env.ANON_KEY, Authorization:`Bearer ${token}`, ...headers}});
  const t = (await r.text()).replace(/\s+/g,' ').slice(0,90);
  out.push({id,name,status:r.status,body:t}); console.log(id, name, '→', r.status, t);
}
await probe('R22','service_role claim via PostgREST (public.spike_sessions)', sign({role:'service_role'}), '/rest/v1/spike_sessions?select=id,revoked');
await probe('R23','service_role claim via Storage (list buckets)', sign({role:'service_role'}), '/storage/v1/bucket');
await probe('R24','authenticated claim via Storage (list buckets)', sign({role:'authenticated', sub:'11111111-1111-4111-8111-111111111111', aud:'authenticated'}), '/storage/v1/bucket');
fs.writeFileSync('results/key_scope.json', JSON.stringify(out,null,2));
