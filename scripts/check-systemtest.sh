#!/bin/sh
# Fails when the scheduled lifecycle system test (.github/workflows/systemtest.yml)
# last ended in anything but success, or has not run for too long. The workflow
# tells nobody when that happens; a failed scheduled pipeline run on master does.
#
#   sh scripts/check-systemtest.sh
#
# Only runs GitHub's schedule started count: a dispatch may have picked one
# provider. Re-running a failed scheduled run turns that run green, and this
# with it.
#
# Environment:
#   SYSTEMTEST_WATCH_REPOSITORY       owner/name on GitHub
#   SYSTEMTEST_WATCH_CREDENTIAL_FILE  the delivered GitHub login (JSON with "token")
#   SYSTEMTEST_WATCH_MAXIMUM_DAYS     default 5: the longest gap in the schedule
#                                     is Friday to Monday, and GitHub has started
#                                     a scheduled run more than a day late
#   SYSTEMTEST_WATCH_API_URL          default https://api.github.com

set -eu

fail() {
	printf 'FAILED: %s\n' "$*" >&2
	exit 1
}

repository=${SYSTEMTEST_WATCH_REPOSITORY:-}
credential_file=${SYSTEMTEST_WATCH_CREDENTIAL_FILE:-}
maximum_days=${SYSTEMTEST_WATCH_MAXIMUM_DAYS:-5}
api_url=${SYSTEMTEST_WATCH_API_URL:-https://api.github.com}

if ! printf '%s\n' "$repository" | grep -Eq '^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$'; then
	fail "SYSTEMTEST_WATCH_REPOSITORY must be owner/name, not '$repository'."
fi
if [ -z "$credential_file" ] || [ ! -r "$credential_file" ]; then
	fail "no GitHub login was delivered to this step (SYSTEMTEST_WATCH_CREDENTIAL_FILE '$credential_file')."
fi
token=$(grep -o '"token": *"[^"]*"' "$credential_file" | cut -d'"' -f4 || true)
if [ -z "$token" ]; then
	fail "the GitHub login delivered to this step carries no token."
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/check-systemtest.XXXXXX")
trap 'rm -rf "$work"' EXIT
umask 077
printf 'Authorization: Bearer %s\n' "$token" >"$work/authorization"
unset token
response="$work/response"
: >"$response"

http_status=$(curl --silent --show-error --retry 3 --max-time 60 \
	--header "@$work/authorization" \
	--header "Accept: application/vnd.github+json" \
	--header "X-GitHub-Api-Version: 2022-11-28" \
	--output "$response" \
	--write-out '%{http_code}' \
	"$api_url/repos/$repository/actions/workflows/systemtest.yml/runs?event=schedule&branch=master&status=completed&per_page=1") || http_status=000
if [ "$http_status" != "200" ]; then
	fail "reading the system test's runs answered HTTP $http_status: $(head -c 300 "$response" 2>/dev/null | tr '\n' ' ')"
fi

# The listing's one run as "conclusion created_at html_url", nothing when the
# listing is empty. Perl, because the image has no jq.
# shellcheck disable=SC2016 # the Perl program holds literal $
if ! last_run=$(perl -MJSON::PP -0777 -ne '
	my $run = decode_json($_)->{workflow_runs}[0] or exit 0;
	print join " ", map { $_ // "" } @$run{qw(conclusion created_at html_url)};
' "$response"); then
	fail "the system test's run list is not the JSON GitHub documents: $(head -c 300 "$response" | tr '\n' ' ')"
fi
conclusion=${last_run%% *}
rest=${last_run#* }
created=${rest%% *}
url=${rest#* }
if [ -z "$conclusion" ] || [ -z "$created" ]; then
	fail "GitHub lists no finished scheduled run of the system test on $repository's master."
fi
echo "The last scheduled system test started $created and ended in $conclusion: $url"

if [ "$conclusion" != "success" ]; then
	fail "the scheduled lifecycle system test ended in $conclusion. Its job summary says which provider: $url"
fi
# ISO 8601 times in UTC sort as text. GNU date first, then BSD's.
oldest=$(date -u -d "$maximum_days days ago" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -v "-${maximum_days}d" +%Y-%m-%dT%H:%M:%SZ)
if [ "$(printf '%s\n%s\n' "$oldest" "$created" | sort | head -n 1)" = "$created" ]; then
	fail "no scheduled lifecycle system test has finished since $created, which is more than $maximum_days days ago. GitHub may have stopped scheduling it: https://github.com/$repository/actions/workflows/systemtest.yml"
fi
