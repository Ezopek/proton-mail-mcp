package fixtures

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// A person as the pinned backend prints one in "from", "to", "cc" and "bcc": Proton's
// raw map, with every key a recording has shown and the id of a contact.
func rawPerson(name, addr, contact, group, bimi string, shown, proton, simple int) string {
	b := "null"
	if bimi != "" {
		b = `"` + bimi + `"`
	}
	return `{"Name":"` + name + `","Address":"` + addr + `","ContactID":"` + contact + `","Group":"` + group +
		`","BimiSelector":` + b + `,"DisplaySenderImage":` + strconv.Itoa(shown) + `,"IsProton":` + strconv.Itoa(proton) + `,"IsSimpleLogin":` + strconv.Itoa(simple) + `}`
}

// getWithEveryKey is a "messages get" output, with a value under every key the
// pinned v5.10.1 can print for one (mail.Full and mail.Attachment) and every key
// of a raw person map that is known. Nothing in it comes from a mailbox.
var getWithEveryKey = `{"id":"synthetic-message-identifier-0001","conversation_id":"synthetic-thread-identifier-0002",` +
	`"subject":"Synthetic Quarterly Statement",` +
	`"from":` + rawPerson("Dora Synthetic", "dora.synthetic@mail.synthetic.test", "synthetic-contact-0003", "", "", 1, 0, 1) + `,` +
	`"to":[` + rawPerson("Erik Synthetic", "erik.synthetic@mail.synthetic.test", "synthetic-contact-0004", "Synthetic Team", "synthetic-selector", 0, 1, 0) + `],` +
	`"cc":[` + rawPerson("Fay Synthetic", "fay.synthetic@mail.synthetic.test", "synthetic-contact-0005", "", "", 0, 0, 0) + `],` +
	`"bcc":[` + rawPerson("Gus Synthetic", "gus.synthetic@mail.synthetic.test", "synthetic-contact-0006", "", "", 1, 1, 1) + `],` +
	`"time":1893456000,"expires":1893459999,"body":"<p>Synthetic payment for 0042 is due.</p>","mime_type":"text/html",` +
	`"address_id":"synthetic-address-identifier-0007",` +
	`"attachments":[{"id":"synthetic-attachment-identifier-0008","name":"synthetic-statement-0042.pdf","size":3333,"mime_type":"application/pdf","disposition":"attachment"},` +
	`{"id":"synthetic-attachment-identifier-0009","name":"synthetic-logo.png","size":4444,"mime_type":"image/png","disposition":"inline"}],` +
	`"signature":"verified","dmarc_failed":true,"marked_legitimate":true,"phishing":true,"suspicious":true,` +
	`"receipt_requested":true,"receipt_sent":true,"receipt_due":true,"links_cleaned":2,"skipped":0}`

// scalars is every scalar of a JSON text, as JSON, under the nearest key.
func scalars(t *testing.T, s string) map[string][]string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	var walk func(key string, v any)
	walk = func(key string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				walk(k, e)
			}
		case []any:
			for _, e := range x {
				walk(key, e)
			}
		default:
			b, _ := json.Marshal(x)
			out[key] = append(out[key], string(b))
		}
	}
	walk("", v)
	for _, vs := range out {
		sort.Strings(vs) // a map has no order to rely on
	}
	return out
}

func TestAMessageGetWithEveryKeyIsScrubbedAndPassesTheLint(t *testing.T) {
	argv := []string{"mail", "messages", "get", "--output=json", "--dry-run=true", "--", "synthetic-message-identifier-0001"}
	r := NewRecorder()
	if err := r.Record(argv, []byte(getWithEveryKey), nil, 0); err != nil {
		t.Fatal(err)
	}
	dir := writeSet(t, r)
	if fs, err := LintSet(dir); err != nil || len(fs) != 0 {
		t.Fatalf("findings %v, err %v", fs, err)
	}
	all := readAll(t, dir)
	for _, original := range []string{"synthetic", "Quarterly", "Team", "1893456000", "1893459999", "3333", "4444", "0042", "dora", "erik", "Gus"} {
		if strings.Contains(all, original) {
			t.Errorf("%q survived in %s", original, all)
		}
	}

	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, ok := set.Lookup(set.Entries()[0])
	if !ok {
		t.Fatal("the run was not recorded")
	}
	got := scalars(t, string(res.Stdout))
	// What stays is what the tables of docs/recording.md keep: the flags, a small
	// count, the constants of a part and the words of the recording's own synthetic
	// values. Everything else has been replaced.
	for key, want := range map[string][]string{
		"DisplaySenderImage": {"1", "0", "0", "1"}, "IsProton": {"0", "1", "0", "1"}, "IsSimpleLogin": {"1", "0", "0", "1"},
		"dmarc_failed": {"true"}, "marked_legitimate": {"true"}, "phishing": {"true"}, "suspicious": {"true"},
		"receipt_requested": {"true"}, "receipt_sent": {"true"}, "receipt_due": {"true"},
		"links_cleaned": {"2"}, "skipped": {"0"}, "size": {"1024", "1024"},
		"mime_type": {`"text/html"`, `"application/pdf"`, `"image/png"`}, "disposition": {`"attachment"`, `"inline"`},
		"body": {`"` + SyntheticBody + `"`},
	} {
		sort.Strings(want)
		if strings.Join(got[key], ",") != strings.Join(want, ",") {
			t.Errorf("%s: %v, want %v", key, got[key], want)
		}
	}
	// A null stays null, an empty group stays empty, and a selector or a group
	// that holds text is a placeholder.
	for key, empty := range map[string]string{"BimiSelector": "null", "Group": `""`} {
		var text, kept int
		for _, v := range got[key] {
			switch {
			case v == empty:
				kept++
			case strings.HasPrefix(v, `"name-`):
				text++
			}
		}
		if text != 1 || kept != 3 {
			t.Errorf("%s: %v", key, got[key])
		}
	}
}

func TestAFlagOfAPersonThatIsNotOneBitStopsTheRecording(t *testing.T) {
	for name, stdout := range map[string]string{
		"a flag of 7":      `{"from":{"Address":"a@synthetic.test","IsProton":7}}`,
		"a negative flag":  `{"from":{"Address":"a@synthetic.test","DisplaySenderImage":-1}}`,
		"a flag of 1.5":    `{"to":[{"Address":"a@synthetic.test","IsSimpleLogin":1.5}]}`,
		"an unknown field": `{"from":{"Address":"a@synthetic.test","Reputation":1}}`,
	} {
		if err := NewRecorder().Record([]string{"mail", "messages", "get", "--output=json"}, []byte(stdout), nil, 0); err == nil {
			t.Errorf("%s was recorded", name)
		}
	}
}

func TestTheLintFlagsAPersonFlagThatIsNotOneBit(t *testing.T) {
	for _, lit := range []string{"7", "-1", "1.5"} {
		fs := check("x", `{"from":{"IsProton":`+lit+`}}`, modeJSON, nil)
		if len(fs) != 1 || fs[0].Kind != KindNumber {
			t.Errorf("IsProton %s: findings %v", lit, fs)
		}
	}
	if fs := check("x", `{"from":{"IsProton":1,"DisplaySenderImage":0,"IsSimpleLogin":false}}`, modeJSON, nil); len(fs) != 0 {
		t.Errorf("flags: findings %v", fs)
	}
}
