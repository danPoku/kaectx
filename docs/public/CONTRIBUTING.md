# Contributing to kae

This repository holds kae's releases, install scripts and documentation. The
source code is developed in a private repository, so pull requests here can't
be merged. Issues are very welcome.

## Reporting a bug

[Open a bug report](https://github.com/danPoku/kae/issues/new?template=bug.yml).
The form asks for what helps most:

- `kae version`
- your platform (Linux, WSL2, Windows or macOS)
- the versions of the agents involved, for example `claude --version` and
  `codex --version`. Their log formats are undocumented and change between
  versions, so this is often the cause.
- what you ran, what happened and what you expected
- `kae doctor` output, if it relates

**Redact before you paste.** Session logs, `kae doctor` output and search
results can contain file paths, code and, in raw logs, secrets. kae redacts
what it stores, but not the agent logs themselves.

## Asking for a feature

[Open a feature request](https://github.com/danPoku/kae/issues/new?template=feature.yml).
Describe the problem first: what you were trying to do, and where kae fell
short. A real case beats a proposed solution.

Requests for another agent's adapter are welcome. kae's adapters are written
from real log files, so say which agent and version, and whether you could
share a redacted sample session.

## Reporting a security issue

Don't open a public issue. See [SECURITY.md](SECURITY.md).

## What happens next

Issues here are triaged by the maintainer. Accepted work is tracked privately
and the issue here is updated, then closed when a release ships the change.
The release notes on the
[releases page](https://github.com/danPoku/kae/releases) list what each version
changed.
