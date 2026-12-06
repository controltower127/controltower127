#!/usr/bin/env sh
# M0 gate. Run from anywhere: the script moves to the repository root.
#
# It is deliberately boring: vet, unit + property tests, then the acceptance
# gate against a real bridge on a read-only copy of the fixtures. Any non-zero
# exit means M0 is not done, and the last line says which check failed.
set -eu

cd "$(dirname "$0")/.."

if ! command -v go >/dev/null 2>&1; then
  echo "GATE m0 FAIL 0/0  (go not found on PATH)" >&2
  exit 1
fi

tmp="$(mktemp -d 2>/dev/null || mktemp -d -t ct127)"
trap 'rm -rf "$tmp"' EXIT INT TERM

echo "== ct127 verify_m0 =="
echo "go      : $(go version)"
echo "os      : $(uname -s 2>/dev/null || echo unknown)/$(uname -m 2>/dev/null || echo unknown)"
echo "module  : $(go list -m)"
echo

echo "-- go vet --"
go vet ./...

echo "-- go test (unit + property) --"
go test ./...

echo "-- go test (property only) --"
go test -run Property ./...

echo "-- build --"
go build -trimpath -o "$tmp/ct127" ./cmd/ct127

echo "-- acceptance gate --"
set +e
"$tmp/ct127" gate m0 --fixtures fixtures | tee "$tmp/gate.log"
status=$?
set -e

# One machine-readable summary line is already printed by the gate; repeat the
# important part at the end so a CI log tail is enough to read the result.
summary="$(grep -E '^GATE m0 (PASS|FAIL)' "$tmp/gate.log" | tail -n 1 || true)"
if [ -z "$summary" ]; then
  summary="GATE m0 FAIL 0/0  (gate produced no summary)"
  status=1
fi
echo
echo "$summary"
exit "$status"
