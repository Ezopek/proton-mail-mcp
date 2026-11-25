# Recording fixtures

`tools/fixturerecord` records sanitised responses of the pinned `proton`
executable for the tests. Its output holds no real address, name, subject, body,
identifier or token; it is meant to be committed. It is run by the person who
owns a **dedicated test account**, never on a personal account.

## What you need

- Linux, Go 1.27.3 and a checkout of this repository on the branch you were
  asked to use.
- The pinned backend, fetched and checked: `go run ./tools/backendfetch --target .`
  (installs `backend/proton`).
- A profile of the test account that is already signed in:
  `backend/proton account login --profile NAME` (you type the password; the tool
  never asks for it, reads it or stores it).
- A mailbox whose **five newest inbox messages** (the ones the list returns) include
  an HTML message among the **first three** and a message with a non-inline
  attachment. The attachment may be on the fourth or fifth message: a message past
  the first three is read only while no attachment has been found and the list says
  it has one, so an HTML message there may be skipped and its text read not
  recorded. The download is of the first non-inline attachment found. For a non-empty search it
  needs an unread message matching `invoice`. A reply to an invitation makes the
  recording more complete.

## The command

```sh
go run ./tools/fixturerecord --out recorded NAME
```

`NAME` is the profile. `--backend PATH` names another location of the executable
(default `backend/proton`); `--out DIR` the output directory (default `recorded`).

It first checks that the executable is the locked one, then runs only commands of
the command map, built by `internal/protoncmd`. This default run uses the read
commands (stage 1); `--stage2` is a different run, described [below](#stage-2-sending-and-changing-messages):

- the three settings lists (folders, labels, addresses);
- a list of the inbox (5 messages) and a search (`--keyword=invoice` in all folders,
  unread, 5 messages);
- for the first three listed messages, and for a later listed one that says it has
  an attachment while none has been found: `messages get`, always with
  `--dry-run=true`, and, for an HTML one, the second read as text;
- the download of the first non-inline attachment found among the listed
  messages, into a temporary directory that is removed afterwards, never into a directory of the account.

This default run does not send, move, delete, change settings or touch calendars, contacts or
Drive. If any run fails (not signed in, a network error, an unexpected shape),
nothing is written.

## What it writes

`recorded/fixtures/`: `manifest.json` and one file per output. Every response is
scrubbed in memory before it is kept: identifiers, addresses, names, subjects,
file names and tokens become numbered placeholders (`id-1`, `name-2`,
`user-1@example.test`) that do not depend on the original value, so nobody can
compute the placeholder of a guessed value; the same value keeps the same number
within one recording, and a second recording may number things differently. Every
message body, in JSON or read as text, becomes one fixed synthetic text. The leak
lint then runs over what was written; if it finds anything, the directory is
deleted. The program prints which commands ran and how many runs were kept, never
what was read.

Numbers are replaced by key, and the lint recognises the replacements by their
shape:

| field | becomes |
|---|---|
| `time`, `expires` | a time inside a fixed window (more than 1,000,000,000 and less than 1,033,554,432, in the year 2001), in the real order, and the same for the same real time everywhere in one recording |
| `size` (messages and attachments) | `1024` |
| `total` | the `count` of the same object |
| `has_more` | `false` |

Everything else that comes from the mailbox is kept, for these reasons:

| field | why it stays |
|---|---|
| `count`, `page`, `page_size`, `limited` | the request or its direct effect (a page of at most five) |
| `skipped` | how many rows the backend could not show; a small count that names nothing |
| `unread` | one read-flag of one message |
| `num_attachments` | a small count; the recorder needs it to find the download |
| `type`, `status`, `order`, `send`, `receive`, `has_keys`, `end_to_end`, `notify` | Proton's constants and switches of the account's own addresses and folders; they identify nothing |
| `dmarc_failed`, `marked_legitimate`, `phishing`, `suspicious`, `receipt_requested`, `receipt_sent`, `receipt_due`, `links_cleaned` | verdicts and flags, a bit each (`links_cleaned` a small count) |
| `dry_run`, `action`, `kind` | what the run did, fixed words of the backend (`kind` is a noun the backend's source writes literally for every command of the map, as `message` or `attachment`) |
| `mime_type`, `disposition`, `color` | the sort of a part, a label colour from Proton's palette |
| `DisplaySenderImage`, `IsProton`, `IsSimpleLogin` (in the raw map of a sender or recipient) | a flag of one bit each, `0` or `1` (`true` or `false` is also taken); it says what kind of address this is, not whose. Any other number under these keys stops the recording |
| label ids shorter than three characters (`"0"`, `"5"`, `"15"`) | Proton's fixed system labels; every longer id is a placeholder |

`signature` of a message is one of four words (`verified`, `unsigned`,
`unverified`, `invalid`); it is scrubbed like any other value under its key, as a
name. A number under any key not in these tables stops the recording (naming the
key, which is a field name of the backend and never mailbox data) and nothing is
kept.

## Every key of `messages get`

The JSON of `messages get` is the `Full` message of the pinned v5.6.0
(`internal/service/mail/mail.go`) and nothing else: the CLI prints that struct, with
a `skipped` count added when rows could not be read. The sender and the
recipients are not typed there: `from` is Proton's raw map and `to`, `cc` and `bcc`
are lists of such maps, so their keys come from Proton's API. Every string under any
key is scrubbed (a key not known to name an identifier, a secret or a plain word is
a name), every number or bool under a key in the tables above is replaced or kept
as they say, and a number under any other key stops the recording.

| key | what is done |
|---|---|
| `id`, `conversation_id`, `address_id`, attachment `id`, `ContactID` | ids: placeholders |
| `subject`, attachment `name`, `Name`, `Group` | names: placeholders. An empty `Group` stays empty |
| `Address` | an address: a placeholder on the reserved host |
| `BimiSelector` | a DNS selector of the sender's domain: a name placeholder when it holds text; `null` stays `null` |
| `body` | the one synthetic body |
| `signature`, `mime_type`, `disposition` | as above |
| `time`, `expires`, attachment `size` | the clock and the constant size (see the first table) |
| `dmarc_failed`, `marked_legitimate`, `phishing`, `suspicious`, `receipt_requested`, `receipt_sent`, `receipt_due`, `links_cleaned`, `skipped` | kept (second table) |
| `DisplaySenderImage`, `IsProton`, `IsSimpleLogin` | kept as one-bit flags (second table) |

The same checks hold for the other two reads of stage 1. The HTML message read as
text is plain text and is replaced whole by the synthetic body. The download of an
attachment prints `action`, `count`, `dry_run` and `name` (and `kind`, `ids` and
`skipped` when several are downloaded, which the recorder never does); `name` is the
file name, a placeholder.

These fields exist in the backend's own data for a message but are **not** printed
by `messages get` in v5.6.0, so no rule is needed for them (`Full` and
`Attachment` have no such key, or the key is excluded from the JSON):

| field of the backend | why it cannot appear |
|---|---|
| `reply_to` (`ReplyTos`) | read from the API but not copied into `Full` |
| the raw header block and the parsed headers, `Headers` of an attachment | read from the API but not copied into `Full` or `Attachment` |
| `Flags`, `ExternalID`, `ExpirationTime`, `UnsubscribeMethods` | read from the API; `Full` carries only the verdicts and receipt flags made from `Flags`, and `expires` |
| `ContentID` and `KeyPackets` of an attachment | not copied into `Attachment`; `KeyPackets` is marked `json:"-"` |
| `ExpiryByRetention` | marked `json:"-"` |

If a later version of the backend prints another number, the recording stops at it
(naming the key) and the key gets a rule here and in `internal/fixtures/numbers.go`.

## Handing it over

1. Look at the output once (`cat recorded/fixtures/*` or an editor). If anything in it is real, delete the directory and tell the maintainer
   what the scrubber missed; do not edit it by hand.
2. Copy `recorded/` to `testdata/backend/v5.6.0/recorded/` (use the tag of the
   pinned version), commit it on a branch named `<ISSUE-ID>-recorded-fixtures` and
   open a pull request, or give the maintainer the `recorded/fixtures` directory.
3. `go test ./...` runs the leak lint over it as it does over every committed
   fixture set.

The recording of the backend's answers with no session (and of the help texts) needs
no account: `scripts/capture-help.sh backend/proton testdata/backend/v5.6.0`. It runs
one argument list of every command of the map, the stage-2 ones included (with a
file to attach and a body on stdin), and the backend answers each with exit 2.

## Stage 2: sending and changing messages

`--stage2` records the commands that send mail and change messages. **It sends
three messages and changes messages in the mailbox**, so read this before you run
it. Run it only on a dedicated test account, signed in to a profile, never on a
personal account.

### What it needs

- Everything in "What you need" above, except the messages: this run reads none
  of the mailbox's messages.
- **One label of the account's own.** The run attaches a label and detaches it
  again. It never creates one (that command is not in the command map), so a
  label has to be created in the mail app before the run: the test account that
  the stage-2 set was recorded on had none. It takes the
  first label of `settings labels list`, or the one named by `--label NAME` (a name
  or an id); if the account has none, or not that one, it stops before it sends
  anything.
- An address that can send; it is the first enabled address of `settings addresses
  list` that can send, in the order the backend lists them (normally the primary
  one). The run sends to that same address and to nobody else.
- No confirmation policy of your own that makes the backend ask or refuse (a
  `PROTON_CONFIRM` or a `confirm:` entry in the config file that covers mutations or
  `mail`): the run never answers a question for you, so such a policy stops it at the
  first change.

### The command

```sh
go run ./tools/fixturerecord --stage2 --out recorded-stage2 NAME
go run ./tools/fixturerecord --stage2 --label Accounting --out recorded-stage2 NAME
```

It prints the subject of its messages first, `fixturerecord ` and twelve
random hexadecimal digits, new for every run. They are made up by the program and
say nothing about the account; they are what you search for to find what a run left.

### What it does to the account, in order

1. Reads the account's addresses and labels. Nothing is changed.
2. **Sends** one message from the account to its own address: that subject, one
   fixed line as the body (given to the backend on its standard input) and one
   attachment, `fixturerecord-attachment.txt`, a file of one line that the run creates
   in a temporary directory of its own and deletes at the end.
3. **Replies** to that message (the copy in Sent), with a fixed line and the same
   attachment, and **replies to everyone** the same way. The replies go to the
   account's own address again.
4. On the three messages it made (named by the ids that the three runs above printed,
   never found by a search): moves the first to Archive; attaches the label to the
   first two and detaches it again; marks the first read, then unread; and moves all
   three to the trash.

That is eleven runs of the backend in all, every one built by `internal/protoncmd`.
It lists no mailbox, searches for nothing, reads no message, uses no filter, no
`--all`, no `--yes`, and never deletes anything for good: there is no such
command in the map. A test checks that every change names only ids its own runs
printed.

### What it leaves on the account

- **Three messages in the trash.** Proton keeps a message that an account sends
  to itself as one copy, in Sent, so nothing arrives in the inbox. The run's
  three messages (the send and the two replies) all end in the trash, where Proton
  empties them on its own schedule.
- The label and the folder Archive are unchanged. The label is the one that had
  to be created before the run.

### If a step fails

Nothing is written to `--out`: the output is scrubbed, linted and written only when
all eleven runs have succeeded and each change reached exactly the messages it
named. **The account is not rolled back**: whatever was sent or changed before the
failure stays. The subject printed at the start lets you find it. A send or a reply
that fails after the request went out says that the message may have been sent;
look in Sent before you run again, or the account gets more mail. Not signed in,
a policy that asks, a missing label and a network error are all such failures.

### What it writes

`recorded-stage2/fixtures`, as in the default run: the same scrubber and the same
leak lint, and every answer is replaced the same way (identifiers, the subject, the
label's name and the address become numbered placeholders that do not depend on the
original value). What each of the eight changing commands prints is one object,
`{"action","count","dry_run","kind","ids","name"}`: `action` and `kind` are kept (fixed
words of the backend, like `action` of a download), `count` and `dry_run` are kept
(the request and its direct effect), `ids` are placeholders and `name` (the subject)
is a placeholder. A number under any key not in the tables above still stops the
recording. The path of the attachment is not recorded: `--attach` is, like
`--profile` and `--dest-dir`, a flag that is left out of the key of a fixture, and
the bodies are never in an argument list.

So the argument list of `send` and of `reply` in `manifest.json` shows no
`--attach` and no `--from`, for two different reasons. `--attach` was passed (the
run attaches its one-line file to all three messages) and is left out of the key
because it is volatile. `--from` was never passed: the run gives no sender, so
the backend sends from the account's primary address, the same address the
messages are sent to. A test that passes `from` to the tools therefore cannot look
its argument list up in this set and answers it with a synthetic run.

Hand it over as the default run is: copy `recorded-stage2/` to
`testdata/backend/v5.6.0/recorded-stage2/`, commit it on a branch named
`<ISSUE-ID>-recorded-stage2-fixtures` and open a pull request.
