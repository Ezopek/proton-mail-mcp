# What it will not do

The limits of this server, and the effects of what it does. The tools themselves are in [tools.md](tools.md).

- **No tool deletes mail, a draft or a filter, empties anything or changes a
  setting other than the filters. A Sieve filter you approve may delete mail for
  good (below).** The
  backend commands the server can start are fixed in `internal/protoncmd`: the
  reads in [tools.md](tools.md), move, label, unlabel, mark read and unread, trash, for drafts the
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
