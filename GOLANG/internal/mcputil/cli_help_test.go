package mcputil

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestFirstLine(t *testing.T) {
	cases := []struct{ in, want string }{
		{"One sentence. Second sentence.", "One sentence."},
		{"Fetch a page, e.g. https://x/ and parse it. More.", "Fetch a page, e.g. https://x/ and parse it."},
		{"Uses i.e. inline then stops. Tail.", "Uses i.e. inline then stops."},
		{"first line\nsecond line", "first line"},
		{strings.Repeat("word ", 40), strings.TrimRight(strings.Repeat("word ", 40)[:99-len("word ")+1], " ,;") + "…"},
	}
	for _, c := range cases {
		if got := firstLine(c.in); got != c.want {
			t.Errorf("firstLine(%q)\n = %q\nwant %q", c.in, got, c.want)
		}
	}
}

func TestFirstLineNoAbbrevFalsePositive(t *testing.T) {
	// A real sentence break after a single lowercase letter+dot is rare;
	// make sure a normal ". " still splits.
	if got := firstLine("Do a thing. Then stop."); got != "Do a thing." {
		t.Errorf("got %q", got)
	}
}

func TestPrintToolHelpGroupsRequiredAndOptional(t *testing.T) {
	e := &entry{
		name:     "gsc_do_thing",
		desc:     "Do the thing.",
		argsType: reflect.TypeOf(fakeArgs{}),
	}
	var b bytes.Buffer
	printToolHelp("seomcp", e, &b, false)
	out := b.String()

	if !strings.Contains(out, "seomcp gsc do-thing") {
		t.Errorf("missing header:\n%s", out)
	}
	req := strings.Index(out, "required:")
	opt := strings.Index(out, "optional:")
	if req < 0 || opt < 0 || req > opt {
		t.Fatalf("required must come before optional:\n%s", out)
	}
	// query is required + positional; limit is optional.
	if !strings.Contains(out[req:opt], "--query") {
		t.Error("--query should be under required")
	}
	if !strings.Contains(out[req:opt], "(also a bare positional)") {
		t.Error("positional marker missing")
	}
	if !strings.Contains(out[opt:], "--limit") {
		t.Error("--limit should be under optional")
	}
	if strings.Contains(out, "--account") {
		t.Error("the account flag is handled specially and must not be listed")
	}
}

func TestPrintToolHelpJSON(t *testing.T) {
	e := &entry{name: "gsc_do_thing", desc: "Do the thing.", argsType: reflect.TypeOf(fakeArgs{})}
	var b bytes.Buffer
	printToolHelp("seomcp", e, &b, true)
	out := b.String()
	for _, want := range []string{`"tool": "gsc_do_thing"`, `"flag": "--filter-json"`, `"required": true`, `"positional": true`} {
		if !strings.Contains(out, want) {
			t.Errorf("json help missing %s:\n%s", want, out)
		}
	}
}

func TestHumanPrintTable(t *testing.T) {
	var b bytes.Buffer
	humanPrint(&b, map[string]any{
		"rows": []any{
			map[string]any{"keys": []any{"a"}, "clicks": 3.0, "ctr": 0.5},
			map[string]any{"keys": []any{"b"}, "clicks": 1.0, "ctr": 0.1},
		},
		"row_count": 2.0,
	})
	out := b.String()
	if !strings.Contains(out, "keys") || !strings.Contains(out, "(2 rows)") {
		t.Errorf("table not rendered:\n%s", out)
	}
	if !strings.Contains(out, "row_count: 2") {
		t.Errorf("scalar sibling key missing:\n%s", out)
	}
}

func TestHumanPrintScalars(t *testing.T) {
	var b bytes.Buffer
	humanPrint(&b, map[string]any{"ok": true, "name": "x", "n": 4.0})
	out := b.String()
	for _, want := range []string{"ok: true", "name: x", "n: 4"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestHumanPrintEmptyObject(t *testing.T) {
	var b bytes.Buffer
	humanPrint(&b, map[string]any{})
	if strings.TrimSpace(b.String()) != "(no data)" {
		t.Errorf("empty result should say so, got %q", b.String())
	}
}

func TestHumanPrintDropsPaginationToken(t *testing.T) {
	var b bytes.Buffer
	humanPrint(&b, map[string]any{
		"files":           []any{map[string]any{"id": "1"}},
		"has_more":        true,
		"next_page_token": strings.Repeat("A", 400),
	})
	out := b.String()
	if strings.Contains(out, "AAAA") || strings.Contains(out, "next_page_token") {
		t.Errorf("opaque pagination cursor leaked into human output:\n%s", out)
	}
	if !strings.Contains(out, "has_more: true") {
		t.Errorf("has_more should still be shown:\n%s", out)
	}
}

func TestHumanPrintMultipleTables(t *testing.T) {
	var b bytes.Buffer
	humanPrint(&b, map[string]any{
		"rising": []any{map[string]any{"query": "a", "value": 10.0}},
		"top":    []any{map[string]any{"query": "b", "value": 20.0}},
	})
	out := b.String()
	if !strings.Contains(out, "[rising]") || !strings.Contains(out, "[top]") {
		t.Errorf("both arrays should render as labelled tables:\n%s", out)
	}
	if !strings.Contains(out, "query") || !strings.Contains(out, "\na ") {
		t.Errorf("table rows missing:\n%s", out)
	}
}

func TestPrintTableWideColumnLast(t *testing.T) {
	var b bytes.Buffer
	long := strings.Repeat("x", 120)
	printTable(&b, "families", []any{
		map[string]any{"family": "ads", "ready": false, "detail": long},
	})
	out := b.String()
	header := strings.SplitN(out, "\n", 2)[0]
	if strings.Index(header, "ready") > strings.Index(header, "detail") {
		t.Errorf("ready should precede detail: %q", header)
	}
	if !strings.Contains(out, long) {
		t.Errorf("the detail column must not be truncated:\n%s", out)
	}
}

func TestScalar(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{nil, ""},
		{"hi", "hi"},
		{3.0, "3"},
		{3.5, "3.5"},
		{true, "true"},
		{[]any{"a", "b", "c"}, "a, b, c"},
		{[]any{1.0, 2.0, 3.0, 4.0, 5.0, 6.0}, "[6]"},
		{map[string]any{"k": 1.0}, `{"k":1}`},
	}
	for _, c := range cases {
		if got := scalar(c.in); got != c.want {
			t.Errorf("scalar(%#v) = %q, want %q", c.in, got, c.want)
		}
	}
}
