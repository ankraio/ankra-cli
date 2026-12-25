---
name: ankra-security
description: Secure an Ankra organisation end to end - API tokens, service tokens, rotation and GitHub OIDC trust, MCP scopes, organisation roles and membership, cluster access grants through the kube gateway (time-boxed grants, break-glass elevation and the organisation access policy), credential scope for Git/registry/cloud, secret handling with SOPS, application code and container scanning findings, the Security Center's fleet-wide CVE findings with CISA KEV and EPSS exploitation intelligence, and how much autonomy the AI agents and MCP tool servers are given, including the AI kill switch. Use when the user asks about permissions, RBAC, who can access a cluster, break-glass access, token scopes, least privilege, a security review, hardening, handling secrets safely, vulnerabilities, a CVE, or what is exploited in the wild.
---

# Ankra security

## Recommended path

- Golden paths 3 (the estate) and 4 (day 2), as listed in `ankra-platform-principles`. Start a
  review read-only with `ankra org current`, then the review pass at the end of this skill.
- Fix CVEs top-down by exploitation (CISA KEV, then EPSS), not by CVSS. A code fix goes through a
  pull request and the pipeline (`ankra-ship`); an add-on fix is a pinned chart bump in Git
  (`ankra-gitops`).
- Least privilege everywhere: expiring, narrowly scoped tokens; `view` grants with time-boxed
  elevation above it; secrets sealed with SOPS (`ankra-sops-secrets`); AI in Ask mode until a
  binding is deliberately promoted (`ankra-ai-gateway`).
- Anti-patterns: standing `cluster-admin`, a long-lived CI token in a repository secret, a decrypted
  value in a transcript, and changing anything during a review pass without asking.

Ankra has five distinct places where access is granted. Confusing them is how a "read-only" token
ends up able to open pull requests, and how a developer who needed to read logs ends up
`cluster-admin`.

| Layer | Grants | Managed with |
|-------|--------|--------------|
| **API tokens** | What a script or an MCP client can call | `ankra tokens` |
| **Organisation roles** | What a member can do in Ankra | `ankra org members`, `ankra org roles` |
| **Cluster access grants** | Kubernetes API access through the Ankra gateway | `ankra cluster access` |
| **Credentials** | What Ankra can reach in Git, registries and clouds | `ankra credentials`, `ankra helm credentials` |
| **Agent autonomy** | What the AI may do without a human | Ask/Agent mode, MCP tool grants |

## 1. API tokens and MCP scopes

```bash
ankra tokens list
ankra tokens create ci-payments --expires 2026-12-31
ankra tokens create cursor-readonly --scopes mcp:read
ankra tokens create agent-writer   --scopes mcp:read,mcp:write
ankra tokens rotate <token-id> --overlap-hours 24   # same name and scopes; the old one stops after the overlap
ankra tokens revoke <token-id>
ankra tokens delete <token-id>          # only after it is revoked

# Automation: a service account's token, which outlives the person who made it
ankra tokens create ci-deployer --service --role member --label pipeline --expires 2027-01-31T00:00:00Z
ankra tokens list --service
ankra tokens rotate <token-id> --service
ankra tokens revoke <token-id> --service
ankra tokens delete <token-id> --service   # after revoking; the account's last token names `ankra org remove <account_id>`
```

- **Omitting `--scopes` creates a REST-only token** — it can drive the CLI and API but exposes no
  MCP tool surface. That is the right default for CI.
- **`mcp:read`** is the Ask surface: reads plus the curated safe creations (a workspace pod, a
  throwaway PR demo, a brand-new stack). Give this to an editor integration.
- **`mcp:read,mcp:write`** adds the mutating tools, including opening fix pull requests. Give it
  only where you want the agent to act.
- **Always set `--expires`.** A token with no expiry is a permanent credential nobody will
  remember to rotate.
- Revoke first, delete second — the two-step exists so an accidental delete cannot hide an active
  credential.
- **Automation uses a service token, not a person's.** `--service` makes the token belong to a
  service account with its own role (which may not exceed yours), so it keeps working when someone
  leaves. Renew it with `tokens rotate`, which prints only the new value when stdout is not a
  terminal (`TOKEN=$(ankra tokens rotate <id>)`).
- **No stored token at all** is better still where it applies: CI on Ankra Pipelines runs inside
  the platform, and a GitHub Actions job that must call Ankra can exchange its OIDC token for a
  minutes-long one (`ankra org oidc-trust create ...`, then `ankra login --github-oidc
  --organisation-id <id>`). A policy names one repository by its numeric ids; pin a ref and a
  protected environment. From Terraform (provider 0.5.0) the same policy is
  `ankra_oidc_trust_policy`; changing any argument replaces it and revokes every token it minted.
- **Connecting a coding agent:** `ankra mcp connect --client claude-code|cursor|codex` mints an
  `mcp:read` token (`--write` adds `mcp:write`) that expires in 90 days, keeps it in a file only you
  can read and never writes it into the client's config. Prefer it over pasting a token by hand;
  re-running renews and revokes the old one. It adds the Ankra MCP server to that assistant, so ask
  the user first and wait for a yes.

Resolution order in the CLI is `--token`, then the saved login from `ankra login`, then
`ANKRA_API_TOKEN`. A saved login **beats** the environment variable, so a script that seems to
ignore `ANKRA_API_TOKEN` usually needs `ankra logout` first.

Store tokens in the CI secret store or the environment — never in the repository, never in a
committed `.ankra.yaml`.

## 2. Organisation roles and membership

```bash
ankra org members
ankra org roles                          # the assignable roles
ankra org invite <email> --role viewer   # owner, admin, operator, member, viewer, read-only
ankra org remove <user-id>               # the id `org members` prints
ankra org current
```

Invite at the lowest role that works, and review membership when people change teams. Role is also
what gates MCP tool grants (below), so a wide role quietly widens agent capability too.

## 3. Cluster access through the kube gateway

```bash
ankra cluster access list --cluster prod          # each grant's Expires (or standing) and Reason
ankra cluster access grant alice@example.com --cluster prod --role view
ankra cluster access grant bob@example.com --cluster prod --role edit --namespace payments \
  --expires 4h --reason "INC-4711: restart the stuck rollout"
ankra cluster access revoke alice@example.com --cluster prod   # or a grant id
ankra org access-policy get                        # the limits every grant is held to
ankra org access-policy set --max-role edit --elevated-max-ttl 4h --reason "..."   # proposes; an owner/admin applies
ankra security access --cluster prod               # review: risky grants with their fix, and what could not be checked
```

Roles bind to Ankra-managed ClusterRoles: `ankra:view`, `ankra:edit`, `ankra:admin` and
`ankra:cluster-admin`. None of them carries `impersonate`, `escalate` or `bind`, and the gateway
strips `Impersonate-*` headers, so a grant cannot be widened from inside the cluster. Grants are
**cluster-wide by default**; pass `--namespace` to scope one. `--expires` takes a duration (`30m`,
`4h`, `7d`) or an RFC 3339 time. Without it the grant is standing. Granting again re-times an
existing grant in place.

Two rules that carry most of the value here:

- **`view` is enough for troubleshooting.** `ankra cluster logs --previous`, `describe`, `events`
  and `top` all work through the platform without a grant at all; a grant is only needed for a
  person's own kubeconfig context. Reaching for `edit` to read a crash log is a common and
  unnecessary escalation.
- **Standing `admin` and `cluster-admin` grants are a finding.** Access above `view` should be
  time-boxed: grant it with `--expires` and `--reason`, or let the person who needs it take it
  through break-glass. Replace every standing one with a time-boxed grant unless someone
  justifies it.

### Break-glass with `elevate`

```bash
ankra cluster access elevate --cluster prod --role edit --expires 4h --reason "INC-4711: restart the stuck rollout"
ankra cluster access revoke <grant-id> --cluster prod    # end it early
```

The `kube_access.elevate` permission lets its holder give **itself** time-boxed access and nothing
else. The grantee is always the caller, a person or a service account's token. It cannot grant
others, create a standing grant, list grants, or change the policy. `--expires` and `--reason` are
required, the expiry must fall within the policy's elevated lifetime (4 hours when the policy sets
none), and the role never goes above the policy's ceiling. Run it again to extend.

For automation that has to change a cluster now and then, use a service account with a custom
role holding only `kube_access.elevate` and `kube_access.use`, and standing Kubernetes access of
`view`. It reads all the time and elevates, with a reason, only when it has to write.

### The organisation access policy

The policy is opt-in. An organisation without one gives a cluster's creator `cluster-admin` and
sets no ceiling.

| Field | What it limits |
|-------|----------------|
| `creator_grant_role` | The role a cluster's creator gets |
| `max_grant_role` | The ceiling for every grant, admins included. It also caps Kubernetes access bundled into custom roles |
| `elevated_max_ttl_seconds` | Grants above `view` must expire within it |
| `require_reason_from_role` | Grants from this role up need `--reason` |

`ankra org access-policy get` reads it and needs `kube_access.manage`, `kube_access.policy` or
`kube_access.elevate`. Changing it needs `kube_access.policy` (owners and admins) and a person
signed in: no API token can change it, whatever its scopes. A token (the CLI, an MCP client) with
`kube_access.manage` can only PROPOSE a change: `ankra org access-policy set --max-role edit
--creator-role view --reason "..."` prints the before and after, the proposal id, its 7-day expiry
and an apply link; an owner or admin opens the link signed in (Organisation settings, Roles,
"Kubernetes access policy") and applies or dismisses it. One proposal is pending at a time (a new
one replaces it), and applying is refused if the policy moved since it was proposed. `ankra org
access-policy proposals` and `proposal <id>` read them; `set --wait` blocks until it is decided.
Set a ceiling and an elevated lifetime in every organisation that runs production clusters.

A grant the policy refuses fails with a 403 naming the limit: `cluster_access_policy_violation`,
`cluster_access_grant_expiry_required`, `cluster_access_grant_lifetime_exceeded` or
`cluster_access_grant_reason_required`. The CLI prints what to pass instead.

Every grant is audited (`cluster_access_grant_created`, `cluster_access_grant_extended`,
`cluster_access_grant_deleted`), and so is every policy change (`cluster_access_policy_updated`).
An elevation sends a `cluster_access_elevated_grant` warning and a policy change sends
`cluster_access_policy_changed` through the organisation's notification routes. Route both to a
channel a human reads (see `ankra-alerts-webhooks`).

```bash
ankra cluster kubeconfig add --use     # a kubeconfig context using ankra cluster kube-token
ankra cluster kubeconfig list
ankra cluster kubeconfig remove <context>
```

The kubeconfig credential plugin mints short-lived credentials per call, so there is no long-lived
kubeconfig to leak. That context is for the people and tools a grant was given to. An agent
working a task does not use it: it reads through `ankra cluster get|describe|events|logs|top` and
`ankra cluster exec`, which the platform checks and records, and makes changes in the GitOps repo.

## 4. Credentials: scope, and what they can really reach

```bash
ankra credentials list
ankra credentials get <name>
ankra credentials repositories <name>    # what a Git credential can ACTUALLY reach
ankra credentials validate <name>
ankra credentials propagation <name>     # after a rotation: which clusters serve the new value, and whether the old one is safe to revoke
ankra helm credentials list
```

`credentials repositories` is the one to run in a review: a Git credential that was meant for one
repository frequently reaches an entire organisation, and nothing in its name says so.

- Scope Git credentials to the repositories Ankra needs, and no more.
- Registry credentials come in three flavours and should not be shared: a **push** credential for
  CI, a **read** credential for Ankra, and a **pull secret** for the cluster. Where the registry
  supports it, hand Ankra an **admin** credential so it mints a narrow per-application robot
  instead — see `ankra-app-integrations`.
- Cloud provider credentials should be scoped to the project/subscription Ankra manages.

## 5. Secrets

```bash
ankra cluster sops-config                          # the public key in use
ankra cluster encrypt manifest <name> --key password --key username
ankra cluster encrypt addon --name <addon> --key apiKey
ankra cluster decrypt manifest <name>              # verify shape, never to copy values
ankra cluster get secrets <name> -n <namespace>    # values come back as sha256 digests
ankra application env-secrets list <application-id>
ankra secrets list                                 # organisation secret slots: who uses each, never values
ankra secrets create <name> --generate             # a value nobody sees; prints its sentinel
```

- **Nothing sensitive is committed in plaintext.** Encrypt with SOPS and declare `encrypted_paths`
  so Ankra decrypts the right fields — an encrypted value with no declared path deploys as
  ciphertext.
- **Values that must not live in Git go in `ankra secrets`.** A secret slot keeps the value in
  Ankra's vault; the stack carries only `${SECRET_SLOT:<id>}` at a key `encrypted_paths` declares,
  and Ankra substitutes it when it seals the file. `--generate` means no person or model ever sees
  the value; otherwise pipe it on stdin or use `--from-file`, never argv. `rotate` replaces it in
  place, and `delete` is refused while anything references the slot (see `ankra-sops-secrets`).
- **Never print a decrypted value** into a terminal transcript, a pull request, a commit message,
  an issue, or chat. Report the key name and its state.
- **Live Secret values are digests by default.** `ankra cluster get secrets` shows keys and
  `sha256:` digests (which still change when a value does). `--reveal` prints one named Secret's
  values, needs `kubernetes.secrets_reveal` (operator, admin, owner) and is audited. Reach for it
  only when a person explicitly needs the value.
- **When a credential leaks, rotate it at the source** and re-seal the new value with
  `encrypt --set`. Organisation key rotation is not self-service.
- Profiles never store secret values; after building a stack profile from a sealed stack, confirm
  each sealed resource still declares its `encrypted_paths` before publishing (see
  `ankra-stack-profiles`).

## 6. Supply chain

```bash
ankra application code-security <application-id>
ankra application container-security <application-id>
ankra application security-versions <application-id>   # every published tag: BOM, findings, where it runs, licence verdict
ankra application pull-request-reviews <application-id>
ankra application upgrade-workflow <application-id>    # add scanning steps to an older build workflow
```

The recommended build is Ankra Pipelines (`ankra-ship`): Semgrep over the source, Checkov over the
manifests and Trivy over the image, gated before an immutable `sha-` tag is published. An
application whose build has no scanning step is a finding in itself. So is a floating image tag or
an unpinned chart version: a mutable tag means the artefact you reviewed is not necessarily the
artefact that runs, which defeats every other control here.

## 7. The Security Center: findings, KEV and EPSS

```bash
ankra security overview                          # fleet totals, KEV exposure, scanner coverage
ankra security findings --known-exploited        # the CVEs CISA lists as exploited in the wild
ankra security findings --severity critical --fixable true --sort epss
ankra security finding <finding-id>              # CISA's guidance and every active occurrence
ankra security finding <finding-id> --status resolved --cluster <c>   # the paged occurrence listing
ankra security workloads --known-exploited       # scanned workloads ranked by risk score
ankra security clusters --status stale           # per-cluster posture and scanner freshness
ankra security namespaces --cluster <c>          # per-namespace posture; rows sum to the cluster
ankra security pods --cluster <c> --namespace <ns>   # each container joined to its scanned workload
ankra security stacks --cluster <c>              # per-stack exposure; `security stack <name>` for one
ankra security addon <addon> --cluster <c>       # one add-on's attributed findings on a cluster
ankra security advisory CVE-2026-1234            # the platform's advisory: NVD/OSV, CISA, your exposure
```

Dispositions - the acknowledgements and accepted risks that shape the actionable set:

```bash
ankra security dispositions --status expiring --status fix_available   # what needs review
ankra security dispositions preview --occurrence <id> --disposition accepted_risk
ankra security dispositions create --occurrence <id> --disposition acknowledged --reason "..." --expires-at 2026-12-31
ankra security dispositions create --occurrence <id> --scope namespace --disposition accepted_risk --reason "..." --expires-at 2026-12-31
ankra security dispositions update <policy-id> --expires-at 2027-03-31
ankra security dispositions revoke <policy-id> --reason "fix rolled out"
ankra security code-dispositions list --application <app>            # Semgrep and Checkov findings the image gate no longer blocks on
ankra security code-dispositions create --application <app> --tool semgrep --rule <rule-id> --path <file> --disposition false_positive --reason "..." --yes
ankra security code-dispositions revoke <disposition-id> --reason "fixed in the code" --yes
```

Software bill of materials and licences:

```bash
ankra security sbom --vulnerable true            # fleet package inventory, packages a finding names
ankra security sbom --license-risk network_copyleft --license-risk source_available
ankra security sbom images --cluster <c>         # images publishing a BOM and where they run
ankra security sbom image <digest>               # one image's components and licences
ankra security sbom findings <digest>            # the CVEs named on one image
ankra security sbom containers --status absent   # running containers with no BOM
ankra security sbom export <digest> --format cyclonedx --output-file app.cdx.json
```

Compliance and per-cluster posture:

```bash
ankra security compliance                        # every cluster's benchmark pass/fail totals
ankra security compliance frameworks             # GDPR, ISO 27001, SOC 2, NIST CSF with scores
ankra security compliance frameworks enable soc2
ankra security compliance frameworks report soc2 --month 2026-08
ankra security compliance export --format json --output-file evidence.json   # needs audit.read
ankra security benchmarks --cluster <c>          # CIS and other benchmarks, failing controls with remediation
ankra security benchmarks resources --cluster <c> --check 5.1.1 --benchmark cis-1.23
ankra security violations --cluster <c>          # pod-security policy results and the policy mode
ankra security network-exposure --cluster <c>    # NetworkPolicy over-privilege per direction
ankra security policy-mode enforce --cluster <c> # audit -> enforce; always confirms
ankra security policy-mode off --cluster <c>     # uninstall the Kyverno engine; native pod security stays in audit
ankra security enable-baseline --cluster <c>     # install the scanner and policy add-ons
ankra security history --cluster <c> --days 30   # daily snapshots: how the posture moved
ankra security report-schedule --cluster <c>     # the emailed security report: frequency, recipients, last sent
ankra security report-schedule set --cluster <c> --frequency daily --recipient sec@example.com   # daily, weekly or monthly; replaces the whole schedule
ankra security report-schedule send --cluster <c> # queue one report now
ankra security evidence destinations list        # where evidence goes: a Vanta document, a Wazuh relay, a signed webhook
ankra security evidence destinations create --name siem --kind webhook --url https://siem.example.com/ankra --secret-stdin
ankra security evidence destinations revoke <destination-id> --yes   # deletes its credential; cannot be undone
ankra security evidence deliveries send --destination <destination-id> --framework iso27001 --month 2026-10
ankra security evidence deliveries list --destination <destination-id>
ankra security evidence deliveries submit <delivery-id>              # Vanta only: an uploaded draft is not submitted
ankra security finding rebuild-plan <finding-id>   # the base-image bump pull requests a finding would get; a read
ankra security remediations start <finding-id> --yes   # open or reuse the fix pull requests and follow each to a verified rescan
ankra security remediations list ; ankra security remediations get <run-id>   # "uncertain" never means clean
ankra security remediations cancel <run-id> --yes  # stop following a run; its pull request stays
ankra security finding rebuild <finding-id> --yes  # open the pull requests only, without a run
```

An evidence destination's credential (a webhook signing secret, a Wazuh bearer token, a Vanta
client secret) is never an argument: pipe it with `--secret-stdin` or let the command prompt for
it. The platform stores it and never returns it. `delivered` means the destination accepted the
transport, not that it indexed the evidence, and a Vanta delivery stays `uploaded` until it is
submitted.

This is the portal's Security Center from the terminal - one logical finding per CVE and
package, deduplicated across clusters and workloads, each carrying its exploitation
intelligence: whether CISA lists the CVE in its Known Exploited Vulnerabilities catalog (with
the remediation deadline and required action) and the FIRST EPSS probability of exploitation
in the next 30 days.

- **The default sort is exploitability** - CISA listing first, then EPSS, then severity - so
  the top of the list is what is being exploited, not what merely has the highest CVSS score.
  Work it top-down; a medium on the KEV list outranks an unexploited critical.
- The default listing is the actionable set (open and acknowledged). `--status any` widens it
  to accepted-risk and resolved findings; `--cluster`, `--addon` and `--namespace` narrow the
  blast radius question.
- **`security clusters` answers "can I trust this picture?"** - a cluster whose scanner is
  `stale` or `unscanned` has findings you are not seeing. Treat scanner freshness as a
  finding of its own.
- `advisory` works for any CVE id, in a finding or not - the fastest answer to "are we
  exposed to the CVE in this morning's headlines?".
- **A disposition is a decision with a blast radius**: `preview` first, always give a
  `--reason`, set `--expires-at` or `--expire-when-fix-available` so it comes back for review.
  `accepted_risk` needs `security.manage`; `acknowledged` needs `security.triage`.
- **Pick the scope that outlives the next deploy.** `organisation_addon` (default) needs a
  catalogue add-on. For your own application's image, `--scope namespace` covers the CVE in
  every workload of that namespace on that cluster and survives rollouts and rebuilds;
  `workload` pins one workload (a Deployment, across rollouts); `image` pins one digest and
  lapses on the next build.
- **Absent is not negative.** An unsynced KEV or EPSS feed prints as unknown, a container with
  no report is "not scanned", a cluster whose agent is offline reads not_available with the
  reason. Never report any of these as clean.
- SBOM generation is opt-in per cluster (`trivy_sbom_generation_enabled` in the security
  baseline profile); the coverage line says how many scanned clusters publish one.
- Everything takes `-o json` for reporting and automation; the two exports write files.
- **Fixing is ordinary change, not a special path.** An application CVE is a base-image or package
  bump in a pull request through the pipeline; an add-on CVE is a pinned chart version bump in Git.
  The DevSecOps agent (**AI** → **Agents**) does this at **Propose** autonomy: one pull request per
  application listing the CVEs it clears. Route `security_findings` alerts (`kev`,
  `new_kev_cves`) to the owning team (`ankra-alerts-webhooks`).

## 8. Agent autonomy

```bash
ankra org mcp-servers list
ankra org mcp-servers get <name>
ankra org mcp-servers tools <name>
ankra org mcp-servers grants <name>                    # per-tool role grants
ankra org mcp-servers grant <name> <tool> --role admin
ankra org mcp-servers revoke-grant <name> <tool> --role admin
ankra org mcp-servers disable <name>
ankra agents runs --status failed
ankra ai remediation policy                            # autonomy level, per-tool 'auto' overrides, cluster scope
ankra ai autonomy status
ankra ai autonomy pause --reason "..."                 # AI may not change anything unapproved; `resume` undoes exactly that
ankra ai autonomy stop-all --reason "..."              # incident stop: cancels every AI session and run; `start-all` releases
ankra org ai-spend-cap show
```

- **Ask is the safe default and the gateway fails closed to it.** A binding with no explicit mode
  inherits the organisation default, which is `ask` until an admin changes it.
- **Agent mode auto-opens pull requests** — that is the design; the PR is the review gate. It never
  merges and never force-pushes.
- **MCP servers**: prefer `--tier read_only`, keep `--allowed-tools` to what is actually needed,
  restrict with `--cluster` where a server should only serve some clusters, and store credential
  headers with `--secret-header` (a secret slot) rather than `--header` (plaintext).
- Grant mutating tools to the narrowest role that needs them, not to `member`.
- **In the remediation policy, a per-tool `auto` runs with no approval card, and an unset cluster
  allow list means every cluster.** Both are review findings. The policy is read-only from the CLI;
  an admin changes it in the portal under **AI** → **Settings** → **Autonomy**.

See `ankra-ai-agents` for the full surface and `ankra-ai-gateway` for the Ask/Agent contract.

## A review pass, in order

```bash
ankra tokens list ; ankra tokens list --service   # no-expiry tokens, over-scoped mcp:write
ankra org oidc-trust list                # each trusted repository pinned to a ref or environment
ankra org members ; ankra org roles      # who holds what
ankra cluster access list --cluster <c>  # standing admin/cluster-admin, no Expires or Reason
ankra org access-policy get              # a ceiling and an elevated lifetime are set
ankra credentials list                   # then `credentials repositories` on each Git credential
ankra cluster sops-config                # secrets encrypted, paths declared
ankra application container-security <a> # per application; and code-security, security-versions
ankra security overview                  # KEV exposure and scanner coverage across the fleet
ankra security findings --known-exploited # what is actually being exploited, fix these first
ankra security dispositions --status expiring --status fix_available   # accepted risks due for review
ankra security compliance                # benchmark posture per cluster; not_available is a finding
ankra security sbom containers --status absent   # running containers with no bill of materials
ankra org mcp-servers list               # read_write tiers, wide tool grants
ankra ai remediation policy              # per-tool auto overrides, unscoped clusters
ankra backup vaults list                 # every vault ready, keys scoped to their bucket
ankra org audit-logs list --since 7d --actor-type agent --outcome failed   # what agents tried and were refused
ankra org audit-logs list --since 7d --resource-type <type>                # e.g. kubernetes_secret reveals, grants
```

**The audit trail (CLI v0.73.0).** `ankra org audit-logs list` reads the newest entries (last 7
days and 50 rows by default; `--since`/`--until` take `24h`, `7d`, a date, RFC 3339 or `all`;
`--limit 0` shows every match) filtered by `--actor-type agent|human|service_account|system`,
`--outcome`, `--user`, `--cluster`, `--action`, `--resource-type`, `--agent-task`, `--search`.
`ankra org audit-logs export --format csv|json --file <path>` downloads it (whole trail, 100,000-row
cap reported on stderr), and `ankra cluster audit-logs [cluster]` is one cluster's slice. All need
`audit.read` (exit 7 without it) and work with a service token holding a role with only
`audit.read`, which is how a scheduled job forwards the trail to a SIEM. Retention is 365 days:
export what a framework needs kept longer.

Report findings ranked by exposure: what is reachable, by whom, and the one command or change that
closes it. Do not change anything in a review pass without asking, and never print a secret value.

## Rules

- **Least privilege at every layer**, and the layers are independent — a narrow role does not
  narrow a token.
- **Expiry on every token.** Rotate before expiry; revoke, then delete. Automation gets a service
  token or OIDC trust, never a person's token.
- **`view` before `edit`, `edit` before `admin`**, namespace-scoped before cluster-wide.
- **Access above `view` is time-boxed** with `--expires` and `--reason`, or taken through
  `elevate`. Standing `admin` and `cluster-admin` grants are findings.
- **Plaintext secrets never reach Git**, and decrypted values never reach a transcript; a value
  nobody needs to see is generated with `ankra secrets create --generate`.
- **Pin every artefact.** Unpinned images and charts make review meaningless.
- **Ask mode by default**; promote a binding to Agent deliberately, per binding.
- **Destructive commands confirm first** (`delete`, `uninstall`, `deprovision`, `revoke`) — check
  the organisation and cluster with `ankra org current` and `ankra cluster info` before running one.

## Related skills

- `ankra-sops-secrets` — the encryption workflow in detail.
- `ankra-backups` — backup vault keys and what lives in the buckets.
- `ankra-app-integrations` — credential reuse and the registry credential split.
- `ankra-ai-agents` — MCP servers, tool grants, and agent runs.
- `ankra-ai-gateway` — Ask/Agent modes per integration.
- `ankra-platform-principles` — the least-privilege and confirm-destructive defaults.
