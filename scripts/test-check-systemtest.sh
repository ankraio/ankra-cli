#!/bin/sh
# Tests scripts/check-systemtest.sh against a fake curl, so nothing reaches
# GitHub.
#
#   sh scripts/test-check-systemtest.sh

set -eu

repository=$(cd "$(dirname "$0")/.." && pwd)
script="$repository/scripts/check-systemtest.sh"
temporary_root=${TMPDIR:-/tmp}
sandbox=$(mktemp -d "${temporary_root%/}/check-systemtest-test.XXXXXX")
trap 'rm -rf "$sandbox"' EXIT

mkdir -p "$sandbox/bin"
cat >"$sandbox/bin/curl" <<'FAKE'
#!/bin/sh
# Writes $FAKE_CURL_DIR/body to --output and prints $FAKE_CURL_DIR/status.
printf '%s\n' "$*" >>"$FAKE_CURL_DIR/requests"
output=/dev/null
while [ $# -gt 0 ]; do
	case "$1" in
		--output) output=$2; shift ;;
		--header) case "$2" in @*) cat "${2#@}" >>"$FAKE_CURL_DIR/requests" ;; esac; shift ;;
	esac
	shift
done
[ "$(cat "$FAKE_CURL_DIR/status")" != "unreachable" ] || exit 7
cat "$FAKE_CURL_DIR/body" >"$output"
cat "$FAKE_CURL_DIR/status"
FAKE
chmod +x "$sandbox/bin/curl"
printf '{"username": "x-access-token", "token": "fake-token"}\n' >"$sandbox/login"

days_ago() {
	date -u -d "$1 days ago" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -v "-${1}d" +%Y-%m-%dT%H:%M:%SZ
}

# run_listing CONCLUSION CREATED: the runs listing with one run. The nested
# objects come first and hold the same keys, so a reader that takes the first
# match instead of the run's own field fails.
run_listing() {
	cat <<LISTING
{
  "total_count": 41,
  "workflow_runs": [
    {
      "repository": {
        "html_url": "https://github.test/repository",
        "conclusion": "nested",
        "created_at": "2020-01-01T00:00:00Z"
      },
      "id": 1,
      "name": "Lifecycle system test",
      "event": "schedule",
      "status": "completed",
      "conclusion": "$1",
      "html_url": "https://github.test/run/1",
      "created_at": "$2"
    }
  ]
}
LISTING
}

failures=0
checks=0

# expect NAME WANTED_STATUS WANTED_TEXT [ENVIRONMENT...]: runs the script over
# $sandbox/case and compares its exit status and one piece of its output.
expect() {
	name=$1
	wanted_status=$2
	wanted_text=$3
	shift 3
	checks=$((checks + 1))
	status=0
	env PATH="$sandbox/bin:$PATH" FAKE_CURL_DIR="$sandbox/case" SYSTEMTEST_WATCH_REPOSITORY=ankraio/ankra-cli \
		SYSTEMTEST_WATCH_CREDENTIAL_FILE="$sandbox/login" SYSTEMTEST_WATCH_API_URL=https://api.test "$@" \
		sh "$script" >"$sandbox/out" 2>&1 || status=$?
	if [ "$status" != "$wanted_status" ] || ! grep -F -q -- "$wanted_text" "$sandbox/out"; then
		failures=$((failures + 1))
		printf 'FAIL %s: exit status %s, want %s, and output with: %s\n' "$name" "$status" "$wanted_status" "$wanted_text"
		sed 's/^/    | /' "$sandbox/out"
	fi
}

new_case() {
	rm -rf "$sandbox/case"
	mkdir -p "$sandbox/case"
	printf '%s' "$1" >"$sandbox/case/status"
	cat >"$sandbox/case/body"
}

run_listing success "$(days_ago 1)" | new_case 200
expect "a green run" 0 "ended in success: https://github.test/run/1"
checks=$((checks + 1))
if ! grep -F -q 'Authorization: Bearer fake-token' "$sandbox/case/requests" ||
	! grep -F -q 'systemtest.yml/runs?event=schedule&branch=master&status=completed&per_page=1' "$sandbox/case/requests"; then
	failures=$((failures + 1))
	echo "FAIL the request: not signed in, or not the last finished scheduled run on master"
	sed 's/^/    > /' "$sandbox/case/requests"
fi

run_listing failure "$(days_ago 1)" | new_case 200
expect "a red run" 1 "FAILED: the scheduled lifecycle system test ended in failure. Its job summary says which provider: https://github.test/run/1"

run_listing timed_out "$(days_ago 1)" | new_case 200
expect "a run that timed out" 1 "ended in timed_out"

run_listing success "$(days_ago 4)" | new_case 200
expect "a weekend without a run" 0 "ended in success"

run_listing success "$(days_ago 6)" | new_case 200
expect "a schedule that stopped" 1 "more than 5 days ago"
expect "a longer limit" 0 "ended in success" SYSTEMTEST_WATCH_MAXIMUM_DAYS=7

printf '{\n  "total_count": 0,\n  "workflow_runs": []\n}\n' | new_case 200
expect "no run at all" 1 "lists no finished scheduled run"

printf '<html>maintenance</html>' | new_case 200
expect "an answer that is not JSON" 1 "is not the JSON GitHub documents: <html>maintenance</html>"

printf '{"message": "API rate limit exceeded"}' | new_case 403
expect "a refused read" 1 "HTTP 403: {\"message\": \"API rate limit exceeded\"}"

: | new_case unreachable
expect "GitHub not answering" 1 "answered HTTP 000"

run_listing success "$(days_ago 1)" | new_case 200
expect "no login" 1 "no GitHub login was delivered" SYSTEMTEST_WATCH_CREDENTIAL_FILE=
expect "no repository" 1 "must be owner/name" SYSTEMTEST_WATCH_REPOSITORY=

if [ "$failures" != 0 ]; then
	echo "$failures of $checks checks failed"
	exit 1
fi
echo "scripts/check-systemtest.sh: $checks checks passed"
