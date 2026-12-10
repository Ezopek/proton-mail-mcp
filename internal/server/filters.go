package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

// filterActsOnFutureMail is what every tool that makes, changes or turns on a
// filter says about what a filter does.
const filterActsOnFutureMail = "A filter acts on all future incoming mail, not only on mail that is already there, for as long as it is enabled, except mail Proton has already classed as spam: every filter this server makes begins with a check that stops it on spam, so a filter cannot rescue mail from spam. A filter that moves mail to the trash or to spam can hide mail or lose it; the server never asks for a confirmation."

// ruleHelp is what the tools that take a rule say about its parts.
const ruleHelp = "The rule is structured: conditions (field subject, sender, recipient or attachments; not; comparator contains, is, starts, ends or matches; value), whether all of them or any one must hold, and the actions: a folder to move into, labels to attach, mark read, star. At least one condition and one action are needed. An attachments condition asks whether the message has an attachment: comparator contains, no value. The folder is inbox, archive, spam, trash or one of the account's own folders, and each label is one of the account's own, by name or id as list_folders_labels shows it; any other name is refused before anything runs. To write a filter as a Sieve script instead of a rule, use create_sieve_filter."

// sieveHelp is what the two tools that take a Sieve script say about it. Every
// fact in it was recorded on the test accounts (docs/decisions.md, decision 2),
// except what redirect delivers, which was not verified.
const sieveHelp = "The script is Sieve and goes to Proton exactly as given: this server does not read, change or refuse it (only an empty or blank script is refused, before anything runs), adds no check that stops it on spam and sets no size limit. A script without Proton's spam guard also acts on mail Proton has already classed as spam. Proton alone judges the script, and its error for a bad one is generic (2001) and does not say what is wrong. What the actions do: `vacation` sends a reply from the account's address, the reply lands in Sent, and it needs a paid plan; `reject` sends a bounce and deletes the original permanently; `discard` on arriving mail deletes it permanently and without a trace (the same `discard` through apply_filters moves existing mail to Trash); `expire` deletes mail permanently at the set time, bypassing Trash (through apply_filters it sets an expiry on existing mail); `redirect` may send a copy to another address (delivery is not verified); `stop` stops all later filters. The server never asks for a confirmation."

// filterCanSendOrDelete is what the tools that turn on or run a filter that may
// have been written as a script say about what such a filter can do.
const filterCanSendOrDelete = "A filter written in a mail app or as a script can send mail (`vacation`, `reject`, `redirect`) or delete it permanently (`discard`, `reject`, `expire`)."

// addFilterTools registers the tools for the account's filters. There is no tool
// that deletes a filter. A filter is made from conditions and actions, and the
// backend writes the script itself; only create_sieve_filter and update_filter_sieve
// take a script, and send it as it is.
func (b *backend) addFilterTools(s *mcp.Server) {
	change := func() *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{DestructiveHint: ptr(true), IdempotentHint: true, OpenWorldHint: ptr(false)}
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_filters",
		Description: "List the account's filters, in the order they run: id, name and status for each (status 1 is enabled, 0 is disabled). Use get_filter to see what one matches and does.",
		Annotations: readOnly(),
	}, b.listFilters)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_filter",
		Description: "Read one filter by the id that list_filters shows: what it matches and what it does as a rule (conditions, the match, `labels` and the flags). `labels` is the one list the backend reads back for every place the filter files mail into: the folder, when the rule has one, comes first and the labels follow, and the list does not say which entry is the folder, so a rule with no folder has only labels and a label must not be reported as a move and whether it is enabled (status 1) or disabled (status 0). The result also holds the filter's script as the backend reads it back; create_sieve_filter and update_filter_sieve take one. A filter written by hand in a mail app may have no rule.",
		Annotations: readOnly(),
	}, b.getFilter)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_filter",
		Description: "Create a filter from a rule. It is enabled when it is made. " + filterActsOnFutureMail + " " + ruleHelp + " Returns the id of the new filter. Proton's plan may allow only a few enabled filters, in which case the creation fails.",
		Annotations: change(),
	}, b.createFilter)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_filter",
		Description: "Replace the whole rule of a filter, named by the id that list_filters shows. It is not a patch: every condition and action is given again, and an action that is not given is cleared (no folder, no labels, not marked read, not starred), and the match goes back to all unless given. An empty name keeps the name. The filter keeps its place in the order and whether it is enabled. " + filterActsOnFutureMail + " " + ruleHelp,
		Annotations: change(),
	}, b.updateFilter)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "enable_filters",
		Description: "Turn filters on, named by id. From then on they act on all future incoming mail. A filter made by create_filter or update_filter skips mail Proton has already classed as spam, but a filter written by hand in a mail app may have no such check and may act on spam too. A filter that moves mail to the trash or to spam can hide mail or lose it. " + filterCanSendOrDelete + " Reports which ids were changed; if fewer than asked were, the result says so.",
		Annotations: change(),
	}, b.enableFilters)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "disable_filters",
		Description: "Turn filters off, named by id. A disabled filter is kept, and does nothing until it is enabled again. Reports which ids were changed; if fewer than asked were, the result says so.",
		Annotations: change(),
	}, b.disableFilters)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "reorder_filters",
		Description: "Change the order in which the filters run: the filters named come first, in the order given, and every other filter keeps its order after them. The order decides which filter acts first on a message. It fails when that is the order already. Reports which ids were changed; if fewer than asked were, the result says so.",
		Annotations: change(),
	}, b.reorderFilters)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "apply_filters",
		Description: "Run the filters named by id over the mail that is already in the mailbox, as they run on incoming mail: they move, label, mark and star messages that match, and there is no tool that undoes that for all of them. A filter that moves mail to the trash or to spam can hide mail or lose it. " + filterCanSendOrDelete + " A filter with `expire` sets an expiry on the mail that is already there; `discard` moves it to the trash. At least one id is needed. The backend does the work in the background, so the result says the run was started, not that it is finished; read the messages to see what changed.",
		Annotations: change(),
	}, b.applyFilters)
	sieve := func() *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{DestructiveHint: ptr(true), OpenWorldHint: ptr(true)}
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_sieve_filter",
		Description: "Create a filter from a Sieve script, enabled when it is made. It acts on all future incoming mail for as long as it is enabled. " + sieveHelp + " Returns the id of the new filter. Proton's plan may allow only a few enabled filters, in which case the creation fails.",
		Annotations: sieve(),
	}, b.createSieveFilter)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_filter_sieve",
		Description: "Replace the script of a filter, named by the id that list_filters shows. The script replaces a rule filter's rule, together with the spam guard that create_filter and update_filter write, unless the script repeats it. An empty name keeps the name. The filter keeps its place in the order and whether it is enabled. " + sieveHelp,
		Annotations: sieve(),
	}, b.updateFilterSieve)
}

type filterConditionInput struct {
	Field      string `json:"field" jsonschema:"what to look at: subject, sender, recipient or attachments"`
	Not        bool   `json:"not,omitempty" jsonschema:"true to match when the condition does not hold"`
	Comparator string `json:"comparator" jsonschema:"contains, is (the whole value), starts, ends or matches (* and ? are wildcards); attachments takes contains"`
	Value      string `json:"value,omitempty" jsonschema:"the text to compare with, with no line break and no space at either end; none for attachments"`
}

type filterRuleInput struct {
	Match      string                 `json:"match,omitempty" jsonschema:"all (the default): every condition must hold; or any: one is enough"`
	Conditions []filterConditionInput `json:"conditions" jsonschema:"what a message must meet; at least one"`
	Into       string                 `json:"into,omitempty" jsonschema:"folder to move matching mail into: inbox, archive, spam, trash or the name or id of one of the account's own folders"`
	Labels     []string               `json:"labels,omitempty" jsonschema:"labels to attach to matching mail: the name or id of one of the account's own labels"`
	MarkRead   bool                   `json:"mark_read,omitempty" jsonschema:"mark matching mail as read"`
	Star       bool                   `json:"star,omitempty" jsonschema:"star matching mail"`
}

type createFilterInput struct {
	Name string `json:"name" jsonschema:"name of the filter"`
	filterRuleInput
}

type updateFilterInput struct {
	ID   string `json:"id" jsonschema:"filter to change: its full id as list_filters shows it"`
	Name string `json:"name,omitempty" jsonschema:"new name; absent keeps the name the filter has"`
	filterRuleInput
}

type createSieveFilterInput struct {
	Name  string `json:"name" jsonschema:"name of the filter"`
	Sieve string `json:"sieve" jsonschema:"the Sieve script, sent as it is"`
}

type updateFilterSieveInput struct {
	ID    string `json:"id" jsonschema:"filter to change: its full id as list_filters shows it"`
	Sieve string `json:"sieve" jsonschema:"the Sieve script, sent as it is"`
	Name  string `json:"name,omitempty" jsonschema:"new name; absent keeps the name the filter has"`
}

type filterIDInput struct {
	ID string `json:"id" jsonschema:"filter: its full id as list_filters shows it"`
}

type filterIDsInput struct {
	IDs []string `json:"ids" jsonschema:"filters: full ids exactly as list_filters returned them"`
}

type reorderFiltersInput struct {
	IDs []string `json:"ids" jsonschema:"filters, in the order they are to run first: full ids exactly as list_filters returned them"`
}

func (b *backend) listFilters(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, any, error) {
	return b.passThrough(ctx, b.cmd.FiltersList())
}

func (b *backend) getFilter(ctx context.Context, _ *mcp.CallToolRequest, in filterIDInput) (*mcp.CallToolResult, any, error) {
	argv, err := b.cmd.FilterGet(in.ID)
	if err != nil {
		return nil, nil, err
	}
	return b.passThrough(ctx, argv)
}

// spec is the rule as protoncmd takes it. The folder and the labels are as the
// caller wrote them until resolve has replaced them.
func (r filterRuleInput) spec(name string) protoncmd.FilterSpec {
	conds := make([]protoncmd.FilterCondition, 0, len(r.Conditions))
	for _, c := range r.Conditions {
		conds = append(conds, protoncmd.FilterCondition{
			Field: protoncmd.FilterField(c.Field), Not: c.Not, Comparator: protoncmd.FilterComparator(c.Comparator), Value: c.Value,
		})
	}
	return protoncmd.FilterSpec{
		Name: name, Match: protoncmd.FilterMatch(r.Match), Conditions: conds,
		Into: r.Into, Labels: slices.Clone(r.Labels), MarkRead: r.MarkRead, Star: r.Star,
	}
}

// resolvedSpec returns the rule with the folder and the labels replaced by the
// names the backend takes. What the builders refuse is refused first, before any
// list is read; then the folder and each label are looked up among the account's
// own, the way the change tools do it, and a name that is neither is refused.
func (b *backend) resolvedSpec(ctx context.Context, name string, r filterRuleInput) (protoncmd.FilterSpec, error) {
	spec := r.spec(name)
	if _, err := b.cmd.FilterUpdate("syntheticFilterId00000", spec); err != nil {
		return spec, err
	}
	if spec.Into != "" {
		into, err := b.filterFolder(ctx, spec.Into)
		if err != nil {
			return spec, err
		}
		spec.Into = into
	}
	for i, l := range spec.Labels {
		label, err := b.filterLabel(ctx, l)
		if err != nil {
			return spec, err
		}
		spec.Labels[i] = label
	}
	return spec, nil
}

// systemFolderNames are the names the backend is given for the four system
// folders. The backend takes a folder by name and does not look it up (its own
// completion offers them in lower case, its help and live tests use Archive).
var systemFolderNames = map[string]string{"inbox": "Inbox", "archive": "Archive", "spam": "Spam", "trash": "Trash"}

// filterFolder is the name of the folder a filter moves mail into: the account's
// own folder that name stands for (an own folder wins over a system name), or
// one of the four system folders.
func (b *backend) filterFolder(ctx context.Context, name string) (string, error) {
	id, own, err := b.ownItem(ctx, "folders", b.cmd.Folders(), name)
	if err != nil {
		return "", err
	}
	if id != "" {
		if own == "" {
			return "", fmt.Errorf("the account's folder %q has no name; give another folder", name)
		}
		return own, nil
	}
	if sys, ok := systemFolderNames[strings.ToLower(name)]; ok {
		return sys, nil
	}
	return "", fmt.Errorf("the account has no folder %q of its own, and only inbox, archive, spam and trash are accepted as built-in names; Updates, Social, Starred and the like are refused (list_folders_labels shows the folders)", name)
}

// filterLabel is the name of the account's own label that name stands for.
func (b *backend) filterLabel(ctx context.Context, name string) (string, error) {
	id, own, err := b.ownItem(ctx, "labels", b.cmd.Labels(), name)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", fmt.Errorf("the account has no label %q of its own; built-in names such as Starred are refused (list_folders_labels shows the labels)", name)
	}
	if own == "" {
		return "", fmt.Errorf("the account's label %q has no name; give another label", name)
	}
	return own, nil
}

func (b *backend) createFilter(ctx context.Context, _ *mcp.CallToolRequest, in createFilterInput) (*mcp.CallToolResult, any, error) {
	if in.Name == "" {
		return nil, nil, protoncmd.ErrEmpty
	}
	spec, err := b.resolvedSpec(ctx, in.Name, in.filterRuleInput)
	if err != nil {
		return nil, nil, err
	}
	argv, err := b.cmd.FilterCreate(spec)
	if err != nil {
		return nil, nil, err
	}
	return b.filterWritten(ctx, protoncmd.Command{Argv: argv}, "created", "")
}

func (b *backend) createSieveFilter(ctx context.Context, _ *mcp.CallToolRequest, in createSieveFilterInput) (*mcp.CallToolResult, any, error) {
	cmd, err := b.cmd.FilterCreateSieve(in.Name, in.Sieve)
	if err != nil {
		return nil, nil, err
	}
	return b.filterWritten(ctx, cmd, "created", "")
}

func (b *backend) updateFilterSieve(ctx context.Context, _ *mcp.CallToolRequest, in updateFilterSieveInput) (*mcp.CallToolResult, any, error) {
	cmd, err := b.cmd.FilterUpdateSieve(in.ID, in.Sieve, in.Name)
	if err != nil {
		return nil, nil, err
	}
	return b.filterWritten(ctx, cmd, "updated", in.ID)
}

func (b *backend) updateFilter(ctx context.Context, _ *mcp.CallToolRequest, in updateFilterInput) (*mcp.CallToolResult, any, error) {
	spec, err := b.resolvedSpec(ctx, in.Name, in.filterRuleInput)
	if err != nil {
		return nil, nil, err
	}
	argv, err := b.cmd.FilterUpdate(in.ID, spec)
	if err != nil {
		return nil, nil, err
	}
	return b.filterWritten(ctx, protoncmd.Command{Argv: argv}, "updated", in.ID)
}

// filterWritten runs cmd, which makes or changes one filter, and returns the
// id it reported. For an update, want is the id that was asked for; the backend
// reaching another filter is an error.
func (b *backend) filterWritten(ctx context.Context, cmd protoncmd.Command, action, want string) (*mcp.CallToolResult, any, error) {
	stdout, stderr, code, err := b.runWithStdin(ctx, cmd.Argv, cmd.Stdin)
	if err != nil {
		return nil, nil, err
	}
	r, err := protonerr.ParseResult(code, stdout, stderr, action)
	if err != nil {
		return nil, nil, b.signIn(err)
	}
	if len(r.IDs) != 1 || r.Count != 1 || (want != "" && r.IDs[0] != want) {
		return nil, nil, fmt.Errorf("proton exited 0 but did not report exactly the one filter that was %s (count %d, ids %v); read the filters to see what changed", action, r.Count, r.IDs)
	}
	out, err := json.Marshal(struct {
		Action string `json:"action"`
		ID     string `json:"id"`
		Name   string `json:"name,omitempty"`
	}{r.Action, r.IDs[0], r.Name})
	if err != nil {
		return nil, nil, err
	}
	return textResult(out), nil, nil
}

func (b *backend) enableFilters(ctx context.Context, _ *mcp.CallToolRequest, in filterIDsInput) (*mcp.CallToolResult, any, error) {
	argv, err := b.cmd.FilterEnable(in.IDs...)
	if err != nil {
		return nil, nil, err
	}
	return b.changeOf(ctx, argv, "enabled", in.IDs, "filters")
}

func (b *backend) disableFilters(ctx context.Context, _ *mcp.CallToolRequest, in filterIDsInput) (*mcp.CallToolResult, any, error) {
	argv, err := b.cmd.FilterDisable(in.IDs...)
	if err != nil {
		return nil, nil, err
	}
	return b.changeOf(ctx, argv, "disabled", in.IDs, "filters")
}

func (b *backend) reorderFilters(ctx context.Context, _ *mcp.CallToolRequest, in reorderFiltersInput) (*mcp.CallToolResult, any, error) {
	argv, err := b.cmd.FilterReorder(in.IDs...)
	if err != nil {
		return nil, nil, err
	}
	return b.changeOf(ctx, argv, "reordered", in.IDs, "filters")
}

// applyFilters runs filters over the mail that is in the mailbox. The backend
// prints the count and, for one filter, its name, but no ids.
func (b *backend) applyFilters(ctx context.Context, _ *mcp.CallToolRequest, in filterIDsInput) (*mcp.CallToolResult, any, error) {
	argv, err := b.cmd.FilterApply(in.IDs...)
	if err != nil {
		return nil, nil, err
	}
	stdout, stderr, code, err := b.run(ctx, argv)
	if err != nil {
		return nil, nil, err
	}
	r, err := protonerr.ParseResult(code, stdout, stderr, "applied")
	if err != nil {
		return nil, nil, b.signIn(err)
	}
	asked := len(slices.Compact(slices.Sorted(slices.Values(in.IDs))))
	if r.Count != asked {
		return nil, nil, fmt.Errorf("proton exited 0 but reported %d filters applied, %d were asked for; read the messages to see what changed", r.Count, asked)
	}
	out, err := json.Marshal(struct {
		Action string `json:"action"`
		Count  int    `json:"count"`
		Name   string `json:"name,omitempty"`
	}{r.Action, r.Count, r.Name})
	if err != nil {
		return nil, nil, err
	}
	return textResult(out), nil, nil
}
