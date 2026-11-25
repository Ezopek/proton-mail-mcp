package server

import (
	"slices"
	"testing"
)

var attachments = []attachment{
	{ID: "a1", Name: "one.txt", Disposition: "attachment"},
	{ID: "a2", Name: "logo.png", Disposition: "inline"},
	{ID: "a3", Name: "two.txt", Disposition: "ATTACHMENT"},
	{ID: "a4", Name: "one.txt", Disposition: "attachment"},
}

func ids(list []attachment) []string {
	var out []string
	for _, a := range list {
		out = append(out, a.ID)
	}
	return out
}

func TestChooseWithoutNamesTakesEveryAttachmentThatIsNotInline(t *testing.T) {
	got, err := choose(attachments, nil)
	if err != nil || !slices.Equal(ids(got), []string{"a1", "a3", "a4"}) {
		t.Errorf("choose = %v, %v", ids(got), err)
	}
}

func TestChooseWithNamesTakesEveryAttachmentOfThoseNamesInlineIncluded(t *testing.T) {
	got, err := choose(attachments, []string{"logo.png", "one.txt"})
	if err != nil || !slices.Equal(ids(got), []string{"a2", "a1", "a4"}) {
		t.Errorf("choose = %v, %v", ids(got), err)
	}
}

func TestChooseRefusesWhatHasNothingToDownload(t *testing.T) {
	for _, c := range []struct {
		all   []attachment
		names []string
	}{
		{nil, nil},
		{[]attachment{{ID: "a2", Name: "logo.png", Disposition: "inline"}}, nil},
		{attachments, []string{"missing.txt"}},
		{attachments, []string{"one.txt", "missing.txt"}},
	} {
		if got, err := choose(c.all, c.names); err == nil {
			t.Errorf("choose(%v, %v) = %v, want an error", ids(c.all), c.names, ids(got))
		}
	}
}
