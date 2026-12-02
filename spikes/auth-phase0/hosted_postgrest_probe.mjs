// HOSTED DEV, read-only: can a third-party token pick a private schema via
// the Data API? Prints status and row COUNT only (limit 1), never data.
import crypto from 'node:crypto'; import fs from 'node:fs';
const API='https://aesecwotyjtmmrexogiy.supabase.co', ISS='https://dashuri-dev-auth.web.app';
const APIKEY=JSON.parse(fs.readFileSync('../../apps/mobile/config/phone.json','utf8')).DASHURI_SUPABASE_PUBLISHABLE_KEY;
const jwk=JSON.parse(fs.readFileSync('keys/hosted_dev_realtime.json','utf8'));
const b=(x)=>Buffer.from(x).toString('base64url'); const t=Math.floor(Date.now()/1000);
const sign=(role)=>{const i=`${b(JSON.stringify({alg:'ES256',typ:'JWT',kid:jwk.kid}))}.${b(JSON.stringify({iss:ISS,aud:'authenticated',sub:'819f3b87-0651-4f42-ba15-8d4b4946dd2a',role,iat:t,exp:t+120}))}`;
 return `${i}.${b(crypto.sign('sha256',Buffer.from(i),{key:crypto.createPrivateKey({key:jwk,format:'jwk'}),dsaEncoding:'ieee-p1363'}))}`;};
for (const [id,role,schema,table] of [['H24','authenticated','identity','accounts'],['H25','service_role','identity','accounts'],['H26','service_role','public','x'],['H27','authenticated','storage','buckets'],['H28','service_role','storage','buckets']]) {
  const r=await fetch(`${API}/rest/v1/${table}?select=id&limit=1`,{headers:{apikey:APIKEY,Authorization:`Bearer ${sign(role)}`,'Accept-Profile':schema}});
  const j=await r.json().catch(()=>null);
  console.log(id, role, `${schema}.${table}`, r.status, Array.isArray(j)?`${j.length} row(s) returned`:(j?.message||'').slice(0,110));
}
