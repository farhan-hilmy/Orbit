#!/usr/bin/env bash
# End-to-end smoke test of the Orbit flow against a running instance:
# register → create application → ingest → dedupe → reject → feed → health → analytics.
#
#   ORBIT_URL=http://localhost:8080 ./scripts/smoke-test.sh
set -euo pipefail

URL="${ORBIT_URL:-http://localhost:8080}"
JAR="$(mktemp)"
trap 'rm -f "$JAR"' EXIT
EMAIL="smoke-$(date +%s)-$RANDOM@example.com"
PASS=0; FAIL=0

check() { # name, expected, actual
  if [[ "$2" == "$3" ]]; then echo "  ok    $1"; PASS=$((PASS+1)); else echo "  FAIL  $1 (expected '$2', got '$3')"; FAIL=$((FAIL+1)); fi
}
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print(eval('d'+sys.argv[1]))" "$1" 2>/dev/null || python -c "import sys,json; d=json.load(sys.stdin); print(eval('d'+sys.argv[1]))" "$1"; }
api()  { curl -s -b "$JAR" -c "$JAR" -H 'Content-Type: application/json' "$@"; }
code() { curl -s -o /dev/null -w '%{http_code}' -b "$JAR" -c "$JAR" -H 'Content-Type: application/json' "$@"; }

echo "Orbit smoke test against $URL"

echo "1. account"
check "register" 201 "$(code -X POST "$URL/api/v1/auth/register" -d "{\"name\":\"Smoke\",\"email\":\"$EMAIL\",\"password\":\"correct-horse-battery\"}")"
check "me" "$EMAIL" "$(api "$URL/api/v1/auth/me" | json "['user']['email']")"

echo "2. register application"
CREATE="$(api -X POST "$URL/api/v1/applications" -d '{"name":"Entropy","slug":"entropy","integration_type":"sdk","description":"Chaos experiments"}')"
APP_ID="$(echo "$CREATE" | json "['data']['id']")"
KEY="$(echo "$CREATE" | json "['credential']['key']")"
check "key issued" "orb_" "${KEY:0:4}"
check "key not shown again" "False" "$(api "$URL/api/v1/applications/$APP_ID" | python -c "import sys; print('$KEY' in sys.stdin.read())")"

echo "3. ingest"
EVT='{"id":"evt-001","source":"entropy","event_type":"experiment.completed","schema_version":"1.0","occurred_at":"2026-12-18T10:00:00Z","subject":{"type":"experiment","id":"exp-001"},"outcome":{"status":"failed"},"summary":"Redis outage experiment failed","metadata":{"env":"staging"},"payload":{"steady_state":false},"links":[{"rel":"report","href":"https://entropy.example.com/runs/1","title":"Run 1 report"}],"x_custom":{"kept":true}}'
check "accepted" 202 "$(curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' -d "$EVT" "$URL/api/v1/events")"
check "duplicate" "duplicate" "$(curl -s -H "X-Orbit-Key: $KEY" -H 'Content-Type: application/json' -d "$EVT" "$URL/api/v1/events" | json "['status']")"
check "invalid payload rejected" 422 "$(curl -s -o /dev/null -w '%{http_code}' -H "X-Orbit-Key: $KEY" -H 'Content-Type: application/json' -d '{"id":"bad","occurred_at":"yesterday"}' "$URL/api/v1/events")"
check "wrong source rejected" 422 "$(curl -s -o /dev/null -w '%{http_code}' -H "X-Orbit-Key: $KEY" -H 'Content-Type: application/json' -d '{"source":"github","event_type":"push"}' "$URL/api/v1/events")"
check "bad key rejected" 401 "$(curl -s -o /dev/null -w '%{http_code}' -H "X-Orbit-Key: ${KEY%????}xxxx" -H 'Content-Type: application/json' -d "$EVT" "$URL/api/v1/events")"
check "no key rejected" 401 "$(curl -s -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -d "$EVT" "$URL/api/v1/events")"
BATCH='{"events":[{"id":"b1","event_type":"test_suite.completed","outcome":"passed"},{"id":"b2","event_type":"fault.injected"},{"id":"b3"},{"id":"evt-001","event_type":"experiment.completed"}]}'
BR="$(curl -s -H "X-Orbit-Key: $KEY" -H 'Content-Type: application/json' -d "$BATCH" "$URL/api/v1/events/batch")"
check "batch accepted" 2 "$(echo "$BR" | json "['accepted']")"
check "batch rejected" 1 "$(echo "$BR" | json "['rejected']")"
check "batch duplicates" 1 "$(echo "$BR" | json "['duplicates']")"
check "webhook wrapped" 202 "$(curl -s -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -H 'X-Orbit-Event-Type: deployment.finished' -H 'X-Orbit-Event-Id: wh-1' -d '{"anything":"goes"}' "$URL/api/v1/webhooks?key=$KEY")"

echo "4. activity feed"
FEED="$(api "$URL/api/v1/activities?application=$APP_ID")"
check "feed size" 4 "$(echo "$FEED" | json "['data'].__len__()")"
ACT_ID="$(api "$URL/api/v1/activities?q=redis" | json "['data'][0]['id']")"
DETAIL="$(api "$URL/api/v1/activities/$ACT_ID")"
check "search + detail" "experiment.completed" "$(echo "$DETAIL" | json "['data']['event_type']")"
check "unknown attribute kept" "True" "$(echo "$DETAIL" | json "['data']['envelope']['x_custom']['kept']")"
check "outcome class" "failure" "$(echo "$DETAIL" | json "['data']['outcome']['class']")"
check "occurred vs received" "2026-12-18T10:00:00Z" "$(echo "$DETAIL" | json "['data']['occurred_at']")"
check "failure filter" 1 "$(api "$URL/api/v1/activities?outcome=failure&application=$APP_ID" | json "['data'].__len__()")"

echo "5. reports"
check "report registered from link" "Run 1 report" "$(api "$URL/api/v1/reports" | json "['data'][0]['title']")"

echo "6. integration health"
H="$(api "$URL/api/v1/integrations/$APP_ID/health")"
check "health status (errors + accepted events)" "degraded" "$(echo "$H" | json "['data']['status']")"
check "auth failures counted" 1 "$(echo "$H" | json "['data']['last_24h']['auth_failures']")"
check "invalid payloads counted" 3 "$(echo "$H" | json "['data']['last_24h']['invalid_payloads']")"
LOG="$(api "$URL/api/v1/integrations/$APP_ID/activities")"
check "integration log" "True" "$(echo "$LOG" | python -c "import sys,json; print(any(e['type']=='ingestion.duplicate' for e in json.load(sys.stdin)['data']))")"

echo "7. analytics"
check "overview totals" 4 "$(api "$URL/api/v1/analytics/overview?demo=exclude" | json "['events']['all_time']['events']")"
check "app analytics" "entropy" "$(api "$URL/api/v1/analytics/applications" | json "['data'][0]['slug']")"

echo "8. disconnect"
check "disconnect" 200 "$(code -X POST "$URL/api/v1/applications/$APP_ID/disconnect")"
check "revoked key refused" 401 "$(curl -s -o /dev/null -w '%{http_code}' -H "X-Orbit-Key: $KEY" -H 'Content-Type: application/json' -d '{"event_type":"x.y"}' "$URL/api/v1/events")"
check "isolation: other users see nothing" 401 "$(curl -s -o /dev/null -w '%{http_code}' "$URL/api/v1/applications/$APP_ID")"

echo
echo "$PASS passed, $FAIL failed"
[[ $FAIL -eq 0 ]]
