package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

const (
	// sieveAttempts bounds how long a sieve run looks for what its two filters did
	// to the message it sent (the vacation reply has to travel to the other account
	// and the search index lags a change by a few seconds); clearAttempts bounds how
	// long it waits for the expiry to go after "apply". Each is a look, then a wait of
	// effectWait.
	sieveAttempts = 24
	clearAttempts = 6

	// The system labels a message lies in when it is in the Inbox and when it is in
	// Sent (or in all sent mail, which holds it too).
	labelInbox, labelAllSent, labelSent = "0", "2", "7"

	// vacationReply and changedVacationReply are the text of the two vacation
	// filters; unexpireDays is what the expire filter sets.
	vacationReply        = "Synthetic auto-reply of a recording run."
	changedVacationReply = "Synthetic changed auto-reply of a recording run."
	expireDays           = "2"
)

// sieveScripts are the five scripts of a sieve run. Every condition is "the subject
// has the token of this run", so nothing but the run's own message can match; every
// script has a line break, quotes and a final newline, which Proton has to give back
// as they were sent.
type sieveScripts struct {
	vacation, changedVacation, expire, unexpire, invalid string
	reply                                                string // the subject of the vacation reply the changed script sends
}

func scriptsFor(token string) sieveScripts {
	when := "if header :contains \"subject\" \"" + token + "\" {\n"
	return sieveScripts{
		vacation: "require [\"vacation\"];\n" + when +
			"    vacation :days 1 :handle \"" + token + "\" :subject \"" + token + " auto-reply\" \"" + vacationReply + "\";\n}\n",
		changedVacation: "require [\"vacation\"];\n" + when +
			"    vacation :days 1 :handle \"" + token + "\" :subject \"" + token + " auto-reply, changed\" \"" + changedVacationReply + "\";\n}\n",
		expire:   "require [\"vnd.proton.expire\"];\n" + when + "    expire \"day\" \"" + expireDays + "\";\n}\n",
		unexpire: "require [\"vnd.proton.expire\"];\n" + when + "    unexpire;\n}\n",
		// No closing brace: no Sieve parser takes it, and it has no action to do if one did.
		invalid: "require [\"vacation\"];\n" + when,
		reply:   token + " auto-reply, changed",
	}
}

// listedMessage is what a stage-7 run reads of a message in a list.
type listedMessage struct {
	ID      string   `json:"id"`
	Subject string   `json:"subject"`
	Labels  []string `json:"labels"`
}

// stageSieve is the recording of the two builders of a filter made from a script, on
// a test account, and so the live acceptance of raw Sieve filters. It makes two
// filters on the profile from scripts, a vacation reply and an expiry, changes one,
// is refused one invalid script, sends one message from another test account, the
// sender, to the profile, and looks at what the filters did. It ends with both
// filters disabled and no expiry left on the message.
//
// In order: the list of filters, and the profile's addresses (reads, for the order
// the filters are in now and for the address to send to). Create the vacation filter
// and read it back, which must give the script as it was sent, byte for byte, and
// the filter enabled. Create the expire filter and read it back the same way. List,
// for the order. Update the vacation filter with another script and another name
// (the builder of an update), read it back, list again, and stop unless the new
// script is there, the filter is still enabled and the order of every filter is the
// one it was. Create a filter from an invalid script, which Proton must refuse with
// error 2001, and list: no filter has been added. Send the message from the sender
// to the profile; its subject is the token both filters look for. Then look, up to
// sieveAttempts times: at the profile for the message and for the vacation reply in
// Sent, at the sender for the reply in its Inbox, and at the message in full for its
// expiry. Update the expire filter with a script that removes the expiry, apply it
// to the mail that is already there, and wait until the message has no expiry. Disable both
// filters and list.
//
// It acts only on the two filters it made, by the ids its own runs printed, and on
// the message it sent. It never deletes a filter, never builds --disabled and sends
// only from the sender to the profile (the reply is Proton's, to the sender).
// docs/recording.md says what it leaves behind.
func (r *recorder) stageSieve(ctx context.Context) error {
	token, err := r.subject()
	if err != nil {
		return err
	}
	sc := scriptsFor(token)
	nameV, nameV2, nameE, nameBad := token+" vacation", token+" vacation, changed", token+" expire", token+" invalid"

	ids, _, err := r.filterOrder(ctx)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(r.cfg.Progress, "the account has %d filters before the run\n", len(ids))
	addresses, err := r.run(ctx, r.b.Addresses(), true)
	if err != nil {
		return err
	}
	own, err := ownAddress(addresses)
	if err != nil {
		return err
	}

	// Every command that needs no id is built before the first change, so that a value
	// the builders refuse stops the run while the account is untouched.
	createV, err := r.b.FilterCreateSieve(nameV, sc.vacation)
	if err != nil {
		return err
	}
	createE, err := r.b.FilterCreateSieve(nameE, sc.expire)
	if err != nil {
		return err
	}
	createBad, err := r.b.FilterCreateSieve(nameBad, sc.invalid)
	if err != nil {
		return err
	}
	for _, c := range []struct{ script, name string }{{sc.changedVacation, nameV2}, {sc.unexpire, ""}} {
		if _, err := r.b.FilterUpdateSieve(offlineID("FilterExample"), c.script, c.name); err != nil {
			return err
		}
	}
	send, err := r.sender.Send(protoncmd.SendSpec{To: []string{own}, Subject: token, Body: sentBody})
	if err != nil {
		return err
	}
	here, err := r.b.List(protoncmd.ListFilter{Folder: "all", Keyword: token, Limit: listLimit})
	if err != nil {
		return err
	}
	there, err := r.sender.List(protoncmd.ListFilter{Folder: "inbox", Keyword: token, Limit: listLimit})
	if err != nil {
		return err
	}

	idV, err := r.makeFilterWith(ctx, createV)
	if err != nil {
		return err
	}
	if err := r.readScript(ctx, idV, nameV, sc.vacation, 1); err != nil {
		return err
	}
	idE, err := r.makeFilterWith(ctx, createE)
	if err != nil {
		return err
	}
	if err := r.readScript(ctx, idE, nameE, sc.expire, 1); err != nil {
		return err
	}
	order, status, err := r.filterOrder(ctx)
	if err != nil {
		return err
	}
	if status[idV] != 1 || status[idE] != 1 {
		return errors.New("a list of the filters does not show both new filters enabled; nothing was kept")
	}

	// The update of a script keeps the state and the place of the filter.
	updateV, err := r.b.FilterUpdateSieve(idV, sc.changedVacation, nameV2)
	if err != nil {
		return err
	}
	if _, err := r.changeWith(ctx, updateV, "updated", 1, []string{idV}); err != nil {
		return err
	}
	if err := r.readScript(ctx, idV, nameV2, sc.changedVacation, 1); err != nil {
		return err
	}
	after, afterStatus, err := r.filterOrder(ctx)
	if err != nil {
		return err
	}
	if !slices.Equal(after, order) || afterStatus[idV] != 1 || afterStatus[idE] != 1 {
		return errors.New("the update of a script changed the order of the filters or whether they are enabled; nothing was kept")
	}
	_, _ = fmt.Fprintf(r.cfg.Progress, "the update kept the filter enabled and in its place (%d of %d)\n", slices.Index(after, idV)+1, len(after))

	// A script that Proton refuses makes nothing.
	if err := r.refused(ctx, createBad, "2001"); err != nil {
		return err
	}
	if kept, _, err := r.filterOrder(ctx); err != nil {
		return err
	} else if !slices.Equal(kept, order) {
		return errors.New("the list of filters changed after the refused script: it made a filter, which exists and is enabled, named with the token and \"invalid\"; nothing was kept")
	}

	if _, err := r.sendOne(ctx, send); err != nil {
		return err
	}
	seen, err := r.lookForSieveEffects(ctx, here, there, token, sc.reply)
	if err != nil {
		return err
	}

	// The expiry set by the run is taken off again: the script that does it, applied to
	// the mail that is already there.
	updateE, err := r.b.FilterUpdateSieve(idE, sc.unexpire, "")
	if err != nil {
		return err
	}
	if _, err := r.changeWith(ctx, updateE, "updated", 1, []string{idE}); err != nil {
		return err
	}
	apply, err := r.b.FilterApply(idE)
	if err != nil {
		return err
	}
	if _, err := r.change(ctx, apply, "applied", 1, nil); err != nil {
		return err
	}
	if seen.incoming != "" {
		if err := r.waitForNoExpiry(ctx, seen.incoming); err != nil {
			return err
		}
	}

	disable, err := r.b.FilterDisable(idV, idE)
	if err != nil {
		return err
	}
	if _, err := r.change(ctx, disable, "disabled", 2, []string{idV, idE}); err != nil {
		return err
	}
	last, lastStatus, err := r.filterOrder(ctx)
	if err != nil {
		return err
	}
	if !slices.Equal(last, order) || lastStatus[idV] != 0 || lastStatus[idE] != 0 {
		return errors.New("the final list does not show both filters disabled and in their places; nothing was kept")
	}
	// A message that was never found cannot be read for its expiry: if the filter set
	// one, it is still there, and the run must not end as a success. Both filters are
	// already disabled.
	if seen.incoming == "" {
		return fmt.Errorf("the message of the run was never found on the account, so the removal of its expiry could not be checked: it may still expire in %s days and Proton then deletes it; look for the token in the mail app and remove the expiry; both filters are disabled; nothing was kept", expireDays)
	}
	return nil
}

// makeFilterWith creates a filter with a command that has standard input and returns
// the id the run printed for it.
func (r *recorder) makeFilterWith(ctx context.Context, c protoncmd.Command) (string, error) {
	res, err := r.changeWith(ctx, c, "created", 1, nil)
	if err != nil {
		return "", err
	}
	return checkMade(res)
}

// filterOrder lists the filters and returns their ids in the order the backend gives
// them, which is the order they run in, and the state of each (1 enabled).
func (r *recorder) filterOrder(ctx context.Context) ([]string, map[string]int, error) {
	out, err := r.run(ctx, r.b.FiltersList(), true)
	if err != nil {
		return nil, nil, err
	}
	var l struct {
		Filters []struct {
			ID     string `json:"id"`
			Status int    `json:"status"`
		} `json:"filters"`
	}
	if json.Unmarshal(out, &l) != nil || l.Filters == nil {
		return nil, nil, errors.New("the filter list has no filters array; nothing was kept")
	}
	ids, status := make([]string, 0, len(l.Filters)), map[string]int{}
	for _, f := range l.Filters {
		ids, status[f.ID] = append(ids, f.ID), f.Status
	}
	return ids, status, nil
}

// readScript reads a filter and stops unless it is the one that was made, has the
// state asked for and carries the script exactly as it was sent.
func (r *recorder) readScript(ctx context.Context, id, name, script string, status int) error {
	get, err := r.b.FilterGet(id)
	if err != nil {
		return err
	}
	out, err := r.run(ctx, get, true)
	if err != nil {
		return err
	}
	var f filterRead
	if json.Unmarshal(out, &f) != nil || f.ID != id || f.Name != name || f.Status != status {
		return errors.New("the read of the filter is not the filter that was made, with its name and state; nothing was kept")
	}
	if f.Sieve != script {
		return fmt.Errorf("the script read back is not the script that was sent (%d bytes sent, %d read); nothing was kept", len(script), len(f.Sieve))
	}
	return nil
}

// refused runs a command that Proton must refuse with the error code, and records it.
// A command that succeeds is an error that says what it made.
func (r *recorder) refused(ctx context.Context, c protoncmd.Command, code string) error {
	stdout, stderr, exit, err := r.start(ctx, c.Argv, c.Stdin)
	if err != nil {
		return err
	}
	words := strings.Join(commandWords(c.Argv), " ")
	if exit == 0 {
		return fmt.Errorf("%s succeeded: Proton accepted the script it was to refuse, so a filter exists on the account, enabled, named with the token and \"invalid\"; disable it in the mail app; nothing was kept", words)
	}
	var e *protonerr.Error
	if _, perr := protonerr.Parse(exit, stdout, stderr); !errors.As(perr, &e) || !strings.Contains(e.Line, code) {
		return fmt.Errorf("%s failed, but not with the error %s that was expected (exit %d): %v; nothing was kept", words, code, exit, perr)
	}
	if err := r.rec.Record(c.Argv, stdout, stderr, exit); err != nil {
		return err
	}
	r.runs++
	_, _ = fmt.Fprintf(r.cfg.Progress, "ran %s (exit %d)\n", words, exit)
	return nil
}

// sieveSeen is what a look at the effects of the two filters found.
type sieveSeen struct {
	incoming                      string // the id on the profile of the message that was sent
	expiry, replyHere, replyThere bool
	changed                       bool // the subject of the vacation reply is the one the changed script gives
}

// lookForSieveEffects looks for the message the sender sent, on the profile, and what
// the filters did to it: the expiry on the message, and the vacation reply in Sent on
// the profile and in the Inbox of the sender. Both searches are for the token of the
// run, so any other message that has it in its subject is the reply, whatever Proton
// puts before or after the subject the script gave it; that the subject is the one of
// the changed script is said apart, as the evidence that the update took effect. It looks up to sieveAttempts times,
// effectWait apart, until it sees all three; the last look is the one recorded. A
// filter that did not do what it was asked is the answer, not a failure of the
// recording: it is said, so that the person who runs this sees it.
func (r *recorder) lookForSieveEffects(ctx context.Context, here, there []string, token, reply string) (sieveSeen, error) {
	sleep := r.cfg.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	var seen sieveSeen
	for attempt := 0; attempt < sieveAttempts; attempt++ {
		if attempt > 0 {
			sleep(effectWait)
		}
		mine, err := r.listed(ctx, here)
		if err != nil {
			return seen, err
		}
		seen.incoming, seen.replyHere = "", false
		for _, m := range mine {
			switch {
			case m.Subject == token:
				seen.incoming = m.ID
			case strings.Contains(m.Subject, token) && (slices.Contains(m.Labels, labelSent) || slices.Contains(m.Labels, labelAllSent)):
				seen.replyHere = true
			}
		}
		theirs, err := r.listed(ctx, there)
		if err != nil {
			return seen, err
		}
		seen.replyThere, seen.changed = false, false
		for _, m := range theirs {
			if strings.Contains(m.Subject, token) && slices.Contains(m.Labels, labelInbox) {
				seen.replyThere = true
				seen.changed = seen.changed || strings.Contains(m.Subject, reply)
			}
		}
		if seen.incoming != "" && !seen.expiry {
			if seen.expiry, err = r.hasExpiry(ctx, seen.incoming); err != nil {
				return seen, err
			}
		}
		if seen.incoming != "" && seen.expiry && seen.replyHere && seen.replyThere {
			break
		}
	}
	if seen.incoming == "" {
		_, _ = fmt.Fprintln(r.cfg.Progress, "the message of the run did NOT show up on the account in a search for its subject")
	}
	_, _ = fmt.Fprintf(r.cfg.Progress, "the effect of the filters: the message has an expiry: %s; the vacation reply is in Sent on the account: %s; the vacation reply is in the Inbox of the sender: %s\n",
		yesNo(seen.expiry), yesNo(seen.replyHere), yesNo(seen.replyThere))
	if seen.replyThere {
		_, _ = fmt.Fprintf(r.cfg.Progress, "the subject of the reply is the one of the changed script (the update took effect): %s\n", strings.ToLower(yesNo(seen.changed)))
	}
	if !seen.expiry || !seen.replyHere || !seen.replyThere {
		_, _ = fmt.Fprintln(r.cfg.Progress, "the filters did NOT do all they were asked to do; the recording shows that, and docs/recording.md says what to do")
	}
	return seen, nil
}

// listed runs a list and returns its messages.
func (r *recorder) listed(ctx context.Context, argv []string) ([]listedMessage, error) {
	out, err := r.run(ctx, argv, true)
	if err != nil {
		return nil, err
	}
	var l struct {
		Messages []listedMessage `json:"messages"`
	}
	if json.Unmarshal(out, &l) != nil || l.Messages == nil {
		return nil, errors.New("the list of messages has no messages array; nothing was kept")
	}
	return l.Messages, nil
}

// hasExpiry reads a message of the profile in full and says whether it has an expiry.
func (r *recorder) hasExpiry(ctx context.Context, id string) (bool, error) {
	get, err := r.b.Get(id)
	if err != nil {
		return false, err
	}
	out, err := r.run(ctx, get, true)
	if err != nil {
		return false, err
	}
	var m struct {
		Expires int64 `json:"expires"`
	}
	if err := json.Unmarshal(out, &m); err != nil {
		return false, fmt.Errorf("a message has an unexpected shape: %w", err)
	}
	return m.Expires != 0, nil
}

// waitForNoExpiry reads the message until it has no expiry, up to clearAttempts
// times: the backend applies a filter in the background. A message that keeps its
// expiry is an error, and the message says what is left on the account.
func (r *recorder) waitForNoExpiry(ctx context.Context, id string) error {
	sleep := r.cfg.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	for attempt := 0; attempt < clearAttempts; attempt++ {
		if attempt > 0 {
			sleep(effectWait)
		}
		set, err := r.hasExpiry(ctx, id)
		if err != nil {
			return err
		}
		if !set {
			_, _ = fmt.Fprintln(r.cfg.Progress, "the expiry the run set is gone from the message")
			return nil
		}
	}
	return fmt.Errorf("the message of the run still has an expiry after the script that removes it was applied; Proton deletes it at its time (%s days after it came); nothing was kept", expireDays)
}
