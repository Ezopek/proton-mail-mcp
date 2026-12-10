<p align="center">
  <img src="docs/assets/ezopek-mark.svg" alt="" width="120">
</p>

# proton-mail-mcp

An [MCP](https://modelcontextprotocol.io) server that lets an assistant read a
Proton Mail account, change its messages, save drafts, send mail and manage the
account's mail filters.

[![tests](https://github.com/Ezopek/proton-mail-mcp/actions/workflows/gate.yml/badge.svg)](https://github.com/Ezopek/proton-mail-mcp/actions/workflows/gate.yml)
[![latest release](https://img.shields.io/github/v/release/Ezopek/proton-mail-mcp)](https://github.com/Ezopek/proton-mail-mcp/releases/latest)
[![licence](https://img.shields.io/github/license/Ezopek/proton-mail-mcp)](LICENSE)

This is a community project. It is not affiliated with or endorsed by Proton AG.
It is a thin layer over [`proton-cli`](https://github.com/roman-16/proton-cli), a
separate community command line by roman-16 under the MIT licence, which does the
talking to Proton: the server starts that executable for each tool call and
returns what it printed.

## What it does

- Reads, searches, moves, labels, marks and trashes messages, and saves their
  attachments to a directory you choose.
- Sends mail and replies, with attachments.
- Saves drafts, also as replies that sit in the thread of the message they
  answer, and changes a saved draft; a person can finish them in the Proton apps.
- Lists, reads, creates, rewrites, turns on and off, reorders and applies the
  account's mail filters, as rules or as a Sieve script you write.

The parameters of every tool are in [docs/tools.md](docs/tools.md).

## What it deliberately does not do

- **No tool deletes mail, a draft or a filter,** empties the trash or changes a
  setting other than the filters. It does not touch Calendar, Contacts or Drive.
  The backend commands the server can start are fixed in `internal/protoncmd`.
- **A send goes out at once.** There is no confirmation step and no limit on how
  many messages it sends; whether to ask first is for the client, or for you.
- **An enabled filter acts on all future incoming mail,** and a filter written as
  a Sieve script is passed to Proton as it is and may send or delete mail.
- **The tools that change messages take full ids only,** never a search or a
  rule. The one exception is a filter of the account, which acts on matching mail
  without being named (`apply_filters` runs filters over mail already there). A
  failure is always an error, never an empty answer.

The details and the reasons are in [docs/limits.md](docs/limits.md). Use a
dedicated test account when you try this out, not your everyday one.

## Install

Platforms: `linux/amd64` and `windows/amd64` are supported; `darwin/arm64` and
`darwin/amd64` (macOS) are **experimental**. arm64 Linux and Windows are not
available. An OS is **supported** when the gate runs `go test` on it, a live
acceptance run has passed on it before each minor release, and `docs/` has an
install guide for it; otherwise it is **experimental**. Linux x86-64: see
[docs/linux.md](docs/linux.md) for its status (live acceptance passed on
2026-12-06). Native Windows 10/11 on amd64: see [docs/windows.md](docs/windows.md)
for its status and the steps (live acceptance passed on 2026-12-06; the
`test (windows)` job runs the tests on a hosted Windows runner). macOS: the
archives are built and unit-tested (the `test (macos)` job), but the maintainers
have never run them on a Mac, and bug reports are welcome. They are not signed or
notarised, so Gatekeeper blocks the server and the bundled backend on first start;
[docs/macos.md](docs/macos.md) says how to allow them.

Download the archive for your OS from the [Releases page](https://github.com/Ezopek/proton-mail-mcp/releases) and verify it against `SHA256SUMS` and its build attestation. Then follow the steps in [docs/linux.md](docs/linux.md), [docs/macos.md](docs/macos.md) or [docs/windows.md](docs/windows.md). To build from source, see [docs/development.md](docs/development.md#building-from-source).

## Sign in

Sign in once, with the backend, under a profile name of your choice:

```sh
backend/proton account login --profile NAME
```

The backend prompts for what the account needs: the login password, the
mailbox password if the account uses the two-password mode, and the one-time code
(TOTP) if two-factor authentication is on. You type them yourself; the server
never asks for them and never sees them. The session is kept by the backend, not
by this server. When it expires or is revoked, every tool returns an error
telling you to sign in again.

## Connect a client

Give the server the profile and, if you want another place for attachments, the
download directory. For Claude Code:

```sh
claude mcp add proton-mail -- /path/to/proton-mail-mcp --profile NAME --download-dir "$HOME/Downloads/proton-mail-mcp"
```

Or, in a client that reads a JSON configuration:

```json
{
  "mcpServers": {
    "proton-mail": {
      "command": "/path/to/proton-mail-mcp",
      "args": ["--profile", "NAME", "--download-dir", "/home/you/Downloads/proton-mail-mcp"]
    }
  }
}
```

| flag | meaning |
|---|---|
| `--profile NAME` | the profile you signed in with; without it the backend uses its own profile `default` |
| `--download-dir DIR` | where attachments are saved; must be an absolute path (the server does not expand `~`); default `~/Downloads/proton-mail-mcp` from your home directory |

The download directory has its symlinks resolved when the server starts. If it
does not exist, it is created, mode `0700`, at the first download; an existing
directory is left as it is.

## An example

Once the server is connected, ask your assistant in plain words:

> Show me the unread messages from the last three days, and save a draft reply to
> the one from the accountant. Do not send it.

The assistant calls `list_messages`, `get_message` and `save_reply_draft`; the
draft waits in Drafts until you send it.

## Related projects

- [proton-calendar-mcp](https://github.com/Ezopek/proton-calendar-mcp): an MCP server for Proton Calendar.
- [proton-pass-mcp](https://github.com/Ezopek/proton-pass-mcp): an MCP server for Proton Pass.

## How this project is made

Most commits are written and reviewed by AI coding agents, under the
maintainer's direction and review rules. The maintainer decides what is built and
publishes each release, and each minor release is tested by hand against test
accounts.

## Contributing and development

[CONTRIBUTING.md](https://github.com/Ezopek/proton-mail-mcp/blob/main/CONTRIBUTING.md) says how to propose a change. How to build,
test, release and run the live acceptance is in
[docs/development.md](docs/development.md); the design decisions are in
[docs/decisions.md](docs/decisions.md). Security reports go through the
repository's security policy, not a public issue.

## Licence

[MIT](LICENSE). The bundled backend keeps its own licence, listed in
`THIRD_PARTY_NOTICES` in each release archive.

Proton is a trademark of Proton AG.
