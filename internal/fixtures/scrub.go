package fixtures

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Ezopek/proton-mail-mcp/internal/redact"
)

// Kind is the sort of value a placeholder stands for.
type Kind string

const (
	KindID    Kind = "id"
	KindUID   Kind = "uid"
	KindEmail Kind = "email"
	KindName  Kind = "name"
	KindToken Kind = "token"
	KindURL   Kind = "url"
	KindBody  Kind = "body"
)

// The kinds of number the lint reports. None is a kind of placeholder: a number is
// recognised by its shape, never listed in a manifest.
const (
	KindTime   Kind = "time"
	KindSize   Kind = "size"
	KindTotal  Kind = "total"
	KindNumber Kind = "number"
)

// exampleHost is the reserved host (RFC 2606) every placeholder e-mail and URL
// uses.
const exampleHost = "example.test"

// minLearned is the shortest value that is also replaced where no key or shape
// marks it: shorter ones would mask ordinary words.
const minLearned = 3

const emailPattern = `[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+`

var (
	urlRe        = regexp.MustCompile(`https?://[^\s"'<>\\)\]]+`)
	emailRe      = regexp.MustCompile(emailPattern)
	wholeEmailRe = regexp.MustCompile(`^` + emailPattern + `$`)
	quotedRe     = regexp.MustCompile(`"((?:[^"\\\n]|\\.)*)"`)
	wordRe       = regexp.MustCompile(`[A-Za-z0-9._~+/=-]{8,}`)
)

// plainKeys are the JSON keys whose string values are structure, not content:
// they say what kind of thing a record is, never who or what it is about. Every
// other string in a JSON document is scrubbed, so a field the recorder has
// never seen cannot carry prose into a fixture.
var plainKeys = map[string]bool{"mimetype": true, "disposition": true, "color": true, "action": true, "kind": true, "field": true, "comparator": true}

// keyKind says what the string under a JSON key is. Identifiers, secrets and
// addresses are told apart; everything else that is not plain is content and
// counts as a name. It is the one table to extend when real output shows other
// field names.
func keyKind(key string) Kind {
	n := normKey(key)
	switch {
	case strings.HasSuffix(n, "body"):
		return KindBody
	case strings.HasSuffix(n, "uid"):
		return KindUID
	case n == "labels", n == "parent", strings.HasSuffix(n, "id"), strings.HasSuffix(n, "ids"):
		return KindID
	case secretKey(key):
		return KindToken
	case plainKeys[n]:
		return ""
	}
	return KindName
}

// normKey is a key in lower case without separators, the form every table of
// keys is written in.
func normKey(key string) string {
	return strings.NewReplacer("_", "", "-", "", ".", "").Replace(strings.ToLower(key))
}

// secretKey asks the redactor whether a value under this key would be masked
// because of the key's name alone.
func secretKey(key string) bool {
	if strings.ContainsAny(key, `"\`) {
		return false
	}
	probe := `{"` + key + `":"x"}`
	return redact.WithoutLongRuns(probe) != probe
}

type mode int

const (
	modeArgv    mode = iota // one argument: no JSON, no quoting
	modeOperand             // one argument after "--": as modeArgv, but never a flag, whatever it starts with
	modeText                // free text: quoted strings are names
	modeJSON                // a JSON document: values are classified by their key
)

func modeOf(s string, argv bool) mode {
	switch {
	case argv:
		return modeArgv
	case isJSON(s):
		return modeJSON
	}
	return modeText
}

// isJSON reports whether s is one JSON value or several, one after the other:
// a read of a message that answers an invitation prints a second object. Every
// value is scrubbed by its keys.
func isJSON(s string) bool {
	dec := json.NewDecoder(strings.NewReader(s))
	any := false
	for {
		var v json.RawMessage
		err := dec.Decode(&v)
		if errors.Is(err, io.EOF) {
			return any
		}
		if err != nil {
			return false
		}
		any = true
	}
}

type span struct {
	start, end int
	kind       Kind
	pri        int // lower wins an overlap
}

// jstr is one scalar value of a JSON document and the nearest key above it. A
// string's span is its content (between the quotes); a number's or a bool's (lit)
// is its literal. obj says which object holds it, so that siblings can be found.
type jstr struct {
	key        string
	start, end int
	lit        bool
	obj        int
}

// jsonValues lists the string values of a valid JSON document in order. An
// array's elements take the key of the array.
func jsonValues(s string) []jstr {
	var out []jstr
	for _, v := range jsonScalars(s) {
		if !v.lit {
			out = append(out, v)
		}
	}
	return out
}

// jsonScalars lists the strings, numbers and bools of a valid JSON document in
// order, with the same keys as jsonValues.
func jsonScalars(s string) []jstr {
	type frame struct {
		obj, wantKey bool
		key          string
		id           int
	}
	var (
		stack []frame
		out   []jstr
		prev  int
	)
	objects := 0
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	for {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		end := int(dec.InputOffset())
		start := prev
		for start < end && strings.IndexByte(" \t\r\n,:", s[start]) >= 0 {
			start++
		}
		prev = end
		var top *frame
		if len(stack) > 0 {
			top = &stack[len(stack)-1]
		}
		valueDone := func() {
			if top != nil && top.obj {
				top.wantKey = true
			}
		}
		switch v := tok.(type) {
		case json.Delim:
			switch v {
			case '{':
				objects++
				stack = append(stack, frame{obj: true, wantKey: true, id: objects})
			case '[':
				k := ""
				if top != nil {
					k = top.key
				}
				stack = append(stack, frame{key: k})
			default:
				stack = stack[:len(stack)-1]
				if len(stack) > 0 && stack[len(stack)-1].obj {
					stack[len(stack)-1].wantKey = true
				}
			}
		case string:
			switch {
			case top != nil && top.obj && top.wantKey:
				top.key, top.wantKey = v, false
			default:
				k := ""
				if top != nil {
					k = top.key
				}
				out = append(out, jstr{key: k, start: start + 1, end: end - 1})
				valueDone()
			}
		case json.Number, bool:
			k, id := "", 0
			if top != nil {
				k = top.key
				if top.obj {
					id = top.id
				}
			}
			out = append(out, jstr{key: k, start: start, end: end, lit: true, obj: id})
			valueDone()
		default:
			valueDone()
		}
	}
}

// argModes is the mode of every argument of argv: an argument after the first "--"
// is an operand (an id, which may start with "-"), never a flag.
func argModes(argv []string) []mode {
	out := make([]mode, len(argv))
	for i := range out {
		out[i] = modeArgv
	}
	if i := slices.Index(argv, "--"); i >= 0 {
		for j := i + 1; j < len(out); j++ {
			out[j] = modeOperand
		}
	}
	return out
}

// flagPrefix is the `--name=` of an argument. The Backend is always called with
// --name=value, and the name is not a value.
var flagPrefix = regexp.MustCompile(`^--?[A-Za-z][A-Za-z0-9-]*=`)

// nameFlags are the arguments whose value is a name of the account's: a label
// (--label=), a folder (--into=) or a filter (--name=, which only the filter commands
// pass). A name is a name whatever it is made of and however short, so the whole
// value is replaced. The four system folders that --into= may also name are
// public words and stay.
var nameFlags = []string{"--label=", "--into=", "--name="}

var systemFolders = []string{"inbox", "archive", "spam", "trash"}

// conditionFlag is the argument of a filter condition, "FIELD [not] COMPARATOR
// VALUE". The words that say how the condition reads are structure; the value is
// what the filter looks for and is replaced whole, with any spaces it has.
const conditionFlag = "--if="

// scrubDetect is detect for the scrubber, which knows one value by its key
// alone: what follows a flag of nameFlags, and the value of a condition. The lint
// does not, and judges every argument by its shape.
func scrubDetect(s string, m mode) []span {
	if m == modeArgv {
		if sp, ok := flagValueSpan(s); ok {
			return []span{sp}
		}
	}
	return detect(s, m)
}

// flagValueSpan is the span of the value that a flag argument is known to hold.
func flagValueSpan(s string) (span, bool) {
	off := valueStart(s, modeArgv)
	flag, value := s[:off], s[off:]
	switch {
	case value == "":
		return span{}, false
	case slices.Contains(nameFlags, flag):
		if flag == "--into=" && slices.Contains(systemFolders, strings.ToLower(value)) {
			return span{}, false
		}
		return span{off, len(s), KindName, 0}, true
	case flag == conditionFlag:
		// The field, "not" if there is one, the comparator; the rest is the value.
		_, rest, _ := strings.Cut(value, " ")
		word, rest, _ := strings.Cut(rest, " ")
		if word == "not" {
			_, rest, _ = strings.Cut(rest, " ")
		}
		if rest != "" {
			return span{len(s) - len(rest), len(s), KindName, 0}, true
		}
	}
	return span{}, false
}

// valueStart is where the part of s that can hold a value begins: after the
// `--name=` of a flag argument, else at the start.
func valueStart(s string, m mode) int {
	if m == modeArgv {
		if l := flagPrefix.FindStringIndex(s); l != nil {
			return l[1]
		}
	}
	return 0
}

// detect finds the values of s that are scrubbed or, in the lint, leaked.
func detect(s string, m mode) []span {
	off := valueStart(s, m)
	spans := detectIn(s[off:], m)
	for i := range spans {
		spans[i].start += off
		spans[i].end += off
	}
	return spans
}

func detectIn(s string, m mode) []span {
	var all []span
	if m == modeJSON {
		for _, js := range jsonValues(s) {
			k := keyKind(js.key)
			if k == "" || js.end <= js.start {
				continue
			}
			if k == KindID && js.end-js.start < minLearned && isDigits(s[js.start:js.end]) {
				continue // the short IDs of the system folders ("0", "5") are structure; "Fz" is a name
			}
			if k == KindName && wholeEmailRe.MatchString(s[js.start:js.end]) {
				k = KindEmail // an address under any key is scrubbed as an address
			}
			all = append(all, span{js.start, js.end, k, 0})
		}
	}
	for _, l := range urlRe.FindAllStringIndex(s, -1) {
		end := l[0] + len(strings.TrimRight(s[l[0]:l[1]], ".,;:!?"))
		all = append(all, span{l[0], end, KindURL, 1})
	}
	for _, l := range emailRe.FindAllStringIndex(s, -1) {
		all = append(all, span{l[0], l[1], KindEmail, 2})
	}
	if m == modeText {
		for _, l := range quotedRe.FindAllStringSubmatchIndex(s, -1) {
			if l[3] > l[2] {
				all = append(all, span{l[2], l[3], KindName, 3})
			}
		}
	}
	for _, l := range wordRe.FindAllStringIndex(s, -1) {
		if w := s[l[0]:l[1]]; redact.String(w) != w {
			all = append(all, span{l[0], l[1], KindToken, 4})
		}
	}
	return resolve(all)
}

// resolve keeps the winner of every overlap (lower pri, then longer) and
// returns the rest in text order.
func resolve(all []span) []span {
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].pri != all[j].pri {
			return all[i].pri < all[j].pri
		}
		return all[i].end-all[i].start > all[j].end-all[j].start
	})
	var kept []span
	for _, c := range all {
		clash := false
		for _, k := range kept {
			if c.start < k.end && k.start < c.end {
				clash = true
				break
			}
		}
		if !clash {
			kept = append(kept, c)
		}
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].start < kept[j].start })
	return kept
}

func isDigits(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
}

func isAlnum(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// occurrences finds every whole-word occurrence of a learned value in s; in a
// JSON document only inside string values, never in keys.
func occurrences(s string, m mode, learned map[string]Kind) []span {
	// In an argument a flag's name is never a value.
	pri, off := 5, 0
	if m == modeArgv || m == modeOperand {
		pri, off = 3, valueStart(s, m)
	}
	var allowed []jstr
	if m == modeJSON {
		allowed = jsonValues(s)
	}
	vals := make([]string, 0, len(learned))
	for v := range learned {
		vals = append(vals, v)
	}
	sort.Strings(vals)
	var out []span
	for _, v := range vals {
		for from := off; ; {
			i := strings.Index(s[from:], v)
			if i < 0 {
				break
			}
			a := from + i
			b := a + len(v)
			from = a + 1
			if a > 0 && isAlnum(s[a-1]) && isAlnum(v[0]) || b < len(s) && isAlnum(s[b]) && isAlnum(v[len(v)-1]) {
				continue
			}
			if m == modeJSON && !within(allowed, a, b) {
				continue
			}
			out = append(out, span{a, b, learned[v], pri})
		}
	}
	return out
}

// unescapeJSON is the value a JSON string spells, or raw itself when it is not
// the content of one.
func unescapeJSON(raw string) string {
	var s string
	if json.Unmarshal([]byte(`"`+raw+`"`), &s) != nil {
		return raw
	}
	return s
}

func within(vals []jstr, a, b int) bool {
	for _, v := range vals {
		if a >= v.start && b <= v.end {
			return true
		}
	}
	return false
}

// Scrubber turns values into placeholders. It remembers, in memory only, every
// value it has seen, so that a value found by its key in one place is replaced
// everywhere it appears afterwards or before in the same recording.
type Scrubber struct {
	learned      map[string]Kind   // original -> kind; never written anywhere
	learnedPri   map[string]int    // the strongest evidence for that kind (lower is stronger)
	clock        *clock            // the synthetic times given so far; never written anywhere
	assigned     map[string]string // kind and original -> placeholder; never written anywhere
	counts       map[Kind]int      // placeholders handed out per kind
	placeholders map[string]Kind   // placeholder -> kind; listed in the manifest
	pending      map[string]Kind   // placeholders of the record in progress
}

func newScrubber() *Scrubber {
	return &Scrubber{learned: map[string]Kind{}, learnedPri: map[string]int{}, clock: newClock(), assigned: map[string]string{},
		counts: map[Kind]int{}, placeholders: map[string]Kind{}, pending: map[string]Kind{}}
}

type text struct {
	s string
	m mode
}

// scrubAll scrubs the texts of one record together: values found in any of
// them are replaced in all of them.
func (sc *Scrubber) scrubAll(texts []text) []string {
	learn := func(v string, sp span) {
		if p, seen := sc.learnedPri[v]; len(v) >= minLearned && (!seen || sp.pri < p) {
			sc.learned[v], sc.learnedPri[v] = sp.kind, sp.pri
		}
	}
	for _, t := range texts {
		for _, sp := range scrubDetect(t.s, t.m) {
			v := t.s[sp.start:sp.end]
			learn(v, sp)
			// A JSON string spells & < > " \ in escapes; the same value is written
			// plainly in an argument or in free text.
			if t.m == modeJSON {
				learn(unescapeJSON(v), sp)
			}
		}
	}
	out := make([]string, len(texts))
	for i, t := range texts {
		spans := resolve(append(scrubDetect(t.s, t.m), occurrences(t.s, t.m, sc.learned)...))
		var b strings.Builder
		last := 0
		for _, sp := range spans {
			b.WriteString(t.s[last:sp.start])
			v, kind := t.s[sp.start:sp.end], sp.kind
			// One value, one kind, wherever it was found, except that a body is always
			// the synthetic body and never takes the kind of an equal subject or name.
			if k, ok := sc.learned[v]; ok && kind != KindBody && k != KindBody {
				kind = k
			}
			// The value is the same however a JSON string spells it.
			if t.m == modeJSON {
				v = unescapeJSON(v)
			}
			b.WriteString(sc.placeholder(kind, v))
			last = sp.end
		}
		b.WriteString(t.s[last:])
		out[i] = b.String()
	}
	return out
}

// SyntheticBody stands for every message body, whatever it said.
const SyntheticBody = "Synthetic message body."

// placeholder is the next number of its kind, given to a value the first time it
// is seen and kept for it for the rest of the recording. It depends on the order
// in which values were seen and never on the value itself, so a placeholder tells
// nothing about the original, not even to someone who can guess it.
func (sc *Scrubber) placeholder(kind Kind, v string) string {
	key := string(kind) + "\x00" + v
	p, ok := sc.assigned[key]
	if !ok {
		sc.counts[kind]++
		p = build(kind, sc.counts[kind])
		sc.assigned[key] = p
	}
	sc.pending[p] = kind
	return p
}

func build(kind Kind, n int) string {
	i := strconv.Itoa(n)
	switch kind {
	case KindEmail:
		return "user-" + i + "@" + exampleHost
	case KindURL:
		return "https://" + exampleHost + "/url-" + i
	case KindBody:
		return SyntheticBody
	}
	return string(kind) + "-" + i
}
