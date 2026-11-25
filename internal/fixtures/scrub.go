package fixtures

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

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
)

// exampleHost is the reserved host (RFC 2606) every placeholder e-mail and URL
// uses.
const exampleHost = "example.test"

// minLearned is the shortest value that is also replaced where no key or shape
// marks it: shorter ones would mask ordinary words.
const minLearned = 3

// keep is what a placeholder copies from the original unchanged (line ends
// included, so a body keeps its lines). Everything else that is not a letter or
// a digit becomes "_", so a placeholder is always safe inside a JSON string
// without escaping.
const keep = " \n\r\t-_.@:/?&=#+%~,;!()[]"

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
var plainKeys = map[string]bool{"mimetype": true, "disposition": true, "color": true}

// keyKind says what the string under a JSON key is. Identifiers, secrets and
// addresses are told apart; everything else that is not plain is content and
// counts as a name. It is the one table to extend when real output shows other
// field names.
func keyKind(key string) Kind {
	n := strings.NewReplacer("_", "", "-", "", ".", "").Replace(strings.ToLower(key))
	switch {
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
	modeArgv mode = iota // one argument: no JSON, no quoting
	modeText             // free text: quoted strings are names
	modeJSON             // a JSON document: values are classified by their key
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

// jstr is one string value of a JSON document: its content (between the quotes)
// and the nearest key above it.
type jstr struct {
	key        string
	start, end int
}

// jsonValues lists the string values of a valid JSON document in order. An
// array's elements take the key of the array.
func jsonValues(s string) []jstr {
	type frame struct {
		obj, wantKey bool
		key          string
	}
	var (
		stack []frame
		out   []jstr
		prev  int
	)
	dec := json.NewDecoder(strings.NewReader(s))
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
				stack = append(stack, frame{obj: true, wantKey: true})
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
		default:
			valueDone()
		}
	}
}

// flagPrefix is the `--name=` of an argument. The Backend is always called with
// --name=value, and the name is not a value.
var flagPrefix = regexp.MustCompile(`^--?[A-Za-z][A-Za-z0-9-]*=`)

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
			if k == KindID && js.end-js.start < minLearned {
				continue // the short IDs of the system folders ("0", "5") are structure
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

func isAlnum(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// occurrences finds every whole-word occurrence of a learned value in s; in a
// JSON document only inside string values, never in keys.
func occurrences(s string, m mode, learned map[string]Kind) []span {
	// In an argument a flag's name is never a value.
	pri, off := 5, 0
	if m == modeArgv {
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
	learned      map[string]Kind // original -> kind; never written anywhere
	learnedPri   map[string]int  // the strongest evidence for that kind (lower is stronger)
	placeholders map[string]Kind // placeholder -> kind; listed in the manifest
	pending      map[string]Kind // placeholders of the record in progress
}

func newScrubber() *Scrubber {
	return &Scrubber{learned: map[string]Kind{}, learnedPri: map[string]int{}, placeholders: map[string]Kind{}, pending: map[string]Kind{}}
}

type text struct {
	s string
	m mode
}

// scrubAll scrubs the texts of one record together: values found in any of
// them are replaced in all of them.
func (sc *Scrubber) scrubAll(texts []text) []string {
	for _, t := range texts {
		for _, sp := range detect(t.s, t.m) {
			v := t.s[sp.start:sp.end]
			if p, seen := sc.learnedPri[v]; len(v) >= minLearned && (!seen || sp.pri < p) {
				sc.learned[v], sc.learnedPri[v] = sp.kind, sp.pri
			}
		}
	}
	out := make([]string, len(texts))
	for i, t := range texts {
		spans := resolve(append(detect(t.s, t.m), occurrences(t.s, t.m, sc.learned)...))
		var b strings.Builder
		last := 0
		for _, sp := range spans {
			b.WriteString(t.s[last:sp.start])
			v, kind := t.s[sp.start:sp.end], sp.kind
			if k, ok := sc.learned[v]; ok {
				kind = k // one value, one kind, wherever it was found
			}
			b.WriteString(sc.placeholder(kind, v))
			last = sp.end
		}
		b.WriteString(t.s[last:])
		out[i] = b.String()
	}
	return out
}

// placeholder is a pure function of kind and value (plus a salt in the rare case
// the result would equal the value).
func (sc *Scrubber) placeholder(kind Kind, v string) string {
	var p string
	for salt := 0; ; salt++ {
		p = build(kind, v, salt)
		if p != v || salt > 8 {
			break
		}
	}
	sc.pending[p] = kind
	return p
}

func build(kind Kind, v string, salt int) string {
	switch kind {
	case KindEmail:
		i := strings.LastIndex(v, "@")
		return shape(kind, v[:i], v, salt) + "@" + exampleHost
	case KindURL:
		scheme := 0
		if i := strings.Index(v, "://"); i >= 0 {
			scheme = i + 3
		}
		rest := v[scheme:]
		hostEnd := len(rest)
		if i := strings.IndexAny(rest, "/?#"); i >= 0 {
			hostEnd = i
		}
		return v[:scheme] + exampleHost + shape(kind, rest[hostEnd:], v, salt)
	}
	return shape(kind, v, v, salt)
}

// shape replaces part, rune by rune, with pseudo-random runes of the same class.
// The random stream is SHA-256 over kind, the whole value and the salt, so the
// result is the same on every run and every machine.
func shape(kind Kind, part, whole string, salt int) string {
	seed := sha256.Sum256([]byte("fixtures/v1\x00" + string(kind) + "\x00" + whole + "\x00" + strconv.Itoa(salt)))
	var (
		ctr uint32
		buf []byte
	)
	next := func() byte {
		if len(buf) == 0 {
			var c [4]byte
			binary.BigEndian.PutUint32(c[:], ctr)
			ctr++
			h := sha256.Sum256(append(seed[:], c[:]...))
			buf = h[:]
		}
		b := buf[0]
		buf = buf[1:]
		return b
	}
	var b strings.Builder
	for _, r := range part {
		switch {
		case r == '@' && kind == KindName:
			b.WriteByte('_') // a name or body may hold an address; its placeholder never looks like one
		case strings.ContainsRune(keep, r):
			b.WriteRune(r)
		case unicode.IsUpper(r):
			b.WriteByte('A' + next()%26)
		case unicode.IsLetter(r):
			b.WriteByte('a' + next()%26)
		case unicode.IsDigit(r):
			b.WriteByte('0' + next()%10)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}
