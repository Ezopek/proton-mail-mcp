package fixtures

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func listOf(count int, times ...int64) string {
	var ms []string
	for i, tm := range times {
		ms = append(ms, `{"id":"id`+strconv.Itoa(i)+`-synthetic-identifier","subject":"s","time":`+strconv.FormatInt(tm, 10)+`,"unread":0,"num_attachments":0,"labels":["0"],"size":777}`)
	}
	return `{"messages":[` + strings.Join(ms, ",") + `],"count":` + strconv.Itoa(count) + `,"total":9999,"page":0,"page_size":25,"has_more":true,"limited":false}`
}

type page struct {
	Messages []struct {
		Time int64 `json:"time"`
		Size int64 `json:"size"`
	} `json:"messages"`
	Count, Total int
	HasMore      bool `json:"has_more"`
}

func readPage(t *testing.T, s string) page {
	t.Helper()
	var p page
	if err := json.Unmarshal([]byte(s), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func recordList(t *testing.T, r *Recorder, tag, stdout string) {
	t.Helper()
	if err := r.Record([]string{"mail", "messages", "list", "--output=json", "--folder=" + tag}, []byte(stdout), nil, 0); err != nil {
		t.Fatal(err)
	}
}

func lookupList(t *testing.T, set *Set, tag string) page {
	t.Helper()
	res, ok := set.Lookup([]string{"mail", "messages", "list", "--output=json", "--folder=" + tag})
	if !ok {
		t.Fatalf("no run for %s", tag)
	}
	return readPage(t, string(res.Stdout))
}

func TestTimesKeepTheirOrderAcrossRunsAndNoRealOneRemains(t *testing.T) {
	r := NewRecorder()
	// The second list interleaves with the first and repeats one time.
	recordList(t, r, "inbox", listOf(3, 1893456300, 1893456100, 1893456000))
	recordList(t, r, "all", listOf(3, 1893456200, 1893456100, 1893455900))
	set, err := Load(writeSet(t, r))
	if err != nil {
		t.Fatal(err)
	}
	a, b := lookupList(t, set, "inbox"), lookupList(t, set, "all")
	at := func(p page, i int) int64 { return p.Messages[i].Time }
	if !(at(a, 0) > at(a, 1) && at(a, 1) > at(a, 2)) || !(at(b, 0) > at(b, 1) && at(b, 1) > at(b, 2)) {
		t.Errorf("the order of the times changed: %v %v", a, b)
	}
	if at(a, 1) != at(b, 1) {
		t.Errorf("one real time, two synthetic ones: %d %d", at(a, 1), at(b, 1))
	}
	// The order holds across the two runs too: 1893456300 > 1893456200 > 1893456100 > 1893456000 > 1893455900.
	if !(at(a, 0) > at(b, 0) && at(b, 0) > at(a, 1) && at(a, 1) > at(a, 2) && at(a, 2) > at(b, 2)) {
		t.Errorf("the order across runs changed: %v %v", a, b)
	}
	for _, p := range []page{a, b} {
		for _, m := range p.Messages {
			if m.Time <= ClockBase || m.Time >= ClockBase+ClockSpan {
				t.Errorf("a time outside the synthetic clock: %d", m.Time)
			}
			if m.Size != SyntheticSize {
				t.Errorf("a size that is not the synthetic one: %d", m.Size)
			}
		}
		if p.Total != p.Count || p.HasMore {
			t.Errorf("total %d, count %d, has_more %v: the total must be the count and nothing more follows", p.Total, p.Count, p.HasMore)
		}
	}
}

func TestEqualTimesStayEqualAndTheClockSurvivesManyTimes(t *testing.T) {
	r := NewRecorder()
	recordList(t, r, "a", listOf(3, 1700000000, 1700000000, 1600000000))
	p := lookupList(t, mustLoad(t, r), "a")
	if p.Messages[0].Time != p.Messages[1].Time || p.Messages[0].Time <= p.Messages[2].Time {
		t.Errorf("ties must stay ties and order must hold: %v", p)
	}
	r = NewRecorder()
	for i := 0; i < 12; i++ { // a recording reads a handful of messages
		recordList(t, r, "m"+strconv.Itoa(i), listOf(1, int64(1700000000+i)))
	}
}

func mustLoad(t *testing.T, r *Recorder) *Set {
	t.Helper()
	set, err := Load(writeSet(t, r))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestTheClockFailsLoudlyWhenItHasNoRoomLeft(t *testing.T) {
	r := NewRecorder()
	var err error
	for i := 0; i < 40 && err == nil; i++ { // every new time above the last halves what is left
		err = r.Record([]string{"mail", "messages", "list", "--output=json", "--folder=" + strconv.Itoa(i)}, []byte(listOf(1, int64(1700000000+i))), nil, 0)
	}
	if err == nil || !strings.Contains(err.Error(), "clock") {
		t.Fatalf("no error when the clock ran out: %v", err)
	}
}

func TestRecordRefusesANumberItHasNoRuleFor(t *testing.T) {
	for name, stdout := range map[string]string{
		"an unknown number":         `{"messages":[],"count":0,"mystery":7}`,
		"a time that is not whole":  `{"messages":[{"time":1.5e9}],"count":1}`,
		"a total with no count":     `{"messages":[],"total":3}`,
		"an unknown number nested":  `{"messages":[{"id":"x-synthetic-identifier","weight":3}],"count":1}`,
		"a number in a second text": `{"count":1}` + "\n" + `{"mystery":1}`,
	} {
		if err := NewRecorder().Record([]string{"mail", "messages", "list", "--output=json"}, []byte(stdout), nil, 0); err == nil {
			t.Errorf("%s was recorded", name)
		}
	}
}

func TestLintFailsOnANumberThatIsNotSynthetic(t *testing.T) {
	cases := []struct {
		name, re, with string
		want           Kind
	}{
		{"a real time", `"time":\d+`, `"time":1893456000`, KindTime},
		{"a time just below the clock", `"time":\d+`, `"time":1000000000`, KindTime},
		{"a time just above the clock", `"time":\d+`, `"time":1033554432`, KindTime},
		{"a time that is not a whole number", `"time":\d+`, `"time":1.5e9`, KindTime},
		{"a size", `"size":\d+`, `"size":1234`, KindSize},
		{"a total that is not the count", `"total":\d+`, `"total":25`, KindTotal},
		{"more to come", `"has_more":false`, `"has_more":true`, KindTotal},
		{"a number nobody has a rule for", `"count":\d+`, `"count":1,"mystery":42`, KindNumber},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := writeSet(t, record(t))
			re := regexp.MustCompile(c.re)
			planted := false
			for _, n := range readNames(t, dir) {
				b, err := os.ReadFile(filepath.Join(dir, n))
				if err != nil {
					t.Fatal(err)
				}
				if strings.HasSuffix(n, ".stdout") && re.Match(b) && strings.Contains(string(b), `"messages"`) {
					if err := os.WriteFile(filepath.Join(dir, n), re.ReplaceAll(b, []byte(c.with)), 0o644); err != nil {
						t.Fatal(err)
					}
					planted = true
				}
			}
			if !planted {
				t.Fatal("test bug: nothing to plant into")
			}
			fs, err := LintSet(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(fs) != 1 || fs[0].Kind != c.want || fs[0].Line != 1 {
				t.Errorf("findings %v, want one of kind %s on line 1", fs, c.want)
			}
		})
	}
}

func TestLintAcceptsTheSyntheticNumbersAndKeepsTheFlags(t *testing.T) {
	r := NewRecorder()
	recordList(t, r, "x", listOf(2, 1893456000, 1893456001))
	if err := r.Record([]string{"mail", "messages", "attachments", "download", "--output=json"},
		[]byte(`{"action":"downloaded","count":1,"dry_run":false,"name":"synthetic-report.pdf"}`), nil, 0); err != nil {
		t.Fatal(err)
	}
	fs, err := LintSet(writeSet(t, r))
	if err != nil || len(fs) != 0 {
		t.Fatalf("findings %v, err %v", fs, err)
	}
}

func TestADownloadResultKeepsItsActionWord(t *testing.T) {
	r := NewRecorder()
	if err := r.Record([]string{"mail", "messages", "attachments", "download", "--output=json"},
		[]byte(`{"action":"downloaded","count":1,"dry_run":false,"name":"synthetic-report.pdf"}`), nil, 0); err != nil {
		t.Fatal(err)
	}
	all := readAll(t, writeSet(t, r))
	if !strings.Contains(all, `"action":"downloaded"`) || strings.Contains(all, "synthetic-report") {
		t.Errorf("the action must stay and the file name go: %s", all)
	}
}
