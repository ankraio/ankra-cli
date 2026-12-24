---
name: ankra-managed-kubernetes
description: Provision, import, and operate provider-managed Kubernetes through Ankra - DigitalOcean DOKS, UpCloud UKS, Google GKE, OVHcloud MKS, Azure AKS, Amazon EKS, Scaleway Kapsule, Ankra Cloud Kubernetes and TransIP Kubernetes (closed beta) - creating a cluster with its first node pool and GitOps wiring as a hub or spoke of the estate, discovering and adopting clusters that already exist, node pools and autoscaling, version upgrades, and deletion. Use when the user wants a managed Kubernetes cluster (the provider runs the control plane), mentions DOKS, UKS, GKE, AKS, EKS, OVH MKS, Kapsule, Ankra Cloud Kubernetes or TransIP, or wants to import a managed cluster into Ankra.
---

# Ankra managed Kubernetes

The provider runs the control plane; Ankra manages the node pools, upgrades, addons, stacks and
GitOps on top. This is the counterpart to `ankra-cloud-clusters` (self-managed kubeadm/k3s on VMs).

Choose **managed** when you want the provider responsible for control-plane uptime and patching, and
you do not need cluster-admin over it. Choose **cloud clusters** when you need control-plane access,
a provider with no managed offering, or node-level control the managed API does not expose.

## Recommended path

- **Golden paths:** *The estate* (hub-and-spoke) on *GitOps as the source of truth* - see
  `ankra-platform-principles`. Managed clusters are first-class spokes or hubs: create the
  infrastructure cluster first, then one spoke, each **with the `--gitops-*` flags** into the one
  platform repository, then wire central metrics, logs, backups and alerts (`ankra-observability`,
  `ankra-backups`, `ankra-alerts-webhooks`).
- **Already running at the provider?** `discover` then `import` - never hand-install the agent.
- **Avoid:** creating pools or upgrading in the provider console behind Ankra's back, and
  `kubectl`/`helm` against the cluster - use the `ankra` CLI.
- Terraform users declare the same thing with `ankra_managed_cluster` and `ankra_managed_node_pool`
  (see `ankra-terraform`); one source of truth per cluster.

Providers, exactly as `--provider` spells them:

`doks` (DigitalOcean) · `uks` (UpCloud) · `gke` (Google) · `ovh_mks` (OVHcloud) · `aks` (Azure) ·
`eks` (AWS) · `kapsule` (Scaleway) · `ankracloud_k8s` (Ankra Cloud Kubernetes, closed beta enabled
per organisation on request - see below) · `transip` (TransIP Kubernetes, closed beta behind the
`transip_provider` feature flag; until it is on for your organisation the commands answer not
found - see below)

**Every `ankra cluster managed` subcommand takes `--provider`.**

## 1. A provider credential

```bash
ankra credentials list                       # find an existing credential ID
ankra credentials digitalocean create --name do-prod     # doks
ankra credentials upcloud create --name upcloud-prod     # uks
ankra credentials ovh create --name ovh-prod             # ovh_mks (needs a Public Cloud project)
ankra credentials azure create --name aks-prod --subscription-id <s> --tenant-id <t> --client-id <c>
ankra credentials scaleway create --name scw-prod --project-id <p> --access-key <k>
ankra credentials aws onboarding --scope provisioning     # eks: role via launch stack, then create-role
ankra credentials ankracloud create --name cloud --token-stdin   # ankracloud_k8s (optional, see below)
ankra credentials transip create --name transip-prod --login <control-panel-login> \
  --private-key-file <path-to-private-key.pem>                     # transip (or --private-key-stdin)
```

The Azure client secret and the Scaleway secret key are prompted for, never passed as flags. The
TransIP private key is read from `--private-key-file` or `--private-key-stdin`, never from a flag
value, and is never printed. An
AWS role must be onboarded with scope `provisioning` for EKS (`cost` cannot build clusters).
GCP (service account key with `roles/container.admin`) is added from the portal's **Credentials**
page. Scope each to the project or subscription Ankra manages - see `ankra-security`.

## 2. Create

```bash
ankra cluster managed create \
  --provider aks \
  --name my-cluster \
  --credential-id <id> \
  --location westeurope \
  --node-pool-name workers \
  --node-pool-size Standard_D2s_v5 \
  --node-pool-count 2
```

With autoscaling on the first pool instead of a fixed count:

```bash
ankra cluster managed create --provider doks --name prod --credential-id <id> \
  --location fra1 --node-pool-name workers --node-pool-size s-4vcpu-8gb \
  --autoscaling --autoscaling-min 2 --autoscaling-max 8
```

`--autoscaling-min` / `--autoscaling-max` require `--autoscaling`. `--kubernetes-version` is
optional; omitted, the provider's default applies.

Scaleway Kapsule additionally requires the private network:

```bash
ankra cluster managed create --provider kapsule --name prod --credential-id <id> \
  --location fr-par-1 --private-network-id <network_id> \
  --node-pool-name workers --node-pool-size DEV1-M
```

AKS-only create options: `--resource-group` (adopt one; default Ankra creates `ankra-<name>`),
`--network-plugin azure|kubenet`, `--sku-tier Free|Standard|Premium` (Standard for an uptime SLA),
`--private-cluster`, `--vnet-subnet-id`, `--maintenance-window Saturday:22:4`, and for the first
pool `--zone 1,2,3`, `--os-disk-type`, `--os-disk-size-gb`. Extra AKS pools may run on spot
capacity (`node-pool add --spot [--spot-max-price]`), never the first pool.

### Ankra Cloud Kubernetes

The Ankra team runs the control plane. `--credential-id` is optional (the organisation's built-in
Ankra Cloud credential is used), and no SSH key is needed. The control-plane shape is chosen at
create and cannot change:

```bash
ankra cluster managed create --provider ankracloud_k8s --name prod \
  --location <zone> --node-pool-size <plan> --node-pool-count 2          # production: 3 replicas, HA, fee
ankra cluster managed create --provider ankracloud_k8s --name dev \
  --location <zone> --node-pool-size <plan> --control-plane development  # 1 replica, no fee, not for production
ankra cluster managed create --provider ankracloud_k8s --name try \
  --location <zone> --node-pool-size <plan> --dev-cluster                # one k3s server, no HA
```

Optional network flags: `--private-network-id`, `--network-cidr`, `--public-ipv4=false`. The hub
and production take the production control plane; development may take the development one.

The API firewall limits who reaches the cluster's Kubernetes API endpoint: with it on, only the
networks you list, the cluster's own nodes and Ankra. Turn it on at create with `--api-firewall`
and `--api-allowed-network <ip-or-cidr>` (repeatable or comma-separated, IPv4 and IPv6, public
ranges only, at most 32; not with `--dev-cluster`), or on a running cluster. Every `set` replaces
the whole list, and turning it on or removing a network asks first, because a kubeconfig used from
any other address stops connecting within seconds. The portal and the `ankra` CLI keep working:
they go through the cluster's agent.

```bash
ankra cluster managed api-firewall get <cluster>
ankra cluster managed api-firewall set <cluster> --enabled=true --allowed-network 203.0.113.0/24
ankra cluster managed api-firewall set <cluster> --enabled=false   # open to every address again
```

### TransIP Kubernetes

Closed beta, behind the `transip_provider` feature flag: until it is on for your organisation, the
TransIP credential commands and every `--provider transip` command answer not found (exit 3).

The credential is the control panel login and the private key of an API key pair made in the
TransIP control panel (My Account, API; TransIP shows the private key once). Two things to settle
before creating it:

- **The key pair reaches the whole TransIP account**, domains and invoices included. TransIP
  cannot limit it to Kubernetes, to one cluster or to reading. Make it in an account that holds
  only what Ankra should manage, and never put the key in Git, a ticket or a command line.
- **TransIP's IP allowlist.** A key pair that only accepts whitelisted IP addresses (TransIP's
  default) must have the IPv4 addresses Ankra calls from on its list. Ankra calls TransIP over
  IPv4 only. A refused create names the address Ankra called from.

Creating the credential signs in to TransIP once, so a wrong login, key or allowlist is refused
there, with TransIP's reason, and nothing is stored.

```bash
ankra cluster managed create --provider transip --name prod --credential-id <id> \
  --location ams0 --node-pool-name workers --node-pool-size node-k4 --node-pool-count 3
ankra cluster managed node-pool add <cluster_id> --provider transip \
  --name burst --size node-p8 --count 2 --zone rtm0
```

- `--location` is the availability zone (`ams0` Amsterdam, `rtm0` Rotterdam). TransIP places node
  pools, not clusters: `--zone` gives a pool its own one zone, and a pool without one takes
  `--location` (on `node-pool add`, the zone the cluster's pools share).
- Sizes are TransIP node products, `node-k*` (Standard) and `node-p*` (Performance). TransIP's
  documentation gives 1 to 16 nodes per pool.
- There is no CNI choice (TransIP runs the cluster network), no stop or start, and none of the AKS
  disk or spot flags.
- A pool is known by its description at TransIP, so a pool made in the TransIP control panel
  shows up in Ankra under that name.
- TransIP marks its Kubernetes API experimental, and its request limit belongs to the whole
  account: your own TransIP tooling counts against the same window. A request that finds it used
  up waits up to two minutes, then answers 429; retry after a minute.
- `delete` cancels the cluster at TransIP. A cluster you imported needs `--force` for that. To
  stop managing an imported cluster but keep it at TransIP, disconnect it instead; the CLI has no
  command for that.

### Wire GitOps in the same command

```bash
ankra cluster managed create ... \
  --gitops-repository my-org/platform-gitops \
  --gitops-credential-name github-acme \
  --gitops-branch main
```

Doing this at create time means the cluster's definition is reviewable in a pull request from the
start, rather than living only in the platform. Always pass `--gitops-branch`: the default is
`master`. `ankra cluster gitops status` shows what a cluster syncs from. See `ankra-gitops`.

### Ingress, TLS and a public domain come with the create

A managed create takes the same batteries as a cluster Ankra builds itself. Once the cluster's
agent is online, Ankra installs a `networking` stack: Traefik behind the provider's load balancer,
cert-manager and the `letsencrypt-prod` ClusterIssuer on the `traefik` class. An Ankra Cloud
`--dev-cluster` keeps its bundled k3s Traefik and gets cert-manager and the issuer only. The cluster
also gets its own generated subdomain with external-dns, so an Ingress host under it resolves and
gets a certificate with no domain of your own (`ankra cluster domain <cluster>` shows it).

Opt out with `--include-networking=false` (you bring your own ingress and certificates) or
`--include-dns=false`. A cluster that already runs its own cert-manager is never published onto.
Clusters created before this existed, and adopted ones, get neither: compose the stack yourself
(see `ankra-stacks-addons`) and turn the domain on with `ankra cluster domain <cluster> --enable`.

### Sizes, regions and versions

Read what a create can name at the provider before you create:

```bash
ankra cluster managed options --provider eks --credential-id <id>
ankra cluster managed options --provider eks --credential-id <id> --region eu-west-1   # its sizes only
```

It lists the locations, the Kubernetes versions and the node sizes. Add `-o json` to parse it.

Naming rules bite here: GKE cluster names must be lowercase; AKS node pool names are lowercase
alphanumeric, max 12 characters. A rejected name is a provider error, not an Ankra one — fix it
rather than retrying.

## 3. Adopt a cluster that already exists

```bash
ankra cluster managed discover --provider eks --credential-id <id>
ankra cluster managed import  --provider eks --credential-id <id> \
  --provider-cluster-id <id-from-discover> --name imported-prod --description "..."
```

`discover` lists what the credential can see at the provider and marks the ones already imported.
`import` fetches the kubeconfig through the provider API and installs the agent itself, so **there
is nothing to run against the cluster**. EKS is the one provider where the install touches the
cluster's access: EKS only admits the identity that created a cluster, so Ankra adds an access entry
for the connected role (tagged `managed-by=ankra-agent-install`, with `AmazonEKSClusterAdminPolicy`
at cluster scope) and deletes it when the install ends. If AWS refuses the delete, or the install
is cut off, the step fails and runs again until the entry is gone. A cluster
disconnected from Ankra before that retry keeps the entry: delete the role's access entry tagged
`managed-by=ankra-agent-install` in the EKS console. The CloudFormation role allows this
with `eks:*`; a hand-written role needs `eks:CreateAccessEntry`, `eks:DescribeAccessEntry`,
`eks:AssociateAccessPolicy` and `eks:DeleteAccessEntry`. An entry the customer made is left alone,
and a `CONFIG_MAP` cluster's authentication mode is never changed: map the role in `aws-auth`, or
switch the mode to `API_AND_CONFIG_MAP`, which AWS does not let you undo.

`--name` defaults to the provider-side name. Use `--provider-cluster-id`, not `--cluster-id`.

## 4. Node pools

```bash
ankra cluster managed node-pool add <cluster_id> --provider doks \
  --name pool-b --size s-4vcpu-8gb --count 2
ankra cluster managed node-pool add <cluster_id> --provider doks \
  --name burst --size s-4vcpu-8gb --autoscaling --autoscaling-min 0 --autoscaling-max 10

ankra cluster managed node-pool scale  <cluster_id> workers --provider doks --count 5
ankra cluster managed node-pool update <cluster_id> workers --provider doks \
  --autoscaling --autoscaling-min 2 --autoscaling-max 10
ankra cluster managed node-pool update <cluster_id> workers --provider doks --autoscaling=false
ankra cluster managed node-pool delete <cluster_id> pool-b --provider doks --yes

# hand a pool's node count to an autoscaler you run yourself, and take it back
ankra cluster managed node-pool update <cluster_id> autoscaled --provider uks --externally-managed
ankra cluster managed node-pool update <cluster_id> autoscaled --provider uks --externally-managed=false
```

`update` takes at least one of `--count`, `--autoscaling`, `--autoscaling-min`,
`--autoscaling-max`, or `--externally-managed` by itself; anything unspecified is left unchanged. `--autoscaling` is a boolean —
`--autoscaling=false` turns it off.

`--externally-managed` is passed on its own. It marks the pool's node count as owned by
something outside Ankra (UpCloud's Cluster Autoscaler on UKS, where Ankra does not manage
autoscaling). While it is set, Ankra refuses to scale the pool, change any other pool setting, replace it or
delete it, from the CLI, the portal, the API and Ankra AI alike; the pool listing shows `externally_managed`
and the provider's live `observed_count`. `--externally-managed=false` hands the pool back and
adopts the live count. Ankra never changes a managed pool's count on its own, so the flag only
guards explicit writes.

To see the pools, read the cluster: `ankra cluster info` and `ankra cluster get nodes`.

## 5. Upgrade

```bash
ankra cluster managed upgrade <cluster_id> --provider aks --version 1.33.0 --yes
```

One command, singular. Get the valid target versions from the provider — a managed control plane
only accepts the versions its own support window offers, and skipping a minor is refused by the
provider, not by Ankra. Upgrade non-production first.

## 6. Power and deletion

```bash
ankra cluster managed stop  <cluster_id> --provider aks    # AKS only
ankra cluster managed start <cluster_id> --provider aks    # AKS only

ankra cluster managed delete <cluster_id> --provider aks --yes
ankra cluster managed delete <cluster_id> --provider aks --force   # cluster in a non-idle state

ankra cluster managed disconnect <cluster_id> --provider aks --yes # leaves Ankra, keeps running at the provider
```

Stop/start currently works on **AKS only**; every other provider bills a running control plane
until the cluster is deleted.

`delete` destroys the cluster at the provider — control plane, node pools and workloads. Confirm
with `ankra cluster info` first, and afterwards check the provider for LoadBalancers and volumes the
cluster created: those are frequently left behind and keep billing.

`disconnect` removes the cluster from Ankra and leaves it running at the provider, which keeps
charging for it. `delete` refuses a cluster that was imported into Ankra unless you add `--force`.

## Rules

- **Read sizes, regions and versions with `managed options` before proposing them.** Availability
  and pricing change.
- **`--provider` on every subcommand**, spelled `ovh_mks` (not `mks` or `ovh-mks`).
- **`--provider-cluster-id` on import**, from `discover`.
- **Autoscaling flags are `--autoscaling` / `--autoscaling-min` / `--autoscaling-max`** on
  `create`, `node-pool add` and `node-pool update`.
- **UKS has no Ankra-managed autoscaling.** Run UpCloud's Cluster Autoscaler yourself and mark
  the pool `--externally-managed` so nothing in Ankra overrides the count it reaches.
- **A TransIP key pair is the whole account.** Read the private key from `--private-key-file` or
  `--private-key-stdin`, make the key pair in an account that holds only what Ankra manages, and
  put Ankra's IPv4 addresses on its allowlist.
- **Wire GitOps at create time** rather than retrofitting it.
- **Confirm before create, import, upgrade and delete** — each costs money or is destructive.
- **Prefer autoscaling bounds** to a large fixed count when the workload varies.
- **After deleting, check the provider for orphaned LoadBalancers and volumes.**

## Related skills

- `ankra-cloud-clusters` — self-managed kubeadm/k3s on provider VMs, and the instance-family guide.
- `ankra-getting-started` — the path from an empty organisation to a first running app.
- `ankra-import-cluster` — adopting a self-managed cluster via an ImportCluster manifest.
- `ankra-domains-dns` — ingress hostnames, DNS and TLS once the cluster is up.
- `ankra-stacks-addons` / `ankra-gitops` — deploying onto it.
- `ankra-observability`, `ankra-backups`, `ankra-alerts-webhooks` — hub services and spoke wiring.
- `ankra-terraform` — `ankra_managed_cluster` and `ankra_managed_node_pool`.
