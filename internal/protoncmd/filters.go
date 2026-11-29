package protoncmd

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// The filter commands (stage 5). A filter is described as structured input, a
// list of conditions, a match mode and the actions, and never as a script or a
// free-form string: the backend writes the script itself from the conditions.
// There is no builder for "filters delete". The backend's --sieve flag, which takes a
// script written by hand, has two builders and no other: FilterCreateSieve and
// FilterUpdateSieve, further down.

// FilterField is the part of a message a condition looks at.
type FilterField string

// The fields the backend accepts (internal/service/mail/filterrules.go,
// FilterFields).
const (
	FieldSubject     FilterField = "subject"
	FieldSender      FilterField = "sender"
	FieldRecipient   FilterField = "recipient"
	FieldAttachments FilterField = "attachments"
)

// FilterComparator is how a condition compares a field with its value.
type FilterComparator string

// The comparators the backend accepts (FilterComparators). "is" wants the whole
// value; "matches" takes * and ? as wildcards; the others look at a part.
const (
	Contains FilterComparator = "contains"
	Is       FilterComparator = "is"
	Starts   FilterComparator = "starts"
	Ends     FilterComparator = "ends"
	Matches  FilterComparator = "matches"
)

// FilterMatch says whether every condition must hold or any one of them.
type FilterMatch string

// The two modes of --match. An empty FilterMatch is MatchAll, the backend's own
// default, and is passed explicitly.
const (
	MatchAll FilterMatch = "all"
	MatchAny FilterMatch = "any"
)

// FilterCondition is one test of a filter: "subject contains X", or with Not
// "subject not contains X". An attachments condition asks whether the message has
// an attachment; it takes the comparator Contains and no value.
type FilterCondition struct {
	Field      FilterField
	Not        bool
	Comparator FilterComparator
	Value      string
}

// FilterSpec is a filter as a rule: what to match and what to do with the mail.
// Into is a folder and each of Labels a label, both by name (a system folder
// such as archive, or one of the account's own): the backend writes the name into
// the script as it is given and does not look an id up. A rule needs at least one
// condition and at least one action.
type FilterSpec struct {
	// Name is required to create a filter and is optional for an update, where an
	// empty name keeps the one the filter has.
	Name       string
	Match      FilterMatch
	Conditions []FilterCondition
	Into       string
	Labels     []string
	MarkRead   bool
	Star       bool
}

// ErrFilterRule is returned for a filter rule that the backend would read
// differently from what was meant, or would refuse: an unknown field or
// comparator, a value that is empty, has a line break or a leading or trailing
// space (the backend trims it), a rule with no condition or with no action.
var ErrFilterRule = errors.New("protoncmd: a filter rule the backend would read differently or refuse")

func ruleError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrFilterRule, fmt.Sprintf(format, args...))
}

// FiltersList builds "settings filters list": every filter of the account.
// The backend does not page the list unless asked to, so no paging flag is passed.
func (b Builder) FiltersList() []string { return b.build(FiltersList, "json", nil) }

// FilterGet builds "settings filters get": one filter, named by its full id (the
// backend would also take a name, and the first filter that has it).
func (b Builder) FilterGet(id string) ([]string, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	return b.build(FiltersGet, "json", nil, id), nil
}

// FilterCreate builds "settings filters create". The filter is made enabled.
func (b Builder) FilterCreate(f FilterSpec) ([]string, error) {
	if f.Name == "" {
		return nil, ErrEmpty
	}
	flags, err := ruleFlags(f)
	if err != nil {
		return nil, err
	}
	nameFlag, err := checkedFlag("name", f.Name)
	if err != nil {
		return nil, err
	}
	return b.build(FiltersCreate, "json", append([]string{nameFlag}, flags...)), nil
}

// FilterUpdate builds "settings filters update" with a whole new rule. The
// backend replaces the rule as a whole when it is given conditions: the actions
// that are not given again are cleared, and the match goes back to all. Without
// conditions it silently drops the actions and changes only the name. So an update
// here always carries the whole rule, and a rename alone is FilterRename. The
// filter keeps its place in the order and whether it is enabled. An empty Name
// keeps the name it has.
func (b Builder) FilterUpdate(id string, f FilterSpec) ([]string, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	flags, err := ruleFlags(f)
	if err != nil {
		return nil, err
	}
	if f.Name != "" {
		nameFlag, err := checkedFlag("name", f.Name)
		if err != nil {
			return nil, err
		}
		flags = append([]string{nameFlag}, flags...)
	}
	return b.build(FiltersUpdate, "json", flags, id), nil
}

// FilterRename builds "settings filters update --name": the filter keeps its
// rule, its place in the order and whether it is enabled.
func (b Builder) FilterRename(id, name string) ([]string, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	nameFlag, err := checkedFlag("name", name)
	if err != nil {
		return nil, err
	}
	return b.build(FiltersUpdate, "json", []string{nameFlag}, id), nil
}

// FilterCreateSieve builds "settings filters create --sieve": a filter made from a
// script, which is the Command's Stdin ("--sieve=-"), never an argument. The script
// goes to the backend byte for byte: it is neither parsed, nor trimmed, nor limited in
// size, and Proton alone judges it (a bad one is refused with error 2001, a long one
// with 2024). Only a script that is empty or only white space is refused here. The
// filter is made enabled, as FilterCreate makes one, and there is no --disabled. The
// backend ignores --match, --mark-read and --star given with a script and refuses
// --if, --into and --label, so none is built.
func (b Builder) FilterCreateSieve(name, script string) (Command, error) {
	if blank(script) {
		return Command{}, ErrEmpty
	}
	nameFlag, err := checkedFlag("name", name)
	if err != nil {
		return Command{}, err
	}
	return Command{Argv: b.build(FiltersCreateSieve, "json", []string{nameFlag, "--sieve=-"}), Stdin: script}, nil
}

// FilterUpdateSieve builds "settings filters update --sieve": the filter, named by
// its full id, gets the script (the Command's Stdin, as for FilterCreateSieve) in
// place of its rule or script. An empty name keeps the name it has; a name is passed
// only when given. The filter keeps its place in the order and whether it is enabled.
func (b Builder) FilterUpdateSieve(id, script, name string) (Command, error) {
	if err := checkID(id); err != nil {
		return Command{}, err
	}
	if blank(script) {
		return Command{}, ErrEmpty
	}
	var flags []string
	if name != "" {
		nameFlag, err := checkedFlag("name", name)
		if err != nil {
			return Command{}, err
		}
		flags = append(flags, nameFlag)
	}
	return Command{Argv: b.build(FiltersUpdateSieve, "json", append(flags, "--sieve=-"), id), Stdin: script}, nil
}

// blank reports whether a script is empty or only white space, the one thing the
// builders of a script refuse. What is sent is never trimmed.
func blank(script string) bool { return strings.TrimSpace(script) == "" }

// FilterEnable builds "settings filters enable" for filters named by full id.
func (b Builder) FilterEnable(ids ...string) ([]string, error) {
	return b.filterByIDs(FiltersEnable, ids)
}

// FilterDisable builds "settings filters disable" for filters named by full id.
func (b Builder) FilterDisable(ids ...string) ([]string, error) {
	return b.filterByIDs(FiltersDisable, ids)
}

// FilterReorder builds "settings filters reorder": the filters named come first,
// in the order given, and every other filter keeps the order it has after them.
// The backend fails when that is the order already.
func (b Builder) FilterReorder(ids ...string) ([]string, error) {
	return b.filterByIDs(FiltersReorder, ids)
}

// FilterApply builds "settings filters apply": the named filters run over the mail
// that is already in the mailbox. At least one id is required: without one the
// backend would run every enabled filter, and there is no builder for that.
func (b Builder) FilterApply(ids ...string) ([]string, error) {
	return b.filterByIDs(FiltersApply, ids)
}

func (b Builder) filterByIDs(name Name, ids []string) ([]string, error) {
	if err := CheckIDs(ids); err != nil {
		return nil, err
	}
	return b.build(name, "json", nil, ids...), nil
}

// ruleFlags writes the match, the conditions and the actions of a rule. Every
// value is one argument after its flag ("--if=subject contains x"), so a value
// that looks like a flag stays a value, and a condition is checked so that the
// backend's reading of the one string (the first word is the field, the next the
// comparator, the rest the value) is the one meant.
func ruleFlags(f FilterSpec) ([]string, error) {
	match := f.Match
	switch match {
	case "":
		match = MatchAll
	case MatchAll, MatchAny:
	default:
		return nil, ruleError("the match %q is neither all nor any", match)
	}
	if len(f.Conditions) == 0 {
		return nil, ruleError("a rule needs at least one condition")
	}
	if f.Into == "" && len(f.Labels) == 0 && !f.MarkRead && !f.Star {
		return nil, ruleError("a rule needs at least one action")
	}
	flags := []string{"--match=" + string(match)}
	for _, c := range f.Conditions {
		cond, err := conditionString(c)
		if err != nil {
			return nil, err
		}
		flags = append(flags, "--if="+cond)
	}
	if f.Into != "" {
		flag, err := checkedFlag("into", f.Into)
		if err != nil {
			return nil, err
		}
		flags = append(flags, flag)
	}
	for _, l := range f.Labels {
		flag, err := checkedFlag("label", l)
		if err != nil {
			return nil, err
		}
		flags = append(flags, flag)
	}
	if f.MarkRead {
		flags = append(flags, "--mark-read=true")
	}
	if f.Star {
		flags = append(flags, "--star=true")
	}
	return flags, nil
}

// checkedFlag is --name=value for a name of a filter, a folder or a label: not
// empty and with no control character.
func checkedFlag(name, value string) (string, error) {
	if value == "" {
		return "", ErrEmpty
	}
	if hasControl(value) {
		return "", ruleError("the value of --%s has a control character", name)
	}
	return "--" + name + "=" + value, nil
}

func hasControl(s string) bool { return strings.ContainsFunc(s, unicode.IsControl) }

// conditionString is the value of one --if.
func conditionString(c FilterCondition) (string, error) {
	switch c.Field {
	case FieldSubject, FieldSender, FieldRecipient, FieldAttachments:
	default:
		return "", ruleError("the field %q is not subject, sender, recipient or attachments", c.Field)
	}
	switch c.Comparator {
	case Contains, Is, Starts, Ends, Matches:
	default:
		return "", ruleError("the comparator %q is not contains, is, starts, ends or matches", c.Comparator)
	}
	words := []string{string(c.Field)}
	if c.Not {
		words = append(words, "not")
	}
	words = append(words, string(c.Comparator))
	if c.Field == FieldAttachments {
		if c.Value != "" || c.Comparator != Contains {
			return "", ruleError("an attachments condition is contains with no value")
		}
		return strings.Join(words, " "), nil
	}
	if c.Value == "" {
		return "", ruleError("a condition on %s needs a value", c.Field)
	}
	if hasControl(c.Value) {
		return "", ruleError("the value of a condition has a control character")
	}
	if strings.TrimSpace(c.Value) != c.Value {
		return "", ruleError("the value of a condition has a space at an end, which the backend trims")
	}
	return strings.Join(append(words, c.Value), " "), nil
}
