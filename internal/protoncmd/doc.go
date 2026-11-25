// Package protoncmd builds the argument lists the server passes to the pinned
// proton executable. It is the only place where such a list is made.
//
// The command map is fixed: seven stage-1 commands, all read-only. There is no
// way to name another command, so nothing in the mail tools can reach a delete,
// an empty, a setting, or an app other than mail. Argument lists are for
// exec, never for a shell. Every flag value is written as --flag=value, so a
// value that looks like a flag stays a value, and every positional value comes
// after "--".
//
// "messages get" is always run with --dry-run (the backend would otherwise
// record an answer to an invitation in the user's calendar while reading the
// message); that is added in one place, see build.
package protoncmd
