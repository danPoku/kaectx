# Security and privacy

kae reads your coding agents' session logs, which contain whatever those agents
saw: code, command output and, sometimes, secrets. This page says what kae
does with that data, every network connection it makes, and how to report a
vulnerability.

## Reporting a vulnerability

Use GitHub's private vulnerability reporting: on this repository, open the
**Security** tab and choose **Report a vulnerability**. Please don't open a
public issue for a security problem.

Include the kae version (`kae version`), your platform, and steps to reproduce.
You should get a reply within a week. Fixes ship as a patch release, credited
to you unless you'd rather not be named.

## Network connections

kae is a local program. It has no account, no telemetry and no update check,
and it does not contact any server run by the maintainer.

| Connection | When | Where to |
| --- | --- | --- |
| Embedding requests | Only if you use semantic search (`kae embed`, `kae daemon`, `kae search`, `kae mcp`) | The Ollama URL you configure, `http://localhost:11434` by default. Chunk text is sent there to be turned into vectors. Point it at another machine only if you trust that machine with your transcripts. |
| The memory inspector | Only while `kae ui` is running | Listens on `127.0.0.1` only, so other machines can't reach it. Each run uses a random token in the URL. |

Nothing else. `kae mcp` talks to the agent that started it over stdio and opens
no port. kae runs `git` locally to read a repository's remote and commit
history; it never fetches or pushes.

Installing and upgrading are separate from running kae: the install scripts,
Homebrew, Scoop and winget download releases from this GitHub repository and
check them against the release's `SHA256SUMS`.

## What leaves your machine, and when

Only what you choose to share:

- **Notes you export.** `kae export-memory` writes the notes you pick to
  `.kae/memory/` in your repository. They leave your machine when you push,
  like any other file. Exported notes are redacted the same way as stored
  data.
- **Files you copy yourself**, such as a backup of `~/.kae/kae.db`.

## Redaction

Before storing a message, kae redacts well-known token formats, the values of
`NAME=value` lines that look like `.env` entries, and long high-entropy tokens.
The full list is in the README's [Privacy](README.md#privacy) section.
`kae audit-secrets` re-scans everything already stored with the current rules.

Redaction is pattern matching. It over-redacts on purpose and will still miss a
secret that looks like nothing it knows. Treat `~/.kae/kae.db` as sensitive:
don't sync it to a cloud drive, don't attach it to an issue, and don't share it.

Agent logs themselves (`~/.claude/projects`, `~/.codex/sessions` and so on) are
**not** redacted. kae redacts only its own copy. Syncing those logs to another
person shares every secret in them.
