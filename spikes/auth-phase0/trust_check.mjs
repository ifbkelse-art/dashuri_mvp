// Checks whether tokens signed with the retired dev test key still work on
// HOSTED DEV Realtime and Storage. Read-only (join + GET bucket list).
import fs from 'node:fs';
const API='https://aesecwotyjtmmrexogiy.supabase.co';
const APIKEY=JSON.parse(fs.readFileSync('../../apps/mobile/config/phone.json','utf8')).DASHURI_SUPABASE_PUBLISHABLE_KEY;
const toks=JSON.parse(fs.readFileSync(process.argv[2],'utf8'));
const A='819f3b87-0651-4f42-ba15-8d4b4946dd2a', B='1650697e-a715-4dce-a84a-9a717ce899a6';
function join(token, topic){return new Promise((res)=>{const ws=new WebSocket(`wss://aesecwotyjtmmrexogiy.supabase.co/realtime/v1/websocket?apikey=${APIKEY}&vsn=1.0.0`);
 const t=setTimeout(()=>{ws.close();res('TIMEOUT')},10000);
 ws.onopen=()=>ws.send(JSON.stringify({topic:`realtime:${topic}`,event:'phx_join',payload:{config:{broadcast:{self:false},presence:{key:''},postgres_changes:[],private:true},access_token:token},ref:'1'}));
 ws.onmessage=(m)=>{const f=JSON.parse(String(m.data));if(f.event==='phx_reply'&&f.ref==='1'){clearTimeout(t);ws.close();res(f.payload.status==='ok'?'SUBSCRIBED':'REJECTED '+JSON.stringify(f.payload.response).slice(0,110))}};});}
for (const [role, topic] of [['authenticated',`user:${A}`],['service_role',`user:${B}`],['postgres',`user:${B}`]]) {
  const rt=await join(toks[role], topic);
  const r=await fetch(`${API}/storage/v1/bucket`,{headers:{apikey:APIKEY,Authorization:`Bearer ${toks[role]}`}});
  const j=await r.json().catch(()=>null);
  console.log(`${new Date().toISOString()} ${role.padEnd(13)} realtime(${topic.slice(0,12)}…): ${rt} | storage: ${r.status} ${Array.isArray(j)?j.length+' buckets':(j?.message||j?.error||'').toString().slice(0,60)}`);
}
process.exit(0);
