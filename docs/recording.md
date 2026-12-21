# Recording fixtures

`tools/fixturerecord` records sanitised responses of the pinned `proton`
executable for the tests. Its output holds no real address, name, subject, body,
identifier or token; it is meant to be committed. It is run by the person who
owns a **dedicated test account**, never on a personal account.

The recordings under `testdata/backend/v5.10.1/recorded*` were made with v5.6.0 and carried over, because the mail JSON shapes the server reads did not change in v5.8.0, v5.8.1, v5.9.0, v5.10.0 and v5.10.1.

## What you need

- Linux, Go 1.27.3 and a checkout of this repository on the branch you were
  asked to use.
- The pinned backend, fetched and checked: `go run ./tools/backendfetch --target .`
  (installs `backend/proton`).
- A profile of the test account that is already signed in:
  `proton-mail-mcp login --profile NAME` (pass the same `--state-dir` to `fixturerecord` when you gave one) (you type the password; the tool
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
commands (stage 1); `--stage2`, `--stage3`, `--stage4` and `--stage5` are different runs, described [below](#stage-2-sending-and-changing-messages), [further on](#stage-3-drafts-and-threaded-replies), [then](#stage-4-send-and-reply-through-a-draft) and [last](#stage-5-mail-filters):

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

The name of a label is replaced wherever it is found when it is three bytes or
longer: the recorder learns it and replaces it in every text of one record
(`minLearned` in `internal/fixtures/scrub.go`, because a shorter value would mask
ordinary words). A name of one or two bytes is not learned, so it is replaced only where a key
marks it: the value of a `--label=` argument, and in the same way the value of
`--name=` (a filter's name), of `--into=` (a folder; the four system folders `inbox`,
`archive`, `spam` and `trash` are public words and stay) and the value part of an
`--if=` condition (after the field, the `not` if there is one, and the comparator), whatever its length and whatever it
is made of) and any JSON string under a key other than the few plain ones (`action`,
`kind`, `color`, `mime_type`, `disposition`), where the label's name is replaced as a
name. The same one or two bytes in an argument of another flag or in free text are
not replaced as that label's name.
A name that a JSON string spells with escapes (`&`, `<`
and `>` as `\u0026`, `\u003c`, `\u003e`, `"` as `\"`, `\` as `\\`) is learned in both
spellings and has one placeholder in all of them.

Everything else that comes from the mailbox is kept, for these reasons:

| field | why it stays |
|---|---|
| `count`, `page`, `page_size`, `limited` | the request or its direct effect (a page of at most five) |
| `skipped` | how many rows the backend could not show; a small count that names nothing |
| `unread` | one read-flag of one message |
| `num_attachments` | a small count; the recorder needs it to find the download |
| `type`, `status`, `order`, `send`, `receive`, `has_keys`, `end_to_end`, `notify` | Proton's constants and switches of the account's own addresses and folders; they identify nothing |
| `version` (of a filter) | the Sieve dialect the backend writes (always `2`); it identifies nothing |
| `field`, `comparator` (of a condition of a filter) | the words of the filter grammar (`subject`, `contains`, ...): structure, with no value of the account in them |
| `dmarc_failed`, `marked_legitimate`, `phishing`, `suspicious`, `receipt_requested`, `receipt_sent`, `receipt_due`, `links_cleaned` | verdicts and flags, a bit each (`links_cleaned` a small count) |
| `dry_run`, `action`, `kind` | what the run did, fixed words of the backend (`kind` is a noun the backend's source writes literally for every command of the map, as `message` or `attachment`) |
| `mime_type`, `disposition`, `color` | the sort of a part, a label colour from Proton's palette |
| `DisplaySenderImage`, `IsProton`, `IsSimpleLogin` (in the raw map of a sender or recipient) | a flag of one bit each, `0` or `1` (`true` or `false` is also taken); it says what kind of address this is, not whose. Any other number under these keys stops the recording |
| label ids of one or two digits (`"0"`, `"5"`, `"15"`) | Proton's fixed system labels; every other id, and any short value that is not only digits, is a placeholder |

`signature` of a message is one of four words (`verified`, `unsigned`,
`unverified`, `invalid`); it is scrubbed like any other value under its key, as a
name. A number under any key not in these tables stops the recording (naming the
key, which is a field name of the backend and never mailbox data) and nothing is
kept.

## Every key of `messages get`

The JSON of `messages get` is the `Full` message of the recorded v5.6.0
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
2. Copy `recorded/` to `testdata/backend/v5.10.1/recorded/` (use the tag of the
   pinned version; `/recorded/` itself is in `.gitignore`, so a recording is never
   committed by accident), commit it on a branch named `<ISSUE-ID>-recorded-fixtures` and
   open a pull request, or give the maintainer the `recorded/fixtures` directory.
3. `go test ./...` runs the leak lint over it as it does over every committed
   fixture set.

The recording of the backend's answers with no session (and of the help texts) needs
no account: `scripts/capture-help.sh backend/proton testdata/backend/v5.10.1`. It runs
one argument list of every command of the map, the stage-2 ones and the eight filter
commands included (with a file to attach and a body on stdin where one is read), and the
backend answers each with exit 2.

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
  anything. The run passes the label to the backend by its **id**
  (`--label=<id>`), as the server does, and the recording shows the placeholder of
  that id (`--label=id-N`, the one the labels list has), not a name.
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
messages are sent to. A test that passes `from` to a tool therefore cannot look
its argument list up in this set and answers it with a synthetic run. The tools no
longer start the three runs that send (`messages send` and the two `messages reply`):
they send through a draft, which is what stage 4 records. The recorder still makes
them, and the tests of the other eight runs use this set.

Hand it over as the default run is: copy `recorded-stage2/` to
`testdata/backend/v5.10.1/recorded-stage2/`, commit it on a branch named
`<ISSUE-ID>-recorded-stage2-fixtures` and open a pull request.

## Stage 3: drafts and threaded replies

`--stage3` records the commands for drafts. **It sends two messages and leaves
drafts in the account's Drafts folder that nothing here can delete**, so read this
before you run it. Run it only on a dedicated test account, signed in to a profile,
never on a personal account.

### What it needs

- Everything in "What you need" above, except the messages: this run reads only
  the messages it makes.
- An address that can send: the first enabled address of `settings addresses list`
  that can send (normally the primary one). The run sends to that same address and
  to nobody else.
- No confirmation policy of your own that makes the backend ask or refuse (a
  `PROTON_CONFIRM` or a `confirm:` entry in the config file that covers mutations or
  `mail`): the run never answers a question for you.
- A label is not needed; this run does not use one.

### The command

```sh
go run ./tools/fixturerecord --stage3 --out recorded-stage3 NAME
```

It prints the subject of its messages first, `fixturerecord ` and twelve random
hexadecimal digits, new for every run; search for them to find what it made.
`--stage3` cannot be combined with `--stage2`, `--offline` or `--label`.

### What it does to the account, in order

Ten runs of the backend, each built by `internal/protoncmd`, and every id it acts on
is one its own runs printed:

1. Reads the account's addresses. Nothing is changed.
2. **Saves a draft** (`drafts create`) to the account's own address, with the
   subject followed by ` draft`, one fixed line as its body (given on standard
   input) and one attachment, `fixturerecord-attachment.txt`, a file of one line
   that the run creates in a temporary directory of its own and deletes at the end.
3. **Sends** one message from the account to its own address (`messages send`):
   the subject, a fixed line and the same attachment.
4. **Saves a reply to it as a draft** (`messages reply --draft`) with a fixed line
   and the attachment, and **saves a second one that replies to everyone**.
5. **Reads** the sent message and both reply drafts (`messages get`, always with
   `--dry-run=true`) and compares their `conversation_id`. If the three are not one
   conversation, or a read shows none, the run stops here: **nothing more is sent**.
6. **Sends the first reply draft** (`drafts send`), which has to print the id of the
   draft it was given.
7. **Reads it again**, which has to be in the same conversation as the message it
   answers.

Nothing is moved, labelled, marked or trashed. There is no `--yes`, no schedule, no
filter and no delete in any of the runs.

### What it leaves on the account

Nothing it makes can be deleted by it: there is no delete in the command map.

- **In Drafts, two drafts:** the one saved in step 2 (not a reply to anything) and
  the second reply draft of step 4 (the reply to everyone), which stays a draft in
  the conversation of the first message.
- **In Sent, two messages:** the one of step 3 and the reply of step 6, which was
  the first reply draft; sending moves a draft out of Drafts. Proton keeps a message
  an account sends to itself as one copy, in Sent, so nothing arrives in the inbox.
- Nothing in the trash, no label and no folder changed.

Delete the two drafts and the two messages in the mail app when you are done, if you
want the account as it was; they carry the subject printed at the start.

### What to check by eye in the Proton app

The `conversation_id` the run compares is what the backend reports; the app is the
place to see that the thread is a thread, before you hand the fixtures over:

- Open the message in Sent with the printed subject. Its conversation shows **three**
  entries: that message, the reply that was sent, and the reply to everyone **as a
  draft inside the same conversation**, not a separate item.
- In Drafts, the standalone draft is there with the attachment and is not in that
  conversation; the reply draft in the conversation has the attachment too.
- The sent reply has the original quoted below its text and its subject starts with
  `Re:`.

If a reply draft is a separate conversation in the app, even though the run
succeeded, do not hand the fixtures over; say what you saw.

### If a step fails

Nothing is written to `--out`: the output is scrubbed, linted and written only when
all ten runs have succeeded. **The account is not rolled back**: whatever was saved or
sent before the failure stays. The run stops at the first failure and runs nothing
after it. A send (step 3) or a send of a draft (step 6) that fails after the request
went out says that the message may have been sent: look in Sent before you run again
(and in Drafts: a draft that was not sent is still there). A save that fails can
still have left a draft, with some of its attachments or none (F12 in
[decisions.md](decisions.md)); look in Drafts.

### What it writes

`recorded-stage3/fixtures`, as in the other runs: the same scrubber and leak lint,
and every identifier (a draft's, a message's, a conversation's), the subject, the
address and the file name becomes a numbered placeholder that does not depend on the
original value. The same conversation keeps the same placeholder wherever it is read,
so a fixture shows that the sent message, the reply draft and the sent reply are one
conversation: the `conversation_id` placeholder of those reads is the same and is not
the placeholder of any message. What `drafts create` and `reply --draft` print is
`{"action","count","dry_run","kind","ids","name"}` with `action` `created` or `saved`,
`kind` `draft`; `drafts send` prints `action` `sent`, `kind` `message` and the id of the
draft. The recording holds nine entries, not ten: a fixture is keyed by its argument
list, and the read of the first reply draft after it was sent has the list of the read
before it, so it replaces it. What is kept is the read of the sent reply, in its
conversation, and the read of the reply to everyone, which stayed a draft in the
same conversation (the check before the send was made in memory).

Hand it over as the other runs are: copy `recorded-stage3/` to
`testdata/backend/v5.10.1/recorded-stage3/`, commit it on a branch named
`<ISSUE-ID>-recorded-stage3-fixtures` and push the branch. Do not open a pull
request: the next pull request takes the commit in.

## Stage 4: send and reply through a draft

`--stage4` records the path the send and reply tools take: a message sent through a
draft, and a reply made as a draft, read and then sent from it. **It sends three
messages, all to the account's own addresses** (four with `--plus-parent`, below), and
it needs a message in the mailbox that you prepare first (two with `--plus-parent`). Run it only on a dedicated test account, signed in to a
profile, never on a personal account.

### What the mailbox must contain beforehand

One **received** message whose `Reply-To` is not its `From`:

- It comes from outside the account: its sender is not one of the account's own
  addresses (a reply to a message the account sent goes to that message's
  recipients and ignores `Reply-To`, so it would not show anything).
- Its `Reply-To` is **one of the account's own addresses** (the run refuses to send
  to any other, whatever the message says), so the replies of the run come back to
  the account and to nobody else.
- It arrived on an address of the account that can send, itself and not a `+tag`
  form of it: the run checks the sender of the reply drafts against that address.

**The message has to come from a mail client that sets `Reply-To`, because `proton-cli`
cannot:** `messages send` and `drafts create` have no flag for it, and the account's own
tools would give a message with none. To get one on a test account, send it from another
mailbox you control with a mail client or a command line mail tool that can set the
`Reply-To` header, to the account's address, with `Reply-To` set to the account's own
address. The app of
the account is not needed for this and is not used by the run. Wait until it is in
the inbox. Then read its id; the recorded commands are the person's own to run, for
example `backend/proton mail messages list --profile NAME --limit 5 --output json`,
where `id` is the one that is wanted (a full id, not a subject: the run refuses
anything else before it runs anything).

The run cannot read `Reply-To` itself (`messages get` does not print it); it shows
it by the draft: the reply draft of a message with a `Reply-To` is to that address, and
one of a message without it is to the sender, which the run does not send.

### A second message, for the `+tag` address (optional, `--plus-parent`)

The audit requirement is that a reply to a message that arrived on a `+tag` form of an
address leaves from the address itself (the `address_id` of the message), never from the
`+tag` form. Without `--from` the pinned backend takes the sender from the
`X-Original-To` header of the parent and, for a `+tag` form, leaves from that form; with
`--from=<address id>` it leaves from the address. A run with a second message shows that
by the read of the reply draft. Prepare it on the **test account only, never a personal
account**:

- A **received** message, from outside the account (its sender is not one of the
  account's own addresses), sent to the account's address **with a `+tag` in the local
  part** (for example `name+tag@example.org` for the account address `name@example.org`),
  in the `To` header, not in `Cc` or `Bcc`. Proton delivers it to `name@example.org`;
  the run reads `address_id` and `to` of the message and refuses it unless `address_id`
  is that of an enabled address that can send and `to` has a `+tag` form of it.
- Its `Reply-To` is one of the account's own addresses, as for the first message, for the
  same reason (the run sends only to the account's own addresses). It is **the address
  itself, not a `+tag` form**: a `+tag` form is not one of the account's addresses, and
  the run stops before it sends.
- It is not the message named by `--parent`, which must **not** have arrived on a
  `+tag` form.

Read its id as for the first message and give it as `--plus-parent`.

### The command

```sh
go run ./tools/fixturerecord --stage4 --parent ID --plus-parent PLUSID --out recorded-stage4 NAME
```

`ID` is the full id of that message and `PLUSID` the full id of the `+tag` message
(`--plus-parent` is optional: without it the run does not touch a `+tag` message and
does eleven runs). It prints the subject of the plain message first, `fixturerecord ` and twelve random hexadecimal digits. `--stage4` cannot be
combined with `--stage2`, `--stage3`, `--offline` or `--label`, and needs `--parent`
(which nothing else takes); `--plus-parent` is only for `--stage4`.

### What it does to the account, in order

Eleven runs of the backend, fifteen with `--plus-parent`, each built by
`internal/protoncmd`; it acts only on the messages you named and on the drafts its own
runs printed:

1. Reads the account's addresses, then the message you named (`messages get`, always
   with `--dry-run=true`). It stops, having made nothing, unless the message is
   from an address that is not the account's own and carries the id of an enabled
   address of the account that can send. With `--plus-parent` it reads the `+tag`
   message the same way and stops, having made nothing, unless `to` of it has a
   `+tag` form of the address its `address_id` names.
2. **Saves a reply draft** with no sender given (`messages reply --draft=true
   --html=false`, a fixed line on standard input).
3. **Saves a second reply draft** with `--from=<the id of the address the message
   arrived on>`, the `address_id` of the message, and `--html=false`.
4. **Saves a plain draft** (`drafts create`) to the address the message arrived on,
   with the subject followed by ` draft` and a fixed line.
   With `--plus-parent`: **saves a fourth draft**, a reply to the `+tag` message with
   `--from=<its address_id>` and `--html=false`. It has no sender-less twin: that
   reply would leave from the `+tag` form.
5. **Reads the drafts** (`messages get`), the two replies and the plain draft, and with
   `--plus-parent` the fourth. **Nothing has been sent so far.** It stops, sending
   nothing, unless each draft is to the account's own addresses and to no one else
   (also in Cc and Bcc) and has a recipient, and each reply is from the address its
   message arrived on; the reply to the `+tag` message has to be from that address and
   not from the `+tag` form. A message with no `Reply-To` of another address makes its
   reply draft go to its sender, which fails here.
6. **Sends the drafts** (`drafts send`), the first reply, the second reply, the plain
   draft and with `--plus-parent` the reply to the `+tag` message, each of which has to
   print the id of the draft it was given.

There is no `--yes`, no schedule, no filter, no delete and no attachment in any of
the runs, and a body is only ever on standard input.

### What it leaves on the account

Nothing it makes can be deleted by it: there is no delete in the command map.

- **In Sent, three messages:** the two replies (subject `Re:` and the subject of
  the message you named, plain text, the original quoted below the text, one from the
  address id and one without) and the plain message (the subject printed at the
  start, followed by ` draft`). With `--plus-parent` a **fourth**: the reply to the
  `+tag` message (`Re:` and its subject, from the address id). Sending moves a draft
  out of Drafts, and Proton keeps a message an account sends to itself as one copy, in
  Sent.
- **In Drafts, nothing** when the run succeeded. If it stopped before step 6, the
  drafts it had made are there.
- The messages you named are **marked as replied to**, as any reply does; they are not
  moved, labelled, marked read or trashed by the run.

Delete the three messages (four) in the mail app when you are done, if you want the
account as it was; the replies carry the subject of the message they answer.

### If a step fails

Nothing is written to `--out`: the output is scrubbed, linted and written only when
all the runs have succeeded. **The account is not rolled back**; the run stops at the
first failure and runs nothing after it. A send of a draft that fails after the request
went out says the message **may have been sent** and names the draft: look in Sent
before you run again, and in Drafts (a failed `drafts send` keeps the draft, F12 in
[decisions.md](decisions.md), so a draft that is still there was not sent). A save
that fails can still have left a draft whose id was not printed; look in
Drafts.

### What it writes

`recorded-stage4/fixtures`, as in the other runs: the same scrubber and leak lint, and
every identifier, the subject, the addresses and the file names become numbered
placeholders that do not depend on the original value. Eleven entries (fifteen with
`--plus-parent`), all different (each argument list differs: the drafts have different
ids, the replies differ by `--from`), and no read after a send, so each read of a draft
is the one made before it was sent. The reads of the reply drafts show the recipient: a
placeholder of the account's own address that is **not** the placeholder of the sender
of the message you named, whose read is recorded too. With `--plus-parent`, the read of
the `+tag` message has a placeholder in `to` that is **not** the one of `from` in the
read of the reply draft to it: the draft is from the address and not from the `+tag`
form. That is what to check before you hand the fixtures over, and that every
`reply --draft` entry has `--html=false`.

Hand it over as the other runs are: copy `recorded-stage4/` to
`testdata/backend/v5.10.1/recorded-stage4/`, commit it on a branch named
`<ISSUE-ID>-recorded-stage4-fixtures` and push the branch. Do not open a pull request:
the next pull request takes the commit in.

## Stage 5: mail filters

`--stage5` records the commands the filter tools take: `list`, `get`, `create`, `update`,
`enable`, `disable`, `reorder` and `apply` of `settings filters`. It is also the live
acceptance of the stage on the test account. **It makes two filters on the account and
sends one message, to the account's own address.** Run it only on a dedicated test
account, signed in to a profile, never on a personal account.

### What the account must have beforehand

- **A folder of its own.** Create it in the mail app before the run, at the top level (a
  folder inside another folder is named by a path, which the run does not handle). The
  run takes the first folder of `settings folders list`, or the one named by
  `--folder NAME` (a name or an id). The test account that the earlier sets were
  recorded on had none, so there is one to make.
- **A label of its own**, the same as for stage 2: the first of `settings labels list`, or
  the one named by `--label NAME`. The run never makes a folder or a label (those
  commands are not in the command map); with none it stops before it changes anything.
  Give the folder and the label names of at least three characters that are not only
  digits: a one or two digit value under `labels` of a rule reads as a system id and is
  kept.
- **A plan that lets two filters be enabled at once.** When Proton will not have
  another filter running, `create` leaves the new filter **disabled** and fails, and the
  run stops there, with its first filter on the account.
- Ideally **no other filter**: the run prints how many there are before it begins. Other
  filters are not touched, but `reorder` puts the run's two before them.
- An address that can send (the first enabled one that can send is used), and no
  confirmation policy of your own that makes the backend ask or refuse, as for stage 2.

The folder and the label are passed to the backend **by name**, which is what its
`--into` and `--label` take: it writes the name into the filter's script as it is and does
not look an id up. The run reads the folder's and the label's ids from the lists, to see
the effect on the message by id.

### The command

```sh
go run ./tools/fixturerecord --stage5 --out recorded-stage5 NAME
go run ./tools/fixturerecord --stage5 --folder "Own folder" --label "Own label" --out recorded-stage5 NAME
```

It prints the subject of its message first, `fixturerecord ` and twelve random
hexadecimal digits, new for every run. That token is also what the first filter looks for.

### What it does to the account, in order

1. Lists the filters (a read). Then reads the account's addresses, folders and labels.
2. **Creates the first filter**, named with the token: it matches `subject contains <the
   token>` (nothing else in the world has it), moves into the folder and adds the label.
3. **Reads it back** (`get`) and stops unless it shows that condition, that folder first
   and that label, enabled, as a rule (not as a script).
4. **Updates it**: a new name, the same condition, the same folder and label, and
   marking read. The backend replaces the whole rule, so the run gives it all again.
5. **Disables** it, then **enables** it.
6. **Creates a second filter**, named with the token: it matches `subject contains <the
   token> second`, which no message has, and stars.
7. **Reorders**: the second first, then the first.
8. **Sends** one message to the account's own address, with the token as its subject.
9. **Applies** the first filter (by its id) to the mail that is already in the mailbox.
   The backend runs this in the background.
10. **Looks for the message** by the token in all folders, up to six times, five seconds
    apart, until the list shows it in the folder and with the label. It says what it
    saw: `in the folder: yes; with the label: yes`.
11. **Disables both** filters.

That is fifteen runs of the backend in all (more when step 10 looks again), every one built
by `internal/protoncmd`. A filter is only ever named by the id its own run printed. The
run has no `delete` for a filter, no `--sieve`, no `--disabled`, no `apply` without a
filter named, no `--yes`, and sends to no address but the account's own. A test checks
that the commands act only on those ids.

### What it leaves on the account

- **Two filters, both disabled**, named `fixturerecord <token> filter A, rewritten` and
  `fixturerecord <token> filter B`. The run cannot delete them: delete them in the mail
  app if you want the account as it was.
- **One message**, subject the token. Proton keeps a message an account sends to itself
  as one copy, in Sent, so a filter that runs on arrival may never have seen it; it may
  also have been moved or labelled by the apply.
- The folder and the label are unchanged.

### What to check by eye

- The last line of the run before `recorded N runs`: **`in the folder: yes; with the
  label: yes`**. If it says `NO`, the run says that the filter did not do all it was
  asked to, and keeps the recording: that is the live answer to what `apply` does to a
  message that is in Sent, and the maintainer needs it. Do not run again to get a
  different answer; hand the output over and say what the line said.
- In the mail app: both filters are listed as off, and the message is where the line says.
- In the output, as for every run: nothing real. The filters' names, the token, the
  folder's and the label's names and ids are placeholders (`name-N`, `id-N`); the words
  of the grammar (`subject`, `contains`) stay.

### If a step fails

Nothing is written to `--out`: the output is scrubbed, linted and written only when all the
runs have succeeded. **The account is not rolled back**: the run stops at the first
failure and runs nothing after it, so a filter it had made stays **enabled** (it
matches only the token, so it does nothing to other mail). Look at the filters in the mail
app and disable or delete the ones named with the token the run printed. A send that
fails after the request went out says the message **may have been sent**; look in Sent.
The run also stops, with nothing kept, when an answer is not what was asked: a read-back
that does not show the condition and the actions, a result for other filters than the
ones named. When
`create` says Proton will not have another filter running, the account's plan does not
allow two enabled filters: turn one off, or use another account.

### What it writes

`recorded-stage5/fixtures`, as in the other runs: the same scrubber and leak lint. There
are fifteen entries: a fixture is keyed by its argument list, so the several looks of
step 10 are one entry, the last. The result of a filter command is
`{"action","count","dry_run","kind","ids","name"}` (`created`, `updated`, `enabled`,
`disabled`, `reordered`, `applied`; `apply` prints no `ids`, the others the ids of the
filters they reached), `get` is `{"id","name","status","version","sieve",
"rule"}` and `list` is `{"count","filters":[{"id","name","status","version"}],...}`, read
before any filter of the run exists (an empty `filters` on an account with none); `status`
is `1` when the filter is enabled. The folder and the label come back together under
`labels` of the `rule`, the folder first.

Hand it over as the other runs are: copy `recorded-stage5/` to
`testdata/backend/v5.10.1/recorded-stage5/`, commit it on a branch named
`<ISSUE-ID>-recorded-stage5-fixtures` and push the branch. Do not open a pull request: the
next pull request takes the commit in.

## Stage 6: changing a saved draft, and a draft without the signature

`--stage6` records `drafts update` and the option that leaves the signature out of a
saved draft (`--no-signature` on `drafts create` and on `messages reply --draft`). It is
also the live acceptance of the stage on the test account. **It sends nothing.** No draft
is sent and no message goes out; it can only leave drafts in the Drafts folder. Run it only
on a dedicated test account, signed in to a profile, never on a personal account.

### What the account must have beforehand

- **A received message to reply to**, named by `--parent`, **of the kind stage 4 needs**: it
  comes from outside the account, its `Reply-To` is one of the account's own addresses, and
  it arrived on an enabled address that can send, itself and not a `+tag` form of it. The
  same message as for stage 4 does, if it is still in the mailbox. Prepare it and read its
  full id as described there. The run refuses any other id before it runs anything.
- **A signature on the address that sends.** Set one in the mail app, for the address the
  drafts are made from (the first enabled address that can send), if it has none.
  Without a signature the draft that leaves it out and the one that does not would be the
  same, and the recording would show nothing; the run notices that, after it has made
  the two and before it makes the rest, and stops.
- Nothing about a second address is needed: the recipient list is replaced by another of
  the account's own addresses when it has a second enabled one (the first in alphabetical
  order), and otherwise by the `+tag` form `name+fixturerecord@domain` of the first. Neither
  is mailed: nothing is sent.

### The command

```sh
go run ./tools/fixturerecord --stage6 --parent ID --out recorded-stage6 NAME
```

`ID` is the full id of the message above. It prints the subject of its drafts first,
`fixturerecord ` and twelve random hexadecimal digits, new for every run.

### What it does to the account, in order

1. Reads the account's addresses and the message named by `--parent` (reads), and stops,
   making nothing, unless that message is from outside and arrived on an address that can
   send.
2. **Saves a reply draft** to that message (`messages reply --draft=true`, plain text, no
   sender given), **reads it back**, and stops unless it is to the account's own addresses
   only, from the address the message arrived on, and in the same conversation as the
   message.
3. **Saves a second reply draft** to it, from the address id of the message and with
   `--no-signature` (so the live recording holds that option on a reply draft; the run
   does not read its body, which step 4 replaces).
4. **Updates the second reply draft's body alone** (`drafts update`, subject not passed).
   The result must name that very draft: an update keeps the id.
5. **Reads it back** and stops unless it is still in the message's conversation, has the
   subject it had, and has the recipients of the first reply draft, no more and no fewer.
6. **Updates the same draft's subject alone** (`drafts update`, body not passed; the new
   subject is `<token> reply, edited`, with no `Re: ` and no likeness to the message's
   subject).
7. **Reads it back** and stops only if the subject is not the new one. It does **not** stop
   when the draft has left the message's conversation: it prints one line, `still in the
   thread: yes` or `still in the thread: no`, and goes on. That line is the answer to
   whether a change of subject takes a reply draft out of its thread.
8. **Saves a draft with `--no-signature`**, to the account's own address, and reads it
   back: its body must be exactly the text that was given.
9. **Saves a draft without it**, and reads it back: its body must hold the same text and
   more (the signature), or the run stops.
10. **Saves a draft** (with `--no-signature`), **updates its recipient list** to the other own
    address, and reads it back: the list must be that one address and nothing else. The
    backend replaces the list; it does not add to it.
11. **Saves a draft** (with `--no-signature`), **adds an attachment by update**
    (`--attach`), and reads it back: exactly that attachment.
12. **Saves a draft with an attachment**, **removes the attachment by update** (`--detach`,
    by the file's name), and reads it back: no attachment.

That is twenty-two runs of the backend in all, every one built by `internal/protoncmd`. A draft
is only ever named by the id its own run printed. The run has no send, no `drafts delete`,
no `drafts list`, no `--yes`, and no reply that is not a draft; a test checks the run list.
The recipients of a draft are the account's own addresses (or its `+tag` form) in every
step, and the replies' recipients are checked as above before the rest is made.

### What it leaves on the account

Seven drafts, in Drafts. The run cannot delete them: delete them in the mail app if you
want the account as it was. With `<token>` the subject it printed:

- two reply drafts to the message that was named, with the subject of that message and `Re: `
  in front; one of them was updated: it has the new body and the subject
  `<token> reply, edited`, and it may be outside the conversation of the message (the line
  `still in the thread` says which);
- `<token> no signature`, `<token> signature`, `<token> recipients`, `<token> attach` and
  `<token> detach`.

### What to check by eye

- The line before `recorded N runs`: `left in Drafts: ...`, and in the mail app the drafts
  it names. The updated reply draft should show the new text **and no quoted original**: `--body`
  replaces the whole body, quote included (F15 in [decisions.md](decisions.md)); say what
  you see.
- The line `still in the thread: yes|no`, printed after the update of the subject: read
  it out as it is. It says whether the reply draft is still in the conversation of the
  message it answers after a subject with no `Re: ` and no likeness to that message's
  subject. Check it in the mail app too: `no` when the reply draft with the subject
  `<token> reply, edited` is on its own, outside the message's conversation, `yes` when it
  is still under that message.
- `<token> no signature` has no signature and `<token> signature` has one; `<token>
  recipients` is to the second address only; `<token> attach` has one attachment and
  `<token> detach` none.
- In the output, as for every run: nothing real. Subjects, names, addresses, ids, the
  attachment's name and the body of every read are placeholders. **A recorded body is the same
  placeholder whatever it said**, so the fixtures cannot show that a signature is
  there or not: the run's own checks above are that evidence, and the maintainer takes it from
  this run's output and not from the files.

### If a step fails

Nothing is written to `--out`: the output is scrubbed, linted and written only when all the
runs have succeeded. **The account is not rolled back**: the run stops at the first failure
and runs nothing after it, so the drafts it had already made stay in Drafts (none of them
was sent, and none of them is to an address that is not the account's own, but for a reply
draft that failed its check in step 2, which is only a draft). Look in Drafts for subjects
that start with the token the run printed and delete them. A read that does not show what was
asked for (the draft that should have no signature has one, a recipient list that was added
to, an attachment that is still there, a reply draft that left its thread after the update
of its body) stops the run
with a message that says which and says that nothing more was made: hand the output over
and say what it said, and do not run again to get another answer. A run that stops with
"holds no signature" means the address has none: set one and run again; the two drafts it
made are left.

### What it writes

`recorded-stage6/fixtures`, as in the other runs: the same scrubber and leak lint. There are
twenty-one entries for twenty-two runs: a fixture is keyed by its argument list, and the
two reads of the second reply draft (after the update of its body and after the update of its
subject) have the same one, so they are one entry, the last; no other two runs have one in
common, so every other read of a draft and every update is one. The result of an update is
`{"action":"updated","count":1,"dry_run":false,"ids":[<the draft's id>],"kind":"draft","name":<subject>}`;
a read is a `messages get` as in stage 3. The updates are keyed by the draft's id as a placeholder,
and the file name of an attachment under `--detach` is a placeholder (`name-N`), the same one
that the read of the draft with the attachment shows.

Hand it over as the other runs are: copy `recorded-stage6/` to
`testdata/backend/v5.10.1/recorded-stage6/`, commit it on a branch named
`<ISSUE-ID>-recorded-stage6-fixtures` and push the branch. Do not open a pull request: the
next pull request takes the commit in.

## Filters made from a Sieve script: `--sieve-filters`

`--sieve-filters` records `filters create --sieve -` and `filters update ID --sieve -`, the
two commands of the command map that give the backend a script written by hand (the
script goes on standard input, never in an argument). It is also the live acceptance of
those two builders on the test accounts. **It makes two filters on the account it
records, one that answers mail and one that sets an expiry, and it sends one message from
a second test account to the first.** The first account then sends a reply to the second
(Proton's, not the run's), and a message with an expiry is a message Proton deletes by
itself, so the run takes the expiry off again before it ends. Run it only on two
dedicated test accounts, each signed in to a profile, never on a personal account. Mail goes only
between the two.

### What the accounts must have beforehand

Two accounts, two profiles, and the run names both: the account it records on is the
profile argument, the other is `--sender`. Call them the recorded account and the sender.

**The recorded account** (the one that gets the filters):

- **A paid plan.** `vacation` is a paid extension: on a free plan Proton refuses the
  script with error 2027 and the run stops at the first `create` with nothing made. The
  test account must be on one.
- **Room for two more enabled filters.** When Proton will not have another filter
  running, `create` leaves the new filter disabled and fails.
- **No filter that acts on mail with a subject it has not seen**: ideally no other filter at
  all (the run prints how many there are). A filter earlier in the order that moves, deletes
  or stops mail would keep the run's filters from acting, and the run would say `NO`.
- An address that can send and receive (the first one that can send is where the message is
  sent), signed in as a profile, and no confirmation policy of your own that makes the backend
  ask or refuse, as for stage 2.

**The sender** (the second test account):

- A signed-in profile, **another one than the recorded account's**, with an address that can
  send. Any plan: it only sends one message and gets one back.
- Nothing that moves or deletes mail with the run's subject in its Inbox: the run looks
  for the reply there, `--folder=inbox`. It reads nothing of the sender's other mail.

### The command

```sh
go run ./tools/fixturerecord --sieve-filters --sender SENDER_PROFILE --out recorded-sieve RECORDED_PROFILE
```

It prints the subject of its message first, `fixturerecord ` and twelve random hexadecimal
digits, new for every run. That token is in the name of both filters and in the condition
of every script (`header :contains "subject" "<token>"`), so nothing but the run's own
message can match. The run takes about a minute; it may wait up to two minutes more for the
reply to arrive.

### What it does to each account, in order

On the recorded account unless it says the sender.

1. Lists the filters (a read), and reads the account's addresses.
2. **Creates the vacation filter** from a script that answers a message with the token
   (`vacation :days 1`, a `:handle` and a `:subject` that hold the token, so no earlier
   reply of any run counts as an answer to this one). The script goes on standard input.
3. **Reads it back** (`get`) and stops unless it is that filter, **enabled**, with the script **byte
   for byte** as it was sent (a line break, quotes and the final newline included).
4. **Creates the expire filter** from a script that sets an expiry of two days
   (`expire "day" "2"`) on a message with the token, and reads it back the same way.
5. **Lists** the filters: both are enabled, and the list is the order they run in.
6. **Updates the vacation filter** with another script and another name (the builder of an
   update), reads it back (the new script, the new name, still enabled), **lists** again and
   stops unless every filter is **in the place it was in and as enabled as it was**.
7. **Tries to create a filter from an invalid script** (a block that is never closed).
   Proton must refuse it with **error 2001** (the run reads the code, not the text, which is
   in the language of the account); its exit status and message are recorded. A **list**
   follows, and the run stops unless it is the list it was, so nothing was made by the
   refusal.
8. **Sends one message from the sender to the recorded account**, with the token as its
   subject. Both filters match it.
9. **Looks**, up to twenty-four times, five seconds apart: for the message in the recorded account
   (all folders), for the vacation reply in its Sent, for the reply in the sender's Inbox (the
   sender, `--folder=inbox`), and, until it has one, **for an expiry on the message** (a read in full).
   Both searches are for the token, so any other message that has it in its subject is the reply,
   whatever Proton puts before or after the subject the script gave it; one more line says whether
   that subject is the one of the changed script (`the update took effect: yes|no`), which is the
   evidence that the update did take effect. It stops looking when it has seen all three. A thing
   that is never seen is **not** an error (but see step 10 for the message itself): it is said, in capitals, and the run goes on.
10. **Takes the expiry off**: updates the expire filter with a script that does `unexpire` on
    a message with the token, **applies** that filter to the mail that is already there
    (the backend runs this in the background), and reads the message up to six times until it
    has no expiry. A message that keeps it is an error: the run stops. So is a message that was
    never found in step 9: its expiry cannot be read, so the run disables both filters (step 11)
    and then fails, keeping nothing.
11. **Disables both** filters, and lists: both must be disabled, in their places.

That is twenty-one runs of the backend in all when everything is there at the first look
(more for each further look), every one built by `internal/protoncmd`; the sender's account
is started for the send and the look at its Inbox and for nothing else. A filter is only
ever named by the id its own run printed. The run has no `delete` for a filter, no
`--disabled`, no `apply` without a filter named, no `--yes`, and sends to no address but the
recorded account's own. A test checks the run list and that.

### What it leaves

- **The recorded account:** two filters, both **disabled**, named `<token> vacation, changed`
  and `<token> expire` (the run cannot delete a filter: delete them in the mail app if
  you want the account as it was); **one message** in the Inbox, subject the token, with **no
  expiry**; **one vacation reply** in Sent, subject `<token> auto-reply, changed`. Nothing
  was made by the refused script.
- **The sender:** the message in Sent and the reply in the Inbox.
- No filter acts any more: the vacation filter is disabled, and no expiry set by the run is
  still active on any message.

### What to check by eye

- The lines before `recorded N runs`:
  - `the update kept the filter enabled and in its place (N of M)`;
  - `the effect of the filters: the message has an expiry: yes; the vacation reply is in Sent
    on the account: yes; the vacation reply is in the Inbox of the sender: yes`, and the line
    after it, `... (the update took effect): yes` (a `no` there is a fact to hand over, not a
    failure: Proton may have changed the subject);
  - `the expiry the run set is gone from the message`.
  If any of the three effects says `NO`, the run also says that the filters did NOT do all they
  were asked to, and **keeps the recording**: that is the live answer, and the maintainer
  needs it. Do not run again to get a different answer; hand the output over and say what the
  lines said.
- In the mail app: the two filters are off; the message has no expiry mark (a clock) on it;
  the reply is in Sent of the recorded account and in the Inbox of the sender, with the subject
  `<token> auto-reply, changed`.
- In the output, as for every run: nothing real. The filters' names, the scripts, the token,
  the addresses and the ids are placeholders (`name-N`, `id-N`, `user-N@example.test`); what the
  backend says of a refused script keeps its code (`[HTTP 400] 2001`).

### If a step fails

Nothing is written to `--out`: the output is scrubbed, linted and written only when all the runs
have succeeded. **The account is not rolled back**: the run stops at the first failure and runs
nothing after it. What may be left:

- **Before the message was sent** (steps 1 to 7): a filter it made stays **enabled**. It matches
  only the token, so it does nothing to other mail. Disable or delete the filters whose
  names start with the token the run printed. A step 7 that says Proton **accepted** the invalid
  script means a filter exists that was not meant to: disable it too.
- **After it** (steps 8 to 10): the message may carry an **expiry of two days**, after which Proton
  deletes it for good. It is a test message and may be left to go; to keep it, remove the expiry
  in the mail app. The vacation filter may still be **enabled** and the expire filter too: disable
  both. The sender may have been answered: that is one reply, and no more can come, since only a
  message with the token matches.
- A send that fails after the request went out says the message **may have been sent**; look in
  Sent of the sender.
- The run also stops, with nothing kept, when an answer is not what was asked: a read-back that
  does not show the script that was sent, a filter that is not enabled, a list in another order,
  a result for other filters than the ones named. When `create` says Proton will not have another
  filter running, the account's plan does not allow two enabled filters: turn one off, or use
  another account. A refusal with error 2027 at step 2 means the plan is not a paid one.

### What it writes

`recorded-sieve/fixtures`, as in the other runs: the same scrubber and leak lint. There are fifteen
entries: a fixture is keyed by its argument list (and the profile is not part of it), so the five
lists of filters are one entry, the last, and so are the two reads of the vacation filter and the
two reads of the message in full (the last is the one after the expiry was taken off, which has no
`expires`); no other two runs have one in common. The script is on standard input, which a fixture
does not hold: the arguments of both commands are `--name=<name> --sieve=-` and, for an update,
`-- <id>`. `get` is `{"id","name","status","version","sieve",...}` with the whole script under
`sieve` replaced by one placeholder; a message in full has `expires` as a time inside the fixed
window when the message has one, and none when it has not. The refused script is recorded with exit
status 1 and its error line.

Hand it over as the other runs are: copy `recorded-sieve/` to
`testdata/backend/v5.10.1/recorded-sieve/`, commit it on a branch named
`<ISSUE-ID>-recorded-sieve-fixtures` and push the branch. Do not open a pull request: the next
pull request takes the commit in.
