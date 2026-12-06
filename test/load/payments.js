// Load test of the bulk payment flow through nginx (ADR 0006). Run: make load (after make up).
// Model: open workload at a fixed request rate, like Gatling's constantUsersPerSec.
//   independent — many payers paying random payees (the common case, runs in parallel in the DB)
//   hot         — a few firms paying each other in a ring while also being paid (row contention)
// Pass/fail: the thresholds below, plus the invariants checked in teardown.
// Tunables (env): RATE, HOT_RATE (requests/s), DURATION, P95_MS.
import http from 'k6/http';
import { check, fail } from 'k6';

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
const RATE = Number(__ENV.RATE || 200);
const HOT_RATE = Number(__ENV.HOT_RATE || 50);
const DURATION = __ENV.DURATION || '60s';
const P95_MS = Number(__ENV.P95_MS || 100);

const PAYERS = 50;
const PAYEES = 50;
const HOT_FIRMS = 3;
// Large enough that no payment in the run is denied: every request must be 201.
const START_BALANCE_CENTS = 1_000_000_000; // 10,000,000.00

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } };

export const options = {
  scenarios: {
    independent: {
      executor: 'constant-arrival-rate',
      rate: RATE, timeUnit: '1s', duration: DURATION,
      preAllocatedVUs: 50, maxVUs: 300,
      exec: 'independentPayment',
    },
    hot: {
      executor: 'constant-arrival-rate',
      rate: HOT_RATE, timeUnit: '1s', duration: DURATION,
      preAllocatedVUs: 20, maxVUs: 200,
      exec: 'hotPayment',
    },
  },
  thresholds: {
    'checks': ['rate==1'],                          // every payment 201, invariants hold
    'http_req_failed': ['rate==0'],                  // no 4xx/5xx at all
    'dropped_iterations': ['count==0'],              // the target rate was actually sustained
    'http_req_duration{scenario:independent}': [`p(95)<${P95_MS}`],
    'http_req_duration{scenario:hot}': [`p(95)<${P95_MS * 2}`], // waits on row locks by design
  },
};

function createFirm(name, balanceCents) {
  const res = http.post(`${BASE_URL}/firms`, JSON.stringify({ name, balance_cents: balanceCents }), JSON_HEADERS);
  if (res.status !== 201) fail(`create firm: ${res.status} ${res.body}`);
  return res.json('uuid');
}

function balanceOf(uuid) {
  const res = http.get(`${BASE_URL}/firms/${uuid}`);
  if (res.status !== 200) fail(`get firm ${uuid}: ${res.status} ${res.body}`);
  return res.json('balance_cents');
}

const pick = (list) => list[Math.floor(Math.random() * list.length)];
const randomAmount = () => `${1 + Math.floor(Math.random() * 100)}.${String(Math.floor(Math.random() * 100)).padStart(2, '0')}`;

function postPayments(payer, payments, scenario) {
  const res = http.post(`${BASE_URL}/payments`,
    JSON.stringify({ payer_firm_uuid: payer, payments }),
    { headers: JSON_HEADERS.headers, tags: { name: 'POST /payments' } });
  check(res, { [`${scenario}: 201`]: (r) => r.status === 201 });
}

export function setup() {
  const run = Date.now();
  const firms = (prefix, n, balance) =>
    Array.from({ length: n }, (_, i) => createFirm(`load ${run} ${prefix} ${i}`, balance));
  return {
    payers: firms('payer', PAYERS, START_BALANCE_CENTS),
    payees: firms('payee', PAYEES, 0),
    hot: firms('hot', HOT_FIRMS, START_BALANCE_CENTS),
  };
}

// 1–5 payments from a random payer to random payees; sometimes to a hot firm (it gets paid
// while it pays).
export function independentPayment(data) {
  const count = 1 + Math.floor(Math.random() * 5);
  const payments = Array.from({ length: count }, () => ({
    amount: randomAmount(),
    payee_firm_uuid: Math.random() < 0.1 ? pick(data.hot) : pick(data.payees),
    description: 'load test',
  }));
  postPayments(pick(data.payers), payments, 'independent');
}

// A hot firm pays the next one in the ring and a random payee: maximum contention on few rows.
export function hotPayment(data) {
  const i = Math.floor(Math.random() * HOT_FIRMS);
  postPayments(data.hot[i], [
    { amount: randomAmount(), payee_firm_uuid: data.hot[(i + 1) % HOT_FIRMS], description: 'ring' },
    { amount: randomAmount(), payee_firm_uuid: pick(data.payees), description: 'ring payout' },
  ], 'hot');
}

// Invariants after the run: no money created or lost, no negative balance.
export function teardown(data) {
  const all = [...data.payers, ...data.payees, ...data.hot];
  const balances = all.map(balanceOf);
  const total = balances.reduce((sum, b) => sum + b, 0);
  const expected = (PAYERS + HOT_FIRMS) * START_BALANCE_CENTS;
  const ok = check(null, {
    'invariant: money conserved': () => total === expected,
    'invariant: no negative balance': () => balances.every((b) => b >= 0),
  });
  console.log(`firms: ${all.length}, sum of balances: ${total}, expected: ${expected}`);
  if (!ok) fail('invariants violated');
}
