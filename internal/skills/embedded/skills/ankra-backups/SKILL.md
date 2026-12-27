---
name: ankra-backups
description: Protect every stateful stack into a backup vault and restore from it - `ankra backup vaults` (the S3-compatible buckets cluster backups and migration data move through), protecting a stack or an application deployment on a schedule, reading a cluster's backup posture with `ankra cluster backups status`, taking a restore point now, inspecting what one carries and what it does not, restoring a stack in place, cloning a stack onto another cluster with its data, and following the runs that move the data. Use when the user mentions backups, backup posture, backup vaults, restore points, protecting or restoring a stack, cloning a stack with its data, object storage for backups, an S3 or MinIO bucket for the platform, or asks where migration dumps are kept.
---

# Backups, restore points and vaults

## Recommended path

- Golden path **3, the estate**: one vault per environment (production and development kept
  apart), then **every stateful stack protected** into its environment's vault, on staggered
  schedules. `ankra cluster backups status` showing no stack with data at `no_policy` is the bar
  before calling a cluster production.
- Order: `vaults provision` -> `cluster stacks data list` -> `cluster stacks protect ... --backup-now
  --wait` -> `restore-points get` to prove one can be read.
- Day 2 (golden path **4**): a restore point before risky changes, restore in place or clone with
  data to rehearse; failed runs are read with `ankra runs` (`ankra-troubleshooting`).
- Avoid: an in-cluster Velero `Schedule` or CloudNativePG `ScheduledBackup` next to Ankra's
  policy (the data is captured twice and only Ankra's copies are listable), and vault keys in Git.

## Backup vaults

A backup vault is an organisation-level target for data that must survive a cluster:
an S3-compatible bucket plus the access keys to reach it, registered with Ankra. Cluster
backups are written to it, and `ankra migrate restore` uploads database dumps through it.
The platform verifies the keys against the bucket and the outcome is the vault's status -
a vault that is not **ready** is a vault nothing can restore from.

```bash
ankra backup vaults list
ankra backup vaults get offsite          # endpoint, bucket, status, and the failure excerpt when a check failed
```

### Adding a vault: provision or create

**Provision** - Ankra creates the bucket for you from one of the organisation's provider
credentials (Hetzner, UpCloud, DigitalOcean or Scaleway), mints or stores the keys, verifies
and registers the vault:

```bash
ankra backup vaults provision                    # everything defaulted; prints what it chose first
ankra backup vaults provision offsite --credential upcloud-main --region europe-1 --wait
```

Defaults are picked for you: the name (`backups`, then `backups-2`), the credential (the only
one Ankra can provision from) and the region (the provider's usual one). The vault shows
`provisioning` until the bucket exists and verifies. **Hetzner alone needs its Object Storage
key pair passed in or prompted for** - Hetzner issues those in the Cloud Console and its API
cannot mint them; the other providers need nothing beyond the credential.

**Create** - register a bucket you already run (MinIO, AWS S3, any S3-compatible store):

```bash
ankra backup vaults create offsite --endpoint https://s3.example.com --bucket cluster-backups
```

Leave `--access-key-id` and `--secret-access-key` off and let the command prompt - the keys
then never touch your shell history. In a script, pass `--access-key-id` and pipe the secret
key on stdin with `--secret-access-key-stdin`. `--region` only when the endpoint does not imply it;
`--path-style` is the default addressing and fits MinIO, pass `--path-style=false` for stores
that want virtual-hosted-style.

Prefer **provision** when a supported provider credential exists - the keys are minted for
the one bucket and never pass through your hands. Prefer **create** when backups must land in
storage you already govern (retention policies, object locks, your own encryption).

### Verification

The credential check runs when the vault is registered and its result sticks as the status.
After rotating or fixing the keys, re-run it:

```bash
ankra backup vaults verify offsite
```

`get` shows the failure excerpt when the last check failed - an endpoint typo, a dead key and
a missing bucket permission each read differently there. Migrations and restores pick "the
organisation's only **ready** vault" automatically; a vault stuck unverified breaks that
default silently, so `verify` after every key rotation.

### What a vault holds

```bash
ankra backup vaults contents production-backups                    # per restore point, read from the bucket
ankra backup vaults contents production-backups --orphans-only     # objects no restore point accounts for
ankra backup vaults contents production-backups --restore-point 0b2f --objects
```

`contents` reads the object store, not Ankra's rows, so it is how you confirm a deleted restore
point really left and find orphaned objects. Volume data sits in a repository shared per cluster
and namespace and is reported separately - never delete that prefix by hand.

Migration restores keep their uploads in the vault under `imports/<import-id>/` so they can
be restored again. List and remove them with `ankra migrate imports list` and
`ankra migrate imports delete <import-id>` (see `ankra-migrate`) - those dumps are complete
copies of production databases and should not outlive their purpose.

### Deleting a vault

```bash
ankra backup vaults delete offsite
ankra backup vaults delete offsite --destroy-provider-resources --yes
```

By default only Ankra's record and its stored keys go; **the bucket and everything in it stay
in your cloud account** - and keep billing. `--destroy-provider-resources` also empties and
deletes the bucket and removes what was minted for it (an UpCloud object-storage service, a
DigitalOcean Spaces key); every restore point in it is gone for good. It is refused for a
vault registering a bucket you created yourself - your bucket, your teardown.

## Rules

- **A vault is part of the recovery path - treat its bucket like production.** Scope the keys
  to that one bucket, keep it private, and rotate keys like any other credential
  (`verify` afterwards).
- **Prompt for keys, don't pass them as flags** - flags land in shell history and process
  lists.
- **One ready vault keeps the defaults working.** Restores and migrations resolve "the only
  ready vault"; with several, name one explicitly with `--vault` everywhere.
- **Deleting the vault does not delete the data** - and `--destroy-provider-resources` very
  much does. Know which of the two you mean before `--yes`.
- **Clean up imports after a verified migration** - dumps left in object storage are the
  quiet kind of data leak.
- **Read `Not carried` before you rely on a restore point.** Every listing and detail prints
  it; an omission nobody read is the same as an omission nobody was told about.

## Restore points

Backups and restore points are available to every organisation, with nothing to request.

A **restore point** is an immutable copy of a stack's data in a vault, self-describing enough
to be read without the cluster it came from. Backing up creates one; restoring applies one.

### Protect a stack

```bash
ankra cluster stacks data list shop                       # what a backup would have to carry
ankra cluster stacks protect shop --vault production-backups \
  --schedule "0 1 * * *" --retention daily=7,weekly=4,monthly=6 \
  --include-pvc shop/uploads --backup-now --wait
ankra cluster stacks unprotect shop                        # retype the stack name to confirm
```

Protection is a property of the stack, not a separate object: `protect` writes a backup block
onto the stack's definition and the platform converges on it by installing the backup data
plane. The command prints `Backup stack: installing` until that plane is actually on the
cluster, so nothing is called protected while the Velero that would do the protecting is still
arriving. `--vault` is required - a protected stack with nowhere to write to is not protected.
`--schedule` takes `hourly`, `daily`, `weekly` or a five-field cron expression. Databases are
captured by default and volumes only where named with `--include-pvc namespace/name`;
`--exclude-databases` needs `--confirm-exclude-databases` beside it. `--backup-now` takes the first restore point
immediately instead of waiting for the schedule. Unprotecting stops future backups and **keeps**
every restore point already taken.

The policy lands in the cluster YAML as a `backup` block on the stack (`enabled`, `vault`,
`schedule`, `retention`, `selection`), so from then on it is reviewed and versioned in GitOps like
everything else. Stagger schedules (`0 1 * * *`, `10 1 * * *`, ...) so captures do not compete
for disks and the vault. The first protect on a cluster installs the backup data plane (Velero
and the CloudNativePG Barman plugin); captures started before it lands wait rather than fail.

### Read the posture

```bash
ankra cluster backups status --cluster production
ankra cluster backups status --protection unprotected -o json
ankra application backups shop                             # per deployment of one application
```

One row per stack: `protected`, `unprotected` (with the reason - `no_policy` is the one you owe,
`no_data_assets` has nothing to carry) or `unknown` (Ankra could not assess it - not the same as
unprotected), with the last run and the next one.

**On a stack running CloudNativePG databases, a policy over a ready vault is no longer enough to
read `protected`.** The platform also checks the path the backup takes - the barman-cloud plugin
and each database's write-ahead log archive - and `protected` has to be earned from that evidence:

| Reason | Verdict | Means |
| --- | --- | --- |
| `barman_plugin_not_running` | unprotected | the barman-cloud plugin is observed not running, so the stack's database backups cannot be taken |
| `archiving_failing` | unprotected | a CloudNativePG Cluster reports its write-ahead log archive failing; its data is not reaching the vault |
| `barman_plugin_unverified` | unknown | whether the plugin is running could not be established |
| `archiving_unreported` | unknown | the plugin runs, but a Cluster has not reported on its archive, or could not be read |

After the table, each of those rows gets the platform's sentence naming the databases concerned and
what to do (`Why shop is unprotected: ...`, `backup_path_detail` in `-o json`). Act on that
sentence rather than re-deriving it. The other reasons you can meet: `vault_not_ready`,
`selection_excludes_databases` and `selection_carries_no_data` (unprotected); `policy_unreadable`,
`vault_unresolved` and `data_assets_unknown` (unknown).

The header's `Backup components:` line is the cluster's backup data plane: `ready`, `installing`,
`not running`, `not installed`, or `up, but whether its barman-cloud plugin is running could not be
confirmed`. That last one is an open question about the plugin, not a statement that nothing is
protected; the `Why:` line under it gives the platform's reason.

For an application, `ankra application protect
<app> --cluster <cluster> [--vault ...] [--backup-now]` and `ankra application backup <app>
--cluster <cluster> --note ... --wait` act on the stack behind that deployment; `protect` rewrites
the whole policy, so restate `--schedule`, `--retention` and `--include-pvc` when re-running it.

### Take one, read one, restore one

```bash
ankra cluster stacks restore-points create shop --note "before the 3.2 upgrade" --wait
ankra cluster stacks restore-points list shop --status complete
ankra cluster stacks restore-points get shop 0b2f          # an unambiguous id prefix is enough
ankra cluster stacks restore-points restore shop 0b2f1c3d --wait   # destructive: 8+ characters or the full id
ankra cluster stacks restore-points delete shop 0b2f1c3d
ankra backup restore-points list --cluster production      # across every cluster
```

`create` dispatches a capture and answers with the run that will seal it; `--wait` follows
that run and prints the sealed restore point. `restore` prints the four-step sequence the
platform will follow - scale down, remove the volumes it replaces, restore, scale back up -
and asks you to retype the stack's name before any of it starts. A restore point carrying a
CloudNativePG or Percona database is refused with the platform's own reason: the ordinary
restore path would report success over unchanged data, which is worse than refusing. A stack
whose data has changed since the restore point was taken is refused unless `--force`.

**Every read shows what the restore point does not carry**, next to what it does. Read that
list before you rely on a restore point, not after.

### Clone a stack with its data

```bash
ankra cluster stacks clone shop --to staging --with-data --wait
ankra cluster stacks clone shop --to staging --with-data --from latest
ankra cluster stacks clone shop --to staging --with-data \
  --vault production-backups --include-pvc shop/data --protect-source
```

Cloning with data is one sentence: **take a restore point on the source, restore it on the
target**. It is the same clone as without `--with-data`, with a data block on it, so the
target gets the same draft plus a run that moves the bytes. `--from fresh` (the default)
takes a restore point as part of the clone, so the copy is of the stack as it is now;
`--from latest` restores the newest complete restore point the stack already has and moves
nothing out of the source.

**The copy is a draft, and it is not deployed.** A with-data clone never deploys at clone
time - the restore has to land before the workloads come up, or the release would adopt
nothing - so `--deploy` *plans* the deploy step and the run parks on `blocked` with
`awaiting_deploy` once the restore is in. Deploy the cloned stack from the builder in the
meantime. A clone onto a cluster whose agent has never connected (the ordinary case for a
cluster you just created) parks on `blocked` too, and says the restore starts when the new
cluster connects. `--wait` follows the run to `succeeded`, `failed` or `blocked` and prints
the platform's reason verbatim; blocked is not a failure and exits 0.

Databases travel by default and volumes only where named with `--include-pvc namespace/name`;
`--exclude-databases` needs `--confirm-exclude-databases`. **Naming any selection flag replaces
the stack's stored backup selection for this clone** - the platform resolves the request's
selection instead of the stored one, not on top of it, and an absent field inside a carried
selection takes the platform default rather than the stored answer. So `--exclude-databases`
on its own carries no volumes either, and `--include-pvc` on its own carries the databases of
a stack whose stored policy excluded them. The command prints what the selection settled on
before it sends. Leave every selection flag off and the stored selection decides. The vault resolves `--vault`,
then the stack's policy vault, then the organisation's single ready vault; with `--from latest`
the restore point is read from the vault that holds it, so `--vault` is refused there rather
than silently ignored.

What the clone reports rather than fixes, in `data_warnings`: assets outside the selection,
a storage class the target does not have, an asset whose owning member could not be rewritten
and is therefore **not carried**, custom resource definitions a cloned subset needs from
stacks that were not cloned, and environment-pinned `nodeSelector` / `tolerations` / affinity
the target may not satisfy. Read those before treating the target as a copy.

Refusals come back as the platform's own sentence: a target that already has a stack of this
name (a data clone keeps the names, so it cannot suffix around a conflict), a clone into
another organisation (the vault, its credential and the audit trail belong to one), a `--name`
rename while the plan carries volume data (a database-only clone may still be renamed), an
agent on either end too old to capture or restore, a target with none of the source's storage
classes, `--from latest` on a stack with no complete restore point, and a playground without
room for the restore. Every one of them is raised before the configuration clone writes
anything.

**CloudNativePG and Percona are rewritten, not copied.** The cloned CloudNativePG `Cluster`
comes back with `bootstrap.recovery` and a new archive server name; a Percona cluster has
point-in-time recovery turned off and its system-account secret is added as a member holding
a placeholder, so the draft reads as needing input rather than deploying the placeholder as
the password. Both show up under `Needs input`.

Cloning a whole cluster with its data is a portal flow - that route has no CLI twin yet.

### Watch the runs

```bash
ankra runs list --kind backup --cluster production
ankra runs get <run-id>            # the plan, and every attempt of every step
ankra runs cancel <run-id>
ankra runs retry <run-id>          # opens a NEW run from the step that failed
```

`retry` answers with the new run, not the old one: the failed row will never move again.

## Related skills

- `ankra-migrate` - the restore path that moves data through a vault.
- `ankra-troubleshooting` - reading a failed backup or restore run on the cluster.
- `ankra-security` - credential scope and the review pass that should include vault keys.
- `ankra-cloud-clusters` - the provider credentials `provision` draws on.
- `ankra-terraform` - `ankra_backup_vault`, when vaults are managed as code.
