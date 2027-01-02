# Ankra CLI Changelog

## Unreleased

### Added

- **`ankra services upgrade <service>` moves a managed service to a newer version of its package.** It shows a review first: the versions it moves between, whether the service keeps answering while it restarts, what each version changed, the connected applications and the newest restore point. Nothing changes until you confirm it at the prompt or with `--yes`. It goes to the newest version unless `--to` names another, and a service whose last upgrade failed can go back to the version before it.

### Changed

- **Hardening: seven commands take a credential from stdin or a hidden prompt, and a demo env entry can refer to a stored secret.** `ankra ai anthropic set`, `ankra ai openai set` and `ankra org dns credentials create` read the key or the webhook URL piped on stdin (`printf '%s' "$ANTHROPIC_API_KEY" | ankra ai anthropic set`), and ask for it with the input hidden when run in a terminal. `ankra ai endpoints update --api-key-stdin` does the same for a new endpoint key; without it the stored key is kept, as before. `ankra backup vaults create`, `ankra backup vaults provision` and `ankra bucket create` read the secret access key piped on stdin with `--secret-access-key-stdin`, next to `--access-key-id`; they already asked for it in a terminal. `ankra application demo config set --secret-env NAME=<secret>` sets a demo env entry that refers to an organisation secret by its name or id: store the value once with `ankra secrets create`, which reads it from stdin or a hidden prompt, and `demo config get` then shows the reference, not the value. `--env-file <path>` reads plain `NAME=VALUE` lines from a file, or from stdin with `-`; like `--env`, its values are stored readable, so it is for settings and not for credentials. `--api-key`, `--webhook-provider-url`, `--secret-access-key` and `--env` keep working, so scripts need no change; `--api-key` and `--webhook-provider-url` are no longer required, and help marks the flags as the less safe way to give the value.
- **Hardening: `ankra exec` keeps its run log readable by you alone and records the program's name only.** `~/.claude/logs/ankra-exec.log` (or the file `ANKRA_EXEC_LOG` names) is created with mode 0600, and one that is already there is narrowed to 0600 the next time a run is logged. Its `cmd=` field now holds the name of the program without its arguments; the other fields are unchanged. A missing directory is created with mode 0700, and one that already exists keeps its mode.
- **Hardening: `ankra cluster apply` prints a new cluster's agent install command only on a terminal.** The command carries the cluster's agent token. When the text output of the first apply of a new cluster is piped or redirected, as in a pipeline, it now names `ankra cluster agent token --cluster <name>`, which prints the command where the agent is installed, and `--install-command show` prints it in the output as before. A coding agent runs the CLI without a terminal, so it takes that second step too; it needs the `agents.manage` permission, which the owner and admin roles hold. `-o json` and `-o yaml` still carry `import_command`, so scripts that read it need no change; stderr now says that the field is a credential, and `--install-command hide` leaves it empty in every format.
- `ankra security policy-mode enforce` warns before confirmation that node agents may lose access to the host. The command help explains where to review namespace exceptions.

## v0.136.0 - 2027-01-01

### Changed

- **`ankra org billing wallet` shows one balance: the credit you can spend.** Ankra Cloud usage reaches the credit wallet when its monthly invoice is finalised, so the balance alone could show credit Ankra Cloud had already used. Credit left takes that usage off, and the Balance and Net position rows are gone. The Ankra Cloud, not invoiced yet row shows how much was taken off, or says when Ankra Cloud has not reported it or its figure is old. Spend per day and Runs out say how long the credit lasts at the current spend, and Expires gives the days when the credit, or part of it, expires, with no amount. The State row reads the wallet as the Plan and billing page does, so `low` means the credit runs out within about a week, and `ankra org billing standing` says the same. `-o json` and `-o yaml` still print the platform's whole answer.

## v0.135.0 - 2027-01-01

### Added

- **`ankra services settings <service>` lists the engine's own settings a managed service can change.** NATS, Valkey, OpenSearch, SeaweedFS, VictoriaLogs and VictoriaMetrics have them, such as when NATS writes messages to the disk. Each shows its value, its default and what it takes, and naming one shows what each value means. Change them with `ankra services reconfigure <service> --setting name=value`, and go back to the default with `--reset-setting name`. Both show the same review as a resize, can be combined with `--size`, and restart each of the service's pods once. A service on an older version of its package says to update it first.

## v0.134.0 - 2027-01-01

### Added

- **`ankra cluster node-group autoscaling why` shows what keeps an autoscaled node from being removed.** For each node of the autoscaled node groups or managed node pools it lists what keeps it: pods that cannot be moved, with the volume or PodDisruptionBudget involved, CPU or memory requests above the threshold, the group's minimum or a recent scale-up. A pod is listed with the first rule it meets, so clearing that one can show another. It says so when Ankra cannot tell. `--group` and `--node` narrow the answer.

## v0.133.1 - 2027-01-01

### Fixed

- **`ankra exec` keeps following a command while Ankra cannot answer.** A server error on the output stream ended it with exit 1, although the command was still running in the workspace. It now re-attaches for up to five minutes, prints everything it missed, and brings `--apply` and `--fetch` results back the same way. When it has to give up on a command it was following, it answers 196 (did not run) only if that command never started in the workspace, so a shim that falls back to your machine does not run it a second time. A slow start no longer fails after 30 seconds.

## v0.133.0 - 2027-01-01

### Added

- **`ankra services setup` shows the internet address a service gets before you confirm.** A service with a web application of its own is published under the cluster's public domain. The setup review now names the address and what publishing it means, and so do `ankra services reviews get` and `confirm`. `ankra services get <name>` shows the address and which Secret holds the first login; `-o json` carries both as `web_access`.

## v0.132.0 - 2027-01-01

### Added

- **`ankra pipeline outcomes --repository` names the stage that decides how long a repository's runs take.** A `Holdup:` line, read over the last 7 days whatever `--window` says, says which stage held up most of the runs it ran in, how much sooner they would end without it, and the change to make where you can make one: raise its CPU in `.ankra/pipeline.yaml`, give it more memory, or split a `run` stage with a matrix. A wait for capacity, or a build on Ankra's builders, is named with no change asked of you. It is left out when there are too few runs or no stage clearly decides. `-o json` carries it as `holdup`.

### Fixed

- **`ankra cluster roll-to` shows why a restore was refused.** The reason and the suggested next step now appear together, even when the response includes a long list of resource IDs.
- **The `ankra-ship` skill knows `event.changed_files_complete`.** An expression in a pipeline file can ask whether the list of changed files is the whole change, and the skill says what to write when it is not.
- **`ankra pipeline train add --help` no longer names `stale_against_main`.** The merge train no longer starts a second run of a pull request before its car, so no pull request leaves it for that reason any more.

## v0.131.0 - 2026-12-31

### Added

- **`ankra registry storage buy` works for an organisation on prepaid credit.** The monthly price of the extra storage is taken from the credit hour by hour, and the confirmation says so. If the credit runs out and not enough is added within 48 hours to bring it above zero, the extra storage is paused: image pushes above the included limit are refused and no images are deleted. A hold on the credit pauses it the same way, and adding credit does not lift the hold. `ankra registry storage` says when storage is about to be paused, why it is paused and what brings it back, and `ankra registry storage buy --blocks 0` gives it up. `-o json` carries `paid_from`, `paused_blocks`, `unpaid_reason` and `pauses_at`.
- **`ankra application retry --database own` sets an application up with a database you already have.** The setup then creates none. Save the connection your code reads, such as `DATABASE_URL`, as a secret of the application. `--database ankra` goes back to one Ankra creates. Neither moves your data. `own` is refused when the next deploy would delete a database that runs now, and a database file already on your default branch stays until you delete it.

## v0.130.0 - 2026-12-31

### Added

- **See how many images a registry cleanup removed and kept.** `ankra registry storage retention run --wait` follows the cleanup to its end and prints both numbers. `ankra registry storage retention status` shows the latest cleanup of each registry project, the daily one included. When a cleanup removed nothing it says how many images the policy keeps, and a cleanup that could not be read is shown as not known, never as nothing removed.

### Fixed

- **`ankra registry storage retention` no longer says that space comes back at a weekly garbage collection.** Deleted images stop counting against your storage limit when the cleanup finishes.
- **Rebasing a Stack profile checks for a concurrent save.** Use `ankra stack-profiles drafts rebase <draft-id> --expected-version 4` to rebase the draft revision you reviewed. Without the option, the command reads the current draft first and stops if the read fails. Platforms that support version checks reject a rebase if another editor saved a newer revision.
- **See what each manifest declares in `ankra cluster stacks get <name>` and `ankra cluster stacks list <name>`.** Both commands now show the kind and declared namespace when available, including for stacks that exist only as drafts. A dash means the CLI could not determine the value. JSON and YAML omit empty manifest bodies, and looking up these details adds no bodies to the output.

## v0.129.0 - 2026-12-31

### Added

- **`ankra cluster agent ci set --step-scratch storage-class` keeps pipeline scratch off your CI nodes' disks.** An image build's layers, a scanner's database, a service's data and the temporary files of Ankra's own helpers go to a volume of the cluster's CI storage class, one per step pod, deleted with the pod. Use it when your CI nodes have small disks. `node`, the default, keeps them where they are today. The storage class must create network volumes and delete them with their claim; one that cannot is refused. `ankra cluster agent ci get` prints the setting, whether the cluster's agent supports it, and why steps would not run when the class cannot hold it.
- **Move an application when you rename or transfer its GitHub repository.** `ankra application repository move <application> <owner/name>` points the application at the new name, so pushes and pull requests reach it again. It keeps its id, deployments, history and image paths, and the move only goes through when GitHub confirms that the repository has that name now; a refusal changes nothing and exits 8. After a transfer, the Ankra GitHub App has to be installed on the new owner too. The other applications you can see in the same repository are listed, because each needs its own move.

## v0.128.0 - 2026-12-30

### Added

- **See which stacks need attention.** `ankra cluster stacks list` shows when the last deploy started, how it ended and how many parts need attention. Use `ankra cluster stacks get <name>` or `ankra cluster stacks list <name>` to check each part's job and health. An open draft shows its own wave and can hide deployed state. Missing reports are marked as such, and a superseded failure no longer counts against a part. In JSON and YAML, an application's missing or null health now stays absent or null.

### Fixed

- **`ankra application demo config set` leaves preview access alone unless you give `--access`.** It used to send the access it had just read back to the platform, which counted as your choice of who can open the previews. Saved access does not change.
- **`ankra application demo config set --env` keeps an entry secret when you give it a new value.** It used to save the entry as an ordinary one. Remove the entry first if you want it to be ordinary.
- **`ankra stack-profiles rollout --dry-run` reports what the platform would do.** It compared member names, so it said that a stack launched beside another one of the same profile would lose every member the launch had renamed, and that a managed service would lose its backup policy. Neither happens. The dry run now asks the platform, with the `--set` and `--confirm-removal` values you give it, and marks each removal that needs a confirmation (`removes_unconfirmed` in `-o json`). It needs the same permission as the rollout. A stack it could not be told for has the status `unknown`, and the command then exits with an error. The question before a rollout to several stacks counts the same answer. `--via-apply` still compares names, because that is what it does when it writes.
- **`ankra services get` no longer points at a login a NATS server refuses.** On NATS package 1.4.0 the server stops accepting the shared user once nothing uses it any more. The output now says so instead of naming the shared Secret and the command to read it.
- **`ankra services reconfigure --help` no longer reads as if only PostgreSQL and Valkey could be resized.** It named the size settings of those two alone, although NATS, OpenSearch, VictoriaLogs and VictoriaMetrics services resize too. It now points to `ankra services get`, which lists the settings your service has, and its Valkey example asks for two replicas, the most the platform accepts.
- **`ankra pipeline schedules list` names the `on.schedule` entries of your pipeline file that have no schedule.** An entry decides which stages a scheduled run has, and starts nothing until you create a schedule with the same cron. The list only showed the schedules that exist, so an entry without one looked fine and never ran. It now names each of them with the command that starts it, or says why that command would not, and says for every schedule whether it runs and why not. `-o json` has the same in `not_running`, `runs` and `runs_reason`. The `ankra-cicd` and `ankra-ship` skills say it too.
- **Looking up a missing stack exits 3 even on an empty cluster.** `ankra cluster stacks list <name>` now reports a missing stack consistently. A plain `stacks list` still succeeds and returns `[]` in JSON.

## v0.127.0 - 2026-12-30

### Added

- **`ankra alerts ingest-credentials rotate` replaces the token of a credential your Alertmanager or log monitor delivers with.** The webhook URL, the alerts and their settings stay. The old token is accepted for 24 hours more, or for what `--overlap-hours` says, so no alert is lost while you change it. `--token-file` writes the new token to a private file instead of printing it.

## v0.126.0 - 2026-12-30

### Added

- **Set up a managed service before you have an application.** In customer mode, leave out `--consumer` when you run `ankra services setup`. You can connect an application later with `ankra services connect`. Existing mode still requires a consumer.

- **`ankra box` manages Linux development boxes in projects where Boxes is enabled.** Create a box from a template or snapshot, publish a port for your organisation or everyone, and pause or resume the box. You can also change the idle timer, resize, fork, restore snapshots and inspect history and usage. Deleting a box asks first and states how many snapshots will be deleted with it.
- **`ankra services connect` takes the two choices of a managed NATS service.** On package 1.4.0 or later, `--account own` gives the application an account no other application reaches, and `--manages-streams=false` lets it create and use streams but not update, delete or purge one, or delete a consumer. Connecting an application again changes the choices you name and keeps the others.

### Fixed

- **`ankra cluster agent ci set --in-place-cpu-resize` describes what a full node does to a step.** With the setting on, a step whose node has no room for its full CPU request keeps running and gets it once other pods there have ended. The help used to say that such a step ends as an infrastructure failure.
- **The `ankra-cicd` skill no longer says that a playground cannot run pipelines, and its example fits on one.** Playgrounds have run pipelines for a while. The example asked for 2 CPU and 4Gi beside a database, more than a small node has free, so a pipeline copied from it never started its test step. The example is now 500m and 1536Mi, and a new **Size** note says how a step and its services add up and how to read what your nodes have.

- **You can take time to confirm a Box change.** Deleting a box or snapshot, restoring files and removing a published port each get a fresh request timeout after you confirm. If the snapshot count changes while you decide, the CLI stops before deleting the box.
- **`ankra services connect` and `ankra services get` say when an application's own login is still being created, on every engine.** An application connected to a managed NATS service gets a user of its own, and until it was ready the output said nothing about it. It now says so and what it waits for, as it did for a PostgreSQL role.

## v0.125.1 - 2026-12-28

### Fixed

- **Deprovisioning an Ankra Cloud cluster says that the snapshots of its volumes are deleted too.** The warning, the prompt and the refusal without `--accept-volume-data-loss` now name them. A cluster whose retention policy is `retain`, the default, keeps its volumes and their snapshots.
- **The `ankra-cicd` skill says where a pipeline step can write.** A step's `/tmp` holds 256 MiB, and Yarn 2 and later unpack every package there, so an install failed with `ENOSPC: no space left on device`. The skill now has the line that prevents it, and its Node.js and Rust examples keep their caches in the workspace and no longer run `corepack enable`, which fails in a step.
- **`ankra cluster manifests delete` now warns that Kubernetes objects stay in place.** Disconnecting a manifest can leave a public endpoint reachable or a load balancer incurring charges. The help, dry run, confirmation and result explain how to remove the objects separately or request removal through the stack before disconnecting.

## v0.125.0 - 2026-12-27

### Added

- **`ankra application env-values` manages the plain environment values an application's workloads read.** `list` shows them, shared or for one environment, `set` stores one from `--value` or stdin, `delete` removes a shared value or turns a key off in one environment, and `inherit` makes an environment use the shared value again. A value that looks like a secret is refused unless you pass `--confirm-plain`. A change reaches what is running when you apply it with `ankra application env-secrets apply`.
- **`ankra application metrics-tabs` and `ankra cluster metrics tabs` arrange the tabs of a Metrics page.** `get` shows them, `set` and `reset` change the order for everyone, `set-own` adds dashboards only you see, and `set-last` chooses the tab your page opens on.
- **See a cluster at a glance, and what connects to what in it.** `ankra cluster overview` prints a cluster's health, agent, GitOps connection, nodes, pods, add-ons and latest operation, and what stopped its setup when something did. `ankra cluster architecture` lists who owns each namespace, the parts in it and the connections between them that a Kubernetes object declares or Ankra has on record; `--application` expands one application's namespaces.
- **Test, connect and remove the metrics and log sources of a cluster.** `ankra cluster metrics source` gains `test`, `remove` and `delete-credential`. The new `ankra cluster log-source` has the same three, plus `show`, `detected` for the log store Ankra found on the cluster and `connect-detected` to use it. A password or token to test with is read from stdin or a hidden prompt and is not stored. `ankra cluster log-viewer show`, `set` and `remove` manage the link to the log viewer your team already uses.
- **Check a GitHub credential before you replace or delete it.** `ankra credentials github usages` lists the clusters and applications that depend on a credential, `activity` the GitHub App events Ankra received for it, `verify` checks that the installation still answers, `sync` lists its repositories again, and `replacement-plan` shows which clusters could move to another credential. `delete` asks first, and `--replacement` moves the clusters' GitOps connections before it deletes.
- **`ankra application log-pattern-marks` marks a log pattern of one environment resolved or ignored**, lists the marks and takes them off again.
- **`ankra application alerts` takes alerts on log lines, and shows what is firing.** `create` and `update` take `--metric log_lines` with the search in `--log-words`, `--log-level`, `--log-exclude`, `--log-exclude-level` and `--log-source`; `preview` says how often such an alert would have fired in the last 7 days; `firing` lists the alerts about the application that are firing now.
- **`ankra application decisions` shows and answers what an application's setup waits for you to decide**, such as a risk to accept or a value only you know. A value is read from a masked prompt or `--value-stdin` and is never printed.
- **`ankra org ai-review reviews` shows the AI code reviews of your pull requests.** `list` narrows them by repository, verdict and period, `get` shows a review's findings and what came of each one, and `summary` counts how many findings were addressed.
- **`ankra ai rules history` lists every change to the organisation's AI rules**, newest first: what changed, from what to what, and why. Who made it is shown to members with the `ai.manage` permission.
- **`ankra security finding remediation-plan` shows what clears a finding, image by image**: the add-on upgrade, the rebuild of your application or the newer image, where the image runs, and the stack or file that names it today.
- **`ankra helm addon-catalog certifications` shows which add-ons Ankra has certified** and what each one still lacks or has not been checked for yet.
- **`ankra cluster applications list` lists the applications deployed on a cluster**, with the namespace and environment of each.
- **`ankra cluster label list|set|rm` shows and changes a cluster's labels.** `ankra cluster label set tier=gold team=payments` adds labels or changes their values and leaves the others alone; `rm` takes keys. Dynamic cluster groups select clusters by label, so a change can move the cluster into or out of a group. Needs `clusters.write` for the whole organisation.
- **`ankra cluster archive` and `ankra cluster unarchive` take a cluster out of the default cluster lists and bring it back.** Nothing running on the cluster changes, but until you unarchive it its scheduled backups and the notices about missed backups stop, old restore points are not cleaned up, alerts on the state of the cluster stop, and service storage no longer grows by itself. `archive` says so and asks first, naming the cluster and its organisation; `--yes` skips the question. A cluster that is being created or deprovisioned is refused.
- **`ankra cluster argocd preflight` shows what keeps a cluster on ArgoCD, and `ankra cluster argocd decommission` moves its add-ons to Ankra's deployment engine.** `decommission` scans the cluster for ArgoCD applications Ankra did not create, waits for the scan and prints the preflight. A blocker, or a warning you have not accepted with `--allow-warnings`, exits 8 with nothing changed; otherwise it asks before it starts, and `--yes` skips the question. There is no command that moves the add-ons back, and ArgoCD itself stays installed. `scan` runs the scan alone and `set-default-engine` chooses the engine new add-ons deploy with. The preflight needs a personal token without scopes that is not limited to a project.
- **`ankra cluster ai-insights list` lists a cluster's AI insights, and `ankra cluster ai-insights set` turns them on or off or pauses them.** Filter the list with `--status`, `--severity`, `--namespace` and `--search`. `set` takes `--enabled`, `--pause-for 4h` or `--pause-until` (90 days at most) and `--resume`; `--settle-open` also dismisses the open insights, and asks first.
- **`ankra cluster context-repos list|add|update|remove` chooses the repositories Ankra AI reads for a cluster.** `add acme/payments --note "the checkout service"` lets it read a GitHub repository next to the cluster's own GitOps repository. `list` needs a personal token without scopes that is not limited to a project.
- **`ankra alerts rules test <alert-id> --last` reads the last test of an alert that Ankra has on record**, without sending anything: when it was sent, who sent it and what each place answered. It says so when no test is on record, and says so differently when the platform does not keep alert tests yet. `-o json` prints the platform's answer. Needs `alerts.read`.
- **`ankra alerts rules test <alert-id>` sends a test of one alert to every place the alert sends to, and says what each place answered.** These are real messages, so it asks first; `--yes` skips the question in a script. Each place gets a line: accepted or not with the HTTP status, no answer with the reason, or not sent because it is switched off. "Accepted" means the place took the message, not that a person saw it. The command exits non-zero when a place did not accept the test or the alert has nowhere to send to, and `-o json` prints the platform's answer. The test is requested once; when the platform's answer does not come, the command says the test may or may not have been sent. Needs `alerts.manage`.
- **`ankra alerts stop-setting` chooses what happens to an alert's ticket once the alert stops firing.** `set --on-stop close --quiet-minutes 30` closes it after a quiet period, `set --on-stop keep-open` leaves it for a person, for the whole organisation, one `--environment` or one `--cluster`. `get` shows what applies and where it comes from, and `unset` takes an environment's or a cluster's own setting away.
- **`ankra services alerts` lists, creates, changes and deletes the alerts of one managed service**: when it stops answering, a copy is not ready, a disk fills up or a backup fails. Where alerts on managed services are not open to your organisation yet, the commands say so.
- **`ankra application import github <repository-or-account-url>` imports applications from public GitHub repositories your GitHub connection does not own.** Give it one repository (`https://github.com/acme/api`, `acme/api`) or an account (`https://github.com/acme`). It previews the source first, one row per repository with its state, whether it is recommended (it carries a container recipe or an application entry point) and the next step: the fork link when the connected account has no fork yet, the GitHub App settings link when the app was not given the repository, or the application once it is registered. With no selection it imports the repository named, or the account's recommended repositories, after asking; `--yes` skips the question, and without a terminal it only previews. `--repository <name>[=<application-name>]` (repeatable) and `--all-recommended` select explicitly. `--wait-for-forks` asks again every 10 seconds until every selected repository is imported or `--timeout` (30 minutes by default) passes. `--credential` picks the GitHub credential when the organisation has more than one. `-o json` and `-o yaml` print the platform's answer. It exits 9 while a repository waits on a fork or a grant, 5 when `--wait-for-forks` timed out, 1 when a repository could not be imported, and 3, saying so, when the `github_import` feature flag is off for the organisation.
- **`ankra pages domains primary` chooses the custom domain a site's visitors land at.** `ankra pages domains primary <site> <hostname>` sends the visitors of the site's other addresses to the same path at that hostname while it serves the site; without a hostname it shows the choice, and `--clear` takes it away. A hostname that does not serve the site yet is refused with exit 9. Custom domains are not open on Ankra yet, and choosing one is refused until they are.
- **`ankra pipeline get` says when a step was handed back because its pod stalled.** When a step's pod waits for a node, or sits on a node without starting, for a few minutes, the agent hands the step back and Ankra queues it again without spending a retry, avoiding the node it stalled on. Each hand-back is a line under "Queueing", such as `go-lint: handed back after 3m: no node had 10Gi memory free; re-queued (hand-back 1)`, and `-o json` carries the step's `hand_backs`. Needs a platform and an agent that hand steps back; older ones print what they always did.
- **`ankra pipeline validate` explains `changes: auto`.** Under the new pipeline setting `changes: auto`, a run stage with no path filter of its own runs only for the changes that reach what its script reads, inferred by the run's checkout. With `--changed-file`, inside a checkout, validate runs the same inference locally and shows why each stage runs or is skipped, on the step line and in the table (`skip: no change under frontend/console/, Makefile (auto)`), and lists the stages auto does not infer with the reason (a build, a stage a gate requires). `-o json` carries `auto_changes` and `local_reasons`. Needs a platform that knows `changes:`; an older one plans every stage as before.
- **`ankra pages domains list` and `verify` say where a hostname stands.** A hostname waits for DNS, points elsewhere, is used by another site, is getting a certificate, has none yet or is serving, with why and when Ankra looks again by itself. `verify` shows what it found where each record belongs, and exits 9 until the hostname serves the site, also with `-o json`.
- **Upgrade Kubernetes over several minor versions with one plan.** `ankra cluster upgrade plan create <cluster> <version>` shows the steps, one per minor, and asks before it starts. `--at` starts it at a time, `--in-window` keeps every step inside the cluster's upgrade window and `--pause-between-steps` stops after each one. `preview`, `list`, `get`, `pause`, `resume` and `cancel` complete the group; `resume` asks first when the plan paused on a step that failed or was rolled back. `ankra cluster upgrade policy get` and `set` show and change that window, and turn automatic patch upgrades on or off. Turning them on asks first, because Ankra then drains nodes in the window without asking; `--yes` skips the question.
- **See what restoring a cluster's state would lose before anyone restores it.** `ankra cluster state-snapshots restore-plan <snapshot_id>` says from when on changes are lost, the expected downtime and the volumes that would lose their claim. `ankra cluster state-snapshots restore-status <restore_id>` shows how a restore went. A restore of a running cluster cannot be started with an API token, so the CLI has no command for it.
- **Tighten the SSH settings of a bastion.** `ankra cluster <provider> bastion harden` on Hetzner, UpCloud, DigitalOcean, Ankra Cloud and AWS applies the whole set or only the actions you name with `--action`, and `--action revert_hardening` takes it back. It asks first, because turning password login off locks out anyone without a working key.
- **Turn what runs in a namespace into stack profiles.** `ankra cluster stacks map` shows what belongs together in the namespaces you name and why. `ankra cluster stacks create-profiles` writes a stack profile draft for each Stack of the plan, with every secret value left out and asked for at launch. `--parameter`, there and on `ankra cluster stacks plan`, turns a value such as a hostname into an input.
- **`ankra cluster agent ci nodes` shows which CI nodes the platform kept pipeline runs off, and `ankra cluster agent ci node undegrade <node>` lifts the mark.** A CI node carrying the `ankra.io/ci-degraded` label has new runs kept off it while the runs already there finish. The platform sets it when a node's host withholds its CPU or the node lost workspace layers, and lifts its own mark only once the node reads recovered, which an idle node on a busy host may never show; a mark an operator set it never lifts. `nodes` lists the cluster's CI pool with each node's reason, who set the mark (`platform` or `operator`), when, the evidence the platform read, and any hold-off still running; `-o json` and `-o yaml` print the platform's answer. `undegrade` lifts one node's mark, whoever set it, and leaves a hold-off, `--hold-off` long (2h by default, whole minutes, 24h at most, 0 for none), before which the platform does not mark the node again; after it the platform watches the node as before. It needs an organisation administrator who may operate pipelines, and the platform records who lifted which mark in the audit log. A node that is not marked, or whose mark changed while the command ran, exits with code 8 and nothing changes; a node outside the CI pool exits with code 2. Needs the platform's CI node routes; an older platform answers not found.
- **`ankra org cluster-groups` manages the groups of clusters that roles are assigned to.** `create` makes a static group, or with `--selector environment=production` a dynamic one that holds every cluster with those labels. `list` and `clusters` show them, `set-clusters` replaces the clusters of a static group, `set-selector` changes what a group selects, and `delete` removes a group with the roles assigned to it. The three that change what members can reach ask first; `--yes` skips the question. Needs `members.manage`; `clusters` needs a personal token without scopes that is not limited to a project.
- **`ankra cluster access revoke-all` ends everyone's kubectl access to a cluster at once.** It ends every token already handed out and deletes every grant made by hand, yours included, after a question that names the cluster and its organisation (`--yes` skips it, declining exits 4). A cluster of another organisation than the one the command is scoped to is refused, with the `--org` to pass. Grants that come from an organisation role are kept, and the command says how many and why. Needs an organisation admin.
- **`ankra cluster held-updates list` shows the platform add-on updates that wait on a cluster**, with the id and fingerprint that `ankra cluster held-updates take` asks for, and for each add-on the version that runs, the version Ankra has and why it waits. Notifications you dismissed or muted are left out. The help of both commands now says which updates a take applies and which stay as they are.
- **Creating a self-managed cluster says how long setup usually takes.** `ankra cluster <provider> create` prints one line first, such as `Setup time: usually about 9 minutes, up to 15 minutes when it is slow.`, from your organisation's own clusters of the same shape, or that there is no history yet. The line goes to stderr. The create waits at most two seconds for it, and goes ahead without it.

### Changed

- **`ankra pipeline definitions approve` says which run the approval started again.** Approving starts the newest run that waited for it on each branch and open pull request, and the command now prints which, or that one did not start; `-o json` carries them in `reran_runs`. The bundled skills no longer tell an assistant to push or run the pipeline by hand after an approval, and describe the message a run gives while it waits for one.
- **The CLI no longer runs a plugin that every user of the machine can replace.** When an `ankra-<command>` executable, or the directory it is found in or links to, is writable by everyone, `ankra <command>` names the path and the `chmod` that fixes it and exits 1, and `ankra plugins` warns about it. Windows is not checked.
- **`~/.ankra` is created readable by you alone.** Some commands created it, and the selected organisation in `organisation.json`, readable by other users of the machine when they ran first. Tokens were already in files only you can read. `organisation.json` is tightened the next time you select an organisation; a directory that already exists keeps its mode, and `chmod 700 ~/.ankra` tightens it.

### Fixed

- **`ankra application alerts update` changes an alert on log lines without breaking it.** It used to send the alert back as a metric alert without its search.

## v0.124.1 - 2026-12-25

### Fixed

- **`ankra onboard` keeps `--no-agent-setup` and `--no-playground` in every rerun it names.** The sign-in link's `next_command`, the expired link and the organisation step dropped them, so a coding agent that left out the assistant setup was told to run a command that offered the skills and the MCP server after all.
- **The bundled skills ask before more things that leave your machine or become public.** Assistants now ask before sending a worktree to an Ankra Workspace for the first time, turning on hosted logs, publishing a canvas, making a registry project public or editing your shell profile.

## v0.124.0 - 2026-12-25

### Added

- **`ankra pages headers` shows and sets what browsers and search engines are told of a site.** `--search-engines block` asks search engines not to list the site, and `--frames allow` lets other sites show it in a frame. Without a flag it shows both settings, everything else that keeps the site out of search results, and the headers the live version's `_headers` file sets itself. It asks before it lets search engines or other sites in; `--yes` skips the question.

- **`ankra pages links` shows a site's broken links and the other hosts its pages load files from.** It lists the paths of your site that lead nowhere, with a page that names each one, and the hosts outside it that serve scripts, styles, fonts, images, media, frames or other files to your visitors. Ankra reads the pages and stylesheets of a version in the background, usually within a few minutes of an alias serving it. When nothing is known about a version's links, or some pages could not be read, the command says so. `--alias` and `--deployment` look at another version. It only informs: nothing is held back and no site is changed.

### Fixed

- **`ankra pages list`, `get` and `usage` say when served bytes are left out on purpose.** The platform tells nobody what a site limited to named people served, since the figure would say when one of them opened it. Such a site read "not measured"; it now reads "not shown". `usage` says that its total leaves those bytes out, also after the site is opened to others, and how many sites are limited now.
- **`ankra pages networks` and `ankra pages access` refuse a site name that cannot exist before they call the platform.** An empty name, or one such as `..`, was sent to the platform as part of the address, where it names no site.
- **The help of every `ankra pages` command uses a site name you can have.** The examples named a site `docs`, which Ankra Pages keeps for itself, so a copied example answered that there is no such site.

## v0.123.0 - 2026-12-25

### Added

- **`ankra cluster stacks take-over` makes running Helm releases add-ons Ankra manages, as they run.** It takes the flags of `ankra cluster stacks plan`, lists each release with the revision, chart and version it runs, and asks first. Nothing on the cluster changes: no upgrade runs and nothing restarts. The next change to the add-on is Ankra's first upgrade of it. Secret values among a release's values go to the organisation's secrets, not to Git. `--yes` skips the question and needs `--plan-digest`, the plan you reviewed: when something has changed since, nothing is taken over and it exits 8. It needs `kubernetes.read` and `stacks.write` on the cluster, and for a release that holds secret values `kubernetes.secrets_reveal` and `variables.write`.

### Fixed

- **The `ankra-cicd` skill names the right account to ask for a fix on a pull request.** It said to mention `@ankra`, which is somebody else's GitHub account and gets no answer. Mention `@ankraai`.
- **`ankra pipeline import` can connect projects in GitLab subgroups.** With one matching credential it connects the project automatically. Otherwise the suggested connect command keeps the full group path in `--owner`.

## v0.122.0 - 2026-12-24

### Changed

- **The bundled skills leave installing and updating to you.** They told an assistant to install the CLI, run `ankra upgrade` and add the Ankra skills to every assistant on the machine without asking first. Now an assistant that finds the CLI missing or too old says so and links the [install page](https://docs.ankra.ai/integrations/ankra-cli#installation), runs `ankra onboard` with `--no-agent-setup`, and asks before `ankra mcp connect` adds the Ankra MCP server or a migration module is installed. The commands themselves are unchanged. Run `ankra skills install` to refresh the skills you have.

## v0.121.0 - 2026-12-24

### Added

- **`ankra pipeline train enable --front-car-priority on|off` serves the car that can merge next ahead of the cars behind it.** Only the front car of a merge train can merge, and on a full CI pool it was held to the same step cap as every car testing behind it. On, the cars' steps are dispatched in train order and the front car may run more steps at once: the least of 16, a quarter of the CI pool's slots and the steps it has running or ready, never fewer than the cap every car has. A car keeps the steps it ran when it becomes the front car, and while main is red under `--red-main-mode` the car carrying main's fix is the front car. Off by default. `ankra pipeline train list` says which car is front, its step cap and why, and `-o json` carries `front_car`. Needs a platform with front car priority; an older one does not store the flag, and the command says so.
- **`ankra cluster stacks plan` shows the Stacks that what runs in chosen namespaces would become.** For each namespace you name it reads the objects and Helm releases on the cluster and prints the add-on each release would be, with its chart, version and registry, the manifest each other object would be, and where the secret values are, never the values. Questions the plan cannot decide alone come with the flag that answers each: `--chart-source shop/cache=bitnami`, `--carry`, `--leave-out` and `--leave-out-type`. It writes nothing, and `-o json` prints the platform's whole answer.
- **`ankra cluster agent ci set --warm-pods <0-128>` and `--automatic-sizing off|shadow|on`.** With warm pods above 0, the cluster's agent keeps up to that many step pods running ahead of time, and a step that matches one claims it instead of creating, placing and pulling the image for a pod of its own; the idle pods hold their requests on the CI nodes, it needs an agent that advertises warm pods, and 0 (the default) turns them off and has the agent delete the ones it kept. Automatic sizing sizes each step from what its stage measurably used: `shadow` records that size on each step without changing its pod, so you can check it first, and `on` lowers each step's CPU request to it, never below a minimum or above what the step declares, and raises its memory after the stage was killed for memory; Ankra does this when it dispatches a step, so it needs nothing from the agent. Both apply to the next step dispatched with no agent restart, and `ankra cluster agent ci get` now shows them (`-o json` carries `ci_warm_pods`, `supports_warm_pods` and `ci_automatic_sizing`). A warm pod count outside 0 to 128 or any other sizing mode exits 2 before anything is sent; a platform that predates a setting is reported as not storing it, with a non-zero exit.
- **`ankra cluster helm upgrade-preview <release>` shows what an upgrade of a running Helm release would change, before you make it.** The upgrade is tried on the cluster as a dry run with the chart version you name, or the one the release runs now. The command lists the objects and fields that would change, which changes replace pods, what someone set on the cluster that the upgrade would undo, the hooks it runs, and the objects the cluster would refuse (exit 8). Values that may be secret read "value not shown", and an object that could not be tried is listed as not known. It needs `kubernetes.write` on the cluster and an agent of version 2.1.1447 or later.
- **`ankra pages networks` shows and sets the networks one site opens from.** `ankra pages networks <site> <network>...` holds a site to an office network or a VPN while your other sites stay as they are: everyone outside the list is refused at every address of the site, before any sign-in or password. It replaces the whole list, shows the list before and after and asks first, and changes nothing when somebody else changed the list while it asked; `--clear` takes it away, and `--yes` skips the question. The networks in your organisation's Pages rules apply too, so a list that shares no address with them is refused (exit 2). `ankra pages rules` and `rules set networks` name the sites a rule leaves open to nobody because of it, and `ankra pages read` on a site held to networks prints why it is refused and exits 7.
- **`ankra pages traffic` shows the visits of your Pages sites.** Without a site it lists every site's visits; with one it shows the visits, page views, most read pages, where visitors came from, their devices and the pages they asked for that the site does not have. Visits are counted without a cookie. `--days` sets how far back it goes, up to 395 days for a site, and `--csv` writes the page views by page and day. A figure that is not known or not shown prints as `-`, never as zero. Organisations whose visits are not counted yet are told so.

### Fixed

- **`os-patches` help describes the update hold as it now works.** Ankra holds the network-restarting packages on every host it builds, advisory clusters included; the help said the hold only applied to automatic clusters.

## v0.120.0 - 2026-12-24

### Added

- **`ankra backup vaults contents` reports storage no object list shows.** A bucket also keeps old object versions, when versioning is on, and the parts of uploads that never finished, and both count against its storage quota. The command warns when it finds either, and `-o json` and `-o yaml` carry the figures under `hidden_usage`. A platform that does not report it yet leaves the field out.

### Fixed

- **`ankra pages share` and `unshare` take the id `ankra org members -o json` lists as the member's own.** A member whose address many others' addresses hold, or whose address another account holds in a different case, could only be named by their sign-in user id; their member id now names exactly them.
- **Scanner summaries now include clusters with unknown scan freshness.** When the platform reports this count, `ankra security overview` and the coverage warning in `ankra security workloads` show it separately from stale and unscanned clusters. JSON and YAML preserve `unknown_clusters`, including an explicit zero. The overview describes what the scanner reported without declaring the entire fleet clear.

## v0.119.0 - 2026-12-22

### Changed

- **`ankra pages rules set` names the members a change stops from putting a held version live, and `ankra pages release` says when the `unhold_by` rule refuses you.** Releasing needs `security.manage`; once your organisation has saved any Pages rule, `unhold_by` decides too: `admins`, the default, lets only owners and admins release, `publishers` everyone whose role manages security, and `nobody` no one, owners included. The dry run and the question before a change count and name who could no longer release, and saving the first rule of any key lists them too, because it puts the default in force. A release the rule refuses prints the platform's sentence on who may and exits 7.

## v0.118.0 - 2026-12-22

### Added

- **`ankra needs-you` (or `ankra needs`) lists everything that waits on you, the list the portal's Needs you page shows.** Until now that list could only be read in a browser: `ankra chat actions list` answered only the changes Ankra AI holds for a decision. The command prints the page's count, then the rows under `Act today`, `Act this week` and `When you can`, each with its area, its cluster, since when it has waited and the address of the page to act on it. Rows only someone else can act on are listed apart, and rows you ignored are left out and counted. When the platform could not read a part of the list, the count says "At least" and the parts are named with the reason and their page: today Security, Cost, Cost automation, Managed services and Provider limits are not listed outside the portal yet. `--area` and `--band` (`today`, `week` or `later`) shorten the list, and `-o json` prints the platform's whole answer. It changes nothing. A platform without the read answers not found (exit 3).

## v0.117.0 - 2026-12-21

### Added

- **`ankra pages share`, `unshare` and `sharing` open a site to the people you choose, and are listed in help now that Pages sharing is open to every organisation.** `ankra pages share <site> <subject>...` shares a site with members (by address), everyone holding an organisation role (`role:<name>`) and everyone who can reach a project (`project:<name>`), up to 50 at once, all or none; `--until` gives the shares an end. `ankra pages unshare <site> <subject>` stops one and asks first. `ankra pages sharing <site>` shows who can open the site, whether it is open outside the organisation and since when, every share with its end, and the site's History.
- **`ankra pages share` and `unshare` take single sign-on groups, guests outside your organisation and whole email domains.** Name a group as `group:<name>`, a guest as `guest:<address>` and a domain as `@<domain>`. A plain address is always a member: someone outside the organisation is shared with only when named `guest:`, and an address a member holds is shared with as that member, which the command says. A guest or a domain needs `--until`, at most 90 days away (30 under the stricter rule), and the share asks first because it opens the site outside the organisation; `--yes` skips the question, and with no terminal it exits 2 unless `--yes` is given. The command says which share emails went and which did not, and each refusal by the organisation's Pages rules says what to do next: exit 7 for a rule about who may add guests or from where, 8 for a site with a password, which takes no guests, and 2 for a missing or too late end or a domain anyone can get an address at; several subjects refused for one reason exit as one does, and for different reasons 2. `ankra pages unshare <site> <address>` removes every grant that names the person, their member grant and their guest grant, and lists what may still let them in: a domain grant, a group, role or project they may hold, or the site's audience. Where Ankra does not show you guests' addresses, it says it cannot tell whether a guest grant is theirs, names the grants, removes nothing and exits 8. `ankra pages sharing` lists groups, guests and domains.
- **`ankra pages access <site> named` opens a site only to the people it is shared with.** `named` is now in the command's help, and in the list of modes it prints when it refuses one. Setting it on a site that is shared with nobody asks first, because nobody can then open it.
- **`ankra pages rules` shows the organisation's Pages rules, and `rules set` and `rules undo` change them.** The rules say who may open a site to everyone or with a password, who may add guests, from which domains and for how long, who may release a held version, which networks sites open from, and who can open a new site. `set` shows what a change would break and asks first, `--dry-run` changes nothing, and `undo` puts the latest change of a rule back. Changing a rule needs an owner or admin.

### Fixed

- **`ankra pages share` and `sharing` say what a share does on a site with a password.** They said it changed nothing until the site was set to `named`. The members, roles and projects a password site is shared with open it at once, signed in to Ankra, without the password, and so do members a guest or domain grant covers; people outside the organisation need the password.

## v0.116.0 - 2026-12-21

### Added

- **`ankra cluster inventory <cluster> --namespace <namespace>` shows every object in up to 20 namespaces and how each would become part of a Stack.** It is listed in help now that Namespaces to a Stack is open to every organisation. Each object gets one verdict, `managed`, `other_owner`, `data`, `part_of_release`, `generated`, `secret`, `shared` or `loose`, with the evidence for it. The counts per verdict come first, then the objects grouped by verdict, the namespaces' Helm releases, and under `Not read` every type that could not be read, with the reason: none of its objects is listed, so its absence does not mean the namespace has none. Secrets are shown by key name only, from the platform's synced copy; their values are never read. The command reads every page into one answer (`--page-size` sets the page size, `-o json` prints the whole answer) and changes nothing on the cluster. Name the namespaces with `--namespace`, repeated or comma-separated; none, or more than 20, exits 2. It needs `kubernetes.read` on the cluster, and a platform that does not offer Namespaces to a Stack to your organisation answers not found (exit 3).
- **`ankra pages release <site> <deployment>` puts a held version live, and `ankra pages erase <site> <deployment>` deletes one version for good.** Ankra Pages holds a deploy whose files carry what looks like a credential: it is stored and served nowhere until an organisation owner or admin releases it. `release` prints each finding (its kind, file and line) and asks before it publishes; `--no-publish` stores the version without going live, and when the alias has moved to a newer version since, the release is refused until `--replace` names the deployment it replaces. `erase` asks first too and cannot be undone; a version an alias still serves is refused with exit code 8. `--yes` answers the question for you; with no terminal to ask on, both exit 2 unless `--yes` is given.

### Changed

- **`ankra pages deploy` says when a deploy was held, and exits with code 9.** It printed the deploy as done although nothing was live. It now prints the reason and each finding's file and line on stderr, prints no address, and names the command that releases the version; `-o json` still prints the deployment, with the findings under `hold`.

## v0.115.0 - 2026-12-20

### Added

- **`ankra cluster get endpoints` lists the ready pod addresses behind each service, and takes `-n`, `-A`, `-l`, `--name` and `-o` like the other listings.** There was no `endpoints` listing, so `ankra cluster get endpoints -n sample` handed `-n` to the bare `get` and answered `unknown shorthand flag: 'n' in -n`. The ENDPOINTS column shows each ready address as `ip:port`, the first three in full and the rest counted, and `<none>` when nothing is ready. Any other kind with no listing of its own (`pvc`, `replicasets`) still fails, but the error now names `ankra cluster get resources <kind>`, which reads it and takes the same flags.

### Changed

- **`ankra cluster describe service <name> -n <namespace>` shows where the Service routes.** It printed only the namespace, API version, age and events. It now adds the type, cluster IP, external IP and selector, a Ports table with each port's `targetPort` and node port, and an Endpoints table with every address behind the Service, the port it is reached on, whether it is ready and the pod it belongs to, so a `targetPort` that no longer matches the pods, or a selector that matches nothing, is visible in one read. It says when the Service has no Endpoints object, no addresses or no ready address, and when the endpoints could not be read it gives the reason and still describes the Service. `-o json` and `-o yaml` carry the Endpoints object as `endpoints`, or `endpoints_error`.
- **`ankra cluster stacks history <stack>` shows each version's id and where it came from.** The table gains VERSION, the id the platform keeps the version under, and SOURCE, how the write arrived (such as `web`, `cli`, `api`, `mcp`, `chat` or `gitops_sync`) with its recorded reason: a GitOps sync shows the commit it applied (`gitops_sync commit 4f2a9c1e7b3d`). A version written before the platform recorded this shows `-`. CHANGE TYPE is unchanged and its help now says what it holds: `metadata` or `configuration` on an add-on's versions, and `-` on a manifest's, for which the platform sends none. `-o json` and `-o yaml` now carry each version's whole `provenance` record, with the full commit SHA.
- **`ankra cluster operations list` and `operations steps` print the whole text of an error the table cut short.** The ERROR column still shows the first 80 characters, and under the table each cut error is now printed in full beside the id of its execution or step, once for rows that failed the same way. `ankra cluster operations list <id>` adds a `Step errors:` section with every failed step's whole error; it showed only the execution's own, which is the first failing step's. The platform itself keeps only the first part of a very long error; when one was cut there, the output names `ankra cluster operations steps <id> --results`, which prints what each step recorded.
- **`ankra cluster upgrade <cluster> <version>` accepts `--yes`.** The command does not ask for confirmation, so `--yes` changes nothing, but a script or an agent that passes it by habit got `unknown flag: --yes` and upgraded nothing. It does not go past a blocking preflight check: that is still `--force`, for the PodDisruptionBudget block only.

### Fixed

- **`ankra security addon-fixes` no longer says Ankra upgrades add-ons on its own today.** At `ankra_runs_it` the clusters are in a trial: Ankra records what it would have done (`trial`) and changes nothing. The help, the level `get` prints, and the questions `set`, `cluster set`, `cluster clear` and `holds remove` ask now say what the level lets Ankra do once automatic upgrades start, and that today it changes nothing. `ankra cluster update --reason` and the refusal `ankra cluster apply` prints for an environment change say the same.

## v0.114.0 - 2026-12-20

### Added

- **`ankra security addon-fixes` reads and changes "Security fixes for add-ons": who upgrades an installed add-on to the release that clears its vulnerabilities.** `get` shows each column's level (`you_run_it`, `together` or `ankra_runs_it`; the production column also covers every cluster not confirmed as non-production) and the limits: the maintenance window, the severity floor, the rehearsal hours on a non-production cluster before production, and the daily cap per cluster. `set` sends only the flags you give (`--production-level`, `--non-production-level`, `--severity-floor`, `--rehearsal-hours`, `--max-upgrades-per-day`, `--window-days` with `--window-start-hour` and `--window-hours`, or `--clear-window`), and the platform changes only those, so a field someone else changed in the meantime keeps their value. `cluster get|set|clear --cluster <name|id>` shows and changes one cluster's level, which can only be stricter than its column. `holds list|add|remove` keeps a chart from being upgraded automatically across the organisation or on one cluster; `add` says when the chart was already held, and `remove` takes the hold id `holds list` shows. `trial` shows what the automatic lane would have done while it runs as a trial, which changes nothing (`--day`, `--days`, `--cluster`); it lists a wait only while the lane still holds it, and before the lane has judged the organisation once it says it cannot tell what waits. Anything that lets Ankra upgrade add-ons on its own asks first and needs `--reason`, one line kept in the audit log: raising a column to `ankra_runs_it` (an organisation owner or admin only), a `cluster set ankra_runs_it` that replaces a stricter override under a column at `ankra_runs_it`, and every `clear` and `holds remove`. `--yes` answers the question for you; with no terminal it exits 2 unless `--yes` is given, and declining exits 4. A missing `--reason`, and any value the platform would refuse (a severity floor other than `high`, rehearsal hours outside 24-720, a daily cap outside 1-10, a window start hour outside 0-23, a window length outside 1-12 hours, an unknown day, a reason of more than one line or 500 characters, a `--day` that is not YYYY-MM-DD), exits 2 before the change is sent. When the setting changed between the read and the change so that a reason is suddenly needed, the command says so and asks you to run it again. `-o json` prints the platform's answer as it is, every field included. Reading needs security.read and changing needs security.manage; a platform without the setting says it does not serve it yet.

## v0.113.0 - 2026-12-18

### Added

- **`ankra cluster managed api-firewall get|set` limits which networks reach an Ankra Cloud managed cluster's Kubernetes API, and `ankra cluster managed create` takes `--api-firewall` and `--api-allowed-network`.** With the API firewall on, the cluster's API endpoint accepts connections only from the networks you list, the cluster's own nodes and Ankra; the portal and the `ankra` CLI keep working, because they reach the cluster through its agent. `api-firewall set <cluster> --enabled=true --allowed-network 203.0.113.0/24` turns it on (`--allowed-network` is repeatable, takes several comma-separated, IPv4 or IPv6 addresses or CIDRs, up to 32, and private ranges are refused), and `--enabled=false` opens the endpoint to every address again. Each `set` replaces the whole list, and `--enabled=true` with no network lets through only the cluster's nodes and Ankra. Turning the firewall on or taking a network off the list asks first, because a kubeconfig used from any other address stops connecting within seconds; `--yes` answers for you, and turning it off or adding a network is not asked about. `api-firewall get <cluster>` and `ankra cluster managed status` show the setting, and `-o json` carries it as `api_firewall`. On create, `--api-allowed-network` without `--api-firewall` is refused (exit 2), and so is either flag with `--dev-cluster` or another provider. It needs a platform with the API firewall route: an older one answers `api-firewall set` with an error and reports no firewall.
- **`ankra tokens create <name> --service --role deployer --application <id>` makes a token that can only deploy the applications you name.** The `deployer` role reads and deploys applications and reads clusters, and cannot change stacks, clusters, members, variables or secrets. `--application` (repeatable, at most 50) pins the token to those applications: it is refused on every other application, on everything that is not an application except listing applications and clusters, and on the MCP endpoint, and listing applications shows only the pinned ones. `ankra tokens list --service` shows each token's pin, and `-o json` carries `application_ids`.

## v0.112.0 - 2026-12-17

### Added

- **`ankra pipeline import` converts a repository's existing CI into `.ankra/pipeline.yaml`, from GitHub Actions, GitLab CI, Bitbucket Pipelines or CircleCI, and opens the pull request.** It converts the CI that origin's default branch commits (`--base` names another branch), builds one commit on that branch and pushes it to a new branch, so the checkout you run it in keeps its branch, staged changes and edits, and nothing else you have committed is pushed, no tag included (even with `push.followTags`); your pre-push hook still runs, and when it refuses the import says so and changes nothing on Ankra Pipelines. A branch of that name origin already has, or gets while the import runs, is refused rather than moved, and so is an origin that pushes to another repository than it fetches from, or to more than one (`pushurl`, `pushInsteadOf`, a second `url`). It says when your checkout's CI files differ from the ones it converted, and never follows a symbolic link: a linked CI file is refused by name. When there are several CI configurations, `--format` chooses. After the push it gets the pull request a run of its own: it connects the repository to Ankra Pipelines when exactly one of the organisation's Git credentials matches it (otherwise it prints the exact `ankra pipeline repositories connect` command; on GitLab it connects only when the credential names the project's GitLab host, and a project in a subgroup cannot be connected yet; a self-managed GitLab whose host name does not contain "gitlab" is recognised when glab is configured for it, or with `--provider gitlab`), records the converted pipeline as the repository's definition when the repository has none or only one Ankra generated (which it keeps under `.git/ankra-import/` and names the command that puts back), and names the `ankra pipeline list --repository` command to watch the run; a definition the repository commits is never replaced. Until the pull request merges, a push to a branch with no `.ankra/pipeline.yaml` is planned from that recorded definition too (on GitLab and Bitbucket every push is), and the output names the command that stops it if the pull request is closed unmerged. When the pipeline declares sections an administrator approves (services, secrets, permissions, a wider network), it names them and the `ankra pipeline definitions approve` command, and `--approve` approves them before the pull request opens, opening none when the approval fails. It then opens the review request where `origin` is: with `gh` on GitHub, with `glab` on GitLab when it is installed, and otherwise it prints the page that opens one; the report, which is the pull request's description, says what could not be carried across. A step that fails after the push prints what it left in place (the branch, a connection, a recorded definition) and the command that undoes each, in `-o json` too. `--dry-run` converts the same files and writes, pushes and records nothing, `--remove-workflows` removes the converted files in the same commit, `--no-pull-request` only writes the pipeline into the directory (with `--remove-workflows` it also deletes the converted files, and only ones git has committed unchanged), `--javascript-actions` runs a GitHub action with no equivalent as its own JavaScript, and `import-github-actions` still works as an alias. `ankra pipeline github-actions-compatibility` lists how the most used marketplace actions convert. The `ankra-cicd` skill now sends agents to `ankra pipeline import` to move CI, and no longer says that a connected repository's first pull request gets a run before any definition is stored, or that an unapproved service skips only its own stage (it skips the whole run); run `ankra skills install --force` to refresh installed copies.

### Changed

- **`ankra pipeline train` help says a held pull request is refused whoever adds it.** The platform now refuses `ankra pipeline train add` for a pull request carrying `ankra:hold`, `needs-human` or one of the repository's excluded labels, naming the label, and takes one that gets such a label out of the train as `hold_label`. `train`, `train add` and `train enable --help` say so, and `train list` prints the excluded labels as labels that keep a pull request out of the train.

## v0.111.0 - 2026-12-16

### Added

- **`ankra security terminal-recording get|set` and `ankra cluster terminal-recording get|set` choose whether terminal sessions are recorded in full or as metadata only.** `full`, the default, keeps what was typed and printed in a pod-terminal session and in a `kubectl exec` or `attach` through the Ankra kube gateway (up to 4 MiB per session, kept 90 days). `metadata_only` keeps no transcript, only who opened which session, when, and the cluster, namespace, pod, container, shell and command. `security terminal-recording` sets the organisation's mode and lists the clusters that override it; `cluster terminal-recording set <inherit|full|metadata_only>` gives one cluster (`--cluster` or the selected one) its own mode, and `get` shows the mode its sessions get and where it comes from. Port-forwards are never recorded. Changing a mode needs the organisation manage permission and is recorded in the audit log; a value other than these exits 2 before anything is sent. `ankra org terminal-session` now shows how a session was opened and the mode it ran under, and says plainly when a `metadata_only` session kept no transcript, as distinct from a pruned one.
- **`ankra cluster node-group autoscaling get` shows when Ankra is holding a node group's scale-down.** On a cluster that runs pipeline steps, a node group whose provider has just refused it a node (out of stock, or a server type it does not sell) keeps its running nodes, so an idle node is not given up when it might not come back. The command now prints `Scale-down: held until <time> UTC`, when the provider refused and its own words, and when the hold ends: as soon as a node of the group is created again, or two hours after the last refusal. `-o json` carries it as `scale_down_hold`. Needs a platform that serves the hold; an older one prints no hold line.
- **`ankra cluster agent ci set --node-group <group> --fallback-node-groups <groups>` lets pipeline steps run on other node groups when the node group cannot add a node.** When a provider has no stock of the node group's server type, steps used to wait until it had. Name, in order, up to 4 of the cluster's node groups: steps still prefer the node group, then each fallback in turn, and the cluster autoscaler grows the first one that can grow. A fallback may cost more, so nothing falls back until you name one. It needs `--node-group` (exit 2 without it) and is replaced with the rest of the placement; `--clear-placement` removes it. `ankra cluster agent ci get` shows the order on a `Falls back to:` line, and says when the cluster's agent does not support it yet; `-o json` carries `fallback_node_groups` and `supports_placement_fallback`.
- **`ankra org ci-settings get` names the CI pool clusters step placement cannot use, and how to fix each.** Step placement only moves the steps of runs with per-step workspaces, and a run gets them only on a cluster whose step workspaces are on and whose agent runs them; a run that starts anywhere else keeps every step where it started. Under `Step placement:` each such cluster now gets a line with the reason, and a cluster whose step workspaces are off gets the command that turns them on (`ankra cluster agent ci set --step-workspaces on --cluster <name>`). `ankra org ci-settings set --step-placement on` or `shadow` prints the same lines on stderr after the write. `-o json` and `-o yaml` carry `ci_step_placement_ineligible_members`. A platform that does not report the clusters prints nothing extra, which says nothing about them.
- **`ankra ai remediation channel set|clear` changes where Ankra AI's approval cards post, and `ankra ai remediation channel` shows it.** `set <destination>` takes a Slack alert destination by id or by the name `ankra alerts destinations list` shows, refuses a name that matches no destination or several and a destination that is not Slack before anything changes, and says which destination and channel the "Ankra AI asked to make a change" cards now post to; `--reason` is recorded with the change. `clear` asks first (`--yes` skips the question) and stops the Slack cards, so approvals wait only in "Needs you" in the portal. Only the channel changes: the autonomy level, the tools and the cluster scope are still changed in the portal. Needs the `ai.manage` permission, an organisation admin, and a platform that serves the change to tokens; an older one says it does not support changing the approval channel yet.

### Changed

- **Step packing is on by default for every cluster.** Each pipeline step now prefers the CI node that already runs the most pipeline pods, so an autoscaled CI node group can empty whole nodes and remove them. It is a preference, so a step never waits for a busy node. `ankra cluster agent ci set --step-packing off` brings back the Kubernetes scheduler's spreading from the next step, and the help for `--step-packing` now names `on` as the default.

## v0.110.1 - 2026-12-16

### Fixed

- **`ankra cluster apply` keeps `tenant_id` and `verify_ssl` under `spec.prometheus_metrics`.** They were left out of what the CLI sent, and because the platform replaces the whole metrics block, every apply cleared a Mimir's tenant and the certificate check on the cluster. A `verify_ssl` that is not `true` or `false` is now refused before anything is sent.
- **`ankra cluster encrypt manifest|addon --key` seals a key whose own name holds dots.** A dotted `--key` was cut to its last segment, so `--key opensearch_security.openid.client_secret` looked for a key named `client_secret`, found none, and the key could not be sealed at all, even when `encrypted_paths` already declared its full path. `--key` is now read against the document first: a key whose own name is exactly the `--key` value is sealed by that name (`--key tls.key` seals the `tls.key` key of a TLS Secret), and a full path to such a key, `spec.dashboards.additionalConfig.opensearch_security.openid.client_secret`, seals that key by its name. Any other dotted `--key` still means its last segment, so `--key data.password` still seals `password`. The key is recorded in `encrypted_paths` by its name, and an entry already declared for it, as its name or as its full path, is left as written.

## v0.110.0 - 2026-12-16

### Added

- **`ankra org ci-settings set --automatic-memory-requests off|shadow|on` lets pipeline steps reserve the memory they use instead of the memory they declare.** `off`, the default, reserves what each stage declares. `on` lowers a step's memory request to what its recent runs used, with room on top and at least 512 MiB, and leaves its memory limit as declared, so more steps fit on a node. It never raises a request. `shadow` reserves as `off` does and records on each step the request `on` would have made. `ankra org ci-settings get` prints the value on a `Memory requests:` line, and `-o json` carries `ci_automatic_memory_requests`.
- **`ankra cluster agent ci set --step-packing off|on` fills busy CI nodes before empty ones, so an autoscaler can remove the empty ones.** The Kubernetes scheduler favours the emptiest node, so a few steps can hold every node of a node group. With `on`, each step prefers the node that already runs the most pipeline pods. It is a preference, so a step never waits for it, and steps that run in parallel on one shared workspace keep choosing the emptiest node. It applies to the next step, with no agent restart, and needs an agent that supports it: `ankra cluster agent ci get` says whether the cluster's agent does. A platform that predates either setting is reported as not storing it, with a non-zero exit.
- **`ankra cluster metrics query` and `query-range` answer Ankra's own `ankra_*` series on a cluster with no Prometheus connected.** Node disk use, for example, is `ankra cluster metrics query 'ankra_node_fs_used_bytes / ankra_node_fs_capacity_bytes'`. The platform answers them, so an earlier version of the CLI gets them too; the commands' help now says so.
- **`ankra org ci-settings set --step-placement off|shadow|on` lets a run's later steps go to another CI pool member when the run's own member is full.** It applies to runs with per-step workspaces. `off`, the default, keeps every step on the run's member, where it waits for room; `on` sends a later step that has no room there to another member of the CI pool that has; `shadow` places as `off` does and records the member `on` would have chosen, so you can see how often it would move a step first. `ankra org ci-settings get` prints the value on a `Step placement:` line with what it does, and `-o json` and `-o yaml` carry `ci_step_placement`. Only the flags you pass are written. A value other than the three exits 2 before anything is sent, and a platform that predates the setting is reported as not storing it, with a non-zero exit.
- **`ankra cluster nodes list|get|restart|console|diagnose|capabilities` works on a cluster of any kind, so you no longer need to know its provider to reach a node.** Restarting a node used to be `ankra cluster hetzner nodes restart` on one cluster and `ankra cluster managed node restart` on another, with different answers and different ways to name the node. The new commands take the cluster and the Kubernetes node name, and Ankra finds the provider; on a cluster Ankra provisioned the server name and the node id work too. `capabilities` says which operations a cluster has, with the reason for each one it does not have, and says unknown when the platform could not tell. `list` and `get` show readiness as ready, not ready or unknown. `restart` names the server it power-cycles and asks first (`--yes` skips the question, declining exits 4), then prints the operation id and the command that follows it. `console` and `diagnose` keep asking while the read is running, up to `--timeout` (exit 5); running them again attaches to the same read. An operation the cluster does not have exits 2 with the reason. Needs a platform that serves the cluster-keyed node routes; on an older one the commands say so and exit 1.
- **A refusal that names its remedy now ends with the command to run.** When the platform refuses a change and says what gets past it as data, such as a managed node pool that needs more cores than the Ankra Cloud account's quota leaves, the CLI prints the reason and then the command built for exactly that limit and credential. A remedy the reason already spells out is not printed twice, and one this version does not know leaves the reason as it is. `ankra application setup-pr status` and `merge` do the same for a repository that merges through its merge train.
- **`ankra application demo config set <app> --access organisation` puts pull-request previews behind the organisation sign-in.** A preview was either open to anyone with the link or behind one shared password. With `--access organisation` a visitor signs in with Ankra and must belong to the organisation, and to the project when the application has one; `--access open` lifts it again. It needs https on the staging cluster and cannot be combined with `--protected`: the command refuses both together and names the flag that resolves it. `demo config get` and `ankra application previews <app>` show who may open a preview.

### Deprecated

- **`ankra cluster <provider> nodes list|get|restart|diagnose`, `ankra cluster ovh nodes console-log` and `ankra cluster managed node list|restart|console` are replaced by `ankra cluster nodes`.** They work as before until v0.150.0 and print the replacement on stderr. `nodes cloud-init-log` stays.

## v0.109.0 - 2026-12-13

### Added

- **`ankra cluster agent ci set --workers auto` now switches a CI cluster to the automatic worker count, and `--workers shadow` and `--workers-ceiling <n>` are new.** Auto has Ankra keep the cluster's pipeline-step workers in step with the room its CI nodes have, moving in bounded steps once a minute and backing off when step pods wait unscheduled, start slowly or end as infrastructure errors, between a floor that keeps the merge train's front car running and the ceiling (1 to 128; 0 clears it). Shadow keeps the count you set and records what auto would choose. `ankra cluster agent ci get` shows the ceiling and the newest decision (chosen, allowed, room, floor, ceiling, what limited it, warnings, the reason, what would raise or lower it, and the last change), and `-o json` carries them as `ci_worker_ceiling` and `ci_auto_workers`. The "not available yet" message is gone; a platform that predates the mode is named as such. `--workers <n>` goes back to a fixed count.
- **`ankra pipeline train enable --isolate-failures off|shadow|on` keeps a failing car from taking the cars behind it down.** When a car fails on its own work, every car built on it used to be rebuilt behind the cars that remain, where the next failure ahead rebuilt it again. With `on`, a car whose pull request changes none of the failed pull requests' files, and is not part of a stack, is tested alone on the base branch head and merges in its turn when that run passes on the base branch as it still stands; one whose base branch moved first goes back in the train. `shadow` decides as `off` and records which cars `on` would have isolated. Left out, the stored value is kept. `enable` and `list` print the setting and `-o json` carries `isolate_failures`. A platform that predates the setting is reported as not storing it, with a non-zero exit.
- **The `ankra-one-click-deploy` skill teaches an agent to give an app a one-click install link.** It covers publishing a running stack as a public profile, writing `.ankra/deploy.yaml`, the Deploy on Ankra button, testing the link as a visitor and shipping a new version. Get it with `ankra skills install`.
- **`ankra services reconfigure <service>` changes a running managed service's size or a PostgreSQL service's server parameters through a review.** A resize could be made only in the web app or the API, and PostgreSQL parameters changed only through the API or the MCP tools. `--size memory_mib=2048` (and `instances`, `tier`, `storage_gib`, `cpu_millicores`, or Valkey's `replicas`) changes a size setting, `--postgresql-parameter work_mem=16MB` sets a PostgreSQL parameter and `--reset-postgresql-parameter <name>` returns one to its default, all in one review. The platform's review is shown before anything changes: each value from and to, whether the change restarts every instance or only reloads PostgreSQL's configuration, the libraries it loads or unloads, the shared memory before and after, a warning when `work_mem` across `max_connections` could outgrow the memory, and every effect in the platform's words. It changes the service only after a yes at the prompt or `--yes`; `--review-only` changes nothing, and the receipt names the deploy to follow. `ankra services resize` is the same command.
- **`ankra services postgresql-parameters <service>` lists the PostgreSQL server parameters a service may set.** Each one, grouped as the platform groups them, shows the value the service sets, the default of the PostgreSQL version it runs, its bounds or values, and whether a change restarts the instances or applies on a reload; setting the first parameter of a library such as `auto_explain` loads it, which restarts them. Name a parameter to read what it does and Ankra's note on it; the list also shows parameters set outside Services and the ones a managed service may not set, with the reason. `--set-only` keeps the ones the service sets, and `-o json` gives the platform's document.
- **`ankra services get` says which day-2 actions Ankra serves for the service.** A `Day 2:` line lists what can change after setup: the settings a resize may change, storage growth, upgrade, rollback of a failed upgrade, owner credential rotation and backups, or says none is served for that engine and mode yet. It comes from the engine, the mode the service was set up in and the versions it runs, not from its state: a service with another review open is still refused by the action itself. A service being retired says none, and a retired one shows no line. An action from a newer platform is listed by the name it sent, and `-o json` and `-o yaml` carry the platform's `capabilities` member as sent. A platform that predates it prints no line.
- **`ankra cluster update --environment` takes `--reason` for a change that would let Ankra upgrade the cluster's add-ons on its own.** The environment decides which row of the organisation's **Security fixes for add-ons** setting a cluster follows, so moving it can hand its add-on fixes to Ankra. The platform then asks for an organisation owner or admin and one line saying why, kept in the audit log. Without `--reason` the command changes nothing, says which flag to add and exits 2; any other change needs none. `ankra cluster apply` with such a `metadata.environment` applies the configuration, names the command that makes the change and exits 2. `--reason` is one line of at most 500 characters and goes with `--environment`.
- **List cloud waste, set up the ticket desk, and read and edit tickets from the terminal.** `ankra cost waste list` lists the open cloud-waste findings with what each costs a month, the total cleaning them up would save, the findings Ankra will not clean up and why, and every scan that failed, so an incomplete scan never reads as no waste; `--cluster` narrows it to one cluster and `--all-projects` reads the whole organisation. `ankra tickets settings get|set` read and change where tickets are announced in Slack and Teams, the reviewing agent and whether its review is required, which insight severities are filed as tickets, and the channel notification policy (admins only; only the flags you pass change). `ankra tickets update` changes a ticket's title, body, priority, labels, cluster, staffing or due date, `ankra tickets changes` lists the AI actions applied on a ticket's behalf with who approved them, and `ankra tickets summary` counts the board by status, kind, priority and agent, narrowed by status, kind, priority, cluster, label or search. `settings set` and `update` ask first; `--yes` skips the question.

## v0.108.0 - 2026-12-12

### Added

- **`ankra services rotate-credential <service>` rotates a managed service's shared owner credential through a review.** The owner credential is what every application connected with the service reads, and rotating it is the only way to make sure an application you disconnected can no longer authenticate; it could be rotated only through the API. The command prepares the platform's review, which names every connected application environment and whether it breaks until its next deploy, shows it in the platform's words, and rotates only after a yes at the prompt or `--yes` (without a terminal `--yes` is required, and declining exits 4). `--review-only` shows the review and changes nothing. `--wait` follows the rotation until it has settled, and exits non-zero when it did not take effect. The new credential is made in the cluster and never shown. PostgreSQL services can be rotated now; the platform refuses the other engines until it offers their rotation.
- **`ankra cluster morpheus plans --cloud-id --group-id --layout-id` lists only the plans that placement can provision, so what the list shows is what a create accepts.** Without them the command lists every plan the credential sees, and a create refuses a plan the chosen cloud, group and layout cannot provision. With all three, the list is Morpheus' own answer for that placement, the one the create checks its plans against; when Morpheus does not say which plans it can provision there, the command fails with the reason rather than printing an empty list. Giving only some of the three exits 2. The help now says that plan IDs are numeric.
- **`ankra cluster morpheus images --credential-id <id>` lists the virtual images `morpheus create --virtual-image-id` takes.** Each image shows its numeric ID, name, type, OS, visibility, status and the clouds it has a copy in. All images are listed by default; `--filter-type user|system|synced` narrows the list to Morpheus' user, system or synced images and `--phrase` to a partial name or description match. The platform refuses a listing larger than 5000 images rather than send part of it, and the command fails with its reason, which asks you to narrow the list. `-o json` and `-o yaml` print the list.
- **`--cluster <cluster>` on the provider size catalogs lists what an existing cluster's node groups can take.** `ankra cluster hetzner server-types`, `digitalocean sizes`, `scaleway instance-types`, `scaleway gateway-types` and `morpheus plans` take, like `aws instance-types`, `--cluster` (name or ID) instead of `--credential-id`: the catalog is read with the cluster's own credential, with availability in its own location, region or zone, and for Morpheus only the plans the cluster's cloud, group and layout can provision. Exactly one of `--credential-id` and `--cluster` is required, and a location, region, zone or placement flag given with `--cluster` exits 2, since the cluster's own is used. Needs a platform that serves these catalogs to API tokens; an older one answers not found.
- **`ankra cluster node-group update <cluster> <group>` changes the CPU pool, root disk size and disk tier of an Ankra Cloud node group's new servers.** These could be chosen only with `node-group add`, so changing them meant deleting the group and adding it again. `--cpu-pool`, `--disk-gib` and `--disk-tier` set what every server the group creates from now on is built with, scale-ups, autoscaler growth and replacements included; a setting you leave out is kept, and `--cpu-pool ""`, `--disk-gib 0` and `--disk-tier ""` go back to no pin, the plan's disk and the zone's default tier. The platform refuses a pool the group's zone does not have and changes nothing. Existing servers keep what they were created with: to replace them, scale the group up by their number and back down with `node-group scale --remove-nodes`. Ankra Cloud clusters only; any other cluster exits 2 before anything is sent. Needs a platform that serves the update; an older one asks for `swap_gibibytes`.
- **`ankra cluster node-group scale` and `node-group autoscaling set` take `--remove-nodes <node,...>` to choose the nodes a scale-down removes.** A scale-down used to pick its nodes itself, so lowering a group's autoscaling max could remove busy nodes while the idle, cordoned ones you meant to retire stayed, and `node-group remove-node` refuses a removal below the autoscaling min. Name the nodes by server name, Kubernetes node name, providerID or server id, exactly as many as the scale-down removes: `ankra cluster node-group autoscaling set <cluster> ci-large --enabled --min 1 --max 2 --remove-nodes ci-large-3,ci-large-4` lowers the bounds and removes those two nodes in one write. The platform refuses the request and changes nothing when a name is not a node of the group or the number does not match; a blank or repeated name exits 2 before anything is sent. When no nodes are named, a scale-down now takes cordoned nodes before the others. Needs a platform that reads `remove_nodes`; an older one ignores it and picks the nodes itself.
- **`ankra cluster access-info <cluster>` shows how to reach any self-managed cluster's nodes, whatever its provider.** It printed the bastion address, the control plane's private addresses and ready-to-run `ssh -J` and Kubernetes API port-forward commands only for OVH and AWS (`ankra cluster ovh|aws access-info`); Hetzner, UpCloud, DigitalOcean, Scaleway, Ankra Cloud, Proxmox VE and HPE Morpheus clusters had no way to it from the CLI. The provider is detected from the cluster, the commands name the account each provider logs in as (`ubuntu` on OVH and AWS, `root` elsewhere, Scaleway's gateway on its own port), and `-o json` carries the same values. `ankra cluster ovh access-info` and `ankra cluster aws access-info` still work and point at the new command.
- **`ankra cluster vms list|add|remove|resize` manages standalone VMs, machines on a cluster's network that are not Kubernetes nodes.** A database host or a build box beside a Hetzner, OVH, UpCloud, DigitalOcean or Proxmox VE cluster could be added and removed only in the portal. `add --name db --instance-type cx32` creates one in the bastion's location (`--location` for another, `--public-ip` for an address of its own), `resize` changes its type, and `remove` deletes the server and its disks after you confirm it (exit 4 when you decline). A VM is named by its name or id; `--wait` waits until the platform recorded or refused the change.
- **`ankra cluster node-group abandon-resize <cluster> <group>` cancels a node group's pending instance-type change.** A resize that can never land, such as one whose drain the PodDisruptionBudgets refuse or a disk the provider will not shrink, could only be abandoned through the API or Ask Ankra. The group goes back to the type its servers run, with no node cordoned, drained or powered off; a group with nothing pending is refused and nothing changes.
- **`ankra cluster hetzner|ovh|digitalocean|upcloud|proxmox|morpheus preflight` checks a create request before anything is built.** It takes exactly the flags of that provider's `create` and sends the request `create` would send, so a cluster the create would refuse is found out before networks, gateways or a bastion exist. Each check the create makes is listed as `pass`, `fail` (the create would be refused with that message) or `warn` (the platform could not make the check, and a create goes ahead without it): the request, billing standing, Kubernetes version, cluster name, credential and SSH key everywhere, plus the provider's own checks, such as OVHcloud flavors and availability zones, DigitalOcean Droplet sizes, UpCloud credits, core and memory limits, network range and plans, the Proxmox VE hosts' room, storage, bridge and templates, and HPE Morpheus service plans. A failed check exits 8 in every output mode, and `-o json` and `-o yaml` print the platform's answer.
- **`ankra credentials ovh quotas request` raises an OVHcloud limit through OVHcloud's own quota API, and `ankra credentials ovh quotas tiers` shows what it can be raised to.** OVHcloud sells each region's limits in named quota tiers, and Ankra used to answer every OVHcloud raise with the control-panel steps. `ankra credentials ovh quotas tiers <credential> --region DE1` lists the region's limits now and every tier the project may switch it to, with which one is current and which limits a tier would lower. `ankra credentials ovh quotas request <credential> --region DE1 --dimension vcpus --limit 128` switches the region to the smallest allowed tier that reaches the limit and lowers no other one, through the platform, which follows OVHcloud's operation and reads the limit back. Before it asks, the command names the tier it expects and everything that tier changes, and OVHcloud's billing note: OVHcloud bills a manual quota increase as Public Cloud credit, and does not say whether a tier change through its API is billed the same way, so check the project's billing. `--yes` skips the question, and without a terminal `--yes` is required. `--dimension` takes `vcpus`, `instances`, `memory_gb`, `volume_gb`, `volumes`, `networks` or `subnets`. One request may at most double a limit (or add 16 to a small one) and never lowers one; the platform refuses anything else and names the value it would accept. It exits 0 when the new limit reads back, and 9 when OVHcloud is still applying it or no allowed tier reaches it (the answer then says how to ask OVHcloud for more). `-o json` and `-o yaml` print the platform's answer. Raising needs `credentials.write`, and the credential's consumer key needs POST on the region quota path, which the documented rules (GET, POST, PUT and DELETE on `/cloud/project/*`) include; a key without it is answered with the rule to add. Needs a platform with the OVHcloud quota routes; an older one answers not found.
- **`ankra cluster ovh flavors` and `ankra cluster upcloud plans` list the sizes OVH and UpCloud clusters take, with their monthly price.** Neither provider had a listing in the CLI, so the flavor and plan names for `create`, node groups, the control plane and the bastion had to come from the provider's console or a stale snapshot. `ankra cluster ovh flavors --credential-id <id> --region <region>` lists the flavors the credential's OVH project offers in the region, read live: vCPUs, memory, disk, whether OVH has the flavor in stock, and its monthly EUR list price; `--available-only` hides the ones out of stock. `ankra cluster upcloud plans --credential-id <id> --zone <zone>`, or `--cluster <cluster>` for an existing cluster, lists UpCloud's plans with family, GPUs and the monthly EUR price in the zone. UpCloud publishes no per-zone stock, so whether a zone can create a plan right now is known only when a server is created on it, and the listing says so. Both take `-o json|yaml`, and the help of `ovh create`, `upcloud create`, `node-group add|upgrade`, `control-plane set-instance-type` and `bastion resize` now names them.
- **`ankra cluster update --description` changes a cluster's description after it exists.** The description could be set only when the cluster was created or first imported, and nothing could change or clear it afterwards. `--description "text"` replaces it (at most 1000 characters) and `--description ""` clears it; it can be given alone or together with `--environment`, which is no longer required on its own.
- **`ankra cluster digitalocean sizes` shows each size's hourly list price and how many regions DigitalOcean offers it in, and `-o json` lists those regions.** The list showed only the monthly price, and nothing told a size DigitalOcean offers in one region from one it offers in all of them, so the first sign was a create refused in another region. A platform that does not send the hourly price or the regions yet shows `$-/h` and `regions: -`.
- **`ankra cluster aws|scaleway|ankracloud bastion allowed-ips` changes who can reach the bastion over SSH on a running AWS, Scaleway or Ankra Cloud cluster, as it already did on Hetzner, OVHcloud, UpCloud and DigitalOcean.** The list goes to the provider's firewall in front of the bastion (the AWS security group, the Scaleway public gateway's allowlist, the Ankra Cloud firewall), with the platform's own egress always added. With no address it reads the current list; `--clear` opens SSH again. `--platform-only` is refused on these clusters, AWS takes at most 40 entries, and an Ankra Cloud bastion that is IPv6-only cannot change its list. Needs the platform release that serves the three routes; until then the platform answers 404.
- **`ankra cluster node-group add` takes `--disk-gib` and a new `--disk-type` on AWS clusters, so a node group can boot a bigger or a gp2 root volume than the rest of the cluster.** The size is 20 to 2000 GiB and the type gp3 or gp2; scale-ups of the group get the same volume, and `node-group list` shows it as `disk=200GiB/gp2`. `--availability-zone` help now says it also pins an AWS group to one zone of the cluster's node subnets. Needs the platform release that takes the AWS root volume; until then the platform refuses the flags.
- **`ankra cluster scaleway bastion diagnose` and `ankra cluster scaleway os-patches node-policy` bring Scaleway clusters the bastion diagnosis and the node OS update hold the other providers have.** A Scaleway cluster's bastion is its managed Public Gateway, which has no shell, so the diagnosis reads the gateway from Scaleway instead: its status, whether its SSH bastion is enabled on the address and port Ankra uses, its attachment to the cluster's private network with the masquerade and default route the nodes' internet access needs, an offered software upgrade and who may reach it. It then opens one SSH session through the gateway to a node to prove it still gets there; a part it could not read or test is reported as unknown, never as healthy. `node-policy` writes or removes the hold on the nodes named with `--node` or on every node with `--all-nodes`, reached through the gateway; it has no `--include-bastion` on Scaleway, because the gateway has no operating system to hold. `bastion status` now points at the diagnosis. Scaleway's gateway still cannot be restarted or hardened, since Scaleway offers neither. Needs a platform with the Scaleway diagnose and node OS policy jobs; an older one refuses the diagnosis and answers the node policy with not found.
- **`ankra cluster ankracloud plans --zone <zone>` shows whether the zone has room for a new server of each plan now.** A plan used to read as available whenever it was still sold, so a create could pass every check and then be refused for capacity. With `--zone`, the Available column reads `yes`, `no (no room)`, `no (sold out)`, `no (withdrawn)`, or `unknown` when the zone's room could not be read, and the note under the table names the zone and why the room was unknown. `ankra cluster ankracloud preflight` now carries a `capacity` check for each plan the cluster uses, and refuses a plan the zone has no room for. `-o json` carries `availability_status`, `unavailable_reason`, `availability_detail` and `availability_zone`. A platform without the zone's room lists the plans as before.
- **`ankra cluster scaleway instance-types` shows Scaleway's stock of each type in the zone, and `ankra cluster scaleway preflight` refuses a type Scaleway is short of.** A new STOCK column reads `available`, `scarce`, `shortage`, or `unknown` when Scaleway's stock could not be read, with the reason on stderr; AVAILABLE now reads `no (shortage)` or `no (end of service)`. The preflight's `stock` check fails on a shortage and warns on scarce or unknown stock, and no longer says stock is available when it did not ask. `-o json` carries `stock`, `unavailable_reason` and `stock_unknown_reason`.

### Changed

- **`ankra cluster ovh create --gateway-flavor-id` keeps working until v0.109.0.** v0.107.0 said the old spelling would go in v0.108.0, one day after it was deprecated; it still sets the bastion flavor and warns, and is now removed in v0.109.0, so scripts have a full minor release to move to `--bastion-flavor-id`.
- **`ankra cluster <provider> --help` points at the day-2 verbs that work on that provider's clusters.** Proxmox VE and HPE Morpheus said they could only be created, stopped, started and inspected, and DigitalOcean, Hetzner, OVH and UpCloud listed deprovision and scale commands that are deprecated and hidden. Each provider's help now says what its own group does and lists `ankra cluster node-group`, `scale`, `upgrade`, `ssh-keys`, `access-info`, `vms` (where the provider has them) and `deprovision`, which detect the provider from the cluster.
- **A day-2 resize on an AWS, Ankra Cloud or UpCloud cluster checks the instance type before anything is sent.** `ankra cluster node-group add`, `ankra cluster node-group upgrade` and `ankra cluster <provider> control-plane set-instance-type` read the cluster's own catalog first and refuse a type it does not offer (exit 2), naming the near matches and the command that lists them. The platform stores the type as given, so such a name used to be refused only by the provider, on a stopped cluster at its next start. When the catalog cannot be read the command says why and sends nothing; `--skip-type-check` sends the value unchecked. On HPE Morpheus, which sizes servers by service plan ID, a plan given by name is refused (exit 2) with the command that lists the IDs. `ankra cluster aws instance-types --cluster` lists the types an existing cluster can use. The other providers' types are not checked yet.
- **`ankra cluster upcloud create --ssh-key-credential-ids` authorises several of your SSH keys on the servers at create**, as `ankra cluster hetzner create` does. Give the IDs comma-separated or repeat the flag; `--ssh-key-credential-id` adds one more, and a key named twice is installed once. Before, an UpCloud create took one key and the others had to be added afterwards with `ankra cluster ssh-keys set`. Needs the platform release that accepts several keys; a create naming one key works on every release.
- **`ankra credentials proxmox load-balancer get|set|clear` and `ankra credentials proxmox ensure-infrastructure` manage a Proxmox VE estate from the CLI.** `get` shows a credential's estate ingress load balancer: the nodes that run HAProxy, the public IPv4 pool its clusters' ingress addresses come from, the reconciler's last pass, and the address each cluster holds. `set --file` stores the settings from a YAML or JSON file (`-` reads stdin), and the output of `get -o yaml` or `get -o json` is accepted as it is; a key the settings do not have is refused before anything is sent (exit 2). `clear` asks first (`--yes` skips the question). `ensure-infrastructure` re-runs the storage, network and template setup a credential create runs once, for example after the API token's privileges were fixed, and waits for it. Name the credential by id or name. These were only in the web app, so a Proxmox VE cluster created from the CLI could not be given an ingress address. Needs the platform release that serves them to API tokens.
- **`ankra cluster proxmox create` and `ankra cluster morpheus create` take the GitOps flags the other self-managed creates take**: `--gitops-repository`, `--gitops-credential-name`, `--gitops-branch`, and on Bitbucket Cloud `--gitops-provider bitbucket_cloud` with `--gitops-workspace` and `--gitops-repo-slug`. The generated stack is committed to the repository from the first create, as on Hetzner, OVHcloud, UpCloud, DigitalOcean, Scaleway, AWS and Ankra Cloud, instead of being connected afterwards. A repository needs the networking stack on these two, so `--include-networking=false` with a repository is refused before anything is created (exit 2). Needs the platform release that accepts a GitOps source on Proxmox VE and HPE Morpheus creates. The `ankra-cloud-clusters` skill no longer says Scaleway, Proxmox VE and Morpheus lack the flags.
- **The `ankra-cloud-clusters` skill now names the discovery and preflight commands for every provider**, so an assistant following it lists what a credential can deploy and checks the request before it creates anything, instead of copying sizes from an example. It points at `ankra cluster ovh flavors` and `ankra cluster upcloud plans`, at `ankra cluster <provider> preflight` on all nine providers, at `ankra credentials <provider> quotas` and at `ankra cluster access-info`. Its examples use sizes that can still be created (OVH `b3-16` in `DE1`, UpCloud `PREMIUM-*` plans, where the old `2xCPU-4GB` plans are no longer sold to new servers), and it now says that Ankra Cloud clusters default to `ipv6_only`, that the AWS create builds its own VPC unless `--vpc-id` is given, and that Scaleway's type listings need `--zone`.
- **A forced Proxmox VE deprovision no longer loses track of the VMs it leaves behind**: `ankra cluster deprovision --force` finishes when the Proxmox VE host or jumphost cannot be reached and leaves that host's VMs running, then removes the cluster record, so nothing in Ankra named them afterwards. The new `ankra cluster proxmox left-behind-vms <cluster_id>` lists each one with its VMID, its node and why it was not deleted, with a clean-up hint, and keeps answering after the cluster is gone (`-o json` carries the same list). A forced Proxmox VE deprovision now prints that command with the cluster id. Needs the platform release that records the VMs a forced teardown skips.

### Fixed

- **`ankra pages domains add|verify|remove` writes an internationalised hostname as browsers do.** The xn-- form came from plain lowercasing, so `İstanbul.com` was sent as `istanbul.com`, another domain, where a browser looks up `xn--istanbul-o0e.com`; fullwidth letters such as `ｗｗｗ.example.com` became an xn-- label where a browser reads `www.example.com`; and a label already starting `xn--` that is not ASCII, such as `xn--bü.example`, was prefixed a second time. The hostname now goes through the same UTS #46 mapping browsers apply. A name that mapping refuses, such as an xn-- label that does not decode, exits 2 with why before anything is sent; anything else, such as an underscore, a wildcard or an IP address, reaches the platform, which says why it refuses it. `verify` and `remove` take a plain-ASCII name as the site holds it, so a domain claimed under the old xn-- form can still be verified or removed. `ankra pages delete --help` now says a deleted name is held from other organisations for 30 days, not for good.
- **`ankra cluster <provider> control-plane set-count` takes every odd count a create takes: 1, 3 or 5 on Hetzner, Proxmox VE and HPE Morpheus, and 1, 3, 5, 7 or 9 on AWS, Ankra Cloud, Scaleway, OVH, UpCloud and DigitalOcean.** A create accepted up to nine controllers while `set-count` stopped at 3 (5 on Proxmox VE), so a cluster created with five controllers could never change its count again. An even count is still refused before anything is sent, because etcd needs an odd number of voting members. Needs the platform release that accepts the wider range; until then the platform refuses the new counts and says which it takes.
- **`ankra cluster ovh regions` lists the regions a cluster can be created in, and puts OVH's Object Storage regions apart.** OVH's region list names storage-only regions such as `GRA`, `DE`, `SBG` and `RBX-ARCHIVE` beside the compute regions `GRA9`, `DE1` and `SBG5`, and the command printed them all as valid for cluster creation. It now lists the regions whose compute service is up, then, under "Not for servers", every other region with why (no instance service, compute down) and the compute region of the same location to use instead. A region OVH did not describe is listed as "compute unknown". A create in a region OVH has no flavors for is refused before anything is built.
- **Catalogs say which CPU an instance type runs on, and an unknown price shows as `-`.** An image built for AVX2 exits 132 on an older CPU, and nothing showed which CPU a type had. `ankra cluster hetzner server-types` gains CPU TYPE (shared or dedicated), CPU (the maker Hetzner documents) and X86 (the x86-64 level, v3 and up have AVX2) columns, and prints a price the platform does not know as `-` where it printed `0.00`. `ankra cluster ovh flavors` gains the same three columns, from what OVH documents for each flavor family. `ankra cluster digitalocean sizes` shows the CPU DigitalOcean documents for each plan, its x86-64 level and whether its vCPUs are shared. `ankra cluster ankracloud plans` shows the CPU pool a plan pins its servers to, and `ankra cluster <provider> nodes list` the pool an Ankra Cloud server was placed in; `ankra cluster ankracloud cpu-pools` gives each pool's CPU model and level. Where a provider documents nothing the column says `-` rather than guess.

## v0.107.0 - 2026-12-11

### Added

- **`ankra pipeline repositories set-action-cache <repository-id> on|off` and `set-car-proof <repository-id> auto|declared|off` switch on reuse of passing steps, and a merge train car's proof for the default branch's push.** With the action cache on, Ankra answers a step from a passing result the repository already produced on exactly the same checked-out tree, step definition, pipeline definition and authority, instead of running it again. The car proof setting picks which steps of the push run that follows a merge train merge the car's passing result answers: `auto` every main-phase stage whose scripts read nothing that differs between a car and a push, `declared` only the stages that declare `event_independent: true`, `off` none. It matters only with the action cache on, and `set-car-proof` says so when it is off. `ankra pipeline repositories get` prints both on the `Action cache` and `Car proof` lines, and `-o json` carries `action_cache` and `car_proof`. Any other value exits 2 before anything is sent; a platform that predates a setting is reported as not storing it, with a non-zero exit. Requires the `pipelines.manage` permission.
- **`ankra pages domains add|verify|list|remove` serves an Ankra Pages site at a hostname you own.** `add <site> <hostname>` claims the hostname and prints the two DNS records to create, each name and value on a line of its own: a TXT record at `_ankra-pages.<hostname>` that proves your organisation controls it, and a CNAME to the site's own address (an ALIAS for an apex domain such as `example.com`, with what to do when your DNS provider has none). The hostname serves nothing until `verify <site> <hostname>` finds both records: it then serves the site's production alias over HTTPS. Ankra never checks a waiting hostname by itself, so `verify` is the check; when a record is missing it prints what the check found and the records again, and exits 9 because the hostname waits for its DNS, not because anything failed. `list <site>` shows each hostname's status and what its last check found, and `remove` asks first (`--yes` skips the question, and a run with no terminal needs it). An internationalised hostname is sent in its `xn--` form. `-o json` and `-o yaml` print the platform's answer. A platform that has custom domains switched off, or predates them, is reported as "Custom domains are not available on this platform yet."
- **`ankra pages list` and `ankra pages get` show the bytes each site served.** `list` gains a SERVED THIS MONTH column and `get` a `Served:` line with this month and last month. The figures are a lower bound, as the Pages edges have reported them so far; on a platform where no edge reports what it serves they read "not measured", never 0. `-o json` carries the platform's `transfer` object.
- **`ankra services packages list` and `get` say which managed service packages are Beta, and what Beta means for each.** The list gains a LABEL column, and `get` prints the label with its sentence: for Valkey, NATS, OpenSearch, SeaweedFS, VictoriaLogs and VictoriaMetrics, Ankra sets the service up, connects your applications and checks its health, but cannot yet resize, upgrade or back it up as a service, or change its password or keys; for inference (`gpu-chat`), the feature is new. `-o json|yaml` carries it as `label`. A platform that does not send labels yet leaves the column empty.
- **`ankra cluster ovh create --gateway-model` and `ankra cluster upcloud create --gateway-plan` and `--load-balancer-plan` size the cluster's egress gateway and ingress load balancer at create.** Every OVH cluster started on the smallest managed gateway (`s`, 200 Mbps) and every UpCloud cluster on the default NAT gateway and load balancer plans, and resizing the gateway later interrupts the cluster's outbound internet access. `--gateway-model` takes `s`, `m`, `l`, `xl`, `2xl` or `3xl`; `--gateway-plan` takes a plan from `ankra cluster upcloud gateway-plans` and `--load-balancer-plan` one from `ankra cluster upcloud load-balancer-plans`. Left out, the platform defaults apply as before.
- **`--description` on `ankra cluster hetzner create`, `ovh create`, `upcloud create` and `digitalocean create`.** The other providers' create commands already took one; on these four `--description` was an unknown flag, so the cluster was always created with an empty description.
- **Every self-managed `create` takes node groups: `--node-group name=<name>,instance-type=<type>,count=<n>`, repeatable.** Hetzner, OVHcloud, UpCloud, DigitalOcean, Scaleway, AWS, Ankra Cloud and Proxmox VE take `instance-type=`, HPE Morpheus `plan-id=`. A group takes `label=<key>=<value>` and `taint=<key>=<value>:<Effect>` (each repeatable, spelled as in `node-group add`), and `min=` and `max=` to autoscale from the start everywhere but Proxmox VE and HPE Morpheus; OVHcloud and AWS take `availability-zone=`, OVHcloud `user-data-file=`, UpCloud `zone=`, Ankra Cloud `disk-gib=` and `disk-tier=`. Before, a cluster could only be created with one default worker pool and the groups added afterwards. Node groups replace the default pool, so `--worker-count` and the worker size flags are refused beside them, and an unknown key, a missing name or size, a duplicate name or a count outside the provider's bounds is refused before anything is created (exit 2). A kubeadm create with `--worker-count 0` and no node group is refused the same way, as the platform refuses it: its control planes do not run workloads.
- **`ankra cluster aws create --sandbox-nodes` and `--sandbox-node-type`**, as Ankra Cloud's create has them: a separate group of nodes running the gVisor sandbox runtime beside the workers, which Ankra AI needs to run code on its own on a CI cluster. It is refused on k3s, without workers beside it, and for a negative count.
- **`--cni-features` and `--k3s-disabled-components` on every self-managed create whose platform request takes them.** `--cni-features` (Hubble, kube-proxy replacement, WireGuard encryption, the eBPF data plane) was AWS-only and is now on Hetzner, OVHcloud, UpCloud, DigitalOcean, Scaleway and Ankra Cloud too; `--k3s-disabled-components` is now on all nine. A component k3s cannot disable, one named twice, or the list on a kubeadm cluster is refused before anything is created (exit 2). Hetzner, OVHcloud and DigitalOcean also gain `--cni`, which their requests took but the CLI could not send, so a k3s cluster there could not be created with Cilium.
- **The GitOps repository at create can be on Bitbucket Cloud: `--gitops-provider bitbucket_cloud` with `--gitops-workspace` and `--gitops-repo-slug`.** On Hetzner, OVHcloud, UpCloud, DigitalOcean, Scaleway, AWS and Ankra Cloud; Scaleway's create had no GitOps flags at all and now has all of them. The flag help named only GitHub and now names both. A source the platform would refuse (a workspace without a slug, a repository that disagrees with them, Bitbucket coordinates without `--gitops-provider bitbucket_cloud`, a credential without a repository) is refused before anything is created (exit 2).
- **`ankra cluster node-group add --autoscaling --min <n> --max <n>` adds a group that autoscales from the start.** Autoscaling could only be turned on with a second call, so a new group ran with no bounds in between. `--min` and `--max` default to 1 and 5, `--count` defaults to `--min` when that is above 1, and bounds the platform would refuse are refused first (exit 2). Proxmox VE and HPE Morpheus clusters cannot autoscale their node groups, so `--autoscaling` is refused there with exit 2.
- **`-o json|yaml` on every provider catalog and on `stop` and `start`, so a script reads a stop's operation id instead of scraping the text.** `ankra cluster hetzner locations|server-types`, `digitalocean regions|sizes`, `proxmox hosts|storages|bridges|templates|sizes` and `morpheus groups|clouds|plans|layouts|networks` print their list as JSON or YAML (an empty catalog is `[]`, and `--available-only` filters it as it filters the table), and `stop` and `start` on DigitalOcean, Scaleway, UpCloud, Proxmox VE, HPE Morpheus and Ankra Cloud print the platform's answer with its `operation_id`, as Hetzner, OVH and AWS already did. `proxmox hosts -o json` used to fail with `unknown shorthand flag: 'o'`. `ankra cluster proxmox storages` now says whether each storage is shared or node-local, and `proxmox bridges` whether each network is a host bridge or an SDN vnet: a host-spread cluster (`--placement-nodes`) needs its storage and bridge on every placement node.
- **`ankra credentials <provider> quotas` and `ankra cluster quotas` show the provider limits a create or a scale runs into, before it fails on one.** `ankra credentials hetzner|ovh|upcloud|digitalocean|scaleway|proxmox|morpheus|azure quotas <credential>` prints each limit of the account the credential reaches, what the account already holds and what is left, which limits are near or at their end, and how that provider's limits are raised (and what that costs, where it does). A limit enforced per region gets a Where column, and a limit or figure the provider does not report shows as `unknown`, which is not zero. `ankra credentials <provider> capacity <credential>` prints the provider's own capacity report behind it, as YAML or with `-o json`. `ankra cluster quotas <cluster>` reads the quota of the account a cluster Ankra built on Hetzner, OVHcloud, UpCloud, DigitalOcean, Scaleway, Ankra Cloud, Proxmox VE or HPE Morpheus draws on, through the cluster's own credential, and `ankra credentials ankracloud quotas [credential]` the Ankra Cloud account's. Name a credential by id or name. Ankra has no AWS quota report yet: `ankra credentials aws quotas` and `ankra cluster quotas` on an AWS cluster say so and point at AWS Service Quotas (exit 2), an imported cluster is refused the same way, and an Ankra Cloud Kubernetes cluster is pointed at `ankra cluster managed quota`. `-o json` and `-o yaml` print the platform's answer.
- **`ankra cluster ankracloud quota request`, `requests` and `request withdraw` ask Ankra Cloud staff for higher limits for self-managed Ankra Cloud clusters.** Asking for more was only `ankra cluster managed quota request`, under the managed Kubernetes commands, although self-managed Ankra Cloud clusters draw on the same account. The verbs now hang under `ankra cluster ankracloud quota` too, with the same flags (`--cores`, `--memory-gb`, `--servers`, `--storage-gb`, `--floating-ips`, `--routers`, `--private-networks`, `--reason`, `--credential-id`), without `--provider`. `ankra cluster ankracloud quota <cluster>` reads a cluster's quota as before.

### Changed

- **The Ankra Cloud catalogs work without `--credential-id`.** `ankra cluster ankracloud zones`, `plans`, `cpu-pools --zone <zone>`, `templates`, `networks` and `pricing` read under the organisation's built-in Ankra Cloud credential when no credential is named, as `ankracloud create` already did, so you can browse what to create before storing a credential of your own. `--credential-id` still picks a stored one, and `plans` and `cpu-pools` still take `--cluster` for an existing cluster's own. A platform without a built-in Ankra Cloud credential says so and asks for `--credential-id` (exit 2).
- **Quota reports no longer show a figure the provider did not report as 0 used.** The quota reads ask the platform for the measurement that keeps such a figure empty, and the table prints it as `unknown`; `-o json` and `-o yaml` carry `null` there. This applies to `ankra cluster ankracloud quota`, `ankra cluster managed quota` and the new quota commands.
- **Deploying to a site name another organisation deleted says until when it stays theirs.** A deleted site's name now stays with its organisation for 30 days, so a link to the old site never opens someone else's page. `ankra pages deploy` to such a name prints "`<name>` was deleted by another organisation and stays theirs until `<date>`. Choose another name" and exits 2, and `ankra pages delete --help` says your organisation keeps a deleted name for 30 days.

### Deprecated

- **`ankra cluster ovh create --gateway-flavor-id` is now `--bastion-flavor-id`.** The flag was described as the gateway's flavor but has always sized the cluster's SSH bastion; the gateway that carries the cluster's outbound traffic is OVH's managed gateway, sized with the new `--gateway-model`. The old spelling keeps working with a warning until v0.108.0.

### Fixed

- **A read the platform refuses now says why, not only `unexpected status`.** Many list, get and catalog commands printed only the status line when they failed, `unexpected status: 400 Bad Request`, and dropped the reason the platform gave: `ankra cluster proxmox hosts` did not say the Proxmox VE API refused the connection, the Morpheus catalogs did not say HPE Morpheus rejected the API token, and `ankra cluster scaleway instance-types` without `--zone` did not say the zone is required. The error is now the platform's own sentence; an answer without one shows its problem title or, failing that, the start of the body with anything that looks like a secret redacted. Exit codes are unchanged: 3 for not found, 6 for a login, 7 for a role, 1 otherwise.
- **`ankra cluster scaleway instance-types` shows each type's vCPUs, memory, architecture, price and whether Scaleway still sells it.** The command read fields the platform never sends, so every row showed 0 vCPU, 0 GB, no architecture and a price of 0.00, and `-o json` repeated the zeros. The table now has vCPU, memory in GiB, arch, the hourly and monthly price in EUR and an AVAILABLE column (`no` for a type Scaleway has marked end of service), and `-o json` and `-o yaml` carry `vcpus`, `memory_bytes`, `arch`, `hourly_eur`, `monthly_eur` and `available`. `ankra cluster scaleway gateway-types` showed a monthly price of 0.00 for every Public Gateway size although Scaleway publishes none; it now shows each size's bandwidth and zone and says the gateway prices are not published. `ankra cluster scaleway networks -o json` also carries each network's `region`.
- **`ankra cluster scaleway stop` and `ankra cluster aws stop` say what a stop does there: the servers are powered off and kept, and some of them keep billing.** The help said the stop terminates the servers and that start re-provisions them, so a stopped cluster looked free and its etcd looked gone. On both providers a stop powers the servers off and keeps them with their root disks, and start powers them back on. A powered-off server bills no compute, but on Scaleway the root storage, the Public Gateway and its flexible IP keep billing, and on AWS the EBS volumes, the Elastic IPs and the NAT gateways of a VPC Ankra created. A forced stop deletes the servers instead. The `--mode` help on every provider's `stop` says the same, and that an Ankra Cloud stop keeps the servers unless `--mode delete_resources` or `--force` asks to delete them.
- **Catalog and node tables show what the platform sends.** `ankra cluster digitalocean sizes` shows each size's family and prints a 512 MiB size as `512 MiB RAM`, where it printed `0 GB RAM`. `ankra cluster ankracloud plans` marks the whole-host plan `whole host` and `host fee` instead of 0 vCPU, 0 MiB and no price, and gains an hourly price column. `ankra cluster <provider> nodes list` prints node names whole, where generated names cut at 22 characters all read the same, and shows the PROVIDER_STATUS column only when the platform recorded a status for some node (today only OVHcloud does). `ankra cluster scaleway instance-types` and `gateway-types` now require `--zone` and `networks` requires `--region`, refused before anything is sent (exit 2) where the platform answered a bare 422; the other location flag is still accepted and ignored. `ankra cluster scaleway locations` says it lists Scaleway's fixed set of regions and zones. The Proxmox VE and HPE Morpheus `--include-networking` help says Traefik is a NodePort service on kubeadm clusters, and the Proxmox VE `--placement-nodes` help says host-spread placement needs three or more control planes and every listed host online.

## v0.106.0 - 2026-12-11

### Added

- **`ankra pages read <url>` prints the file a Pages address serves, so an agent reads an organisation-only page without a browser.** A link to a site open only to your organisation's members used to stop every agent at the sign-in: the edge answers a request with no browser session `401`. `ankra pages read https://docs.ankra.page/guide` reads the page through Ankra with your own credentials, and opens exactly what your browser opens: a public page, and an organisation page when Ankra sign-in lets you in (current membership, a recent single sign-on when your organisation requires it). It writes the stored file to stdout, or to `--file` readable by you alone, following clean URLs and the site's own redirects within the site. When the site has no page at the address, its own 404 page is written and the command exits 3. A password-protected site asks for its password (`--password-stdin`, or a prompt in a terminal), which goes to the site as HTTP basic authentication; your Ankra token never goes to the Pages edge. A public page of another organisation is read as anyone on the internet reads it; a private one exits 3 with a hint to run the command in that organisation with `--org`. The project you switched to does not narrow the read, since the address names its site. Needs a platform with the page read; an older one says it cannot read pages yet. The `ankra-pages` skill now tells agents to read a shared page this way; run `ankra skills install --force` to refresh installed copies.
- **`ankra pipeline train enable --red-main-mode on|off` keeps a red main from taking good pull requests out of the merge train, and `ankra pipeline train list` says when main is red.** With it on, while the base branch's own push run is red, a car that fails only where main fails waits for main instead of leaving the train, main's fix goes ahead of the queue, and the waiting cars resume once main is green. `train list` then prints `Main is red: ...` with since when, the failing steps and tests, the first failing pull request, how many entries wait and the fix candidate, and `-o json` and `-o yaml` carry the whole `main` block. Off by default. A platform that predates red main mode is reported as not having stored the setting, and its `train list` says nothing about main.

### Fixed

- **The binaries are built with Go 1.26.12**, which fixes the `net/http` advisories GO-2026-7049, GO-2026-7051 and GO-2026-7052, so a vulnerability scan of the `ankra` binary no longer reports them.

## v0.105.0 - 2026-12-10

### Added

- **`ankra pipeline train enable --batch-when-congested on|off` lets auto-admit board a ready pull request before its own run passed while CI is congested.** With 20 or more runs queued in the organisation's CI, an `on` repository's auto-admit boards a ready pull request whose own run has not passed, its car run is its test, and its own run is stopped if it is still queued. Every other auto-admit rule still holds, and a pull request touching a protected path still waits for its own run. Left out, the stored value is kept; a service account token may switch it off but not on. `enable` and `list` print the setting, `ankra pipeline train list` marks an entry that boarded without its own run, and `-o json` carries `batch_when_congested` and `boarded_without_own_run`. A platform that predates the setting is reported as not storing it, with a non-zero exit.
- **`ankra cluster agent ci set --node-local-cache on|off` and `--in-place-cpu-resize on|off`.** With the node-local cache on, each CI node keeps a read-through cache of pipeline cache archives: a step restores its caches from its own node before it goes to the vault, and a cache save fills the node's cache too, at the price of disk on every CI node. With in-place CPU resize on, a step's pod starts at a low CPU request and the agent raises it to the step's full request when the step's own work starts, so it is scheduled as soon as the low request fits; a node that then cannot grant the full request ends the step as an infrastructure failure that is retried. Both apply to the next step dispatched with no agent restart, `off` (the default) is the way back, and each needs an agent that advertises it, which `ankra cluster agent ci get` now shows beside the mode (`-o json` carries `ci_node_local_cache`, `supports_node_local_cache`, `ci_in_place_cpu_resize` and `supports_in_place_cpu_resize`). Any other value exits 2 before anything is sent; a platform that predates a setting is reported as not storing it, with a non-zero exit.
- **`ankra org ci-settings set --run-admission resources`.** Run admission by capacity counted in what the CI nodes can hold rather than in step slots: a CI cluster's room is the steps that still fit its nodes' free CPU and memory, and a step is sent only when a node has its CPU and memory requests free, waiting on Ankra with the reason recorded instead of as a Pending pod that counts as running. `shadow` still counts what `capacity` would decide, not `resources`. `ankra org ci-settings get` explains the value; a platform that predates it refuses it and nothing changes.
- **`ankra registry images` lists what the organisation's registry holds, down to each image's size.** Without `--repository` it lists the repositories of every registry project, or of the one `--project` names, with how many images each holds, its size and its last push. `--repository <name>` lists that repository's images, newest push first: their tags, digest, size, when they were pushed and last pulled, and the summary of their vulnerability scan (the count per severity and how many are fixable, or `scanning`, `scan failed`, `not scanned`). The size is the compressed size a pull downloads, the number to check when a pull is slow. Pages of images follow `--cursor`, which each page prints, and `--all` reads every page. `-o json` and `-o yaml` print the platform's answer. Needs `credentials.read` and the platform's registry image listing; a platform without it is reported as such.
- **`ankra cluster managed create` gets ingress, TLS and a public domain like every cluster Ankra builds.** Once the cluster's agent is online, Ankra installs a `networking` stack with Traefik behind the provider's load balancer, cert-manager and the `letsencrypt-prod` ClusterIssuer; an Ankra Cloud `--dev-cluster` keeps its bundled Traefik and gets cert-manager and the issuer only. The cluster also gets its generated subdomain with external-dns. `--include-networking=false` and `--include-dns=false` opt out. The flags are sent only when set, so an older platform receives the request it always did and installs neither.
- **`ankra cluster upgrade channel` and `ankra cluster upgrade recommend` (closed beta): Kubernetes update channels for the clusters Ankra builds.** `ankra cluster upgrade channel <cluster> stable|fast|candidate` sets which versions Ankra recommends for the cluster and starts no upgrade: `stable` (the default) waits 14 days after an upstream release and stays on the catalogue's default minor, `fast` waits 3 days and takes any supported minor, `candidate` takes the newest catalogue version at once; `stable` and `fast` also hold a version while at least 2 of the fleet's upgrades to it, and at least 20% of them, failed. `ankra cluster upgrade recommend <cluster>` prints the recommended version, every newer version with why the channel does or does not recommend it and the fleet's outcomes for it, and the path there with the upgrade preflight of its first hop; it exits 8 when that preflight blocks. `-o json` and `-o yaml` print the platform's answer. An organisation that has not been admitted to update channels is answered not found (exit 3); an unknown channel exits 2 before anything is sent.
- **`ankra cluster managed node list|restart|console`: a way below Kubernetes on Ankra Cloud Kubernetes clusters.** When a node itself is in trouble, a wedged container runtime for example, `console` prints the last 64 KiB of the serial console of the server behind it (kernel, systemd and cloud-init output), and `restart` power-cycles that server. `restart` asks first, says every pod on the node is interrupted until it is back, and `--yes` skips the question. `list` shows each node's pool, server state, readiness (`unknown` when the provider did not say) and server id. `--node` names the node; a cluster with one node, such as a dev cluster, needs none, and one with several lists them when it is missing. `--provider` defaults to `ankracloud_k8s`; other managed providers answer that they do not support node actions. Restarts and console reads are written to the organisation audit log, restart and console need the permission to operate clusters, and `-o json` and `-o yaml` print the platform's answer. Needs the platform's managed node routes; an older platform answers not found.
- **`ankra application setup-pr status|merge` reads and merges the setup pull request Ankra opened, without your own GitHub access to the repository.** `status <app>` shows the pull request's URL, whether it is a draft, its branches and head, GitHub's mergeability (an unknown answer is GitHub still measuring it, not a conflict), the latest check run per name on its head, Ankra's own build of that head, whether the repository merges through its merge train, whether setup auto-merge is on, and whether a merge from Ankra would go ahead, with the reason when it would not. A merged or closed setup pull request is answered from Ankra's record. `merge <app>` merges it through the application's GitHub credential: a squash merge pinned to the head Ankra built, after taking the pull request out of draft. Ankra refuses, and nothing changes, while it has not built and passed that head, while GitHub reports a conflict, or while a merge train owns the merge; the command prints the reason and exits 8. GitHub's branch protection still decides the merge, so a required check that has not passed refuses it there. Reading needs `applications.read`; merging needs `applications.write` and an organisation administrator, the pull request's author, or a member whose verified GitHub login can push to the repository. `-o json` and `-o yaml` print the platform's answer. The platform also stopped reviving a stale setup branch: when the previous setup pull request was merged, or the setup branch is behind or has diverged from the default branch, `ankra application files` now commits to a fresh branch cut from the default branch, and resolving a setup pull request's conflict no longer brings back older `.ankra` files the default branch has since changed. Needs the platform's setup pull request routes; a platform without them is reported as such.
- **`ankra cluster managed quota` shows the Ankra Cloud account quota, and `ankra cluster managed quota request` asks for more.** A managed create or node pool change on `--provider ankracloud_k8s` that does not fit the account is refused before anything is built, and the only way to ask for higher limits was the Ankra Cloud console. `ankra cluster managed quota` prints each limit, what the account holds and what is left. `ankra cluster managed quota request --cores 16 --memory-gb 32 [--reason ...]` files a request for those limits (also `--servers`, `--storage-gb`, `--floating-ips`, `--routers`, `--private-networks`; each the limit wanted, not an increment) and prints its status, and `ankra cluster managed quota requests` lists the requests with Ankra Cloud staff's decision. `ankra cluster managed quota request withdraw <request-id>` withdraws a pending request after asking first (`--yes` skips the question), so a new one can be filed. The account is the organisation's built-in Ankra Cloud credential's, or the one `--credential-id` names. Filing a request needs `credentials.write` for the whole organisation. `-o json` and `-o yaml` print the platform's answer. An organisation not yet admitted to managing its Ankra Cloud quota from Ankra is told so, with the console page to use meanwhile.
- **`ankra stack-profiles apply` and `rollout` bind a secret parameter to an organisation secret with `--set-secret <parameter>=<secret>`.** Name the secret as `ankra secrets list` shows it, by name or id: the parameter carries the secret's `${SECRET_SLOT:<id>}` sentinel, so the value never passes through your terminal or a file and Ankra substitutes it only when it seals the manifest for delivery. A secret the organisation does not have is refused before anything is sent (exit 3). Applying a profile captured from a stack whose Secret was SOPS-sealed now works with any binding as well: the platform drops the captured SOPS metadata and seals the bound values with the target cluster's key, where it used to refuse the half-sealed document.
- **`ankra stack-profiles import` refuses a file that holds several stacks, naming each.** A stack profile is exactly one stack, and the import used to keep the first and drop the rest without a word. Split the file into one per stack and import each as its own profile.
- **`ankra org ci-settings set --max-parallel-steps auto` lets Ankra work out each run's step cap itself.** In auto a run's cap is its share of the CI pool's slots among the runs in flight and queued, worked out on every pass, with default-branch pushes and merge train cars served first; a run keeps every step it holds when its share falls. A number from 1 to 256 holds every run to that number and switches auto off, and auto keeps the stored number for when it is switched off again. `ankra org ci-settings get` prints the cap in force now with `(auto: <reason>)`, and `-o json` and `-o yaml` carry `ci_max_parallel_steps_auto` and `ci_max_parallel_steps_reason`. The flag took only a number before, so `auto` was refused as not an integer; a value that is neither `auto` nor between 1 and 256 now exits 2 before anything is sent. It needs a platform that has auto; an older one refuses the word and changes nothing.
- **`ankra application domains` shows what Ankra did about each custom domain's DNS record, and takes over records Ankra does not own only when you confirm it.** When your organisation has Cloudflare connected, a deploy creates a DNS-only CNAME from a custom domain to the environment's Ankra address, beside an ownership record at `_ankra-owner.<domain>`, and changes or removes only records it wrote. The command lists every custom domain with its certificate, its DNS state (`created`, `managed`, `existing_record`, `foreign_owner`, `apex_unsupported`, `permission_missing`, `published_by_cluster`, ...) and the platform's sentence, and `-o json` carries the whole state. Name one domain to see the records already there and the records Ankra would write. When records Ankra does not own are in the way, `--take-over --confirm 'replace <domain>'` replaces them: both flags are required, the text is never filled in for you, and without them the command prints the exact command to run and changes nothing. A confirmation that does not match exits 2 with the platform's sentence; another owner's ownership record is refused. A domain the platform offers no take-over for, or whose DNS state it could not read just now, is refused before anything is sent (exit 8), and a state shown while the read failed is marked as the last one known.
- **`ankra application get` says where the application's onboarding stands, and why it stopped.** The detail now carries an `onboarding` member: the platform's onboarding stop record, exactly as `GET /api/v1/org/applications/{id}/onboarding-stop` serves it. Its `status` is `live`, `moving`, `stopped` or `not_onboarding`, with the `stage` the onboarding is at, and a stopped onboarding names its `cause`, who acts next (`next_actor`: you, Ankra's automation or a person at Ankra) and what they do (`next_action`). Without `-o`, the JSON detail stays on stdout and a summary (status, stage, and for a stop the cause, next actor and next action) goes to stderr; `-o json` and `-o yaml` carry the record as served. A record that could not be read shows as status `unavailable` with the reason, which does not mean nothing stopped. A platform that does not serve the record yet shows no member and no summary.
- **Storyboards now include a verified Ankra Page by default.** The CLI bundles `ankra-page-handoff` and routes new and revised storyboards to it in installed agent instructions. Team previews use organisation sign-in unless you specify another audience or destination. Explicit local-only requests stay local. After upgrading, `ankra skills install --client codex --force` refreshes existing Codex copies.

- **`ankra pipeline get` shows what the caches cost each step.** A "Cache time per step" section lists, for every step whose agent reported cache times, how many caches hit or missed, the restore time with its download rate, and the save time; `--step <step>` gains RATE and SAVE TOOK columns. Needs a platform that reports save times; older platforms show the restore times they always had.

### Changed

- **The `ankra-pages` skill now says how to make a shared page easy to read, and asks agents to read it before they write the page.** Agents loaded the skill only to publish, so the pages they shared were complete but hard to take in: the same verdict restated several times, long tables of ids before the answer, and no picture where one would do. The skill now asks for the answer and the reader's next step on the first screen, each point said once, one labelled diagram where a picture is faster than prose, one line per item, plain words, decisions set apart with a recommendation, ids and raw evidence folded into a collapsed section at the end, a page designed for light, dark and phone, and a look at the rendered page before it is shared. Run `ankra skills install --force` to refresh installed copies.

- **The `ankra-pages` skill shows an agent how to change who can open an existing site.** It used to cover only setting the audience at publish time, so an agent asked to make a published site public or organisation-only republished it with a new `_access` file, which no longer changes a site that has its own setting. The skill now names `ankra pages access <site>` to read the setting and where it comes from, and `ankra pages access <site> organisation|public|password` to change it at once with nothing published again, with the confirmation, password and previews behaviour, and points at the same setting under "Who can open it" on the site's page in the web app.

- **`ankra cluster logs` prints the log once and exits unless you pass `-f`/`--follow`.** It used to follow by default, so `ankra cluster logs <pod> -n <namespace>` never returned on its own, and on a pod whose container had finished, such as a completed Job, it printed the whole log again every few seconds. Now it prints the whole log, or the last N lines with `--tail N`, and exits, like `kubectl logs`. `-f` keeps the stream open as before. `--follow=false` still works and changes nothing.
- **Help no longer says platform builds are off by default or that you must ask Ankra for them.** Ankra platform builders are granted to every organisation unless Ankra has switched them off for yours, but `ankra org ci-settings set --help` ended with "Ask Ankra to enable it" and `ankra application build --help` and the `ankra-applications` skill said the `platform_builds` flag is off by default. They now say it is on unless switched off, and `ankra org ci-settings get --help` explains its `Platform builds enabled` line, says to open a support ticket when it reads no, and links the Ankra platform builders section of the pipelines guide.

### Fixed

- **`ankra cluster agent ci set --workers auto` says the mode is not available yet instead of printing a raw error.** The auto worker mode shipped in the CLI ahead of the platform, which does not support it yet: `--workers auto` on its own answered the platform's validation error, and beside other flags it said the platform "predates" auto workers. It now says the mode is not available until the platform supports it, that nothing was stored, and to pass a number of workers meanwhile, and exits 1. The help says so too.
- **`ankra alerts rules create --help` shows a rule that fires.** Its example watched `resource_type: node` with a `status` condition on `DiskPressure`, a pairing Ankra's rule evaluator has no case for, so the alert it created was saved and never fired; the CLI reference on docs.ankra.ai, generated from the help, repeated it. The example is now a cluster rule that fires when any node is not ready (`metric_threshold` on `nodes_not_ready`, `threshold_value: 0`), the help says what `resource_type` and `threshold_value` take, and it links the rule file reference in the alerts guide.
- **`ankra cluster agent resources --help` no longer says a hand-run `helm upgrade --set resources.*` is rendered away by the next agent upgrade.** The agent carries a sizing value set by hand across its platform-driven upgrades until Ankra holds a value for that member, which then wins; the help text said the opposite, and the CLI reference on docs.ankra.ai, generated from it, repeated it. `ankra cluster agent resources set` remains the way to size the agent, because a value Ankra holds is rendered on every install and upgrade and wins over a hand-set one. The `ci` help is unchanged: a `ci_worker_count` set by hand is rendered from the platform's value or the chart default on the next upgrade, as it says.
- **`ankra cluster managed create --help` gives the right default for `--network-cidr`.** It said Ankra creates the cluster's network as 10.100.0.0/24 when you leave the flag out. Ankra creates 10.0.0.0/24, outside the 10.100.0.0/20 range Ankra Cloud keeps for public addresses.
- **`ankra org ci-settings get` lists the GPUs each CI cluster offers.** A stage that sets `resources.gpu` only runs on a cluster with a GPU node a step can use; the new "GPUs" block shows, per cluster, how many devices, on how many nodes and of which models, or that the cluster has none. `-o json` and `-o yaml` carry it under `gpus`. Nothing is printed on a platform older than the field.

## v0.104.0 - 2026-12-07

### Added

- **`ankra pipeline train enable --parallel-cars auto` lets the merge train choose how many batches it tests at once from free CI capacity.** `--parallel-cars <n>` (1 to 4) tests n batches of `--max-cars` pull requests at once, each built on the one ahead. With `auto`, the train keeps the batches already testing and adds as many more as the CI pool's free step slots hold at the repository's measured peak steps per car run, beside a tenth of the pool kept for pull requests, up to `--parallel-cars-ceiling` (1 to 8, default 4). It adds none while a step waits on a CI slot or the pool is losing runs, and never cuts a batch already testing. `enable` and `list` print the number chosen and why, and `-o json` carries `parallel_cars_auto`, `parallel_cars_ceiling` and `parallel_cars_decision`. A platform that predates the setting is reported as not storing it, with a non-zero exit.
- **Registry projects can be made public, so anyone can pull their images without credentials.** `ankra registry projects create <name> --public` creates one, and `ankra registry projects set-visibility <name> public|private` changes an existing one, asking for confirmation before it makes a project public (`--yes` skips it). `ankra registry projects list` gains a PUBLIC column, which shows `-` where the platform does not say, and `-o json` carries `public`. Pushing still takes a login, and the organisation's own project (`default`) can never be public. Only an organisation owner or admin may make a project public, and the platform records every change in the organisation's audit log. A pipeline publishes into such a project with `publish: {registry_project: <name>}` on a repository with no application, and the `ankra-cicd` skill documents the field. A platform that predates public projects creates the project private, and `--public` then exits with an error that says so.

- **`ankra dns`: every DNS zone the organisation reaches, at the top level.** DNS was only reachable under `ankra org dns`, `ankra org cloudflare` and `ankra org custom-dns-zones`, so `ankra --help` showed nothing for it and an agent asked to add a record concluded the CLI could not. `ankra dns zones` lists every zone in one table, whichever provider hosts it: the organisation zone and each cluster's generated zone Ankra hosts, Cloudflare zones a connected credential reaches, Avura domains, and custom zones external-dns publishes into, with who can write its records and whether external-dns publishes into it; a provider that could not be read is a warning on stderr. `ankra dns records <zone>` lists a zone's records with an OWNER column (`ankra`, `external`, `external-dns (<owner id>)`, `platform`, `user`), and `ankra dns add|update|delete` change them at whichever provider hosts the zone. A cluster zone's records and a record external-dns owns are refused with a pointer to the Ingress or Service that publishes them, a custom zone with a pointer to your own DNS account, and what Cloudflare would reject (a comment over 100 characters, a proxy on a record that cannot be proxied, a TTL out of range) is refused before anything is sent. `ankra dns verify [zone]` shows each custom zone's verdict and the record to create for a hostname that does not resolve. `ankra org cloudflare` and `ankra org dns` keep working unchanged. Needs the platform's DNS overview; an older platform is reported as such.

- **`ankra pages access <site>` shows and sets who can open a Pages site, and `ankra pages deploy --access` sets it before a new site's first version goes live.** A site answers one audience on every alias: `public` (everyone with the address), `organisation` (people in your organisation, after Ankra sign-in) or `password` (anyone with the site's password, user name `ankra`). The site's own setting now decides: a site with no setting yet is decided by production's `_access` file or the platform default, its first production deploy records a setting, and after that an `_access` file is ignored and the deploy says so. `ankra pages access docs` prints the audience, where it comes from and whether previews stay organisation-only; an audience the platform could not read prints as unknown, never as public. `ankra pages access docs organisation|password|public` sets it within seconds with no redeploy, and opening a site or its previews to everyone asks first (`--yes` skips the question, a run with no terminal needs it). `--previews organisation|site` keeps previews to your organisation or lets them follow the site. In password mode Ankra mints a password and the command prints it once; `--reveal` prints it again, `--rotate` mints a new one and `--password-stdin` sets your own, never as an argument. `deploy --access` sets a site with no setting of its own (creating a new one first) before any file is sent; a site already set to another audience is refused with exit code 8 and nothing is deployed, so a deploy never changes an audience someone chose. Every deploy now prints who can open what it put live, above the address, which stays the last line, and the platform's notices on stderr; `pages get` and `pages list` show the access too. `-o json` and `-o yaml` print the platform's answer. Setting access and `--reveal` need the permission to deploy the site. Needs the platform's site access settings; a platform without them is reported as such and nothing changes.

- **Paid hosted logs from the terminal: `ankra org hosted-logs show|set`.** Hosted logs are included until 31 December 2026. From 1 January 2027 an organisation gets 5 GB of log text a month free, then pays EUR 0.25 per GB, kept 7 days. At the free 5 GB, sending pauses for the rest of the month unless someone with `billing.manage` turns on paid logs with a monthly limit, and a notice goes out at 80% and 100%. `show` prints this month's log text against the free 5 GB, whether sending is paused and why, what the month comes to so far, the setting, and the date pricing starts; before that date nothing is charged. `set --paid --limit <euros>` turns paid logs on up to that limit, `--limit` on its own changes the limit, and `--paid=false` turns them off. Turning them on or changing the limit agrees to a charge, so `set` says what the limit pays for, and that log text the month already sent above the free 5 GB counts toward that charge, and asks first; `--yes` skips the question, and a run with no terminal needs it. Lowering the limit while paid logs are on also says that this month stays capped at the highest limit in effect while they were on in it: a lower limit pauses sending sooner, and caps the months after. Turning them off does not ask. When the platform's answer to a change never arrives, `set` says the change may have been stored and to check with `show`. When billing cannot pay for paid logs yet, the platform's sentence saying what to do is printed as it is, and nothing changes. Reading needs `billing.read`, changing needs `billing.manage`. `-o json` and `-o yaml` print the platform's answer. Needs the platform's paid hosted logs; a platform without them is reported as such and nothing changes.

### Changed

- **`ankra cluster logs-ship status` says when the organisation's hosted logs are paused.** From 1 January 2027, sending pauses for every cluster of an organisation when its free 5 GB of the month is used and paid logs are off, when the month reaches the monthly limit, or when a prepaid organisation has no credit for logs above the free 5 GB. `status` then shows `Paused: yes` with a sentence saying why and what ends the pause, and `enable` no longer says the agent starts sending while it is paused. The cluster's switch is kept. `-o json` gains `paused_reason`, null while nothing pauses them.
- **`ankra org usage` no longer says hosted logs and metrics are included during the pilot.** Managed services still are. Hosted logs are included until 31 December 2026; from 1 January 2027 their bytes line shows what it costs (5 GB of log text a month free, then EUR 0.25 per GB, nothing unless paid logs are on), the lines line reads `priced by bytes`, and a cluster's share reads `priced on the organisation total`. Built-in metrics read `included in every plan`. The help says so, and each marker the table shows is explained under it.

## v0.103.0 - 2026-12-06

### Added

- **`ankra pages usage` shows what your organisation holds in Ankra Pages against its limits.** It prints the live sites and the bytes stored across every site and deployment against the organisation's limits, with the share of each limit used, the most one deployment may hold, and the bytes the organisation's sites served this month. Served bytes are what the Pages edges have reported so far, so they can trail by about a minute, and they show as unknown, not zero, on a platform where no edge reports them. `-o json` prints the platform's answer as it is. Usage is the whole organisation's: a member or a token held to one project is refused with exit code 7.

## v0.102.0 - 2026-12-06

### Added

- **`ankra pipeline get` shows which steps were answered from an earlier result and what that saved.** A step the platform's action cache or a merge train car's proof answered did not run; the run now lists those steps under "Reused results" with the run and step each result came from and how long that step ran, with the total, and `-o json` carries `reused_from_run_id`, `reused_from_run_number`, `reused_from_step_key` and `minutes_saved` on each such step (absent on a step that ran). On a merge train car or main's push run it also lists, per step, whether the planner would reuse a car's result (`would reuse`) or refused and why (`refused: <reason>`); `-o json` carries it as `car_proof`. Nothing is printed for a run with neither, and on a platform older than the fields.

- **`ankra cluster operations list --include-pipeline-steps` lists the Ankra Pipelines steps a CI cluster runs.** The platform now lists only the changes made to a cluster as its operations, and leaves out the steps and workspace cleanups of the pipeline runs a CI cluster hosts, so a cluster that runs CI shows what was done to it rather than hundreds of test steps. Add the flag to see those steps as well, for example while looking into why a CI cluster's runs fail. Without the flag the command sends exactly what it did before.

### Changed

- **`ankra pages deploy` uploads a site too large for one request 16 files at a time instead of 4.** A site over the one-request limits (16 MiB packed, 10 MiB per file or 64 MiB unpacked) is sent file by file, and each upload waits a fraction of a second on the object store, so a site of many small files spent most of its upload waiting. A 452-file, 20 MiB site of new files now deploys in about 38 to 40 s instead of 51 s; the files the organisation already holds are still not sent again, and a site that fits in one request still goes as one archive.

## v0.101.0 - 2026-12-06

### Added
- **`ankra cluster agent ci set --workers auto` has Ankra size a cluster's CI slots from its CI nodes.** The count follows the CPU and memory the nodes CI is placed on have left for pipelines, plus the nodes the cluster's node groups may still add, against what its pipeline steps request, grows as the autoscaler's room grows and shrinks as nodes leave, up to 128. The agent takes each new count without restarting, so auto needs an agent that supports live resize and workers already switched on. `ankra cluster agent ci get` shows the count as `96 (auto)` with what it was worked out from (the bound that decided it, the nodes, the request per step), and `-o json` carries `ci_worker_mode` and `ci_auto_workers`. `--workers <n>` goes back to a fixed count. A platform older than auto workers stores the rest of the write and the command exits non-zero saying so.

- **`ankra pipeline train add <pr> --readd-reason "<why>"` puts back a head the merge train refused to take again.** The platform now refuses to add a pull request at a head that already left the train as `stale_against_main` or `merge_conflict`, or whose car failed there twice, because the same head would only leave again; the error names the departure and says what to do instead (merge the base branch, fix and push). A rerun of the pull request's own run replays the base it was created on, so it passes without proving anything. When the cause is gone without a push, for example the base branch was fixed since or the runs died on infrastructure, `--readd-reason` says so in 10 to 500 characters and the head goes back in; the platform's audit log records the reason. An add without the flag sends exactly what it did before.

### Fixed

- **`ankra credentials transip create` takes the private key as TransIP's control panel copies it, without its BEGIN and END lines.** Pasting the key from the control panel into a file or piping it to `--private-key-stdin` gave only its base64 body, and the command refused it as holding no PEM-encoded key. The command now adds the lines and sends the whole key, labelled as the key it is. A key that is cut short or is not a private key is still refused before anything is sent.
- **`ankra pages rollback <site>` undoes production's last move exactly.** Without `--to` it used to pick the newest ready production deployment older than the one production served, so a second rollback stepped further back instead of undoing the first, and after `promote` or `--to` it could pick a deployment production had never served. The platform now records every move of an alias, and the command asks it to undo the last one: production serves what it served before that move, and a second rollback puts it back. A move made by someone else while the command runs is refused rather than undone. `--to`, the output and the exit codes are unchanged; a site with nothing earlier to return to still says to name a deployment with `--to`.
- **`ankra pipeline train enable --max-cars` takes up to 16.** The merge train tests up to 16 pull requests as one batch, up from 8, and `--max-cars auto` can pick above 8 when few recent pull requests failed on their own work. Needs a platform that carries the matching change; an older platform refuses a number above 8.

## v0.100.0 - 2026-12-05

### Added

- **`ankra cluster managed disconnect <cluster> --provider <provider>` takes a managed Kubernetes cluster out of Ankra and keeps it running at the provider.** It works for a cluster Ankra created and for one you imported, and you can import the cluster again later with `ankra cluster managed import`. The provider keeps charging for the cluster. Until now the CLI could only delete a managed cluster, so keeping it meant the portal. The command asks first; `--yes` skips the question.
- **`ankra application add` registers a Bitbucket Cloud repository as an application.** Run it in a checkout whose remote is on bitbucket.org, over https or ssh, and Ankra creates the application from that workspace and repository, reads it through the organisation's Bitbucket Cloud credential (selected automatically, or named with `--credential`) and builds it on Ankra Pipelines. When the organisation has no Bitbucket Cloud credential, the command says to connect Bitbucket Cloud under Integrations & alerts → Credentials. GitHub repositories are added exactly as before.
- **`ankra org waf project` sets an edge WAF policy and rules for a whole project.** `set <project> --mode block|monitor|off [--sensitivity standard|strict]` gives a project a policy that every zone of the project without one of its own follows, ahead of the organisation zone; a zone's or a hostname's own policy still wins. `inherit <project>` drops it, keeping the project's rules, and `get <project>` shows it. `rules list|add|update|delete <project>` manage rules and exceptions that apply to every hostname of the project's zones, or one with `--hostname`; they are matched after the rules of the zones above and before the zone's own, and a block still wins. `<project>` is a project's id or slug. `ankra org waf get` now says when the policy in effect comes from a project, and `ankra org waf rules list` shows the project's rules. Writes need an organisation admin, a project the organisation does not have exits 3, and like the other `ankra org waf` commands they need the edge WAF on for your organisation.
- **`ankra cluster upgrade rehearse <cluster> <target_version>` rehearses a Kubernetes upgrade on a throwaway copy of the cluster before you run it for real.** Ankra builds a twin of the cluster in its own rehearsal account, never in your organisation and at no charge to it, seeds it from the cluster's last state capture, keeps it from reaching anything outside, upgrades it one minor at a time to the target, checks it after every step, writes a report and tears it down. The cluster itself is not touched. The command first shows the estimate: the versions it will step through, the twin's servers, the expected hours, when the twin is torn down at the latest and what it costs Ankra (`unknown` when a server size has no price, never 0). It then asks before starting; `--yes` answers for you, and without a terminal `--yes` is required. `--reason` is recorded as your organisation's consent to copy the cluster's state, and is required to start; `--estimate-only` starts nothing. Starting needs `clusters.operate` and a member of the organisation: a service account's token cannot consent to one (exit 7). `ankra cluster upgrade rehearsals <cluster>` lists the cluster's rehearsals, `rehearsals get <cluster> <rehearsal_id>` shows one, `rehearsals report <cluster> <rehearsal_id>` prints the report (`-o json` for the record; exit 9 while the rehearsal has not written it yet) and `rehearsals cancel <cluster> <rehearsal_id>` stops one and tears its twin down. None of them show the twin itself. A refused target or a rehearsal already in progress exits 8 with the platform's reason. Rehearsals are behind the `upgrade_rehearsal` feature flag: until it is on for your organisation, every one of these commands exits 3 saying rehearsals are not enabled.
- **`ankra org ci-settings pool add <cluster> --priority <n>` fills one CI cluster first and sends runs to another only when it is full.** A run goes to the highest priority that has a member with a CI worker free, and among the members of that priority to the least loaded by weight, as before; a lower priority takes a run only when every member above it is full. Priorities run from 0 to 100, and a member you give none is at 0, so a pool that sets none places runs exactly as before. Weight could not say this, because an idle member's load is zero whatever its weight. `pool list` adds a Priority column, `ankra org ci-settings get` shows each member's priority, `-o json` and `-o yaml` carry `priority`, and the `pool` help now says a member's load counts the steps its pinned runs still have to run, not only the ones running. It needs a platform that has priorities: an older one stores the rest of the write and ignores the priority, which the command reports with a non-zero exit, and `list` shows `-` for it.

### Fixed

- **`ankra cluster stacks deploy-draft` deploys what a draft-only stack's draft holds.** For a stack that exists only as a draft, the command posted the stack listing's copy of it, and the listing leaves out every member's body: a manifest's content and file path, and an add-on's values and values file. The platform then refused the deploy and kept the draft, or deployed the stack with its files moved to the default paths. The command now reads the draft in full first, as it already did for the draft of a stack that is deployed, and deploys that. A draft that was discarded or deployed since the stack was listed is reported with exit code 3 and nothing is deployed. No flag, exit code or `-o json` key changes.

## v0.99.0 - 2026-12-04

### Added

- **`ankra cluster playground resize <playground> --disk <GB>` grows an Ankra Cloud playground's disk without changing its plan.** A node that runs short of storage, with pods evicted under disk pressure, gets room without moving to a larger plan: Ankra Cloud grows the disk while the playground runs, then restarts its server so the node sees the new size, and nothing on the playground answers for that restart, usually a minute. The disk only grows, a free trial keeps its disk, and Ankra Cloud bills the disk beyond what the plan includes to your Ankra Cloud account. `--size` and `--disk` are one or the other (exit 2 for both, or for a disk of 0 GB or less). A resize to a larger plan with `--size` now grows the disk to the new plan's disk too. It needs a platform and an Ankra Cloud that have the disk growth; an older one refuses it and changes nothing.
- **`ankra pipeline train enable --max-cars auto` and `--side-lanes auto` let the merge train pick its batch size and side lanes itself.** In auto the train sets the number on every pass: `--max-cars` from how often the last 30 pull requests to leave the train failed on their own work, `--side-lanes` from the suspects set aside and the organisation's free run slots. `enable` and `list` print the number in use with `(auto: <reason>)`, and `-o json` carries `max_cars_auto`, `max_cars_reason`, `side_lanes_auto` and `side_lanes_reason`. A number takes a setting out of auto, and a setting whose flag you leave out stays as it is. It needs a platform that has auto; an older one is reported as not storing it, with a non-zero exit.
- Discover static hosting with `ankra pages --help`. The new `ankra-pages` skill shows how to publish a report or newsletter with a public or organisation-only URL and verify access.

### Changed

- **`ankra cluster node-group add --zone` on Hetzner: the help and the `ankra-cloud-clusters` skill now say a group in another location has its own way out.** Since the platform of 4 December 2026, each node of such a group gets a public IPv4 of its own, closed to everything inbound but ICMP, so its internet traffic leaves from its own location instead of through the cluster's. v0.93.0 said these nodes have no public address, which was true of the platform before. The load balancer stays in the cluster's location, so an ingress in the group is still reached through it; nodes created earlier keep going out through the cluster's location until they are replaced.

## v0.98.0 - 2026-12-03

### Added

- **`ankra pipeline train enable --side-lanes <n>` tests a failed car's pull requests alone while the rest of the merge train goes on.** With `n` from 1 to 8, a car run that fails on its own work no longer splits its batch: the train sets aside the pull requests the failure can be, rebuilds the others at once, and tests each suspect alone on the base branch head, up to `n` at once. One that passes alone goes back in the train; one that fails alone leaves as `run_failed`. `0`, the default, keeps the old behaviour, and a value outside 0 to 8 is refused before anything is sent. `enable` and `list` print the setting and `-o json` carries `side_lanes`. It needs a platform that has the setting; an older one is reported as not storing it, with a non-zero exit.

## v0.97.0 - 2026-12-03

### Added

- **`ankra application deploy --set-up-database` installs the PostgreSQL support an application's database needs, and the deploy asks for it when it is missing.** When an application deploys a CloudNativePG database to a cluster that has no CloudNativePG operator, the platform now refuses the deploy before anything is written, instead of accepting it and failing it a moment later. With `--set-up-database`, Ankra first installs the operator on the cluster as the `cloudnative-pg` stack (a pinned chart in `cnpg-system`) and then deploys. Without the flag, at a terminal the command asks whether to install it and deploy; anywhere else it exits 1 naming the flag and installs nothing. It needs a platform that answers this refusal; an older one accepts the deploy and fails it as before.
- **`ankra cost settings` shows and sets the discount of each cloud provider account.** A discount is negotiated per cloud account, and the platform prices each cluster with the discount of the account it is priced through. `ankra cost settings get` now lists every account with its discount and how many clusters it prices, then **Everything else**, the discount of clusters priced through no account. `ankra cost settings set --account-discount "hetzner main=20"` sets one account's discount by its name or id (repeat the flag for several; `"<account>=none"` clears it, so that account's clusters show list price), and the accounts you do not name keep theirs. `ankra cost cluster` says which account a cluster's discount was set for.

### Changed

- **`ankra cost settings set --discount` is the Everything else discount.** It used to apply to every cluster. Since the platform made the discount per provider account, it applies only to clusters priced through no provider account, such as one imported without its account; the help text and `settings get` now say so.

### Fixed

- **`ankra cluster node-group scale` refuses a count outside the group's autoscaling bounds instead of answering "nothing to change".** On a group with autoscaling enabled, a scale above its max or below its min used to be held to the bound by the platform and reported as `already has 6 node(s); nothing to change` with exit 0, without saying the autoscaling max was why. The command now reads the group's bounds first and exits 8, changing nothing, with the bound in the way and the `ankra cluster node-group autoscaling set <cluster> <group> --enabled --max <n>` (or `--min <n>`) command that moves it. When the bounds cannot be read, a warning on stderr says so and the scale is sent for the platform to decide; a newer platform refuses such a count too, and an answer that sets a count other than the one asked for now says so.

## v0.96.0 - 2026-12-03

### Added

- **`ankra org ci-settings set --pull-request-ageing-minutes <0-1440>` and `--run-budget-from-first-dispatch` write the two pipeline settings that could only be changed through the API.** A push to a default branch and a merge train car go first in run admission, the step claim and the agent's job priority; with ageing set, any other run that has waited that many minutes since it was queued goes first with them, the oldest ahead. 0, the default, never ages a run, and ageing only reorders: under `--run-admission capacity` an aged run still waits for room. `--run-budget-from-first-dispatch` counts a run's overall time budget from its first dispatched step instead of its creation, so time spent queued spends none of it; a run nothing ever started still ends 24 hours after it was created, and `=false` counts from creation again. A value outside 0 to 1440 exits 2 before anything is sent. `ankra org ci-settings get` shows both on `Pull request ageing:` and `Run budget counts from:` lines under the run admission, and `-o json` and `-o yaml` carry `ci_pull_request_ageing_minutes` and `ci_run_budget_from_first_dispatch`, which were left out until now. A platform that predates them prints no line, and one that answers a write without storing them is reported with a non-zero exit.

## v0.95.0 - 2026-12-03

### Added

- **`ankra cluster state-snapshots list` lists every etcd state snapshot of a cluster Ankra provisions, newest first.** Each row shows the snapshot's id, when it was captured, what took it (a stop, the power schedule, the routine backup, a capture before a control-plane upgrade or the seed of an upgrade rehearsal), the Kubernetes version it holds and, for a capture before an upgrade, the version the upgrade goes to, its status, its size, where it is kept, and whether `start --restore-snapshot-id` accepts it. VERIFIED says whether the capture was read back from the vault: only the captures before an upgrade and the rehearsal seeds are today, the others read `not read back`. Under the table it says why a captured snapshot is not restorable, and when older snapshots were left out; `--limit` lists up to 200 (50 by default). A trigger or other value a newer platform adds is shown as it is. `-o json` and `-o yaml` print the platform's answer. A cluster Ankra did not provision exits 2, and a platform without the list exits 1 saying so.
- **`ankra pipeline repositories set-automatic-rerun <repository-id> on|off` re-runs a default-branch push run that ended without a verdict on the code.** On, when a push run of the repository's default branch ends because Ankra failed a step, a step never got a CI node, or a step timed out on a starved CI pool, and no step failed on its own work, Ankra re-runs the failed steps by itself, at most twice per commit, and the run's check says a re-run follows, so a deploy that waits on that check keeps waiting instead of failing. A run that failed on its own work, a cancelled run, a pull request's run and a commit with a newer push are left alone. It is off by default. The platform stores the setting today, but its re-run loop is not switched on in production yet, so until it is, `on` re-runs nothing. `ankra pipeline repositories get` prints it on an `Auto re-run:` line and `-o json` carries `automatic_infrastructure_rerun`. It needs a platform that has the setting; an older one refuses the change, and one that answers without storing it is reported with a non-zero exit.
- **`ankra notifications list`, `ankra alerts triggers list` and `ankra alerts delivery` show whether a notification reached its destination, and `ankra alerts destinations` shows each destination's health.** `notifications list` reads your organisation inbox, most recent first, with each notification's severity, kind, cluster, the source that raised it and its state; `--kind`, `--severity` and `--state` take several values, and `--unread`, `--since 24h`, `--search` and `--view` narrow it. `alerts triggers list <alert-id>` lists an alert's firings with the destination each one's notification went to, when it was sent and the receiver's HTTP answer or the platform's error; the Trigger column is the id `acknowledge` and `snooze` take, and a firing a notification route delivered is counted by `alerts delivery`, not on the firing. `alerts delivery` shows, for every notification route and alert, when it last sent, how its last try ended, and how many it sent and failed to send in the last 30 days; each row reads sent, nothing sent since a time, or unknown, and unknown is never read as nothing sent. `alerts destinations list` and `get` add each destination's health (healthy, failing or unknown) and its last failed delivery. `-o json` and `-o yaml` print the platform's answers; `alerts delivery -o json` adds each row's name and its `delivery` state.

### Fixed

- **`ankra org audit-logs list`, `ankra org audit-logs export` and `ankra cluster audit-logs` accept `--outcome cancelled`.** The platform shows an action whose work was stopped before it finished, such as a Kubernetes upgrade someone cancelled, as `cancelled` and filters on it since 2026-12-02, but the CLI refused the value before sending the request. It now sends it, in any case, and still refuses anything else with exit 2.

## v0.94.0 - 2026-12-02

### Added

- **Restrict a bastion's SSH to the platform and private networks with no address of your own, and read the stored policy.** On a Hetzner, OVHcloud, UpCloud or DigitalOcean cluster, `ankra cluster <provider> bastion allowed-ips <cluster> --platform-only` leaves port 22 reachable only from the platform's own egress addresses and private network sources; until now restricting a bastion needed at least one address of yours. `ankra cluster <provider> create --bastion-ssh-restricted` creates the cluster that way. `allowed-ips <cluster>` with no addresses and no flag was an error and now prints the stored policy and changes nothing: the sources the bastion is restricted to, that it is restricted to the platform and private networks only, or that it is reachable from anywhere. `-o json|yaml` prints the policy with `bastion_ssh_restricted` and `configured`. `--platform-only` cannot be combined with `--clear` or with addresses, and a contradicting combination exits 2 (`--clear` with addresses exited 1). It needs a platform that has the restriction: on an older one `--platform-only` refuses with exit 8 and changes nothing, and `create` ignores `--bastion-ssh-restricted`, which `bastion allowed-ips <cluster>` shows.
- **`ankra pipeline train enable` sets which pull requests auto-admit leaves to a person, and what it does with a stale green.** `--auto-admit-excluded-paths <glob,...>`, `--auto-admit-excluded-labels <label,...>` and `--auto-admit-max-changed-files <n>` name the exclusions: auto-admit never adds a pull request that changes an excluded path, carries an excluded label or changes more files than the bound, under any criterion, and you add it yourself with `ankra pipeline train add`. `--auto-admit-excluded-paths-none`, `--auto-admit-excluded-labels-none` and `--auto-admit-max-changed-files-none` clear one each; an empty list is refused. `--auto-admit-stale-green hold|admit` decides about a pull request whose own run passed more than 24 hours ago: `hold`, the default, keeps it out until a newer run passes, and `admit` adds it when every other rule holds and lets its car test it merged onto the base branch. `ankra pipeline train list` prints the exclusions and `admit` when they are set, and shows a pull request left out as `excluded_path`, `excluded_label`, `excluded_size`, `held_unexplained` or `held_expired` with the reason; `-o json` and `-o yaml` carry `auto_admit_excluded_paths`, `auto_admit_excluded_labels`, `auto_admit_max_changed_files` and `auto_admit_stale_green`. A service account token may not change an exclusion or set `admit`. They need a platform that has the settings; an older one is reported as not storing them, with a non-zero exit.
- **`ankra pipeline train enable --auto-admit-max-changed-lines <n>` leaves very large pull requests to a person, counted in lines.** The file bound misses a large change made in a few files; the line bound counts additions plus deletions, as GitHub shows them. Auto-admit never adds a pull request over it, or one whose line count GitHub did not report while the bound is set, under any criterion; you add it yourself with `ankra pipeline train add`, and `ankra pipeline train list` shows it as `excluded_size` with both numbers. `--auto-admit-max-changed-lines-none` removes the bound. `enable` and `list` print it when set, and `-o json` and `-o yaml` carry `auto_admit_max_changed_lines`. A service account token may not change it. It needs a platform that has the bound; an older one is reported as not storing it, with a non-zero exit.
- **`ankra pipeline train enable --tree-verified-cars on|off` holds a merge train car's skipped stages to the exact tree a pull request run tested.** A pipeline can skip stages on a car whose pull requests already passed them (`ankra.merge_train.members_verified`). Off by default, that holds whenever every pull request in the car passed its own run at its head. On, it holds only for a car of one pull request whose own run tested exactly the car's tree, under the same authority; every batch, and a car whose base branch moved since, runs those stages in full. `enable` and `list` print the setting and `-o json` carries `tree_verified_cars`. A service account token may switch it on but not off. It needs a platform that has the setting; an older one is reported as not storing it, with a non-zero exit.

### Fixed

- **`ankra pipeline train enable --help` and `list` describe infrastructure recovery as the platform does it now.** Besides parking a passed car whose own check did not finish, a car whose run gave no verdict is rebuilt three times at once, then every 10 minutes for up to 12 hours, before it leaves as `run_untested`, and no new car is built while at least 3, and at least half, of the organisation's runs of the last 15 minutes ended untested. The help and the `Infrastructure recovery: on` line said only the first.

## v0.93.0 - 2026-12-01

### Added

- **`ankra org ci-settings set --run-admission fixed|shadow|capacity` chooses how queued pipeline runs are admitted.** `fixed` is the default and what happened before: a queued run starts whenever the organisation is under `--max-parallel-runs`. `capacity` keeps that number as a ceiling and also holds a queued run while the organisation's CI clusters have no step capacity left beside the runs already started, so started runs finish before new ones start. A push to a repository's default branch and a merge train car are never held by it, and nothing is held while the organisation has no run in flight. `shadow` starts runs as `fixed` does and counts what `capacity` would have decided, so you can try it first. `ankra org ci-settings get` prints the value on a `Run admission:` line with what it does, and `-o json` carries `ci_run_admission`. A run it holds reads `waiting_on_run_cap` with a sentence naming `ci_run_admission`. It needs a platform that has the setting; an older one refuses the flag passed alone, and with another flag stores that one and is reported as not storing the run admission, with a non-zero exit.
- **`ankra cluster managed ... --provider transip` creates and runs TransIP Kubernetes clusters (closed beta).** `create`, `discover`, `import`, `node-pool add|scale|update|delete`, `upgrade` and `delete` take `--provider transip`. `--location` is the availability zone (`ams0`, `rtm0`), and `--zone` on `create` and `node-pool add` puts a pool in one zone of its own. The AKS disk and spot flags are refused, and so are two zones in one `--zone`. `delete` cancels the cluster at TransIP and needs `--force` for a cluster you imported. `ankra credentials transip create --name <name> --login <login>` stores the key pair, and `ankra credentials transip list` lists them. Create reads the private key from `--private-key-file` or `--private-key-stdin`, never from a flag value, and never prints it, not even when the key itself is given where its path belongs. Before it stores anything it says that the key pair reaches the whole TransIP account, and that TransIP's IP allowlist must let in the addresses Ankra calls from. `ankra delete cluster` on a TransIP cluster now names `ankra cluster managed delete <id> --provider transip` and deletes nothing. The provider is behind the `transip_provider` feature flag. Until it is on for your organisation, the commands answer not found (exit 3), and the credential commands, `create`, `discover` and `import` add that TransIP is in closed beta and not enabled for the organisation.

- **`ankra pipeline outcomes` shows how your pipeline runs concluded over the last 24 hours, 7 days or 30 days.** With no flag it covers every repository you may see (a project's only, for a project-scoped token); `--application` or `--repository` narrows it to one pipeline, and `--window 24h|7d|30d` picks the span (24 hours by default). It prints one line with the runs, each outcome and the share of runs that reached a result and were unsuccessful, then a row per repository, most unsuccessful first, with its 95th-percentile wait to start and run time and what to look at first: a pipeline where no run succeeds, runs that keep timing out, runs Ankra could not run (a platform problem, not your pipeline), or runs waiting long for a CI slot. A share or percentile with nothing to measure says so instead of showing 0. `-o json` and `-o yaml` print the platform's answer with its time buckets. It needs a platform that reports outcomes; an older one exits 3 saying so.
- **`ankra org waf` manages the edge WAF in front of your ankra.cc and hosted DNS hostnames.** `get <zone>` shows a zone's own policy or that it inherits, the policy in effect and the zone it comes from, and every hostname with a policy of its own; `<zone>` is the organisation zone or a cluster zone. `set <zone> --mode block|monitor|off [--sensitivity standard|strict]` gives a zone its own policy, `inherit <zone>` makes a cluster zone follow the organisation zone, and `hostname set|remove <zone> <hostname>` pins one hostname. `rules list|add|update|delete` manage exceptions without turning the WAF off: `--action skip_rules --path /sparql --rule-id 942151` leaves those Core Rule Set rules out on that path only, and `block` and `allow` match on `--path`, `--method` and `--source`. `events <zone>` shows the last seven days of what the WAF blocked, with the rule ids an exception takes. Writes need an organisation admin. A zone the organisation does not host exits 3; a value the platform refuses exits 2 with its reason.
- **`ankra org waf history <zone>` shows who changed a zone's edge WAF and when, newest first.** Each line is one change: the zone's own policy set or made to inherit, a hostname's own policy set or removed, or a rule or exception added, changed or removed, with who made it (the member of your organisation, the Ankra Cloud user, or Ankra) and the setting before and after. `--limit` takes 1 to 200 changes a page (50 by default) and `--cursor` continues from the cursor a page prints; `-o json` and `-o yaml` print the platform's answer. Like the other `ankra org waf` commands it needs the edge WAF on for your organisation, and a zone the organisation does not host exits 3.
- **`ankra cluster managed control-plane <cluster> --tier development|production` moves an Ankra Cloud managed cluster to another control plane tier without recreating it.** Going to development drops the control plane to one replica, so the Kubernetes API is down whenever that replica is; the command asks first, and `--yes` answers for you. It prints the operation to follow. `ankra cluster managed options --provider ankracloud_k8s` lists the tiers with their replicas and monthly fee, marks a tier offered before general availability as early access, and lists the locations, Kubernetes versions and node sizes a create can name (any provider, with `--credential-id` outside Ankra Cloud). `ankra cluster managed status <cluster> --provider <provider>` shows the cluster's status at the provider and, on Ankra Cloud, a Placement section when the control plane is waiting for room to spread its replicas: the state, since when, why, and how the wait is billed. `ankra cluster managed create` now prints the warnings the provider answered the create with, such as credit that runs out soon. A platform that sends none of these fields shows nothing in their place. They need a platform with the control plane tier route; an older one answers the tier change with an error.
- **`ankra cluster operations list` shows a cluster create the provider refused as `refused`, not `failed`.** A create Ankra Cloud declined before it created anything, because the region had no room or does not offer the cluster, now reads `⊘ refused` in the listing, in the detail of one operation and in `operations steps`, so it is not mistaken for a platform fault. The error column still says why and what to do. `-o json` and `-o yaml` keep the recorded status and now carry the execution's `intent`.
- **`ankra cluster agent ci get` lists the CI nodes the platform quarantined.** On a cluster that runs pipeline steps, `get` now ends with the nodes carrying `ankra.io/ci-quarantined` because they did not start pipeline step pods (a sandbox the node could not create, a volume it could not mount), with the reason, since when, and whether the node is being replaced or about to return to rotation. Pipeline steps are kept off such a node and retried on another one. The platform quarantines nodes only for an organisation whose CI node quarantine is on, so on every other cluster the line reads `none`; a node listing that fails says so instead. `-o json` and `-o yaml` are unchanged.
- **`ankra cluster node-group add --zone` pins a Hetzner node group to another location of the cluster's network zone.** On a Hetzner cluster, `--zone fsn1` (or `nbg1`, `hel1` on an `eu-central` network) places the group's servers in that location on the cluster's private network. A location in another network zone is refused with the ones that work. The nodes have no public address, so their internet traffic and the load balancer still go through the cluster's location, and a volume attaches only in the location it was created in. Needs the platform as it is from 30 November 2026; an older platform refuses `--zone` on Hetzner and changes nothing.
- **`ankra pipeline train enable --trusted-head-run on|off` lets the first merge train car merge on its pull request's own run.** It is off by default. On, a car built on the base branch that is exactly its pull request's head, whose own run passed in the last 24 hours under the same pipeline definition, with every other check on the head green, merges on that run instead of waiting for a run of its own. `ankra pipeline train list` shows it as `passed (head_run_reused)` with that run, and `enable` and `list` print the setting; `-o json` carries `trusted_head_run`. It needs a platform that has the setting; an older one is reported as not storing it, with a non-zero exit.

### Fixed

- **A stack change the platform refuses with a conflict says why, instead of calling the cluster unavailable.** `ankra cluster stacks deploy-draft` on a deployed stack, and the commands that change a stack's add-ons, manifests, encrypted values or variables, answered every refusal of status 409 with "cluster is not available", adding that the stack may be pending deletion or the cluster deprovisioned, though none of them means the cluster is gone. A draft Ask Ankra is still changing therefore looked like a deprovisioned cluster. They now print the platform's own reason: the draft is still being changed and nothing was deployed, the stack is pending deletion, an uninstall is still removing the member, a managed service owns it, or the stack is stored as more than one record. The exit code is unchanged.
- **Agents read the `ankra-sops-secrets` skill and the slash commands' descriptions correctly.** The skill's description was not valid YAML, and command descriptions holding a colon (`/ankra-new-cluster`, `/ankra-harden`) were misread, so an assistant could not see what they were for. `ankra skills install` now quotes them. The `ankra-cli` and `ankra-getting-started` skills point to the installer instructions at docs.ankra.ai instead of showing a `curl | sh` line, which the Claude plugin directory flags.

## v0.92.0 - 2026-11-28

### Added

- **`ankra security fix-performance` and `ankra security settings get|set` read the Security Dashboard's numbers, and `ankra security history` without `--cluster` reads the organisation's posture.** `fix-performance` shows, for critical and high issues over the last `--days` (default 90), how many were fixed, the median days to fix, how many within the deadline, how many are open and past it, and the oldest open one; `--daily` lists the days an issue was found or fixed, and with no issue history yet it says time to fix is unknown, not zero. `settings get` shows the organisation's fix deadlines (30 and 90 days until someone sets them), and `settings set --critical-fix-days N --high-fix-days N` changes one or both, keeping the one you leave out. `history` with no `--cluster` now lists the organisation's daily posture the Dashboard draws, where it used to stop with a usage error; with `--cluster` it still lists that cluster's snapshots. Both organisation reads cover the project you act in, with `--all-projects` for the whole organisation, and refuse a window outside 1 to 365 days.
- **`ankra pipeline train enable --infrastructure-recovery on|off` lets the merge train recover from infrastructure outcomes itself.** It is off by default. On, a car that passed but that GitHub will not merge, because the pull request's own required check timed out, was cancelled or never got a CI node, is set aside: it shows as `queued (waiting_for_head_check)` in `ankra pipeline train list`, and the pull requests behind it go on merging. The train re-runs that check once and puts the pull request back at its place when the check passes. The detail names the run and the re-run. A check that failed on the change takes it out (`head_check_failed`). `ankra pipeline train list` and `enable` print the setting, and `-o json` carries `infrastructure_recovery`. It needs a platform that has the setting; an older one is reported as not storing it, with a non-zero exit.

### Fixed

- **`ankra services setup --help` no longer shows an example the platform refuses.** It named `postgresql@1.0.0`, a version a new service can no longer use, so copying it failed. The example now names 1.11.0, and the help says what `--package` with a name alone sets up, that a version older than the oldest one a new service can use is refused (the refusal names that oldest version), that a cluster whose Ankra agent is older than 2.1.1347 or has not reported its version is refused too, and that a service that already runs is not changed. `ankra services packages get --help` shows 1.11.0 as well.

## v0.91.0 - 2026-11-27

### Added

- **`ankra services connect` says which credential the connected application got, and `--credential owner` asks for the shared one.** On a PostgreSQL service that can carry one, Ankra gives a newly connected application a database role of its own: it reads and writes the same tables as before, and disconnecting the application stops the role logging in and removes it. Otherwise the application gets the service's owner credential, shared by every application on it. The command now prints which one it got, and whether a role is still being created. `--credential owner` asks for the shared owner credential instead, and `--credential shared_role` asks for a role and is refused, with the reason, where the service cannot carry one. `ankra services get` shows the credential of every connected application. `-o json` and `-o yaml` carry each consumer's `credential`.

### Fixed

- **`ankra services disconnect --help` no longer says every application shares one credential that is never revoked.** That is still true for an application on the shared owner credential, but an application with a database role of its own has the role stopped and removed when it is disconnected, and needs no password rotation. The help now says the credential line depends on the connection, and the review shows which.

- **The `ankra-app-integrations` skill no longer calls managed services a closed beta.** Since 26 November 2026 every organisation can set them up, so a coding agent reading the skill no longer tells you to ask support first.
- **`ankra cluster agent tolerations --help` no longer says the next agent upgrade drops a toleration set with Helm.** A toleration set with `helm upgrade --set tolerations...` is carried across agent upgrades; what it does not survive is a reinstall from Ankra's install command, and it replaces the tolerations the install set. One added to the agent's Deployment by hand is still undone by the next upgrade.

## v0.90.0 - 2026-11-26

`ankra cluster agent tolerations get|set|clear` lets the Ankra agent run on
nodes you have tainted, for example the only nodes with their own public IP,
on a cluster where Ankra installs the agent: the taints are stored on the
platform and every install, upgrade and re-render Ankra generates adds them to
the agent's own, so they survive upgrades and reinstalls. They take effect on
agent 2.1.1360 and later. These are new commands, so nothing a script relies
on changes: exit codes and the `-o json` of every existing command are the
same.

### Added

- **Let the Ankra agent run on nodes you have tainted: `ankra cluster agent tolerations get|set|clear`.** Until now a toleration for the agent needed Helm access to the cluster: one added to the Deployment by hand is rendered away by the next agent upgrade, one set on the chart's own list replaces the tolerations the install put there, and neither survives a reinstall from Ankra's install command. `set --toleration purpose=db:NoSchedule` stores the taints on the platform and adds them to the ones the agent's Helm release lists, in every install, upgrade and re-render Ankra generates. Repeat `--toleration` for more than one; the list you pass replaces the stored one. A key with no value matches any value, and tolerating a `NoExecute` taint also means the agent is not evicted while the taint is there. Taints Kubernetes puts on nodes that cannot run pods, and the ones the Cluster Autoscaler, Karpenter, Cilium and Ankra put on nodes they remove or prepare, are refused. An online agent new enough to accept the list restarts with it at once, and the command prints the platform's sentence saying what happened. `clear` removes the stored list and asks first, because an agent no node admits stays Pending; `--yes` skips the question. It needs the same permission as `ankra cluster agent resources set`. `-o json` and `-o yaml` print the platform's answer.

## v0.89.0 - 2026-11-25

`ankra cluster provider-status [cluster]` shows the open incidents the
cluster's cloud provider reports on its own status page for the cluster's
region and the zones its machines are in, and says when the status could not
be checked rather than printing an empty list. It is a new command, so
nothing a script relies on changes: exit codes and the `-o json` of every
existing command are the same.

### Added

- **See whether the cloud provider itself reports an outage where a cluster runs: `ankra cluster provider-status [cluster]`.** It lists the open incidents the cluster's provider has on its own public status page for the cluster's region and the zones its machines are in, each with its status, start time, title and link, and whether it matched on a zone or on the region. Ankra never guesses a zone: when a machine has no recorded zone, an incident in a zone of the region matches on the region and says the zone is not recorded. When the status page cannot be read, answers but does not list the cluster's region and zones, or Ankra has none recorded for the cluster, the command says the status could not be checked, so an empty list never reads as "nothing reported". Status pages are read for OVHcloud, UpCloud, DigitalOcean and Scaleway; for a managed Kubernetes cluster the command says Ankra does not read where its nodes run yet. `-o json` and `-o yaml` print the platform's whole answer, with `feed_state` (`ok` or `unknown`).

## v0.88.0 - 2026-11-25

`ankra cluster agent ci set --build-apparmor-profile ankra-managed` lets Ankra
load the rootless builder's AppArmor profile on every node and keep builds on
nodes that have it, and `ankra cluster agent ci get` shows on how many nodes it
is loaded. Creating a self-managed cluster no longer needs
`--ssh-key-credential-id`, `nodes list` shows each node's zone and public IP,
and `ankra credentials get` names the Ankra Cloud account behind a credential.
Nothing a script relies on changes: exit codes are the same, and `-o json` of
`agent ci get` gains fields and loses none.

### Added

- **Let Ankra load the rootless builder's AppArmor profile: `ankra cluster agent ci set --build-apparmor-profile ankra-managed`.** On nodes whose container runtime denies the in-cluster image builder its mount, you no longer have to install an AppArmor profile on every node yourself. With `ankra-managed`, the cluster's agent ships Ankra's profile (`ankra-managed-rootless-buildkit`), loads it on the nodes builds can run on and keeps builds on the nodes where it is loaded. It needs an agent that advertises managed AppArmor support. `ankra cluster agent ci get` then prints `Managed AppArmor:` (advertised, not advertised or not reported) and `Profile loaded on: M of N nodes`, with one line for each node the profile is not loaded on and the agent's reason. `-o json` and `-o yaml` carry `supports_build_apparmor_managed` and `build_apparmor_managed_status`. When the agent cannot honour it, `get` and `set` say so, on stderr for structured output. Pass `--build-apparmor-profile ''` to turn it off.
- **`ankra credentials get` names the Ankra Cloud account an Ankra Cloud credential is connected to.** The detail of an `ankracloud` credential now prints `Ankra Cloud account: demo (01a108f4-…)` and the Ankra organisation that account belongs to, read live from Ankra Cloud with the credential's own token, so finding which account an organisation's credential uses no longer takes the Ankra Cloud console. When the platform cannot read the account it prints `Ankra Cloud account: unknown (<why>)` rather than leaving the line out. `-o json` and `-o yaml` carry `ankra_cloud_account` (`id`, `name`, `organisation`) or `ankra_cloud_account_error`. A role that may read credentials but not reveal them no longer gets only a permission error: `credentials get` shows the credential's name, provider and whether it is usable, with the Ankra Cloud account, and says on stderr that the stored settings need `credentials.reveal`.

### Changed

- **Creating a cluster on OVHcloud, UpCloud, DigitalOcean, Scaleway, Proxmox VE, HPE Morpheus or AWS no longer needs `--ssh-key-credential-id`.** Ankra reaches the servers with the key it generates for each cluster, so a personal key is only for your own shell access. Add one when you want it with `ankra cluster ssh-keys set <cluster> --ssh-key-credential-ids <id>`. Passing `--ssh-key-credential-id` at create still works as before.
- **`ankra cluster <provider> nodes list` shows the zone each node runs in and its public IP.** On OVH and AWS the location is a region that spans several zones, so the list could not say which nodes, or whether the bastion, sat in a zone that was failing. A ZONE column now names the zone the platform recorded, and a PUBLIC_IP column the node's public address. A zone marked `*` is only the one the node group asked for, not confirmed by the provider, and `-` means the platform knows none. `-o json` and `-o yaml` now carry `availability_zone`, `availability_zone_source`, `public_ip` and `kubernetes_version`, and print `provider_status` and `provider_power_state` as null instead of leaving them out. Against a platform that does not report zones yet, the column shows `-`. Exit codes are unchanged.
- **`ankra cluster held-updates --help` says that every running cluster's platform add-on updates wait for you.** It used to say only production clusters, or clusters nobody had confirmed were not production, held them; Ankra now holds them on every running cluster of your organisation, and a new cluster starts on the current versions.
- **`ankra cluster playground status` says what the playground runs on and how long it usually takes to start.** A `Runs on:` line names an Ankra Cloud dev cluster (one server) or Ankra Cloud Kubernetes, and while the playground starts, `Ready in:` gives the platform's usual time for that kind, such as `usually about 2.5 minutes from order`. `-o json` and `-o yaml` carry the platform's `shape` and `expected_ready_seconds`. `ankra cluster playground resize` words what happens for each kind: a dev cluster's server restarts on the new plan, and its help says a playground on Ankra Cloud Kubernetes cannot be resized yet. Both lines are left out when the platform does not say.
- **`ankra security images declared` counts the parts it could not search instead of listing each one.** An organisation with many SOPS-sealed manifests got hundreds of lines after the answer, each sealed manifest twice. The table output now gives one line per cluster, stack and reason with a count, such as `control/control-plane: 38 manifests, sealed keys not searched`. `-o json` still lists every part in `not_searched`.

- **`ankra delete cluster --help` says what it does to an imported cluster.** It is Disconnect cluster: the cluster leaves Ankra, nothing inside it changes, and it works while the agent is offline. `ankra cluster deprovision` is not the way to remove one. The CLI reference had this by hand, and each release removed it again.

## v0.87.0 - 2026-11-23

`ankra security fix-candidates` names the newer tag that fixes an image's
vulnerability, and `ankra security images declared` lists every place an image
is declared. `ankra cluster stacks discard-draft` throws away a stack's pending
draft, and `ankra security report-schedule set` takes `--frequency daily`. `show-draft -o
json` now carries the stack's `lifecycle`, and `ankra cluster backups status`
prints the platform's reason a CloudNativePG stack is not protected. Nothing a
script relies on changes: exit codes are the same, and `-o json` of `show-draft`
and `backups status` gains fields and loses none.

### Added

- **Find the newer tag that fixes an image's vulnerability: `ankra security fix-candidates <image> --cve <CVE-ID>`.** For an image you do not build yourself, such as an add-on's or a third-party image in a manifest, the fix is a newer tag. The command reads the image's registry and what Ankra has already scanned, and names the smallest step that fixes the issue and the newest release, each pinned as `tag@sha256`, then lists every newer tag examined as carrying the fix, still affected or not scanned. A tag nothing Ankra scanned decides is shown as not scanned, never as fixed, and a registry that could not be read is said as the reason no candidate is offered. `--finding <finding-id>` names the vulnerability by its finding instead. It is the same read Ask Ankra makes. `-o json` and `-o yaml` print the platform's whole answer.
- **Find every place an image is declared: `ankra security images declared <image>`.** It lists each stack that declares the image across the clusters you can read, with the member, key path and stored line, how the declaration is changed (a GitOps pull request, a stack draft or an application), and on a cluster with a GitOps repository the file and line to edit. Workloads that run the image without a stack declaring it are listed too. When part of the search could not be read, the answer says what it missed, and an empty list then does not read as "used nowhere". `--cluster` narrows the search and is repeatable. `-o json` and `-o yaml` print the platform's whole answer, with `completeness.is_complete`.
- **Discard a stack's pending draft: `ankra cluster stacks discard-draft <stack name>`.** `show-draft` and `deploy-draft` let you review a draft and ship it from the terminal; nothing let you throw one away, so a clone you reviewed and did not want kept its stack name for a day, and a draft an AI conversation staged stayed deployable after the change was made another way. The command finds the stack the way `show-draft` and `deploy-draft` do, says which draft it is about to discard and asks first; `--yes` skips the question, and a run with no terminal needs it. Nothing on the cluster changes: a deployed stack keeps running as it is, and a stack that exists only as a draft is gone, which frees its name. Ankra keeps a draft an AI conversation is working on or has just written: the command then says so and exits 8 with nothing discarded, and `--force` discards it anyway. A draft that had already ended is reported and exits 0. `-o json` and `-o yaml` print the platform's answer (`success`, `stack_name`, `already_discarded`, `reason`).
- **`ankra security report-schedule set --frequency daily` emails a cluster's security report every day.** Daily joins weekly and monthly; a daily report compares the posture with the day before. `set` still replaces the whole schedule, so pass every `--recipient` again.

### Fixed

- **`ankra cluster stacks show-draft -o json` carries the stack's `lifecycle`.** For a draft read in full, the field was empty, because the draft read does not send it. It now carries the value the stack listing shows (`draft_only`, `deployed_clean` or `deployed_dirty`). A stack with no draft is now refused as having no draft to show, where it said there was no draft to deploy.
- **`ankra cluster backups status` says why a CloudNativePG stack is not protected, and words the unknown backup stack state.** The platform now judges a stack running CloudNativePG databases on whether its backups can actually be taken, and sends a sentence naming what it saw or could not confirm, the databases concerned and what to do. The command dropped that sentence; it now prints it after the table for each stack it applies to (`Why orders is unprotected: ...`), as the platform sent it, and `-o json` and `-o yaml` carry it as `backup_path_detail`. The four reasons behind it show in the Protection column as before: `barman_plugin_not_running` and `archiving_failing` (unprotected), `barman_plugin_unverified` and `archiving_unreported` (unknown). When the backup stack is up but the barman-cloud plugin could not be confirmed running, the header now reads `Backup components: up, but whether its barman-cloud plugin is running could not be confirmed` instead of saying this version of the CLI does not recognise the state. The embedded `ankra-backups` skill lists the new reasons. Exit codes are unchanged.

## v0.86.0 - 2026-11-22

`ankra cluster os-updates get|set|plan|run` reads and chooses a cluster's OS
updates mode, `ankra cluster move --zone` takes `--vault` and names the backup
vault each stack's data moves through, and `ankra application deploy --reset`
hands an input back to the repository default. Two `ankra services` commands are
fixed. Nothing a script relies on changes: a script reading `-o json` of a
service by name gains fields and loses none.

### Added

- **Read and choose a cluster's OS updates mode: `ankra cluster os-updates get|set|plan|run`.** OS updates are automatic (Ankra starts the rolling run in the maintenance window: one node at a time, drained first, back in service before the next) or advisory (nothing is drained or rebooted on its own). `get` shows the mode and why the cluster has it, including the date a non-production cluster in its 14-day notice becomes automatic, the node groups with a mode of their own, the window, the security lag and the last runs. `set --mode automatic|advisory|default` chooses the cluster's mode, and `set --node-group <name> --mode automatic|advisory|inherit` a node group's; the window, cadence and lag flags change when automatic runs may start. `plan` is the dry run. `run` starts the rolling run inside the window, says when the window next opens while it is closed (exit 8), and with `--now` starts at once outside it; it asks first unless `--yes`. The provider is read from the cluster, so the commands work the same on Hetzner, OVH, UpCloud, DigitalOcean, Scaleway, AWS and Ankra Cloud clusters; any other kind exits 2. A refusal by the platform (a run in flight, an unknown node group, a value out of bounds) exits 8 and changes nothing. `ankra cluster <provider> os-patches` is unchanged.
- **`ankra cluster move --zone` takes `--vault` and shows the backup vault each stack's data moves through.** Every data copy of a zone move goes through a backup vault. The plan now names each carried stack's vault and what chose it: `--vault`, the stack's backup policy, or the organisation's only ready vault. When the organisation has several ready vaults and nothing names one, the plan lists that stack's data under not carried and as a warning with the ready vaults, and starting the move is refused until you name one with `--vault <name|id>`. Needs the platform as it is from 22 November 2026.
- **`ankra application deploy --reset <input>` hands an input back to the repository default.** A deployment that keeps its own value for an input (shown as source `override` in `ankra application deployments`) stops keeping it and follows the default in `.ankra/ankra.yaml` from that deploy on, the same as "Use repository default" on the deploy form. The flag is repeatable, for example `--reset memory_limit --reset memory_request`. Naming an input in both `--set` and `--reset` exits 2 before anything is deployed, and the platform refuses a reset of an input that has no default.

### Fixed

- **`ankra services get <name>` shows how each application receives the connection, as `ankra services get <id>` does.** Named by its name, a service was printed without each consumer's delivery, pickup and variables and without the applications being disconnected, in the text output and in `-o json` and `-o yaml` alike. `ankra services connect` and `ankra services disconnect` both end by pointing at `ankra services get <name>` to follow what happens next, so the one read they name showed none of it. A service is now read the same way however it is named, which costs one more request for a name. A script that reads `-o json` of a service by name gains each consumer's `connection_delivery` and the service's `disconnections`. Nothing is removed.
- **`ankra services consumers unbind <id> --revision <n>` removes the binding of an application that was removed from its cluster.** `ankra application remove` leaves the application's consumer binding for that namespace listed, and the platform no longer reads such a binding by id: it answers that the deployment binding is unavailable. The command let only a binding that reads as not found continue to the removal, so this one could not be unbound at all, although the help said it could. It is now removed at the revision `ankra services consumers list --application <application>` shows, and without `--revision` the command says to pass it. Any other failed read still removes nothing.

## v0.85.0 - 2026-11-22

`ankra cluster move` gains a second kind of destination: `--zone` moves an
Ankra Cloud cluster's stacks, data and public traffic to another Ankra Cloud
zone. `--plan` shows what the move would build and carry and writes nothing;
traffic moves only on `--cutover`, and `--rollback` and `--retire` finish it.
It needs the platform as it is from 22 November 2026. Nothing else changes:
`ankra cluster move --organisation` behaves as before, and `--zone` cannot be
combined with it.

### Added

- **Move a cluster to another Ankra Cloud zone: `ankra cluster move <cluster> --zone <zone>`.** `--plan` shows what the move would build and carry and writes nothing: the target cluster's shape, the stacks carried, the data volumes copied with their sizes, what is not carried, and every public hostname with how it is cut over. Without `--plan` the platform builds a twin of the cluster in the zone (or uses an empty cluster named with `--target-cluster`), copies the stacks and their data into it and keeps it in standby while the source goes on serving; `--control-plane-count`, `--control-plane-plan`, `--worker-plan`, `--worker-count`, `--storage-tier` and `--soak-days` override the shape it derives. Traffic moves only when you run `--cutover`, which puts up a maintenance page, takes the final copy and switches traffic. While the move soaks, `--rollback` sends traffic back (writes made on the target since the cutover are not copied back) and `--retire` deprovisions the source, which cannot be undone. `--status` shows the move and its steps, `--wait` follows it until it rests, and every step asks for confirmation unless `--yes` is given. `--zone` and `--organisation` cannot be combined. Needs a platform release that serves zone moves.

## v0.84.0 - 2026-11-21

`ankra services setup` now says before you confirm whether the service will be
backed up: the review's `Backup vault` row names the vault, or reads `none,
this service is not backed up` with the platform's sentence on why and what
changes it. That needs the platform as it is from 21 November 2026; against an
older one the review prints what it printed before. One thing a script can
meet: `ankra services setup --from <name>` now exits 2 and lists the ids when
an active and a retired service share the name, where it used to take the
active one. Every other command, flag and exit code is unchanged; a review's
`-o json` plan gains the key `backups`, and the refusal of a name two services
share now lists each one's state.

### Added

- **`ankra services setup` says before you confirm whether the service will be backed up.** The review's `Backup vault` row now shows the vault whenever the service is backed up, also when you named none and the platform took the organisation's only vault, and it reads `none, this service is not backed up` when it is not, followed by the platform's sentence on why and what changes it. Before, an organisation with one verified backup vault and one with several read the same review, and only the first got backups. `ankra services reviews get` shows the same row, and `-o json` carries it as `backups` (`state`, `reason`, `vault`, `statement`). It needs a platform that says it: against an older one the row is printed as before, only for a vault the plan names.

### Changed

- **A setup the platform no longer confirms because its plan changed says what to do.** When a backup vault is added or removed between the review and the confirmation, the platform refuses to confirm what you reviewed. `ankra services setup` and `ankra services reviews confirm` now add that nothing was set up and that running the setup again shows the current plan, as they already did for a review that expired.

### Fixed

- **`ankra services setup --from <name>` asks for the id when an active and a retired service share the name.** A retired service's backups can be restored too, so once a service has been retired and set up again under its name, `--from <name>` could mean either of them. It took the active one without saying so, and with `--yes` it created the new service from that one's data, which for a service set up a moment ago is an empty database. It now stops before anything is prepared, exits 2 and lists each service of the name with its id and whether it is active or when it was retired: pass the id of the one you mean to `--from`. A name only one service has resolves as before, whatever its state. The other commands are unchanged and still take the active service of a name (`get`, `delete`, `connect`, `disconnect`); where they refuse a name two services share, the list now says each one's state as well.

## v0.83.0 - 2026-11-20

Create a PostgreSQL service from another one's backups with
`ankra services setup <name> --from <service>`, as of a moment you name with
`--at` or the newest point its backups reach. Name the backup vault a service
is backed up into with `--backup-vault`, which an organisation with more than
one verified vault needs to get backups at all. Connect one more application to
a service that already runs with `ankra services connect`. All three need the
platform as it is from 20 November 2026. Every other command, flag, exit code
and `-o json` key is unchanged; `ankra cluster stacks restore-points delete`
prints one full stop where it printed two.

### Added

- **Create a PostgreSQL service from another one's backups: `ankra services setup <name> --from <service>`.** The new service starts with the other service's data as of `--at`, a time in RFC 3339, or as of the newest point its backups reach when `--at` is left out. The other service is not changed, and it can be retired or on a cluster that no longer exists as long as its backups are kept. The review names the source and the moment before anything is set up, and the platform refuses a moment outside the window it can confirm from the backups. The new service starts with no applications, so `--consumer` is refused with `--from`. `ankra services reviews get` and `confirm` show the source of a stored review when the platform reports it. Against a platform that cannot do this yet, the command stops with exit 8 and sets nothing up, where confirming would have created an empty service. Needs a platform release that creates a service from another service's backups.
- **Name the backup vault a service is backed up into: `ankra services setup --backup-vault <name>`.** An organisation with more than one verified backup vault got its PostgreSQL service without backups, because the platform does not choose between vaults. `--backup-vault` takes the vault's name from `ankra backup vaults list`. The review names the vault before anything is set up, and `ankra services reviews get` and `confirm` show it when the platform reports it. A service created with `--from` is always backed up into the vault that holds the other service's backups, so there the flag is accepted only when it names that vault. Against a platform that cannot name a vault yet, the command stops with exit 8 and sets nothing up. Needs a platform release that serves it.
- **Connect one more application to a service that already runs: `ankra services connect <service> --consumer <id>`.** Until now an application could only be connected when the service was set up. `--consumer` is the binding of the application's namespace from `ankra services consumers bind`, on the service's own cluster. The service is not redeployed and nothing restarts: the application receives the connection as every other consumer does, and `ankra services get` shows its pickup. `-o json|yaml` prints the service as it reads afterwards. A retired service is refused with exit 8 before anything is sent.

### Fixed

- **`ankra cluster stacks restore-points delete` ends its sentence once.** When the objects of a deleted restore point stay in the bucket, the line that says why no longer ends the platform's reason with two full stops.

## v0.82.0 - 2026-11-20

Keep the searches saved for an application's Logs page from the terminal with
`ankra application log-searches`: list them, save a new one, replace one or
remove one. Clear one pipeline cache with `ankra pipeline caches clear`, so the
next run that uses it fills it again. `ankra delete cluster` and
`ankra cluster agent token --generate` now warn before they cut off a running
agent, and `--generate` then asks first: a run with no terminal needs the new
`--yes`, or it exits 2 with nothing generated. Every other command, flag, exit
code and `-o json` key is unchanged; `--generate -o json` gains
`previous_token_valid_until` when Ankra keeps the previous token valid for a
while.

### Added

- **`ankra application log-searches` lists, saves, replaces and removes the searches saved for an application's Logs.** These are the searches in the Logs page's "Saved searches" menu, shared with everyone who can read the application. `list` shows each search's name, what it looks for in words, who saved it and when; a search whose stored query the platform no longer accepts is listed and says so, and `-o json` and `-o yaml` print the platform's answer as it was sent. `save` and `replace` take the query as flags (`--text`, `--level`, `--copy`, `--filter`, `--last`, `--from`, `--to`) or as a whole document with `--file`, and a search is named by its name or its id. `remove` asks first. A refused name or query prints the platform's own sentence and exits 2; a search that is not there exits 3.
- **Clear one pipeline cache from the CLI: `ankra pipeline caches clear --path <mount path> [--trust default_branch|branch]`.** It takes the cache at that mount path out of use, for an application (`--application`) or a pipeline repository (`--repository`): no new run restores its archives or mounts its volumes, so the next run fills it again. Leave `--trust` out to clear both scopes. It asks first (`--yes` skips the question) and then says what was cleared: the archives and their size, the volumes, and the moment before which the platform does not delete a cleared volume. A cache with nothing left to clear says so and exits 0. A refusal prints the platform's sentence: exit 3 when the repository is not found or the application has no pipeline, 7 without the `pipelines.operate` permission, and 8 when runs kept starting with the cache while it was being cleared, so nothing was cleared. `-o json` and `-o yaml` print the platform's answer as it was sent.

### Changed

- **`ankra delete cluster` and `ankra cluster agent token --generate` warn before they cut off a running agent.** When the cluster's agent is connected, or checked in within the last 15 minutes, both say so on stderr. Deleting the cluster leaves that agent calling Ankra and being refused until it is uninstalled from the cluster, and a new token replaces the one it uses. `delete cluster` prints the warning above its usual prompt (`--force` still skips the prompt). `--generate` now asks first in that case: answer with the new `--yes`, which a run with no terminal needs, or it exits 2 with nothing generated. When Ankra keeps the previous token valid for a while, `--generate` says until when, and `-o json` carries it as `previous_token_valid_until`. When the agent cannot be read, both say that whether one would be cut off is not known. A cluster with no running agent behaves as before.

## v0.81.0 - 2026-11-20

See what each environment of an application costs, and what each rate is made
of, with `ankra cost object application`. `ankra application backups` says what
each deployment's backups keep, and its `-o json` and `-o yaml` now print the
platform's answer as it was sent: each deployment gains a `keeping` key, null
for a deployment whose stack does not exist yet, so a script that rejects
unknown keys has to accept it. Nothing is removed: every existing command,
flag, exit code and `-o json` key is unchanged.

### Added

- **`ankra cost object application` shows the cost of each environment and what its rate is made of.** Under the namespaces, each environment now has its monthly rate and a row for each part of it: workloads, database instances, storage and backups. A rate that is partial or unknown says why in words. A row that is part of the rate but has no amount of its own says "not known", and what no row explains gets its own line. Backups say "not priced" and are not added to the rate. Rows, environments and spend the platform cut short each get a line. Every existing line, column, `-o json` key and exit code is unchanged, and a platform that does not send the block prints what it printed before.

### Fixed

- **`ankra application backups` says what each deployment's backups keep.** Under each deployment it now prints since when it is backed up, how long backups are kept (or that everything is kept, or that the stack has no backup policy), how many are kept now and the oldest of them. A value Ankra could not read is said as not read, never as none or zero. The platform already sent this as each deployment's `keeping` block and the command dropped it, from `-o json` and `-o yaml` too: both now print the platform's answer as it was sent, so a null stays null, a field the platform did not send stays out, and a field this release does not know yet is passed through.

## v0.80.0 - 2026-11-20

Inspect every recorded preserved-file difference with `--all`, and refuse a
preserved-file decision when complete matching metadata cannot be read. The
platform serving complete diff pages is required; default preview output and
secret masking are unchanged. Also adds application alert management, saved
Overview layouts and per-environment provenance checks, and fixes MariaDB11
exports.

### Added

- **`ankra cluster agent ci get` says where a run's workspace is kept.** A new line, `Run workspaces`, names where a new pipeline run's workspace comes from on the cluster: the storage class set for pipelines, the cluster's default StorageClass, or the disk of each run's node on a cluster with no StorageClass that creates volumes. When such a cluster's agent is too old to use the nodes' disks, the output says so and says to upgrade the agent. `Node-local storage` says whether the agent advertises it, and `-o json` carries `ci_storage_class_effective`, `ci_node_local_storage` and `supports_node_local_storage`.
- **Set an application's alerts from the CLI: `ankra application alerts list|create|update|delete`.** An application alert watches one environment and fires when the share of failed requests, the 95th percentile response time or the container restarts stay above a threshold for the minutes you choose, and sends to up to five of your alert destinations. `list` shows each alert's state as the platform reports it (firing since when, ok, unknown and why, not evaluated yet, or off), and the organisation alert rules that also watch the environment. `delete` names the alert and asks first; `--yes` skips the question.
- **Show and change an application's Overview layout from the CLI: `ankra application overview-layout show|versions|save|put-back|use-ankra`.** `show` says whether the Overview shows Ankra's own layout or a version the team saved, with who saved it and when and its cards in page order; `--content` prints the layout to edit. `save --file` saves a new version, `put-back` puts an earlier one back and `use-ankra` returns to Ankra's layout; each names the version it was made on with `--base`, and when the Overview changed since, nothing changes and the command says what it shows now.
- **See the last provenance check of each environment, and check one environment now: `ankra application provenance checks` and `ankra application provenance verify --environment`.** `checks` prints one row for each installation of each environment: when it was last checked, who asked, the tag and the answer. An answer is verified, did not pass (with why), could not be checked (with why) or never checked, and never one said as another. `verify --environment production` checks what each installation of that environment runs and keeps each check; `verify --image` is unchanged.

### Fixed

- **Read every recorded preserved-file difference with `ankra cluster gitops preserved show <path> --all`.** The default remains the 50-change preview. Complete inspection follows bounded pages, preserves secret masking and role checks, and returns no partial result if the file, rules or reveal permission changes. JSON and YAML contain structural metadata only. Resolving a truncated preview now reads the complete matching snapshot before confirmation, including with `--yes`; an incomplete or changed snapshot prevents the write. Requires a platform release that serves complete diff pages.

- **`ankra migrate export` and `ankra migrate up` work with MariaDB 11 images.** The official `mariadb:11` image ships only `mariadb` and `mariadb-dump`, not `mysql` and `mysqldump`, so the export stopped at its first step with `mysql: not found`. The export now uses `mariadb` and `mariadb-dump` when the database container has them, and `mysql` and `mysqldump` otherwise. The dump still carries stored procedures, functions, triggers and events.
- **The bundled skills name `ankra cluster connect`.** `ankra-getting-started`, `ankra-cli` and `ankra-import-cluster` sent an assistant to an ImportCluster file to connect a cluster that already runs, even when there was nothing to declare on it. They now give `ankra cluster connect <name>` for that case, with the exit code a taken name gets, and keep the file for when stacks, add-ons or a GitOps repository go in with it. `ankra skills install` installs the updated skills.

## v0.79.0 - 2026-11-18

Connect a cluster you already run with one command: `ankra cluster connect
<name>` registers it and prints the command that installs the Ankra agent.
`ankra security remediations list` now lists batched fixes without
`--application`, and those rows have `finding_id` null in `-o json`: a script
that reads `finding_id` from the list has to accept null and read
`finding_ids` on those rows. Nothing is removed: every existing command, flag,
exit code and `-o json` key is unchanged.

### Added

- **Connect a cluster you already run with one command: `ankra cluster connect <name>`.** The command registers the cluster and prints the one Helm command that installs the Ankra agent, which connects the cluster to your organisation. Until now the only way to do this from the CLI was to write an ImportCluster file and run `ankra cluster apply -f <file> --wait`, while the portal's "Connect a cluster" page asks for nothing but a name. `--environment` says what the cluster is for and `--description` describes it; `-o json|yaml` prints `cluster_id`, `name` and `install_command` for a script. A name another cluster in the organisation already has is refused with exit 8 and nothing is changed, because the same request would otherwise update that cluster. That holds for a cluster created while the command is running as well: the command asks the platform to create only, and the platform refuses the name instead of updating that cluster. The refusal says to choose another name to connect a different cluster, and names the command that prints the install command for a cluster you already registered. A connect the platform does not answer within `--timeout` exits 5 and says how to check whether the cluster was registered. The printed command carries the cluster's agent token, so treat it as a credential. `ankra cluster import <name>` is the same command. `ankra cluster apply` is unchanged and is still how you declare Stacks, add-ons or a GitOps repository on a cluster.

### Fixed

- **`ankra security remediations list` shows batched fixes.** A pull request that fixes several of one application's findings at once, such as a base-image fix or a dependency bump, is now listed as one row, as the portal's Security > Fix activity lists it. Before, the command showed such runs only with `--application`. The columns and `-o json` keys are unchanged: a batched run has `finding_id` null and every finding it fixes in `finding_ids`, and `--finding` also matches a batched run that fixes that finding among others. The list is still the newest runs first, at most 100 (or `--limit`), so with batched runs in it an older run of one finding can fall past the end.
- **`ankra cluster <provider> os-patches policy set` help says what `--enable` and `--disable` do.** It said they turn the rolling OS patch policy on and off, and that turning it off removes the node OS update hold from every host. Since OS updates modes, `--enable` chooses the automatic mode for the cluster and `--disable` the advisory mode: the control planes, the bastion and every node group without a mode of its own become advisory and lose the hold, a node group set to automatic stays automatic and keeps it, the daily dry run goes on, and a person can still start a run. The help also says that clearing the mode, or giving a node group its own, is done through the API or Ankra's AI. The `os-patches` and `os-patches node-policy` help use the same words: the hold applies where OS updates are automatic, and writing it by hand is refused unless the cluster's OS updates are automatic. Help text only: the flags send what they sent before.
- **`ankra pipeline repositories connect --cluster` takes a cluster name.** It took only an id, so `--cluster mac-mini` was refused with "Cluster not found in this organisation"; it now looks the name up the way `ankra pipeline repositories set-cluster` does, and a name no cluster has fails with exit 3 before anything is connected. The bundled `ankra-cicd` and `ankra-ship` skills also stop listing `runs_on.arch` as a protected section: the platform treats it as a build target a pull request may change. `ankra-cicd` gains two troubleshooting rows, for an image with no build for the CI cluster's architecture and for a `runs_on.arch` no node in the cluster has.
- **`ankra org ci-settings pool remove` takes out the organisation's pipeline cluster too.** Removing the primary used to only drop its weight and leave it the primary. The platform now takes it out like any other member and makes the next member the primary, preferring one whose agent runs pipeline steps; removing the last CI cluster leaves the organisation with no pipeline cluster. The help says so. The command sends what it sent before.
- **`ankra pipeline environments` help says test environments are in closed beta.** They are built on Ankra Cloud, which has to be on for the organisation; Ankra support turns it on.

## v0.78.1 - 2026-11-16

Help text only. No command, flag, exit code or output key changes.

### Fixed

- **Every id in a help example is made up.** Examples on about forty commands showed ids that had been pasted from live output instead of example values. All of them are replaced with ids of one recognisable made-up form (`0b7c4d1e-5f6a-4b8c-9d0e-1f2a3b4c5d6e` and its variants), in `--help`, in the generated reference, in `docs/github-actions-oidc.md` and in the tests that used the same ids. A test now fails the build when a command file carries any other id.

## v0.78.0 - 2026-11-16

Rename a cluster in place, mint and revoke alert ingest credentials, and turn
CI playgrounds off or choose how long an idle one is kept, all from the
terminal. Help and output text is corrected where it described behaviour the
platform no longer has. Nothing is removed: every existing command, flag, exit
code and `-o json` key is unchanged, so scripts need no change.

### Added

- **Turn CI playgrounds off, and choose how long an idle one is kept: `ankra org ci-settings set --auto-playground` and `--playground-idle-minutes`.** When no node of the organisation's pipeline cluster can hold a run's largest step, Ankra moves the run to a short-lived CI playground on Ankra Cloud instead of failing it. That is on by default; `--auto-playground=false` keeps every run on the pipeline cluster. A CI playground on a paid plan is billed for the time it exists and is torn down once it has been idle for `--playground-idle-minutes` (5 by default, 0 to 1440). Only the flags you pass are written. `ankra org ci-settings get` shows both settings, and `-o json` adds them as `ci_auto_playground` and `ci_playground_idle_minutes`; a platform that does not report them leaves the lines and keys out.
- **Mint and revoke alert ingest credentials from the terminal.** `ankra alerts ingest-credentials create --name <name> [--cluster <name-or-id>] [--scope cluster|platform|mixed]` mints the credential an external Alertmanager or log monitor delivers alerts into Ankra with, and prints its id, the webhook URL to post to (`<platform>/webhooks/alerts/<id>`) and the token, which is shown that once. `--token-file <path>` writes the token to a new file with mode 0600 and keeps it out of the output, `-o json` included, so automation never prints the secret. `ankra alerts ingest-credentials delete <id>` revokes a credential; it asks first, and `--yes` skips the question. `ankra alerts ingest-credentials list` now takes `-o json` and `-o yaml`.
- **Rename a cluster: `ankra cluster rename <cluster> <new-name>`.** The cluster keeps running as it is: nothing is rebuilt or replaced, and its id does not change. The portal, the cluster list, `ankra` commands and Ankra AI use the new name. Server names, hostnames and Kubernetes node names keep the old name, because a running node cannot change its name, and so do the cluster's DNS zone and its GitOps directory. Kubeconfig contexts, API tokens, kube tokens and access grants are tied to the cluster id and keep working; `ankra cluster kubeconfig add <new-name>` adds a context under the new name. An ImportCluster file that still says the old `metadata.name` is refused by `ankra cluster apply` with a message naming the new name, so it never creates a second cluster. Change `metadata.name`, or apply with `--cluster <new-name>`. The cluster chosen with `ankra cluster select` follows the rename. A cluster synced with a connected GitOps repository, and an Ankra Cloud cluster, cannot be renamed yet; the platform refuses and changes nothing. Needs a platform release that serves the rename.

### Changed

- **Help shows `[=true|false]` after every boolean flag.** The flag library the CLI is built on now prints it, on `--help` itself too, to say that a boolean flag can be given as `--flag`, `--flag=true` or `--flag=false`. All three forms worked before and work the same now; only the help text differs.

### Fixed

- **Help and output text says what the platform does.** Several help texts and messages described behaviour the platform no longer has, among them the MCP write confirmation, how an unpinned API token picks its project, the UpCloud network range and Proxmox VE template defaults, the volumes a deprovision deletes, the thirteen display currencies `ankra cost settings set --currency` takes, and the playground's sizes, budget and billing. They now match what happens. Examples in help use neutral names. No command, flag, exit code or `-o json` key changes.
- **Starting a cluster no longer says it "starts fresh" when its control plane was kept.** After a control plane restore, a start that only brought parked workers back printed "no captured snapshot to restore; the cluster starts fresh", which read as data loss. The `start` commands now print the platform's own sentence about what happens to the cluster's state, and against a platform that sends none they say only that no state snapshot is restored.
- **A flag's help names its value in one word again.** About twenty flags printed a command as the name of their value, for example `--kubernetes-version ankra cluster kubeadm-versions` on the provider `create` commands, `--node ankra cluster proxmox hosts`, `--size ankra cluster playground plans` and `--values -` on `ankra cluster addons upgrade`, because the phrase their help quotes was read as the value's name. They print `--kubernetes-version string` and so on again, and the sentence keeps the command in plain quotes. Only help text changes: the flags take the same values.

## v0.77.0 - 2026-11-13

Security fixes, cost rate cards and waste cleanup, and ticket assignment,
planning and tracker sync come to the terminal, and onboarding opens with the
real Ankra logo in terminals that can show pictures. Membership and
organisation commands run under `--token` or `ANKRA_API_TOKEN` now act on the
token's own organisation. Nothing is removed: every existing command, flag,
exit code and `-o json` key is unchanged, so scripts need no change.

### Added

- **Start and follow security fixes from the terminal.** `ankra security remediations start <finding-id>` opens or reuses the fix pull request in every application repository a finding affects and follows each to a rescan; `remediations list|get|cancel` read and stop the runs. A run reads `verified` only once every affected cluster was rescanned clean, and `uncertain` never means clean. `ankra security finding rebuild-plan <finding-id>` shows the base-image bumps a finding would get without opening anything, and `finding rebuild` opens the pull requests alone. `ankra security code-dispositions list|create|preview|revoke` record a reviewed Semgrep or Checkov finding as a false positive or an accepted risk, so the image gate stops blocking on it. Every write asks first; `--yes` skips the question.
- **Rate cards, waste cleanup and a what-if estimate for cost.** `ankra cost rate-cards list|set|delete` state what private capacity costs per vCPU, GB of memory and GB of storage, for one credential or as the organisation's fallback card. `ankra cost waste resolve <finding-id>` starts the cleanup of one cloud-waste finding and `resolve-batch` of up to 100, with `--consent` for what cannot be recovered; `ankra cost waste resolved` totals what the cleanup saved. `ankra cost estimate <cluster>` prices what a cluster runs today, and with `--draft-file` a different set of node groups beside it.
- **Assign tickets, plan them and sync them to a tracker.** `ankra tickets assign` gives a ticket to an agent or a member, `ankra tickets plan draft|review` records a plan and approves it or asks for changes, and `ankra tickets workspace` attaches an AI workspace. `ankra tickets sync connections list|get|create|update|delete` manage the connections that mirror tickets to Jira, Linear or a webhook, and `ankra tickets sync destinations` lists the teams a tracker key can file into. A tracker credential is never an argument: pipe it with `--secret-stdin` or type it at a hidden prompt, and it is never printed back.
- **Registry connection checks, rotation status, the learned AI profile and what Ankra did on its own.** `ankra registry connections discover|verify` check what a stored admin credential can do on a registry of your own before Ankra makes robots there, and exit 1 when the registry refuses. `ankra credentials propagation <credential>` shows which clusters serve a rotated credential's new value and whether the old one is safe to revoke. `ankra ai memories profile get|set|reset` read, correct or clear what the assistant learned about how you work, and switch learning off. `ankra application autonomy actions` lists what Ankra did unasked across every application.
- **Onboarding opens with the Ankra logo.** In Ghostty, kitty and WezTerm, `ankra onboard` and the installer now show the real Ankra logo as a picture, white on a dark theme and black on a light one. Other terminals, iTerm2 among them (it asks before showing a picture), and anything inside tmux or screen, get the name in letter-spaced capitals instead of the old ASCII "Ankra".

### Fixed

- **A secret piped with `--secret-stdin`, `--value-stdin` or `helm credentials --password-stdin` is stored exactly as piped.** Every trailing newline used to be stripped, so a secret that ends in one (a PEM key, a token with a deliberate trailing newline) was stored altered without a word and then failed to authenticate. Only the one newline a pipe or heredoc adds (LF or CRLF) is dropped now. These flags also refuse a terminal on stdin with exit 2, where the secret would have shown on screen as it was typed (leave the flag out for the hidden prompt), and refuse input that is not valid UTF-8, which the request would have changed on the way.
- **Membership changes made with `--token` or `ANKRA_API_TOKEN` land in the token's own organisation.** `ankra org invite`, `org remove`, `org assign` and `org member role` used to act in the organisation saved by `ankra org switch` even when the token came from `--token` or `ANKRA_API_TOKEN`, while every other command ignores that saved selection for such a token. A service account or CI token with a stale selection on the machine could invite, remove or re-role members of an organisation nobody named. They now act in the token's own organisation, or the one `--org`/`ANKRA_ORG` names; the saved `ankra login` behaves as before. `org assign` also looks up a `--scope-id` cluster or project in the organisation it writes the assignment to, so the id can no longer come from one organisation and the assignment land in another. The other places that name the organisation in scope follow the same rule: `ankra credentials delete`, the `--org` that `cluster kubeconfig add` pins for a bare cluster id, the organisation `project switch` records with the saved project, and the service account names in the cluster access listings.
- **Commands that name or show your organisation agree with the token too.** Under `--token` or `ANKRA_API_TOKEN`, `ankra org current` and `ankra login status` reported the saved selection as the organisation (source `local`), `ankra org members` without an argument listed the saved selection's members, and `ankra application ship` announced and checked the cluster against the saved selection, so a ship to the token's own organisation could be refused as a mismatch. They now use the token's own organisation, or the one `--org`/`ANKRA_ORG` names, and `org current`/`login status` report its source as `token` (also in `-o json`). `ankra onboard` follows the same rule when it runs on such a token, and keeps the saved selection for the saved login. The billing link after a billing refusal and the organisation a "cluster not found" error names no longer point at the saved selection for such a token either.

## v0.76.0 - 2026-11-12

### Added

- **Accept a CVE for a whole namespace: `ankra security dispositions create --scope namespace`.** The new scope covers the vulnerability in every workload of the occurrence's namespace on its cluster, so an accepted risk in your own application (a transitive dependency's CVE, for example) keeps holding after the next rollout and the next image build. `--scope workload` now pins a Deployment rather than the ReplicaSet the scanner reported, so it survives rollouts too; `--scope image` still pins one digest and lapses on the next build. The dispositions list shows a namespace policy as `namespace <name> on cluster <id>`.

### Fixed

- **`ankra cluster addons upgrade` keeps the operation id when the commit back to Git is deferred.** When the platform saves and applies an upgrade but defers its commit to Git (for example while the cluster's GitOps sync is held), the platform now returns the upgrade's operation id. The CLI passes it on as `operation_id` in `-o json` output, the same as for an ordinary upgrade, so a release script that waits on the operation keeps going instead of stopping at that add-on.

## v0.75.0 - 2026-11-11

This release takes a new user from nothing to a working setup with one line:
`curl -fsSL https://ankra.ai/install | sh` (on Windows, `irm https://ankra.ai/install.ps1 | iex`)
installs the CLI and runs the new `ankra onboard`, which signs the user up or in through the
browser, picks the organisation, offers a free playground cluster and sets up the coding agents
on the machine. A coding agent can drive the same steps with `ankra onboard --json`. The install
script is now POSIX `sh`, never asks a question or uses `sudo`, and refuses a release it cannot
verify. Every portal link the CLI prints or returns now opens the web app under `/next`. No
command, flag or exit code is removed or changed.

### Added

- **One line from nothing to a working setup: `curl -fsSL https://ankra.ai/install | sh`.** The install script now runs `ankra onboard` once the CLI is in place, so a new user signs up and a returning user signs in through the browser without a second command. On Windows the same is `irm https://ankra.ai/install.ps1 | iex`: a new PowerShell script, published with each release next to `install.sh`, that verifies the checksum, installs `ankra.exe` into `%LOCALAPPDATA%\Programs\ankra` and adds it to the user `PATH`. Skip the onboarding with `sh -s -- --no-onboard` (or `ANKRA_NO_ONBOARD=1`).
- **`ankra onboard` sets up only what an account still needs.** It signs you up or in through the browser, picks the organisation (asking when there are several), offers a free playground cluster when the organisation has none and waits for it to be ready, and installs the Ankra skills for the coding agents on the machine (and offers the MCP connection to Claude Code). Run again, it skips every step that is already done. `--signup` and `--login` answer the account question up front, `--yes` accepts the playground and skills offers (connecting Claude Code, which creates a token, is only done when you answer yes at a terminal), and `--no-playground` and `--no-agent-setup` skip them.
- **Coding agents can onboard a user.** `ankra onboard --json` prints one JSON event per step (`login_url`, `signed_in`, `organisation`, `playground_offer`, `playground_status`, `agent_setup`, `done`, `error` and others), each with an `instruction` saying what to tell or ask the user and, when there is one, the `next_command` to run. Without a terminal it never prompts: it prints the sign-in link and exits, and `ankra onboard --wait --json` collects the session once the user has approved it. The pending sign-in is kept in `~/.ankra/onboard-login.json` (readable only by you), so rerunning the command hands out the same link until it expires instead of breaking the one the user already opened; `--new` starts over, and a link that expires before it is approved exits 5.
- **`ankra login --signup` and a code to compare.** `ankra login --signup` opens the sign-up page for a new account. On a platform that issues one, `ankra login` and `ankra onboard` print a short code that the browser shows too, so you can check the approval page belongs to your terminal.

### Changed

- **The install script never asks and never uses `sudo`.** It is now POSIX `sh`, so `curl ... | sh` works where `sh` is dash (Debian, Ubuntu). It installs next to an `ankra` you already have when it can write there, else into `/usr/local/bin` when that is writable, else into `~/.ankra/bin`, which it adds to `PATH` in your shell's startup files inside a block marked `ankra installer` (a rerun replaces the block rather than adding another) and links from `~/.local/bin/ankra`. It replaces the binary atomically, names an older copy elsewhere on `PATH` that would run instead, and leaves a Homebrew-managed `ankra` alone. `--install-dir`, `--no-modify-path` and `--version` (and `ANKRA_INSTALL_DIR`, `ANKRA_NO_MODIFY_PATH`, `ANKRA_VERSION`) adjust it.
- **The install script refuses a release it cannot verify.** A missing or malformed `.sha256` file used to be a warning and the binary was installed anyway; now the script stops without installing, as it already did on a mismatch.
- **Every portal link the CLI prints or returns opens the web app under `/next`.** The
  classic portal pages at the root of the platform (`/organisation/...`) are being retired,
  so the links pointed at pages that are going away. `portal_url` in `ankra cluster list`,
  `cluster info`, `cluster stacks list`, `cluster manifests list` and `cluster addons list`
  (`-o json|yaml` and the detail views), the "View it in the UI" line after a cluster
  create or import, the drafts link after `ankra cluster draft`, the billing hint after a
  billing refusal, the terminal link `ankra cluster debug create` prints, the page
  `ankra profile auth open` opens, and the links in `ankra openclaw handoff` and the skill
  `ankra openclaw skill` writes now all open `/next`: a cluster's overview is
  `/next/clusters/<id>`, a stack `/next/clusters/<id>/stacks/<name>`, a manifest or add-on
  in its stack that stack with `?member=<name>&kind=manifest|addon` (the member is selected
  in the editor), an add-on's page `/next/clusters/<id>/addons/<name>?namespace=<ns>`, a
  debug pod's terminal `/next/clusters/<id>/kubernetes/pods/<ns>/<pod>?view=exec` (now a
  full address rather than a path), billing `/next/organisation/billing?org=<id>`, profile
  authentication `/next/account/security` and the AI agents page `/next/ai/agent-runs`.
  The `?org=` and `?project=` a link carried are kept, and the API address the CLI talks
  to is unchanged.

### Fixed

- **The install script no longer stops at a question nobody can answer.** Run through a pipe with `ankra` already installed, it asked "Do you want to reinstall?" and read the answer from the script itself, so `curl ... | bash` ended without installing. It now reinstalls without asking.

## v0.74.0 - 2026-11-11

This release moves one key of a Secret running in a cluster into an organisation secret
without the value leaving the platform (`ankra secrets adopt`), rolls an application back to
an image tag it ran before (`ankra application rollback`), defines and controls the
organisation's AI agents (`ankra ai tasks`) and reviews the plans a chat proposes
(`ankra chat plans`). It reaches saved canvases, the pipeline approvals inbox and policy,
add-on definitions, security evidence, the credentials managed services take, a cluster's
Baseline score and its whole ImportCluster YAML, and creates buckets and backup vaults on
Ankra Cloud object storage. The binaries are built with Go 1.26.11 for GO-2026-6859. Nothing
in it removes or changes a command, a flag, an exit code or a `-o json` field: the only
changes to existing answers are the fields `ankra cluster list` and `ankra cluster info` add
for a cluster whose setup stopped (`setup_stopped`) and the `operation_id` that
`ankra cluster managed upgrade` now carries.

### Added

- **Move one key of a Secret running in a cluster into an organisation secret, without the value leaving the platform.** `ankra secrets adopt <label> --cluster <name|id> --namespace <ns> --name <secret> --key <key>` creates a secret from one key of a Kubernetes Secret that already runs in a cluster, so a credential that only lives there (a password a chart generated, a token someone applied by hand) can be referenced by its `${SECRET_SLOT:<id>}` sentinel without revealing the whole Secret and pasting the value into `ankra secrets create`. Ankra reads that one key live through the cluster's agent and stores it; the Secret's other keys are never read out, and the value never reaches the CLI: the command prints the new secret's name, id and expiry on stderr and its sentinel alone on stdout, and `-o json|yaml` prints the secret's summary. The value is stored byte for byte unless `--strip-trailing-newline` drops one trailing line ending; `--hint` adds a note. It needs the `kubernetes.secrets_reveal` permission on the cluster, which the operator, admin and owner roles carry, as well as `variables.write`, and the platform records it in the audit log as a reveal of that one key. `--cluster` takes a name or id and is required: the selected cluster is never used. A missing flag, or a name, hint or value the platform refuses, exits 2 before anything is stored; a cluster, Secret or key that does not exist exits 3; a missing permission exits 7; a name already taken, an answer from the cluster's synced cache (which holds no values), or an agent that is offline, missing, too slow or could not read the Secret exits 1. It needs a platform that serves the adopt route (ankraio/cluster#6139).
- **Buckets and backup vaults on Ankra Cloud object storage.** `ankra bucket create` and `ankra backup vaults provision` now accept an Ankra Cloud credential (`ankra credentials ankracloud`). The region is the Ankra Cloud zone, `se-sto1` by default (`fr-lil1`, `nl-ams1`; list them with `ankra cluster ankracloud zones`): Ankra enables object storage in that zone with the credential and uses the zone's endpoint. On a single-node zone the bucket name gets the account's bucket prefix in front, and `ankra bucket get` shows the name the bucket really has. `ankra bucket delete --destroy-provider-resources` deletes the bucket only, never the account's object storage. Standalone buckets need a platform that admits the provider (ankraio/cluster#6288); an older one answers that Ankra cannot create buckets with ankracloud credentials yet.
- **Define, hire and control the organisation's AI agents from the terminal.** `ankra agents` reads the runs agents produce; the agents themselves could only be managed in the portal. `ankra ai tasks list|get|create|update|delete` manage agent tasks (a goal, a trigger, a tool profile, an autonomy level and a budget), `ankra ai tasks templates list|hire` hires one from a built-in role, `ankra ai tasks run|pause|resume|stop` control one (stop also cancels its live run, and confirms first), `ankra ai tasks runs` lists its recent runs and `ankra ai tasks reapply-template` brings a hired agent up to its role's current envelope (`--force` replaces a customised one). A task is named by its id or its exact name. `create` and `update` take flags or the platform's body with `-f` (YAML or JSON, `-` reads stdin), and an update changes only what you name. Reading needs ai.use; every change needs ai.manage and an organisation admin.
- **Read what the AI ticket lane has learned, and decide on its playbooks.** `ankra ai conditions list` shows the recurring problems AI tickets are filed against (`--chronic` keeps the ones closed without action three times in a row) and `ankra ai conditions get <id>` one condition's evidence timeline. `ankra ai playbooks list|adopt|retire` lists the playbooks remediation runs and the platform templates, approves one for use or retires one; both writes confirm first and need an organisation admin. `ankra ai handoffs list` shows the platform-level conditions handed to your engineering tracker, and `ankra ai handoffs acknowledge <id> --tracker-reference <ref>` records the issue once it exists there.
- **Add-on definitions and the add-on catalog.** `ankra helm addon-definitions list|get|create|update|delete` manage the organisation's add-on definitions: what an add-on is and which charts it matches by name, keyword or home URL prefix. `update` changes only the flags you pass, `delete` asks first, and Ankra's global definitions stay read-only. `link-chart` and `unlink-chart` add and remove the manual override for one chart in one registry (`--type include` or `exclude`). `ankra helm addon-catalog list|get` browse the organisation's charts grouped by add-on, with the clusters that run each.
- **Data source credentials from the terminal.** `ankra credentials datasource list` shows the credentials a cluster's metrics source and log source name by `credential_name`, and `ankra credentials datasource create --name <name>` stores one: a bearer token or API key, or with `--username` a basic username and password. The secret is never an argument: pipe it with `--secret-stdin` or type it at a hidden prompt, and it is never printed back.
- **Security evidence to Vanta, a Wazuh relay or a signed webhook.** `ankra security evidence destinations list|create|revoke` manage where evidence goes, and `ankra security evidence deliveries send|list|submit` capture a snapshot (the SBOM image inventory and, with `--framework`, that framework's report), follow its delivery and submit an uploaded Vanta document. A destination's credential comes from `--secret-stdin` or a hidden prompt, never from a flag; `revoke` deletes it and asks first. A submission that leaves the delivery uploaded exits 1 and shows why.
- **The credentials managed services take as inputs.** `ankra services credentials list|get|create` manage credential families, `ankra services credentials values list|add` their versions, and `ankra services credentials grants list|issue|revoke` the references that bind a value to one input of one package version. `values add` needs `--first` or `--expected-value-id <id>`, so a repeated or stale command cannot replace a newer value, and takes the value from `--value-stdin` or a hidden prompt. No command shows a value.
- **Roll an application back from the terminal.** `ankra application rollback <application> --cluster <cluster>` shows what the application's deployment on that cluster runs, the newest build, the image tags still in the registry it could go back to, and what a rollback does not undo (a migrated schema, data written since, changed secrets, stack edits). Add `--to <image-tag>` and it shows the same picture, asks, and puts that tag back; the platform confirms the tag is in the application's registry first and holds the rollback until a newer build is observed, so push-to-deploy does not undo it. A rollback is never started without `--to`: there is no "previous" default. `--yes` skips the question (`-o json|yaml` with `--to` needs it) and prints the rollback record; declining exits 4, a deployment the platform cannot roll back exits 8 with its reason, a tag the deployment already runs exits 0 with nothing changed, and a rollback the platform recorded as failed exits 1. `ankra application rollbacks <application> --cluster <cluster>` lists the rollbacks recorded for the deployment, newest first, which is what explains a deployment running an older build than the newest one. The cluster is named by name or id. Rolling back needs the `applications.deploy` permission, and a scoped token must carry that scope. The bundled `ankra-ship` skill now documents the command in place of redeploying the old tag by hand.
- **Saved canvases from the terminal.** `ankra canvas` already published pages at a public URL; the saved canvases behind the portal's canvas pages are now reachable too. `ankra canvas library` lists the canvases you can see (`--query`, `--kind page|dashboard`, `--pinned`, `--limit`, `--cursor`), `ankra canvas get <canvas-id>` shows one (`--content` prints only the draft's content, so it can be written to a file), `ankra canvas create <file>` saves an HTML, SVG, Markdown or JSON file as a new canvas that is private to you, `ankra canvas update <canvas-id> --title ... --visibility private|organisation` renames or shares it, and `ankra canvas delete <canvas-id>` removes it after asking (`--yes` skips, declining exits 4). `ankra canvas revisions list|get` read a canvas's history, and `ankra canvas comments list|add|resolve|reopen` read and answer its comment threads (`--include-resolved`, `--reply-to`, `--element`, `--revision`). Every command but `delete`, which the platform answers with no document, takes `-o json|yaml` and prints the platform's document as sent. A canvas, revision or comment that is not there exits 3, one that belongs to another member exits 7, a request the platform rejects exits 2, and an organisation at its canvas limit exits 8 with nothing saved. `ankra canvas list` still lists the published pages.
- **Review AI plans without a browser.** A chat conversation that needs several writes proposes them as one plan and halts. `ankra chat plans list <conversation-id>` shows your open plans, `ankra chat plans get <plan-id>` shows a plan's steps with their risk and whether each is reversible, `ankra chat plans approve <plan-id>` approves it and prints each step as it runs, and `ankra chat plans reject <plan-id> --reason ...` discards it. A plan with high-risk or irreversible steps is refused with nothing run until each of those steps is named with `--acknowledge <step-order>`; the refusal lists them and exits 8. Approving exits 0 when every step completed or the plan was handed to the chat session that proposed it, 3 when the plan is not found, and 1 when it could not be approved or a step failed. Approving needs the `ai.execute` permission.
- **An application's timeline and Launch Plan.** `ankra application timeline <application>` prints what happened to an application, newest first: builds, deploys, promotions, rollbacks, demos, AI reviews and what Ankra did on its own. A source the platform could not read is named on stderr rather than shown as empty, and `--before <cursor>` reads the next page (`--limit` up to 100). `ankra application launch-plan <application>` prints the Launch Plan the platform resolved from an analysed commit, for the latest commit and the target Ankra picks unless `--commit` and `--cluster` name them; `--backup-vault` and `--data-migration-choice <dependency>:<choice>` select the data move the plan describes.
- **Releases in flight, and right-sizing advice for pipeline stages.** `ankra pipeline release-queue` counts the release runs of a pipeline that are queued or running and names the oldest one. `ankra pipeline resource-suggestions <run>` prints, for each stage of the definition a run was planned from, whether its memory and CPU requests are oversized, undersized, right-sized or at their limit, and the value to set in `resources.memory` and `resources.cpu` (`--window` sets how many of each stage's latest successful attempts are sized from, 20 by default). Both take `--application` or `--repository`, need `pipelines.read`, write nothing, and exit 3 on a platform that does not serve the route.
- **See and set who runs an application.** `ankra application autonomy get <application>` shows, for each environment, whether you run it, you and Ankra run it together, or Ankra runs it, and the areas that differ. `ankra application autonomy set` changes the application's layer, or one environment's with `--environment`: it starts from the stored layer, changes only the level, areas and limits you name, and sends what it read as the expected state, so a layer someone else changed in between is refused with a 409 instead of overwritten. `ankra application autonomy pause|resume|pause-status` stop and restart what Ankra does unasked for one application without touching any level.
- **The unattended application switches.** `ankra application auto-fix-builds get|set` opts an application out of automatic build fixing (or back in), `ankra application setup-auto-merge get|set` says whether Ankra may merge its setup pull requests on its own (`--follow-organisation` clears the application's own answer), and `ankra application database-backup set` turns the database backup default that `ankra application backups` reads on or off. Each `set` takes an explicit `--enabled` or `--enabled=false`.
- **Price a change before making it.** `ankra application cost-estimate <application> --change replicas|resources|park|promote|new_environment|database` answers the monthly change to the application's cost, what it costs today, and how sure the figure is; a change that cannot be priced says why instead of answering zero.
- **The pipeline approvals inbox, policy, caches and workspace profiles.** `ankra pipeline authority list|get|dismiss` works the requests a run raises when its definition asks for protected settings nobody approved: `get` prints what is asked against the approved authority with the command that approves it, and `dismiss --reason` declines it (confirms; needs pipelines.manage and a human). `ankra pipeline policy get|set` reads and changes the organisation's pipeline ceiling (network tiers, credentials, runtime classes, maximum CPU, memory, cache and GPU; node selectors and tolerations through `-f`), and `set` confirms first. `ankra pipeline caches` lists the cache volumes a pipeline keeps between runs and when each lapses. `ankra pipeline workspace-profiles get|put` reads a repository's workspace profiles whole, services, setup and tools included, and replaces them from a file.
- **A cluster's Baseline score, its whole specification and its metrics source from the terminal.** `ankra cluster baseline` shows the cluster's Ankra Baseline score: every check as pass, fail or unknown with the evidence it rests on, and how much of the weight could be decided. A cluster the nightly evaluation has not scored yet says so instead of reading as zero. `ankra cluster export` prints the cluster's whole ImportCluster YAML, the file `ankra cluster apply -f` takes, to stdout or to `-f <file>`, so a cluster built in the portal can start a GitOps repository. `ankra cluster metrics source` shows the registered metrics source with its health and the credential it resolves to, never a secret. All three act on `--cluster` or the selected cluster and print the platform's answer with `-o json`.
- **Worker self-heal, held platform updates and DNS token rotation.** `ankra cluster worker-heal get|set --enabled=true|false` is the worker twin of `control-plane-heal`: whether Ankra may restart a NotReady worker through the cloud provider, and the latest episode. `ankra cluster held-updates take <notification-id> --fingerprint <fingerprint>` takes the platform add-on updates one held platform update card names and lists what was taken and what was kept; a card that changed since it was read is refused, so nothing is taken unseen. `ankra cluster dns-token status|rotate|revoke-previous` rotates the token the cluster's external-dns publishes its DNS records with: `rotate` mints a replacement while the replaced token stays valid, and `revoke-previous` asks first (or takes `--yes`), because a cluster still on the replaced token stops publishing. No command shows a token.
- **Provider settings that only the portal reached.** `ankra cluster k3s-disabled-components get|set <cluster> --components <list>` reads and extends the k3s packaged components kept disabled on a running cluster, on any provider. `ankra cluster upcloud gateway-plans`, `load-balancer-plans` and `available-zones` read UpCloud's live catalogue with `--credential-id`; `ankra cluster upcloud gateway-plan <cluster> --plan <plan>` changes the NAT gateway plan (it interrupts outbound internet for several minutes, so it asks first) and `ankra cluster upcloud load-balancer-plan get|set <cluster>` shows and changes the ingress load balancer plan. `ankra cluster ovh gateway-model <cluster> --model <model>` resizes the OVH managed gateway, and `ankra cluster hetzner external-cloud-provider converge <cluster>` stores the external cloud provider flag on a cluster whose nodes already run that way, restarting nothing. These name the cluster as the argument or with `--cluster`, never from the selection.

### Changed

- **The bundled skills describe `kind: environment` as a stage kind that runs.** `ankra-cicd` and `ankra-ship` listed it nowhere among the kinds that execute, beside the note that unsupported kinds are skipped as `kind_unavailable`. They now list it with the kinds that execute, and `ankra-cicd` shows the `test_environment` block, the variables the tests get, the limits (six live clusters per organisation, a 2h default and 6h maximum lifetime), the approval it needs and that fork runs never build one. Run `ankra skills install --force` to refresh installed copies.
- **The bundled `ankra-ship` skill gives the cache read order a branch run has now.** The platform offers a branch, pull request or merge train car run the default branch's ready cache entries first and its own branch's second (ankraio/cluster#6329), so a key the default branch holds restores that entry and a key only the branch holds still restores the branch's. The skill's reference said the branch's own entries came first. A default-branch run still reads only its own. Run `ankra skills install --force` to refresh installed copies.

### Fixed

- **`ankra cluster top` says when metrics-server is not installed.** On a cluster with no metrics API registered (no `v1beta1.metrics.k8s.io` APIService, as on kubeadm clusters built before Ankra installed metrics-server by default) `top nodes` and `top pods` now say metrics-server is not installed and how to add it (`ankra stack-profiles apply metrics-server`), instead of asking you to check that it is healthy. When metrics-server is installed but not answering, the error says so and includes the agent's own reason; when the cluster cannot be asked, it no longer guesses either way.
- **A cluster whose create failed no longer reads as being created.** A failed create leaves the cluster's state at `creating` (or `provider_without_access`, `provider_access` or `kubernetes_access`), so `ankra cluster list` and `ankra cluster info` showed it as still being set up long after the create had stopped. When the platform reports that the setup stopped, the list now shows `creating (setup stopped)` and points at `ankra cluster info`, which names the operation it stopped at, its status, when it ended and its error, and the `ankra cluster operations list <id>` command that opens it. `-o json` and `-o yaml` keep the stored state and carry the platform's `setup_stopped` object (`execution_id`, `status`, `error_excerpt`, `stopped_at`). A cluster with a reconcile under way, which may be the retry that finishes the setup, is not marked. It needs a platform that sends `setup_stopped` (ankraio/cluster#6282); an older one leaves the output as before.
- **The binaries are built with Go 1.26.11**, which fixes the `net/http` advisory GO-2026-6859, so a vulnerability scan of the `ankra` binary no longer reports it.
- **`ankra cluster managed upgrade` names the operation that runs the upgrade.** The platform answers a managed upgrade with the `managed_k8s_upgrade` operation it started, and the CLI dropped it, so there was nothing to follow: that operation carries no cluster id, so `ankra cluster operations list --cluster <id>` never lists it. The answer now prints `Operation: <id>` with the command that follows it (`ankra cluster operations list <id>`) or says the platform named none, `-o json` carries it as `operation_id`, and the answer says the upgrade started rather than that the cluster was "upgraded to" the version, which the provider has not done yet when the platform answers.
- **The lifecycle systemtest no longer passes a Kubernetes upgrade or an instance resize that failed.** The steps read the version `ankra cluster list` shows and the `type=` `ankra cluster node-group list` shows, which are the requested values from the moment the platform accepts the write, so on 2026-11-09 both k8s upgrades and the Hetzner resize passed within a second of being submitted and then failed, parked on PodDisruptionBudgets, in a run that read 24 passed, 0 failed. Each step now follows the operation its write names, read from the exact line the command prints it on (the resize is submitted with `--wait`, so its answer names one), then reads the nodes: the upgrade passes only when every node is Ready with a kubelet at the target version, the resize only when every node of the group is Ready and shows the new type, in its `node.kubernetes.io/instance-type` label on Hetzner and UpCloud, which re-stamp that label after a resize, and in its CPU and memory capacity on DigitalOcean and OVH, which resize in place and keep the label the node joined with (`UNASSERTED` when the type cannot be read, whether the operation succeeded or failed; the capacity from before the write is read up to five times). An operation that fails passes when, by the step's timeout, the nodes show the change anyway and a reconcile created since the failure succeeded, as the platform retries a transient failure; one that nothing lands fails with the operation's own error, and one the platform parked fails at once, since the platform does not retry a park. Only the platform's park sentences count as a park: the retried failure "draining worker ... failed, so the resize was not started (PodDisruptionBudgets are honoured; ...) (attempt 1 of 3; the resize is parked after attempt 3)" is a transient. A managed upgrade passes, as accepted, only when the `managed_k8s_upgrade` operation its answer names ended in success: that operation requests the upgrade at the provider and does not wait for it to finish. The README says each `*_BIGGER_*` plan must be larger in CPU or memory than its worker plan, since DigitalOcean and OVH pass on grown capacity. The waits no longer start a reconcile for a failure a later reconcile had already superseded, and a reconcile the platform parked fails them at once instead of being retried on every poll, which only ran the blocked drain again; the wait for a cluster being torn down never starts one at all, and a teardown reconcile refused with a 4xx (such as a provider 404 on a resource already gone) no longer ends it at once, which sent the lane to its force fallback and then to a FAIL while the platform was still tearing the cluster down. A run that executes lanes now requires `jq`, which the workflow installs.

## v0.73.0 - 2026-11-09

This release reads and exports the organisation's audit trail, manages alert definitions and
Alertmanager silences, etcd membership, rolling OS patches, storage classes and volumes, shows
billing standing and a pipeline run's ephemeral test environments, takes a stack off a cluster
and brings it back (`ankra cluster stacks uninstall|install`), changes the branch an application
tracks, and brings every provider's create and day-2 commands level. It has one breaking change
for scripts: `ankra cluster deprovision`, `move`, `provision` and `update`, and
`ankra cluster domain --enable` and `--remove`, no longer act on the cluster
`ankra cluster select` saved. Run without a cluster named they exit 2, so pass the cluster as
the argument or with `--cluster <name|id>`. `--cluster` now stands in for the cluster argument
on every `ankra cluster` command, and a mistyped `-o` on any command whose `-o` takes `json` or
`yaml` exits 2 before anything is sent.

### Added

- **See every ephemeral test environment of a run at a glance.** Pipelines gain stages of `kind: environment`: for each leg of the stage's matrix (for example Kubernetes 1.35, 1.36 and 1.37 against PostgreSQL 16 and 17) Ankra builds an ephemeral cluster, deploys the build under test, runs the tests, records the result and tears the cluster down. `ankra pipeline environments <run>` (alias `envs`) prints the legs as a grid, Kubernetes versions down and PostgreSQL versions across, each cell `passed 5m12s`, `FAILED`, the phase of a leg still in flight, or `queued` for one the organisation's concurrency cap holds back, then one line such as `5/6 legs passed - 1 failed (kubernetes 1.37 x postgres 16) - all 6 clusters torn down` and, for each failed leg, its message and the last ten lines of its test log (`--logs` prints the whole tail). A matrix with one axis or more than two prints as a table instead. `-o json|yaml` prints the platform's answer as sent, and a run the platform has no record of exits 3. `ankra pipeline get <run>` and `ankra pipeline tests <run>` print the same grid under "Test environments" when the run has any; a platform without the route leaves them as they were, and `pipeline get -o json` is unchanged. It needs a platform that serves `GET …/pipeline-runs/{run_id}/test-environments`.
- **Read and export the organisation's audit trail from the terminal.** `ankra org audit-logs list` shows the newest entries: when, who (with agents, service accounts and the platform marked apart from people), what action, on what, on which cluster, and whether it worked. It reads the last 7 days unless you pass `--since` or `--until`, which take a span such as `24h`, `7d` or `2w`, a date, an RFC 3339 time, or `all`. Narrow it with `--actor-type`, `--outcome`, `--user`, `--cluster` (name or id), `--action`, `--resource-type`, `--agent-task` and `--search`; it shows 50 entries unless you change `--limit` (`0` shows them all), and `-o json` prints the entries with how many matched. `ankra org audit-logs export` downloads the trail as CSV (the default) or JSON with `--format`, to stdout or to `--file`, with the same filters and no default window. `ankra cluster audit-logs [cluster]` is the list narrowed to one cluster, the selected one when you name none. All three need the `audit.read` permission and work with an API token, so a scheduled job can forward the trail to a SIEM. The platform returns at most 100,000 rows per read; when it cuts a read short, the command says so on stderr and you can narrow the window. A missing login exits 6, a role without `audit.read` exits 7, and a mistyped filter, window or format exits 2 before anything is sent.
- **Alert definitions from the CLI.** `ankra alerts rules list|get|create|update|delete` manage the organisation's alert definitions, the rules Ankra evaluates and opens incidents from, which until now only the portal and the assistant could author. `create -f` and `update -f` take the platform's body as YAML or JSON (`-f -` reads stdin); an update changes only the members the file names. `ankra alerts rules disable <id>` mutes an alert and keeps its history, `enable` brings it back, and `ankra alerts triggers acknowledge|snooze <alert-id> <trigger-id>` act on one firing. Changing a definition needs alerts.manage; muting, acknowledging and snoozing need alerts.write. `delete` asks first (`--yes` skips, declining exits 4).
- **etcd membership and rolling OS patches on Ankra-provisioned clusters.** `ankra cluster <provider> etcd members <cluster> <node>` lists the etcd members, their health and the quorum margin from one control-plane node, and `etcd remove <cluster> <node> <member>` removes the stale member a dead control-plane node left, through a healthy peer; the platform refuses a healthy member and a removal that would break quorum, and the command asks first. `ankra cluster <provider> os-patches status|plan|run|policy get|policy set` drive the rolling OS patch lane, one host at a time, and `os-patches node-policy` writes or removes the node OS update hold by hand. `run` and `node-policy` ask first. Each provider carries the commands its platform lane serves (etcd and the patch lane on Hetzner, OVH, UpCloud, DigitalOcean, Scaleway, AWS and Ankra Cloud; the node OS policy everywhere but Scaleway). A job slower than `--timeout` exits 5.
- **Typed storage writes.** `ankra cluster storage-classes create <name> --provisioner ...` builds a StorageClass from flags (reclaim policy, binding mode, expansion, `--parameter key=value`, `--default`), `storage-classes delete` removes classes, and `ankra cluster persistent-volumes delete` removes volumes after reading each one's phase: a volume a claim still holds (Bound) is refused with exit 8 and nothing deleted unless `--force`, and a phase it could not read refuses too.
- **Billing standing and wallet.** `ankra org billing standing` says whether overdue invoices, the prepaid wallet or the free tier restrict the organisation and which actions that gates; `ankra org billing wallet` shows the prepaid balance. Both need billing.read and print the platform's whole answer with `-o json`.
- **Alertmanager silences from the CLI.** `ankra cluster alertmanager silences list` shows the silences on the active cluster's in-cluster Alertmanager (active by default; `--state pending|expired|all`), `silences create --matcher alertname=KubeVersionMismatch --duration 2w --comment "..."` silences the alerts that match every matcher (`name=value` exact, `name=~regex` a regular expression, at least one exact, from 5m to 30d, 2h by default), and `silences expire <id>` ends one so its alerts notify again, after asking (`--yes` skips, declining exits 4). The platform finds the Alertmanager by its labels; `--namespace`, `--service` and `--port` name it when a cluster runs several or a non-standard install. Listing needs clusters.read on the cluster and creating or expiring needs alerts.write, as for the assistant. A refused matcher set, duration or comment, or a choice between several Alertmanagers, exits 2, and expiring a silence Alertmanager does not have exits 3. They need a platform that serves the silence routes (ankraio/cluster#6192).

These commands need a platform that serves their routes (ankraio/cluster#6174, and ankraio/cluster#6173 for `os-patches status|plan|run|policy`); an older platform answers 404 and the command exits 1.

- **`ankra cluster scaleway|aws|proxmox|morpheus bastion resize` resize the bastion.** The platform resizes the bastion on these four providers the way it does on the others, but the CLI only offered `resize` on Hetzner, OVH, UpCloud, DigitalOcean and Ankra Cloud. The argument is what each provider sizes a bastion by: a Public Gateway type on Scaleway (`scaleway gateway-types`), an EC2 instance type on AWS (`aws instance-types`), a size preset on Proxmox VE (`proxmox sizes`) and a service plan ID on HPE Morpheus (`morpheus plans`). A Morpheus plan that is not a number is refused with exit 2 before anything is sent, and so is a blank instance type on every provider's `bastion resize`, which the platform answered with a validation error the command reported as exit 1.
- **`ankra cluster scaleway deprovision` and `ankra cluster ankracloud deprovision` take `--force`.** It reaches the platform like `ankra cluster deprovision --force` does.
- **Change the branch an application tracks.** The tracked branch decides which branch's builds auto-deploy, which pipeline runs belong to the application and which branch Ankra's setup pull requests target, and until now it was set once at create time: changing it meant deleting the application. `ankra application tracked-branch set <application> <branch>` (alias `branch`) points the application at another branch of its repository, and `ankra application tracked-branch get <application>` shows the one it tracks. The platform checks that the branch exists on the repository; when GitHub cannot confirm it, nothing is changed and the command fails with the platform's reason. A blank branch exits 2 before anything is sent. Both take `-o json|yaml`. `set` needs a platform that serves the route (ankraio/cluster#5482); an older platform answers 404 and the command exits 3.
- **`ankra cluster stacks uninstall <stack>` and `ankra cluster stacks install <stack>` take a stack off the cluster and bring it back.** Uninstall takes every add-on, manifest and application in the stack off the cluster, in reverse dependency order, while the stack stays declared in Ankra and in your GitOps repository; nothing is committed to Git, and while it is uninstalled its members stay off the cluster through cluster starts and Git syncs. Install deploys it again with the definitions it holds now, including edits made while it was uninstalled. Data is treated exactly as a delete treats it, so whatever a chart or operator removes with its workload is gone and an install does not bring it back: uninstall says so, points at `ankra cluster stacks data list` and `restore-points create`, and asks first (`--yes` answers, without a terminal `--yes` is required and its absence exits 2, declining exits 4). Both need the cluster named with `--cluster` and never act on the cluster `ankra cluster select` saved, which every session on the machine shares, so a stack uninstalled on one cluster because it now runs on another cannot come back on the wrong one. When the platform refuses either one (the cluster is offline, the stack has an open draft or is being deleted; for an uninstall, a member is still deploying or failed or a managed service owns the stack; for an install, the stack is not uninstalled or its uninstall is still taking members off the cluster), nothing changes, the command prints the platform's reason as it came and exits 8. A role without `stacks.delete` (uninstall) or `stacks.deploy` (install) exits 7, a stack the cluster does not have exits 3, and `-o json` prints the platform's answer: the stack, whether it is installed now, and the members the call moved. `ankra cluster stacks list` marks an uninstalled stack as uninstalled instead of up, and `-o json` carries `"uninstalled": true` for it. Until now this was possible only from the portal. They need a platform that serves the routes (ankraio/cluster#6021); an older one answers 404 and the command exits 1, saying the platform does not offer it yet.

### Changed

- **The bundled Ankra skills know the newest commands.** `ankra skills install` now teaches assistants `ankra mcp connect` and `ankra slack connect` (ankra-cli, ankra-ship, ankra-security), `ankra application promote` and `ankra application previews` (ankra-ship, ankra-applications), `ankra org audit-logs` and `ankra cluster audit-logs` (ankra-cli, ankra-security), and Terraform provider 0.5.0's `ankra_project`, `ankra_oidc_trust_policy` and the projects, trust-policy and cluster-access-policy data sources (ankra-terraform). Run `ankra skills install --force` to refresh installed copies.
- **Breaking: `ankra cluster deprovision`, `move`, `provision` and `update`, and `ankra cluster domain --enable` and `--remove`, no longer act on the selected cluster.** Run without a cluster argument, they acted on the cluster `ankra cluster select` saved. That selection is one file per machine, shared by every shell and agent session on it, so a selection made in another session could aim a teardown, a move, a billed rebuild or a DNS zone change at the wrong cluster. `update` is on the list because the environment it sets decides dynamic cluster groups and the access they grant, whether offline alerts are silenced (`local`), and whether Ankra AI may remediate the cluster on its own, which it never does on production: relabelling the wrong cluster could switch that on for a production cluster. They now exit 2 unless the cluster is named as the argument or with `--cluster`, and the refusal says how. A script that relied on the selection for them should pass `--cluster <name|id>`, which they read as before, by name or id, exiting 3 when no cluster has it. Every other `ankra cluster` command that takes the cluster as a required argument, including every `stop`, `start`, `deprovision`, `scale`, `upgrade`, `node-group`, `ssh-keys set` and `managed delete`, still needs it named and never falls back to the selection either. `reconcile`, `audit-logs`, the `gitops` reads, `node-group list` and the plain `domain` read still use the selected cluster when none is named.
- **`--cluster` stands in for the cluster argument on every `ankra cluster` command.** `--cluster` is listed on each of them as the cluster the command acts on, yet since v0.71.0 `ankra cluster node-group add --cluster ci` answered that the command takes the cluster as its first argument, not `--cluster`. It now works on all of them: `ankra cluster ssh-keys get --cluster prod`, and on a command with further arguments the cluster is left out of them, as in `ankra cluster node-group scale --cluster prod workers 3`, `ankra cluster mesh leave mesh-1 --cluster prod` and `ankra cluster hetzner bastion allowed-ips --cluster prod 203.0.113.7`. Commands that already read `--cluster` themselves, such as `reconcile`, `update` and the `gitops` reads, read it exactly as before. Naming the cluster both ways is accepted when it is spelled the same, and the command then counts its arguments as it always did, so `node-group delete prod --cluster prod` still lacks the group. An argument and a `--cluster` that differ are refused with exit 2, a name beside the same cluster's id included, as before; `mesh join`, `mesh leave` and `mesh up`, whose cluster is the second argument, used to ignore such a `--cluster` and now refuse it too.
- **`ankra ai keys` help says Bitbucket Cloud reviews run on your keys too.** The platform now runs the reviews of your Bitbucket Cloud pull requests on your own AI keys, as it did for GitHub, when you connected your Bitbucket account under Profile, Connected accounts. The help and the bundled `ankra-ai-agents` skill said GitHub only; they now name both, and say GitLab reviews stay on the organisation's AI.
- **`ankra cluster gateway-api enable --wait` says what it is waiting for.** The platform now answers `enabled` only once the cluster itself reports the Gateway as served: GatewayClass `traefik` Accepted and Gateway `traefik-gateway` Programmed, read from the cluster's synced state (ankraio/cluster#6225). Until then the phase stays `applying`, and the status note says why: the Gateway has not reported Programmed yet, or the platform cannot read its status on this cluster yet. `--wait` printed only the phase, so that reason stayed hidden until `--timeout` ran out; it now prints the note under the phase each time the note changes, while the enable is moving. The `applying` label reads "values written, waiting for the cluster to report the Gateway served", and the help says what enabled means. Exit codes are unchanged: a Gateway that never reports Programmed ends `--wait` at `--timeout` with exit 5.

### Fixed

- **A mistyped `-o` no longer runs the command first.** `ankra cluster hetzner create -o jsn` created the cluster and then exited 2 because it could not print the answer; the same was true of every provider's create, `ankra cluster managed create` and `ankra cluster aws start|stop`. Every command whose `-o` takes `json` or `yaml` now refuses any other value with exit 2 before it sends anything. Commands with their own `-o` values, such as `table` or `wide`, are unchanged.
- **`ankra cluster node-group autoscaling set` keeps the bounds you do not pass.** A `--min` or `--max` you left out was sent as the command's own default, 1 or 5, over the bounds recorded for the group: `--enabled=false` reset them to 1 and 5, and `--enabled --min 2` put the max back to 5. The platform saves both bounds on every write, so the command still sends both, but a bound you leave out is now read from the group first. A disable sends it exactly as the group reads, so `--enabled=false` on its own disables autoscaling and changes no bound. An enable keeps the bound recorded for the group, and takes min 1 or max 5 only when the group has none recorded; so does the max of a disable given only `--min` on such a group, so that a later plain `--enabled` never keeps a max of 100 nobody typed. An enable without `--max` is refused with exit 8 when the group has more nodes than the max it would keep or take, rather than scaling the group down, as a plain `--enabled` did to an 8-node group; the refusal names the `--max` that keeps the group's size. When the group's current bounds cannot be read, nothing is changed and the command says to pass both `--min` and `--max`; when an enable without `--max` cannot read the group's node count, nothing is changed and it asks for `--max`. A `--min` above the max it would keep, or a `--max` below the min, is refused with exit 2, before anything is sent. A note on stderr says which bound was kept. The help no longer says scale-to-zero is unsupported: `--min 0` is accepted where the platform can size a node from the group's instance type and the cluster's agent is recent enough, and the platform says what is missing otherwise.
- **`ankra cluster deprovision --force` is described as it behaves.** The platform honours force on every cloud provider: it skips the in-cluster agent's uninstall and carries on past infrastructure it can no longer reach. The command warned that `--force` had no effect on Scaleway, Ankra Cloud and HPE Morpheus, and on Morpheus the CLI did drop it. It now reaches every cloud provider, and the warning prints only for an imported cluster, whose deprovision takes no force. Volumes are still deleted only with `--accept-volume-data-loss` or a yes at the prompt.
- **`ankra cluster hetzner create` installs every SSH key you name.** `--ssh-key-credential-id` was dropped whenever `--ssh-key-credential-ids` was also given. Both now go to the servers, each key once.
- **`ankra cluster ankracloud create` no longer requires `--credential-id` or `--ssh-key-credential-id`.** The platform uses its built-in Ankra Cloud credential when one is configured and refuses the create when not, and without an SSH key it generates one for the cluster. The help also named the wrong default network mode: a create without `--network-mode` gets `ipv6_only`, not `ipv4_nat`.
- **`ankra cluster scaleway create` names the right default distribution.** A create without `--distribution` gets kubeadm, not k3s as the help said.
- **`ankra cluster node-group list` honours `--cluster`.** It demanded the cluster as its argument and never read `--cluster`, so `ankra cluster node-group list --cluster <id>` failed with "accepts 1 arg(s), received 0", and an argument beside a different `--cluster` silently won. The cluster is now the argument, else `--cluster`, else the selected cluster, like other cluster-scoped reads; naming two different clusters is refused with exit 2. The same goes for the older `ankra cluster hetzner|ovh|upcloud|digitalocean node-group list`.
- **`ankra cluster node-group scale|add|delete` no longer report nodes that do not exist yet.** With `--wait` the platform answers once it has recorded the change, before any node is created or removed, and names no operation to follow, yet the command printed "scaled from 2 to 3" minutes before the new node was Ready. It now says the nodes are being created, or drained and removed, and prints `ankra cluster operations list --cluster <id>` to follow the reconcile. The `--wait` help of these commands and of `upgrade`, `labels` and `taints` says it waits for the platform to record or refuse the change, not for the change to reach the nodes, and the answer without `--wait` no longer says `--wait` blocks until completion. On `autoscaling set` that answer says `--wait` follows the operation applying the change until it ends, which it does. `upgrade --wait` no longer says the instance type was upgraded: it says the change was recorded and the resize rolls out, and names the operation doing it, which `-o json` carries as `operation_id`. The older `ankra cluster hetzner|ovh|upcloud|digitalocean node-group` writes say the same and print the same answer.
- **The `ankra cluster deprovision` and `ankra cluster provision` help name commands that exist.** They pointed at `ankra hetzner cluster stop` and `ankra hetzner cluster start`; the commands are `ankra cluster hetzner stop` and `ankra cluster hetzner start`.
- **The "View it in the UI" link after a create or import opens in the right organisation.** The link every provider's create, `ankra cluster managed create|import`, `ankra cluster apply` and the manifest-drafts staging print had no `?org=`, so a member whose portal was on another organisation got "not found". It now names the organisation the request went to, or the one the platform reports for the new cluster.

### Known limitations

- **`ankra cluster node-group autoscaling set` on a stopped cluster needs both `--min` and `--max`.** The platform does not answer the autoscaling read of a stopped cluster's node group (it answers "Node group '<name>' not found"), so a command that leaves a bound out, `--enabled=false` on its own included, changes nothing and says to pass both. With both given nothing is read and the write goes through (ankra-v3qdto.65).

## v0.72.0 - 2026-11-07

This release adds `ankra cluster node-group remove-node`, which retires the one node you
name from a node group: the node is drained through its PodDisruptionBudgets, its server is
deleted and the group's count goes down by one, so nothing recreates it. Scripts should note
two changes in what they read: a refused node-group, zone pool or bastion write and a refused
`ankra cluster apply` now print the platform's reason instead of `request failed: status 409:`
and the raw response (the exit code does not change), and every confirmation prompt now goes
to stderr, so `-o json` output no longer starts with the question. A node-group write with a
mistyped `-o` now exits 2 before anything is sent.

### Added

- **Remove one chosen node from a node group.** `ankra cluster node-group remove-node <cluster> <group> <node>` retires the node you name, such as one on a failing host, and lowers the group's count by one so nothing recreates it. A scale-down still picks its own nodes; this is the way to pick one yourself. Name the node by its server id from `ankra cluster <provider> nodes list`, its server name, its Kubernetes node name or the providerID that node reports, in any letter case. Before it asks, the command looks the reference up and shows the node's name, server id and providerID, then sends that node's server id, so the node removed is the node you approved. When it cannot tell which node the reference names, it says why and sends the reference as typed, and the platform resolves it. A name several nodes answer to, even nodes already being removed, is never narrowed to one: the prompt lists their server ids, and the platform refuses the name until you give one of them. The node is drained through its PodDisruptionBudgets before its server is deleted, and a refused drain keeps it in service (and schedulable again) with the reason on the cluster; `--force-drain` removes it anyway. The command answers once the platform has marked the node and started the operation that drains and deletes it, and prints that operation with the command that follows it (`ankra cluster operations list <id> --watch`); `--wait` waits for that answer, not for the drain or the delete. When the platform names no operation, the output says that the platform starts the drain and the delete later. The prompt goes to stderr (`--yes` skips it and the lookup, declining exits 4), a refusal exits 1 with the platform's reason, and a reference that names no node of the cluster exits 3. The last node of a group is not removed on its own: scale the node group to 0 or delete it instead. Only nodes that have joined the cluster count here and against an autoscaling group's min count, so a node still being created does not keep the group. Nor is a node of a stopped cluster: the command refuses before it looks the node up, asks or sends anything, and exits 1; start the cluster first. A group or node that is blank, has spaces around it or is `.` or `..`, and an `-o` other than `json` or `yaml`, exit 2 before anything is looked up or sent, as does a node or group the platform cannot read. `-o json` prints the node, the group's counts and the operation, with a command a script can run to follow it. It needs a platform that serves the route (ankraio/cluster#5995); an older platform answers 404 without a reason, and the command says the platform does not serve node removal yet and exits 1, so a script never reads it as a node that is already gone.

### Fixed

- **A refused cluster change now says the platform's reason.** When the platform refused a write with a 409, or answered 404 for something the write names, the node-group, zone pool and bastion commands and `ankra cluster apply` printed `request failed: status 409:` and the raw response. They now print the platform's sentence on its own. The exit code does not change, but a script that matches the old error text needs updating. A platform that does not serve the route still reads `request failed: status 404: Not Found`.
- **A node-group write with a mistyped `-o` is no longer sent.** `ankra cluster node-group scale <cluster> <group> 3 -o jsn` sent the scale and only then refused the output format, exiting 2 as if nothing had changed. Every `ankra cluster node-group` command that names a group, and the older `ankra cluster <provider> node-group` ones, now check `-o` with their arguments and exit 2 before they look anything up, ask or send.
- **Confirmation prompts no longer land in `-o json` output.** About seventy commands that ask first (cluster deprovisions, deletes, `node-group delete`, Helm release uninstalls and rollbacks, AI key removals and others) wrote their `[y/N]` question to stdout, so running one of them with `-o json` and without `--yes` put the question in front of the JSON a script reads, and piping its output carried the question along. Every prompt now goes to stderr, as the newer commands' already did. That includes the security commands' questions (report schedules, dispositions, compliance frameworks, policy mode, the baseline), which went to stdout unless `-o` was set, `ankra upgrade`'s question about refreshing the agent skills, and `ankra chat`'s question before it runs an action. Answering works as before, and `--yes` still skips the question.
- **`ankra cluster playground status` no longer prints an empty expiry.** For an Ankra Cloud playground, which has no fixed expiry, it printed `Expires at:` with nothing after it. The line is now left out when there is no expiry; when there is one it also shows the time left, such as `(in 2d 3h)` or `(expired)`, and a trial playground gets a `Trial ends:` line.
- **`ankra application ship` no longer calls the setup complete while its setup pull request is open.** It printed `Application setup is complete` right above the error saying the branch's pipeline run was skipped without running anything. While the setup pull request is open it now says the application is registered and that its build starts once the pull request is merged, and when that pull request was closed without merging it says so.

## v0.71.0 - 2026-11-07

This release adds `ankra application promote` and `ankra application previews`, `ankra mcp
connect` (the guided MCP setup for Claude Code, Cursor and Codex) and `ankra slack connect`.
Scripts should note three exit codes that change: `ankra chat` exits 9, a new code for work
that is waiting and has not failed, when the agent pauses (it exited 0); `ankra application
ship` exits 9 while a setup pull request is open; and `ankra cluster gateway-api enable` exits
1 at a values hold instead of 0. `ankra secrets set`, `rotate` and `delete` no longer run out
of time while you answer their prompt, and `ankra tokens revoke` and `delete` take `--service`.

### Added

- **`ankra application promote` and `ankra application previews`.** `promote <app> --from staging --to production` moves the build one environment runs onto the next, without building again, after showing what would change. It exits 8 with the blockers when something stops it. `previews <app>` shows whether every pull request gets a preview, and `previews enable|disable|follow` sets the repository's rule without touching any other setting.
- **`ankra mcp connect --client <claude-code|cursor|codex>` is the guided MCP setup.** It creates a read-only token (`--write` adds the mutating tools) that expires in 90 days, stores it in a file only you can read, and registers the server with the client. The token is never printed and never written to the client's config: Claude Code fetches it through a headers helper, and Cursor and Codex read `ANKRA_MCP_TOKEN`, exported from `ankra mcp token`, which refuses a terminal. Running connect again renews it and revokes the old token. It also offers to install the skills (`--skills` to skip the question).
- **`ankra application ship` says which address families a live deployment answers on.** Under the `Live:` line it prints `Answers on: IPv4 and IPv6`, or `Answers on: IPv6 only` with the warning that visitors on IPv4-only networks cannot connect, read from the hostname's DNS records. A public deployment on an IPv6-only load balancer used to read fine while those visitors got nothing. `-o json` and `-o yaml` carry the same as `address_families`, left out when no record could be read.
- **`ankra slack connect` starts a Slack install from the terminal.** It prints the address to open and waits until the install finishes, exiting 5 if `--timeout` (default 15m) runs out first. `--no-wait` prints the address and exits, and `ankra slack status` lists the connected workspaces. It needs an organisation administrator and a person's token.

### Changed

- **`ankra cluster node-group autoscaling set` moves a node group inside the bounds you set, instead of refusing.** A `--max` below the group's current node count used to fail with "scale the group down first"; it is now accepted and the platform scales the group down to `--max`, removing the least busy nodes first. Each node it removes is cordoned, waits up to 15 minutes for the pipeline steps running on it, and is then drained, one node at a time. A `--min` above the node count scales the group up to `--min`. The command says what will happen (for example "Node group 'ci-large' will scale down from 5 to 3 nodes as running pipeline steps finish") and names the operation doing it, and `--wait` now waits for that operation to finish and fails with its reason if it does not succeed. `--timeout` defaults to one hour for this command. Needs a platform that reports the new outcome; an older one answers as before.
- **`ankra application environments set --branches` turns pushes on for the environment, as the portal does.** Setting a branch rule on an environment that did not deploy pushes saved a rule that never deployed anything; the environment now follows the rule from the next matching push. Add `--disable` to save the rule with pushes still off. `--clear` keeps the environment's switch as it was.
- **`ankra secrets` help says which permission each command needs.** `create` needs `variables.write`, which every role but viewer holds; `set`, `rotate` and `delete` need `secrets.manage`, which the organisation owner and admin roles hold. Without it the platform refuses the request, and the command names the permission and exits 7.
- **`ankra application environments set` accepts `--follow` and `--follow-branches` for `--branches`, and `--none` for `--clear`**, the words the portal and `ankra application deploy --follow-branches` use, so `ankra application environments set my-app staging --follow develop,release/*` works as written. `ankra application auto-deploy --help` and the bundled skills now point at the command instead of the portal.

### Fixed

- **`ankra secrets set`, `rotate` and `delete` no longer spend their request time while you answer.** The 60-second request timeout started before the masked value prompt and the delete confirmation, so someone who took a minute to paste a value or type `y` got a deadline error for a request that was never sent, and had to start again. The timeout now starts once the value or the answer is in hand.
- **`ankra ai keys` names every Claude Console API key, not only `sk-ant-api` ones.** The help, the prompt in `ankra ai keys add` and its error for an unrecognised key said an Anthropic key starts with `sk-ant-api`, but the Claude Console also issues personal keys tied to your identity, which start with `sk-ant-usr-`, and Ankra already accepted them. The text now asks for a Claude Console API key (it starts with `sk-ant-`), and so does the bundled `ankra-ai-agents` skill. Claude subscription tokens and Anthropic admin keys are still refused with the same messages.
- **`ankra application deploy` without `image_tag` deploys the newest published image when the platform has no build tag recorded.** A newer push whose pipeline run was superseded or failed before its publish step left the application's recorded build without a tag, and the deploy was refused with "Ankra has not recorded the tag of a published image" although the registry, and the portal's version picker, still held every image published before it. The command now answers that refusal by deploying the newest published build of the tracked branch and says on stderr which tag it deployed. It never deploys another branch's image on its own: when the tracked branch has no published build in the registry, the refusal names the newest image the registry holds, to pass with `--set image_tag`. `--set image_tag=<tag>` still picks one yourself, and a deploy with no published image is refused as before.
- **`Authority: unapproved` now says what it changes.** The line appeared on runs that published fine, with nothing saying what it gated. `ankra pipeline get` now lists the sections the run took from trusted authority, says an image build or publish does not depend on it, and its help explains the state. `ankra application ship` names the approve command the first time it follows such a run, and again if the run fails.
- **`ankra cluster get resources <kind>` finds built-in kinds without `--group`.** `RuntimeClass` and `PriorityClass` answered "Resource not found" for objects that exist, because the command sent the kind with no API group. It now places a kind through the table `cluster describe` uses, so the same spellings work on both, including plurals like `runtimeclasses`, and a cluster-scoped kind ignores `-n`. An explicit `--group` or `--api-version` still wins. A custom resource with no `--group` that gets a 404 is now a usage error (exit 2) that names `--group`.
- **`ankra chat "<question>"` no longer exits 0 when the agent pauses.** A pause ended the command with exit 0 and a note, so a script read an unfinished conversation as a finished one. It now exits 9, a new code for work that is waiting and has not failed, and `-o json` carries a new `state` member (`completed`, `failed`, `awaiting_user` or `waiting`). `ankra chat --wait` follows the conversation through its pauses instead, up to `--wait-timeout` (default 4h), then exits 5. A turn awaiting a confirmation or an answer still exits 0, and interactive chat is unchanged.
- **`ankra application ship` treats an open setup pull request as a state, not an error.** A new repository stopped with an error saying its run was skipped, and said nothing of the pull request's own run. Ship now prints `Waiting for the setup pull request`, follows that run to its end and exits 9, with state `waiting_for_setup_pull_request` in `-o json`. If the gate blocks the run it exits 8, with state `setup_pull_request_blocked` and the worst findings by name. Merge the pull request and run ship again to continue.
- **`ankra cluster` commands that take the cluster as their first argument say so.** `ankra cluster node-group add --cluster ci` answered `accepts 1 arg(s), received 0`, though `--cluster` is a listed flag. Every such command now names the right form when given only the flag. Passing a positional and a `--cluster` that names something else is now refused with exit 2; the flag used to be ignored with no word, so the command acted on the positional. The flag does not stand in for a required positional, so `stop`, `delete` and the like still have to name their target.
- **`ankra cluster gateway-api enable --wait` stops at a values hold instead of waiting it out.** When the platform held the Traefik and cert-manager values back (the cluster offline, its GitOps sync paused on open conflicts, or a values file edited in git and kept there for its owner), `--wait` sent the enable again every 10 seconds for up to 20 minutes, then exited 5 saying the enable keeps going, though nothing writes held values. It now stops at once without sending the enable again, names the hold in the platform's words with what clears it, and exits 1, as it does for a conflict in the values. `enable` without `--wait` gives the same verdict (it exited 0 before), and `status` says the values wait on the hold instead of suggesting `--wait`. A hold read while the CRDs are still coming up is followed as before. Clear the hold, then run `enable --wait` again to write the values.
- **`ankra cluster gateway-api enable` says cert-manager restarts too.** The help and the plan said only Traefik restarts once. The cert-manager controller also restarts once when the Gateway API settings are written into its values, as the portal says, and both now say so.
- **`ankra tokens revoke` and `ankra tokens delete` take `--service`, so a service token can be removed from the terminal.** A token made with `ankra tokens create <account> --service` could be listed and renewed, but `revoke` answered `Failed to revoke user token` and `delete` a 404, because both looked only among your personal tokens. With `--service` they act on the organisation's service tokens (members.manage needed, exit 7 without it), and a personal `revoke` or `delete` that cannot find the id now says to add `--service`. Deleting a service account's last token takes the account's role away but leaves it in the organisation, so the command then prints the `ankra org remove <account_id>` that removes it.

## v0.70.0 - 2026-11-07

This release adds `ankra ai keys`: put your own Anthropic Console or OpenRouter API keys on
your profile, and the chats and pull request reviews you start run on them, in the order you
choose. The key is never a flag: `add` asks for it with the input hidden or reads it from a
pipe, and a Claude subscription token is refused before anything is sent. Administrators can
turn members' own keys off and on with `ankra ai keys policy`.

### Added

- **`ankra ai keys` runs the chats and pull request reviews you start on your own AI keys.** `add` puts an Anthropic Console key (`sk-ant-api...`) or an OpenRouter key (`sk-or-...`) on your profile, `list` shows your keys in the order they are tried with each one's status (active, out of credit and when it is tried again, or rejected) and whether your organisation uses them, and `test`, `rename`, `order` and `remove` work on one key named by its id or its label. `order` takes the keys you want first and keeps the rest after them, so `ankra ai keys order work` moves one key to the top. The key is never a flag, where it would land in your shell history and the process list: `add` asks for it with the input hidden, or reads it from a pipe with `--key-stdin`, and only the masked preview is ever printed. A Claude subscription token (`sk-ant-oat...`) or an Anthropic admin key is refused before anything is sent. `ankra ai keys policy` shows whether the organisation lets members use their own keys, and an administrator turns that off and on with `policy disable` and `policy allow`. Every command takes `-o json`, and `test` exits 1 when the key fails. The same keys are in the portal under Profile, Connected accounts, Your AI keys.

## v0.69.0 - 2026-11-06

This release adds three reads for working out why a node hung: `ankra cluster ovh nodes
console-log` reads its serial console, `ankra cluster describe node <name> --kubelet-config`
shows the kubelet's live configuration, and `ankra cluster operations list <id>` says who started
an operation. `ankra cluster describe --managed-fields` shows who last wrote an object, and every
`ankra cluster operations` command accepts a short execution id.

Most scripts need no change: the new commands and fields only add to what was there, and
`-o json` and `-o yaml` lose no key. Two things behave differently. A short execution id that used
to answer 422 is now looked up. A command whose id or name would put a blank, `.` or `..` segment
into a request now exits 2 before it sends anything, where it used to send the request.

### Added

- **`ankra cluster describe --managed-fields` shows who last wrote an object.** It reads the object live and lists each field manager with its operation, subresource and time, which is how to see what resized a pod in place (subresource `resize`), scaled a workload or edited its spec. Kubernetes keeps one entry per manager and subresource, so this is the latest write of each, not a full history. When the cluster cannot answer live, the command says the field managers are unavailable rather than that there are none.
- **Every `ankra cluster operations` command accepts a short execution id.** `steps`, `list <id>`, `retry`, `cancel` and `cancel-step` take the first 6 or more characters of an id, the way a report or a chat message abbreviates it, instead of answering 422. A short id is looked up among the most recent executions of the active cluster, or of the organisation when no cluster is selected. Two matches are refused and both are named.
- **`ankra cluster ovh nodes console-log` reads a node's serial console.** It asks the OVH compute API for the newest lines the VM wrote to its console, so it answers for a node that hung, where SSH, the in-cluster agent and the node's own logs cannot: a kernel panic, a soft lockup or an out-of-memory kill is often the last thing written there. The log goes to stdout and the notes to stderr, so it pipes into `grep` or a file. The platform returns at most the newest 1000 lines and says when older output may exist; `--lines` keeps fewer. Values that look like secrets, such as a token a boot script printed, are replaced with `[REDACTED:...]` markers before the log is stored, and the command says how many. A read that finished but failed, for example because the instance is gone, exits 1 with the provider's reason. It needs a platform that serves the console read, and it is offered for OVH clusters only.
- **`ankra cluster describe node <name> --kubelet-config` shows the kubelet's live configuration.** It adds the configuration the kubelet reports on `/configz`: the values in force once its flags and config file were merged, such as eviction thresholds, reserved resources, image garbage collection and max pods, which the Node object does not carry. A kubelet the platform cannot reach is reported as unreadable, with the reason, never as an empty configuration, and the rest of the describe output is printed as before. `-o json` and `-o yaml` carry it as `kubelet_config`, or `kubelet_config_error`.
- **`ankra cluster operations list <id>` says who started an operation.** The detail view has an `Initiated By` line naming the member or service principal the platform recorded. When it recorded nobody, for an automated run or an operation older than the field, the line says so instead of being left out. `-o json` carries `user_id` and `initiated_by` on every execution that `operations list` and `operations steps` print. `-o yaml` names them `userid` and `initiatedby`, the way it already names the execution's other fields, such as `createdat`.

### Fixed

- **`ankra cluster metrics query-range` says when a series was downsampled.** A long range could come back with far fewer points than the query produced, at a spacing nothing mentioned and with `truncated: false`, so it read as a complete answer at the `--step` you asked for. The Points column now reads `50 of 385`, and a note on stderr says how far apart the returned points are. `-o json` and `-o yaml` stay parseable and print the platform's own response.
- **`ankra cluster node-group delete <cluster> ..` can no longer delete the cluster.** The platform reads `..` in a request as "one level up", so deleting a node group named `..` reached the cluster itself, and a cluster with no volumes would be deprovisioned. The `ankra cluster node-group` commands, and the older `ankra cluster <provider> node-group` ones, now refuse a group name that is blank, has spaces around it, is `.` or `..` (also written `%2e%2e`), or contains `/`, and exit 2 before they ask or send anything. Any other command that would send such a request is stopped before it is sent, with the same exit 2, and is not retried as if the connection had dropped.
- **A `/`, `?` or `#` in an id you type can no longer turn a command into another one.** Ids and names were put into the request as typed, so `ankra cluster hetzner nodes cloud-init-log <cluster> 'abc/restart?'` would restart node `abc` instead of reading a log, with no prompt. Every id and name now goes to the platform as one piece, so a stray character can only make the command name something that does not exist.

## v0.68.0 - 2026-11-06

This release makes three cost commands say only what the platform knows. A credential outside
the projects you can see is named as that, not as deleted. A waste scan that did not finish reads
as unknown, not as no waste, and names the scans that did not finish. The reconciliation note
names the exchange rate an estimate was converted at, never 0.

`-o json` and `-o yaml` print the platform's own response, as before. On a platform that does
not send the new fields, every command prints what it printed before.

### Fixed

- **`ankra cost reconcile` no longer calls a credential outside your projects "deleted".** When you read the reconciliation with access limited to some projects (a token pinned to one, or a role on projects only), the platform now withholds which credential it is for a credential outside those projects that bills your clusters: no id, no name, no invoice number, no provider error. Its cost on your clusters is still shown. The CLI used to read the missing id as a deleted credential, and two such credentials would have shared one row label. Each now reads "a credential outside your projects", numbered when one provider has several, with a note saying what was withheld. A read that names every credential prints exactly as before.
- **`ankra cost savings` no longer says "no open findings" when the waste scan did not finish.** When a credential's scan failed, for example because its token expired, the waste line read "Waste: no open findings." although nobody knew whether there was waste. On a platform that reports an incomplete scan, the line now says the last scan did not finish, so no findings is unknown rather than none, or that a count of findings may be short. It then names each scan that did not finish: the credential and its provider with the provider's error, a scan with no credential name, and one line for scans by credentials outside your projects. A platform that does not list them gets a line saying so. If that list cannot be read, the command still succeeds, says so, and prints the reason on stderr. A complete scan, and a platform that does not report incomplete scans, print exactly what they printed before and make no extra request. `-o json` and `-o yaml` are unchanged; the platform's `waste.scan_incomplete` is already in them.
- **`ankra cost reconcile` names the exchange rate the estimate was converted at, not 0.** For an invoice in a currency other than US dollars or euros, the note under a credential said the estimate was converted "at 0": the platform now converts the month's euro figure there and sends no US-dollar rate, which is what the note read. The note now names the rate applied and the day of the ECB rates it came from, or says the built-in rate was used. When some of the month's euro figures were made later from older data, it says so. When a cluster's month recorded no euro figure, it says the estimate is the US-dollar figure at today's rate, so the difference includes the exchange rate's move since that month. An invoice in the currency of the figure it is compared with has no conversion and no note, as before. A platform that does not send the rate applied gets the sentence it always got.

## v0.67.0 - 2026-11-05

This release makes `ankra cluster apply` read `metadata.environment`, the field in a cluster
file that says what the cluster is for. Ankra uses that purpose to decide how much it may do on
the cluster without asking, so a file that declared `production` and was ignored left the cluster
with a label nobody had chosen.

One behaviour to notice: re-applying a cluster file can now change an existing cluster's
environment, but only where nobody chose the current label. A label a person or automation set
is never changed by a file; apply warns and prints the command that changes it. Installing this
release changes nothing on any cluster until you run apply.

### Fixed

- **`ankra cluster apply` now honours `metadata.environment`.** A cluster file that declares what the cluster is for used to be warned about and ignored, so a cluster imported from a file declaring `environment: production` was recorded with a default label nobody had confirmed. Apply now sends the declared environment when it creates the cluster. On a cluster that already exists it changes the environment to the declared one only where nobody chose the current label (the platform's default), using the same route as `ankra cluster update`. A label a person or automation set is never reverted by a file: apply leaves it, warns on stderr, and prints the `ankra cluster update` command that changes it. The platform records who chose the label from your credential: your own token records you, a service account records automation. A file whose environment already matches sends nothing, so a re-apply is not counted as a new confirmation. If the platform refuses the change (only a person can move a cluster off production), apply exits 1 and says the configuration itself was applied. A blank or over-long `metadata.environment` is now refused before anything is sent. `metadata.criticality` is still not read; its warning now suggests the full `ankra cluster update` command, `--environment` included. `ankra cluster list -o json` and `-o yaml` now include each cluster's `environment_source` (person, automation, default or unknown).

## v0.66.0 - 2026-11-05

This release adds `ankra cluster gateway-api`, which turns the Kubernetes Gateway API on for a
cluster Ankra already built, or shows where that stands. Until now you could only choose the
option when you created the cluster. The platform has served the route the command uses since
2026-11-05; on an older platform the command says so and exits 1.

Nothing else changed: existing commands keep their output and exit codes. Installing this release
changes nothing on any cluster or workload.

### Added

- **Turn the Kubernetes Gateway API on for a cluster that already exists.** `ankra cluster gateway-api` shows the platform's plan for a cluster Ankra built: whether the option is recorded, where the Gateway API CRDs come from and whether they are established, what the Traefik and cert-manager values still need, and who moves the enable on next. `ankra cluster gateway-api enable` prints that plan, asks, and turns the option on; it is idempotent, so running it again after the CRDs landed writes the values, and `--wait` follows it to enabled (exit 0) and exits 5 when `--timeout` runs out while the enable keeps going. A passing platform fault during `--wait` (a 5xx, a dropped connection) is tried again on the next poll instead of ending the follow; five in a row exit 1 and say the enable keeps going. With or without `--wait` it exits 1, with the reason on stderr, when the option is recorded but the platform needs a person: a conflict in the values, a failed CRD install or apply, a networking stack with no Ankra-installed Traefik and cert-manager to write into, a values write the platform took but could not push to the GitOps repository, or a refusal of the enable `--wait` repeats. It exits 8 with nothing changed when the platform cannot take the option at all, as on a cluster whose ingress Ankra did not install, and 2 for `--timeout` without `--wait`. `enable --help` lists every exit code. Values you wrote yourself are never changed. Needs a platform with the day-2 route; on an older one the command says so and exits 1.

## v0.65.0 - 2026-11-05

This release adds `ankra cluster stacks redeploy`, which re-runs a stack's members from
the terminal, with `--force` to get past a manifest conflict. That used to be reachable
only from the portal. The embedded agent skills now cover robots that reach several
projects, and what changing a robot's projects does to its secret.

Scripts have one thing to notice. The platform now answers Security Center reads for
the project you act in, so a script that read the whole organisation narrows to one
project unless it passes the new `--all-projects`. Installing this release changes nothing
on any cluster or workload.

### Added

- **`ankra cluster stacks redeploy <stack> [--force]` re-runs a stack's members from the terminal.** It prints the operations it started and every member it skipped, with the reason, and `-o json` gives the same result as JSON. `--force` is for a manifest whose apply failed with an error reading `conflict with "<manager>"`: the manifests this redeploy re-runs apply with server-side apply force-conflicts for this redeploy only, overwriting the conflicting fields on the live objects with the stack's values. The output names the manifests it forced, and says so when it forced none, because a manifest the redeploy does not re-run is not touched. That cannot be undone, and nothing is stored on the stack, so `--force` states the consequence and asks first; `--yes` answers it, and without a terminal `--yes` is required (exit 2 otherwise, nothing sent). It needs `clusters.write` on the cluster on top of `stacks.deploy`, and a token scoped without `clusters.write` is refused. Until now this was possible only from the portal's operation page. A platform that predates the route says so and exits 1 instead of reporting the stack missing.
- **`ankra security` reads take `--all-projects`.** The platform now answers Security Center reads for the project you act in, so a script that read the whole organisation narrows to one project unless it asks otherwise. `--all-projects` reads every project, like `ankra cost --all-projects`, and `--cluster` then takes the name of a cluster in any project. A pinned token or a member limited to projects is refused. The compliance frameworks, report and export stay the organisation's and do not take the flag, nor do `history` and `report-schedule`.

## v0.64.0 - 2026-11-04

This release lets you change which projects a registry robot reaches after it is
made, with `ankra registry robots update`, and limit a private Ankra Cloud zone to
the members who can reach one project, with `ankra org access-gateway set
--access-project`. `ankra exec`, `ankra cluster exec`, `terminal` and `debug` now act in
the project you chose.

Scripts have two things to notice. With `--project`, `ANKRA_PROJECT` or a saved
selection, `ankra exec` and the pod terminal commands now act in that project, where
they used to ignore it. `ankra org access-gateway get` prints one more line,
`Project:`; its `-o json` only gains `project_id`, and leaves it out when a zone has
no limit. Installing this release changes nothing on any cluster or
workload.

### Added

- **Change which projects a registry robot reaches after it is made.** `ankra registry robots update <name> --registry-project a,b` replaces the list: projects it keeps keep their access, and ones it gains get `--scope`, pull by default. Where the registry can change the robot in place its login and secret keep working. On Harbor a robot admin credential never can, so such a change needs `--new-secret`, which replaces the robot and shows the new secret once.
- **Limit a private Ankra Cloud zone to one project's members.** `ankra org access-gateway set <zone> --mode organisation --access-project <slug, name or id>` admits only the members who can reach that project, and `get` shows it. Leaving the flag out keeps the zone's current limit, so re-running `set` to change roles cannot widen access; `--access-project ""` removes it. With `--mode public` a project is refused rather than ignored.

### Changed

- **A read warns when the platform did not apply the project you selected.** Some commands, such as `security`, `alerts` and `services`, accept `--project` but can answer for the whole organisation. When the platform says it did not apply the project, the CLI now says so on stderr, so `-o json` output stays clean. Set `ANKRA_PROJECT_SCOPE_WARNING=off` to silence it. It needs a platform that sends the answer, and stays quiet otherwise.

### Fixed

- **`ankra cluster exec`, `terminal` and `debug` act in the project you chose.** A pod terminal did not send the project, so with `--project`, `ANKRA_PROJECT` or a saved `ankra project switch`, a cluster outside the organisation's default project closed the connection without saying why. It works now, and a project you cannot reach is refused.
- **`ankra exec` and the routing shims honour the project.** `--project`, `ANKRA_PROJECT` and the saved selection used to be ignored, so `ankra exec --check` looked for the repository in the default project only. It now looks in the project you chose, and answers no for a repository connected in another project, which makes a shim run the tool on this machine. The workspace itself still has no project on the platform.
- **The project help says what happens with no selection.** It said the CLI follows the project the portal shows. It does not: without a selection a token acts in its pinned project or the organisation's default, and switching project in the portal never moves the CLI. `ankra project current` also warns when the saved selection names a project you can no longer reach, since other commands will be refused.

## v0.63.0 - 2026-11-04

This release makes `ankra cluster draft` safe to run again on the same file: a
file is staged whole or not at all, and `--replace` swaps a stack's existing
draft for the file's version. It needs a platform with the whole-file route,
which platform.ankra.app has had since 2026-11-04. `ankra pipeline logs` no
longer exits 0 when the log stream breaks. One registry robot can now reach
several projects. `ankra application deploy` and `ankra application
platform` take a cluster's name, `ankra skills install` no longer leaves
root-owned skills behind when run under sudo, `ankra cost events` stops printing
a move it cannot attribute as an event's own, and `ankra cost` says how many of
a day's hours were measured and how many estimated.

Scripts have more to notice than usual. `ankra pipeline logs` exits 1 when the
stream breaks or closes under a running step, or when a replay breaks off, where
it used to exit 0, and with `--follow` it exits 1 after 10 failed connections in
a row. A failed `ankra cluster draft` exits 3
when the cluster is missing and 7 when your role may not write, where it used
to exit 1, and a 404 now fails where it used to print "no changes" and succeed.
`ankra application deploy --cluster` with a name no cluster carries exits 3. A
personal `ankra skills install` under sudo exits 2. An `ankra cost events` row
whose move is unknown reads differently, and `ankra cost object` and `ankra cost
namespaces` print the measured and estimated split. `-o json` only gains
`replaced_draft_id`, `project_access`, `hours_measured`, `hours_estimated`,
`hours_missing` and `estimated_hours`, and leaves each out when it is empty.
Installing this release changes nothing on any cluster or workload.

### Added

- **One registry robot can reach several projects.** `ankra registry robots create --registry-project` now takes a repeated or comma-separated list of up to 20 projects, so a consumer that installs a chart from one project and pulls its images from another needs one robot and one pull secret. On a Harbor your organisation runs, the `--admin-credential` must be allowed to make system-level robots: a system administrator, or a system-level robot with robot create, read, list and delete at system level that itself holds the access on every project.

### Fixed

- **`ankra pipeline logs` no longer exits 0 when the log stream breaks. This changes the exit status a script sees.** A stream that dropped under a running step used to print `Log stream fault: ...` and `Log stream ended.` and exit 0, so automation reading the exit status stopped collecting the log of a build that was still running. Without `--follow` the command now exits 1, says the output is incomplete, and gives the `--follow --replay` command that reads all of it again. A stream that closes under a running step with no fault at all exits the same way. With `--follow` it reconnects after the last line it printed, waiting 2 seconds and doubling to 30 after each failed connection, and exits 1 with the same message once 10 connections in a row fail; a connection that carried a line or stayed up for 30 seconds starts that count again. A stream that breaks as the step concludes is finished from the platform's retained log stream, so no section is lost, and exits 0 only if that replay finishes. A replay that breaks off, which used to exit 0, now exits 1. Reading a step that finished normally still exits 0, and nothing here touches the step itself: a broken log stream is not a failed build. Stderr now says `Log stream interrupted (...)` where it said `Log stream fault: ...`, so a script matching that text has to change too.
- **`ankra pipeline logs` reads a step whose log failed to archive.** A step log whose upload failed used to stop the command with the archive's error, even while the platform's retained log stream still held the output. The command now says why the archive was not read and replays that stream, as it already did for a log still being archived. A step with no retained stream still reports the archive's error.
- **`ankra cluster draft` stages a file whole or not at all, and `--replace` discards a stack's existing draft.** The stacks used to be sent one at a time, so a refusal part way through left the earlier stacks staged, and running the command again then failed on those. Now every refusal in the file is reported at once and nothing is staged until the file is clean. A stack that already has a draft is still refused; `--replace` discards that draft, including edits made to it, and stages the file's version. It asks first, needs `--yes` without a terminal, and refuses a draft a data run is still waiting on. This needs a platform that has the whole-file route. On one that does not, the command says so and stages nothing.
- **A failed `ankra cluster draft` keeps its exit code, and a 404 is no longer read as "no changes".** A missing cluster now exits 3 and a role that may not write exits 7, where every failure used to exit 1. A 404 used to print "no changes" and succeed, with nothing staged. `-o json` keeps its one entry per stack, and adds `replaced_draft_id` when a replace discarded a draft.
- **`ankra skills install` no longer gets stuck on root-owned skills.** Run under sudo, which is also how `sudo ankra upgrade` refreshes them, it wrote skills owned by root into your home directory, and every later install and refresh then failed with `permission denied`. A personal install under sudo now exits 2 and asks you to run it as yourself, and `sudo ankra upgrade` still replaces the binary but reports the refresh as not done. One assistant failing no longer stops the rest, the command exits non-zero after trying them all, and a permission failure prints the `sudo chown` that repairs it. Installs into a repository with `--dir` are unchanged.
- **`ankra application deploy --cluster` and `ankra application platform --cluster` take the cluster's name.** Like every other cluster-scoped command, the name `ankra cluster list` shows now resolves to the cluster's id before the request is sent. Before, the name went to the platform as written and the deploy failed with an internal server error; a name no cluster carries now exits 3 (not found) and nothing is deployed. An id is still sent as it is, with no extra request.
- **`ankra cost events` no longer prints a window's move as a node-count change's own when the platform cannot say what the nodes moved.** A change in node count alone, in a window whose run rate went against that count, did not make the move by itself when the cluster's node types were not recorded for both hours: nodes of another type, or another spot and on-demand mix, may or may not have caused it. The platform marks such an event `node_types_unknown`, and the CLI printed the window's move as if it were the event's, for example `+$110.88 (node types unknown)`. The row now reads `unknown (node types not recorded; went the other way: +$110.88)`, with the platform's note under it, and `ankra cost events --help` explains it. A node-count change whose nodes were only added across a falling run rate, or only removed across a rising one, reads `unknown (went the other way: ...)` like a start or stop does. A platform that does not send the status yet is unaffected.
- **`ankra cost` says how many of a day's hours were measured and how many estimated.** When no metering pass ran for an hour, a later pass fills it in at its own rate: the hour is in the figure, so it counts as metered, but nobody measured it. A day with such hours used to read `24 of 24 h` with no sign of it. Now `ankra cost object` names each whole day that has them (`2026-10-25 was metered 24 of 24 h: 22 measured, 2 estimated.`), and says the split on today's line and beside a day short of metered hours. That short day's missing hours are the platform's own count; behind several clusters, 24 minus the hours metered was wrong. Behind several clusters each count is one cluster's worst, so it reads `per cluster at least 20 measured, at most 4 estimated`. The month line names both counts, and `ankra cost namespaces` says which days include estimated hours. A platform that does not send the counts yet is unaffected, and nothing is ever said to be all measured. `-o json` passes the fields through as served.

## v0.62.0 - 2026-11-04

This release lets you read a stack's pending draft before you deploy it, which
matters most for a clone: `ankra cluster stacks show-draft` prints every member
of the draft with its content decoded. A run that is blocked now says what it is
waiting for, and `ankra cluster backups status` says why the backup components
are not running when the platform knows.

Scripts have little to notice. For a blocked run, `ankra runs get` prints one
more line and `ankra cluster stacks clone --wait` makes its status line longer.
`ankra cluster backups status` prints one more line when there is a reason to
give. `-o json` only gains `blocked_detail` and `backup_stack_issue`, and leaves
both out when they are empty. Installing this release changes nothing on any
cluster or workload.

### Added

- **`ankra cluster stacks show-draft <stack>` prints a stack's pending draft in full.** Every member, what it waits for, and its content decoded, so a clone's draft can be reviewed before `deploy-draft`. `-o json` carries the same. A draft left a day without an edit is removed, so read it within that day.

### Changed

- **A blocked run says what it is waiting for.** `ankra runs get` shows a `Waiting for:` line, and `ankra cluster stacks clone --wait` adds the same sentence to its status line. A run waiting on a deploy names the `show-draft` and `deploy-draft` commands that move it.
- **`ankra cluster backups status` says why the backup components are not running**, on a `Why:` line, when the platform knows.
- **`ankra cluster stacks protect` understands a data plane whose install is blocked.** It says the data plane is not installing and that a capture started now waits until that is fixed.

## v0.61.0 - 2026-11-04

This release adds `--gateway-api` to the nine self-managed cluster create
commands, so a new cluster's Traefik can serve the Kubernetes Gateway API next
to Ingress. Notification routes now show and choose their project, a project can
have its own AI board channels, and `ankra skills` is easier to read.

Three changes a script can notice. The `ankra alerts routes list` table has a
new Project column, so a script reading columns by position has to shift; `-o
json` only gains `project_id`. `ankra skills` on its own now prints a status
summary instead of the help. `ankra skills clients -o json` can report
`installed: false` for an assistant that shares a skills directory with another
one, until its own instructions file carries the Ankra block. Installing this
release changes nothing on any cluster or workload.

### Added

- **`--gateway-api` on the self-managed cluster create commands.** `ankra cluster hetzner create`, and the OVHcloud, UpCloud, DigitalOcean, Scaleway, AWS, Ankra Cloud, Proxmox and Morpheus create commands, take `--gateway-api` to have the networking stack's Traefik also serve the Kubernetes Gateway API next to Ingress. The cluster gets the Gateway API CRDs, a GatewayClass named `traefik` and a shared Gateway named `traefik-gateway`, and external-dns publishes HTTPRoute hostnames the way it publishes Ingress ones. It is off by default, and a create without it sends the same request as before. It needs the networking stack: `--gateway-api` together with `--include-networking=false` (or `--external-cloud-provider=false`, which turns networking off) exits 2 before anything is sent. It is chosen at create time only for now, and needs a platform that accepts the option.
- **Notification routes show and choose their project.** Since the platform delivers a project's notifications only through that project's routes (and organisation-wide ones), `ankra alerts routes list` gains a Project column (the project's name where the CLI can list projects, its id otherwise, or `organisation-wide`), the route detail printed by `create` and `update` shows it, and `-o json` carries `project_id` (`null` for an organisation-wide route). `ankra alerts routes create` takes the global `--project <id|slug|name>` as the route's project and a new `--organisation-wide` for a route that delivers every project's notifications and the organisation's own; with neither it still lands in your current project, as before, and the help now says so. `ankra alerts routes preview --project <project>` evaluates the notification as one of that project's and prints which project the walk used. Needs a platform with project-aware notification routing.
- **`ankra tickets settings projects list|set|remove` gives a project its own AI board channels.** A ticket of a project with a channel of its own now opens its board thread in that Slack channel or Teams conversation instead of the organisation's. `list` shows the projects that bind channels; `set <project> --slack-channel C123 --teams-conversation 19:...` binds them, changing only the providers passed, and `--clear-slack` / `--clear-teams` drop one so it falls back to the organisation's channel; `remove <project>` asks first and drops both. Changing them needs an organisation admin, and a project outside the organisation exits 3.

### Changed

- **`ankra skills` is easier to read.** Run on its own, `ankra skills` now
  shows which assistants on this machine have the skills (with a count such as
  `25/25`, or `1/25` for a partial install) and the commands to go further,
  instead of only printing help. `ankra skills list` shows one line per skill
  with what it covers, fitted to the terminal; `--long` (`-l`) brings back the
  full descriptions. `ankra skills clients` is an aligned table with the
  install state first. `install` and `uninstall` print a short checklist per
  assistant (`✓ skills 25 installed`) rather than one line per skill. Output is
  coloured on a terminal and plain when piped or when `NO_COLOR` is set; `-o
  json|yaml` is unchanged.
- **`ankra skills clients` no longer reports an assistant as installed only
  because it shares a skills directory with another one.** GitHub Copilot,
  Windsurf, Cline and the generic AGENTS.md client share `~/.ankra/skills`, so
  installing for Zed used to mark all of them installed; each now counts only
  once its own instructions file carries the Ankra block, matching what
  `ankra upgrade` and `ankra skills uninstall` already did. The `installed`
  field in `-o json` follows the same rule.

## v0.60.1 - 2026-11-04

This release fixes `ankra application add --wait` and `ankra application ship`,
which stopped right after registering an application because the platform now
reports analysis progress as a list of steps. Installing this release changes
nothing on any cluster or workload.

### Fixed

- **`ankra application add --wait` no longer fails right after registering the application with `cannot unmarshal array into Go struct field applicationAnalysisState.creation_progress of type string`.** The platform now answers `creation_progress` as a list of steps (or null), not a sentence. `--wait` decodes the list, prints the newest step as a line such as `AI generate files...` or `Fetch repository tree: Found 42 files`, and still ends on the setup pull request or the platform's failure reason. A platform that still sends a sentence is printed as before.

## v0.60.0 - 2026-11-04

This release lets the CLI show and change the AI board's structure: which
ticket a ticket sits under, what stands under it, and how tickets link to each
other. `ankra tickets get` shows all of it, and `nest`, `detach`, `links`,
`link`, `unlink`, `close --duplicate-of` and `create --parent` change it. Ticket
numbers now also find chat-fix receipts. Installing this release changes nothing
on any cluster or workload.

### Added

- **`ankra tickets` shows and changes the board's structure.** `ankra tickets get` now says which ticket a ticket sits under and whether that ticket carries its work (a symptom) or it is a sub-ticket of it, how many open symptoms and sub-tickets stand under it and how many of those wait on a person, every ticket directly under it with its role, and its links in both directions, worded as the board words them ("Duplicate of", "Duplicate of this ticket", "Recurrence of", "Came back as"). A part it could not read is said to be unread, never shown as empty, and the command then exits 1 after printing the rest. `-o json` prints the ticket as before, now with `parent_ticket_number`, `parent_ticket_title`, `parent_ticket_status`, `child_role`, `sub_ticket_count`, `open_sub_ticket_count`, `live_symptom_count` and `symptoms_needing_person_count`. New commands: `ankra tickets nest <ticket> --root <ticket>` moves a ticket under a root as a symptom and `detach` stands it on its own again; `links`, `link` and `unlink` list, add and remove links (`unlink` takes a link id or the ticket at the other end, and removes a link another ticket holds through that ticket); `close` closes a ticket with a resolution, and `close --duplicate-of T-42` closes it as a duplicate and links it to the keeper in one step, then names the keeper the platform linked, which can be another ticket when the one named is itself a duplicate or a symptom; `create` files a ticket, and `create --parent T-42` files a sub-ticket. `ankra tickets list` takes `--parent` to list the tickets under one, with their role, and `--top-level`. A refused write prints the platform's sentence and exits 2 when the request named the wrong thing, 3 when the ticket is not in your organisation and 1 when the tickets' state refused it. `close --duplicate-of` needs a platform that accepts `duplicate_of`; on one that does not, the ticket is closed without a link, and the command says so, exits 1 and prints the `ankra tickets link` command that adds it.

### Fixed

- **`ankra tickets get`, `comment`, `decide` and every other ticket command find a chat-fix receipt by its number.** The board leaves receipts (the records of writes a person made through the AI chat or MCP) out of its listing unless asked, and the CLI looked a number up in that listing, so `ankra tickets get T-1298` answered `ticket T-1298 not found` for every receipt, open or closed, while the ticket page and MCP showed it. A number is now looked up with receipts included, by the platform's exact-number search first, so a ticket older than the 2000 most recently updated is found too.

## v0.59.0 - 2026-11-03

This release lets the CLI decide a preserved GitOps path: a file in a cluster's
GitOps repository that Ankra did not write, which it keeps instead of
overwriting. `ankra cluster gitops preserved list|show|resolve` shows what
differs and records which version wins, after previewing what the choice
discards. Installing this release changes nothing on any cluster or workload.

### Added

- **`ankra cluster gitops preserved list|show|resolve` decides a preserved GitOps path from the CLI.** A preserved path is a file in a cluster's GitOps repository that Ankra did not write, such as a cluster file edited by hand. Ankra keeps Git's version instead of overwriting it, so its own later changes to that file (a new add-on, a chart version it rolled) never reach Git until someone decides which version wins. These are not merge conflicts, so `ankra cluster gitops conflicts resolve` could not decide them, and a cluster with no conflicts and an undecided preserved path could only be fixed with a hand-built API call. `list` shows each file with when it was detected, its decision, whether its content is withheld and why, and how many differences the platform found. `show <path>` prints those differences key by key, with Git's and Ankra's value where the platform shows them and `(masked)` where it does not. `resolve <path> --keep git|ankra` records the decision: `--keep git` imports Git's version and the cluster changes to match it, and `--keep ankra` (or `--keep cluster`) writes Ankra's version into Git over the edit made there. Before it asks, `resolve` lists what the choice discards: the stacks and add-ons only one version declares, folded into one line each, and the values that change. It also warns when keeping Git's version would drop `encrypted_paths` entries that Ankra declares, which would deploy SOPS ciphertext as the value. It reads the file's two content digests from the platform itself, so a decision covers exactly the versions it showed. It needs `--yes` when there is no terminal to ask on. `--withdraw` removes a recorded decision without changing anything in Git or on the cluster. A file that changed since it was read, a decision someone else already recorded, and Ankra's version over SOPS-encrypted content are each refused with the command to run next. A missing `clusters.write` exits 7, a path that is no longer preserved exits 3, and `-o json` returns the platform's answer. `ankra cluster gitops status` now names these commands instead of the API route. `ankra cluster gitops conflicts list` points at undecided preserved paths when there are no conflicts, and `conflicts resolve` points at `preserved resolve` when it is given a file path. Needs a platform that serves the preserved-path routes to API tokens.

## v0.58.0 - 2026-11-03

This release makes `ankra cluster stacks clone --with-data` say why no data
was carried instead of blaming an old platform, and warns that deploying the
draft it left would start its databases empty. `ankra org access-policy`
commands now name the organisation they read or proposed for.

`ankra pipeline get -o json|yaml` now prints the run as the platform sent it.
Scripts reading `-o json` get more fields, and a field the platform does not
send is left out rather than printed as `null` or `""`. **Scripts reading
`-o yaml` need new key names:** the old output used lowercased field names
under `pipelinerun` (`pipelinerun.runid`, `queuereason`), and the keys are now
the same snake_case names as `-o json` at the top level (`run_id`,
`queue_reason`). Installing this release changes nothing on any cluster or
workload.

### Fixed

- **`ankra cluster stacks clone --with-data` says why no data was carried.** When the platform cloned a stack's configuration but could carry none of the selected data, the command exited nonzero claiming the platform predated clone-with-data, even though the platform had answered with its reasons in `data_warnings` (for example, a database whose owning member the clone could not rewrite). Those reasons were only visible with `-o json`. The error now lists them, names the draft that was created, and warns that deploying that draft would start its databases empty. The printed result above it no longer says `Stack cloned successfully!` or suggests `deploy-draft`, which contradicted that warning. The old diagnosis is kept only for a platform that names no run and gives no reason.
- **`ankra pipeline get -o json|yaml` prints the run as the platform sent it.** The command decoded the run into this CLI's own types and encoded those again, so any field the platform added after the CLI was built was missing from the output, with nothing to say so. Each step's `memory_working_set_peak_bytes`, for example, was absent even though the platform reported it, and a script reading the output concluded it was unset. The output is now the platform's document with `time_saved` added as its last field, so every field the platform sends appears, including ones this CLI does not know about yet. A field the platform does not send is no longer printed as `null` or `""`. `ankra pipeline run --wait` and `ankra pipeline rerun --wait` with `-o json|yaml` print the finished run the same way. In `ankra pipeline get --watch -o json`, each event's `run` and `step` now come from the platform's document too, as the help always said; the run carries no `steps` member, because every step has its own event. The readable `Resources used` section also gives each step's working-set peak beside its memory peak. The working-set peak leaves out page cache, which fills whatever room a step has, so for a step whose memory peak reached its request, it is the closer measure of what the step needed.

### Changed

- **`ankra org access-policy get`, `set`, `proposals` and `proposal` say which organisation they read or proposed for.** Each prints an `Organisation:` line with the organisation's name and id, and `-o json` and `-o yaml` carry `organisation_id` and `organisation_name`. They act on the selected organisation unless `--org` (or `ANKRA_ORG`) names another, and nothing used to show which one answered, so a read made in the wrong organisation looked just like the right one. A proposal id that is not in the organisation read still exits 3, and the message now names the organisation that was searched and points at `--org`. Needs a platform that names the organisation; with an older one the line is left out.

## v0.57.2 - 2026-11-03

This release makes `ankra cost cluster` show each component at its real
monthly figure, so a part that costs less than a cent an hour no longer reads
`0.00` and the components add up to the run rate once the platform sends
monthly figures. Installing this release changes nothing on any cluster or
workload.

### Fixed

- **`ankra cost cluster` shows a component under a cent an hour at its real monthly figure.** The run rate by component multiplied each whole-cent hourly figure by 730, so a part that costs less than a cent an hour, such as a stopped cluster's volumes, read `0.00` a month, and the components could miss the monthly run rate by a few cents. Once the platform sends each component over a month, computed from its full-precision hourly price, the table reads those figures, and the compute, storage, network, control plane and bastion lines add up to the run rate. On a platform that does not send them yet, the table reads as before. `-o json` and `-o yaml` print the platform's response as sent, unchanged.
- **A secret you generate with `ankra secrets create --generate` no longer expires after a day.** It is kept until you delete it, like a secret whose value you supply, and `--ttl` still gives it an expiry (at most 168h for a generated secret). The `create` help, the `--ttl` flag and the `ankra-sops-secrets` skill now say so. Secrets an Ankra AI conversation generates for itself still expire after a day unless a deployed resource references them.

## v0.57.1 - 2026-11-03

This release makes `ankra cost ledger` say when an approval has lapsed, so its
rows agree with the expected total above them. It also stops `ankra cost
settings` from promising a network egress estimate that no figure includes.
Installing this release changes nothing on any cluster or workload.

### Fixed

- **`ankra cost ledger` says when an approval has lapsed.** An approval lasts seven days, and the platform leaves a change approved longer ago that never started out of the expected total in the header, because it will not run. The table still printed it as `approved · not run yet` with its amount, so the rows and the total disagreed. Such a row now reads `approval lapsed`, with a note under it that its expected saving is not in the total and how to approve it again. A right-size rollback approved that long ago reads `approved · may have lapsed`: its approval stands only if it is confirmed to undo its right-size, which the ledger does not check, and the note points at `ankra cost decisions get`, which does. `-o json` and `-o yaml` carry the platform's `approval_expired` as sent. On a platform that does not send it yet, the ledger reads as before.
- **`ankra cost settings` no longer says the network egress estimate changes a figure.** Nothing meters network egress yet, so `--include-egress` is stored and no cost figure includes egress, whichever way it is set. The `cost` and `cost settings set` help, the `--include-egress` flag and the `cost settings get` line now say so, instead of promising an estimated egress charge that applies to every figure.

## v0.57.0 - 2026-11-03

This release points `ankra cost autopilot get` at the project you act in, like
the other cost reads, and adds `--all-projects` to list every project's
clusters. Once the platform scopes the list, a script that read every cluster
from it needs `--all-projects`. It also makes `ankra cost reconcile` say what a
stated difference covers, and makes `ankra cluster get` and `ankra cluster
describe` with `-o json|yaml` say on stderr when the platform could not vouch
for the object.

### Fixed

- **`ankra cost autopilot get` lists the clusters of the project you act in, and takes `--all-projects`.** It was the one cost read that took no project flag, so it could not be pointed at another project or at the whole organisation like `ankra cost summary`. It now reads the project you act in, the global `--project` flag picks another one, and `--all-projects` lists every project's clusters. The policy itself is the organisation's and reads the same in every project. Once the platform says whose clusters it listed, a line above the list names the project, and adds `(partial: only the clusters you may read are listed)` when your cluster permissions left some out. A list cut short that way says so even when the platform names no project for it, and `ankra cost summary` does the same for its rollup, so a partial answer never reads as a complete one. A platform that does not scope the list yet still lists every cluster, with no line.
- **`ankra cost events` says when a start or stop did not make the move in its window.** A start alone in a window whose run rate fell, or a stop alone in one whose run rate rose, did not cause that move: something else did. The platform marks such an event `contradicted`, and the CLI printed the window's move as if it were the event's, for example `-$300.00 (contradicted)`. The row now reads `unknown (went the other way: -$300.00)`, with the platform's note under it.
- **`ankra cost reconcile` now says what a stated difference covers.** The platform states the difference between the invoice and the estimate only over the clusters metered for the hours they existed (allowing a missed hour or so), never over the whole invoice, but the table printed it as a bare percentage, so +0.17% read as the accuracy of the whole bill. A new Difference covers column gives how many of the invoice's clusters it is taken over, the share of the billed amount they hold, and the share of all the named clusters' hours that was metered for them; a share the platform could not give reads unknown, never 0%, and a platform that predates the field reads "not reported" rather than "no cluster fully metered". The command's help no longer claims the estimate must cover every hour of every cluster before a difference is stated. A read for the project you act in (the default) now says the invoice total was withheld, and that --all-projects reads all of it, instead of reading unknown, and a credential whose invoice is counted under another one that reads the same provider account names that credential.
- **`ankra cluster get <kind> <name>` and `ankra cluster describe` with `-o json` or `-o yaml` now say on stderr when the platform could not vouch for the object.** That means the cluster did not answer and the platform fell back to its last rows, or the agent's watch reported trouble. Before this, a pod last seen before an API server outage printed exactly like the live one, with nothing to say it was 24 minutes old. The object on stdout and the exit code are unchanged, and a routine cache hit stays silent. A script that merges stderr into its JSON with `2>&1` gets the extra line on those reads only.
- **`ankra org ci-settings` names one more reason a CI pool member takes no runs: its agent cannot reach the cluster's Kubernetes API.** The agent can read as online while that is true, so "offline or does not run pipeline steps" sent readers looking in the wrong place.

## v0.56.0 - 2026-11-02

This release gives a cluster's Ankra Workspaces a storage class of their own,
apart from the one pipeline steps use, with `ankra cluster agent ci set
--ankra-workspace-storage-class`. Left empty, which is every cluster today,
workspaces go on inheriting `--storage-class`.

### Added

- **`ankra cluster agent ci set --ankra-workspace-storage-class <class>` gives a cluster's Ankra Workspaces a storage class of their own, apart from the one pipeline steps use.** Until now both read `--storage-class`. An Ankra Workspace stays off the nodes pipeline steps run on, so a class only those nodes can use left every workspace on the cluster Pending for good, and the same write replaced each of them at its next use, stopping whatever ran in it. Left empty, which is every cluster today, workspaces go on inheriting `--storage-class` and nothing changes. To move pipeline steps to such a class with no workspace replaced, first pass the class the workspaces use now, then change `--storage-class`. On a cluster whose storage class is empty the workspaces use the cluster's default class with no name at all, so naming a class there replaces each of them once. Naming a different class replaces each workspace at its next use, and an empty value goes back to inheriting. The write restarts no agent and reaches no pipeline step. `ankra cluster agent ci get` shows the class as `Ankra Workspace class`, and says when it is inherited. A platform that predates the setting shows no such line, and a `set` that names the class there fails rather than reporting it as stored.

### Fixed

- **`ankra cluster agent ci set --storage-class` now says what it does to Ankra Workspaces.** Its help described only pipeline step workspaces. It now says that pipeline steps take the class at the next agent re-render, and that Ankra Workspaces on the cluster with no workspace class of their own are replaced on next use.

## v0.55.0 - 2026-11-02

This release lets you set what the merge train's auto-admit waits for and which
paths keep waiting, with `ankra pipeline train enable`, and read both back with
`ankra pipeline train list`. It also lets you switch a cluster to a workspace for
each pipeline step with `ankra cluster agent ci set --step-workspaces`. On a
platform that predates a setting, a command that names it fails rather than
reporting it as stored.

### Added

- **`ankra cluster agent ci set --step-workspaces off|shadow|on` sets whether a pipeline that declares `workspace.mode: per_step` gets a workspace for each step**, so its steps can run on different nodes rather than on one volume that keeps the whole run on one node. `off` is every cluster's default and runs every pipeline on the shared volume. `shadow` still does, and records the mode each `per_step` run would have taken under `on`, which is how to check a cluster first. `on` gives each step its own workspace; it needs an agent that advertises step workspaces and a ready backup vault to hand files between steps through, and a run without either stays on the shared volume. A run takes its mode at its first step and keeps it, so a run already started finishes in the mode it has. `ankra cluster agent ci get` shows the mode and whether the cluster's agent advertises step workspaces, and says so when the mode is `on` but the agent cannot do it. A platform that predates the setting shows neither line, and a `set` that names the mode there fails rather than reporting it as stored.
- **`ankra pipeline train enable --auto-admit-criterion green|ready_shadow|ready` sets what the merge train's auto-admit waits for, and `--auto-admit-protected-paths <glob,...>` sets the paths that keep waiting.** `green` is every repository's default: a pull request enters once its own run has passed. `ready_shadow` still does that, and records which pull requests `ready` would have added while their own run was going, as `ready_shadow_admit` in `ankra pipeline train list`, so you can read what `ready` would do first. `ready` adds a pull request when it is marked ready, before its own run has passed, unless a step of that run already failed; if its own run fails before its car has passed, it leaves the train. A pull request that changes a protected path keeps the green rule and waits for its own run to pass. At `ready` the car's run is the only run that has to pass before the merge, so use it only once your cars run everything your pull request runs do. `--auto-admit-protected-paths-default` restores the default list, `--auto-admit-protected-paths-none` protects nothing, and an empty `--auto-admit-protected-paths` is refused, so a script whose variable came out empty cannot switch the protection off. A flag you leave out keeps its value. A service account token may set `green` or `ready_shadow`; it may not set `ready` or change the paths, and the platform's refusal says so.
- **`ankra pipeline train list` shows the criterion and the protected paths.** `-o json` and `-o yaml` carry `auto_admit_criterion`, `auto_admit_protected_paths` and `auto_admit_protected_paths_is_default`. With the criterion at `ready`, the auto-admit line says pull requests enter when they are marked ready rather than when they are green. A platform that predates the criterion shows no such lines and no such keys, and an `enable` that names one there fails rather than reporting it as stored.

## v0.54.0 - 2026-11-01

This release makes `ankra cost decisions approve` show you the plan before it
approves it, and ask. Scripts that approved by decision id alone now need
`--yes`, or `--plan-hash` from `ankra cost decisions get`. It also stops the
cost commands reading silence as good news: `ankra cost summary` says what the
platform did not report, and a filtered `ankra cost decisions list -o json`
keeps every field the platform sent.

### Changed

- **`ankra cost decisions approve` without `--plan-hash` shows you the plan and asks before approving it.** In v0.53.0 the command read the proposal and approved whatever plan that read held, so the platform's check that the plan had not changed could never refuse it, and the person approved a plan they never saw. It now prints the plan on stderr first, in plain words where it can: the kind, the cluster, for a right-size the node group, the instance types it moves from and to and which nodes, the expected saving, the plan itself and its `plan_hash`. Then it asks `Approve exactly this plan? [y/N]`; declining approves nothing and exits 4. The approval names the `plan_hash` shown, so a plan that changed after it was shown is still refused. The new `--yes` approves the plan just shown without asking. **Scripts that approve without `--plan-hash` now need `--yes`:** without a terminal, or with `-o json|yaml`, the command no longer approves a plan nobody saw. It exits 2 before reading anything and says to pass `--plan-hash` from `ankra cost decisions get`, or `--yes`. `--plan-hash` works as before.

### Fixed

- **The v0.53.0 cost readings depend on a platform update that is still rolling out.** The v0.53.0 notes describe `ankra cost summary` naming the clusters it has no price for (`unpriced_cluster_count`) and the hours the month so far was not metered (`month_hours`), `ankra cost events` naming a `metering_gap`, and `ankra cost object` marking `incomplete` days. The CLI shows each of these only once the platform sends it, and the platform's side of them is rolling out separately from the CLI. Until it does, `ankra cost summary` printed nothing about them, which read as every cluster priced and every hour metered. It now says what the platform did not report, for example `The platform did not say how many clusters in scope it could not price, so these figures may leave some out.` A platform that sends a count of 0 gets no line, as before.
- **`ankra cost decisions list --kind` and `--cluster` with `-o json|yaml` print the platform's document, less the proposals filtered out.** They printed the CLI's own encoding of the remaining proposals instead, which dropped any field the CLI does not know yet. The output is now the platform's document with only the matching proposals and their unsettled ids, as `ankra cost decisions list` without those filters already printed.

## v0.53.0 - 2026-11-01

This release adds `ankra services disconnect`, which takes one application off
a managed service that keeps running for the others. It also names the CLI,
the coding agent and the command on every request to the Ankra API, so the
platform can record which agent did what on an organisation's audit log once
its side of the change rolls out. The cost commands now say when a figure is a floor or unknown, rather than
showing it as a drop or as zero.

### Added

- **Your organisation's audit log names the coding agent behind a CLI command.** Every request now sends a `User-Agent` of `ankra-cli/<version> (<os>; <arch>)` and the command path, such as `cluster kube-token`. When the CLI runs under a coding agent, it also sends the agent and its version and a digest of the agent's session. Claude Code, Codex, Cursor's agent, Gemini CLI, GitHub Copilot, opencode, Augment and Antigravity are detected from the variables they set in the shells they run, and any agent that sets `AI_AGENT` is detected too. Once the platform's side rolls out (separately from this release; until then it ignores the headers), the audit rows of what a command did, such as a kube-token mint, name the agent, so agent-driven cluster access can be told apart from a person at a terminal. The command never carries its arguments or flag values, and the agent's session id never leaves the machine, only a digest of it. A person in Cursor's or Replit's own terminal is not named an agent. `ANKRA_AGENT=<name>[/<version>]` names an agent the CLI does not detect. `DO_NOT_TRACK=1` or `ANKRA_TELEMETRY=off` sends the `User-Agent` only. These headers go only to the Ankra API's own host: a redirect to another host, a GitHub download or a storage upload URL carries none of them.

- **Disconnect one application from a managed service with `ankra services disconnect <service> --application <app>`.** The service keeps running for its other applications and nothing is deleted. The command first prepares the platform's review and prints every statement of it in the platform's words: the variables the application stops receiving, that the shared credential is not revoked (the application keeps the password it has) and how to rotate it if the application must no longer authenticate, which deployed workloads read the connection Secret (those Ankra attached roll on the next deploy, those that refer to it by hand need a person), whether the namespace loses access to the service's port (`--keep-network-access` keeps it), when it takes effect and what stays. It disconnects only after a yes at the prompt or `--yes`; declining, or running without a terminal and without `--yes`, exits 4 and changes nothing. `--environment` chooses among an application's environments and `--consumer` names one consumer by id. When the service gives the application its conventional names (`DATABASE_URL`, ...) and another service of the same kind is connected, `--names-from <service|none>` says who gives them from now on; without it nothing is confirmed. `--review-only` shows the review and confirms nothing, and `-o json|yaml` prints the review or the confirmed disconnection on stdout. `ankra services get` lists the applications still being disconnected, with the phase and what it waits for.

### Fixed

- **`ankra cost decisions execute --acknowledge-no-snapshot` sends the consent naming what a waste cleanup removes.** The platform names a consent for each kind of waste it cleans up: a volume, a stopped server, an address, a load balancer. The CLI sent the general no-snapshot consent for every one, so what you agreed to was not recorded against the kind of resource you were removing. For a waste cleanup the CLI now reads the waste listing, finds the finding the proposal cleans up and sends the consent naming its kind, and the prompt names the resource and what you agree to, in the platform's words. On a platform that names no such consent it sends the general consent as before, which the platform takes for a single finding; when the listing cannot be read it does the same and says so.
- **`ankra cost decisions approve` approves the plan you reviewed, or nothing.** The cost autopilot and the web page refresh proposals nobody has decided yet, so a plan could change between reading it and approving it, and the approval landed on a plan nobody had seen. `ankra cost decisions get` now shows each plan's `plan_hash` and the command that approves exactly that plan: `approve --plan-hash <hash>`. Without the flag, `approve` reads the proposal first and approves the plan that read shows. When the plan has changed since, the platform refuses the approval and approves nothing. The command then exits 1 and names the plan the proposal holds now, so you can read it and approve it again. On a platform that predates `plan_hash`, the approval names no plan, as before.
- **`ankra cost events` says in plain words when a cluster was not priced for part of an event's window.** When Ankra did not price a cluster for some hours between the hour before an event and the first hour after it (for example a start after a stop the cluster was not metered through), the platform marks the event `metering_gap` and sends no move for it, because the cost before and after the gap cannot be told apart from the cluster leaving or entering pricing. The CLI printed the generic `unknown (metering gap)`. The row now reads `unknown (not priced for part of the window)`, with the platform's note under it, and `ankra cost events --help` explains it. A platform that does not send the status yet is unaffected.
- **`ankra cost summary` says how many clusters have no price.** A cluster that Ankra has not priced in the last day adds nothing to the summary's figures, so before this fix the totals read as if they covered every cluster. The platform now counts those clusters, by the same rule a budget uses, and the summary names them: `2 clusters in scope have no price from the last day, so what they cost is unknown, not zero: the run rate and the projected month end leave them out and are floors.` A stopped cluster that holds no machine is not counted, because it spends nothing. When no cluster is priced, `No priced clusters yet.` is followed by the same count. A platform that does not send the count yet, or counts none, gets no line. `-o json` passes the platform's `unpriced_cluster_count` through.
- **`ankra cost summary`, `ankra cost cluster` and `ankra cost budgets list` say when the month so far is missing metered hours.** A month to date adds up the hours Ankra metered, so an hour that was not metered adds nothing. A month with such a gap read as a whole month and as a drop in spend. On a platform that counts the hours, a short month now prints `at least` before the month to date and the month end. A line gives the counts, for example `Month so far covers 718 of 720 hours; 2 hours were not metered, so the figure is a floor.` Hours that were copied from the next reading are named too. In the costliest-clusters table and the budgets table, a short month's figures are marked `≥`. Nothing changes when every hour was metered, or on a platform that does not send the counts. `-o json` passes `month_hours` through as the platform sends it.
- **`ankra cost ledger` and `ankra cost decisions get` name the `unmeasured_confounded` and `unmeasured_within_noise` statuses in plain words.** They used to print the raw status words. They now say `unmeasured · another change overlapped` (another cost change ran on the same cluster in the same window) and `unmeasured · within normal day-to-day swings` (the change in the run rate was no larger than its normal swings).

- **`ankra cost summary` names the spend of clusters that were deleted or stopped reporting this month.** The platform's month to date counts what those clusters spent, but no provider row includes it. Before this fix the provider rows added up to less than the month to date and nothing said why. The summary now gives the gap in one line, for example `€336.16 of the month to date is from 27 clusters that were deleted or stopped reporting this month (19 deleted, 8 stopped reporting)`, and lists those clusters with why each is no longer metered and when it last was; `cost summary --by` lists them too. A cluster that stopped reporting may still be running, so whenever one is listed the summary says the projected month end is a floor. The summary also shows when the figures were computed (`as of ...`), including when no cluster is metered now. A project whose only cluster was deleted this month now shows what it spent; before, it printed `No priced clusters yet.` That message now appears only when nothing in scope was metered or spent anything this month.
- **`ankra cost object` no longer shows today's partial cost as the latest daily figure.** The 30-day series is daily spend: what the object cost each UTC day, not its run rate. Its last day is still metering, so its cost covers only the hours metered so far. The CLI printed that day as `latest`, so a day 17 hours in read like a whole day that had cost 17% less. Today is now drawn with `…` and printed on its own line as `Today so far (<date>, N of 24 h)`. `latest whole day` is the last day that has ended, and it is marked when it was metered for fewer than 24 hours. On a platform that does not yet flag the day still metering, the CLI treats today's UTC date as that day and says the hours were not reported. `-o json` passes the platform's `partial` and `hours_metered` fields through as served.
- **`ankra cost object` no longer draws a day short of metered hours as a drop in spend.** When the platform marks a day `incomplete` (it was metered for fewer of its hours than it had, for example a missed metering pass longer than three hours), that day's cost is only a floor. The trend now marks it `≥` instead of drawing it at its height, leaves it out of the peak, and prints it on its own line, for example `2026-10-19 is missing 2 metered hours, so it is at least €2.61.` (the first five such days; the rest are counted). `latest whole day` and `Today so far` say `at least` when their day is marked. `-o json` passes `incomplete` through as served; on a platform that does not send it, nothing changes.

## v0.52.5 - 2026-10-31

This release adds audited controls for inspecting the profile analysis runtime
with fixed synthetic checks. Reports preserve satisfied, violated and unverified
observations; installing the CLI does not enable generation or start a check.

### Added

- **Inspect the profile analysis runtime with `ankra stack-profiles summary runtime-qualification start|get|cancel`.** Fixed synthetic checks use the organisation's configured staging cluster and approved candidate image. Save the request ID printed before starting and reuse it after an uncertain response. `--wait --timeout 10m` follows an operation with a bounded wait; JSON and YAML keep stdout parseable. Completed reports show each satisfied, violated and unverified observation separately. Completion and cancellation do not prove every check passed, issue an admission receipt, or enable AI generation.

## v0.52.4 - 2026-10-31

This release keeps cluster information tied to the exact cluster you requested
and gives backup-policy updates enough time to complete. If an update response
is lost, the CLI explains how to check whether the policy was saved.

### Fixed

- **`ankra cluster info` keeps the selected or explicitly requested cluster's identity.** A recreated cluster with the same name no longer replaces the requested cluster in the output. Saved selections refresh by ID, so renames work and missing selections report lookup failures instead of substituting another cluster.

- **`ankra application protect`, `ankra cluster stacks protect` and `ankra cluster stacks unprotect` no longer report a failure for a policy the platform may have saved.** These commands write the stack's definition to its GitOps repository before the platform answers. That can take longer than the 30 seconds the CLI used to wait for a response, and the command then exited with `http2: timeout awaiting response headers` even though the policy had been saved. They now wait as long as the platform's other long writes do. If the answer still never arrives, the CLI says the outcome is unknown, names the read that shows whether the policy is in place (`ankra application backups <app>` or `ankra cluster backups status --cluster <cluster>`), and says what running the command again would do: protect writes the whole policy, so a repeat that restates less resets the rest to defaults, and with `--backup-now` it takes a second restore point. Those reads show the vault and schedule, not the retention or volume selection.

## v0.52.3 - 2026-10-30

This release lets a Proxmox VE cluster with persistent volumes be
deprovisioned. The platform now deletes the disks the cluster's CSI driver
provisioned and asks before doing so; the CLI names those volumes and sends
your acknowledgement. Installing this release changes nothing on any cluster
or workload.

### Fixed

- **`ankra cluster deprovision` on a Proxmox VE cluster names the persistent volumes it deletes and sends `--accept-volume-data-loss`.** The platform now deletes the disks a Proxmox cluster's CSI driver provisioned when the cluster is deleted, and refuses with 409 until the loss is accepted. The CLI did not pass the flag for Proxmox, so the deprovision could never go through; it now lists the volumes, asks on a terminal, and sends the acknowledgement.

## v0.52.2 - 2026-10-30

This release makes `ankra cluster gitops status` say where a cluster stands. It
names the commit the cluster is in step with and when Git's head was last
checked, and it lists the files Git and the platform disagree on. Installing
this release changes nothing on any cluster or workload.

### Fixed

- **`ankra cluster gitops status` says which commit the cluster is in step with, and when Git's head was last checked.** `Last Synced` only describes the last full sync. When Git's head moves without changing a cluster's files, the platform moves the cluster on to that commit without a new sync, so a cluster that was current read "last synced 2 days ago". The status now also prints `Applied Commit` (the commit the cluster is in step with, and since when) and `Git Head Checked` (the head the platform last read, and when), with a note saying whether the cluster is in step with that head. `-o json` carries `applied_commit_sha`, `applied_commit_at`, `head_checked_sha` and `head_checked_at` from platforms that send them.
- **`ankra cluster gitops status` lists the files Git and the platform are divided on.** A `diverged` status used to come with no file names, no count and no dates. The status now prints `Preserved Paths` with the count and how many still await a decision, each file with when it was detected and whether it is decided, and what deciding means. `-o json` carries `preserved_path_count`, `preserved_paths`, `preserved_path_undecided_count` and `preserved_path_details`, which the CLI used to drop.

## v0.52.1 - 2026-10-30

This release fixes a misleading message. A command sent to a cluster that is
being deprovisioned now prints the platform's reason instead of telling you to
check the Ankra agent. Installing this release changes nothing on any cluster
or workload.

### Fixed

- **A command refused because its cluster is being deprovisioned says so.** While a cluster is being deprovisioned, the platform refuses new commands to it - deleting, patching or applying a resource, Helm releases, pod logs, a debug pod, a terminal or a service forward - with the same "cluster offline" answer it gives an unreachable cluster, although that cluster's agent usually still shows connected. The CLI printed "Cluster is offline. Check that the Ankra agent is running." for it, which sent people looking for an agent fault that was not there. It now prints the platform's reason ("the cluster takes no new commands while it is being deprovisioned; its teardown is still running"); every other offline answer keeps the agent hint.

## v0.52.0 - 2026-10-29

This release makes cached answers visible and adds a node diagnosis to the
terminal. `ankra cluster get`, `cluster events` and `cluster describe` now say
on stderr when an answer came from the agent's cache, how old it is and, when
the platform knows, why the cluster did not answer live; stdout and `-o json`
are unchanged apart from the cache fields the envelope now keeps.
`ankra cluster <provider> nodes diagnose` runs the read-only SSH diagnosis the
Ankra assistant has as `ssh_diagnose_node`, and `ankra cluster info` accepts a
cluster id. Installing this release changes nothing on any cluster or workload.

### Added

- **`ankra cluster <provider> nodes diagnose <cluster> <node_id>` runs a read-only SSH diagnosis of one node from the terminal.** It is the same diagnosis the Ankra assistant runs as `ssh_diagnose_node`: over the platform's bastion lane it snapshots the node's Kubernetes service unit and journal, disk, memory, uptime, kernel log and firewall path to the API server, names the symptoms it finds and changes nothing on the node. Like `bastion diagnose` it waits for the report (up to two minutes on the platform side, `--timeout` on yours, exit code 5 when yours runs out) and hands back the operation to poll when the job runs longer. A job that finished without a report (the node unreachable over SSH) exits 1 with the job's error, after printing the operation. Offered on the providers with `nodes cloud-init-log`; it needs the `clusters.operate` permission and a platform that serves the new route.

### Fixed

- **`ankra cluster get`, `cluster events` and `cluster describe` say when the answer came from the agent's cache, and how old it is.** These reads are served from a cache the cluster's agent keeps in step with Kubernetes, and when the cluster cannot answer the platform keeps serving the last copy it has. During a control-plane resize the Kubernetes API was down for about 90 seconds while `get nodes` kept succeeding with a node Ready on an instance type it had already left, and only `-o json` showed `served_from_cache`. The table output now prints one line on stderr above the rows, for example `Served from the agent's cache, 1m35s old: the cluster's agent did not respond.`, naming the reason when the platform knows it (the cluster is offline, no agent, the agent did not respond, the live read failed, the watch has reported nothing for two minutes, or the inventory is resyncing after an agent restart and may still list deleted pods). A healthy cached answer prints only its age. stdout is unchanged, and `-o json|yaml` print no notice; their `cache_metadata` now also carries `stale`, `reconcile_pending` and, from platforms that send it, `cache_age_seconds`.
- **`ankra cluster info` takes a cluster id as well as a name.** `ankra cluster info <id>` answered `no cluster found for name`; it now resolves an id the way `--cluster` and the other cluster commands do, and an unknown cluster exits with the not-found code 3.

## v0.51.0 - 2026-10-29

This release shows who replied last on a support request and when, and it
brings the merge train's auto-admit to the terminal. `ankra support list` and
`ankra support get` now show the last reply and the time the ticket last
changed. `ankra pipeline train enable --auto-admit` switches auto-admit, and
`ankra pipeline train list` shows its decisions and stacked pull requests.
`ankra credentials proxmox create` now waits for the platform to finish setting
up Proxmox VE. Installing this release changes nothing on any cluster or
workload.

### Added

- **`ankra support list` and `ankra support get` show who replied last and when.** The list gains `UPDATED` and `LAST REPLY` columns (`team 2026-10-29T12:54:07Z`, or `-` when nobody has replied), and `get` prints `Updated:` and `Last reply:` lines. `-o json` carries the platform's new `last_comment_at` and `last_comment_by` (`customer` or `team`) fields. The platform now also moves a ticket's `updated_at` on every reply, not only on a status change, so sorting your tickets by it finds the ones with new answers.
- **`ankra pipeline train enable --auto-admit off|shadow|on` switches the merge train's auto-admit from the terminal.** With `on` the train adds green pull requests by itself; `shadow` only records which ones it would add. Leaving the flag out keeps the current mode.
- **`ankra pipeline train list` shows auto-admit and stacked pull requests.** The header says whether auto-admit is off, in shadow or on and who set it, a table lists its latest decisions with the reason a pull request was left out (`stale_green`, `draft`, `held`, ...), and a pull request stacked on another one in the train reads "(on #N)". `-o json` now carries `auto_admit`, `auto_admit_by`, `auto_admit_since`, `auto_admit_decisions` and each entry's `pull_request_head_branch`, `parent_entry_id` and `parent_pull_request_number`, which it used to drop.

### Fixed

- **`ankra credentials proxmox create` waits for the platform to finish setting up Proxmox VE.** Saving a Proxmox credential prepares the installation in the same request: storage, the `vmbr0` bridge, the `ankra` private network and, on a node without a template, a cloud-init template built from a downloaded Ubuntu image. That can take several minutes. The CLI gave up after 30 seconds with `http2: timeout awaiting response headers`, and the credential was never saved. It now waits up to five minutes, like the other long-running writes.

## v0.50.1 - 2026-10-29

A patch release that changes only the bundled agent skills. They now explain
the three ways a control plane's instance type changes, including resizing the
only controller of a running Hetzner cluster with a few minutes of Kubernetes
API downtime. Installing this release changes nothing on any cluster or
workload.

### Fixed

- **The bundled agent skills describe resizing the only control plane of a running Hetzner cluster.** `ankra-cloud-clusters` lists the `rolling`, `live_with_api_downtime` and `offline` modes and when each applies, says the in-place single-controller resize is Hetzner only, and names the acceptance on every surface: `--accept-api-downtime` on the CLI, `accept_api_downtime` on the API and the MCP `change_control_plane` tool, and **Resize with API downtime** in the portal. The assistant is told to get the user's go-ahead before accepting the downtime. `ankra-cli` points at the control-plane commands. Run `ankra skills install --force` to refresh an installed copy.

## v0.50.0 - 2026-10-29

This release rounds off projects in the CLI: `ankra org assign` grants a role at
any scope, `ankra org member role` makes a member project-only from the
terminal, `ankra cluster kube-token` finds a cluster in any project of your
organisation, and membership commands always act in the organisation they name.
`ankra org member role` needs the matching platform API and says so until it is
live. Installing this release changes nothing on any cluster or workload.

### Added

- **`ankra org assign <member> --role <role> --scope organisation|cluster|cluster_group|project` grants a member a role at one scope from the terminal.** The member is named by email or user id; `--scope-id` takes a cluster name or id, a cluster group id, or a project slug, name or id (the global `--project` also works for the project scope), and `--role` takes a built-in role or a custom role id. A grant the platform refuses, such as a duplicate or one above your own role, is shown with the platform's reason. `-o json` prints the assignment.

- **`ankra org member role <member> --role <role>` changes a member's organisation role, including making them project-only with `--role project --project <ref> [--project-role ...]`.** It needs a platform that accepts this change from an API token; on one that does not yet, it says "this platform does not support changing a member's role with a token yet" and exits 3, and the console remains the way to make the change.

- **`ankra cost summary --by provider|credential|project` shows the totals and just the one breakdown you asked for.** `--by credential` is new: it groups the fleet by the cloud credential that provisioned each cluster. Without `--by` the summary keeps its current layout.

### Fixed

- **`ankra cluster kube-token` (and so `kubectl`) works for a cluster in another project of your organisation without a `--project` pin in the kubeconfig entry.** When the project in scope does not have the cluster, the CLI now tries the organisation's other projects before searching your other organisations, and mints the token in the project that has it. An explicit `--project` or `ANKRA_PROJECT` is still respected as given. The cross-organisation search no longer sends a project of the current organisation to the others, which made it fail when a project was selected.

- **`ankra org invite`, `org remove` and `org member role` always act in the organisation they say they act in, so the platform no longer refuses them with 403 "organisation_id must be the organisation this token acts in".** The organisation named in the request body now always matches the one the CLI scopes the request to: `--org` or `ANKRA_ORG` when given, else the selected organisation, else your current one. Before, a token used without a saved selection could name one organisation in the body and act in another. The platform now refuses that mismatch instead of quietly using the body's organisation.

- **`ankra cluster select` remembers the cluster's project when the platform reports it, so later commands go straight to the right project.** The platform's cluster list does not send the project yet; until it does, nothing changes.

- **The bundled agent skills no longer steer Hetzner clusters onto server types the location cannot provision.** `ankra-cloud-clusters`, `ankra-getting-started` and `ankra-terraform` used `cx33`/`cx42`/`cx43` in their examples, and the `cx` line is often unavailable in `fsn1` and other locations. The examples now use `cpx12` and `cpx22` and tell the assistant to pick types from `ankra cluster hetzner server-types --credential-id <id> --location <loc>` rows marked available. The skills also say up front that creating a Hetzner cluster needs a payment method on the organisation and an SSH key credential, and point at the new portal's Hetzner wizard. Run `ankra skills install --force` to refresh an installed copy.

## v0.49.0 - 2026-10-28

This release brings projects to the CLI (`ankra project`, the global
`--project` flag, project-scoped invites, tokens, cost and usage), a Kubernetes
upgrade preflight, etcd backup retention, Ankra Cloud CPU pools, per-environment
branch rules, and `--accept-api-downtime` for resizing the only control plane
of a running cluster. Most of these require the matching platform API.
Installing this release changes nothing on any cluster or workload.

### Added

- **`ankra cluster <provider> control-plane set-instance-type` can resize the only controller of a running cluster with `--accept-api-downtime`.** With one controller the resize takes the Kubernetes API down for a few minutes while the server reboots on the new type: workloads on the workers keep running, but kubectl, deploys, the Ankra agent and controllers pause until it is back. Where the platform offers that lane (Hetzner first), `control-plane get` shows `Change type: yes - live with a few minutes of API downtime (single controller)` with the platform's reason underneath, and `set-instance-type` without the flag refuses before sending anything (exit 2), explaining the downtime and that scaling to three controllers resizes without it. With the flag the request accepts the downtime and the command prints the operation to follow. If the CLI cannot read the control plane first, the request goes out as given and the platform's own refusal explains. This requires the matching platform API.

- **`ankra cluster upgrade preflight <cluster> <version>` says whether a cluster is ready for a Kubernetes upgrade before anything changes.** It prints one row per check: the hop plan (each node's versions, which nodes upgrade and which are skipped, and the one-minor hops to take when the target is further away), running operations and an operations block, PodDisruptionBudgets that would park the drain and on which node, CloudNativePG clusters whose `stopDelay` outlasts the 300 s drain or that run a single instance, control-plane memory from the cluster's metrics source, restore points and unprotected stateful stacks, recent SSH failures to a control plane, and, on k3s, whether each control plane pins its addresses. A warning or a skipped check whose evidence could not be read was not checked; it did not pass. It exits 0 when the cluster is ready (warnings included) and 8 when a check blocks; `-o json` and `-o yaml` print the platform's report. `ankra cluster upgrade` now prints the same preflight first and stops with exit code 8, changing nothing, on a block; `--force` goes past only the PodDisruptionBudget block, never the version, catalogue or restore-point checks. Against a platform without the preflight the upgrade says so and goes ahead; when the preflight fails for any other reason the upgrade stops and changes nothing.

- **Ankra staff can hold a cluster still and put its Kubernetes version record back after a failed upgrade hop.** `ankra cluster operations hold set <cluster-id> --for 4h --reason "..."` stops the platform from starting any new write on the cluster for 1 minute to 24 hours, `hold get` shows until when, who set it and why, and `hold lift` lets the platform act again. `ankra cluster upgrade rollback-record <cluster-id> <version> --reason "..."` records the version the nodes were rolled back to, so the platform no longer re-runs the hop the moment the hold lifts; it is refused without a hold, while a write is running, or when the platform's last read of the control planes shows another version, and the lift is refused until the platform has read every node at the recorded version (`--force` overrides). These are staff-only commands: they use a staff session from `ANKRA_STAFF_SESSION`, never the saved login, and take the cluster by id. Every change is audited.

- **`ankra cluster state-snapshots retention` shows and sets how many days of etcd backups Ankra keeps for a cluster.** Ankra backs up a running cluster's etcd state every six hours and keeps the four newest backups plus the newest of each day for the retention window, 7 days unless you set another. `--days N` sets it to anything from 1 to 90 days and needs `clusters.write`; the next retention pass applies it. A longer window keeps backups from then on and cannot bring back ones already deleted. A shorter window deletes the daily backups outside it, so it asks for confirmation first (`--yes` skips it). `-o json` prints the platform's answer as it is. This requires the matching platform API.

- **`ankra cluster ankracloud cpu-pools` lists the CPU pools of an Ankra Cloud
  zone, and `ankra cluster node-group add --cpu-pool <name>` pins a node group
  to one.** A server's guest sees its host's CPU, so the pool decides which
  instructions a workload may use: each pool carries its x86-64 level and
  whether it has AVX2, which images built for x86-64-v3 need or they crash
  with SIGILL. Pass `--cluster` for an existing cluster's zone, or
  `--credential-id` with `--zone` before creating one; `-o json|yaml` works on
  both. A level Ankra Cloud does not report prints as `unknown`, never as a
  low level. `--cpu-pool` is Ankra Cloud only, applies to the group's
  scale-ups too, and `node-group list` shows the pool a group is pinned to.

- **`ankra project` manages the organisation's projects, the team-sized scope
  beneath an organisation.** `list`, `current`, `switch <slug|name|id>`,
  `create <name> [--slug --description]`, `get`, `rename`, `delete`, `members`
  and `move --kind <kind> --id <id> --to <project|org-wide>` cover the project
  routes the platform serves under `/api/v1/org/projects`; every command
  takes `-o json|yaml`. Clusters, applications, environments, stack profiles,
  pipeline repositories and AI automations belong to exactly one project;
  credentials, registries, backup vaults, buckets, organisation variables,
  notification routes and DNS zones may also be organisation-wide, which is
  what `--to org-wide` makes them. A move the platform refuses (operations
  still running on the cluster, a zone that follows its cluster, a move to
  the project it is already in) is reported with the platform's code. While an
  organisation has projects off, every `ankra project` command exits 3 and
  says so, and the rest of the CLI behaves exactly as before. Not to be
  confused with `ankra registry projects`, the container registry's projects.

- **The global `--project <slug|name|id>` flag (or `ANKRA_PROJECT`) runs one
  command in another project.** Like `--org`, it applies to every request of
  the invocation: a slug or name is resolved once, an id is sent as is, and
  the platform acts in that project without moving your current one. Without
  it, the project `ankra project switch` saved on this machine applies (only
  alongside the saved `ankra login` and only in the organisation it was made
  in; `ankra org switch` forgets it), and otherwise the platform's current
  project does, the one the portal shows. `ankra project current` says which
  of the three applies. Portal links the CLI prints carry `?project=` when a
  project is selected, and `ankra cluster kubeconfig add` pins the project in
  the exec entry it writes, so `kubectl` keeps working after you switch.

- **`ankra org invite --role project --project <slug|name|id>` invites a
  project-only member**, who reaches that one project with the role
  `--project-role` gives (admin, operator, member or viewer; member by
  default) and nothing else of the organisation. The platform's refusals are
  shown in its own words: a project the organisation does not have exits 3,
  a role past your own grant exits 7.

- **`ankra tokens create --project <slug|name|id>` pins a new token to a
  project**, personal or `--service`: it then acts only there and cannot be
  pointed elsewhere. A token with MCP scopes is always pinned, to the project
  you pass or else the one you are acting in.

- **Cost and usage know about projects.** The fleet cost reads (`cost
  summary|savings|ledger|trend|events|reconcile`, `cost budgets list`) cover
  the project you act in and take `--all-projects` to read the whole
  organisation; `cost summary` now shows a "By project" table and names the
  scope it covered. `ankra cost object project <slug|name|id>` prices one
  project, and `ankra cost budgets set --scope project --scope-id <project>`
  sets a budget on one. `ankra org usage --group-by project` splits the
  organisation's worker vCPU-hours by project over the window (showback;
  billing stays one invoice per organisation).

- **`ankra services get` shows how each consumer receives the service's connection.** Under every consumer it prints the delivery state (`delivered`, `pending` when it is not delivered yet, with the pickup saying what it waits for, `unsupported` with the reason, for example a consumer on another cluster, or `unknown`), the `<service>-connection` Secret and the environment variables it carries, such as `DATABASE_URL`. `-o json` and `-o yaml` carry it as `connection_delivery`.
- **`ankra services get` shows how far each application is from running with the connection.** Under every consumer, beside the delivery state, a `Pickup:` line says what is left: `waiting_for_service` (the service has no credentials yet), `delivering` (no running pod reads the connection, so Ankra is writing it without a redeploy or restart), `holder_gone` (you choose which service provides `DATABASE_URL` and the other standard names), `redeploy_needed` (Ankra leaves it to a deploy, which usually connects the workloads to it; the delivery reason says what is needed when it does not), `restart_needed` (running pods started before it arrived; restart them, Ankra does not) or `in_use`. A `Defined twice:` line names the connection's variables that the application's workloads also get from another source; Ankra holds back a connection that is not delivered yet until you resolve that. `-o json` and `-o yaml` carry them as `pickup` and `name_collisions`, absent when the platform did not read them. A pickup value added by a later platform prints as it was sent and never fails the command.
- **Each environment of an application can follow its own branches.** `ankra application environments <application>` lists the environments and what each one follows: its branch rule, the tracked branch when it has none, or `manual` when pushes do not deploy to it. `ankra application environments set <application> <environment> --branches main` gives an environment a rule, so production can follow `main` while development follows `develop` (or `'**,!main'`) and staging follows `'release/*'`; `--clear` removes the rule and `--enable` / `--disable` turn deploying on push on or off for that environment. Changing a rule never deploys by itself: the next push to a matching branch does. `ankra application deploy` takes `--environment <name>` and `--follow-branches <patterns>` to set the rule when the environment is first deployed.

### Deprecated

- **`ankra registry robots create --project` is now `--registry-project`, and
  `ankra skills list|install|uninstall|clients --project <DIR>` is now
  `--dir <DIR>`.** The old spellings keep working on those commands for one
  minor release and print a deprecation line, but on them `--project` means
  the registry project or the directory, not the Ankra project; pass
  `ANKRA_PROJECT` to act in another project there until the old flags are
  removed in v0.50.0 (see `DEPRECATIONS.md`).

### Fixed

- **`ankra org invite` and `ankra org remove` act on the organisation you name with `--org` or `ANKRA_ORG`.** Both used to ignore the override and act on the organisation saved by `ankra org switch`, so `ankra org invite someone@example.com --role admin --org staging` sent an admin invite into whichever organisation was selected locally. They now use the override when one is given, and the saved selection otherwise, like every other command.

- **`ankra cluster apply` no longer uninstalls members a stale file has never heard of.** The apply replaces every stack the file names, so an add-on, manifest or application added to one of those stacks after the file was saved used to be uninstalled. The platform now refuses such an apply, naming the members and changing nothing; apply again with `--confirm-removal kind/name` for each member that should go, or `--prune` when the file is the complete, current definition of its stacks. Pipelines that remove members by deleting them from the file need `--prune`. `ankra stack-profiles rollout --via-apply` sends the removals you confirmed with `--confirm-removal`.
- **`ankra cost ... -o json|yaml` prints the platform's whole document.** Structured output re-encoded the CLI's own struct, so every field the CLI did not declare was silently dropped: the summary's `generated_at`, `scope`, `by_credential`, `by_project` and `clusters`, the savings ladder (`ladder`, `total_ladder_savings_cents`, `ladder_notes`), `unanalysed_clusters`, `withheld`, a budget's `scope` and the trend's `fully_priced`, among others. Every `ankra cost` read and write now prints the response exactly as the platform sent it, key order and number literals included, and a field the platform adds later appears without a CLI release. The table output is unchanged. `ankra cost decisions list --kind/--cluster` filters on the CLI side and still prints the filtered list as before.
- **A refused request exits 7, not 6.** A 403 the platform answers with only a sentence, such as `ankra cost settings set` from a member who is not an organisation admin, exited 6 ("log in again"), though logging in again cannot change it. Such a 403 now exits 7 (permission refused) on every command, like the platform's RBAC refusals already did; a rejected or expired credential (401) still exits 6. That includes the commands that change a stack (`ankra cluster addons upgrade`, `ankra cluster manifests create` and `upgrade`, `ankra cluster encrypt manifest` and `addon`, `ankra cluster stacks variables set` and `delete`, and `ankra cluster stacks deploy-draft`), which handled a 403 themselves and exited 6 on it, the sandbox-cluster refusal ("promote the cluster first") among them.
- **`ankra stack-profiles rollout` no longer removes members it cannot attribute to the profile, and no longer keeps rolling after a failure.** A member of a target stack that the version does not list (an add-on, manifest or application someone added to the stack) is removed only when the platform can show the profile put it there; any other removal is refused with nothing changed, naming the members, until you confirm each with `--confirm-removal cluster:kind/name` (a confirmation covers that cluster's stack only; a single-target rollout may leave the cluster out). `--via-apply` cannot tell whose a member is, so it refuses every removal you do not name. `--dry-run` now lists, for every stack, the members the version would remove (`removes` in `-o json`), and says when it could not read them. A rollout to more than one stack asks first (`--yes` skips the question; without a terminal it is cancelled with exit code 4), and the rollout stops at the first stack that fails and reports the rest as not attempted (`--continue-on-error` keeps going). Scripts that roll out to several stacks need `--yes`.
- **`ankra migrate restore`, `migrate data` and `migrate up` no longer restore over a database an earlier restore already loaded unless you name it.** Every run registers a new import, so re-running the flow after a cutover used to replace the live database with the export and report success. The platform now says which databases of an export were restored into on that cluster before, and the command stops before uploading anything, removes the import it registered and names them; pass `--overwrite-database <server>/<database>` (or the database name when only one server has it) for each one you really mean to replace, such as the cutover run after a rehearsal. The platform refuses the restore itself as well, so an older CLI cannot skip the check.
- **`ankra services` help no longer says connections are wired by hand or that a data policy is required.** An application on the service's cluster receives the connection without a redeploy while none of its running pods reads it, and Ankra leaves it to its next deploy otherwise, and declaring a placement policy is optional. The help also no longer says only PostgreSQL has a readiness check: every engine has one.
- **A retirement that left the service's data no longer reads as plainly retired.** When a retirement released the service's name but its data was still on the cluster, or Ankra could not confirm it gone, the CLI now says so: `ankra services list` and `ankra services get` read `released, data may remain`, and `ankra services get`, `ankra services retirements get` and `ankra services retirements confirm` print the cluster, namespace, volumes and the Ankra CLI commands for the next step. Waiting on a retirement that settled without an outcome, or with one this CLI does not recognise, now exits with an error instead of reporting success.
- **`ankra stack-profiles rollout --via-apply` no longer overwrites each cluster's secrets with a placeholder.** That lane applies the exported profile version, and an export carries `ANKRA_SECRET_PARAMETER` wherever a secret input is bound per cluster, so a rollout replaced every target's bound secret (a database password, an API token) with that text. It now refuses, before writing anything, a version that declares a secret input or carries the placeholder, and a target whose deployment was applied with inputs of its own (the export would reset them to the version's stored values), and points you at the in-place rollout (without `--via-apply`), which keeps each deployment's secrets and carries its inputs forward.

## v0.48.0 - 2026-10-25

This release adds a read-only preview of the exact AI destination for profile
summaries and explicit approval of that destination. It requires the matching
platform API. Installing the release does not approve data use, select a model
or enable AI generation.

**Summary revision help matches the operation.** Draft generation asks for the inspected draft revision, version generation asks for the published version, and consent revocation requires an inspected positive policy revision.

**Preview and approve the exact summary AI destination.** `stack-profiles summary policy get` accepts paired `--openrouter-ingress` and `--openrouter-upstream` options to inspect a proposed connection and provider without changing saved consent. Supply the same options and inspected digest to `policy approve` to save them together. An unconfirmed preview is refused; omitting both options retains saved routing. Europe requires regional access and applicable provider terms. This requires the matching platform API and does not enable generation or select a model.

## v0.47.0 - 2026-10-24

This release adds explicit stack-profile summary review and generation controls,
application data-migration progress and rollback, optional PostgreSQL setup when
shipping an application, and merge-train prioritisation. Summary commands require
the corresponding platform API. Installing this release does not enable AI
generation, approve data use, select a model or change any deployed workload.

**Summary generation has explicit CLI controls.** `stack-profiles summary status` and `draft-status` inspect exact source state; `request-key` creates a key to save before `generate` or `generate-draft`. Retries reuse that key and the inspected revisions. `cancel` stops one job without withdrawing an approval. `policy get|approve|revoke` exposes the data-use notice and organisation consent with explicit limits and acknowledgements. These commands require the corresponding platform API; they do not enable generation or select a model.

**`ankra application ship --set-up-database` lets Ankra set up the database an app needs.** An application whose setup keeps a PostgreSQL database cannot start on a cluster without the CloudNativePG operator, and the platform refuses such a deploy. With `--set-up-database`, ship asks the platform to install PostgreSQL support on the cluster first (it needs `stacks.write` there), then deploys. In an environment set to "Ankra runs it" the platform does this on its own. When a deploy is refused for a missing operator, ship now says to re-run with the flag instead of pointing at namespace events, and any warning the deploy returns is printed.

**Migrate modules install across filesystems.** Installation now works when your home directory and system temporary directory are on different volumes. Downloads are verified in a private staging file beside the destination, then installed atomically; refused modules leave the existing installation intact.

**`ankra stack-profiles summary` reads and reviews evidence-backed summaries.** `get` and `evidence` inspect one exact published version; `generation`, `edit` and `review` inspect and decide an existing candidate with explicit source, candidate and approval revision counters. `withdraw` hides an approval without deleting its history or changing a workload version. All commands support JSON/YAML, and the read/review commands do not start AI generation. These commands require the profile summary API on the platform.

**`ankra application data-migration` follows and rolls back the data
migration of an application's Launch Plan.** `list` shows the
application's runs and when each one's rollback window closes, and `get`
shows a run step by step: the copies, the freeze of each vendor source, the
switch of the application's environment, and why a run stopped. `rollback`
puts the environment back as it was before the cutover and makes the vendor
sources writable again, after a confirmation (`--yes` skips it). It is
accepted from the start of the cutover until the rollback window closes, and
the platform carries it out on its next pass, so `get` shows it move from
"rolling-back" to "rolled-back". Nothing is deleted at the vendor. All three
take `-o json|yaml`.

**An organisation administrator can prioritise a merge-train entry.**
`ankra pipeline train front <pull request number | entry id>` moves an entry to
the front of the queue through the platform. The train still validates and
merges the change through its normal checks.

## v0.46.0 - 2026-10-22

A minor release that adds `ankra secrets`, so an organisation's secrets can be
created, replaced, rotated and deleted from a terminal or a script without the
value ever appearing on a command line, in a file you commit or in a model's
context. A stack, add-on or application references a secret by its
`${SECRET_SLOT:<id>}` sentinel, and Ankra resolves it at deploy time. It also
lets Ankra Cloud clusters size and tier each server's root disk, and adds
`ankra org access-gateway status|zones|get|set`.

### Added

- **`ankra secrets` manages the organisation's secrets without the value ever passing through a command line, a file you commit or a model.** `create <name>` stores a value and prints its `${SECRET_SLOT:<id>}` sentinel on stdout, to put where the value belongs (at a key `encrypted_paths` declares; Ankra substitutes the value when it seals the file). The value comes from `--generate` (Ankra creates it and nobody sees it), `--from-file` (byte for byte) or stdin (a masked prompt on a terminal); a value given as an argument is refused with exit 2, without echoing it. `list` shows each secret's name, id, whether a person or Ankra supplied it, the resources that reference it, when it was last read and when it expires, never a value. `set` and `rotate [--generate]` replace a value in place, so the sentinel and everything that references it stay valid. `delete` asks first, and a secret that deployed resources still reference is refused with each of them named (exit 1); there is no force. Every command takes `--org` and `-o json`.
- **The agent skills recommend `ankra secrets` for values that must not live in Git.** `ankra-sops-secrets`, `ankra-security`, `ankra-app-integrations` and `ankra-cli` now say when a secret slot is the right home, how to reference its sentinel, and that a generated slot expires unless a deployed resource references it.
- **Ankra Cloud clusters can size each server's root disk and choose its storage tier.** `ankra cluster ankracloud create` and `preflight` take `--bastion-disk-gib`, `--control-plane-disk-gib`, `--etcd-disk-gib` and `--worker-disk-gib`, and the matching `--*-disk-tier` flags (`local-nvme`, `standard`, `maxiops` or `hdd`). `ankra cluster node-group add` takes `--disk-gib` and `--disk-tier`, which apply to every server a node group creates, scale-ups included. A size or tier you leave unset is not sent, so the server takes its plan's included disk on the zone's default tier. Put CI workers on small `local-nvme` disks when their data lives on persistent volumes. The preflight counts the chosen sizes against the account's storage quota, and Ankra Cloud refuses a size below the plan's and the template's minimum. The disk flags are refused on other providers, and `node-group list` shows `disk=<n>GiB/<tier>` for a group that chose either.
- **`ankra org access-gateway status` checks a Platform and Cloud relay deployment together.** It reads live workloads and Secret references through Ankra, and supports JSON/YAML output without revealing credentials. Pass `--platform-cluster` and `--relay-cluster` to name the two clusters. Token equality and a browser SSO login remain separate checks.
- **`ankra org access-gateway zones|get|set` manages Cloud DNS proxy policies with an Ankra login.** List the organisation's Cloud zones, inspect an effective access policy, or set `--mode public|organisation` with optional repeated `--role` values. The Platform checks organisation membership and `members.manage` before forwarding a policy change to Cloud.

## v0.45.1 - 2026-10-21

A patch release that makes `ankra delete cluster` and `ankra cluster
deprovision` fail closed. When the cluster's kind could not be read (a network
error, a timeout, a platform error, an expired login), `ankra delete cluster`
skipped its cloud-cluster check and sent the delete anyway, and `ankra cluster
deprovision` with no argument went on without the kind. Both now stop with
nothing changed. Managed Kubernetes clusters and playgrounds are pointed at
their own removal commands. It also adds `ankra services packages collisions`.

### Added

- **`ankra services packages collisions` checks that two services from a package could share a cluster.** `collisions --profile <id> --demo <workspace-id>` reads a running demo of the stack profile and names any cluster-scoped object (a ClusterRole, a CRD, a webhook, a StorageClass) whose name does not change with the service's namespace, which a second service would also claim, and the Services and Secrets named after the service, which a package's connection cannot name as fixed values. It exits 0 only when every kind was read and nothing collides; a check that could not read everything exits 1 with the reason.

### Fixed

- **`ankra delete cluster` no longer deletes a cluster whose kind it could not read.** It reads the cluster's kind first, to refuse a cloud cluster that must be deprovisioned instead, but when that read failed (a network error, a timeout, a platform error or an expired login) it skipped the check and sent the delete anyway. It now stops with nothing deleted: ``could not read what kind of cluster "lab" is, so nothing was deleted (a cloud cluster must be deprovisioned instead); try again``, exiting 1, or 6 or 7 when the read was refused for your login or role. A cluster that does not exist exits 3 before anything is sent, and one whose kind the platform did not report is refused the same way. The confirmation prompt and `--force` work as before.
- **`ankra delete cluster` names the right command for every cluster it cannot remove.** A managed Kubernetes cluster (EKS, AKS, GKE, DOKS, UKS, OVH MKS, Kapsule or Ankra Cloud Kubernetes) points at `ankra cluster managed delete <id> --provider <kind>`, and a playground at `ankra cluster playground destroy <id>`, each with exit 2, where they reached the platform and came back as `delete refused: status 409` or, for a playground, were deleted without releasing its environment.
- **`ankra cluster deprovision` with no argument no longer guesses when it cannot read the selected cluster.** A failed read of the selected cluster used to carry on with no kind, so a cloud cluster went to the generic deprovision without its volume check or the warning that its record is deleted. It now stops with nothing changed (exit 1, or 6 or 7 for your login or role), and a selection that no longer exists exits 3 and says to select another cluster.
- **`ankra cluster deprovision` refuses a managed Kubernetes cluster or a playground instead of reporting success.** The generic deprovision accepted them and printed `Cluster deprovision initiated.` while the managed control plane, its node pools or the playground's environment kept running and billing. It now exits 2 naming `ankra cluster managed delete <id> --provider <kind>` or `ankra cluster playground destroy <id>`. A cluster whose kind the platform did not report is refused with exit 1.
- **A cluster named exactly is found however many other clusters share part of its name.** The platform's name filter matches substrings, and the lookup read only its first 100 matches, so a cluster sorted past them was reported as missing. Every page is read now, and a listing too long to read in full is an error rather than "does not exist".
- **`ankra services consumers unbind --revision` no longer removes a binding it failed to read.** With `--revision`, any read failure was ignored so that a binding whose application was removed could still be unbound; now only a binding that reads as not found is removed unread, and any other failure stops the command with nothing removed.

## v0.45.0 - 2026-10-21

The headline is checking a managed service's connection before you publish
it: `ankra services packages propose` reads a running demo of the stack
profile and proposes the connection the package could declare, and `probe`
tries it against the demo with the readiness canary. `ankra services packages
init --addon` now has the platform build the chart's stack profile and can
generate the service's credentials with `--generate-secret`. Cluster
commands run against a cluster of the wrong kind now say so and exit 2.

### Added

- **`ankra services packages propose` and `probe` check a package's connection against a running demo before you publish it.** `propose --profile <id> --demo <workspace-id>` reads a running demo of the stack profile on the staging cluster and proposes the connection blocks the package could declare, from its Services' ports and its Secrets' key names (never their values); `-f package.json` writes the best complete proposal into the file `init` made. A demo whose namespace could not be observed exits 1 with the reason instead of reading as one with nothing to propose. `probe --profile <id> --demo <workspace-id> -f package.json --wait` runs the protocol's readiness canary against the demo with that connection and exits 0 only when it passed: failed and unknown exit 1 with the reason, and a probe still running at `--timeout` exits 5.
- **`ankra services packages init --addon` asks the platform for the chart's stack profile and can generate the service's credentials.** The platform now builds the single-chart profile (POST /api/v1/org/stack-profiles/from-chart) instead of the CLI writing it. With `--generate-secret <name>` and one `--generate-key` per key (`password` for a random value, `password:48` for one of 48 characters, `username=app` for a fixed one), the profile also generates the service's credentials: a Secret created on the first install and kept unchanged across upgrades, and the package's connection already names it. Random values are generated in the cluster and Ankra never sees them; a fixed value is stored in the profile, so use it only for a name such as a user, never for a password.

### Changed

- **`ankra cluster node-group`, `ankra cluster ssh-keys`, `ankra cluster scale` and `ankra cluster upgrade` on a cluster Ankra did not build now exit 2, not 1.** These commands need a cluster Ankra builds (Hetzner, OVH, UpCloud, DigitalOcean, Scaleway, Ankra Cloud, AWS, Proxmox VE or HPE Morpheus), and naming another one is a usage mistake, not a platform failure. The message names the cluster as you typed it and its kind, for example `lab does not support node groups (its kind is imported); only Hetzner, OVH, UpCloud, DigitalOcean, Scaleway, Ankra Cloud, AWS, Proxmox VE and HPE Morpheus clusters do`. This matches `ankra cluster ankracloud quota` on a cluster that is not an Ankra Cloud one, which exits 2 since v0.44.1.
- **Every `ankra cluster <provider>` command run against a cluster of another provider says so and exits 2.** `ankra cluster hetzner workers` on an OVH cluster, for example, printed `unexpected status: 409 Conflict` and exited 1, as if the platform had failed. It now prints ``ci is not a Hetzner cluster (its kind is ovh); `ankra cluster hetzner workers` applies to Hetzner clusters only. For this cluster use `ankra cluster ovh workers` ``; the second sentence appears when the cluster's own provider has the same command. This covers every command under `ankra cluster hetzner`, `ovh`, `upcloud`, `digitalocean`, `scaleway`, `ankracloud`, `aws`, `proxmox` and `morpheus` that takes a cluster. The kind is read only after the platform refuses, so a command that succeeds makes no extra request, and any other failure keeps its own message and exit code.
- **`ankra delete cluster` on a cloud cluster exits 2, not 1, and the refusal goes to standard error.** The message names the cluster's kind and the `ankra cluster deprovision` command that removes it with its cloud resources; it used to be printed on standard output, followed by a second, shorter error.

## v0.44.1 - 2026-10-21

A patch release. Every `ankra cluster <provider> create` now takes
`--environment` and `--criticality`, `ankra cluster update --environment`
changes an existing cluster's environment, and `ankra services packages init
--addon` makes a managed service from one Helm chart. It also fixes two exit
codes found at the v0.44.0 release gate: `ankra services packages init` flag
mistakes exit 2, and `ankra cluster ankracloud quota` on a cluster that is not
an Ankra Cloud cluster says so and exits 2 instead of printing a raw 404.

### Added

- **`ankra services packages init --addon <chart> --registry <name> --chart-version <v>` makes a managed service from one Helm chart.** It first creates a stack profile holding that chart alone (each service it sets up installs into a namespace named after the service; `--values` passes a values file), then writes the package pinned to it, as `init --profile` does. Fill in the connection and publish it with `ankra services packages publish`. The output file is checked before the profile is created, so a refused run leaves nothing behind.
- **`ankra cluster update <cluster> --environment <name>` changes an existing cluster's environment.** It was set only at creation (by `ankra cluster aws create --environment`) or in the portal, so a cluster replaced by another one could not be moved from production to development from the terminal. A preset environment brings the reporting level the portal pairs with it (testing is graded as development, local as disposable); `--criticality` sets the level explicitly, and an environment of your own leaves the level as it is unless `--criticality` is given. The cluster is named by name or id, or the selected cluster is used.
- **`ankra cluster apply` and `ankra cluster validate` warn when a cluster file sets `metadata.environment` or `metadata.criticality`.** Neither key is read, so neither sets nor changes the cluster's environment or reporting level, but a file carrying one passed both commands without a word. The warning names the `ankra cluster update` command that does change the value; it goes to stderr, so `-o json` output stays parseable.
- **Every `ankra cluster <provider> create` sets the cluster's environment: `--environment` and `--criticality` now exist on Hetzner, OVHcloud, UpCloud, DigitalOcean, Scaleway, Proxmox, Morpheus, Ankra Cloud and managed clusters (`ankra cluster managed create` and `import`), not only on AWS.** Until now a cluster built from the terminal on any other provider started as development, and a CLI-only user could not put it into the production group that dynamic cluster groups use to scope production access. Without either flag the platform default is unchanged: development, with its own reporting level. `--criticality` takes production, staging, development or disposable. An unknown level, or an environment longer than 50 bytes, is refused with exit 2 before anything is created; this applies to `ankra cluster aws create` too, which used to send any value. The Scaleway, Ankra Cloud and AWS `preflight` commands take the same flags.

### Fixed

- **`ankra services packages init` treats a wrong flag as a usage error (exit 2).** An unknown `--protocol` now says `invalid --protocol "bogus": must be one of nats, opensearch, postgres, redis, s3, victorialogs, victoriametrics` and exits 2, where it exited 1 like a platform failure. The same goes for flags that do not go together (`--addon` with `--profile`, `--addon` without `--registry` and `--chart-version`, neither `--addon` nor `--profile`, or `--registry`, `--chart-version` or `--values` without `--addon`). Nothing is sent to the platform in any of these cases, as before.
- **`ankra cluster ankracloud quota` on a cluster that is not an Ankra Cloud cluster says so.** It printed `unexpected status: 404 Not Found` and exited 3, as if the cluster did not exist. It now prints `<cluster> is not an Ankra Cloud cluster (its kind is hetzner); quota applies to Ankra Cloud clusters only` and exits 2, since the fix is to name an Ankra Cloud cluster. With `-o json` standard output stays empty and the message goes to standard error, as for every other refusal. A cluster that does not exist still exits 3, and the quota of an Ankra Cloud cluster is shown as before. An unknown `-o` value is now refused with exit 2 before anything is read, where it could exit 3 after the read.
- **The binaries are built with Go 1.26.10**, which fixes the `crypto/x509` advisory GO-2026-6809, so a vulnerability scan of the `ankra` binary no longer reports it.

## v0.44.0 — 2026-10-20

The headline is control over the agent version: `ankra cluster agent upgrade
--version` installs an exact agent release, `--allow-downgrade` lets that be a
rollback, and `ankra cluster agent auto-upgrade enable|disable --reason`
records why the fleet rollout was fenced off. Alongside it, `ankra services
packages init` and `publish` turn your own stack profiles into managed
services, `ankra cluster ankracloud quota` shows what the Ankra Cloud account
has left, `ankra org access-gateway` manages Cloud DNS access policies, and
`ankra cluster stacks deploy-draft` now deploys the draft of a stack that is
already running.

### Added

- **`ankra cluster agent upgrade --version <release>` installs an exact agent
  release, and `--allow-downgrade` lets it be an older one.** Without
  `--version` the command still installs the newer of the release the agent
  runs and the latest stable release, so it never moves an agent backwards. A
  `--version` older than the running release is refused unless
  `--allow-downgrade` is also given, and a release that is neither published
  nor running is refused too; both refusals print the platform's own reason
  and exit 2. `--allow-downgrade` without `--version` is a usage error. This
  is the rollback the platform's API already allowed and the CLI could not
  ask for.
- **`ankra cluster agent auto-upgrade enable|disable --reason "..."` records
  why.** Every change to the auto-upgrade switch is now on the organisation
  audit log with who made it and the setting it replaced, and `--reason` adds
  your own words, so the next person can tell a deliberate fence (a freeze
  window, a migration night) from an accident. Without `--reason` the change
  is still recorded.
- **`ankra services packages init` and `publish` turn one of your stack
  profiles into a managed service.** `init --profile <id> --profile-version
  <id> --name <name> --protocol <protocol>` writes a package for that profile
  version, pinned to it, with every connection field the protocol needs
  (postgres, redis, nats, opensearch, s3, victorialogs or victoriametrics).
  You fill in the Service, port and credentials Secret your engine uses, then
  `publish -f <file>` adds it to your organisation's catalogue. Applications set
  up from it then receive the protocol's variables (for example `REDIS_URL`),
  and the platform checks its health and probes it the way it does Ankra's own
  services. A document the platform refuses is reported with the part that
  failed.
- **`ankra cluster ankracloud quota <cluster>` shows how much of the Ankra
  Cloud account is left.** Running out of account quota used to show up only
  after the fact, as a PersistentVolumeClaim stuck Pending on
  `ProvisioningFailed` or a node-group scale failing inside a reconcile
  operation. The command lists each limit (servers, cores, memory, storage,
  floating IPs, private networks, routers) with what the account already
  holds and what is left, names the ones near or at their limit, and says how
  to raise one. `-o json|yaml` prints the report as the platform returns it.
- **`ankra org access-gateway zones|get|set` manages Cloud DNS proxy
  policies with an Ankra login.** List the organisation's Cloud zones, inspect
  an effective access policy, or set `--mode public|organisation` with
  optional repeated `--role` values. The Platform checks organisation
  membership and `members.manage` before forwarding a policy change to Cloud.
  An unknown zone exits 3 and a policy Cloud refuses as invalid exits 2.
- **`ankra org access-gateway status` checks a Platform and Cloud relay
  deployment together.** It reads live workloads and Secret references
  through Ankra, and supports JSON/YAML output without revealing credentials.
  Pass `--platform-cluster` and `--relay-cluster` to name the two clusters.
  Token equality and a browser SSO login remain separate checks.

### Changed

- **The embedded `ankra-cicd` and `ankra-ship` skills explain where a
  converted job with no `container:` runs.** A GitHub Actions job converted
  to an Ankra pipeline without a container now runs in an Ubuntu image that
  matches its `runs-on` (`buildpack-deps:noble` or `buildpack-deps:jammy`,
  pinned by digest), and a `setup-node`/`setup-go`/`setup-python`/`setup-java`
  step with a version becomes the language image of the stages after it. The
  skills say so, and that a `kind: run` stage with no image is a fatal
  `pipeline_image:` validation error. Run `ankra skills install` to refresh
  installed copies.

### Fixed

- **`ankra cluster stacks deploy-draft` deploys the draft of a stack that is
  already deployed.** The draft `ankra cluster draft -f` (or the stack
  builder) leaves on an existing stack could previously only be deployed from
  the dashboard, so the fix was to force `manifests upgrade` on each member.
  The command now reads the draft in full and promotes it through the same
  write the builder's Deploy button uses. Only the members the draft changes
  are written, the rest of the stack keeps running, and if the draft is still
  open afterwards (for example, it records a member removal) the command says
  so. This needs a platform that serves the CLI's stack-draft read. An older
  platform answers with a message pointing to the stack builder. Such a stack
  used to be refused with exit 2.
- **`ankra cluster apply --wait` and `ankra cluster stacks deploy-draft` print
  the platform's warnings.** A write that needs more new claim storage than
  the Ankra Cloud account has left now says so after it succeeds, naming the
  limit, what the account holds, what the change asks for and where to raise
  the limit. `deploy-draft` could not read a stack write that carried any
  warning at all, because it expected the warnings as plain strings; it now
  reads the objects the platform sends, and `-o json` prints each warning as
  an object with `kind`, `name`, `key`, `message` and `category`.
- **`ankra cluster draft` now says why a stack was refused.** A request the
  platform rejected as invalid (for example an addon missing `registry_name`
  or `registry_url`) used to print only the stack name and exit non-zero with
  no reason. Every refusal is now listed with where it points - the stack,
  the addon or manifest by name, and the field - and errors the platform
  reports alongside an otherwise successful response fail the stack instead
  of being dropped.
- **Cluster resource commands accept the declared plural of a custom
  resource.** Pass `--resource backuprepositories` with `--group velero.io
  --api-version v1` when a CRD's plural cannot be derived from its kind. This
  fixes false not-found results from `cluster patch`, `cluster delete` and
  `cluster describe` for resources such as Velero BackupRepository.
- **CI capacity hints name the full pool member.** Pending steps on another
  cluster no longer make an idle primary appear full or recommend increasing
  its workers.

## v0.43.1 — 2026-10-19

`ankra chat actions confirm` now tells a script the truth: `-o json` says
`success: true` for an action that ran, and a confirmation the platform
answered without running the action exits 1.

### Fixed

- **`ankra chat actions confirm -o json` reports `success: true` for an
  action that ran.** The platform's confirm answer says what happened in
  `status` and carries no `success` field, so the CLI printed
  `success: false` next to `status: confirmed` and "Action executed
  successfully", and a script checking `.success` treated every working
  confirm as a failure. `success` is now true exactly when the status is
  `confirmed`. A confirm the platform answers with any other status (`failed`
  when the action errored, or when the organisation's write limit refused it
  and the card is still pending) no longer prints "Action ... confirmed": it
  exits 1 with the platform's reason, after the JSON or YAML document when
  `-o` is set. A reject still exits 0.
  `-o yaml` now uses the same field names as `-o json`.

## v0.43.0 — 2026-10-19

The organisation's Kubernetes access policy can now be changed from the
CLI the only way it may be: by proposal. `ankra org access-policy set`
records the change you want and prints a link, and an organisation owner
or admin applies it, signed in. No token can change the policy itself.

### Added

- **`ankra org access-policy set` proposes a change to the organisation's
  Kubernetes access policy, and a person applies it.** The policy stays
  human-only: no token can change it. `set` takes only what should change
  (`--creator-role`, `--max-role`, `--elevated-max-ttl 4h|7d|none`,
  `--require-reason-from <role>|none`) and a required `--reason`, and prints
  the policy before and after with the changed rows marked, the proposal id,
  when it expires (7 days) and the link an organisation owner or admin opens,
  signed in, to apply it. Nothing changes until they do; the CLI cannot apply
  it. `--wait` blocks until the proposal is decided and exits 0 when it was
  applied, 4 when it was dismissed, 1 when it expired or a newer proposal
  replaced it, and 5 when `--timeout` (default 30m) ran out. `ankra org
  access-policy proposals [--status pending|all]` and `proposal <id>` read
  them, and `get` names a pending proposal and its link. Proposing needs the
  `kube_access.manage` permission (exit 7 without it); a proposal the platform
  refuses as invalid or identical to the live policy exits 2.

## v0.42.0 — 2026-10-19

Signed provenance comes to the CLI: `ankra application provenance` and
`ankra org provenance` show and change whether deploys verify the
attestations a pipeline publishes, and manage the organisation's signing
keys. Stack profiles now treat an empty value as a value: `--set name=` and
an empty default bind `""` instead of falling back or reading as unset.

### Added

- **`ankra application provenance` and `ankra org provenance` show and change
  whether deploys verify signed provenance.** A pipeline's publish step signs
  a statement about every image it publishes, and a deploy can refuse an image
  that is not attested. `ankra application provenance get <app>` shows the
  mode an application's deploys run under (`off`, `warn` or `enforce`) and
  whether it is the application's own setting, the organisation default or
  Ankra's default; `set <app> --mode off|warn|enforce` changes it (`--clear`
  makes the application follow the organisation again); `verify <app> --image
  <ref>` is a dry-run that reports what a deploy of those images would do and
  exits 1 when it would be refused. `ankra org provenance get|set` holds the
  organisation default, and `keys`, `rotate` and `revoke <key-id>` manage the
  organisation's signing keys (`keys --public-keys` prints the PEM for
  `cosign verify-attestation`). Under `enforce`, a version published before
  the application's first attested publish cannot be deployed or rolled back
  to: every command that shows or turns on `enforce` says so, and how to
  switch to `warn` and back. Turning `enforce` on asks first (`--yes` skips
  it), and so does revoking a key. Changing a mode or a key needs the
  `security.manage` permission (exit 7 without it).

### Fixed

- **An empty stack profile value is a value.** `ankra stack-profiles apply
  --set name=` (and `--set-file`/`--set-env` resolving to an empty string)
  now binds the empty string instead of falling back to the input's default
  or a choice's derived value, and an input whose default is `""` deploys
  with `""` instead of being reported as unresolvable. Bindings are sent
  with `explicit: true` so the platform can tell them from inputs the portal
  leaves blank. `apply --dry-run` shows an empty default or `--set` as `""`
  rather than "unset", and still lists a blank required input as missing.
  Needs the matching platform release; against an older platform the empty
  `--set` keeps its previous behaviour.

## v0.41.0 — 2026-10-18

The headline is reaching cluster-scoped kinds: `ankra cluster delete`,
`patch` and `describe` now handle CustomResourceDefinitions and the other
built-in cluster-scoped kinds without a namespace, and take `--cluster-scoped`
for custom kinds such as ClusterIssuer, so a chart install blocked by leftover
CRDs can be cleared without kubectl. Secrets move out of argv and prompts:
`ankra org variables set --secret`, `ankra helm credentials --password-stdin`
and an API key that no longer has to be passed on the command line.

### Added

- **`ankra cluster delete`, `patch` and `describe` reach cluster-scoped
  kinds outside the built-in set.** A CustomResourceDefinition no longer
  answers "--namespace (-n) is required": `crd`, `crds` and
  `CustomResourceDefinition` resolve to `apiextensions.k8s.io/v1` and are
  cluster-scoped, so `ankra cluster delete crd kafkas.kafka.strimzi.io` clears
  a leftover CRD that blocks a chart install. APIService,
  Validating/MutatingWebhookConfiguration, PriorityClass (`pc`),
  RuntimeClass, CSIDriver, CSINode and VolumeAttachment join the table the
  same way. A cluster-scoped custom kind (ClusterIssuer, ClusterPolicy, ...)
  takes the new `--cluster-scoped` flag alongside `--group` and
  `--api-version`, and the usage error for a custom kind without a namespace
  now points at it.

- **`ankra helm credentials create` and `update` take `--password-stdin`.**
  The password can be piped in for scripted and agent use instead of only an
  interactive prompt; the trailing newline is dropped and an empty stdin is a
  usage error.

- **`ankra org variables set --secret` stores a secret organisation
  variable.** A credential stored through the CLI no longer has to be
  readable by every member: `--secret` creates the variable as a secret, or
  marks an existing one secret, and `--secret=false` makes it plain again (an
  update without the flag keeps the current setting, and an update with it
  says whether the variable is now secret). `ankra org variables set NAME
  --secret` with no value marks an existing variable secret without resending
  its value; `--description` works the same way, and naming neither is a
  usage error. `list` and `get` show a `SECRET` column and a `Secret:` line
  and never print a secret's value, and `-o json|yaml` carries a new
  `is_secret` field. The new `ankra org variables reveal <name>` prints a
  variable's stored value on its own line (`-o json|yaml` for `{name,
  value}`); it needs permission to change variables, every reveal is recorded
  in the audit log, and an unknown name exits 3. A refused variable write no
  longer echoes the value in its error message.

- **`ankra org ci-settings set` covers the path-filter safety net.** It gains
  `--always-run-stage` (repeatable; replaces the list, empty clears it),
  `--full-run-on-default-branch` and `--skip-markers everywhere|
  except_default_branch|never`, which were settable only in the portal and
  the API. `get` shows them, and `-o json|yaml` carries
  `ci_always_run_stages`, `ci_full_run_on_default_branch` and
  `ci_skip_markers` when the platform reports them.

- **`ankra org ai-environment set` sets where AI workspaces run and how long
  they live.** New flags: `--staging-cluster` (name or id; empty clears it),
  `--workspace-ttl-hours`, `--demo-ttl-hours`, `--demo-ttl-role-cap
  <role>=<hours>` (repeatable) and `--default-gateway-mode ask|agent`. `get`
  shows them, and `-o json|yaml` gains `staging_cluster_id`,
  `staging_cluster_name`, `staging_cluster_online`, `workspace_ttl_hours`,
  `demo_ttl_hours`, `demo_ttl_role_caps` and `default_gateway_mode`.

### Changed

- **`ankra ai endpoints create` reads the API key from stdin or a masked
  prompt.** `--api-key` is no longer required and is deprecated, because a key
  on the command line lands in shell history; it still works and prints a
  warning. `--api-key ""` is a usage error rather than a fall-through to
  stdin, and a stdin that is not a terminal and sends nothing within three
  seconds (ssh with a command, `docker run -i` without `-t`) fails with a
  usage error instead of waiting. `ankra ai openrouter set` reads its key the
  same way.

- **An invalid control-plane `set-count` exits 2.** A count that is not a
  number, or not one the provider accepts, is a usage error (exit 2); it
  exited 1 before.

- **`ankra security dispositions update -o json|yaml` and `revoke -o
  json|yaml` print the bare policy.** The output is the policy object itself
  (`id`, `disposition`, `status`, `selector`, ...), not the
  `{policy, preview}` envelope `record` prints. A script that read
  `.policy.<field>` from update or revoke output reads `.<field>` instead; it
  was getting empty values before, because the platform never sent that
  envelope for these two.

### Fixed

- **`ankra stack-profiles drafts annotate --default ""` clears the default.**
  It used to drop the default from the input, and the platform, which
  re-detects a draft's inputs on every save, filled it straight back in from
  the stack's variables, so `drafts validate` kept reporting "is required
  and also carries the default". The CLI now sends the empty default, which
  the platform keeps, and a required input without a default validates.

- **`ankra cluster apply --dry-run --cluster <name|id>` no longer crashes.**
  A dry-run validates the file offline, without credentials, but it still
  tried to resolve `--cluster` through the API and panicked. It now validates
  the file and says that `--cluster` is resolved when the file is applied.

- **Commands run in the organisation `ankra org current` shows.** With no
  `--org` or `ANKRA_ORG`, requests ran in the platform's current
  organisation, which also changes when you switch organisation in the portal
  or another session, so a command could silently act on a different
  organisation from the one `ankra org switch` selected (for example `ankra
  pipeline get` answering "Pipeline repository not found"). The CLI now sends
  the selected organisation with every request made with your `ankra login`.
  `--org` and `ANKRA_ORG` still win, and a token passed with `--token` or
  `ANKRA_API_TOKEN` keeps its own organisation. `ankra org current` warns when
  the portal's current organisation differs from the CLI's selection, or when
  the selection names an organisation you no longer belong to, and a refusal
  caused by such a selection now tells you to run `ankra org switch` or set
  `ANKRA_ORG`.
- **A deleted resource no longer reads as live.** `ankra cluster describe`,
  `ankra cluster get <kind> <name>`, `ankra cluster logs <pod>
  --all-containers` and `ankra cluster terminal` printed or used the
  platform's last record of an object the cluster had already deleted, so a
  pod removed while the agent was offline still showed as running. They now
  say `<kind> "<name>" was deleted from the cluster at <time>` and exit 3
  (not found), as they already did for an object that never existed. A named
  read the platform could not complete (lost RBAC, an apiserver that did not
  answer) is now reported with the platform's reason and exit 1, instead of
  as a missing object; `get <kind> <name>` of a missing object exits 3 rather
  than printing `No <kind> found.`

- **`ankra application pipeline validate` takes `--no-local-graph`.** It
  reads the local dependency graph for `affected:` stages the same way
  `ankra pipeline validate` does, but had no way to turn that off: the flag
  was registered only on `pipeline validate`, so the application variant
  always read the graph. `--no-local-graph` now shows those stages as decided
  at run time on both commands, and both register their flags from one place.

- **`ankra security dispositions update` and `revoke` print the policy they
  changed.** Both printed an empty summary because they expected the
  policy-and-preview shape `record` returns, while an edit or revoke returns
  the policy alone. They now show the stored policy.

- **Control-plane `set-count` says what actually happens.** The help said a
  count change needs a stopped cluster; growing the control plane may happen
  live on a running cluster (the platform says why when it refuses), and only
  a reduction needs a stop. After a live change the command now names the
  operation to follow instead of telling you to start a running cluster.
  Proxmox VE also accepts 5 controllers, which the CLI used to refuse before
  asking the platform.

## v0.40.0 — 2026-10-17

The headline is faster CI you can see and preview: `ankra pipeline get` and
the new `ankra pipeline time-saved` show the CI time path filters, the
dependency graph and promoted publishes saved; `ankra pipeline validate`
lists named path sets and, inside a checkout, answers `affected:` stages from
the same dependency graph the run reads; and `--full` on `pipeline run` and
`rerun` sets the path filters aside when you need everything. Every `-o json`
change is an added field; no existing key changes.

### Added

- **The agent skills steer assistants onto Ankra's recommended paths.**
  `ankra skills install` ships all 25 skills reviewed against the current
  CLI and documentation. `ankra-platform-principles` names seven golden paths
  (ship code, GitOps as the source of truth, the estate, day 2, agent-driven
  work, fast CI, infrastructure as code) and routes every request to the skill
  that owns it. Every other skill opens with a short recommended path saying
  what to do first, which skill takes over next and what to avoid. Commands,
  flags and fields that had drifted are corrected: for example
  `registry_url` instead of the legacy `repository_url`, the teardown and
  preflight rules per provider, and backups being available to every
  organisation. Capabilities the skills did not cover are added: fast CI with
  `promote_from` and the merge train, hub-and-spoke observability, GitOps
  conflicts and repointing, Ankra Cloud Kubernetes, AI review repositories,
  service tokens and GitHub OIDC trust.

- **The `ankra-terraform` skill covers Terraform provider 0.3.0.** The
  provider now manages what the CLI can create, change or delete (97
  resources and 42 data sources: every cluster lane, managed Kubernetes,
  node groups, credentials, Helm registries, variables, cluster settings,
  alerts and DNS, applications and pipelines, stack profiles, backups, the
  image registry, members, tokens, and AI, cost and security settings), and
  `ankra skills install` now teaches assistants those resources, the
  `project_id` the provider needs in organisations with projects, and which
  changes replace, re-mint or refuse. On provider 0.2.x only the cluster
  resources exist, and the skill says so. It also says the provider's
  organisation override falls back to `ANKRA_ORG`, the CLI's variable, not
  the `ANKRA_ORGANISATION_ID` that Ankra Pipelines sets in every step.

- **`ankra pipeline validate` lists the definition's named path sets.** A
  definition that declares `path_sets:` (ankraio/cluster#4862) gets a `Path
  sets` block after the violations: each set with every set it includes
  expanded, the sets it includes, and every path list and set that uses it.
  `-o json|yaml` carries them as a new `path_sets` field, absent when the
  definition declares none. The ankra-ship and ankra-cicd skills document
  `path_sets:`.

- **`ankra pipeline run --full` and `ankra pipeline rerun --full` run every
  stage.** The pipeline's path filters (`on.<event>.paths`, `when.paths` and
  `paths:`) are set aside for that one run, and the run records who asked; a
  stage's `if:` still decides. The same flag is on `ankra application
  pipeline run` and `rerun`. `pipeline get` now prints a `Full run:` line
  saying why a run set its filters aside (a `--full` dispatch or re-run, the
  `ankra:full-run` pull request label, the organisation's default-branch
  policy or the definition's `full_run:` block), and `-o json|yaml` carries
  `full_run_source`, `full_run_requested_by` and `full_run_message`, absent
  for a run that applied its filters. A run skipped because its pushed commit
  carried a skip marker shows its `skip_marker` error class with what it
  means.

- **The ankra-ship and ankra-cicd skills teach `affected:`.** They say when
  to name the Go or pnpm workspace packages a stage tests instead of listing
  globs, that `affected:` beside a `when` path filter is refused as `paths:`
  is, and how a not-affected skip meets CI slots and promotion: it is settled
  without waiting for a slot, and a promoted push counts it when the push
  changes nothing the pull request run's graph was not asked about.

- **`ankra pipeline validate --changed-file` reads the dependency graph for
  `affected:` stages.** A stage that declares `affected:` (Go packages or pnpm
  workspace packages) is decided at run time by the run's checkout, from the
  dependency graph of the commit it checks out (ankraio/cluster#4866).
  Inside a git checkout, `validate --changed-file` now runs the same analysis
  against the working tree and shows, per stage, whether the change reaches it
  (`graph: affected`) or not (`skip: not affected (graph)`, satisfied for the
  stages that need it). `--no-local-graph` leaves them to the run. The CLI
  carries its own copy of the analysis and says so when it differs from the
  platform's; it never runs a script the API sends. Needs `sh`, `git`, `awk`
  and `grep` (not on Windows). `--changed-file` names are now cleaned to the
  repository-relative form (`./api/x.go` is `api/x.go`), and one outside the
  repository is a usage error.

- **`ankra ai memories list` and `ankra ai memories clear` show and delete
  what the assistant remembers about you.** Ankra's chat stores short facts
  from your conversations and recalls them into later ones; until now they
  were only visible in the portal. `list` prints your memories newest first
  (`--limit` up to 200, and it says when there may be more), and `clear`
  deletes all of yours in the current organisation after a confirmation
  (`--yes` to skip it). Both act on your own memories only and take `-o
  json|yaml`. A platform without the token routes (ankraio/cluster#4859) is
  named as such instead of reading as "no memories".

- **`ankra pipeline get` shows how much CI time a run saved, and `ankra
  pipeline time-saved` totals it.** Under the run's steps, a `Time saved`
  line gives the platform's estimate of the CI time path filters and a
  promoted publish kept the run from spending, with one line per skipped
  stage saying why and what the estimate is based on. A stage with no
  history is shown as unknown and never counted. A stage the dependency
  graph skipped is named as such ("not affected: no changed file is in its
  dependency graph", reason `not_affected`, ankraio/cluster#4888), and
  `time-saved` totals it on its own line. `-o json|yaml` adds the
  record as a new `time_saved` field and leaves every existing field as it
  was. `ankra pipeline time-saved` totals the organisation, or one pipeline
  with `--application` or `--repository`, over the last 30 days (`--window
  7d` for 7). A platform without the routes (ankraio/cluster#4863)
  prints nothing extra, and `time_saved` is null.

## v0.39.0 — 2026-10-17

### Added

- **`ankra pipeline cancel --force` and `ankra application pipeline cancel
  --force` skip a cancelled run's finally stages.** The platform now runs a
  started run's `finally:` stages after a cancel, before the run concludes
  cancelled (ankraio/cluster#4856). `--force` (`?force=true`) skips them, so
  the run concludes at once; on a run that is already cancelling it stops the
  finally stages still running. Cancelling a cancelling run again without
  `--force` is refused by the platform. The cancel help says all of this.

### Changed

- **A cancelled run running its finally stages reads "cancelling".** Its
  status is still `running`, which hid that it had been stopped; `pipeline
  list`, `pipeline get` and the cancel message now say "cancelling", and the
  cancel prints `Run #N cancelled; running its finally stages before it
  concludes (use --force to skip them)`. In `-o json` / `-o yaml` every
  pipeline run gains a `cancelling` boolean; no other key changes, and a
  platform too old to send it reads as `false`.
- **The ankra-ship and ankra-cicd skills say `finally` runs after a cancel**,
  within a 15-minute budget, and that `ankra pipeline cancel --force` skips
  it. They used to say a cancelled run runs neither `on_failure` nor
  `finally`. Run `ankra skills install` to pick up the new text.

## v0.38.0 — 2026-10-17

### Added

- **`ankra tokens list --service` and `ankra tokens create <account> --service
  --role <role>` manage the organisation's service tokens.** Until now only
  `tokens rotate --service` existed, so finding a service token's id meant the
  portal, and the token expiry warning pointed at a `tokens list --service`
  that was an unknown flag. The listing shows each token's service account,
  label, role (none when the account was stood down), status and expiry;
  `create` mints a token for the named service account, creating the account
  with `--role` when there is none of that name, and shows the value once.
  Both need `members.manage` and exit 7 without it.

### Fixed

- **Revoking a grant that comes from an organisation role says it was not
  revoked, and exits 2.** Since the platform refuses that revoke (HTTP 409:
  change the member's role, or the role's Kubernetes access), v0.37.0's
  `cluster access --help`, `revoke --help` and the `list` footer still said
  the revoke worked and the role sync undid it, and the command exited 1 like
  a transient failure. The help and footer now say a role grant cannot be
  revoked here; `revoke <email>` revokes the member's other grants, then
  names the kept role grants and exits 2, so a script never reads the
  member's access as gone while a role grant remains.
- **`cluster access list` and `security access` name a service account.** A
  grant held by a service account has no email, so it showed as a bare user
  id; it now reads "service account <name>", from the organisation's member
  list. A grantee the member list cannot name keeps its id.
- **kubectl's "no access grant" hint fits a service account.** With no grant,
  the kubeconfig credential plugin told everyone to `grant <your-email>`,
  which a service account cannot use. It now points a service account at
  `ankra cluster access elevate`, a person at `grant`, and names both when it
  cannot tell which the token belongs to.
- **`cluster kubeconfig add --help` says whose access kubectl gets.** The
  credential plugin runs `ankra cluster kube-token`, which uses the saved
  `ankra login` in `~/.ankra.yaml` first and `ANKRA_API_TOKEN` from kubectl's
  environment only when nothing is logged in. Automation that should act as a
  service account must run where no one is logged in and export the service
  token as `ANKRA_API_TOKEN`; the help now says so, with an example.

## v0.37.0 — 2026-10-17

### Fixed

- **`ankra cluster access grant|elevate|revoke|list` exit with the code
  that says what to do.** Every refusal from the platform exited 6, the
  "run `ankra login`" code, though logging in again never helps. A refusal
  by the organisation access policy (a role above the ceiling, a missing or
  too long `--expires`, a missing `--reason`) now exits 2, because changing
  the flags is the fix whatever your role; a refusal because your role lacks
  the permission (`elevate` without `kube_access.elevate`, `grant` without
  managing kubectl access) exits 7; only rejected credentials exit 6.
  `elevate` without `--expires` or `--reason`, an unknown `--role` and an
  unreadable `--expires` exit 2 instead of 1. The messages are unchanged and
  `ankra cluster access --help` lists the codes.
- **`ankra cluster access list` shows where each grant came from and whether
  the policy would refuse it today.** The platform sends both, but the CLI
  dropped them. A Source column reads manual, creator, role or elevated, and
  an Over policy column reads yes or no; either reads unknown when the
  platform could not tell, never "manual" or "no", and `-o json` keeps them
  as `null`. A grant from the member's organisation role comes back after a
  revoke (the role sync re-creates it), so the list and `revoke` now say to
  change the member's role instead.
- **`ankra cluster access elevate` says when the access works.** The binding
  reaches the cluster within about 30 to 60 seconds, and kubectl answers 403
  Forbidden until then; the success message now shows the grant's status and
  says to retry kubectl until it is applied.
- **`ankra org access-policy get -o yaml` uses the API's key names**
  (`creator_grant_role`, `is_configured`, ...) instead of `creatorgrantrole`
  and `isconfigured`, as `ankra cluster access list -o yaml` now does for
  grants. The table's first line says plainly whether the organisation has
  set a policy (`Configured: yes` or `no`), so support can tell you what to
  look for.

## v0.36.0 — 2026-10-16

### Changed

- **`ankra exec` and the `ankra dev` shims forward `GOMEMLIMIT`.** A Go build
  that CI holds to a soft memory ceiling (ankra-cli's own workflow sets
  `GOMEMLIMIT=5GiB` for the 105k-line `ankra/cmd` compile) can now be held to
  the same one in the Ankra Workspace: set it here and the remote command
  sees it. Unset, the workspace's own default applies (five eighths of a run
  slot, 5GiB in a workspace of 8 GiB or more). Platforms older than the
  allowlist change refuse the variable with "This environment variable
  cannot be forwarded"; unset it for one command to run there.
- **A node-group write submitted without `--wait` now says where a late
  refusal is recorded.** The platform can accept a node-group change (an
  instance-type resize, scale, add, delete, labels, taints or autoscaling) and
  then have the provider refuse it, for example when the requested server type
  has no stock in the cluster's location. That refusal is recorded as a failed
  `node_group_write` operation carrying the provider's reason, and the
  "submitted" output (and the `hint` in `-o json`) now names
  `ankra cluster operations list --failed --cluster <id>` to read it. With
  `--wait` the refusal still fails the command with the provider's reason.
- **`ankra org usage` says why a closed month's vCPU line has no amount.** A
  closed month with no invoice reads "no invoice for this month, so unknown"
  (never zero), a day or part of a closed month reads "priced on the whole
  month's invoice; view by month", and an invoice that does not price the line
  reads "invoice does not price it", instead of `unpriced (<basis>)`.

## v0.35.0 — 2026-10-16

### Added

- **`ankra login --github-oidc` signs a GitHub Actions job in to Ankra with no
  stored token, and `ankra org oidc-trust create|list|delete` manage who may.**
  Inside a job that has `permissions: id-token: write`, the command requests
  the job's OIDC ID token for the Ankra audience, exchanges it at the platform
  for a token that lasts 15 minutes by default (a policy may set 1 minute to 1
  hour) and saves it for the rest of the job. Both tokens are masked in the
  Actions log. An organisation admin creates a trust policy first, naming one
  repository exactly (owner/name plus the numeric repository and owner ids,
  so a renamed or re-created repository cannot inherit it) and optionally a
  ref, an environment and a workflow. Pull request runs are refused unless the
  policy opts in. It needs the organisation id (`--organisation-id`, or
  `ANKRA_ORG` set to the id). Workflow snippet in `docs/github-actions-oidc.md`.
- **`ankra tokens rotate <token_id>` renews a token before it expires.** It
  issues a new token with the same name and scopes and keeps the old one
  working for an overlap window (`--overlap-hours`, 0 to 168, default 24),
  so you can update every place the old token is used before it stops by
  itself. `--service` rotates an organisation service token. When stdout is
  not a terminal the command prints only the new token value, so
  `TOKEN=$(ankra tokens rotate <id>)` works; the explanation goes to stderr,
  and `-o json` prints the whole response. It needs a platform that serves
  the rotate endpoints.
- **The token expiry warning now says how to fix it.** The stderr line points
  at `ankra tokens rotate <id>` instead of asking for a new token by hand.

## v0.34.0 — 2026-10-15

### Added

- **`ankra pipeline get` says when a run waits for room for its reservation,
  and prints the reservation.** A running run whose first step is waiting
  for a node with room for the run's capacity reservation now shows a
  `Waiting` line with the platform's sentence and a `Reserving` line with
  how long it has waited and the CPU and memory it is holding out for. Every
  run also prints a `Reservation` line (mode, estimated room and observed
  peak) when its cluster reserves capacity, and `-o json` carries the same
  as `reservation` and `reservation_wait`. Runs on clusters with the
  reservation off, and platforms older than the field, print nothing new.

- **The CLI warns, once per run, when the API token it uses expires within
  seven days.** On 2026-10-13 a CI deploy token reached the end of its 90-day
  lifetime with nothing said beforehand, and every deploy after it failed on
  `unauthorized`. The platform now says on every response when the token
  expires, and the CLI prints one stderr line when that is a week or less
  away: `Warning: the Ankra API token in use expires in 3 days (2026-10-18
  13:00 UTC). Create a replacement ...`. It goes to stderr, so `-o json`
  output stays parseable, and it never prints the token. A platform that does
  not send the expiry yet produces no warning.
- **`ankra tokens list` shows when each token expires and flags the ones
  about to.** The Expires column reads the date and how far off it is
  (`2026-10-18 (in 3 days)`, `(expired)`), where it used to show the raw
  zone-less timestamp. A live token inside seven days reads `Expiring` in the
  Status column, an expired one `Expired`, and a stderr hint says to create a
  replacement before revoking the old one. `-o json` carries the platform's
  `days_left`.
- **`ankra org dns add <name> AAAA <ipv6>` publishes an IPv6 record in the
  organisation's zone.** The platform refused AAAA with "record_type must be
  one of CNAME, A, or TXT", so no IPv6-only origin could be named under the
  org's ankra.cc zone. The platform now accepts AAAA with an IPv6 address
  (an IPv4 address is refused) for a zone on Ankra Cloud; the help and the
  `--type` flag of `update`/`delete` list it.
- **`ankra credentials ssh-key create|list` manage the organisation's SSH key
  credentials without picking a provider.** An SSH key credential belongs to
  the whole organisation and attaches to any cloud cluster, but creating one
  from the CLI meant going through a provider group (`credentials hetzner
  ssh-key create`) or a raw API call. `create --name <n>` takes the key with
  `--public-key "<key>"`, `--public-key-file ~/.ssh/id_ed25519.pub`, or
  `--generate --private-key-file <path>`, which writes the platform-generated
  private key there with mode 0600 (the file must not exist yet and is claimed
  before the platform is asked, so the one-time key cannot be lost to an
  unwritable path; it never appears in `-o json`). A private key passed by
  mistake is refused before anything is sent. The platform's refusals print
  as sentences, so a duplicate reads "ssh_public_key: An SSH key with the
  same public key already exists ('maas')" instead of a JSON body. `list`
  shows the credentials; it gains a Fingerprint column once the platform's
  list returns one (it does not yet).
- **`ankra credentials get` shows which key an SSH key credential holds**:
  its type, SHA256 fingerprint (the same value `ssh-keygen -l` prints),
  comment and the public key line, so you can tell which credential holds a
  given key.
- **`ankra cluster ankracloud create` and `preflight` take `--network-mode
  ipv4_nat|ipv6_only`.** A zone with no public IPv4 left for the bastion
  used to be a dead end from the CLI: the preflight answered "create the
  cluster with network_mode ipv6_only" and no flag could pass it. The flag
  now goes through on both commands; omit it for the server default
  (`ipv4_nat`), and a value outside the two the platform knows is refused
  before anything is sent.
- **`ankra cluster agent ci set --build-apparmor-profile <name>` runs the
  rootless image builder under a Localhost AppArmor profile installed on the
  cluster's nodes.** On nodes whose container runtime confines the builder
  with its default AppArmor profile (containerd on Ubuntu denies it the mount
  rootlesskit needs), builds otherwise fail in-cluster and fall back to Ankra's
  builders; the build namespace's Pod Security Baseline admits a Localhost
  profile, so nothing else is relaxed. An empty value clears it. `get` shows
  `Build AppArmor` and whether the agent advertises it, and the command exits
  non-zero when a platform predating the setting did not store it.
- **`ankra pipeline tests quarantine` keeps a known-flaky test from failing
  your runs while someone fixes it.** The quarantine is off until `ankra
  pipeline tests quarantine settings --enable` turns it on for the repository.
  `quarantine candidates` lists the default branch's tests that qualify
  (flaky in at least 10% of at least 20 runs over the last 30 days, both
  adjustable with `--min-flaky-rate` and `--min-samples`), `quarantine add
  <test key> --reason "..."` quarantines one, and `quarantine release <id or
  test key>` ends it; a quarantine also ends itself after 10 passes in a row
  on the default branch (`--release-after`). A quarantined test still runs and
  is still reported: only a run step whose sole failed tests are quarantined
  succeeds instead of failing. `ankra pipeline tests <run>` keeps every failed
  test in its Failed list and adds a "Quarantined failures" section saying
  whether each one's step was forgiven or failed anyway, and `ankra pipeline
  get` names the steps the quarantine forgave. The platform's refusals (the
  quarantine is off, the test is not flaky enough, it is already quarantined)
  are printed as the platform words them, with exit 1. An older platform's
  run summaries print exactly as before.
- **`ankra cluster control-plane-heal get|set` shows and changes whether Ankra
  restarts a NotReady control plane.** When one control plane node has been
  NotReady for several minutes while the others are Ready and etcd keeps
  quorum without it, Ankra can restart just that node through your cloud
  provider. `get` shows the switch (on by default) and the latest episode:
  which node, how it ended or why Ankra is not restarting it yet, and whether
  the platform acted or only recorded what it would have done (shadow).
  `set --enabled=false` turns the restart off for the cluster, `--enabled=true`
  turns it back on; the flag is required so a change is always explicit, and
  turning it off needs `clusters.write` and does not ask for confirmation. The
  NotReady card stays visible either way, and `-o json` prints the platform's
  answer as it is.
- **`ankra cluster agent status` says when the agent needs a security
  upgrade.** An agent that has not moved to the scoped NATS credentials yet
  shows `Security upgrade: required`, because it stops connecting once the
  platform retires the wider credentials it holds today. The upgrade command is
  printed once, and not at all while an upgrade is already running. Nothing is
  shown when the agent is already on the scoped credentials, or when the
  platform cannot tell, and `-o json` carries the platform's
  `security_upgrade_required` value as it is.
- **`ankra canvas publish|list|unpublish` shares an HTML, SVG or Markdown
  file as a static page at its own URL.** `publish report.html` prints the
  page URL as the last line of output (so `| tail -n 1` captures it), and
  `-o json` prints the publication instead. Publishing the same file again
  updates the same page and keeps the URL, because the page is identified by a
  hash of the file's absolute path unless you pass `--conversation-id` and
  `--artifact-id` yourself; moving the file publishes a new page. The language
  comes from the extension (`--language` overrides it); any other language, or
  a file over 200000 characters, is refused before anything is sent. `--title`
  and `--ttl-hours` set the page title and how long it stays live. `list`
  shows the organisation's pages and `unpublish <id>` takes one down.
- **`ankra cluster agent resources get|set` sizes the cluster agent's own
  pod.** `set --memory-limit 2Gi` (and `--memory-request`, `--cpu-limit`,
  `--cpu-request`) stores the agent's memory and CPU limits and requests on
  the platform, so every agent install or upgrade Ankra renders carries them,
  instead of a hand-run `helm upgrade --set resources.limits.memory=...` that
  the next agent upgrade quietly undid. Only the flags you pass are sent;
  passing an empty value (`--memory-limit ""`) puts that member back on the
  chart default. `get` shows the four values ("chart default" for one the
  cluster does not set), when they last changed and how the platform applied
  them, and both verbs print the platform's sentence saying whether the agent
  took the change now, at its next upgrade or when it reconnects. `-o json`
  keeps unset members as `null`.

### Changed

- **`ankra cluster ssh-keys get` (and `cluster ovh ssh-keys get`) name the
  attached keys.** The attached section printed bare credential ids while the
  names sat in the same response; each attached id now prints with its name,
  and an id the organisation's SSH key credentials do not name says so.
  `-o json` is unchanged.
- **A service whose cluster was deleted says so.** `ankra services list`
  and `get` mark its cluster `(deleted)`, and `get` names `ankra services
  delete <name>` as the way to release the name. The retirement review says
  it removes nothing because the cluster took the stack, namespace and data
  with it, instead of printing an empty "Removes:" heading.
- **A failed service setup only suggests a retry the platform accepts.**
  `ankra services get` on a `deployment_failed` service suggests `ankra
  cluster operations retry <id>` only for a failed, cancelled or critical
  operation; a timed-out one is told to retire the service and set it up again,
  since the platform refuses to retry it. When no step recorded an error, the
  operation's own error is shown. `ankra cluster operations retry` now says
  which states it retries.
- **`ankra services list` and `get` say when a service is running.** A
  service the platform still records as `verification_pending` now reads
  `deployed` once a readiness check has connected to it, and `running` while
  Ankra observes it serving with no failing check, the same words the portal
  uses. Before, every engine read `verification_pending` for its whole life,
  which reads as "not done". `-o json` keeps the platform's own value.
- **A failed service setup says why.** `ankra services get` on a
  `deployment_failed` service prints the failing step's error and the next
  commands: `ankra cluster operations steps <id>` to see every step,
  `ankra cluster operations retry <id>` to try again, or `ankra services
  delete <name>` to retire it. Before, the reason was only in the operations
  list.
- **Service consumers are named by their application.** `setup`, the setup
  review, `get` and `delete` print the application's name instead of its id.
- **A bare package name picks the newest version.** `ankra services packages
  get postgresql` and `ankra services setup --package postgresql` use the
  newest version of the package and say which one on stderr, instead of
  refusing because several versions exist. A name two publishers share is
  still refused; pass `name@version` or the id.

- **`ankra pipeline rerun --help` describes how the platform plans a re-run
  now.** A re-run repeats the original event: a re-run of a push runs its
  push-only stages, a re-run of a pull request plans as a pull request, and a
  re-run of a schedule as that schedule, while a re-run of a tag or a manual
  or API dispatch stays a plain re-run. The help no longer says a re-run's
  trigger filters push-only stages out. It also says that `--failed-only`
  re-checks steps skipped behind a failure, and that a re-run's publish does
  not roll the deployment. `ankra application pipeline rerun --help` shows
  the same text.
- **The AI commands explain a billing pause instead of printing a raw
  status.** When the organisation's billing standing pauses AI (prepaid
  credit used up, an invoice overdue, a credit limit or the free tier
  exceeded), `ankra chat` and `ankra chat health --ai` now print the
  platform's own sentence - what is paused, that running clusters are
  unaffected, and what resolves it - followed by one line pointing at the
  portal's Billing page for the organisation, instead of `chat failed:
  status 402, body: ...`. The refusal is read wherever it arrives: on the
  request, or on the error frame of a streaming reply, where it used to end
  as a generic stream error. `ankra chat -o json` prints its document with
  `error_code` `BILLING_RESTRICTED` and the sentence in `detail`, even when
  the pause stopped the question before a turn started, so a job can tell
  it from a failed answer. The command exits 1, the generic refusal code: a
  re-login or a role change does not resolve it. The same pause also
  refuses new clusters, with the same code, so the Billing hint follows
  that refusal on any command that meets it, not only the AI ones.

### Fixed

- **The lifecycle systemtest no longer passes with its autoscaler identity
  check unmade.** With `ANKRA_SYSTEMTEST_AUTOSCALING=1`, the check that the
  cluster autoscaler registers every worker (the only one covering
  cluster#3557) used to be recorded as a SKIP on the first failed log read,
  or when the log held no complete main loop, and a SKIP never changed the
  exit code, so such a run read as all-PASS. A failed log read is now
  retried within `AUTOSCALING_IDENTITY_GRACE`; a check still unmade at the
  end of it is recorded as `UNASSERTED` with the reason, counted on the
  summary line (`N passed, N failed, N not asserted, N skipped`), listed in
  the job summary, and fails the run. Other SKIPs (an opt-in step left off,
  a lane without its settings) still never fail it.
- **`ankra application ship` prints `Live:` only for a URL that routes to the
  workload.** Ship took the first Ingress hostname as the live URL without
  looking at where the Ingress sends traffic, so it printed
  `Live: https://bakeoff-conductor-hub...` for an Ingress whose backend named
  Service `bakeoff-conductor-hub` while the release's Service was
  `conductor-hub`, and every request to it failed. Ship now reads the Ingress
  rules for the host and checks each backend Service exists, exposes the
  port the Ingress asks for and has a ready endpoint. When one does not, ship
  exits non-zero and says exactly what is wrong (for example `Ingress
  "bakeoff-conductor-hub" sends it to Service "bakeoff-conductor-hub", which
  does not exist in namespace "shop" (the namespace has conductor-hub)`);
  `-o json` reports `state: unroutable` with `url_problem` and leaves `url`
  out. When the route cannot be read, ship keeps the URL and says it is
  unverified. A backend with no ready endpoints is re-read for up to 30
  seconds (every 2 s, within `--timeout`) before ship reports it, because
  Kubernetes updates EndpointSlices a moment after a pod turns Ready and a
  healthy deploy would otherwise fail; a missing Service or port still fails
  at once.
- **`ankra application ship` explains a pipeline run that was skipped
  instead of pointing at its logs.** On a freshly registered Ankra Pipelines
  application the branch's push run concludes skipped ("No trigger this
  pipeline declares matches this event") while the setup pull request that
  adds `.ankra/pipeline.yaml` is still open, and ship failed with "run #28
  concluded skipped" plus a `pipeline logs` and `pipeline rerun` hint: a run
  that planned nothing has no logs, and a re-run plans the same nothing. Ship
  now says the run was skipped and will never publish an image, and what to
  do: merge the setup pull request (its URL is in the message) and run ship
  again, reopen it if it was closed, or re-run with `--ankra-build`. With the
  setup merged it names the trigger the branch needs
  (`on: push: branches: [<branch>]`) and how to read the pipeline.
- **`ankra pipeline get` says when a run was stopped by nobody, and when a
  step never started.** The platform now records `cancel_reason`
  `step_cancelled` for a run no one cancelled (a step was stopped where it
  ran, for example when the cluster's agent shut down) and `error_class`
  `never_scheduled` for a step whose time ran out before any node had room for
  it. The Cancelled line printed the bare token under a "cancelled" status,
  which read as somebody having cancelled the run; it now reads "nobody, a
  step was stopped where it ran (step_cancelled)". The Class line keeps
  `never_scheduled` and says the step never started, since the run's status
  reads timed_out. The help lists every cancel reason, adding
  `queued_replaced`, `merge_train` and `step_cancelled`, and says what to do
  about a step no node had room for.

- **`ankra cluster operations cancel`, `cancel-step` and `retry` say which
  permission is missing when the platform refuses them.** Since the platform
  checks `executions.operate` at the execution's cluster, a token or role
  without it was shown `execution endpoint returned status 403:` followed by
  the raw JSON body. The refusal now reads like every other permission error
  (`permission denied: this action requires the "executions.operate"
  permission...`) and exits 7, so scripts can tell it from a failed request.

- **`ankra application ship` no longer deploys a branch you did not ask
  for.** It reused any application already registered for the repository, so
  `ship . --branch main` on a repository whose application tracked
  `scenario-01` built and deployed `scenario-01` into the requested namespace
  with only a note. An existing application is now reused only when it tracks
  the requested branch (`--branch`, else the checkout's). Otherwise ship stops
  and names the applications and their branches: pass `--name <app> --branch
  <its branch>` to ship one of them, or `--name <new-name>` to register a
  separate application for the branch.
- **`ankra cluster apply` now applies a stack's `applications:`.** Until now
  the block was read by nothing and dropped without a word: `--dry-run`
  accepted the file, the platform stored the stack with no applications, and
  a file that moved a manifest into an application removed the manifest and
  never created the application, taking the workload down with it. Each
  application takes `name`, `platform_application_id`,
  `platform_application_version`, `namespace`, `parameters`, `parents`,
  `encrypted_paths` and its manifest from `manifest`, `from_file` or
  `manifest_base64` (or none, to let the platform render the Ankra
  application's own manifests). Parents may name applications, and an
  application may depend on manifests and add-ons, checked for undeclared
  parents and cycles like every other member.

## v0.33.1 — 2026-10-14

### Fixed

- **`ankra cluster encrypt manifest --set` can rotate a value that is
  already sealed.** Setting a new value on a sealed key (for example a
  registry robot's `.dockerconfigjson`) failed with `encryption failed:
  Failed to encrypt content`, so the only way to rotate a secret was to
  decrypt it into Git first or create a new manifest. The CLI now unseals
  the manifest in memory, applies the `--set` edits, and seals the result
  again, keeping every key the previous seal covered sealed. The plaintext
  never reaches Git.

## v0.33.0 — 2026-10-11

### Added

- **`ankra pipeline repositories connect --workspaces-only` connects a
  repository for Ankra Workspaces alone.** `ankra exec` and `ankra workspace`
  work on it as usual, but its committed `.ankra/pipeline.yaml` is not read,
  no push, pull request, tag, schedule or manual dispatch starts a run, and
  no commit status or check run is posted. Use it for a repository whose
  pipeline already runs somewhere else, so its pull requests do not get a
  second, possibly red, check. `ankra pipeline repositories set-mode <id>
  workspaces-only|pipelines` switches a repository that is already
  connected, and `list` and `get` show each repository's mode. A platform
  too old to know the mode would connect an ordinary pipeline repository
  instead, so the CLI disconnects it again at once and says so.

### Changed

- **`ankra exec` says why a run ended without an exit code when the platform
  knows.** A command that ran the workspace out of memory now reads "ran out
  of memory", with the workspace's limit and the profile field to raise
  (`resources.memory`), even when the output stream was lost and the end was
  read from the run's record, instead of a bare "ended without a recorded
  exit code".

## v0.32.0 — 2026-10-11

### Added

- **`ankra security clusters` shows who can reach each cluster's Kubernetes
  API, and `ankra security access --cluster <cluster>` says what to fix.** The
  clusters table gains an Access column, for example `3 grants, 1 standing
  elevated, 2 over policy, impersonate unknown (1 of 3 verified)`: live kube
  gateway grants, standing grants above `view`, grants the organisation's
  access policy would refuse today, and grants whose identity the cluster
  verified can impersonate. A count the platform could not establish or left
  out reads `unknown`, never 0, `no grants` appears only when every count is
  a known 0, and a platform that predates the access posture reads
  `not reported`. The new `security access` view lists every failed check
  most severe first, each with its grant id, grantee (email when you hold
  `kube_access.manage`, the Ankra user id otherwise), role and scope, the
  detail and the revoke or grant command that fixes it, then every check that
  could not be evaluated, so a short list is never read as a clean one. If
  the platform leaves the summary, the findings or the unknowns out of its
  answer, that part reads `not reported` and the command exits 1, since an
  incomplete answer is never a pass. `-o json` prints the API document as
  sent, nulls included.

## v0.31.0 — 2026-10-11

### Added

- **Restrict which addresses can SSH to a Hetzner, OVHcloud, UpCloud or
  DigitalOcean bastion.** `ankra cluster <provider> create
  --bastion-allowed-ips 203.0.113.7,198.51.100.0/24` creates the cluster with
  the bastion's SSH port open only to those IPv4 sources, and `ankra cluster
  <provider> bastion allowed-ips <cluster> <ip-or-cidr ...>` replaces the list
  on a running cluster (`--clear` removes it). The platform's own egress
  addresses and private network sources always stay allowed, so the platform
  can never be locked out; every other source is dropped on the bastion (and
  at the DigitalOcean bastion firewall). IPv6 entries and `0.0.0.0/0` are
  refused. Clusters that never set a list keep SSH reachable from anywhere,
  key-only and rate-limited, exactly as before. Needs a platform that serves
  `PUT /api/v1/clusters/<provider>/{cluster_id}/bastion/allowed-ips`; an older
  one answers 404 or 405, and ignores the create flag.

- **`ankra pipeline tests <run>` shows what a run's tests did.** It lists the
  test reports the run's stages declared under `test_results` and what became
  of each (read, unreadable, or never uploaded and why), the run's counts by
  outcome, and its failed, flaky and slowest tests with their first failure
  line. A run that declared no reports says so instead of reading as a green
  one. `ankra pipeline tests history <test key>` shows one test across the
  newest runs of a branch with its flaky and failure rates (`n/a`, never 0%,
  for a test that did not run there), and `ankra pipeline tests timings
  --stage <stage> [--group-by file|test]` prints the mean durations a sharding
  script balances by, saying so when nothing is recorded yet so you split
  evenly. `-o json` prints the server's fields in full, including each test's
  key for `history`.

### Changed

- **A cluster no longer needs a service placement policy before you set a
  managed service up on it.** The policy is optional now: `ankra services
  setup` on a cluster that declares none places the service in the platform's
  default location instead of stopping with "setup needs one", and `ankra
  services policy get` says the policy is optional. Declare one with `ankra
  services policy set` only when services must keep data within a boundary.
  Needs a platform with cluster#4371; an older one still refuses the setup.

- **`ankra pipeline train` answers inside every connected repository, not only
  one with an application.** With neither `--application` nor `--repository`,
  the train commands still use the application bound to the checkout's
  `origin` first; when there is none (a bare pipeline repository such as
  `ankraio/cluster`), they now look the repository itself up by the origin's
  owner/name and say which one they chose. A repository that is not connected
  answers not-found (exit 3), which means it has no train; a listing that
  could not be read is reported as that error, never as "not connected".
  Works against platforms that do not filter the listing by owner/name yet.
  `pipeline repositories list -o json` carries `merge_train_enabled` and
  `merge_train_max_cars` where the platform sends them.

- **`ankra exec` and `ankra workspace up --wait` say what a provisioning
  workspace is waiting on.** Instead of only "first use takes a minute or
  two", they now print the platform's progress message whenever it changes:
  that no node has room for the pod yet (and whether the cluster autoscaler is
  adding one), that a service container is restarting, or that the image is
  being pulled. `ankra workspace status` shows the same line as `Waiting on:`.
  A workspace whose pod cannot come up (a container that keeps crashing, an
  image that cannot be pulled, a pod no node can be added for) now fails
  within minutes with the container and the reason, and `ankra exec` prints
  that reason, rather than waiting out the platform's provisioning deadline.

## v0.30.0 — 2026-10-10

### Added

- **`ankra dev install` makes `go test`, `golangci-lint` and `pnpm typecheck`
  run in your Ankra Workspace without anyone typing `ankra exec`.** It puts
  small shims named `go`, `gofmt`, `golangci-lint`, `pnpm`, `npm` and `npx` in
  `~/.ankra/dev/shims` and links them into `~/.local/bin` (or `--link-dir`), so
  coding agents, git hooks and your own shell send the heavy, read-only
  invocations (`go test|vet|build`, `golangci-lint run`, `pnpm test`, `lint`,
  `typecheck`, `vitest run`, `tsc --noEmit`) to the workspace with the same
  output and exit code. Writers such as `go generate`, `go mod tidy`, `gofmt
  -w` and `golangci-lint run --fix` run there too and their changes are
  applied to your worktree; Playwright runs bring `test-results` and the
  reports back. Everything else, `go run`, dev servers, `pnpm install` and
  anything interactive, runs on this machine as before, and so does any
  command in a checkout without a workspace or while the platform is out of
  reach, so a shim never stands between you and your tools. Go tools use the
  repository's `go` workspace profile, Node tools its `node` profile and
  Playwright its `e2e` profile when the repository defines them, and share
  its default workspace otherwise, so no repository gets a pod per tool it
  never asked for. Re-running is safe; a real binary or someone else's link
  is never replaced, no shell profile is edited (the PATH line to add is
  printed), and `--uninstall` removes only what the install created. `ankra
  dev status` shows which tools resolve to a shim first on PATH, `ankra dev
  mode auto|remote|local` sets the default (`ANKRA_EXEC=local` turns routing
  off for one command), and `ANKRA_EXEC_EXPLAIN=1 go test ./...` prints where
  a command would run. It replaces the shims of the claude-tools remote-exec
  scripts, reads their `~/.config/ankra-exec/mode`, and takes over their
  `~/.local/bin` links with `--replace-legacy`.

## v0.29.0 — 2026-10-10

### Added

- **`ankra exec` runs a heavy command for your checkout in its Ankra Workspace
  and streams the output back.** `ankra exec -- go test ./...` (or `pnpm
  typecheck`, `golangci-lint run`, a Playwright suite) snapshots the worktree
  as it is, tracked and untracked-but-not-ignored files alike, without touching
  your branch or index, uploads only the history the workspace does not have
  yet, runs the same command in the same directory there and exits with its
  exit code. Output arrives live and resumes where it left off when the
  connection drops; Ctrl-C stops the remote command. `--apply` brings back the
  changes a writer such as `gofmt -w` made as a patch applied to your worktree,
  `--fetch test-results` copies result directories back whatever the exit code,
  `--kind` picks the repository's workspace profile, and `--check` answers
  cheaply whether this checkout can use a workspace at all. When the command
  could not run remotely it exits 196 and creates `$ANKRA_EXEC_NOTRUN_FILE`,
  so the remote-dev routing shims fall back to running it locally exactly as
  they do today. Needs the `workspaces.use` permission and a repository
  connected to Ankra Pipelines.
- **`ankra workspace up|status|down` manages that workspace.** `up` brings
  your workspace for the checkout's repository up (`--wait` until its
  preflight passes), `status` shows it, and `down` tears it down after asking.
  The repository is read off the origin remote, which may now be a GitHub,
  GitLab (including nested groups) or Bitbucket repository.
- **`ankra application remove <application> --cluster <cluster>` takes an
  application off one cluster and leaves it running everywhere else.** Until
  now the only way to take an application off a cluster was `ankra application
  delete`, which removes the application and every deployment it has. The new
  command uninstalls its workloads in one cluster and namespace - and with them
  any data in that deployment's database and volumes - while the application,
  its settings, secrets, images, release history and its other deployments
  stay, so you can deploy it there again. `--cluster` takes a name or an id;
  `--namespace` is needed only when the application runs in more than one
  namespace on that cluster, and the command says which ones. It asks first
  (`--yes` skips the prompt; declining exits 4), says where the application
  runs when it is not on that cluster (exit 3), and refuses a deployment that
  is already being removed. The removal runs in the background: `ankra
  application installations` shows it as `removing` until it is gone, or
  `failed` with the reason. An application deployed with the deploy wizard
  has no installation, so `--stack <name>` names the stack it runs as instead;
  the other stacks that deploy created stay, and the command lists them.

### Fixed

- **kubectl through the Ankra gateway no longer trips the token rate limit.**
  `ankra cluster kube-token`, which kubectl runs as its credential plugin on
  every command, minted a new gateway token each time, so a script or a few
  coding agents running kubectl in a loop got "Too many kube token requests"
  and failed. The token is now cached on disk, readable only by you, and
  reused while it has more than two minutes left and was minted less than
  five minutes ago; a new login starts over. `ANKRA_KUBE_TOKEN_CACHE=off`
  mints a fresh token every time.

## v0.28.0 — 2026-10-09

### Added

- **`ankra cluster access elevate` is break-glass you give yourself.** It grants
  the identity the CLI runs as, you or a service account's token, time-boxed
  access to a cluster within the organisation access policy: `--expires` (at
  most the policy's limit, or 4 hours) and `--reason` are required, and the
  role never goes above the policy's ceiling. It needs only the
  `kube_access.elevate` permission, so automation can hold it without being
  able to grant anyone else, keep standing access, or change the policy. Run
  it again to extend; end it early with `ankra cluster access revoke <id>`.
  Every elevation is audited and reaches the organisation's notification
  routes.
- **`ankra cluster access grant` takes `--expires` and `--reason`.** `--expires`
  accepts a duration (`30m`, `4h`, `7d`) or an RFC 3339 time; a grant that
  already exists is re-timed in place. `ankra cluster access list` shows each
  grant's expiry (or `standing`) and reason.
- **`ankra org access-policy get` shows the limits every kubectl access grant
  is held to**: what a cluster's creator gets, the ceiling, how long access
  above view may last, and from which role a grant needs a reason. A grant
  the policy refuses now says which limit refused it and what to pass instead
  of printing the raw response. Changing the policy needs an owner or admin
  signed in (Organisation settings, Roles, Kubernetes access policy).

- **`ankra pipeline get` says what each step used against what it asked
  for.** A "Resources used" section adds a line such as "e2e: memory peak
  8.0 GiB of 14.0 GiB requested (57%); CPU 0.80 cores on average of 2.00
  requested", so a padded stage shows on the run itself. A memory peak at the
  request is called what it is - page cache fills spare room - rather than a
  stage that needed all of it. `-o json` carries `cpu_request_millicores`,
  `cpu_limit_millicores`, `memory_request_bytes`, `memory_limit_bytes`,
  `memory_peak_bytes`, `memory_limit_hits`, `memory_oom_kills`,
  `cpu_usage_usec`, `cpu_throttled_usec` and `usage_elapsed_usec` on each step
  when the platform sends them; older platforms print nothing new, and the CPU
  average needs an agent that reports the step's run time.
- **`ankra cluster agent ci set --image-prepull on|off` keeps the platform's
  own step images pulled on a CI cluster's nodes.** The checkout's git client,
  the trivy, checkov and semgrep scanners and the rootless builder are pulled
  on every node pipeline steps can land on as soon as it joins, so a step on a
  node the autoscaler just added does not wait for them (semgrep took 21-23 s
  and checkov up to 28 s cold on Ankra's own CI cluster). The images follow the
  platform's pinned digests with every step dispatched; `off`, the default,
  removes the pre-pull. `ankra cluster agent ci get` shows the mode and whether
  the cluster's agent supports it. It needs a platform and an agent that carry
  the setting; on an older platform the command says the mode was not stored.

- **`ankra org ci-settings get` says what is stopping a CI cluster from running
  your waiting steps.** Under the capacity numbers, a `Blocked:` block lists
  each cluster's scale-up blockers with the platform's code and the one thing
  to do, for example a node Hetzner refused because the project's shared vCPU
  limit is reached, a node group at its maximum, or an image the registry
  refused, and how many waiting steps each holds. A cluster with waiting steps
  whose events could not be read says so rather than printing nothing.
  `-o json` and `-o yaml` carry `waiting_steps`, `scale_up_blockers`,
  `scale_up_blockers_state` and `scale_up_blockers_unavailable` per pool
  member; a platform that predates them prints and outputs exactly as before.
- **`ankra org ci-settings pool list|add|remove` spreads an organisation's
  pipeline runs over more than one cluster.** The organisation's pipeline
  cluster stays the primary member; `pool add <cluster> [--weight N]` lists
  another (a cluster of the organisation whose agent runs pipeline steps), and
  each run is then pinned, at its first step, to the least-loaded member,
  preferring the one where the repository ran last so its caches are warm. A
  run never moves between clusters, so `pool remove` stops new runs going to a
  member while the ones already there finish. Weights run from 1 to 1000
  (default 100): a member weighted 200 takes runs until it carries twice the
  load of one weighted 100. `-o json` and `-o yaml` are supported, `remove`
  asks first (`--yes` skips it), and a platform without CI pools says so and
  exits 3. An organisation that lists no members runs exactly as before.
- **`ankra pipeline repositories set-cluster <repository-id> --cluster <name>`
  moves a repository's runs to another cluster without disconnecting it.**
  Disconnecting was the only way before, and a repository with a live run
  refuses to disconnect. `--cluster ""` clears the override so the repository
  follows the organisation's CI settings again. Runs already queued or running
  keep the cluster they started on.
- **`ankra pipeline get` says how long each step's pod sat Pending in the
  cluster, and where the time went.** The Queueing section adds a line such
  as "test: Pending 5m9s in the cluster before it ran (scheduling 4m30s,
  volumes 8s, image pull 19s)". A step that failed, timed out or was
  cancelled without its container ever being seen to start says so, with how
  long its pod sat Pending at least. That wait comes after the CI slot wait
  and was invisible before: the step read as running. `-o json` carries `pod_created_at`, `pod_scheduled_at`,
  `workspace_attached_at`, `image_pull_started_at`, `image_pulled_at` and
  `container_started_at` on each step when the platform sends them. They need
  a platform and a cluster agent that report them; older ones print nothing
  new.
- **`ankra cluster agent ci set --run-reservation off|shadow|on` sets whether
  each run first reserves the room its later steps need on its node**, so
  another run's pods cannot take it between two steps. `off` is every
  cluster's default; `shadow` sizes and records each run's reservation
  without holding anything, which is how to check the estimate first; `on`
  holds it, which can add a node or keep one up between a run's steps. It
  applies to the next step dispatched with no agent restart. `ankra cluster
  agent ci get` shows the mode and whether the cluster's agent advertises run
  reservation, and says so when the mode is `on` but the agent cannot hold
  anything yet. A value outside the three modes is refused before anything is
  sent (exit 2), and a platform that predates the setting makes the command
  fail (exit 1) rather than report a mode it never stored.
- **`ankra cluster agent ci set` with only placement or run reservation flags
  no longer says the agent is re-rendering its release.** Those settings ride
  the next step's payload and nothing is published to the agent, so the
  command now says they apply to the next step dispatched, with no restart.
- **`ankra cluster list`, `cluster info`, `cluster stacks list`, `cluster
  manifests list` and `cluster addons list` now carry a `portal_url`.** With
  `-o json` or `-o yaml` every cluster, stack, manifest and add-on has the
  address of its page in the Ankra portal, and the single-resource views print
  it on a `Portal:` line, so a script or an assistant can hand a teammate a
  link instead of guessing one from the API paths. A manifest or add-on inside
  a stack links straight to that member in the stack editor; `cluster addons
  list` links the add-on's own page. A manifest that belongs to no stack has no
  page and gets no `portal_url`. The link carries the owning organisation, so a
  member whose active organisation is a different one is offered the switch.

### Changed

- **The installed skills teach time-boxed cluster access.** `ankra-security`
  and the `/ankra-harden` review now treat a standing `admin` or
  `cluster-admin` grant as a finding, steer access above `view` to
  `--expires` and `--reason` or to break-glass `ankra cluster access
  elevate`, and check the organisation access policy with `ankra org
  access-policy get`. `ankra-cli`, `ankra-getting-started` and
  `ankra-platform-principles` list the new commands and the creator default.
  Run `ankra skills install` again to refresh an existing install.

- **The rules and skills `ankra skills install` writes no longer call read-only
  `kubectl` fine.** They tell an agent to use the `ankra` CLI for every
  interaction with a cluster, reads included (`ankra cluster get`, `describe`,
  `events`, `logs`, `top`, `metrics query`, and `ankra cluster exec` for one
  command in a container), and to report a missing command instead of falling
  back to `kubectl`. Run `ankra skills install` again to refresh an existing
  install.

- **`ankra security dispositions` shows what each policy is pinned to, and
  `--scope` documents `workload` and `image`.** A disposition can be pinned
  to one workload on one cluster (`--scope workload`) or to one image digest
  wherever it runs (`--scope image`), for a finding whose image no add-on
  owns: operator-managed pods, plain manifests, control-plane pods. The list
  (its Add-on column is now Pinned to), the preview and the recorded,
  updated and revoked lines print `add-on <slug>`, `workload
  <namespace>/<kind> <name> on cluster <id>` or `image <digest>`, where a
  workload or image policy used to print an empty add-on. `-o json` and
  `-o yaml` are unchanged.

### Fixed

- **`--cluster <name>` no longer reports a cluster as missing when the lookup
  itself failed.** `ankra cluster exec`, `get`, `logs`, `describe`, `info` and
  every other `cluster` command that takes `--cluster` used to answer any
  failed lookup (a dropped connection, an expired login, a server error) with
  `cluster "<name>" not found`, which sent people checking `--org` and flag
  order for a cluster that was there. A failed lookup now prints the actual
  failure; a cluster that really is absent exits 3 and names the organisation
  that was searched, with a pointer to `--org`. `--org` and `--cluster` work
  the same before the command path (`ankra --org X --cluster Y cluster exec
  ...`) as after it.

## v0.27.0 — 2026-10-08

### Added

- **`ankra registry storage buy --blocks <n>` buys more registry storage
  yourself, billed monthly.** Storage comes in blocks (50 GiB for EUR 5 a
  month each) on top of the storage your organisation includes. Each block
  raises the limit of every registry project and is billed for the days it
  is held. `--blocks` is the number to hold, and 0 stops paying for extra
  storage. The command shows the limit and the monthly price before and
  after, and asks first (`--yes` skips the prompt; declining exits 4). If
  someone else changes the add-on at the same moment, it asks again only
  when the limit or price it showed has changed. Refusals from billing or
  from the platform (for example, keeping fewer blocks than the registry
  already holds) are printed as the platform words them. For more than the
  self-serve maximum, `ankra registry storage request` still asks Ankra.
  `ankra registry storage` now shows the add-on ("Add-on: 2 x 50 GiB, EUR
  10.00/month") and the limit as "150 GiB (50 GiB included, 100 GiB
  bought)". Both commands take `-o json`. A platform without paid storage
  shows no add-on and says so on `buy`.
- **`ankra cluster agent ci set --node-group <name>` runs every pipeline pod of
  the cluster on that node group, tainted or not.** Step pods, their cache and
  artifact helpers, and image builds all select the group's nodes and tolerate
  every taint it carries, so CI can live on a dedicated pool without editing
  any pipeline's `runs_on` and without a Kyverno mutation. `--node-selector
  key=value` and `--toleration key[=value]:Effect` (both repeatable) add to it,
  or stand alone on a cluster without Ankra node groups; `--placement
  preferred` lets pods run elsewhere when the group has no room, and
  `--clear-placement` removes it. The change applies to the next step
  dispatched with no agent restart, and `--workers` is no longer required when
  only the placement or the storage class changes. `ankra cluster agent ci get`
  prints the placement and how many Ready nodes it admits.
- **`ankra cluster node-group add --labels k=v,... --taints k=v:Effect,...`
  creates a node group labelled and tainted from its first node.** A dedicated
  CI pool no longer has to be added open and tainted afterwards, which left a
  window where ordinary workloads could land on it.
- **`ankra org usage` shows what the organisation used of Ankra**, per meter
  and period: worker vCPU-hours, playground time, managed service time and
  storage, hosted logs and metrics accepted, and AI requests and tokens. The
  window defaults to this month so far; `--period last-month`, or `--from`
  and `--to` for any stretch of up to 93 days, pick another, and
  `--granularity day` splits it by day. `--group-by cluster|application|instance`
  splits each meter by what used it. Grouped by application, a service that
  serves several applications is counted under each of them (marked shared),
  so those lines do not add up to the organisation's total, and the output
  says so. A period nobody measured reads `not measured`, never 0, and is
  `null` in `-o json`; a partly measured one reads as a lower bound (`>=`).
  The price column reads `included (pilot)` where Ankra publishes no rate and
  charges nothing, the EUR amount where a published rate applies, or why no
  rate applies. `-o table` (the default), `json` or `yaml`. Needs the
  `billing.read` permission and a platform that serves the usage read; on
  one that does not, the command says so and exits 1.
- **`ankra services list --application <name-or-id>` lists the managed
  services an application uses**: those whose reviewed plan names one of the
  application's namespaces as a consumer. A Used by column says which of its
  environments each service serves, or the namespace where the application
  is not deployed yet. When none serve it, the output says so and how to add
  one. `--cluster` is now also filtered by the platform, and the Cluster
  column takes the cluster's name from the service itself.

## v0.26.0 — 2026-10-08

### Added

- **`ankra registry storage retention` shows how many of the registry's
  retention rule slots are used**, for example "Rule slots: 7 of 15 used".
  The registry runs at most 15 retention rules per project, and rules with
  the same keep values share a slot. Near the limit the output suggests
  reusing existing keep values. Past it, the output says plainly that the
  newest retention is not being applied until rules are reduced. `-o json`
  carries `rule_slots`. A platform that does not report them shows no line,
  and a save that would need more slots is refused with the platform's own
  message, as before.
- **`ankra cluster managed create --provider ankracloud_k8s --control-plane
  development|production` chooses the control plane tier of an Ankra Cloud
  managed cluster.** `development` runs one control plane replica and carries
  no control plane fee, so you pay for the nodes only; an upgrade or the
  failure of the machine it runs on interrupts the Kubernetes API, so it is
  not for production. `production` runs three replicas and is what you get
  when the flag is left out. The tier is chosen at create and stays for the
  life of the cluster. The flag is refused with `--dev-cluster`, which is one
  server with no managed control plane, and with every other provider. It
  needs a platform that offers control plane tiers; one that does not yet
  refuses the create with a message saying so.

## v0.25.1 — 2026-10-08

### Changed

- **`ankra registry storage retention set`, `rule add` and `rule remove` no
  longer overwrite a change someone else made at the same time.** Each one
  reads the retention, applies its own change, and writes it back carrying
  the version it read. If the retention changed in between, the platform
  refuses the write, and the command reads it again and applies the same
  change to what is stored now, once. A rule added in the portal while you
  remove another from the CLI is no longer lost. If it changes yet again, the
  command stops with the platform's message and exit code 1, with nothing
  written. `-o json` output of the retention now includes its `version`.
  Against a platform that does not report a version yet, writes go through
  as before.

## v0.25.0 — 2026-10-07

### Added

- **`ankra registry robots create <name> --registry <entry> --admin-credential
  <credential> --project <project>` creates a robot account on a Harbor your
  organisation runs itself, not only on the Ankra registry.** Name the OCI
  registry entry the Harbor is connected as (`ankra helm registries list`),
  a registry credential of yours that may manage robot accounts there, and the
  one project of that registry the robot is bound to; it reaches that project
  and no other. Ankra acts on the registry only with your credential, never
  its own. `ankra registry projects list --registry <entry> --admin-credential
  <credential>` lists the projects that registry actually holds, so the
  project is picked from what is there. `rotate`, `get` and `delete` work the
  same afterwards, and `get` names the registry and the credential the robot
  is managed with. A platform that does not create robots on a connected
  registry yet would mint the robot on the Ankra registry instead, so an
  answer that does not name the asked registry is deleted again before its
  secret is shown.
- **`ankra application registry set --project-public` creates the declared
  project public when the registry does not have it yet.** With
  `--admin-credential`, the platform now checks that the declared project
  exists before accepting the declaration: a missing project is created with
  that credential, private unless this flag is given, and a credential that
  may not create it refuses the declaration naming the project and host
  instead of letting every later build fail at the push. The command says on
  stderr when the project was created, and when it was not checked because
  no `--admin-credential` was named.

## v0.24.0 — 2026-10-07

### Added

- **`ankra registry storage` shows how full the organisation's registry is,
  and what to do about it before builds stop publishing.** Every registry
  project has a storage limit (50 GiB by default), and a full one refuses
  every image push. The command shows the usage against the limit with a
  percentage and a bar, per project, and says plainly when the usage is
  unknown or only partly read rather than showing zero; from 80% it points at
  the ways out. `registry storage repositories` lists what takes the space,
  largest first, marking the CI build images that usually dominate.
  `registry storage retention` shows the image retention policy in plain
  words; `retention set --keep-days <n> --keep-latest <n>` (or `--reset`)
  changes it, `retention rule add|remove|list` gives matching repositories
  their own policy (for example a shorter one for `ankra-ci/**`; one rule per
  pattern, no braces), and
  `retention run` cleans up now instead of at the daily run. A change that
  keeps fewer images asks first (`--yes` skips it). `registry storage request
  --size <GiB> --reason "..."` asks Ankra for a bigger limit; `ankra org
  limits request --kind registry-storage --gb <n>` does the same, and `org
  limits list` (now with `-o json`) shows the request in GiB. Every command
  takes `-o json`.
- **`ankra cluster custom-dns-zones add --cloudflare-credential <name>` (and
  the same flag on `ankra org custom-dns-zones add`) serves a Cloudflare zone
  from your clusters.** It binds the zone to an organisation Cloudflare
  credential (`ankra org cloudflare connect`), so the hosts of your Ingresses
  in that zone are published by Ankra through Cloudflare's own provider. The
  platform checks with Cloudflare that the token reaches the zone with DNS
  edit before storing anything, and refuses a credential that is not a
  Cloudflare one. The zone's controller never changes or deletes a record
  someone else made, so hand-made records in the zone are left alone; the add
  output says so, and `custom-dns-zones list` now shows each zone's provider
  and policy. `--credential` keeps working for every kind of credential.
- **`ankra org cloudflare credentials` shows a credential that lost its token
  as `needs-reconnect`**, with the `ankra org cloudflare connect <name>`
  command that repairs it, instead of listing it as healthy.
- **`ankra cluster gitops conflicts list|resolve` ends a GitOps merge-conflict
  pause from the CLI.** When a resource changes both in a cluster's GitOps
  repository and on the platform, GitOps sync applies nothing from Git, not
  even commits pushed since, until someone decides which side wins.
  `ankra cluster gitops status` showed the pause, but only the portal could
  end it. `list` shows each open conflict's resource key, how Git and the
  cluster each changed it, and any decision already waiting for the next
  sync. `resolve <resource-key>` (or `--all`) records the decision, and the
  side is never assumed: `--keep git` keeps the repository's version and
  overwrites the platform's, while `--keep cluster` keeps the platform's
  version and pushes it back over the change in Git. Before it asks,
  `resolve` lists what it is about to resolve and says what the chosen side
  discards. It needs `--yes` when there is no terminal to ask on, and the
  sync it triggers applies the decision. A missing `clusters.write` exits 7,
  a key that is no longer open exits 3, and `-o json` returns the platform's
  answer. `ankra cluster gitops status` now names these commands in its
  pause warning. It needs a platform that serves the conflict routes to API
  tokens; an older platform is reported as such and points to the portal.

- **`ankra cluster logs-ship status|enable|disable` turns shipping a cluster's
  logs to Ankra on and off.** Ankra's hosted log store is opt-in per cluster
  and off by default: no log content leaves a cluster until someone with
  `clusters.write` turns it on. `enable` says what that means before it asks
  (the log lines of every running container are sent to Ankra's hosted log
  store, kept for 7 days and readable by the organisation's members) and
  needs `--yes` when there is no terminal to ask on; `disable` stops it
  without asking. `status` shows the switch, whether hosted logging is
  available on the platform yet, whether the cluster's agent is new enough
  to follow it (with the upgrade command when it is not) and when it last
  changed. On a platform where Ankra has not turned hosted logging on yet,
  the switch is stored and nothing ships until it does. A missing
  `clusters.write` exits 7 and a cluster outside the organisation exits 3;
  `-o json` returns the platform's answer.

### Changed

- **`ankra cluster stacks data list` shows data in the stack's namespaces
  that the stack does not own.** The platform now lists as a stack's assets
  only what one of its members owns, so another stack's database in a shared
  namespace (or an orphan claim) is no longer counted as this stack's and is
  never captured or restored with it. The CLI used to print only the owned
  assets, so that data silently disappeared from the list; it now appears
  under a separate "Not owned by this stack (unattributed)" section with its
  kind, namespace, name, size and Helm release. Each owned asset also says
  why it is the stack's: the member that owns it, or a namespace only this
  stack uses. `-o json` and `-o yaml` carry `attribution` per asset and the
  `unattributed_assets` list.

## v0.23.0 — 2026-10-04

### Changed

- **`ankra cluster apply` says how to find out what happened to a submitted
  apply.** Without `--wait` the platform used to accept the definition and
  record nothing, so a definition it then refused (a validation error, a
  name already taken, a repoint without its acknowledgement) read exactly
  like one it applied. It now records each background apply on an operation,
  and the CLI prints `Follow it with: ankra cluster operations list <id>`;
  the operation fails with the platform's reason when the apply is refused.
  `-o json` and `-o yaml` carry it as `operation_id`, and a fleet rollout
  names it for each submitted target. A platform that sends no operation id
  keeps the old `--wait` guidance.
- **`ankra cluster operations list <id>` no longer needs a selected
  cluster.** One operation is read by its id alone, so an organisation-level
  operation, or a background apply that refused to create its cluster, can be
  read without `--cluster` or `ankra cluster select`.
- **`ankra services setup` shows whether the cluster has room for the
  service.** The review summary has a Capacity line with the platform's
  verdict and its reason: fits; unknown, when the estimate could not be
  completed and the install may still hit the cluster's quota; or
  unchecked, when the platform sets no quota for the cluster. A short
  verdict already refused the setup with the shortfall. `-o json` and
  `-o yaml` carry the verdict under `capacity`. A platform that sends none
  shows no line.
- **The `ankra-cicd` skill knows which component a build belongs to.** It
  documents `build.component`, which attributes a `kind: build` stage to an
  application component when its name does not, and where each build
  publishes: a component's image to `<application>/<component>`, its release
  bundle to `<application>/<component>-bundle`, and a bundle of no component
  under its stage name. A troubleshooting row covers a build refused because
  it belongs to no component.

## v0.22.0 — 2026-10-03

### Added

- **`ankra services`: set up, inspect and retire managed services from the
  CLI.** PostgreSQL, Valkey, OpenSearch, VictoriaMetrics, VictoriaLogs and
  the rest of the service catalogue could only be set up in the portal or
  with raw REST calls. `ankra services packages list|get` browses the
  catalogue, `policy get|set` declares where a cluster is, and `consumers
  bind|list|get` names the application namespace a service is for.
  `ankra services setup <name> --package postgresql --consumer <id>`
  prepares the platform's review, shows the plan, and confirms it by its
  digest only after a yes at the prompt or `--yes`; `--review-only` stops
  after the review and prints the command that confirms it. `list` and `get`
  show each service's deployment state, health, readiness (for PostgreSQL,
  the canary that logs in with the generated credentials) and connection:
  the endpoints and the Secret holding the credentials, by name and keys
  only, never a credential value. `delete <name> --acknowledge-data-loss`
  prepares the retirement review, shows everything it removes - the stack,
  the namespace and any objects in it the service did not create, every
  volume claim with the reclaim policy that decides its data - and what it
  keeps, and confirms it the same way. A retirement review whose answer was
  lost is resumed instead of prepared again, and `--wait` follows the
  retirement until it settles, naming any volume that still holds data.
  `reviews` and `retirements` list, read and confirm your own open reviews.
  Every command honours `--org` and `-o json|yaml`.
- **`ankra org ci-settings get` shows how full your pipeline cluster is.**
  A new Capacity block says how many of the cluster's CI slots are in use,
  whether its agent takes a new worker count without restarting, and how
  many of your organisation's runs and steps are in flight, queued, pending
  and waiting for a free slot. When every slot is taken it prints the
  `ankra cluster agent ci set --workers N` command that adds more. `-o json`
  carries the same record under a `capacity` key, with every settings field
  still at the top level. Platforms that do not report capacity leave the
  block and the key out, with no error.
- **`ankra pipeline get` says how long each step waited for a CI slot.** A
  Queueing section lists the wait between Ankra handing a step to the agent
  and the agent starting it, steps still waiting for a slot, and steps
  returned to the queue because the node their run's workspace is pinned to
  was full. `-o json` carries `dispatched_at` and `deferred_count` on each
  step when the platform sends them.
- **`ankra registry projects` and `robots create --project`: a robot account
  that reaches only part of what you publish.** Everything an organisation
  pushes lands in one registry project, and a robot is bound to a project,
  so every robot could reach all of it. `ankra registry projects create
  <name>` makes an extra project (up to five, private, same scan and
  retention policy as your own), `projects list` shows each project with
  the path to push to, how many repositories it holds and how many of your
  robots are bound to it, and `robots create <name> --project <project>`
  binds the new robot to that one project. `projects delete` asks first and
  never deletes anything else on the way: a project that still holds
  repositories, or has robots bound to it, is refused. A project the
  organisation does not have is refused before any robot exists, and a
  platform that predates registry projects is named as such instead of
  answering a bare 404. A token that may create robots but not read the
  project listing is not refused for it: the create goes ahead, and a robot
  that comes back bound to any other project is deleted again before its
  secret is shown.
- **`ankra cluster helm get --reveal` reads a release's credential values.**
  The platform now shows passwords, tokens and keys in a Helm release's
  values, the Secrets it renders and its notes as `[REDACTED:...]`
  placeholders, so `helm get -o values > file` followed by `cluster helm
  upgrade --values file` would hand the placeholders back, and the platform
  refuses that upgrade. `--reveal` asks for them in plaintext: it needs the
  `kubernetes.secrets_reveal` permission on the cluster, and every reveal is
  written to the audit log. Without `--reveal`, a release with withheld
  values prints a note on stderr and the document on stdout, so a redirect
  still captures only the document. A `--reveal` the platform refuses exits 7
  without printing the placeholders, and one it cannot answer exits 1.

### Changed

- **`ankra cluster agent ci set` no longer claims a restart that did not
  happen.** When the platform reports that a new worker count reached the
  agent live, the command says "Applied live, no agent restart" instead of
  that the agent is re-rendering its release; platforms that do not report
  it keep the previous sentence. `--workers` help now says a worker is a CI
  slot (one pipeline step the agent watches at once), not a node, that
  nodes come from the node group autoscaler, and that agents supporting
  live resize accept up to 128 workers, older agents 32.

## v0.21.2 — 2026-10-02

### Added

- **`ankra cluster hetzner create` says which server type each role got.**
  The platform now picks a server type the location has in stock for every
  role you leave without one, so the type is no longer a fixed default. The
  create prints what it picked, for example `Server types: bastion cx23,
  control plane cpx32, worker cx23`, and `-o json` carries it as
  `server_types`. Older platforms send nothing and the line is left out.
  `--kubernetes-version` help now says which tag shape each distribution
  takes: a plain tag such as `v1.36.4` for kubeadm, a k3s build such as
  `v1.35.7+k3s1` for k3s.

### Fixed

- **`ankra application ship` builds the first image of a new Ankra Pipelines
  application without a push.** When nothing had been pushed since the
  application was registered, ship dispatched a manual run, the generated
  pipeline skipped its publish step on it, and ship stopped and asked you to
  push a commit. Ship now asks the platform to run the tracked branch's push
  for its current head - the run a push would have started - so the image is
  published and deployed, and `ankra application add . && ankra application
  ship .` reaches a running URL on its own. Starting that run needs the
  `applications.deploy` permission. On a platform that cannot run a branch's
  push on request yet, ship still stops with the push-a-commit advice and
  names `--ankra-build` as the other way.
- **`ankra cluster addons list` no longer prints a plain `ok` over stale
  advisory data.** The platform says when the security advisory feed behind
  the listing has not been read in the last day, and the CLI dropped that.
  An addon judged clean from a stale feed now reads `ok (stale)`, the table
  ends with a line saying when the feed was last read and that `ok` only
  means no advisory was known then, and `cluster addons list <name>` adds an
  `Advisory data` line. `-o json|yaml` keeps its shape and prints the same
  note on stderr.
- **`ankra cluster addons list <name>` on a cluster with no addons exits 3.**
  It printed the human `No addons found for the active cluster.` to stdout
  and exited 0, even under `-o json`. It now says the addon was not found
  and exits 3 with nothing on stdout, as it does on a cluster whose addons
  do not include that name.
- **`ankra registry robots create` works with a token that may create robots
  but not read them.** With `--permission` or `--expires-in-days` the CLI
  checks that the platform offers them by reading the robot listing, which
  needs `credentials.read`, so a token holding only `credentials.write` was
  refused with exit 7 naming a permission the create itself does not need.
  Without `credentials.read` the check is now skipped and the create's
  answer is checked instead: a robot that comes back with permissions
  beyond those asked for, or no expiry or a later one, is deleted again and
  its secret is never shown. The
  help now says what a create needs, including that permissions past
  `repository:pull` and `repository:push` also need `credentials.reveal`.
- **`ankra targets register` no longer talks about an API token when it
  refuses a plain `http://` `--release-url`.** No token is sent to a release
  URL; the refusal now says the agent and its checksums would be downloaded
  over a connection that can be altered in transit, and how to proceed.

## v0.21.1 — 2026-10-01

### Added

- **`ankra org ai-review repos list|set|unset` turns the AI code review on or
  off for one repository without the portal.** `set my-org/my-repo --review`
  writes the repository's rule; `--mentions`, `--previews`, `--model`,
  `--review-drafts` and `--max-reviews-per-pr` set the rest. Only the
  switches you pass change: the others keep the repository's current rule,
  or the connection's settings when it has none, so turning the review on
  never switches @mention replies or previews off by accident. `unset`
  removes the rule so the repository follows the connection again (exit 3
  when it had none), and `list` shows each connection's settings and rules,
  with `--reachable` adding the repositories a GitHub App installation can
  see. The connection is found from the repository's owner or an existing
  rule; `--binding <provider>/<id>` picks it when that is ambiguous. `set`
  and `unset` need organisation admin.
- **`ankra cluster get secrets <name> -n <namespace> --reveal` reads one
  Secret's values.** Since the platform's Secret value policy, every Secret
  value comes back as a `sha256:` digest, so `cluster get secrets <name> -o
  yaml` stopped showing values without saying why. Without `--reveal` the
  CLI now says on stderr that the values are digests and how to read them.
  `--reveal` asks for the plaintext values of that one Secret: it needs `-n`,
  is refused on a listing (no name, `-A` or `-l`) with exit code 2, and needs
  the `kubernetes.secrets_reveal` permission on the cluster (the operator,
  admin and owner roles). Without the permission it prints nothing on stdout
  and exits 7 with a message naming the permission; when the platform cannot
  hand out live values (the cluster is unreachable) it exits 1; a missing
  Secret exits 3. Every reveal is recorded in the organisation's audit log.
  `cluster describe secret` now shows a digest as withheld instead of as a
  19-byte value.
- **`ankra cluster addons list` says when an addon needs a security
  update.** A new `Security` column names the worst published advisory
  covering the addon's version and the chart version that fixes it
  (`update: GHSA-8rvj-mm4h-c258 (high) -> v1.20.3`), `ok` for an addon the
  platform checked and found clean, `unknown` when it could not check it -
  which is not the same as clean - and `-` for a chart with no advisory
  source. `ankra cluster addons list <name>` lists each advisory with its
  summary, link and fixed release, and prints the `ankra cluster addons
  upgrade` command that applies the fix, naming the cluster so it upgrades
  the one you listed; Ankra never runs it for you. `-o json|yaml` carries
  the same fields (`security_advisories`, `security_advisory_status`,
  `security_upgrade_chart_version`). Requires a platform that reports addon
  advisories, which is rolling out: until it reaches yours the column shows
  `-`.
- **`ankra registry robots list` shows the robots Ankra manages, not only
  the ones you created.** The listing answered only robot accounts a member
  had made, so the logins doing most of the work on an organisation's
  registry project - the `ci` and `pull` robots and one push robot per
  application - were missing from the one command that should answer "which
  logins reach my images". They are listed now, after your own, with a
  `Kind` column (`user`, `organisation`, `application`), what each may do,
  the project it is bound to and when it expires; an application's robot on
  a registry you run yourself shows that registry's project. `--kind
  user|managed|organisation|application` narrows the listing, and
  `robots get ci` (or `pull`, or `app-<application id>`) reads one. Managed
  robots are read-only here: Ankra rotates them and hands the new secret to
  the builds and clusters that use it, so `robots rotate` and `robots
  delete` refuse them and say why. Requires a platform that lists managed
  robots; an older one keeps answering only your own.
- **Robot accounts with exactly the permissions they need, and an expiry.**
  A robot was push-and-pull or pull, which fits a build and a cluster and
  nothing else. `robots create <name> --permission
  repository:pull,artifact:list,artifact:delete` grants a cleanup job only
  what it needs (repeat `--permission` or separate with commas; `ankra
  registry robots permissions` lists what can be granted), and
  `--expires-in-days 30` makes the registry stop honouring the robot after
  that long. `--scope` and `--permission` are alternatives, refused together
  before any request. Whatever a robot holds, it stays bound to the
  organisation's own project and reaches nothing else on the registry.
  Rotating never extends a robot: an expired one is refused, since a new
  secret would not log in either. A platform that predates both would
  ignore them and mint a push-and-pull robot that never expires, so the
  CLI asks the platform first and refuses before any robot exists.

### Changed

- **`ankra registry robots get` prints `Registry` and `Project` on separate
  lines**, with `Kind`, `Access`, `Permissions` and `Expires` beside them,
  where it printed one `Registry: <host>/<project>` line and `Scope`.
  `-o json` gains fields (`kind`, `managed`, `projects`, `permissions`,
  `application`, `expires_at`) and loses none.

### Fixed

- **`ankra targets register` says what to do when there is no agent release
  to install.** It answered `download SHA256SUMS: unexpected status 404`
  when the release it looks for does not exist, which is what every host saw
  until the first `ankra-host-agent` release was published. It now says
  which release was missing and where it looked: with the default
  `--agent-version latest`, that no release is published at the release URL
  and to name an existing tag with `--agent-version` or point
  `--release-url` at a mirror; with a pinned tag, that the tag does not
  exist; and when the release lacks this host's architecture, that too.
  These exit 3 (not found). Nothing is installed in any of them, as before.
- **`ankra targets register` checks `--label` the way the agent does, before
  installing anything.** A label the host agent refuses (a key with a space,
  a key ending in `.` or `-`, a value over 63 characters, more than 32
  labels) passed the CLI, which then installed
  `/usr/local/bin/ankra-host-agent` before the agent's own register refused
  it. Those are now usage errors (exit 2) up front, and the agent receives
  exactly the `key=value` pairs the CLI validated.
- **Running `ankra targets register` again on a registered host moves the
  service onto the new binary.** It ran `systemctl enable --now`, which
  leaves an already running service on the old binary and the old identity.
  It now enables the unit and restarts it.
- **`ankra targets register` writes its files without following a planted
  symlink.** The binary and unit were first written to a fixed
  `<path>.ankra-new`, which a symlink placed there in advance would have
  redirected while running as root. Each install now creates a new file with
  a random name beside the destination and renames it into place.
- **`ankra targets register` refuses a plain `http://` `--release-url`**
  (or `$ANKRA_HOST_AGENT_RELEASE_URL`) unless it is a loopback address or
  `ANKRA_ALLOW_INSECURE_HTTP=1` is set, the same rule `--base-url` follows.
  The `SHA256SUMS` check proves nothing when the sums and the binary come
  over the same unauthenticated connection.
- **`ankra registry robots create` refuses an empty `--permission` and an
  expiry past 3650 days before asking the platform.** `--permission ""`
  (an unset shell variable, say) fell back to a push-and-pull robot that
  never expires, the opposite of a narrow grant; it is now a usage error.
  `--expires-in-days` above 3650 was refused by the platform with exit 1;
  the CLI now refuses it itself with exit 2, as it does a negative value.
- **`ankra targets list --environment <typo>` names the missing
  environment.** The platform answers an unknown environment with a 404, so
  the CLI printed `listing host targets: Environment not found` and the hint
  it meant to give never appeared. `targets list`, `targets get --environment`
  and `deployments list --environment` now say the environment does not exist
  and that `ankra targets join-token create --environment <env>` creates it
  (exit 3).
- **Listings cut at the platform's row cap say so.** `ankra targets list -o
  json` now carries `truncated` and `ankra deployments get -o json` carries
  `targets_truncated`, which the CLI dropped; the table output says on stderr
  when it shows only the first rows, and `targets get <name>` says the
  listing was cut when a name is not among the rows it got.

## v0.21.0 — 2026-10-01

### Added

- **Host deploy targets: `ankra targets` and `ankra deployments`.** A machine
  outside Kubernetes can now receive releases from a `kind: deploy` pipeline
  stage. An admin mints a single-use join token with `ankra targets
  join-token create --environment <env> [--ttl 1h]`; the token is printed
  once and, without `-o`, is the only thing on stdout, so it pipes straight
  into `ankra targets register --environment <env> --name <name>
  --token-stdin [--label k=v]` run as root on the host. Register downloads
  `ankra-host-agent` and its systemd unit for the host's architecture,
  refuses them unless their SHA-256 matches the release's `SHA256SUMS`,
  hands the join token to `ankra-host-agent register` on stdin, then installs
  and starts `ankra-host-agent.service`; `--no-install` prints those steps
  and changes nothing. `ankra targets list [--environment]`, `targets get
  <name|id>` and `targets revoke <name|id>` (asks first; `--yes` skips the
  question) manage the hosts, and `ankra deployments list [--environment]
  [--repository <id>]` and `deployments get <id>` show each release and how
  every host fared. All take `-o json`. Until your platform serves host
  deploy targets the commands say so and exit 1.

- **Ankra Cloud clusters, self-managed and managed.** `ankra cluster
  ankracloud` (alias `ankra-cloud`) creates kubeadm (default) or k3s
  (`--distribution k3s`) clusters on Ankra Cloud servers, with `preflight`,
  `deprovision`, `stop`, `start`, `workers`, `k8s-version`, `nodes`,
  `bastion` and `control-plane`, and the catalogs the create flags need:
  `zones`, `plans`, `templates`, `networks` and `pricing`. Servers are sized
  by plan (`--bastion-plan`, `--control-plane-plan`, `--worker-plan`), and the
  shared verbs (`cluster scale`, `upgrade`, `node-group`, `ssh-keys`,
  `deprovision`) now recognise Ankra Cloud clusters. Ankra Cloud Kubernetes,
  where the Ankra team runs the control plane, is `ankra cluster managed ...
  --provider ankracloud_k8s`, with optional `--private-network-id`,
  `--network-cidr` and `--public-ipv4=false`. Both take one credential from
  `ankra credentials ankracloud create`, which reads the API token from
  `--token-stdin`, `ANKRA_CLOUD_API_TOKEN` or a masked prompt, never a flag.
  The provider is behind the `ankra_cloud_provider` feature flag; until it is
  on for your organisation the commands answer not found.

- **`--force-drain` removes a worker whose drain is refused.** The platform
  now drains every node a scale-down or node-group delete removes through its
  pods' PodDisruptionBudgets, and keeps a node whose drain is refused (a
  budget allows no eviction, or the node is dead) instead of removing it; its
  notice tells you to re-run with `force_drain=true`, which the CLI could not
  send. `ankra cluster scale`, `cluster node-group scale`, `node-group delete`
  and `node-group upgrade` now take `--force-drain` (off by default), which
  bypasses PodDisruptionBudgets for that one request: the node is removed (or,
  for `upgrade`, resized) even if its pods' disruption budget refuses the
  drain, so use it only for a node you have decided to lose. A forced
  `node-group delete` says so in its confirmation prompt. Without the flag the
  requests are unchanged. The deprecated per-provider spellings
  (`cluster hetzner node-group ...` and the like) do not take it; use the
  generic commands.

- **`ankra chat "<question>"` takes `-o json` and `-o yaml`.** A CI job that
  asks the AI one question can now parse the answer instead of scraping a
  streamed transcript. The document is printed once, when the turn ends, and
  carries the answer text, the conversation id (and whether `--conversation`
  can continue it), the safety mode the platform ran the turn in, the cluster
  it was scoped to, the tools the model ran with how each ended, and any
  write it proposed that is waiting for `ankra chat actions confirm`. A
  proposed write is listed in `tool_calls` with `status:
  pending_confirmation` and `success: null`, because it has not run. Status
  lines and notices stay on stderr, so stdout is only the document. A turn
  that starts and then fails, or is cancelled or expires before it finishes,
  still prints it, with `error` set, and exits non-zero; a question the
  platform refuses to start (a rejected token, an unknown cluster) prints
  nothing on stdout and exits with that error's code. `-o yaml` uses the same
  keys as `-o json`. Interactive chat has no structured output, and without
  `-o` the one-shot answer prints as before.

- **`--force-drain` on the control plane's rolling resize.** `ankra cluster
  <provider> control-plane set-instance-type` now takes `--force-drain` (off
  by default), on every provider that has the command. On a running cluster
  the resize rolls one controller at a time and drains each first, honouring
  its pods' PodDisruptionBudgets; `--force-drain` bypasses them for that
  drain, so pods whose budget refuses eviction are evicted anyway. It applies
  to that one request and only matters for the live rolling resize: a stopped
  cluster's offline resize drains nothing and ignores it, and it changes
  nothing for a running cluster with fewer than three controllers (which the
  rolling resize refuses before draining) or one already on that type.
  Without the flag the request is unchanged.

### Changed

- **Cluster creates take the platform's machine defaults.** `ankra cluster
  {hetzner,ovh,upcloud,digitalocean,proxmox} create` no longer fill in their
  own server types, flavors, plans and sizes when you leave the flags out;
  the platform's defaults apply, so a cluster created from the CLI gets the
  same machines as one created in the portal. The CLI's own values had
  drifted: OVH now gets a c3-4 gateway and b3-16 control plane and workers
  (was b2-7 and b2-15), UpCloud a STARTER-1xCPU-1GB bastion and
  PREMIUM-2xCPU-4GB nodes (was 1xCPU-2GB and 2xCPU-4GB), and Hetzner a type
  the location can actually provision instead of the retired cx23/cx33,
  which the platform refuses. A DigitalOcean create without
  `--network-ip-range` now gets a range derived from the cluster instead of
  the same 10.0.0.0/16 every time. Each flag's help names the default, and a
  value you pass is sent as before. The deprecated `cluster ovh node-group
  add` and `cluster upcloud node-group add` default to b3-16 and
  PREMIUM-2xCPU-4GB, the workers' defaults, and the deprecated `cluster
  hetzner node-group add` now requires `--instance-type` instead of
  defaulting to the retired cx33.

- **`ankra cluster managed delete --provider kapsule` deletes the Kapsule
  cluster.** The platform treats a plain delete of a Kapsule cluster as a
  disconnect, so the command removed the cluster from Ankra and left it,
  with its load balancers and volumes, running in your Scaleway project. It
  now asks the platform to delete the cluster at Scaleway as well, which
  removes the cluster, its load balancers and its volumes, as the
  confirmation prompt says. Ankra Cloud Kubernetes (`--provider
  ankracloud_k8s`) deletes the same way.

### Fixed

- **The OpenClaw cluster skill links a page that exists.** The skill
  `ankra openclaw skill` writes listed the cluster's portal address as
  `/organisation/clusters/cluster/imported/<id>`, where the portal has no
  page. It now links the cluster's overview.

- **`ankra cluster gitops status` shows when GitOps is paused on a merge
  conflict.** When a sync found the same resource changed in Git and on the
  cluster, it applied nothing and waited for a decision, but the status still
  read `synced` at the commit you had just pushed. The platform now reports
  `Sync Status: conflict`, and the command lists the open conflicts by
  resource key (`Open Conflicts: N`) with a warning that nothing from Git,
  including commits pushed since, is applied until each is resolved. Resolve
  them on the cluster's GitOps page in the portal. `-o json|yaml` carries
  `open_conflict_count` and `open_conflict_keys`. Older platforms that do not
  report them print no conflict lines.

- **`ankra openclaw skill` writes a skill OpenClaw actually loads.** OpenClaw
  only discovers a skill as a `SKILL.md` inside its own directory, so the
  default `~/.openclaw/skills/ankra-<cluster>.md` was never picked up. The
  default is now `~/.openclaw/skills/ankra-<cluster>/SKILL.md`, the same
  layout `ankra skills install --client openclaw` uses; `--output` still
  writes anywhere else. A cluster whose skill would take the name of a
  bundled Ankra skill (a cluster named `cli` becomes `ankra-cli`) is refused
  with a pointer to `--output` instead of overwriting that skill, and the
  per-cluster skill is no longer mistaken for an `ankra skills` install by
  `ankra upgrade`'s skills refresh. You can delete a stale
  `~/.openclaw/skills/ankra-<cluster>.md` left by earlier releases.

- **The generated OpenClaw skill no longer promises a portal handoff.** It
  told the agent that `ankra openclaw handoff` opens the conversation
  pre-loaded in the Ankra UI, but the portal has no such import and the
  printed page did not exist. The skill now links the AI Agents page.
- **The `ankra-terraform` agent skill describes the provider that is
  released.** It described credential and token resources that
  `ankraio/ankra` never had. The skill now describes provider 0.2.1: the
  provider `token`, the Hetzner, DigitalOcean, OVHcloud, UpCloud and
  Scaleway cluster resources, `ankra_cluster` Stacks with `parents` and
  `registry_url`, import, readiness waits, the GitOps repoint limit, and the
  upgrade from 0.1.x without replacing clusters (0.1.6 cannot create a
  cluster against the current API). Refresh installed skills with
  `ankra skills install --force`.

- **`ankra application ship` follows the build that actually builds the
  application.** Ship waited for a GitHub Actions workflow run on the tracked
  branch whatever built the application, so for an application on Ankra
  Pipelines - the default for new applications - it printed "Waiting for a
  workflow run" until `--timeout` ran out, or picked up an unrelated
  workflow. It now reads the application's build source: on Ankra Pipelines
  it follows the pipeline run for the tracked branch's head commit and moves
  on once the run's publish steps succeed. When nothing has started a run
  after a minute (nothing was pushed since the application was registered),
  it starts one; a run whose publish step is skipped - the generated
  pipeline publishes only on a push, so a run started by hand skips it -
  stops ship with the reason and asks you to push a commit, instead of
  deploying an image that was never built. A push to the branch during the
  wait supersedes the run, and ship moves on to the new head commit instead
  of waiting out `--timeout`. An application whose own workflow publishes
  the image no longer waits for the setup pull request to merge; a setup
  pull request closed without merging, or an application nothing builds,
  now stops ship with what to do instead of a wait that cannot end.

- **`ankra chat` no longer hangs after the AI proposes a write.** A turn
  that ends on a write awaiting confirmation, or on a question for you, does
  not end the conversation, and the platform sends no end-of-stream for it;
  the one-shot `ankra chat "<question>"` waited on the open stream until the
  session expired. It now prints the proposal (or the question) and exits.

### Deprecated

- **`ankra openclaw handoff`** is deprecated and will be removed in v0.22.0.
  It now prints the Ankra AI Agents page URL and says that no conversation
  is transferred; the conversation id is still accepted so scripts keep
  running.



## v0.20.0 — 2026-09-29

The headline is `ankra cluster exec <pod> -n <namespace> -- <command>
[args...]`: one command run in a pod through the platform, passed to the
container exactly as given (no shell re-parse), with its stdout and stderr
streamed and its own exit code returned so scripts and CI can branch on it.
`--stdin` forwards input and closes it at end-of-file, `-o json` returns one
`{exit_code, stdout, stderr}` document, and every run is gated on
`kubernetes.exec` and recorded in the audit log like a terminal session. It
needs a cluster agent at 2.1.1166 or newer; an older one is refused and
nothing runs. Beside it, `cluster terminal --shell` now refuses a command line
with a usage error instead of failing inside the container runtime, `pipeline
get` names who cancelled a run, why and when, `cost savings` says whether each
saving is measured, billed or estimated and counts only the first two in its
total, `pipeline rerun --failed-only` explains what it re-runs, and the CLI
reference on docs.ankra.ai renders examples as code. Nothing changed since
v0.20.0-rc0; its entries below are the detail.

## v0.20.0-rc0 — 2026-09-29

### Added

- **`ankra cluster exec` runs one command in a pod and exits with its exit
  code.** `ankra cluster exec <pod> -n <ns> [-c <container>] -- <command>
  [args...]` passes the command to the container exactly as given (no shell
  re-parses it, so a `psql -c 'select ...'` needs no second layer of
  quoting), streams its stdout and stderr, and exits with the command's own
  exit code so scripts and CI can branch on it. `--stdin` forwards your input
  and closes it when it ends; `-o json` prints one
  `{exit_code, stdout, stderr}` document instead of streaming. It goes through
  the same platform relay as `ankra cluster terminal`: no kubeconfig, gated on
  `kubernetes.exec`, and recorded in the audit log as an `open_pod_terminal`
  event carrying the command. Until now the only way was to pipe a script into
  an interactive `terminal`, because `--shell` names a single binary and
  cannot carry arguments. Needs a cluster agent recent enough to run one-off
  commands; an older one is refused with the version it needs and nothing is
  run.

- **`ankra pipeline get` names who cancelled a run, why and when.** A
  cancelled run used to read `⊘ cancelled` with no actor. The detail now
  prints a `Cancelled` line under Status with the person, the reason (a
  manual cancel, a newer run superseding it, or its pull request merging or
  closing) and the time, and `-o json` carries `cancelled_by`,
  `cancel_reason` and `cancelled_at`. A superseded run keeps its own
  `Superseded` line instead.

- **`ankra cost savings` says what each saving rests on.** On a platform that
  reports it, the table gains a Basis column (measured, billed or estimate),
  the headline total counts only measured and billed savings and states what
  the estimates would add separately, and clusters whose agent stopped
  checking in are listed as offered nothing rather than silently left out.
  Against an older platform the output is unchanged.

- **The lifecycle systemtest can prove node-group autoscaling end to end.**
  `ANKRA_SYSTEMTEST_AUTOSCALING=1` (or `autoscaling: 1` on a manual dispatch
  of the systemtest workflow) runs an opt-in step on every Ankra-managed lane,
  AWS included: enable autoscaling min 1 / max 2 on the default group, wait
  for the Cluster Autoscaler, assert it registers every worker, grow the
  group with pods that need a second node, wait for it to shrink back once
  they are gone, disable. Nothing tested this before, which is how the
  autoscaler defects fixed in ankraio/cluster#3557 shipped. Off by default
  and never on the schedule: it adds ~25-50 minutes and one extra worker per
  lane.

### Changed

- **`pipeline rerun --failed-only` says what it re-runs.** The platform now
  plans a failed-only re-run with the checkout and every upstream step the
  repeated steps read, because the new run starts from an empty workspace
  (ankra-jbi6w.2: a re-run once ran a step against no source and passed). The
  help text and flag description say so, and that a failed-only re-run that
  could not run a failed step is refused with the reason.

### Fixed

- **`cluster terminal --shell` says it takes one executable.** The value
  reaches the container runtime as a single program name, so a command line
  such as `--shell "/bin/sh -c 'psql ...'"` opened (and recorded) a session
  and then failed with an OCI `stat /bin/sh -c ...: no such file or
  directory`. `cluster terminal` and `cluster debug create --attach` now
  refuse a `--shell` containing whitespace with a usage error (exit 2) that
  says so, before anything is opened or created; to run commands, pipe them
  into the session and end with `exit`.
- **The CLI reference on docs.ankra.ai shows examples as code.** Help
  text indents its examples, JSON and YAML snippets and aligned tables, which
  MDX does not treat as code, so `ankra cluster manifests upgrade` and every
  other page with examples in its description rendered them as prose: a
  `# comment` became a heading, `--set` turned into an em dash and quotes
  turned curly. The generator now fences those blocks, keeps indented lists
  and paragraphs as prose, and code-styles every flag named in descriptions
  and flag tables.

## v0.19.0 — 2026-09-28

The headline is consent before a teardown deletes data. `ankra cluster
deprovision` (and each provider's `deprovision`) now names the persistent
volumes a deprovision deletes on Hetzner, OVH, UpCloud, DigitalOcean,
Scaleway and AWS, and deletes them only once you accept it, at the `[y/N]`
prompt or with `--accept-volume-data-loss`; `--yes` and `--force` no longer
stand in for it. Upgrade before the platform starts requiring that consent on
the cluster delete routes: from then on an older CLI's deprovision of a
cluster with volumes is refused (HTTP 409) with no way to give it.
`power-schedules create|update --stop-mode scale_to_zero` asks the same way
before data on worker disks is lost (`--accept-node-local-data-loss`), and
`stop --force` now says it keeps the volumes. Beside it, the cost surface
grows from `cost savings` into `cost trend`, `cost events`, `cost ledger`,
`cost budgets`, `cost autopilot`, `cost decisions` with `hold` and `release`,
`cost namespaces`, `cost object`, `cost reconcile` and
`cost settings set --analysed-cluster-limit`; `stack-profiles
deprecate|undeprecate` withdraws a published version without deleting it;
`cluster agent auto-upgrade enable|disable` fences an agent off from the
fleet rollout; `application demo config set --protected` and
`rotate-password` put an application's demos behind a password; invisible
Unicode is stripped from what the CLI prints, writes and sends, `-o
json|yaml` included; and the embedded agent skills put repositories on Ankra
Pipelines.

### Added

- **Deprovisioning a cloud cluster names its persistent volumes and asks
  before deleting them.** On Hetzner, OVH, UpCloud, DigitalOcean, Scaleway
  and AWS a deprovision deletes the cloud volumes the cluster's CSI driver
  provisioned, and the data on them, forced or not. `ankra cluster
  deprovision` (and the per-provider `deprovision` commands) now lists
  those volumes by claim and size first, and deletes them only once you
  accept it: answer the `[y/N]` prompt on a terminal, or pass
  `--accept-volume-data-loss`. `--yes` skips the teardown confirmation but
  never this one, so a script that deprovisions a cluster with volumes, or
  one whose volumes Ankra cannot list, fails with exit code 2 naming the
  volumes until it passes the flag. A cluster whose `retention_policy` is
  `retain` (AWS, Scaleway) keeps its volumes, which the command says, and
  asks nothing. `--force` no longer stands in for this: it still deletes
  the load balancers and tolerates unreachable infrastructure, and on AWS
  and Scaleway it no longer deletes the volumes of a `retain` cluster.

- **`ankra cost reconcile` sets what each cloud credential's provider billed
  against the estimate.** For a month (`--month YYYY-MM`, the last closed
  month when omitted) each credential shows what was billed, the part placed
  on clusters, Ankra's estimate for those clusters converted into the
  invoice's currency, and the difference. The provider's figures stay in its
  own currency, and tax and credits are set apart because the estimate
  carries neither. Nothing unknown reads as agreement: a credential no
  billing document was imported for reads `unknown`, never zero; a failed
  import is named with the provider's words and says whether earlier lines
  were kept; and the difference is stated only on final figures and a
  complete estimate, with the reason shown otherwise. Billed lines no
  cluster could be placed on are counted with their amount. `-o json` (or
  yaml) returns the document as the platform serves it, every cluster and
  unplaced line included. A month that holds more than one billing document
  (an uploaded invoice beside the API read) is summed from the one the
  platform counts, and the Import column judges the kept lines by that one.
- **`ankra cost object` shows what one cluster, namespace, stack,
  application or credential costs.** `ankra cost object cluster <cluster>`,
  `namespace <cluster> <namespace>`, `stack <cluster> <stack>`,
  `application <application-id>` and `credential <credential-id>` each read
  the object's monthly run rate, idle share, share of the fleet, confidence,
  open waste and a 30-day trend, with the clusters and namespaces behind it.
  A figure the platform does not know prints as `unknown`, never as zero, and
  an object with no priced cluster behind it says why. When coverage is
  incomplete the monthly figure reads "at least" and the clusters that
  contributed nothing are named, as are, on a platform that reports it, the
  clusters that could not price a node or billed resource. The trend draws one mark per UTC day,
  scaled to the object's own peak day, with `·` for a day nobody metered and
  `_` for a metered day that cost nothing. A namespace another application
  also runs in is marked shared, since its whole cost is counted for each.
  Waste is found per cloud resource, so for a namespace, stack or application
  it reads unknown with the platform's reason, not "none". `-o json` (or
  yaml) returns the projection exactly as the platform serves it.
- **`ankra cost namespaces <cluster>` shows a cluster's cost per namespace
  over time.** It reads the hourly metering the platform keeps for 35 days,
  day by day or, for at most seven days, hour by hour (`--days`,
  `--granularity`). The header says how many of the window's buckets were
  metered. A bucket the metering did not reach is unknown, drawn `·` and
  never counted as zero; a metered bucket a namespace had nothing in is
  drawn `_`. Each namespace shows its total over the metered hours, its
  latest and its peak bucket, and a trend scaled to its own peak for windows
  of at most 48 buckets. The costliest 25 are listed, and `-o json` carries
  every namespace and bucket. A window the platform refuses is reported in
  the platform's own words.
- **The savings model's analysed-cluster limit is a setting.**
  `ankra cost settings set --analysed-cluster-limit N` (1 to 50) sets how many
  of the costliest priced clusters the savings model analyses, and
  `--analysed-cluster-limit default` returns it to the platform default of 8.
  Without the flag the limit is not sent, so changing the currency, discount
  or egress estimate never touches it. `ankra cost settings get` shows the
  limit in effect, or says it is unknown on a platform that does not report
  it. `ankra cost savings` shows the limit even when every priced cluster was
  analysed, says when the analysis time budget rather than the limit left
  clusters unanalysed, and names stale clusters by the platform's own
  staleness window.
- **`ankra cost ledger` shows what cost decisions actually saved.** Every
  cost change the organisation approves is followed through to a measured
  outcome: seven days after it runs, the platform compares the cluster's run
  rate before and after the change, from the cluster's own cost snapshots.
  The command leads with the saving measured this month and in all, the
  expected saving still in flight (approved, running or verifying, which
  counts only once it is measured) and how many changes are measured,
  verifying, unmeasured or reverted, then lists each change with its expected
  and measured monthly figure. A figure the platform does not know prints as
  `—`, never as zero, and a negative measurement (the run rate rose) prints
  as the negative amount it is. An unmeasured or reverted change carries the
  platform's reason directly under its row, and a right-size carries its
  usage verification. When the list stops at the newest changes the command
  says so, and the totals still cover all of them. A platform that predates
  the ledger is reported as such rather than as a bare 404. `-o json` returns
  the document the portal reads (`GET /api/v1/org/cloud-cost/ledger`).
- **`ankra cost trend` and `ankra cost events` show how the fleet's run rate
  moved and what moved it.** `cost trend` prints the run rate per UTC day
  over every priced cluster, with how many clusters each day covers. A day no
  cluster was priced reads `not priced`, never zero, and a day where some
  clusters were only partly priced is called out as a floor. The days the
  set of priced clusters changed are listed apart, naming the clusters that
  entered and left and what that moved the line by, because a cluster being
  created, stopped or losing its pricing moves the line without anything
  being spent. `cost events` lists what happened, newest first: releases,
  node-count changes, scheduled and manual stops and starts, executed cost
  decisions, clusters entering or leaving pricing and resolved waste, each
  with its move on the run rate. A move shared with other events in the same
  metering window says so rather than claim a split, a move with no priced
  hour on one side reads `unknown`, and the platform's note sits under the
  row. A kind of event the platform could not read is named above the table,
  so its absence never reads as quiet. `--days` sets the window (at most 34).
  A platform that predates either route is reported as such rather than as a
  bare 404. `-o json` returns the documents the portal reads
  (`GET /api/v1/org/cloud-cost/trend` and `/events`).
- **`-o json` and `-o yaml` no longer hand a script text that hides
  characters.** The human-readable rendering already stripped invisible
  Unicode, but structured output is written earlier and went out untouched,
  which is the payload that actually gets piped into another tool. Every
  command with `-o json|yaml` now strips it and says so: an object payload
  carries a `hidden_characters_removed` count, and a warning naming the count
  goes to stderr so stdout stays parseable. Output that was hiding nothing is
  byte-identical to before, field order included, so existing scripts see no
  change.
- **`ankra cost budgets` reads and manages monthly cost budgets.** `list`
  shows every budget with its scope (the organisation, a cluster, an
  environment label or an application), the amount, what is spent so far,
  the projected month end with its share of the budget, and the status
  (under, approaching, crossing, over budget or unknown). Under each budget
  sit its id, the hour it crosses at the current pace (or that the hour is
  unknown), where the month lands once the changes already approved or
  running have landed, and how much of the scope is priced. A budget whose
  scope has nothing priced reads `unknown`, never zero. `set` adds a budget
  (`--scope`, `--scope-id`, `--name`, `--amount` in major units, `--currency`,
  optional `--notify-at` and `--owner`) or, given a budget id, changes only
  the flags you pass, so an omitted field is never cleared; `--clear-owner`
  removes the owner. `delete` asks before it removes a budget (`--yes` skips
  the prompt). A write refused for lack of `billing.manage` exits 7 and names
  the permission, a platform that predates budgets is reported as such, and
  `-o json` returns the route's document (`/api/v1/org/cloud-cost/budgets`).
- **A stack profile version can be withdrawn without deleting it.**
  `ankra stack-profiles deprecate <profile> <version> --reason
  <incompatibility|critical-bug|cve>` marks a published version as unfit to
  deploy, with an optional `--note` explaining it and repeatable
  `--reference` for the advisory, CVE id or issue behind it;
  `ankra stack-profiles undeprecate` lifts it again. The platform then
  refuses to make that version current or to apply it to a cluster, and the
  refusal reaches you as the platform wrote it, naming the reason and the
  note. Stacks already on the version keep running:
  `stack-profiles deployments` marks each such row `deprecated` and counts
  them in its summary line, and `stack-profiles get` gains a Status column
  saying which versions were withdrawn and why.

- **`ankra cost autopilot` shows and changes how much Ankra may do about
  cost unasked.** `get` prints the tier each environment kind defaults to
  beside the recommended one, the quiet hours, where the pre-notices go, what
  each tier lets Ankra do, and every live cluster with its tier and what set
  it, with the sentence the portal's card shows under it. `set` changes only
  what you pass: `--default KIND=TIER` names the kinds it changes,
  `--quiet-hours START-END --timezone ZONE` and `--notification-route` set
  the others, and `--clear-quiet-hours` and `--clear-notification-route`
  clear them, so an omitted part is never cleared. `override <cluster>` puts
  one cluster in a tier with the reason a card shows and an optional
  `--expires-at` or `--expires-in`; `clear <cluster>` asks before it returns
  the cluster to its environment's tier (`--yes` skips the prompt). A write
  refused for lack of `billing.manage` or `clusters.write` exits 7 and names
  the permission, a cluster that is not a live one of the organisation exits
  3, a platform that predates the autopilot is reported as such, and
  `-o json` returns the route's document (`/api/v1/org/cloud-cost/autopilot`).

- **Invisible characters can no longer change what an action proposal says.**
  Unicode Tag characters render as nothing and mirror ASCII one to one, and
  bidirectional controls reorder what a terminal displays, so a server- or
  model-authored description could read as one action while carrying another,
  and a suggested command could print differently than the bytes it is made
  of. `ankra chat` now strips them from the answer, the status and tool lines,
  the agent-mode approval card, `chat health` summaries and suggested actions,
  and from the cluster name that `ankra openclaw skill` writes into a SKILL.md
  an assistant loads as instructions. Removal is reported, not silent: the
  approval card carries a warning naming the count before you answer the
  prompt, and the chat lanes print one notice per turn on stderr so a piped
  answer stays parseable. What the CLI sends to the platform's AI (`chat`,
  `tickets comment`, `support create`) is stripped the same way, since a
  payload pasted from a log would otherwise reach the model intact.
- **`ankra cost decisions hold` and `release` stop and restart a proposal.**
  `hold` stops an approved proposal before it runs: nothing runs a held
  proposal, not the cost autopilot and not `execute`, until someone runs
  `release` or sets it aside. `release` returns it to approved and says who
  runs it next: the autopilot once its pre-notice time has passed, for one the
  autopilot approved, or you with `execute` otherwise. Both take an optional
  `--note`. A proposal whose status does not allow the move is refused with
  the platform's reason and stays as it was, and a refusal for
  `billing.manage` exits 7 naming it.
- **`ankra cost decisions` works the cost decision ledger.** `list` shows the
  organisation's cost proposals newest first, with a right-size ladder's
  waves directly under the ladder, and narrows by `--status`, `--kind` and
  `--cluster`; a running proposal the platform could not check on that read
  is marked as possibly finished rather than shown as still running. `get`
  shows one proposal's plan, who decided it, its expected and measured
  outcome (unknown, never zero), its usage verification, its receipt and, for
  a ladder, its waves. `activity` lists everything that happened to it.
  `approve` and `set-aside` take an optional `--note`; `set-aside` and
  `execute` ask first (`--yes` skips the prompt). `execute` sends the written
  consent a deletion with no snapshot needs only when you pass
  `--acknowledge-no-snapshot` (and `--min-unattached-days` only when you pass
  it); without it the platform refuses, nothing is attempted and the command
  says how to give it. A ladder whose latest wave is still running or inside
  its verification is reported as not ready rather than as a failure to
  retry, a failed run shows its receipt and exits 1, and a refusal for
  `billing.manage` or `clusters.write` exits 7 naming the permission.
  `-o json` returns the route's documents (`/api/v1/org/decisions`).
- **`ankra cluster agent auto-upgrade disable|enable` fences a cluster's agent
  off from the fleet rollout.** The platform rolls a new agent release out to
  every online agent as soon as its cluster has no write running, with no
  notion of a freeze window, and the opt-out lived only in the portal's
  cluster settings. `disable` keeps this cluster's agent out of the rollout,
  for a migration night or a freeze, until `enable` puts it back; `ankra
  cluster agent upgrade` still applies the latest release on demand either
  way. `ankra cluster agent status` gains an `Auto-upgrade` line. A write the
  platform does not confirm is reported as an error, not a success, and
  `-o json` carries `auto_upgrade_enabled`.
- **`ankra application demo config set --protected` puts an application's
  demos behind a password.** With `--protected=true` every demo of the
  application launches behind Ankra's edge password guard, and the shared
  password Ankra mints is printed once, to stderr so a piped JSON answer stays
  JSON; Ankra keeps only its hash and never shows it again.
  `ankra application demo config rotate-password <application-id>` mints a new
  one the same way, and running demos keep the previous password until their
  next redeploy. `--protected=false` clears the password, and new launches
  answer without a login. A save that minted nothing, because protection was
  already on, says so and points at `rotate-password`, and an answer that
  cannot be read says a password may have been minted rather than claiming
  either.

### Changed

- **`stop --force` no longer says it deletes the cluster's volumes, because it
  no longer does.** On DigitalOcean, UpCloud, OVH, Hetzner, AWS and Scaleway a
  forced stop now keeps the CSI volumes the cluster's workloads provisioned
  (a stop is reversible, so the data is kept for the next start) and still
  cancels in-flight operations, tolerates unreachable infrastructure and
  deletes the cluster's load balancers. The volumes keep billing while the
  cluster is stopped; a deprovision deletes them once you accept it (see
  `--accept-volume-data-loss` above). The platform change
  is ankraio/cluster#3528; the `--force` help text and `upcloud stop` long
  help now say the same.

### Fixed

- **The embedded agent skills put every repository on Ankra Pipelines instead
  of steering it to GitHub Actions.** `ankra-cicd` used to describe CI/CD as
  "GitHub Actions or GitLab CI" and offered a hand-written workflow as the only
  path for a repository with no application, so an AI agent following it wrote
  `.github/workflows/ci.yml` for a platform repository and treated a dead
  Actions budget as a billing problem. The skill is rewritten around
  `.ankra/pipeline.yaml`: a decision table (application, bare repository,
  existing workflow, Actions over budget), `ankra pipeline repositories connect`
  for repositories without an application and the `--repository <id>` scope
  every later command then needs, an authoring primer grounded in the
  platform's pipeline contract with a test-only example (Postgres sidecar) and
  an application example, the exact connect → validate → commit → run sequence,
  the single `Ankra pipeline` check run, and the authority gate - the first
  definition declaring a sidecar, `network: services`, secrets, resources or a
  timeout runs with those stripped until a human organisation admin runs
  `ankra pipeline definitions approve <id>` once (agent and service tokens are
  refused), which is why a run concludes `skipped` with "at least one fatal
  violation". A hand-written GitHub or GitLab workflow is now documented only
  for a repository on a provider Ankra cannot connect. `ankra-ship`,
  `ankra-applications`, `ankra-getting-started` and `ankra-platform-principles`
  no longer describe `ankra application add` as generating a build workflow -
  it generates `.ankra/pipeline.yaml`, and an application still on the legacy
  `generated_workflow` lane is pointed at `ankra application pipeline convert`.
- **`ankra cost budgets set --owner ""` is refused instead of sent.** An
  empty (or whitespace-only) owner used to go to the platform as an empty
  user id, which is neither an owner nor a removal. It is now a usage error
  that points at `--clear-owner`, the flag that removes a budget's owner,
  and nothing is written.
- **`ankra cluster power-schedules` says when `--stop-mode pause` saves
  nothing.** Hetzner, DigitalOcean and UpCloud (Developer and General Purpose
  plans) bill a powered-off server at its full price, so a pause schedule
  there keeps the cluster's state but does not cut compute cost. The flag
  and command help now say so and point to `scale_to_zero` or
  `delete_resources` for savings. On AWS and Scaleway a powered-off server
  stops billing compute.
- **`ankra cluster power-schedules create|update --stop-mode scale_to_zero`
  says it deletes the worker servers, and asks before losing data on their
  disks.** The stop deletes the worker servers each time and creates new ones
  at the next start: the control plane and etcd, cloud volumes and addresses
  are kept and keep billing, and data on the workers' own disks is lost. The
  command now prints that, reads the cluster's volumes, and when some keep
  data on worker disks (local-path, hostPath, local PVs) names them and needs
  the loss accepted: a yes at the prompt on a terminal, or
  `--accept-node-local-data-loss`. Without either it fails naming the volumes,
  because the platform refuses the schedule without the acknowledgement. A
  cluster whose volumes could not be checked gets a warning, not a refusal.
- **A Persian or Hindi name is no longer reshaped in what the CLI prints.**
  The invisible-character strip removed every zero-width joiner and
  non-joiner, but those scripts write them inside ordinary words, so a
  customer's own name could come back misspelled. The joiner is now kept
  where it is doing real work, between letters of a script that uses joiners
  and inside an emoji sequence, and still removed between Latin letters,
  which is the case that hides text and makes `prod-1` and `prod<joiner>-1`
  look identical.

## v0.18.0 — 2026-09-21

Promotes v0.18.0-rc0 to stable. The headline is that a stop no longer costs
a cluster its state: on Hetzner, OVHcloud, UpCloud, DigitalOcean, Proxmox VE
and HPE Morpheus the platform captures an encrypted etcd snapshot before the
VMs go and the next start restores it, so Secrets, ConfigMaps, custom
resources and persistent volume claims come back and StatefulSets reattach
their disks; `--preserve-state` and `--restore-state` steer it, `--mode pause`
powers the servers off and keeps them instead, and power schedules carry the
same choices with `--stop-mode` and `--preserve-state`. Beside it, the
backups surface grows `cluster backups status`, `backup vaults contents`,
`application backups|protect|backup` and `cluster stacks clone --with-data`,
a draft becomes deployable from the terminal with `cluster stacks
deploy-draft`, `ankra cost savings` reads the savings model, `ankra ai
remediation policy` reads the auto-remediation policy, `pipeline validate
--ref` dry-runs a branch before it is merged, `operations list --name`
filters by name, and managed node pools can be handed to a provider
autoscaler with `--externally-managed`. A pre-release review of everything
since v0.17.1 fixed nine defects before this cut, among them a power-schedule
update that could not be made the way its help implied and silently reset
`preserve_state`, tri-state flag typos read as "not given", `cluster stacks
clone` exiting 0 on a refused deploy or a failed data run, and `ankra
upgrade` putting back skills a person had uninstalled. The rc section below
carries the full detail.

### Added

- **`ankra cluster managed node-pool update --externally-managed` hands a pool's
  node count to an autoscaler you run yourself.** Ankra never changes a managed
  pool's count on its own, but a scale, a `--count` update, a size replacement or
  a delete could still override the count a provider autoscaler had reached
  (UpCloud's Cluster Autoscaler on UKS, where Ankra does not manage autoscaling).
  With the flag set the platform refuses to scale the pool, change any other
  pool setting, replace it or delete it, until `--externally-managed=false`
  hands the pool back, which adopts the provider's live count. The flag is passed on its own, matching the API. The
  `ankra-managed-kubernetes` skill documents it.
- **`ankra pipeline validate --ref` checks a candidate definition before it is
  merged.** Validating a change meant merging it to the default branch and
  running it, because `validate` only ever read the working tree or the stored
  definition (PLA-863). `--ref` now reads the definition as it stands on a git
  reference in the current checkout - `ankra pipeline validate --ref
  origin/my-branch --application my-app` - so a branch is dry-run without being
  checked out and without reaching the default branch first. The reference is
  resolved locally, so someone else's branch needs a `git fetch` first, and a
  reference that does not carry the file is an error rather than a quiet
  fall-back to the stored definition. `--spec-file` is accepted as the flag
  spelling of the file argument, matching `pipeline run --spec-file`; naming
  the file both ways is a usage error. `application pipeline validate` takes
  both flags too.
- **`ankra cluster operations list --name` filters the listing by add-on,
  manifest or stack name.** The executions API takes no name filter, so the
  listing walks its pages instead of filtering one of them: on a cluster where
  one add-on reconciles every two minutes, the rows a person is looking for are
  pages back (PLA-863). `--limit` above 100 walks the pages the same way rather
  than asking for a page the API refuses.

- **`ankra cluster stacks deploy-draft <stack>` deploys a draft from the
  terminal.** Everything that builds a stack without running it leaves a
  draft: a clone, a stack-profile instantiation, `ankra cluster draft -f`.
  Deploying one was a portal-only move. The command posts the draft back to
  the platform exactly as it holds it, the same write the portal's Deploy
  button makes, so no member is re-modelled or dropped on the way, and it
  prints the operation to follow. (#344)

- **`ankra application protect` takes `--retention` and `--include-pvc`.**
  Protecting a deployment writes its whole backup policy, and a second run
  replaces what is there, so a deployment protected with a retention and a
  named volume through `cluster stacks protect` used to lose both to the
  defaults on the next `application protect`. The flags let the policy be
  restated on this verb, the help says the write replaces, and
  `--backup-now` now prints the run it dispatched.

- **Power schedules show and keep their stop choices.** `ankra cluster
  power-schedules list` gains STOP_MODE and STATE columns (whether a
  delete_resources stop preserves or discards the cluster's state), and an
  `update` that omits `--stop-mode` or `--preserve-state` carries the
  schedule's current choices over. The backend treats an update as a full
  replace and requires the stop mode, so a change of timing alone was
  refused with "Stop mode must be provided", and one that restated the mode
  silently reset a state-discarding schedule to preserving.

- **`ankra cost savings` reads the savings model.** The platform now computes
  the organisation's savings recommendations server-side (the levers that
  apply to each cluster: right-size idle capacity, reduce the run rate no
  namespace claims, or an off-hours schedule for a non-production cluster with
  no enabled power schedule; a cluster can carry several, and the total counts
  each cluster once at its best lever), and the command prints them with the
  monthly saving, its share of the cluster's run rate and the cluster id,
  followed by the clusters the
  model could not analyse (unpriced, stale metering, unreadable on this pass)
  and the open cloud-waste summary. A fleet with nothing priced says so
  instead of printing zero savings, and a waste scan that could not be read is
  reported as unreadable rather than as no waste. `-o json` returns the same
  document the portal's Cost page reads (`GET /api/v1/org/cloud-cost/savings`).
- **A stop keeps the cluster's state, and `--mode pause` keeps the machines.**
  `ankra cluster <provider> stop` on Hetzner, OVHcloud, UpCloud, DigitalOcean,
  Proxmox VE and Morpheus now captures an encrypted etcd snapshot before the
  VMs go (`--preserve-state`, on by default where the platform supports it; k3s
  and kubeadm), and `start` restores it (`--restore-state`), so Secrets,
  ConfigMaps, custom resources and PersistentVolume bindings come back and
  StatefulSets reattach their disks. `stop --mode pause` (k3s on Hetzner,
  UpCloud and DigitalOcean) instead powers the servers off and keeps them with
  their disks; `start` powers them back on. The stop output names the mode and
  the snapshot it captured. (#348, #350)
- **Power schedules carry the same choices.** `ankra cluster power-schedule
  create|update` take `--stop-mode delete_resources|scale_to_zero|pause` and
  `--preserve-state`, so a scheduled stop keeps state the way a manual one
  does. (#349, #350)
- **`ankra ai remediation policy` reads the document that decides what the AI
  may change on its own.** The auto-remediation policy is the only surface
  carrying `autonomy_level`, the per-tool `tier_overrides` and the
  `cluster_allow_list`, and it had no command at all: a P0 safety question
  about whether stack applies execute with no approval card had to be answered
  with a bearer token and a hand-written curl. The command is read-only by
  design; changing the policy stays an organisation-admin action in the portal.
  Two readings a safety review needs are spelled out rather than left to be
  inferred. A per-tool override of `auto` is labelled "executes with NO
  approval card", and a cluster allow list that was never set is reported as
  "every cluster", which is a different answer from a list that is present and
  empty ("no cluster"): the platform's dispatcher reads those two differently
  and so does this. An organisation that never saved a policy is answered by
  the platform with its own defaults and an HTTP 200, so the command says "No
  auto-remediation policy is configured" instead of presenting the defaults as
  somebody's decision, and `-o json|yaml` carries the same distinction as a
  `configured` field beside `cluster_scope` and `tools_without_approval`.
  Older platforms, which serve the policy only to browser sessions, answer the
  token route with a 404; the command says exactly that rather than reporting the
  organisation as having no policy.

- **`ankra backup vaults contents` reads what a vault actually holds, so a
  delete can be checked rather than believed.** Every other backup command
  reports Ankra's own rows; this one lists the bucket, which is the only way to
  find out that deleting a restore point removed nothing. It did not: a live
  verification on 2026-09-16 deleted a complete restore point, was told the
  objects were being swept, and found all nine of them and 36 MB still there —
  discoverable only by going around the product and listing the bucket by hand.
  Per restore point the listing prints two prefixes, because they differ: the
  **declared** one the restore point records and that a delete sweeps, and the
  **located** one where the backup data plane actually wrote. Volume data lives
  in a repository **shared** by every backup of a cluster and namespace, so its
  bytes are reported separately and never counted into a single restore point —
  no restore point owns them, and deleting that prefix would destroy other
  restore points' data. `--orphans-only` shows just the objects no restore point
  accounts for, including the leak shape: a restore point Ankra deleted whose
  objects are still in the vault. Narrow a large vault with `--prefix`, scope to
  one restore point with `--restore-point`, list individual keys with
  `--objects`, and script it with `-o json`. Orphan detection is withheld —
  loudly — whenever the read was partial, since "nothing accounts for this" is
  only true if everything was read. A vault whose bucket cannot be read **fails**
  instead of printing an empty listing: an unreadable vault and an empty vault
  are different facts, and four verification passes in a row recorded the
  difference as a pass.

- **`ankra application backups`, `application protect` and `application backup`
  put backups where the data is.** An application deploys as one stack per
  cluster, so protecting it meant first finding out that `shop` runs as
  `deploy-shop` - a name nobody chose and nobody should have to know. These
  three name the deployment by its **cluster** and let the platform resolve the
  stack: `ankra application protect shop --cluster production` turns scheduled
  backups on, `ankra application backup shop --cluster production --wait` takes
  one now and follows the run, and `ankra application backups shop` answers, per
  deployment, whether it carries a database, whether its data is protected, its
  vault and schedule, and when it was last and is next backed up. The protection
  verdict keeps its third value: `unknown` means Ankra could not establish
  whether a deployment is protected, which is never printed as `unprotected`,
  and the application's own database-backup setting reads `unknown` rather than
  `off` when the platform did not report it. Without `--vault`, `protect` uses
  the organisation's single verified vault and refuses an organisation with more
  than one rather than choosing for it; `backup` writes to the deployment's own
  backup policy vault first and falls back to that same single verified vault.
  The restore points are the same artefacts `ankra cluster stacks restore-points`
  lists, so the stack verbs still restore them.
- **`ankra cluster stacks clone <stack> --to <cluster> --with-data` carries
  the stack's data, not just its configuration.** The data clone shipped on
  the platform in cluster#3101 and until now the only way to reach it was to
  call `/api/v1` by hand, so the CLI could copy a stack's shape onto another
  cluster and nothing inside it. `--with-data` takes a restore point on the
  source and restores it onto the target, and the command answers with the
  run that moves the bytes, the restore point behind it, every asset it was
  asked to carry and — first, because it is what changes the answer to
  whether this is a copy — everything it will not carry. `--from latest`
  restores the newest complete restore point the stack already has instead of
  taking a fresh one; `--vault` names where it lives, falling back to the
  stack's own policy and then the organisation's single ready vault;
  `--include-pvc namespace/name` names the volumes to carry and
  `--exclude-databases` (with `--confirm-exclude-databases`) drops the
  databases, while leaving every selection flag alone keeps the stack's
  stored selection rather than silently widening to everything. Naming a
  selection flag replaces that stored selection rather than narrowing it -
  the platform resolves one or the other, never both, and an absent field
  inside a carried selection takes the platform's default rather than the
  stored answer - so the command prints what the selection settled on before
  it sends, and a malformed
  `--include-pvc` is refused rather than travelling as a selection that
  names no volume. `--vault` is refused with `--from latest`, where the
  restore point is read from the vault that already holds it;
  `--protect-source` turns the restore point this clone took into the first
  of a series. `--wait` follows the run to `succeeded`, `failed` or `blocked`
  and prints the platform's reason verbatim — a clone onto a cluster whose
  agent has not connected parks by design and exits 0, a failed one exits
  non-zero carrying the platform's excerpt. Every refusal (a target that
  already holds the stack, a cross-organisation clone, a rename while
  carrying volume data, an agent too old on either end, a missing storage
  class, a playground without room) is relayed as the platform's own
  sentence. `-o json|yaml` carries the whole result, and with `--wait` the
  clone and the settled run together. Requires cluster#3101 on the platform.
- **`--deploy` on `cluster stacks clone`** asks the platform to deploy the
  cloned stack on the target. With `--with-data` the deploy is *planned*, not
  run: the restore has to land before the workloads come up, so the run parks
  on `awaiting_deploy` and the cloned stack is deployed from the builder in
  the meantime. The help text and the `ankra-backups` skill both say so
  rather than leaving it to be discovered.

### Changed

- **`ankra cluster operations list` folds a run of identical successful
  executions into one row.** Sixteen of the latest fifty executions on a
  cluster were the same add-on updating successfully every two minutes, which
  pushed the failures that explained an outage off the first page (PLA-863).
  Consecutive successes with the same name are now one row marked `(xN)`,
  spanning the whole run's timestamps, and a run of five or more is called out
  as an add-on reapplying without a change in desired state rather than that
  many real changes. Nothing that failed, and nothing whose name differs from
  the row beside it, is ever folded. `--no-collapse` lists every execution, and
  `-o json|yaml` is unchanged.

### Fixed

- **`ankra upgrade` says it cannot write the binary before it downloads one.**
  An install owned by root (the usual `/usr/local/bin/ankra`) was only found
  to be unwritable at the very last step, after the release lookup, the
  confirmation prompt, the skills question, the download and the checksum had
  all run. The permission refusal now arrives first, naming the directory, the
  binary and `sudo ankra upgrade`, so an upgrade that cannot land stops in a
  second instead of ending several steps later on a version that never
  changed.

- **`pipeline get` tells a retried step's attempts apart.** A retried step
  is several rows under one key, and the listing printed them with nothing
  to tell them apart, so a build that failed once and passed on Ankra's retry
  showed two identical rows and `logs --step <key>` answered the successful
  one in silence. `pipeline get` now prints an ATTEMPT column and, for a run
  with a retried step, an "Earlier attempts" block naming each superseded
  attempt's outcome, error class and message together with the
  `pipeline logs --step <attempt id>` command that reads its log;
  `logs --step <key>` says on stderr which attempt it is showing. Runs with
  no retried step are unchanged. (#343, PLA-871)

- **Restore point sizes read `unknown` when nothing measured them.** A
  restore point holding 48 MB of volume data rendered every size as `0 B` in
  the listing, the detail and the asset table, which told a person checking
  their backup that it was empty. The number is printed when the platform
  measured it and `unknown` when it did not; a measured zero still reads
  `0 B`. `restore-points get` also prints the sealed manifest's Coverage
  block, which says that a restore point naming one volume restores every
  object in that namespace. (#346)

- **A typo in `--preserve-state` or `--restore-state` is refused.** The
  flags read `1`, `ture` or `0` as "not given", so
  `stop --preserve-state=1` became a best-effort capture instead of a
  required one and `start --restore-state=0` restored the snapshot the
  person meant to skip. Anything but true or false is now a usage error
  before any request is made, and an invalid `--mode` exits 2 the same way.

- **`cluster stacks clone` reports its deploy.** `--deploy` printed "created
  as a draft, deploy it from the dashboard" whether the deploy started or
  was refused, and exited 0 either way; `--with-data --wait -o json` exited 0
  when the data run had failed. The human output now says the deploy started
  (with the operation to follow) or why it was refused, a refused deploy and
  a failed data run both exit non-zero, and `deploy-draft`'s follow-up hint
  names a command that exists (`operations list <id>`).

- **`ankra cost savings` says what it lists.** The help and the table
  heading claimed one lever per cluster; the model lists every lever that
  applies, so a cluster can appear more than once, and the total counts each
  cluster once at its best lever, which is why it is smaller than the sum of
  the rows. A platform that predates the savings model now gets a clear
  message instead of a bare 404.

- **`ankra upgrade` refreshes only the skills each assistant holds.** The
  refresh ran `skills install` with no names, which put back every skill a
  person had uninstalled on each upgrade. It now names the skills found in
  each assistant's install and leaves an assistant with none alone.

- **`pipeline logs` hints are pasteable outside the checkout.** The
  "check `ankra pipeline get <run>`" hints now carry the `--application` or
  `--repository` selector the command was run with, as the other pipeline
  hints already did.

- **`restore-points delete` checks `-o` before deleting.** A mistyped output
  format used to delete the restore point and then exit 2.

- **`backup vaults contents -o yaml` uses the same field names as its JSON,
  and its sizes use the same units as the restore-point commands.** The
  yaml output rendered Go-cased keys and nested the prefix usage; sizes read
  `48 MB` where `restore-points list` said `46.0 MiB` for the same bytes.

- **The CLI can see Ankra's platform builders.** A build the run's cluster
  cannot take is moved to Ankra's own builders, a lane that opens no execution
  and so has no live log stream. `pipeline logs` read the missing execution
  ids as "step has not started, so it has no log stream yet" and `--follow`
  announced that it was waiting for a start that had already happened, so a
  customer watching Ankra build their image was told nothing had begun. The
  refusal now says the build is running on Ankra's platform builders and that
  its archived log is printed here once the step concludes; `--follow` waits
  for that conclusion and prints the archive, which is the path that already
  worked and that nothing pointed at. `pipeline get` grows an **EXECUTOR**
  column — `in_cluster`, `platform_builders` or `platform`, from the step
  field that was on the wire all along — and names the steps Ankra's builders
  took under the table.
- **`org ci-settings get` quotes the sentence a dark-grant build actually
  fails with.** The note beside `platform_builders` quoted "build fallback is
  `'none'`", which the platform now emits only when the setting really is
  none; a missing capability grant concludes "Ankra's platform-operated build
  fallback is not enabled for this organisation yet". The note quotes that
  instead, so the text matches the step in front of the reader.
- **`--build-fallback` help names both reasons a build leaves the cluster.**
  It named only an agent that does not run pipeline steps. A cluster whose
  agent runs them perfectly well still cannot build when its node runtime
  confines the rootless builder (AppArmor or seccomp, as on k3s and Ubuntu
  nodes), which is the case the fallback most often carries.
- **`org ci-settings set --help` says `platform_builds_enabled` cannot be
  set.** It is Ankra's grant of the platform-builders capability, reported by
  `get` and refused by the endpoint with a 422, so writing a `get` payload
  back wholesale fails rather than half-applies.
- **A refused clone now says why.** `cluster stacks clone` reported any
  non-2xx as `clone failed: status 409, body: {...}`, which buried the
  platform's sentence — the one thing that says whether to rename the stack,
  pick another vault or ask for a permission — inside a raw body dump. The
  detail is now the error message, an RBAC denial maps to the permission exit
  code, and the backups feature flag being dark gets the same "ask Ankra to
  enable it" hint the rest of the backup lane gives.
- **`cluster stacks clone -o yaml` emits the API's field names** (`draft_id`,
  `stack_name`, `addons_cloned`) instead of the Go struct's lower-cased ones
  (`draftid`, `stackname`), matching `-o json` and the rest of the backup
  lane.

## v0.18.0-rc0 — 2026-09-15

Opens the v0.18.0 line. The headline is `ankra cluster backups status`:
one read that says what a whole cluster is backing up, every stack against
its protection verdict, and — above the table — whether the backup
components are installed on the cluster at all. `mesh make-ready
--pod-cidr` also stops offering to move a cluster onto a fresh pod range
while the platform redesigns that move. Both fixes in v0.17.1 are included.

### Added

- **`ankra cluster backups status` answers what a whole cluster is backing
  up, in one read.** `restore-points list` answers that one stack at a time
  and only about restore points, so finding the stack nobody protected meant
  knowing to ask about it first. The new command prints every stack on the
  cluster against its protection verdict and why, its data assets and
  databases, the vault and schedule that protect it, what it can be restored
  from and how big that is, when it next runs, and what its last run of any
  kind did. Above the table it says whether the backup components are
  installed on the cluster at all - a cluster whose every stack names a ready
  vault and which has no backup data plane is not a protected cluster, and
  nothing before this said so. The verdict has three values, not two:
  `unknown` is a stack Ankra could not assess, and it is deliberately never
  reported as unprotected. Narrow it with `--protection`, page it with
  `--limit` and `--cursor`, script it with `-o json`.
### Changed

- **A restore point id prefix is now checked against the stack's whole
  history, and `restore-points delete` and `restore` want at least 8
  characters of it.** The prefix was declared unambiguous if it matched
  exactly one of the newest 200 restore points, so `restore shop 0b2f` could
  resolve to the one in front of you while an older one the check never read
  shared the prefix - and restore removes the stack's volumes before it writes
  anything back. The resolver now follows the listing's cursor to the end for
  every verb, and the two destructive ones refuse a prefix shorter than the
  uuid's first group with a usage error that names the full-id alternative,
  before anything is read. `get` still takes any unambiguous prefix, and a
  full id is always accepted as it is.

- **`mesh make-ready --pod-cidr` no longer moves a cluster onto a fresh pod
  range.** The platform refuses that move while it is redesigned: a
  kube-controller-manager whose `--cluster-cidr` excludes a node's range exits
  at start, so the move took a cluster's controllers down instead of
  renumbering it. The flag still accepts the kubeadm default
  `10.244.0.0/16`, which puts a cluster an earlier move split back onto the
  range its nodes run, and the help text says so. `mesh up --renumber-pods`
  has no effect until the move returns: a cluster whose pod range overlaps a
  member's is reported blocked with the platform's reason.

### Fixed

- **Removing named skills no longer makes the next `ankra upgrade` refresh
  with the default options.** `ankra skills uninstall <name>` leaves the
  install in place but forgot the recorded install options, so the following
  upgrade re-added the rule block or workflows the person had declined. Only a
  full uninstall forgets them. A forced `--skills` refresh with nothing
  detected now says so and names the by-hand command instead of announcing a
  refresh for nobody.
- **`ankra registry robots create` and `rotate` no longer print a login
  command with the secret on it.** The human output showed the secret and
  then the platform's `docker login ... -p '<secret>'` line, so pasting the
  line the CLI told you to paste put the secret into the shell history and
  into the argv every user on the machine can read with `ps` - the very
  hazard the bucket create help warns about. The secret is now printed
  exactly once, on its own line, and the login command that follows is
  `docker login <host> -u '<robot login>' --password-stdin`, built from the
  robot's own host and login, which takes the secret on stdin. `-o json`
  still carries `secret` and `docker_login` untouched, for scripts.
- **`registry robots rotate`, `registry robots delete` and
  `org ai-review related-repos remove` no longer write their confirmation
  prompt to stdout.** With `-o json` and no `--yes`, a script piping stdout
  got the prompt text ahead of the JSON and then the cancel error on EOF.
  The prompt now goes to stderr, where a person sees it and `jq` does not,
  and all three commands take `-y` as the shorthand for `--yes` like the
  other confirming commands.
- **`ankra upgrade` refreshes the agent skills the way they were installed,
  and `--yes` no longer does it unasked.** The refresh v0.17.0 added ran a
  plain `skills install --force` for every assistant, so an install made with
  `--no-rules` or `--no-workflows` got the managed rule block and the slash
  commands written into the assistant's instructions on the next upgrade,
  and one made with `--with-hooks` had its guard hook left behind on the old
  binary. `ankra skills install` now records the rule, workflow and hook
  choices per assistant (in `~/.ankra/skills-install.json`, forgotten again
  by a full uninstall) and the upgrade replays exactly those flags; an
  install made by an earlier release, which recorded nothing, refreshes with
  the defaults it always had. `--yes` also took the skills offer along with
  the upgrade confirmation, so a scripted `ankra upgrade --yes` wrote into
  `~/.claude`, `~/.cursor` and the rest when the script only meant "do not
  ask". It now skips the confirmation and nothing else: the skills are
  refreshed when `--skills` is passed or the prompt is answered yes, and a
  `--yes` without it prints one stderr line saying the skills were not
  refreshed and the `ankra skills install --force ...` that does it.
  `--skills=false` still declines.
- **Plain `ankra pipeline run` no longer forgets the checkout it just
  resolved.** With neither `--application` nor `--repository`, the command
  walks the organisation's applications listing to match the checkout's
  origin to an application, says which one it found, and then walked the
  whole listing a second time to decide whether that same checkout's HEAD
  could be the commit. Any failed page of the second walk dropped the HEAD,
  and a user on a feature branch was told "Running at the tip of the
  repository's default branch" and built main instead of their branch - one
  line after being told their checkout was the application's repository. The
  inference now carries what it learned into the dispatch, so the listing is
  read exactly once per run: by the inference, or by the checkout match for a
  named `--application`, never both. On a large organisation that is also
  half the listing traffic of every run.
- **`ankra cluster apply` no longer clears a manifest's stored `force` /
  `auto_remediate` when the file does not mention them.** The platform
  inherits the stored value when the key is omitted from the request and
  honours an explicit `false` when the key is present (PLA-834). Since
  v0.15.1 the CLI sent `false` for every manifest whose file did not spell
  the flag out, and the platform read that as an authoritative clear: a
  routine apply of a file that never said `force` undid a `force: true`
  someone had set through Git or the portal. A key that is absent or null in
  the file is now left off the wire, so the stored flag survives the apply;
  an explicit `force: false` is still sent and still clears it, and a
  non-boolean value is still refused with an error naming the key.
- **A superseded pipeline run reads `superseded` in every view of it, and
  `pipeline get` says so once.** v0.17.0 taught `pipeline list` and `pipeline
  get` that a run cancelled because a newer run took its concurrency group is
  `superseded`, not `cancelled` - but `pipeline get --wait`, `--watch` and
  `run --wait` still concluded the same run with `run #17 concluded cancelled
  (superseded)`, so the wait said one word and the get another, and the
  wait's reader went looking for who had cancelled it. The wait's conclusion
  and the watch's last line now read `run #17 concluded superseded by run
  #18`, naming the run to look at instead of repeating the platform's
  sentence, which names none. The exit code is unchanged: a superseded run is
  still a cancelled outcome, so `--wait`, `--watch` and `--exit-code` exit 1
  for it as before, and `-o json` still carries `outcome: cancelled` with
  `error_class: superseded` beside it. `pipeline get` also stopped saying the
  same thing three times - `Superseded: by run #18`, `Class: superseded` and
  `Error: A newer run took this run's concurrency group.` - and prints the
  `Superseded:` line alone; a run somebody stopped keeps its `Class:` and
  `Error:` lines.

## v0.17.1 — 2026-09-15

Two fixes on top of v0.17.0, both for operations that previously had no way
forward: a retried vault upload that died on its own body instead of
reporting the error underneath it, and `--force` reaching the Proxmox
deprovision lane, so a cluster whose host is gone can leave
`deprovisioning` instead of holding its name forever.

### Fixed

- **A retried upload no longer fails on its own body.** `ankra migrate up`,
  `migrate restore` and `migrate data` send each dump to the backup vault with
  retries. The dump was handed to the transport as an open file, which closed it
  when the first attempt ended, so the retry died on `rewind upload body: ...
  file already closed` — and that, not the transport error or the 5xx underneath
  it, was the only thing the operator ever saw. A retry now re-reads the whole
  file, and an upload that fails says why it failed.

- **`--force` now reaches the Proxmox deprovision lane, so a cluster whose
  host is gone can still be torn down.** The endpoint has always honoured
  `force`, but the CLI hard-coded it to `false` and warned that the flag has
  no effect for this cluster type, which left calling the API by hand as the
  only way to reach it. `force` is what lets a teardown finish when the
  Proxmox host or jumphost is unreachable: the platform marks the VMs down,
  accepting that they may leak, so the cluster leaves `deprovisioning` and
  releases its name. Without it a cluster whose infrastructure is gone is
  stuck there forever. The warning now names Morpheus and the generic
  imported lane as the ones that still drop the flag, and the flag help says
  what force means on Proxmox.

## v0.17.0 — 2026-09-15

Promotes v0.17.0-rc0 to stable. The headline is `ankra cluster aws`:
self-managed k3s or kubeadm clusters on EC2, with a bastion, `preflight`,
`deprovision --force` that reaches the API, and a bastion allow-list you may
now omit. Beside it, the first cut of backups in closed beta - a `backup:`
block on a stack in the cluster file, `stacks protect`, restore points with
`create|restore` and the runs that do them, and `addons settings get|set` -
and a pipelines surface that answers "where does each branch stand":
`ankra pipeline branches`, `pipeline list --latest-per-branch`, a superseded
run reading as superseded rather than cancelled, `pipeline get` naming what a
queued run is waiting for, and `application pipeline convert` moving a
workflow-built application onto Ankra Pipelines in one call. rc0 and the day
after it also carried `registry robots`, `bucket create|list|get|delete`,
`stack-profiles adopt`, `cluster mesh up`, `org ai-review related-repos`,
`security policy-mode off`, `ankra upgrade` refreshing the installed agent
skills, the `ankra-ship` skill, and `ankra migrate up` mounting a converted
database below the volume root. A pre-release review of everything since
v0.16.1 fixed six defects before this cut, among them `migrate up` naming a
re-run's stack after the directory and a typo in a `backup:` block silently
unprotecting a stack. The rc section below carries the full detail.

### Added

- **`ankra pipeline branches` lists one row per branch, with the newest run
  on each.** The question a person opens a pipeline listing to answer is
  usually "where does each branch stand", not "what were the last fifty runs",
  and until now the two were the same list with every branch mixed into it.
  Each row carries the latest run on the ref, the outcome of the run before
  it, how many runs the ref has ever had, and how many of those a newer commit
  superseded - runs cancelled because something newer took their concurrency
  group, which are history rather than failures to look at. The repository's
  default branch leads the table and the rest follow by most recent activity;
  branches with no run in the last fourteen days are hidden, with a line
  saying how many and that `--all` shows them. `ankra pipeline list
  --latest-per-branch` prints the same table, and works on
  `ankra application pipeline list` too. `--application` is read from the
  checkout when you are standing in one, exactly as the rest of the family
  does. Requires cluster#3092 on the platform.
- **A run a newer run replaced now reads "superseded", and `ankra pipeline
  get` names the run that took its place.** A push that lands while the
  previous run is still going takes its concurrency group, and the older run
  is stopped. That run used to read exactly like one somebody had cancelled,
  with no hint of the newer run anywhere, so the person who pushed went
  looking for whoever had cancelled their build. The STATUS cell in
  `ankra pipeline list` now says `superseded`, and `ankra pipeline get`
  prints `Superseded: by run #M` under the status. With `-o json` the run
  carries `error_class: "superseded"`, `superseded_by_run_id` and
  `superseded_by_run_number`; `outcome` is still `cancelled`, so a script
  filtering on the outcome alone finds these runs and reads the class to tell
  them from a run somebody stopped. Requires the matching platform change.
- **Restore points have verbs: protect a stack, back it up, restore it, and
  watch the run that does it.** `ankra cluster stacks protect <stack> --vault
  <vault>` turns on protection - a schedule, a retention ladder and a selection
  written onto the stack itself - and reports the backup data plane as
  `installing` until it is actually on the cluster, so nothing is ever called
  protected while the Velero that would do the protecting is still arriving.
  `ankra cluster stacks restore-points list|get|create|delete|restore <stack>`
  is the artifact every other verb is a verb over: `create` dispatches a
  capture and, with `--wait`, follows its run to the sealed restore point;
  `restore` prints the four-step sequence the platform will follow, asks you to
  retype the stack's name before it destroys anything, and relays the
  platform's own refusal verbatim for a restore point carrying a database the
  platform cannot yet recreate in place. Every read carries what the restore
  point does **not** contain alongside what it does - a backup listing that
  showed sizes and hid omissions is the one failure mode worth designing
  against. `ankra backup restore-points list` is the same listing across every
  cluster, `ankra cluster stacks data list <stack>` shows what a backup would
  have to carry before one exists, and `ankra runs list|get|cancel|retry` reads
  the backup, restore and clone runs with every attempt of every step - which
  is what explains an hour nobody can otherwise account for. The lane is in
  closed beta: every command answers "Backups are not enabled for this
  organisation." until Ankra switches the feature on for your organisation.
- **`ankra upgrade` refreshes the agent skills with the binary.** The skills
  `ankra skills install` puts into Claude Code, Cursor, Codex and the rest ship
  inside the binary, so every upgrade used to leave the assistants on the
  previous release's skills until someone remembered `--force`. The upgrade
  now finds which assistants carry an Ankra install for your user and asks,
  right after the upgrade confirmation, whether to refresh them to the new
  version (Enter is yes). Once the binary is swapped it runs the new binary's
  `skills install --force` for exactly those assistants, so the copies that
  land are the ones embedded in the version you just installed. `--yes` takes
  the offer along with the upgrade, `--skills=false` declines it, `--skills`
  takes it without asking, and a failed refresh is reported with the command
  to run by hand rather than failing an upgrade that already happened.
- **A skill for shipping code: `ankra-ship`.** The go-to skill when someone has
  just vibe-coded a project or needs to get code live. It takes a repository
  from "does this even run outside a laptop" through `ankra application ship`
  and the full Ankra Pipelines path - the generated `.ankra/pipeline.yaml`,
  tests with services, matrix and caches, the rootless in-cluster build by
  digest, Semgrep, Checkov and Trivy, the organisation image gate, the
  immutable `sha-` publish, push-to-deploy and the `Live:` URL - and then day
  2: pull-request previews, environment secrets, rollback, promotion,
  schedules, alerts, and Ankra AI reviewing every pull request, watching
  every run and opening the fix when a build breaks. It says plainly which
  stage kinds execute today and which are accepted and skipped, and carries a
  symptom table for the silent failures (zero runs, an unapproved definition,
  a confined build runtime, a missing vault). `ankra-platform-principles` and
  `ankra-cli` route to it, and the `/ankra-ship-service` workflow now reads it
  first.
- **`ankra application pipeline convert <application-id>` converts an
  application that still builds from a GitHub Actions workflow onto Ankra
  Pipelines with one call.** Ankra converts the workflow to a
  `.ankra/pipeline.yaml`, stores it as the application's definition of
  record and builds the next push through it, switches the generated
  workflow off on GitHub, and opens a pull request that commits the
  pipeline file and removes Ankra's generated workflow file
  (`--keep-workflows` leaves it; a workflow the repository wrote itself is
  never touched). Nothing waits on the merge. Calling again while the pull
  request is open answers the same conversion. Requires cluster#3074 on
  the platform.
- **`backup:` on a stack in the cluster file, and
  `ankra cluster addons settings get|set`.** A stack can now declare its own
  backup policy - `backup: {enabled, vault, schedule, retention, selection}` -
  and `ankra cluster apply` carries it to the platform, which materialises the
  Velero `Schedule`, CloudNativePG `ScheduledBackup` and Percona schedule
  entries from it. Databases are captured by default; volumes only the ones
  named in `selection.persistent_volume_claims`, so protecting a stack does
  not start copying every claim in its namespaces. A file that omits the block
  leaves protection exactly as it was - the apply dialect can no longer
  unprotect a stack by not knowing about it - while `backup: {enabled: false}`
  removes it deliberately, and `selection.databases: false` is refused unless
  `selection.confirm_exclude_databases: true` acknowledges that the stack's
  restore points will carry no database contents. `ankra cluster addons
  settings get <addon>` is the old `settings <addon>` (which still works), and
  `settings set <addon>` changes one field at a time - including the add-on's
  `--backup-*` override of its stack's policy - instead of resending a whole
  settings document. Closed beta: requires the **backups** feature and
  cluster#3072 on the platform.

- **`ankra registry robots` creates, lists, rotates and revokes robot
  accounts on the organisation's Ankra registry project.** Ankra minted
  every registry login itself - the organisation's ci and pull robots, one
  push robot per application - and a login for CI you run outside Ankra, a
  laptop pushing an image by hand, or a cluster Ankra does not manage had
  to be asked for. `robots create <name> [--scope push|pull]
  [--description ...]` mints one and prints its secret exactly once, with
  the `docker login` command that uses it (`-o json` carries it as
  `secret`); the login is stored as the managed credential
  `ankra-harbor-robot-<name>` so clusters and applications can reference
  it. `robots list` and `robots get` never show a secret, `robots rotate`
  asks first and then mints a new one and invalidates the old,
  `robots delete` asks first and removes the robot from the registry and
  the credential in one step (`--yes` skips either prompt for scripts).
  An unknown `--scope` is refused before any request. Requires
  cluster#3058 on the platform.
- **`ankra pipeline get` says what a queued run is waiting for.** A run that
  has not started now prints a `Waiting:` line under `Queued:` naming the
  reason the platform derived - the run holding its concurrency group, the
  organisation's run cap, its own step cap, a cluster whose agent runs no
  pipeline-step workers (with the `ankra cluster agent ci set --workers N
  --cluster <name>` command that fixes it), or simply busy workers. Until now
  the only answer any surface gave was how long the run had been queued for,
  which is the one thing the reader could already see. A server that could not
  work the reason out says so on the same line rather than printing nothing,
  and a server older than the fields prints no line at all.

### Changed

- **`ankra pipeline run` no longer needs `--sha` outside a checkout, and never
  takes the commit from another repository's checkout.** Typed in a checkout
  of repository A, `pipeline run --application B` used to read A's HEAD and
  dispatch it as B's commit, and a named `--ref` with no `--sha` was refused
  as "--sha is required" (PLA-863). The working directory's HEAD is now used
  only when the checkout is the repository the selected application builds;
  in every other case - a `--repository` id, a `--ref` on its own, no
  checkout at all - the dispatch goes out without a commit and Ankra reads
  the tip of the ref, or of the repository's default branch, from the
  repository's host at dispatch. stderr says which commit source was used.
  A script that relied on the old refusal to catch a missing `--sha` now
  gets a run at the tip of the default branch instead.

### Fixed

- **`ankra cluster stacks list` no longer renders an application-backed stack
  as empty.** A stack deployed from an Ankra application is often nothing but
  application members, and the CLI only ever counted manifests and addons - so
  such a stack showed `Manifests 0 / Addons 0`, the detail view listed no
  members at all, and `-o json` dropped the applications the API had already
  returned. The table gains an Applications column, the detail view counts and
  lists application members with their namespace, state, parent edges and the
  `<application-id>:<version>` they deploy, and the structured output carries
  them. Anyone who read the old output reasonably concluded the stack was
  empty, or that cloning it had produced nothing.
- **`ankra migrate up` without `--stack` deploys under the source's own
  name again.** v0.17.0-rc0 named the stack after the source directory
  whenever `--stack` was not given, so a compose project with its own
  `name:` migrated on v0.16 was re-deployed as a second stack beside the
  first, and a module that returned several stacks had the restore
  registered against a stack that did not exist. The default is once more
  the name the module gives the source - the compose project name - with
  the directory's name only for a module that names nothing; the namespace
  keeps defaulting to the directory's name, where earlier migrations put the
  workloads. `--stack` still names both.
- **`ankra cluster aws create|preflight` without `--bastion-allowed-ips` no
  longer fails with a 422.** The flag became optional in v0.17.0-rc0, but an
  unset flag reached the platform as `null`, which it refuses as "not a
  list"; only an empty list means its default of open to everyone. The
  omitted flag now sends `[]`, so the documented default works.
- **`ankra cluster deprovision --force` on an AWS cluster no longer warns
  that `--force` has no effect.** The AWS lane forwards it and deletes the
  leftover volumes and load balancers like the other cloud lanes; the
  warning, printed right before the destructive confirmation, said the
  opposite.
- **A typo in a stack's `backup:` block no longer unprotects the stack.**
  `ankra cluster apply` read `backup: {enable: true, vault: prod}` as a
  block with `enabled` unset and sent it as `enabled: false`, which the
  platform honours as a deliberate removal. A key the dialect does not read
  - in `backup`, `backup.retention` or `backup.selection` - is now refused
  with the file's own vocabulary before anything is sent.
- **`ankra cluster addons settings set --backup-schedule` (or a retention
  flag) alone no longer switches the add-on's backup off.** On an add-on
  with no override yet, the block those flags created started with
  `enabled: false`, so the command's own example stopped capturing the
  add-on it meant to capture more often. A block created by a schedule or
  retention flag starts enabled; `--backup-enabled=false` still turns it off.
- **`ankra cluster stacks restore-points restore` and `stacks protect`
  check `-o` before they write.** A mistyped output format was discovered
  after the restore had been dispatched - the stack's volumes already being
  removed, the run id never printed, the command exiting 2 as if nothing had
  happened. Both commands now refuse a bad `-o` before any request.
- **`cluster addons upgrade`, `cluster manifests upgrade` and `cluster encrypt
  manifest|addon` keep a hand-placed `from_file`.** The three cleared the
  exported `from_file` before their partial-stack update, which moved the
  values to the default GitOps path and left the old file behind, and the
  addon dry-run announced the reference as replaced (PLA-863). The pointer
  now travels with the update, and the dry-run notice names the file the
  values land in.
- **A converted database no longer crashloops on a block volume.** A compose
  volume on `/var/lib/postgresql/data` or `/var/lib/mysql` became a claim
  mounted at exactly that path, and every ext4 block volume - Hetzner,
  UpCloud, DigitalOcean and the rest - carries a `lost+found` directory at
  its root, so postgres's initdb refused to initialise into it and the pod
  crashlooped until `ankra migrate up` ran out its `--timeout`. The claim of
  a postgres, mysql or mariadb workload is now mounted with `subPath: data`:
  the path inside the container is unchanged and the engine gets the empty
  directory it expects. The conversion warns which mount it adjusted, and a
  source that already writes below the mount - `PGDATA` or `--datadir` set to
  a subdirectory - is left exactly as it was. A stack converted before this
  change holds its data at the volume root: re-converting moves the data
  directory one level down, so re-run the restore (`ankra migrate up` does it
  for you) rather than expecting the running database to find it.
- **`ankra migrate up --stack <name>` names the stack it deploys.** The plan
  announced the name and the namespace honoured it, but the conversion named
  the stack after the source directory, and that was the name the stack
  landed under. The name asked for is now the one written into `cluster.yaml`,
  applied to the cluster, recorded on the data import and printed in the
  summary. `ankra migrate convert` takes the same `--stack` flag, separate
  from `--cluster-name`, and external modules receive it as `stack_name` in
  the convert request.

## v0.17.0-rc0 — 2026-09-14

Opens the v0.17.0 line. The headline is `ankra cluster aws`: self-managed
k3s or kubeadm clusters on plain EC2 instances, with the network Ankra builds
or one you adopt. Alongside it, `ankra cluster mesh up` takes a set of
clusters into one Cilium mesh in a single command and `make-ready --pod-cidr`
moves a colliding UpCloud cluster onto a fresh pod range, `ankra org ai-review
related-repos` states which repositories an AI review may read,
`stack-profiles adopt` tracks a stack the cluster already runs, and
`pipeline get` reads a failed run truthfully: its error class, the command
that approves the right definition, and no spinner on a finished run.

### Added

- **`ankra security policy-mode off`** uninstalls the Kyverno policy engine
  from a cluster whose control planes cannot afford its admission webhook
  and reports controller. Native pod security keeps observing in audit, the
  change is committed to GitOps like the other modes, and `audit` or
  `enforce` afterwards do not reinstall the engine (it is the opt-in
  policy-engine profile). Always confirms; `--yes` skips the prompt.
- **`ankra cluster mesh up` takes a set of clusters to one mesh in a single
  command.** `up <mesh> <cluster>...` reads their readiness, runs `make-ready`
  on every cluster that only lacks its network identity or the overlay, joins
  every cluster that is ready, creates the mesh when none of that name exists,
  and keeps passing until every member reports ready or `--wait` runs out.
  `--plan` prints what one pass would do and changes nothing. A cluster whose
  pod range overlaps another member's is only moved with `--renumber-pods`,
  and then only the colliding clusters after the first in your argument
  order - the first keeps its range. Re-running is safe: members are skipped
  and a make-ready re-arms a cluster whose nodes did not converge.
  (ankra-p6xof)
- **`ankra cluster mesh make-ready --pod-cidr auto|<cidr>` moves an UpCloud
  cluster onto a fresh pod range.** Two clusters built before the overlay both
  run the kubeadm default pod range, and a mesh needs disjoint pod ranges, so
  the platform now refuses the second make-ready by name instead of failing
  on a constraint. `--pod-cidr auto` draws the first free range from the
  organisation's pool when the current one collides; a CIDR records that range.
  Every node of the cluster is drained and re-registered once, one node at a
  time, and the result says the range it recorded and whether it moved. The
  `readiness` help no longer claims the identity and the network mode need a
  rebuild. (ankra-p6xof)
- **`ankra stack-profiles adopt` tracks a stack the cluster already runs as a
  deployment of a profile.** `create --stack` and `save-version --stack`
  snapshot a live stack into a profile but register no deployment for it, so
  `deployments` listed nothing and `rollout` had no target. `adopt <profile>
  --stack <name> --cluster <cluster> [--version N]` writes the missing
  deployment record and nothing else on the cluster, then prints loudly what
  the next rollout would remove: every member the cluster runs that the
  version omits. A rollout replaces the stack with exactly what the version
  lists, so adopt at a version that carries them (`--version`) or publish one
  that does before rolling the deployment out.
  Needs a platform that serves the adoption route. (ankra-zcu9z, PLA-847)

- **`ankra org ai-review related-repos` states which repositories an AI code
  review may also read.** Applications installed on the same cluster are
  related with no configuration; these commands cover the relationships a
  deploy graph cannot know about, such as a client and the API it calls.
  `list` shows the relationships stated under a GitHub App installation,
  `add <repository> <related-repository>` relates two repositories, and
  `remove` takes either a relationship's ID or its two repositories in either
  order. `--credential` names the GitHub App credential whose installation the
  relationships belong to, and can be left out when the organisation has
  exactly one. Both repositories must be ones that installation can reach: a
  pair it cannot is refused rather than stored. Adding and removing require
  organisation admin. (ankra-zs1xm.16)
- **`ankra bucket create|list|get|delete` manages object storage buckets Ankra
  creates on your own provider credentials.** Until now a bucket for anything
  that was not a backup vault - a container registry, application storage -
  had to be made by hand in a provider console. `ankra bucket create <name>`
  creates one on a Hetzner, Scaleway, DigitalOcean or UpCloud credential,
  defaulting the credential to the only one that fits and the region to the
  provider's usual one; `--wait` blocks until the bucket is ready. Ankra keeps
  the access keys and never prints them. Hetzner's Cloud API cannot mint
  Object Storage keys, so store the pair on the Hetzner credential once, or
  pass `--access-key-id` and type the secret at the hidden prompt.
  `ankra bucket delete` stops managing the bucket and leaves it and its
  objects on the provider; `--destroy-provider-resources` empties and deletes
  it, after a prompt that names the provider-side bucket. (ankra-93ve0.5)

- **`ankra cluster aws` builds self-managed k3s (or kubeadm) clusters on EC2**
  (ankra-rtpno.13). This is not EKS: Ankra installs Kubernetes on plain
  instances. By default it creates the whole network too - `create` needs
  only `--name`, `--credential-id`, `--ssh-key-credential-id`, `--region`
  and `--bastion-allowed-ips`, and the platform builds a VPC from
  `--network-ip-range` (default `10.0.0.0/16`) across `--availability-zones`
  (default: one zone, or three when the control plane has 3+ nodes) with an
  internet gateway, route tables and the nodes' egress: `--egress-mode
  nat_gateway` (the default; `--nat-gateway-single-zone` keeps it to one
  gateway) or `bastion_nat`. The created network is Ankra's and is deleted
  with the cluster. Pass `--vpc-id` with `--node-subnet-ids` and
  `--bastion-subnet-id` to adopt a VPC you already own instead: nothing is
  created or deleted there, egress is detected from the subnets' route
  tables or pinned with `--egress-mode existing|bastion_nat`, and the
  created-network flags are refused. The CLI checks the split before
  sending: a `--vpc-id` without its subnets, subnets without a `--vpc-id`,
  or an egress mode that belongs to the other network mode are refused
  naming the flag. `preflight` reports the network ownership, the zones the
  network will span and the resolved egress mode before anything is built.
  The group carries the same day-2 verbs as the
  other providers - `stop`, `start`, `deprovision` (with a confirmation
  prompt), `workers`, `k8s-version`, `access-info`, `control-plane`, `nodes`
  and `bastion` - plus the catalogs that answer the create flags: `regions`,
  `instance-types`, `vpcs`, `subnets`, `availability-zones`, `images` and
  `pricing`. The provider-agnostic `ankra cluster scale|upgrade|node-group|
  ssh-keys|deprovision|power-schedules` commands detect an AWS cluster like
  any other. The catalogs answer with the shapes the platform ships: a price
  the pricing API did not publish renders as `-`, never as 0, a VPC's DHCP
  domain is shown as the domain, `(none)` or `?` (unreadable), and a subnet
  lists its egress kind and how many foreign instances it carries, with `-`
  when they could not be counted. `ankra credentials aws` connects the AWS
  credential too: `onboarding --scope cost|provisioning|self_managed` prints
  the external id and CloudFormation launch-stack URL for a role,
  `create-role` registers the role the stack created, `create-keys`
  registers an access key pair (the secret is prompted for, masked, or read
  from stdin - never a flag), and `list` shows the ids.

### Changed

- **`ankra cluster aws create` and `preflight` no longer require `--bastion-allowed-ips`.**
  Omitted, the bastion's SSH port is open to everyone (`0.0.0.0/0`): access is
  key-only, password login is off and sshd is rate-limited on the host, the
  same posture as the other providers' bastions. `0.0.0.0/0` is also accepted
  when given. Name your own CIDRs to restrict it; `preflight` reports the
  exposure as `bastion_ssh_exposure` either way. (ankra-rtpno)

- **`ankra org ci-settings get` says whether Ankra has granted the build
  lane.** A build fallback of `platform_builders` only reaches Ankra's
  builders when Ankra has also granted the organisation the platform-builders
  capability, and until now nothing you could run showed that grant. The
  command now prints `Platform builds enabled: yes` or `no` (and
  `platform_builds_enabled` in `-o json`), and when the answer is `no` it says
  the grant is missing rather than the setting. Against a platform too old to
  report the grant, it keeps the previous caveat and adds that
  `ankra application build list` answering 404 means the capability is off.
  (PLA-850)

### Fixed

- **`ankra cluster node-group list` shows how many workers actually joined
  next to the recorded count.** A worker record can stay on the books with no
  Kubernetes node behind it, and the count alone hid that. `joined=N` now
  appears whenever it differs from `count`, and a second line names every
  counted worker with no registered node; a worker still creating lowers
  `joined` without being named. `-o json` carries `joined_count` and
  `unregistered_workers` as served, and an older platform renders as before.
  The provider-specific `node-group list` verbs do the same. (ankra-a56o8.1,
  PLA-853)
- **`ankra cluster aws deprovision --force` reaches the API.** The generic
  `cluster deprovision --force` never sent the force flag for an AWS cluster,
  so a stalled deprovision stayed stalled; the AWS verb now carries `--force`
  and the generic one forwards it. (ankra-rtpno.24)

- **`ankra pipeline get` and `pipeline list` no longer paint a finished run
  with the in-progress spinner.** A concluded run or step used to render
  every outcome but `success` and `cancelled` as `⟳ failure`, `⟳ infra_error`,
  `⟳ skipped` - the same glyph as a running one - so a failed run read as
  still working. Each state now has its own glyph: `⟳` only for queued,
  pending and running, `✓ success`, `✗ failure` / `✗ timed_out` /
  `✗ infra_error` in red, `⊘ cancelled` and `○ skipped` dimmed, `○ blocked`
  for a step waiting on its dependencies. `pipeline get --help` now documents
  the `status` / `outcome` split in `-o json` - `status` is the lifecycle
  (`queued`, `running`, `concluded`; steps also `blocked`, `pending`) and
  `outcome` is the verdict, set only once `status` is `concluded` (`success`,
  `failure`, `cancelled`, `timed_out`, `skipped`, `infra_error`) - and the
  `authority_state` values `approved`, `unapproved`, `changed_on_head` and
  null. (PLA-856, support #1178)
- **`ankra pipeline get` on a run that is not approved prints the approve
  command for the right definition.** The Authority block used to show only
  `authority_definition_id`, the already-trusted definition the run executed,
  next to a note about approving - and `ankra pipeline definitions approve`
  refuses that id. It now prints
  `ankra pipeline definitions approve <approve_definition_id>`, the
  repository's current default-branch definition as the API reports it, marks
  the trusted definition as not the one to approve, and says when no
  approvable definition was reported. An approval applies to runs planned
  after it. `pipeline definitions --help` no longer points at
  `authority_definition_id`. Needs an Ankra API that reports
  `approve_definition_id`. (ankra-erdtu, PLA-855, support #1177)

- **A platform build that fails as `build_unknown` now says whose failure it
  is.** Ankra's builders report `build_unknown` when a build ran and failed in
  a way the builder could not classify, where they used to report `capacity`.
  The CLI did not know the class, so `ankra application build start --wait`
  and the build step of `ankra application ship` printed a bare "the build
  failed", which read as your repository's fault. They now say the build ran
  and failed unclassified, and that its message - the end of the build's
  output - is the only copy Ankra keeps, so it belongs in the report.
  `ankra application build get --help` lists the class with the others.

- **`ankra pipeline get` now names a failed run's error class.** The class the
  server records - `step_failed` for your own build script, `image_gate_blocked`
  for the gate, `registry_push_failed` for an image registry that refused the
  push, `platform_build_infra` and `build_runtime_confined` for Ankra's own
  build lane - was carried on the wire and shown only under `-o json`, so a run
  read the way runs are read showed the message alone. It is now a `Class:`
  line above `Error:`, and `--wait` and `--exit-code` carry it in the error
  they exit with ("run #98 concluded infra_error (registry_push_failed): ...").
  This is what tells you at a glance that a build reached your registry and was
  turned away, rather than failing in your Dockerfile.

## v0.16.1 — 2026-09-13

Adds `ankra ai lanes`, the terminal side of the new per-function AI model
settings, and makes `ankra application add` say which registry an application
will publish to when you did not declare one.

### Added

- **`ankra ai lanes` chooses the model each AI function runs on.** Deploy
  analysis, troubleshooting, CI/CD generation, stack README generation and AI
  code review each run on a lane that follows its default tier in the model
  catalog. `list` shows every lane with its selection and the model it runs
  on, and labels a selection that no longer resolves. `set <lane> <model>`
  takes a catalog key or an exact OpenRouter model id, and `clear <lane>`
  returns a lane to its default tier. A change the platform's answer does not
  confirm, or a selection that does not resolve, exits non-zero instead of
  reporting success. Changing a lane requires organisation admin. (#296)

### Changed

- **`ankra application add` says which registry the application will publish
  to.** With no `--registry-url` it now prints the organisation's Ankra
  registry it defaulted to and the flag that overrides it. When other
  applications of the organisation publish somewhere else, it also names their
  registry hosts and the command that declares one here, while a correction is
  still cheap. (PLA-825)

## v0.16.0 — 2026-09-12

Promotes the v0.16.0 line to stable. The headline is that automation can wait
on a pipeline run it did not start: `ankra pipeline get` gains `--wait`,
`--watch` and `--exit-code`, and they work on the push and pull request runs a
webhook creates, which no `--wait` reached before. A run can also be addressed
by the commit a CI job knows rather than by a run id it cannot know in advance.
Alongside it, everything rc0 through rc2 carried - stack profiles across a
fleet (`apply --cluster`, a `deployments` table, a decoded `diff`, `rollout`),
`cluster operations list --attention`, `cluster apply --cluster` targeting the
cluster you name, `helm credentials` accepting the id its own listing prints -
and, new in this release, every cluster-scoped command accepting a cluster's
name where it previously accepted only its id.

### Added

- **`ankra pipeline get` waits on, and watches, runs you did not dispatch.**
  `run --wait` and `rerun --wait` only ever waited on the run they had just
  started, but most runs are started by a push or pull request webhook.
  `get <run> --wait` now blocks until any run concludes and prints its final
  detail, and `get --watch` prints each run and step state change as it
  happens until the run concludes - with `-o json`, one JSON object per line,
  so an agent can react the moment a step fails instead of polling
  `pipeline list` in a loop of its own.
- **A run can be picked by what you know about it instead of its id.**
  `ankra pipeline get --head-sha <sha> --trigger pull_request --latest` takes
  the newest matching run (`--branch` narrows it too, and `--latest` on its
  own is the pipeline's newest run); several matches without `--latest` are
  listed rather than guessed between. Under `--wait` or `--watch` a run that
  has not appeared yet is waited for, since the webhook that creates it can
  land a moment after a CI job asks.
- **`pipeline get --exit-code`, and `--timeout` on every wait.** `--exit-code`
  exits 1 when the run concluded without succeeding and 5 while it has not
  concluded, so a script can branch on the exit status instead of parsing
  `outcome`; `--wait` and `--watch` behave the same way. A plain `get` still
  exits 0 whatever the outcome. `--timeout` on `get`, `run` and `rerun`
  bounds a wait and exits 5 when it runs out, and a wait now rides out about a
  minute of the platform being unreachable instead of reporting one failed
  read the way it reports a failed run.

### Fixed

- **`pipeline logs` prints the output of steps a current agent ran.** The
  agent writes each line to the dedicated pipeline log stream without the
  event type the CLI filtered on, so a live tail or a replayed log printed
  nothing at all for those steps.
- **`pipeline logs` on a running step stops once the step concludes.** The
  platform holds a live log connection open after its step ends, and the
  command waited on it indefinitely; it now notices the conclusion itself.
- **`pipeline logs` on a step whose log is still being archived waits for it
  instead of exiting 0 with no log.** It waits up to a minute for the upload,
  then replays the platform's retained log stream, and exits 5 only when
  neither copy can be read.
- **`pipeline run --wait -o json` and `rerun --wait -o json` exit non-zero
  when the run did not succeed**, as the human-readable form always did.
- **Every cluster-scoped command now takes the cluster's name as well as its
  id.** The three `ankra cluster playground` verbs learned this in #239, but
  they were the only group: the other 103 commands - `cluster` bastion,
  managed, mesh, node-group, nodes, scale, ssh-keys and upgrade,
  `control-plane`, and every provider lane (DigitalOcean, Hetzner, OVH,
  UpCloud, Scaleway, Proxmox VE, HPE Morpheus) - forwarded a name verbatim,
  where it reached the route as a non-UUID path segment and came back as a
  bare 404 or a `uuid_parsing` 422 with nothing to say an id was expected. A
  cluster id still passes straight through without the extra lookup, an
  unknown name is refused before the request, and a destructive prompt names
  what you typed alongside the id it resolved to.
- **Name lookup no longer picks one of two clusters whose names differ only by
  case.** A name typed exactly as the cluster carries it wins immediately;
  otherwise a single case-insensitive match resolves and several are refused
  naming both clusters and both ids. This is the resolver the stacks,
  security, cost and validate commands already shared, so they gain it too.
- **A cluster name that is 36 characters long with four dashes is looked up
  rather than forwarded as an id.** The lookup's own shape test was that loose
  while the caller's was a strict UUID, so names of that shape fell into the
  gap and answered with the opaque error this release removes everywhere else.
- **A name beyond the lookup's 5000-cluster paging cap is no longer reported
  as "not found".** A truncated listing was being presented as a verified
  absence; the error now says the name was not among the first 5000 and to
  pass the cluster id instead.
- **An unresolved cluster NAME now exits 3, like an unresolved id.** The
  exit codes are part of the CLI's scripting contract, and not-found is the
  one scripts treat as idempotent success. With names accepted everywhere, a
  teardown written as `ankra cluster hetzner deprovision "$C" || [ $? -eq 3 ]`
  would have stopped being idempotent the moment `$C` became a name. An
  ambiguous name exits 2 (a bad argument) and a truncated listing keeps the
  generic failure code, because neither is a verified absence.
- **`ankra cluster scaleway deprovision` now asks before permanently deleting
  a cluster**, as the Hetzner, DigitalOcean, OVH and UpCloud deprovisions
  already did. It was the only one without a prompt; until this release the
  36-character cluster id was the de facto confirmation, and accepting a
  short name removes that. `--yes` skips it for scripts.

## v0.16.0-rc2 — 2026-09-11

Closes the gap rc1 left open: `stack-profiles rollout` now updates each
deployed stack through the profile's own lane, so the fleet view follows the
rollout instead of reporting the previous version forever. Also `cluster
apply --cluster` finally targets the cluster you name.

### Changed

- **`ankra stack-profiles rollout` updates the deployed stacks in place and the
  fleet view follows.** The platform's from-profile request now takes
  `upgrade_existing` (Ankra platform 2026-09-11): the stack that deployment
  already runs is replaced with the chosen version, in place, and the
  deployment is recorded at that version. rc1's rollout exported the version
  and applied it with the cluster apply lane, which updated the stack but
  left `deployments` and the portal's "behind vN" badge on the old version.
  rollout uses the platform lane by default, carries each deployment's
  recorded non-secret inputs forward with `--set`, `--set-file` and
  `--set-env` layered over them (the same flags as apply), and reports the
  operation id and job count per target. A platform that predates the flag
  answers with a renamed, undeployed draft; rollout recognises that, removes
  the draft it just caused, skips the remaining targets and points at
  `--via-apply`, which keeps the export-and-apply path for such platforms.
  `--wait` applies to `--via-apply` only.

### Fixed

- **`ankra cluster apply --cluster` targets the cluster you name.** The flag
  was read by nothing: the target came only from the file's `metadata.name`,
  so a document written for another cluster, or exported from a stack
  profile (where that name is the profile's), imported a new cluster under
  that name. With the flag set the cluster is resolved by name or id and its
  name becomes the target; when it differs from `metadata.name` the
  substitution is printed, also under `--dry-run`, and an unknown cluster
  fails before anything is sent.

## v0.16.0-rc1 — 2026-09-11

Opens the v0.16.0 line properly (rc0 carried only the v0.15.1 fix). The
headline is fleet work with stack profiles from the terminal: apply a profile
to several clusters in one command, see the whole fleet as a table with what
is behind, read a real diff of what changed between two versions, and roll a
version out to every cluster that runs it, in place. Alongside it,
`cluster operations list` shows whether a failed execution still needs
someone, and `helm credentials` accepts the id its own listing prints.

### Added

- **One profile, every cluster: `ankra stack-profiles rollout`.** Updating the
  stacks a profile had been deployed to meant exporting the version, editing
  the document's cluster name for each target and running `cluster apply` in
  a loop. `ankra stack-profiles rollout <profile> --all` (or `--cluster`,
  repeatable) does that itself: the version - the current one, or
  `--version` - is exported, addressed to each cluster and to the stack name
  that deployment already uses, and applied the way `cluster apply` applies a
  file, so the same stack is updated in place and Kubernetes rolls the
  workloads. `--outdated` touches only the deployments behind that version,
  `--dry-run` lists what would change, `--wait` waits for each configuration
  write, and `-o json` reports every target with its status. A cluster that
  does not run the profile is refused rather than silently given a first
  deployment, and a profile version that exports more than one stack is
  refused rather than applied under the wrong names. (In rc1 the fleet view
  kept naming the previous version after a rollout; rc2 fixes that.)

- **`ankra stack-profiles apply --cluster` repeats.** The same version and
  bindings go to every cluster named in one command; a cluster that fails
  does not stop the rest, a summary table (or a JSON array) reports each one,
  and the exit code reports any failure. One `--cluster` behaves exactly as
  before.

- **`ankra stack-profiles deployments` is a table.** Cluster, stack, state,
  the profile version each runs and whether a newer one is available, with
  a header line (`Current version v2 · 4 deployments across 4 clusters · 4
  behind v2`) instead of the raw records; `--outdated` keeps only the ones
  behind, and `-o json` still returns the records for scripts.

- **`ankra stack-profiles diff` shows what actually changed.** The default
  output is a unified diff of every manifest and add-on values file that
  differs between the two versions, decoded, the way `diff -u` prints it;
  a resource only one version has is printed whole. `-o json` keeps the
  platform's per-resource change list.

- **`ankra cluster operations list` says whether a failed execution still
  needs you.** The platform now derives an attention state on every
  execution: open while a failed, critical or cancelled run still needs a
  person, resolved once every resource its failed steps targeted has
  recovered (a later run on the same resource succeeded, the resource is up,
  or it is gone). The listing gains an Attention column beside Status
  (`open`, or `resolved by <execution id>`), the detail view prints the same
  line, and `--attention open|resolved` filters server-side, so a
  needs-attention listing and its count exclude what a later run already
  cleared (PLA-840). Older platforms omit the field; the column stays empty
  there.

### Fixed

- **`ankra helm credentials get|update|delete` accept the id that `list`
  prints.** The listing leads with an ID column, but the platform addresses a
  credential by name, so the obvious next command - `helm credentials get
  <id>` - answered a bare `404 Not Found` that read as "credentials are
  write-only" (reported by a customer, PLA-825). A canonical uuid is now
  looked up in the listing and the credential's name is used; a name still
  goes straight through. An id the listing does not hold exits 3 and points
  at `ankra helm credentials list`, the same way a missing name does.

## v0.15.2 — 2026-09-10

### Added

- **`ankra cluster operations list --include-internal` shows the platform's own
  maintenance executions.** The default listing hides them, so a commit in the
  cluster repository authored by the Ankra Reconciler ("Sync cluster state from
  Ankra") had no execution the CLI could name. With the flag the GitOps
  reconcile snapshot push and the other internal executions are listed
  alongside your own, with the same columns and `-o json`/`yaml` output, so the
  execution behind a repository commit or a re-encrypted file can be found from
  the terminal. The default stays unchanged.

### Fixed

- **`ankra cluster deprovision` now works on a Scaleway cluster.** Scaleway was
  missing from every cloud-provider list behind the command, so a Scaleway
  cluster fell through to the generic imported lane, which the platform
  refuses for cloud clusters: the command printed `Deprovisioning cluster: X`
  and then failed with `409: This cluster is a scaleway cloud cluster. Use
  DELETE /api/v1/clusters/scaleway/{cluster_id}...`, and you had to fall back
  to `ankra scaleway cluster deprovision <id>`. The confirmation prompt also
  omitted the warning the other providers show, that the cluster record itself
  is deleted and cannot be provisioned again. Both are fixed. Nothing was
  silently left running: the platform has refused that route for Scaleway
  since 2026-08-19, so the teardown either ran through the provider command or
  visibly failed.

### Added

- **A Claude Design export becomes a deployable application in one command.** `ankra application import claude-design <path>` takes what you exported from claude.ai/design - a directory of `<Name>.dc.html` artboards with `canvas.json` and images, a zip of it, one artboard, or a saved canvas page - and has Ankra convert it into a static site, create a GitHub repository under your GitHub credential (`--credential`, `--owner`), commit it with a Dockerfile and register the application, so the setup pull request, build and deploy follow as for any other application. `--repository`, `--visibility` and `--source-url` shape the repository; `--wait` follows the analysis to the setup pull request; `-o json` returns the pages and any warnings. Artboards that depend on the Claude Design runtime are kept as authored and reported, and re-running the same import registers the same repository without a second commit. The lane ships behind the `claude_design_import` organisation feature flag: while it is off the command explains that and exits 3, so ask Ankra support to enable it for your organisation.

### Fixed

- **`ankra support attach` no longer refuses a valid image with
  "Unsupported attachment type".** Every upload was rejected whatever the
  file held, a verified PNG included: the platform admits a support
  attachment on the multipart part's own `Content-Type` header, checked
  against an allowlist of PNG, JPEG, WebP and GIF, and the client built that
  part with `CreateFormFile`, which the Go standard library hardcodes to
  `application/octet-stream`. The answer was HTTP 415. The part now carries
  the type read off the file's own bytes, so PNG, JPEG, GIF and WebP
  attachments are accepted. A file whose bytes the sniffer cannot place is
  still sent with whatever they suggest, so the platform's own 415 and its
  allowlist message reach you unchanged rather than a client-side copy of
  the rule.

## v0.15.1 — 2026-09-09

### Fixed

- **`ankra cluster apply` no longer drops a manifest's `force` and
  `auto_remediate` flags.** The `manifests[]` entry on the wire said nothing
  about either key: a file that set `force: true` on a CRD manifest applied
  fine, then the platform stored false and exported `force: false` back into
  the GitOps cluster file on the next sync, undoing a change that had been
  made through Git minutes before. Both keys are now read and always sent,
  following the same rule as the cluster file itself: apply is declarative,
  so a key that is absent or null means false. A value that is not a boolean
  (`force: "true"`) is refused with an error naming the key rather than
  treated as off. Partial updates (`manifests update`, `manifests create`,
  `cluster encrypt`) and `cluster clone` are unchanged and keep a stored flag
  as it is.

## v0.16.0-rc0 — 2026-09-09

Pre-release cut before the change above was reclassified as a fix. Carries
exactly the v0.15.1 fix and nothing else; stable users get it from v0.15.1.

## v0.15.0 — 2026-09-08

Promotes v0.15.0-rc0 through rc6. The headline is Ankra Pipelines from the
terminal: `ankra pipeline` covers the whole lifecycle - repositories,
definitions and their approval gate, runs, validate with the egress tier each
step needs, findings, artifacts, and logs that follow a step that has not
started yet, replay what a running one printed, and read the attempt a retried
step actually used. Alongside it the Security Center is now complete in the
terminal: `security sbom` with licence-risk grading, per-component and
per-image views, SBOM export and per-image CVEs, `security stacks`, `stack`,
`pod` and `namespaces`, and `security history` and `report-schedule` for how a
cluster's posture moves and who gets told about it. Around those:
`ankra cluster patch` corrects one field on a live object without kubectl,
`ankra chat` runs on the durable sessions API and shows what its tools are
doing, `stack-profiles import --as-draft` and `contents`,
`cluster manifests create`, `org ci-settings`, `cluster agent ci`,
`alerts ingest-credentials`, and `application ship`. The rc sections below
carry the full detail.

### Added

- **`ankra application add --wait` follows the analysis and prints the setup
  pull request.** `ankra application add .` ended on "Ankra is now analyzing
  the repository" and left no way to know when that finished or where the
  setup pull request went, short of refreshing the portal. `--wait` reports
  creation progress as it changes, prints the setup pull request's URL when
  the analysis completes, and fails the command with the platform's own reason
  when it does not. A wait that runs out says the analysis is still running
  rather than claiming it failed, and names the command that checks it.
  Progress goes to stderr, so a structured run's stdout stays exactly what a
  caller can parse; `application ship` carries the flag too.

### Fixed

- **`ankra cluster encrypt manifest|addon` seals every key the resource
  declares, not just `--key`.** A manifest or addon that already declared
  other `encrypted_paths` could not be encrypted at all in cluster mode: the
  platform stores a declared value as plaintext until the next GitOps push
  seals it, so sealing only the requested key handed back a SOPS document with
  plaintext under the other declared paths - the shape the platform's
  store-time guard refuses, because it is the one that leaks a secret into
  git. The command reported it as `update stack failed: status 500, body:
  Internal Server Error`. Both modes now send the encrypt route the union of
  the requested keys and the declared paths, deduplicated by key name, and say
  which the declaration added; only the requested keys are verified
  afterwards. File mode had the same defect by a different route, since
  `ankra cluster decrypt` deliberately leaves `encrypted_paths` declared when
  it writes the plaintext document back.
- **A refused stack write is no longer reported as a failed git push.** Seven
  different refusals answer HTTP 422 on the stack-write routes and only one is
  a push failure; the SOPS store guards, spec validation, the secret-slot
  pre-flight, a circular dependency and a rejected name are all refused before
  the database write and before git is touched at all. Every one of them was
  prefixed `git push failed:`, sending you to look at GitOps credentials for a
  save that never reached a repository. Only a refusal the platform marks
  `GIT_PUSH_FAILED` carries that prefix now; the rest surface as the sentence
  the platform wrote.

- **The `ankra-cicd` skill now answers "the merge produced no run" instead of
  leaving an assistant to invent a workflow.** Ankra Pipelines run on the
  cluster agent's own step scheduler, whose `ci_worker_count` default is 0, so
  a freshly imported cluster accepts a pipeline and runs nothing - with no
  error anywhere that says why. The skill had no branch for that symptom and
  never mentioned `ankra pipeline`, `ankra cluster agent ci` or the approval
  gate, so an assistant that met it read zero runs as "Ankra cannot build
  here" and hand-rolled a GitHub Actions workflow, forking the deploy contract
  away from the Semgrep and image scans, the chart publish and the managed
  registry auth. The skill now walks the three gates - workers, definition
  approval, dispatch - names the human-actor rule that stops an agent at
  approval, states outright that a second build is not a fallback, and covers
  the rootlesskit/AppArmor build wall and the `--build-fallback
  platform_builders` escape. `ankra-applications` §5 carries the same branch
  from the empty-`workflow-runs` side.

## v0.15.0-rc6 — 2026-09-08

### Added

- **`ankra security history --cluster <c> [--days N]` shows how a cluster's
  posture moved.** The daily snapshots the portal charts - findings by
  severity, what is actionable once dispositions apply, workloads and
  namespaces covered, the risk score - as a table oldest first, with the
  trend between the first and last snapshot. A day without a snapshot is
  absent, never zero; an empty window says the trend is unknown.
- **`ankra security report-schedule` manages the emailed security report.**
  The bare command shows a cluster's schedule (frequency, recipients,
  enabled, last sent, next due) or "not configured"; `set --frequency
  weekly|monthly --recipient <email>...` creates or replaces it (`--disabled`
  stores it paused); `send` queues one report now. Both writes confirm unless
  `--yes`. Needs the bearer twins from cluster#2789.
- **`ankra cluster patch <kind> <name> [name...]` corrects one field on a
  live object without kubectl.** The patch half of the kubernetes write lane
  that `cluster delete` opened: `--patch '<json or yaml>'` or `--patch-file
  <path>` is sent as a `--type strategic` (default), `merge` (RFC 7386) or
  `json` (RFC 6902) patch through the cluster's Ankra agent, after a `[y/N]`
  prompt naming the patch type and the object (`--yes` skips it, `--dry-run`
  reports without changing). A patch touches only the fields it names and
  does not go through server-side apply, so a value the API server defaulted
  on an older chart - a Service left at `ipFamilyPolicy: RequireDualStack` on
  a single-stack cluster - can be put right without taking the object over
  from Helm or deleting it. The kind takes the kubectl spellings and custom
  resources take `--group` and `--api-version`; a JSON patch that is not a
  list of operations, or a merge patch that is, is refused before anything
  reaches the cluster (exit 2). Per-object outcomes and exit codes match
  `cluster delete`: 0 patched, 3 not found, 1 refused.

## v0.15.0-rc5 — 2026-09-07

### Added

- **`ankra security sbom` grades every component's licence risk, and
  `--license-risk` filters on it.** `sbom` and `sbom image` show each
  component's tier - network copyleft, source-available, copyleft, weak
  copyleft, permissive or unknown - and take `--license-risk <tier>`
  (repeatable) to keep only the ones you are asking about; `sbom images` and
  the image detail summarise the obliging tiers per image ("2 network
  copyleft, 1 copyleft"), red for the two that reach the hosting service and
  yellow for plain copyleft. A licence question no longer means exporting the
  bill of materials and grepping it.
- **`ankra security sbom component <name> --version <v> --type <ecosystem>`
  follows one exact package to where it runs.** The row `sbom` shows was a
  dead end; the new read lists the images carrying that package, every
  workload container running those images (cluster, namespace, workload,
  container, image, last seen) and the clusters they run on, and says when a
  list was capped. `-o json` and `-o yaml` carry the full read, so "where is
  this vulnerable version actually deployed" is one command.
- **`ankra chat` shows what its tools are doing.** The session output
  rendered content, status, notices, proposals and errors but dropped the
  tool frames, so a long turn read as silent gaps between status lines and a
  failed tool never said why. Each tool call now prints one bracketed line
  when it starts (`[tool list_node_groups ...]`) and one when it settles
  (`[tool list_node_groups ok]`, or `[tool get_pods failed (transient): Agent
  timeout while fetching pods.]` carrying the platform's error class).
- **`ankra org ci-settings get|set` reads and changes the organisation's
  Ankra Pipelines settings.** The platform has served `GET/PUT
  /org/ci-settings` since the pipelines lane shipped and nothing in the CLI
  read it, so the two settings that decide whether a run can start at all -
  the pipeline cluster and the build fallback - were discoverable only by
  asking Ankra: a run that concluded `infra_error` naming the build fallback
  left no command that could show what the fallback was set to. `get` prints
  every setting the platform stores - the pipeline cluster, the build
  fallback, both parallelism limits, the image policy, the private egress
  allow-list, the artifact, cache and run-history retentions, the image gate
  and its unfixed-findings floor - says what an unchosen pipeline cluster
  costs, calls out a chosen cluster that has since been deleted, and reports
  when every value is still Ankra's own default; `-o json` is the whole
  record. `set` writes only the flags you pass, so raising one number cannot
  clear the image policy; `--cluster` takes a name or an id and an empty
  value clears it, `--allowed-image-prefix` and `--egress-allowed-cidr` are
  repeatable and replace their whole list, and `--ignore-unfixed=false` is a
  write while an untouched flag is not. Reading needs organisation
  membership, changing needs organisation admin: a member's attempt is
  refused with the platform's own sentence and exit code 7, the RBAC code,
  rather than the re-login code. Both act on the selected organisation, or on
  another you administer with the global `--org` flag.

- **The Security Center's remaining surfaces reach the terminal.** Until
  now the portal could acknowledge a finding, accept its risk, switch a
  compliance framework on, read a cluster's benchmark controls or its policy
  violations, and the CLI could not - `ankra security` stopped at the reads.
  `ankra security dispositions` lists the acknowledgements and accepted
  risks with their lifecycle (expiring, fix available, unmatched), `preview`
  shows a disposition's blast radius before anything is written, and
  `create`, `update` and `revoke` write it after a confirmation (`--yes` for
  scripts); `ankra security workloads` ranks scanned workloads by risk;
  `ankra security finding <id> --status resolved --cluster <c>` pages one
  finding's occurrences including the resolved ones the detail leaves out.
  `ankra security compliance` prints every cluster's benchmark totals,
  `compliance frameworks` the GDPR / ISO 27001 / SOC 2 / NIST CSF catalogue
  with `enable`, `disable` and a control-by-control `report --month`, and
  `compliance export` downloads the evidence report as CSV or JSON. Per
  cluster, `benchmarks` (with `benchmarks resources` for one failing
  control), `violations`, `network-exposure`, `policy-mode audit|enforce`,
  `enable-baseline` and `addon <name>` read and change what the cluster
  Security tab shows, and `ankra application security-versions` lists every
  published tag with its bill of materials, findings, where it runs and the
  licence verdict. A cluster whose agent is offline answers with the reason
  and a retry hint, never an empty report.
- **`ankra security findings` names both unsynced feeds.** It said the CISA
  catalog had not been synced but stayed silent about EPSS, so a missing
  exploitation probability could read as low. Both caveats print now, as
  they already did on `security sbom findings`.

- **`ankra security stacks --cluster <cluster>` breaks one cluster down by
  the stacks Ankra deployed on it.** One row per stack with its attribution
  status, scope, actionable and known-exploited findings and the
  bill-of-materials coverage of its containers, riskiest first, plus a closing
  "outside any stack" row for everything no stack owns, so the rows add up to
  the cluster. An unmatched stack is reported as such, never as clean.
- **`ankra security stack <name> --cluster <cluster>` is the whole path from
  an Ankra resource to a pod.** The stack's scope, findings, CISA KEV
  exposure and bill of materials, then every member (add-on or manifest) with
  the posture of the workloads it resolved to, then the Kubernetes workloads
  each member deploys with their pods, scan state, severe actionable findings
  and SBOM coverage. `ankra security pods --workload-kind/--workload-name`
  opens a workload's pods from there.
- **`ankra security pod <namespace> <pod> --cluster <cluster>` reads one pod
  container by container**: scan state, observed and severe actionable
  findings, CISA KEV exposure and whether each container's image has a bill
  of materials, with `sbom image` / `sbom findings` as the next step. A
  container the scanner has no report for is "not scanned", not clean.
- **`ankra pipeline validate` shows the egress tier each planned step
  resolved to.** A stage's network tier is decided from the stage, then the
  pipeline's defaults, then the tier its kind cannot work without - so a
  definition that names none anywhere still runs every step on a tier, and
  the only way to find out which was to dispatch the run and read the
  failure. The dry run now prints it alongside the stage and kind -
  `build (build, build, egress-https)` - and `-o json` carries it as
  `network` on each planned step. An Ankra older than the field sends no
  tier; the line then reads as it always did and the JSON leaves the key
  out, rather than either claiming the step runs with no egress - which is
  its own tier, `none`.

- **`ankra cluster manifests create` adds a manifest to an existing stack
  without touching anything else.** Until now nothing in the CLI could ADD a
  stack member: `manifests upgrade` edits one that already exists and
  `manifests delete` removes one, but the only way to introduce a new one was
  `ankra cluster apply`, which is declarative over the whole cluster and
  prunes every stack and addon the file does not mention. Adding one Secret
  to one stack therefore meant restating the entire cluster correctly or not
  doing it from the CLI at all, which on a production cluster is not a real
  choice. The new command sends only the new manifest through the same
  surgical partial-stack lane `manifests upgrade` already uses, so every
  other stack, addon and manifest is left exactly as it is. It takes
  `--stack`, content from `--from-file` or `--manifest -`, optional
  `--namespace`, repeatable `--parent name=...,kind=...` for deploy ordering,
  and `--encrypted-path`; SOPS-encrypted content has its encrypted keys
  detected automatically. A name that already exists is refused with the
  stack that owns it and a pointer to `manifests upgrade`, rather than
  silently replacing that manifest's content, and `--dry-run` prints the
  before/after without applying anything.

### Fixed

- **`ankra cluster playground destroy` asks before tearing down.** It was
  the one destructive verb that ran the moment you pressed enter - a
  mistyped id or the wrong selected organisation took the environment, and
  everything deployed in it, with no way back. It now prompts like
  `deprovision` does, naming the playground you passed; declining exits 4,
  and `--yes` skips the prompt for scripts. `status` and `destroy` also take
  `-o json|yaml`, so the poll loop the create hint tells you to run can read
  the phase without scraping the human text.

## v0.15.0-rc4 — 2026-09-07

### Fixed

- **`ankra pipeline logs --follow` waits for a step that has not started
  instead of exiting.** The moment a live tail is worth asking for is the
  moment the run was dispatched - and at that moment the step is still
  blocked on its dependencies or waiting to be claimed, so the command
  refused with "has not started, so it has no log stream yet" and people ran
  it again by hand until it caught. With `--follow` it now polls the run
  every 5 seconds and attaches as soon as the step starts, printing one line
  per status change that names what the step is waiting on - `Waiting for
  step "build" to start (blocked on: checkout).` A step that concludes
  without ever starting prints its outcome and the platform's own error
  message and then reads like any other concluded step; a run that concludes
  without dispatching the step exits 3 (not found); Ctrl+C stops the wait at
  once; and after 30 minutes of waiting in total - the budget is carried
  across every time the step goes back to waiting, so a step that keeps being
  retried cannot hold the command open in 30-minute steps - it gives up with
  exactly the refusal, and exit code, a bare `logs` call gives immediately. A step whose attempt is
  superseded while being tailed is picked up again rather than reported as a
  failed stream. Without `--follow` nothing changes: the command still says
  the step has not started and returns.

- **`ankra pipeline logs` reads the attempt a retried step is actually
  running.** When Ankra loses a step - its pod cannot start, or its lease is
  reaped - it concludes that attempt and retries it as a new step row, keeping
  the lost one on the run as evidence. `logs --step <key>` took the first row
  under that key, which is the lost attempt, so it printed the wrong log; and
  `--follow` reported the step as concluded the moment the attempt it was
  tailing was thrown away. Both now resolve the step's newest attempt, and
  `--follow` picks up the retry and streams it. Naming a step by id still
  reads that exact attempt, so a lost attempt's own log stays readable. A
  one-step run that was retried is also no longer refused as "run has 2 steps"
  when no `--step` is given.

- **`ankra pipeline logs` shows a finished step's output even when the
  organisation has no backup vault.** A concluded step's log was only ever
  read from its archived `step_log` artifact, and archiving one needs a ready
  backup vault - which a new organisation does not have, so the step was
  dispatched with uploads disabled, no artifact was ever recorded, and the
  command answered "No archived log was recorded" for a build whose output
  Ankra was still holding. When the run's artifacts are read to the end and
  hold no log for the step - or the recorded one is uploaded but the platform
  cannot find it - the command now replays that step's output from the
  platform's retained log stream instead, printing it exactly like a live
  tail and stopping when the replay is drained. A step whose output has aged
  out of the retention window prints the platform's own explanation and exits
  3 (not found), and a step that never reached an execution still reads as
  having no log at all. A capped artifact walk is unchanged: absence was
  never observed, so nothing is claimed about it.

- **`ankra pipeline logs` no longer waits forever on a platform that does not
  end the replay.** An Ankra older than the retained replay keeps a concluded
  step's connection open on keepalives indefinitely; the command now stops
  after 15 seconds with no output and says the replay was not ended, rather
  than hanging with nothing to show.

### Added

- **`ankra pipeline logs --replay` also shows what a running step printed
  before you connected.** A live connection has always started from the
  moment it opened, so attaching to a build already halfway through skipped
  everything up to that point. `--replay` asks the platform for the step's
  output so far and then keeps following. It needs an Ankra new enough to
  serve it; an older platform ignores it and streams from the connection as
  before.

## v0.15.0-rc3 — 2026-09-07

### Added

- **`ankra cluster agent ci get|set` sizes the cluster agent's pipeline-step
  workers from Ankra instead of a hand-run Helm command.** The agent runs
  Ankra Pipelines steps itself, and how many it runs at once
  (`--workers`, 0 disables the scheduler) plus the storage class its step
  workspaces are carved from (`--storage-class`) used to live only in the
  agent's chart values - so the only way to enable CI workers was
  `helm upgrade --set`, and the next platform-driven agent upgrade rendered
  the default back over it. Both settings are now stored on the platform and
  carried by every install and upgrade command Ankra generates for the
  cluster. `set` says what happened to the setting as well as storing it: an
  online agent new enough to accept chart values re-renders its release
  immediately, an older one takes it at its next upgrade, and an offline one
  when it reconnects. `get` shows the stored values, the agent version that
  has to honour them, and whether that agent currently advertises it can run
  pipeline steps - which stays "not advertised" until the agent has actually
  re-rendered, so a stored worker count is never mistaken for a working one.
  `--storage-class` is only sent when you pass it, so changing the worker
  count keeps a storage class set earlier; `-o json|yaml` works on both, and
  a 403, 404 or 422 from the platform prints verbatim rather than being
  reworded.

- **`ankra stack-profiles import --as-draft` stages a file-authored profile
  for review instead of publishing it.** The document opens as a builder
  draft on the named profile: when your organisation already has a profile
  with the document's name (or the `--name` override) the draft attaches to
  it as the next-version candidate, and otherwise it opens as a new-profile
  draft. Nothing is published until you review the draft - the command
  prints the draft id and the `drafts validate` / `drafts publish`
  follow-ups - so an operator or agent who authored a candidate profile
  update as a file can hand it to a human instead of shipping it sight
  unseen. A `--category` is only sent when explicitly set, so importing
  onto an existing profile never overwrites its category.

### Fixed

- **`ankra stack-profiles list` no longer prints page 1 as if it were the
  whole catalogue.** The command pages at 25 by default, so an organisation
  with 35 profiles got a 25-row table with nothing saying the other 10
  existed - the listing looked complete and the missing profiles were
  invisible unless you already knew to pass `--page-size`. The table now
  carries a `Showing 25 of 35 stack profiles (page 1 of 2)` footer whenever
  the page does not cover the catalogue. A full page whose response reports
  no total says `catalogue size unknown` rather than passing for the whole
  set. `-o json`/`yaml` output is unchanged and still carries `total_count`.

## v0.15.0-rc2 — 2026-09-05

### Added

- **`ankra pipeline` now covers the whole Ankra Pipelines lifecycle.** The
  full verb list as of this release: `run`, `list`, `get`, `logs` (live for a
  running step, archived replay for a concluded one), `cancel`, `rerun`,
  `artifacts`, `artifacts download`, `findings`, `validate`, `definition
  get|put`, `schedules list|create|update|delete`, `repositories
  connect|list|get|disconnect` and `definitions get|approve`. `ankra
  application pipeline …` offers the selector-addressed ones by application.
  The four that are new or newly real in this release are described below.

- **`ankra pipeline repositories` connects a bare Git repository to Ankra
  Pipelines from the terminal.** Cluster PRs #2490 and #2509 added the
  organisation-scoped onboarding routes; `list` and `get` read what the
  organisation has connected (`--provider` filters the listing), and
  `connect --provider --owner --name [--credential] [--default-branch]
  [--application] [--cluster]` registers a repository so a push, pull request
  or tag webhook on it can start a run - for a bare repository with no Ankra
  application (docs, website, values repos), or before one exists.
  `--application` links the repository to an application already in the
  organisation without changing that application's own pipeline source, and
  `--cluster` overrides the organisation's declared CI cluster for just this
  repository's pipelines; both are refused (with the server's own message)
  for an id outside the organisation, and `--cluster` also for a cluster
  whose agent has not advertised it can run pipeline steps. A GitHub
  repository's committed `.ankra/pipeline.yaml` is read through `--credential`
  and recorded as the definition of record in the same call when it parses,
  and `connect` prints that outcome alongside the repository id. Connecting a
  repository a second time does not create a duplicate; the server's own
  message names the existing repository's id rather than a rewritten one.
  `disconnect <repository-id>` (confirms first, `--yes` to skip) stops it
  starting new runs without deleting its history - connecting the same
  identity again revives the same row - and refuses (409, the server's own
  message) while a run is still queued or running.

- **`ankra pipeline definitions get|approve` inspects and grants a pipeline
  definition's protected-authority approval.** A pipeline file's logic is
  open - anyone who can push may add stages, scripts and images - but its
  authority-bearing sections (permissions, credentials, secrets scope,
  network tier, image policy, `runs_on`, environment gates) are closed: a
  pull request may change them, but the run still executes under the last
  authority an administrator approved on the default branch until one
  approves the change. `definitions get <id>` prints one stored definition's
  protected-sections hash and, if anyone has, who approved it and when;
  `definitions approve <id>` records that approval (requires
  `pipelines.manage` and a human actor - a service-account token is
  refused). Both take the definition's own id rather than
  `--application`/`--repository`, since the server addresses this pair of
  routes by the organisation alone; there is no lookup route yet, so
  `ankra pipeline get` now prints a run's `authority_state`, which stored
  definition its trusted authority was taken from, and, for a state other
  than approved, that an administrator approving the repository's current
  default-branch definition would update it (that definition's own id is not
  always the one the run names, so this points at the pull request status
  comment rather than guessing). `-o json` works on both, and a 404/409/403
  from the server prints verbatim rather than being reworded.

- **`ankra pipeline findings <run>`** lists a run's persisted scan findings -
  the deduplicated Semgrep, Checkov and Trivy results (and the informational
  SBOM summary) recorded for the run's own commit, the same rows the
  application's Security tab reads. The table sorts worst severity first and
  groups by tool; `-o json`/`yaml` prints every field, including each
  finding's tool-specific detail. `ankra pipeline artifacts` now also shows
  each row's `KIND` (`step_log` or `artifact`) and `STATUS` (`pending`,
  `uploaded`, `failed` or `expired`), so a caller can tell a still-archiving
  or failed row from one `artifacts download` can actually fetch.

- **`ankra alerts ingest-credentials list|rebind` moves an ingest
  credential's pin or scope without minting a new token.** `list` prints
  every ingest credential with its scope, the pinned cluster's name, the pin
  state - `ok`, `-`, or `BROKEN` when the pinned cluster has been deleted,
  archived, slated for deletion or is simply gone - and whether it is enabled
  and when it was last used. `rebind <credential-id>` changes the binding on
  the credential that already exists: `--cluster <name>` re-pins by cluster
  name, `--unpin` removes the pin, and `--scope cluster|platform|mixed`
  switches the scope. The request carries only the flags you set, so an
  absent flag leaves that field alone rather than clearing it - which is what
  lets values-repo automation re-pin a credential in place. Neither command
  ever reads, prints or sends the token itself. `-o json`/`yaml` render the
  wire shape.

- **`ankra security sbom containers` and `sbom export <image>`, and `-o` on
  every SBOM read.** `sbom containers` lists every running container of the
  scoped clusters, init containers included, with or without a bill of
  materials - the ones missing one first, an inventory line that counts the
  scope before `--status`/`--search` narrow it, and `--status
  present|absent|any` to pick a side. `sbom export <image>` writes the bill
  of materials out as CycloneDX 1.5 JSON (or `--format csv`) to the
  platform's own file name, to `--output-file`, or to `-` for a pipe; an
  existing target is refused unless `--force` is passed, so a re-run cannot
  silently destroy a previous download, and a file name the server proposes
  is reduced to a bare base name rather than trusted as a path.
  `--workload-kind` and `--workload-name` narrow `sbom` and `sbom images` to
  one workload. The family's help had promised `-o`/`--output` since it
  shipped without ever registering the flag, so `-o json` failed with
  "unknown shorthand flag"; `namespaces`, `pods`, `sbom`, `sbom images`,
  `sbom image` and `sbom containers` all accept it now.

- **`ankra security sbom findings <image>` lists the CVEs on one image.** The
  image detail counted findings per component and stopped there; this is the
  list behind the count: one row per CVE and installed package version,
  aggregated across the containers running the image, with the fixed version
  when one exists, the CISA KEV listing and EPSS probability, the worst
  disposition across its occurrences, and how many workloads and clusters run
  it. It answers for an image without a bill of materials too - the CVEs come
  from the vulnerability reports - and says ABSENT in the header so the gap
  stays visible. `--severity` (repeatable), `--search`, `--sort` and paging
  narrow it; `-o json` for scripts. Pairs with `ankra security finding <id>`
  for one CVE in full.

- **`ankra security namespaces` rows carry `sbom_images`**: the distinct
  images running in the namespace that have a bill of materials, against the
  images the scanner reported on, so a namespace's SBOM gap is visible in the
  breakdown without opening it. The SBOM coverage block on `ankra security
  sbom`, `sbom images` and `sbom containers` now follows `--namespace`,
  `--workload-kind` and `--workload-name`, so the headline above a narrowed
  list is that scope's, not the fleet's.

### Fixed

- **`ankra pipeline logs` on a concluded step now shows its output.** The
  live log relay only ever streamed what a step printed from the moment a
  client connected, so running `logs` (with or without `--follow`) against a
  step that had already finished - the ordinary case right after
  `pipeline run --wait`, or when checking an older run - showed nothing.
  `logs` now reads a concluded step's complete, durably archived log
  instead; `--follow` is unchanged for a step that is still running, which
  is the only case it ever did anything. It follows the artifact listing's
  pages to find that log, so a run with more artifacts than one page no
  longer reads as if the step had never recorded one, and it reads the
  step's current log rather than an upload a re-dispatch of the same step
  had already superseded.

- **`ankra pipeline artifacts` and `artifacts download` talk to the real
  artifact store.** Both were wired against the wire contract before the
  store existed, and said so in their help text; the store has since
  shipped, so listing and downloading a run's step logs and declared
  artifacts now works end to end, and the help text no longer claims
  otherwise. The listing is paged like `pipeline list`: `--cursor` and
  `--limit` choose the page, and a run with another page says so instead of
  presenting its oldest artifacts as the whole record. A negative `--limit`
  is now refused on both listings rather than dropped on the way to the
  query, which used to hand back the server's default page as though the
  flag had been honoured.

- **Hetzner `cluster deprovision --force` now says what it deletes.** Its
  help still carried a pre-teardown-sweep meaning - "use only when the
  cluster agent is permanently offline; cloud resources may leak" - which is
  wrong in the dangerous direction: `--force` is the mode in which resources
  do *not* leak, because it also deletes the cluster's CSI storage volumes
  and load balancers, destroying the data on them. The one fact an operator
  most needs before running it was the one the text omitted. Hetzner was the
  last provider still saying this; UpCloud, DigitalOcean and OVH already
  named the volumes and load balancers, and a parity test across all four
  now pins the wording so a later rewrite cannot drop it again.

## v0.15.0-rc1 — 2026-09-03

### Added

- **`ankra stack-profiles contents` shows what a published profile actually
  contains.** A profile version stores every manifest and every add-on's
  values base64-encoded, and both `stack-profiles version` and `export-iac`
  hand that encoding back verbatim, so reading a profile meant decoding it by
  hand outside the CLI. `contents <profile> <version>` prints a decoded
  inventory - each add-on with its chart, pinned version and namespace, and
  each manifest with the kind and namespace read out of its YAML, which the
  encoded record cannot tell you. `--resource <name>` prints one resource
  decoded (`-o raw` for the base64), the way `cluster manifests get` prints a
  live manifest, and `--all` streams every resource as one multi-document
  YAML with a comment naming each - the form to grep across a whole profile
  in one pass. `stack-profiles version` is unchanged; its help now says it
  prints the stored record and points here.
- **`ankra pipeline` drives Ankra Pipelines from the terminal.** `ankra pipeline
  run` dispatches a run of a repository's `.ankra/pipeline.yaml` (with
  `--input k=v` for declared inputs and `--wait` to follow it to a conclusion
  and exit non-zero on failure, the way a CI step should); `list` and `get`
  read runs and their step DAG; `logs --follow` streams a step's log live and
  resumes from where it left off when the relay drops; `cancel` and `rerun`
  (with `--failed-only`) act on a run; `artifacts` lists a run's step logs and
  artifacts and `artifacts download` fetches one; `validate` checks a
  pipeline file against the server's validator and prints each diagnostic
  with its file and line; `definition get|put` reads and replaces the stored
  definition; and `schedules list|create|update|delete` manage cron
  schedules. `ankra application pipeline …` offers the same commands
  addressed by application. Tables by default, `-o json` verbatim, and an id
  from another organisation reads exactly like an absent one.

- **The CLI can now change a cluster the way the portal can: `ankra cluster
  delete|restart|cordon|uncordon|drain` and `ankra cluster helm
  get|history|rollback|upgrade`.** The Kubernetes surface was read-only, so
  every operational fix the portal offered with a button - delete a pod,
  roll a deployment, drain a node, roll a Helm release back - needed a
  kubeconfig and `kubectl` or `helm` from the terminal. Each of these goes
  through the cluster's Ankra agent, the same relay and the same organisation
  permissions the portal uses, after a `[y/N]` prompt (`--yes` skips it).
  - `ankra cluster delete <kind> <name> [name...]` deletes any kind the
    kubectl spellings resolve (`pod`, `pods`, `po`, `deploy`, `sts`, `cm`,
    `namespace`, `node`, `pvc`, ...) and any custom resource with `--group`
    and `--api-version`. `--grace-period 0` deletes immediately, `--dry-run`
    reports what would go, and each object reports its own outcome: exit 0
    when everything was deleted, 3 when one did not exist, 1 when the
    cluster refused. Deleting a namespace, a node or a PersistentVolume says
    what that takes with it before asking.
  - `ankra cluster restart <deployment|statefulset|daemonset> <name>` is
    `kubectl rollout restart`: a fresh `restartedAt` annotation on the pod
    template, so the controller rolls every pod under its own strategy.
  - `ankra cluster cordon|uncordon <node>` flip the node's scheduling;
    `ankra cluster drain <node>` cordons it and deletes the pods on it,
    leaving DaemonSet and static pods alone and printing the plan first
    (`--dry-run` stops there). It deletes rather than evicts - the agent has
    no eviction relay yet - so PodDisruptionBudgets are not consulted; the
    help says so and the plan names every pod before anything happens.
  - `ankra cluster helm get <release>` shows the chart, revision, values and
    notes (`-o values` dumps just the values as YAML), `helm history` lists
    the revisions, `helm rollback --revision N` rolls back and waits, and
    `helm upgrade --chart <ref> --values <file>` runs an in-place upgrade
    with the values file replacing the release's values wholesale. A
    release an Ankra addon manages is refused by the platform so Git stays
    the source of truth.
- **`ankra security sbom` reads the fleet's software bill of materials.** Every
  package the scanner found in every container image, grouped by name,
  version and ecosystem, with how many images, workloads and clusters carry
  it and the findings that name that exact package and version - so a new CVE
  is answered with `ankra security sbom --search <package>` instead of a
  rescan. `--type`, `--vulnerable true|false`, `--cluster`, `--namespace` and
  `--image` narrow it; `ankra security sbom images` lists the images with a
  bill of materials and `ankra security sbom image <digest>` opens one with
  the workloads running it and its full component list. The coverage line
  says how many scanned clusters publish a bill of materials; the platform
  keeps it off by default, and the input to switch on per cluster is named
  when none do.
- **`ankra security namespaces` and `ankra security pods` break findings down
  by namespace and pod.** `namespaces` lists every namespace on every cluster
  with its scanned workloads and images, the pods running there now, the
  actionable findings by severity and the known-exploited count (cluster-scoped
  reports keep a `(cluster-scoped)` row so the totals still add up). `pods
  --cluster <c> --namespace <ns>` lists the namespace's running pods, each
  container joined to its scanned workload's findings through the pod's owner
  chain; narrow to one workload with `--workload-uid` or
  `--workload-kind`/`--workload-name`. A container the scanner never covered
  reads `not scanned`, never clean.

### Changed

- `ankra chat` no longer prints the pipeline's narrative status line - a truncated
  echo of the answer in brackets - after the answer itself.
- **`ankra chat` names the conversations it starts.** After the first
  completed turn of a new conversation the CLI asks the backend for a
  summarised title (the same call the portal makes), so a chat started from
  the terminal no longer keeps its raw first question as its title in
  `ankra chat history` and the portal sidebar. Best-effort: an older backend
  or a title you already set are left alone.
- **`ankra chat` runs on the durable chat sessions API** (`/api/v1/chat/sessions`),
  the successor the deprecated bearer stream has advertised since July. The
  backend now owns the transcript: interactive turns continue one server-side
  conversation instead of resending the whole history every turn, a one-shot
  answer prints the conversation id it started, and `--conversation <id>`
  continues any conversation from `ankra chat history` (or a previous answer)
  - which also makes `ankra chat actions list <id>` usable after a one-shot.
  A dropped reply stream is resumed from its last durable event instead of
  ending the turn. Backends without the lane fall back to the deprecated
  stream, whose deprecation warning now prints once per process instead of
  on every interactive turn, and which says when a conversation id cannot
  be continued there. Error frames name their stable code (for
  example `ai_platform_billing`); set `ANKRA_DEBUG=1` to also print the
  operator detail.

### Fixed

- A persisted `ankra cluster select` pointing at a cluster that no longer
  exists made `ankra chat` fail with a bare `404 Cluster not found`. Chat now
  says which selection is stale, how to clear it, and continues without
  cluster context; `ankra chat health` explains the stale selection instead
  of a bare 404.
- `ankra chat show` and `ankra chat delete` refuse a value that is not a
  conversation id with a hint, instead of surfacing the backend's 422.
- The org-switch test no longer writes `~/.ankra/organisation.json` into the
  developer's real home directory.
- **`ankra backup vaults provision --wait` no longer reports a failure for an
  UpCloud provision that is still succeeding.** The shared `--timeout` default
  sat below the bound the platform itself works to - UpCloud's object storage
  service alone is allowed fifteen minutes to reach running, and the bucket,
  the access key and the verification all come after it - so a normal
  provision printed `context deadline exceeded` at ten minutes and then
  reached `ready` anyway. The wait now outlasts the platform's own bound.
- **`ankra backup vaults` no longer tells you to fix access keys that are
  fine.** A vault Ankra provisioned that had verified before and then came
  back as an error row - a failed teardown leaves the keys working and a
  provider resource behind - was answered with "fix the access keys, then
  verify", a wrong cause and a command that cannot help. That branch now
  quotes the error the row carries and offers both real ways out: re-verify,
  or delete with `--destroy-provider-resources`.

## v0.15.0-rc0 — 2026-09-01

### Added

- **`ankra application ship [path]`** takes a local checkout to a live
  deployment in one command, composing the lanes that already exist as
  separate subcommands: it registers the repository as an application when
  the organisation does not have it yet (same flags as `application add`),
  with --name as part of the application's identity - a repository hosting
  several applications ships the named one, `--name` with a new name
  registers another rooted at the given path, and a multi-application
  repository without --name is refused with the names listed rather than
  one picked silently -
  waits for the setup analysis, walks you through the setup pull request
  merge gate, waits for a green image build of the tracked branch, deploys
  to the target cluster, and follows the installation until the workload is
  healthy - then prints `Live: https://<host>` from the deployment's
  published ingress hostname (with a caveat when nothing on the cluster
  publishes DNS for it). The Live line is gated on pods actually running and
  ready: a workload scaled to zero reports "parked" and exits non-zero
  instead of presenting a 503 URL as live. Supplied `--set` values always
  produce a deploy - an in-flight deploy is waited to settlement and even a
  healthy installation is deployed again to apply them; adoption without a
  new deploy is only for flag-less resumes. Re-running ship is safe at any
  point: it re-reads where the flow
  actually is and continues from there, and an expired `--timeout` exits 5
  with exactly that hint. `--ankra-build` builds the first image on Ankra's
  builders instead of waiting for the merge and the repository's CI, and
  `-o json` emits one structured result document for scripts.
- **`ankra login status`** reports whether you are logged in - the API base
  URL in use, where the token came from (config file, environment, or flag),
  the saved token name, and the current organisation - without ever opening
  a browser, and exits 6 when not logged in so scripts can probe the state.

### Fixed

- **`ankra login <anything>` no longer starts a browser sign-in.** An
  unknown positional argument used to fall through to the interactive login
  flow, so a probe like `ankra login status` on an older CLI silently opened
  the browser; unknown arguments are now rejected with a pointer at
  `ankra login status`.
- **`ankra credentials list` always shows the organisation's GitHub
  credentials.** When the unfiltered listing omits git credentials, they are
  now fetched through the same provider-filtered read `application add`
  resolves its credential from and merged in, App-installation-backed
  entries read as `github (App)`, and the listing points at
  `ankra credentials repositories <name>` for what a credential can reach -
  the GitHub connection is the first prerequisite of `application add` and
  was invisible.
- **`ankra cluster domain` without an argument uses the selected cluster**,
  like its sibling cluster commands, instead of failing with
  "accepts 1 arg(s)"; the resolved cluster is named on stderr since
  `--enable`/`--remove` mutate through the same fallback.

- **A deferred GitOps commit is no longer reported as a failed deploy.** When
  the values repository has commits the platform has not synced yet, a stack
  write is applied to the cluster and is live, and only the commit back to
  Git waits on the background sync - the platform says so explicitly, with
  "do not re-apply". The CLI still exited 1 on that answer, so CI marked
  successful deploys red and retry wrappers re-applied the change the message
  warns against. The CLI now reads the machine-readable `error_code` the
  platform attaches (`GIT_PUSH_DEFERRED` vs `GIT_PUSH_FAILED`) and treats a
  deferral as success: exit 0, the platform's message printed verbatim, and
  `git_push_deferred`/`git_push_message` fields in `-o json`. This covers
  every write that can defer - addons upgrade/uninstall/update, manifests
  upgrade/disconnect, encrypt, stack variables, stack rename, and
  `cluster apply` (including `migrate up`). Genuine push failures and older
  platforms that send no `error_code` keep the non-zero exit they have today.
  One deliberate exception: `cluster draft`'s bootstrap import needs the new
  cluster's ID from the response, which a deferral does not carry, so it
  reports the saved-but-deferred state and asks you to re-run instead of
  staging drafts against an empty cluster.
- **`ankra cluster info` finds clusters past the first page.** The name
  lookup behind `cluster info` (and the selected-cluster fallback) only read
  the first page of the organisation's clusters, so a cluster beyond it
  reported "cluster not found" even though `cluster list` showed it; the
  lookup now walks every page.

## v0.14.0 — 2026-08-31

Promotes v0.14.0-rc0 through rc8. The headline is the migration lane:
`ankra backup vaults` gives the organisation S3-compatible vaults - registered
from a bucket you run, or provisioned by Ankra from a provider credential -
and `ankra migrate up` moves a Docker deployment into a cluster in one
command: plan, convert, deploy, dump every database and restore it through a
vault, rehearse, then cut over with `--stop-source`; the steps are also
separate commands (`convert`, `export`, `restore`, `data`, `imports`), and
external conversion modules install like plugins. Around it: a shell in any
pod with `ankra cluster terminal`, debug pods that impersonate a workload,
recorded and readable terminal sessions, kubectl-style plugin dispatch,
`ankra cluster mesh` for Cilium ClusterMesh, Scaleway's full command set,
UpCloud multi-zone clusters, kubeadm as the default distribution, the
Security Center from the terminal (`ankra security` with KEV/EPSS ordering,
per-CVE advisories), the portal's Cost center as `ankra cost`,
`ankra cluster move --organisation`, sharper `encrypt -f` and
`encrypted_paths` handling, and three agent skills' worth of new guidance
(`ankra-migrate`, `ankra-backups`, the Security Center in `ankra-security`).
The rc sections below carry the full detail.

## v0.14.0-rc8 — 2026-08-31

### Added

- **Two new agent skills, and security coverage in a third.** `ankra-migrate`
  teaches the whole `ankra migrate` journey - plan, convert, deploy, export,
  restore through a backup vault, the rehearse-then-`--stop-source` cutover,
  what is not carried, import cleanup and the module contract. `ankra-backups`
  covers `ankra backup vaults`: provisioning a bucket from a provider
  credential versus registering your own, the verification lifecycle, what a
  vault holds and the two very different meanings of delete. `ankra-security`
  gains the Security Center surface - `ankra security overview`, `findings`,
  `finding`, `clusters` and `advisory`, with the KEV/EPSS exploitability
  ordering - and its review pass now sweeps security findings and backup
  vaults too.
- **`ankra cluster move --organisation <id|slug|name>`** moves a cluster into
  another organisation you administer. Only an administrator of both the
  current organisation and the destination can run it; anyone else gets the
  platform's permission denial (exit 7). The cluster keeps its id, agent,
  executions, resources, security findings, insights, DNS records and
  variables, while access grants, kube tokens, notification routes and mutes,
  report schedules, trusted AI actions and cluster-group memberships from the
  current organisation are detached and counted in the output. The platform
  moves imported clusters only for now (Ankra-provisioned and managed
  Kubernetes clusters use a provider credential that belongs to the current
  organisation) and refuses the move while operations are running, while the
  cluster is in a cluster mesh, while it has DNS zones bound to the current
  organisation, for playground and sandbox clusters, and when the destination
  already has a cluster with the same name; the refusal reason is printed
  as-is.
  `--yes` skips the confirmation and `-o json` returns the API document.
- **`ankra cost`** brings the portal's Cost center to the terminal. `ankra cost
  summary` is the fleet rollup - projected month end, month to date and run
  rate in your display currency, the split by provider and the costliest
  clusters; `ankra cost cluster <name-or-id>` adds a cluster's component
  breakdown, namespace allocation (so each team sees the share it drives),
  daily trend, and - when there is no estimate yet - the readiness reason
  instead of zeros; `ankra cost settings get|set` reads and changes the display
  currency, effective discount and network egress estimate (admins only, and
  `set` changes only the flags you pass). Every command takes `-o json`.

- **`ankra security advisory <cve-id>`** shows the platform's own advisory for a
  CVE - the record Ankra parses from NVD and OSV (title, description, CVSS with
  its vector, weaknesses, aliases, affected products and version ranges written
  as "fixed from <build>"), CISA's KEV entry and SSVC decision, the EPSS
  probability, your organisation's current findings for it, and the tagged
  references - instead of an external advisory link. A CVE the platform has
  not read yet is queued at the front of its read queue and reported as
  pending; `-o json` returns the API document.

- **Proxmox clusters can join the platform WireGuard overlay at create time.**
  `ankra cluster proxmox create` takes `--network-mode wireguard_mesh` to put
  the new cluster's nodes on the overlay behind the bastion site gateway, and
  `--site-public-ip` for the address other sites dial that gateway on. The
  pair is validated client-side - a mesh without a site address, a site
  address without the mesh, or an unknown mode is refused with the platform's
  own wording before anything is sent - and both are omitted from the create
  when unset.

### Fixed

- **`control-plane get` answers the count and the instance type separately.**
  The platform can now resize a running cluster's controllers one at a time,
  so the two controls stopped having the same answer - but the CLI still
  printed a single `Editable` line taken from the count, with the count's
  reason under it. On a running three-controller cluster that read as
  "Editable: false - Stop the cluster to change the control plane count"
  against an instance type that could be rolled live, and sent operators to
  stop a cluster that did not need stopping. The two now print as
  `Change count` and `Change type`, each with its own answer, and the lane is
  named: live and one controller at a time, or applied at the next start. A
  platform that predates the split sends neither answer, and still renders the
  old `Editable`/`Note` pair rather than an invented one.
- **`control-plane set-instance-type` no longer tells you to start a running
  cluster.** Every outcome ended in "Start the cluster to apply", including a
  rolling resize that had already been dispatched against a live cluster - an
  instruction to stop something that was working. The rolling lane now says
  the controllers are being resized one at a time and prints the operation id
  to track, the offline lane keeps its original wording, and asking for the
  instance type the controllers already run says so instead of reporting a
  change from a size to itself.
- **A copy of the CLI's own release binary is not a plugin.** The release
  assets are named `ankra-cli-<os>-<arch>`, so a machine that kept one on
  PATH as `ankra-cli` saw it listed by `ankra plugins` as a plugin called
  `cli`, and `ankra cli ...` would have run that older CLI. The name is now
  ignored by discovery and dispatch; a plugin whose name merely starts with
  `cli` still works.
- **`playground plans` stops telling custom-plan organisations to add a
  payment card.** A custom plan is invoiced against its negotiated agreement,
  so the order gate never asks those organisations for a card - but the plans
  listing still printed "Paid sizes need a payment card on file" whenever no
  card was stored, advice that fixed nothing. The line is now gated by the
  catalog's own answer, as the portal picker already does; a server too old
  to send that answer keeps the warning, since every plan but the custom one
  really does require a card.

## v0.14.0-rc7 — 2026-08-30

### Added

- **`ankra cluster mesh` drives Cilium ClusterMesh from the terminal.**
  `mesh create <name>`, `join <mesh_id> <cluster_id>`, `leave`, `list`,
  `show` and `delete` manage a mesh through the platform, and
  `mesh readiness <cluster_id>...` is the place to start: whether a cluster
  can mesh at all is decided when it is created - it needs a unique Cilium
  identity and the platform's WireGuard overlay - so `readiness` prints
  the failing checks per cluster and marks the ones no running cluster can
  fix, instead of letting a join fail for a reason that was never fixable.
- **Tailscale/Headscale join settings on a Proxmox credential, from the
  CLI.** A Proxmox VE cluster on an SDN vnet is reachable only through the
  tailnet its VMs join, and the settings that make that join happen could
  only be written from the browser. `ankra proxmox credentials tailscale
  set <credential-id>` and `clear <credential-id>` now manage them, so an
  automated or scripted setup no longer builds every VM correctly and then
  fails to reach them.
- **`ankra migrate up` moves a Docker deployment into a cluster in one
  command.** Where the migration used to be four commands with judgement
  calls between them, `ankra migrate up ./app --cluster shop` now plans,
  converts, deploys, dumps and restores, and stops before the first change
  when something is off. The plan says exactly what will happen: every
  database found in the running containers with its size on the source,
  what the dumps need on disk against what is free, whether the stack
  exists on the cluster, which backup vault carries the data, and what
  stays behind - files in the volumes of other workloads, Redis, MongoDB,
  search indexes - so nothing is forgotten silently. `--plan` prints that
  and stops. Then the stack is applied under the cluster's own name, the
  database pods are waited for, the data is exported and restored, and
  the command ends with where the deployment runs and the URLs it answers
  on. Run it once as a rehearsal; run it again with `--stop-source` and
  the source's services are stopped before the final dump - that is the
  cutover, and the command prints how to start them again. `--no-data`
  deploys only, `--timeout` bounds each waiting step, `-o json` gives the
  whole record.

- **The export reads the database's real configuration, not the compose
  file's guess.** Credentials, the application database and the root
  account now come from the running container's environment, so a
  `${DB_USER}` the file could not resolve, an `env_file`, or a password
  handed over as `POSTGRES_PASSWORD_FILE` all work. A MySQL/MariaDB server
  started without a root password (`MYSQL_RANDOM_ROOT_PASSWORD`) is dumped
  as the application user, and a server nobody can log into is refused with
  the reason instead of a failed dump.

- **Unknown commands dispatch to plugins, kubectl style.** An executable
  named `ankra-<command>` in `~/.ankra/plugins` or on PATH now runs as
  `ankra <command>`, with the remaining arguments, this terminal's streams,
  `ANKRA_CLI_VERSION` in its environment, and its exit code as the CLI's.
  Built-in commands always win, multi-word names resolve longest first
  (`ankra foo bar` prefers `ankra-foo-bar`), and `ankra plugins` lists what
  is installed - warning about a plugin a built-in command shadows.

- **`ankra migrate modules install` and `uninstall` manage external
  modules.** `install <https-url-or-file>` fetches one module executable
  into `~/.ankra/modules`, runs its describe verb before keeping anything,
  and installs it under the name the module calls itself; `--sha256` pins
  the download, `--force` replaces, and the confirmation says plainly that
  a module runs with your permissions. `uninstall <name>` removes what
  install placed there and refuses, with its location, a module that lives
  on PATH.

- **Dumps above 1 GiB are uploaded in parts, and the 5 GiB ceiling is
  gone.** `ankra migrate restore`, `data` and `up` now send a large dump
  as a multipart upload the platform starts for them: 64 MiB parts, each
  retried on its own when the link hiccups, completed by the CLI and
  aborted if it cannot finish, so the vault never keeps half an upload. An
  artifact may be up to 625 GiB (10,000 parts of 64 MiB). The progress line says how
  many parts a dump has.

- **`ankra migrate imports list` and `ankra migrate imports delete` manage
  the dumps a migration leaves in the backup vault.** Every restore keeps its
  upload under `imports/<import-id>/` so the same data can be restored
  again; the vault would otherwise hold it forever. `imports list` shows
  what a vault holds - stack, status, databases, size - and `imports delete`
  removes an import's dumps from the vault and forgets the import, after a
  confirmation (`--yes` skips it). An import whose restore is running is
  refused. A completed restore now ends by naming the delete command, and
  deleting a vault removes the dumps of every import it held when the
  bucket outlives the vault.

### Fixed

- **`ankra cluster deprovision` no longer promises a cloud cluster can be
  provisioned again.** The help said the record was kept for a later
  `cluster provision`; that is true for imported clusters only. Deprovisioning
  a hetzner, ovh, upcloud, digitalocean, proxmox or morpheus cluster deletes
  the record with its resources, and both commands now say so - create a new
  cluster instead of following a cycle that cannot complete.
- **`ankra migrate up` runs again into the same output directory.** The
  rehearsal left `stack/` and `data/` behind and the cutover run refused the
  directory as "not empty" unless `--force` was passed. A directory that
  holds nothing but an earlier run's output is now reused; `--force` is only
  for one that holds other files. `ankra migrate convert` also printed
  `ankra cluster apply <file>` as the next step, which that command does not
  accept - it is `ankra cluster apply -f <file>`.

## v0.14.0-rc6 — 2026-08-29

### Added

- **A shell in any pod, from the terminal you are in.** `ankra cluster
  terminal <pod> -n <namespace>` opens an interactive shell in the pod's
  container through the platform - no kubeconfig, no port-forward - with the
  local terminal in raw mode, so Ctrl-C and window resizes reach the remote
  shell; leave with `exit`. A pod with one container needs nothing more, one
  with several takes `--container`, and `--shell` picks the shell (default
  `/bin/sh`). `ankra cluster debug create --attach` drops straight into the
  debug pod it just created instead of printing the portal link. Every
  session is recorded by the platform and linked from the cluster's audit
  log, exactly like the portal's terminal. Needs `kubernetes.exec` and a
  platform that serves the bearer terminal lane (cluster-api from
  2026-08-29); an older platform answers 404 at the handshake.

- **`ankra org terminal-session` says when a transcript was pruned.** The
  platform now prunes recorded transcripts past a retention window (90 days
  by default) while keeping the session facts; the facts line flags
  `transcript pruned <time>`, and `--transcript` / `--show-input` explain
  the prune instead of printing an empty recording.

## v0.14.0-rc5 — 2026-08-29

### Added

- **Scaleway clusters get the full command set.** `ankra cluster scaleway`
  now covers create (with `preflight` to prove capacity before paying for
  it), deprovision, worker counts, Kubernetes version and upgrade, the whole
  node-group surface (list, add, scale, instance type, labels, taints,
  delete, autoscaling), control plane, SSH keys and the catalogue reads
  (locations, instance types, gateway types, networks), and `ankra scaleway
  credentials` stores API and SSH-key credentials with the secret key taken
  from a masked prompt, never the command line. The shared `node-group`,
  `ssh-keys`, `scale`, `upgrade` and `delete` commands accept Scaleway
  clusters instead of refusing them.
- **UpCloud clusters can span zones.** `ankra cluster upcloud create --zones
  fi-hel1,fi-hel2,se-sto1` places a kubeadm cluster across three or more
  zones (`--zone` stays the primary), `--network-mode
  private_network|wireguard_mesh` picks the fabric (derived when omitted),
  `ankra cluster upcloud zones <cluster_id> --zones ...` grows the pool, and
  `--zone` on `node-group add` pins a group; `node-group list` shows each
  group's zones. The platform refuses these inputs on organisations without
  the network overlay enabled, and the CLI repeats that refusal verbatim.

- **Debug pods that impersonate a workload.** `ankra cluster debug create
  --namespace <ns> --from-pod <pod>` spins up a pod that mirrors the named
  pod - its service account, node, volumes and volume mounts, environment
  variables and `envFrom` sources, tolerations and security context - under
  an image chosen for its tools (netshoot by default; `--image` takes any
  reference, `debug images` lists the tag-pinned catalogue). Without
  `--from-pod` it is a plain shell in a namespace. `--container` picks which
  container to mirror, `--no-mounts` / `--no-env` leave those out, `--ttl`
  sets the lifetime (1m-8h, default 1h) the kubelet enforces on its own. The
  command prints the portal link to the new pod's terminal; `debug list` and
  `debug delete` manage what is running. Needs `kubernetes.write` and
  `kubernetes.exec`, and cluster agent 2.1.1074 or newer.
- **Recorded terminal sessions are readable.** Every pod terminal session is
  now recorded by the platform; `ankra org terminal-session <session-id>`
  prints a session's facts and, with `--transcript`, replays the recorded
  output as text (`--show-input` lists what was typed). The session id is
  the `terminal_session_id` on an `open_pod_terminal` audit row. Needs
  `audit.read`.
- **`ankra migrate export` dumps the databases a Docker deployment runs, ready
  to be restored into the cluster.** `ankra migrate convert` moved the
  workloads but left every database volume empty; the data had to be copied
  by hand. `ankra migrate export` now finds every PostgreSQL and MySQL/MariaDB
  service in a compose project (or the running daemon), dumps each database
  through the docker CLI - `pg_dump -Fc` plus roles and globals, or
  `mysqldump` - and writes a self-describing directory: the dumps, a
  `manifest.json` that names the Service and Secret `convert` generated for
  each database so a restore knows exactly where to load it, and a
  `SHA256SUMS` file. A deployment on another host is dumped the way docker
  reaches it (`--option docker-host=ssh://root@host`), with
  `--option project=<name>` for a compose project that runs under a
  different name, and `--option databases.<workload>=a,b` to pick databases.
  Passwords never cross the host's command line: every dump runs inside the
  container through its own environment, and the dumps are written readable
  by you alone. Roles come across without their passwords - the cluster's
  own user keeps the password from its Secret, and the export says which
  other roles need one set afterwards - and PostgreSQL's maintenance
  database `postgres` is left out unless the image keeps the application's
  data there (`POSTGRES_DB`, or its default), with a hint on how to include
  it otherwise. Module authors get the same verb:
  a module that lists `export` under its capabilities is asked to dump, with
  its stderr relayed live as progress (`examples/modules/README.md`).
- **`ankra migrate restore` loads an export into the cluster, and `ankra
  migrate data` does export and restore in one go.** The dumps go straight
  from this machine to the organisation's backup vault through presigned
  URLs, the platform verifies every object arrived at the size the export
  recorded, and the cluster's agent runs the restore inside the cluster -
  roles and globals first, then each database with the engine's own tools,
  against the Service and Secret `convert` generated. Ankra never holds the
  data, and nothing on this machine needs kubectl or a database client. The
  vault is picked automatically when the organisation has exactly one that
  is ready (`--vault` otherwise), the cluster defaults to the selected one,
  `--wait` follows the restore to completion or failure with every job's
  state as it changes (`--timeout` bounds only that wait, never an upload),
  and `ankra migrate restore-status <import-id>` reports on one started
  earlier. A dump above 5 GiB is refused before anything is registered -
  one presigned upload carries at most that much. A restore needs the `backups` feature,
  the converted stack applied, and a cluster agent that supports data
  restores; the platform names whichever is missing.
- **A converted database always gets a Service.** `ankra migrate convert`
  only generated a Service for workloads with published ports, so a compose
  database nobody exposed to the host - the usual case - was unreachable
  from the other workloads once in the cluster. Database images now get a
  Service on their default port regardless.
- **The Security Center is readable from the terminal.** `ankra security
  overview` prints the fleet's actionable totals, scanner coverage, the
  remediation candidates, and - first - how many vulnerabilities CISA lists
  as exploited in the wild, how many are past CISA's remediation deadline and
  how many CISA links to ransomware. `ankra security findings` lists findings
  exploited-in-the-wild first (CISA KEV, then EPSS, then severity), with
  `--known-exploited`, `--severity`, `--status`, `--fixable`, `--cluster`,
  `--addon`, `--namespace`, `--search`, `--sort` and `--order` mirroring the
  portal's filters; every row shows the CISA deadline in explicit tense and
  the EPSS probability. `ankra security finding <id>` quotes CISA's own entry
  - vulnerability name, deadline and required action - above every current
  occurrence, and `ankra security clusters` gives per-cluster posture with
  the known-exploited count. All four take `-o json` for reporting.

### Fixed

- **`--allow-repoint` says what a repoint does.** The flag's help claimed
  that resources the new source does not define are pruned, which reads as a
  prediction about the target's current contents and stopped a safe repoint
  from being run. `ankra cluster apply` now explains the actual sequence:
  Ankra writes the cluster's current state to the new source first and then
  syncs from it, and a target that cannot be written leaves the cluster
  unchanged.

## v0.14.0-rc4 — 2026-08-28

### Added

- **`ankra backup vaults provision` needs no arguments.** Letting Ankra set a
  vault up is now one command: the name defaults to `backups` (then
  `backups-2` and so on, against the vaults that already exist), the
  credential to the only one Ankra can provision from, and the region to that
  provider's usual one - and the command prints what it chose before it
  creates anything. Pass any of them to override. With several usable
  credentials it still asks which, rather than guessing.

### Changed

- **kubeadm is the default distribution (PLA-808).** `--distribution` on every
  provider `create` (Hetzner, OVH, UpCloud, DigitalOcean, Proxmox VE, HPE
  Morpheus) now defaults to `kubeadm` - vanilla upstream Kubernetes with
  Cilium. k3s stays available with `--distribution k3s` but is never a
  default; the `--kubernetes-version` and `ankra cluster upgrade` help lead
  with `kubeadm-versions`. Pairs with the platform default flip
  (ankraio/cluster#2086), which also makes an omitted `--cni` follow the
  distribution: Cilium on kubeadm, flannel on k3s.

### Fixed

- **A failed provisioning is no longer told to fix its access keys.** For a
  vault Ankra provisioned there are none to fix - the run never got as far
  as minting any - and re-verifying cannot make a bucket exist. `get` and a
  failed `provision` now say to delete it with
  `--destroy-provider-resources`, which also clears whatever the run had
  already created, and provision again. A vault that verified before, or one
  whose bucket you registered yourself, still points at the keys.
- **A vault name that cannot be looked up says why.** When listing failed,
  the name was handed to the API unchanged and came back as a uuid-parsing
  validation error - which reads as a typo for a name that was right. The
  command now reports the real reason it could not resolve the name; an id
  still needs no lookup at all.

## v0.14.0-rc3 — 2026-08-28

### Fixed

- **`ankra cluster encrypt -f` changes only the line it adds.** Recording an
  encrypted path used to re-encode the whole cluster file in the CLI's own
  YAML style, so a file the platform had written - indentless sequences,
  folded long lines - came back with every sequence re-indented: a 600-line
  diff in a GitOps repository to add one entry. The entry is now spliced into
  the file's own bytes at the position the parser reports, in whatever style
  the file uses; nothing else moves.
- **Section-qualified `encrypted_paths` entries are recognised.** The
  platform writes entries as `stringData.PASSWORD`; the CLI compared them to
  the bare key name, found no match, and appended every key again as a bare
  name - `--all-data` on a Secret with 15 recorded keys produced 31 entries
  in two spellings. Entries are now compared by key name with the section
  stripped, as the platform reads them, and a new entry is spelled the way
  the file already spells its entries. `ankra cluster manifests upgrade`
  merges its detected paths the same way.

## v0.14.0-rc2 — 2026-08-28

### Added

- **`ankra backup vaults delete --destroy-provider-resources` cleans up the
  cloud side too.** A plain delete still removes only Ankra's record and the
  keys it stored - the bucket and anything Ankra created for it stay in your
  account, and the command now says so. With the flag, the platform empties
  and deletes the bucket and removes the resource it minted (the UpCloud
  object storage service, the DigitalOcean Spaces key); the confirmation
  prompt names the bucket first, because every restore point in it is lost.
  It is refused for a vault that registers a bucket you created yourself.

## v0.14.0-rc1 — 2026-08-28

### Added

- **`ankra backup vaults provision` lets Ankra create the bucket.** Pass one
  of the organisation's Hetzner, UpCloud, DigitalOcean or Scaleway
  credentials (name or id) and a region, and the platform creates the
  bucket, mints or stores the access keys, verifies it and registers the
  vault; the vault reads `provisioning` until that finishes, and `--wait`
  blocks until it is `ready` (or exits non-zero with the failure excerpt).
  Hetzner alone is prompted for its Console-issued Object Storage key pair,
  because the Hetzner Cloud API cannot mint one; the other providers need
  nothing beyond the credential. `get` shows which credential a vault was
  provisioned via.

## v0.14.0-rc0 — 2026-08-27

### Added

- **`ankra backup vaults` manages the organisation's backup vaults from the
  terminal.** A vault is an S3-compatible bucket cluster backups are written
  to: `create` registers one (the access keys are prompted for when not
  passed as flags, the secret hidden, so they stay out of your shell
  history) and reports the platform's immediate credential check - a vault
  that fails verification exits non-zero with the failure excerpt instead
  of a green create. `list` shows every vault with its status and when it
  last verified, `get` describes one - including the failure excerpt when
  the last check failed - `verify` re-runs the check after rotating or
  fixing keys, and `delete` confirms first (or takes `--yes`). `get` and
  `list` take a vault name as well as an id and support `-o json|yaml`.
  Backup vaults are rolling out gradually: while the `backups` feature is
  not enabled for the selected organisation every vault command exits
  non-zero with "Backups are not enabled for this organisation." and says
  what to do about it (ask Ankra to enable the feature, or check `ankra
  org current`), rather than a bare 403.

### Fixed

- **`ankra cluster stacks clone` now reports the applications it cloned.**
  The platform clones application members alongside add-ons and
  manifests and answers with an `applications_cloned` count; the CLI
  dropped that field on decode and its summary listed add-ons and
  manifests only, so a stack whose only member was an application read
  as if nothing had been cloned. The count now decodes, prints as an
  `Applications:` line whenever it is non-zero, and is present in
  `-o json|yaml` output.

- **`kubectl` against an Ankra context no longer fails with "Cluster not
  found" when your selected organisation is not the one that owns the
  cluster.** The platform resolves a cluster reference inside the
  organisation the request is scoped to, so a cluster you have a grant on,
  whose id is right there in the kubeconfig server URL, came back as a bare
  404 that blamed the cluster - sending you to check access grants and RBAC
  for what was an organisation-selection problem. A cluster id the selected
  organisation does not have is now looked up across the organisations you
  belong to and the request runs against the one that owns it, so contexts
  written before `--org` was pinned into the exec args keep working across
  an `ankra org switch`. `ankra cluster kubeconfig add <id>` and
  `ankra cluster access` do the same lookup, so an id from another
  organisation writes a context pinned to the real owner instead of a
  context that 404s on first use. The cluster from `ankra cluster select`
  gets the same treatment, since that selection outlives the organisation
  chosen alongside it: omitting `--cluster` no longer fails where passing
  that very same id succeeds. Your selected organisation is never
  changed, and neither is an organisation you pinned yourself: `--org` and
  `ANKRA_ORG` are honoured as given, so a cluster that is not in the one you
  named is reported rather than quietly fetched from somewhere else. When
  the cluster genuinely is nowhere, the error names the organisation the
  request was scoped to and the ones that were searched - and only the ones
  that actually answered, so a lookup that failed is never reported as an
  absence.

## v0.13.0 — 2026-08-25

Promotes v0.13.0-rc0 through rc4 — the kubectl-shaped read surface
(`describe`, `events --for`, `top`, selector logs, `--previous`), stack
profiles carried from first draft to published version, organisation domains
and custom DNS zones, external MCP tool servers, the application CI
settings, env-secrets and registry-robot lanes, and working the AI board
from the terminal — and adds everything since: Ankra skills installed into
every AI assistant you use, the board's identity and the organisation's AI
kill switch from the terminal, and a true force stop on every self-managed
provider.

### Added

- **`ankra cluster <provider> stop <id> --force` is now a true force stop on
  every self-managed provider.** The platform side of `--force` grew teeth:
  it cancels every in-flight operation on the cluster, blocks new operations
  for 60 seconds so nothing freshly planned races the teardown, and lets the
  stop itself run no matter what - including on a cluster still being
  created. Proxmox VE and HPE Morpheus, the two providers whose `stop` had
  no `--force` at all, now accept it like the rest, and every provider's
  flag help spells out the full effect so you know an operation-cancelling
  stop is what you are asking for.

- **`ankra ai board-identity` and `ankra ai autonomy` put the AI settings a
  runbook needs behind a token instead of a browser session.** The sharpest
  gap cost real time: an organisation designates a board worker, every
  ticket escalates anyway, and the fix - giving the board an identity -
  existed only in the portal. `board-identity status` says outright when the
  board has none and names the fix, `provision` creates the identity
  (`--role operator|member|viewer`), and `revoke` stands it down.
  `ankra ai autonomy` is the organisation's AI switchboard: `status` reports
  whether AI is stopped, since when, by whom and why; `stop-all` and
  `start-all` work the hard kill switch; `pause --reason` and `resume` work
  the softer autonomy pause, and a pause reports what it switched off
  rather than claiming a silent success. The destructive verbs confirm and
  take `--yes`, and every command supports `-o json|yaml`.

- **`ankra skills install` now installs into every AI assistant you use, not
  just Cursor and Claude Code.** `--editor cursor|claude-code` covered two of
  the tools a team actually has open, so everyone else - Codex, GitHub
  Copilot, Windsurf, Gemini CLI, OpenCode, Cline, Zed, OpenClaw, the Claude
  app - either went without the skills or hand-copied them somewhere their
  assistant never read. `--client` replaces `--editor` (kept as a deprecated
  alias) and takes a repeatable, comma-separated list, `all`, or `auto`; with
  no `--client` at all, install now detects the assistants configured on the
  machine and does them together, falling back to Claude Code and Cursor when
  it finds none. `ankra skills clients` lists every supported assistant, what
  was detected, and where each one's skills would land.

- **Assistants that have no skills directory now get an index instead of
  nothing.** Claude Code and Cursor discover `SKILL.md` files by themselves;
  Codex, Copilot, Gemini, Windsurf and everything behind `AGENTS.md` do not.
  For those, install writes the skills into a client-neutral library and adds
  an index to the assistant's always-loaded instructions file - naming each
  skill, what it covers, and the path to open - inside the same managed block
  that already carried the Ankra routing rule. A project-scoped index names
  the repository-relative directory, so a committed `AGENTS.md` or
  `.github/copilot-instructions.md` works on every teammate's machine.

- **`ankra skills install --client claude-app` writes uploadable skill
  bundles.** The Claude app cannot read your filesystem, so install produces
  one `.zip` per skill - the skill directory at the archive root - ready to
  upload at claude.ai under Settings, Capabilities, Skills.

- **Ankra workflow commands are installed alongside the skills.** Skills are
  matched against whatever the user happens to say; a workflow is a named
  entry point for a job that spans several of them. `/ankra-ship-service`,
  `/ankra-connect-app`, `/ankra-triage`, `/ankra-promote`, `/ankra-harden`
  and `/ankra-profile` are written in each assistant's own command format
  (Claude Code and Cursor commands, Codex prompts, Copilot `.prompt.md`,
  Gemini TOML, Windsurf workflows, Cline workflows). Skip them with
  `--no-workflows`.

- **Two new skills for the parts of onboarding that had none, and a
  `/ankra-new-cluster` workflow.** `ankra-getting-started` is the ordered path
  from an empty organisation to a running application - credentials, the
  GitOps repository and the domain settled before the first cluster, because
  all three are wired at create time and painful to retrofit.
  `ankra-domains-dns` separates the four things that get conflated: the
  organisation root domain, a cluster's generated subdomain, a custom DNS zone
  served with your own credential, and the preview domain PR demos publish
  under - including that Ankra publishes nothing on a preview domain you own,
  so an unpublished wildcard costs you the URL and the TLS together.

- **Six new skills covering the work that spans several parts of the
  platform.** `ankra-applications` (source code to a running deployment on one
  or many clusters, registries, environment secrets, auto-deploy, PR demos,
  publishing as a catalogue add-on), `ankra-app-integrations` (wiring an app
  to an LLM gateway, Harbor, a database or an internal API with the
  credentials that already exist), `ankra-stack-profiles` (builder drafts,
  parameters, option sets, publishing and launching across a fleet),
  `ankra-troubleshooting` (operations, events, `--previous` logs, `top`,
  PromQL, and what each symptom classifies as), `ankra-security` (tokens and
  MCP scopes, roles, cluster access grants, credential scope, scanning
  findings, agent autonomy) and `ankra-ai-agents` (model provider and
  catalogue, MCP tool servers and per-tool role grants, agent runs and
  transcripts, the AI board).

### Changed

- **`ankra-cloud-clusters` and `ankra-managed-kubernetes` documented commands
  and flags that do not exist.** Between them they told an agent to run
  `ankra cluster ovh node-group|upgrade|scale|ssh-keys` (all removed in favour
  of the provider-agnostic `ankra cluster node-group|upgrade|scale|ssh-keys`),
  `--wait` on a provider `create` (never existed), `deprovision --auto-delete`
  (removed), `ankra cluster managed options` and `managed upgrades` (neither
  exists), `--provider mks` (it is `ovh_mks`), `--cluster-id` on
  `managed import` (it is `--provider-cluster-id`), and
  `--node-pool-autoscaling-min/max` / `--autoscaling-enabled` (they are
  `--autoscaling`, `--autoscaling-min`, `--autoscaling-max`). Every one of
  those makes an agent emit a command that fails. `ankra-cloud-clusters` also
  claimed `provision`/`deprovision` were a power-off, when deprovision is a
  teardown that releases cloud resources and uninstalls every stack.

- **`ankra-cloud-clusters` now covers cluster creation properly**: all seven
  providers, the discovery commands that list the regions and instance
  families a credential can actually deploy, k3s vs kubeadm and etcd topology,
  the `--external-cloud-provider` / `--include-networking` / `--include-dns`
  batteries, committing the generated stack to a GitOps repository with
  `--gitops-repository` at create time, OVH availability zones, and the
  difference between power, teardown and delete. A new `reference.md` carries
  the per-provider instance-family guide, role sizing, GPU node groups, the
  create-flag map and the cost traps.

- **`ankra-import-cluster` and `ankra-observability` taught the silently-broken
  `parents` shorthand.** Both showed `parents: - manifest: <name>` in their YAML
  examples, and the import skill's field reference endorsed it - but the
  parser requires a `kind` + `name` pair and silently drops anything else, so
  every dependency edge written that way vanishes while local and server-side
  validation both pass. This is the exact trap `ankra-stacks-addons` already
  warned about; the other two skills were teaching it. Both now use the
  `kind`/`name` form, and the import skill documents the trap and the
  `ankra cluster stacks list <stack> -o json` verification.

- **`ankra-alerts-webhooks` rewritten against the real `ankra alerts`
  surface.** The skill predated the CLI entirely - no commands, just concepts.
  It now covers destinations (webhook URLs, Slack/Teams bot channels via
  `destinations channels`, payload templates), routes (kind/severity/cluster
  filters, include/exclude modes, priorities and `--stop-on-match`),
  `routes preview` with the `--alert-id` dedup caveat, and the
  `test`/`test-url` delivery checks that exit non-zero for CI.

- **Gaps filled across the catalogue.** `ankra-helm-registries` gained the
  registry management surface (`registries create|sync|sync-jobs`, spec-file
  form, `--exclude-charts`) and chart discovery (`ankra charts
  list|search|info|values|template`); `ankra-observability` gained the
  metrics wiring and reading surface (`cluster metrics`, `top`);
  `ankra-getting-started` gained the organisation playground as the
  zero-credential first cluster; `ankra-cli` gained the support-request
  surface and the beta update channel; `ankra-gitops` gained
  `ankra cluster gitops status` and the create-time `--gitops-repository`
  wiring. `ankra-gitops` and `ankra-cicd` no longer credit syncing to
  ArgoCD - deploys roll out via the Ankra engine.

- **The `ankra-cli`, `ankra-sops-secrets`, `ankra-stacks-addons`,
  `ankra-cicd` and `ankra-platform-principles` skills now match the CLI they
  describe.** `ankra-cli` documented `ankra org select`, which does not
  exist - the command is `ankra org switch` - and predated applications,
  stack profiles, tickets, agents and the exit-code contract.
  `ankra-sops-secrets` documented `ankra cluster encrypt -f <file>`, which is
  not the signature: `encrypt` names keys with `--key` and takes cluster mode
  or file mode, and `encrypt --set` is how a new secret value is changed
  without committing plaintext first. `ankra-platform-principles` gained the
  routing map from a request to the right skill.

- **`ankra skills uninstall` with no `--client` now undoes what install
  did.** It resolves to the assistants that actually carry an Ankra install,
  rather than defaulting to Cursor, and a full uninstall also removes the
  workflow commands it wrote.

## v0.13.0-rc4 — 2026-08-25

### Added

- **`ankra tickets` works the AI board from the terminal, and answers the
  choice a blocked ticket is waiting on.** When an Ankra agent finds more
  than one way forward it blocks the ticket on a decision, and until now
  that choice could only be answered on the ticket page. `ankra tickets
  list` shows the board with a WAITING ON column that tells "your decision"
  apart from a plain block, a plan awaiting approval and a review; `ankra
  tickets get T-8` prints the agent's question with every option it offered,
  its summary, and a `*` on the one the agent recommends; `ankra tickets
  decide T-8 --option a` records that choice, `--answer "..."` answers with
  something else in your own words, and both together record the option with
  your note beside it. The answer lands on the timeline as a `Decision:`
  comment and the agent resumes from it without re-asking. `events`,
  `comment` and `transition` complete the lane, every command takes
  `-o json|yaml`, and a ticket is named by number (`8`, `T-8`) or UUID. An
  option that was never offered, and a ticket that is not waiting on a
  decision, are refused before the call is made. Requires cluster#1904 on
  the platform.

- **`ankra application registry robot` mints, rotates and revokes the push
  robot for one application.** Applications used to log in to the registry
  with a robot shared by the whole organisation, and an application
  publishing to a Harbor you operate got none from Ankra at all - you
  created one by hand and pasted it into the repository's Actions secrets.
  `robot ensure` mints the application's own robot and stores its login in
  the repository, `robot get` shows it, `robot rotate` replaces the secret,
  and `robot revoke` deletes it, so a leaked secret is rotated for that one
  application. On a registry you operate, name a credential with project
  administrator rights as `ankra application registry set
  --admin-credential <name>` and Ankra mints there too; without it your
  robots stay yours and untouched. Requires cluster#1868 on the platform.

- **`ankra application registry set` describes a registry whose repository
  layout is not Ankra's.** A monorepo's images were always addressed as
  `<project>/<app>/<component>`, so a registry that had been publishing
  `commerce-images/backend` for months looked unpublished.
  `--flat-repositories` uses `<project>/<component>` instead, and
  `--component-repository backend=commerce-backend` names a component's
  repository outright where the names differ altogether - both are used by
  publish readiness, the deploy gate and the generated workflows. Requires
  cluster#1878 and cluster#1884 on the platform.

- **`ankra application credential get|set` re-binds an application to
  another GitHub credential.** An application created against an App
  installation that cannot reach its repository had to be deleted and
  recreated; `ankra application credential set <application-id> --credential
  <name>` moves it instead, and `get` shows what it is bound to. Requires
  cluster#1878 on the platform.

- **`ankra cluster domain` reports the domain hostnames are actually
  published under.** An organisation serving its own domain from a custom
  DNS zone was still told its cluster domain was the generated
  `<cluster>.<org>.ankra.cc`. The command now prints a **Public domain**
  line whenever the resolved domain differs from the generated zone, and
  says which zone publishes it - the same value `${{ ankra.cluster_domain }}`
  resolves to. A backend too old to report one prints nothing extra.
  Requires cluster#1888 on the platform.

## v0.13.0-rc3 — 2026-08-25

### Added

- **`ankra cluster encrypt --key 'glob:<pattern>'` encrypts every key whose
  name matches - now and on every later platform re-encrypt, including keys
  added afterwards.** A pattern in `encrypted_paths` used to be escaped into
  a literal that matched nothing, and a hand-widened `encrypted_regex` in
  the sealed file was replaced by the platform's next write-back, so a
  Secret with a growing set of `DB_*` keys needed one `encrypt` per key and
  a new key committed in plaintext until someone noticed. `--key
  'glob:stringData.DB_*'` (only `*` is a wildcard; a leading `data.` or
  `stringData.` is accepted and ignored, as for an exact key) is recorded in
  `encrypted_paths` as written, which is the form the platform re-expands
  into the SOPS selector on every push. Exact keys keep their meaning
  byte-for-byte - a literal key containing a dot or a star is still matched
  literally; only the `glob:` prefix opts in. A pattern that matches no key
  fails, the same way a misspelled exact key does. Requires cluster#1867 on
  the platform. (PLA-798, support #1094)

- **`ankra org custom-dns-zones` serves your own zone from every cluster in
  the organisation - the ones you have and the ones you create next.**
  `ankra cluster custom-dns-zones` declared a zone on one named cluster, so a
  freshly created cluster came up with its ingress hostnames on your own
  domain dropped silently and its certificates stuck waiting for DNS that
  nothing was publishing. `ankra org custom-dns-zones add --zone <zone>
  --credential <name>` declares the zone once for the organisation: Ankra
  renders and reconciles one isolated external-dns for it on every cluster,
  each pinned to exactly the zone with its own record ownership, and on
  every cluster created afterwards without further declaration. `list` shows
  the organisation's declarations; `remove` withdraws one and tears down
  only the controllers Ankra rendered - clusters that declared the zone
  themselves keep theirs, and the zone's records are yours and are left
  untouched. `ankra cluster custom-dns-zones list` now shows a SOURCE column
  telling an inherited zone apart from the cluster's own, and a cluster's own
  declaration of a zone takes precedence over the organisation's on that
  cluster - the way to serve one zone with a different credential on one
  cluster. Requires cluster#1852 on the platform.

### Fixed

- **`ankra org domain --help` described the custom-domain lane as it was
  before cluster#1841.** It still said Ankra confines itself to one
  `<org_short_id>.<domain>` subzone and pins each cluster's external-dns to
  that cluster's subzone alone; a registered domain is adopted as the
  organisation's zone apex and every cluster's external-dns publishes
  anywhere under it. The help now says so, and points a zone hosted outside
  Ankra's own DNS account at `ankra org custom-dns-zones` instead.

## v0.13.0-rc2 — 2026-08-24

### Added

- **`ankra cluster custom-dns-zones` serves your own zones from a managed
  external-dns.** The external-dns Ankra provisions publishes only under the
  cluster's generated subdomain - its credential is scoped to that zone by the
  DNS provider - so ingress hostnames on your own zones were dropped silently
  and the answer was a hand-rolled second external-dns maintained outside the
  platform. Now `ankra org dns credentials create` stores your webhook
  credential (into the platform's secret store; no read surface returns it,
  because the URL embeds the token), and `ankra cluster custom-dns-zones
  add <cluster> --zone <zone> --credential <name>` has Ankra render and
  reconcile one isolated controller for that zone, pinned to exactly it with
  its own record ownership so it can never fight Ankra's controller, yours, or
  another cluster's. `list` shows what a cluster serves, `remove` withdraws a
  zone and tears down only the controller Ankra rendered - the zone's records
  are yours and are left untouched. Re-creating a credential under the same
  name re-points every binding at once, which is how a rotated token rolls
  out. (PLA-788)

- **`ankra credentials repositories <id|name>` says which repositories a
  GitHub credential can actually reach.** `credentials list` prints a REPOS
  count and nothing anywhere broke it down, so when the count disagreed with
  reality there was no way to see which repository was missing. That is
  exactly the state a customer spent a day in: a credential reporting one
  repository, up, available and freshly synced, while every call against the
  repository it was bound to answered 404. The new command reads the
  installation's repositories live from the provider, lists them against the
  repositories Ankra needs from that credential, and names the ones required
  but unreachable. Worth knowing why the old number misled: the REPOS count is
  a cache refreshed by a sweep that only runs while the credential reports
  healthy, so a credential that breaks stops refreshing the very rows that
  would show it broke. This command does not read that cache. A listing that
  could not be read is reported as exactly that, never as an installation that
  reaches nothing. (PLA-786)

## v0.13.0-rc1 — 2026-08-24

### Added

- **`ankra application env-secrets` sets the environment an application's
  manifests read.** The keys come from the application's own generated
  manifests, and until now the only way to answer them was the portal, so a
  pipeline that could create, build and deploy an application still stopped
  at the one step that made it run. `list` reports which keys exist and
  whether each has a value; `set` stores one; `delete` clears it; `apply`
  seals the stored values into the running deployments and rolls them.
  Storing is deliberately not applying, and `set` says so. A value only ever
  travels inbound: no route hands a stored value back, `list` never carries
  one, and nothing here prints one. Pipe the value or let it prompt rather
  than passing `--value`, which your shell records in its history. An empty
  value is refused on every path, so the `--value "$UNSET_VAR"` footgun cannot
  quietly store a secret the workload will never match, and a key that is not
  an environment variable name is refused before it reaches a request path.
- **`ankra application auto-deploy get|set` reads and flips push-to-deploy.**
  The read carries the newest build the platform observed on the tracked
  branch alongside the switch, so you can tell auto-deploy that is off from
  auto-deploy that is on and has had nothing to pick up. `set` requires
  `--enabled` explicitly: turning unattended deployment on and turning it off
  are both deliberate acts, and neither is a safe default to infer.
- **`ankra application settings get|set` reads and sets the organisation's CI
  runner label.** Generated pipelines used to carry a hardcoded
  `ubuntu-latest`, so an organisation whose GitHub-hosted runners are refused
  (Actions billing in arrears, or a spending limit) was handed a pipeline it
  could not execute. Any member may read it; only an organisation admin may
  change it. `--clear` returns future generations to the default.
- **`ankra application demo fix-build` repairs a branch with no demo image.**
  `demo build` is the check that reports no image exists for a branch, and it
  was already in the CLI; the remedy for exactly that answer was portal-only,
  because the endpoint had no bearer twin. It has one now (cluster#1717), so
  the check and its fix are finally on the same surface. Ankra applies its own
  deterministic fixes first and, when those cannot produce an image, dispatches
  a mission agent that investigates the repository and opens a pull request.
- **`ankra application manifest-addon` completes the add-on publishing lane.**
  `publish-addon` and `published-addon` already turned an application's
  manifests into a catalog entry and reported what that produced; there was
  then no way to inspect, compare, install or withdraw it without the portal.
  `get`, `diff --to`, `install --cluster-id`, `unpublish` and `delete` close
  that. `unpublish` and `delete` are not the same act and the prompts say
  which is which: unpublishing withdraws the catalog entry and leaves what is
  installed running, while deleting undeploys every installation that came
  from it.
- **`ankra cluster playground destroy <cluster_id>` tears the organisation's
  playground down.** The platform has served the DELETE since playgrounds
  shipped; only the CLI could not reach it, so `create` and `status` had no
  matching way out. It is idempotent — an environment already deprovisioning
  or removed answers its current phase rather than an error. It also has a
  second job: a live playground publishes a wildcard DNS record in the
  organisation's zone, that record is reconciled rather than written once,
  and it is therefore the one blocker of `ankra org domain set` that deleting
  cannot clear. Destroying the environment is what clears it.
- **`ankra org ai-environment get|set` reaches the preview settings.** The
  demo base domain, ingress class, TLS secret and certificate issuer are the
  fields you script when standing up on-demand environments on your own
  domain, and until now the CLI wrapped only the organisation's root domain
  through `ankra org domain`, a different setting on the same screen with a
  far wider blast radius. Only the flags you pass are written, and passing
  one with an empty value clears that field alone, so a script can set the
  base domain without disturbing an issuer somebody else configured. Saving
  reports back what previews will actually do: where they would be served
  over plain http, or where their hostnames will not resolve, the response
  says so rather than succeeding without comment. `ankra org domain --help`
  now names the preview domain as the separate setting it is and points at
  this command, which is the confusion that cost a customer a day.
  (PLA-773)

### Changed

- **`ankra cluster domain <cluster> --remove` now holds.** Removing a
  cluster's domain and watching it reappear about fifty seconds later, active
  and under the same label, was the reason the documented root-domain switch
  could not be completed: every removal was reverted before the next one
  could be made. The removal is now recorded as a deliberate act, so nothing
  re-creates the zone — not the external-dns Ankra runs on the cluster, and
  not the discovery that mints zones for clusters that have none. A read
  reports `Opted out: yes` for as long as the hold stands, which is what
  distinguishes a domain that is gone from one that is between passes.
  `--enable` withdraws the hold and re-creates the zone under the
  organisation's current root, under exactly the name it had before.
- **A refused `ankra org domain set` now separates the blockers you can clear
  from the ones you cannot, and names what to remove instead.** DNS records
  the platform publishes and re-asserts are listed apart from your own, with
  the writer named, because telling an admin to `ankra org dns delete` a
  record the playground provisioner writes back on its next pass is advice
  that cannot work. Live playground environments are listed outright, with
  the command that destroys them. The cluster-domain section now also says
  what those clusters' external-dns will do about the removal, and that a
  root switch never re-labels a zone — labels come from the cluster id, so
  `--txt-owner-id` and any GitOps path built from one survive the switch
  unchanged.
- **`ankra org domain --help` and `ankra org domain set --help` state what
  Ankra does to the domain you register.** Ankra creates one subzone,
  `<org_short_id>.<domain>`, and works only inside it: records already
  published at the apex or under any other name are never read, written or
  deleted, by the switch or by anything Ankra runs afterwards. A domain that
  already serves production hostnames is safe to register on that count, and
  it is now written down rather than something to infer.

### Fixed

- **`cluster get services` and `cluster get ingresses` print the address the
  load balancer actually has.** `EXTERNAL-IP` read `spec.externalIP`, a field
  the Kubernetes Service API does not have (the real ones are
  `spec.externalIPs` and `status.loadBalancer.ingress`), so the lookup
  returned nothing and the column rendered `<none>` for every service no
  matter what the API served. An ingress row hardcoded its `ADDRESS` and
  `PORTS` cells to empty. Both now follow kubectl's rule, reading
  `status.loadBalancer.ingress` and falling back to `<pending>` on a
  LoadBalancer with no address yet. This one cost a customer two wrong turns:
  reading `<none>` for 31 days, they reported their cloud load balancer as
  unprovisioned when it was healthy the whole time and only the column was
  lying. Addresses render in full rather than truncated, because these
  commands reject `-o wide` and a truncated address would reintroduce the
  same problem. (PLA-787)

- **Publishing a stack profile draft no longer reports a failure on work
  that succeeded.** Publishing does its whole job on the request path in one
  transaction (redact, derive parameters, insert the version, move
  latest/current), and on a profile of any size that can take longer to
  answer than the shared client's 30-second response-header deadline. The
  transport gave up while the platform was still working and the CLI printed
  `http2: timeout awaiting response headers`, on a publish that then landed.
  Publishing and instantiating a profile now ride a lane without that
  deadline, bounded by the overall five-minute timeout instead. If one does
  still time out, the CLI no longer calls it an error: it says the server may
  have completed the write, names the command that settles it, and names what
  a blind retry would do. Publishing a still-open draft twice mints two
  versions, which is exactly what the old message invited.

- **Every per-application command now accepts the application's name where it
  takes `<application-id>`.** `application list` prints names, so a name is
  what a user passes to `application branches`, `application demo list`,
  `application demo config get` and the rest — and each of those answered a
  bare `500 Internal Server Error`, because the name travelled to the
  backend's uuid-typed lookup unchecked. A name is now resolved through the
  same server-side search the `list` command uses, exactly the way
  stack-profiles, credentials and clusters already resolve theirs: a uuid
  passes straight through, an unknown name says to check
  `ankra application list`, and a name two applications share lists the
  candidate ids instead of picking one. The lookup walks every page of the
  listing, so a name still resolves in an organisation with more
  applications than one page holds, and a lookup that cannot run says so
  rather than sending the name on to be rejected. An empty argument — an
  unset variable in a script — is now refused as the usage error it is,
  instead of searching with no filter at all. A name that matches no
  application exits 3 (not found), the same code an id that does not exist
  already produced, and an ambiguous name exits 2. A lookup that cannot be
  completed — the listing failed, was unreadable, or was too large to read
  to the end — reports that instead of answering from what it managed to
  read. (PLA-786)

## v0.13.0-rc0 — 2026-08-22

### Added

- **`ankra org mcp-servers` registers external MCP tool servers agent runs
  can call — without a credential ever crossing the wire in a form the
  platform would store.** The group covers the whole lifecycle: `catalog`
  lists the curated adapters (Sentry, and friends) with the exact credential
  header form each provider expects; `add` registers a server; `get`, `list`,
  `update`, `remove`, `enable`, and `disable` manage it; `health` and `tools`
  probe reachability and the tool inventory; and `grants`/`grant`/
  `revoke-grant` gate which organisation role may call which tool. The
  interesting part is `add --secret-header`: the CLI first stores the header
  value in an organisation secret slot and registers the server with the
  slot's `${SECRET_SLOT:<id>}` sentinel, because the backend refuses
  plaintext under sensitive-looking header names — pass
  `Authorization=<value>` inline, or just `Authorization` to be prompted with
  hidden input. Pairing `add --adapter <key>` with no `--allowed-tools` seeds
  the allow-list from the adapter's recommended tools, so the safe default
  configuration is also the laziest one to type. Servers resolve by name or
  id everywhere, deletion confirms unless `--yes`, and every read supports
  `-o json|yaml`.
- **`ankra cluster logs --previous` reads the log a crash-looping container
  left behind.** When a container is in CrashLoopBackOff the only output
  worth reading belongs to the instance that already died, and nothing in
  the CLI could reach it — the one case where you most want to avoid handing
  out a kubectl grant was the one case that forced you to. `--previous`
  (`-p`) asks the platform for that terminated log; because the log is closed
  it is always a bounded read, so it ends on its own instead of hanging on a
  stream that can never produce another line. It needs a platform and a
  cluster agent that carry the parameter; an older agent serves the current
  container's log instead.
- **`ankra cluster logs -l <selector>` and `--all-containers`** read more
  than one container per invocation. A three-replica Deployment used to mean
  listing pods to learn the hashed names and then three separate commands;
  now one selector reads them all, and `--all-containers` expands each pod to
  every container it declares — init and ephemeral containers included, which
  is where a stuck pod's real error usually is. With more than one target
  each line is prefixed `[pod]` or `[pod/container]` so the interleaved
  output stays attributable, and a following read is capped at five
  concurrent streams rather than silently opening one connection per replica.
  `logs` also gains `-o json|yaml`, which groups the output per target for a
  pipeline to parse.
- **`ankra cluster describe <kind> <name>`** answers "why is this not ready?"
  in one call. `cluster get` returned lists and manifests, so conditions,
  per-container state, and the object's events had to be assembled by hand
  from three commands. `describe` prints the object's conditions, a pod's
  container statuses with the detail that explains them (CrashLoopBackOff and
  its exit code, ImagePullBackOff and its registry error, restart counts),
  and the events whose `involvedObject` is that resource. Kubectl's
  spellings work — `pod`, `pods`, `po`, `Pod` — and a kind outside the
  built-in set is reachable with `--group`/`--api-version` (both are
  required, so a custom resource that does not serve `v1` fails with a clear
  message rather than an empty read). `-o json|yaml` emits
  `{object, events}`. Describing a Secret redacts its values to byte counts
  and lists the keys, like `kubectl describe` does: the point of these
  commands is to need a kubectl grant less often, not to make reading secret
  material easier than kubectl makes it. Use `cluster get secrets <name> -o
  yaml` when you actually want the values.
- **`ankra cluster events --for <kind>/<name>`** scopes an event listing to a
  single object's `involvedObject` with a server-side field selector, rather
  than filtering a namespace-wide list by name. That is the difference
  between "the pod is Pending" and "no node matches the nodeSelector".
  `--type Normal|Warning` narrows further, and `-o json|yaml` prints the raw
  events. `ankra cluster get events` gains the same two flags while keeping
  its existing output, its `[name]` argument, and its `resource_responses`
  envelope under `-o json|yaml`, so nothing already scripted against it
  changes.
- **`ankra cluster top pods|nodes`** shows live CPU and memory from the
  Kubernetes metrics API. `cluster metrics` queries Prometheus, which is the
  right tool for trends but the wrong one for "which container just got
  OOMKilled" — and it needs Prometheus to have been installed at all.
  `top` reads metrics-server directly, so it works on any cluster that has
  one. `top pods` takes `--containers` for a per-container breakdown and
  `--sort-by cpu|memory`; `top nodes` shows usage against each node's
  allocatable capacity. A measurement is only meaningful live, so the read
  bypasses Ankra's resource cache, and an answer that comes back from the
  cache anyway (an offline cluster) is refused rather than rendered as if it
  were current.
- **Profile choices can now be authored from the terminal, and `apply` can
  show what it would deploy.** `stack-profiles drafts annotate` gains
  `--default`, `--type`, `--enum` and `--required`, and `--add --enum a,b`
  declares an input the draft does not have - such as a **Model size** choice
  that no manifest references - born with its enum values as choices, which
  is what keeps the platform from dropping it on the next save. The new
  `stack-profiles drafts options set <draft>
  --parameter model_size --value 32b --set model_id=Qwen/Qwen3-32B --set
  max_model_len=28672` adds or updates one choice and the inputs it answers
  (declaring the input if the draft does not have it yet; `--unset` drops an
  assignment; `options remove` drops the choice), with the rules
  publish enforces - no secret targets, no choice driving another choice -
  refused on the spot. `drafts get` lists each input's choices. And
  `stack-profiles apply --dry-run` prints every input with the value it
  would deploy with and where that value comes from (`--set`, `choice
  model_size=32b`, `default`), names the required inputs still unset, never
  echoes a secret, and creates nothing - no cluster needed.
- **`ankra stack-profiles get` shows what each choice of an input sets.** A
  profile can now offer an input whose choices answer other inputs — a
  **Model size** of `8b` or `32b` that also moves the model id, the context
  length and the model-store size. Below the parameters table, `get` prints
  a `Choices for <input> (--set <input>=<value>)` block per such input,
  listing every choice, its label and reasoning, and the `sets name=value`
  lines it applies, so you can read what `--set model_size=32b` will do
  before you `apply`. The platform resolves the choice server-side, so
  `apply --set model_size=32b` with no other bindings deploys the whole
  set; a `--set` of your own on one of those inputs still wins.
- **`ankra org domain get|set` reads and writes the organisation's own Ankra
  root domain.** Every Ankra-generated hostname — the organisation's delegated
  DNS zone, its clusters' domains, and the preview hostnames built from them —
  nests under a root domain that defaults to `ankra.cc`. Registering your own
  was portal-only; it is now scriptable against the same backend setting the
  portal writes (AI > Settings > Workspaces, "Custom Ankra domain").
  `set --default` returns the organisation to the platform default. When the
  switch is refused because zones or records still live under the old root,
  the error lists exactly which cluster domains and which DNS records are
  blocking it, and the command that removes each.
- **`ankra org dns zones` lists every cluster domain in the organisation.**
  The inventory a root-domain switch has to clear: cluster, zone fqdn, and
  state. Previously the only way to discover a cluster's domain was
  `ankra cluster domain <cluster>`, which created one where none existed.
- **`--sort <column>` and `--order asc|desc` on the main list commands**
  (`cluster list`, `cluster addons list`, `org list`, `credentials list`,
  `tokens list`) let you order the output by any rendered column — e.g.
  `ankra cluster list --sort created --order desc` puts the newest clusters
  first. Sorting happens on the raw values, so timestamp columns order
  chronologically rather than by their "2 days ago" display text, and the
  same order applies to `-o json|yaml`. Without `--sort` the server order is
  unchanged, and an unknown column exits with the usage code and lists the
  valid ones. (`helm registries list` keeps its existing server-side
  `--sort-by`/`--sort-order` flags.)
- **`ankra stack-profiles` now carries the profile's whole life, not just the
  read half.** The portal could create a profile from a deployed stack, edit
  its catalogue metadata, snapshot new versions, roll the current-version
  pointer, diff versions, list the fleet's deployments, share it with other
  organisations, review community suggestions, run throwaway demos, manage
  its logo, and delete it — the CLI could only list, get, export, import, and
  apply. New subcommands close the gap: `create`, `update`, `delete`,
  `save-version`, `set-current-version`, `version`, `diff`, `deployments`,
  `share list|add|remove`, `suggestions list|get|approve|reject|withdraw`,
  `demo list|launch|detail|logs|stop`, and `logo get|set|clear`. The
  `drafts` family gains `validate`, `rebase`, and `submit-suggestion`.
  `delete` prompts for confirmation unless `--yes` is passed; every new
  command supports `-o json|yaml`, and `stack-profile`/`stackprofiles`/
  `stackprofile` now resolve as aliases of the family.
- **`ankra application ai-config get|set|clear`** reads, replaces, and resets
  the per-application AI lane configuration (pull request review, demo URL,
  and the rest) that the portal's application Settings page manages — `set`
  takes the JSON document `get -o json` prints, and `clear` returns the
  application to the organisation's defaults after a confirmation.
- **`ankra application publish-addon` and `published-addon`** publish the
  application's generated manifests to the organisation catalogue as a
  manifest add-on and read the published state back.
- **`--include-dns` on every `ankra cluster <provider> create`** (UpCloud,
  DigitalOcean, Hetzner, OVH, Proxmox, Morpheus) completes the create flag
  trio beside `--external-cloud-provider` and `--include-networking`. The
  platform gives a new cluster its own subdomain under `ankra.cc` and installs
  external-dns unless asked not to, and the CLI had no way to ask: every
  CLI-created cluster took the delegated subzone whether or not it wanted one.
  It stays on by default, matching the portal wizards and the server, and is
  independent of the other two — `--include-dns=false` keeps the ingress
  stack.
- **`ankra cluster scaleway|proxmox|morpheus bastion`** now exists. The
  platform mounts the bastion health and diagnose endpoints for all seven
  providers that carry node groups, but the CLI registered the group on only
  four, so `ankra cluster proxmox bastion status` did not exist even though
  the endpoint behind it answered. Each group carries what that provider can
  actually do: `status` everywhere, `diagnose` on Proxmox and Morpheus, and
  neither `resize` (the CLI has no bastion instance-type call for these three)
  nor `diagnose` on Scaleway, whose managed Public Gateway is probed by the
  health loop but has no SSH job lane.
- **`ankra cluster upcloud create --cni`** selects the container network
  interface for k3s clusters (`flannel`, `calico`, or `cilium`; the platform
  default applies when omitted), closing a gap where the CNI was only
  choosable from the portal wizard and the API.

### Fixed

- **`ankra cluster domain <cluster>` no longer creates a DNS zone when you
  are only looking.** The command's help called it an idempotent lookup, but
  it was backed by a POST: checking a cluster's domain enabled one on a
  cluster that did not have it — and every zone under the old root blocks an
  organisation root-domain switch, so the read-looking command added blockers
  to the very migration an operator was trying to run. The plain command is
  now a read (a cluster without a zone reports state `none`), and creating a
  zone is the explicit `--enable`. Scripts that relied on the bare command to
  enable a domain must add `--enable`.
- **`ankra cluster apply` no longer drops a manifest's or addon's `group`
  label.** The platform's IaC export writes an organizational `group` on
  manifests and addons, but `apply` never read the key and the request it
  built had nowhere to put it. Applying an exported ImportCluster therefore
  flattened every group in the stack — silently, with `apply` and `validate`
  both reporting success, and permanently, because apply also prunes what the
  file no longer declares. Groups now survive the clone-edit-apply round trip,
  and a `group:` that is not a quoted string is rejected instead of quietly
  becoming no group at all.

- **`ankra cluster upcloud create` no longer pins a network range that the
  platform refuses.** `--network-ip-range` defaulted to the literal
  `10.0.0.0/16` and the CLI always sent it, so on any UpCloud account that
  already holds a `10.0.x` private network the create came back
  `400 ... Network address 10.0.0.0/16 overlaps with an existing private
  network`. The guide's terminal equivalent of the create wizard broke exactly
  as printed. The flag now defaults to unset and an unset range is left out of
  the request, so Ankra derives a range that is free in the account — what the
  API, AI and portal lanes already do. Pass `--network-ip-range` only to pin a
  specific range.

- **`ankra cluster apply` no longer drops an addon's values or a stack's
  variables on the way to the platform.** Two keys of the ImportCluster
  dialect were never read: `configuration.values_base64` on an addon, and the
  stack-level `variables` map. Both are what the platform's own IaC export
  emits, so applying an exported file — the ordinary clone-edit-apply loop —
  installed every addon with chart defaults and left the stack with no
  variables at all, while `apply` and `validate` both reported success. The
  add-ons then ran unconfigured and the manifests reached the cluster with
  `${VAR}` still in them, failing typed fields outright. Apply now sends both,
  and a `configuration:` block it cannot turn into values is an error naming
  what it did find, rather than a silent fall back to chart defaults — both
  when the block uses a key this CLI does not read and when it gives a key
  the CLI does read the wrong type, such as a nested map where
  `values_base64` takes a string. A key it cannot read sitting *beside* one it
  can is a warning on stderr naming the ignored key rather than an error, so a
  file from a newer Ankra still applies.
  Because apply also prunes what the file does not declare, a config-only
  apply used to mis-configure and wipe in the same run.

- **`ankra cluster apply` can now read a manifest's `manifest_base64`, so an
  exported ImportCluster applies as exported.** The platform's IaC export
  writes a stack's manifests as `manifest_base64`, but apply only ever read
  the inline `manifest` or a `from_file` path and rejected anything else with
  "a manifest must set either 'manifest' (inline YAML) or 'from_file'" — so
  the ordinary clone-edit-apply loop failed on every exported file until each
  manifest was hand-decoded back into YAML. Unlike the addon values drop above
  this at least failed loudly, and nothing was ever mis-deployed. Apply now
  accepts the encoded form and passes the same string through to the platform,
  refusing content that is not base64 or does not decode to valid YAML.
  `manifest` and `from_file` keep precedence where a file sets more than one.

- **`ankra cluster logs --follow=false` now asks the platform for a bounded
  read instead of guessing when the backlog ended.** The route only ever
  followed, so the CLI had to infer the end of the tail from a two-second gap
  with no new line — which cost every scripted `--follow=false` run those two
  seconds, and cut the tail short whenever a busy pod happened to pause.
  The request now carries `follow=false`: the cluster snapshots the selected
  tail and closes the stream itself, and the CLI exits on that. Against a
  platform that predates the parameter nothing changes — the old idle-gap
  drain still ends the read. The stream's terminating frames ("stream
  complete", "stream idle timeout") also stop being printed as though they
  were log lines, in both follow and non-follow mode.

- **`ankra application add` no longer inspects the wrong repository when it is
  run from inside a Git hook.** `git commit` exports `GIT_DIR`,
  `GIT_INDEX_FILE` and friends into every hook it runs, and those variables
  outrank the directory the CLI addresses, so the command run from a
  pre-commit hook — or from `git rebase --exec`, or a CI step wrapped in one —
  read the hook's repository instead of the path it was given: the wrong
  owner/name, the wrong branch, and no error for a path that is not in a
  repository at all. Git invocations now drop the inherited
  repository-binding variables while keeping the user's SSH, credential and
  proxy settings.

### Changed

- **`ankra cluster <provider> bastion resize` no longer claims the node is
  resized before the cloud has touched it.** The command reported
  "resized to '<type>'" as soon as the platform had recorded the new instance
  type, while the provider's update job — the power-off, the resize, the
  power-on — had not started. The platform now hands back the operation
  carrying that job, so the confirmation says the instance type was *set*,
  names the operation, warns that SSH and NAT drop while the node cycles, and
  points at `ankra cluster operations list <operation_id>` for the part that is
  still running. A write that scheduled no cloud work (a stopped cluster, whose
  new type applies on start, or a resize already in flight) says so instead of
  printing an id there is nothing to poll for. `-o json|yaml` gains the
  matching `operation_id` field.

## v0.12.0 — 2026-08-18

Closes the loop on node-group cloud-init. A node group could already carry a
user-data document, but only over the raw API, and nothing could show what it
did on first boot; `--user-data-file` attaches the document and
`nodes cloud-init-log` reads the output back, so a provisioning script is no
longer debugged blind. Also makes `cluster reconcile` report the operations it
triggered instead of printing an empty success line on every cluster kind.

### Added

- **`ankra cluster <provider> nodes cloud-init-log` reads a node's first-boot
  output.** Node groups can carry a cloud-init user-data document, but its
  execution was invisible: there was no node-log surface, and the bastion SSH
  key belongs to the platform, so a failed provisioning script could only be
  inferred from symptoms. The new subcommand fetches `cloud-init status` and
  the tail of `/var/log/cloud-init-output.log` over the platform's bastion
  lane as a tracked read-only operation, for Hetzner, OVH, UpCloud,
  DigitalOcean, and Scaleway clusters.

- **`ankra cluster node-group add --user-data-file` attaches a cloud-init
  document to a new node group.** The platform applies it verbatim at first
  boot on every instance the group ever creates, replacements included (OVH
  clusters only). A file flag rather than a string flag, because the document
  is multi-KB YAML; documents over the platform's 65535-byte cap are refused
  before the request is sent.

- **`ankra cluster <provider> bastion status` and `bastion diagnose`.** The
  bastion is the one host the cluster agent sits behind, so when it goes down
  the agent goes quiet with it and the CLI had nothing to say about why —
  the platform's own verdict and its SSH diagnosis were reachable only from
  the assistant. `bastion status` prints the recorded verdict (reachable or
  not, which hop a failed probe stopped at, how many probes have failed in a
  row, and when it was last checked) without touching the host, so it answers
  even while the bastion is unreachable. `bastion diagnose` dispatches the
  provider's read-only diagnose job — sshd configuration, failed-login volume,
  disk, failed units, journal errors, listening ports, pending security
  updates — and blocks for its report, handing back an operation id to poll
  with `cluster operations list` if the job outruns the platform's two-minute
  wait. Both accept `-o json|yaml`. Providers whose gateway carries no
  diagnose job say so in `status` rather than offering a command that would
  only refuse.

- **`ankra demo deploy` selects and tunes individual components.** A monorepo
  demo is deployed as one pod per component, but the CLI was still
  single-workload: one global `--image-tag` and `--container-port` for the
  whole demo, and `demo list`/`demo detail` printed the raw JSON document the
  components were buried in. `--component NAME` (repeatable) narrows a launch
  to the components you name, `--component-tag`, `--component-port` and
  `--component-path` tune one component each, and `--entry-component` names
  the component that owns the demo host's root path instead of leaving it to
  the backend's heuristic. Omitting them all still deploys every recorded
  component, and the demo output now reports components rather than raw JSON.

### Fixed

- **`ankra cluster reconcile` now reports what actually happened.** It parsed
  a response shape the API never returns and printed an empty
  "Reconciliation request completed:" with exit 0 on every cluster kind,
  which read as "reconcile does not work for this cluster". It now reports
  "Reconciliation triggered: N operation(s) created", or the explicit zero
  case when stored state is already in sync.

- **`ankra application add` declares the image registry at create time.** The
  registry an application publishes to could only be declared after it
  existed, with `application registry set` — but the setup job generates the
  build workflow from the declaration the application is *created* with, so
  an application onboarded from the CLI got a workflow that logs in to the
  organisation's own Ankra registry and had to be regenerated by hand.
  `--registry-url` (with `--registry-credential`, `--registry-api-url`,
  `--registry-pull-secret`, `--registry-username-secret`,
  `--registry-password-secret` and `--registry-manage-actions-secrets`,
  mirroring `application registry set`) declares it up front, and the created
  application reports the registry it landed on. Without `--registry-url` the
  application still publishes to the organisation's Ankra registry project,
  exactly as before; the other registry flags need it and are refused on
  their own.

- **`ankra cluster validate --cluster` accepts a name again.** It sent the
  name verbatim as the `cluster_id` query parameter and the API rejected it
  with a 422 `uuid_parsing` error, while every other cluster command takes a
  name or an ID. It now resolves names through the clusters list; a 36-char
  UUID still passes through untouched.

## v0.11.0 — 2026-08-18

Promotes v0.11.0-rc1 through rc4 — stack profiles addressable by name,
organisation DNS records, application registry declaration, managed-cluster
discover and import, and the cluster domain command — and adds everything
since: a non-following logs mode, per-step operation results, alerting as
code, stack-profile drafts, and forced reclaim of leaked cloud resources.

### Added

- **`ankra cluster logs --follow=false` prints the backlog and exits.** The
  logs command always followed, so piping it into `grep` or a script hung
  until you killed it. `--follow` (`-f`) now defaults to true, keeping the
  familiar `kubectl logs -f` behaviour, and `--follow=false` returns as soon
  as the current backlog has drained.
- **`ankra cluster operations steps --results` shows what each step actually
  did.** The steps table only ever carried a status and an error excerpt; the
  scheduler's per-step result payload - the resources a teardown deleted,
  skipped, or failed to reclaim, or the full error body behind a truncated
  excerpt - was recorded by the platform but reachable only through the API.
  `--results` fetches it and prints each step's result under the table, and
  `-o json|yaml` gains a `step_results` list in step order so scripts can join
  it without a second call. Steps that never finished are listed as having no
  result rather than silently omitted.
- **`ankra alerts destinations` and `ankra alerts routes` bring alerting as
  code to the terminal.** Where alerts go and which notifications reach them
  was portal-only until now. `destinations list|get|create|update|delete`
  manage the webhook and chat-channel receivers (Slack, Microsoft Teams,
  Discord, PagerDuty, or any custom URL; channel-based Slack and Teams
  destinations take `--channel-id`, and `destinations channels` lists the
  channels the Ankra bot can post to), `destinations test` and `test-url`
  fire a sample notification and exit non-zero when the receiver rejects it,
  and `routes list|create|update|delete|test` decide which notifications
  reach which destination by kind, severity, cluster, and source, in priority
  order with include/exclude modes. Updates send only the flags you pass, so
  the rest of a destination or route stays untouched. Everything uses the
  same personal access token as the rest of the CLI and honours `-o json` and
  `-o yaml`, so the whole alerting setup can be scripted, diffed, and applied
  from CI alongside your clusters.
- **`ankra stack-profiles drafts` edits and publishes profile versions from
  the terminal.** Open a draft on an existing profile (or seed one from a
  deployed stack), see every parameter with `get`, and give each one the
  guidance the launch form shows under its field with
  `annotate --parameter <name> --description "..."` — this is how a profile
  author instructs the person filling in variables and secrets. `publish`
  cuts the version, `list` and `delete` manage open drafts. Drafts were
  browser-and-MCP-only until now; the platform gained bearer-token twins for
  the whole draft family in the same change.
- **`--force` on cloud cluster deprovision and stop now reclaims leaked cloud
  resources, on every provider that leaks them.** `ankra cluster deprovision
  --force` and the provider `stop|deprovision --force` commands (UpCloud,
  Hetzner, OVH, DigitalOcean, plus Scaleway stop) also delete the cluster's
  CSI-provisioned storage volumes and load balancers, which these providers
  never reclaim on their own and which keep billing after a plain stop or
  terminate. The backend deletes exactly the volumes recorded for the
  cluster - never another cluster's disks. Without `--force`, behaviour is
  unchanged, with one exception: a plain Hetzner stop or deprovision now
  keeps the cluster's volumes (previously it always deleted them, so a
  stopped Hetzner cluster restarted with empty storage); pass `--force` to
  get the old reclaim-everything behaviour.
- **`ankra application demo` speaks multi-component.** A monorepo demo runs
  every component as its own pod, and the CLI could neither steer that nor
  show it. `demo deploy` gains `--component` (repeatable) to narrow a launch
  to the components you name, `--component-tag`, `--component-port` and
  `--component-path` to tune one component each as `NAME=VALUE`, and
  `--entry-component` to say which one owns the demo host's root path
  instead of leaving it to the entry heuristic. Because the selection and
  the overrides ride the same request field, an override may only name a
  component `--component` selects, and the CLI says so rather than letting
  the launch silently narrow to that one component. `demo list` and
  `demo detail` now print a summary — every demo's components, which one is
  the entry, and each component's port, ingress path, image tag and pod —
  instead of a raw JSON document; `-o json` and `-o yaml` still emit the
  untouched payload, including the resource inventory and events the
  summary leaves out. `demo logs` gains `--component` to read the pod
  belonging to one component of a multi-component demo (and `--pod` to name
  one directly), so reading the API's logs no longer means finding its pod
  by hand.

### Fixed

- **`ankra application demo logs --tail` is no longer ignored.** The flag
  was sent as `tail`, but the endpoint reads `tail_lines`, so every demo log
  fetch silently returned the backend's default tail no matter what you
  asked for.

## v0.11.0-rc4 — 2026-08-17

Release candidate, superseding v0.11.0-rc3. Install it with `ankra config
beta enable && ankra upgrade`, or download a binary from the release page;
`ankra config beta disable` returns you to the stable channel.

### Added

- **`ankra cluster managed discover` and `ankra cluster managed import` adopt
  clusters that already run at the provider.** Discovery lists every managed
  Kubernetes cluster a credential can see (DOKS, UKS, GKE, OVH MKS, AKS, EKS,
  Kapsule) with its provider cluster id, location, version, status, node
  count, and whether it is already imported. Import adopts one by provider
  cluster id: the backend fetches the kubeconfig through the provider API and
  installs the agent automatically, so there is nothing to run against the
  cluster. Both were portal-and-API-only until now.
- **`ankra cluster domain` shows the cluster's generated public domain,
  enabling it if needed.** The call is idempotent, so it doubles as a lookup:
  a cluster that already has its ankra.cc zone reports the existing domain, a
  cluster without one gets the zone queued and reports it as `pending` until
  it publishes. Previously the day-2 opt-in was a raw API call.

## v0.11.0-rc3 — 2026-08-16

Release candidate, superseding v0.11.0-rc2 — rc2 predates `ankra org dns`
entirely. Install it with `ankra config beta enable && ankra upgrade`, or
download a binary from the release page; `ankra config beta disable` returns
you to the stable channel.

### Added

- **`ankra org dns` manages records in the organisation's own delegated
  zone.** Every organisation gets a zone of its own (`ankra org dns zone`), and
  until now the only way to point a memorable name at an add-on's generated
  hostname was the API. `list` shows every record with its reconciliation
  state, `add <name> <type> <content>` creates a CNAME, A, or TXT record under
  the zone — the zone fqdn is appended for you — `update` re-points one at a
  new target, and `delete` removes it. Records reconcile asynchronously, so a
  new or edited record reads `pending` until it is published to the
  authoritative nameservers and then turns `active`; a record that could not
  be published reports why in the `ERROR` column rather than sitting silently
  wrong.

- **`ankra application registry` points an existing application at a container
  registry you operate.** An application publishes into the organisation's own
  Ankra registry project unless it declares otherwise, and that declaration
  could previously only be made when the application was created — so an
  organisation whose builds push to their own Harbor had no way to correct an
  already-onboarded application, and Ankra kept reporting its images as never
  published. `registry get` shows the effective registry, the host and project
  it resolves to, and the image repository each component is expected to
  publish to, so you can compare them against where your builds actually push.
  `registry set --url oci://<host>/<project> --credential <name>` declares one;
  `registry clear` returns the application to the organisation's own registry.
  Setting a registry without `--credential` is allowed but warns, because
  without a credential Ankra can describe where the images live and neither
  read nor pull them.

### Fixed

- **`ankra org dns --ttl` no longer offers a range the nameservers will not
  serve.** The help advertised `30..604800`, but a record's ttl is capped at
  one day upstream, and anything longer used to be quietly reduced to that —
  so a record you set to a week reported a week back to you while resolvers
  were told one day. The accepted range is now `30..86400` in both the help
  and the platform, and a longer value is refused outright instead of being
  silently rewritten.

## v0.11.0-rc2 — 2026-08-16

Release candidate, superseding v0.11.0-rc1 — **do not use rc1**, the headline
change in it did not work.

### Fixed

- **Profile-name resolution actually resolves now.** The lookup asked the
  profiles endpoint for a page of 200, but it caps `page_size` at 100 and
  rejects anything larger. Because the lookup falls back to the reference you
  typed whenever listing fails — so that a working profile id never breaks on
  account of an unrelated endpoint — every name silently fell through to the
  API and produced exactly the `uuid_parsing` error the feature exists to
  remove. `ankra stack-profiles get llm-d` works in rc2; in rc1 it still
  failed.

## v0.11.0-rc1 — 2026-08-16

Release candidate. Install it with `ankra config beta enable && ankra upgrade`,
or download a binary from the release page; `ankra config beta disable` returns
you to the stable channel.

### Fixed

- **`ankra stack-profiles get`, `export-iac` and `apply` accept a profile
  name.** `stack-profiles list` prints a NAME column, so a name is the obvious
  thing to pass to the next command — but doing so leaked the API's raw
  validation dump (`uuid_parsing`, `expected an optional prefix of urn:uuid:`),
  which says nothing about what to do instead. The commands now resolve a name
  to its id, report an unknown name by pointing at `stack-profiles list`, and
  list the candidates when a name is ambiguous. A profile id is still used
  directly and costs no extra lookup, and if the profile listing is
  unavailable the reference is passed through unchanged so a working id never
  fails on account of it.

- **`--version` accepts the `v1` form the CLI itself prints.** Every Ankra
  surface labels profile versions `v1` — the LATEST column in
  `stack-profiles list`, and "Latest version: v1" in `stack-profiles get` —
  but the flag was an integer, so copying that value back gave
  `strconv.ParseInt: parsing "v1": invalid syntax`. Both `1` and `v1` now
  work, and anything unparseable fails with a message naming the accepted
  forms. Omitting the flag still means "the profile's current version".

### Security

- **The binaries are built with Go 1.26.6.** The toolchain was pinned to Go
  1.26.5, against which `govulncheck` reports four reachable standard-library
  vulnerabilities — including `encoding/asn1` recursion depth (GO-2026-5972)
  and Punycode label handling in `net/http` (GO-2026-5026) — all of them
  reachable from the CLI's own HTTP client and login paths, and all fixed in
  Go 1.26.6.

## v0.10.1 — 2026-08-13

### Fixed

- **The OVH availability-zone flags render their type in `--help` again.**
  Cobra takes the first backquoted text in a flag's usage string as the
  value placeholder, so the pointer to the discovery command turned into the
  placeholder itself and `--availability-zones` displayed as
  `--availability-zones ankra cluster ovh regions --with-zones` instead of
  `--availability-zones strings`. The flags themselves were never affected.

## v0.10.0 — 2026-08-13

Promotes v0.10.0-rc1 and rc2, and adds everything since: OVH availability
zones, a playground cluster per organisation, demo inspection and repair,
power schedules, GitOps repointing, and OpenRouter key management.

### Added

- **OVH availability zones.** An OVH cluster in a 3-AZ region such as
  `EU-WEST-PAR` or `EU-SOUTH-MIL` used to put every node, control plane
  included, in whichever single zone OVH picked. `ankra cluster ovh create`
  now takes `--availability-zones eu-west-par-a,eu-west-par-b,eu-west-par-c`
  to spread a cluster (control planes and etcd per role, workers per node
  group), and `node-group add` takes `--availability-zone` to pin one group
  to a single zone, which is what a workload on zonal storage needs. Zone
  names are region-scoped, so `ankra cluster ovh regions --with-zones` lists
  each region's type and its zones rather than leaving you to guess the
  spelling. Spreading requires at least 3 control planes, since fewer cannot
  hold etcd quorum through the loss of a zone.
- **`ankra cluster playground` creates a throwaway cluster for an
  organisation**, for trying the platform out without provisioning
  infrastructure of your own.
- **Demo inspection and repair.** `ankra application demo` gains detail,
  logs, config and fix subcommands, so a demo that will not come up can be
  diagnosed and corrected from the terminal.
- **`ankra cluster power-schedules`** manages scheduled stop and start for a
  cluster, so non-production estate can be parked outside working hours.
- **`--allow-repoint` on cluster apply** permits changing a cluster's GitOps
  source deliberately, instead of the change being refused or applied by
  accident. Repointing prunes what the new source does not define, so it
  stays opt-in.
- **`ankra ai openrouter set-key` / `remove-key`** manage the OpenRouter API
  key without going through the browser.

### Fixed

- **`ankra cluster apply` no longer implies it waited for the deploys.** It
  reported success once the definition was accepted, which read as "the
  workloads are up" when they had not started rolling out yet.
- **An add-on's configuration block survives an upgrade.** Upgrading a chart
  version dropped the configuration attached to the add-on.

## v0.10.0-rc2 — 2026-08-11

Second release candidate for v0.10.0. Two new command families: GitOps
source visibility (`cluster gitops status`) and chart introspection
(`charts template` and `charts values`), rendering a chart's manifests and
default values server-side from the same package Ankra deploys.

### Added

- **`ankra cluster gitops status` shows which GitOps repository a cluster
  actually syncs from.** Previously this was only visible in the browser: the
  new command prints the repository (owner/name and web URL), branch, stored
  Git credential, and provider, plus the last synced commit and time, the
  sync status and phase, and any pending commit or sync error. Supports
  `-o json|yaml` for scripting.
- **`ankra charts template` renders a chart's manifests without deploying
  anything.** The `helm template` equivalent for the Ankra catalog: the
  chart version is rendered server-side (no cluster connection) and printed
  to stdout as a `---`-separated multi-doc YAML stream with a `# Source:`
  header per document, ready to pipe into `kubectl diff` or kubeconform.
  `-f values.yaml` overrides the chart's defaults, `--release-name` and
  `--namespace` control the render context, and values problems (bad YAML,
  schema violations, template errors) fail with the exact Helm error a
  deploy would have produced — so broken values are caught before they
  reach a cluster. Chart NOTES.txt output goes to stderr, keeping stdout
  parseable.
- **`ankra charts values` prints a chart version's default values.** The
  `helm show values` equivalent: the decoded YAML lands on stdout, ready to
  redirect to a file, edit, and feed back to `ankra charts template -f`
  (`-o raw` prints the base64-encoded form). For both new commands the
  repository is resolved automatically when the chart name is unambiguous;
  `--repository` pins it.

## v0.10.0-rc1 — 2026-08-11

First release candidate for v0.10.0. Multi-key and whole-Secret encryption
for `cluster encrypt`, complete paginated listings (`--all`, no more silent
truncation), a dedicated StorageClass listing, and structured-output
consistency fixes.

### Added

- **`ankra cluster encrypt` can encrypt several keys in one run.** `--key`
  is now repeatable on both `encrypt manifest` and `encrypt addon`, in file
  mode and cluster mode alike, so encrypting a Secret with a dozen entries
  no longer takes a dozen invocations: all keys go through a single SOPS
  pass and a single write (one commit in cluster mode), every key is
  verified to be real ENC[...] ciphertext, and each one is recorded in
  `encrypted_paths`. `encrypt manifest` additionally gains `--all-data`,
  which selects every key under a Secret's `data` and `stringData`
  automatically - values that are already encrypted are skipped with a
  notice, and pointing it at anything other than a Secret fails naming the
  actual kind.
- **`ankra helm registries list --all` fetches every page.** The listing is
  paginated server-side (20 per page), and the CLI only ever showed the
  requested page — an organisation with 121 registries saw 20 rows with no
  sign that more existed. `--all` walks every page client-side and prints
  the complete set (mutually exclusive with `--page`).
- **`ankra helm registries get` can page through a registry's charts.** The
  chart listing attached to a registry only ever returned the first page;
  the new `--page`/`--page-size` flags select which chart page the response
  (and the `Charts: N (showing M on this page)` footer) reflects.
- **`ankra cluster get storageclasses` lists StorageClasses directly.**
  StorageClass was previously only reachable through `cluster get resources
  StorageClass --group storage.k8s.io`, and nothing told you the `--group`
  value it needed.

### Fixed

- **`ankra cluster manifests list` no longer silently truncates.** The
  client decoded the response's pagination envelope but never sent paging
  parameters, so clusters with more manifests than the backend's first page
  quietly lost the rest. The listing now walks every page.
- **`ankra cluster get <kind> -o json` stays parseable when nothing is
  found.** An empty listing printed `No <kind> found.` to stdout even in
  JSON/YAML mode, breaking `jq` pipelines; empty results now render as the
  structured envelope, and the human message is table-mode only.
- **`ankra cluster get pods -o json` emits one consistent shape.** Clusters
  that fit in one page got the full response envelope while clusters over
  100 pods got a bare pod array, so scripts saw a different document
  depending on cluster size. JSON output is now always the envelope, with
  every page's pods merged and the pagination describing the merged result.
- **`ankra cluster get resources <Kind>` now explains `--group`.** When a
  lookup finds nothing, the kind is outside the core API group, and
  `--group` was left unset, the empty message adds a hint naming the flag
  (e.g. `--group storage.k8s.io` for StorageClass), instead of an
  indistinguishable `No StorageClass found.`
- **Structured chart and registry listings carry complete metadata.**
  `ankra charts list -o json` pagination now includes `total_count`, and
  `ankra helm registries list -o json` rows now include the `kind` field
  the table always showed.

## v0.9.1 — 2026-08-10

A patch release. `ankra helm registries create` gains YAML spec support and
flag-based creation with a client-side URL scheme guard (closing the path to
the API's bare 500 on malformed specs), the never-functional MFA and
organisation RBAC command families are removed in favour of a browser
hand-off, and the AI model help examples name the current Expert model.

### Added

- **`ankra helm registries create` accepts YAML spec files and pure flag
  invocations.** `-f` now sniffs the file content, so the same command
  takes a JSON or a YAML spec, and a registry can be created without a
  file at all: `--name` plus `--url` (with optional `--credential-name`
  and repeatable `--exclude-charts`) build the spec for you. Exactly one
  of `-f` or `--name`/`--url` must be given. Flat specs with a URL scheme
  other than `oci://`, `http://`, or `https://` are rejected client-side
  as a usage error instead of being posted as an HTTP registry (the API
  answers such specs with an unhelpful 500), and a successful create now
  prints a reminder that `ankra helm registries sync <name>` triggers
  indexing immediately.

### Added

- **`ankra ai openrouter set|remove` makes OpenRouter bring-your-own-key
  scriptable.** `set` stores the organisation's OpenRouter API key — pass it
  with `--api-key`, pipe it on stdin, or omit both and a masked interactive
  prompt asks for it; the key itself is never echoed. `remove` deletes the
  stored key (confirming first, `--yes` to skip) and, when OpenRouter was
  the active provider, the organisation falls back to the Ankra-managed
  default. `ankra ai provider openrouter` activates a stored key and
  `ankra ai status` now shows the OpenRouter block alongside Anthropic and
  the legacy OpenAI-compatible endpoint.

### Removed

- **The MFA management and organisation RBAC commands are gone — none of
  them ever worked.** Every `ankra profile auth` API command (`status`,
  `totp start/confirm/remove`, `recovery-codes regenerate`, `passkeys
  list/remove`) and the whole `ankra org cluster-groups` /
  `ankra org assign` / `ankra org assignments` / `ankra org unassign` /
  `ankra org roles create` family called `/api/v1` routes the backend only
  serves to browser sessions, so every invocation since their introduction
  in v0.6.0 has failed with an API error. Two-factor settings and passkeys
  are browser flows by design (passkey enrollment needs a WebAuthn ceremony
  a terminal cannot run), so the CLI now ships a single `ankra profile auth
  open` command that opens Profile Authentication in the browser.
  `ankra profile auth passkeys open` still works as a deprecated alias and
  will be removed in v0.10.0. `ankra org roles` (listing the assignable
  roles) and all other `ankra org` commands are unaffected.

### Fixed

- **`ankra ai models create|update` help now names the current Expert
  model.** The `--model-id` examples still said `claude-opus-4-8` after the
  platform's Expert tier moved to Claude Opus 5, so the help text suggested
  a superseded model id. Because the hosted CLI reference is regenerated
  from this help text on every release, the stale example also kept
  reverting the corrected model id in `reference/cli/ai.mdx`.

## v0.9.0 — 2026-08-07

The stable v0.9.0 release promotes the v0.9.0 release candidates out of
prerelease. It adds two self-managed cluster families (Proxmox VE and HPE
Morpheus), brings the managed Kubernetes family to parity, gives every
provisioned provider per-node restart and bastion resize, introduces the
`agents` and `application` command families, lets agent-mode chat writes be
confirmed from the terminal, and fixes a long list of commands that were
decoding response shapes the API never sent.

### Added

- **Proxmox VE clusters are managed from the CLI.** The new `ankra cluster
  proxmox` family covers create, deprovision, stop/start, worker and
  node-group scaling, labels and taints, autoscaling, control-plane changes,
  node inspection and restart, SSH keys, Kubernetes upgrades, and discovery of Proxmox
  nodes, storages, bridges, and templates, plus `ankra credentials proxmox`
  for credential management.

- **HPE Morpheus clusters are managed from the CLI.** The new `ankra
  cluster morpheus` family mirrors the Proxmox surface (node restart excepted — the
  platform has no Morpheus restart lane) — full lifecycle,
  node groups, control plane, SSH keys, and upgrades — plus discovery of
  Morpheus groups, clouds, plans, layouts, and networks, and `ankra
  credentials morpheus` for credential management.

- **The managed Kubernetes family reaches parity.** `ankra cluster managed
  stop|start` drives provider-native stop/start where the provider supports
  it (AKS today), the new `ankra cluster managed node-pool update` command
  changes node counts and autoscaling settings in place, node pools take
  autoscaling bounds at create and add (`--autoscaling`,
  `--autoscaling-min`, `--autoscaling-max`), and Scaleway Kapsule joins the
  provider list (`--provider kapsule`, with `--private-network-id`).

- **Hetzner clusters can be stopped and started.** `ankra cluster hetzner
  stop <cluster_id>` releases the cluster's compute while preserving its
  saved topology, and `ankra cluster hetzner start <cluster_id>` re-provisions
  it (optionally `--scope control_plane`), matching the other self-managed
  providers.

- **Scaleway clusters now support lifecycle commands.** Use
  `ankra cluster scaleway stop <cluster_id>` to release compute while
  preserving the cluster definition, then `ankra cluster scaleway start
  <cluster_id>` to re-provision it (optionally `--scope control_plane`).

- **Scaleway clusters now have the same `nodes` commands as every other
  Ankra-provisioned provider.** `ankra cluster scaleway nodes list`, `nodes
  get`, and `nodes restart` were the only provider node surface missing from
  the CLI, even though the platform has served the Scaleway node routes and
  the `scaleway_restart_server` restart lane all along — so a Scaleway node
  could be restarted from the portal or the AI chat, but not from the
  terminal. `nodes restart` schedules a native reboot (falling back to a
  power cycle) as a tracked operation for any node the cluster reports,
  including the bastion/gateway. HPE Morpheus still has no `nodes restart`,
  matching the platform, which has no Morpheus restart lane.

- **`ankra cluster <provider> nodes restart` restarts a single node.** For
  Hetzner, OVH, UpCloud, and DigitalOcean clusters you can now restart any
  provisioned node - a control plane node, a worker, or the bastion/gateway -
  as a tracked operation. The platform schedules a native reboot (falling
  back to a power cycle); the node must be in the `up` state with no restart
  already in flight. Find the node ID with `nodes list`.

- **`ankra cluster <provider> bastion resize` changes the bastion instance
  type.** A new `bastion` command family (Hetzner, OVH, UpCloud,
  DigitalOcean) resizes the cluster's bastion/gateway node, following the
  same async accept/wait contract as node-group instance-type upgrades:
  submit-and-return by default, or block with `--wait`.

- **`ankra cluster <provider> nodes list` now shows provider status.** The
  node table gained a `PROVIDER_STATUS` column carrying the cloud provider's
  live status/power state (for example OVH `ACTIVE`/`SHUTOFF`) as last
  recorded by the provider read job, so a crashed or externally-stopped VM is
  visible before you act on it. Structured output (`-o json|yaml`) carries
  `provider_status` and `provider_power_state`.

- **See and stop what your AI agents are doing with `ankra agents`.** The
  new command family lists the organisation's dispatched AI agent runs
  (`ankra agents runs`, filterable by agent and status), shows one run in
  full (`ankra agents run <run_id>`), reads the run's session transcript —
  what the agent actually said and did — (`ankra agents transcript
  <run_id>`), and cancels a live run (`ankra agents cancel <run_id>`,
  organisation admins only): the platform interrupts the in-flight turn
  within seconds without pausing the agent itself. All four support
  `-o json|yaml` for scripting.

- **Agent-mode chat writes can now be approved from the terminal.** In agent
  mode every mutating tool halts the turn and emits an `action_proposal`
  frame, and the write only runs once that proposal is confirmed. The CLI
  parsed the chat stream but silently dropped that frame and had no way to
  answer it, so `ankra chat --mode agent "restart node worker-1"` appeared to
  do nothing — the proposal existed server-side but was invisible and
  unreachable. The stream now renders every proposal (tool, description, risk,
  whether it is reversible, parameters, expiry, and the action id), an
  interactive session prompts to run or discard each one, and
  `ankra chat actions confirm|reject|list` drives the same decision from a
  script. A confirmation refused because the cluster drifted since the
  proposal reports what happened and prints the ready-to-run `--force`
  invocation; a superseded action does not offer force, because forcing one
  cannot work.

- **Application management is available from the CLI.** `ankra application
  add .` detects a local GitHub checkout and starts application setup, while
  the application subcommands expose lifecycle, deployment, workflow,
  repository, security, publishing, and demo operations through the bearer
  API. `-o json|yaml` provides scriptable output.

- **A kube-gateway access denial now suggests the command that fixes it.**
  When `ankra cluster kubeconfig add` or `ankra cluster kube-token` is
  rejected with a 403 because the caller has no access grant on the cluster,
  the error now explains that an organisation admin can grant access and
  shows the exact invocation (`ankra cluster access grant <email>
  --cluster <name> --role view`) instead of leaving only the raw 403
  response to decipher.

- **Stack manifests and addons can carry an AGENTS.md.** Every manifest and
  addon entry in a stack spec now accepts `agents_md` (inline markdown) or
  `agents_md_from_file` (a repo-relative path, mirroring how the stack-level
  `description_from_file` works), so operational learnings live next to the
  resource they describe. The platform stores the content as a sibling file
  in the GitOps repo (`add-ons/<addon>/AGENTS.md`,
  `manifests/<name>.AGENTS.md`); omitting the field preserves what is
  stored, an explicit empty string clears it, and editing it never triggers
  a redeploy. `ankra cluster clone` transfers the referenced AGENTS.md files
  alongside the other stack files, and `ankra cluster addons upgrade` /
  `manifests upgrade` keep them intact.

- **`ankra cluster info` now shows the cluster's provider network
  identifiers.** For Ankra-provisioned clusters (DigitalOcean first) the
  details include a Network section with the VPC UUID, IP range, NAT
  gateway id, egress IP, and bastion droplet id/IPs — machine-readable via
  `-o json` — so operators no longer have to dig through per-node
  relationships to find the VPC a cluster lives in.

- **Secrets can be set and encrypted in a single commit.** `ankra cluster
  encrypt manifest` (cluster mode) now accepts repeatable `--set` edits that
  are applied in-memory before encryption, so the new value and its SOPS
  encryption land in one partial-stack PATCH — the plaintext value never
  reaches git history. Previously the documented flow (`manifests upgrade
  --set` followed by `encrypt manifest`) committed the plaintext secret
  first, leaving it recoverable from the repository history.

- **`ankra cluster manifests upgrade --from-file` accepts SOPS-encrypted
  files.** When the file carries SOPS metadata, the keys holding `ENC[...]`
  ciphertext are detected and recorded as `encrypted_paths` automatically
  (merged with the manifest's existing paths), and the new repeatable
  `--encrypted-path` flag declares keys explicitly. Previously such uploads
  dropped the encryption metadata and the backend rejected them with a
  generic 500.

- **`ankra helm registries list` supports pagination, search, and sorting.**
  The command used to fetch only the server's first page (20 registries) and
  gave no hint that more existed. It now accepts `--page` and `--page-size`
  (up to 100 per page), `--search` for a case-insensitive name filter, and
  `--sort-by` (`name`, `url`, `created_at`, `updated_at`, `chart_count`,
  `last_indexed_at`, `is_global`) with `--sort-order asc|desc`, and every
  listing ends with a `Page X of Y (total N)` footer so truncation is always
  visible.

- **Read-only API calls now retry transient platform errors.** Bodyless
  `GET`/`HEAD` requests that fail with a transport-level timeout (for
  example `http2: timeout awaiting response headers`), a connection
  setup/reset error, a mid-exchange disconnect, an HTTP/2 GOAWAY, or a
  502/503/504 gateway status are retried up to two more times with a
  short backoff (1s, then 2s), with a warning on stderr per retry. A
  seconds-long platform blip no longer hard-fails scripts and CI
  pipelines on their first read (2026-07-14: a brief platform stall
  failed a production rollout on `listing clusters`). Writes are never
  retried.

- **The lifecycle systemtest covers managed clusters.** `systemtest/
  lifecycle_systemtest.sh` now exercises both cluster families: the
  self-managed provider lifecycle and, per managed provider, the managed
  lifecycle (create, node-pool add/scale/update, stop/start where
  supported, upgrade, delete).

### Changed

- **`ankra cluster deprovision --force` now says when it is ignored.** Only
  the Hetzner deprovision endpoint honors `force`; for every other cluster
  type the CLI now prints a warning to stderr instead of implying a forced
  teardown the backend never performs. The generic deprovision request also
  no longer sends the `auto_delete`/`force` query parameters the backend
  discards.

- **The README now points at the hosted CLI reference instead of duplicating
  it.** The full command reference — every command, flag, and default — lives
  at [docs.ankra.ai/reference/cli](https://docs.ankra.ai/reference/cli),
  regenerated from the CLI source on every release, so it can never drift from
  the shipped binary the way the hand-maintained README reference could. The
  README keeps installation, quick-start, and development documentation, plus
  a per-command link table into the reference.

### Deprecated

- **`ankra cluster deprovision --auto-delete` is deprecated — it never did
  anything.** The backend parses and discards the `auto_delete` parameter, so
  the flag silently suggested a record deletion that never happened. The flag
  is now hidden and prints a deprecation warning pointing at
  `ankra delete cluster` for the record deletion; it will be removed in
  v0.10.0 (see `DEPRECATIONS.md`).

### Fixed

- **`ankra cluster encrypt -f` and `ankra cluster clone` no longer strip
  fields and comments from your cluster YAML.** Both commands used to rewrite
  the file by re-serialising an internal struct, which silently deleted
  anything the struct didn't model — `deploy_wave` on stacks and
  `spec.prometheus_metrics` were lost outright, and comments, anchors, and key
  ordering were destroyed — corrupting a file that is often the GitOps source
  of truth. The commands now edit the parsed YAML document in place, touching
  only the nodes they change: encrypting adds the key to `encrypted_paths` and
  nothing else, and cloning grafts the source's stack entries verbatim
  (comments and all) into the target file.

- **Seven commands that decoded the wrong response shape now show real
  data.** `cluster manifests list` always printed "No manifests found",
  `org members` always printed "No members found", `chat health` printed an
  empty status with a score of 0, and `cluster stacks history` rendered
  blank rows — in every case the CLI was reading JSON keys the API never
  sends. Each now decodes the actual response: manifests show their stack
  and creation time, members show role and invite status, health shows the
  scored report with issues and AI insights, and stack history lists every
  version of each stack member. Validation errors from manifest/addon
  upgrades and `encrypt` (which arrive nested per resource) are unpacked
  instead of printing empty brackets, and OVH/UpCloud/DigitalOcean
  deprovision report the created operation id instead of resource counts
  the API never returned.

- **`ankra cluster addons uninstall` can now actually uninstall.** The
  uninstall endpoint takes an addon resource UUID, but the addon listing
  carries no ids, so every uninstall attempt sent an empty id and failed
  with a 404. The CLI now resolves the resource id through the stack
  history before deleting. Addons that are not part of an Ankra-managed
  stack are rejected with a clear message instead of a server error, and
  `addons get`/`addons list` no longer show an always-empty ID column and
  repository (the API sends the registry URL under a different key).

- **`cluster stacks` and `cluster addons list` are no longer capped at 25
  entries.** The API pages both listings at 25 by default and the CLI never
  asked for more, silently hiding everything past the first page. Both now
  walk every page.

- **Every `ankra cluster managed` command now reaches the API instead of
  failing with a 404.** The client built managed-cluster URLs under
  `/api/v1/org/clusters/managed`, a path the backend never serves, so all
  nine subcommands — create, deprovision, stop, start, upgrade, and the four
  node-pool operations — failed with "not found" no matter what arguments
  they were given. The client now calls the backend's token-authenticated
  `/api/v1/clusters/managed` routes, which accept the CLI's bearer token and
  serve every one of those operations.

- **`ankra cluster kubeconfig add my-cluster` now works.** `kubeconfig add`
  and `kubeconfig remove` accept the cluster as a positional argument, the
  same way `ankra cluster select my-cluster` does. Previously the positional
  was silently ignored, so `ankra cluster kubeconfig add production --use`
  confusingly failed with "no cluster specified" even though the cluster was
  right there in the command. `--cluster` still works; giving both spellings
  with different values is rejected as a usage error (exit code 2), and a
  second stray positional argument now errors instead of being dropped.

- **`ankra helm registries create` validates the spec file before sending
  it.** The API requires the registry nested under exactly one of
  `helm_oci_registry` or `helm_http_registry` and answers any other shape
  with an unexplained server error (`No registry provided!`). The CLI now
  catches malformed files up front with an example of the expected shape
  (exit code 2), and accepts a flat `{"name": ..., "url": ...}` file by
  nesting it automatically — inferring an OCI registry from an `oci://`
  URL.

- **`ankra chat` now surfaces server errors instead of printing a blank
  `Error:` line and exiting 0.** The backend sends its message inside the
  error frame's `data` member (rate limits, spend caps, busy conversations);
  the CLI now reads it from there, prints it to stderr, and one-shot chat
  exits non-zero so scripts can detect the failure.

- **`ankra migrate` converts an existing Docker deployment into Ankra
  resources.** `ankra migrate convert` reads a docker-compose file, a bare
  Dockerfile, or the running Docker daemon and writes an ImportCluster
  manifest plus the Kubernetes manifests its stack refers to - compose
  `depends_on` becomes stack `parents`, credentials land in Secrets, named
  volumes become claims, healthchecks become readiness probes - with a
  warning for everything it could not carry over and the fix for each.
  Conversion is done by modules: `docker` is built in, and anyone can add a
  format by putting an executable named `ankra-module-<name>` on PATH that
  answers `describe`, `detect`, and `convert` over JSON (see
  `ankra migrate modules --help` and `examples/modules/`). None of it needs
  a login.

- **Chat progress is visible again.** Status frames became structured
  objects on newer backends and the CLI silently dropped them; it now
  renders the intent (and mechanism) as the familiar `[...]` progress line.

- **Ctrl-D leaves interactive chat cleanly** like `exit`, instead of failing
  with `reading input: EOF` and exit code 1.

- **A stalled chat stream no longer hangs the CLI forever.** A watchdog
  ends the stream with a clear `stream idle timeout` error when the
  connection goes silent for 3 minutes (the backend heartbeats every few
  seconds while working).

- **`ankra login` now runs the same insecure-HTTP guard as every other
  command.** The login flow sends the PKCE verifier and receives the minted
  token; a plaintext `http://` base URL to a non-loopback host is refused
  (loopback development and `ANKRA_ALLOW_INSECURE_HTTP=1` still work).

- **Error messages that echo API response bodies now redact likely secret
  material everywhere.** Several error paths (stack patch 422 echoes,
  variable requests, manifest and add-on configuration reads, support
  uploads) rendered raw response bodies to the terminal; they now pass
  through the same redaction the other error paths already used.

- **`ankra tokens create` now gives MCP-specific guidance for scoped tokens.**
  The previous examples named permission scopes the platform rejects.
  The help text now shows `mcp:read` and `mcp:write`, and successful scoped
  token creation prints the MCP endpoint instead of suggesting a REST
  `ANKRA_API_TOKEN` configuration that would be refused.

## v0.8.0 — 2026-07-14

The stable v0.8.0 release promotes v0.8.0-rc0: agent-token output and
agent-status accuracy fixes, plus drift field-path visibility in
`ankra cluster operations`.

### Added

- **`ankra cluster operations` now shows which fields drifted.** Single
  execution views (`operations list <id>`, `operations steps <id>`) fetch
  the step results and render each drifting resource with its drift type
  and the exact field paths the agent compared (for example
  `/spec/template/spec/hostNetwork`), instead of only step metadata and
  timings. Structured output (`-o json|yaml`) carries the same data as
  `drift_resources` on each step. Enrichment is best-effort: on platforms
  without the execution result endpoint the commands work as before and
  print a note to stderr.

### Fixed

- **`ankra cluster agent token` no longer prints an empty token.** The
  platform's token endpoints return the agent install command (and, on newer
  platforms, `token` and `cluster_id` fields), while the CLI decoded a
  `token`/`expires_at` shape that no longer existed and silently rendered an
  empty string. The CLI now decodes all returned fields, extracts the
  `ank_cai_…` token from the helm command when the platform only returns
  `command`, and prints the token together with the full install/update
  command. Structured output (`-o json|yaml`) now carries `token`,
  `cluster_id`, and `command`; the never-populated `expires_at` field is
  gone.
- **`ankra cluster agent status` no longer reports a stale agent as
  `connected`.** The status was derived from `checked_in_at` merely being
  present, so an agent that had been rejected or offline for hours (even
  days) still displayed `Status: connected`. The CLI now uses the platform's
  `is_online` verdict when present (30-second check-in threshold, the same
  one that flips clusters offline) and otherwise falls back to a two-minute
  check-in recency test; a stale check-in renders as
  `not connected (stale check-in)`.

## v0.7.0 — 2026-07-10

The stable v0.7.0 release consolidates the v0.7.0 release candidates: the
new ticket-relay browser login (required by the platform, which now answers
the old localhost-callback flow with 426 Upgrade Required), managed
Kubernetes support for all six providers, and Homebrew installation.

### Changed

- **`ankra login` no longer opens a local network port.** The old flow
  started a localhost callback server and had the browser redirect the OAuth
  code to it. The CLI now starts a platform login ticket, drives the whole
  flow in the browser (including sign-in approval and any MFA challenge),
  and polls `/api/v1/cli/login/poll` with the PKCE code verifier — which
  never leaves the machine — to collect the parked token. The platform has
  dropped support for the localhost-callback flow and refuses pre-v0.7.0
  CLIs with `426 Upgrade Required`, so this release is required to log in.

### Added

- **Homebrew installation.** `brew install ankraio/tap/ankra` installs the CLI
  from the new [ankraio/homebrew-tap](https://github.com/ankraio/homebrew-tap)
  vendor tap. The release workflow now renders the formula from
  `packaging/homebrew/ankra.rb.tmpl` and pushes version and checksum bumps to
  the tap on every stable tag; pre-release tags never reach brew. A
  Homebrew-managed binary refuses `ankra upgrade` (self-update) and defers to
  `brew upgrade ankra`, so brew stays the single owner of the file.
- **`ankra cluster managed` now supports all six managed Kubernetes
  providers.** The `--provider` flag previously accepted only `doks` and
  `uks`, even though the backend and portal already managed GKE, OVHcloud
  MKS, AKS, and EKS at the same endpoints. `create`, `delete`, `node-pool
  add|scale|delete`, and `upgrade` now accept `doks`, `uks`, `gke`,
  `ovh_mks`, `aks`, and `eks` (the `ovh-mks` and `mks` aliases normalise to
  `ovh_mks`; input is lower-cased and trimmed). Provider-specific
  control-plane options, node-pool autoscaling bounds, and cluster
  discovery/import remain portal/API only.

## v0.7.0-rc3 — 2026-07-10

### Added

- **`ankra cluster managed` now supports all six managed Kubernetes
  providers.** The `--provider` flag previously accepted only `doks` and
  `uks`, even though the backend and portal already managed GKE, OVHcloud
  MKS, AKS, and EKS at the same endpoints. `create`, `delete`, `node-pool
  add|scale|delete`, and `upgrade` now accept `doks`, `uks`, `gke`,
  `ovh_mks`, `aks`, and `eks` (the `ovh-mks` and `mks` aliases normalise to
  `ovh_mks`; input is lower-cased and trimmed). Provider-specific
  control-plane options, node-pool autoscaling bounds, and cluster
  discovery/import remain portal/API only.

## v0.6.0 — 2026-07-10

The stable v0.6.0 release consolidates v0.6.0-rc0 and adds organisation
cluster groups and scoped role assignments on top: agent rules and hooks that
make Ankra the default Kubernetes workflow, stack deploy waves, node-group
autoscaling, and the first slice of platform RBAC.

### Security

- **Builds now use Go 1.26.5**, picking up the fix for
  [GO-2026-5856](https://pkg.go.dev/vuln/GO-2026-5856) (`crypto/tls`:
  Encrypted Client Hello privacy leak), which govulncheck flagged as reachable
  from the CLI's TLS paths — the login callback server, streaming log/chat
  reads and writes, and every API round-trip. `golang.org/x/sys` is bumped to
  v0.44.0 for [GO-2026-5024](https://pkg.go.dev/vuln/GO-2026-5024)
  (Windows-only; not called by the CLI). `govulncheck ./...` is clean again.

### Added

- **Organisation cluster groups.** `ankra org cluster-groups
  list|create|add-cluster|set-selector|preview` manages named sets of
  clusters, either static (pinned members) or dynamic (a label selector
  evaluated against cluster labels), for use as role-assignment scopes.
  `preview` shows the clusters a group currently resolves to.
- **Scoped role assignments.** `ankra org assign <member-email>` grants a
  member a role at organisation, cluster, or cluster-group scope;
  `ankra org assignments <member-email>` lists what a member holds and
  `ankra org unassign <assignment-id>` revokes it. `ankra org roles create`
  defines custom roles that may bundle Kubernetes access levels provisioned
  across the assignment's scope (ADR 0007 extension).
- **`ankra cluster list` gains an Environment column.**
- **`ankra skills install` makes Ankra the agent's default for Kubernetes
  work.** Skills alone only load when the conversation happens to match their
  description, so install now also writes an always-applied rule telling
  Cursor/Claude Code that clusters here are Ankra-managed: route changes
  through the GitOps repo or `ankra cluster apply`, inspect freely, never
  mutate with raw kubectl/helm. Cursor gets a local plugin rule
  (`~/.cursor/plugins/local/ankra`) or a project `.cursor/rules/ankra.mdc`;
  Claude Code gets a marker-managed block in `CLAUDE.md` that reinstalls
  refresh and uninstalls remove without touching your own content. Skip with
  `--no-rules`; a full `ankra skills uninstall` cleans everything up.
- **`ankra skills install --with-hooks` enforces the workflow.** Installs an
  agent hook (Cursor `beforeShellExecution`, Claude Code `PreToolUse`) that
  runs the new `ankra skills guard` plumbing command on every shell command:
  cluster-mutating kubectl/helm invocations (`apply`, `delete`, `helm
  upgrade`, ...) pause for user confirmation with a redirect to the Ankra
  workflow, while read-only inspection, `--dry-run`, and everything else pass
  through untouched. The guard fails open and merges into existing
  hooks.json/settings.json without disturbing other entries.
- **Skill descriptions now trigger on plain Kubernetes intent.** The embedded
  skills previously activated only when the user said "Ankra"; their
  descriptions now match what users actually ask ("deploy an app", "install a
  Helm chart", "set up monitoring", "store secrets in Git"), so agents reach
  for the Ankra workflow without being told. The `ankra-platform-principles`
  skill doubles as the gateway: it applies to any Kubernetes task in an
  environment with the `ankra` CLI or an Ankra GitOps repo, with an explicit
  escape hatch for clusters that are not Ankra-managed.
- **Stack deploy waves.** Stacks in a cluster YAML accept an optional
  `deploy_wave` (integer >= 0): stacks in wave N deploy only after every
  stack in a lower wave finished, and teardown unwinds in reverse order.
  Stacks without a wave keep the current unordered behaviour. The wave is
  validated by `ankra cluster apply`, preserved by partial patches
  (`ankra cluster addons upgrade`, `ankra cluster manifests upgrade`), and
  shown as a new "Wave" column in `ankra cluster stacks list`.
- **`ankra cluster node-group autoscaling get|set`.** Read and write a node
  group's Cluster Autoscaler settings on Hetzner, OVH, and UpCloud clusters:
  `set --enabled --min <n> --max <n>` keeps the group's node count within
  [min, max] based on pod demand (first enable installs the autoscaler),
  `--enabled=false` turns it off. Both honour `-o json|yaml`, and `set`
  supports the standard `--wait`/`--timeout` async-write flags.
- **Wider organisation roles ahead of platform RBAC.** `ankra org invite
  --role` now accepts `owner`, `admin`, `operator`, `member`, `viewer`, and
  `read-only`, validated client-side with a clear usage error; the new
  `ankra org roles` lists them with descriptions. Until the RBAC assignments
  API ships, `owner`/`operator` alias onto `admin`/`member` on the wire.
- **`ankra tokens create --scopes`.** Optionally pin an API token to a
  permission allowlist (e.g. `--scopes clusters.read,stacks.deploy`);
  omitting it keeps today's behaviour of the user's full authority.
- **Exit code 7 for RBAC permission denials.** When the platform denies a
  request because the caller's role lacks a permission (403
  `permission_denied`), the CLI now names the missing permission, points at
  an organisation admin, and exits 7 — distinct from exit 6, which means
  re-authenticate. Reads, async writes, and stack patches all classify;
  other 403s keep their existing handling.

## v0.5.1 — 2026-07-07

### Added

- **`ankra cluster digitalocean`** — create, deprovision, stop/start, scale, upgrade, node groups,
  regions/sizes discovery, and credential management (alias: `ankra cluster do`,
  `ankra credentials digitalocean`).
- **`ankra cluster managed`** — create, deprovision, upgrade, and node-pool operations for
  DigitalOcean Kubernetes (`doks`) and UpCloud Managed Kubernetes (`uks`).
- Provider-agnostic cluster commands (`scale`, `upgrade`, `node-group`, `ssh-keys`, `deprovision`)
  now detect `digitalocean` clusters automatically.
- `systemtest/lifecycle_systemtest.sh` now exercises Kubernetes distribution as
  an independent axis (`ANKRA_SYSTEMTEST_DISTRIBUTIONS="k3s kubeadm"`), running
  one cluster per provider/distribution pair, and generates a unique `/16` per
  DigitalOcean cluster to avoid VPC range collisions across parallel workers.

### Fixed

- **`ankra cluster addons upgrade` / `manifests upgrade` / `encrypt ... --cluster` /
  `stacks variables set|delete` timing out on large clusters.** These commands
  end in a partial-stack PATCH that the backend serves synchronously (DB
  transaction plus a full GitOps commit/push when the cluster has a linked
  repo), which can legitimately take longer than the previous 60-second
  command context. The context deadline is now 5 minutes, matching the HTTP
  client's existing slow-write timeout.

## v0.6.0-rc0 — 2026-07-07

### Added

- **`ankra skills install` makes Ankra the agent's default for Kubernetes
  work.** Skills alone only load when the conversation happens to match their
  description, so install now also writes an always-applied rule telling
  Cursor/Claude Code that clusters here are Ankra-managed: route changes
  through the GitOps repo or `ankra cluster apply`, inspect freely, never
  mutate with raw kubectl/helm. Cursor gets a local plugin rule
  (`~/.cursor/plugins/local/ankra`) or a project `.cursor/rules/ankra.mdc`;
  Claude Code gets a marker-managed block in `CLAUDE.md` that reinstalls
  refresh and uninstalls remove without touching your own content. Skip with
  `--no-rules`; a full `ankra skills uninstall` cleans everything up.
- **`ankra skills install --with-hooks` enforces the workflow.** Installs an
  agent hook (Cursor `beforeShellExecution`, Claude Code `PreToolUse`) that
  runs the new `ankra skills guard` plumbing command on every shell command:
  cluster-mutating kubectl/helm invocations (`apply`, `delete`, `helm
  upgrade`, ...) pause for user confirmation with a redirect to the Ankra
  workflow, while read-only inspection, `--dry-run`, and everything else pass
  through untouched. The guard fails open and merges into existing
  hooks.json/settings.json without disturbing other entries.
- **Skill descriptions now trigger on plain Kubernetes intent.** The embedded
  skills previously activated only when the user said "Ankra"; their
  descriptions now match what users actually ask ("deploy an app", "install a
  Helm chart", "set up monitoring", "store secrets in Git"), so agents reach
  for the Ankra workflow without being told. The `ankra-platform-principles`
  skill doubles as the gateway: it applies to any Kubernetes task in an
  environment with the `ankra` CLI or an Ankra GitOps repo, with an explicit
  escape hatch for clusters that are not Ankra-managed.
- **Stack deploy waves.** Stacks in a cluster YAML accept an optional
  `deploy_wave` (integer >= 0): stacks in wave N deploy only after every
  stack in a lower wave finished, and teardown unwinds in reverse order.
  Stacks without a wave keep the current unordered behaviour. The wave is
  validated by `ankra cluster apply`, preserved by partial patches
  (`ankra cluster addons upgrade`, `ankra cluster manifests upgrade`), and
  shown as a new "Wave" column in `ankra cluster stacks list`.
- **`ankra cluster node-group autoscaling get|set`.** Read and write a node
  group's Cluster Autoscaler settings on Hetzner, OVH, and UpCloud clusters:
  `set --enabled --min <n> --max <n>` keeps the group's node count within
  [min, max] based on pod demand (first enable installs the autoscaler),
  `--enabled=false` turns it off. Both honour `-o json|yaml`, and `set`
  supports the standard `--wait`/`--timeout` async-write flags.
- **Wider organisation roles ahead of platform RBAC.** `ankra org invite
  --role` now accepts `owner`, `admin`, `operator`, `member`, `viewer`, and
  `read-only`, validated client-side with a clear usage error; the new
  `ankra org roles` lists them with descriptions. Until the RBAC assignments
  API ships, `owner`/`operator` alias onto `admin`/`member` on the wire.
- **`ankra tokens create --scopes`.** Optionally pin an API token to a
  permission allowlist (e.g. `--scopes clusters.read,stacks.deploy`);
  omitting it keeps today's behaviour of the user's full authority.
- **Exit code 7 for RBAC permission denials.** When the platform denies a
  request because the caller's role lacks a permission (403
  `permission_denied`), the CLI now names the missing permission, points at
  an organisation admin, and exits 7 — distinct from exit 6, which means
  re-authenticate. Reads, async writes, and stack patches all classify;
  other 403s keep their existing handling.

## v0.5.0 — 2026-07-05

### Added

- **kubeadm cluster support in `ankra cluster upgrade`.** The provider-agnostic
  upgrade now covers kubeadm-distribution clusters alongside k3s. Nodes
  upgrade one at a time (control plane first): each node is cordoned, drained
  respecting PodDisruptionBudgets, upgraded, and gated on being Ready at the
  target version, with an etcd snapshot taken before the control plane. A new
  `--force` flag proceeds when a drain is blocked by a PodDisruptionBudget
  (the default aborts safely), and the upgrade now prints the operation ID
  with a hint to follow progress via `ankra cluster operations list`.
- **`ankra cluster kubeadm-versions`** lists the upstream Kubernetes versions
  the platform can provision or upgrade kubeadm clusters to, as a sibling of
  `ankra cluster k3s-versions`.
- **etcd topology flags for kubeadm creates.** `ankra cluster
  hetzner|ovh|upcloud create` gain `--etcd-topology` (`stacked` on the control
  planes, or `external` on dedicated VMs), `--etcd-node-count` (3 or 5), and
  `--etcd-server-type` for sizing the dedicated etcd nodes.
- **`ankra stack-profiles list --category`** filters profiles server-side by
  category (e.g. `monitoring`).
- **Generated CLI reference.** `tools/gendocs` renders the full command tree
  as Mintlify MDX pages, and a release-tag workflow opens a sync PR against
  the public docs so the reference never drifts from the shipped CLI.

### Fixed

- **Kubeconfig exec entries pin the cluster's owning organisation.** Entries
  written by `ankra cluster kubeconfig add` now embed `--org
  <organisation-id>` in the `kube-token` exec args, so `kubectl` keeps
  working after you switch your selected organisation — previously the token
  mint failed with "Cluster not found" whenever the selection differed from
  the cluster's owner. Cluster IDs are resolved to their owning organisation
  (and real cluster name) via the backend; entries written before this
  release need a one-time re-add to pick up the pin.
- **`ankra stack-profiles export-iac` exports the current version by
  default.** The `--version` default was a hard-coded `1`, silently exporting
  a stale first version once a profile advanced; it now resolves the
  profile's current published version and errors clearly when a profile has
  no published versions.
- **Deprecated `ankra cluster <provider> upgrade` help no longer overstates
  parity.** These forms always run the safe non-forced rollout; the help now
  says so and points at `ankra cluster upgrade` for `--force` and operation
  tracking.

## v0.4.2 — 2026-07-03

### Fixed

- **`ankra login` now declares two-factor capability to the platform.** The
  token exchange sends `supports_mfa: true`, letting the platform tell CLIs
  that can complete the Ankra-native two-factor step-up apart from legacy
  releases (v0.3.0 and older) that silently saved an empty token and reported
  "Login successful!". Once the platform enforces the check, outdated CLIs
  receive an explicit upgrade error instead of a broken login.

### Changed

- **Differentiated exit codes** - the CLI now exits with a stable, documented
  code instead of always `1`: `0` success, `1` API/runtime error, `2`
  usage/flag error (unknown command/flag, bad arguments, missing required
  flags), `3` targeted resource not found, `4` confirmation declined, `5`
  `--wait`/`--timeout` expiry on asynchronous writes (internal request
  deadlines still exit `1`), `6` authentication failure (missing/expired/
  rejected credentials, 401/403). Scripts can now branch on the failure class
  (re-authenticate on 6, treat 3 as idempotent success) without parsing error
  text.
- **Declined confirmations exit `4` everywhere** - including `helm registries
  delete` and `helm credentials delete`, which previously printed
  "Cancelled." to stdout and exited `0`, indistinguishable from a successful
  delete.
- **Errors always reach stderr and set a non-zero exit code.** Every command
  handler was converted from cobra's `Run` to `RunE`. This fixes a class of
  bugs where failures printed an error to *stdout* and exited `0`, invisible
  to scripts and CI: all of `charts` and `chat`, `cluster manifests list`,
  `cluster select`/`clear`, credential list commands, and others. Error text
  no longer pollutes stdout for `-o json|yaml` consumers; it is printed by
  cobra to stderr as `Error: ...`.
- **`ankra delete cluster`** - declining the confirmation prompt now exits `4`
  (previously printed "Aborted." and exited `0`); deleting a cluster that does
  not exist now exits `3` (previously exited `0`); the refusal hint for cloud
  clusters now points at `ankra cluster deprovision` instead of the
  provider-namespaced form deprecated in v0.4.0; and the underlying API error
  is included in the failure message instead of being swallowed.

### Added

- **Deprecation forwarding machinery** (internal) - `deprecateAndForward`
  registers a hidden forwarder at an old command path that re-dispatches to
  the replacement with argument rewriting, emitting cobra's human-facing
  notice plus a machine-readable `ANKRA_DEPRECATED=<old>=><new>
  removal=<version>` stderr marker for scripts and agents. No forwarders are
  wired yet; this lands the mechanism for upcoming command-tree work.

## v0.4.1 — 2026-07-03

### Fixed

- **`ankra login` no longer reports "Login successful!" while saving an empty
  token.** When the platform withholds the API token — for example when the
  account requires a two-factor step-up that the running CLI version does not
  understand — older CLIs silently wrote an empty `token:` to `~/.ankra.yaml`
  and declared success, leaving every subsequent command failing with
  "not logged in". The login flow now refuses to persist credentials without a
  token and explains what happened: an incomplete two-factor step-up says to
  run `ankra login` again, and a token-less exchange points at
  `ankra upgrade`. Existing saved credentials are left untouched either way.

## v0.4.0 - 2026-06-30

The stable v0.4.0 release consolidates the v0.4.0 release candidates into a
larger CLI control-plane update: provider-agnostic cloud cluster management,
cluster access administration, stack-profile apply/get, global per-command
cluster targeting, self-service MFA tooling, and more resilient login and
GitOps write paths.

### Added

- **`ankra profile auth ...`** - manage your own two-factor authentication from
  the CLI. `status` shows enrolled authenticators, passkeys/security keys and
  remaining recovery codes; `totp start|confirm|remove` sets up or removes an
  authenticator app; `recovery-codes regenerate` creates a fresh one-time code
  set; and `passkeys list|remove|open` lists/removes passkeys or opens Profile
  Authentication in the browser for WebAuthn setup.
- **`ankra skills --editor claude-code`** - install the curated Ankra Agent
  Skills into Claude Code's `~/.claude/skills` directory, or
  `<project>/.claude/skills` when combined with `--project`.
- **`ankra cluster access list | grant | revoke`** - manage per-user access to
  a cluster's Kubernetes API through the Ankra kube gateway, including
  namespace-scoped grants and RBAC reconcile status.
- **Provider-agnostic cloud cluster lifecycle commands** - `ankra cluster
  upgrade`, `scale`, `node-group`, `k3s-versions`, and `deprovision` now detect
  Hetzner, OVH, or UpCloud automatically, so users no longer need to pick a
  provider namespace for common lifecycle work.
- **Cloud create parity across Hetzner, OVH, and UpCloud** - cloud-provider and
  networking stacks can be installed directly by default and committed to GitOps
  when repository flags are supplied.
- **OVH operational commands** - stop/start clusters, print access info, manage
  SSH keys, set node-group labels/taints, and inspect control-plane or node
  details through the public API.
- **`ankra stack-profiles get` and `ankra stack-profiles apply`** - inspect
  published stack-profile versions and instantiate a profile as a draft or
  deploy it directly, with `--set`, `--set-file`, and `--set-env` parameter
  binding.
- **Organisation slug resolution** - organisation slugs are shown in org output,
  and `ankra org switch` plus global `--org` resolve by ID, slug, or name.
- **Global `--cluster <name|id>` for cluster-scoped commands** - target a
  cluster for a single command without changing the saved selection.
- **`ankra cluster ssh-keys get | set | resync <cluster_id>`** - manage SSH keys
  across Hetzner, OVH, and UpCloud from one command group, including provider
  reference repair with `resync`.

### Changed

- **`ankra login` now completes Ankra-native two-factor authentication.** Second
  factors are managed by Ankra (not Auth0): when your account has a passkey,
  security key, or authenticator app enrolled, the token exchange withholds the
  API token and returns a one-time challenge URL. The CLI opens that URL in your
  browser, you complete the second step (passkey, authenticator code, or recovery
  code), and the CLI polls until the step-up succeeds and the token is released.
  No flags change; accounts without a second factor log in exactly as before.
- **`ankra login` is more reliable on dual-stack IPv4/IPv6 machines.** The
  browser redirect now uses the same `127.0.0.1` loopback address the callback
  server listens on, and the callback wait matches the backend's 10-minute
  login-state expiry.
- **`--config <file>` now fully isolates per-invocation state.** Extensionless
  config files are parsed as YAML, and active-cluster selection is keyed to the
  explicit config path so parallel workers do not clobber each other.
- **`ankra support create` now shows the AI review before submitting.** Flagged
  requests and possible duplicates are shown before confirmation; `--force`
  still skips the prompt.

### Fixed

- **Partial-stack writes tolerate slow synchronous Git commits.** Commands that
  PATCH a stack (`manifests upgrade`, `addons update`, `cluster encrypt`, and
  `stack-variables set`) are bounded by an overall 5-minute deadline instead of
  the shared client's 30-second response-header timeout.
- **`ankra cluster encrypt` preserves leading-dot keys such as
  `.dockerconfigjson`.** Dotted-path normalisation no longer corrupts literal
  Kubernetes secret keys that begin with a dot.

### Deprecated

- The provider-specific `ankra cluster {hetzner,ovh,upcloud} upgrade`, `scale`,
  `node-group`, and `deprovision` commands are deprecated in favour of the
  provider-agnostic verbs above and are scheduled for removal in v0.5.0.
- `ankra cluster ovh ssh-keys get | set <cluster_id>` is deprecated in favour
  of `ankra cluster ssh-keys get | set <cluster_id>` and is scheduled for
  removal in v0.6.0.

## v0.4.0-rc4 - 2026-06-23

### Fixed

- **Partial-stack writes no longer fail with `http2: timeout awaiting response
  headers` when the server commits to git synchronously.** `ankra cluster
  manifests upgrade`, `ankra cluster addons update`, `ankra cluster encrypt`,
  and `ankra cluster stack-variables set` all issue
  `PATCH /stacks/{stack_name}`, which performs a synchronous git commit+push on
  the request path and can legitimately take longer than the shared HTTP
  client's 30s response-header timeout to start responding. These partial-stack
  writes now use a dedicated client that drops the response-header timeout and
  is bounded by an overall 5-minute deadline, so a slow-but-progressing server
  completes the write instead of erroring out while still making progress.

## v0.4.0-rc3 - 2026-06-23

### Added

- **Global `--cluster <name|id>` on every `ankra cluster ...` subcommand** -
  target a cluster per command without first running `ankra cluster select`.
  The flag is inherited by all cluster subcommands (`stacks`, `operations`,
  `addons`, `manifests`, `get`/`logs`/`resources`, `helm`, `agent`,
  `reconcile`, `provision`, `deprovision`, `roll-to`, `info`, ...) and takes
  precedence over the persisted selection; it also accepts either a cluster
  name or ID. `ankra chat health` and `ankra openclaw skill | handoff` gained
  the same `--cluster` override. Commands that already accepted a positional
  cluster name still do - an explicit argument wins over `--cluster`, which in
  turn wins over the saved selection.

- **`ankra cluster ssh-keys get | set | resync <cluster_id>`** - cloud-agnostic
  SSH key management that detects the provider (Hetzner, OVH, UpCloud)
  automatically from the cluster. `get` lists attached and available SSH key
  credentials, `set` replaces the attached set (use `--clear` to remove all user
  keys; the Ankra-managed key is always retained) and applies the change to
  running nodes, and `resync` repairs a stale provider-side SSH key reference
  (for example when the key was deleted and re-created in the provider console)
  that blocks new node creation, re-applying the authorised keys to running
  nodes.

### Fixed

- **`ankra login` now completes reliably on dual-stack (IPv4/IPv6) machines.**
  The browser callback server binds the IPv4 loopback (`127.0.0.1`) but the
  redirect URI advertised to the backend used `localhost`, which resolves to
  both `127.0.0.1` and `::1`. A browser that connected to the IPv6 address
  reached nothing, so after authenticating (including MFA) the final
  `http://localhost:<port>/callback` redirect failed and login never finished.
  The redirect URI now uses the `127.0.0.1` literal (RFC 8252 §8.3), matching
  the listener. The CLI also waits up to 10 minutes for the callback (was 5) to
  align with the backend's login-state expiry, so a slow MFA round-trip no
  longer tears the callback server down early.

### Deprecated

- **`ankra cluster ovh ssh-keys get | set <cluster_id>`** - replaced by the
  cloud-agnostic `ankra cluster ssh-keys get | set <cluster_id>`. The provider is
  detected automatically from the cluster.

## v0.4.0-rc2 - 2026-06-19

Builds on v0.4.0-rc1 (all of its provider-parity work is included) and adds
stack-profile inspection and one-step apply, plus organisation slug resolution.

### Added

- **`ankra stack-profiles get <profile-id>`** - show a stack profile's metadata,
  its published versions, and the parameters a version exposes. Pick a specific
  version with `--version` (defaults to the profile's current version) and use
  `-o json|yaml` for structured output.
- **`ankra stack-profiles apply <profile-id>`** - instantiate a stack profile
  onto a cluster. By default it creates a reviewable **draft** (nothing is
  deployed until you pass `--deploy` or deploy it from the dashboard); it targets
  the selected cluster unless `--cluster <name|id>` is given. Choose the profile
  `--version`, name the new stack with `--stack-name`, and bind parameters with
  `--set name=value` - or, for secrets, `--set-file name=path` / `--set-env
  name=ENV_VAR` so values never reach your shell history or process list.
- **Organisation slugs** - the organisation `slug` is now shown in
  `ankra org list`, `ankra org current`, and `ankra org create`, and both
  `ankra org switch <organisation>` and the global `--org` flag resolve a
  reference by ID, slug, or name (case-insensitive), with actionable errors on
  ambiguous or unknown references.

See the **v0.4.0-rc1** notes below for the cloud-agnostic `cluster
upgrade | scale | node-group` verbs, the cloud-provider/ingress parity across
OVH, UpCloud and Hetzner, and the deprecation of the provider-specific
`cluster {hetzner,ovh,upcloud}` commands.

## v0.4.0-rc1 - 2026-06-18

### Added

- **`ankra cluster access list | grant | revoke`** - manage who can reach a
  cluster's Kubernetes API through the Ankra kube gateway (the access used by
  `ankra cluster kubeconfig` and `ankra cluster kube-token`). A grant maps an
  organisation member (by email) to a Kubernetes role (`view`, `edit`, `admin`,
  `cluster-admin`), cluster-wide or limited to one namespace with
  `--namespace`. `list` shows each grant's RBAC reconcile status (pending,
  applied, failed, cluster offline); `revoke` accepts a grant ID or an email
  (revoking every grant that member has on the cluster). Managing access
  requires organisation admin rights.

- **`ankra cluster upgrade <cluster_id> <target_version>`**, **`ankra cluster
  scale <cluster_id> <worker_count>`**, and **`ankra cluster node-group
  <list|add|scale|upgrade|delete>`** - cloud-agnostic verbs that detect the
  provider (Hetzner, OVH, UpCloud) automatically from the cluster, so you no
  longer pick a provider namespace. They replace the provider-specific
  `ankra cluster {hetzner,ovh,upcloud} ...` forms (see Deprecated).
- **`ankra cluster k3s-versions`** - list the k3s (Kubernetes) versions
  available for `ankra cluster upgrade`, with the stable channel highlighted.
- **`ankra cluster deprovision <cluster_id>`** now accepts a cluster ID or a
  name (previously name-only) and routes cloud clusters to the provider-specific
  teardown so cloud resources are released.

- **`ankra cluster ovh create`** now accepts **`--external-cloud-provider`**
  (OpenStack CCM + Cinder CSI), **`--include-networking`** (Traefik +
  cert-manager), and **`--gitops-credential-name`** / **`--gitops-repository`** /
  **`--gitops-branch`**. The cloud provider and networking install by default
  (reconciled directly, no GitOps required) and are committed to Git when the
  GitOps flags are set. `--include-networking` requires `--external-cloud-provider`
  (the ingress LoadBalancer is provisioned by the cloud controller manager), so
  `--external-cloud-provider=false` also disables networking; pass
  `--include-networking=false` to keep the cloud provider without ingress.
- **`ankra cluster upcloud create`** now matches OVH: **`--external-cloud-provider`**
  (UpCloud CCM + CSI) and the new **`--include-networking`** flag (Traefik +
  cert-manager) both default to **on** and no longer require GitOps - the
  cloud-provider/networking stacks are reconciled directly, and are additionally
  committed to Git when **`--gitops-credential-name`** and **`--gitops-repository`**
  are set. `--include-networking` requires `--external-cloud-provider` (the ingress
  LoadBalancer is provisioned by the cloud controller manager), so
  `--external-cloud-provider=false` also disables networking; pass
  `--include-networking=false` to keep the cloud provider without ingress.
- **`ankra cluster hetzner create`** reaches the same parity: new
  **`--external-cloud-provider`** (Hetzner CCM + CSI), **`--include-networking`**
  (Traefik + cert-manager), and **`--gitops-credential-name`** /
  **`--gitops-repository`** / **`--gitops-branch`** flags. The cloud-provider and
  networking stacks now install by default without GitOps (reconciled directly),
  and are committed to Git when the GitOps flags are set. `--include-networking`
  requires `--external-cloud-provider`, so `--external-cloud-provider=false` also
  disables networking; pass `--include-networking=false` to keep the cloud provider
  without ingress.
- **`ankra cluster ovh stop <cluster_id>`** and **`ankra cluster ovh start
  <cluster_id> [--scope all|control_plane]`** - stop an OVH cluster's compute
  while keeping its configuration, then start it again later (optionally bringing
  up only the control plane first).
- **`ankra cluster ovh access-info <cluster_id>`** - print the gateway (bastion)
  and control plane IPs along with ready-to-use `ssh -J` jump and Kubernetes API
  port-forward commands.
- **`ankra cluster ovh ssh-keys get <cluster_id>`** and **`ankra cluster ovh
  ssh-keys set <cluster_id> --ssh-key-credential-ids <id>,...`** - view and
  replace the SSH key credentials attached to an OVH cluster (changes apply on
  the next reconciliation).
- **`ankra cluster ovh node-group add`** now accepts **`--labels k=v,...`** and
  **`--taints k=v:Effect,...`** so a new node group can be created with its
  Kubernetes labels and taints in one step.
- **`ankra cluster ovh control-plane ...`** and **`ankra cluster ovh nodes
  ...`** now reach the public API: the control-plane and node-inspection
  endpoints are exposed on `/api/v1/clusters/ovh/...` (previously only
  available to the web UI), so these commands work against a token-authenticated
  CLI session.

### Changed

- **`--config <file>` now fully isolates per-invocation state.** A config file
  with an unfamiliar or missing extension (for example `--config /run/ankra/worker1`)
  is now parsed as YAML - the only format the CLI writes - instead of reading as
  empty and silently dropping the saved token and base URL. The active-cluster
  selection (`ankra cluster select`) is also keyed to the explicit `--config`
  path (stored alongside it as `<config>.selected.json`) rather than `$HOME`, so
  parallel runs against different config files no longer clobber each other's
  selection. **Migration:** if you previously ran with `--config` and relied on
  the `$HOME`-keyed selection, re-run `ankra cluster select` once to re-establish it.
- **`ankra support create` now shows the AI review before submitting.** Instead
  of a one-shot create that returned a terse "ticket flagged in review; retry
  with --force" on rejection, the command first calls the review endpoint and
  prints what it found: the specific reasons a request was flagged, clarifying
  questions that would speed up triage, and any existing ticket that may already
  track the same problem. When the review flags the request or finds a possible
  duplicate, you're asked to confirm interactively (`Submit this request anyway?
  [y/N]`); `--force` still skips the prompt and submits, and `-o json|yaml`
  callers get a `--force`-guidance error instead of a prompt. A clean request is
  submitted with no extra step.

### Deprecated

- The provider-specific **`ankra cluster {hetzner,ovh,upcloud} upgrade`**,
  **`scale`**, **`node-group <list|add|scale|upgrade|delete>`**, and
  **`deprovision`** commands are deprecated in favour of the cloud-agnostic
  `ankra cluster upgrade` / `scale` / `node-group` / `deprovision` verbs, which
  detect the provider automatically. The old commands still work and now print a
  runtime warning pointing at the replacement; they are scheduled for removal in
  v0.5.0. See `DEPRECATIONS.md`.

## v0.3.0 - 2026-06-11

First stable release of the v0.3.0 line. It consolidates everything shipped in
the **v0.3.0-rc0 → rc3** release candidates and adds direct kubeconfig, metrics,
support and stack-profile tooling on top, so you can drive an Ankra cluster
end-to-end from the terminal. Install it with the standard one-liner or
`ankra upgrade`; the beta channel is no longer required for the v0.3.0 features.

### Security

- **`ankra cluster encrypt manifest | addon` no longer produces files that only
  look encrypted.** SOPS' `encrypted_regex` matches YAML key names during tree
  traversal, not dotted paths, so `--key data.password` previously matched
  nothing: the file gained full `sops:` metadata (age recipient, mac) while the
  secret value stayed plaintext base64, and `encrypted_paths` was still updated.
  A dotted `--key` is now normalised to its last segment (`data.password` →
  `password`) with a notice, and after every encryption the CLI verifies the
  target key's value is real `ENC[...]` ciphertext - hard-failing before any
  file write or stack PATCH when SOPS encrypted nothing. The `--help` examples
  and the `ankra-sops-secrets` skill no longer steer users into the dotted-path
  form.

### Added

- **`ankra cluster kubeconfig add | remove | list`** and **`ankra cluster
  kube-token`** - wire `kubectl` straight to an Ankra cluster. `kube-token`
  prints a short-lived Kubernetes `ExecCredential` for use as a credential
  plugin, and `kubeconfig add` writes an `ankra-*` context (exec-based, or
  `--embed-token`) into your kubeconfig with atomic `0600` writes that preserve
  any foreign entries and use collision-safe context naming.
- **`ankra cluster metrics query | query-range`** - proxy a PromQL query (instant
  or range) to the cluster's Prometheus metrics source, with `table | json |
  yaml` output for ad-hoc inspection and CI.
- **`ankra support create | list | get | comment | attach | close`** - open and
  track Ankra support requests from the CLI, including image/screenshot
  attachments. Each request goes through a mandatory AI review; use `--force` to
  submit a request the reviewer flags.
- **`ankra stack-profiles list | export-iac | import`** - manage reusable,
  organisation-level stack profiles as `ClusterInfrastructureAsCode` YAML
  (export a profile version, import one from a file).
- **`ankra cluster draft`** - stage every stack in an `ImportCluster` as a
  reviewable draft instead of applying it; nothing is deployed by the command
  itself.
- **`ankra cluster validate`** - the offline `apply --dry-run` checks plus
  server-side chart-existence, plaintext-secret, and parent-reference
  validation; CI-friendly exit codes and `--strict-secrets`.
- **Self-update & beta channel** - `ankra upgrade` downloads, SHA-256-verifies
  and atomically swaps the binary, with `--version` pinning for upgrade,
  downgrade and rollback (`--allow-unverified` for releases that predate
  published checksums), and an `ankra config beta enable|disable|status`
  pre-release channel with semver-aware precedence (a stable release outranks
  its release candidates).
- **Offline dependency-tree and referenced-file validation** in
  `ankra cluster apply`, and **`--dry-run`** for `apply` / `delete cluster`
  (fully offline, no token, CI-friendly).
- **`--watch` and `-o json|yaml`** for `ankra cluster operations` list and
  steps.
- **Shared `-o json|yaml` output across commands**, and unexpected platform
  errors now print a hint to file the bug with `ankra support create`.
- **OVH command parity with the web UI**:
  - `ovh regions --credential-id <id>` - list the OVH Cloud regions a
    credential's project can actually deploy in.
  - `ovh stop <cluster_id>` and `ovh start <cluster_id>
    [--scope all|control_plane]` - stop a cluster's compute while keeping its
    configuration, then start it again later.
  - `ovh access-info <cluster_id>` - gateway (bastion) and control plane IPs
    with ready-to-use `ssh -J` jump and Kubernetes API port-forward commands.
  - `ovh ssh-keys get|set` - view and replace the SSH key credentials attached
    to a cluster (changes apply on the next reconciliation).
  - `ovh node-group add --labels k=v,... --taints k=v:Effect,...`, plus
    `node-group labels` / `node-group taints` to update existing groups (an
    empty value clears them; taint effect defaults to `NoSchedule`).
  - `ovh control-plane ...` and `ovh nodes ...` now reach the public API
    (`/api/v1/clusters/ovh/...`), so they work against a token-authenticated
    CLI session.

### Changed

- **`cluster apply` and the cloud `node-group` mutations (Hetzner, OVH,
  UpCloud)** submit async by default (`202 Accepted`); `--wait` blocks until
  the platform finishes and prints the full result (including the agent install
  command on first import), bounded by `--timeout` (default 10m).
- **`ankra cluster apply`** understands the `prometheus_metrics` spec field.

### Fixed

- **`ankra credentials get`** resolves a name to an ID (trying the v2
  platform-credential lookup before the legacy table).
- **`ankra org members` / `org current`** honour `--org` and validate the saved
  selection instead of sending a stale value.
- An unknown `--cluster` name fails clearly instead of forwarding a non-UUID
  value and producing an opaque server-side error.

### Details and examples

#### Stage changes as drafts with `ankra cluster draft`

`ankra cluster draft -f cluster.yaml` stages every stack in an ImportCluster YAML as a reviewable draft instead of applying it. The local checks run first (the same as `ankra cluster apply --dry-run`), then each stack is saved as a resource draft you can review, edit, and deploy from the Ankra stack builder - nothing is deployed by the command itself.

If the cluster does not exist yet it is imported first (live), since drafts can only be attached to an existing cluster. Stacks that already match the cluster's desired state are reported as `no changes` rather than creating an empty draft. The command exits non-zero if any stack fails validation.

```bash
ankra cluster draft -f cluster.yaml
```

#### Server-side validation with `ankra cluster validate`

`ankra cluster validate -f cluster.yaml` runs the same offline checks as `ankra cluster apply --dry-run` (structure, referenced-file YAML, parent/dependency tree) and then sends the spec to the Ankra API for the checks that need server-side data - checks the offline path cannot perform:

- **chart existence** in the Helm registries connected to your organisation,
- **plaintext secret detection** for Kubernetes `Secret` manifests and addon values that are not SOPS-encrypted,
- **parent references** resolved against an existing cluster's deployed resources (with `--cluster <id>`).

Nothing is applied. Warnings (e.g. plaintext secrets) are printed but do not fail the command; pass `--strict-secrets` to treat plaintext secrets as errors. The command exits non-zero when validation finds errors, so it drops straight into CI.

```bash
ankra cluster validate -f cluster.yaml
ankra cluster validate -f cluster.yaml --strict-secrets
ankra cluster validate -f cluster.yaml --cluster <cluster_id>
```

#### Self-update with `ankra upgrade`

`ankra upgrade` downloads and installs the latest Ankra CLI release, replacing
the running binary in place. It resolves the latest release tag from GitHub
(or installs a pinned `--version v0.2.5`), downloads the matching
`ankra-cli-<os>-<arch>` asset, verifies it against the published SHA-256
checksum, and atomically swaps the executable. The command needs no API token.

Pin an exact release with `--version` (with or without the leading `v`) to
upgrade *or* downgrade - a pinned version installs whether it is newer, older
or the same as the running binary, so it doubles as a rollback. Only an
unpinned `ankra upgrade` keeps the "already up to date" / "installed version is
newer" safety checks; pinning is treated as explicit intent and asks for a
single confirmation (`Upgrade` / `Downgrade` / `Reinstall`).

If a release does not publish a checksum, the upgrade fails closed rather than
installing an unverified binary; pass `--allow-unverified` to override that for
older releases that predate published checksums.

```bash
ankra upgrade                       # upgrade to the latest release
ankra upgrade --check               # report whether a newer release is available
ankra upgrade --version v0.2.5      # install an exact release (upgrade)
ankra upgrade --version 0.1.9 --yes # downgrade/roll back, no confirmation prompt
ankra upgrade --version v0.1.0 --allow-unverified  # release without a checksum
```

If the installed binary lives in a directory the current user cannot write
(for example `/usr/local/bin`), the command prints a clear message pointing to
`sudo ankra upgrade` or the install script.

#### Beta (pre-release) update channel

`ankra config beta enable` opts the CLI into pre-release versions. When the
beta channel is enabled, `ankra upgrade` resolves the newest release
*including* release candidates (for example `v0.3.0-rc.1`); when disabled (the
default) only stable `x.x.x` releases are installed. The preference is stored
in `~/.ankra/settings.json`, separately from credentials.

```bash
ankra config beta enable     # opt into pre-releases
ankra config beta status     # show the current channel
ankra config beta disable    # back to stable only (default)
ankra upgrade --beta         # one-off: include pre-releases for this run
```

Version comparison now follows semantic-versioning precedence, so a stable
release outranks its release candidates (`v0.3.0` > `v0.3.0-rc.2` > `v0.3.0-rc.1`).

#### Offline dependency-tree validation in `ankra cluster apply`

`ankra cluster apply` now validates the parent (`parents:`) graph of the
assembled `ImportCluster` document before it is sent to the API, in addition to
the existing structural and `from_file` checks. The validation enforces that
resource names are unique per kind across the whole document (parents resolve by
`kind`+`name` with no stack qualifier, so a duplicate is ambiguous), that every
parent reference uses a valid `kind` (`manifest` or `addon`), names a resource
declared somewhere in the document (cross-stack references allowed), and that
the resulting graph is acyclic. This catches dependency errors locally that the
backend would otherwise only reject at apply time (HTTP 422).

It runs for both real applies and `--dry-run`, so you can lint a `cluster.yaml`
end-to-end without a token or network:

```bash
ankra cluster apply -f cluster.yaml --dry-run
# Invalid ImportCluster in "cluster.yaml":
#   dependency cycle detected: addon "a" -> addon "b" -> addon "a"
```

#### Referenced-file YAML validation in `ankra cluster apply`

Every file reference in the document is now resolved and validated, regardless
of whether its content is ultimately used. Manifest content (`manifest` inline
or `from_file`, including multi-document files) and addon values
(`configuration.values` inline or `configuration.from_file`) are parsed to
confirm valid YAML; `stack.description_from_file` is resolved and read for
existence even when an inline `description` is also set (previously the file
reference was silently skipped in that case). Errors name the resolved file and
the problem:

```bash
ankra cluster apply -f cluster.yaml --dry-run
# Invalid ImportCluster in "cluster.yaml":
#   stack "logging": manifest "broken": the file referenced by 'from_file' ("/abs/path/broken.yaml") is not valid YAML: ...
```

#### `--dry-run` for `ankra cluster apply` and `ankra delete cluster`

`ankra cluster apply --dry-run` runs the structural, referenced-file, and
dependency-tree validation above and then exits without contacting the API.
`ankra delete cluster --dry-run` reports the cluster it would delete without
calling the API. Both dry-run modes are fully offline and no longer require a
token, so they can run in pre-merge CI without credentials. (Dry-run modes that
still query live cluster state, such as `cluster addons upgrade --dry-run`,
continue to require authentication.)

#### Watch and machine-readable output for `ankra cluster operations`

`ankra cluster operations list` gains `--watch`/`-w` to continuously poll and
refresh until every execution reaches a terminal state, with a configurable
`--interval` (default `5s`, floored at `1s`). Both `operations list` and
`operations steps` gain `-o json|yaml` for machine-readable output in CI.
`--watch` cannot be combined with `-o` (structured output is rendered once).

```bash
ankra cluster operations list --watch --interval 10s
ankra cluster operations steps <execution_id> -o json
```

## v0.2.4 - May 2026

### New Features

#### Variables CRUD at Organisation, Cluster, and Stack Scopes

`ankra org variables` and `ankra cluster variables` are new top-level command
groups for managing template variables that get substituted into stack
manifests and addon values at deploy time. Stack-scoped variables are managed
via `ankra cluster stacks variables`. All three scopes have the same UX:

```bash
# Organisation (available to every cluster)
ankra org variables list
ankra org variables set DB_HOST db.example.com --description "Primary DB"
ankra org variables get DB_HOST
ankra org variables delete DB_HOST

# Cluster (shadows org variables on that cluster)
ankra cluster variables list --cluster prod
ankra cluster variables set DB_HOST db.prod.example.com

# Stack (most specific; shadows cluster + org variables on that stack)
ankra cluster stacks variables list demo-web-app
ankra cluster stacks variables set demo-web-app FEATURE_FLAG enabled
```

`set` is an upsert: it creates the variable, or updates it if a variable with
the same name already exists. The value can also be read from stdin with `-`
(useful for piping secrets from a vault or `pass`). All `list`/`get` commands
support `-o json|yaml` for scripting. `delete` prompts for confirmation
(`--yes` to skip).

Org and cluster variables are exposed on new bearer-token endpoints
(`/api/v1/org/variables` and `/api/v1/org/clusters/imported/{id}/variables`)
that wrap the existing usecases; stack variables travel through the same
partial-stack PATCH used by `manifests upgrade` / `addons upgrade`.

#### Encrypt and Decrypt Live Cluster Resources with SOPS

`ankra cluster encrypt` and `ankra cluster decrypt` can now operate directly on
manifests and addons stored on a live cluster, without needing a local
`cluster.yaml`. They mirror the partial-stack PATCH flow used by
`manifests upgrade` / `addons upgrade`: fetch the current content, call the
SOPS API to encrypt/decrypt, and (for encrypt) push the result back with
`encrypted_paths` updated.

```bash
# Encrypt a key in a live manifest on the selected cluster
ankra cluster encrypt manifest db-secret --key data.password

# Encrypt a key in a live addon's values, with an explicit cluster + stack
ankra cluster encrypt addon --name grafana --key adminPassword \
  --cluster prod --stack monitoring

# Print decrypted content from a live cluster
ankra cluster decrypt manifest db-secret
ankra cluster decrypt addon --name grafana --cluster prod
```

The existing `-f <cluster.yaml>` file mode is unchanged and remains for GitOps
workflows where the source of truth lives on disk. The two modes are mutually
exclusive; cluster mode is the default when no `-f` is given. A new
`decrypt addon` subcommand brings the addon variant to parity with the manifest
variant.

#### Install Ankra Agent Skills

`ankra skills` installs the curated Ankra Agent Skills (for Cursor, Claude Code, and OpenClaw)
into a skills directory. The skills are embedded in the CLI binary, so installation works
offline and is versioned with the release.

```bash
ankra skills list                  # list available skills, marking installed ones
ankra skills install               # install all into ~/.cursor/skills (personal)
ankra skills install --editor claude-code  # install all into ~/.claude/skills
ankra skills install --project .   # install into ./.cursor/skills (project)
ankra skills install --editor claude-code --project .  # install into ./.claude/skills
ankra skills install ankra-gitops  # install only named skills
ankra skills uninstall             # remove all Ankra skills
```

Use `--force` to overwrite existing skills and `--source <dir>` to install from a local
skills directory instead of the embedded copy. This is separate from `ankra openclaw skill`,
which generates a per-cluster SKILL.md.

#### Manage Dependency Parents from the CLI

`ankra cluster addons upgrade` and `ankra cluster manifests upgrade` now accept
`--add-parent`, `--remove-parent`, and `--set-parent` flags to edit a resource's
dependency parents (which control deployment ordering inside a stack) without
re-applying the whole `cluster.yaml`. Parents are given as
`name=<name>,kind=<manifest|addon>` (kind defaults to `manifest`).

```bash
# Make an addon wait for a namespace manifest
ankra cluster addons upgrade infisical \
  --add-parent name=infisical-ns,kind=manifest \
  --cluster website-demo

# Replace all parents at once
ankra cluster manifests upgrade web \
  --set-parent name=infisical-ns,kind=manifest \
  --set-parent name=infisical,kind=addon \
  --cluster website-demo

# Remove a parent (removing the last one clears the link)
ankra cluster manifests upgrade web \
  --remove-parent name=infisical-ns,kind=manifest \
  --cluster website-demo
```

`--set-parent` replaces the list wholesale and is mutually exclusive with
`--add-parent` / `--remove-parent`.

#### Read and Delete Manifests and Addon Values

Two new read commands print the current stored content, ready to pipe to a file
or edit and re-apply:

```bash
ankra cluster addons values website > values.yaml
ankra cluster manifests get web > web.yaml
```

Both support `-o raw` to emit the base64-encoded form. A new
`ankra cluster manifests delete <name>` command disconnects a manifest from its
stack (removing its resources from the cluster); the owning stack is resolved
automatically and a confirmation prompt protects the operation (skip with
`--yes`, preview with `--dry-run`).

#### Patch a Manifest In-Place with `--set`

`ankra cluster manifests upgrade` now accepts helm-style `--set`, `--set-string`,
and `--set-file` flags to mutate a single path inside a manifest's Kubernetes
YAML, instead of only replacing the whole file. This makes it easy to bump, for
example, a Deployment image tag from CI.

```bash
# Bump a Deployment's image tag in place
ankra cluster manifests upgrade web \
  --set 'spec.template.spec.containers[name=app].image=nginx:1.27' \
  --cluster website-demo

# Pick a document when the manifest holds several
ankra cluster manifests upgrade web \
  --target-kind Deployment --target-name web \
  --set 'spec.replicas=3' \
  --cluster website-demo
```

`--set*` MUTATE the existing manifest and are mutually exclusive with
`--from-file` / `--manifest -`, which REPLACE it. When a manifest contains more
than one document, use `--target-kind` / `--target-name` to choose which one to
edit.

#### Address List Items by Field with `--set` Selectors

Both `manifests upgrade` and `addons upgrade` `--set` paths can now address a
list item by a stable field instead of a fragile numeric index. For example,
`containers[name=app].image` targets the container named `app`, and
`env[name=LOG_LEVEL].value` targets that environment entry. A selector that
matches nothing fails with a clear error rather than silently creating an entry.
Numeric indexes (`containers[0]`) continue to work.

#### Run Commands Against a Specific Organisation (`--org`)

A new global `--org` flag (or the `ANKRA_ORG` environment variable) runs a
single command against any organisation you belong to, without changing your
selected organisation. The value accepts an organisation name or ID.

```bash
# Run against another organisation by name, just for this command
ankra --org "Acme Corp" cluster list

# Or by ID
ankra --org 22222222-2222-2222-2222-222222222222 get pods my-cluster

# Scope a whole shell session via the environment
export ANKRA_ORG="Acme Corp"
ankra cluster list
```

The override is per-request: it does not call `ankra org switch` and leaves your
persistently selected organisation untouched. You must be an active member of the
requested organisation, otherwise the API returns a permission error.

#### Control Plane Management

Inspect and change the control plane of a stopped cluster, without going through
the dashboard.

```bash
# Show the current configuration
ankra cluster hetzner control-plane get <cluster_id>

# Switch between 1 and 3 controllers (etcd quorum: only 1 or 3 is allowed)
ankra cluster hetzner control-plane set-count <cluster_id> 3

# Change the controller instance type
ankra cluster hetzner control-plane set-instance-type <cluster_id> cx33
```

The same commands are available for OVH (`ankra cluster ovh control-plane …`)
and UpCloud (`ankra cluster upcloud control-plane …`). The cluster must be
stopped; changes apply the next time you start the cluster.

#### Cluster Nodes Listing

List every server Ankra manages for the cluster (control plane, workers, and
bastion or gateway), or drill into one for full spec and metadata. Soft-deleted
entries from a stopped cluster are listed too, so the saved topology is visible
before re-provisioning.

```bash
ankra cluster hetzner nodes list <cluster_id>
ankra cluster hetzner nodes list <cluster_id> --json
ankra cluster hetzner nodes get <cluster_id> <node_id>
ankra cluster hetzner nodes get <cluster_id> <node_id> --json
```

Available for all providers (`hetzner`, `ovh`, `upcloud`).

#### Surgical Addon and Manifest Upgrades

Two new subcommands for in-place updates against the existing partial-stack endpoint - no more hand-editing the full `ImportCluster.yaml`.

##### Bump an addon's chart version

```bash
ankra cluster addons upgrade ankra-website \
  --chart-version 1.0.146 \
  --cluster website-demo
```

##### Tweak a single Helm values field with `--set` (helm-style)

```bash
ankra cluster addons upgrade website \
  --set image.tag=1.0.146 \
  --cluster website-demo
```

`--set` accepts comma-separated dotted paths with array indexing (`ingress.hosts[0].host=demo.ankra.io`).

> `--set` vs `--set-string`: `--set image.tag=1.0.146` keeps the value a string because `1.0.146` is not a valid number. `--set image.tag=2.0` would coerce to the float `2.0`, which Helm renders as `2`. When the value is a valid number/bool but you want it to stay a string, use `--set-string image.tag=2.0`. `--set-file key=path` reads file contents as the value (useful for certs or configmap blobs).

##### Replace the whole values document

```bash
ankra cluster addons upgrade website \
  --values-from-file ./values.yaml \
  --cluster website-demo
```

`--set*` and `--values-from-file` are mutually exclusive: `--set*` mutates the existing document while `--values-from-file` replaces it.

##### Update a manifest

```bash
ankra cluster manifests upgrade demo-namespace \
  --from-file manifests/demo-namespace.yaml \
  --cluster website-demo
```

##### Common options

- `--cluster <name|id>` - defaults to the selected cluster.
- `--stack <name>` - addons only, required when the same addon name exists in multiple stacks. Manifest names are globally unique on a cluster, so `manifests upgrade` has no `--stack` flag.
- `--registry-name`, `--registry-url`, `--registry-credential-name` - atomically retag the addon's registry.
- `--namespace` - destructive for addons (Helm reinstall); requires `--yes` or interactive confirmation.
- `--dry-run` - print the before/after YAML; no API write.
- `-o json|yaml` - machine-readable output for CI scripts.

All upgrades go through the same partial-stack endpoint as the UI, so they are atomic, locked, and produce a single git commit per invocation when gitops is enabled.

### API Endpoints

- `GET /api/v1/clusters/{provider}/{id}/control-plane` - read controller count, instance type and editability
- `PUT /api/v1/clusters/{provider}/{id}/control-plane` - change controller count (1 or 3)
- `PUT /api/v1/clusters/{provider}/{id}/control-plane/instance-type` - change controller instance type
- `GET /api/v1/clusters/{provider}/{id}/nodes` - list all managed servers for the cluster
- `GET /api/v1/clusters/{provider}/{id}/nodes/{node_id}` - full spec and metadata for a node

### Deprecations

- `ankra chat` currently uses the bearer-token streaming endpoints
  `/api/v1/chat/general` and `/api/v1/org/clusters/{cluster_id}/kubernetes/chat`.
  These are now deprecated and will be removed in a future release; the platform
  now responds with `Deprecation: true` and a `Sunset` header on these routes.
  When the warning prints, upgrade `ankra-cli` to the next release once a
  resumable session-based replacement has shipped on the platform.

## v0.1.129 - April 2026

### New Features

#### Node Group Management

Full CRUD for node groups on Hetzner, OVH, and UpCloud clusters. Each node group has its own instance type, node count, Kubernetes labels, and taints.

##### List Node Groups

```bash
ankra cluster hetzner node-group list <cluster_id>
```

Example output:

```
default              type=cx33     count=2  labels=0  taints=0
gpu-workers          type=ccx33    count=3  labels=1  taints=1
```

##### Add a Node Group

```bash
ankra cluster hetzner node-group add <cluster_id> \
  --name gpu-workers \
  --instance-type ccx33 \
  --count 3
```

##### Scale a Node Group

```bash
ankra cluster hetzner node-group scale <cluster_id> default 4
```

Node groups can be scaled to 0 (removes all servers but keeps the group definition).

##### Upgrade Instance Type

```bash
ankra cluster hetzner node-group upgrade <cluster_id> default cx43
```

Instance type upgrades are irreversible - Hetzner disk enlargement cannot be undone. To use a smaller type, create a new node group and delete the old one.

##### Delete a Node Group

```bash
ankra cluster hetzner node-group delete <cluster_id> gpu-workers
```

##### OVH and UpCloud

The same commands are available for OVH and UpCloud clusters:

```bash
# OVH
ankra cluster ovh node-group list <cluster_id>
ankra cluster ovh node-group add <cluster_id> --name workers --instance-type b2-15 --count 2
ankra cluster ovh node-group scale <cluster_id> workers 4
ankra cluster ovh node-group upgrade <cluster_id> workers b2-30
ankra cluster ovh node-group delete <cluster_id> workers

# UpCloud
ankra cluster upcloud node-group list <cluster_id>
ankra cluster upcloud node-group add <cluster_id> --name workers --instance-type 4xCPU-8GB --count 2
ankra cluster upcloud node-group scale <cluster_id> workers 4
ankra cluster upcloud node-group upgrade <cluster_id> workers 8xCPU-16GB
ankra cluster upcloud node-group delete <cluster_id> workers
```

#### Node Groups at Cluster Creation

The `node_groups` field is now supported in the cluster create API for all providers. When provided, it replaces `worker_count` and `worker_server_type`:

```json
{
  "node_groups": [
    {"name": "default", "instance_type": "cx33", "count": 2},
    {"name": "gpu", "instance_type": "ccx33", "count": 1, "labels": {"gpu": "true"}, "taints": [{"key": "gpu", "value": "true", "effect": "NoSchedule"}]}
  ]
}
```

### Improvements

- **Server naming**: Servers are now named `{cluster}-{group_name}-{index}` instead of `{cluster}-worker-{index}` for better identification.
- **No online requirement**: Node group operations no longer require the cluster to be online.
- **Safe instance type changes**: Servers are powered off, verified off, resized, then powered back on. If the resize fails, the server is powered back on automatically.
- **Graceful K8s cleanup**: K8s uninstall during node deletion is now best-effort - unreachable nodes (powered off, deleted) no longer block the delete operation.

### API Endpoints

- `GET /api/v1/clusters/hetzner/{id}/node-groups` - list node groups
- `POST /api/v1/clusters/hetzner/{id}/node-groups` - add a node group
- `PUT /api/v1/clusters/hetzner/{id}/node-groups/{name}/scale` - scale a node group
- `PUT /api/v1/clusters/hetzner/{id}/node-groups/{name}/instance-type` - upgrade instance type
- `PUT /api/v1/clusters/hetzner/{id}/node-groups/{name}/labels` - update labels
- `PUT /api/v1/clusters/hetzner/{id}/node-groups/{name}/taints` - update taints
- `DELETE /api/v1/clusters/hetzner/{id}/node-groups/{name}` - delete a node group

Same endpoints available for OVH (`/clusters/ovh/...`) and UpCloud (`/clusters/upcloud/...`).

---

## v0.1.128 - April 2026

### New Features

#### Hetzner: Multiple SSH Key Support

Hetzner cluster creation now supports attaching multiple SSH key credentials with the `--ssh-key-credential-ids` flag. Pass a comma-separated list of credential IDs to deploy multiple keys to all servers.

```bash
ankra cluster hetzner create \
  --name my-cluster \
  --credential-id <hetzner_credential_id> \
  --ssh-key-credential-ids <key_id_1>,<key_id_2>,<key_id_3> \
  --location fsn1 \
  --control-plane-count 1 \
  --worker-count 2
```

The existing `--ssh-key-credential-id` flag continues to work for single-key usage.

#### UpCloud Cloud Cluster Management

Full lifecycle management for UpCloud clusters, including provisioning, deprovisioning, scaling, and Kubernetes version upgrades. UpCloud clusters use managed SDN Routers and NAT Gateways for private networking.

##### Create a Cluster

```bash
ankra cluster upcloud create \
  --name my-cluster \
  --credential-id <upcloud_credential_id> \
  --ssh-key-credential-id <ssh_key_credential_id> \
  --zone fi-hel1 \
  --control-plane-count 1 \
  --control-plane-plan 2xCPU-4GB \
  --worker-count 2 \
  --worker-plan 2xCPU-4GB
```

##### Deprovision a Cluster

Deprovision now uses the DAG-based operation system. Resources are deleted in the correct dependency order via the scheduler, and the cluster is only removed once all resources are cleaned up.

```bash
ankra cluster upcloud deprovision <cluster_id>
```

Example output:

```
UpCloud cluster deprovision initiated!
  Cluster ID: abc123
  Operation ID: op-456
  Resources queued for deletion: 11
```

##### Check Worker Count

```bash
ankra cluster upcloud workers <cluster_id>
```

##### Scale Workers

```bash
ankra cluster upcloud scale <cluster_id> 4
```

##### Check Kubernetes Version

```bash
ankra cluster upcloud k8s-version <cluster_id>
```

##### Upgrade Kubernetes Version

```bash
ankra cluster upcloud upgrade <cluster_id> v1.31.2+k3s1
```

#### UpCloud API Credentials

Manage UpCloud API credentials for cluster provisioning. UpCloud uses a single API token for authentication.

##### List UpCloud Credentials

```bash
ankra credentials upcloud list
```

##### Create an UpCloud Credential

```bash
ankra credentials upcloud create --name my-upcloud-cred --api-token <token>
```

##### List SSH Key Credentials

```bash
ankra credentials upcloud ssh-key list
```

##### Create an SSH Key Credential

```bash
ankra credentials upcloud ssh-key create --name my-key --generate
ankra credentials upcloud ssh-key create --name my-key --public-key "ssh-ed25519 AAAA..."
```

### Improvements

- **DAG-based deprovision**: Cluster deletion now creates a tracked operation with individual delete jobs, visible in the Operations UI. The cluster is only marked as deleted once all resources are successfully destroyed.
- **Parallel server deletion**: Multiple server delete jobs run concurrently in the DAG, reducing deprovision time.
- **Best-effort agent uninstall**: The Ankra agent uninstall step no longer blocks deprovision if SSH or Helm is unavailable.

### API Endpoints

- `POST /api/v1/clusters/upcloud` - create an UpCloud cluster
- `DELETE /api/v1/clusters/upcloud/{id}` - deprovision a cluster (returns operation ID)
- `GET /api/v1/clusters/upcloud/{id}/worker-count` - get worker count
- `POST /api/v1/clusters/upcloud/{id}/scale-workers` - scale workers
- `GET /api/v1/clusters/upcloud/{id}/k8s-version` - get Kubernetes version
- `POST /api/v1/clusters/upcloud/{id}/upgrade-k8s-version` - upgrade Kubernetes version
- `GET /api/v1/credentials/upcloud` - list UpCloud credentials
- `POST /api/v1/credentials/upcloud` - create an UpCloud credential
- `GET /api/v1/credentials/upcloud/ssh-keys` - list SSH key credentials
- `POST /api/v1/credentials/upcloud/ssh-key` - create an SSH key credential

---

## v0.1.127

### New Features

#### OVH Cloud Cluster Management

Full lifecycle management for OVH Cloud clusters, including provisioning, deprovisioning, scaling, and Kubernetes version upgrades.

##### Create a Cluster

```bash
ankra cluster ovh create \
  --name my-cluster \
  --credential-id <ovh_credential_id> \
  --ssh-key-credential-id <ssh_key_credential_id> \
  --region GRA7 \
  --control-plane-count 1 \
  --control-plane-flavor-id b2-15 \
  --worker-count 2 \
  --worker-flavor-id b2-15
```

##### Deprovision a Cluster

```bash
ankra cluster ovh deprovision <cluster_id>
```

##### Check Worker Count

```bash
ankra cluster ovh workers <cluster_id>
```

Example output:

```
Worker Count: 2
```

##### Scale Workers

```bash
ankra cluster ovh scale <cluster_id> 4
```

Example output:

```
Scaling workers.
  Previous count: 2
  New count:      4
```

##### Check Kubernetes Version

```bash
ankra cluster ovh k8s-version <cluster_id>
```

Example output:

```
Kubernetes Version: v1.31.2+k3s1
  Distribution: k3s
```

##### Upgrade Kubernetes Version

```bash
ankra cluster ovh upgrade <cluster_id> v1.35.1+k3s1
```

Example output:

```
Kubernetes version upgrade initiated.
  Previous version: v1.31.2+k3s1
  New version:      v1.35.1+k3s1
  Nodes affected:   3
```

#### OVH API Credentials

Manage OVH Cloud API credentials for cluster provisioning.

##### List OVH Credentials

```bash
ankra credentials ovh list
```

##### Create an OVH Credential

```bash
ankra credentials ovh create --name my-ovh-cred --project-id <project_id>
```

Prompts securely for application key, application secret, and consumer key. Credentials are validated against the OVH API on creation.

##### List SSH Key Credentials

```bash
ankra credentials ovh ssh-key list
```

##### Create an SSH Key Credential

```bash
ankra credentials ovh ssh-key create --name my-key --generate
```

Use `--generate` to create a new keypair, or omit it to provide your own public key.

### API Endpoints

- `POST /api/v1/clusters/ovh` - create an OVH cluster
- `DELETE /api/v1/clusters/ovh/{id}` - deprovision a cluster
- `GET /api/v1/clusters/ovh/{id}/worker-count` - get worker count
- `POST /api/v1/clusters/ovh/{id}/scale-workers` - scale workers
- `GET /api/v1/clusters/ovh/{id}/k8s-version` - get Kubernetes version
- `POST /api/v1/clusters/ovh/{id}/upgrade-k8s-version` - upgrade Kubernetes version
- `GET /api/v1/credentials/ovh` - list OVH credentials
- `POST /api/v1/credentials/ovh` - create an OVH credential
- `GET /api/v1/credentials/ovh/ssh-keys` - list SSH key credentials
- `POST /api/v1/credentials/ovh/ssh-key` - create an SSH key credential

---

## v0.1.126

### New Features

#### Hetzner Worker Scaling

Scale worker nodes on a Hetzner cluster up or down (1-10 nodes):

```bash
ankra cluster hetzner scale <cluster_id> <count>
```

Example:

```bash
ankra cluster hetzner scale abc123 5
```

Example output:

```
Scaling workers.
  Previous count: 3
  New count:      5
```

#### Hetzner Kubernetes Version Upgrade

Upgrade the Kubernetes (k3s) version across all nodes in a Hetzner cluster:

```bash
ankra cluster hetzner upgrade <cluster_id> <target_version>
```

Example:

```bash
ankra cluster hetzner upgrade abc123 v1.30.0+k3s1
```

Example output:

```
Kubernetes version upgrade initiated.
  Previous version: v1.29.1+k3s1
  New version:      v1.30.0+k3s1
  Nodes affected:   4
```

### API Endpoints

- `POST /api/v1/clusters/hetzner/{id}/scale-workers` - scale workers
- `GET /api/v1/clusters/hetzner/{id}/k8s-version` - fetch current k8s version
- `POST /api/v1/clusters/hetzner/{id}/upgrade-k8s-version` - trigger k8s version upgrade

---

## v0.1.125

### New Features

#### Kubernetes Version Query

Check the current Kubernetes version running on a Hetzner cluster:

```bash
ankra cluster hetzner k8s-version <cluster_id>
```

Example output:

```
Kubernetes Version: v1.29.1+k3s1
  Distribution: k3s
```

#### Kubernetes Version Upgrade

Upgrade the Kubernetes (k3s) version across all nodes in a Hetzner cluster:

```bash
ankra cluster hetzner upgrade <cluster_id> <target_version>
```

Example:

```bash
ankra cluster hetzner upgrade abc123 v1.30.0+k3s1
```

Example output:

```
Kubernetes version upgrade initiated.
  Previous version: v1.29.1+k3s1
  New version:      v1.30.0+k3s1
  Nodes affected:   4
```

### API Endpoints

- `GET /api/v1/clusters/hetzner/{id}/k8s-version` - fetch current k8s version
- `POST /api/v1/clusters/hetzner/{id}/upgrade-k8s-version` - trigger k8s version upgrade

---

## v0.1.124

### New Features

#### Hetzner Cluster Management

Full lifecycle management for Hetzner clusters, including provisioning, deprovisioning, and scaling.

##### Create a Cluster

```bash
ankra cluster hetzner create \
  --name my-cluster \
  --credential-id <cred_id> \
  --ssh-key-credential-id <ssh_key_id> \
  --location fsn1 \
  --worker-count 3 \
  --worker-server-type cx33 \
  --control-plane-count 1 \
  --distribution k3s
```

##### Deprovision a Cluster

```bash
ankra cluster hetzner deprovision <cluster_id>
```

Example output:

```
Hetzner cluster deprovisioned successfully!
  Cluster ID: abc123
  Deleted servers: 4
  Deleted networks: 1
  Deleted SSH keys: 1
```

##### Check Worker Count

```bash
ankra cluster hetzner workers <cluster_id>
```

Example output:

```
Worker Count: 3
  Min: 1
  Max: 10
```

##### Scale Workers

```bash
ankra cluster hetzner scale <cluster_id> <worker_count>
```

Example:

```bash
ankra cluster hetzner scale abc123 5
```

Example output:

```
Scaling up from 3 to 5 workers.
```

#### Hetzner Credentials Management

Manage Hetzner API credentials and SSH keys.

##### List Hetzner Credentials

```bash
ankra credentials hetzner list
```

##### Create a Hetzner Credential

```bash
ankra credentials hetzner create --name my-hetzner-key
```

You will be prompted securely for the API token.

##### List SSH Key Credentials

```bash
ankra credentials hetzner ssh-key list
```

##### Create an SSH Key Credential

```bash
# Generate a new keypair
ankra credentials hetzner ssh-key create --name my-key --generate

# Or provide an existing public key
ankra credentials hetzner ssh-key create --name my-key --public-key "ssh-ed25519 AAAA..."
```

#### Stack Cloning Between Clusters

Clone stacks from one cluster to another as a draft for review before deployment.

```bash
# Clone a stack to another cluster
ankra cluster stacks clone my-stack --to target-cluster

# Clone with a new name
ankra cluster stacks clone my-stack --to target-cluster --name new-stack-name

# Clone without addon configurations
ankra cluster stacks clone my-stack --to target-cluster --include-config=false
```

Example output:

```
Cloning stack 'my-stack' to cluster 'target-cluster'...

Stack cloned successfully!
  Draft ID:    draft-456
  Stack Name:  my-stack
  Addons:      3
  Manifests:   2

The stack has been created as a draft. Open the Ankra dashboard to review and deploy.
```

---

## v0.1.123

### SOPS Encryption Commands

New commands for encrypting and decrypting manifest and addon configuration files using SOPS.

#### Breaking Change

- **Removed**: `ankra cluster sops <secret>` command has been removed

#### New Commands

##### Encrypt Manifest

Encrypt a specific key in a manifest file referenced by the cluster configuration.

```bash
ankra cluster encrypt manifest <manifest_name> --key <key_name> -f <cluster.yaml>
```

Example:
```bash
ankra cluster encrypt manifest trinity-database-secret --key TRINITY_DB_PASSWORD -f cluster.yaml
```

This will:
1. Find the manifest in the cluster YAML
2. Read the referenced manifest file
3. Encrypt the specified key using your organisation's SOPS key
4. Update the manifest file with encrypted values
5. Add the key to `encrypted_paths` in the cluster YAML

##### Encrypt Addon

Encrypt a specific key in an addon's values file.

```bash
ankra cluster encrypt addon --name <addon_name> --key <key_name> -f <cluster.yaml>
```

Example:
```bash
ankra cluster encrypt addon --name grafana --key adminPassword -f cluster.yaml
```

##### Decrypt Manifest

Decrypt and display the contents of a manifest file.

```bash
ankra cluster decrypt manifest <manifest_name> -f <cluster.yaml>
```

Example:
```bash
ankra cluster decrypt manifest trinity-database-secret -f cluster.yaml
```

#### Features

- **Add keys to existing encrypted files**: You can add new encrypted keys to files that are already SOPS-encrypted (as long as they were encrypted with your organisation's key)
- **Clear error messages**: If you try to encrypt a file that was encrypted by a different organisation, you'll get a helpful error message explaining the issue

---

## v0.1.122 and earlier - initial releases

Originally published as "Ankra CLI v1.0.0"; the tags actually shipped for this
initial line were `v0.1.115` through `v0.1.122`.

### Highlights

This release introduces the **Ankra CLI** - a powerful command-line interface for managing your Kubernetes infrastructure. Authenticate with SSO, chat with AI about your clusters, browse Helm charts, manage credentials, and control stacks - all from your terminal.

---

### New Features

#### SSO Authentication

Securely authenticate with the Ankra platform using browser-based SSO login with PKCE.

```bash
# Login to Ankra (opens browser for SSO)
ankra login

# Logout and clear credentials
ankra logout
```

Your credentials are securely stored in `~/.ankra.yaml` and automatically used for all subsequent commands.

---

#### AI-Powered Chat

Get instant help troubleshooting your infrastructure with AI-powered chat. Ask questions about your clusters, get recommendations, and analyze health issues.

##### Interactive Chat Mode

```bash
# Start an interactive chat session
ankra chat

# Chat with cluster context for better answers
ankra chat --cluster my-production-cluster
```

##### One-Shot Questions

```bash
# Ask a single question
ankra chat "Why are my pods in CrashLoopBackOff?"

# Ask with cluster context
ankra chat --cluster staging "How do I scale my deployment?"
```

##### Cluster Health Analysis

```bash
# Get AI-analyzed cluster health for the selected cluster
ankra chat health

# Include detailed AI analysis
ankra chat health --ai
```

##### Chat History Management

```bash
# List previous conversations
ankra chat history

# Show a specific conversation
ankra chat show <conversation_id>

# Delete a conversation
ankra chat delete <conversation_id>
```

---

#### Helm Charts

Browse and search the Helm chart catalog directly from your terminal.

##### List Available Charts

```bash
# List all available charts
ankra charts list

# Paginate through charts
ankra charts list --page 2 --page-size 50

# Show only subscribed charts
ankra charts list --subscribed
```

##### Search Charts

```bash
# Search for charts by name
ankra charts search nginx

# Search for monitoring solutions
ankra charts search prometheus
```

##### Chart Information

```bash
# Get detailed info about a chart
ankra charts info nginx

# Specify a repository
ankra charts info grafana --repository https://grafana.github.io/helm-charts
```

**Example Output:**

```
Chart: nginx

  Repository: bitnami (https://charts.bitnami.com/bitnami)

  Available Versions (10):
    - 15.1.2
    - 15.1.1
    - 15.1.0
    ...

  Available Profiles:
    - default: Standard nginx deployment
    - high-availability: Multi-replica HA setup
```

---

#### Credentials Management

Manage cloud provider and Git credentials for your clusters.

##### List Credentials

```bash
# List all credentials
ankra credentials list

# Filter by provider
ankra credentials list --provider github
```

##### View Credential Details

```bash
# Get details of a specific credential
ankra credentials get <credential_id>
```

##### Validate & Delete

```bash
# Check if a credential name is available
ankra credentials validate my-new-credential

# Delete a credential
ankra credentials delete <credential_id>
```

**Aliases:** `ankra creds`, `ankra cred`, `ankra credential`

---

#### Stack Management

Create, manage, and track infrastructure stacks on your clusters.

##### List & View Stacks

```bash
# First, select a cluster
ankra cluster select

# List all stacks on the active cluster
ankra cluster stacks list

# View details of a specific stack
ankra cluster stacks list my-monitoring-stack
```

**Example Output:**

```
Stack Details:
  Name:        my-monitoring-stack
  Description: Production monitoring
  State:       up
  Manifests:   3
  Addons:      2

  Manifests:
    ✓ prometheus-config
      ├─ kind: ConfigMap
      ├─ namespace: monitoring
      ├─ state: up
      └─ parents: none

  Addons:
    ✓ grafana
      ├─ chart: grafana:6.50.7
      ├─ namespace: monitoring
      ├─ state: up
      └─ parents: none
```

##### Create & Delete Stacks

```bash
# Create a new stack
ankra cluster stacks create my-new-stack --description "Application stack"

# Delete a stack
ankra cluster stacks delete old-stack
```

##### Rename & History

```bash
# Rename a stack
ankra cluster stacks rename old-name new-name

# View change history for a stack
ankra cluster stacks history my-stack
```

---

#### Cluster Clone

Clone stacks from an existing cluster to a new cluster configuration. Supports both local files and remote URLs.

```bash
# Clone all stacks from one cluster to another
ankra cluster clone source-cluster.yaml new-cluster.yaml

# Clone from a remote URL
ankra cluster clone https://github.com/org/repo/raw/main/cluster.yaml new-cluster.yaml

# Clone only specific stacks
ankra cluster clone cluster.yaml new-cluster.yaml --stack "monitoring" --stack "networking"

# Replace all stacks in the target cluster
ankra cluster clone cluster.yaml new-cluster.yaml --clean

# Force merge even with naming conflicts
ankra cluster clone cluster.yaml new-cluster.yaml --force

# Copy missing files from skipped stacks
ankra cluster clone cluster.yaml new-cluster.yaml --copy-missing
```

---

#### API Tokens

Manage API tokens for programmatic access.

```bash
# List all API tokens
ankra tokens list

# Create a new token
ankra tokens create my-ci-token

# Create token with expiration
ankra tokens create my-temp-token --expires "2024-12-31T00:00:00Z"

# Revoke a token
ankra tokens revoke <token_id>

# Delete a revoked token
ankra tokens delete <token_id>
```

---

#### Cluster Operations

```bash
# List all clusters
ankra cluster list

# Get cluster details
ankra cluster get my-cluster

# Select a cluster for subsequent commands
ankra cluster select

# Trigger reconciliation
ankra cluster reconcile my-cluster
```

---

### Bug Fixes

#### `ankra cluster clone` - Registry Linkage Fix

Fixed an issue where `ankra cluster clone` did not correctly format the linkage to existing registries when cloning stacks or entire clusters. Addon configurations that reference container registries (`registry_name`, `registry_url`, `registry_credential_name`) are now properly preserved and formatted in the cloned configuration.

**Before:** Registry references in cloned addons could be malformed or missing, causing deployment failures when the cloned cluster tried to pull images from private registries.

**After:** All registry linkage fields are correctly preserved and formatted, ensuring seamless deployments with private container registries.

---

#### `ankra chat` - API Request & Response Format Fix

Fixed issues where the chat command had incompatible field names with the backend API:

1. **Request fields:** The CLI was sending `message` and `history` fields, but the backend expects `query` and `conversation_history`.

2. **Response parsing:** The CLI was looking for `content` field in streaming events, but the backend sends content in the `data` field.

3. **Status message formatting:** Status messages (like "Processing...") were being concatenated inline with content, making output hard to read.

**Before:** Chat would fail with 422 validation errors, show empty responses, or display status messages inline with content:
```
Assistant: Processing...I'll generate a report...
```

**After:** The CLI now correctly sends `query` and `conversation_history` fields, properly parses the `data` field from streaming events, and formats status messages on separate lines:
```
Assistant: [Processing...]
I'll generate a report...
```

---

### Getting Started

```bash
# 1. Install the CLI (download from releases)

# 2. Login with SSO
ankra login

# 3. List your clusters
ankra cluster list

# 4. Select a cluster to work with
ankra cluster select

# 5. Start chatting with AI about your infrastructure
ankra chat "What's the status of my deployments?"
```

---

### Configuration

The CLI stores configuration in `~/.ankra.yaml`:

- **token**: Your API authentication token
- **base-url**: The Ankra platform URL (defaults to https://platform.ankra.app)

You can also use environment variables:

- `ANKRA_API_TOKEN`: Override the stored token
- `ANKRA_BASE_URL`: Override the base URL

---

**Full documentation:** https://docs.ankra.app/cli
