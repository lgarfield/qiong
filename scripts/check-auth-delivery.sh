#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

api="${QIONG_API_ADDR:-127.0.0.1:8080}"
worker="${QIONG_WORKER_ADDR:-127.0.0.1:8081}"
origin="${QIONG_COMMUNITY_ORIGIN:-http://127.0.0.1:${QIONG_WEB_PORT:-3000}}"

fail() {
  printf '%s\n' "$*" >&2
  exit 1
}

loopback() {
  [[ "$1" =~ ^(127\.0\.0\.1|\[::1\]):[0-9]+$ ]]
}

loopback "$api" && loopback "$worker" || fail 'The delivery check needs loopback API and worker addresses.'
curl --noproxy '*' --silent --fail --max-time 3 "http://$api/healthz" >/dev/null ||
  fail 'The Go API is unreachable. Start make dev and wait for the API and worker before retrying.'
curl --noproxy '*' --silent --fail --max-time 3 "http://$worker/healthz" >/dev/null ||
  fail 'The Go worker is unreachable. Start make dev and wait for the worker before retrying.'

mailpit="$(make --no-print-directory --silent dev-mailpit-ui-address)" ||
  fail 'Could not resolve the Mailpit UI port. Check that the local Compose project is running.'
loopback "$mailpit" || fail 'The delivery check needs a loopback Mailpit UI address.'
curl --noproxy '*' --silent --fail --max-time 3 "http://$mailpit/readyz" >/dev/null ||
  fail 'Mailpit is unreachable. Check the local Compose service and retry.'

recipient="delivery-$(date +%s)-$RANDOM-$RANDOM@example.test"
status="$(curl --noproxy '*' --silent --show-error --max-time 5 --output /dev/null --write-out '%{http_code}' \
  -H "Origin: $origin" -H 'Content-Type: application/json' \
  --data "{\"email\":\"$recipient\",\"returnTo\":\"/\"}" \
  "http://$api/api/v1/auth/email/request")"
[[ "$status" == 202 ]] || fail "Email request returned HTTP $status. Check the API startup log and community origin."
printf 'Requested a local test email for %s. Waiting for Mailpit.\n' "$recipient"

deadline=$((SECONDS + 30))
while (( SECONDS < deadline )); do
  if message="$(curl --noproxy '*' --silent --fail --max-time 3 --get \
    --data-urlencode "query=to:\"$recipient\"" "http://$mailpit/view/latest.txt")"; then
    [[ "$message" == *'/auth/email/confirm#token='* ]] ||
      fail 'Mailpit received the test email without the expected confirmation link.'
    printf 'Mailpit received the test email for %s.\n' "$recipient"
    exit 0
  fi
  sleep 1
done

fail 'The API accepted the request, but Mailpit did not receive it within 30 seconds. Check the worker startup message and email_delivery outcomes in the make dev terminal.'
