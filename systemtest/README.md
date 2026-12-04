# Ankra cloud lifecycle system test

`lifecycle_systemtest.sh` is a real, end-to-end system test that drives the
`ankra` CLI against a live platform and provisions **real** clusters across both
cluster families the platform supports:

- **Ankra-managed** (self-managed k3s/kubeadm on provider VMs): Hetzner, OVH,
  UpCloud and DigitalOcean, via `ankra cluster <provider> create` and the
  generic day-2 verbs - plus, opt-in, **AWS** (self-managed k3s on EC2 in a
  network Ankra creates), which runs its own shorter lane focused on the
  network the provider owns and must remove again (see below).
- **Cloud-managed** (provider-native managed Kubernetes): DOKS, UKS, GKE,
  OVH MKS, AKS and EKS - plus, opt-in, **TransIP** - via `ankra cluster managed`.

## Ankra-managed lifecycle (per provider x distribution)

1. **create** with the external cloud provider + GitOps, so the cloud-provider
   stack (CCM, CSI, Traefik, cert-manager) is installed
2. wait until the cluster is **online** and the control-plane + worker nodes are **Ready**
3. confirm the **stack addons reach `up`**
4. **scale** workers up (1 → 3) and down (3 → 1)
5. **node group** add (2 nodes) then delete
6. **Kubernetes upgrade** to a newer k3s/kubeadm version
7. **instance resize** of the default node group to a bigger plan
8. **deprovision** and confirm the cluster record is removed (`deleted_at`)

Steps 6 and 7 pass on what the cluster did, never on what was asked for: the
version `ankra cluster list` shows and the `type=` `ankra cluster node-group
list` shows are the requested values from the moment the platform accepts the
write. On 2026-11-09 both upgrades and the Hetzner resize passed within a
second of being submitted and then failed, parked on PodDisruptionBudgets
(ankra-ubycim). So:

- Each step follows the operation its write names, read from the exact line
  the command prints it on (`Operation: <id>`; the resize is submitted with
  `--wait`, whose answer ends "the resize rolls out in operation <id>."), with
  `ankra cluster operations list <id> -o json` until it ends.
- Then it reads the nodes (`ankra cluster get nodes -o json`). The upgrade
  passes only when every node is Ready with a kubelet at the target version.
  The resize passes only when every node of the group is Ready and shows the
  new type: in its `node.kubernetes.io/instance-type` label on Hetzner and
  UpCloud, where the platform re-stamps that label after a resize, and in its
  capacity on DigitalOcean and OVH, which resize the server in place and leave
  the label on the type the node joined with (more CPUs, or more than 10% more
  memory, than the group had before the write; that capacity is read up to
  five times, `RESIZE_CAPACITY_READS`). A type that cannot be read - no label
  at all, or no capacity from before the write - is recorded `UNASSERTED`,
  never `PASS`, whether the operation succeeded or failed.
- An operation that fails is not the end of it: the platform retries a
  transient failure in a new execution. The step waits out its timeout, and
  passes when the nodes show the change anyway, provided a reconcile created
  since the failure succeeded. The evidence is the nodes: the operation rows
  name no resources, so the step does not say which retry landed it. A failed
  operation that nothing lands by then fails the step with the operation's
  own error. An operation the platform parked fails it at once: the platform
  marks a park permanent and does not retry it. Only the platform's own park
  sentences count ("... so its upgrade is parked instead of retried ...",
  "The resize of X from A to B is parked: ..." or "... is parked after N
  failed attempts ..."); a retried attempt that merely says it will be
  parked after attempt 3 is a transient.
- A managed upgrade passes when the `managed_k8s_upgrade` operation its
  answer names ended in success, which means the provider accepted the
  upgrade: the operation does not wait for the provider to finish, and the
  control plane's version cannot be read through the CLI.

Between 7 and 8 the opt-in **node-group autoscaling** step runs when
`ANKRA_SYSTEMTEST_AUTOSCALING=1` (see below); otherwise it is recorded as a
`SKIP`, so every run says whether autoscaling was exercised.

## Node-group autoscaling step (opt-in, every Ankra-managed lane)

Nothing else tests node-group autoscaling end to end, and three production
defects shipped through that gap (fixed in ankraio/cluster#3557, plus #3555
for AWS scale-to-zero): AWS served the Cluster Autoscaler a target size of
zero and refused every scale-down; the autoscaler saw every worker as an
unregistered instance on every provider (`N unregistered nodes present`,
`Nodegroup is nil for ...`); and a worker whose Kubernetes join was held let
each scale-up spawn another billed server. With
`ANKRA_SYSTEMTEST_AUTOSCALING=1` every Ankra-managed lane (Hetzner, OVH,
UpCloud, DigitalOcean and the AWS lane; any provider with node-group
autoscaling works, since the step only uses the generic verbs) runs, just
before its deprovision:

1. **enable** autoscaling on `AUTOSCALING_NODE_GROUP` (default `default`),
   starting from exactly one Ready worker:
   `ankra cluster node-group autoscaling set <id> <group> --enabled=true --min 1 --max 2`,
   confirmed with `... autoscaling get -o json`
2. wait for the **`cluster-autoscaler` Deployment** in the `ankra` namespace
   to be Ready (`ankra cluster get deployments -n ankra -o json`)
3. assert the autoscaler **registers every worker**: in its newest complete
   main loop (`ankra cluster logs <pod> -n ankra --since 60 --follow=false`,
   the lines between the last two `Starting main loop` markers) the
   `unregistered nodes present` count must not exceed the group's nodes
   with an empty `spec.providerID` (`ankra cluster get nodes -o json`).
   Those are the documented fallback of #3557 - served under an id the
   autoscaler cannot match - and are named in the result rather than
   failed. Polled for `AUTOSCALING_IDENTITY_GRACE` after every worker is
   Ready; checked at 1 worker and again at 2. A log read the CLI fails is
   retried inside that window. When the window ends with nothing to judge -
   the log never readable (e.g. the token lacks log access), or fewer than
   two `Starting main loop` markers in it - the assertion is recorded as
   **`UNASSERTED`** with the reason, and the run **fails**: it is the only
   assertion covering #3557's identity contract, so a run that never made
   it must not read as all-PASS. The markers are klog v4, which is what the
   platform runs: the cluster-autoscaler chart (9.58.0) defaults `v: 4` and
   the platform profile does not override it
4. **scale-up under pending pods**: a `systest-ca-load` stack holding one
   Deployment of two `pause` pods, pinned to the group and one per node
   (required pod anti-affinity), each requesting 90% of the CPU the worker
   has not already promised to its pods (`ankra cluster get resources Pod
   -A -o json`; `AUTOSCALING_LOAD_CPU_MILLICORES` overrides). One fits, the
   second cannot, so the group must grow to 2 Ready workers and both pods
   run. It is staged and deployed with the CLI's own stack path, `ankra
   cluster draft -f <ImportCluster>` then `ankra cluster stacks deploy-draft
   systest-ca-load`, which touches no other stack. The worker count going
   past `max 2` on any poll fails the step at once
5. **scale-down**: `ankra cluster stacks delete systest-ca-load` (plus `ankra
   cluster delete deployment` in case the stack delete did not take), then
   the group must return to 1 worker - and never go below it
6. **disable** (`--enabled=false`) and confirm the group is left at 1 worker

Any failure after the enable removes the load, disables autoscaling and
scales the group back to 1 by hand before the lane goes on; whatever that
cannot fix, the deprovision removes with the rest of the cluster (the
abort trap deprovisions too), and on AWS the lane's leak check then proves
no instance the autoscaler created outlived it.

Timeouts are sized from the cluster-autoscaler platform profile
(`alembic/platform_profiles/cluster-autoscaler.json` in ankraio/cluster:
`max-node-provision-time` 15m, `scale-down-delay-after-add` 10m,
`scale-down-unneeded-time` 10m): scale-up 20m, scale-down 30m. Expect the
step to add roughly **25-50 minutes** to a lane (about 15 of them waiting
for the scale-down) and to bill **one extra worker for ~15-25 minutes** plus
the lane's cluster for the extra time. It is off by default and off on the
schedule for that reason; turning it on for the scheduled run is a separate
decision.

## AWS lane (opt-in, per distribution)

`aws` in `ANKRA_SYSTEMTEST_PROVIDERS` runs a different lane, because the AWS
provider owns its network: by default Ankra **creates** the whole thing (VPC,
subnets, internet gateway, route tables, NAT) and the thing to prove is that
it removes every piece of it with the cluster. The lane therefore needs only
credentials - no pre-made VPC. Setting `AWS_VPC_ID` (with
`AWS_NODE_SUBNET_IDS` and `AWS_BASTION_SUBNET_ID`) switches it to **adopting**
that VPC, where the thing to prove is instead that the VPC comes back exactly
as it was found.

1. **VPC snapshot** (adopted mode only) with the AWS CLI: the VPC's route
   tables (ids, routes, subnet associations), subnets and DHCP options,
   normalised so a legitimate no-op diffs clean (association *ids* are
   dropped: re-associating a subnet with its original table mints a new id
   while the routing is identical)
2. **preflight** with exactly the flags `create` will send; a failed preflight
   ends the lane before anything is built, and so does a preflight that does
   not report the expected `Network ownership` (`created`, or `adopted` when
   a VPC was named) or, for a created network, the zones it resolved
3. **create** with 1 control plane + 1 worker (`t3.medium`, `t3.small` bastion,
   bastion SSH allowed only from `AWS_BASTION_ALLOWED_IPS`, default: the
   runner's public IP `/32`). A created network uses `--egress-mode
   bastion_nat` by default - the bastion is the NAT, so CI pays for no NAT
   gateway; `AWS_EGRESS_MODE=nat_gateway` exercises the gateways instead
   (`AWS_NAT_GATEWAY_SINGLE_ZONE=1` for one gateway rather than one per
   zone). The server picks one zone for this 1-control-plane cluster; three
   zones are built only when `AWS_AVAILABILITY_ZONES` asks for them, and
   `AWS_NETWORK_IP_RANGE` overrides the server's `10.0.0.0/16`
4. wait until the cluster is **online** and both nodes are **Ready**
5. **access-info** shows a bastion IP and a control plane IP (the CLI renders
   a null as `-`, which fails the step)
6. **node list** (`ankra cluster nodes list`) shows the control plane and the
   worker
7. **stop** → state `stopped`, then **start** → online with both nodes Ready
8. **deprovision** and confirm the cluster record is removed
9. **leak check**: poll (bounded by `AWS_LEAK_TIMEOUT`, default 900s) until
   nothing tagged `ankra.cloud/cluster-id=<id>` remains - instances (any
   state but terminated), security groups, key pairs, volumes, IAM
   roles/instance profiles, **and the created network: the VPC, subnets,
   internet gateway, NAT gateways (any state but deleted), route tables and
   elastic IPs** - plus a Resource Groups Tagging API sweep for any other
   kind. The created network is Ankra's and must be gone
10. **VPC untouched** (adopted mode only): a second snapshot must be
    identical to the first (the Ankra route table of `bastion_nat` mode is
    absent from the first by construction, so its survival shows up as an
    extra entry)

The leak check and the VPC diff use the AWS CLI with the *account's* own
credentials (`AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`, a profile, or an
ambient role - read-only EC2/IAM/tagging permissions suffice), not Ankra's.
They are **required**: the leak check is the lane's proof that the network
Ankra created is gone. With no AWS CLI credential source configured at all
(no keys, no `AWS_PROFILE`, no shared config/credentials file) the lane is
skipped before anything is built, like any lane missing its settings; with
a source configured, the preflight refuses to run unless the CLI, `jq` and
those credentials actually work, rather than recording a `SKIP` for the leak
check that proves nothing. The Ankra credential is either an existing one (`AWS_CREDENTIAL_ID`)
or registered for the run with `ankra credentials aws create-role` from
`AWS_ROLE_ARN` + `AWS_EXTERNAL_ID` (scope `AWS_CREDENTIAL_SCOPE`, default
`self_managed`) and deleted at the end.

## Cloud-managed lifecycle (per managed provider)

1. **create** with an initial 1-node pool (`workers`), optional GitOps
2. wait until the cluster is **online** and the pool's nodes are **Ready**
   (the control plane is provider-hosted, so only workers appear as nodes)
3. **node pool scale** up (1 → 3) and down (3 → 1)
4. **node pool** add (`pool-b`, 2 nodes) then delete
5. **Kubernetes upgrade** — only when `MANAGED_UPGRADE_K8S_VERSION_<PROVIDER>`
   is set, so the target is explicit (the TransIP lane picks its own, see below);
   otherwise the step is recorded as `SKIP`. It passes only when the
   `managed_k8s_upgrade` operation the answer names (`Operation: <id>`) ended
   in success and the cluster's version then reads the target. That operation
   carries no cluster id, so no cluster's operations listing shows it; the step
   reads it by id, and an answer that names none is `UNASSERTED`. The control
   plane is the provider's and its own version is not readable through the
   CLI, so the pool's kubelets are logged, not asserted
6. **delete** and confirm the cluster record is removed

### TransIP lane (opt-in)

`transip` runs the lifecycle above and adds the steps in `transip_lane.sh`:

- **Before the create** it removes what an earlier run left: clusters under
  its name in Ankra, and clusters that only the TransIP account still has,
  which it imports so that it can delete them. A run killed between the
  disconnect and the import leaves one of the second kind. It also picks the
  Kubernetes versions from TransIP's list, the newest to upgrade to and the
  newest of the minor before it to create on, unless `MANAGED_CREATE_K8S_VERSION_TRANSIP` or
  `MANAGED_UPGRADE_K8S_VERSION_TRANSIP` is set.
- **After the upgrade** it disconnects the cluster, finds it in the TransIP
  account with `ankra cluster managed discover`, imports it and waits for it
  to come online. A plain delete of the imported cluster has to be refused,
  because only `--force` may delete a cluster Ankra did not create.
- **After the delete** the TransIP account must hold nothing of the run. What
  is still there after `TRANSIP_LEAK_TIMEOUT` fails the run and is removed. A
  cluster without a name that is not in Ankra fails the run too: a create that
  was cut short can leave one. The lane does not remove it, because it may be
  somebody else's. An account that cannot be read, or is read in part, is
  `UNASSERTED`.

Only clusters whose name starts with `<NAME_PREFIX>-transip-` are ever
removed, so the account can hold others. Two runs with the same `NAME_PREFIX`
must not overlap on one account: each would remove the other's cluster. The
workflow's concurrency group keeps scheduled runs apart; give a run from your
own machine its own `NAME_PREFIX`.

TransIP can hold an order for more than an hour before it hands the cluster
over, so this lane alone waits up to `TRANSIP_ONLINE_TIMEOUT` (6600 s) for it.

It is deliberately a thin wrapper over the exact CLI commands a customer runs, so
it is "as real as possible". It tolerates the real behaviours of the platform:

- transient provisioning timeouts (slow bastion/server boot) → it retries the
  reconcile instead of failing. Before each retry it reads the newest failed
  reconcile's steps (`ankra cluster operations steps <id> -o json`, needs `jq`):
  when a step was refused outright - a provider 4xx such as UpCloud's 422
  "Cluster network is required.", or a validation error - the wait fails on
  the first attempt instead. The test runs against production, so every retry
  of a refused step is one more production ERROR; 5xx, timeouts and agent
  offline still retry (`systemtest/reconcile_failure.sh`). Only the newest
  reconcile counts: a failure a later reconcile has superseded (or the
  platform marked resolved) is never a reason to start another. The wait
  after a deprovision or managed delete never starts one at all, and a
  refused teardown reconcile does not end it either (a provider 404 on a
  resource already gone is one): it waits for the cluster to leave the list,
  and a teardown that stalls goes to the bounded force fallback. A reconcile
  the platform parked (a drain blocked by a PodDisruptionBudget, in the
  platform's own park sentence) fails a wait at once, like a refused step: a
  retry only runs the blocked drain again, and the platform does not retry it
  until the definition changes
- the platform serialises writes (HTTP 409 while a reconcile runs, or a managed
  cluster reporting "not in a state that allows ...") → it waits and retries the
  day-2 operation
- on any failure or interrupt it **deprovisions every cluster it created**
  (using the right verb per family), so it never leaks paid infrastructure

## Prerequisites

- A built `ankra` binary. By default the script uses the repo build at
  `../bin/ankra` (run `go build -o bin/ankra .` in `ankra-cli/`), or set `ANKRA_BIN`.
- A logged-in CLI (`ankra login`) or `ANKRA_API_TOKEN`, pointed at the target
  platform (`base-url` in `~/.ankra.yaml`, default `https://platform.ankra.dev`).
- Provider credentials (and, for Ankra-managed providers, an SSH-key credential)
  already stored in the Ankra org.
- A GitOps GitHub credential + repository for the generated cloud-provider stack.

## Configuration (environment variables)

Every selected provider is a **lane**, and each lane needs its own settings
below. A lane whose settings are missing is **skipped** - the run logs
`SKIP: <lane> lane: missing <settings>` and records it in the results - and
the other lanes still run. The run fails only when *no* selected lane can run
(`ANKRA_SYSTEMTEST_FAIL_IF_ALL_SKIPPED`), and a setting that is present but
wrong (an unknown provider or distribution, a contradictory AWS network set)
still fails loudly. `ANKRA_SYSTEMTEST_PLAN_ONLY=1` prints the lane plan and
stops, without the binary, the cost gate or any platform call.

Required:

| Variable | Meaning |
|---|---|
| `ANKRA_SYSTEMTEST_CONFIRM` | must be `yes` to acknowledge that real, billable infrastructure will be provisioned; the script refuses to run otherwise |
| `ANKRA_API_TOKEN` (or a saved login in `ANKRA_CONFIG_FILE`) | every lane |
| `SSH_KEY_CREDENTIAL_ID` | SSH-key credential ID (every Ankra-managed lane, `aws` included) |
| `HETZNER_CREDENTIAL_ID` / `OVH_CREDENTIAL_ID` / `UPCLOUD_CREDENTIAL_ID` / `DIGITALOCEAN_CREDENTIAL_ID` | provider API credential ID (per selected Ankra-managed provider) |
| `GKE_CREDENTIAL_ID` / `AKS_CREDENTIAL_ID` / `EKS_CREDENTIAL_ID` / `TRANSIP_CREDENTIAL_ID` | cloud credential ID (per selected managed provider) |
| `AWS_CREDENTIAL_ID`, or `AWS_ROLE_ARN` + `AWS_EXTERNAL_ID` | (aws only) an Ankra aws credential id - a role onboarded with scope `self_managed`, or keys - or the role to register one from for the run |
| `AWS_ACCESS_KEY_ID` + `AWS_SECRET_ACCESS_KEY` (or any AWS CLI credential source) | (aws only) the account's own read-only keys for the leak check that proves the created network is gone; the lane refuses to run without a working AWS CLI |
| `AWS_REGION` | (aws only) the region to build in; the script defaults to `eu-west-1`, the CI workflow requires `SYSTEMTEST_AWS_REGION` explicitly |

Cloud-managed credential fallbacks: `DOKS_CREDENTIAL_ID` defaults to
`DIGITALOCEAN_CREDENTIAL_ID`, `UKS_CREDENTIAL_ID` to `UPCLOUD_CREDENTIAL_ID`
and `OVH_MKS_CREDENTIAL_ID` to `OVH_CREDENTIAL_ID` — the platform reuses the
same credential kind for those pairs.

Optional GitOps (commits the generated cloud-provider stack to Git; the stack still installs without it):

| Variable | Meaning |
|---|---|
| `GITOPS_CREDENTIAL_NAME` + `GITOPS_REPOSITORY` | GitOps target for the cloud-provider stack |

Common optional (defaults in parentheses):

| Variable | Default |
|---|---|
| `ANKRA_SYSTEMTEST_PROVIDERS` | `hetzner ovh digitalocean` (set to `""` to skip the Ankra-managed family; `upcloud` is opt-in only, as UpCloud is too costly to test on routinely; add `aws` for the opt-in AWS lane) |
| `ANKRA_SYSTEMTEST_MANAGED_PROVIDERS` | `doks gke ovh_mks aks eks` (set to `""` to skip the cloud-managed family; `uks` is opt-in only, for the same cost reason as `upcloud`; add `transip` for the opt-in TransIP lane) |
| `ANKRA_SYSTEMTEST_DISTRIBUTIONS` | `k3s` (Ankra-managed only; set `"k3s kubeadm"` to matrix-test both) |
| `ANKRA_SYSTEMTEST_PARALLEL` | `1` (run selected targets concurrently; set `0` for one-at-a-time) |
| `ANKRA_SYSTEMTEST_PLAN_ONLY` | `0` (`1`: print which lanes would run and what each skipped lane is missing, then stop; under GitHub Actions also writes the job summary and the `requested_lanes`/`skipped_lanes`/`runnable_lanes` step outputs) |
| `ANKRA_SYSTEMTEST_FAIL_IF_ALL_SKIPPED` | `1` (exit 2 when every selected lane is skipped; `0` exits 0 with the skip lines) |
| `ANKRA_SYSTEMTEST_CONFIG_PREFIX` | empty (prepended to every setting a skip line names; CI sets `SYSTEMTEST_` so the lines name its repository secrets) |
| `ANKRA_CONFIG_FILE` | `~/.ankra.yaml` (base config parallel workers copy for auth/org) |
| `ANKRA_BIN` | `../bin/ankra` then `ankra` on PATH |
| `GITOPS_BRANCH` | `master` |
| `HETZNER_LOCATION` / `OVH_REGION` / `UPCLOUD_ZONE` / `DIGITALOCEAN_REGION` | `nbg1` / `GRA9` / `de-fra1` / `nyc3` |
| `HETZNER_CP_TYPE` / `HETZNER_WORKER_TYPE` / `HETZNER_BASTION_TYPE` / `HETZNER_BIGGER_TYPE` | `cpx32` / `cpx22` / `cpx22` / `cpx32` |
| `OVH_CP_FLAVOR` / `OVH_WORKER_FLAVOR` / `OVH_BIGGER_FLAVOR` | `b2-15` / `b2-15` / `b2-30` |
| `OVH_GATEWAY_FLAVOR` (NAT gateway instance; `b2-7` is unavailable in some regions e.g. `EU-WEST-PAR`, set a `b3-*` there) | `b2-7` |
| `UPCLOUD_CP_PLAN` / `UPCLOUD_WORKER_PLAN` / `UPCLOUD_BIGGER_PLAN` | `2xCPU-4GB` / `2xCPU-4GB` / `4xCPU-8GB` |
| `DIGITALOCEAN_BASTION_SIZE` / `DIGITALOCEAN_CP_SIZE` / `DIGITALOCEAN_WORKER_SIZE` / `DIGITALOCEAN_BIGGER_SIZE` | `s-1vcpu-1gb` / `s-2vcpu-4gb` / `s-2vcpu-4gb` / `s-4vcpu-8gb` |
| `RESIZE_CAPACITY_READS` (reads of the resized group's capacity before the write, DigitalOcean and OVH) | `5` |
| `AWS_CP_TYPE` / `AWS_WORKER_TYPE` / `AWS_BASTION_TYPE` | `t3.medium` / `t3.medium` / `t3.small` |
| `AWS_BASTION_ALLOWED_IPS` (comma-separated CIDRs) / `AWS_CREDENTIAL_SCOPE` / `AWS_LEAK_TIMEOUT` | runner public IP `/32` / `self_managed` / `900` |
| `AWS_EGRESS_MODE` (created network: `bastion_nat` or `nat_gateway`; adopted VPC: `existing` or `bastion_nat`) | `bastion_nat` for a created network / resolved by preflight for an adopted VPC |
| `AWS_NETWORK_IP_RANGE` / `AWS_AVAILABILITY_ZONES` (comma-separated) / `AWS_NAT_GATEWAY_SINGLE_ZONE` (`1`) | created network only: server's `10.0.0.0/16` / server's choice (one zone for this cluster; three only when asked) / `0` |
| `AWS_VPC_ID` + `AWS_NODE_SUBNET_IDS` (comma-separated private subnets) + `AWS_BASTION_SUBNET_ID` (a public subnet) | unset (Ankra creates the network); set all three to adopt a VPC you own instead |
| `DOKS_LOCATION` / `UKS_LOCATION` / `OVH_MKS_LOCATION` / `GKE_LOCATION` / `AKS_LOCATION` / `EKS_LOCATION` / `TRANSIP_LOCATION` | `$DIGITALOCEAN_REGION` / `$UPCLOUD_ZONE` / `$OVH_REGION` / `europe-west1` / `westeurope` / `eu-west-1` / `rtm0` |
| `DOKS_NODE_POOL_SIZE` / `UKS_NODE_POOL_SIZE` / `OVH_MKS_NODE_POOL_SIZE` / `GKE_NODE_POOL_SIZE` / `AKS_NODE_POOL_SIZE` / `EKS_NODE_POOL_SIZE` / `TRANSIP_NODE_POOL_SIZE` | `s-2vcpu-4gb` / `2xCPU-4GB` / `b2-15` / `e2-standard-2` / `Standard_D2s_v3` / `t3.medium` / `node-k4` |
| `TRANSIP_ONLINE_TIMEOUT` / `TRANSIP_LEAK_TIMEOUT` | `6600` / `900` |
| `MANAGED_CREATE_K8S_VERSION_<PROVIDER>` / `MANAGED_UPGRADE_K8S_VERSION_<PROVIDER>` | unset (e.g. `MANAGED_UPGRADE_K8S_VERSION_DOKS`; upgrade step is skipped without a target) |
| `K8S_UPGRADE_TARGET` | highest version from `ankra cluster k3s-versions` / `kubeadm-versions` (Ankra-managed only) |
| `ETCD_TOPOLOGY` | `stacked` (kubeadm only; `stacked` or `external`) |
| `ONLINE_TIMEOUT` / `ADDONS_TIMEOUT` / `DAYTWO_TIMEOUT` / `DEPROVISION_TIMEOUT` | `1500` / `900` / `900` / `1500` (seconds) |
| `ANKRA_SYSTEMTEST_AUTOSCALING` | `0` (`1` runs the node-group autoscaling step on every Ankra-managed lane; needs `jq`) |
| `AUTOSCALING_NODE_GROUP` | `default` |
| `AUTOSCALING_CA_READY_TIMEOUT` / `AUTOSCALING_IDENTITY_GRACE` / `AUTOSCALING_SCALE_UP_TIMEOUT` / `AUTOSCALING_SCALE_DOWN_TIMEOUT` | `900` / `300` / `1200` / `1800` (seconds) |
| `AUTOSCALING_LOAD_CPU_MILLICORES` | unset: 90% of the worker's unrequested CPU per load pod |
| `DEPROVISION_FORCE_TIMEOUT` | `600` (bounded force-deprovision fallback if a graceful deprovision stalls) |

Each `*_BIGGER_*` plan (`HETZNER_BIGGER_TYPE`, `OVH_BIGGER_FLAVOR`,
`UPCLOUD_BIGGER_PLAN`, `DIGITALOCEAN_BIGGER_SIZE`) must be larger than the
lane's `*_WORKER_*` plan, the plan the resized `default` group is created on,
in CPU or memory: more cores, or more than 10% more memory. DigitalOcean and
OVH keep the instance-type label the node joined with, so their resize passes
only on grown capacity; a bigger plan with the same CPU and memory fails the
resize step even when the platform resized the servers.

Discover valid values with the CLI:

```bash
ankra credentials list
ankra cluster hetzner server-types --credential-id <id> --location nbg1 --available-only
ankra cluster hetzner locations --credential-id <id>
ankra cluster ovh regions --credential-id <id>
ankra cluster aws availability-zones --credential-id <id> --region eu-west-1   # for AWS_AVAILABILITY_ZONES
ankra cluster aws vpcs --credential-id <id> --region eu-west-1                 # adopted mode only
ankra cluster aws subnets --credential-id <id> --region eu-west-1 --vpc-id vpc-...   # egress kind per subnet
ankra cluster k3s-versions
ankra cluster kubeadm-versions
```

## Running

```bash
cd ankra-cli && go build -o bin/ankra .

export ANKRA_SYSTEMTEST_CONFIRM=yes   # acknowledge real, billable infrastructure
export SSH_KEY_CREDENTIAL_ID=...
export HETZNER_CREDENTIAL_ID=...
export OVH_CREDENTIAL_ID=...
export UPCLOUD_CREDENTIAL_ID=...
export DIGITALOCEAN_CREDENTIAL_ID=... # also used for doks
export GKE_CREDENTIAL_ID=...
export AKS_CREDENTIAL_ID=...
export EKS_CREDENTIAL_ID=...
export GITOPS_CREDENTIAL_NAME=...     # optional
export GITOPS_REPOSITORY=org/repo     # optional

# full default matrix (all Ankra-managed + all cloud-managed), in parallel
./systemtest/lifecycle_systemtest.sh

# everything, one target at a time
ANKRA_SYSTEMTEST_PARALLEL=0 ./systemtest/lifecycle_systemtest.sh

# one Ankra-managed provider, no cloud-managed
ANKRA_SYSTEMTEST_PROVIDERS=upcloud ANKRA_SYSTEMTEST_MANAGED_PROVIDERS="" \
  ./systemtest/lifecycle_systemtest.sh

# cloud-managed only (DOKS + UKS)
ANKRA_SYSTEMTEST_PROVIDERS="" ANKRA_SYSTEMTEST_MANAGED_PROVIDERS="doks uks" \
  ./systemtest/lifecycle_systemtest.sh

# DigitalOcean, both distributions
ANKRA_SYSTEMTEST_PROVIDERS=digitalocean ANKRA_SYSTEMTEST_MANAGED_PROVIDERS="" \
  ANKRA_SYSTEMTEST_DISTRIBUTIONS="k3s kubeadm" ./systemtest/lifecycle_systemtest.sh

# AWS lane only: k3s in a network Ankra creates (needs the AWS CLI for the leak check)
export AWS_CREDENTIAL_ID=... AWS_ACCESS_KEY_ID=... AWS_SECRET_ACCESS_KEY=... AWS_REGION=eu-west-1
ANKRA_SYSTEMTEST_PROVIDERS=aws ANKRA_SYSTEMTEST_MANAGED_PROVIDERS="" ./systemtest/lifecycle_systemtest.sh

# ... with NAT gateways across three zones instead of the bastion NAT in one
AWS_EGRESS_MODE=nat_gateway AWS_AVAILABILITY_ZONES=eu-west-1a,eu-west-1b,eu-west-1c \
  ANKRA_SYSTEMTEST_PROVIDERS=aws ANKRA_SYSTEMTEST_MANAGED_PROVIDERS="" ./systemtest/lifecycle_systemtest.sh

# ... or adopting a VPC you own (adds the VPC-untouched diff)
AWS_VPC_ID=vpc-... AWS_NODE_SUBNET_IDS=subnet-a,subnet-b AWS_BASTION_SUBNET_ID=subnet-c \
  ANKRA_SYSTEMTEST_PROVIDERS=aws ANKRA_SYSTEMTEST_MANAGED_PROVIDERS="" ./systemtest/lifecycle_systemtest.sh

# Hetzner with the opt-in node-group autoscaling step (needs jq; adds ~25-50 min)
ANKRA_SYSTEMTEST_AUTOSCALING=1 ANKRA_SYSTEMTEST_PROVIDERS=hetzner ANKRA_SYSTEMTEST_MANAGED_PROVIDERS="" \
  ./systemtest/lifecycle_systemtest.sh
```

By default the selected targets run **concurrently** within a single invocation
(`ANKRA_SYSTEMTEST_PARALLEL=1`), so a full run takes roughly as long as the
slowest single target rather than the sum of all of them. Each parallel worker
copies the base CLI config to its own file and runs with `--config`, so
concurrent `cluster select` writes never clobber a sibling worker's selection.
Per-target logs and result files are written under a `mktemp -d` work directory
printed at the start of the run; output on the console is line-tagged
`[provider-distribution]` (cloud-managed targets use `[provider-managed]`).

## Scheduled runs in CI

`.github/workflows/systemtest.yml` runs this suite at 03:00 UTC every Monday,
Wednesday and Friday, and on manual dispatch. Every value in its `env:` block
comes from a repository secret or variable named `SYSTEMTEST_*` — the same
names as the environment variables above, prefixed:

| Kind | Names |
|---|---|
| Secrets | `SYSTEMTEST_ANKRA_API_TOKEN`, `SYSTEMTEST_SSH_KEY_CREDENTIAL_ID`, `SYSTEMTEST_HETZNER_CREDENTIAL_ID`, `SYSTEMTEST_OVH_CREDENTIAL_ID`, `SYSTEMTEST_UPCLOUD_CREDENTIAL_ID`, `SYSTEMTEST_DIGITALOCEAN_CREDENTIAL_ID`, `SYSTEMTEST_GKE_CREDENTIAL_ID`, `SYSTEMTEST_AKS_CREDENTIAL_ID`, `SYSTEMTEST_EKS_CREDENTIAL_ID` |
| Variables | `SYSTEMTEST_ANKRA_BASE_URL`, `SYSTEMTEST_ANKRA_ORG`, `SYSTEMTEST_GITOPS_CREDENTIAL_NAME`, `SYSTEMTEST_GITOPS_REPOSITORY` |
| Secrets (AWS lane, opt-in) | `SYSTEMTEST_AWS_CREDENTIAL_ID` *or* `SYSTEMTEST_AWS_ROLE_ARN` + `SYSTEMTEST_AWS_EXTERNAL_ID`; `SYSTEMTEST_AWS_ACCESS_KEY_ID` + `SYSTEMTEST_AWS_SECRET_ACCESS_KEY` (the account's read-only keys for the leak check - required, it is the proof the created network is gone) |
| Variables (AWS lane, opt-in) | `SYSTEMTEST_AWS_REGION` (required), `SYSTEMTEST_AWS_BASTION_ALLOWED_IPS` (the script falls back to the runner's public IP `/32`); optional `SYSTEMTEST_AWS_EGRESS_MODE`, `SYSTEMTEST_AWS_AVAILABILITY_ZONES`, `SYSTEMTEST_AWS_NETWORK_IP_RANGE`; and, to adopt a VPC instead of creating one, `SYSTEMTEST_AWS_VPC_ID` + `SYSTEMTEST_AWS_NODE_SUBNET_IDS` + `SYSTEMTEST_AWS_BASTION_SUBNET_ID` |

The AWS lane joins the scheduled matrix only when its credential (or role),
region and leak-check keys exist - no VPC is needed, Ankra creates the
network; a manual dispatch that fills in `providers` has to name `aws`
itself.

The TransIP lane joins the scheduled matrix only when the secret
`SYSTEMTEST_TRANSIP_CREDENTIAL_ID` exists; a manual dispatch that fills in
`managed_providers` has to name `transip` itself.

The node-group autoscaling step runs only on a manual dispatch with
`autoscaling: 1` (it needs no extra secrets). The scheduled run has no
inputs, so it always runs with `ANKRA_SYSTEMTEST_AUTOSCALING=0`, and the
switch is deliberately not a repository variable: running the step on the
schedule adds ~25-50 minutes and one extra worker per Ankra-managed lane to
every run, and is a change to the workflow, not a setting. With
`parallel: 0` the added time is per lane, so select fewer providers to stay
inside the job's 240-minute timeout.

None of them are defaulted, because a run provisions real, billable
infrastructure and the target org must be a deliberate choice. The credential
ids are identifiers of credentials stored in the `SYSTEMTEST_ANKRA_ORG` org
(`ankra credentials list --org <org>`), not cloud keys.

The job plans the lanes first (`ANKRA_SYSTEMTEST_PLAN_ONLY=1`, before Go is
even set up). Each lane is gated on its own settings, so a repository that
has some provider credentials and not others runs the configured lanes and
skips the rest; the job summary shows a lane table headed
**"N of M provider lanes skipped: missing X, Y"** and the run carries a
warning annotation, so a partially configured repository never passes
unremarked. A **scheduled** run in which every lane is skipped - no token, or
no provider credential at all - **fails**: it tested nothing. A manual
dispatch that selects only unconfigured lanes passes with the warning and
the summary instead.

Until 2026-09 the guard tested only `SYSTEMTEST_ANKRA_API_TOKEN`: a
repository without it went green having tested nothing (every "successful"
scheduled run up to 2026-09-11), and one with the token but no provider
credential died in the preflight on the first provider
(`FATAL: HETZNER_CREDENTIAL_ID required for hetzner`, every scheduled run
from 2026-09-14).

## Output

The script prints a per-step `PASS`/`FAIL`/`SKIP`/`UNASSERTED` (tagged with
the target in parallel mode), ends with a results list and a summary line
(`N passed, N failed, N not asserted, N skipped`) - skipped lanes included,
with what they were missing - and exits non-zero if any step failed or any
requested assertion was not asserted. A `SKIP` is a step the run was not
asked for or cannot run here (an opt-in step left off, a lane without its
settings) and never fails the run; an `UNASSERTED` is an assertion the run
was asked for but could not make, so its outcome is unknown: it fails the
run and is listed apart in the job summary.
Under GitHub Actions the results also go to the job summary. Per-target logs are also saved under the run's work
directory.

## Cost & safety

This provisions real, billable cloud infrastructure: VM clusters (1
control-plane + 1 worker, briefly scaled to 3, plus a temporary node group) on
the Ankra-managed providers and provider-native managed clusters (1-node pool,
briefly scaled to 3, plus a temporary second pool) on the cloud-managed
providers. The opt-in autoscaling step adds one autoscaler-created worker per
Ankra-managed lane for ~15-25 minutes and keeps each lane's cluster up
~25-50 minutes longer. You must set `ANKRA_SYSTEMTEST_CONFIRM=yes` to run it. The run is
short-lived and the script always attempts to tear everything down on exit
(graceful, then `--force` as a fallback so nothing leaks), but verify with
`ankra cluster list` afterwards.

# Flow regression

`flow_regression.sh` drives the whole developer flow through the `ankra` CLI against a live platform: repository, setup
pull request, gate, AI fix, merge, staging with Postgres and a public address, promotion, and an alert in Slack. Nothing
else proved this flow, and the runs for the films found breakage at nearly every step.

It is the **CLI lane** of the regression. The MCP and UI lanes are separate work, tracked on the same epic.

## What it asserts

| Assertion | How it reads it |
|---|---|
| Gate blocked | `ankra pipeline findings` on the setup pull request's run has a CRITICAL |
| Fix landed with lockfile | GitHub's compare of the fix branch has both `package.json` and `package-lock.json` |
| HTTPS on IPv4 and IPv6 | `curl -4` and `curl -6` on the address `ship` printed, at `/healthz` |
| Data survives a restart | A row written over HTTP reads back after `kill 1` in every pod of the namespace |
| Slack alert delivered | The channel's history, read with a bot token, mentions the application |
| Nothing left behind | Clusters and applications with this run's suffix, and the alert route, are gone |

## What it refuses

- Production. `ANKRA_BASE_URL` is required with no default, and `platform.ankra.app` or `ankra.ai` exits 2 before any call.
- A repository not named `*-fixture`, because every run force-pushes its `main` from its `pristine` branch.
- Running without `FLOW_REGRESSION_CONFIRM=yes`, because it creates real clusters.

`FLOW_PLAN_ONLY=1` checks the settings and stops.

## Cleaning up

A trap removes what the run created on every exit, including an abort: the alert route, the application, every cluster by
id and by name, and the fixture's open pull requests. It then waits up to `FLOW_LEAK_WAIT_SECONDS` (30 minutes) for them to
go. A leak fails the run even if every assertion passed, and a list that cannot be read counts as a leak.

## What a person sets up

The script needs all of these, and none exists yet:

1. **A dedicated organisation** on a non-production platform, with an Ankra Cloud credential, an SSH key credential and the
   GitHub App installed. A run cannot start from a brand new organisation, because installing the App and connecting Slack
   are browser consents and the CLI has no organisation delete. So the run reuses one organisation and proves it left it clean.
2. **A fixture repository** named `*-fixture`, with a `pristine` branch. It holds a Node app that serves `/healthz` and
   `GET` and `POST /api/books` from Postgres, with a pinned dependency that has a CRITICAL advisory with a fixed version.
   `ankra-demos/bookshelf` from the films is the model. Advisories get reassigned, so check the pin when the gate assertion
   starts failing.
3. **Slack**: the channel connected as a destination, and a bot token that can read it.
4. **The pipeline**: `flow_regression.pipeline.yaml`, its secrets, an administrator's approval and a schedule row
   (`ankra pipeline schedules create`). Point `FLOW_FAILURE_WEBHOOK_URL` at #infra-errors.

Note that `platform.ankra.dev` scales down at night, so schedule it for the working day.
