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

Sign in once, with the server's own `login` command, under a profile name of
your choice, yourself in a terminal:

```sh
proton-mail-mcp login --profile NAME
```

The server runs the backend in a private directory of its own (the *state
directory*), so no other Proton program on the machine and none of your
environment variables can change the backend's settings or its session. By
default the state directory is `$XDG_STATE_HOME/proton-mail-mcp`, else
`~/.local/state/proton-mail-mcp`, and `%LOCALAPPDATA%\proton-mail-mcp` on
Windows. `--state-dir DIR` (an absolute path) chooses another one. Pass the same
`--state-dir` to `login`, `logout` and the server: an MCP client may start the
server with a different environment than the terminal you signed in from (another
`HOME` or `XDG_STATE_HOME`), and then the server would look for the session in
another place. The server writes the state directory it uses to its standard error
at start, and its "sign in again" advice names it. `PROTON_*` variables are not
passed on to the backend.

The backend prompts for what the account needs: the login password, the
mailbox password if the account uses the two-password mode, and the one-time code
(TOTP) if two-factor authentication is on. You type them yourself; the server
never asks for them and never sees them. The session is kept by the backend, not
by this server. When it expires or is revoked, every tool returns an error
telling you to sign in again. To end a session, run
`proton-mail-mcp logout --profile NAME` (with the same `--state-dir`).

## Upgrading from 0.1.0

Version 0.1.0 started the backend in your own configuration directory, so its
session is not found by 0.2.0 and later. Sign in again:

```sh
proton-mail-mcp login --profile NAME
```

Alternatively, **move** (never copy) `sessions/NAME.json` from the old backend
configuration directory (`proton-cli` inside your user configuration directory:
`~/.config/proton-cli` on Linux, `%APPDATA%\proton-cli` on Windows,
`~/Library/Application Support/proton-cli` on macOS) into the new one, which is
`proton-cli/sessions/` inside the state directory's `backend-home` (on macOS
`backend-home/Library/Application Support/proton-cli/sessions/`). Create that
directory first if it does not exist (the server creates only `backend-home`
itself). A copy would leave two live sessions. Nothing is migrated automatically. Then end the old
session: if you signed in again, run the old backend's `account logout --profile
NAME` or remove the session in your Proton account settings; if you moved the
file, there is nothing left to end.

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
| `--state-dir DIR` | the private directory that holds the backend's configuration and session; an absolute path; default `$XDG_STATE_HOME/proton-mail-mcp`, else `~/.local/state/proton-mail-mcp` (`%LOCALAPPDATA%\proton-mail-mcp` on Windows); use the same value for `login`, `logout` and the server |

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
