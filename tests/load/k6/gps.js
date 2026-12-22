import http from 'k6/http';
import { check } from 'k6';
export const options = { scenarios: { gps: { executor: 'constant-arrival-rate', rate: 1000, timeUnit: '1s', duration: '30s', preAllocatedVUs: 100, maxVUs: 2000 } } };
export default function () { const base=__ENV.BASE_URL; const id=__ENV.RIDER_ID; const token=__ENV.TOKEN; const lat=12.9716+(__VU%100)*0.00001; const lng=77.5946+(__ITER%100)*0.00001; const r=http.post(`${base}/api/riders/${id}/location`,JSON.stringify({lat,lng}),{headers:{'Content-Type':'application/json',Authorization:`Bearer ${token}`}});check(r,{'location accepted':x=>x.status>=200&&x.status<300}); }
