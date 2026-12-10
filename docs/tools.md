# Tools

The tools this server offers, with their parameters. For what the server will not do, see [limits.md](limits.md).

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
id is refused before anything runs. Up to 150 ids are accepted per call; the backend refuses more than that as a whole, and nothing is changed.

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
