import http from 'k6/http';
import { check } from 'k6';
export const options={scenarios:{burst:{executor:'shared-iterations',vus:100,iterations:1000,maxDuration:'60s'}}};
export default function(){const base=__ENV.BASE_URL;const token=__ENV.TOKEN;const restaurant=__ENV.RESTAURANT_ID;const key=`k6-${__VU}-${__ITER}`;const body={restaurant_id:restaurant,total:499.00,dropoff:{lat:12.9761,lng:77.6012},items:[{name:'Load meal',quantity:1,price:499.00}]};const r=http.post(`${base}/api/orders`,JSON.stringify(body),{headers:{'Content-Type':'application/json',Authorization:`Bearer ${token}`,'Idempotency-Key':key}});check(r,{'order response':x=>x.status>=200&&x.status<300});}
