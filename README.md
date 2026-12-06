# proton-mail-mcp

A stdio [MCP](https://modelcontextprotocol.io) server that lets an MCP client
read a Proton Mail account, change its messages, save drafts in it, send mail from it and manage its mail filters. It is a thin layer over the official
[`proton-cli`](https://github.com/roman-16/proton-cli) command line, which does
the talking to Proton: the server starts that executable for each tool call and
returns what it printed.

It reads, moves, labels, marks and trashes messages, sends and replies with
attachments, saves drafts, also as replies that sit in the thread of the
message they answer, so that they can be finished in the Proton apps, and changes a draft
that is saved. It also
lists, reads, creates, rewrites, turns on and off, reorders and applies the account's
**filters**, which are rules of conditions and actions, or a Sieve script you write. **A send, and the send of a
draft, go out at once, and an enabled filter acts on all future incoming mail**; read
"What it will not do" below.

## Tools

Reading:

| tool | what it does |
|---|---|
| `list_messages` | list or search messages: `folder`, `from`, `keyword`, `unread`, `after`, `before` (dates as `YYYY-MM-DD`), `limit`, `page` |
| `get_message` | read one message by `id`; the body is text, or the original HTML with `render: "html"` |
| `list_folders_labels` | the account's folders and labels |
| `list_addresses` | the account's sender addresses |
| `download_attachments` | save the attachments of one message (`id`) into the download directory: every one that is not inline, or those named in `names`; returns the absolute paths |

Changing, drafting and sending. A message or a draft is always named by its **full id**, exactly as
`list_messages` or `get_message` returned it; a subject, a sender or a shortened
id is refused before anything runs.

| tool | what it does |
|---|---|
| `move_messages` | move the messages `ids` into the folder `into` (`inbox`, `archive`, `spam`, `trash`, or the name or id of a folder of the account's own, which wins over a system name; any other name, such as `Updates`, `Social` or `Starred`, is refused) |
| `add_label` | attach the label `label` (name or id of a label of the account's own; a built-in or unknown one is refused) to the messages `ids` |
| `remove_label` | detach the label `label` (the same rule) from the messages `ids` |
| `mark_messages` | mark the messages `ids` as `state` `read` or `unread` |
| `trash_messages` | move the messages `ids` to the trash |
| `send_message` | send a new message: `to`, `cc`, `bcc` (at least one address in all), `subject`, `body`, optional `from` and `attachments` (paths of local files); it makes a draft, reads it back and sends it |
| `reply_to_message` | reply to the message `id` in its thread: `body`, optional `from`, `attachments` and `all` (reply to everyone who was on it); it makes the reply draft, reads it back and sends it. The reply goes to the message's `Reply-To` address when it has one, otherwise to its sender, and a reply to a message from Sent goes to its original recipients |
| `save_draft` | save a new message as a draft, without sending it: the properties of `send_message`, and optional `no_signature` (see below); returns the id of the draft |
| `save_reply_draft` | save a reply to the message `id` as a draft in the thread of that message, without sending it: `body`, optional `from`, `attachments`, `all` and `no_signature` (see below); returns the id of the draft and who it goes to. Use it to show the recipients before a reply with an attachment |
| `update_draft` | change the saved draft `id`: each of `from`, `to`, `cc`, `bcc`, `subject`, `body`, `attachments` (files to add) and `remove_attachments` (by file name or id) is optional, and a field not given is not changed; a call that gives none is refused. Returns the id (it does not change) and the `from`, `to`, `cc`, `bcc` and `subject` of the draft after the change, read back from Proton. See below for what a change replaces |
| `send_draft` | send the draft `id`, as it is stored in Drafts; returns the id of the sent message |

**What `update_draft` does.** It is one `drafts update` and it sends nothing: send the draft with `send_draft`.
Recipient lists given are **replaced**, not added to, and a list cannot be emptied (an empty list is refused, and so is an empty `body`, `subject` or `from`: leave a field out to keep it). A `body` given
**replaces the whole text**, the quoted original of a reply and any signature included; to keep them, read the
draft with `get_message` and send its body back whole. A body given is stored as **plain text**: for an HTML draft
that loses the formatting and any non-text content of the signature. An update adds no signature. **A subject given takes a
reply draft out of the thread of the message it answers** (on the test account a change of the body alone
kept it in the thread and a change of the subject alone did not), so leave the subject alone on a
reply draft. It has no `no_signature` option: the backend ignores it on an update. The tool is annotated
destructive, because it overwrites the draft's text and the old text is not kept.

**A draft without the signature.** Without `no_signature`, Proton adds the signature of the sending address to a
saved draft, and its footer if the account has one. `save_draft` and `save_reply_draft` take `no_signature: true` to leave both out.
`send_message`, `reply_to_message` and `send_draft` do not take it and are unchanged.

Each of the five tools that change messages reports which ids the backend
changed. If it changed fewer than were asked, or did not say which, the result has
`"complete": false`, lists `not_changed_ids` and says so in `warning`; if it
confirmed none, the tool returns an error. `send_message`, `reply_to_message`
and `send_draft` return the id of the new message, and the two save tools the id of
the draft, which is what `send_draft` and `update_draft` take. `send_message`, `reply_to_message` and
`save_reply_draft` also return the `from`, `to`, `cc` and `bcc` of the draft, as
addresses, read back from Proton after the draft was made and before it was sent:
the `Reply-To` of a message is not shown by `get_message`, and this is where the
recipient of a reply can be seen. A reply with no `from` leaves from the address the
message arrived on (its `address_id`), never from a plus alias taken from a header;
to reply from a plus alias, give `from`. For `send_message` and `save_draft`, `from` is any sender address of the account as `list_addresses` shows it, including a connected external address such as Gmail, or a `name+tag@domain` form of one of them; with no `from` the primary address is used. A `from` the account cannot send from is refused with an error that names the sender address. A saved draft can be opened and edited in the
Proton apps. If a send fails after the request may have gone out, the error says
the message may have been sent and names the draft: check Sent and Drafts; a draft
that is still in Drafts was not sent, and the retry is `send_draft` with its id. A
send that fails for a plain reason (no session, a refusal) leaves the draft in
Drafts, and the error says so.

No tool takes a command or a provider, and none chooses where a file is written.
The one path a tool takes is a file to attach.

Filters. A filter is a **structured rule**, and the backend writes the script
itself from the conditions and the actions; or, with the two `sieve` tools, it is a
**Sieve script you write**. A filter is named by its full `id`, as `list_filters`
returns it.

| tool | what it does |
|---|---|
| `list_filters` | the account's filters in the order they run: `id`, `name` and `status` (1 enabled, 0 disabled) |
| `get_filter` | read the filter `id`: what it matches and does (`rule`: the conditions and, under `labels`, one list of everything the filter files mail into: the folder first when the rule has one, then the labels; the list does not say which entry is the folder, and a rule with no folder has only labels) and whether it is enabled. The result also holds the script as the backend reads it back |
| `create_filter` | make a filter from `name` and a rule; it is enabled when it is made. Returns the id |
| `update_filter` | **replace the whole rule** of the filter `id`; it is not a patch (see below). Optional `name`, empty keeps the name. The filter keeps its place in the order and whether it is enabled |
| `create_sieve_filter` | make a filter from `name` and a Sieve script, `sieve`, sent as it is; it is enabled when it is made. Returns the id (see below) |
| `update_filter_sieve` | replace the script of the filter `id` with `sieve`. Optional `name`, empty keeps the name. The filter keeps its place in the order and whether it is enabled (see below) |
| `enable_filters` | turn the filters `ids` on |
| `disable_filters` | turn the filters `ids` off; they are kept |
| `reorder_filters` | put the filters `ids` first, in that order; the others keep their order after them |
| `apply_filters` | run the filters `ids` over the mail that is already in the mailbox; the backend does it in the background |

A rule is `conditions` (each `field`: `subject`, `sender`, `recipient` or
`attachments`; `not`; `comparator`: `contains`, `is`, `starts`, `ends` or `matches`;
`value`), `match` (`all`, the default, or `any`) and the actions `into` (a folder),
`labels`, `mark_read` and `star`. At least one condition and one action are needed.
An `attachments` condition asks whether the message has an attachment: `contains`
with no value. `into` is `inbox`, `archive`, `spam`, `trash` or the name or id of a
folder of the account's own, and each label is the name or id of a label of the
account's own, resolved as `move_messages` and `add_label` do; any other name is
refused before a filter command runs. The backend takes the folder and the label by
name, so the server passes the name of the folder or label it found (`Inbox`,
`Archive`, `Spam` and `Trash` for the system folders).
`update_filter` gives the whole rule again: an action that is not given is cleared,
and `match` goes back to `all`. **A filter that moves mail to the trash or to spam can
hide mail or lose it.** `create_filter`, `update_filter`, `enable_filters`,
`disable_filters`, `reorder_filters` and `apply_filters` are annotated destructive;
the two reads are read-only. `enable_filters`, `disable_filters` and `reorder_filters`
report which ids changed in the same shape as the tools that change messages.
`apply_filters` reports the count.

## Install

Platforms: `linux/amd64` and `windows/amd64`, nothing else; the pinned backend is
locked for these two only. macOS and arm64 are not supported. An OS is
**supported** when the gate runs `go test` on it, a live acceptance run has passed
on it before each minor release, and `docs/` has an install guide for it; otherwise
it is **experimental**. Linux x86-64: see [docs/linux.md](docs/linux.md) for its
status (live acceptance passed on 2026-12-06). Native Windows 10/11 on amd64: see
[docs/windows.md](docs/windows.md) for its status and the steps (live acceptance
passed on 2026-12-06; the `test (windows)` gate job on a hosted runner still arrives
with the hosted-runners change).

You need Go (the version in `go.mod`).

```sh
git clone https://github.com/Ezopek/proton-mail-mcp.git && cd proton-mail-mcp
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

- **No tool deletes mail, a draft or a filter, empties anything or changes a
  setting other than the filters. A Sieve filter you approve may delete mail for
  good (below).** The
  backend commands the server can start are fixed in `internal/protoncmd`: the
  reads above, move, label, unlabel, mark read and unread, trash, for drafts the
  save of a draft, the save of a reply draft, the change of a saved draft, the read of a draft and the send of a
  draft (a send and a reply are made as a draft and then sent), and for filters
  list, get, create, update, enable, disable, reorder and apply, and for a filter
  written as a script create and update. **No tool deletes a filter:** a filter you
  no longer want is turned off with `disable_filters`; removing one is done in the
  mail app. There is no way to name another command, so there is no tool that deletes
  mail (a draft included), no emptying of the trash or of spam, no listing of drafts,
  and no change of a setting, a folder, a label or the account, and nothing touches
  Calendar, Contacts or Drive. **A draft the server saves stays in Drafts until it
  is sent or deleted in the mail app.** Trash moves messages to the account's
  trash, where Proton keeps them for a time.
- **A send goes out at once.** When `send_message`, `reply_to_message` or
  `send_draft` is called, the message is sent: the server has no confirmation step and no limit on how
  many messages it sends. Whether to ask first is for the
  client, or for you. Mailbox changes are made the same way, without asking.
- **A reply draft is saved inside the thread of the message it answers.** The
  backend gives the draft the message as its parent, which is what keeps it in the
  conversation, and `send_draft` sends that very draft, so the reply keeps the
  thread. The thread was confirmed by the conversation id the backend reports, not
  by looking at it in the Proton app.
- **Trash, move, label and mark name messages by id only.** There is no search
  filter, no "all messages" and no rule that chooses messages: the five tools take a list
  of full ids and the one value they apply. A message changes only because its id
  was named. The one way a message changes without being named is a filter of the
  account (below).
- **A filter acts without being asked, on mail that has not arrived yet.** An
  enabled filter runs on every incoming message that matches it, and `apply_filters`
  runs filters over the mail that is already there; the server asks no confirmation
  for either (the filters it makes from a rule begin with a check that stops them on mail Proton
  has already classed as spam, so such a filter cannot rescue mail from spam; a filter written by hand in a mail app may have no such check, and `enable_filters` turns it on like any other), and a filter that moves mail to the trash or to spam can hide mail or
  lose it. There is no tool that deletes a filter. A new filter is enabled. Proton's plan may
  allow only a few enabled filters, and then the creation fails.
- **A filter written as a Sieve script goes to Proton as it is, and may send or
  delete mail.** `create_sieve_filter` and `update_filter_sieve` take the script
  and pass it on unchanged, on standard input: the server does not read, rewrite or
  refuse it (only an empty script is refused), adds no check that stops it on spam
  and sets no size limit. Proton alone judges it, and says only the generic error
  2001 for a bad script, not what is wrong. What its actions do, as recorded on a test
  account: `vacation` sends a reply from the account's address (the reply lands in Sent,
  and it needs a paid plan); `reject` sends a bounce and deletes the original
  permanently; `discard` on arriving mail deletes it permanently and without a trace
  (run through `apply_filters` over mail that is already there it moves it to Trash);
  `expire` deletes mail permanently at the set time, bypassing Trash (through
  `apply_filters` it sets an expiry on existing mail); `redirect` may send a copy to
  another address (its delivery was not verified); `stop` stops all later filters. A
  script without the spam guard also acts on spam, and `update_filter_sieve` replaces a
  rule filter's rule together with its guard unless the script repeats it. The server
  has no tool that deletes mail, but a filter you approved may, and it asks no
  confirmation; the same goes for a filter written in a mail app, which `enable_filters`
  and `apply_filters` turn on and run like any other.
- **Attachments can be any file the server's user can read.** The path is
  passed to the backend as given, with no restriction on the directory, so a
  client that can call `send_message` or `save_draft` can put any such file on a
  message to any address. A file that is missing or unreadable is an error and
  nothing is saved or sent.
- **Reading a message does not act on it.** Every `messages get` runs with
  `--dry-run`, because the backend would otherwise answer a calendar invitation
  found in the message by changing your calendar.
- **Downloaded attachments go to one directory and an existing file is not
  replaced.** The model cannot choose where to write. The backend gives a clashing
  name a number ("name (2).pdf"). That check is not atomic, so two download calls
  running at the same time into one directory can overwrite each other's file;
  make such calls one after the other, the server does not guard against it. The
  server refuses any file the backend reports that is not inside the download
  directory, a symlink out of it included, and returns an error that names it.
- **A failure is an error, never an empty answer.** A failed or unreadable run of
  the backend (not signed in, not found, network, anything else) comes back as a
  tool error. A change that reached only some of the messages is the one answer
  that is not an error, and it says which were left.

## Development

```sh
go build ./... && go vet ./... && test -z "$(gofmt -l .)" && go test ./...
```

The tests use recorded, sanitised responses from a dedicated test account and
synthetic responses for error cases, through a fake `proton` built from
`internal/fakebackend`; they never start the real backend or reach the network.
[docs/decisions.md](docs/decisions.md) records the design decisions,
[docs/recording.md](docs/recording.md) how fixtures are recorded.

### Releasing

A release is a strict `vX.Y.Z` tag on a commit of `main`; the first is `v0.1.0`. Run the live acceptance first (below). Then tag and push:

```sh
git tag v0.1.0 <commit on main> && git push origin v0.1.0
```

The `release` workflow (GitHub-hosted runner only) builds `proton-mail-mcp_<version>_linux_amd64.tar.gz` and `..._windows_amd64.zip` with `scripts/release.sh`. Each holds the server, the pinned backend from `backend.lock.json` under `backend/`, `LICENSE`, `README.md` and a generated `THIRD_PARTY_NOTICES`. It smoke-tests the Linux archive (`scripts/smoke-archive.sh`), attests the build provenance of both archives, and creates a **draft** release with the archives and `SHA256SUMS`. It never publishes. Check the draft (the files, the generated notes) and publish it on the Releases page; verify an archive with `gh attestation verify <archive> --repo Ezopek/proton-mail-mcp`. A failed run leaves no release; delete the tag, fix and tag again. `scripts/release.sh <version> <empty dir>` builds the same archives locally.

### Live acceptance

Before each minor release, run [docs/live-acceptance.md](docs/live-acceptance.md) on each
supported OS (on Windows, the last section of [docs/windows.md](docs/windows.md)), against
two dedicated test accounts. It is not part of CI. On Linux:
`PMM_ACCEPT_PROFILE_A=NAME_A PMM_ACCEPT_PROFILE_B=NAME_B go test -tags live -count=1 -timeout 20m -v ./test/live`.

### What CI checks

Every pull request, and every push to `main`, runs a job named `gate` on Linux and
(once the hosted-runners change has merged and the check is required, see
[docs/publication.md](docs/publication.md)) a job named `test (windows)` that runs
`go test ./...` on Windows. `gate` is:

- `go build ./...`, `go vet ./...` (both also with `GOOS=windows GOARCH=amd64`), `gofmt -l .` (must print nothing) and
  `go test ./...`;
- **gosec** (pinned release, checked by SHA-256) over `./...`. A finding fails the gate; a
  reviewed false positive is suppressed in the code with
  `#nosec <rule> -- <reason>`, never by a rule exclusion in configuration;
- **gitleaks** (pinned release, checked by SHA-256) over the whole checked-out
  tree, `testdata/` included. A made-up test value that looks like a secret is
  allowed on its own line with `gitleaks:allow` and a reason;
- **govulncheck** (pinned module version) over `./...`. It fails on a known
  vulnerability that the code reaches, in this module's dependencies or in the
  standard library of the Go version in `go.mod`.

Dependabot proposes updates of Go modules and GitHub Actions every week. A
separate weekly workflow checks the pinned backend for known vulnerabilities and
a newer release and reports through one issue ([docs/backend.md](docs/backend.md)).
The mutation run is by hand and is not a check ([docs/decisions.md](docs/decisions.md)).

CodeQL code scanning is not on: it is not available while the repository is
private. Enable it when the repository goes public.
