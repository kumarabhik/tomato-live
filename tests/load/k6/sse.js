import http from 'k6/http';
import { check, sleep } from 'k6';
export const options={scenarios:{sse:{executor:'constant-vus',vus:1000,duration:'30s'}}};
export default function(){const r=http.get(`${__ENV.BASE_URL}/api/orders/${__ENV.ORDER_ID}/track`,{headers:{Authorization:`Bearer ${__ENV.TOKEN}`,Accept:'text/event-stream'},timeout:'35s'});check(r,{'SSE connection':x=>x.status===200&&String(x.headers['Content-Type']||'').includes('text/event-stream')});sleep(1);}
