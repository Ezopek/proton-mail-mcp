package fixtures

import (
	"strings"
	"testing"
)

// dashID is a synthetic message id of the real length (88 characters, ending in
// "==") that starts with "-" and a letter and holds no "_": read as an argument
// of its own it looks like the flag "-tFt...-9=", and nothing after that "=" is a value.
const dashID = "-tFt9xU3nSZl68nIxRk3nbYt1m6eEuFe9ZjpxnuqTMHR2lbxT-vYKn1-l7lnvhixVq-pvfDdTMBxddTPhv73-9=="

const dashIDResult = `{"action":"created","count":1,"dry_run":false,"ids":["` + dashID + `"],"kind":"draft","name":"Synthetic Draft"}`

func TestAnIDThatStartsWithADashIsScrubbedAfterTheDoubleDash(t *testing.T) {
	if len(dashID) != 88 {
		t.Fatalf("the synthetic id is %d characters long", len(dashID))
	}
	r := NewRecorder()
	create := []string{"mail", "drafts", "create", "--output=json", "--subject=Synthetic Draft", "--body=-"}
	get := []string{"mail", "messages", "get", "--output=json", "--dry-run=true", "--", dashID}
	for _, c := range []struct {
		argv   []string
		stdout string
	}{{create, dashIDResult}, {get, synthGet}} {
		if err := r.Record(c.argv, []byte(c.stdout), nil, 0); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range r.entries {
		for _, a := range e.argv {
			if strings.Contains(a, dashID) || strings.Contains(a, "tFt9xU3n") {
				t.Errorf("the id was kept in an argument: %q", a)
			}
		}
		if e.argv[2] == "get" {
			if k := r.sc.placeholders[e.argv[len(e.argv)-1]]; k != KindID {
				t.Errorf("the operand %q is not the placeholder of an id (%q)", e.argv[len(e.argv)-1], k)
			}
		}
	}
}

func TestAFlagLookingArgumentBeforeTheDoubleDashIsStillAFlag(t *testing.T) {
	got := argModes([]string{"mail", "messages", "get", "--profile=x", "--", dashID, "--profile=y"})
	want := []mode{modeArgv, modeArgv, modeArgv, modeArgv, modeArgv, modeOperand, modeOperand}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("argument %d: mode %d, want %d", i, got[i], want[i])
		}
	}
}
