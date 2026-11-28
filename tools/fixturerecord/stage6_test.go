package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

// Synthetic: the drafts a stage-6 run makes, an address that is the profile's second
// one, and a signature. Every draft id starts with "-" and a letter, as some real ids
// do: an operand after "--" is never a flag, however it starts, and the run must
// scrub each of them.
var (
	reply1D, reply2D = offlineID("-c3ludGgtc2l4LXJlcGx5LTAwMDEtYWJjZGVmZ2g"), offlineID("-c3ludGgtc2l4LXJlcGx5LTAwMDItYWJjZGVmZ2g")
	noSigD, sigD     = offlineID("-c3ludGgtc2l4LW5vc2lnLTAwMDEtYWJjZGVmZ2g"), offlineID("-c3ludGgtc2l4LXNpZ25lZC0wMDAxLWFiY2RlZmc")
	recipD, attachD  = offlineID("-c3ludGgtc2l4LXJlY2lwLTAwMDEtYWJjZGVmZ2g"), offlineID("-c3ludGgtc2l4LWF0dGFjaC0wMDAxLWFiY2RlZmc")
	detachD          = offlineID("-c3ludGgtc2l4LWRldGFjaC0wMDAxLWFiY2RlZmc")
)

const (
	plusOwn       = "dana.synthetic+fixturerecord@mail.synthetic.test"
	signatureText = "\n\n-- \nDana Synthetic, a synthetic signature"
	editedSubject = subject + " reply, edited"
	attachmentID  = "c3ludGgtc2l4LWF0dGFjaGVkLTAwMDEtYWJjZGVmZ2hp"
)

// The runs of a stage-6 recording, in the order the recorder runs them.
const (
	sixAddresses = iota
	sixParent
	sixReply1
	sixGet1
	sixReply2
	sixUpdateBody
	sixGetBody
	sixUpdateSubject
	sixGetSubject
	sixCreateNoSig
	sixGetNoSig
	sixCreateSig
	sixGetSig
	sixCreateRecip
	sixUpdateRecip
	sixGetRecip
	sixCreateAttach
	sixUpdateAttach
	sixGetAttach
	sixCreateDetach
	sixUpdateDetach
	sixGetDetach
	sixCount
)

// sixDraft is a draft read in full: in the conversation conv, with the subject, the
// body, the recipients to and the attachment names given.
func sixDraft(id, conv, subj, body string, to []string, attachments ...string) string {
	list := []any{}
	for _, x := range to {
		list = append(list, map[string]string{"Name": x, "Address": x})
	}
	atts := []any{}
	for _, name := range attachments {
		atts = append(atts, map[string]any{"id": attachmentID, "name": name, "size": 41, "mime_type": "text/plain", "disposition": "attachment"})
	}
	b, _ := json.Marshal(map[string]any{
		"id": id, "conversation_id": conv, "subject": subj, "from": map[string]string{"Name": person, "Address": person},
		"to": list, "cc": []any{}, "bcc": []any{}, "body": body, "mime_type": "text/plain", "address_id": m2, "attachments": atts,
	})
	return string(b)
}

func updatedResult(id string) string {
	b, _ := json.Marshal(map[string]any{"action": "updated", "count": 1, "dry_run": false, "ids": []string{id}, "kind": "draft", "name": subject})
	return string(b)
}

// stageSixRuns is what the fake answers to a stage-6 recording, in the order the
// recorder runs it: the backend as it behaves, with a signature on an address and
// with the profile's second address second.
func stageSixRuns(t *testing.T, b protoncmd.Builder, tmp, second string) []fakebackend.Run {
	t.Helper()
	attach := filepath.Join(tmp, "any")
	get := func(id string) []string { a, _ := b.Get(id); return a }
	reply1, _ := b.ReplyDraft(parent4, protoncmd.ReplySpec{Body: replyBody})
	reply2, _ := b.ReplyDraft(parent4, protoncmd.ReplySpec{From: m2, Body: replyBody, NoSignature: true})
	create := func(tag string, noSignature bool, files ...string) []string {
		c, err := b.DraftCreate(protoncmd.SendSpec{To: []string{person}, Subject: subject + " " + tag, Body: draftBody, Attach: files, NoSignature: noSignature})
		if err != nil {
			t.Fatal(err)
		}
		return c.Argv
	}
	update := func(id string, u protoncmd.UpdateSpec) []string {
		c, err := b.DraftUpdate(id, u)
		if err != nil {
			t.Fatal(err)
		}
		return c.Argv
	}
	own := []string{person}
	return []fakebackend.Run{
		sixAddresses:     {Argv: b.Addresses(), Stdout: addressList},
		sixParent:        {Argv: get(parent4), Stdout: fourMessage(parent4, external, own, nil, nil, m2)},
		sixReply1:        {Argv: reply1.Argv, Stdout: draftResult("saved", "Re: "+subject, reply1D)},
		sixGet1:          {Argv: get(reply1D), Stdout: sixDraft(reply1D, thread, "Re: "+subject, replyBody+"\n\n> quoted", own)},
		sixReply2:        {Argv: reply2.Argv, Stdout: draftResult("saved", "Re: "+subject, reply2D)},
		sixUpdateBody:    {Argv: update(reply2D, protoncmd.UpdateSpec{Body: editedBody}), Stdout: updatedResult(reply2D)},
		sixGetBody:       {Argv: get(reply2D), Stdout: sixDraft(reply2D, thread, "Re: "+subject, editedBody, own)},
		sixUpdateSubject: {Argv: update(reply2D, protoncmd.UpdateSpec{Subject: editedSubject}), Stdout: updatedResult(reply2D)},
		sixGetSubject:    {Argv: get(reply2D), Stdout: sixDraft(reply2D, thread, editedSubject, editedBody, own)},
		sixCreateNoSig:   {Argv: create("no signature", true), Stdout: draftResult("created", subject+" no signature", noSigD)},
		sixGetNoSig:      {Argv: get(noSigD), Stdout: sixDraft(noSigD, "c1", subject+" no signature", draftBody, own)},
		sixCreateSig:     {Argv: create("signature", false), Stdout: draftResult("created", subject+" signature", sigD)},
		sixGetSig:        {Argv: get(sigD), Stdout: sixDraft(sigD, "c2", subject+" signature", draftBody+signatureText, own)},
		sixCreateRecip:   {Argv: create("recipients", true), Stdout: draftResult("created", subject+" recipients", recipD)},
		sixUpdateRecip:   {Argv: update(recipD, protoncmd.UpdateSpec{To: []string{second}}), Stdout: updatedResult(recipD)},
		sixGetRecip:      {Argv: get(recipD), Stdout: sixDraft(recipD, "c3", subject+" recipients", draftBody, []string{second})},
		sixCreateAttach:  {Argv: create("attach", true), Stdout: draftResult("created", subject+" attach", attachD)},
		sixUpdateAttach:  {Argv: update(attachD, protoncmd.UpdateSpec{Attach: []string{attach}}), Stdout: updatedResult(attachD)},
		sixGetAttach:     {Argv: get(attachD), Stdout: sixDraft(attachD, "c4", subject+" attach", draftBody, own, attachmentName)},
		sixCreateDetach:  {Argv: create("detach", true, attach), Stdout: draftResult("created", subject+" detach", detachD)},
		sixUpdateDetach:  {Argv: update(detachD, protoncmd.UpdateSpec{Detach: []string{attachmentName}}), Stdout: updatedResult(detachD)},
		sixGetDetach:     {Argv: get(detachD), Stdout: sixDraft(detachD, "c5", subject+" detach", draftBody, own)},
	}
}

// sixFake is a fake backend that answers the second read of the reply draft (after the
// update of its subject) differently from the first (after the update of its body):
// the two reads have one argument list, and a fake keeps one answer for one. It
// swaps its answers when the second "drafts update" has run, which it sees in the
// progress it is given.
type sixFake struct {
	*fakebackend.Fake
	t       *testing.T
	second  []fakebackend.Run
	updates int
	buf     *bytes.Buffer
}

// newSixFake serves runs, of which sixGetBody answers until the second update and
// sixGetSubject after it.
func newSixFake(t *testing.T, runs []fakebackend.Run) *sixFake {
	t.Helper()
	without := func(i int) []fakebackend.Run { return slices.Delete(slices.Clone(runs), i, i+1) }
	return &sixFake{Fake: fakebackend.New(t, without(sixGetSubject)...), t: t, second: without(sixGetBody)}
}

func (s *sixFake) Write(p []byte) (int, error) {
	if s.buf != nil {
		_, _ = s.buf.Write(p)
	}
	if bytes.HasPrefix(p, []byte("ran mail drafts update")) {
		if s.updates++; s.updates == 2 {
			s.Answer(s.t, s.second...)
		}
	}
	return len(p), nil
}

func stageSixConfig(f *sixFake, tmp, out string, progress *bytes.Buffer) Config {
	f.buf = progress
	return Config{Backend: f.Exe, Profile: "test-profile", Stage6: true, Parent: parent4, Out: out, TempDir: tmp, Rand: strings.NewReader(nonceBytes), Progress: f}
}

func TestStageSixMakesAndChangesDraftsAndReadsEachBackAndSendsNothing(t *testing.T) {
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	b := protoncmd.Builder{Profile: "test-profile"}
	f := newSixFake(t, stageSixRuns(t, b, tmp, plusOwn))
	var progress bytes.Buffer
	if err := Run(context.Background(), stageSixConfig(f, tmp, out, &progress)); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	var words []string
	made := []string{parent4, reply1D, reply2D, noSigD, sigD, recipD, attachD, detachD}
	for _, c := range calls {
		stageOne(t, c.Argv, true)
		w := strings.Join(commandWords(c.Argv), " ")
		words = append(words, w)
		if !slices.Contains(c.Argv, "--profile=test-profile") {
			t.Errorf("the profile was not passed: %q", c.Argv)
		}
		// Nothing is sent, and nothing is deleted or listed: no command of the run is one of those.
		if slices.Contains([]string{"mail drafts send", "mail messages send", "mail drafts delete", "mail drafts list", "mail messages delete"}, w) {
			t.Errorf("the run started %q", c.Argv)
		}
		// A reply is a draft or it is not run: only "messages reply --draft=true".
		if w == "mail messages reply" && !slices.Contains(c.Argv, "--draft=true") {
			t.Errorf("a reply that sends: %q", c.Argv)
		}
		// Nothing is acted on by id but the parent and the drafts the run made.
		if i := slices.Index(c.Argv, "--"); i >= 0 {
			for _, id := range c.Argv[i+1:] {
				if !slices.Contains(made, id) {
					t.Errorf("%s acts on %q, which this run did not make and was not given", w, id)
				}
			}
		}
		for _, a := range c.Argv {
			if strings.Contains(a, replyBody) || strings.Contains(a, draftBody) || strings.Contains(a, editedBody) {
				t.Errorf("a body is in argv: %q", c.Argv)
			}
		}
	}
	want := []string{"mail settings addresses list", "mail messages get", "mail messages reply", "mail messages get", "mail messages reply", "mail drafts update", "mail messages get", "mail drafts update", "mail messages get",
		"mail drafts create", "mail messages get", "mail drafts create", "mail messages get",
		"mail drafts create", "mail drafts update", "mail messages get", "mail drafts create", "mail drafts update", "mail messages get",
		"mail drafts create", "mail drafts update", "mail messages get"}
	if !slices.Equal(words, want) || len(calls) != sixCount {
		t.Fatalf("runs:\n got %q\nwant %q", words, want)
	}
	last := func(i int) string { return calls[i].Argv[len(calls[i].Argv)-1] }
	// Each update is of the draft the run before it made, and is read back after.
	for _, u := range [][3]int{{sixReply2, sixUpdateBody, sixGetBody}, {sixReply2, sixUpdateSubject, sixGetSubject}, {sixCreateRecip, sixUpdateRecip, sixGetRecip}, {sixCreateAttach, sixUpdateAttach, sixGetAttach}, {sixCreateDetach, sixUpdateDetach, sixGetDetach}} {
		if last(u[1]) != last(u[2]) {
			t.Errorf("the update (run %d) and its read (run %d) are of different drafts", u[1], u[2])
		}
	}
	// The option is on the four plain drafts that are not the one with a signature, and on the second reply draft; nowhere else.
	for i, wantFlag := range map[int]bool{sixCreateNoSig: true, sixCreateSig: false, sixCreateRecip: true, sixCreateAttach: true, sixCreateDetach: true, sixReply1: false, sixReply2: true} {
		if got := slices.Contains(calls[i].Argv, "--no-signature=true"); got != wantFlag {
			t.Errorf("run %d: --no-signature is %v: %q", i, got, calls[i].Argv)
		}
	}
	// The updates carry what they were asked for and no more; only the one with a body has standard input.
	if c := calls[sixUpdateBody]; c.Stdin != editedBody || !slices.Contains(c.Argv, "--body=-") || !slices.Contains(c.Argv, "--html=false") ||
		slices.ContainsFunc(c.Argv, func(a string) bool { return strings.HasPrefix(a, "--subject") }) {
		t.Errorf("update of the body of the reply draft: %q, stdin %q", c.Argv, c.Stdin)
	}
	if c := calls[sixUpdateSubject]; c.Stdin != "" || !slices.Contains(c.Argv, "--subject="+editedSubject) ||
		slices.ContainsFunc(c.Argv, func(a string) bool { return strings.HasPrefix(a, "--body") || strings.HasPrefix(a, "--html") }) {
		t.Errorf("update of the subject of the reply draft: %q, stdin %q", c.Argv, c.Stdin)
	}
	for _, i := range []int{sixUpdateRecip, sixUpdateAttach, sixUpdateDetach} {
		if calls[i].Stdin != "" || slices.ContainsFunc(calls[i].Argv, func(a string) bool {
			return strings.HasPrefix(a, "--body") || strings.HasPrefix(a, "--html") || strings.HasPrefix(a, "--subject")
		}) {
			t.Errorf("run %d changes more than one field: %q", i, calls[i].Argv)
		}
	}
	if !slices.Contains(calls[sixUpdateRecip].Argv, "--to="+plusOwn) || !slices.Contains(calls[sixUpdateDetach].Argv, "--detach="+attachmentName) {
		t.Errorf("the recipient update or the detach is wrong: %q, %q", calls[sixUpdateRecip].Argv, calls[sixUpdateDetach].Argv)
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("the temporary directory holds %v", entries)
	}
	if !strings.Contains(progress.String(), `the messages of this run have the subject "`+subject+`"`) || !strings.Contains(progress.String(), "leak lint is clean") ||
		!strings.Contains(progress.String(), "left in Drafts") || strings.Count(progress.String(), "still in the thread: yes\n") != 1 {
		t.Errorf("progress: %q", progress.String())
	}

	files := readFiles(t, out)
	for _, o := range []string{parent4, reply1D, reply2D, noSigD, sigD, recipD, attachD, detachD, thread, subject, editedSubject, "0123456789ab", person, plusOwn, external,
		"dana.synthetic", attachmentName, attachmentID, secretBody, tmp, "test-profile"} {
		if strings.Contains(files, o) {
			t.Errorf("an original value reached the output: %q", o)
		}
	}
	set := filepath.Join(out, fixtures.FixturesDir)
	if findings, err := fixtures.LintSet(set); err != nil || len(findings) != 0 {
		t.Errorf("the output fails the leak lint: %v %v", findings, err)
	}
	loaded, err := fixtures.Load(set)
	if err != nil || len(loaded.Entries()) != sixCount-1 { // both reads of the reply draft have one argument list
		t.Fatalf("the output holds %d entries, %v", len(loaded.Entries()), err)
	}
	// The updates of one field each, the body and the subject of the reply among them, are
	// in the set, as argument lists with the flag of the field.
	var updates [][]string
	for _, e := range loaded.Entries() {
		if slices.Contains(e, "update") {
			updates = append(updates, e)
		}
	}
	if len(updates) != 5 {
		t.Fatalf("%d updates were recorded", len(updates))
	}
	var detaches int
	for _, u := range updates {
		if slices.ContainsFunc(u, func(a string) bool { return strings.HasPrefix(a, "--detach=") }) {
			detaches++
		}
	}
	if detaches != 1 {
		t.Errorf("%d of the recorded updates have --detach", detaches)
	}
}

// With a second enabled address the recipient list is replaced by that one, not by
// a "+tag" form of the first.
func TestStageSixReplacesTheRecipientsWithAnotherOwnAddressWhenThereIsOne(t *testing.T) {
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	b := protoncmd.Builder{Profile: "test-profile"}
	two := strings.Replace(addressList, `],"count":1,"total":1}`, `,{"id":"`+otherAddr+`","email":"`+otherOwn+`","status":1,"send":1,"receive":1}],"count":2,"total":2}`, 1)
	runs := stageSixRuns(t, b, tmp, otherOwn)
	runs[sixAddresses].Stdout = two
	f := newSixFake(t, runs)
	// The first address that can send is the one the drafts are to.
	if err := Run(context.Background(), stageSixConfig(f, tmp, out, nil)); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.Calls(t)[sixUpdateRecip].Argv, "--to="+otherOwn) {
		t.Errorf("the recipients were updated to %q", f.Calls(t)[sixUpdateRecip].Argv)
	}
}

// Whatever the reads of the drafts do not show stops the run. Nothing after the step
// is run, nothing is sent (no step of the run sends), and nothing is kept.
func TestStageSixStopsAtWhatTheReadsDoNotShow(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	own := []string{person}
	for name, c := range map[string]struct {
		step   int
		answer string
		want   string
	}{
		"a reply draft to the sender of the parent":           {sixGet1, sixDraft(reply1D, thread, "Re: "+subject, "x", []string{external}), "not one of the profile's own"},
		"a reply draft with no recipient":                     {sixGet1, sixDraft(reply1D, thread, "Re: "+subject, "x", nil), "no recipient"},
		"a reply draft from another address":                  {sixGet1, strings.Replace(sixDraft(reply1D, thread, "Re: "+subject, "x", own), `"Address":"`+person+`","Name"`, `"Address":"`+otherOwn+`","Name"`, 1), "not from the address"},
		"a reply draft in another thread":                     {sixGet1, sixDraft(reply1D, thread2, "Re: "+subject, "x", own), "not in the conversation"},
		"a reply draft with no conversation":                  {sixGet1, sixDraft(reply1D, "", "Re: "+subject, "x", own), "not in the conversation"},
		"a body update that took the draft out of the thread": {sixGetBody, sixDraft(reply2D, thread2, "Re: "+subject, editedBody, own), "no longer in the conversation"},
		"a body update that changed the subject":              {sixGetBody, sixDraft(reply2D, thread, editedSubject, editedBody, own), "changed its subject"},
		"a body update that sent the draft to someone else":   {sixGetBody, sixDraft(reply2D, thread, "Re: "+subject, editedBody, []string{external}), "not one of the profile's own"},
		"a body update that lost a recipient":                 {sixGetBody, sixDraft(reply2D, thread, "Re: "+subject, editedBody, []string{person, otherOwn}), "not one of the profile's own"},
		"a subject update that did not change the subject":    {sixGetSubject, sixDraft(reply2D, thread, "Re: "+subject, editedBody, own), "did not change its subject"},
		"a no-signature draft that holds a signature":         {sixGetNoSig, sixDraft(noSigD, "c1", "s", draftBody+signatureText, own), "holds more than its body"},
		"a draft with the signature that holds none":          {sixGetSig, sixDraft(sigD, "c2", "s", draftBody, own), "holds no signature"},
		"a recipient list that was added to":                  {sixGetRecip, sixDraft(recipD, "c3", "s", draftBody, []string{person, plusOwn}), "did not leave the one address"},
		"a recipient list that was not changed":               {sixGetRecip, sixDraft(recipD, "c3", "s", draftBody, own), "did not leave the one address"},
		"a recipient list that is the wrong address":          {sixGetRecip, sixDraft(recipD, "c3", "s", draftBody, []string{otherOwn}), "did not leave the one address"},
		"an attachment that was not added":                    {sixGetAttach, sixDraft(attachD, "c4", "s", draftBody, own), "did not leave exactly it"},
		"an attachment of another name":                       {sixGetAttach, sixDraft(attachD, "c4", "s", draftBody, own, "other.txt"), "did not leave exactly it"},
		"two attachments":                                     {sixGetAttach, sixDraft(attachD, "c4", "s", draftBody, own, attachmentName, attachmentName), "did not leave exactly it"},
		"an attachment that was not removed":                  {sixGetDetach, sixDraft(detachD, "c5", "s", draftBody, own, attachmentName), "left one on the draft"},
		"an update that printed the result of a create":       {sixUpdateBody, draftResult("created", "x", reply2D), "nothing was kept"},
		"an update that printed another id":                   {sixUpdateRecip, updatedResult(sigD), "did not name the one draft"},
		"an update that printed no id":                        {sixUpdateAttach, `{"action":"updated","count":1,"dry_run":false,"kind":"draft"}`, "did not name the one draft"},
		"an update of two drafts":                             {sixUpdateDetach, `{"action":"updated","count":2,"dry_run":false,"ids":["` + detachD + `","` + sigD + `"],"kind":"draft"}`, "did not name the one draft"},
		"an update that was a dry run":                        {sixUpdateRecip, strings.Replace(updatedResult(recipD), `"dry_run":false`, `"dry_run":true`, 1), "nothing was kept"},
	} {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageSixRuns(t, b, tmp, plusOwn)
		runs[c.step].Stdout = c.answer
		f := newSixFake(t, runs)
		err := Run(context.Background(), stageSixConfig(f, tmp, out, nil))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if n := len(f.Calls(t)); n != c.step+1 {
			t.Errorf("%s: %d runs, the one that was refused must be the last (%d)", name, n, c.step+1)
		}
		for _, call := range f.Calls(t) {
			if w := strings.Join(commandWords(call.Argv), " "); w == "mail drafts send" || w == "mail messages send" {
				t.Errorf("%s: %q was run", name, call.Argv)
			}
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: something was written", name)
		}
		if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
			t.Errorf("%s: the temporary directory holds %v", name, entries)
		}
	}
}

// A step that fails ends the run, keeps nothing and runs nothing after it.
func TestStageSixThatFailsAtAnyStepKeepsNothingAndRunsNothingAfterIt(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for step := range sixCount {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageSixRuns(t, b, tmp, plusOwn)
		runs[step].Stdout, runs[step].Stderr, runs[step].Exit = "", "Error: the backend said no\n", 5
		f := newSixFake(t, runs)
		err := Run(context.Background(), stageSixConfig(f, tmp, out, nil))
		if err == nil || !strings.Contains(err.Error(), "nothing was kept") {
			t.Errorf("step %d: %v", step, err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("step %d: something was written: %v", step, statErr)
		}
		if n := len(f.Calls(t)); n != step+1 {
			t.Errorf("step %d: %d runs, the failing one must be the last", step, n)
		}
	}
}

// What the profile and the parent must be, checked before anything is made.
func TestStageSixMakesNothingWithoutAnAddressAndAParentItCanReplyTo(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	own := []string{person}
	for name, c := range map[string]struct {
		step   int
		answer string
		calls  int
	}{
		"no address":                              {sixAddresses, `{"addresses":[],"count":0,"total":0}`, 1},
		"a disabled address":                      {sixAddresses, strings.Replace(addressList, `"status":1`, `"status":0`, 1), 1},
		"an address that cannot send":             {sixAddresses, strings.Replace(addressList, `"send":1`, `"send":0`, 1), 1},
		"a parent from the profile's own address": {sixParent, fourMessage(parent4, person, own, nil, nil, m2), 2},
		"a parent with another address id":        {sixParent, fourMessage(parent4, external, own, nil, nil, otherAddr), 2},
		"a parent with no conversation":           {sixParent, strings.Replace(fourMessage(parent4, external, own, nil, nil, m2), `"conversation_id":"`+thread+`",`, ``, 1), 2},
	} {
		tmp := t.TempDir()
		runs := stageSixRuns(t, b, tmp, plusOwn)
		runs[c.step].Stdout = c.answer
		f := newSixFake(t, runs)
		err := Run(context.Background(), stageSixConfig(f, tmp, filepath.Join(t.TempDir(), "out"), nil))
		if err == nil || !strings.Contains(err.Error(), "nothing was") {
			t.Errorf("%s: %v", name, err)
		}
		if n := len(f.Calls(t)); n != c.calls {
			t.Errorf("%s: %d runs, want %d", name, n, c.calls)
		}
		for _, call := range f.Calls(t) {
			if w := strings.Join(commandWords(call.Argv), " "); w == "mail drafts create" || w == "mail messages reply" || w == "mail drafts update" {
				t.Errorf("%s: %q was run before the checks were done", name, call.Argv)
			}
		}
	}
}

func TestStageSixNeedsAProfileAndAParentAndKnowsItsFlags(t *testing.T) {
	for name, cfg := range map[string]Config{
		"no parent":    {Backend: "x", Out: "x", Profile: "p", Stage6: true},
		"offline":      {Backend: "x", Out: "x", Offline: true, Stage6: true, Parent: parent4},
		"stage 2":      {Backend: "x", Out: "x", Profile: "p", Stage2: true, Stage6: true, Parent: parent4},
		"stage 3":      {Backend: "x", Out: "x", Profile: "p", Stage3: true, Stage6: true, Parent: parent4},
		"stage 4":      {Backend: "x", Out: "x", Profile: "p", Stage4: true, Stage6: true, Parent: parent4},
		"stage 5":      {Backend: "x", Out: "x", Profile: "p", Stage5: true, Stage6: true, Parent: parent4},
		"a label":      {Backend: "x", Out: "x", Profile: "p", Label: "L", Stage6: true, Parent: parent4},
		"a plus-alias": {Backend: "x", Out: "x", Profile: "p", PlusParent: parent4, Stage6: true, Parent: parent4},
		"nobody":       {Backend: "x", Out: "x", Stage6: true, Parent: parent4},
	} {
		if err := Run(context.Background(), cfg); err == nil {
			t.Errorf("%s: a stage-6 recording was accepted", name)
		}
	}
	for name, args := range map[string][]string{
		"stage 6 without a parent": {"--stage6", "p"},
		"stage 6 and stage 2":      {"--stage6", "--parent", parent4, "--stage2", "p"},
		"stage 6 and stage 4":      {"--stage6", "--parent", parent4, "--stage4", "p"},
		"stage 6 and stage 5":      {"--stage6", "--parent", parent4, "--stage5", "p"},
		"stage 6 and offline":      {"--stage6", "--parent", parent4, "--offline"},
		"stage 6 and a label":      {"--stage6", "--parent", parent4, "--label", "L", "p"},
		"stage 6 and a folder":     {"--stage6", "--parent", parent4, "--folder", "F", "p"},
		"stage 6 and a plus":       {"--stage6", "--parent", parent4, "--plus-parent", parent4, "p"},
		"stage 6 without profile":  {"--stage6", "--parent", parent4},
	} {
		code, out, errOut := cli(t, nil, args...)
		if code != 2 || out != "" || !strings.Contains(errOut, "usage: fixturerecord") || !strings.Contains(errOut, "--stage6") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out, errOut)
		}
	}
}

// A parent that is not a full id (the backend would take it for text to search for)
// is refused before any run of the backend.
func TestStageSixRefusesAParentThatIsNotAFullIDBeforeRunningAnything(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for _, parent := range []string{"a subject to search for", "short", "-x"} {
		tmp := t.TempDir()
		f := newSixFake(t, stageSixRuns(t, b, tmp, plusOwn))
		cfg := stageSixConfig(f, tmp, filepath.Join(t.TempDir(), "out"), nil)
		cfg.Parent = parent
		if err := Run(context.Background(), cfg); err == nil {
			t.Errorf("%q: accepted", parent)
		}
		if n := len(f.Calls(t)); n != 0 {
			t.Errorf("%q: %d runs", parent, n)
		}
	}
}

func TestSecondAddressIsAnotherOwnAddressOrThePlusFormOfTheFirst(t *testing.T) {
	acct := account{emails: map[string]bool{"b@x.test": true, "a@x.test": true, "c@x.test": true}}
	if got := secondAddress(acct, "A@x.test"); got != "b@x.test" {
		t.Errorf("another address: %q", got)
	}
	one := account{emails: map[string]bool{"a@x.test": true}}
	if got := secondAddress(one, "a@x.test"); got != "a+fixturerecord@x.test" {
		t.Errorf("the plus form: %q", got)
	}
}

// The update of the subject alone may take the reply draft out of the thread: the run
// says so with one line, goes on, and records the rest.
func TestStageSixSaysWhenTheUpdateOfTheSubjectTookTheReplyDraftOutOfTheThread(t *testing.T) {
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	b := protoncmd.Builder{Profile: "test-profile"}
	runs := stageSixRuns(t, b, tmp, plusOwn)
	runs[sixGetSubject].Stdout = sixDraft(reply2D, thread2, editedSubject, editedBody, []string{person})
	f := newSixFake(t, runs)
	var progress bytes.Buffer
	if err := Run(context.Background(), stageSixConfig(f, tmp, out, &progress)); err != nil {
		t.Fatal(err)
	}
	if n := len(f.Calls(t)); n != sixCount {
		t.Errorf("%d runs, want all %d", n, sixCount)
	}
	if got := progress.String(); strings.Count(got, "still in the thread: no\n") != 1 || strings.Contains(got, "still in the thread: yes") {
		t.Errorf("progress: %q", got)
	}
}
