# Contributing to kaectx

This file covers the branch model, pull requests and releases. Building, testing
and the code layout are in the [README](README.md#development); the decisions
that are already made are in [CLAUDE.md](CLAUDE.md).

## Branch model

- `master` is the default branch and the only long-lived one. It holds the
  newest reviewed code, released or not. **It changes only by merging a pull
  request.**
- Releases are tags (`v0.2.0`) on `master`. `go install ...@latest` resolves the
  newest tag, not the tip of `master`, so merged-but-unreleased work never
  reaches a user who installs normally.
- Everything else is a short-lived branch cut from `master` and deleted once
  its PR merges.

There is no `dev` or `staging` branch. Those exist in projects that deploy a
branch to a server; kaectx ships as a tag that each user builds, so a second
integration branch would add a promotion step that guards nothing.

### Branch names

`<prefix>/<issue>-<slug>`, for example `fix/12-codex-title-redaction`. Several
issues delivered together list them all: `feature/14-15-pi-adapter`. Work with no
issue behind it drops the number: `chore/branching-hygiene`.

| Prefix | For |
| --- | --- |
| `feature/` | New capability: a command, MCP tool, adapter, migration. |
| `fix/` | A bug in released or merged behaviour. |
| `hotfix/` | A fix that needs its own patch release straight away (see [Releasing](#releasing)). |
| `chore/` | Build, CI, tooling, refactors, dependency bumps. |
| `docs/` | README, CONTRIBUTING, comments only. |
| `release/vX.Y.Z` | The version bump and release-notes PR for one release. |

### The guard

`.githooks/pre-push` refuses, before anything leaves your machine:

- any push to `master`,
- a `v*` tag that doesn't point at a commit already on `origin/master`,
- moving or deleting a `v*` tag that has been pushed,
- a new branch whose name doesn't follow the table above.

Enable it once per clone (worktrees share it):

```
git config core.hooksPath .githooks
```

Never bypass it with `--no-verify`. If it refuses something you believe is
right, the rule is wrong; change it in a PR. GitHub branch rules on `master`
enforce the same thing server-side for clones without the hook.

## Day to day

```
git switch master
git pull --ff-only
git switch -c feature/<issue>-<slug>
# ...commit...
git push -u origin feature/<issue>-<slug>
gh pr create --base master
```

When `master` moves while your branch is open, merge it in
(`git merge origin/master`) rather than rebasing a branch someone may already
be reviewing.

After the PR merges, delete the branch on both sides and return to `master`:

```
git switch master
git pull --ff-only
git branch -d feature/<issue>-<slug>
git fetch --prune
```

### Commits

Subjects follow [Conventional Commits](https://www.conventionalcommits.org),
as the history already does: `feat:`, `fix:`, `docs:`, `build:`, `chore:`,
`test:`, `refactor:`. An optional issue scope reads well in the log:
`fix(#12): redact Codex session titles`. The subject says what changes for the
user; the body says why, and what the reader would otherwise have to rediscover.

## Pull requests

Target `master`. CI (`.github/workflows/test.yml`) runs the test, vet and build
gate on Linux, macOS and native Windows; all three must pass before merging.
A PR that touches `.github/workflows/release.yml`, `install.sh` or
`install.ps1` also runs the release build without publishing, so the release
path is tested before a tag depends on it.

Merge with an ordinary **merge commit**. Squashing throws away the
`feat:`/`fix:` commits that release notes are written from, and rebasing
rewrites commits a reviewer already read.

The PR template asks for the rest. Before requesting review, run the same gate
CI runs:

```
go vet -tags sqlite_fts5 ./...
go test -count=1 -tags sqlite_fts5 ./...
```

On native Windows, `.\scripts\install-windows.ps1 -RunTests` runs it with the
MSYS2 compiler.

Say in the PR body which issues it closes (`Closes #12`). GitHub closes them on
merge, which for this repo is the right moment: merged work is what the next
tag ships.

### Changes that need extra care

- **Schema.** Never edit a migration that has shipped in a tag. Add a new one,
  raise `store.LatestMigration` to its number (a test fails if you forget;
  that constant is how kae knows to back the database up before migrating),
  and say in the PR how an existing database is upgraded and whether a
  `kae repair` command is needed afterwards. Test both a fresh `kae init` and
  an upgrade from the previous release's database.
- **MCP tools.** Tool names, arguments and output fields are what connected
  agents depend on, and they are versioned: see
  [The MCP contract](#the-mcp-contract). CI fails if they change without the
  contract version changing with them.
- **Adapters.** Add a real, redacted fixture to the adapter's `testdata/` before
  changing its parsing.

## The MCP contract

Agent prompts and scripts are written against the names of kae's MCP tools,
their arguments and the fields of their results. That shape has its own
version, `ContractVersion` in `internal/mcpserver/contract.go`, written
`major.minor`. Agents are told it in the server's instructions, and
`kae doctor` prints it as `contract_version`.

The rules:

- **An addition is a minor bump.** A new tool, a new optional argument, a new
  result field. Anything written against the older shape still works.
- **A removal or a rename is a major bump, and waits for one.** So does
  making an argument required, changing a field's type, or changing what an
  existing field means. None of these happens in a minor release.
- **Deprecate first.** Before something is removed it spends at least one
  release still working and marked deprecated, in the tool's description and
  in the README's Tools table, with what to use instead. `retrieval_run_id`
  (use `run_id`) is in that state now.
- **Wording is free.** Descriptions of tools and fields can be improved at
  any time; they are not part of the shape.

`internal/mcpserver/testdata/contract.json` records the shape, and
`TestContract` compares the running server with it. To change the contract:

1. Make the change, and raise `ContractVersion`.
2. Record the new shape:

   ```
   go test -tags sqlite_fts5 ./internal/mcpserver -run TestContract -update
   ```

   `-update` refuses to record a changed shape under an unchanged version.
3. Say what changed in the PR, under Compatibility.

While the contract's major number is 0 it is not yet promised stable, which
is what "expect breaking changes in 0.x" means for agents. Even so, the rules
above are followed from now on, so that 1.0 is a declaration and not a
change of habit.

### What 1.0 requires

kae 1.0, and with it contract 1.0, is declared when all of these hold:

- [ ] The MCP contract has gone two consecutive minor releases with no
      removal or rename, and every field deprecated before then is removed.
- [ ] A database from each of the last two minor releases upgrades in place,
      with a backup taken first (#74), tested against a real file from each.
- [ ] Prebuilt binaries are published for Linux, macOS and Windows (#59),
      and each has been run against real agent logs on its own system,
      macOS included (#58).
- [ ] Both adapters report line types they do not recognise (#63), and each
      has fixtures from the agent's current release.
- [ ] A person can see, correct and remove what is stored (#66).
- [ ] The README's Limitations lists no item that loses or corrupts data.

After 1.0, a schema migration no longer forces a minor bump of the program
on its own; a contract major bump forces a major bump of the program.

## Releasing

Versions follow [Semantic Versioning](https://semver.org) as it applies to
0.x: while the major version is 0, a **minor** bump (`0.2.0` → `0.3.0`) marks a
schema migration, an MCP tool or output change, or a removed command or flag.
A **patch** bump (`0.2.0` → `0.2.1`) is fixes only.

1. Cut `release/vX.Y.Z` from `master`. In it, bump the version in
   `internal/mcpserver/server.go` and the release status in the README. Open a
   PR; its description is the draft release notes.
2. Merge the PR once CI passes.
3. Tag the merge commit and push the tag (the hook checks it is on `master`):

   ```
   git switch master
   git pull --ff-only
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git push origin vX.Y.Z
   ```

   Pushing the tag starts `.github/workflows/release.yml`. It builds the five
   archives (Linux and macOS on x86-64 and arm64, Windows on x86-64), runs
   each binary on its own platform, checks both install scripts against them,
   copies `install.sh`, `install.ps1`, `README.md`, `CONTRIBUTING.md`,
   `LICENSE` and `NOTICE` to the public repository `danPoku/kae`, and attaches
   the archives and `SHA256SUMS` to the release there, creating it with a
   placeholder note if it does not exist yet. This repository is private;
   `danPoku/kae` is where people download from, so the release lives there.
   It needs the secret `RELEASES_GITHUB_TOKEN` (see
   [Release setup](#release-setup)) and fails without it.

   The same run then updates the package managers. It writes a Homebrew
   formula, a Scoop manifest and winget manifests with
   `scripts/pkgmanifests`, pushes the first two to `danPoku/homebrew-tap`, and
   opens a pull request to `microsoft/winget-pkgs`. A pre-release tag
   (`v1.0.0-rc1`) skips this. See
   [Package manager setup](#package-manager-setup) for what it needs.

4. Replace the placeholder note with notes written for someone upgrading from
   the previous version: upgrade steps first, then what changed. Check the
   release has five archives and `SHA256SUMS`.

   ```
   gh release edit vX.Y.Z --repo danPoku/kae --notes-file notes.md
   ```

5. After the tag, set the MCP server version back to `X.Y.Z+dev` in a
   follow-up PR, so builds from `master` don't claim to be the release.

### Release setup

Done once. The release itself needs:

- **The public repository.** `danPoku/kae`, public, with a `master` branch.
  Add a repository secret `RELEASES_GITHUB_TOKEN` here: a fine-grained token
  with read and write access to `danPoku/kae`'s contents only. A token
  expires; when it does, the next release fails at its publish step, and a
  new token plus a re-run of the failed jobs finishes it.

What the public sees comes from two places. README.md, LICENSE, NOTICE, the
install scripts and the diagrams are copied as they are. CONTRIBUTING.md,
SECURITY.md and the issue templates come from `docs/public/`, because this
file and `.github/ISSUE_TEMPLATE/` describe private work. A file the README
links to must be in the copy list in `release.yml`, or the link breaks on the
public page.

### Issues filed on danPoku/kae

Users file bugs and requests on the public repository, and security reports
through its private vulnerability reporting. Triage them there. For accepted
work, open an issue here in the usual shape that links the public one, and do
the work against this repository's issue. Comment on the public issue when the
work is planned, and close it when a release ships the change.

### Package manager setup

Done once. Until it is, the release workflow warns and skips these steps; the
release itself is not affected.

- **Homebrew and Scoop.** Create the public repository `danPoku/homebrew-tap`
  (Homebrew requires the `homebrew-` prefix; Scoop accepts any repository with
  a `bucket/` folder, so one serves both). Add a repository secret
  `TAP_GITHUB_TOKEN` here: a fine-grained token with read and write access to
  that repository's contents only.
- **winget.** Fork `microsoft/winget-pkgs` to the account that will open the
  pull requests, and add a secret `WINGET_GITHUB_TOKEN`: a classic token with
  the `public_repo` scope. The first submission of `danPoku.kae` is reviewed
  as a new package and may need a reply on the pull request.

The generated manifests are attached to every release run as the
`package-manifests` artifact, including runs on pull requests, so they can be
read before any token exists.

A tag is permanent: the Go module proxy caches each version the first time
anyone asks for it. If a release is broken, fix it on `master` and tag the next
patch; never move or delete the tag.

A **hotfix** is a `hotfix/<issue>-<slug>` PR into `master`, merged as soon as
CI passes and followed straight away by a patch release (steps 1–5). If `master` already holds work not ready to
ship, revert it on `master` through a PR first; there is no way to release one
commit past the others.
