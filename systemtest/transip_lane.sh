# shellcheck shell=bash disable=SC2034 # lifecycle_systemtest.sh reads what is set here
#
# transip_lane.sh - sourced by lifecycle_systemtest.sh (and by its Go tests).
# What the TransIP lane does on top of the managed lifecycle every
# cloud-managed provider runs (run_managed_provider):
#
#   - before the create: remove what an earlier run left behind, in Ankra and
#     at TransIP (transip_sweep), and pick the Kubernetes versions from what
#     TransIP lists (transip_pick_versions);
#   - after the upgrade: disconnect the cluster, find it again in the TransIP
#     account and import it, then check that a plain delete of an imported
#     cluster is refused (transip_import_step);
#   - after the delete: check that the TransIP account holds nothing of the
#     run (transip_assert_nothing_left).
#
# A cluster that was disconnected and not imported yet is known to TransIP
# only, so a run killed there leaves one that no Ankra listing shows. That is
# why the sweep and the last check read the TransIP account through
# `ankra cluster managed discover` and not Ankra's own list.
#
# Two runs with one NAME_PREFIX must not overlap on one TransIP account: each
# sweeps what it takes for the other's leftovers. The workflow's concurrency
# group keeps scheduled runs apart; give a run from a workstation its own
# NAME_PREFIX.
#
# Expects the caller to define ank, ank_out, ank_rc, the output helpers, the
# wait helpers, daytwo and register_cluster (see lifecycle_systemtest.sh).

TAB=$'\t'

# Set by the steps below and read by run_managed_provider.
TRANSIP_CREATE_VERSION=""       # picked by transip_pick_versions
TRANSIP_UPGRADE_VERSION=""      # picked by transip_pick_versions
TRANSIP_PROVIDER_CLUSTER_ID=""  # the run's cluster as TransIP names it
TRANSIP_CLUSTER_NAME=""         # the cluster transip_import_step leaves in
TRANSIP_CLUSTER_ID=""           # Ankra; empty when it leaves none there

# The start of every cluster name this lane gives.
transip_name_prefix() { printf '%s-transip-' "$NAME_PREFIX"; }

# Ankra writes the cluster's name into its description at TransIP, cut to 21
# characters, and discovery shows that as the name. The lane's own prefix is
# cut the same way, so a long NAME_PREFIX still matches.
transip_discovered_prefix() {
  local prefix
  prefix="$(transip_name_prefix)"
  printf '%s' "${prefix:0:21}"
}

# jq: from `cluster managed discover -o json`, one "<TransIP's cluster id>
# <name> <imported|free>" line per cluster, tab separated. A listing that is
# incomplete, or is not a listing, is an error: it cannot say what is absent.
# shellcheck disable=SC2016 # a jq program
TRANSIP_DISCOVER_JQ='
  if (.clusters | type) != "array" or .incomplete == true
    then error("the listing is incomplete")
    else .clusters[] | [.provider_cluster_id, .name, (if .already_imported then "imported" else "free" end)] | @tsv
  end'

# The clusters of the TransIP account. Returns 1 when they could not be read.
transip_account_clusters() {
  local listing
  listing="$(ank_out cluster managed discover --provider transip --credential-id "$TRANSIP_CREDENTIAL_ID" -o json)" || return 1
  printf '%s' "$listing" | jq -r "$TRANSIP_DISCOVER_JQ" 2>/dev/null || return 1
}

# The clusters of the TransIP account that belong to this lane: those that
# carry its name, and the one this run created, which TransIP may show under
# a name of its own. Same lines as transip_account_clusters, same verdict on
# an unreadable account.
transip_account_leftovers() {
  local clusters provider_cluster_id name imported prefix
  clusters="$(transip_account_clusters)" || return 1
  prefix="$(transip_discovered_prefix)"
  while IFS=$'\t' read -r provider_cluster_id name imported; do
    [ -n "$provider_cluster_id" ] || continue
    if [ "${name#"$prefix"}" != "$name" ] || [ "$provider_cluster_id" = "$TRANSIP_PROVIDER_CLUSTER_ID" ]; then
      printf '%s\t%s\t%s\n' "$provider_cluster_id" "$name" "$imported"
    fi
  done <<<"$clusters"
}

# The clusters of the TransIP account that have no name and are not in Ankra,
# one TransIP id per line. Ankra names a cluster once TransIP unlocks it, so a
# create that was cut short can leave one, and nothing tells it from a cluster
# somebody ordered by hand. Same verdict on an unreadable account.
transip_account_unnamed() {
  local clusters
  clusters="$(transip_account_clusters)" || return 1
  printf '%s\n' "$clusters" | awk -F '\t' '$1 != "" && $2 == $1 && $3 == "free" { print $1 }'
}

# The clusters Ankra lists under this lane's name, one "<id> <name>" line
# each, tab separated. Returns 1 when the list could not be read.
transip_ankra_clusters() {
  local listing
  listing="$(ank_out cluster list -o json)" || return 1
  printf '%s' "$listing" | jq -r --arg prefix "$(transip_name_prefix)" \
    '.[] | select(.name | startswith($prefix)) | [.id, .name] | @tsv' 2>/dev/null || return 1
}

# Delete one cluster in Ankra and at TransIP and wait until it left Ankra's
# list. --force because an imported cluster is deleted at TransIP only then.
transip_remove() {
  local id="$1" name="$2"
  ank cluster managed delete "$id" --provider transip --force --yes | tail -2
  wait_for_removed "$name" "$DEPROVISION_TIMEOUT"
}

# Import a cluster of the TransIP account. Prints the CLI's answer and sets
# TRANSIP_IMPORTED_ID to the cluster it made, empty when it made none.
transip_import() {
  local provider_cluster_id="$1" name="$2" out
  TRANSIP_IMPORTED_ID=""
  if out="$(ank_rc cluster managed import --provider transip --credential-id "$TRANSIP_CREDENTIAL_ID" \
    --provider-cluster-id "$provider_cluster_id" --name "$name")"; then
    TRANSIP_IMPORTED_ID="$(printf '%s\n' "$out" | awk -F'Cluster ID:' '/Cluster ID:/{gsub(/[ \t]/,"",$2); print $2; exit}')"
  fi
  printf '%s\n' "$out"
  [ -n "$TRANSIP_IMPORTED_ID" ] || return 1
  register_cluster "$name" "$TRANSIP_IMPORTED_ID" transip
}

# Remove every cluster of this lane, in Ankra first and then at TransIP, where
# a cluster Ankra does not know is imported so that it can be deleted. Nothing
# to remove is not recorded: it is what every run expects.
transip_sweep() {
  local label="$1" ankra_clusters leftovers id name provider_cluster_id imported
  local removed="" stuck="" count=0
  if ! ankra_clusters="$(transip_ankra_clusters)"; then
    unasserted "$label sweep: Ankra's cluster list could not be read, so what is left there is unknown"
    return 1
  fi
  while IFS=$'\t' read -r id name; do
    [ -n "$id" ] || continue
    log "sweep: removing leftover $name ($id)"
    if transip_remove "$id" "$name"; then removed="$removed $name"; else stuck="$stuck $name"; fi
  done <<<"$ankra_clusters"

  if ! leftovers="$(transip_account_leftovers)"; then
    unasserted "$label sweep: the TransIP account could not be read, so what is left there is unknown"
    return 1
  fi
  while IFS=$'\t' read -r provider_cluster_id name imported; do
    [ -n "$provider_cluster_id" ] || continue
    if [ "$imported" = "imported" ]; then
      # Ankra has it and the first half could not remove it, or another
      # organisation has it.
      stuck="$stuck $provider_cluster_id"
      continue
    fi
    count=$((count + 1))
    log "sweep: importing $provider_cluster_id ($name), which only TransIP knows, to delete it"
    name="$(transip_name_prefix)sweep-$RUN_ID-$count"
    if transip_import "$provider_cluster_id" "$name" && transip_remove "$TRANSIP_IMPORTED_ID" "$name"; then
      removed="$removed $provider_cluster_id"
    else
      stuck="$stuck $provider_cluster_id"
    fi
  done <<<"$leftovers"

  if [ -n "$stuck" ]; then
    fail "$label sweep could not remove leftover clusters:$stuck"
    return 1
  fi
  if [ -n "$removed" ]; then pass "$label sweep removed leftover clusters:$removed"; fi
  return 0
}

# jq: from `cluster managed options -o json`, the newest version, then the one
# to upgrade to it from: the newest of an earlier minor, since TransIP upgrades
# one minor at a time, or the next newest when every version is of one minor.
# shellcheck disable=SC2016 # a jq program
TRANSIP_VERSIONS_JQ='
  def numbers: ltrimstr("v") | split(".") | map(tonumber? // 0);
  [.version_options[].version] | unique | sort_by(numbers) | reverse
  | .[0] as $newest
  | $newest, (first(.[] | select((numbers | .[:2]) != ($newest | numbers | .[:2]))) // .[1])
  | select(. != null)'

# Set the version to create on and the one to upgrade to, or only the first
# when TransIP lists one version. Returns 1 when no version could be read.
transip_pick_versions() {
  local options versions
  TRANSIP_CREATE_VERSION=""; TRANSIP_UPGRADE_VERSION=""
  options="$(ank_out cluster managed options --provider transip --credential-id "$TRANSIP_CREDENTIAL_ID" -o json)" || return 1
  versions="$(printf '%s' "$options" | jq -r "$TRANSIP_VERSIONS_JQ" 2>/dev/null)" || return 1
  [ -n "$versions" ] || return 1
  case "$versions" in
    *"$NL"*) TRANSIP_CREATE_VERSION="${versions#*"$NL"}"; TRANSIP_UPGRADE_VERSION="${versions%%"$NL"*}" ;;
    *)       TRANSIP_CREATE_VERSION="$versions" ;;
  esac
}

# Remember which TransIP cluster the run created, so that the steps after it
# find that one whatever TransIP calls it.
transip_remember_cluster() {
  TRANSIP_PROVIDER_CLUSTER_ID="$(ank_out cluster managed status "$1" --provider transip -o json \
    | jq -r '.provider_cluster_id // empty' 2>/dev/null)" || true
  [ -n "$TRANSIP_PROVIDER_CLUSTER_ID" ] || return 1
  log "  the cluster is $TRANSIP_PROVIDER_CLUSTER_ID at TransIP"
}

# Disconnect the cluster, find it in the account, import it under a new name
# and wait for its agent; then ask for a plain delete, which has to be refused.
# Leaves the cluster to delete in TRANSIP_CLUSTER_NAME and TRANSIP_CLUSTER_ID.
transip_import_step() {
  local label="$1" name="$2" id="$3" clusters imported_name out
  TRANSIP_CLUSTER_NAME="$name"; TRANSIP_CLUSTER_ID="$id"
  if [ -z "$TRANSIP_PROVIDER_CLUSTER_ID" ]; then
    unasserted "$label disconnect and import: the platform never named the cluster at TransIP, so it could not be found again"
    return
  fi
  if ! daytwo "disconnect" "$name" managed disconnect "$id" --provider transip --yes \
     || ! wait_for_removed "$name" "$DAYTWO_TIMEOUT"; then
    fail "$label disconnect"
    return
  fi
  TRANSIP_CLUSTER_NAME=""; TRANSIP_CLUSTER_ID=""
  if ! clusters="$(transip_account_clusters)"; then
    unasserted "$label disconnect: the TransIP account could not be read, so whether the cluster still runs there is unknown"
  elif printf '%s\n' "$clusters" | grep -q "^$TRANSIP_PROVIDER_CLUSTER_ID$TAB.*${TAB}free\$"; then
    pass "$label disconnect (still running at TransIP, free to import)"
  else
    fail "$label disconnect: TransIP does not list $TRANSIP_PROVIDER_CLUSTER_ID as free to import"
  fi

  imported_name="$name-imported"
  if ! transip_import "$TRANSIP_PROVIDER_CLUSTER_ID" "$imported_name"; then
    fail "$label import"
    return
  fi
  TRANSIP_CLUSTER_NAME="$imported_name"; TRANSIP_CLUSTER_ID="$TRANSIP_IMPORTED_ID"
  if wait_for_online "$imported_name" "$ONLINE_TIMEOUT" && wait_for_nodes "$imported_name" 1 "$DAYTWO_TIMEOUT"; then
    pass "$label import (online, node Ready)"
  else
    fail "$label import: $imported_name did not come online with its node Ready"
  fi

  wait_idle "$imported_name" "$IDLE_TIMEOUT" || log "  ($imported_name still busy; asking for the plain delete anyway)"
  if out="$(ank_rc cluster managed delete "$TRANSIP_IMPORTED_ID" --provider transip --yes)"; then
    fail "$label delete of an imported cluster without --force was accepted: $(last_line "$out")"
  elif printf '%s' "$out" | grep -q "require explicit force"; then
    pass "$label delete of an imported cluster without --force is refused"
  else
    unasserted "$label delete of an imported cluster without --force: it failed for another reason: $(last_line "$out")"
  fi
}

# The TransIP account holds nothing of this lane once its cluster is deleted.
# TransIP may list a cluster for a while after the delete, so the account is
# read until it is clean or TRANSIP_LEAK_TIMEOUT has passed; what is still
# there then is removed and fails the run. A cluster without a name fails it
# too and is left for a person, since it may not be the lane's.
transip_assert_nothing_left() {
  local label="$1" deadline leftovers unnamed readable=0
  deadline=$(( $(date +%s) + TRANSIP_LEAK_TIMEOUT ))
  while :; do
    if leftovers="$(transip_account_leftovers)" && unnamed="$(transip_account_unnamed)"; then
      readable=1
      if [ -z "$leftovers$unnamed" ]; then
        pass "$label nothing left in the TransIP account"
        return
      fi
      log "  still in the TransIP account: $(printf '%s\n%s' "$leftovers" "$unnamed" | tr "$TAB$NL" ' ,')"
    else
      readable=0
      log "  the TransIP account could not be read"
    fi
    [ "$(date +%s)" -lt "$deadline" ] || break
    sleep "$POLL_INTERVAL"
  done
  if [ "$readable" = 0 ]; then
    unasserted "$label nothing left in the TransIP account: it could not be read"
    return
  fi
  if [ -n "$unnamed" ]; then
    fail "$label the TransIP account has clusters without a name that are not in Ankra: $(printf '%s' "$unnamed" | tr "$NL" ','); a create that was cut short may have left them, so delete them in the TransIP control panel unless somebody ordered them"
  fi
  [ -n "$leftovers" ] || return 0
  fail "$label left in the TransIP account after the delete: $(printf '%s' "$leftovers" | tr "$TAB$NL" ' ,')"
  transip_sweep "$label" || true
}
