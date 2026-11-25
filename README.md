# proton-mail-mcp

A stdio [MCP](https://modelcontextprotocol.io) server that lets an MCP client
read a Proton Mail account. It is a thin layer over the official
[`proton-cli`](https://github.com/roman-16/proton-cli) command line, which does
the talking to Proton: the server starts that executable for each tool call and
returns what it printed.

Stage 1, the current one, is **read only**. Writing mail (moving, labelling,
sending, replying) and drafts are not there yet.

## Tools

| tool | what it does |
|---|---|
| `list_messages` | list or search messages: `folder`, `from`, `keyword`, `unread`, `after`, `before` (dates as `YYYY-MM-DD`), `limit`, `page` |
| `get_message` | read one message by `id`; the body is text, or the original HTML with `render: "html"` |
| `list_folders_labels` | the account's folders and labels |
| `list_addresses` | the account's sender addresses |
| `download_attachments` | save the attachments of one message (`id`) into the download directory: every one that is not inline, or those named in `names`; returns the absolute paths |

No tool takes a path, a command or a provider.

## Install

You need Go (the version in `go.mod`) and a Linux x86-64 machine; the pinned
backend is published for that platform only.

```sh
git clone <this repository> && cd proton-mail-mcp
go build -o proton-mail-mcp ./cmd/proton-mail-mcp
go run ./tools/backendfetch --target .
```

The second command downloads the one `proton-cli` release this version of the
server is pinned to (`backend.lock.json`: v5.6.0), checks it against the hashes
in the lock and installs it as `backend/proton`, next to the server. The server
looks for the backend there and refuses to start if the file's SHA-256 is not the
pinned one. [docs/backend.md](docs/backend.md) says how the pin was verified and
how to move it.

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

Use a dedicated test account when you try this out, not your everyday one.

## Configure the MCP client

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

## What it will not do

- **It only reads.** The backend commands the server can start are fixed in
  `internal/protoncmd`: list and search messages, read a message, list folders,
  labels and addresses, and download an attachment. There is no way to name
  another command, so no tool can move, label, mark, send, reply or draft, and none
  can delete or empty anything, change a setting, or touch Calendar, Contacts or
  Drive.
- **Reading a message does not act on it.** Every `messages get` runs with
  `--dry-run`, because the backend would otherwise answer a calendar invitation
  found in the message by changing your calendar.
- **Attachments go to one directory and an existing file is not replaced.** The model
  cannot choose where to write. The backend gives a clashing name a number
  ("name (2).pdf"). That check is not atomic, so two download calls running at the
  same time into one directory can overwrite each other's file; make such calls
  one after the other, the server does not guard against it. The server refuses any file the backend reports that is not
  inside the download directory, a symlink out of it included, and returns an
  error that names it.
- **A failure is an error, never an empty answer.** A failed or unreadable run of
  the backend (not signed in, not found, network, anything else) comes back as a
  tool error.

## Development

```sh
go build ./... && go vet ./... && test -z "$(gofmt -l .)" && go test ./...
```

The tests use recorded, sanitised responses from a dedicated test account and
synthetic responses for error cases, through a fake `proton` built from
`internal/fakebackend`; they never start the real backend or reach the network.
[docs/decisions.md](docs/decisions.md) records the design decisions,
[docs/recording.md](docs/recording.md) how fixtures are recorded.
