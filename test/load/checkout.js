import http from 'k6/http';
import { check } from 'k6';

export const options = {
  scenarios: {
    checkout: { executor: 'constant-vus', vus: 500, duration: '3m' },
  },
  thresholds: {
    'http_req_duration{endpoint:create_payment}': ['p(99)<300'],
    http_req_failed: ['rate<0.001'],
  },
};

export default function () {
  const key = `idem-${__VU}-${__ITER}`;
  const body = JSON.stringify({ order_id: __ENV.ORDER_ID, amount_minor: 49900, currency: 'INR' });
  const r = http.post(`${__ENV.BASE}/v1/payments`, body, {
    headers: {
      'Content-Type': 'application/json',
      'Idempotency-Key': key,
      'Authorization': `Bearer ${__ENV.TOKEN}`,
    },
    tags: { endpoint: 'create_payment' },
  });
  check(r, { 'created': (x) => x.status === 201 });
}