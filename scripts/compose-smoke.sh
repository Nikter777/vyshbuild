#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
export VYSHBUILD_PORT="${VYSHBUILD_PORT:-18080}"
export COMPOSE_PROJECT_NAME="vyshbuild-smoke-$$"
base="http://127.0.0.1:$VYSHBUILD_PORT"
scratch=$(mktemp -d)
response="$scratch/response"
headers="$scratch/headers"

cleanup() {
  local status=$?
  if (( status != 0 )); then
    if [[ -f "$response" ]]; then head -c 1500 "$response" >&2; fi
    docker compose logs --no-color >&2 || true
  fi
  docker compose down -v --remove-orphans || true
  rm -rf "$scratch"
}
trap cleanup EXIT

request() {
  local expected=$1
  shift
  local actual
  actual=$(curl --silent --show-error --max-time 20 -D "$headers" -o "$response" -w '%{http_code}' "$@")
  if [[ "$actual" != "$expected" ]]; then
    echo "Expected HTTP $expected, received $actual: $*" >&2
    return 1
  fi
}

submit() {
  local expected=$1 student=$2 filename=$3
  request "$expected" -F "student_id=$student" -F 'assignment_id=hw3' \
    -F "file=@examples/testdata/$filename" "$base/submissions"
}

docker compose config -q
docker compose up --build -d --wait --wait-timeout 60

submit 201 alice passing.go
id=$(jq -er '.submission.id | select(test("^[a-f0-9]{32}$"))' "$response")
jq -e '.status == "passed" and .success and (.checks | length == 2)' "$response" >/dev/null
request 200 "$base/submissions/$id"
jq -e '.student_id == "alice" and .assignment_id == "hw3"' "$response" >/dev/null
request 200 "$base/submissions/$id/artifact"
cmp "$response" examples/testdata/passing.go
request 200 "$base/submissions/$id/report"
jq -e '.submission.student_id == "alice" and .success' "$response" >/dev/null
request 200 "$base/submissions/$id/view"
grep -q 'Проверка пройдена' "$response"
grep -q 'text/html' "$headers"

submit 201 bob failed.go
jq -e '.status == "failed" and (.success | not) and .checks[-1].code == "entrypoint"' "$response" >/dev/null
failed_id=$(jq -er '.submission.id' "$response")
request 200 "$base/submissions/$failed_id/view"
grep -q 'Проверка не пройдена' "$response"
submit 201 carol damaged.zip
jq -e '.status == "failed" and .checks[0].code == "archive"' "$response" >/dev/null
submit 400 carol empty.go
jq -e '.code == "empty_file"' "$response" >/dev/null
request 200 "$base/assignments/hw3/reports?download=1"
jq -e '.summary.total == 3 and .summary.passed == 1 and .summary.failed == 2' "$response" >/dev/null
grep -qi 'content-disposition: attachment; filename=hw3-reports.json' "$headers"
echo 'PASS: submission, artifact, reports, HTML and assignment export'

docker compose stop analyze
submit 503 dave passing.go
jq -e '.code == "service_unavailable" and .service == "analyze"' "$response" >/dev/null
pending_id=$(jq -er '.submission_id | select(test("^[a-f0-9]{32}$"))' "$response")
request 200 "$base/submissions/$pending_id"
jq -e '.student_id == "dave"' "$response" >/dev/null
docker compose up -d --wait --wait-timeout 60 analyze
request 404 "$base/submissions/$pending_id/report"
jq -e '.code == "report_not_found"' "$response" >/dev/null
request 200 -X POST "$base/submissions/$pending_id/analysis"
jq -e --arg id "$pending_id" '.submission.id == $id and .success' "$response" >/dev/null
cp "$response" "$scratch/original"
request 200 -X POST "$base/submissions/$pending_id/analysis"
cmp "$response" "$scratch/original"
echo 'PASS: Analyze outage, retained artifact, retry and report idempotency'

docker compose stop store
submit 503 eric passing.go
jq -e '.code == "service_unavailable" and .service == "store" and (has("submission_id") | not)' "$response" >/dev/null
request 200 "$base/submissions/$id/report"
jq -e '.success' "$response" >/dev/null
docker compose up -d --wait --wait-timeout 60 store
request 200 "$base/submissions/$pending_id/artifact"
cmp "$response" examples/testdata/passing.go
request 200 "$base/assignments/hw3/reports"
jq -e '.summary.total == 4 and .summary.passed == 2 and .summary.failed == 2 and .summary.success_rate == 0.5' "$response" >/dev/null
echo 'PASS: Store outage, independent report reads and persistence across restarts'
