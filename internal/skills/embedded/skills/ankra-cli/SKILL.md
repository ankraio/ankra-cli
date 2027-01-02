---
name: ankra-cli
description: Drive the Ankra CLI end to end - log in, switch organisation and cluster, apply cluster/stack YAML, manage applications and stack profiles, inspect Kubernetes resources, logs, events and metrics, triage operations, work the AI board, and script it all with `-o json` and stable exit codes. Use when the user mentions the `ankra` CLI, `ankra login`, `ankra cluster`, `ankra application`, `ankra stack-profiles`, `ankra tickets`, applying an ImportCluster, or managing an Ankra-managed cluster from the terminal.
---

# Ankra CLI

`ankra` is the terminal client for the Ankra Platform. Everything the portal does, it does - and
unlike the portal it is scriptable, which is why agent work should go through it.

## Recommended path

The CLI is the instrument of every golden path in `ankra-platform-principles`: it is how an
assistant touches a cluster, reads included, instead of `kubectl` or `helm`. Orient first
(`ankra org current`, `ankra cluster info`), then hand off to the skill that owns the job via the
command map below - `ankra-ship` for code, `ankra-cicd` for CI, `ankra-gitops` for cluster state.
Declarative change goes through Git and `ankra cluster apply`; the imperative commands here are for
reads and operational fixes. If the CLI has no command for something, report the gap and stop.

## Check the CLI, then sign in

```bash
ankra --version
ankra completion install            # optional, once per machine; it edits the user's shell profile, so ask first
```

Installing and updating the CLI is the user's step, never the assistant's. When `ankra` is missing,
or a command in these skills is unknown because the binary is older than they are, stop, say so and
send the user to https://docs.ankra.ai/integrations/ankra-cli#installation, which covers both. Carry
on when they say it is done.

`ankra onboard` signs the person up or in and sets up only what is missing (organisation, a free
playground when there is no cluster). An assistant runs it as
`ankra onboard --json --no-agent-setup`: one JSON event per line, each with an `instruction`
that says what to tell or ask the user and, when there is one, the `next_command` to run once they
agreed to it. Without a session it prints a `login_url`
event; show the user that link, then run `ankra onboard --wait --json --no-agent-setup`, which waits
for the approval and finishes. `--no-agent-setup` leaves the assistants on the machine as they are:
which skills and MCP servers they get is the user's choice. Rerunning keeps the same link until it
expires (exit 5); `--new` starts over.

Docs: https://docs.ankra.ai

## Orient before you act

```bash
ankra login                 # browser SSO; stores credentials in ~/.ankra.yaml (ankra onboard does this too)
ankra org list
ankra org switch <slug|name|id>
ankra org current
ankra project list                  # projects: the team-sized scope beneath an organisation
ankra project switch <slug|name|id>
ankra project current               # says whether a flag, a saved selection or the platform decides
ankra cluster list
ankra cluster select <name>         # persisted; omit the name for a picker
ankra cluster info                  # confirm what you are about to change
```

Most `ankra cluster ...` subcommands act on the **selected** cluster. Override per command with
`--cluster <name|id>`, the organisation with the global `--org <name|id>`, and the project with the
global `--project <slug|name|id>` (or `ANKRA_PROJECT`). In a shared script, never rely on the
selection - pass all three explicitly. While an organisation has projects off, `ankra project`
exits 3 saying so and everything else works as before.

## The command map

| Area | Entry point | Skill |
|------|-------------|-------|
| Connect a cluster you already run (nothing declared on it) | `ankra cluster connect <name> [--environment ...]` prints the agent install command | `ankra-getting-started`, `ankra-import-cluster` |
| Clusters, stacks, addons, manifests, variables | `ankra cluster apply\|draft\|stacks\|addons\|manifests\|variables ...` | `ankra-import-cluster`, `ankra-stacks-addons` |
| GitOps sync state and merge conflicts | `ankra cluster gitops status\|conflicts list\|resolve` | `ankra-gitops` |
| Shipping code end to end | `ankra application ship\|add\|deploy\|deployments\|promote\|previews\|auto-deploy\|env-secrets\|demo ...` | `ankra-ship`, `ankra-applications` |
| Ankra Pipelines (CI for any repository) | `ankra pipeline list\|get\|logs\|run\|rerun\|cancel\|validate\|tests\|environments\|findings\|artifacts\|time-saved`, `ankra pipeline repositories\|definitions\|schedules\|train ...`, `ankra org ci-settings`, `ankra cluster agent ci` | `ankra-cicd` |
| AI review of pull requests | `ankra org ai-review repos\|related-repos ...` | `ankra-ai-gateway` |
| Managed services, image registry | `ankra services ...`, `ankra registry projects\|robots\|storage ...` | `ankra-app-integrations`, `ankra-applications` |
| Reusable parameterised stacks | `ankra stack-profiles ...` | `ankra-stack-profiles` |
| A one-click install link for an app | `ankra stack-profiles drafts\|update --visibility public`, then `.ankra/deploy.yaml` | `ankra-one-click-deploy` |
| Cloud clusters Ankra provisions | `ankra cluster hetzner\|ovh\|upcloud\|digitalocean\|scaleway\|ankracloud\|aws\|proxmox\|morpheus ...` (incl. `etcd members\|remove`, `os-patches status\|plan\|run\|policy\|node-policy`), `ankra cluster scale\|upgrade\|node-group\|power-schedules\|mesh ...` | `ankra-cloud-clusters` |
| Provider-managed Kubernetes | `ankra cluster managed ... --provider doks\|uks\|gke\|ovh_mks\|aks\|eks\|kapsule\|ankracloud_k8s\|transip` (`transip` is a closed beta behind the `transip_provider` feature flag; until it is on for your organisation the commands answer not found) | `ankra-managed-kubernetes` |
| A playground cluster to try things | `ankra cluster playground create\|status\|destroy` | `ankra-getting-started` |
| Domains and DNS | `ankra cluster domain`, `ankra org domain\|dns\|custom-dns-zones\|cloudflare ...`, `ankra cluster custom-dns-zones` | `ankra-domains-dns` |
| Helm chart sources | `ankra helm registries\|credentials ...`, `ankra charts` | `ankra-helm-registries` |
| Secrets in Git | `ankra cluster encrypt\|decrypt\|sops-config` | `ankra-sops-secrets` |
| Organisation secrets referenced by sentinel (values never in Git, argv or a model) | `ankra secrets list\|create\|set\|rotate\|delete` | `ankra-sops-secrets`, `ankra-security` |
| Alerts and routing | `ankra alerts rules\|triggers\|destinations\|routes\|ingest-credentials ...` | `ankra-alerts-webhooks` |
| Silencing alerts on a cluster's own Alertmanager | `ankra cluster alertmanager silences list\|create\|expire` | `ankra-alerts-webhooks`, `ankra-observability` |
| Metrics and logs | `ankra cluster metrics\|top\|logs\|events\|logs-ship` | `ankra-observability`, `ankra-troubleshooting` |
| Debugging inside a cluster | `ankra cluster exec\|terminal\|debug ...` | `ankra-troubleshooting` |
| Storage classes and volumes | `ankra cluster storage-classes create\|delete`, `ankra cluster persistent-volumes delete` (refuses a Bound volume without `--force`) | `ankra-troubleshooting` |
| AI provider, your own AI keys, tools, runs, board, memories | `ankra ai ...`, `ankra ai keys ...`, `ankra org mcp-servers ...`, `ankra agents ...`, `ankra tickets ...`, `ankra chat` | `ankra-ai-agents` |
| Tokens, roles, cluster access | `ankra tokens create\|list\|rotate\|revoke\|delete` (`--service` for service accounts, `--project` to pin one to a project), `ankra org members\|roles\|invite`, `ankra cluster access grant\|list\|revoke\|elevate`, `ankra org access-policy get`, `ankra org oidc-trust` | `ankra-security` |
| Projects (scope beneath the organisation) | `ankra project list\|current\|switch\|create\|get\|rename\|delete\|members\|move`, global `--project`, `ankra cost ... --all-projects`, `ankra cost object project`, `ankra org usage --group-by project` | `ankra-security`, `ankra-platform-principles` |
| Credentials | `ankra credentials ...` (`ankra credentials transip create\|list` takes the private key from `--private-key-file` or `--private-key-stdin`, never a flag value; closed beta like `--provider transip`) | `ankra-security`, `ankra-managed-kubernetes` |
| Audit trail (who did what, agents included) | `ankra org audit-logs list\|export`, `ankra cluster audit-logs [cluster]` (CLI v0.73.0) | `ankra-security` |
| Connecting an AI client or Slack | `ankra mcp connect --client claude-code\|cursor\|codex`, `ankra mcp token`, `ankra slack connect\|status` | below |
| Vulnerabilities, CVEs, compliance | `ankra security overview\|findings\|clusters\|compliance\|dispositions ...` | `ankra-security` |
| Backup vaults, object storage | `ankra backup vaults ...`, `ankra bucket ...` | `ankra-backups` |
| Protecting and restoring a stack's data | `ankra cluster stacks protect\|unprotect\|restore-points\|data ...`, `ankra backup restore-points ...`, `ankra runs ...` | `ankra-backups` |
| Migrating existing deployments | `ankra migrate ...` | `ankra-migrate` |
| Host deploy targets (machines, not clusters) | `ankra targets ...`, `ankra deployments ...` | `ankra-applications` |
| Cloud cost and Ankra usage | `ankra cost ...`, `ankra org usage\|limits\|billing standing\|billing wallet` | below |
| Heavy local commands in a workspace pod | `ankra exec`, `ankra workspace up\|status\|down`, `ankra dev install\|mode\|status` | below |
| Storyboards and static design previews | `ankra pages deploy` | `ankra-page-handoff`, `ankra-pages` |
| Publishing an Ankra canvas | `ankra canvas publish\|list\|unpublish` | below |
| Saved canvases, their revisions and comments | `ankra canvas library\|get\|create\|update\|delete`, `ankra canvas revisions\|comments ...` | below |
| Agent skills on this machine | `ankra skills list\|clients` | below |
| Support requests | `ankra support create\|list\|get\|comment\|attach\|close` | below |

## Applying configuration

```bash
ankra cluster validate -f cluster.yaml      # server-side validation, changes nothing
ankra cluster apply -f cluster.yaml --dry-run
ankra cluster apply -f cluster.yaml
ankra cluster draft -f cluster.yaml         # stage every stack as a reviewable draft instead
ankra cluster draft -f cluster.yaml --replace --yes   # discard the stacks' existing drafts first
ankra cluster reconcile                     # ask Ankra to re-converge
ankra cluster clone existing.yaml new.yaml --stack monitoring
ankra cluster agent token --cluster <name>  # a new cluster's agent install command (carries its agent token)
```

The first apply of a new cluster prints that install command only with `--wait` on a terminal.
Anywhere else, run `ankra cluster agent token --cluster <name>` where the agent is installed
(`agents.manage`), or apply with `--wait --install-command show` to print it in the output.

`ankra cluster draft` is the safe default on an environment you are not ready to change: the local
checks run first, then the stacks are saved as resource drafts to review, edit and deploy from the
stack builder. The file lands whole or not at all, so a refusal leaves nothing staged and you can fix
the file and run it again. A stack that already has a draft is refused; `--replace` discards that
draft, including edits made to it, and needs `--yes` without a terminal. **`apply` replaces a stack's
contents declaratively** - what is not in the file is removed from that stack.

## Reading a cluster

```bash
ankra cluster get pods -n <ns>              # also deployments, services, nodes, ingresses,
                                            # configmaps, secrets, statefulsets, daemonsets,
                                            # cronjobs, k8s-jobs, namespaces, storageclasses
ankra cluster get resources <kind> --group <api-group>
ankra cluster describe <kind> <name> -n <ns>
ankra cluster events --for pod/<name> -n <ns> --type Warning
ankra cluster logs <pod> -n <ns> --previous --follow=false
ankra cluster top pods -n <ns>
ankra cluster metrics query '<promql>'
```

`--follow` defaults to true on `logs`; pass `--follow=false` for anything scripted or it will hang.

## Changing a cluster

These act through the cluster's Ankra agent - no kubeconfig - and prompt before changing anything
(`--yes` skips the prompt, `--dry-run` reports without changing). They are for operational fixes;
anything declarative (a new workload, a changed addon) belongs in the stack YAML and `ankra cluster apply`.

```bash
ankra cluster delete pod <pod> -n <ns>                 # any kind: deployment, cm, secret, namespace, node, ...
ankra cluster delete Certificate web-tls -n <ns> --group cert-manager.io --api-version v1
ankra cluster restart deployment <name> -n <ns>        # kubectl rollout restart; also statefulset, daemonset
ankra cluster cordon <node> / uncordon <node>
ankra cluster drain <node> --dry-run                   # prints the plan; without --dry-run cordons + deletes pods
ankra cluster helm get <release> -n <ns> -o values > values.yaml
ankra cluster helm history <release> -n <ns>
ankra cluster helm rollback <release> -n <ns> --revision <n>
ankra cluster helm upgrade <release> -n <ns> --chart <repo/name> --values values.yaml
```

`drain` deletes pods rather than evicting them (the agent has no eviction relay yet), so
PodDisruptionBudgets are not consulted - check them first on a node that carries a quorum member.
A pod owned by a controller comes straight back after `delete pod` - that is the single-replica
restart. `delete` exits 3 when an object did not exist and 1 when the cluster refused, so scripts
can tell the two apart. A Helm release an Ankra addon manages is refused by `rollback`/`upgrade`:
change the addon in the stack instead.

## Cluster access

```bash
ankra cluster access list --cluster prod          # role, namespace, Expires (or standing) and Reason per grant
ankra cluster access grant <email> --cluster prod --role view|edit|admin|cluster-admin \
  [--namespace <ns>] [--expires 30m|4h|7d|<RFC3339>] [--reason "..."]
ankra cluster access revoke <grant-id|email> --cluster prod
ankra cluster access elevate --cluster prod --role edit --expires 4h --reason "..."   # break-glass, for yourself only
ankra org access-policy get                        # creator role, ceiling, elevated lifetime, reason rule, pending proposal
ankra org access-policy set --max-role edit --creator-role view --reason "..."   # PROPOSES; prints the apply link
ankra org access-policy proposals [--status pending|all] ; ankra org access-policy proposal <id>
```

A grant without `--expires` is standing. `elevate` needs only `kube_access.elevate`, always grants
the caller, and requires `--expires` and `--reason`; run it again to extend, `revoke <grant-id>` to
end it early. A grant the organisation access policy refuses names the limit and what to pass. The
CLI cannot change the policy: `set` only proposes (needs `kube_access.manage`), prints the before
and after, the proposal id, its 7-day expiry and an apply link, and an organisation owner or admin
opens that link signed in and applies it. `--wait` blocks until it is decided (exit 0 applied, 4
dismissed, 1 expired or superseded, 5 on `--timeout`). See `ankra-security`.

## Triage

```bash
ankra cluster operations list
ankra cluster operations steps <execution-id>
ankra cluster operations retry <execution-id>
ankra cluster stacks list                   # last deploy and count of parts needing attention
ankra cluster stacks get <stack>            # each part's job and health
ankra cluster stacks history <stack>
ankra cluster agent status
```

`stacks list <stack>` shows the same detail as `stacks get <stack>`. The last deploy is the
newest deploy that touched the stack itself or any of its parts, even a description change.
Each part has its own job history. Add-on health comes from stored reports. An open draft
shows its own wave and may hide deployed state. Use `-o json` or `-o yaml` to read
`last_deploy` and the parts' `job`, `health`, `health_read_at` and `health_unknown_reason`.
Older platforms may omit these fields. Treat missing reports as unknown.

A failed platform execution explains more deploy failures than pod logs do - start there. See
`ankra-troubleshooting`.

## Recovering from a failed Kubernetes version hop (Ankra staff only)

After a failed `ankra cluster upgrade` whose nodes were rolled back by hand, the platform still
records the new version and re-runs the hop as soon as it may act again. Ankra staff hold the
cluster still and put the record back with:

```bash
export ANKRA_STAFF_SESSION='<staff admin-portal session>'   # an API token is refused here
ankra cluster operations hold set <cluster-id> --for 4h --reason "hop failed, manual rollback"
ankra cluster upgrade rollback-record <cluster-id> v1.34.5+k3s1 --reason "control plane rolled back"
ankra cluster operations hold get <cluster-id>    # wait until the record check says confirmed
ankra cluster operations hold lift <cluster-id> --reason "record confirmed"
```

These commands take the cluster by id, not name, and never use the saved login: a customer
login, a service token or an MCP client cannot run them, so do not offer them to a customer.
While a hold is in force every write to the cluster through Ankra (a deploy, a scale) is refused
with 409. `rollback-record` is refused without a hold, while a write is running, or when the
platform's last read of the control planes does not show the version; the lift is refused until
the platform has read every node at the recorded version (`--force` overrides, audited).

## Agent upgrades

```bash
ankra cluster agent status                       # version, check-in, whether auto-upgrade is on
ankra cluster agent auto-upgrade disable --reason "freeze window"   # fence this agent off from the fleet rollout
ankra cluster agent auto-upgrade enable --reason "freeze over"      # put it back in
ankra cluster agent upgrade                      # apply a release now, whichever way the switch sits
ankra cluster agent upgrade --version 2.1.1250   # install exactly that published release
ankra cluster agent upgrade --version 2.1.1247 --allow-downgrade   # roll back on purpose
```

The fleet rollout upgrades every online agent that has not opted out, as soon as the cluster has
no write execution running; it knows nothing about your freeze windows, so disable it ahead of
one and enable it after. Each switch is recorded in the audit log (`set_agent_auto_upgrade`, with the
previous value and your `--reason`), so say why. The MCP twins are `get_cluster_agent_status`, `set_cluster_agent_auto_upgrade`
and `upgrade_cluster_agent` (which takes the same `version` / `allow_downgrade`).

`agent upgrade` without `--version` installs the newer of the release the agent runs and the latest
stable one, so it never moves an agent backwards (a release candidate is re-rendered where it is).
A `--version` older than the running release is refused (exit 2) unless `--allow-downgrade` is also
given, and a release that is neither published nor running is refused the same way: a downgrade
only happens when both flags say so.

## Agent sizing

```bash
ankra cluster agent resources get                          # memory/CPU limits and requests; "chart default" when unset
ankra cluster agent resources set --memory-limit 2Gi       # only the flags passed are sent
ankra cluster agent resources set --memory-limit ""        # clear one member back to the chart default
```

An agent being OOM-killed needs a bigger memory limit stored here, not a hand-run
`helm upgrade --set resources.limits.memory=...`: the next agent upgrade renders the hand-set value
away, while the stored one rides every install and upgrade Ankra generates. The command prints the
platform's sentence saying whether the agent took the change now, at its next upgrade, or when it
reconnects.

## Agent tolerations

```bash
ankra cluster agent tolerations get                                             # stored list and what Ankra knows of it
ankra cluster agent tolerations set --toleration purpose=db:NoSchedule          # key[=value]:Effect; repeat for more
ankra cluster agent tolerations clear --yes                                     # back to what its Helm release lists
```

For an agent that has to run on a tainted node. The list is stored on the platform and added to the
tolerations the agent's Helm release lists, in every install, upgrade and re-render; `set` replaces
the stored list as a whole. A toleration lets the agent run on a node, it does not make it prefer
one. Tolerating a NoExecute taint also means the agent is not evicted while the taint is there.
Node-condition taints (`node.kubernetes.io/...`) and the ones the Cluster Autoscaler, Karpenter,
Cilium and Ankra put on nodes they remove or prepare are refused. `clear` asks first: an agent left with no node that admits it stays Pending and the cluster shows
as offline. Never hand-edit the Deployment or run `helm upgrade --set tolerations...`: the first is
rendered away by the next upgrade, the second replaces the tolerations the install set.

## Hosted logs

```bash
ankra cluster logs-ship status                   # on/off, platform availability, whether the agent follows it
ankra cluster logs-ship enable                   # sends every running container's log lines to Ankra (kept 7 days): ask the user, then add --yes
ankra cluster logs-ship disable                  # opt out; no confirmation needed
ankra org hosted-logs show                       # this month's log text against the free 5 GB, paused or not, paid logs setting
ankra org hosted-logs set --paid --limit 20      # paid logs up to EUR 20 a month (agrees to a charge: asks; --yes in scripts)
ankra org hosted-logs set --paid=false           # paid logs off: sending pauses at the free 5 GB; no confirmation
```

Ankra restarts a NotReady control plane node through the cloud provider when the other control
planes are Ready and etcd keeps quorum without it. The switch is per cluster and on by default:

```bash
ankra cluster control-plane-heal get                    # switch + latest NotReady episode (shadow = recorded only)
ankra cluster control-plane-heal set --enabled=false    # stop the automatic restart (needs clusters.write)
ankra cluster worker-heal get                           # the same switch for NotReady worker nodes
ankra cluster worker-heal set --enabled=false           # leave a NotReady worker for you to handle
```

More per-cluster reads and switches (the cluster is `--cluster` or the selected one):

```bash
ankra cluster baseline                                  # Ankra Baseline score: each check pass, fail or unknown with its evidence
ankra cluster export -f cluster.yaml                    # the cluster's whole ImportCluster YAML, as 'cluster apply -f' takes it
ankra cluster metrics source                            # registered metrics source, its health and credential (never a secret)
ankra cluster held-updates take <notification-id> --fingerprint <fingerprint>   # take the platform add-on updates one held card names
ankra cluster dns-token status                          # where the rotation of the cluster's DNS write token stands
ankra cluster dns-token rotate                          # mint a replacement; the replaced token stays valid
ankra cluster dns-token revoke-previous --yes           # only after external-dns restarted onto the new token
```

An unscored cluster has no Baseline score, which is not a score of zero, and an unknown check is
never a pass. `held-updates take` needs the card's id and `data.fingerprint` as they were read: a
card that changed since is refused, so nothing is taken unseen. Confirm with the user before
`dns-token revoke-previous --yes`: a cluster whose external-dns still uses the replaced token
stops publishing DNS records.

Provider settings on clusters Ankra provisions name the cluster as the argument or with `--cluster`:

```bash
ankra cluster k3s-disabled-components get <cluster>                          # k3s packaged components kept disabled
ankra cluster k3s-disabled-components set <cluster> --components traefik     # the complete list; entries can be added, never dropped
ankra cluster upcloud gateway-plans --credential-id <id>                     # NAT gateway plans, the default, the change notice
ankra cluster upcloud gateway-plan <cluster> --plan <plan>                   # interrupts outbound internet for minutes; asks first
ankra cluster upcloud load-balancer-plans --credential-id <id>
ankra cluster upcloud load-balancer-plan get|set <cluster> [--plan <plan>]   # ingress load balancer plan, recorded and live
ankra cluster upcloud available-zones --credential-id <id>
ankra cluster ovh gateway-model <cluster> --model s|m|l|xl|2xl|3xl
ankra cluster hetzner external-cloud-provider converge <cluster>             # store the flag where nodes already run that way; restarts nothing
```

Ankra backs up each running cluster's etcd state every six hours and keeps the 4 newest backups plus
one a day for the cluster's retention window (7 days by default, 1 to 90). A shorter window deletes
the daily backups outside it, so the command asks first; confirm with the user before passing `--yes`:

```bash
ankra cluster state-snapshots retention                 # the window in effect (and whether it is the default)
ankra cluster state-snapshots retention --days 30       # keep 30 days (needs clusters.write)
```

Control-plane changes on clusters Ankra provisions are `ankra cluster <provider> control-plane
get|set-count|set-instance-type` (details in `ankra-cloud-clusters`). Resizing the ONLY controller
of a running Hetzner cluster takes the Kubernetes API down for a few minutes and needs
`--accept-api-downtime`; get the user's explicit go-ahead first, or grow to three controllers for a
resize without downtime. Other providers resize a single controller only on a stopped cluster.

Shipping logs to Ankra's hosted log store is opt-in per cluster and off by default; turning it on
needs `clusters.write` and sends customer log content out of the cluster, so confirm with the user
before passing `--yes`. `status` names an agent that does not follow the switch yet (too old: fix
with `ankra cluster agent upgrade`; or opted out locally with `logs_ship.enabled: false` in its Helm
values) and a platform where hosted logging is not live yet (the switch is stored, nothing ships
until it is).

Hosted logs are included until 31 December 2026. From 1 January 2027, 5 GB of log text a month is
free per organisation, then EUR 0.25 per GB, kept 7 days; at the free 5 GB sending pauses for the
rest of the month unless someone with `billing.manage` turns on paid logs with a monthly limit, and
a notice goes out at 80% and 100%. `logs-ship status` and `org hosted-logs show` say when the organisation is paused and
why. Turning paid logs on agrees to a charge (log text the month already sent above the free 5 GB
counts toward it) and needs `billing.manage`: never pass `--yes` to `org hosted-logs set --paid`
without the user's explicit go-ahead and the limit they chose. Built-in metrics are included in
every plan.

## Migrating a Docker deployment

```bash
ankra migrate up ./app --cluster shop --plan       # what will move, how big, what stays behind; changes nothing
ankra migrate up ./app --cluster shop              # convert + deploy + dump + restore, one command (rehearsal)
ankra migrate up ./app --cluster shop --stop-source --yes   # the cutover: stop the source's services, final sync
ankra migrate convert ./app --out ./app-k8s        # the steps separately: compose / Dockerfile / daemon -> stack
ankra cluster apply -f ./app-k8s/cluster.yaml      # the workloads, with empty databases
ankra migrate data ./app --cluster shop --wait     # dump every database and restore it in the cluster
ankra migrate export ./app --out ./app-data        # the two halves of `data`, separately:
ankra migrate restore ./app-data --cluster shop --wait
ankra migrate restore-status <import-id> --wait    # follow a restore started without --wait
ankra migrate imports list                         # the dumps a vault still holds (restore again, or clean up)
ankra migrate imports delete <import-id> --yes     # remove an import's dumps from the vault
ankra migrate modules                              # the modules available for other formats (see `ankra-migrate`)
```

The CLI also dispatches unknown commands to plugins, kubectl style: an executable named
`ankra-<command>` in `~/.ankra/plugins` or on PATH runs as `ankra <command>` (built-ins always
win; `ankra plugins` lists what is installed).

`up` plans before it touches anything (databases and their sizes from the running containers, free
disk, cluster, stack, vault; `--plan` stops there), applies the stack under the cluster's name, waits
for the database pods, then dumps and restores. It is safe to re-run. `export` dumps PostgreSQL and
MySQL/MariaDB through the docker CLI with the credentials the container actually runs with
(`--option docker-host=ssh://root@host` for a remote daemon, `--option project=<name>` when the compose
project runs under another name); `restore` uploads the dumps to the organisation's backup vault with
presigned URLs and the cluster's agent restores them inside the cluster - no kubectl, no database
client, Ankra never holds the data. Needs a ready backup vault (`ankra backup vaults provision`; picked
automatically when there is one) and an agent that supports data restores. Not carried, and named in
the plan: files in the volumes of non-database workloads, Redis/MongoDB/search data.

## AI from the terminal

```bash
ankra chat --mode ask "why is my ingress pod crashlooping?"
ankra chat --mode agent "open a PR fixing the failing lint job"
ankra chat health
ankra chat actions list <conversation-id>   # writes awaiting confirmation
ankra tickets list --needs-human
ankra agents runs --status running
```

- `--mode ask` - read-only, plus curated safe creations (a workspace pod to search an
  application's repositories, a throwaway PR demo, a brand-new stack). It never changes existing
  infrastructure and never opens a pull request.
- `--mode agent` - can act. Opening a pull request is automatic (the PR is the review gate); other
  destructive changes stay confirmation-gated via `ankra chat actions`.

Connect a coding agent to the Ankra MCP server with one command. It adds a server to that agent's
configuration, so first ask the user whether to add the Ankra MCP server
(`https://platform.ankra.app/api/v1/mcp`) and wait for a yes; skip it where the `ankra` server is
already connected. It mints a read-only MCP token (`--write` adds the mutating tools) that expires in
90 days (`--expires-days`), keeps it in a file only you can read and registers the server with the
client; the token is never printed or written into the client's config. Run it again to renew (the old token is revoked).

```bash
ankra mcp connect --client claude-code
ankra mcp connect --client cursor --write
```

Connect Slack for Ankra's AI from the terminal (organisation admin, a person's token): `connect`
prints the install address and waits until someone approves it in a browser on any machine
(exit 5 after `--timeout`, default 15m); `--no-wait` prints the address and exits.

```bash
ankra slack connect
ankra slack status
```

Omit `--mode` to use the server default. MCP token scopes mirror the modes:
`ankra tokens create <name> --scopes mcp:read` for the Ask surface, `--scopes mcp:read,mcp:write`
for the Agent surface. See `ankra-ai-agents` and `ankra-ai-gateway`.

## Support requests

```bash
ankra support create --subject "Nodes NotReady" --description "..." --cluster prod
ankra support list
ankra support get <ticket-id>
ankra support comment <ticket-id> --message "Any update?"
ankra support attach <ticket-id> ./screenshot.png
ankra support close <ticket-id>
```

Every request is reviewed by Ankra AI before it reaches the team; `--force` on `create` submits a
flagged request anyway. Attach the evidence (operations output, logs) rather than describing it.

## Cloud cost

```bash
ankra cost summary                       # fleet rollup: projected month end, month to date, run rate, by provider, costliest clusters
ankra cost savings                       # savings levers per cluster (right-size idle, reduce unallocated, off-hours schedule) with their monthly saving, the total counting each cluster once at its best; unpriced and stale clusters; waste summary
ankra cost cluster prod-eu               # one cluster: breakdown by component, namespace allocation, daily trend
ankra cost settings get                  # display currency, the discount of each provider account and Everything else, network egress estimate
ankra cost settings set --account-discount "hetzner main=20"   # admins only; one account's discount ("<account>=none" clears it); only the flags you pass change
ankra cost settings set --currency eur --discount 12.5   # --discount is Everything else: clusters priced through no provider account
ankra cost namespaces prod-eu            # cost per namespace; `cost object` for one stack, application or credential
ankra cost trend                         # how the run rate moved, with `cost events` for why
ankra cost budgets list                  # monthly budgets (set, delete)
ankra cost rate-cards list               # what private capacity costs per vCPU, GB of memory and storage (set, delete)
ankra cost estimate prod-eu --draft-file draft.json   # price a what-if set of node groups; without the flag, what runs today
ankra cost waste list                    # open cloud-waste findings, what they cost, which scans failed
ankra cost waste resolve <finding-id> --yes   # clean up one waste finding (`resolve-batch` for many, `resolved` for what it saved)
ankra cost decisions list                # proposals and their ledger (`cost ledger`: what decisions actually saved)
ankra cost autopilot get                 # how much Ankra may do about cost on its own
ankra org usage                          # what the organisation used of Ankra itself, per meter
```

Figures are list-price estimates in the organisation's display currency, priced hourly from each
cluster's node inventory and allocated to namespaces by CPU and memory share. A cluster with no
estimate prints its readiness reason (no cloud credential, unsupported provider, nodes still
syncing) - never zeros. Add `-o json` to script against the same document the portal reads.

## Workspaces, pages and skills

```bash
ankra exec -- go test ./...              # sends this worktree (ignored files stay) to its Ankra Workspace pod and runs there; ask before the first run
ankra workspace up --wait                # bring the workspace up ahead of time (status, down)
ankra dev install                        # ask first: shims on the user's PATH send plain go test / golangci-lint / pnpm typecheck to the workspace
ankra pages deploy ./site --site report --access organisation  # share a static build with the team
ankra canvas publish report.html         # only when the user asks for a public link: an HTML, SVG or Markdown page at an unguessable URL (list, unpublish)
ankra canvas library                     # the saved canvases you can see (get --content, create, update, delete, revisions, comments)
ankra skills list                        # the Ankra skills on this machine, and which assistants hold them
```

You already have these skills. A user who wants them in another assistant adds them there
themselves: https://docs.ankra.ai/integrations/agent-skills.

## Scripting

```bash
export ANKRA_API_TOKEN=<token>              # never hardcode in a repository
ankra cluster info --cluster prod -o json
ankra cluster logs -l app=web -n prod --follow=false -o json | jq '.[].message'
ankra login --github-oidc                   # a GitHub Actions job that must call Ankra, with no stored token (needs an `ankra org oidc-trust` policy); CI itself belongs on Ankra Pipelines
ankra tokens rotate <token-id>              # renew before expiry; the old value keeps working for --overlap-hours
```

- **Structured output**: most read commands take `-o json|yaml`. stdout stays parseable; hints and
  errors go to stderr.
- **Token resolution order**: explicit `--token`, then the saved login from `ankra login`, then
  `ANKRA_API_TOKEN`. A saved login **beats** the environment variable - run `ankra logout` first if
  you want the variable to win.
- **Exit codes are a contract**: `0` success, `1` API/runtime, `2` usage, `3` not found,
  `4` confirmation declined, `5` `--wait`/`--timeout` expiry, `6` auth, `7` RBAC permission denied
  (the role lacks the permission; re-logging in will not help), `8` a preflight blocked the change
  (nothing was changed; for example `cluster upgrade`, `application promote`), `9` waiting: not a
  failure, the work is unfinished and waits on a pause or a person's step (for example `ankra chat`,
  `application ship`). Treat `9` as "check back later", not as an error to retry.
- **Destructive commands confirm first** (`delete`, `uninstall`, `deprovision`); declining exits 4.
  In automation, decide deliberately whether to pass the command's non-interactive flag.

## Conventions to follow

- **Confirm the target before mutating.** `ankra org current` and `ankra cluster info`, every time.
- **Prefer versioned YAML** (`ankra cluster apply -f`) over ad-hoc edits, so the change is
  reproducible and reviewable.
- **Validate, then draft, then apply.** Each step is cheap; a wrong apply is not.
- **Do not reach for `kubectl` or `helm`, for reads either.** Use `ankra cluster get`, `describe`,
  `events`, `logs`, `top` and `metrics query` to look, and
  `ankra cluster exec <pod> -n <namespace> -- <command>` to run one command in a container.
  Changes belong in the GitOps repo or `ankra cluster apply`. If the CLI has no command for
  something, report that gap and stop; do not suggest `kubectl` in its place.
- **Never paste secrets** into a command line - use stdin, a prompt, `--set-file` or `--set-env`,
  or `ankra secrets create <name> --generate` so nobody handles the value at all.

## Related skills

- Authoring the YAML you apply: `ankra-import-cluster`, `ankra-stacks-addons`.
- Deploying your own code: `ankra-ship` first, then `ankra-applications` and `ankra-cicd`.
- Reusing a stack across clusters: `ankra-stack-profiles`.
- When it breaks: `ankra-troubleshooting`.
- Everything above, safely: `ankra-security`, `ankra-sops-secrets`, `ankra-platform-principles`.
