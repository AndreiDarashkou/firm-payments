#!/usr/bin/env bash
# Concurrency demo through nginx and the app replicas (`make up` first, then `make demo`).
# Creates fresh firms on every run, so it can be repeated against the same database.
#   1. 20 parallel payments of 200.00 from a payer holding 1000.00 → exactly 5×201, 15×422.
#   2. A pays B and B pays A in parallel (20 each) → all 201, no deadlock.
# Then checks that no money was created or lost, and shows how nginx spread the requests.
set -euo pipefail

BASE_URL="${BASE_URL:-http://localhost:8080}"
COMPOSE=(docker compose -f "$(dirname "$0")/../deploy/docker-compose.yml")
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
started_at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

# Wait up to 15 s for a replica to answer through nginx (right after `make up` they may be starting).
for attempt in $(seq 1 15); do
	curl -fsS -o /dev/null "$BASE_URL/healthz" 2>/dev/null && break
	((attempt < 15)) || { echo "no app reachable at $BASE_URL: run 'make up' first" >&2; exit 1; }
	sleep 1
done

# create_firm NAME BALANCE_CENTS → prints the new firm's uuid (from the Location header).
create_firm() {
	curl -fsS -i "$BASE_URL/firms" -d "{\"name\": \"$1\", \"balance_cents\": $2}" |
		tr -d '\r' | awk -F'/firms/' 'tolower($0) ~ /^location:/ {print $2}'
}

balance() {
	curl -fsS "$BASE_URL/firms/$1" | sed -E 's/.*"balance_cents":([0-9]+).*/\1/'
}

# pay PAYER PAYEE AMOUNT OUTFILE: one payment request; writes the HTTP status to OUTFILE.
pay() {
	curl -sS -o /dev/null -w '%{http_code}\n' "$BASE_URL/payments" -d "{
		\"payer_firm_uuid\": \"$1\",
		\"payments\": [{\"amount\": \"$3\", \"payee_firm_uuid\": \"$2\", \"description\": \"demo\"}]}" >"$4"
}

# statuses PREFIX: count of each HTTP status among the result files.
statuses() { cat "$work"/"$1"-* | sort | uniq -c | sed 's/^ */    /'; }

echo "== 1. One payer, 20 parallel requests"
payer="$(create_firm 'Demo payer' 100000)"   # 1000.00
payee1="$(create_firm 'Demo payee 1' 0)"
payee2="$(create_firm 'Demo payee 2' 0)"
for i in $(seq 1 20); do
	if ((i % 2)); then payee="$payee1"; else payee="$payee2"; fi
	pay "$payer" "$payee" 200.00 "$work/one-payer-$i" &
done
wait
statuses one-payer
echo "    balances: payer $(balance "$payer"), payees $(balance "$payee1") + $(balance "$payee2") (cents)"
echo "    expected: 5 × 201, 15 × 422; payer 0, payees 100000 in total"

echo "== 2. A → B and B → A in parallel, 20 each"
firm_a="$(create_firm 'Demo A' 100000)"
firm_b="$(create_firm 'Demo B' 100000)"
for i in $(seq 1 20); do
	pay "$firm_a" "$firm_b" 30.00 "$work/cross-a-$i" &
	pay "$firm_b" "$firm_a" 10.00 "$work/cross-b-$i" &
done
wait
statuses cross
echo "    balances: A $(balance "$firm_a"), B $(balance "$firm_b") (cents)"
echo "    expected: 40 × 201; A 60000, B 140000"

echo "== Money conserved"
total=$(($(balance "$payer") + $(balance "$payee1") + $(balance "$payee2") + $(balance "$firm_a") + $(balance "$firm_b")))
echo "    sum of demo balances: $total (expected 300000)"
[[ "$total" -eq 300000 ]] || { echo "    MONEY NOT CONSERVED" >&2; exit 1; }

echo "== Requests per app replica (nginx access log)"
"${COMPOSE[@]}" logs --no-log-prefix --since "$started_at" nginx 2>/dev/null |
	grep -o '"upstream":"[0-9.:]*"' | sort | uniq -c | sed 's/^ */    /'
