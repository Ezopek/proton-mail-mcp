// Package protoncmd builds the argument lists the server passes to the pinned
// proton executable. It is the only place where such a list is made.
//
// The command map is fixed: seven read commands (stage 1), eight that change
// the mailbox or send mail (stage 2: move, label, unlabel, mark read, mark
// unread, trash, send, reply) and three for drafts (stage 3: drafts create,
// reply as a draft, drafts send) and eight for the account's filters (stage 5:
// list, get, create, update, enable, disable, reorder, apply) and one that changes
// a saved draft (stage 6: drafts update). There is no way to name another command,
// so nothing in the mail tools can reach a delete, an empty or a list of drafts,
// the deletion of a filter, a setting other than the three lists and the filters, or
// an app other than mail. A filter is described as conditions and actions; the
// one other way to make or change one is FilterCreateSieve and FilterUpdateSieve,
// which hand the backend a script the caller wrote, on standard input, and are the
// only builders of the backend's --sieve. Argument lists are for
// exec, never for a shell. Every flag value is written as --flag=value, so a
// value that looks like a flag stays a value, and every positional value comes
// after "--".
//
// The commands that change messages take explicit message ids and nothing else:
// no filter flag, no --all, no --yes. A message body goes to the backend on its
// standard input ("--body=-"), never in the argument list; Send, DraftCreate,
// DraftUpdate, Reply, ReplyDraft, FilterCreateSieve and FilterUpdateSieve return the
// two together as a Command.
//
// "messages get" is always run with --dry-run (the backend would otherwise
// record an answer to an invitation in the user's calendar while reading the
// message); that is added in one place, see build.
package protoncmd
