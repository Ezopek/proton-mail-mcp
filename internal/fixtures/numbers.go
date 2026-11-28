package fixtures

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The numbers of a mailbox are not strings, so the scrubber's spans do not reach
// them, yet a time, a size or the size of the inbox says something about a real
// account. They are replaced by key, and the lint recognises the replacements by
// their shape alone, so a manifest cannot excuse a real value.

const (
	// ClockBase and ClockSpan bound the synthetic clock: every synthetic time lies
	// strictly between ClockBase (2001-09-09) and ClockBase+ClockSpan (about a year
	// later), years before the service existed.
	ClockBase = 1_000_000_000
	ClockSpan = 1 << 25
	// SyntheticSize is the size of every message and every attachment.
	SyntheticSize = 1024
)

type numRule int

const (
	ruleKeep    numRule = iota + 1 // structure, a flag or a small count of the request's own; listed in docs/recording.md
	ruleClock                      // a Unix time: replaced by the synthetic clock
	ruleSize                       // replaced by SyntheticSize
	ruleTotal                      // the real size of the mailbox: replaced by the count of the same object
	ruleHasMore                    // replaced by false, the answer for a total equal to the count
	ruleBit                        // a one-bit flag of a sender or recipient (0, 1 or a bool): kept; any other number is refused
)

// numRules says what is done with every number or bool the stage-1 outputs hold,
// by key. A number under any other key is an error, never kept: a field the
// recorder has never seen is not known to be harmless.
var numRules = func() map[string]numRule {
	m := map[string]numRule{"time": ruleClock, "expires": ruleClock, "size": ruleSize, "total": ruleTotal, "hasmore": ruleHasMore}
	for _, k := range []string{"count", "page", "pagesize", "limited", "skipped", "unread", "numattachments", "type", "status",
		"order", "send", "receive", "linkscleaned", "version"} {
		m[k] = ruleKeep
	}
	// The flags in Proton's raw map of a sender or a recipient.
	for _, k := range []string{"displaysenderimage", "isproton", "issimplelogin"} {
		m[k] = ruleBit
	}
	return m
}()

// numKind is the kind of finding a rule gives.
func numKind(r numRule) Kind {
	switch r {
	case ruleClock:
		return KindTime
	case ruleSize:
		return KindSize
	case ruleTotal, ruleHasMore:
		return KindTotal
	}
	return KindNumber
}

// isBit says whether the literal of a scalar is one bit: 0, 1, false or true.
func isBit(lit string) bool { return lit == "0" || lit == "1" || isBool(lit) }

// isBool says whether the literal of a scalar is true or false.
func isBool(lit string) bool { return lit == "true" || lit == "false" }

// ruleOf is the rule of a scalar. Bools other than has_more are flags (a verdict,
// a receipt, a switch of the account) and are kept; a number under an unknown key
// has no rule.
func ruleOf(key, lit string) (numRule, bool) {
	r, ok := numRules[normKey(key)]
	if !ok && isBool(lit) {
		return ruleKeep, true
	}
	return r, ok
}

// sibling is the literal of the scalar with this key in the same object.
func sibling(all []jstr, s string, of jstr, key string) (string, bool) {
	for _, v := range all {
		if v.lit && v.obj == of.obj && of.obj != 0 && normKey(v.key) == key {
			return s[v.start:v.end], true
		}
	}
	return "", false
}

// numberSpans lists the numbers and bools of the JSON text s that are not
// synthetic, with the kind each would be a finding of.
func numberSpans(s string) []span {
	all := jsonScalars(s)
	var out []span
	for _, v := range all {
		if !v.lit {
			continue
		}
		lit := s[v.start:v.end]
		r, ok := ruleOf(v.key, lit)
		bad := !ok
		switch r {
		case ruleClock:
			t, err := strconv.ParseInt(lit, 10, 64)
			bad = err != nil || t <= ClockBase || t >= ClockBase+ClockSpan
		case ruleSize:
			bad = lit != strconv.Itoa(SyntheticSize)
		case ruleTotal:
			c, found := sibling(all, s, v, "count")
			bad = !found || lit != c
		case ruleHasMore:
			bad = lit != "false"
		case ruleBit:
			bad = !isBit(lit)
		}
		if bad {
			out = append(out, span{v.start, v.end, numKind(r), 0})
		}
	}
	return out
}

// clock gives every real time a synthetic one, the same one wherever the real
// time is met, in an order that is the real order. Nothing about a synthetic time
// depends on the real one but its place among the others: a new time takes the
// middle of the gap between its neighbours.
type clock struct {
	real []int64 // the real times seen, in order
	to   map[int64]int64
}

func newClock() *clock { return &clock{to: map[int64]int64{}} }

func (c *clock) synthetic(t int64) (int64, error) {
	if v, ok := c.to[t]; ok {
		return v, nil
	}
	i := sort.Search(len(c.real), func(i int) bool { return c.real[i] >= t })
	lo, hi := int64(ClockBase), int64(ClockBase+ClockSpan)
	if i > 0 {
		lo = c.to[c.real[i-1]]
	}
	if i < len(c.real) {
		hi = c.to[c.real[i]]
	}
	mid := lo + (hi-lo)/2
	if mid <= lo || mid >= hi {
		return 0, errors.New("fixtures: the synthetic clock has no room for another time")
	}
	c.real = append(c.real, 0)
	copy(c.real[i+1:], c.real[i:])
	c.real[i] = t
	c.to[t] = mid
	return mid, nil
}

// scrubNumbers replaces the numbers and bools of a JSON text by their synthetic
// values. Text that is not JSON has none and is returned as it is. A number under
// a key with no rule is an error that names the key: keys are the backend's
// field names, never mailbox data.
func (sc *Scrubber) scrubNumbers(s string) (string, error) {
	if !isJSON(s) {
		return s, nil
	}
	all := jsonScalars(s)
	var b strings.Builder
	last := 0
	for _, v := range all {
		if !v.lit {
			continue
		}
		lit := s[v.start:v.end]
		r, ok := ruleOf(v.key, lit)
		if !ok {
			return "", fmt.Errorf("fixtures: a number under the key %q has no rule; nothing was kept", v.key)
		}
		var with string
		switch r {
		case ruleKeep:
			continue
		case ruleClock:
			t, err := strconv.ParseInt(lit, 10, 64)
			if err != nil {
				return "", fmt.Errorf("fixtures: the time under the key %q is not a whole number", v.key)
			}
			st, err := sc.clock.synthetic(t)
			if err != nil {
				return "", err
			}
			with = strconv.FormatInt(st, 10)
		case ruleSize:
			with = strconv.Itoa(SyntheticSize)
		case ruleTotal:
			c, found := sibling(all, s, v, "count")
			if !found {
				return "", errors.New("fixtures: a total with no count beside it")
			}
			with = c
		case ruleHasMore:
			with = "false"
		case ruleBit:
			if !isBit(lit) {
				return "", fmt.Errorf("fixtures: the flag under the key %q is not one bit; nothing was kept", v.key)
			}
			continue
		}
		b.WriteString(s[last:v.start])
		b.WriteString(with)
		last = v.end
	}
	b.WriteString(s[last:])
	return b.String(), nil
}
