# Decisions

Decisions made for stage 1 (the read-only mail tools), stage 2 (mailbox
changes, send and reply) and stage 3 (drafts, also as replies in the thread), with the reasons and what was given up. Findings F1 to F14 come
from reading the source of the pinned backend; they are facts the tools must
respect.

## Language and tools

- **Go 1.27.5** (`go.mod`; raised from 1.27.4 for GO-2026-7052, GO-2026-7051,
  GO-2026-7049 and GO-2026-7038, standard library vulnerabilities fixed in
  1.27.5; earlier raised from 1.27.3 for GO-2026-6859), the same language as the
  backend, so that its source can be read at every pin bump, and one
  executable to install.
- **MCP SDK:** `github.com/modelcontextprotocol/go-sdk` v1.8.0, with its
  in-memory transport for tests. It is the module's only direct dependency.
- **Tests and checks:** `go test`, `go vet`, `gofmt -l`, and three security
  scanners (below). No golangci-lint: it adds little at this size.
- **Gate:** one job named `gate` on Linux: `go build ./...`, `go vet ./...`,
  `gofmt -l .` (must print nothing) and `go test ./...` with
  `GOFLAGS=-mod=readonly`, then `gosec`, `gitleaks` and, last, `govulncheck`.
  It never fetches or runs `proton`. It also cross-builds and vets for
  `windows/amd64`. A second job, `test (windows)`, runs `go test ./...` on
  `windows-latest`, and its failure on `main` also raises the alarm. A third job,
  `test (macos)`, does the same on `macos-latest` (`darwin/arm64`). macOS is
  experimental: the backend is pinned for `darwin/arm64` and `darwin/amd64`, and
  the tests run on the arm64 runner only; the maintainers do not test it live. An OS is supported only with a gate
  `go test` job on it, a live acceptance run before each minor release and an
  install guide in `docs/`; otherwise it is experimental, in the README and in the
  release notes ([docs/linux.md](linux.md), [docs/windows.md](windows.md)).
- **Security scanners in the gate** (the operator asked for continuous security
  checks beyond Dependabot; this replaces the earlier decision of no
  govulncheck and nothing downloaded but Go modules):
  - `gosec` 2.30.0, a release binary checked by SHA-256 as `mutation.yml` does
    for gremlins, over `./...`: the static analyser that targets Go security
    issues (staticcheck mostly does not). The module form compiled gosec on
    every run and added about 1.5 minutes to the gate; the binary takes about two
    seconds and, run with the Go version of `go.mod`, loads and analyses the same
    26 files as the module build. It runs without `-quiet`, because with that flag
    gosec exits 0 on a package that does not type-check. A reviewed false
    positive is suppressed inline with `#nosec <rule> -- <reason>`; no rule is
    excluded in configuration.
  - `gitleaks` 8.30.1, a release binary checked by SHA-256 the same way, over the
    checked-out tree with `testdata/` included. A made-up value in a test is
    allowed inline with `gitleaks:allow`.
  - `govulncheck` v1.10.0 over `./...`, run with `GOTOOLCHAIN=local` so that the
    standard library it checks is the one of the Go version in `go.mod`. It
    fails on a vulnerability that the code reaches, and has no ignore list.
  - What the gate now fetches besides Go modules: the govulncheck module
    (through the Go module proxy and its checksum database), the gosec and
    gitleaks archives from their GitHub releases, and the Go vulnerability
    database that govulncheck reads on every run. A change in that database can turn a green
    `gate` red with no change in the repository; that is the point of the check.
  - CodeQL code scanning is not available while the repository is private; it is
    to be enabled when it goes public.
- **Mutation testing:** gremlins v0.6.0, run by hand (workflow `mutation`,
  `workflow_dispatch` only, not a required check, no score threshold) on the two
  packages that decide what is asked of the backend and how a failure is
  reported: `internal/protoncmd` and `internal/protonerr`. Fallback if gremlins
  had failed: go-mutesting on a pinned commit. Gremlins did not fail, see below.
- **Backend:** `roman-16/proton-cli` v5.10.1, pinned by `backend.lock.json` for
  `linux/amd64` (archive and executable SHA-256, taken from the release's
  `checksums.txt`). How the signature of `checksums.txt` was checked is in
  [backend.md](backend.md).

## Download directory

`download_attachments` writes into one fixed directory, given by the server's
`--download-dir` flag in the MCP client's configuration, default
`~/Downloads/proton-mail-mcp` (from `os.UserHomeDir()`).

- The path must be absolute; the server does not expand `~`. Symlinks in it are
  resolved at start and the real path is used.
- Missing directories are created with mode 0700 at the first download; an
  existing directory is not changed.
- The tool has no path parameter, so the model never chooses where to write.
- The backend always gets `--dest-dir=<that directory>`; without it the backend
  writes into the process's working directory (F5).

The flag and the tool are built (`cmd/proton-mail-mcp`, `internal/server`). The
argument builder always passes `--dest-dir=` and never `--force` or `--dest`, and
the server downloads one attachment at a time: it reads the message (with
`--dry-run`), picks the attachments (every one that is not inline, or those whose
file names were given), runs the download for each, and checks the name the
backend reports before it returns a path. A name that is not local (`../x`, an
absolute path, `.`), a file that is not there, or a file whose resolved path (a
symlink included) is not inside the download directory is an error that names the
file; no path is returned for it. A failure after some files were written names
those files. The backend writes the file before the check, so the check keeps a path outside
the directory from being handed to the model; it does not undo a write (the
backend replaces `/` in names, F2).

Two overlapping `download_attachments` calls into one directory can race on the
backend's non-atomic name check (F2): with attachments of the same file name,
both may pass the check and one write replaces the other. The risk was accepted
when the design was approved (one user, a 0700 directory). Inside one call
the downloads are sequential, so the second gets the backend's " (2)" name; the
server never passes `--force`. There is no lock and no numbering in the server
(decided 2026-11-25, review round 1).

## The server

- **Tools** (flat schemas, closed objects, no provider, no command, no place to
  write): `list_messages` (folder, from, keyword, unread, after, before, limit,
  page), `get_message` (id, render `text` by default or `html`),
  `list_folders_labels`, `list_addresses` and `download_attachments` (id, names).
  The first four are marked read-only; the last one writes files and says so.
  Stage 2 adds seven (in `internal/server/changes.go`): `move_messages`
  (ids, into), `add_label` and `remove_label` (ids, label), `mark_messages` (ids,
  state `read` or `unread`: one tool with a required value, so a missing value is
  an error and never "unread"), `trash_messages` (ids), `send_message` (from, to,
  cc, bcc, subject, body, attachments) and `reply_to_message` (id, body, from, all,
  attachments). The five that change messages take ids and the one value they
  apply, and a test fails if any other property appears; the name of the folder is
  `into` so that it cannot be taken for the filter of `list_messages`. There is no
  tool for delete, empty or settings, and a test fails if a name suggests one. The
  `add_label`, the send tools and the save tools are annotated not destructive; `move_messages`,
  `remove_label`, `mark_messages` and `trash_messages` are annotated destructive
  (MCP reads "not destructive" as "only adds"; the annotation is a hint for a client
  and nothing in the server depends on it); send and reply are open-world.
  Operator decisions of 2026-11-24: mailbox changes happen without asking, there is
  no permanent delete (**changed 2026-11-29**, see "Stage 6: filters written as a
  Sieve script" below: the server still has no tool that deletes mail, but a Sieve
  filter the operator approved may), and the confirmation before a send is a soft rule of the
  client's skill, not a gate of the server: no approval step, preview token,
  permission file or cap.
  Stage 3 adds three (in `internal/server/drafts.go`): `save_draft` (the
  properties of `send_message`), `save_reply_draft` (the properties of
  `reply_to_message`) and `send_draft` (id); stage 6 adds `update_draft` (below). A test lists
  exactly these four as the tools whose names contain "draft", and still fails on any name for
  delete (a draft included), empty or settings. There is no tool to list or delete a draft: a
  draft the server saves stays until it is sent or deleted in a mail app. **Changed
  2026-11-28:** this entry used to say that editing an existing draft was out of
  scope. The operator decided otherwise: "a new `update_draft` tool (body, subject,
  recipients, attachments; the draft stays in its thread), plus a 'no signature'
  option when a draft is saved or edited. No delete tool for drafts, no gates,
  `send_draft` unchanged." The tool is `update_draft` (`internal/server/drafts.go`): it
  takes the draft's full `id` and, each optional, `from`, `to`, `cc`, `bcc`, `subject`,
  `body`, `attachments` (to add) and `remove_attachments` (by name or id); a field not given
  is not changed, a call that gives none is refused before anything runs, and it is
  one `drafts update`. It returns `{"action": "updated", "id", "from", "to", "cc", "bcc",
  "subject"}`, the last five read back from Proton as `save_reply_draft` reads them. It has
  **no no-signature option** (a review decision of 2026-11-28): the backend ignores `--no-signature`
  on `drafts update` and an update never adds a signature (F15), so a tool must not offer
  what does nothing; the option is on `save_draft` and `save_reply_draft`, as
  `no_signature`, which `send_message` and `reply_to_message` do not take. Changing the
  subject is allowed, with a warning in the description and not a block (a review decision,
  2026-11-28): a body-only update kept a reply draft in its thread and a subject-only
  update took it out (F15). A recipient list, a body, a subject or a sender given empty is refused (it would be left out of
  the command and the old value kept, with a success; the handler reads the arguments as they came to tell an empty value from one that was left out), and the description says that a
  body is stored as plain text, so an HTML draft loses its formatting. `update_draft` is annotated destructive (it overwrites the
  body, replaces recipient lists and removes attachments, and the old text is not kept) and not
  open-world. What the backend does for it is in F15, and the command-building part is in
  "Command map".
  The save tools are annotated not destructive and
  not open-world (nothing leaves the account); `send_draft` is open-world, as send
  is. Sending a draft has no gate of the server either, by the same decision.
  Message and draft ids are the full ids earlier tools returned: the builders refuse
  anything else (F4) before the backend is started.
  Stage 5 adds eight (in `internal/server/filters.go`), all for the account's
  filters and none for a script (the two that take one are stage 6, below): `list_filters`, `get_filter` (id), `create_filter`
  (name, match, conditions, into, labels, mark_read, star), `update_filter` (id, name
  and the same rule), `enable_filters`, `disable_filters` and `reorder_filters` (ids)
  and `apply_filters` (ids). Each maps to one backend command built by
  `internal/protoncmd` (`settings filters list|get|create|update|enable|disable|reorder|apply`).
  There is no tool that deletes a filter, and no builder that could start
  `filters delete`, `--disabled` or `--yes`; `--sieve` is built only for the two tools of
  stage 6, below. A test starts every filter tool with values that spell those and
  checks every argument that reaches the backend: for the eight tools above `--sieve`
  is not an allowed flag either. The conditions are an array of objects (field, not,
  comparator, value) and the match is `all` or `any`: a structured rule, never a
  free-form string. `create_filter`, `update_filter`, `enable_filters`,
  `disable_filters`, `reorder_filters` and `apply_filters` are annotated destructive
  (a hint, as for the change tools), the two reads are read-only. Their descriptions
  say that a filter acts on all future incoming mail and that a filter that moves
  mail to the trash or to spam can hide mail or lose it, and that `update_filter`
  replaces the whole rule (the backend clears the actions that are not given
  again and goes back to `all`, and with no conditions it drops the actions and
  changes only the name, so the builder never sends an update without them).
  **The folder and the label are resolved like those of the change tools:** a name or
  an id of the account's own wins, `inbox`, `archive`, `spam` and `trash` are the
  only built-in names, and any other name (`Updates`, `Starred`, a name nobody has) is
  refused before a filter command runs, as is a name two of the account's labels
  share. Unlike a message move, the backend takes the folder and the label **by
  name**, not by id (`--into` and `--label` write the name into the filter's script as
  given and look nothing up; read in `internal/cli/mail/settings_filters.go` and
  `internal/service/mail/filterrules.go` of the pinned `v5.6.0`), so the server passes
  the name of the folder or label it found. For `--into` the backend accepts
  `archive`, `inbox`, `spam` and `trash` as plain words and does not map them to
  anything: its completion lists them in lower case and its help and live tests use
  `Archive`, so the server passes `Inbox`, `Archive`, `Spam` and `Trash`. That `Inbox`,
  `Spam` and `Trash` are taken in that spelling is not confirmed against the live
  service (the recording used an own folder and an own label); an own folder is
  passed by its name as the account's list shows it. Every filter the backend writes
  from a rule begins with a check that returns on mail Proton has already classed as
  spam (`spamTestNodes` in `internal/service/mail/filterrules.go`, the
  `vnd.proton.spam-threshold` test), so a filter made by `create_filter` or `update_filter` never acts on spam and
  cannot rescue mail from it. A filter written by hand in a mail app has no such
  check unless its author added one, and `enable_filters` turns it on like any other;
  the descriptions of the tools that make or turn on a filter say so.
  The backend reads a filter back
  with the folder and the labels in one list (`labels` of the `rule`), the folder first
  when there is one; nothing in it tells a folder from a label, so a rule with only
  labels reads back as a list of labels, and the tool descriptions say so. `get_filter` returns what the
  backend printed, which includes the filter's script (`sieve`); only the two tools of
  stage 6 take a script. The result of `create_filter` and `update_filter` is `{"action",
  "id","name"}`, and it is an error unless the backend reports exactly the one filter
  (for an update, the one asked for); the three that name several filters report as a
  change tool does, with "filters" in place of "messages"; `apply_filters` returns
  `{"action","count","name"}` and is an error when the count is not the number of
  distinct ids asked for (it prints no ids, and runs in the background, so a count
  says the run was started).
- **Stage 6: filters written as a Sieve script** (operator's decision of 2026-11-29:
  the raw-script option, with the answers "1a 2a 3a 4a 5a"). Two tools in
  `internal/server/filters.go`, each one builder of `internal/protoncmd`:
  `create_sieve_filter` (`name`, `sieve`; the filter is made enabled, as `create_filter`
  makes one) and `update_filter_sieve` (`id`, `sieve`, optional `name`; the filter keeps
  whether it is enabled and its place in the order, and an empty name keeps the name).
  Their results have the shape of `create_filter` and `update_filter`: `{"action","id","name"}`.
  **The script goes to the backend as it is**, on standard input (`--sieve=-`), never as an argument,
  so a script that starts with `--` is content: the server does not parse, trim, rewrite
  or refuse it, does not add the spam guard and sets no size limit. The one refusal is a script
  that is empty or only white space, before the backend starts. Proton alone judges the
  script, and backend errors pass through as for the other tools, including the generic
  error 2001 for a bad script (`[HTTP 400] 2001`, text in the account's language), which does not
  say what is wrong. Both tools are annotated destructive and open-world.
  **Changed 2026-11-29: the deletion rule.** It used to be that nothing the server
  does can delete mail for good. Now: *the server has no tool that deletes mail; a
  filter the operator approved may.* A script can `discard`, `reject` or `expire`
  mail, and the server neither stops nor confirms that: no approval step, preview token,
  permission file or cap, as for every other change. The descriptions of the two tools
  carry what was recorded on the test accounts: `vacation` sends a reply from the
  account's address, the reply lands in Sent, and it needs a paid plan (on a free plan
  Proton refuses the script with error 2027); `reject` sends a bounce and deletes the
  original permanently; `discard` on arriving mail deletes it permanently and without
  a trace, while the same `discard` run through `apply_filters` moves existing mail to
  Trash; `expire` deletes mail permanently at the set time, bypassing Trash, and through
  `apply_filters` it sets an expiry on existing mail; `stop` stops all later filters; a
  script without the spam guard also acts on spam; on `update_filter_sieve` the script
  replaces a rule filter's rule together with its spam guard unless it repeats it.
  `redirect` is described as "may send a copy to another address", and its delivery was
  not verified. The descriptions of `enable_filters` and `apply_filters` say that a filter
  written in a mail app or as a script can send mail (`vacation`, `reject`, `redirect`) or
  delete it permanently (`discard`, `reject`, `expire`), and `apply_filters` that `expire`
  sets an expiry on existing mail, because those two tools act on any filter of the
  account, whoever wrote it.
  **What the recording shows** (`recorded-sieve`, made with `--sieve-filters` on two test
  accounts, run token `fixturerecord 57109d94ab2c`): 36 runs of the backend, 15 fixture
  entries, the leak lint clean. The live lines it printed: `the message has an expiry: yes;
  the vacation reply is in Sent on the account: yes; the vacation reply is in the Inbox of
  the sender: yes`; `(the update took effect): yes`; `the expiry the run set is gone from the
  message`. The create of a bad script exits 1 with `[HTTP 400] 2001`. At the end both
  filters the run made are disabled (places 4 and 5 of the five filters). The tests answer
  every successful call from that set, and only the error cases are synthetic.
- **What a change tool returns.** `{"action","requested","changed","changed_ids",
  "not_changed_ids","complete","warning"}`: `changed` is the backend's own count,
  `changed_ids` the ids it named that were asked for, `not_changed_ids` the asked
  ones it did not name, `complete` true only when the two agree exactly. A count
  below the number asked or no ids at all gives
  `complete: false` and a warning, and the result is not an error because the
  messages it did reach have changed. It is an error when the backend names an id
  nobody asked for ("the backend reported a change to other messages: ..."; the
  error also says how many of the asked ids it reported, because those changed
  too), and when the reported count is 0 ("nothing was changed", said only then).
  **Send and reply go through a draft.** `send_message` runs `drafts create`, reads
  the new draft with `messages get` and sends it with `drafts send`; `reply_to_message`
  runs `messages reply --draft`, reads that draft the same way and sends it;
  `save_reply_draft` is the same without the send. They return `{"action": "sent"
  (or "saved"), "id", "from", "to", "cc", "bcc"}`: the id is the draft's own, which
  is the id of the sent message (F12, F13), and the four others are the `Address` of
  the sender and of every recipient as the read of the draft shows them, the three
  lists always present (an empty one is `[]`). No display name is returned: it is
  set by whoever wrote the message, and it says nothing about where the mail goes.
  The read is the one place a `Reply-To` can be seen, because `messages get` does
  not print it (F14), and the read happens before the send: a read that fails, is
  not that message or has no sender stops the tool with nothing sent. The reason
  for sending the draft that was read, and not making a new message, is that
  `drafts send` keeps the draft when it fails (F12), so an unknown outcome has an id to
  look for and a way to retry (see the error mapping); a one-shot `messages send`
  deletes its draft on a failure and leaves nothing to check. `send_message` reads
  its draft too, so that its answer has the same shape and the sender it returns is
  the one the backend chose, not the one the caller left out. The errors of the
  steps are those of `ParseDraftCreated`, `ParseDraftSaved` and `ParseSendDraft`
  (the unknown outcome of the send names the draft). An error after the draft was
  made and before the message went out (the read, or a plain failure of the send)
  says that nothing was sent and that the draft stays in Drafts, and that
  `send_draft` with its id sends it. A failed send is never repeated by the
  server; a retry of `send_message` makes a second draft, which does no harm and
  is deleted in a mail app. **Who a reply goes to:** the `Reply-To` address of the
  message when it has one, otherwise its sender, and for a message from Sent its
  original recipients (F10, F14); the descriptions of `reply_to_message` and
  `save_reply_draft` say so, and advise showing the recipients that
  `save_reply_draft` returns before a reply with an attachment. **Who it comes
  from:** with no `from`, the server reads the message and passes its `address_id`
  as `--from=<address id>` (F14), so the backend never works the sender out from
  the `X-Original-To` header, which whoever sent the message may have chosen; a
  message with no `address_id` is an error that asks for `from`. A reply from a plus
  alias needs an explicit `from`, and the description of `from` says so. For
  `send_message` and `save_draft` the description of `from` says what the backend accepts (any
  sender address of the account, a connected external one such as Gmail included, or a
  `name+tag@domain` form of one) and gives no advice on which to choose; a `from` the
  backend refuses (exit 3, "No address matching … can send mail") is reported as a refused
  sender address, with the backend's own line. No
  approval step, preview token, permission file or cap was added: the tools still
  send at once (operator decisions of 2026-11-24 above). The save tools of stage 3
  (`save_draft`) return `{"action": "created", "id"}` (errors of `ParseDraftCreated`,
  never the unknown outcome); `send_draft` returns `{"action": "sent", "id"}` with
  the id of the sent message, which is the draft's own id, and its errors are those of
  `ParseSendDraft`, the unknown outcome included.
- **Answers are the backend's JSON**, passed through as the first JSON value of
  stdout, with two exceptions: `list_folders_labels` is
  `{"folders": <folders list>, "labels": <labels list>}` (two runs), and
  `get_message` with the default render of an HTML message is the JSON with
  `body` replaced by the text of the second read (F1). `mime_type` still says
  `text/html`, as it is the type of the original.
- **Failure is a tool error.** A run is judged by `internal/protonerr`: every
  nonzero exit (1 to 8, 130, any other), exit 0 with no output and exit 0 with
  output that is not JSON are errors, never an empty result. So are a run that
  cannot start and a message with nothing to download.
- **Flags:** `--profile` (passed as `--profile=`) and `--download-dir` go to the
  backend or the server's own download handling; `--state-dir` (an absolute path)
  and the `login` and `logout` subcommands belong to the server (see "Private
  backend directory" below). The backend is started with the environment of the
  server minus every `PROTON_*` variable, with only the variables the backend
  derives its directory from replaced (`HOME` and `XDG_CONFIG_HOME` on Unix,
  `APPDATA` on Windows); everything else is passed on unchanged. A `PROTON_*`
  variable set for the server therefore no longer reaches the backend.
- **The backend** is `backend/proton` next to the server's own executable, where
  `go run ./tools/backendfetch --target <that directory>` puts it. The server
  compares its SHA-256 with `backend.lock.json` at every start and does not start
  on a mismatch. There is no flag to name another executable.
- **Test seams:** the in-memory MCP transport and the fake backend, started from
  the recorded set (`fakebackend.NewFromSet`) for answers and from inline
  synthetic runs for errors. The fake writes no file, so a test that needs the
  downloaded file creates it.

## Fixtures

- Recorded, sanitised responses and live tests are made on dedicated test
  accounts, never on a maintainer's personal account. Recorded fixtures must not
  contain real addresses or content: they are sanitised before they are committed
  (see `AGENTS.md`). Synthetic fixtures for error cases are fine.
- Placeholders do not depend on the original value (criterion changed after
  review round 3): a hash of an address would let a reader of this public
  repository confirm a guessed address. They are per-kind counters, stable within
  one recording, and every body is replaced by one fixed synthetic text.
- Times, sizes and totals are made synthetic too (a first recording let them
  through): a time is replaced by a time inside a fixed window of the year 2001,
  in the real order and the same for the same real time wherever it is met (a new
  time takes the middle of the gap between its neighbours, so the clock holds a few
  dozen distinct times and then fails loudly); every size is one constant; `total`
  is the `count` beside it and `has_more` is `false`, which is what the backend
  itself prints for a first page that holds everything. The lint recognises these
  by shape, never by the manifest. A number under a key with no rule is an error,
  not a kept value, so a field of a later backend cannot slip through.
  [recording.md](recording.md) lists what is kept and why.
- Nobody but the person who owns a test account logs in to it. The recorder
  (`tools/fixturerecord`, [recording.md](recording.md)) is what that person runs.
- What is committed now needs no account: the `--help` text of every command of
  the map, the answers of the backend with no session, recorded from the real
  pinned binary in an empty home with no network. They hold no mailbox data. All
  other test input is written inline in the tests as synthetic text.
- The leak lint runs over every committed fixture set and recorded text as part of
  `go test` (`internal/fixtures/committed_test.go`); it fails if it finds no set.

## Findings about the backend (v5.6.0, commit `d1de5377`)

- **F1. `--render` does not change the JSON.** In machine mode `messages get`
  prints the full object with the body in its original MIME type; turning HTML
  into text happens only in text mode
  (`internal/cli/mail/messages.go:113-117`, `:157-159`;
  `internal/ui/document.go:51-54`). So `get_message(render="text")` makes a second
  call only when the JSON says `mime_type` is `text/html`:
  `--output=text --render=text --body-only --quiet=true --dry-run`
  (`protoncmd.Builder.BodyText`), and the result is the JSON's metadata with the
  text in place of `body`. `text/plain` mail needs one call. In text mode notes go
  to stderr and `--quiet` drops them (`internal/ui/ui.go:281-286`). That a hint
  line goes to stderr too is an assumption (pending check 3); if it does not, the
  tool returns the HTML with its `mime_type` rather than a guessed text.
- **F2. `attachments download` returns no paths.** For one attachment the JSON
  holds only the saved file's `name`; for all of them only a count
  (`internal/cli/mail/attachments.go:98-143`). So attachments are downloaded one
  at a time by the id `get_message` shows, with `--dest-dir=<directory>`, and the
  path is the directory plus the returned name, which the server checks. A file or
  symlink of the same name counts as taken (`Lstat`, `internal/localfile/file.go:180-186`);
  the backend replaces `/ \ : * ? " < > |` with spaces and appends " (2)" on a
  collision (`:128-178`), and the check happens before the write, so it is not
  atomic. With one attachment `--dry-run` still writes the file
  (`attachments.go:103-110`): the download is never run with `--dry-run`.
  *(v5.8.0)* File names over 120 bytes are now truncated differently: the backend keeps the
  extension and cuts on a character boundary. The finding holds.
- **F3. Two JSON objects on stdout.** `messages get --dry-run` for a reply to an
  invitation prints a second object describing the change it did not make
  (`internal/cli/mail/answers.go:45-52`, `internal/ui/result.go:137-141`).
  `protonerr.Parse` reads the first value with a streaming decoder and ignores the
  rest; the recorder scrubs every value of such a stream.
- **F4. Shapes.** `unread` is a number, not a boolean, unlike the example in
  `docs/using/output.md:129`. `from`, `to` and `cc` of a full message are the raw
  Proton maps with `Name` and `Address`. Lists look like
  `{"messages": [...], "count", "total", "page", "page_size", "has_more"}`
  (`internal/service/mail/mail.go:106-131`, `:160-196`, `:252-259`;
  `labels.go:19-27`; `addresses.go:35-58`).
- **F5. Destination.** Without `--dest-dir` the backend writes into the current
  directory (`internal/cli/kit/destination.go:72`, `:97`), so the server always
  passes `--dest-dir` and creates the directory itself.

- **F6. The body goes in on stdin, also with `--no-input`.** `--body=-` is read by
  `kit.ReadTextArg` (`internal/cli/kit/destination.go:184-197`) through
  `App.Stdin` (`internal/app/app.go:182-195`), which hands out the process's
  standard input and never looks at the no-input setting; that setting only stops
  prompts (`internal/ui/prompt.go:30-38`). The one other claim on stdin is
  `--eo-password-file -`, which the builders never pass. The offline recording
  runs every new argument shape, a body on stdin included, and gets exit 2 for each
  ("not signed in"), so the flags parse; that the body is then read is from the
  source and waits for the live check.
- **F7. Nothing asks.** `send` and `reply` end in `kit.Create`
  (`internal/cli/kit/invoke.go:420-435`), which never calls the confirmation
  (`consent`, `:388-413`). `move`, `label`, `unlabel`, `mark read|unread` and
  `trash` end in `kit.Attempt` (`:563-591`), which does; but an action asks only
  when it cannot be undone (`Forever`) or, for `trash` (`OutOfSight`), when a filter
  chose the messages (`internal/ui/result.go:13-31`, `internal/cli/kit/select.go:138`).
  With ids only, none asks, so no command of the map needs `--yes`, and the
  builders have none. A confirmation policy in the backend's own configuration
  (the config file in the private backend directory; `PROTON_CONFIRM` is not passed
  on) can still make the backend ask (exit 1, "--yes to confirm") or refuse (exit 6);
  the server never works around it.
  *(v5.8.0)* More distinct references than `--limit` (default 150) are refused before
  anything runs, exit 1 ("N messages named, but --limit is 150"); v5.6.0 silently took the
  first 150. The finding holds.
- **F8. What a change prints.** In JSON every one of these commands prints one
  object, `{"action","count","dry_run","kind","ids","name"}`
  (`internal/ui/result.go:264-286`): `action` is `moved`, `labelled`,
  `unlabelled`, `marked_read`, `marked_unread`, `trashed` or `sent`. A change of
  several messages that reaches only some exits 0 with a lower `count` and only
  those in `ids`; the refused ones are named on stderr (`invoke.go:576-589`).
  *(v5.8.0)* The object has a new key, `limited`, only when a filter selection fills
  `--limit`; it cannot appear when the messages are selected by id. The finding holds.
- **F9. Where a send can be submitted.** `Service.Send` makes a draft, then
  `SendDraft` posts `POST /mail/v4/messages/<id>` (`internal/service/mail/send.go:13-26`,
  `:68`). Everything before that post is a failure with nothing sent, and the
  attachments are read from disk before the session is looked for
  (`internal/cli/mail/compose.go:114`; a missing file is exit 1). The post is not
  repeated after a transport error (`internal/proton/client.go:549-555`,
  `:574-576`), so a failure of the connection after the request went out is a
  failure of a message that may be out. Proton's answers map to exit codes in
  `internal/proton/errors.go:160-182`: 401 and 403 to 2, 404 to 3, 409 and 422 to
  4, 429 and 5xx to 5, anything else 4xx to 1; a failure of the connection is 5
  (`:35`); an error nobody phrased becomes 7 (`internal/cli/kit/invoke.go:180-187`,
  `internal/errs/errs.go:27-51`). A 401 renews the session and sends again
  (`client.go:480-486`), so exit 2 is an answer, not a loss. A process killed
  between the draft and the post leaves a draft in Drafts (drafts are stage 3). When
  the post fails, `Send` also asks Proton to delete the draft's id and ignores the
  answer (`drafts.go:284-289`, `PUT /mail/v4/messages/delete`). Whether Proton would
  delete a message that had already been submitted was not established from the
  source, so a message missing from Sent does not prove that nothing went out.
  That is why the server's tools no longer use these two commands: they send a
  draft with `drafts send`, which keeps it (F12), so that a draft still in Drafts is
  evidence that nothing went out, and the error of an unknown outcome names it.
  `messages send` and `messages reply` stay in the command map for the recorder.
- **F10. A reply to a message you sent** goes to that message's recipients and
  leaves from the address it went out from (`internal/service/mail/quote.go:63-70`,
  `answer.go:63-64`). `--everyone` adds the original's Cc and Bcc. Both work on a
  message in the Sent folder, which is what the recorder replies to.

- **F11. A reply draft is in the thread of the message it answers.** `messages
  reply --draft` is `answerCmd` (`internal/cli/mail/compose.go:416-458`, the
  `--draft` flag is at `:451`): it builds the answer with `Answer`, which sets
  `ParentID: raw.ID` and `Action` (reply or reply-all) on the content
  (`internal/service/mail/answer.go:111-112`), and then `saveDraft` (`compose.go:
  342-352`) calls `DraftCreate`, which sends them in the body of
  `POST /mail/v4/messages` (`drafts.go:161-166`). The comment at
  `internal/service/mail/compose.go:23-24` says that this is what makes the
  server write `In-Reply-To` and `References` and flag the parent as replied to.
  So a draft made by the pinned binary does carry the parent that an IMAP draft
  lacks. The source only proves that `ParentID` is sent; that Proton puts
  the draft in the conversation of its parent is the server's behaviour, which the
  stage-3 recording shows by `conversation_id` (pending check 12: the sent message,
  the reply sent from a reply draft and the reply-all draft report one; the first
  reply draft was read the same way before the send). `messages get` and `messages list` print
  `conversation_id` (`internal/service/mail/mail.go:108`, `:165`), so no command
  has to be added to read the thread.
- **F12. `drafts send` keeps the thread, and a failed draft can be left behind.**
  `drafts send` is `draftsSendCmd` (`internal/cli/mail/drafts.go:160-203`): it
  loads the stored draft (`DraftLoad`) and `SendDraft` posts the packages to
  `POST /mail/v4/messages/<the draft's own id>` (`send.go:68`) with only
  `Packages`, `ExpirationTime`, `DeliveryTime` and `ExpiresIn`. It makes no new
  message and does not touch `ParentID`; the draft, with the conversation it was
  given, is what is sent. (`messages send` and `reply` instead make a new draft and
  send that one, and delete it when the send fails, `send.go:13-26`, the call at
  `:22`.) A failure of `drafts send` leaves the draft in Drafts: `discard` is called
  in three places only, `DraftCreate` (`drafts.go:188`, `:197`) and `Service.Send`
  (`send.go:22`), and not by `SendDraft`, `draftsSendCmd` or `kit.Mutate`. So after a
  failed `drafts send` the draft keeps its id: if the message went out it is in Sent
  under that id, and if not it is still in Drafts under it. The error mapping says
  so and names the id (see "Error mapping"). **What a failed `drafts create` or `reply --draft` can leave:** `DraftCreate`
  posts the draft first and uploads each attachment after it (`internal/service/mail/drafts.go:147-202`).
  If an upload fails it asks Proton to delete the new draft and ignores the answer
  (`discard`, `:284-289`), so a failed delete leaves a draft with some of its
  attachments, or none. A draft is also left when the process is killed between the
  post and the upload, and when the connection fails after the post went out and the
  draft was made (the post is not repeated, F9). A run that exited 0 and printed
  nothing usable was a run that made the draft. None of these sends anything.
  *(v5.8.0)* `drafts send` first GETs the message and checks that it carries the Drafts
  label; an id of a message that is not a draft gives exit 3 (not found). The check does
  not tie the id to the draft the caller meant: the id of another draft still passes and
  is sent. The finding holds.
- **F13. What the three commands print, and that none asks.** In JSON each prints the
  object of F8: `drafts create` `{"action":"created","kind":"draft"}` with the id
  of the new draft, `reply --draft` `{"action":"saved","kind":"draft"}` with the id of
  the new draft (both end in `kit.Create`, `internal/cli/kit/invoke.go:420-435`, which
  asks nothing) and `drafts send` `{"action":"sent","kind":"message"}` with the id of the
  draft it sent, which is the same id (`drafts.go:193`, `EmitIDs`). `drafts
  send` ends in `kit.Mutate` (`invoke.go:337-358`), which asks only when the action
  cannot be undone or the user's own confirmation policy says so; `sent` is
  `Ordinary` (`internal/ui/result.go:56`), so with no such policy there is no question
  and the builders have no `--yes`. A policy that asks makes the backend exit 1
  (`--no-input`), one that refuses exit 6, both before anything is sent.
  *(v5.8.0)* `drafts send` now refuses a message without the Drafts label with exit 3
  (see F12); what it prints and that nothing asks are unchanged.
- **F14. `--from` takes an address id, and a reply is only plain text with
  `--html=false`.** `--from` of every composing command is "Address to send from, by
  email or ID" (`internal/cli/mail/compose.go:63`). It reaches `resolveSender` as
  `Explicit` (`buildAnswer`, `compose.go:475`; `answer.go:69-73`), and `matchSender`
  accepts `a.ID == want` or the address (`internal/service/mail/addresses.go:518-521`),
  so the `address_id` that `messages get` prints for a received message (`mail.go:178`)
  can be passed as it is. Two consequences, wanted: `matchSender` looks only at the
  addresses that can send, so an `address_id` that cannot send fails loudly (exit 3,
  `unknownSender`, `addresses.go:569-577`) and does not fall back to the primary address; and with `Explicit`
  set the backend skips the path that works the sender out from the `X-Original-To`
  header, including its plus-alias handling (`addresses.go:493-498` return before `:500`), so the reply
  leaves from the address the message was stored on and not from `me+tag@...`. Without
  `--from` that path is what runs. `--html` is a boolean with the help "Compose in
  HTML (default: match the original)": the backend sets the format only when the flag
  was given (`if c.Changed("html")`, `compose.go:482`), so a reply to an HTML message
  is composed as HTML unless `--html=false` is passed. The builders pass it on every
  reply. A reply goes to the message's `Reply-To` addresses, or to its sender when it
  has none, and to the recipients of a message that was sent by the account
  (`quote.go:64-70`); `messages get` does not print `Reply-To`, so the recipient of
  the reply draft, read with `messages get`, is how it is seen: the send and reply
  tools return it. The stage-4 recording shows it: the parent message is from one
  address (a placeholder user-2) and its reply draft is to another (user-1), the
  `Reply-To` of the parent, set by a mail client because `proton-cli` cannot set a
  `Reply-To` on a message it sends (the recorded help of `mail messages send` and
  `mail drafts create`, in `testdata/backend/v5.10.1/`, lists no such flag, and none of
  the help texts there mentions `Reply-To`; [recording.md](recording.md)). The same recording shows that the reply
  draft made with `--from=<address_id>` is from the address the parent arrived on.
  The recording also holds a message that arrived on a `+tag` form (its `to` is a
  `+tag` placeholder, user-3, and its `address_id` is `id-1`): its reply draft, made
  with `--from=id-1`, is from user-1, the address that `id-1` names in the recorded
  address list, and not from the `+tag` form. The server's test of that case shows the
  server's side: the reply carries `--from=<address_id>` of the message it read, and
  the answer's `from` is the address that id names. What no recording shows is the
  backend's choice of sender **without** `--from` (the `X-Original-To` path): `messages
  get` does not print that header, and no reply with no sender was recorded for the
  `+tag` message, so that part comes from reading the backend's source (above), not
  from a recording.

- **F15. `drafts update` (v5.6.0, read 2026-11-28).** Source: `internal/cli/mail/drafts.go:90-145`
  and `internal/service/mail/drafts.go:207-224`.
  *What it prints:* in JSON `{"action":"updated","count":1,"dry_run":false,"ids":[<id>],"kind":"draft","name":<subject>}`
  (`kit.Mutate` with `ui.Updated`, `drafts.go:121-124`; `ui/result.go:264-285`). The id is the one it
  was given, echoed back; nothing is read from the server for it (`DraftUpdate`'s result
  is discarded, `drafts.go:130`). It is the **same id** after the update: the draft is rewritten
  in place with a `PUT /mail/v4/messages/<id>` (`service/mail/drafts.go:212-214`), not
  re-created. In text mode it prints no id at all (`EmitIDs` is off, unlike `create`); the
  builders always ask for JSON.
  *Thread and recipients:* recipients are kept unless `--to`, `--cc` or `--bcc` is given
  (`applyTo` starts from the loaded draft, `compose.go:157-167`; `DraftLoad` reads the three lists,
  `service/mail/drafts.go:249-251`). The payload of the update has no `ParentID` and no `Action`
  (`draftPayload`, `drafts.go:125-142`; those are set only by `DraftCreate`, `drafts.go:161-166`), so
  the update does not touch the draft's parent. Whether a reply draft stays in its thread after
  a `PUT` is Proton's behaviour, which the source cannot show, so the stage-6 recording
  reads a reply draft back after each update. After the update of its body it stops unless
  its `conversation_id` is still the parent's. After the update of its subject it only says
  whether it is (`still in the thread: yes|no`). **Result, on the test account, 2026-11-28:
  a body-only update keeps a reply draft in its thread; a subject-only update takes it out**
  (`still in the thread: no`, confirmed with `drafts list`).
  *`--detach`* matches an attachment id exactly first, then a name without regard to case
  (`service/mail/attachments.go:84-106`); more than one attachment of that name is an ambiguity
  error that asks for the id (`ref.Pick`), none is `NotFound` (exit 3), and every `--detach` is
  resolved before anything is changed (`drafts.go:111-120`). The removals
  (`DELETE /mail/v4/attachments/<id>`) run before the `PUT` (`drafts.go:125-131`), so a `PUT`
  that then fails leaves the attachments removed.
  *(v5.8.0)* `drafts update` makes the same Drafts check as `drafts send` (F12): a message
  that is not a draft gives exit 3. `--detach` now matches by exact id or id prefix first,
  then by name without regard to case; several matches give exit 4. The finding holds.
  *`--no-signature` on `drafts update` does nothing in v5.6.0.* The flag is registered
  (`registerIdentity`, `compose.go:61-66`, called by `draftsUpdateCmd`), but `applyTo` never
  reads `noSignature` (`compose.go:157-197`), and a signature is added in one place only,
  `content()` (`compose.go:145-151`), which an update does not call. So an update neither
  adds a signature nor takes out one that is in the body: it replaces the body with exactly
  what `--body` says, and keeps the stored body when there is none. The builder passes the
  flag when asked, because the operator's decision names it, but **a tool must not promise
  that it does anything on an update**; the builder refuses an update that names nothing
  but it. **`--body` replaces the whole body**, the quoted original and the signature of a
  reply draft included: to keep them a caller has to read the body and send it back whole.
  *`--from`* takes the same forms on update as on create, an address or an address id: both
  go through `ResolveSender{Explicit}` (`compose.go:137` and `compose.go:184-189`; `matchSender`,
  F14). On `drafts create` and `messages reply --draft`, `--no-signature` leaves out "this
  address's signature and Proton's footer" (`signature.go:35-52`, `answer.go:143-148`); a reply
  keeps its quoted original.

## Command map

`internal/protoncmd` is the only place an argument list is built. The map has
twenty-seven entries, all in the `mail` app (the count below stops at stage 3; stage 5
adds the eight commands of `settings filters`, stage 6 adds `drafts update`). Seven read: `messages list` (also the
search, with `--keyword`), `messages get` (JSON), `messages get` (text body),
`settings folders list`, `settings labels list`, `settings addresses list` and
`messages attachments download`. Eight are stage 2:
`messages move` (`--into=`), `messages label` and `messages unlabel`
(`--label=`), `messages mark read` and `messages mark unread`, `messages trash`,
`messages send` (`--from`, `--to`, `--cc`, `--bcc`, `--subject`, `--body=-`,
`--attach`) and `messages reply` (`--from`, `--body=-`, `--html=false`, `--attach`, `--everyone=true`,
the message after `--`). The tools no longer start these last two (see "The server":
send and reply go through a draft); the recorder still does. Three are stage 3: `drafts create` (the flags of
`messages send`; `DraftCreate`), `messages reply --draft=true` (the flags of
`messages reply` and `--draft=true`; `ReplyDraft`, a name of its own with the path of
`reply`, as the text read of a message has the path of `get`) and `drafts send` (the
draft after `--` and no flag of its own; `DraftSend`). Eight are stage 5, the filters:
`settings filters list`, `get`, `create`, `update` (`--name`, `--match=`, one `--if=`
per condition as `FIELD [not] COMPARATOR VALUE`, `--into=`, `--label=`,
`--mark-read=true`, `--star=true`), `enable`, `disable`, `reorder` and `apply`
(the filters after `--`). There is no `filters delete`, no `--disabled` and no
`apply` without a filter named; `--sieve=-` (the script on standard input) is built only for
`create` and `update` by the two stage-6 builders, `FilterCreateSieve` and `FilterUpdateSieve`. The flag names are the ones in the recorded help of the
pinned binary, and a test checks every flag a builder emits against it. There is
no way to name any other command: nothing in the map deletes, empties, lists or
deletes or lists a draft (`drafts delete` and `list` are not in it; `drafts
update` is, since stage 6), forwards,
stars, answers an invitation, marks a message phishing or legitimate, or changes a
setting other than by the three lists and the filters. The map-exclusion test allows exactly `drafts
create`, `drafts send` and `drafts update` among the `drafts` commands and `create` nowhere else, and
fails for `drafts delete`, any other `drafts` command, a `delete` or `empty`, or a
`settings` command other than the three lists and the eight filter commands; a second test runs the same check on
synthetic maps that hold each of them and needs it to fail. Every flag value is `--flag=value`, every positional value follows
`--`, and there is no shell. Every `messages get` has `--dry-run=true` (it would
otherwise record an answer to an invitation in the user's calendar); `--dry-run`
is added in one function and is absent from every other command. The common flags
are `--output=json` (`text` only for the second read in F1), `--quiet=true`,
`--no-input=true`, `--no-log=true` and, when set, `--profile=`.

**Changing messages takes ids and nothing else.** The backend's `move`, `label`,
`unlabel`, `mark` and `trash` also take filters, `--all`, `--limit` and `--yes`;
the builders of the five have none of them (a test allows only the common flags,
`--profile`, `--into` and `--label`, whatever the values are) and refuse no ids, an
empty id, an empty folder and an empty label. **An id must be a full message id**
(`ErrNotID` otherwise), by the rule the backend itself uses to tell an id from text
(`internal/ref/id.go`, `Full`: 60 or more URL-safe base64 characters ending in `==`,
or exactly 22 of them, or exactly 32 lower-case letters and digits). Anything else
the backend takes as words to search for, or as a short form to complete from a
cache of what it has shown (`internal/service/mail/mail.go:410-428`), and would act
on the message that matches; `reply` is held to the same rule, for the same reason.
A message therefore changes only because a caller named its id.

**The server turns a folder or label name into the id of the account's own.** The
backend takes `--into` and `--label` by name or id and resolves a name first against
its built-in places (the tabs Updates, Social and the like, Starred, Sent...), so a
name that is also built in would act on the built-in one while the result still said
`complete`. `move_messages`, `add_label` and `remove_label` therefore read the
same list `list_folders_labels` returns (`settings folders list` for a folder,
`settings labels list` for a label) and look the value up there: an id, or a name or
path without regard to case. The id found is what is passed (`--into=<id>`,
`--label=<id>`). Two entries of one name are an error that asks for the id. Nothing
found: for a folder, `inbox`, `archive`, `spam` and `trash` (case-insensitive) pass
by name, as before; everything else, `Updates` and `Starred` included, is refused
with an error that says built-in names are refused; for a label, every value is
refused. An own folder or label of the same name as a system or built-in one wins.
The cost is one more run of the backend (the list) before a move or a label change;
the ids are checked first, so a call that the builders refuse reads no list. Neither
list is paginated by default, so no entry can be missing from the lookup (the
reading of the pinned source is in "Facts found while building this"). A consequence for
tests: the recorded fixtures hold placeholder ids (`id-3`), which these builders
refuse, so the tests of the tools read the recorded set, replace the placeholder
ids of the changed messages by full synthetic ids in the argument lists and in the
outputs, and answer from those runs (`fakebackend.New` with inline runs); a test
checks that every recorded run was started.

**The body is on stdin.** `Send`, `DraftCreate`, `Reply` and `ReplyDraft` return a `Command`: the argument list
with `--body=-` and the text for standard input, together. No body is in an argument
list, whatever it holds (a test with a body that looks like a flag, and the fake
backend's log of argv and stdin). A send needs a subject, a body and one address in
To, Cc or Bcc; a reply needs a message and a body; an empty value anywhere is
refused. `DraftCreate` refuses exactly what `Send` refuses, so a draft always has a
subject, a body and an address: the backend would make a draft with none of them
(`compose.go`), but `drafts send` refuses one with no recipient, and a draft the
server's own tool makes should be sendable as it stands (the rule can be loosened
later, in one place). Recipients of a reply are the backend's to derive (F10).
**A reply draft has a builder of its own.** `ReplyDraft` always has `--draft=true` and
`Reply` never has it; `ReplySpec` has no field for it, so that no value can turn a
draft into a sent message or back, and the error mapping below refuses the result
of one for the other. **A draft is named by a full id** for `drafts send` and for the
message a reply draft answers (`ErrNotID` otherwise): the backend takes anything
else as words to search for in the Drafts folder (`ResolveDraft`,
`drafts.go:93-103`) and would send the draft that matches. None of the three has
`--yes`, a filter flag or `--all`, and none has `--send-at`, `--expires`, a password
for recipients outside Proton or `--dry-run`; a test checks the flags of every
argument list built from hostile values. **Replies are plain text:** `Reply` and
`ReplyDraft` always carry `--html=false` (F14); the only other command that has any
`--html` is `drafts update`, and only with a body (below); a test allows exactly that
argument, once, on the two replies. Not offered: `--eml`,
`--html` (but for that one value), `--attach-inline`, `--send-at`, `--expires`, any password for recipients,
`--request-receipt`, `--no-quote`, `--draft` on send and on reply that sends, and, for
drafts, `drafts delete` (there is no permanent delete) and `drafts list`.
**Changed 2026-11-28** (the operator's decision, quoted under "The server"): this
list used to include `--no-signature` and `drafts update` ("editing is for the
phone"); both are offered now, as below.

**Stage 6: `drafts update`, and a draft without the signature** (`DraftUpdate`,
`NoSignature`). `DraftUpdate(id, UpdateSpec)` builds `drafts update` for a draft
named by its full id (`ErrNotID`, as for `drafts send`: the backend takes anything
else as words to search for in Drafts, `ResolveDraft`, `drafts.go:93-103`). Every
field is optional and a field that is not given passes no flag, so the backend keeps
what the draft has: `From`, `Subject`, `Body`, `To`, `CC`, `BCC` (each list replaces the
whole list, `compose.go:159-167`), `Attach` (adds files), `Detach` (names or ids of
attachments to remove) and `NoSignature`. An update that names none of the fields
(`NoSignature` alone is none, see F15) is refused with `ErrNoChange`; an empty value
is refused with `ErrEmpty`. There is no way to empty a field or a list: the
builders offer no `--cc=` that would clear one. The body is on standard input, as
for `Send`. **`--html`: `--html=false` is passed when, and only when, a body is
given.** The new text is plain text, as every text the tools write is (F14); but
without a body the format is the draft's own (`DraftLoad` keeps `HTML`,
`drafts.go:254`), and a draft made on a phone may be HTML, so a change of its
subject that passed `--html=false` would store its HTML body as plain text and show
the markup. With a body the old text is gone, so the format that belongs to the new
one is the one passed. `--attach-inline`, `--request-receipt` and `--eml` are not
offered, as for `drafts create`.
`NoSignature` is `--no-signature=true`, passed only when asked for; without it the
argument lists are unchanged. `DraftCreate` and `ReplyDraft` take it; `Send` and
`Reply`, which send, refuse it (`ErrNoSignatureOnSend`), so a message that goes out
cannot carry it by a value of the spec. A test allows the option on those two
commands and on `drafts update` and on no other, and a test fails if `drafts delete`
or `drafts list` can be built or put into the map.

**Attachments are any local file.** Each `--attach=` is passed exactly as given,
with no restriction on the directory and no check that the file exists;
the backend reads it, and a missing or unreadable file is its exit 1 (F9). A path
is a value of the server's caller, so it stays out of recordings: `--attach` is one
of the flags the fake backend does not use for matching (like `--profile` and
`--dest-dir`), and the recorder's own attachment path is a temporary one.

## Error mapping

`internal/protonerr` maps exit 2 to an authentication error, 3 to not found and
5 to a network or limit error, and (since v5.9.0) 9 to "unconfirmed": a change that
may have reached Proton without an answer, which may or may not have been made, and
whose text tells the client to check before trying again (a send with exit 9 is the
unknown outcome below); 1, 4, 6, 7, 8, 130 and any other code are "other"
and carry the code. Each carries the first `Error:` line of stderr (the first
non-empty line when there is none). Exit 0 with empty
stdout, or with stdout that does not begin with a JSON object or array, is an
error of its own, never an empty result.

Stage 2 adds two judgements, both stricter:

- `ParseResult` (move, label, unlabel, mark, trash) accepts only the result object
  of that very command (F8): the right `action`, a `count` that is a number of at
  least 0 and a `dry_run` that is present and false (a dry run changed nothing; the
  backend always prints the field, so its absence is an unexpected shape). Any other exit 0 output,
  also valid JSON of another shape, is an error. A result that reached fewer
  messages than were named (`count` below the number of ids) is a success with the
  smaller `count` and `ids`, as the backend prints it; the tool that calls it
  decides what to tell the model. It is not turned into an error here, because the
  messages it did reach have changed and an error would hide that.
- `ParseSend` (`messages send` and `messages reply`, which only the recorder runs
  now) is the same, with `action` `sent`, `count` 1 and one
  id, and one more kind of error, **outcome unknown**, for every failure that may
  have come after the request to send went out (F9): exit 5 (a failure of the
  connection after the request, a timeout, a server error or a limit; the code
  cannot tell them from a failure before it), exit 7, exit 130, a run that was
  killed (Go reports a negative code; the server sets no timeout of its own, so this
  happens when the request's context is cancelled, for example when the client
  cancels the call or closes the connection, and the backend is killed; a backend
  that never answers is waited for until then), any
  other code, and exit 0 whose output cannot be read (empty, not JSON, another
  action, a dry run, not one message). Its message says the message may have been
  sent and to check the Sent folder before trying again. Only exits 1, 2, 3, 4, 6
  and 8 are plain errors: they come from the command line, the session, a missing
  message or file, a conflict, the confirmation policy or a missing feature, all
  decided before the request, or from Proton refusing it. When the exact outcome is
  in doubt the tool must never retry by itself. For the one-shot commands the Sent
  folder is the first place to look, not the only one (see the note about the draft
  in F9); the tools of the server do not use them, and the text below is the one they
  give. The cost of the choice: a failure
  that happened before the request (the connection was down from the start) is also
  reported as unknown, and the person checks Sent for nothing.

Stage 3 adds two more:

- `ParseDraftCreated` (`drafts create`, `action` `created`) and `ParseDraftSaved`
  (`messages reply --draft`, `saved`) accept the result of that very command, with
  `kind` `draft`, `count` 1 and one non-empty id, and nothing else: not `sent` (what a reply prints
  when `--draft` was lost), not the other one of the two, not a dry run, not two ids.
  Every failure of either is a plain error of the usual kinds (2 authentication, 3 not
  found, 5 network, the rest other with the code), **never** "outcome unknown": nothing
  was sent, and the worst a failure leaves is a draft in Drafts (F12). The source gives
  a reason to say so but not a reason to treat it as unknown, because a retry makes
  a second draft, which does no harm and is deleted in the mail app; an unknown outcome
  would suggest a message may have gone. The message is the plain one, with the
  `Error:` line of the backend.
- `ParseSend` and `ParseSendDraft` also require `kind` `message` (review round 1: a result of
  another object, such as a draft, is not a send). `ParseSendDraft` is `ParseSend` with one more check: the one id
  in the result must be the id of the draft that was asked to be sent (F13). Every
  failure that may come after the request to send went out (exit 5, 7, 130, any other
  code, a killed run, an exit 0 that cannot be read, **a result for another id**) is
  the unknown outcome, whose message says the message may have been sent and to check
  the Sent folder before trying again (the draft stays in Drafts if it was not sent,
  F12); 1, 2, 3, 4, 6 and 8 are plain errors, for the reasons in F9. Nothing is
  repeated by the server. Given no id to check against it accepts no result.
- **The unknown outcome of `drafts send` names its draft.** A failed `drafts send`
  keeps the draft (F12), so the caller that holds a draft id must still be able to
  say which message the doubt is about. `ParseSendDraft` sets `Error.DraftID` to the id
  it was asked about on every unknown outcome, and the text of the error says: the
  message may have been sent; check Sent and Drafts for the draft `<id>`; if it is
  still in Drafts it was not sent, and the retry is `send_draft` with that id; if it is
  in Sent it went out, and sending it again would be a duplicate. The descriptions of
  `send_message`, `reply_to_message` and `send_draft` say the same. The error of a plain
  failure of `drafts send` (the codes that were decided before the request) has no
  `DraftID`: the draft is there and nothing went out; the server adds that to the error
  of a tool that had made the draft itself. A one-shot send or reply has no draft to
  name and has none.

## Facts found while building this

- The pinned binary, run with no session in an empty home, exits 2 with
  `Error: You are not signed in.` and does not need the network. The argument
  shapes the server builds (`--flag=true`, `--flag=value`, positional values
  after `--`) all parse: with no session the exit is 2, not 1.
- **`settings folders list` and `settings labels list` are not paginated by
  default** (pinned source, tag v5.6.0). Both have `--limit` and `--page` (help:
  "How many folders per page; 0 for all of them", with no default shown), which come
  from `kit.Held` (`internal/cli/kit/page.go:190`, `Register`); `mailboxListCmd`
  declares it with no page size (`internal/cli/mail/settings_mailboxes.go:99-115`: `held.Register(c, noun)`, no default set),
  so the page size is 0 and `Slice` returns every row when the size is 0 or less
  (`page.go:89-93`). The rows themselves are one request, `GET /core/v4/labels` with
  `Type` 1 (labels) or 3 (folders), with no paging (`internal/service/mail/labels.go`,
  `rawLabels`, `:77-86`). So the lists the name resolution reads hold every folder and label,
  and a name cannot be missed because it is on a later page; the builder passes
  neither flag, and nothing needs to. The recorded folders list is empty (the test
  account has none of its own), which shows the shape and not a long list; the
  reading of the source is what settles it.
- gremlins v0.6.0 works with this module on Go 1.27.3.

## Mutation testing result

The `mutation` workflow can only be started by hand from `main`, so the run
documented here was made locally on 2026-11-25 with gremlins v0.6.0 (the
`linux_amd64` release archive, SHA-256
`b02a42e47935f891c9a411d68c07e211c7082609e79c2435b67c85ee9658c538`) on Go 1.27.3,
from the repository root. The command, which the workflow also uses:

```sh
gremlins unleash ./internal/protoncmd --timeout-coefficient 30 --workers 2
gremlins unleash ./internal/protonerr --timeout-coefficient 30 --workers 2
```

| package | killed | lived | not covered | timed out | efficacy | mutant coverage |
|---|---|---|---|---|---|---|
| `internal/protoncmd` | 24 | 0 | 0 | 0 | 100.00% | 100.00% |
| `internal/protonerr` | 10 | 0 | 0 | 0 | 100.00% | 100.00% |

No mutant survived and none was left uncovered, so there is nothing to explain as
equivalent. The two flags are there because on a heavily loaded machine gremlins
reports every mutant as timed out with its default timeout.

Stage 2 (2026-11-25, the same gremlins v0.6.0 and flags, Go 1.27.3) on
the changed code:

| package | killed | lived | not covered | timed out | efficacy | mutant coverage |
|---|---|---|---|---|---|---|
| `internal/protoncmd` | 79 | 0 | 0 | 0 | 100.00% | 100.00% |
| `internal/protonerr` | 28 | 0 | 0 | 0 | 100.00% | 100.00% |

(Measured again after review round 1 added the full-id rule and the required
`dry_run`.) None survived. A first run of `internal/protonerr` left three mutants not covered
(the conditions of `case` lines of a `switch`, which gremlins does not see as
covered lines); the two functions were written with `if` instead, which says the
same and is measured. The recorder (`tools/fixturerecord`) is neither command-building nor error-mapping
code and is not part of this measure; its stage-2 steps are covered by
`tools/fixturerecord/stage2_test.go` (the exact command sequence, ids, stdin and a
failure at every step).

Stage 3, part 1 (2026-11-25, the same gremlins v0.6.0 and flags, Go 1.27.3,
installed from the release archive, SHA-256 checked as above) on the changed code:

| package | killed | lived | not covered | timed out | efficacy | mutant coverage |
|---|---|---|---|---|---|---|
| `internal/protoncmd` | 80 | 0 | 0 | 0 | 100.00% | 100.00% |
| `internal/protonerr` | 36 | 0 | 0 | 0 | 100.00% | 100.00% |

None survived and none was left uncovered. The recorder's stage-3 run is not part of
this measure (as for stage 2); its steps are covered by
`tools/fixturerecord/stage3_test.go`: the exact command sequence, the ids, the
input, a failure at every step, an answer that is not the result of its command, a
reply draft that is not in the thread, a sent reply that left it, and what survives
the scrubber.

Audit fixes for the change tools (2026-11-26, the same gremlins v0.6.0, flags and
Go toolchain). The server's tool code is measured on `internal/server` without
`server.go`, `download.go` and `drafts.go` (`-E 'server\.go$' -E 'download\.go$' -E
'drafts\.go$'`), that is `changes.go`:

| package | killed | lived | not covered | timed out | efficacy | mutant coverage |
|---|---|---|---|---|---|---|
| `internal/server` (`changes.go`) | 42 | 0 | 0 | 0 | 100.00% | 100.00% |
| `internal/protoncmd` | 81 | 0 | 0 | 0 | 100.00% | 100.00% |
| `internal/protonerr` | 36 | 0 | 0 | 0 | 100.00% | 100.00% |

None survived. The recorder's one changed function, `pickLabel` (it returns the id
of the label, not its name), is not in that table: gremlins on `tools/fixturerecord`
reports every mutant as lived after three seconds, which means its test run did not
run the tests (the recorder was never part of this measure, see Stage 2 above). The
change was mutated by hand instead: returning the name again fails `stage2_test.go`
(the label runs are not the recorded ones and the recorded label is not `id-N`).
Gremlins changes conditions and arithmetic only, so what its numbers
do not show is a changed string, a removed call or a flipped annotation; those are
checked by the tests that name the error text, the argument list that is started
and the `destructiveHint` of each tool.

Send and reply through a draft (2026-11-26, the same gremlins v0.6.0 and flags,
Go 1.27.3, the release archive checked by SHA-256 as above) on the changed code
(`--html=false` on both reply builders, the address id as `--from`, the draft id of an
unknown outcome of `drafts send`):

| package | killed | lived | not covered | timed out | efficacy | mutant coverage |
|---|---|---|---|---|---|---|
| `internal/protoncmd` | 81 | 0 | 0 | 0 | 100.00% | 100.00% |
| `internal/protonerr` | 37 | 0 | 0 | 0 | 100.00% | 100.00% |

None survived and none was left uncovered. Gremlins does not mutate string literals, so
two mutants it cannot make were made by hand: `--html=false` changed to `--html=true`
in the builder (six tests fail) and the draft id of the unknown outcome dropped
(three tests fail). The recorder's `--stage4` run is not part of this measure (as for
the other stages); `tools/fixturerecord/stage4_test.go` covers the exact command
sequence, that every draft is made and both replies read before the first send, a
failure at every step, an answer that is not the result of its command, and each gate
that stops the run before anything is sent.

The send tools through a draft (2026-11-26, the same gremlins v0.6.0 and flags, Go
1.27.4 (the version of `go.mod`), the release archive checked by SHA-256 as above) on the changed code. The
server's tool code is `internal/server` without `server.go` and `download.go`
(`-E 'server\.go$' -E 'download\.go$'`), that is `changes.go`, `drafts.go` and the new
`send.go`:

| package | killed | lived | not covered | timed out | efficacy | mutant coverage |
|---|---|---|---|---|---|---|
| `internal/server` (`changes.go`, `drafts.go`, `send.go`) | 71 | 0 | 0 | 0 | 100.00% | 100.00% |
| `internal/protonerr` | 37 | 0 | 0 | 0 | 100.00% | 100.00% |

None survived and none was left uncovered, so there is nothing to explain as
equivalent. `internal/protoncmd` was not changed. Gremlins does not mutate string
literals or remove calls, so four mutants were made by hand and each fails the tests
of the package: the address id not passed as `--from`, the read of the draft left out, the
sender and recipients returned with something added to the address, and the "nothing
was sent, the draft stays in Drafts" text dropped. The wording of the descriptions
(who a reply goes to, what to do after an unknown outcome) is checked by a test that
names each sentence.

The send path on the stage-4 recording of fifteen runs (2026-11-27, the same gremlins
v0.6.0 and flags, Go 1.27.4, the release archive checked by SHA-256 as above), with the
server's tool code limited to `send.go` (`-E 'server\.go$' -E 'download\.go$' -E
'changes\.go$' -E 'drafts\.go$'`): 24 killed, 0 lived, 0 not covered, 0 timed out
(all 24 are condition negations). Two mutants were made by hand in `send.go` and each
fails `TestAReplyToAPlusTagMessageLeavesFromTheAddressTheAddressIDNames`: the
`--from` left out of a reply (`spec.From = ""`) and the first address of the message's
`to` used as `--from` (`spec.From = parent.To[0]`; the `+tag` form for the recorded
`+tag` message). The raw output of the earlier run (2026-11-26) was not kept.

Stage 6, `drafts update` and the option that leaves the signature out (2026-11-28, the
same gremlins v0.6.0 and flags, Go 1.27.4, the release archive checked by SHA-256 as
above), `internal/protoncmd`: 124 killed, 0 lived, 2 not covered, 0 timed out, test
efficacy 100.00%, mutator coverage 98.41%. The two not covered are in `filters.go`
(lines 275 and 279, stage 5; nothing of stage 6 is uncovered). A first run left four mutants
alive, the `+` that adds the lengths of the five lists in `DraftUpdate`'s "names
nothing" check (they cancel out for one list at a time, so only two lists given
together show it); a test with each pair of neighbouring lists kills them. Gremlins
does not mutate string literals or remove calls, so eight mutants were made by hand and
each fails the tests of the package: `--html=false` changed to `--html=true` and left
out of the update with a body, `--no-signature=true` left out of `drafts create`, of
the reply draft and of the update, the refusal of `NoSignature` left out of `Send` and
of `Reply`, and the check of the full id left out of `DraftUpdate`. The recorder's
`--stage6` run is not part of this measure (as for the other stages);
`tools/fixturerecord/stage6_test.go` covers the exact command sequence and that no step
sends, a failure at every step, an answer that is not the result of its command, and each
read that must stop the run (a reply draft outside its thread or to someone outside the
account, a signature that is there or is not, a recipient list that was added to, an
attachment that stayed or did not arrive).

The `update_draft` tool and the `no_signature` option (2026-11-28, the same gremlins v0.6.0 and
flags, Go 1.27.4, the release archive checked by SHA-256 as above). Nothing in `internal/protoncmd`
changed, so its run above (stage 6) stands. `internal/protonerr` (`ParseDraftUpdated`): 39
killed, 0 lived, 0 not covered, 0 timed out, test efficacy 100.00%, mutator coverage 100.00%.
The server's tool code limited to `drafts.go` and `send.go` (`-E 'server\.go$' -E
'download\.go$' -E 'changes\.go$' -E 'filters\.go$'`): 37 killed, 0 lived, 0 not covered, 0 timed
out, 100.00% and 100.00%. Gremlins does not mutate struct fields, string literals or
annotations, so twelve mutants were made by hand and each fails a test: `NoSignature` left out
of `save_draft` and of the reply draft, passed by `reply_to_message`, `RemoveAttachments`, `Attachments` and
`From` left out of the update, the destructive hint of `update_draft` turned off, its open-world
hint turned on, the subject and the addresses left out of its answer, the id of the result not
compared with the draft's, and the result of a save (`saved`) accepted for an update. The thread
of a reply draft after a body-only update is not shown by the tool test: the recording keys a
read by its argument list, so the one read of the second reply draft is the later one, after
the subject was changed; the test shows that the update passes the body and nothing that could
move the draft, and the thread itself is the recording's own check (F15).

Stage 5 (2026-11-28, the same gremlins v0.6.0, Go 1.27.4) on the filter commands and the
filter tools:

| code | killed | lived | not covered | timed out | efficacy | mutant coverage |
|---|---|---|---|---|---|---|
| `internal/protoncmd` (all of it, 29 of the mutants are in `filters.go`; measured after the stage 6 commands were on `main`) | 126 | 0 | 0 | 0 | 100.00% | 100.00% |
| `internal/server`: `filters.go` (38) and `changes.go` (42), the other files of the package left out with `-E` | 80 | 0 | 0 | 0 | 100.00% | 100.00% |

The server run is `gremlins unleash ./internal/server -E 'download\.go' -E 'drafts\.go'
-E 'send\.go' -E 'server\.go' --timeout-coefficient 1000 --workers 2`. The
coefficient is 1000 and not 30 because the tests of that package take over a minute
and gremlins sets its timeout from the coverage run, which a cached test result makes
under a second: with 30, 35 of the 80 mutants were reported as timed out, which says
nothing about whether a test kills them. Cases of a `switch` with no tag were not
counted as covered, so the three checks of a condition's value in `filters.go`
(`conditionString`) are `if`s; that is also what removes the two mutants the stage 6
run above reports as not covered (lines 275 and 279).

## Tests waiting for a test account

The recording on the test account (`testdata/backend/v5.10.1/recorded/`, 11 runs, all
exit 0) settled what it could. What is left:

1. **Mostly done.** Every argument list of stage 1 was run on the real backend
   and answered with exit 0, so the flags are accepted and the shapes are the ones
   the tools expect. Not run: a list with `--from`, `--after`, `--before` or
   `--page`, and a list of a folder other than the inbox and `all`. The recorded
   folders list is empty; that the lists are not paginated by default is from the
   source (see "Facts found while building this").
2. Reading a message that answers an invitation does not change the calendar with
   `--dry-run`, and does without it (needs a second address). Not covered.
3. Whether `get` marks a message as read: not covered (every recorded message was
   unread when listed, but the list was not read again after a `get`). Whether a
   hint line goes to stderr in text mode (F1): not covered, because the recorder
   replaces the whole text output with the synthetic body.
4. Whether `--keyword` searches bodies without a separate index build: not
   covered. The one search recorded (`invoice`, unread, all folders) found
   nothing.
5. Downloads: one plain download of one attachment is recorded (exit 0, the file
   name). Not covered: a real " (2)" collision, a name with a slash, a directory
   that is a symlink. The server's own check of the returned name is tested on
   synthetic answers.
6. Exit 2 after a revoked session and exit 3 for a message id that does not exist,
   on the real API. Not covered; exit 2 with no session was recorded earlier.
7. The checks of the switch-over from the previous way of reading mail, on the
   maintainer's own account, by the maintainer.

Recorded on the test account (`testdata/backend/v5.10.1/recorded-stage2/`, 11 runs,
all exit 0, leak lint clean, by `fixturerecord --stage2`). Checks 8 and 9 below are
settled as far as the fixtures prove it; what they do not prove is in check 10.

8. **Settled:** all eleven argument lists, with `--no-input=true`, were accepted
   and exited 0, among them `send` and `reply` with `--body=-` and `trash` of three
   ids, with no `--yes`: none asked (F7). The output of each is the object of F8:
   `action`, `count`, `dry_run` (false), `kind`, `ids` and, for a send, `name`.
   Not shown by the fixtures: that the text on stdin arrived as the body (check 10).
9. **Settled:** a message in Sent was moved to `archive`, labelled and unlabelled
   (two messages), marked read and unread and trashed together with the two replies;
   a reply and a reply to everyone to it went out (each printed one new id). The
   ids stayed the same after the move: the commands after it, which name the same
   id, reached that message and printed that id back.
10. Not covered by the recorder: moving to a folder of the account's own (only
    `archive` is used; the argument `--into=<id>` of an own folder is built by the
    same builder as `--into=archive`; the server's tests read the recorded labels
    list, and use a synthetic folders list only where an own folder is needed, because
    the recorded one is empty), a change that reaches some of the ids (the shape of F8 with a
    lower `count` comes from the source and is tested on synthetic answers), the exit
    codes after a revoked session or a rate limit, a label name with a space or a
    slash, an attachment above the size limit, a send with `--from` of an address (stage 4 passes an address id to a reply draft; a send
    with a given address is only in the tests), a send that is cut off after the request went out (the unknown
    outcome comes from the source, F9), and that the text given on stdin is the
    body of the message that arrives (F6 is from the source; the recording does not
    keep what was delivered).

Recorded on the test account (`testdata/backend/v5.10.1/recorded-stage3/`, ten runs,
nine entries, since the read of the first reply draft after it was sent has the
argument list of the read before it; all exit 0, leak lint clean, the recorder's own
check of the conversation passed, reviewed by hand; by `fixturerecord --stage3`, see
[recording.md](recording.md)). Used by the tool tests in `internal/server/drafts_test.go`.

11. **Settled:** the argument lists of `drafts create`, `reply --draft` (also with
    `--everyone`) and `drafts send` are accepted with `--no-input=true` and no
    `--yes`, and exit 0: none asked. The output of each is the object of F8 with
    `kind` `draft` (`action` `created` or `saved`) or, for `drafts send`, `kind`
    `message` and the id of the draft.
12. **Settled by `conversation_id`, not by eye in the app** (F11): the sent message,
    the reply sent from the first reply draft and the reply-all draft report one
    `conversation_id`; the plain draft is a separate conversation. The recorder
    checked this before it sent the draft, and it was checked again, independently,
    with the pinned CLI on the account. What the Proton apps show (a thread of three
    entries with the draft inside it) was **not** looked at: it was not possible from
    where the recording ran. The fixtures hold the same placeholder for the message,
    the reply-all draft and the sent reply (one read of the first reply draft is kept,
    the one after the send).
13. **Partly settled:** the message, both reply drafts and the plain draft carry the
    attachment (checked with the pinned CLI on the account, not by the fixtures,
    which keep no attachment path). Not shown by the fixtures: that the text on stdin
    is the body of the draft that is made (as for check 10). Not covered: a draft with
    `--from`, with Cc or Bcc, or edited in an app before `drafts send`.
14. **Settled** (`testdata/backend/v5.10.1/recorded-stage4/`, fifteen runs, all exit 0, leak
    lint clean, by `fixturerecord --stage4 --plus-parent`, see [recording.md](recording.md)): the
    argument lists of a reply draft with no sender, a reply draft with
    `--from=<address id>` (the `address_id` of the message, here `id-1`), both with
    `--html=false`, and of a send through `drafts create` and `drafts send` are accepted
    and exit 0, and the reply drafts of a message whose `Reply-To` is not its sender
    are to the `Reply-To` address (F14); the reply drafts and the plain draft were read
    back with `messages get` before they were sent, and the tests use those recorded
    reads as they are. A message that arrived on a `+tag` form has a reply draft made
    with `--from=<address id>`, which is from the address that id names in the recorded
    address list and not from the `+tag` form. The parent message was sent from another
    mail client, because `proton-cli` cannot set a `Reply-To`. Not covered: the
    backend's own choice of sender for a reply with no `--from` to a message that
    arrived on a `+tag` form (`messages get` does not print `X-Original-To`, and no such
    reply was recorded; it comes from the source, F14), a reply to a message from Sent,
    and `--everyone` on a reply with a `Reply-To`.

## Private backend directory (2026-12-11)

The server runs the backend in a directory of its own, so that no other Proton
install and none of the user's settings can change the backend or its session.

- **Only the directory variables are replaced.** The backend derives its
  configuration and session directory from `os.UserConfigDir()`. The server sets
  `HOME` and `XDG_CONFIG_HOME` (Unix) or `APPDATA` (Windows) to
  `<state directory>/backend-home` (mode `0700`, created at start) and passes the
  rest of its environment on unchanged, so proxy and certificate settings still work.
- **`PROTON_*` is stripped.** The backend reads its settings (API URL, profile,
  confirmation policy) from such variables; none reaches it.
- **`login` and `logout` are the server's.** `proton-mail-mcp login|logout
  [--profile NAME] [--state-dir DIR]` run the backend's `account login` or `account
  logout` in the same environment, in the user's terminal; the server still never
  sees a password. A session made by running the backend directly is not the one the
  server uses.
- **`--state-dir`.** An absolute path; the default is `$XDG_STATE_HOME/proton-mail-mcp`,
  else `~/.local/state/proton-mail-mcp`, and `%LOCALAPPDATA%\proton-mail-mcp` on
  Windows. An MCP client may start the server with a different environment than the
  terminal used to sign in, so the flag lets all three commands name one place; the
  server prints the directory it uses and names it in its "sign in again" advice.
- **Sign in again, no migration.** The upgrade from 0.1.0 (v0.2.0) asks the user to
  sign in again; moving `sessions/NAME.json` by hand is documented as the
  alternative. No automatic migration: the server would have to find and read another
  program's session file, and a copy would leave two live sessions.
