# ankra-cli

Go CLI (cobra) for the Ankra Kubernetes platform. Module `ankra`, installed
binary `ankra`. Default branch is `master`; changes land via PRs using the
template in `.github/pull_request_template.md`.

## Build, test, lint

```bash
make hooks        # once per clone: git config core.hooksPath .githooks
make build        # go build ./...
make test         # go test -race -count=1 ./...
make lint         # golangci-lint run
./build.sh        # dist/ankra with release-identical ldflags (--install → /usr/local/bin)
```

The pre-commit gate is opt-in per clone: git ignores `.githooks/` until
`core.hooksPath` points at it, and nothing sets that automatically, so a clone
that never ran `make hooks` commits with no gate and says nothing. Check with
`git config core.hooksPath` — empty output means the gate is not installed.
Keep the value relative (`.githooks`, which is what `make hooks` writes): git
resolves a relative `core.hooksPath` against each worktree, so every worktree
runs its own branch's hook. An absolute path pins every worktree of the clone
to one checkout's copy of the hook, whatever branch that checkout is on.

Once installed, the hook runs `go test` for the packages the commit changes
(every package on a `go.mod`/`go.sum` change) and lints those same packages,
and a red test blocks the commit. Do not bypass it with `--no-verify`
unless explicitly asked. The hook delegates `ankra/cmd` to CI's `lint` and `test` jobs. For command or mock
changes, also run targeted checks in an adequately sized Ankra Workspace. The
single adapter removes the former promoted-wrapper memory growth: a cold full
command race/coverage run passed in a 4Gi main container (ankra-fx8c23).
`ANKRA_PRECOMMIT_FULL=1` runs the whole suite and linter locally.

The version string is injected at build time via `-X main.version` →
`cmd.SetVersion`. The `version = "0.3.0"` constant in `cmd/root.go` is only
the un-injected fallback; never bump it for a release.

## Command test clients

Define only the handlers a narrow mock overrides, and install it through
`setMockClient` or `adaptMockClient`. Anonymous embedding multiplies the compiler's
promoted-method wrappers by every API method and caused cold lint to exceed 20Gi.
The single generated adapter preserves stateless defaults and explicit pointer/value
handlers; generated one-method contracts validate each override's signature.
After changing mocks or base stubs, run `go run ./tools/genmockadapter`.
CI requires `go run ./tools/genmockadapter -check`; never work around it by
restoring anonymous embedding or excluding command tests/staticcheck.

## Layout

- `main.go` → `cmd/` — flat package, one file per command using
  `<family>_<sub>.go` naming (e.g. `cluster_kubeconfig.go`), tests alongside.
  `cmd/plugins.go` dispatches unknown commands to `ankra-<command>`
  executables (kubectl style) before cobra reports them; built-ins always
  win, so a new command silently shadows any plugin of the same name.
- `internal/client` — typed HTTP client for the platform API, one file per
  resource family.
- `internal/kubeconfig` — kubeconfig read/merge/write.
- `internal/migrate` — `ankra migrate`: the module contract (`Module`,
  `Description`, `Detection`, `Result`, the optional `DataExporter`,
  `ExportPlanner` and `SourceQuiescer`), the registry that discovers
  `ankra-module-<name>` executables, and the JSON-over-stdio protocol they
  speak. `internal/migrate/docker` is the built-in module and the reference
  implementation; `examples/modules/` holds a complete external one.
  Nothing under `internal/migrate` may call the platform API: `convert`,
  `detect`, `modules` and `export` are annotated
  `annotationRequiresAuth: "false"` and work offline. The online lanes are
  `cmd/migrate_restore.go` (`restore`, `restore-status`, `data`),
  `cmd/migrate_imports.go` (`imports list|delete`) and
  `cmd/migrate_up.go` (`up`, the one-command migration that chains convert,
  `cluster apply`, the pod wait, export and restore), annotated `"true"`,
  which drive the backup-vault import routes through `internal/client`.
- `internal/skills` — embedded agent skills, vendored from the sibling
  `ankra-skills` repo (`make generate` / `make verify-skills`; in the split
  repo the embedded copy is canonical). `clients.go` is the table of every
  assistant `ankra skills install` targets: supporting one more is a registry
  entry (paths per scope, rule/command/hook format), not a new branch. `clients.go` is the table of every
  assistant `ankra skills install` targets: supporting one more is a registry
  entry (paths per scope, rule/command/hook format), not a new branch.
- `tools/gendocs` — generates the Mintlify CLI reference; run on release tags
  by `.github/workflows/docs-sync.yml`, which PRs `ankraio/ankra-docs`.
- `systemtest/` — end-to-end lifecycle shell test (CI: `systemtest.yml`).

## Invariants that will not announce themselves

- **`cmd/services.go` defines the `APIClient` interface.** Adding a method to
  `internal/client` means also adding it to that interface *and* to the
  `baseMock` stub set in `cmd/e2e_test.go`, then regenerating the single test adapter
  (`go run ./tools/genmockadapter`). Narrow mocks implement only their handlers.
  The build breaks until all three agree — that is by design.
- **Exit codes are a scripting contract** (`cmd/exitcodes.go`): 0 success,
  1 API/runtime, 2 usage, 3 not-found, 4 confirmation declined, 5
  `--wait`/`--timeout` expiry, 6 auth, 7 RBAC permission denied (role lacks
  the permission; re-login won't help), 8 a preflight blocked (nothing
  changed), 9 waiting (not a failure: the work is unfinished and waits on a
  pause or a person's step, e.g. `ankra chat`, `application ship`). Map a
  waiting state to 9, never to 0 or 1. Commands use `RunE` and return errors (wrapped with
  `withExitCode` where the class is known) — never `os.Exit`,
  never printing errors to stdout. Declined prompts return the shared
  `errCancelled`.
- **Destructive commands confirm first** (delete, uninstall, deprovision);
  declining exits 4. Follow the existing prompt helpers rather than rolling
  new ones.
- **Structured output stays clean**: commands with `-o json|yaml`
  (`registerStructuredOutputFlags`) must keep stdout parseable — human hints
  and errors go to stderr.
- **Deprecations are managed**, not ad hoc: register forwarders with
  `deprecateAndForward` (`cmd/deprecation.go`) and record them in
  `DEPRECATIONS.md`. Policy: deprecate and remove only in minor/major
  releases, with at least one minor of runtime warning in between.

## Changelog and releases

Every user-visible change gets an entry in the `## Unreleased` section of
`CHANGELOG.md`, written in the file's established prose style (bold lead-in,
explains the user-facing consequence, not the implementation).

Cutting a release: a `release: vX.Y.Z ...` pull request promotes
`## Unreleased` to `## vX.Y.Z - YYYY-MM-DD`, and merging it is the release.
Nobody pushes a tag: the pipeline's `release-tag` stage
(`scripts/release-tag.sh`) runs on every push to `master` once the other
stages pass, and when the newest version heading has no tag yet it creates
the annotated tag on that commit. It refuses a heading that is not newer than
every existing `v*` tag and never moves a tag. The tag starts
`.github/workflows/release.yml`, which builds all six OS/arch binaries and
creates the GitHub release, extracting notes from the CHANGELOG section whose
heading matches the tag. It also starts `.github/workflows/docs-sync.yml`,
whose ankra-docs pull request carries the regenerated reference and
`latestStableCli` in `snippets/cli-version.jsx`: every ankra-docs pull request
and push to master fails `check_cli_version` from the moment the release is
published until that pull request merges. A prerelease (a tag containing a hyphen, e.g.
`v0.5.0-rc1`, marked prerelease automatically) is still tagged by hand.

## Commit style

Conventional-commit subjects scoped by area — `fix(kubeconfig): ...`,
`feat(cluster): ...`, `chore: ...` — with bodies that explain the user-visible
why, matching `git log`.
