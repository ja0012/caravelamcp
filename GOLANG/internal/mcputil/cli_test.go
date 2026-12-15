package mcputil

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"caravelamcp/internal/apierr"
	"caravelamcp/internal/config"
)

// --- test fixtures -----------------------------------------------------

// fakeArgs exercises every flag kind specsFor / parseToolFlags handles.
type fakeArgs struct {
	config.AccountArg
	config.DryRunArg
	Query   string         `json:"query" cli:"positional"`
	Limit   int64          `json:"limit,omitempty"`
	Ratio   float64        `json:"ratio,omitempty"`
	Deep    bool           `json:"deep,omitempty"`
	Tags    []string       `json:"tags,omitempty"`
	Filter  map[string]any `json:"filter,omitempty"`
	Comment string         `json:"comment,omitempty"`
}

// withRegistry swaps in a fresh registry for the duration of a test.
func withRegistry(t *testing.T, entries ...*entry) {
	t.Helper()
	saved := registry
	registry = map[string]*entry{}
	for _, e := range entries {
		registry[e.name] = e
	}
	t.Cleanup(func() { registry = saved })
}

// echoEntry is a registry entry whose run() returns its decoded args plus
// anything in `out`, so a test can assert what RunCLI passed through.
func echoEntry(name, desc string, argsType reflect.Type, out any) *entry {
	return &entry{
		name: name, desc: desc, argsType: argsType,
		run: func(_ context.Context, argsJSON []byte) (any, error) {
			var m map[string]any
			_ = json.Unmarshal(argsJSON, &m)
			if out != nil {
				return out, nil
			}
			return map[string]any{"got": m}, nil
		},
	}
}

func errEntry(name string, code apierr.Code) *entry {
	return &entry{
		name: name, desc: "always fails", argsType: reflect.TypeOf(struct{}{}),
		run: func(context.Context, []byte) (any, error) {
			return nil, &apierr.Error{Code: code, Message: "boom"}
		},
	}
}

// --- takeGlobalFlags --------------------------------------------------

func TestTakeGlobalFlags(t *testing.T) {
	cases := []struct {
		in       []string
		wantRest []string
		wantJSON bool
	}{
		{[]string{"gsc", "list-sites"}, []string{"gsc", "list-sites"}, false},
		{[]string{"--json", "gsc", "list-sites"}, []string{"gsc", "list-sites"}, true},
		{[]string{"gsc", "list-sites", "--json"}, []string{"gsc", "list-sites"}, true},
		{[]string{"-v", "gsc", "-q", "list-sites", "--json"}, []string{"gsc", "list-sites"}, true},
		{[]string{"gsc", "sa", "--filters-json", "x"}, []string{"gsc", "sa", "--filters-json", "x"}, false},
		{[]string{"-h"}, []string{"-h"}, false},
	}
	for _, c := range cases {
		rest, js := takeGlobalFlags(c.in)
		if js != c.wantJSON || !reflect.DeepEqual(rest, c.wantRest) {
			t.Errorf("takeGlobalFlags(%v) = %v,%v; want %v,%v", c.in, rest, js, c.wantRest, c.wantJSON)
		}
	}
}

// --- specsFor --------------------------------------------------------

func TestSpecsFor(t *testing.T) {
	specs := specsFor(reflect.TypeOf(fakeArgs{}))
	byName := map[string]fieldSpec{}
	for _, s := range specs {
		byName[s.jsonName] = s
	}

	if _, ok := byName["account"]; !ok {
		t.Fatal("embedded AccountArg field not surfaced")
	}
	if s := byName["query"]; !s.primary || !s.required {
		t.Errorf("query: primary=%v required=%v, want both true", s.primary, s.required)
	}
	if s := byName["limit"]; s.required {
		t.Error("limit has ,omitempty — should be optional")
	}
	if s := byName["ratio"]; s.isJSON {
		t.Error("float64 must be a scalar flag, not --ratio-json")
	}
	if s := byName["filter"]; !s.isJSON {
		t.Error("map field must be taken as --filter-json")
	}
	if s := byName["tags"]; s.isJSON || s.kind != reflect.Slice {
		t.Errorf("[]string must be a repeatable list flag, got isJSON=%v kind=%v", s.isJSON, s.kind)
	}
}

// --- parseToolFlags + assign ----------------------------------------

func TestParseToolFlags(t *testing.T) {
	e := &entry{name: "x_do", argsType: reflect.TypeOf(fakeArgs{})}

	t.Run("mixed flags and positional", func(t *testing.T) {
		m, help, err := parseToolFlags(e, []string{
			"--limit", "5", "--ratio=1.5", "--deep",
			"--tags", "a,b", "--tags", "c",
			"--filter-json", `{"k":1}`, "hello world",
		})
		if err != nil || help {
			t.Fatalf("err=%v help=%v", err, help)
		}
		if m["limit"] != int64(5) || m["ratio"] != 1.5 || m["deep"] != true {
			t.Errorf("scalars wrong: %#v", m)
		}
		if got := m["tags"].([]string); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
			t.Errorf("tags = %v", got)
		}
		if f, ok := m["filter"].(map[string]any); !ok || f["k"].(float64) != 1 {
			t.Errorf("filter = %#v", m["filter"])
		}
		if m["query"] != "hello world" {
			t.Errorf("positional not mapped to query: %#v", m["query"])
		}
	})

	t.Run("positional never falls onto an embedded view/account string", func(t *testing.T) {
		// noPositionalArgs has no cli:"positional" tag; its only direct
		// string is Name. The embedded ViewArg.View must not swallow it.
		type noPositionalArgs struct {
			config.ViewArg
			Name string `json:"name,omitempty"`
		}
		e := &entry{name: "x_y", argsType: reflect.TypeOf(noPositionalArgs{})}
		m, _, err := parseToolFlags(e, []string{"the-value"})
		if err != nil {
			t.Fatal(err)
		}
		if m["name"] != "the-value" || m["view"] != nil {
			t.Errorf("positional landed on the wrong field: %#v", m)
		}
	})

	t.Run("flag errors name the --hyphen-flag not the json_field", func(t *testing.T) {
		_, _, err := parseToolFlags(e, []string{"--limit", "abc"})
		if err == nil || !strings.Contains(err.Error(), "--limit") || strings.Contains(err.Error(), "json") {
			t.Errorf("error should mention --limit: %v", err)
		}
	})

	t.Run("help flag", func(t *testing.T) {
		_, help, err := parseToolFlags(e, []string{"--help"})
		if err != nil || !help {
			t.Fatalf("want help=true err=nil, got %v %v", help, err)
		}
	})

	t.Run("unknown flag", func(t *testing.T) {
		if _, _, err := parseToolFlags(e, []string{"--nope", "1"}); err == nil {
			t.Fatal("want error for unknown flag")
		}
	})

	t.Run("non-numeric int", func(t *testing.T) {
		if _, _, err := parseToolFlags(e, []string{"--limit", "abc"}); err == nil {
			t.Fatal("want error for non-numeric --limit")
		}
	})

	t.Run("bad json", func(t *testing.T) {
		if _, _, err := parseToolFlags(e, []string{"--filter-json", "{oops"}); err == nil {
			t.Fatal("want error for malformed --filter-json")
		}
	})

	t.Run("missing value", func(t *testing.T) {
		if _, _, err := parseToolFlags(e, []string{"--limit"}); err == nil {
			t.Fatal("want error for --limit with no value")
		}
	})
}

// --- commandGroups --------------------------------------------------

func TestCommandGroups(t *testing.T) {
	withRegistry(t,
		&entry{name: "gsc_list_sites"}, &entry{name: "gsc_search_analytics"},
		&entry{name: "ga4_run_report"},
		&entry{name: "whoami"},
		&entry{name: "seomcp_status"}, // <bin>_<verb> -> bare "status"
	)
	fams, bare := commandGroups("seomcp")
	if len(fams["gsc"]) != 2 || len(fams["ga4"]) != 1 {
		t.Errorf("families = %v", fams)
	}
	if !reflect.DeepEqual(bare, []string{"status", "whoami"}) {
		t.Errorf("bare = %v, want [status whoami]", bare)
	}
}

// --- RunCLI end to end ---------------------------------------------

func runCLI(t *testing.T, args ...string) (code int, out, errOut string) {
	t.Helper()
	var so, se bytes.Buffer
	code = RunCLI("seomcp", args, &so, &se)
	return code, so.String(), se.String()
}

func TestRunCLINavigation(t *testing.T) {
	withRegistry(t, &entry{name: "gsc_list_sites", desc: "list props"},
		&entry{name: "gsc_search_analytics", desc: "query"})

	code, out, _ := runCLI(t)
	if code != 0 || !strings.Contains(out, "gsc") {
		t.Errorf("bare invocation: code=%d out=%q", code, out)
	}

	// Browsing a family (no subcommand) is a success.
	code, out, _ = runCLI(t, "gsc")
	if code != 0 || !strings.Contains(out, "search-analytics") {
		t.Errorf("family listing: code=%d out=%q", code, out)
	}
	// Naming a verb that does not exist is an error, but still lists the family.
	code, out, se := runCLI(t, "gsc", "no-such-verb")
	if code != 6 || !strings.Contains(out, "search-analytics") || !strings.Contains(se, "no-such-verb") {
		t.Errorf("bad subcommand: code=%d out=%q stderr=%q", code, out, se)
	}

	code, out, _ = runCLI(t, "--json")
	var manifest struct {
		Commands []struct {
			Command string `json:"command"`
		} `json:"commands"`
	}
	if err := json.Unmarshal([]byte(out), &manifest); err != nil || code != 0 {
		t.Fatalf("--json manifest: code=%d err=%v out=%q", code, err, out)
	}
	if len(manifest.Commands) != 1 || manifest.Commands[0].Command != "gsc" {
		t.Errorf("manifest = %+v", manifest.Commands)
	}
}

func TestRunCLIUnknownCommand(t *testing.T) {
	withRegistry(t, &entry{name: "gsc_list_sites"})
	code, _, se := runCLI(t, "frobnicate")
	if code != 6 || !strings.Contains(se, "unknown command") {
		t.Errorf("code=%d stderr=%q", code, se)
	}
}

func TestRunCLIToolResolutionAndAccount(t *testing.T) {
	withRegistry(t, echoEntry("gsc_search_analytics", "query", reflect.TypeOf(fakeArgs{}), nil))

	// family + verb, a positional, an account, and --json
	code, out, _ := runCLI(t, "default", "gsc", "search-analytics", "brasil", "--json", "--limit", "3")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	var got struct {
		Got map[string]any `json:"got"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad json: %v (%q)", err, out)
	}
	if got.Got["account"] != "default" {
		t.Errorf("account not threaded: %#v", got.Got)
	}
	if got.Got["query"] != "brasil" || got.Got["limit"].(float64) != 3 {
		t.Errorf("args not passed through: %#v", got.Got)
	}
}

func TestRunCLIErrorExitCodes(t *testing.T) {
	withRegistry(t,
		errEntry("gsc_a", apierr.CodeAuth),
		errEntry("gsc_b", apierr.CodeNotFound),
		errEntry("gsc_c", apierr.CodeBadRequest),
	)
	for _, c := range []struct {
		verb string
		want int
	}{{"a", 2}, {"b", 5}, {"c", 6}} {
		code, _, se := runCLI(t, "gsc", c.verb)
		if code != c.want {
			t.Errorf("%s: code=%d want %d (stderr %q)", c.verb, code, c.want, se)
		}
	}

	// --json routes the error to stdout as {"error": {...}}
	code, out, _ := runCLI(t, "--json", "gsc", "a")
	if code != 2 || !strings.Contains(out, `"code": "AUTH"`) {
		t.Errorf("json error: code=%d out=%q", code, out)
	}
}

func TestInvokeDryRun(t *testing.T) {
	got, err := invoke(context.Background(),
		func(context.Context, fakeArgs) (any, error) {
			t.Fatal("service fn must not run on dry_run")
			return nil, nil
		},
		fakeArgs{DryRunArg: config.DryRunArg{DryRun: true}, Query: "q"},
		"Submit or resubmit a sitemap. Does other things too.")
	if err != nil {
		t.Fatal(err)
	}
	m := got.(map[string]any)
	if m["dry_run"] != true || m["would"] != "Submit or resubmit a sitemap." {
		t.Errorf("dry-run preview = %#v", m)
	}
	if _, ok := m["args_echo"]; !ok {
		t.Error("preview missing args_echo")
	}
}

func TestInvokeNoDryRunRunsFn(t *testing.T) {
	ran := false
	_, err := invoke(context.Background(),
		func(context.Context, fakeArgs) (any, error) { ran = true; return map[string]any{}, nil },
		fakeArgs{Query: "q"}, "desc")
	if err != nil || !ran {
		t.Fatalf("service fn should run when dry_run is false (ran=%v err=%v)", ran, err)
	}
}
