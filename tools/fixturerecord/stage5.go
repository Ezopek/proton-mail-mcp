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
	// effectAttempts and effectWait bound how long a stage-5 run looks for the
	// effect of a filter on the message it sent: the search goes through an index
	// that lags a change by a few seconds, and "apply" runs in the background.
	effectAttempts = 6
	effectWait     = 5 * time.Second
)

// pickOwn returns the id and the name of one of the account's own folders or
// labels (key says which list): the one named by want (a name or an id), or the
// first one when want is empty. It never makes one: a folder or a label is
// created in the mail app before the run.
func pickOwn(list json.RawMessage, key, want string) (id, name string, err error) {
	var lists map[string]json.RawMessage // the list also has numbers (count, total)
	var l []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	one := strings.TrimSuffix(key, "s")
	if json.Unmarshal(list, &lists) != nil || json.Unmarshal(lists[key], &l) != nil || l == nil {
		return "", "", fmt.Errorf("the %s list has no %s array; nothing was changed", one, key)
	}
	for _, x := range l {
		if x.ID != "" && x.Name != "" && (want == "" || want == x.Name || want == x.ID) {
			return x.ID, x.Name, nil
		}
	}
	if want != "" {
		return "", "", fmt.Errorf("the profile has no %s of the name given; nothing was changed", one)
	}
	return "", "", fmt.Errorf("the profile has no %s of its own to file into; create one in the mail app first; nothing was changed", one)
}

// filterRead is what a stage-5 run reads of a filter: "filters get" prints it.
type filterRead struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  int    `json:"status"`
	Version int    `json:"version"`
	Sieve   string `json:"sieve"`
	Rule    *struct {
		Conditions []struct {
			Field      string `json:"field"`
			Comparator string `json:"comparator"`
			Value      string `json:"value"`
			Negate     bool   `json:"negate"`
		} `json:"conditions"`
		MatchAny bool     `json:"match_any"`
		Labels   []string `json:"labels"`
		MarkRead bool     `json:"mark_read"`
		Star     bool     `json:"star"`
	} `json:"rule"`
}

// stageFive is the recording of the filter commands, on a test account. It makes
// two filters of its own, changes, disables, enables, orders and applies them,
// sends one message to the profile's own address that the first filter matches,
// and looks at what became of that message. It ends with both filters disabled.
//
// In order: the list of filters; the profile's addresses, folders and labels (reads,
// to find the address to send to and the folder and the label to file into); create
// the first filter (its condition is a token that only this run's message has; it
// moves into the folder and adds the label, both by name, as the backend takes
// them); read it back, which must say what was asked; update it (a whole new rule,
// as the backend replaces the rule as a whole: a new name, the same condition and
// the same actions, and marking read); disable it; enable it; create a second one
// (it matches nothing that exists, and stars); put the second first; send the message;
// apply the first filter to the mail that is already there; look for the message by
// its token and see where it is and what it carries; disable both.
//
// It acts only on the two filters it made, by the ids its own runs printed, and on
// no message: it never deletes a filter, and sends only to the profile's own
// address. docs/recording.md says what it leaves behind.
func (r *recorder) stageFive(ctx context.Context) error {
	subject, err := r.subject()
	if err != nil {
		return err
	}
	ruleA := protoncmd.FilterSpec{
		Name:       subject + " filter A",
		Conditions: []protoncmd.FilterCondition{{Field: protoncmd.FieldSubject, Comparator: protoncmd.Contains, Value: subject}},
	}
	ruleB := protoncmd.FilterSpec{
		Name:       subject + " filter B",
		Conditions: []protoncmd.FilterCondition{{Field: protoncmd.FieldSubject, Comparator: protoncmd.Contains, Value: subject + " second"}},
		Star:       true,
	}

	listed, err := r.run(ctx, r.b.FiltersList(), true)
	if err != nil {
		return err
	}
	var before struct {
		Filters []json.RawMessage `json:"filters"`
	}
	if json.Unmarshal(listed, &before) != nil || before.Filters == nil {
		return errors.New("the filter list has no filters array; nothing was changed")
	}
	_, _ = fmt.Fprintf(r.cfg.Progress, "the account has %d filters before the run\n", len(before.Filters))

	addresses, err := r.run(ctx, r.b.Addresses(), true)
	if err != nil {
		return err
	}
	own, err := ownAddress(addresses)
	if err != nil {
		return err
	}
	folders, err := r.run(ctx, r.b.Folders(), true)
	if err != nil {
		return err
	}
	folderID, folderName, err := pickOwn(folders, "folders", r.cfg.Folder)
	if err != nil {
		return err
	}
	labels, err := r.run(ctx, r.b.Labels(), true)
	if err != nil {
		return err
	}
	labelID, labelName, err := pickOwn(labels, "labels", r.cfg.Label)
	if err != nil {
		return err
	}
	ruleA.Into, ruleA.Labels = folderName, []string{labelName}

	// Every command that does not need an id is built before the first change, so
	// that a value the builders refuse stops the run while the account is untouched.
	createA, err := r.b.FilterCreate(ruleA)
	if err != nil {
		return err
	}
	updated := ruleA
	updated.Name, updated.MarkRead = subject+" filter A, rewritten", true
	if _, err := r.b.FilterUpdate(offlineID("FilterExample"), updated); err != nil {
		return err
	}
	createB, err := r.b.FilterCreate(ruleB)
	if err != nil {
		return err
	}
	send, err := r.b.Send(protoncmd.SendSpec{To: []string{own}, Subject: subject, Body: sentBody})
	if err != nil {
		return err
	}
	search, err := r.b.List(protoncmd.ListFilter{Folder: "all", Keyword: subject, Limit: listLimit})
	if err != nil {
		return err
	}

	idA, err := r.makeFilter(ctx, createA)
	if err != nil {
		return err
	}
	if err := r.readBack(ctx, idA, ruleA, 1); err != nil {
		return err
	}
	update, err := r.b.FilterUpdate(idA, updated)
	if err != nil {
		return err
	}
	if _, err := r.change(ctx, update, "updated", 1, []string{idA}); err != nil {
		return err
	}
	for _, step := range []struct {
		build  func(ids ...string) ([]string, error)
		action string
	}{{r.b.FilterDisable, "disabled"}, {r.b.FilterEnable, "enabled"}} {
		argv, err := step.build(idA)
		if err != nil {
			return err
		}
		if _, err := r.change(ctx, argv, step.action, 1, []string{idA}); err != nil {
			return err
		}
	}
	idB, err := r.makeFilter(ctx, createB)
	if err != nil {
		return err
	}
	reorder, err := r.b.FilterReorder(idB, idA)
	if err != nil {
		return err
	}
	if _, err := r.change(ctx, reorder, "reordered", 2, []string{idA, idB}); err != nil {
		return err
	}

	if _, err := r.sendOne(ctx, send); err != nil {
		return err
	}
	apply, err := r.b.FilterApply(idA)
	if err != nil {
		return err
	}
	if _, err := r.change(ctx, apply, "applied", 1, nil); err != nil {
		return err
	}
	if err := r.lookForEffect(ctx, search, subject, folderID, labelID); err != nil {
		return err
	}

	disable, err := r.b.FilterDisable(idA, idB)
	if err != nil {
		return err
	}
	_, err = r.change(ctx, disable, "disabled", 2, []string{idA, idB})
	return err
}

// change runs a command of the filters that prints a result, and stops unless the
// result is of the action, reached count filters and, when ids are given, those.
func (r *recorder) change(ctx context.Context, argv []string, action string, count int, ids []string) (protonerr.Result, error) {
	return r.changeWith(ctx, protoncmd.Command{Argv: argv}, action, count, ids)
}

// changeWith is change for a command that has standard input (a script).
func (r *recorder) changeWith(ctx context.Context, c protoncmd.Command, action string, count int, ids []string) (protonerr.Result, error) {
	res, err := r.runResult(ctx, c, func(code int, stdout, stderr []byte) (protonerr.Result, error) {
		return protonerr.ParseResult(code, stdout, stderr, action)
	})
	if err != nil {
		return protonerr.Result{}, err
	}
	if res.Count != count || ids != nil && !sameIDs(res.IDs, ids) {
		return protonerr.Result{}, fmt.Errorf("%s reached %d filters, not the %d it named; nothing was kept", strings.Join(commandWords(c.Argv), " "), res.Count, count)
	}
	return res, nil
}

// makeFilter creates a filter and returns the id the run printed for it.
func (r *recorder) makeFilter(ctx context.Context, argv []string) (string, error) {
	res, err := r.change(ctx, argv, "created", 1, nil)
	if err != nil {
		return "", err
	}
	return checkMade(res)
}

// checkMade returns the id a "filters create" printed, and stops unless it is one.
func checkMade(res protonerr.Result) (string, error) {
	if len(res.IDs) != 1 || res.IDs[0] == "" {
		return "", errors.New("filters create printed no id for the filter it made; nothing was kept")
	}
	if err := protoncmd.CheckIDs(res.IDs); err != nil {
		return "", fmt.Errorf("filters create printed %w; the filter exists, enabled, with the name from the line above", err)
	}
	return res.IDs[0], nil
}

// readBack reads a filter and stops unless it says what was asked for: the name, the
// one condition, the match, the folder and the label as the backend reads them
// (the backend lists the folder first, then the labels, all as "labels"), and the
// state.
func (r *recorder) readBack(ctx context.Context, id string, want protoncmd.FilterSpec, status int) error {
	get, err := r.b.FilterGet(id)
	if err != nil {
		return err
	}
	out, err := r.run(ctx, get, true)
	if err != nil {
		return err
	}
	var f filterRead
	if json.Unmarshal(out, &f) != nil || f.ID != id || f.Name != want.Name || f.Status != status {
		return errors.New("the read of the filter is not the filter that was made, with its name and state; nothing was kept")
	}
	if f.Rule == nil {
		return errors.New("the backend shows the filter as a script and not as a rule; nothing was kept")
	}
	c := f.Rule.Conditions
	wantLabels := append([]string{want.Into}, want.Labels...)
	if len(c) != 1 || c[0].Field != string(want.Conditions[0].Field) || c[0].Comparator != string(want.Conditions[0].Comparator) ||
		c[0].Value != want.Conditions[0].Value || c[0].Negate || f.Rule.MatchAny || !slices.Equal(f.Rule.Labels, wantLabels) ||
		f.Rule.MarkRead != want.MarkRead || f.Rule.Star != want.Star {
		return errors.New("the read of the filter does not show the condition and the actions that were asked for; nothing was kept")
	}
	return nil
}

// lookForEffect lists the messages that carry the token of the run and says what
// the first filter did to the message: whether it is in the folder and has the
// label. It lists up to effectAttempts times, a few seconds apart, until it sees
// both; the last list is the one recorded. A message that is never found stops the
// run; a message the filter did not touch does not: that is the answer, and it is
// said, so that the person who runs this sees what the filter did and did not do.
func (r *recorder) lookForEffect(ctx context.Context, search []string, subject, folderID, labelID string) error {
	sleep := r.cfg.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	var found, inFolder, hasLabel bool
	for attempt := 0; attempt < effectAttempts; attempt++ {
		if attempt > 0 {
			sleep(effectWait)
		}
		out, err := r.run(ctx, search, true)
		if err != nil {
			return err
		}
		var l struct {
			Messages []struct {
				Subject string   `json:"subject"`
				Labels  []string `json:"labels"`
			} `json:"messages"`
		}
		if json.Unmarshal(out, &l) != nil || l.Messages == nil {
			return errors.New("the list of messages has no messages array; nothing was kept")
		}
		found, inFolder, hasLabel = false, false, false
		for _, m := range l.Messages {
			if m.Subject == subject {
				found = true
				inFolder = inFolder || slices.Contains(m.Labels, folderID)
				hasLabel = hasLabel || slices.Contains(m.Labels, labelID)
			}
		}
		if found && inFolder && hasLabel {
			break
		}
	}
	if !found {
		return errors.New("the message the run sent did not show up in a search for its subject; nothing was kept")
	}
	_, _ = fmt.Fprintf(r.cfg.Progress, "the filter's effect on the message: in the folder: %s; with the label: %s\n", yesNo(inFolder), yesNo(hasLabel))
	if !inFolder || !hasLabel {
		_, _ = fmt.Fprintln(r.cfg.Progress, "the filter did NOT do all it was asked to do to the message; the recording shows that, and docs/recording.md says what to do")
	}
	return nil
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "NO"
}
