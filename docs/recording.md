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
the stage-1 command map, built by `internal/protoncmd`:

- the three settings lists (folders, labels, addresses);
- a list of the inbox (5 messages) and a search (`--keyword=invoice` in all folders,
  unread, 5 messages);
- for the first three listed messages, and for a later listed one that says it has
  an attachment while none has been found: `messages get`, always with
  `--dry-run=true`, and, for an HTML one, the second read as text;
- the download of the first non-inline attachment found among the listed
  messages, into a temporary directory that is removed afterwards, never into a directory of the account.

It does not send, move, delete, change settings or touch calendars, contacts or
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
| `dry_run`, `action` | what the run did, fixed words of the backend |
| `mime_type`, `disposition`, `color` | the sort of a part, a label colour from Proton's palette |
| label ids shorter than three characters (`"0"`, `"5"`, `"15"`) | Proton's fixed system labels; every longer id is a placeholder |

`signature` of a message is one of four words (`verified`, `unsigned`,
`unverified`, `invalid`); it is scrubbed like any other value under its key, as a
token. A number under any key not in these tables stops the recording (naming the
key, which is a field name of the backend and never mailbox data) and nothing is
kept.

## Handing it over

1. Look at the output once (`cat recorded/fixtures/*` or an editor). If anything in it is real, delete the directory and tell the maintainer
   what the scrubber missed; do not edit it by hand.
2. Copy `recorded/` to `testdata/backend/v5.6.0/recorded/` (use the tag of the
   pinned version), commit it on a branch named `<ISSUE-ID>-recorded-fixtures` and
   open a pull request, or give the maintainer the `recorded/fixtures` directory.
3. `go test ./...` runs the leak lint over it as it does over every committed
   fixture set.

The recording of the backend's answers with no session (and of the help texts) needs
no account: `scripts/capture-help.sh backend/proton testdata/backend/v5.6.0`.
