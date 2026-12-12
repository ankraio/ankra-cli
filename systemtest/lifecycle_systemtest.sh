#!/usr/bin/env bash
#
# lifecycle_systemtest.sh
#
# Real, end-to-end system test for Ankra cloud clusters, driven entirely through
# the ankra CLI against a live platform (default: https://platform.ankra.dev).
#
# It exercises BOTH cluster families the platform supports:
#
# A) Ankra-managed clusters (self-managed k3s/kubeadm on provider VMs):
#    hetzner, ovh, upcloud, digitalocean. For each selected provider and each
#    selected Kubernetes distribution (k3s, kubeadm) it provisions a REAL
#    cluster and exercises the full lifecycle, asserting the outcome at every step:
#
#   1. create (with external cloud provider + GitOps -> CCM/CSI/Traefik/cert-manager)
#   2. wait until the cluster is online and nodes are Ready
#   3. confirm the cloud-provider stack addons reach "up"
#   4. scale workers up (1 -> 3) and down (3 -> 1)
#   5. add a node group, then delete it
#   6. upgrade Kubernetes (k3s or kubeadm) to a newer version
#   7. resize the default node group to a bigger instance plan
#   7b. (opt-in, ANKRA_SYSTEMTEST_AUTOSCALING=1) node-group autoscaling end to
#      end: enable min 1 / max 2, the Cluster Autoscaler is Ready and
#      registers every worker, pending pods grow the group to 2, it shrinks
#      back to 1 once they are gone, disable - see "Opt-in: node-group
#      autoscaling" below; the AWS lane runs it too
#   8. deprovision and confirm the cluster record is removed (deleted_at)
#
#    `aws` (self-managed k3s/kubeadm on EC2) is opt-in and runs its own,
#    shorter lane, because the point of the AWS provider is the network it
#    owns: by default Ankra creates the whole network (VPC, subnets, internet
#    gateway, route tables, NAT) and must remove it with the cluster. The lane
#    needs only credentials - no pre-made VPC: it preflights, creates a cluster
#    with 1 control plane + 1 worker in a network Ankra creates (egress
#    bastion_nat by default, the cheapest for CI), waits for online + Ready,
#    checks access-info and the node list, stops and starts the cluster,
#    upgrades Kubernetes to the newest listed version (the create pins the
#    second-newest so there is a step to take), runs the opt-in autoscaling
#    step when ANKRA_SYSTEMTEST_AUTOSCALING=1, then
#    deprovisions - and afterwards asserts with the AWS CLI that nothing tagged
#    ankra.cloud/cluster-id=<id> remains: instances, security groups, key
#    pairs, IAM roles/instance profiles AND the created network itself (VPC,
#    subnets, internet gateway, NAT gateways, route tables, elastic IPs).
#    Setting AWS_VPC_ID (+ AWS_NODE_SUBNET_IDS + AWS_BASTION_SUBNET_ID) switches
#    the lane to adopting that VPC instead, in which case the VPC's route
#    tables (routes + associations), subnets and DHCP options are snapshotted
#    before the run and must diff clean after deprovision. See "AWS lane"
#    below for its variables.
#
# B) Cloud-managed clusters (provider-native managed Kubernetes via
#    `ankra cluster managed`): doks, uks, gke, ovh_mks, aks, eks, transip. For
#    each selected managed provider it provisions a REAL managed cluster and
#    runs the managed lifecycle:
#
#   1. create (initial node pool, optional GitOps)
#   2. wait until the cluster is online and nodes are Ready
#   3. scale the initial node pool up (1 -> 3) and down (3 -> 1)
#   4. add a second node pool, then delete it
#   5. upgrade Kubernetes (only when MANAGED_UPGRADE_K8S_VERSION_<PROVIDER> is
#      set, so the target is explicit)
#   6. delete and confirm the cluster record is removed
#
#    `transip` (opt-in) adds to it (transip_lane.sh): it removes what an
#    earlier run left in Ankra or in the TransIP account before it creates,
#    picks the versions to create on and to upgrade to from what TransIP
#    lists, disconnects the cluster after the upgrade, finds it in the account
#    and imports it, and after the delete checks that the TransIP account
#    holds nothing of the run.
#
# Distributions run as an independent axis for the Ankra-managed family: with
# ANKRA_SYSTEMTEST_DISTRIBUTIONS="k3s kubeadm" every selected provider gets one
# cluster per distribution (e.g. systest-digitalocean-k3s-... and
# systest-digitalocean-kubeadm-...), so a single run matrix-tests both.
# Cloud-managed providers have no distribution axis.
#
# It tolerates the two real-world behaviours observed on UpCloud and the others:
#   - transient provisioning timeouts (slow bastion/server boot) -> reconcile retry;
#     a step the provider refused (a 4xx such as a 422 validation error) is not
#     retried: the wait fails on the first attempt, because this test runs
#     against production and every retry of that step is a production ERROR
#   - the platform serialises writes (HTTP 409 while a reconcile runs) -> wait + retry
#
# On any failure (or Ctrl-C) it attempts to deprovision every cluster it created
# so the test never leaks paid cloud infrastructure.
#
# This is intentionally a thin, faithful wrapper around the same CLI commands an
# operator (or customer) runs by hand -- "as real as possible".
#
# Day-2 operations use the generic, provider-auto-detecting CLI verbs
# (`ankra cluster scale|node-group|upgrade|deprovision`); only `create` is
# provider-specific because the flags differ per provider.
#
# By default the selected providers run CONCURRENTLY (ANKRA_SYSTEMTEST_PARALLEL=1)
# so a full three-provider run finishes in roughly the time of the slowest single
# provider instead of the sum of all three. Each parallel worker uses an isolated
# copy of the ankra CLI config so concurrent `cluster select` calls do not clobber
# each other. Set ANKRA_SYSTEMTEST_PARALLEL=0 to run providers one at a time.
#
# Usage:
#   export ANKRA_SYSTEMTEST_CONFIRM=yes        # required (acknowledges real cost)
#   export SSH_KEY_CREDENTIAL_ID=...           # needed by every Ankra-managed provider lane
#   export HETZNER_CREDENTIAL_ID=...           # one per selected provider; a lane whose
#                                              # settings are missing is SKIPPED, named
#   export GITOPS_REPOSITORY=org/repo          # optional (GitOps commit step)
#   # AWS lane (only when "aws" is in ANKRA_SYSTEMTEST_PROVIDERS):
#   export AWS_CREDENTIAL_ID=...               # an Ankra aws credential (role scope self_managed, or keys)
#   #   or AWS_ROLE_ARN=... AWS_EXTERNAL_ID=... to register one for the run
#   export AWS_ACCESS_KEY_ID=... AWS_SECRET_ACCESS_KEY=...   # the account's keys for the AWS CLI leak check (required)
#   export AWS_REGION=eu-west-1 AWS_BASTION_ALLOWED_IPS=203.0.113.0/24   # allowed IPs default to this host's /32
#   #   optional: AWS_EGRESS_MODE=nat_gateway, AWS_AVAILABILITY_ZONES=a,b,c (3 zones only when asked),
#   #   or AWS_VPC_ID=vpc-... AWS_NODE_SUBNET_IDS=subnet-a,subnet-b AWS_BASTION_SUBNET_ID=subnet-c to adopt a VPC
#   ./systemtest/lifecycle_systemtest.sh                 # default matrix, in parallel
#   ANKRA_SYSTEMTEST_PLAN_ONLY=1 ./systemtest/lifecycle_systemtest.sh  # which lanes would run, and why not
#   ANKRA_SYSTEMTEST_PARALLEL=0 ./systemtest/lifecycle_systemtest.sh   # sequential
#   ANKRA_SYSTEMTEST_PROVIDERS="upcloud" ./systemtest/lifecycle_systemtest.sh
#   # DigitalOcean, both distributions:
#   ANKRA_SYSTEMTEST_PROVIDERS="digitalocean" \
#     ANKRA_SYSTEMTEST_DISTRIBUTIONS="k3s kubeadm" ./systemtest/lifecycle_systemtest.sh
#   # Cloud-managed only (DOKS + UKS):
#   ANKRA_SYSTEMTEST_PROVIDERS="" ANKRA_SYSTEMTEST_MANAGED_PROVIDERS="doks uks" \
#     ./systemtest/lifecycle_systemtest.sh
#   # Hetzner with the opt-in node-group autoscaling step (needs jq):
#   ANKRA_SYSTEMTEST_AUTOSCALING=1 ANKRA_SYSTEMTEST_PROVIDERS=hetzner \
#     ANKRA_SYSTEMTEST_MANAGED_PROVIDERS="" ./systemtest/lifecycle_systemtest.sh
#
# See systemtest/README.md for the full list of configuration variables.

set -u -o pipefail

# ---------------------------------------------------------------------------
# Configuration (override any of these via environment variables)
# ---------------------------------------------------------------------------

# CLI binary: default to the repo-local build, fall back to whatever is on PATH.
_repo_bin="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/bin/ankra"
ANKRA_BIN="${ANKRA_BIN:-$_repo_bin}"
if [ ! -x "$ANKRA_BIN" ]; then
  ANKRA_BIN="ankra"
fi

# Ankra-managed (self-managed VMs) providers. Set to "" to skip the family.
# upcloud and uks are opt-in only: UpCloud is too costly to test on routinely,
# so neither runs unless a caller names it.
ANKRA_SYSTEMTEST_PROVIDERS="${ANKRA_SYSTEMTEST_PROVIDERS-hetzner ovh digitalocean}"

# Cloud-managed (provider-native managed Kubernetes) providers, driven through
# `ankra cluster managed`. Set to "" to skip the family.
ANKRA_SYSTEMTEST_MANAGED_PROVIDERS="${ANKRA_SYSTEMTEST_MANAGED_PROVIDERS-doks gke ovh_mks aks eks}"

# Kubernetes distributions to exercise per Ankra-managed provider. Each
# (provider, distribution) pair becomes its own cluster with the distribution
# in its name, so a single run can matrix-test both k3s and kubeadm side by
# side, e.g.
#   ANKRA_SYSTEMTEST_DISTRIBUTIONS="k3s kubeadm"
# Cloud-managed providers ignore this axis.
ANKRA_SYSTEMTEST_DISTRIBUTIONS="${ANKRA_SYSTEMTEST_DISTRIBUTIONS:-k3s}"

NAME_PREFIX="${NAME_PREFIX:-systest}"
RUN_ID="${RUN_ID:-$(date +%y%m%d%H%M%S)}"

# Async execution: run the selected providers concurrently (1) or one at a time
# (0). Each parallel worker gets an isolated copy of the ankra CLI config so that
# per-worker `cluster select` writes never clobber a sibling worker's selection.
ANKRA_SYSTEMTEST_PARALLEL="${ANKRA_SYSTEMTEST_PARALLEL:-1}"

# Provider lanes. Every selected provider (Ankra-managed or cloud-managed) is a
# lane, and a lane whose configuration is missing - its credential id, the SSH
# key the Ankra-managed family needs, the API token - is SKIPPED with a line
# naming what it lacks, instead of killing the whole run in preflight. A lane
# whose configuration is present but wrong (an unknown provider, a partial AWS
# VPC set) still fails loudly.
#
# ANKRA_SYSTEMTEST_FAIL_IF_ALL_SKIPPED=1 (default) exits 2 when every
# selected lane was skipped: a run that can test nothing is not a pass.
# ANKRA_SYSTEMTEST_PLAN_ONLY=1 stops after the lane plan - no binary, no cost
# gate, nothing provisioned - and, under GitHub Actions, writes the plan to the
# job summary and runnable_lanes/skipped_lanes/requested_lanes step outputs.
# ANKRA_SYSTEMTEST_CONFIG_PREFIX is prepended to every setting a skip line
# names, so CI can name its repository secrets (SYSTEMTEST_HETZNER_CREDENTIAL_ID)
# rather than the environment variable the workflow maps them to.
ANKRA_SYSTEMTEST_FAIL_IF_ALL_SKIPPED="${ANKRA_SYSTEMTEST_FAIL_IF_ALL_SKIPPED:-1}"
ANKRA_SYSTEMTEST_PLAN_ONLY="${ANKRA_SYSTEMTEST_PLAN_ONLY:-0}"
ANKRA_SYSTEMTEST_CONFIG_PREFIX="${ANKRA_SYSTEMTEST_CONFIG_PREFIX:-}"

# Base ankra CLI config (holds the login token + selected org). Parallel workers
# copy this so they share auth but isolate the per-cluster selection.
BASE_CONFIG="${ANKRA_CONFIG_FILE:-$HOME/.ankra.yaml}"

# Credentials (IDs/names already stored in the Ankra org). Override per environment.
SSH_KEY_CREDENTIAL_ID="${SSH_KEY_CREDENTIAL_ID:-}"
HETZNER_CREDENTIAL_ID="${HETZNER_CREDENTIAL_ID:-}"
OVH_CREDENTIAL_ID="${OVH_CREDENTIAL_ID:-}"
UPCLOUD_CREDENTIAL_ID="${UPCLOUD_CREDENTIAL_ID:-}"

# GitOps target for the generated cloud-provider stack (required for stacks).
GITOPS_CREDENTIAL_NAME="${GITOPS_CREDENTIAL_NAME:-}"
GITOPS_REPOSITORY="${GITOPS_REPOSITORY:-}"
GITOPS_BRANCH="${GITOPS_BRANCH:-master}"

# Regions / zones / locations.
# Hetzner's shared-vCPU stock moves by the minute: on 2026-10-14 cpx32 left
# nbg1, then fsn1, then came back to nbg1 within the hour, and a create in a
# location without it is refused (ankra-ews9qk). So the lane picks its
# location at run time: the first of HETZNER_LOCATION_CANDIDATES that offers
# every server type the lane uses right now. Setting HETZNER_LOCATION pins it.
HETZNER_LOCATION="${HETZNER_LOCATION:-}"
HETZNER_LOCATION_CANDIDATES="${HETZNER_LOCATION_CANDIDATES:-fsn1 nbg1 hel1}"
OVH_REGION="${OVH_REGION:-GRA9}"
UPCLOUD_ZONE="${UPCLOUD_ZONE:-de-fra1}"

# Instance plans (create) and the bigger plan used by the resize step. Each
# *_BIGGER_* plan must be larger than its *_WORKER_* plan (the default node
# group's) in CPU or memory - more cores, or over 10% more memory: on
# DigitalOcean and OVH the resize is read from the nodes' capacity, so a
# bigger plan with the same CPU and memory never shows as resized.
HETZNER_CP_TYPE="${HETZNER_CP_TYPE:-cpx32}"
HETZNER_WORKER_TYPE="${HETZNER_WORKER_TYPE:-cpx22}"
HETZNER_BASTION_TYPE="${HETZNER_BASTION_TYPE:-cpx22}"
HETZNER_BIGGER_TYPE="${HETZNER_BIGGER_TYPE:-cpx32}"

OVH_CP_FLAVOR="${OVH_CP_FLAVOR:-b2-15}"
OVH_WORKER_FLAVOR="${OVH_WORKER_FLAVOR:-b2-15}"
OVH_BIGGER_FLAVOR="${OVH_BIGGER_FLAVOR:-b2-30}"
OVH_GATEWAY_FLAVOR="${OVH_GATEWAY_FLAVOR:-b2-7}"

UPCLOUD_CP_PLAN="${UPCLOUD_CP_PLAN:-2xCPU-4GB}"
UPCLOUD_WORKER_PLAN="${UPCLOUD_WORKER_PLAN:-2xCPU-4GB}"
UPCLOUD_BIGGER_PLAN="${UPCLOUD_BIGGER_PLAN:-4xCPU-8GB}"

DIGITALOCEAN_CREDENTIAL_ID="${DIGITALOCEAN_CREDENTIAL_ID:-}"
DIGITALOCEAN_REGION="${DIGITALOCEAN_REGION:-nyc3}"
DIGITALOCEAN_BASTION_SIZE="${DIGITALOCEAN_BASTION_SIZE:-s-1vcpu-1gb}"
DIGITALOCEAN_CP_SIZE="${DIGITALOCEAN_CP_SIZE:-s-2vcpu-4gb}"
DIGITALOCEAN_WORKER_SIZE="${DIGITALOCEAN_WORKER_SIZE:-s-2vcpu-4gb}"
DIGITALOCEAN_BIGGER_SIZE="${DIGITALOCEAN_BIGGER_SIZE:-s-4vcpu-8gb}"

# AWS lane (self-managed EC2). The Ankra credential is either an existing one
# (AWS_CREDENTIAL_ID) or registered for the run from an assumable role
# (AWS_ROLE_ARN + AWS_EXTERNAL_ID, scope AWS_CREDENTIAL_SCOPE) and deleted at
# the end.
#
# The network is Ankra's by default: the lane names no VPC and the platform
# creates one (AWS_NETWORK_IP_RANGE, server default 10.0.0.0/16) in the
# zones AWS_AVAILABILITY_ZONES names - unset, the server picks ONE zone for
# this 1-control-plane cluster; three zones are built only when asked for.
# Egress is AWS_EGRESS_MODE, default bastion_nat (no NAT gateway to pay for
# in CI; set nat_gateway to exercise the gateways, and
# AWS_NAT_GATEWAY_SINGLE_ZONE=1 for one gateway instead of one per zone).
# The run proves the created network is gone after deprovision.
#
# Setting AWS_VPC_ID (with AWS_NODE_SUBNET_IDS and AWS_BASTION_SUBNET_ID)
# switches the lane to adopting that VPC: nothing is created there, egress
# is resolved by preflight unless AWS_EGRESS_MODE pins existing|bastion_nat,
# and the run proves the VPC comes back untouched instead.
#
# AWS_BASTION_ALLOWED_IPS defaults to this host's public IP so the bastion is
# only ever reachable from the runner.
AWS_CREDENTIAL_ID="${AWS_CREDENTIAL_ID:-}"
AWS_ROLE_ARN="${AWS_ROLE_ARN:-}"
AWS_EXTERNAL_ID="${AWS_EXTERNAL_ID:-}"
AWS_CREDENTIAL_SCOPE="${AWS_CREDENTIAL_SCOPE:-self_managed}"
AWS_REGION="${AWS_REGION:-eu-west-1}"
AWS_VPC_ID="${AWS_VPC_ID:-}"
AWS_NODE_SUBNET_IDS="${AWS_NODE_SUBNET_IDS:-}"
AWS_BASTION_SUBNET_ID="${AWS_BASTION_SUBNET_ID:-}"
AWS_NETWORK_IP_RANGE="${AWS_NETWORK_IP_RANGE:-}"
AWS_AVAILABILITY_ZONES="${AWS_AVAILABILITY_ZONES:-}"
AWS_NAT_GATEWAY_SINGLE_ZONE="${AWS_NAT_GATEWAY_SINGLE_ZONE:-0}"
AWS_BASTION_ALLOWED_IPS="${AWS_BASTION_ALLOWED_IPS:-}"
AWS_EGRESS_MODE="${AWS_EGRESS_MODE:-}"
AWS_CP_TYPE="${AWS_CP_TYPE:-t3.medium}"
AWS_WORKER_TYPE="${AWS_WORKER_TYPE:-t3.medium}"
AWS_BASTION_TYPE="${AWS_BASTION_TYPE:-t3.small}"
# Seconds to wait for terminated instances to leave describe-instances and
# for the tag sweep to come back empty after the deprovision reports done.
AWS_LEAK_TIMEOUT="${AWS_LEAK_TIMEOUT:-900}"

# Cloud-managed providers. Credentials default to the matching self-managed
# provider credential where the platform reuses the same credential kind
# (doks -> digitalocean, uks -> upcloud, ovh_mks -> ovh); gke/aks/eks need
# their own cloud credential.
DOKS_CREDENTIAL_ID="${DOKS_CREDENTIAL_ID:-$DIGITALOCEAN_CREDENTIAL_ID}"
UKS_CREDENTIAL_ID="${UKS_CREDENTIAL_ID:-$UPCLOUD_CREDENTIAL_ID}"
OVH_MKS_CREDENTIAL_ID="${OVH_MKS_CREDENTIAL_ID:-$OVH_CREDENTIAL_ID}"
GKE_CREDENTIAL_ID="${GKE_CREDENTIAL_ID:-}"
AKS_CREDENTIAL_ID="${AKS_CREDENTIAL_ID:-}"
EKS_CREDENTIAL_ID="${EKS_CREDENTIAL_ID:-}"
TRANSIP_CREDENTIAL_ID="${TRANSIP_CREDENTIAL_ID:-}"

# Cloud-managed locations (region/zone per provider).
DOKS_LOCATION="${DOKS_LOCATION:-$DIGITALOCEAN_REGION}"
UKS_LOCATION="${UKS_LOCATION:-$UPCLOUD_ZONE}"
OVH_MKS_LOCATION="${OVH_MKS_LOCATION:-$OVH_REGION}"
GKE_LOCATION="${GKE_LOCATION:-europe-west1}"
AKS_LOCATION="${AKS_LOCATION:-westeurope}"
EKS_LOCATION="${EKS_LOCATION:-eu-west-1}"
TRANSIP_LOCATION="${TRANSIP_LOCATION:-rtm0}"

# Cloud-managed initial node pool sizes/plans.
DOKS_NODE_POOL_SIZE="${DOKS_NODE_POOL_SIZE:-s-2vcpu-4gb}"
UKS_NODE_POOL_SIZE="${UKS_NODE_POOL_SIZE:-2xCPU-4GB}"
OVH_MKS_NODE_POOL_SIZE="${OVH_MKS_NODE_POOL_SIZE:-b2-15}"
GKE_NODE_POOL_SIZE="${GKE_NODE_POOL_SIZE:-e2-standard-2}"
AKS_NODE_POOL_SIZE="${AKS_NODE_POOL_SIZE:-Standard_D2s_v3}"
EKS_NODE_POOL_SIZE="${EKS_NODE_POOL_SIZE:-t3.medium}"
TRANSIP_NODE_POOL_SIZE="${TRANSIP_NODE_POOL_SIZE:-node-k4}"

# Optional cloud-managed Kubernetes versions: both the create version and the
# upgrade target are explicit per-provider env vars (e.g.
# MANAGED_CREATE_K8S_VERSION_DOKS=1.31.9-do.3 and
# MANAGED_UPGRADE_K8S_VERSION_DOKS=1.32.5-do.0). When the upgrade target is
# unset the managed upgrade step is skipped (recorded as SKIP, not FAIL). The
# transip lane picks both from TransIP's own list when neither is set.

# Every cluster this test creates is disposable, volumes included. Since
# ankra-cli#383 a deprovision run off a terminal refuses to delete a
# cluster's persistent volumes - or volumes Ankra cannot list - without
# --accept-volume-data-loss (--yes does not imply it, and the platform
# refuses too), so each self-managed deprovision below, the abort cleanup's
# included, passes it; without it the lane waits out its deprovision
# timeouts and leaves the cluster running. `cluster managed delete` has no
# such acknowledgement.
DEPROVISION_CONSENT=(--yes --accept-volume-data-loss)

# Timeouts / polling (seconds).
ONLINE_TIMEOUT="${ONLINE_TIMEOUT:-1500}"     # cluster create -> online
# TransIP can hold an order for more than an hour before it hands the cluster
# over (73 minutes on 2026-12-03); the platform waits up to 85 minutes for it.
TRANSIP_ONLINE_TIMEOUT="${TRANSIP_ONLINE_TIMEOUT:-6600}"
TRANSIP_LEAK_TIMEOUT="${TRANSIP_LEAK_TIMEOUT:-900}"  # account clean after the delete
ADDONS_TIMEOUT="${ADDONS_TIMEOUT:-900}"      # addons -> up
DAYTWO_TIMEOUT="${DAYTWO_TIMEOUT:-900}"      # each day-2 op
DEPROVISION_TIMEOUT="${DEPROVISION_TIMEOUT:-1500}"
DEPROVISION_FORCE_TIMEOUT="${DEPROVISION_FORCE_TIMEOUT:-600}"  # bounded force fallback on stall
POLL_INTERVAL="${POLL_INTERVAL:-15}"
IDLE_TIMEOUT="${IDLE_TIMEOUT:-600}"          # wait for no running ops before a write

# k8s upgrade target. If empty, the highest version from the distribution's
# version listing (`cluster k3s-versions` or `cluster kubeadm-versions`).
K8S_UPGRADE_TARGET="${K8S_UPGRADE_TARGET:-}"

# etcd topology for kubeadm clusters (stacked | external). k3s ignores it.
ETCD_TOPOLOGY="${ETCD_TOPOLOGY:-stacked}"

# Opt-in node-group autoscaling step (every Ankra-managed lane, AWS
# included; cloud-managed lanes have provider-native autoscalers and do not
# run it). 1 runs it just before the deprovision: enable autoscaling min 1 /
# max 2 on AUTOSCALING_NODE_GROUP, wait for the Cluster Autoscaler, assert it
# registers every worker, grow the group with pods that need a second node,
# shrink it again once they are gone, disable. Off by default because it
# adds roughly 25-50 minutes and one extra worker for ~15-25 of them to every
# lane it runs on, so the scheduled cost must not change silently. Needs jq.
ANKRA_SYSTEMTEST_AUTOSCALING="${ANKRA_SYSTEMTEST_AUTOSCALING:-0}"
AUTOSCALING_NODE_GROUP="${AUTOSCALING_NODE_GROUP:-default}"
# Timeouts (seconds), sized from the cluster-autoscaler platform profile
# (ankraio/cluster alembic/platform_profiles/cluster-autoscaler.json):
# max-node-provision-time 15m, scale-down-delay-after-add 10m,
# scale-down-unneeded-time 10m.
#  - CA_READY: enabling installs the autoscaler stack (a Helm release).
#  - IDENTITY_GRACE: how long the autoscaler may still report registered
#    workers as unregistered once every worker is Ready.
#  - SCALE_UP: 15m provision cap + 5m for the autoscaler to see the pending
#    pod and the scheduler to bind it once the node is Ready.
#  - SCALE_DOWN: the node must be unneeded for 10m (and 10m past the
#    scale-up, which has mostly elapsed by then), then drained and its
#    server deleted: ~15m in practice, so 30m bounds it at twice that.
AUTOSCALING_CA_READY_TIMEOUT="${AUTOSCALING_CA_READY_TIMEOUT:-900}"
AUTOSCALING_IDENTITY_GRACE="${AUTOSCALING_IDENTITY_GRACE:-300}"
AUTOSCALING_SCALE_UP_TIMEOUT="${AUTOSCALING_SCALE_UP_TIMEOUT:-1200}"
AUTOSCALING_SCALE_DOWN_TIMEOUT="${AUTOSCALING_SCALE_DOWN_TIMEOUT:-1800}"
# CPU request (millicores) of each of the two load pods. Empty = sized from
# the group's worker: 90% of the CPU it has not already promised to pods.
AUTOSCALING_LOAD_CPU_MILLICORES="${AUTOSCALING_LOAD_CPU_MILLICORES:-}"

# ---------------------------------------------------------------------------
# Internal state
# ---------------------------------------------------------------------------

CREATED_CLUSTERS=()        # "name=id" entries for cleanup (sequential mode)
FAILURES=0
declare -a RESULTS         # human-readable per-step results (sequential mode)

# Shared run artifacts (populated in main). In parallel mode each worker writes
# its results to its own file and appends created clusters to a shared file so
# the EXIT/INT/TERM cleanup can tear down everything even on abort.
WORKDIR=""
CREATED_FILE=""
CREATED_CREDENTIALS_FILE=""
WORKER_PIDS=()

# Lane plan (filled by plan_lanes). Newline-separated strings rather than
# arrays: an empty array under `set -u` is an error on the stock macOS bash.
NL=$'\n'
LANES_REQUESTED=0
LANES_SKIPPED=0
LANES_MISSING=""        # every skipped lane's missing settings, each once
LANE_SKIP_RESULTS=""    # "SKIP  <lane> lane (missing ...)" result lines
LANE_TABLE=""           # markdown rows for the GitHub job summary

# ---------------------------------------------------------------------------
# Output helpers
# ---------------------------------------------------------------------------

log()     { printf '%s [systest] %s\n' "$(date +%H:%M:%S)" "$*"; }
section() { printf '\n========== %s ==========\n' "$*"; }

# Record a result line. A worker (parallel or sequential) sets RESULT_FILE so its
# results survive the subshell; otherwise fall back to the in-memory array.
record() {
  if [ -n "${RESULT_FILE:-}" ]; then
    printf '%s\n' "$1" >> "$RESULT_FILE"
  else
    RESULTS+=("$1")
  fi
}

pass() { log "PASS: $1"; record "PASS  $1"; }
fail() { log "FAIL: $1"; record "FAIL  $1"; FAILURES=$((FAILURES + 1)); }
skip() { log "SKIP: $1"; record "SKIP  $1"; }
# A requested assertion the run could not make. Not a SKIP - a SKIP is a step
# the run was not asked for or cannot run here (a lane without credentials,
# an opt-in step left off), which is fine to pass over - and never a PASS:
# its outcome is unknown. Counted apart in the summary and failing the run,
# so a run that never made an assertion it was asked for cannot read the
# same as one in which it passed (ankra-t5jf5.34.8.3.2).
unasserted() { log "NOT ASSERTED: $1"; record "UNASSERTED  $1"; }

# Remember a created cluster for cleanup. Entries are "name=id=managed_provider"
# where the third field is empty for Ankra-managed (self-managed) clusters and
# the managed provider slug (doks, uks, ...) for cloud-managed clusters, so the
# cleanup trap knows which delete verb to use. Append to the shared file (so
# the main-shell trap sees clusters created inside parallel worker subshells)
# and also keep the in-memory array for sequential runs.
register_cluster() {
  local name="$1" id="$2" managed_provider="${3:-}"
  CREATED_CLUSTERS+=("$name=$id=$managed_provider")
  if [ -n "${CREATED_FILE:-}" ]; then
    printf '%s=%s=%s\n' "$name" "$id" "$managed_provider" >> "$CREATED_FILE"
  fi
}

# Run the CLI, stripping the noisy login/env preamble lines. A parallel worker
# sets ANK_CONFIG to an isolated config copy; the CLI keys both the saved
# credentials and the active-cluster selection off the --config file, so workers
# never clobber each other's `cluster select`.
ank() {
  if [ -n "${ANK_CONFIG:-}" ]; then
    "$ANKRA_BIN" --config "$ANK_CONFIG" "$@" 2>&1 | grep -vE "ANKRA_API_TOKEN env var is set|To use the env var instead|Using login token"
  else
    "$ANKRA_BIN" "$@" 2>&1 | grep -vE "ANKRA_API_TOKEN env var is set|To use the env var instead|Using login token"
  fi
}

# Run the CLI keeping only stdout, with the CLI's own exit status: for the
# -o json reads a step parses. ank() merges stderr into the stream (a hint
# there would corrupt the document) and pipes it through grep, whose status
# - 1 when every line is filtered or there are none - pipefail would report
# in place of the CLI's.
ank_out() {
  if [ -n "${ANK_CONFIG:-}" ]; then
    "$ANKRA_BIN" --config "$ANK_CONFIG" "$@" 2>/dev/null
  else
    "$ANKRA_BIN" "$@" 2>/dev/null
  fi
}

# hetzner_available_types prints the server types Hetzner can provision in a
# location right now, one per line, read from the CLI's server-types table
# (NAME CORES MEMORY GB DISK GB ARCH PRICE AVAILABLE; the last column is yes).
hetzner_available_types() {
  local table
  table="$(ank_out cluster hetzner server-types --credential-id "$HETZNER_CREDENTIAL_ID" \
    --location "$1" --available-only)" || return 1
  printf '%s\n' "$table" | hetzner_types_from_table
}

# hetzner_types_from_table reads a server-types table on stdin and prints the
# names whose AVAILABLE column says yes. It matches the row's shape (a
# type-like name first, "yes" last) rather than skipping a fixed number of
# preamble lines, so a missing banner or an extra header cannot shift it.
hetzner_types_from_table() {
  awk '$1 ~ /^[a-z]+[0-9]+[a-z]*$/ && $NF == "yes" { print $1 }'
}

# pick_hetzner_location prints the first candidate location that offers every
# type the lane uses and succeeds; otherwise it prints why and fails. A
# location whose types could not be read (the CLI failed, or answered no rows)
# is never read as a location that lacks them: the reason names it apart, and
# when no candidate could be read at all it says so (a credential or API
# problem, not Hetzner's stock). It reads each candidate through
# hetzner_available_types, so a test can stub it.
pick_hetzner_location() {
  local location needed available is_complete
  local unread="" lacking=""
  for needed in "$HETZNER_CP_TYPE" "$HETZNER_WORKER_TYPE" "$HETZNER_BASTION_TYPE" "$HETZNER_BIGGER_TYPE"; do
    if [ -z "$needed" ]; then
      echo "configuration error: HETZNER_CP_TYPE, HETZNER_WORKER_TYPE, HETZNER_BASTION_TYPE and HETZNER_BIGGER_TYPE must all be set"
      return 1
    fi
  done
  for location in $HETZNER_LOCATION_CANDIDATES; do
    if ! available="$(hetzner_available_types "$location")" || [ -z "$available" ]; then
      unread="${unread:+$unread }$location"
      continue
    fi
    is_complete=1
    for needed in "$HETZNER_CP_TYPE" "$HETZNER_WORKER_TYPE" "$HETZNER_BASTION_TYPE" "$HETZNER_BIGGER_TYPE"; do
      if ! printf '%s\n' "$available" | grep -qx "$needed"; then
        is_complete=0
        break
      fi
    done
    if [ "$is_complete" = 1 ]; then
      echo "$location"
      return 0
    fi
    lacking="${lacking:+$lacking }$location"
  done
  if [ -z "$lacking" ]; then
    echo "could not list Hetzner server types for any of '$HETZNER_LOCATION_CANDIDATES' (a credential or API problem, not Hetzner's stock)"
  elif [ -n "$unread" ]; then
    echo "no readable Hetzner location offers $HETZNER_CP_TYPE, $HETZNER_WORKER_TYPE, $HETZNER_BASTION_TYPE and $HETZNER_BIGGER_TYPE right now (lacking: $lacking; could not read: $unread)"
  else
    echo "no Hetzner location in '$HETZNER_LOCATION_CANDIDATES' offers $HETZNER_CP_TYPE, $HETZNER_WORKER_TYPE, $HETZNER_BASTION_TYPE and $HETZNER_BIGGER_TYPE right now"
  fi
  return 1
}

# hetzner_resize_stock_gap re-reads a location's stock before the resize step
# (pick_hetzner_location reads it only at create time, and cpx32 left fsn1
# hours into a run on 2026-10-14, ankra-mw9qji). When the stock list was read
# and no longer holds the type it prints why and succeeds: the resize would be
# refused by the provider, which is a stock gap, not a platform failure. A
# stock read that failed or came back empty is not a gap - it returns failure
# so the step runs and a genuine refusal or timeout stays a FAIL.
hetzner_resize_stock_gap() {
  local type="$1" location="$2" available
  if ! available="$(hetzner_available_types "$location")" || [ -z "$available" ]; then
    return 1
  fi
  if printf '%s\n' "$available" | grep -qx "$type"; then
    return 1
  fi
  echo "server type $type not available in $location right now"
}

# create_failure_reason says why a create printed no "Cluster ID:" line. The
# platform refuses a create it cannot run with a 400 whose "detail" names the
# cause (a server type the location no longer offers, a provider account with
# no credits); ank() merges that "Error:" line into the output, and reporting
# it is the difference between a run that says what to fix and one that says
# "could not resolve cluster id" (ankra-ews9qk). The detail is cut at 300
# characters; the full line is in the log above the FAIL.
create_failure_reason() {
  local out="$1" error_line status detail
  error_line="$(printf '%s\n' "$out" | grep -m1 -E '^Error: ' || true)"
  if [ -z "$error_line" ]; then
    echo "the create printed neither a Cluster ID nor an error"
    return
  fi
  status="$(printf '%s' "$error_line" | grep -oE 'status [0-9]{3}' | head -1 || true)"
  detail="$(printf '%s' "$error_line" | sed -nE 's/.*"detail":"(([^"\\]|\\.)*)".*/\1/p' | head -1)"
  if [ -n "$detail" ]; then
    echo "refused by the platform${status:+, $status}: ${detail:0:300}"
  else
    error_line="${error_line#Error: }"
    echo "${error_line:0:300}"
  fi
}

# Like ank() - stderr merged, login preamble filtered - but returning the
# CLI's own exit status, so a refused write is a failure the caller sees.
ank_rc() {
  local out rc
  if [ -n "${ANK_CONFIG:-}" ]; then
    out="$("$ANKRA_BIN" --config "$ANK_CONFIG" "$@" 2>&1)"; rc=$?
  else
    out="$("$ANKRA_BIN" "$@" 2>&1)"; rc=$?
  fi
  printf '%s\n' "$out" | grep -vE "ANKRA_API_TOKEN env var is set|To use the env var instead|Using login token" || true
  return "$rc"
}

die() {
  log "FATAL: $*"
  exit 2
}

# ---------------------------------------------------------------------------
# Cleanup: deprovision anything we created, on any exit.
# ---------------------------------------------------------------------------

cleanup() {
  # On a signalled abort, stop the parallel workers before we tear down so they
  # do not keep issuing writes against clusters we are deleting.
  local pid
  for pid in "${WORKER_PIDS[@]:-}"; do
    [ -z "$pid" ] && continue
    kill "$pid" >/dev/null 2>&1 || true
  done

  # Cleanup runs in the main shell with the default config (auth intact); the
  # deprovision/delete call takes the id explicitly so no selection is required.
  local entry name id rest managed_provider
  local -a entries=()
  if [ -n "${CREATED_FILE:-}" ] && [ -f "$CREATED_FILE" ]; then
    while IFS= read -r entry; do entries+=("$entry"); done < "$CREATED_FILE"
  else
    entries=("${CREATED_CLUSTERS[@]:-}")
  fi
  for entry in "${entries[@]:-}"; do
    [ -z "$entry" ] && continue
    name="${entry%%=*}"
    rest="${entry#*=}"
    id="${rest%%=*}"
    managed_provider=""
    case "$rest" in *=*) managed_provider="${rest#*=}";; esac
    if ank cluster list | grep -q "$name"; then
      log "cleanup: deprovisioning leftover cluster $name ($id)"
      # Best-effort: try a graceful teardown, then force so we never leak
      # paid infrastructure on an aborted run.
      if [ -n "$managed_provider" ]; then
        ank cluster managed delete "$id" --provider "$managed_provider" --yes >/dev/null 2>&1 || true
        ank cluster managed delete "$id" --provider "$managed_provider" --force --yes >/dev/null 2>&1 || true
      else
        ank cluster deprovision "$id" "${DEPROVISION_CONSENT[@]}" >/dev/null 2>&1 || true
        ank cluster deprovision "$id" --force "${DEPROVISION_CONSENT[@]}" >/dev/null 2>&1 || true
      fi
    fi
  done
  # Credentials the run registered (the AWS role credential) go last: a
  # deprovision still needs the credential the cluster was built with.
  local credential_id
  if [ -n "${CREATED_CREDENTIALS_FILE:-}" ] && [ -f "$CREATED_CREDENTIALS_FILE" ]; then
    while IFS= read -r credential_id; do
      [ -z "$credential_id" ] && continue
      log "cleanup: deleting run-registered credential $credential_id"
      ank credentials delete "$credential_id" --yes >/dev/null 2>&1 || true
    done < "$CREATED_CREDENTIALS_FILE"
  fi
}
trap cleanup EXIT INT TERM

# ---------------------------------------------------------------------------
# Query helpers
# ---------------------------------------------------------------------------

select_cluster() { ank cluster select "$1" >/dev/null 2>&1 || true; }

# Echo the named column (header text, spaces stripped) for a cluster row, or
# empty if not present. The column index is resolved from the table header so
# added/reordered columns in `ankra cluster list` don't silently break us.
# ANSI colour escapes are stripped too: the CLI paints e.g. online green when
# it detects a tty, which the kubernetes attach runner provides.
cluster_list_field() {
  ank cluster list | awk -F'│' -v n="$1" -v h="$2" '
    function clean(s) { gsub(/\033\[[0-9;]*[a-zA-Z]/, "", s); gsub(/ /, "", s); return s }
    col == 0 {
      for (i = 1; i <= NF; i++) if (toupper(clean($i)) == h) { col = i; break }
      next
    }
    clean($2) == n { print clean($col); exit }'
}

cluster_state()   { cluster_list_field "$1" "STATE"; }
cluster_version() { cluster_list_field "$1" "KUBEVERSION"; }

cluster_in_list() { ank cluster list | awk -F'│' -v n="$1" '{gsub(/ /,"",$2); if ($2==n) f=1} END{exit f?0:1}'; }

ready_nodes() { select_cluster "$1"; ank cluster get nodes | grep -cE "Ready"; }

# Count of running cluster operations.
running_ops() { select_cluster "$1"; ank cluster operations list | grep -cE "running"; }

# The operations still running on a cluster, one per line, for the failure
# message of a write that stayed refused: the step names what blocked it.
busy_operations() { select_cluster "$1"; ank cluster operations list | grep -E "running" | head -5; }

# write_refused_busy reports whether a day-2 write was refused because the
# cluster is busy: the CLI exited non-zero AND said so, in the platform's own
# words or as an HTTP 409 status. Matching a bare "409" anywhere in the output
# read a cluster id such as 00a01a40-0124-4097-... as a refusal, so writes that
# had succeeded were retried until the step failed (ankra-nz8f8: aws/k3s stop,
# aws and hetzner k8s upgrade on 2026-10-14, ovh k8s upgrade on 2026-07-19).
write_refused_busy() {
  local rc="$1" out="$2"
  [ "$rc" -ne 0 ] || return 1
  printf '%s' "$out" | grep -qiE 'operations (are )?(still )?in progress|already in progress|is still running|not in a state|status 409([^0-9]|$)|\(409\)'
}

# The last non-empty line of a command's output, for a one-line log.
last_line() { printf '%s\n' "$1" | grep -v '^[[:space:]]*$' | tail -1 | cut -c1-200; }

# Whether a failed reconcile is retried (nudge_reconcile) or fails the wait at
# once because the step was refused outright (a provider 4xx, a validation
# error): retry_failed_reconcile and its classifier live in
# reconcile_failure.sh so the Go tests can drive them without a platform.
# shellcheck source=systemtest/reconcile_failure.sh
. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/reconcile_failure.sh"

# Count addons in state "up"; also report whether traefik+cert-manager are up.
addons_up_count() {
  select_cluster "$1"
  ank cluster addons list | awk -F'│' 'NF>=10 { gsub(/ /,"",$10); if ($10=="up") c++ } END{print c+0}'
}
addon_state() {
  select_cluster "$1"
  ank cluster addons list | awk -F'│' -v a="$2" 'NF>=10 { gsub(/ /,"",$2); if ($2==a) { gsub(/ /,"",$10); print $10; exit } }'
}

node_group_present() {
  select_cluster "$1"
  ank cluster node-group list "$2" | awk -v g="$3" '$1==g{f=1} END{exit f?0:1}'
}

# ---------------------------------------------------------------------------
# Wait helpers
# ---------------------------------------------------------------------------

# Wait until cluster reaches a state, nudging reconcile when ops fail
# transiently; a reconcile refused outright (provider 4xx) fails it at once.
wait_for_online() {
  local name="$1" timeout="$2" deadline state
  deadline=$(( $(date +%s) + timeout ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    state="$(cluster_state "$name")"
    case "$state" in
      online) return 0 ;;
      "") log "  ($name not yet in list)";;
      *) log "  $name state=$state";;
    esac
    retry_failed_reconcile "$name" "has a failed reconcile (likely transient)" || return 1
    sleep "$POLL_INTERVAL"
  done
  return 1
}

# Wait until the cluster reports exactly the given state (e.g. stopped).
wait_for_state() {
  local name="$1" want="$2" timeout="$3" deadline state
  deadline=$(( $(date +%s) + timeout ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    state="$(cluster_state "$name")"
    log "  $name state=$state (want $want)"
    [ "$state" = "$want" ] && return 0
    sleep "$POLL_INTERVAL"
  done
  return 1
}

wait_for_nodes() {
  local name="$1" want="$2" timeout="$3" deadline got
  deadline=$(( $(date +%s) + timeout ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    got="$(ready_nodes "$name")"
    log "  $name ready nodes=$got (want $want)"
    [ "$got" = "$want" ] && return 0
    retry_failed_reconcile "$name" "failed reconcile during node wait" || return 1
    sleep "$POLL_INTERVAL"
  done
  return 1
}

wait_for_addons() {
  local name="$1" mincount="$2" timeout="$3" deadline up traefik cert
  deadline=$(( $(date +%s) + timeout ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    up="$(addons_up_count "$name")"
    traefik="$(addon_state "$name" traefik)"
    cert="$(addon_state "$name" cert-manager)"
    log "  $name addons up=$up traefik=$traefik cert-manager=$cert"
    if [ "${up:-0}" -ge "$mincount" ] && [ "$traefik" = "up" ] && [ "$cert" = "up" ]; then
      return 0
    fi
    sleep "$POLL_INTERVAL"
  done
  return 1
}

# Wait until there are no running operations (write serialisation gate).
wait_idle() {
  local name="$1" timeout="$2" deadline n
  deadline=$(( $(date +%s) + timeout ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    n="$(running_ops "$name")"
    [ "${n:-0}" = "0" ] && return 0
    sleep "$POLL_INTERVAL"
  done
  return 1
}

# Wait until the cluster is gone. Called only after a deprovision or managed
# delete was submitted, so it never nudges a reconcile and a refused teardown
# reconcile does not end it (watch_teardown_reconcile in reconcile_failure.sh):
# the cluster leaving the list is the only verdict, and the caller's bounded
# force fallback takes over when it does not by the timeout.
wait_for_removed() {
  local name="$1" timeout="$2" deadline
  deadline=$(( $(date +%s) + timeout ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    if ! cluster_in_list "$name"; then return 0; fi
    log "  $name still present (state=$(cluster_state "$name"))"
    watch_teardown_reconcile "$name"
    sleep "$POLL_INTERVAL"
  done
  return 1
}

# Run a day-2 write that the platform may reject with 409 while a reconcile
# runs. Managed clusters reject with "not in a state that allows ..." while a
# provider-side operation is still settling; retry those the same way.
# DAYTWO_OUT keeps the accepted write's answer, so a step can follow the
# operation it names (operation_id_in).
daytwo() {
  local desc="$1"; shift
  local name="$1"; shift
  local attempt out rc
  DAYTWO_OUT=""
  wait_idle "$name" "$IDLE_TIMEOUT" || log "  ($name still busy; attempting $desc anyway)"
  for attempt in $(seq 1 8); do
    out="$(ank_rc cluster "$@")"; rc=$?
    if write_refused_busy "$rc" "$out"; then
      log "  $desc refused while busy, retry $attempt: $(last_line "$out")"
      sleep 20
      wait_idle "$name" "$IDLE_TIMEOUT" || log "  ($name still busy before retry of $desc)"
      continue
    fi
    DAYTWO_OUT="$out"
    printf '%s\n' "$out" | tail -2
    if [ "$rc" -ne 0 ]; then
      log "  $desc failed (exit $rc): $(last_line "$out")"
      return 1
    fi
    return 0
  done
  log "  $desc stayed refused after 8 attempts; still running on $name:"
  busy_operations "$name" | while IFS= read -r operation; do log "    $operation"; done
  return 1
}

pick_upgrade_target() {
  local name="$1" distribution="$2" versions_cmd="k3s-versions"
  if [ -n "$K8S_UPGRADE_TARGET" ]; then echo "$K8S_UPGRADE_TARGET"; return; fi
  if [ "$distribution" = "kubeadm" ]; then versions_cmd="kubeadm-versions"; fi
  ank cluster "$versions_cmd" | awk '/Available versions:/{f=1;next} f&&NF{print $1; exit}'
}

# ---------------------------------------------------------------------------
# What the cluster did: the submitted operation's end, and the nodes
# ---------------------------------------------------------------------------
#
# An upgrade or resize step passes on what the cluster did, never on what was
# asked for. The version `cluster list` shows and the type= `node-group list`
# shows are the REQUESTED values: the platform records them the moment it
# accepts the write. On 2026-11-09 both k8s upgrades (aws/k3s, hetzner/k3s)
# and the hetzner/k3s resize passed within a second of being submitted, and
# all three operations failed minutes later, parked on PodDisruptionBudgets;
# the run read 24 passed, 0 failed (ankra-ubycim). So the steps follow the
# operation the write names to its end, then read the nodes: every kubelet at
# the target version, every node of the resized group on the new type. An
# operation that failed is not the end of it: the platform retries a
# transient failure in a new execution, so the step waits out its timeout for
# the nodes to show the change anyway (as above, with a reconcile since the
# failure that succeeded) before it fails with the operation's own error.
# An operation the platform parked fails at once: the platform does not retry
# a park (classify_step_error reads the park's own sentence).
# All of it reads -o json with jq, which the workflow installs and the
# preflight requires.

UUID_RE='[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}'

# operation_id_in <command> <write output>
# The operation a write's answer names, read only from the line the command
# prints it on, so no other line can lend it an id - a preflight note, a
# warning that names an operation already running, a "Follow it with" hint:
#   upgrade          "  Operation:        <id>"          (cmd/cluster_upgrade.go)
#   managed-upgrade  "Operation: <id> (follow it ...)"   (cmd/cluster_managed.go)
#   resize           "Node group '<group>' <change> change recorded for <n>
#                    node(s); the resize rolls out in operation <id>."
#                                                        (cmd/node_group_write_output.go, --wait)
# Empty when the answer names none.
operation_id_in() {
  local line_re
  case "$1" in
    upgrade) line_re="^  Operation:[[:space:]]+$UUID_RE\$" ;;
    managed-upgrade) line_re="^Operation: $UUID_RE( \\(.*\\))?\$" ;;
    resize) line_re="^Node group '[^']+' [a-z ]+ change recorded for [0-9]+ node\\(s\\); the resize rolls out in operation $UUID_RE\\.\$" ;;
    *) return 0 ;;
  esac
  printf '%s\n' "$2" | grep -E "$line_re" | head -1 | grep -oE "$UUID_RE" | head -1 | tr '[:upper:]' '[:lower:]'
}

# jq: one operation (`cluster operations list <id> -o json`) as
# "<status><TAB><created_at><TAB><error excerpt>", the status lower case.
# shellcheck disable=SC2016 # a jq program
OPERATION_OUTCOME_JQ='(.execution // {}) | "\((.status // "") | ascii_downcase)\t\(.created_at // "")\t\((.error_excerpt // "") | gsub("[\t\r\n]+"; " "))"'

# operation_outcome <operation id>: one read, empty when it could not be read.
operation_outcome() {
  ank_out cluster operations list "$1" -o json | jq -r "$OPERATION_OUTCOME_JQ" 2>/dev/null
}

# wait_for_operation <operation id> <timeout>
# Follows the operation until it ends. Succeeds when it ended in success;
# otherwise fails with OPERATION_VERDICT saying how it ended, with the error
# the platform recorded for it, or that it had not ended by the timeout.
# OPERATION_ENDED is the status it ended with (empty when it had not ended)
# and OPERATION_CREATED when it was created.
wait_for_operation() {
  local op="$1" timeout="$2" deadline outcome status rest excerpt last=""
  OPERATION_VERDICT=""
  OPERATION_ENDED=""
  OPERATION_CREATED=""
  deadline=$(( $(date +%s) + timeout ))
  while :; do
    outcome="$(operation_outcome "$op")"
    status="${outcome%%$'\t'*}"
    rest="${outcome#*$'\t'}"
    OPERATION_CREATED="${rest%%$'\t'*}"
    excerpt="${rest#*$'\t'}"
    case "$status" in
      success|succeeded) log "  operation $op ended success"; return 0 ;;
      failed|critical|error|cancelled|canceled|timeout)
        OPERATION_ENDED="$status"
        OPERATION_VERDICT="operation $op ended $status: ${excerpt:-no error was recorded}"
        log "  $OPERATION_VERDICT"
        return 1
        ;;
      "") status="unreadable" ;;
    esac
    if [ "$status" != "$last" ]; then
      log "  operation $op $status"
      last="$status"
    fi
    [ "$(date +%s)" -lt "$deadline" ] || break
    sleep "$POLL_INTERVAL"
  done
  OPERATION_VERDICT="operation $op still $status after ${timeout}s"
  return 1
}

# jq: from `cluster operations list --cluster <id> --include-internal -o json`
# (newest first), the newest reconcile other than $failed that ended in
# success and was created no earlier than $since (the failed operation's
# created_at); empty when there is none.
# shellcheck disable=SC2016 # a jq program
LATER_RECONCILE_JQ='
  def epoch: tostring | sub("\\.[0-9]+"; "") | sub("(Z|[+-]00:?00)$"; "") | . + "Z" | fromdateiso8601;
  ($since | epoch) as $from
  | [ .[]? | select(.id != $failed)
      | select(((.name // "") + " " + (.display_name // "")) | test("reconcile"; "i"))
      | select((.status // "") | ascii_downcase | test("^succe"))
      | select(try ((.created_at | epoch) >= $from) catch false) ]
  | first | .id // empty'

later_reconcile() {
  ank_out cluster operations list --cluster "$1" --include-internal -o json \
    | jq -r --arg failed "$2" --arg since "$3" "$LATER_RECONCILE_JQ" 2>/dev/null
}

# await_platform_retry <cluster id> <failed operation> <its created_at> <deadline> <read> [<arg>...]
# After the operation a step followed ended in failure. The platform retries
# a transient failure in a new execution, and a run in which the change lands
# anyway is not a failure (a red schedule for a transient is a false FAIL).
# The evidence is the nodes: the wait runs until the deadline for the read
# (nodes_at_version or group_resized, run with its arguments) to answer ok.
# A reconcile created since the failure that succeeded is required as well,
# so the platform has run again since; the operation rows name no resources,
# so which retry landed it is not read, and any such reconcile counts. A read
# that cannot show the type (unlabelled, uncompared) ends the wait at once,
# as no amount of waiting changes it. A failure nothing lands stays a
# failure. Sets NODES_VERDICT to the read's last answer and RETRY_RECONCILE to
# the reconcile.
await_platform_retry() {
  local id="$1" failed="$2" since="$3" deadline="$4" last=""
  shift 4
  RETRY_RECONCILE=""
  log "  waiting out the step's timeout for the change to land anyway (the platform retries a transient failure)"
  while :; do
    NODES_VERDICT="$("$@")"
    case "$NODES_VERDICT" in
      ok*)
        RETRY_RECONCILE="$(later_reconcile "$id" "$failed" "$since")"
        [ -n "$RETRY_RECONCILE" ] && return 0
        ;;
      unlabelled*|uncompared*) return 1 ;;
    esac
    if [ "$NODES_VERDICT" != "$last" ]; then
      log "  since the failure: ${NODES_VERDICT:-nodes unreadable}"
      last="$NODES_VERDICT"
    fi
    [ "$(date +%s)" -lt "$deadline" ] || return 1
    sleep "$POLL_INTERVAL"
  done
}

# retry_hopeless: whether the operation wait_for_operation followed ended so
# that no retry of the platform's can land it - it had not ended by the
# timeout, or the platform parked it, which it marks permanent and does not
# retry until the definition changes (classify_step_error reads the park's
# own sentence) - and the step fails without waiting for one.
# RETRY_HOPELESS says why, for the FAIL line.
retry_hopeless() {
  RETRY_HOPELESS=""
  if [ -z "$OPERATION_ENDED" ]; then
    return 0
  fi
  if [ "$(classify_step_error "$OPERATION_VERDICT")" = parked ]; then
    RETRY_HOPELESS="; the platform parked it, and it does not retry a parked step"
    return 0
  fi
  return 1
}

# short_version <version>: major.minor.patch, without the leading "v" and any
# "+k3s1" or "-gke.N" suffix.
short_version() {
  local version="${1#v}"
  printf '%s\n' "${version%%[-+]*}"
}

# jq: from `cluster get nodes -o json`, whether there are $count nodes, all
# Ready with a kubelet at $want (a short_version):
#   ok <n>                        yes
#   off <node>=<kubelet>, ...     the nodes that are not (NotReady marked)
#   count <n>                     all at $want and Ready, but n of them
#   unreadable                    no nodes in the answer
# shellcheck disable=SC2016 # a jq program
NODES_AT_VERSION_JQ='
  def ready: [.status.conditions[]? | select(.type == "Ready") | .status] | first == "True";
  def short: ltrimstr("v") | sub("[-+].*$"; "");
  [ .resource_responses[0].items[]?
    | {name: .metadata.name, kubelet: (.status.nodeInfo.kubeletVersion // "unknown"), ready: ready} ] as $nodes
  | [ $nodes[] | select((.kubelet | short) != $want or (.ready | not)) ] as $off
  | if ($nodes | length) == 0 then "unreadable"
    elif ($off | length) > 0 then
      "off " + ([ $off[] | "\(.name)=\(.kubelet)\(if .ready then "" else " NotReady" end)" ] | join(", "))
    elif ($nodes | length) != $count then "count \($nodes | length)"
    else "ok \($nodes | length)" end'

nodes_at_version() {
  ank_out cluster get nodes --cluster "$1" -o json \
    | jq -r --arg want "$(short_version "$2")" --argjson count "$3" "$NODES_AT_VERSION_JQ" 2>/dev/null
}

# wait_for_kubelets <cluster id> <version> <node count> <timeout>
# Waits until nodes_at_version answers ok; NODES_VERDICT keeps the last read.
wait_for_kubelets() {
  local id="$1" version="$2" count="$3" timeout="$4" deadline
  deadline=$(( $(date +%s) + timeout ))
  while :; do
    NODES_VERDICT="$(nodes_at_version "$id" "$version" "$count")"
    log "  kubelets: ${NODES_VERDICT:-unreadable} (want $count at $(short_version "$version"), Ready)"
    case "$NODES_VERDICT" in ok*) return 0 ;; esac
    [ "$(date +%s)" -lt "$deadline" ] || return 1
    sleep "$POLL_INTERVAL"
  done
}

# Where a resize can be read from the instance-type label. The cloud
# controller stamps node.kubernetes.io/instance-type (and its beta spelling)
# when a node joins, and an in-place resize keeps the Node, so the label moves
# only where the platform re-stamps it after the resize: Hetzner (both
# spellings, hetznerjobs/instancetypelabels.go, PLA-906) and UpCloud (its
# server sync, upcloudjobs/labels.go). DigitalOcean and OVH resize the server
# in place and leave the label on the type the node joined with, so a healthy
# s-2vcpu-4gb -> s-4vcpu-8gb resize still reads s-2vcpu-4gb. There the step
# reads the resize from the node's capacity instead: the resize restarts the
# server, the kubelet re-reads the machine, and the node reports the bigger
# plan's CPUs and memory.
RESIZE_RELABELLING_PROVIDERS="hetzner upcloud"

# resize_reading <provider>: "label" or "capacity".
resize_reading() {
  case " $RESIZE_RELABELLING_PROVIDERS " in
    *" $1 "*) echo label ;;
    *) echo capacity ;;
  esac
}

# jq definitions shared by the group reads below: the nodes of node group $g
# - by the ankra.cloud/node-group label every Ankra worker carries, or every
# node without a control-plane role when no node carries it - with their
# readiness, instance-type label (GA spelling, else beta) and capacity.
# shellcheck disable=SC2016 # a jq program
GROUP_NODES_JQ_DEFS='
  def ready: [.status.conditions[]? | select(.type == "Ready") | .status] | first == "True";
  def control_plane: (.metadata.labels // {}) | has("node-role.kubernetes.io/control-plane") or has("node-role.kubernetes.io/master");
  def kind: (.metadata.labels // {}) | (.["node.kubernetes.io/instance-type"] // .["beta.kubernetes.io/instance-type"] // "");
  def quantity: tostring | (capture("^(?<n>[0-9.]+)(?<u>[A-Za-z]*)$") // {n: "0", u: ""})
    | (.n | tonumber) * ({"": 1, "m": 0.001, "k": 1e3, "K": 1e3, "M": 1e6, "G": 1e9, "T": 1e12,
        "Ki": 1024, "Mi": 1048576, "Gi": 1073741824, "Ti": 1099511627776}[.u] // 0);
  def cores: if . == floor then tostring else "\(. * 1000 | round)m" end;
  def gib: "\(. / 1073741824 * 10 | round / 10)Gi";
  def group_nodes($g):
    [ .resource_responses[0].items[]? ] as $all
    | ([ $all[] | select(.metadata.labels["ankra.cloud/node-group"] != null) ] | length > 0) as $labelled
    | [ $all[]
        | select(if $labelled then .metadata.labels["ankra.cloud/node-group"] == $g else (control_plane | not) end)
        | {name: .metadata.name, type: kind, ready: ready,
           cpu: ((.status.capacity.cpu // 0) | quantity), memory: ((.status.capacity.memory // 0) | quantity)} ];'

# jq: the largest CPU and memory capacity among group $g's nodes, as
# {"cpu":..,"memory":..}; empty when the group has no node in the answer.
# shellcheck disable=SC2016 # a jq program
GROUP_CAPACITY_JQ="$GROUP_NODES_JQ_DEFS"'
  group_nodes($g) | if length == 0 then empty
    else {cpu: (map(.cpu) | max), memory: (map(.memory) | max)} end'

group_capacity() {
  ank_out cluster get nodes --cluster "$1" -o json | jq -c --arg g "$2" "$GROUP_CAPACITY_JQ" 2>/dev/null
}

# group_capacity_before <cluster id> <group>: group_capacity, read up to
# RESIZE_CAPACITY_READS times, so one failed read of the nodes does not leave
# a healthy resize with nothing to compare against (UNASSERTED, which fails
# the run). Empty when no read answered; it logs to stderr, as its caller
# captures its stdout.
RESIZE_CAPACITY_READS="${RESIZE_CAPACITY_READS:-5}"
group_capacity_before() {
  local attempt capacity
  for attempt in $(seq 1 "$RESIZE_CAPACITY_READS"); do
    capacity="$(group_capacity "$1" "$2")"
    if [ -n "$capacity" ]; then
      printf '%s\n' "$capacity"
      return 0
    fi
    log "  $2 capacity unreadable (read $attempt of $RESIZE_CAPACITY_READS)" >&2
    [ "$attempt" -lt "$RESIZE_CAPACITY_READS" ] && sleep "$POLL_INTERVAL"
  done
  return 1
}

# type_unreadable_reason <group>: why NODES_VERDICT (unlabelled or
# uncompared) leaves the group's type unread, for an UNASSERTED line.
type_unreadable_reason() {
  case "$NODES_VERDICT" in
    unlabelled*) echo "no $1 node carries a node.kubernetes.io/instance-type label to read its type from" ;;
    *) echo "the $1 nodes' capacity before the resize could not be read, so there is nothing to compare them with" ;;
  esac
}

# jq: whether group $g's nodes show the resize to $want, read as $reading
# says (resize_reading):
#   label:    every node Ready and labelled $want
#   capacity: every node Ready and bigger than $before (the group's capacity
#             before the write): more CPUs, or more than 10% more memory, so
#             the few KiB a reboot moves the memory by is not a resize
# answering
#   ok <what the nodes show>      yes
#   off <node>=<what it shows>... the nodes that do not (NotReady marked)
#   unlabelled <n>                label: no node carries an instance-type label
#   uncompared <n>                capacity: no capacity from before the write
#   unreadable                    no node of the group in the answer
# shellcheck disable=SC2016 # a jq program
GROUP_RESIZED_JQ="$GROUP_NODES_JQ_DEFS"'
  def notready: if .ready then "" else " NotReady" end;
  def label_shown: if .type == "" then "no instance-type label" else .type end;
  def grown: (.cpu > $before.cpu) or (.memory > $before.memory * 1.1);
  group_nodes($g) as $nodes
  | if ($nodes | length) == 0 then "unreadable"
    elif $reading == "label" then
      [ $nodes[] | select(.type != $want or (.ready | not)) ] as $off
      | if ([ $nodes[] | select(.type != "") ] | length) == 0 then "unlabelled \($nodes | length)"
        elif ($off | length) > 0 then "off " + ([ $off[] | "\(.name)=\(label_shown)\(notready)" ] | join(", "))
        else "ok every \($g) node is \($want) and Ready" end
    elif $before == null then "uncompared \($nodes | length)"
    else
      [ $nodes[] | select((.ready | not) or (grown | not)) ] as $off
      | ($before | "cpu \(.cpu | cores), memory \(.memory | gib)") as $was
      | if ($off | length) > 0 then
          "off " + ([ $off[] | "\(.name)=cpu \(.cpu | cores), memory \(.memory | gib)\(notready)" ] | join(", "))
          + " (before the resize: \($was))"
        else
          "ok every \($g) node is Ready and bigger than before the resize (\($was)): "
          + ([ $nodes[] | "\(.name) cpu \(.cpu | cores), memory \(.memory | gib), instance-type label \(label_shown)" ] | join("; "))
        end
    end'

# group_resized <cluster id> <group> <instance type> <reading> <capacity before, JSON or null>
group_resized() {
  ank_out cluster get nodes --cluster "$1" -o json \
    | jq -r --arg g "$2" --arg want "$3" --arg reading "$4" --argjson before "$5" "$GROUP_RESIZED_JQ" 2>/dev/null
}

# wait_for_group_resized <cluster id> <group> <instance type> <reading> <before> <timeout>
# Waits until group_resized answers ok; NODES_VERDICT keeps the last read. An
# answer no amount of waiting changes (unlabelled, uncompared) ends it at once.
wait_for_group_resized() {
  local id="$1" group="$2" want="$3" reading="$4" before="$5" timeout="$6" deadline
  deadline=$(( $(date +%s) + timeout ))
  while :; do
    NODES_VERDICT="$(group_resized "$id" "$group" "$want" "$reading" "$before")"
    log "  $group nodes: ${NODES_VERDICT:-unreadable} (want $want, Ready, read from the $reading)"
    case "$NODES_VERDICT" in
      ok*) return 0 ;;
      unlabelled*|uncompared*) return 1 ;;
    esac
    [ "$(date +%s)" -lt "$deadline" ] || return 1
    sleep "$POLL_INTERVAL"
  done
}

# assert_k8s_upgrade <label> <cluster name> <cluster id> <target> <node count>
# Self-managed upgrade (k3s or kubeadm). PASS when the operation the write
# names ended in success AND every one of the cluster's nodes runs a kubelet
# at the target and is Ready - or, when it ended in a failure the platform
# retries, when the kubelets show it by the timeout anyway
# (await_platform_retry). An answer that names no operation is judged by the
# kubelets alone, which are what the upgrade is for.
assert_k8s_upgrade() {
  local label="$1" name="$2" id="$3" target="$4" count="$5" op deadline
  if ! daytwo "k8s upgrade" "$name" upgrade "$id" "$target"; then
    fail "$label k8s upgrade (submit)"
    return
  fi
  deadline=$(( $(date +%s) + DAYTWO_TIMEOUT ))
  op="$(operation_id_in upgrade "$DAYTWO_OUT")"
  if [ -n "$op" ] && ! wait_for_operation "$op" "$DAYTWO_TIMEOUT"; then
    if retry_hopeless; then
      fail "$label k8s upgrade -> $target: $OPERATION_VERDICT$RETRY_HOPELESS"
    elif await_platform_retry "$id" "$op" "$OPERATION_CREATED" "$deadline" nodes_at_version "$id" "$target" "$count"; then
      pass "$label k8s upgrade -> $target (operation $op ended $OPERATION_ENDED, yet the nodes show the upgrade by the timeout: $count kubelets at $(short_version "$target"), all Ready, and reconcile $RETRY_RECONCILE, created since the failure, succeeded)"
    else
      fail "$label k8s upgrade -> $target: $OPERATION_VERDICT; nothing landed it by the timeout (kubelets: ${NODES_VERDICT:-unreadable})"
    fi
    return
  fi
  [ -n "$op" ] || log "  the upgrade's answer named no operation; judging it by the kubelets alone"
  if wait_for_kubelets "$id" "$target" "$count" "$DAYTWO_TIMEOUT"; then
    pass "$label k8s upgrade -> $target (${op:+operation $op succeeded; }$count kubelets at $(short_version "$target"), all Ready)"
  else
    fail "$label k8s upgrade -> $target: ${op:+operation $op succeeded, but }the kubelets did not all reach it (${NODES_VERDICT:-nodes unreadable})"
  fi
}

# assert_resize <label> <cluster name> <cluster id> <group> <instance type> <provider>
# PASS when the operation the write names ended in success AND every node of
# the group is Ready and shows the new type - its label where the platform
# re-stamps it, its capacity elsewhere (resize_reading) - or, when the
# operation ended in a failure the platform retries, when the nodes show it by
# the timeout anyway. The write runs with --wait: the platform then answers
# once it has recorded (or refused) the change, naming the operation that
# resizes the nodes. An answer that names none is judged by the nodes alone.
# Nodes that leave the type unreadable (no label at all, or no capacity from
# before the write, which is read up to RESIZE_CAPACITY_READS times) are
# UNASSERTED, never PASS, whether the operation succeeded or failed.
assert_resize() {
  local label="$1" name="$2" id="$3" group="$4" plan="$5" provider="$6"
  local reading before="null" op deadline
  reading="$(resize_reading "$provider")"
  if [ "$reading" = capacity ]; then
    before="$(group_capacity_before "$id" "$group")"
    log "  $group capacity before the resize: ${before:-unreadable} ($provider does not re-stamp the instance-type label, so the resize is read from the capacity)"
    [ -n "$before" ] || before="null"
  fi
  if ! daytwo "resize" "$name" node-group upgrade "$id" "$group" "$plan" --wait; then
    fail "$label instance resize $group -> $plan (submit)"
    dump_node_group_state "$name" "$id" "$group"
    return
  fi
  deadline=$(( $(date +%s) + DAYTWO_TIMEOUT ))
  op="$(operation_id_in resize "$DAYTWO_OUT")"
  if [ -n "$op" ] && ! wait_for_operation "$op" "$DAYTWO_TIMEOUT"; then
    if retry_hopeless; then
      fail "$label instance resize $group -> $plan: $OPERATION_VERDICT$RETRY_HOPELESS"
      dump_node_group_state "$name" "$id" "$group"
    elif await_platform_retry "$id" "$op" "$OPERATION_CREATED" "$deadline" group_resized "$id" "$group" "$plan" "$reading" "$before"; then
      pass "$label instance resize $group -> $plan (operation $op ended $OPERATION_ENDED, yet the nodes show the resize by the timeout: ${NODES_VERDICT#ok }; reconcile $RETRY_RECONCILE, created since the failure, succeeded)"
    else
      case "$NODES_VERDICT" in
        unlabelled*|uncompared*)
          unasserted "$label instance resize $group -> $plan: $OPERATION_VERDICT; whether the change landed anyway cannot be read: $(type_unreadable_reason "$group")"
          ;;
        *)
          fail "$label instance resize $group -> $plan: $OPERATION_VERDICT; nothing landed it by the timeout ($group nodes: ${NODES_VERDICT:-unreadable})"
          dump_node_group_state "$name" "$id" "$group"
          ;;
      esac
    fi
    return
  fi
  [ -n "$op" ] || log "  the resize's answer named no operation; judging it by the nodes alone"
  if wait_for_group_resized "$id" "$group" "$plan" "$reading" "$before" "$DAYTWO_TIMEOUT"; then
    pass "$label instance resize $group -> $plan (${op:+operation $op succeeded; }${NODES_VERDICT#ok })"
    return
  fi
  case "$NODES_VERDICT" in
    unlabelled*|uncompared*)
      unasserted "$label instance resize $group -> $plan: ${op:+operation $op succeeded, but }$(type_unreadable_reason "$group")"
      ;;
    *)
      fail "$label instance resize $group -> $plan: ${op:+operation $op succeeded, but }the $group nodes do not show it (${NODES_VERDICT:-nodes unreadable})"
      dump_node_group_state "$name" "$id" "$group"
      ;;
  esac
}

# jq: every node as <name>=<kubelet version>, for a log line.
# shellcheck disable=SC2016 # a jq program
NODE_KUBELETS_JQ='[ .resource_responses[0].items[]? | "\(.metadata.name)=\(.status.nodeInfo.kubeletVersion // "unknown")" ] | join(", ")'

# assert_managed_upgrade <label> <cluster name> <cluster id> <provider> <target>
# A managed upgrade is the provider's control-plane upgrade, run by a
# managed_k8s_upgrade operation the platform starts. That operation is
# platform-scoped - it carries no cluster id - so no cluster-filtered listing
# shows it; the write's answer names it ("Operation: <id>") and the step reads
# it by id. PASS only when it ended in success and the version the platform
# finalises after it is the target. That operation requests the upgrade at
# the provider and records the version; it does not wait for the provider to
# finish (cluster repo managedk8sjobs/upgrade.go), so a PASS says the upgrade
# was accepted, not that the control plane runs it. An answer that names no
# operation leaves the outcome unknown: UNASSERTED. The control plane's own version cannot be
# read through the CLI, and node pools follow it on the provider's schedule,
# so the kubelets are logged, not asserted.
assert_managed_upgrade() {
  local label="$1" name="$2" id="$3" provider="$4" target="$5" op
  if ! daytwo "k8s upgrade" "$name" managed upgrade "$id" --provider "$provider" --version "$target" --yes; then
    fail "$label k8s upgrade (submit)"
    return
  fi
  op="$(operation_id_in managed-upgrade "$DAYTWO_OUT")"
  if [ -z "$op" ]; then
    unasserted "$label k8s upgrade -> $target: the upgrade's answer named no operation to follow, so its outcome is unknown"
    return
  fi
  if ! wait_for_operation "$op" "$DAYTWO_TIMEOUT"; then
    fail "$label k8s upgrade -> $target: $OPERATION_VERDICT"
    return
  fi
  log "  kubelets (not asserted): $(ank_out cluster get nodes --cluster "$id" -o json | jq -r "$NODE_KUBELETS_JQ" 2>/dev/null)"
  if wait_until_version "$name" "$(short_version "$target")" "$DAYTWO_TIMEOUT"; then
    pass "$label k8s upgrade -> $target accepted (operation $op succeeded: the provider accepted the upgrade and the platform recorded $target; the provider finishes it on its own schedule)"
  else
    fail "$label k8s upgrade -> $target: operation $op succeeded, but the cluster's version never read $target"
  fi
}

# ---------------------------------------------------------------------------
# Per-provider create
# ---------------------------------------------------------------------------

# UpCloud uses a shared SDN address space and DigitalOcean rejects overlapping
# VPC ranges account-wide, so each cluster needs a unique /16. $RANDOM alone is
# unsafe for this: parallel workers fork from the same shell and would draw the
# same value, so combine a per-run random base (drawn once, before forking)
# with the worker's index. Hetzner and OVH networks are isolated per cluster,
# so their defaults are safe.
CIDR_BASE=$(( RANDOM % 200 ))
worker_cidr() { echo "10.$(( ((CIDR_BASE + ${WORKER_INDEX:-0} * 11) % 200) + 30 )).0.0/16"; }

create_cluster() {
  local provider="$1" name="$2" distribution="$3"
  local gitops_args=()
  if [ -n "$GITOPS_CREDENTIAL_NAME" ] && [ -n "$GITOPS_REPOSITORY" ]; then
    gitops_args=(--gitops-credential-name "$GITOPS_CREDENTIAL_NAME" --gitops-repository "$GITOPS_REPOSITORY" --gitops-branch "$GITOPS_BRANCH")
  fi
  # Distribution selection applies to every self-managed provider; the etcd
  # topology flag only matters for kubeadm (k3s ignores it).
  local dist_args=(--distribution "$distribution")
  if [ "$distribution" = "kubeadm" ]; then
    dist_args+=(--etcd-topology "$ETCD_TOPOLOGY")
  fi
  case "$provider" in
    hetzner)
      ank cluster hetzner create --name "$name" --credential-id "$HETZNER_CREDENTIAL_ID" \
        --ssh-key-credential-id "$SSH_KEY_CREDENTIAL_ID" --location "$HETZNER_LOCATION" \
        --bastion-server-type "$HETZNER_BASTION_TYPE" \
        --control-plane-server-type "$HETZNER_CP_TYPE" --control-plane-count 1 \
        --worker-server-type "$HETZNER_WORKER_TYPE" --worker-count 1 \
        --external-cloud-provider "${dist_args[@]}" "${gitops_args[@]}"
      ;;
    ovh)
      ank cluster ovh create --name "$name" --credential-id "$OVH_CREDENTIAL_ID" \
        --ssh-key-credential-id "$SSH_KEY_CREDENTIAL_ID" --region "$OVH_REGION" \
        --gateway-flavor-id "$OVH_GATEWAY_FLAVOR" \
        --control-plane-flavor-id "$OVH_CP_FLAVOR" --control-plane-count 1 \
        --worker-flavor-id "$OVH_WORKER_FLAVOR" --worker-count 1 \
        --external-cloud-provider "${dist_args[@]}" "${gitops_args[@]}"
      ;;
    upcloud)
      ank cluster upcloud create --name "$name" --credential-id "$UPCLOUD_CREDENTIAL_ID" \
        --ssh-key-credential-id "$SSH_KEY_CREDENTIAL_ID" --zone "$UPCLOUD_ZONE" \
        --network-ip-range "$(worker_cidr)" \
        --control-plane-plan "$UPCLOUD_CP_PLAN" --control-plane-count 1 \
        --worker-plan "$UPCLOUD_WORKER_PLAN" --worker-count 1 \
        --external-cloud-provider "${dist_args[@]}" "${gitops_args[@]}"
      ;;
    digitalocean)
      ank cluster digitalocean create --name "$name" --credential-id "$DIGITALOCEAN_CREDENTIAL_ID" \
        --ssh-key-credential-id "$SSH_KEY_CREDENTIAL_ID" --region "$DIGITALOCEAN_REGION" \
        --network-ip-range "$(worker_cidr)" \
        --bastion-size "$DIGITALOCEAN_BASTION_SIZE" \
        --control-plane-size "$DIGITALOCEAN_CP_SIZE" --control-plane-count 1 \
        --worker-size "$DIGITALOCEAN_WORKER_SIZE" --worker-count 1 \
        --external-cloud-provider "${dist_args[@]}" "${gitops_args[@]}"
      ;;
    *) die "unknown provider $provider" ;;
  esac
}

bigger_plan() {
  case "$1" in
    hetzner) echo "$HETZNER_BIGGER_TYPE" ;;
    ovh)     echo "$OVH_BIGGER_FLAVOR" ;;
    upcloud) echo "$UPCLOUD_BIGGER_PLAN" ;;
    digitalocean) echo "$DIGITALOCEAN_BIGGER_SIZE" ;;
  esac
}

ng_instance_type() {
  case "$1" in
    hetzner) echo "$HETZNER_WORKER_TYPE" ;;
    ovh)     echo "$OVH_WORKER_FLAVOR" ;;
    upcloud) echo "$UPCLOUD_WORKER_PLAN" ;;
    digitalocean) echo "$DIGITALOCEAN_WORKER_SIZE" ;;
  esac
}

# ---------------------------------------------------------------------------
# AWS lane: helpers
# ---------------------------------------------------------------------------

# The AWS CLI is used for what the Ankra API cannot answer: whether anything
# tagged with the cluster id is left in the account after deprovision - the
# created network above all - and, when a VPC was adopted, whether it came
# back untouched. It needs its own AWS credentials
# (AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY, a profile, or an ambient role) -
# these are the account's, not Ankra's. The preflight refuses to run the
# lane without them: a created-network run whose leak check cannot run
# proves nothing about the network being gone, and that is the lane's
# point. (The helpers still record SKIP, never PASS, should the CLI go away
# mid-run.)
aws_cli_reason=""
aws_cli_available() {
  if [ -n "$aws_cli_reason" ]; then return 1; fi
  if ! command -v aws >/dev/null 2>&1; then
    aws_cli_reason="aws CLI not installed"; return 1
  fi
  if ! command -v jq >/dev/null 2>&1; then
    aws_cli_reason="jq not installed"; return 1
  fi
  if ! aws sts get-caller-identity --region "$AWS_REGION" >/dev/null 2>&1; then
    aws_cli_reason="aws CLI has no usable credentials (set AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY or a profile)"; return 1
  fi
  return 0
}

# Whether the AWS CLI has any credential source configured at all: the keys,
# a profile, or a shared config/credentials file. Presence only - a lane
# with no source is skipped in the lane plan (nothing is built, so there is
# nothing to prove), while a source that is present but does not work is
# aws_cli_available's finding and stays fatal. An ambient instance role
# alone is not detected: point AWS_PROFILE or AWS_CONFIG_FILE at it.
aws_cli_credentials_configured() {
  if [ -n "${AWS_ACCESS_KEY_ID:-}" ] && [ -n "${AWS_SECRET_ACCESS_KEY:-}" ]; then return 0; fi
  if [ -n "${AWS_PROFILE:-}" ]; then return 0; fi
  if [ -f "${AWS_SHARED_CREDENTIALS_FILE:-$HOME/.aws/credentials}" ]; then return 0; fi
  if [ -f "${AWS_CONFIG_FILE:-$HOME/.aws/config}" ]; then return 0; fi
  return 1
}

awscli() { aws --region "$AWS_REGION" --output json "$@"; }

# The lane adopts a VPC only when one was named; otherwise Ankra creates
# the network and the created-network checks apply.
aws_adopts_vpc() { [ -n "$AWS_VPC_ID" ]; }

# Snapshot the parts of the customer VPC an Ankra cluster is allowed to
# touch only transiently, normalised so a legitimate no-op diffs clean:
#   - route tables: id, routes (sorted by destination) and subnet
#     associations (sorted by subnet). Association *ids* are dropped on
#     purpose: re-associating a subnet with its original table (which
#     bastion_nat mode does on teardown) mints a new association id while
#     leaving the routing identical, and the routing is what we assert.
#   - subnets: id, cidr, zone, public-IP-on-launch, tags. AvailableIpAddressCount
#     is dropped because instances in flight change it.
#   - DHCP options: the option set the VPC points at and its configurations.
aws_vpc_snapshot() {
  local out="$1"
  {
    printf '{"route_tables":'
    awscli ec2 describe-route-tables --filters "Name=vpc-id,Values=$AWS_VPC_ID" \
      | jq -S '[.RouteTables[] | {
          id: .RouteTableId,
          tags: ((.Tags // []) | sort_by(.Key)),
          routes: ([.Routes[] | del(.State)] | sort_by(.DestinationCidrBlock // .DestinationIpv6CidrBlock // .DestinationPrefixListId // "")),
          associations: ([.Associations[] | {subnet: .SubnetId, gateway: .GatewayId, main: .Main}] | sort_by(.subnet // "", .gateway // ""))
        }] | sort_by(.id)'
    printf ',"subnets":'
    awscli ec2 describe-subnets --filters "Name=vpc-id,Values=$AWS_VPC_ID" \
      | jq -S '[.Subnets[] | {
          id: .SubnetId, cidr: .CidrBlock, zone: .AvailabilityZone,
          map_public_ip_on_launch: .MapPublicIpOnLaunch,
          assign_ipv6_on_creation: .AssignIpv6AddressOnCreation,
          tags: ((.Tags // []) | sort_by(.Key))
        }] | sort_by(.id)'
    printf ',"dhcp_options":'
    local dhcp_id
    dhcp_id="$(awscli ec2 describe-vpcs --vpc-ids "$AWS_VPC_ID" | jq -r '.Vpcs[0].DhcpOptionsId // empty')"
    if [ -n "$dhcp_id" ] && [ "$dhcp_id" != "default" ]; then
      awscli ec2 describe-dhcp-options --dhcp-options-ids "$dhcp_id" \
        | jq -S --arg id "$dhcp_id" '{id: $id, configurations: ([.DhcpOptions[0].DhcpConfigurations[] | {key: .Key, values: ([.Values[].Value] | sort)}] | sort_by(.key))}'
    else
      jq -n --arg id "${dhcp_id:-default}" '{id: $id, configurations: []}'
    fi
    printf '}'
  } | jq -S . > "$out"
}

# Diff the VPC against the pre-run snapshot. The snapshot was taken before
# the cluster existed, so the Ankra route table (bastion_nat mode) is absent
# from it by construction and its survival shows up as an extra entry.
aws_vpc_diff() {
  local before="$1" after="$2"
  diff -u "$before" "$after"
}

# Everything Ankra creates in the account carries ankra.cloud/cluster-id.
# The sweep polls because EC2 keeps a terminated instance (with its tags) in
# describe-instances for a while, security groups cannot go until the
# instances have, and a VPC cannot go until everything in it has, so
# "nothing left" is a condition to wait for, bounded by AWS_LEAK_TIMEOUT.
# Each resource kind is checked with its own describe call (the tag filter
# is the same everywhere) - the network kinds explicitly, because a created
# network is Ankra's and every piece of it must be gone: VPC, subnets,
# internet gateway, NAT gateways, route tables and elastic IPs - and the
# Resource Groups Tagging API sweeps every other kind (volumes, ENIs, load
# balancers, IAM roles and instance profiles) so an untracked kind cannot
# leak silently.
aws_leaked_resources() {
  local cluster_id="$1"
  local tag="Name=tag:ankra.cloud/cluster-id,Values=$cluster_id"
  awscli ec2 describe-instances --filters "$tag" "Name=instance-state-name,Values=pending,running,shutting-down,stopping,stopped" \
    | jq -r '.Reservations[].Instances[] | "instance " + .InstanceId + " " + .State.Name'
  awscli ec2 describe-security-groups --filters "$tag" | jq -r '.SecurityGroups[] | "security-group " + .GroupId'
  awscli ec2 describe-key-pairs --filters "$tag" | jq -r '.KeyPairs[] | "key-pair " + .KeyPairId'
  awscli ec2 describe-addresses --filters "$tag" | jq -r '.Addresses[] | "elastic-ip " + .AllocationId'
  awscli ec2 describe-route-tables --filters "$tag" | jq -r '.RouteTables[] | "route-table " + .RouteTableId'
  awscli ec2 describe-volumes --filters "$tag" | jq -r '.Volumes[] | "volume " + .VolumeId + " " + .State'
  # The created network. A deleted NAT gateway lingers in describe-nat-gateways
  # (state "deleted") for about an hour, so only the live states count.
  awscli ec2 describe-vpcs --filters "$tag" | jq -r '.Vpcs[] | "vpc " + .VpcId + " " + .State'
  awscli ec2 describe-subnets --filters "$tag" | jq -r '.Subnets[] | "subnet " + .SubnetId'
  awscli ec2 describe-internet-gateways --filters "$tag" | jq -r '.InternetGateways[] | "internet-gateway " + .InternetGatewayId'
  awscli ec2 describe-nat-gateways --filter "$tag" "Name=state,Values=pending,failed,available,deleting" \
    | jq -r '.NatGateways[] | "nat-gateway " + .NatGatewayId + " " + .State'
  awscli ec2 describe-network-interfaces --filters "$tag" | jq -r '.NetworkInterfaces[] | "network-interface " + .NetworkInterfaceId'
  # IAM is global and the two roles and instance profiles of a cluster have
  # deterministic names (clusterengine.AwsIAMName: ankra-k3s-<id>-cp and
  # -node), so they are looked up by name with the iam:GetRole /
  # iam:GetInstanceProfile the provisioning keys already hold. NoSuchEntity
  # is the only answer that means gone: any other failure is an unknown
  # answer and is listed as such, so it keeps the sweep red rather than
  # passing for a role nobody could see.
  local suffix iam_name iam_answer
  for suffix in cp node; do
    iam_name="ankra-k3s-${cluster_id}-${suffix}"
    if iam_answer="$(aws --region us-east-1 --output json iam get-role --role-name "$iam_name" 2>&1)"; then
      echo "iam role $iam_name"
    elif ! printf '%s' "$iam_answer" | grep -q NoSuchEntity; then
      echo "iam role $iam_name (cannot check: $(printf '%s' "$iam_answer" | head -n1))"
    fi
    if iam_answer="$(aws --region us-east-1 --output json iam get-instance-profile --instance-profile-name "$iam_name" 2>&1)"; then
      echo "iam instance-profile $iam_name"
    elif ! printf '%s' "$iam_answer" | grep -q NoSuchEntity; then
      echo "iam instance-profile $iam_name (cannot check: $(printf '%s' "$iam_answer" | head -n1))"
    fi
  done
  # Any other tagged kind in the region, when the keys may ask (see
  # aws_tag_sweep_permitted). Terminated instances and deleted NAT gateways
  # keep their tags for a while and are excluded here; the checks above
  # already cover every state of theirs that is not gone.
  if [ "$AWS_TAG_SWEEP" = yes ]; then
    awscli resourcegroupstaggingapi get-resources --tag-filters "Key=ankra.cloud/cluster-id,Values=$cluster_id" \
      | jq -r '.ResourceTagMappingList[] | .ResourceARN | select((contains(":instance/") or contains(":natgateway/")) | not) | "tagged " + .'
  fi
}

# The Resource Groups Tagging API sweep needs tag:GetResources, which the
# provisioning template does not grant (nothing Ankra does needs it), so
# keys scoped exactly like a customer's role cannot ask. Probed once, before
# the sweep: a refusal is logged and the sweep covers the explicitly listed
# kinds; an unexpected failure is logged too and treated the same way. The
# answer is cached in AWS_TAG_SWEEP because aws_leaked_resources runs inside
# a command substitution, where a log line would be read as a leaked
# resource. The run that shipped this (ankra-cli nightly 34781352847) failed
# its leak check on 900 seconds of AccessDenied while the account was clean.
AWS_TAG_SWEEP=""
aws_tag_sweep_permitted() {
  local probe
  if [ -n "$AWS_TAG_SWEEP" ]; then [ "$AWS_TAG_SWEEP" = yes ]; return; fi
  if probe="$(awscli resourcegroupstaggingapi get-resources --resources-per-page 1 2>&1)"; then
    AWS_TAG_SWEEP=yes
  elif printf '%s' "$probe" | grep -q AccessDenied; then
    AWS_TAG_SWEEP=no
    log "  tag:GetResources is not granted to these keys: the leak sweep covers the explicitly listed kinds only (grant tag:GetResources to sweep every tagged kind)"
  else
    AWS_TAG_SWEEP=no
    log "  tagging API probe failed, the leak sweep covers the explicitly listed kinds only: $(printf '%s' "$probe" | head -n1)"
  fi
  [ "$AWS_TAG_SWEEP" = yes ]
}

wait_for_no_leaks() {
  local cluster_id="$1" timeout="$2" deadline leaked
  deadline=$(( $(date +%s) + timeout ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    leaked="$(aws_leaked_resources "$cluster_id" 2>&1 | sed '/^$/d')"
    if [ -z "$leaked" ]; then return 0; fi
    log "  still tagged ankra.cloud/cluster-id=$cluster_id:"
    printf '%s\n' "$leaked" | sed 's/^/    /'
    sleep "$POLL_INTERVAL"
  done
  return 1
}

# Register the run's Ankra AWS credential from the role when no credential
# id was given; remembered for cleanup.
aws_ensure_credential() {
  if [ -n "$AWS_CREDENTIAL_ID" ]; then return 0; fi
  local out
  log "registering AWS role credential for the run (scope $AWS_CREDENTIAL_SCOPE) ..."
  out="$(ank credentials aws create-role --name "${NAME_PREFIX}-aws-${RUN_ID}" --role-arn "$AWS_ROLE_ARN" \
    --external-id "$AWS_EXTERNAL_ID" --region "$AWS_REGION" --scope "$AWS_CREDENTIAL_SCOPE")"
  printf '%s\n' "$out"
  AWS_CREDENTIAL_ID="$(printf '%s' "$out" | awk -F'Credential ID:' '/Credential ID:/{gsub(/[ \t]/,"",$2); print $2; exit}')"
  if [ -z "$AWS_CREDENTIAL_ID" ]; then return 1; fi
  if [ -n "${CREATED_CREDENTIALS_FILE:-}" ]; then printf '%s\n' "$AWS_CREDENTIAL_ID" >> "$CREATED_CREDENTIALS_FILE"; fi
  return 0
}

aws_bastion_allowed_ips() {
  if [ -n "$AWS_BASTION_ALLOWED_IPS" ]; then printf '%s' "$AWS_BASTION_ALLOWED_IPS"; return; fi
  local ip
  ip="$(curl -fsS --max-time 10 https://checkip.amazonaws.com 2>/dev/null | tr -d '[:space:]')"
  [ -n "$ip" ] && printf '%s/32' "$ip"
}

# The egress mode the lane asks for. A created network defaults to
# bastion_nat (the bastion is the NAT: no NAT gateway hourly charge, the
# cheapest run for CI); an adopted VPC leaves it to preflight unless pinned.
aws_egress_mode() {
  if [ -n "$AWS_EGRESS_MODE" ]; then printf '%s' "$AWS_EGRESS_MODE"; return; fi
  if aws_adopts_vpc; then return; fi
  printf 'bastion_nat'
}

# The create/preflight flag set, shared so preflight checks exactly the
# request create sends. Without AWS_VPC_ID it names no network at all beyond
# what was explicitly asked for, so the platform creates one with its own
# defaults (one zone for this 1-control-plane cluster).
# The AWS lane creates on the second-newest listed version so its upgrade
# step has somewhere to go (AWS_CREATE_K8S_VERSION overrides; empty when the
# listing has fewer than two entries, in which case the upgrade is skipped).
aws_pick_create_version() {
  local distribution="$1" versions_cmd="k3s-versions"
  if [ -n "${AWS_CREATE_K8S_VERSION:-}" ]; then echo "$AWS_CREATE_K8S_VERSION"; return; fi
  if [ "$distribution" = "kubeadm" ]; then versions_cmd="kubeadm-versions"; fi
  ank cluster "$versions_cmd" | awk '/Available versions:/{f=1;next} f&&NF{n++; if(n==2){print $1; exit}}'
}

aws_create_args() {
  local name="$1" distribution="$2" allowed_ips="$3" egress_mode create_version
  local -a args=(--name "$name" --credential-id "$AWS_CREDENTIAL_ID" --ssh-key-credential-id "$SSH_KEY_CREDENTIAL_ID" \
    --region "$AWS_REGION" --bastion-allowed-ips "$allowed_ips" \
    --bastion-instance-type "$AWS_BASTION_TYPE" \
    --control-plane-type "$AWS_CP_TYPE" --control-plane-count 1 \
    --worker-type "$AWS_WORKER_TYPE" --worker-count 1 \
    --distribution "$distribution")
  create_version="$(aws_pick_create_version "$distribution")"
  if [ -n "$create_version" ]; then args+=(--kubernetes-version "$create_version"); fi
  if aws_adopts_vpc; then
    args+=(--vpc-id "$AWS_VPC_ID" --node-subnet-ids "$AWS_NODE_SUBNET_IDS" --bastion-subnet-id "$AWS_BASTION_SUBNET_ID")
  else
    if [ -n "$AWS_NETWORK_IP_RANGE" ]; then args+=(--network-ip-range "$AWS_NETWORK_IP_RANGE"); fi
    if [ -n "$AWS_AVAILABILITY_ZONES" ]; then args+=(--availability-zones "$AWS_AVAILABILITY_ZONES"); fi
    if [ "$AWS_NAT_GATEWAY_SINGLE_ZONE" = "1" ]; then args+=(--nat-gateway-single-zone); fi
  fi
  if [ "$distribution" = "kubeadm" ]; then args+=(--etcd-topology "$ETCD_TOPOLOGY"); fi
  egress_mode="$(aws_egress_mode)"
  if [ -n "$egress_mode" ]; then args+=(--egress-mode "$egress_mode"); fi
  if [ -n "$GITOPS_CREDENTIAL_NAME" ] && [ -n "$GITOPS_REPOSITORY" ]; then
    args+=(--gitops-credential-name "$GITOPS_CREDENTIAL_NAME" --gitops-repository "$GITOPS_REPOSITORY" --gitops-branch "$GITOPS_BRANCH")
  fi
  printf '%s\n' "${args[@]}"
}

# ---------------------------------------------------------------------------
# AWS lane: lifecycle
# ---------------------------------------------------------------------------

run_aws_provider() {
  local distribution="$1"
  local name="${NAME_PREFIX}-aws-${distribution}-${RUN_ID}"
  local label="aws/$distribution"
  local id out allowed_ips access
  local -a create_args=()

  section "$label :: $name"

  if ! aws_ensure_credential; then fail "$label credential (could not register the role credential)"; return; fi

  allowed_ips="$(aws_bastion_allowed_ips)"
  if [ -z "$allowed_ips" ]; then fail "$label bastion allowed IPs (set AWS_BASTION_ALLOWED_IPS; could not detect this host's public IP)"; return; fi
  log "bastion SSH allowed from: $allowed_ips"

  local network_ownership="created" egress_mode
  if aws_adopts_vpc; then network_ownership="adopted"; fi
  egress_mode="$(aws_egress_mode)"
  log "network: $network_ownership (egress ${egress_mode:-resolved by preflight})"

  # 0. Adopted VPC only: snapshot it before anything exists. A created
  # network has nothing to snapshot - its proof is the leak check.
  local before="$WORKDIR/aws-vpc-before.$distribution.json" after="$WORKDIR/aws-vpc-after.$distribution.json"
  local vpc_snapshotted=0
  if aws_adopts_vpc; then
    if aws_cli_available; then
      if aws_vpc_snapshot "$before"; then
        vpc_snapshotted=1; pass "$label VPC snapshot taken ($AWS_VPC_ID)"
      else
        fail "$label VPC snapshot (describe-route-tables/subnets/dhcp-options failed)"
      fi
    else
      skip "$label VPC snapshot ($aws_cli_reason)"
    fi
  fi

  while IFS= read -r line; do create_args+=("$line"); done < <(aws_create_args "$name" "$distribution" "$allowed_ips")

  # 1. Preflight must pass before anything is built, and it must agree on
  # who owns the network: "Network ownership: created" for the default
  # lane, "adopted" when a VPC was named. An ownership the preflight did not
  # report is not the right one.
  log "preflighting $name ..."
  if out="$(ank cluster aws preflight "${create_args[@]}")"; then
    printf '%s\n' "$out"
    pass "$label preflight"
  else
    printf '%s\n' "$out"
    fail "$label preflight (see checks above)"
    return
  fi
  if printf '%s\n' "$out" | grep -qx "Network ownership: $network_ownership"; then
    pass "$label preflight reports network ownership $network_ownership"
  else
    fail "$label preflight did not report network ownership $network_ownership (got: $(printf '%s\n' "$out" | grep '^Network ownership:' || echo 'no ownership line'))"
    return
  fi
  if ! aws_adopts_vpc; then
    if printf '%s\n' "$out" | grep -qE '^Resolved availability zones: [a-z0-9-]+'; then
      pass "$label preflight resolved the zones for the created network ($(printf '%s\n' "$out" | grep '^Resolved availability zones:' | sed 's/^Resolved availability zones: //'))"
    else
      fail "$label preflight did not resolve the created network's zones"
      return
    fi
  fi

  # 2. Create (capture the printed "Cluster ID: <uuid>")
  log "creating $name (distribution=$distribution) ..."
  out="$(ank cluster aws create "${create_args[@]}")"
  printf '%s\n' "$out"
  id="$(printf '%s' "$out" | awk -F'Cluster ID:' '/Cluster ID:/{gsub(/[ \t]/,"",$2); print $2; exit}')"
  if [ -z "$id" ]; then fail "$label create ($(create_failure_reason "$out"))"; return; fi
  register_cluster "$name" "$id"
  pass "$label create submitted (id=$id)"

  # 3. Online + nodes
  if wait_for_online "$name" "$ONLINE_TIMEOUT"; then pass "$label online"; else fail "$label did not reach online"; return; fi
  if wait_for_nodes "$name" 2 "$DAYTWO_TIMEOUT"; then pass "$label nodes Ready (cp+worker)"; else fail "$label nodes not Ready"; fi

  # 4. Access info: the bastion has its elastic IP and the control plane a
  # private address. "-" is the CLI's rendering of a null, so it is a fail.
  access="$(ank cluster aws access-info "$id")"
  printf '%s\n' "$access"
  if printf '%s' "$access" | grep -qE '^Bastion IP: [0-9]+\.[0-9]+\.[0-9]+\.[0-9]+' \
     && printf '%s' "$access" | grep -qE '^Control Plane IP: [0-9]+\.[0-9]+\.[0-9]+\.[0-9]+'; then
    pass "$label access-info (bastion + control plane addresses)"
  else
    fail "$label access-info (missing bastion or control plane address)"
  fi

  # 5. Node list through the provider node route: both nodes present.
  select_cluster "$name"
  out="$(ank cluster aws nodes list "$id")"
  printf '%s\n' "$out"
  if [ "$(printf '%s\n' "$out" | grep -cE 'control[-_ ]?plane|worker')" -ge 2 ]; then
    pass "$label node list (control plane + worker)"
  else
    fail "$label node list (expected a control plane and a worker row)"
  fi

  # 6. Stop -> stopped, start -> online again with both nodes Ready.
  if daytwo "stop" "$name" aws stop "$id" && wait_for_state "$name" stopped "$DAYTWO_TIMEOUT"; then
    pass "$label stop -> stopped"
  else
    fail "$label stop"
  fi
  if daytwo "start" "$name" aws start "$id" && wait_for_online "$name" "$ONLINE_TIMEOUT" && wait_for_nodes "$name" 2 "$DAYTWO_TIMEOUT"; then
    pass "$label start -> online (cp+worker Ready)"
  else
    fail "$label start"
  fi

  # 6b. Kubernetes upgrade to the newest listed version (the create pinned
  # the second-newest so there is a step to take): cordon, drain, upgrade,
  # Ready at the target - control plane first, then the worker. Passes on
  # the upgrade operation's success and both kubelets at the target.
  local target
  target="$(pick_upgrade_target "$name" "$distribution")"
  if [ -z "$target" ]; then
    skip "$label k8s upgrade (no target version listed)"
  else
    assert_k8s_upgrade "$label" "$name" "$id" "$target" 2
  fi

  # 6c. Node-group autoscaling end to end (opt-in: ANKRA_SYSTEMTEST_AUTOSCALING=1;
  # records a SKIP otherwise). The leak check after the deprovision (step 8)
  # is the proof that no EC2 instance the autoscaler created outlived the
  # cluster.
  run_autoscaling_step "$name" "$id" "$label"

  # 7. Deprovision -> removed (with a bounded force fallback on stall)
  wait_idle "$name" "$IDLE_TIMEOUT" || log "  ($name still busy; deprovisioning anyway)"
  log "deprovisioning $name ..."
  ank cluster deprovision "$id" "${DEPROVISION_CONSENT[@]}" | tail -2
  if wait_for_removed "$name" "$DEPROVISION_TIMEOUT"; then
    pass "$label deprovision -> deleted_at"
  else
    log "  $name deprovision stalled after ${DEPROVISION_TIMEOUT}s; attempting bounded force-deprovision fallback"
    ank cluster deprovision "$id" --force "${DEPROVISION_CONSENT[@]}" | tail -2 || true
    if wait_for_removed "$name" "$DEPROVISION_FORCE_TIMEOUT"; then
      pass "$label deprovision -> deleted_at (after force fallback)"
    else
      fail "$label deprovision did not complete (even after force fallback)"
    fi
  fi

  # 8. Leak check: nothing tagged with the cluster id may remain - for a
  # created network that includes the VPC, subnets, internet gateway, NAT
  # gateways, route tables and elastic IPs, which the sweep lists by kind.
  local leak_scope="instances, security groups, key pairs, volumes, network interfaces, IAM roles and instance profiles"
  if ! aws_adopts_vpc; then leak_scope="$leak_scope and the created network (VPC, subnets, IGW, NAT, route tables, EIPs)"; fi
  if aws_cli_available; then
    if aws_tag_sweep_permitted; then leak_scope="$leak_scope, plus every other tagged kind"; else leak_scope="$leak_scope; tagging-API sweep not permitted"; fi
    if wait_for_no_leaks "$id" "$AWS_LEAK_TIMEOUT"; then
      pass "$label no resources tagged ankra.cloud/cluster-id=$id remain ($leak_scope)"
    else
      fail "$label leaked resources still tagged ankra.cloud/cluster-id=$id after ${AWS_LEAK_TIMEOUT}s (see list above)"
    fi
  else
    skip "$label leak check ($aws_cli_reason)"
  fi

  # 9. Adopted VPC only: route tables, subnets and DHCP options match the
  # pre-run snapshot exactly. A created network has no "untouched" to prove
  # - it must be gone, which step 8 covered.
  if ! aws_adopts_vpc; then
    return
  fi
  if [ "$vpc_snapshotted" = "1" ]; then
    if aws_vpc_snapshot "$after"; then
      if aws_vpc_diff "$before" "$after"; then
        pass "$label VPC untouched (route tables, subnets, DHCP options identical)"
      else
        fail "$label VPC changed by the run (see diff above)"
      fi
    else
      fail "$label VPC snapshot after deprovision failed"
    fi
  elif aws_cli_available; then
    skip "$label VPC diff (no pre-run snapshot)"
  else
    skip "$label VPC diff ($aws_cli_reason)"
  fi
}

# ---------------------------------------------------------------------------
# Cloud-managed provider helpers
# ---------------------------------------------------------------------------

managed_credential_id() {
  case "$1" in
    doks)    echo "$DOKS_CREDENTIAL_ID" ;;
    uks)     echo "$UKS_CREDENTIAL_ID" ;;
    gke)     echo "$GKE_CREDENTIAL_ID" ;;
    ovh_mks) echo "$OVH_MKS_CREDENTIAL_ID" ;;
    aks)     echo "$AKS_CREDENTIAL_ID" ;;
    eks)     echo "$EKS_CREDENTIAL_ID" ;;
    transip) echo "$TRANSIP_CREDENTIAL_ID" ;;
  esac
}

managed_location() {
  case "$1" in
    doks)    echo "$DOKS_LOCATION" ;;
    uks)     echo "$UKS_LOCATION" ;;
    gke)     echo "$GKE_LOCATION" ;;
    ovh_mks) echo "$OVH_MKS_LOCATION" ;;
    aks)     echo "$AKS_LOCATION" ;;
    eks)     echo "$EKS_LOCATION" ;;
    transip) echo "$TRANSIP_LOCATION" ;;
  esac
}

managed_node_pool_size() {
  case "$1" in
    doks)    echo "$DOKS_NODE_POOL_SIZE" ;;
    uks)     echo "$UKS_NODE_POOL_SIZE" ;;
    gke)     echo "$GKE_NODE_POOL_SIZE" ;;
    ovh_mks) echo "$OVH_MKS_NODE_POOL_SIZE" ;;
    aks)     echo "$AKS_NODE_POOL_SIZE" ;;
    eks)     echo "$EKS_NODE_POOL_SIZE" ;;
    transip) echo "$TRANSIP_NODE_POOL_SIZE" ;;
  esac
}

managed_provider_upper() { printf '%s' "$1" | tr '[:lower:]' '[:upper:]'; }

# Read an optional per-provider env var like MANAGED_UPGRADE_K8S_VERSION_DOKS
# (bash-3.2-safe indirection, so the script still runs on stock macOS bash).
managed_env() {
  local variable_name
  variable_name="${1}_$(managed_provider_upper "$2")"
  eval "printf '%s' \"\${$variable_name:-}\""
}

# How long a new cluster may take to come online.
managed_online_timeout() {
  case "$1" in
    transip) echo "$TRANSIP_ONLINE_TIMEOUT" ;;
    *)       echo "$ONLINE_TIMEOUT" ;;
  esac
}

# The steps only the transip lane adds to the managed lifecycle.
# shellcheck source=systemtest/transip_lane.sh
. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/transip_lane.sh"

# ---------------------------------------------------------------------------
# Opt-in: node-group autoscaling end to end (ANKRA_SYSTEMTEST_AUTOSCALING=1)
# ---------------------------------------------------------------------------
#
# Nothing else exercises node-group autoscaling end to end, which is how
# three production defects shipped unseen (fixed in ankraio/cluster#3557,
# plus #3555 for AWS scale-to-zero): AWS served the Cluster Autoscaler a
# target size of zero and refused every scale-down; the autoscaler saw every
# worker as an unregistered instance on every provider ("N unregistered nodes
# present", "Nodegroup is nil for ..."); and a worker whose Kubernetes join
# was held let each scale-up spawn another billed server. The step drives the
# CLI verbs a customer uses and asserts each of those:
#
#   1. enable autoscaling min 1 / max 2 on the group, from exactly 1 worker
#   2. the cluster-autoscaler Deployment in the ankra namespace is Ready
#   3. the autoscaler's newest main loop reports no registered worker as
#      unregistered (checked at 1 worker, and again at 2)
#   4. two pods that cannot share a node grow the group to 2 workers and
#      both schedule; the group never goes past max_count
#   5. with the pods gone the group shrinks back to 1, never below it
#   6. autoscaling is disabled and the group is left at 1 worker
#
# Any failure after the enable runs as_cleanup: remove the load, disable
# autoscaling, scale the group back to 1 by hand. What that cannot fix, the
# lane's deprovision removes with every other server (the EXIT/INT/TERM trap
# deprovisions on an abort mid-step too), and on AWS the leak check after it
# proves no instance the autoscaler created outlived the cluster.

AS_LOAD_NAME="systest-ca-load"   # the load's stack, manifest and Deployment
AS_LOAD_NAMESPACE="default"
AS_CA_NAMESPACE="ankra"
AS_CA_NAME="cluster-autoscaler"  # fullnameOverride of the platform's CA release
AS_NODE_GROUP_LABEL="ankra.cloud/node-group"
AS_LOG_WINDOW=60                 # seconds of CA log per read: ~6 loops at the 10s scan interval

# jq definitions for the step's reads of `ankra cluster get ... -o json`:
#   cpu_m               a CPU quantity ("2", "1.5", "250m") in millicores
#   labelled            whether any node carries the ankra.cloud/node-group label
#   group_nodes($g)     the group's nodes as {name, ready, provider_id, cpu_m}:
#                       matched by that label, which every Ankra worker
#                       carries - or, when no node carries it, every node
#                       without a control-plane role
#   node_requests($n)   "<millicores requested on node $n> <listing truncated>"
#                       over its non-terminated pods (containers only; pod
#                       overhead and init containers are left out)
# shellcheck disable=SC2016 # a jq program: its $names are jq's, not the shell's
AS_JQ_LIB='
def cpu_m: if . == null then 0
  elif type == "number" then . * 1000
  elif endswith("m") then (.[0:-1] | tonumber)
  else tonumber * 1000 end;
def control_plane: (.metadata.labels // {}) | has("node-role.kubernetes.io/control-plane") or has("node-role.kubernetes.io/master");
def labelled: [.resource_responses[0].items[]? | select(.metadata.labels["ankra.cloud/node-group"] != null)] | length > 0;
def group_nodes($g):
  labelled as $labelled
  | .resource_responses[0].items[]?
  | select(if $labelled then .metadata.labels["ankra.cloud/node-group"] == $g else (control_plane | not) end)
  | {name: .metadata.name,
     ready: ([.status.conditions[]? | select(.type == "Ready") | .status] | first == "True"),
     provider_id: (.spec.providerID // ""),
     cpu_m: (.status.allocatable.cpu | cpu_m | floor)};
def node_requests($n):
  .resource_responses[0] as $r
  | [$r.items[]?
     | select(.spec.nodeName == $n)
     | select((.status.phase // "") as $p | $p != "Succeeded" and $p != "Failed")
     | [.spec.containers[]? | (.resources.requests.cpu // null) | cpu_m] | add // 0]
  | "\(add // 0 | floor) \(($r.total_count // ($r.items | length)) > ($r.items | length))";
'

as_nodes_json() { ank_out cluster get nodes --cluster "$1" -o json; }

# The group's platform worker count ("count" in node-group list: its worker
# records, i.e. what is billed), or empty when unreadable.
as_group_count() {
  ank_out cluster node-group list "$1" -o json \
    | jq -r --arg g "$2" '[.node_groups[]? | select(.name == $g) | .count] | first // empty' 2>/dev/null
}

# "<count> <ready> <nodes>": the platform's worker count, and the group's
# Kubernetes nodes Ready and in total. "?" where a read failed - and for the
# nodes when the listing came back empty, since a self-managed cluster
# always has its control plane: an empty answer is a failed read, not a
# group scaled to zero.
as_group_state() {
  local id="$1" group="$2" count ready="" total=""
  count="$(as_group_count "$id" "$group")"
  read -r ready total <<<"$(as_nodes_json "$id" | jq -r --arg g "$group" "$AS_JQ_LIB
    if ([.resource_responses[0].items[]?] | length) == 0 then \"? ?\"
    else \"\([group_nodes(\$g) | select(.ready)] | length) \([group_nodes(\$g)] | length)\" end" 2>/dev/null)"
  printf '%s %s %s\n' "${count:-?}" "${ready:-?}" "${total:-?}"
}

as_group_names() {
  ank_out cluster node-group list "$1" -o json | jq -r '[.node_groups[]?.name] | join(", ")' 2>/dev/null
}

# Wait until the group's worker count, Ready nodes and nodes all equal want.
as_wait_group() {
  local id="$1" group="$2" want="$3" timeout="$4" deadline count ready total
  deadline=$(( $(date +%s) + timeout ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    read -r count ready total <<<"$(as_group_state "$id" "$group")"
    log "  $group count=$count nodes ready=$ready/$total (want $want)"
    if [ "$count" = "$want" ] && [ "$ready" = "$want" ] && [ "$total" = "$want" ]; then return 0; fi
    sleep "$POLL_INTERVAL"
  done
  return 1
}

# Load pods in a phase ("" = any phase), or empty when unreadable.
as_load_pods() {
  ank_out cluster get pods -n "$AS_LOAD_NAMESPACE" --name "$AS_LOAD_NAME" --cluster "$1" -o json \
    | jq -r --arg p "$AS_LOAD_NAME-" --arg phase "$2" \
        '[.pods[]? | select(.name | startswith($p)) | select($phase == "" or .phase == $phase)] | length' 2>/dev/null
}

# The newest Running autoscaler pod, or empty.
as_ca_pod() {
  ank_out cluster get pods -n "$AS_CA_NAMESPACE" --name "$AS_CA_NAME" --cluster "$1" -o json \
    | jq -r '[.pods[]? | select(.phase == "Running")] | sort_by(.start_time // "") | last | .name // empty' 2>/dev/null
}

# A write the step depends on: daytwo()'s wait-for-idle and 409 retry, but
# returning the CLI's own exit status - daytwo() reports success for any
# answer that is not a 409. Unlike daytwo(), the whole write shares one
# budget of 2 x IDLE_TIMEOUT: every retry waits for the cluster to go idle
# first, so per-attempt waits alone could spend 8 x IDLE_TIMEOUT inside a
# single write on a cluster that never settles.
as_write() {
  local desc="$1" name="$2"; shift 2
  local attempt out rc=1 remaining
  local budget=$(( 2 * IDLE_TIMEOUT ))
  local deadline=$(( $(date +%s) + budget ))
  for attempt in 1 2 3 4 5 6 7 8; do
    remaining=$(( deadline - $(date +%s) ))
    if [ "$remaining" -le 0 ]; then
      log "  $desc gave up: $name stayed busy past the write's ${budget}s budget"
      break
    fi
    if [ "$remaining" -gt "$IDLE_TIMEOUT" ]; then remaining="$IDLE_TIMEOUT"; fi
    wait_idle "$name" "$remaining" || log "  ($name still busy; attempting $desc anyway)"
    out="$(ank_rc "$@")"; rc=$?
    if write_refused_busy "$rc" "$out"; then
      log "  $desc refused while busy, retry $attempt: $(last_line "$out")"
      sleep 20
      continue
    fi
    break
  done
  if write_refused_busy "$rc" "$out"; then
    log "  $desc stayed refused; still running on $name:"
    busy_operations "$name" | while IFS= read -r operation; do log "    $operation"; done
  fi
  printf '%s\n' "$out" | tail -n 4
  return "$rc"
}

# Poll the group's autoscaling settings until they read as wanted:
# "true <min> <max>" when enabled, "false" when disabled. The write is
# asynchronous, so the platform's own read is the confirmation.
as_wait_settings() {
  local id="$1" group="$2" want="$3" deadline got
  deadline=$(( $(date +%s) + DAYTWO_TIMEOUT ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    got="$(ank_out cluster node-group autoscaling get "$id" "$group" -o json \
      | jq -r 'if .enabled then "true \(.min_count) \(.max_count)" else "false" end' 2>/dev/null)"
    if [ "$got" = "$want" ]; then return 0; fi
    log "  $group autoscaling=${got:-unreadable} (want $want)"
    sleep "$POLL_INTERVAL"
  done
  return 1
}

as_wait_ca_ready() {
  local id="$1" deadline state ready want
  deadline=$(( $(date +%s) + AUTOSCALING_CA_READY_TIMEOUT ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    state="$(ank_out cluster get deployments -n "$AS_CA_NAMESPACE" --cluster "$id" -o json \
      | jq -r --arg d "$AS_CA_NAME" '[.resource_responses[0].items[]? | select(.metadata.name == $d)] | first
          | if . == null then "absent" else "\(.status.readyReplicas // 0)/\(.spec.replicas // 1)" end' 2>/dev/null)"
    log "  $AS_CA_NAMESPACE/$AS_CA_NAME ready=${state:-unreadable}"
    case "$state" in
      [0-9]*/[0-9]*)
        ready="${state%%/*}"; want="${state#*/}"
        if [ "$want" -gt 0 ] && [ "$ready" -ge "$want" ]; then return 0; fi
        ;;
    esac
    sleep "$POLL_INTERVAL"
  done
  return 1
}

# Step 3. The autoscaler's newest complete main loop - the lines between the
# last two "Starting main loop" markers - must not report a registered worker
# as unregistered. It logs "<N> unregistered nodes present" (klog v1) only
# when N > 0, so only a bounded loop proves N = 0. The marker is klog v4
# (static_autoscaler.go RunOnce, cluster-autoscaler v1.34.3), and v4 is what
# the platform runs: the cluster-autoscaler chart 9.58.0 the platform profile
# pins defaults extraArgs.v to 4, and the profile's own extraArgs do not set
# v (checked 2026-10-15). Tolerated, and named rather than failed: nodes of
# the group with no spec.providerID, which the platform serves under a
# fallback instance id the autoscaler cannot match to a node (the documented
# fallback of cluster#3557). Polled for AUTOSCALING_IDENTITY_GRACE, since a
# node that has just joined can read as unregistered until the next snapshot,
# and a log read the CLI fails is retried inside the same window. When the
# window ends with no bounded loop to judge - the log never readable, or no
# two markers in it - the assertion is recorded NOT ASSERTED, which fails the
# run: this is the only systemtest assertion covering cluster#3557's identity
# contract, so a run that never made it must not read as all-PASS.
as_assert_ca_identity() {
  local id="$1" group="$2" tag="$3"
  local deadline pod logs="" rc loop unregistered nil_count noid="" noid_count=0 state evidence
  deadline=$(( $(date +%s) + AUTOSCALING_IDENTITY_GRACE ))
  while :; do
    pod="$(as_ca_pod "$id")"
    if [ -z "$pod" ]; then
      state="nopod"; evidence="no Running $AS_CA_NAME pod in $AS_CA_NAMESPACE"
    else
      logs="$(ank_rc cluster logs "$pod" -n "$AS_CA_NAMESPACE" --all-containers --since "$AS_LOG_WINDOW" --follow=false --cluster "$id")"; rc=$?
      if [ "$rc" -ne 0 ]; then
        state="nolog"; evidence="the CLI could not read the log of $pod (ankra cluster logs exit $rc: $(printf '%s\n' "$logs" | tail -n 1))"
      else
        noid="$(as_nodes_json "$id" | jq -r --arg g "$group" "$AS_JQ_LIB [group_nodes(\$g) | select(.provider_id == \"\") | .name] | join(\" \")" 2>/dev/null)"
        noid_count="$(printf '%s\n' "$noid" | wc -w | tr -d ' ')"
        if loop="$(printf '%s\n' "$logs" | awk '/Starting main loop/ { prev = cur; cur = ""; n++; next } { cur = cur $0 "\n" } END { if (n < 2) exit 1; printf "%s", prev }')"; then
          unregistered="$(printf '%s\n' "$loop" | grep -oE '[0-9]+ unregistered nodes present' | tail -n 1 | awk '{print $1}')"
          unregistered="${unregistered:-0}"
          if [ "$unregistered" -le "$noid_count" ]; then
            if [ "$unregistered" -gt 0 ]; then
              pass "$tag: autoscaler registers every worker ($unregistered unregistered = the nodes with no spec.providerID, the documented fallback: $noid)"
            else
              pass "$tag: autoscaler registers every worker (newest loop: none unregistered)"
            fi
            return 0
          fi
          nil_count="$(printf '%s\n' "$loop" | grep -c 'Nodegroup is nil')"
          state="unregistered"
          evidence="newest loop: $unregistered unregistered nodes present, $nil_count 'Nodegroup is nil' lines; nodes without a providerID: ${noid:-none}"
        else
          state="noloop"; evidence="fewer than two 'Starting main loop' markers in the last ${AS_LOG_WINDOW}s of $pod"
        fi
      fi
    fi
    log "  $tag: $evidence"
    if [ "$(date +%s)" -ge "$deadline" ]; then break; fi
    sleep "$POLL_INTERVAL"
  done

  case "$state" in
    unregistered)
      fail "$tag: autoscaler still reports registered workers as unregistered ${AUTOSCALING_IDENTITY_GRACE}s after every worker was Ready ($evidence)"
      printf '%s\n' "$logs" | grep -E 'unregistered nodes present|Nodegroup is nil' | tail -n 10 | sed 's/^/    /'
      ;;
    nolog)
      unasserted "$tag: autoscaler registers every worker - the $AS_CA_NAME log stayed unreadable for ${AUTOSCALING_IDENTITY_GRACE}s ($evidence)"
      ;;
    noloop)
      # No loop to bound the newest count. A count past the tolerance
      # anywhere in the window is still evidence of the defect; its absence
      # proves nothing, so the assertion was not made. At the chart's v4 the
      # markers come every scan interval (10s), so a 60s window without two
      # of them means a restarted autoscaler, a stalled main loop, or a
      # verbosity lowered in the add-on's values.
      unregistered="$(printf '%s\n' "$logs" | grep -oE '[0-9]+ unregistered nodes present' | tail -n 1 | awk '{print $1}')"
      if [ -n "$unregistered" ] && [ "$unregistered" -gt "$noid_count" ]; then
        fail "$tag: autoscaler reports $unregistered unregistered nodes with ${noid_count} node(s) lacking a providerID (${noid:-none})"
      else
        unasserted "$tag: autoscaler registers every worker - $evidence for ${AUTOSCALING_IDENTITY_GRACE}s, so no complete main loop to judge (a restarted or stalled autoscaler, or a klog verbosity below the chart's default v4 in the add-on's values)"
      fi
      ;;
    *)
      fail "$tag: autoscaler identity ($evidence)"
      ;;
  esac
  return 0
}

# CPU request (millicores) for each of the two load pods: 90% of what the
# group's worker has not already promised to its pods. One pod then fits
# beside what the worker runs; the second cannot (two of them need 180% of
# that), so it stays Pending until the autoscaler adds a node - where it
# fits, a fresh node carrying only DaemonSet pods, which the worker already
# counts in its requests. Required pod anti-affinity keeps one pod per node
# on top, so even a mis-sized request leaves exactly one pod Pending, not
# two (two would need a third node, past max 2). Logs go to stderr: stdout
# is the value.
as_load_cpu() {
  local id="$1" group="$2" node alloc used truncated pods_json free cpu
  if [ -n "$AUTOSCALING_LOAD_CPU_MILLICORES" ]; then
    log "  load sizing: AUTOSCALING_LOAD_CPU_MILLICORES=${AUTOSCALING_LOAD_CPU_MILLICORES}m per pod" >&2
    printf '%s\n' "$AUTOSCALING_LOAD_CPU_MILLICORES"
    return 0
  fi
  read -r node alloc <<<"$(as_nodes_json "$id" | jq -r --arg g "$group" "$AS_JQ_LIB [group_nodes(\$g) | select(.ready)] | first | \"\(.name) \(.cpu_m)\"" 2>/dev/null)"
  case "$alloc" in ''|*[!0-9]*) log "  load sizing: no Ready node of $group to size against" >&2; return 1 ;; esac
  if ! pods_json="$(ank_out cluster get resources Pod -A --cluster "$id" -o json)"; then
    log "  load sizing: could not list the cluster's pods" >&2; return 1
  fi
  read -r used truncated <<<"$(printf '%s' "$pods_json" | jq -r --arg n "$node" "$AS_JQ_LIB node_requests(\$n)" 2>/dev/null)"
  case "$used" in ''|*[!0-9]*) log "  load sizing: could not read the CPU requested on $node" >&2; return 1 ;; esac
  if [ "$truncated" = "true" ]; then
    cpu=$(( alloc / 10 ))
    log "  load sizing: the pod listing is truncated, so $node's free CPU is unknown: ${cpu}m per pod (10% of ${alloc}m); anti-affinity keeps the second pod off the first one's node" >&2
  else
    free=$(( alloc - used )); cpu=$(( free * 9 / 10 ))
    log "  load sizing: $node allocatable ${alloc}m, requested ${used}m, free ${free}m -> ${cpu}m per pod" >&2
  fi
  if [ "$cpu" -lt 50 ]; then
    log "  load sizing: ${cpu}m leaves no room for a load pod on $node" >&2; return 1
  fi
  printf '%s\n' "$cpu"
}

# The ImportCluster document the load is staged from: one stack holding one
# Deployment of two pause pods, each requesting $cpu millicores, pinned to
# the group's nodes (by its label, or off the control plane when no node
# carries it) and kept one per node by required anti-affinity.
as_load_import() {
  local cluster_name="$1" group="$2" cpu="$3" labelled="$4" node_terms
  if [ "$labelled" = "true" ]; then
    node_terms="                              - key: $AS_NODE_GROUP_LABEL
                                operator: In
                                values: [\"$group\"]"
  else
    node_terms="                              - key: node-role.kubernetes.io/control-plane
                                operator: DoesNotExist
                              - key: node-role.kubernetes.io/master
                                operator: DoesNotExist"
  fi
  cat <<EOF
apiVersion: v1
kind: ImportCluster
metadata:
  name: $cluster_name
spec:
  stacks:
    - name: $AS_LOAD_NAME
      manifests:
        - name: $AS_LOAD_NAME
          namespace: $AS_LOAD_NAMESPACE
          parents: []
          manifest: |
            apiVersion: apps/v1
            kind: Deployment
            metadata:
              name: $AS_LOAD_NAME
              namespace: $AS_LOAD_NAMESPACE
              labels:
                app.kubernetes.io/name: $AS_LOAD_NAME
                app.kubernetes.io/part-of: ankra-systemtest
            spec:
              replicas: 2
              selector:
                matchLabels:
                  app.kubernetes.io/name: $AS_LOAD_NAME
              template:
                metadata:
                  labels:
                    app.kubernetes.io/name: $AS_LOAD_NAME
                spec:
                  terminationGracePeriodSeconds: 0
                  affinity:
                    nodeAffinity:
                      requiredDuringSchedulingIgnoredDuringExecution:
                        nodeSelectorTerms:
                          - matchExpressions:
$node_terms
                    podAntiAffinity:
                      requiredDuringSchedulingIgnoredDuringExecution:
                        - labelSelector:
                            matchLabels:
                              app.kubernetes.io/name: $AS_LOAD_NAME
                          topologyKey: kubernetes.io/hostname
                  containers:
                    - name: pause
                      image: registry.k8s.io/pause:3.10
                      resources:
                        requests:
                          cpu: ${cpu}m
                          memory: 16Mi
EOF
}

# Remove the load: the stack (which removes its Deployment), then the
# Deployment directly in case the stack delete did not take. Idempotent:
# a stack or Deployment that is already gone is not an error here.
as_delete_load() {
  local name="$1" id="$2"
  as_write "load stack delete" "$name" cluster stacks delete "$AS_LOAD_NAME" --yes --cluster "$id" \
    || log "  (deleting stack $AS_LOAD_NAME did not succeed; deleting the Deployment directly)"
  ank_rc cluster delete deployment "$AS_LOAD_NAME" -n "$AS_LOAD_NAMESPACE" --yes --cluster "$id" >/dev/null || true
}

as_diagnostics() {
  local id="$1" pod
  log "  diagnostics: node groups"
  ank cluster node-group list "$id" | sed 's/^/    /'
  log "  diagnostics: load pods"
  ank cluster get pods -n "$AS_LOAD_NAMESPACE" --name "$AS_LOAD_NAME" --cluster "$id" | sed 's/^/    /'
  pod="$(as_ca_pod "$id")"
  if [ -n "$pod" ]; then
    log "  diagnostics: newest scaling and node-identity lines of $pod"
    ank cluster logs "$pod" -n "$AS_CA_NAMESPACE" --all-containers --tail 400 --follow=false --cluster "$id" \
      | grep -iE 'scale.?up|scale.?down|unregistered|nodegroup is nil|unneeded|increase|delete|error|fail' \
      | tail -n 25 | sed 's/^/    /'
  fi
}

# Step 4: stage and deploy the load, then wait for the group to reach 2
# Ready workers with both load pods Running. The worker count never passing
# max 2 is asserted on every poll (the held-join defect let each scale-up
# spawn another billed server).
as_scale_up() {
  local name="$1" id="$2" group="$3" tag="$4"
  local cpu file labelled start deadline count="?" ready="?" total="?" running="?" pending="?" max_seen=1 value
  if ! cpu="$(as_load_cpu "$id" "$group")"; then
    fail "$tag load sizing (see the load sizing line above)"; return 1
  fi
  labelled="$(as_nodes_json "$id" | jq -r "$AS_JQ_LIB labelled" 2>/dev/null)"
  file="$WORKDIR/autoscaling-load.$id.yaml"
  as_load_import "$name" "$group" "$cpu" "$labelled" > "$file"
  log "  load: $AS_LOAD_NAMESPACE/$AS_LOAD_NAME, 2 pods x ${cpu}m CPU, one per node (stack $AS_LOAD_NAME, from $file)"
  if ! as_write "load draft" "$name" cluster draft -f "$file"; then
    fail "$tag load (ankra cluster draft refused the $AS_LOAD_NAME stack)"; return 1
  fi
  if ! as_write "load deploy" "$name" cluster stacks deploy-draft "$AS_LOAD_NAME" --cluster "$id"; then
    fail "$tag load (ankra cluster stacks deploy-draft refused the $AS_LOAD_NAME stack)"; return 1
  fi
  start=$(date +%s); deadline=$(( start + AUTOSCALING_SCALE_UP_TIMEOUT ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    read -r count ready total <<<"$(as_group_state "$id" "$group")"
    running="$(as_load_pods "$id" Running)"; pending="$(as_load_pods "$id" Pending)"
    log "  $group count=$count nodes ready=$ready/$total load running=${running:-?} pending=${pending:-?} (want 2, 2/2, 2)"
    for value in "$count" "$total"; do
      case "$value" in ''|*[!0-9]*) ;; *) if [ "$value" -gt "$max_seen" ]; then max_seen="$value"; fi ;; esac
    done
    if [ "$max_seen" -gt 2 ]; then
      fail "$tag max_count did not bind: $group reached $max_seen workers/nodes with max 2"
      as_diagnostics "$id"
      return 1
    fi
    if [ "$count" = 2 ] && [ "$ready" = 2 ] && [ "$total" = 2 ] && [ "$running" = 2 ]; then
      pass "$tag scale-up 1->2 under pending pods, both scheduled ($(( $(date +%s) - start ))s)"
      return 0
    fi
    sleep "$POLL_INTERVAL"
  done
  fail "$tag scale-up did not finish in ${AUTOSCALING_SCALE_UP_TIMEOUT}s (count=$count nodes ready=$ready/$total load running=${running:-?} pending=${pending:-?})"
  as_diagnostics "$id"
  return 1
}

# Step 5: remove the load and wait for the autoscaler to shrink the group
# back to 1 - asserting on every poll that it never goes below min 1.
as_scale_down() {
  local name="$1" id="$2" group="$3" tag="$4"
  local start deadline count="?" ready="?" total="?" pods="?" reissued=0
  as_delete_load "$name" "$id"
  start=$(date +%s); deadline=$(( start + AUTOSCALING_SCALE_DOWN_TIMEOUT ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    read -r count ready total <<<"$(as_group_state "$id" "$group")"
    pods="$(as_load_pods "$id" "")"
    log "  $group count=$count nodes ready=$ready/$total load pods=${pods:-?} (want 1, 1/1, 0)"
    if [ "$count" = 0 ] || [ "$total" = 0 ]; then
      fail "$tag min_count did not bind: $group reached count=$count nodes=$total with min 1"
      as_diagnostics "$id"
      return 1
    fi
    if [ "${pods:-?}" != 0 ] && [ "$reissued" = 0 ] && [ $(( $(date +%s) - start )) -ge 300 ]; then
      log "  load pods still present after 300s; deleting the Deployment directly"
      ank_rc cluster delete deployment "$AS_LOAD_NAME" -n "$AS_LOAD_NAMESPACE" --yes --cluster "$id" >/dev/null || true
      reissued=1
    fi
    if [ "$count" = 1 ] && [ "$ready" = 1 ] && [ "$total" = 1 ] && [ "$pods" = 0 ]; then
      pass "$tag scale-down 2->1 after the load left ($(( $(date +%s) - start ))s)"
      return 0
    fi
    sleep "$POLL_INTERVAL"
  done
  fail "$tag scale-down did not finish in ${AUTOSCALING_SCALE_DOWN_TIMEOUT}s (count=$count nodes ready=$ready/$total load pods=${pods:-?})"
  as_diagnostics "$id"
  return 1
}

# Undo whatever the step left: the load, autoscaling, a second worker.
as_cleanup() {
  local name="$1" id="$2" group="$3" tag="$4" count
  log "  $tag cleanup: removing the load, disabling autoscaling, returning $group to 1 worker"
  as_delete_load "$name" "$id"
  as_write "autoscaling disable (cleanup)" "$name" cluster node-group autoscaling set "$id" "$group" --enabled=false \
    || log "  (cleanup: disabling autoscaling on $group was refused)"
  count="$(as_group_count "$id" "$group")"
  if [ "$count" = 1 ]; then return 0; fi
  as_write "scale $group to 1 (cleanup)" "$name" cluster node-group scale "$id" "$group" 1 \
    || log "  (cleanup: scaling $group to 1 was refused)"
  if as_wait_group "$id" "$group" 1 "$DAYTWO_TIMEOUT"; then
    log "  cleanup: $group is back at 1 worker"
  else
    fail "$tag cleanup could not return $group to 1 worker (count/ready/nodes: $(as_group_state "$id" "$group")); the deprovision removes it with the cluster"
  fi
}

# The opt-in step itself, called by each Ankra-managed lane just before its
# deprovision. Records a SKIP when not opted in, so a run's results say that
# autoscaling was not exercised.
run_autoscaling_step() {
  local name="$1" id="$2" label="$3"
  local tag="$label autoscaling" group="$AUTOSCALING_NODE_GROUP" count
  if [ "$ANKRA_SYSTEMTEST_AUTOSCALING" != "1" ]; then
    skip "$tag (opt-in: ANKRA_SYSTEMTEST_AUTOSCALING=1)"
    return 0
  fi
  log "autoscaling step on $name: node group $group, min 1 / max 2"

  # Baseline: exactly one Ready worker, so max 2 leaves room for exactly one
  # scale-up and the end state can be compared with the start.
  if ! as_wait_group "$id" "$group" 1 "$DAYTWO_TIMEOUT"; then
    fail "$tag baseline ($group is not at exactly 1 Ready worker; count/ready/nodes: $(as_group_state "$id" "$group"); node groups: $(as_group_names "$id"); set AUTOSCALING_NODE_GROUP to pick another)"
    return 0
  fi

  # 1. Enable.
  if ! as_write "autoscaling enable" "$name" cluster node-group autoscaling set "$id" "$group" --enabled=true --min 1 --max 2; then
    fail "$tag enable (the write was refused)"
    as_cleanup "$name" "$id" "$group" "$tag"; return 0
  fi
  if ! as_wait_settings "$id" "$group" "true 1 2"; then
    fail "$tag enable (the settings did not read back as enabled, min 1, max 2)"
    as_cleanup "$name" "$id" "$group" "$tag"; return 0
  fi
  pass "$tag enabled on $group (min 1, max 2)"

  # 2. The autoscaler the first enable installs is Ready.
  if ! as_wait_ca_ready "$id"; then
    fail "$tag $AS_CA_NAMESPACE/$AS_CA_NAME not Ready within ${AUTOSCALING_CA_READY_TIMEOUT}s"
    as_cleanup "$name" "$id" "$group" "$tag"; return 0
  fi
  pass "$tag $AS_CA_NAMESPACE/$AS_CA_NAME Ready"

  # 3. It registers the worker it has.
  as_assert_ca_identity "$id" "$group" "$tag at 1 worker"

  # 4. Scale-up under pending pods, and the new worker is registered too.
  if ! as_scale_up "$name" "$id" "$group" "$tag"; then
    as_cleanup "$name" "$id" "$group" "$tag"; return 0
  fi
  as_assert_ca_identity "$id" "$group" "$tag at 2 workers"

  # 5. Scale-down once the load is gone.
  if ! as_scale_down "$name" "$id" "$group" "$tag"; then
    as_cleanup "$name" "$id" "$group" "$tag"; return 0
  fi

  # 6. Disable, and nothing extra is left running.
  if ! as_write "autoscaling disable" "$name" cluster node-group autoscaling set "$id" "$group" --enabled=false \
     || ! as_wait_settings "$id" "$group" "false"; then
    fail "$tag disable"
    as_cleanup "$name" "$id" "$group" "$tag"; return 0
  fi
  pass "$tag disabled on $group"
  count="$(as_group_count "$id" "$group")"
  if [ "$count" = 1 ]; then
    pass "$tag left $group at 1 worker (no extra billed server)"
  else
    fail "$tag left $group at count=${count:-unreadable}, want 1"
    as_cleanup "$name" "$id" "$group" "$tag"
  fi
  return 0
}

# ---------------------------------------------------------------------------
# Full lifecycle for one provider
# ---------------------------------------------------------------------------

run_provider() {
  local provider="$1" distribution="$2"
  local name="${NAME_PREFIX}-${provider}-${distribution}-${RUN_ID}"
  local label="$provider/$distribution"
  local id target plan out

  section "$label :: $name"

  if [ "$provider" = hetzner ] && [ -z "$HETZNER_LOCATION" ]; then
    local picked
    if ! picked="$(pick_hetzner_location)"; then
      fail "$label create ($picked)"
      return
    fi
    HETZNER_LOCATION="$picked"
    log "hetzner location: $HETZNER_LOCATION (offers every type this lane uses right now)"
  fi

  # 1. Create (capture the printed "Cluster ID: <uuid>")
  log "creating $name (distribution=$distribution) ..."
  out="$(create_cluster "$provider" "$name" "$distribution")"
  printf '%s\n' "$out"
  id="$(printf '%s' "$out" | awk -F'Cluster ID:' '/Cluster ID:/{gsub(/[ \t]/,"",$2); print $2; exit}')"
  if [ -z "$id" ]; then fail "$label create ($(create_failure_reason "$out"))"; return; fi
  register_cluster "$name" "$id"
  pass "$label create submitted (id=$id)"

  # 2. Online + nodes
  if wait_for_online "$name" "$ONLINE_TIMEOUT"; then pass "$label online"; else fail "$label did not reach online"; return; fi
  if wait_for_nodes "$name" 2 "$DAYTWO_TIMEOUT"; then pass "$label nodes Ready (cp+worker)"; else fail "$label nodes not Ready"; fi

  # 3. Stacks
  if wait_for_addons "$name" 4 "$ADDONS_TIMEOUT"; then pass "$label stacks up (CCM/CSI/Traefik/cert-manager)"; else fail "$label stacks did not reach up"; fi

  # 4. Scale up / down (generic, provider-auto-detecting verbs)
  if daytwo "scale up" "$name" scale "$id" 3 && wait_for_nodes "$name" 4 "$DAYTWO_TIMEOUT"; then
    pass "$label scale up 1->3"; else fail "$label scale up"; fi
  if daytwo "scale down" "$name" scale "$id" 1 && wait_for_nodes "$name" 2 "$DAYTWO_TIMEOUT"; then
    pass "$label scale down 3->1"; else fail "$label scale down"; fi

  # 5. Node group add / delete
  if daytwo "ng add" "$name" node-group add "$id" --name pool-b --instance-type "$(ng_instance_type "$provider")" --count 2 \
     && wait_for_nodes "$name" 4 "$DAYTWO_TIMEOUT" && node_group_present "$name" "$id" pool-b; then
    pass "$label node-group add"; else fail "$label node-group add"; fi
  if daytwo "ng delete" "$name" node-group delete "$id" pool-b --yes \
     && wait_for_nodes "$name" 2 "$DAYTWO_TIMEOUT"; then
    pass "$label node-group delete"; else fail "$label node-group delete"; fi

  # 6. K8s upgrade (uses the matching k3s/kubeadm version listing). Passes on
  # the upgrade operation's success and both kubelets (cp + the one worker
  # left after step 5) at the target.
  target="$(pick_upgrade_target "$name" "$distribution")"
  if [ -z "$target" ]; then
    fail "$label k8s upgrade (no target version listed)"
  else
    assert_k8s_upgrade "$label" "$name" "$id" "$target" 2
  fi

  # 7. Instance resize. Passes on the resize operation's success (or the
  # change landing anyway after a retried failure) and every default-group
  # node showing the new type: its instance-type label on Hetzner and
  # UpCloud, which re-stamp it, its capacity on DigitalOcean and OVH, which
  # resize in place and keep the label the node joined with (resize_reading).
  # A genuine refusal, a parked or failed operation nothing lands, or nodes
  # left as they were stay a FAIL.
  plan="$(bigger_plan "$provider")"
  local reason=""
  if [ "$provider" = hetzner ] && reason="$(hetzner_resize_stock_gap "$plan" "$HETZNER_LOCATION")"; then
    # Stock left the location since create: a provider gap, not the platform's.
    skip "$label instance resize default -> $plan (${reason}; a provider stock gap, not a platform failure)"
  else
    assert_resize "$label" "$name" "$id" default "$plan" "$provider"
  fi

  # 7b. Node-group autoscaling end to end (opt-in: ANKRA_SYSTEMTEST_AUTOSCALING=1;
  # records a SKIP otherwise). Last before the deprovision, so a failure in it
  # cannot leave a second worker under the steps above.
  run_autoscaling_step "$name" "$id" "$label"

  # 8. Deprovision -> removed (with a bounded force-deprovision fallback on stall)
  # Let running reconciles (e.g. the resize's server replacement) settle first:
  # a deprovision submitted mid-reconcile computes its teardown plan against an
  # incomplete resource set and can strand the late-registered server after the
  # credential is already deleted.
  wait_idle "$name" "$IDLE_TIMEOUT" || log "  ($name still busy; deprovisioning anyway)"
  log "deprovisioning $name ..."
  ank cluster deprovision "$id" "${DEPROVISION_CONSENT[@]}" | tail -2
  if wait_for_removed "$name" "$DEPROVISION_TIMEOUT"; then
    pass "$label deprovision -> deleted_at"
  else
    log "  $name deprovision stalled after ${DEPROVISION_TIMEOUT}s; attempting bounded force-deprovision fallback"
    ank cluster deprovision "$id" --force "${DEPROVISION_CONSENT[@]}" | tail -2 || true
    if wait_for_removed "$name" "$DEPROVISION_FORCE_TIMEOUT"; then
      pass "$label deprovision -> deleted_at (after force fallback)"
    else
      fail "$label deprovision did not complete (even after force fallback)"
    fi
  fi
}

# ---------------------------------------------------------------------------
# Full lifecycle for one cloud-managed provider
# ---------------------------------------------------------------------------

run_managed_provider() {
  local provider="$1"
  local slug; slug="$(printf '%s' "$provider" | tr '_' '-')"
  local name="${NAME_PREFIX}-${slug}-${RUN_ID}"
  local label="managed/$provider"
  local id out size target create_version
  size="$(managed_node_pool_size "$provider")"

  section "$label :: $name"

  # 0. TransIP only: remove an earlier run's leftovers, pick the versions.
  create_version="$(managed_env MANAGED_CREATE_K8S_VERSION "$provider")"
  target="$(managed_env MANAGED_UPGRADE_K8S_VERSION "$provider")"
  if [ "$provider" = "transip" ]; then
    transip_sweep "$label" || true
    if [ -z "$create_version" ] && [ -z "$target" ]; then
      if ! transip_pick_versions; then fail "$label versions: TransIP's Kubernetes versions could not be listed"; return; fi
      create_version="$TRANSIP_CREATE_VERSION"
      log "versions from TransIP's list: create on $create_version, upgrade to ${TRANSIP_UPGRADE_VERSION:-nothing newer}"
    fi
  fi

  # 1. Create (capture the printed "Cluster ID: <uuid>")
  local gitops_args=()
  if [ -n "$GITOPS_CREDENTIAL_NAME" ] && [ -n "$GITOPS_REPOSITORY" ]; then
    gitops_args=(--gitops-credential-name "$GITOPS_CREDENTIAL_NAME" --gitops-repository "$GITOPS_REPOSITORY" --gitops-branch "$GITOPS_BRANCH")
  fi
  local version_args=()
  if [ -n "$create_version" ]; then
    version_args=(--kubernetes-version "$create_version")
  fi
  log "creating managed $name ..."
  out="$(ank cluster managed create --provider "$provider" --name "$name" \
    --credential-id "$(managed_credential_id "$provider")" \
    --location "$(managed_location "$provider")" \
    --node-pool-name workers --node-pool-size "$size" --node-pool-count 1 \
    "${version_args[@]}" "${gitops_args[@]}")"
  printf '%s\n' "$out"
  id="$(printf '%s' "$out" | awk -F'Cluster ID:' '/Cluster ID:/{gsub(/[ \t]/,"",$2); print $2; exit}')"
  if [ -z "$id" ]; then fail "$label create ($(create_failure_reason "$out"))"; return; fi
  register_cluster "$name" "$id" "$provider"
  pass "$label create submitted (id=$id)"

  # 2. Online + nodes (managed control planes are provider-hosted, so only the
  # node pool's workers appear as nodes).
  if wait_for_online "$name" "$(managed_online_timeout "$provider")"; then pass "$label online"; else fail "$label did not reach online"; return; fi
  if wait_for_nodes "$name" 1 "$DAYTWO_TIMEOUT"; then pass "$label nodes Ready (worker pool)"; else fail "$label nodes not Ready"; fi
  if [ "$provider" = "transip" ]; then
    transip_remember_cluster "$id" || log "  ($name: the platform does not name the cluster at TransIP)"
  fi

  # 3. Node pool scale up / down
  if daytwo "node-pool scale up" "$name" managed node-pool scale "$id" workers --provider "$provider" --count 3 \
     && wait_for_nodes "$name" 3 "$DAYTWO_TIMEOUT"; then
    pass "$label node-pool scale up 1->3"; else fail "$label node-pool scale up"; fi
  if daytwo "node-pool scale down" "$name" managed node-pool scale "$id" workers --provider "$provider" --count 1 \
     && wait_for_nodes "$name" 1 "$DAYTWO_TIMEOUT"; then
    pass "$label node-pool scale down 3->1"; else fail "$label node-pool scale down"; fi

  # 4. Node pool add / delete
  if daytwo "node-pool add" "$name" managed node-pool add "$id" --provider "$provider" --name pool-b --size "$size" --count 2 \
     && wait_for_nodes "$name" 3 "$DAYTWO_TIMEOUT"; then
    pass "$label node-pool add"; else fail "$label node-pool add"; fi
  if daytwo "node-pool delete" "$name" managed node-pool delete "$id" pool-b --provider "$provider" --yes \
     && wait_for_nodes "$name" 1 "$DAYTWO_TIMEOUT"; then
    pass "$label node-pool delete"; else fail "$label node-pool delete"; fi

  # 5. K8s upgrade (explicit target only, so without one the step is a SKIP;
  # the transip lane picked its own from TransIP's list). Passes on the
  # success of the managed_k8s_upgrade operation the answer names, then the
  # version.
  target="$(managed_env MANAGED_UPGRADE_K8S_VERSION "$provider")"
  [ "$provider" != "transip" ] || target="${target:-$TRANSIP_UPGRADE_VERSION}"
  if [ -n "$target" ]; then
    assert_managed_upgrade "$label" "$name" "$id" "$provider" "$target"
  else
    skip "$label k8s upgrade (MANAGED_UPGRADE_K8S_VERSION_$(managed_provider_upper "$provider") not set)"
  fi

  # 5b. TransIP only: disconnect, import, and delete what the import made. An
  # imported cluster is deleted at TransIP only with --force.
  local -a delete_flags=(--yes)
  if [ "$provider" = "transip" ]; then
    transip_import_step "$label" "$name" "$id"
    if [ -z "$TRANSIP_CLUSTER_ID" ]; then
      # Disconnected and not imported again: only the sweep can delete it.
      transip_sweep "$label" || true
      transip_assert_nothing_left "$label"
      return
    fi
    name="$TRANSIP_CLUSTER_NAME"; id="$TRANSIP_CLUSTER_ID"
    delete_flags=(--force --yes)
  fi

  # 6. Delete -> removed (with a bounded force fallback on stall)
  log "deleting managed $name ..."
  ank cluster managed delete "$id" --provider "$provider" "${delete_flags[@]}" | tail -2
  if wait_for_removed "$name" "$DEPROVISION_TIMEOUT"; then
    pass "$label delete -> removed"
  else
    log "  $name delete stalled after ${DEPROVISION_TIMEOUT}s; attempting bounded force-delete fallback"
    ank cluster managed delete "$id" --provider "$provider" --force --yes | tail -2 || true
    if wait_for_removed "$name" "$DEPROVISION_FORCE_TIMEOUT"; then
      pass "$label delete -> removed (after force fallback)"
    else
      fail "$label delete did not complete (even after force fallback)"
    fi
  fi

  # 7. TransIP only: nothing of the run is left in the account.
  if [ "$provider" = "transip" ]; then transip_assert_nothing_left "$label"; fi
}

# wait_until_version reads the version the platform records for the cluster
# (`cluster list` KUBEVERSION). That is the requested version from the moment
# an upgrade is accepted, so it proves nothing on its own: only the managed
# upgrade uses it, after its operation ended in success (assert_managed_upgrade).
wait_until_version() {
  local name="$1" want="$2" timeout="$3" deadline cur
  deadline=$(( $(date +%s) + timeout ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    cur="$(cluster_version "$name")"
    log "  $name version=$cur (want ~$want)"
    case "$cur" in *"$want"*) return 0;; esac
    sleep "$POLL_INTERVAL"
  done
  return 1
}

# dump_node_group_state logs what the platform recorded when a resize did not
# land: the node groups and the cluster's latest operations, failed ones
# included. A resize the provider refused after the CLI's 202 shows as a
# failed node_group_write operation with the provider's reason; a timeout with
# neither a failed nor a running operation means the platform recorded nothing
# (ankra-mw9qji: a cpx32 resize in fsn1 was accepted, refused for stock, and
# the 15-minute poll showed no trace of why).
dump_node_group_state() {
  local name="$1" id="$2" group="$3"
  log "  $name $group resize did not land; node groups:"
  select_cluster "$name"
  ank cluster node-group list "$id" 2>&1 | while IFS= read -r line; do log "    $line"; done
  log "  $name latest operations (newest first):"
  ank cluster operations list --limit 8 2>&1 | while IFS= read -r line; do log "    $line"; done
  log "  $name failed operations:"
  ank cluster operations list --failed --limit 5 2>&1 | while IFS= read -r line; do log "    $line"; done
}

# ---------------------------------------------------------------------------
# Preflight + main
# ---------------------------------------------------------------------------

# Cost gate: this test provisions REAL, billable cloud infrastructure across up
# to three providers and only tears it down at the end (or on cleanup). Require
# an explicit opt-in so it is never run by accident in CI or by a stray invocation.
confirm_cost() {
  cat >&2 <<'WARNING'

  ############################################################################
  #  WARNING: REAL, BILLABLE CLOUD INFRASTRUCTURE                            #
  #                                                                          #
  #  This system test provisions actual servers, load balancers, networks   #
  #  and volumes on Hetzner / OVH / UpCloud / DigitalOcean (and EC2 plus a  #
  #  VPC/NAT in your AWS account when aws is selected) plus provider-native #
  #  managed clusters                                                        #
  #  (DOKS / UKS / GKE / OVH MKS / AKS / EKS / TransIP) and                  #
  #  runs a multi-step lifecycle (create, scale, node-groups/pools, k8s      #
  #  upgrade, resize, deprovision). A full run can take ~2 hours and WILL    #
  #  incur charges. Clusters are deprovisioned at the end and on abort, but  #
  #  a crash of this script can still leave paid resources running --        #
  #  verify afterwards.                                                      #
  #                                                                          #
  #  Set ANKRA_SYSTEMTEST_CONFIRM=yes to acknowledge and proceed.           #
  ############################################################################

WARNING
  if [ "${ANKRA_SYSTEMTEST_CONFIRM:-}" != "yes" ]; then
    die "refusing to run without confirmation: export ANKRA_SYSTEMTEST_CONFIRM=yes to proceed"
  fi
}

# ---------------------------------------------------------------------------
# Provider lanes: what each selected provider needs, and which can run
# ---------------------------------------------------------------------------

# Print, one per line, the settings a lane is missing; no output means the
# lane is configured. Presence only: whether a present value works is the
# run's question, and a present-but-wrong value keeps failing loudly there.
#
#   every lane      ANKRA_API_TOKEN (or a saved login in $BASE_CONFIG)
#   hetzner, ovh,   SSH_KEY_CREDENTIAL_ID + <PROVIDER>_CREDENTIAL_ID
#   upcloud,
#   digitalocean
#   aws             SSH_KEY_CREDENTIAL_ID + AWS_CREDENTIAL_ID (or AWS_ROLE_ARN +
#                   AWS_EXTERNAL_ID) + an AWS CLI credential source for the
#                   leak check (AWS_ACCESS_KEY_ID + AWS_SECRET_ACCESS_KEY, or
#                   see aws_cli_credentials_configured)
#   doks, uks,      DOKS/UKS/OVH_MKS_CREDENTIAL_ID, which default to
#   ovh_mks         DIGITALOCEAN/UPCLOUD/OVH_CREDENTIAL_ID - the name a skip
#                   reports, since that is the one CI maps
#   gke, aks, eks,  GKE/AKS/EKS/TRANSIP_CREDENTIAL_ID
#   transip
lane_missing_config() {
  local family="$1" provider="$2" p="$ANKRA_SYSTEMTEST_CONFIG_PREFIX"
  if [ -z "${ANKRA_API_TOKEN:-}" ] && [ ! -f "$BASE_CONFIG" ]; then
    echo "${p}ANKRA_API_TOKEN"
  fi
  if [ "$family" = "managed" ]; then
    case "$provider" in
      doks)    [ -n "$DOKS_CREDENTIAL_ID" ] || echo "${p}DIGITALOCEAN_CREDENTIAL_ID" ;;
      uks)     [ -n "$UKS_CREDENTIAL_ID" ] || echo "${p}UPCLOUD_CREDENTIAL_ID" ;;
      ovh_mks) [ -n "$OVH_MKS_CREDENTIAL_ID" ] || echo "${p}OVH_CREDENTIAL_ID" ;;
      *)       [ -n "$(managed_credential_id "$provider")" ] || echo "${p}$(managed_provider_upper "$provider")_CREDENTIAL_ID" ;;
    esac
    return 0
  fi
  [ -n "$SSH_KEY_CREDENTIAL_ID" ] || echo "${p}SSH_KEY_CREDENTIAL_ID"
  case "$provider" in
    hetzner)      [ -n "$HETZNER_CREDENTIAL_ID" ] || echo "${p}HETZNER_CREDENTIAL_ID" ;;
    ovh)          [ -n "$OVH_CREDENTIAL_ID" ] || echo "${p}OVH_CREDENTIAL_ID" ;;
    upcloud)      [ -n "$UPCLOUD_CREDENTIAL_ID" ] || echo "${p}UPCLOUD_CREDENTIAL_ID" ;;
    digitalocean) [ -n "$DIGITALOCEAN_CREDENTIAL_ID" ] || echo "${p}DIGITALOCEAN_CREDENTIAL_ID" ;;
    aws)
      if [ -z "$AWS_CREDENTIAL_ID" ] && { [ -z "$AWS_ROLE_ARN" ] || [ -z "$AWS_EXTERNAL_ID" ]; }; then
        echo "${p}AWS_CREDENTIAL_ID (or ${p}AWS_ROLE_ARN + ${p}AWS_EXTERNAL_ID)"
      fi
      if ! aws_cli_credentials_configured; then
        [ -n "${AWS_ACCESS_KEY_ID:-}" ] || echo "${p}AWS_ACCESS_KEY_ID"
        [ -n "${AWS_SECRET_ACCESS_KEY:-}" ] || echo "${p}AWS_SECRET_ACCESS_KEY"
      fi
      ;;
  esac
  return 0
}

# Join newline-separated text into one ", "-separated line.
join_lines() {
  local line out="" saved_ifs="$IFS"
  IFS="$NL"
  for line in $1; do
    [ -n "$line" ] && out="${out:+$out, }$line"
  done
  IFS="$saved_ifs"
  printf '%s' "$out"
}

# Plan one lane: 0 when it can run; otherwise record the skip (log line,
# result line, summary row, the settings it lacks) and return 1.
plan_lane() {
  local family="$1" provider="$2" lane="$2" family_label="Ankra-managed" missing reason item saved_ifs
  if [ "$family" = "managed" ]; then lane="managed/$provider"; family_label="cloud-managed"; fi
  LANES_REQUESTED=$((LANES_REQUESTED + 1))
  missing="$(lane_missing_config "$family" "$provider")"
  if [ -z "$missing" ]; then
    LANE_TABLE="${LANE_TABLE}| \`$lane\` | $family_label | runs | |$NL"
    return 0
  fi
  LANES_SKIPPED=$((LANES_SKIPPED + 1))
  saved_ifs="$IFS"; IFS="$NL"
  for item in $missing; do
    case "$NL$LANES_MISSING" in
      *"$NL$item$NL"*) ;;
      *) LANES_MISSING="$LANES_MISSING$item$NL" ;;
    esac
  done
  IFS="$saved_ifs"
  reason="$(join_lines "$missing")"
  log "SKIP: $lane lane: missing $reason"
  LANE_SKIP_RESULTS="${LANE_SKIP_RESULTS}SKIP  $lane lane (missing $reason)$NL"
  LANE_TABLE="${LANE_TABLE}| \`$lane\` | $family_label | **skipped** | $reason |$NL"
  return 1
}

# Narrow both provider lists to the lanes that can run.
plan_lanes() {
  local provider runnable="" runnable_managed=""
  for provider in $ANKRA_SYSTEMTEST_PROVIDERS; do
    if plan_lane ankra "$provider"; then runnable="${runnable:+$runnable }$provider"; fi
  done
  for provider in $ANKRA_SYSTEMTEST_MANAGED_PROVIDERS; do
    if plan_lane managed "$provider"; then runnable_managed="${runnable_managed:+$runnable_managed }$provider"; fi
  done
  ANKRA_SYSTEMTEST_PROVIDERS="$runnable"
  ANKRA_SYSTEMTEST_MANAGED_PROVIDERS="$runnable_managed"
}

# "N of M provider lanes skipped: missing X, Y" - the line CI puts in the job
# summary, so a partially configured repository cannot pass unremarked.
lane_headline() {
  if [ "$LANES_SKIPPED" -eq 0 ]; then
    printf 'All %s provider lanes configured' "$LANES_REQUESTED"
  else
    printf '%s of %s provider lanes skipped: missing %s' \
      "$LANES_SKIPPED" "$LANES_REQUESTED" "$(join_lines "$LANES_MISSING")"
  fi
}

# Under GitHub Actions: an annotation, the step outputs the workflow gates
# its later steps on, and the lane table in the job summary.
report_lane_plan() {
  local headline runnable=$((LANES_REQUESTED - LANES_SKIPPED))
  headline="$(lane_headline)"
  if [ "${GITHUB_ACTIONS:-}" = "true" ] && [ "$LANES_SKIPPED" -gt 0 ]; then
    if [ "$runnable" -eq 0 ] && [ "$ANKRA_SYSTEMTEST_FAIL_IF_ALL_SKIPPED" = "1" ]; then
      echo "::error title=No lifecycle lane can run::$headline"
    else
      echo "::warning title=Lifecycle lanes skipped::$headline"
    fi
  fi
  if [ -n "${GITHUB_OUTPUT:-}" ]; then
    {
      echo "requested_lanes=$LANES_REQUESTED"
      echo "skipped_lanes=$LANES_SKIPPED"
      echo "runnable_lanes=$runnable"
    } >> "$GITHUB_OUTPUT"
  fi
  if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
    {
      echo "### Lifecycle system test: provider lanes"
      echo
      echo "**$headline**"
      echo
      if [ "$runnable" -eq 0 ]; then
        echo "No lane can run, so nothing is provisioned or tested."
        echo
      fi
      echo "| Lane | Family | Status | Missing |"
      echo "|---|---|---|---|"
      printf '%s' "$LANE_TABLE"
      if [ "$LANES_SKIPPED" -gt 0 ]; then
        echo
        echo "A skipped lane joins the next run once its settings exist (repository secrets/variables; see the header of \`.github/workflows/systemtest.yml\`)."
      fi
    } >> "$GITHUB_STEP_SUMMARY"
  fi
}

# AWS settings that are present but contradict each other: a mistake, so it
# stays fatal rather than turning into a skip.
aws_check_settings() {
  # The network is created by default; a VPC is adopted only when all
  # three of its variables are set, and a partial set is a mistake
  # rather than a created-network run with stray subnets.
  if aws_adopts_vpc; then
    [ -n "$AWS_NODE_SUBNET_IDS" ] || die "AWS_NODE_SUBNET_IDS required with AWS_VPC_ID (adopting a VPC)"
    [ -n "$AWS_BASTION_SUBNET_ID" ] || die "AWS_BASTION_SUBNET_ID required with AWS_VPC_ID (adopting a VPC)"
    case "$AWS_EGRESS_MODE" in
      ""|existing|bastion_nat) ;;
      *) die "AWS_EGRESS_MODE=$AWS_EGRESS_MODE is not valid for an adopted VPC (want existing or bastion_nat)" ;;
    esac
  else
    if [ -n "$AWS_NODE_SUBNET_IDS" ] || [ -n "$AWS_BASTION_SUBNET_ID" ]; then
      die "AWS_NODE_SUBNET_IDS/AWS_BASTION_SUBNET_ID only apply with AWS_VPC_ID (set all three to adopt a VPC, or none to let Ankra create the network)"
    fi
    case "$AWS_EGRESS_MODE" in
      ""|nat_gateway|bastion_nat) ;;
      *) die "AWS_EGRESS_MODE=$AWS_EGRESS_MODE is not valid for a created network (want nat_gateway or bastion_nat)" ;;
    esac
  fi
}

preflight() {
  # "none" is how the workflow's dispatch inputs spell an empty family (an
  # empty input falls back to the default matrix instead).
  if [ "$ANKRA_SYSTEMTEST_PROVIDERS" = "none" ]; then ANKRA_SYSTEMTEST_PROVIDERS=""; fi
  if [ "$ANKRA_SYSTEMTEST_MANAGED_PROVIDERS" = "none" ]; then ANKRA_SYSTEMTEST_MANAGED_PROVIDERS=""; fi
  if [ "$ANKRA_SYSTEMTEST_PLAN_ONLY" != "1" ]; then
    command -v "$ANKRA_BIN" >/dev/null 2>&1 || [ -x "$ANKRA_BIN" ] || die "ankra binary not found ($ANKRA_BIN)"
    log "using ankra: $ANKRA_BIN ($($ANKRA_BIN --version 2>/dev/null | head -1))"
    # The upgrade and resize steps read the operation they submitted and the
    # nodes as -o json; without jq they could only fail. The workflow's
    # plan-only pass runs before the runner installs jq, so only a run that
    # will execute lanes requires it.
    command -v jq >/dev/null 2>&1 || die "jq is required: the upgrade and resize steps read their operation and the nodes as -o json"
    confirm_cost
  fi
  if [ -z "$ANKRA_SYSTEMTEST_PROVIDERS" ] && [ -z "$ANKRA_SYSTEMTEST_MANAGED_PROVIDERS" ]; then
    die "nothing selected: both ANKRA_SYSTEMTEST_PROVIDERS and ANKRA_SYSTEMTEST_MANAGED_PROVIDERS are empty"
  fi
  # A name nobody recognises is a typo in the request, not a missing setting.
  local p m d
  for p in $ANKRA_SYSTEMTEST_PROVIDERS; do
    case "$p" in
      hetzner|ovh|upcloud|digitalocean|aws) ;;
      *) die "unknown provider in ANKRA_SYSTEMTEST_PROVIDERS: $p (want hetzner, ovh, upcloud, digitalocean or aws)" ;;
    esac
  done
  for m in $ANKRA_SYSTEMTEST_MANAGED_PROVIDERS; do
    case "$m" in
      doks|uks|gke|ovh_mks|aks|eks|transip) ;;
      *) die "unknown provider in ANKRA_SYSTEMTEST_MANAGED_PROVIDERS: $m (want doks, uks, gke, ovh_mks, aks, eks or transip)" ;;
    esac
  done
  for d in $ANKRA_SYSTEMTEST_DISTRIBUTIONS; do
    case "$d" in
      k3s|kubeadm) ;;
      *) die "unknown distribution in ANKRA_SYSTEMTEST_DISTRIBUTIONS: $d (want k3s or kubeadm)" ;;
    esac
  done
  case "$ANKRA_SYSTEMTEST_AUTOSCALING" in
    0) ;;
    1)
      # The workflow's plan-only pass runs before the runner installs jq, so
      # only a run that will execute lanes requires it.
      if [ "$ANKRA_SYSTEMTEST_PLAN_ONLY" != "1" ]; then
        command -v jq >/dev/null 2>&1 || die "ANKRA_SYSTEMTEST_AUTOSCALING=1 needs jq (the autoscaling step parses the CLI's -o json output)"
      fi
      case "$AUTOSCALING_LOAD_CPU_MILLICORES" in
        *[!0-9]*) die "AUTOSCALING_LOAD_CPU_MILLICORES=$AUTOSCALING_LOAD_CPU_MILLICORES (want whole millicores, e.g. 1500)" ;;
      esac
      if [ -z "$ANKRA_SYSTEMTEST_PROVIDERS" ]; then
        log "WARNING: ANKRA_SYSTEMTEST_AUTOSCALING=1 but no Ankra-managed provider is selected; the autoscaling step runs on Ankra-managed lanes only"
      else
        log "autoscaling step ON (node group $AUTOSCALING_NODE_GROUP, min 1 / max 2): adds roughly 25-50 minutes and one extra worker for ~15-25 of them per Ankra-managed lane"
      fi
      ;;
    *) die "ANKRA_SYSTEMTEST_AUTOSCALING=$ANKRA_SYSTEMTEST_AUTOSCALING (want 0 or 1)" ;;
  esac

  plan_lanes
  log "$(lane_headline)"
  if [ "$ANKRA_SYSTEMTEST_PLAN_ONLY" = "1" ]; then report_lane_plan; fi
  if [ -z "$ANKRA_SYSTEMTEST_PROVIDERS" ] && [ -z "$ANKRA_SYSTEMTEST_MANAGED_PROVIDERS" ]; then
    if [ "$ANKRA_SYSTEMTEST_FAIL_IF_ALL_SKIPPED" = "1" ]; then
      die "no provider lane can run: all $LANES_REQUESTED selected lanes are missing configuration (see the SKIP lines above), so nothing would be tested"
    fi
    log "no provider lane can run, so nothing is tested (ANKRA_SYSTEMTEST_FAIL_IF_ALL_SKIPPED=$ANKRA_SYSTEMTEST_FAIL_IF_ALL_SKIPPED)"
    exit 0
  fi

  case " $ANKRA_SYSTEMTEST_PROVIDERS " in
    *" aws "*) aws_check_settings ;;
  esac
  if [ "$ANKRA_SYSTEMTEST_PLAN_ONLY" = "1" ]; then
    log "lane plan only (ANKRA_SYSTEMTEST_PLAN_ONLY=1): runnable: ${ANKRA_SYSTEMTEST_PROVIDERS:-none} / managed: ${ANKRA_SYSTEMTEST_MANAGED_PROVIDERS:-none}"
    exit 0
  fi

  if [ -z "$GITOPS_CREDENTIAL_NAME" ] || [ -z "$GITOPS_REPOSITORY" ]; then
    log "WARNING: GITOPS_CREDENTIAL_NAME/GITOPS_REPOSITORY not set -> the GitOps commit step is skipped (stacks still install)"
  fi
  case " $ANKRA_SYSTEMTEST_PROVIDERS " in
    *" aws "*)
      # The leak check is the lane's proof that the network Ankra created
      # is gone (or, for an adopted VPC, that it came back untouched), so
      # once the lane has a credential source, one that does not work is
      # fatal rather than a SKIP that proves nothing.
      if ! aws_cli_available; then
        die "aws: $aws_cli_reason -> set AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY (the account's own keys) so the leak check can run; the lane proves nothing without it"
      fi
      ;;
  esac
}

# Dispatch a target to the right lifecycle: the "managed" distribution marks a
# cloud-managed provider, everything else is an Ankra-managed (self-managed)
# provider + distribution pair.
run_target() {
  local provider="$1" distribution="$2"
  if [ "$distribution" = "managed" ]; then
    run_managed_provider "$provider"
  elif [ "$provider" = "aws" ]; then
    run_aws_provider "$distribution"
  else
    run_provider "$provider" "$distribution"
  fi
}

# Run one target's full lifecycle as an isolated worker: its own config copy
# (so `cluster select` is not shared), its own results file, and every line of
# output tagged + tee'd to a per-target log. Intended to be backgrounded.
run_provider_bg() {
  local provider="$1" distribution="$2" WORKER_INDEX="${3:-0}"
  local slug="$provider-$distribution"
  # Isolated config copy so the CLI's saved credentials and active-cluster
  # selection are private to this worker (see the ank() wrapper). The .yaml
  # suffix keeps viper's format detection happy.
  local ANK_CONFIG="$WORKDIR/config.$slug.yaml"
  local RESULT_FILE="$WORKDIR/results.$slug"
  : > "$RESULT_FILE"
  if [ -f "$BASE_CONFIG" ]; then
    cp "$BASE_CONFIG" "$ANK_CONFIG" 2>/dev/null || true
  fi
  run_target "$provider" "$distribution" 2>&1 | sed -u "s/^/[$slug] /" | tee "$WORKDIR/log.$slug"
}

# Aggregate the result lines - the lanes the plan skipped for missing
# configuration, then each results file given (works for both modes) - print
# them with the summary line, append both to the GitHub job summary, and
# succeed only when no step FAILED and no requested assertion was NOT
# ASSERTED. A SKIP never fails the run; an UNASSERTED always does, and is
# listed apart so a run that left one unmade cannot read as all-PASS.
report_results() {
  local -a all_results=() unasserted_results=()
  local total_failures=0 total_unasserted=0 total_skips=0 line file saved_ifs="$IFS"
  IFS="$NL"
  for line in $LANE_SKIP_RESULTS; do
    [ -z "$line" ] && continue
    all_results+=("$line")
    total_skips=$((total_skips + 1))
  done
  IFS="$saved_ifs"
  for file in "$@"; do
    [ -f "$file" ] || continue
    while IFS= read -r line; do
      [ -z "$line" ] && continue
      all_results+=("$line")
      case "$line" in
        FAIL*) total_failures=$((total_failures + 1));;
        UNASSERTED*) total_unasserted=$((total_unasserted + 1)); unasserted_results+=("$line");;
        SKIP*) total_skips=$((total_skips + 1));;
      esac
    done < "$file"
  done

  local summary
  summary="$(( ${#all_results[@]} - total_failures - total_unasserted - total_skips )) passed, $total_failures failed, $total_unasserted not asserted, $total_skips skipped"
  section "RESULTS"
  if [ "${#all_results[@]}" -gt 0 ]; then printf '%s\n' "${all_results[@]}"; fi
  section "SUMMARY"
  log "$summary ($(lane_headline))"
  if [ "$total_unasserted" -gt 0 ]; then
    log "the run fails: $total_unasserted requested assertion(s) NOT ASSERTED, so their outcome is unknown:"
    printf '  %s\n' "${unasserted_results[@]}"
  fi
  if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
    {
      echo "### Lifecycle system test: results"
      echo
      echo "**$summary** ($(lane_headline))"
      echo
      if [ "$total_unasserted" -gt 0 ]; then
        echo "**$total_unasserted requested assertion(s) NOT ASSERTED - outcome unknown, so the run fails:**"
        echo
        printf -- '- %s\n' "${unasserted_results[@]}"
        echo
      fi
      echo '```'
      if [ "${#all_results[@]}" -gt 0 ]; then printf '%s\n' "${all_results[@]}"; fi
      echo '```'
    } >> "$GITHUB_STEP_SUMMARY"
  fi
  [ "$total_failures" -eq 0 ] && [ "$total_unasserted" -eq 0 ]
}

main() {
  preflight
  section "Ankra cloud lifecycle system test (run $RUN_ID)"

  WORKDIR="$(mktemp -d "${TMPDIR:-/tmp}/ankra-systest-${RUN_ID}.XXXXXX")"
  CREATED_FILE="$WORKDIR/created_clusters"
  : > "$CREATED_FILE"
  CREATED_CREDENTIALS_FILE="$WORKDIR/created_credentials"
  : > "$CREATED_CREDENTIALS_FILE"

  # Build the target list: the Ankra-managed provider x distribution matrix
  # ("provider:distribution") plus one "provider:managed" target per selected
  # cloud-managed provider (managed clusters have no distribution axis).
  local -a targets=()
  local p d m
  for p in $ANKRA_SYSTEMTEST_PROVIDERS; do
    for d in $ANKRA_SYSTEMTEST_DISTRIBUTIONS; do
      targets+=("$p:$d")
    done
  done
  for m in $ANKRA_SYSTEMTEST_MANAGED_PROVIDERS; do
    targets+=("$m:managed")
  done

  local t
  local worker_index=0
  if [ "$ANKRA_SYSTEMTEST_PARALLEL" = "1" ]; then
    log "targets: ${targets[*]} (parallel)"
    log "run artifacts + per-target logs: $WORKDIR"
    local -a worker_targets=()
    for t in "${targets[@]}"; do
      run_provider_bg "${t%%:*}" "${t#*:}" "$worker_index" &
      WORKER_PIDS+=("$!")
      worker_targets+=("$t")
      worker_index=$((worker_index + 1))
    done
    local i
    for i in "${!WORKER_PIDS[@]}"; do
      wait "${WORKER_PIDS[$i]}" || true
      log "worker finished: ${worker_targets[$i]}"
    done
  else
    log "targets: ${targets[*]} (sequential)"
    log "run artifacts: $WORKDIR"
    for t in "${targets[@]}"; do
      p="${t%%:*}"; d="${t#*:}"
      RESULT_FILE="$WORKDIR/results.$p-$d" WORKER_INDEX="$worker_index" run_target "$p" "$d"
      worker_index=$((worker_index + 1))
    done
  fi

  local -a result_files=()
  for t in "${targets[@]}"; do
    result_files+=("$WORKDIR/results.${t%%:*}-${t#*:}")
  done
  report_results ${result_files[@]+"${result_files[@]}"}
}

main "$@"
