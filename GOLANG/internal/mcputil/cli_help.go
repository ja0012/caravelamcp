package mcputil

import (
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
)

// firstLine trims a description to its first sentence-ish for a one-line
// listing. It breaks on a sentence-ending ". " but not on an abbreviation
// dot ("e.g. ", "i.e. "), and caps the length on a word boundary.
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '.' || s[i+1] != ' ' {
			continue
		}
		if i >= 2 && s[i-2] == '.' && s[i-1] >= 'a' && s[i-1] <= 'z' {
			continue // abbreviation: "e.g.", "i.e."
		}
		s = s[:i+1]
		break
	}
	if len(s) > 100 {
		cut := 99
		if sp := strings.LastIndexByte(s[:99], ' '); sp > 40 {
			cut = sp
		}
		s = strings.TrimRight(s[:cut], " ,;") + "…"
	}
	return s
}

// printCommands lists the top-level commands (families and bare tools).
func printCommands(bin string, w io.Writer, jsonOut bool) {
	families, bare := commandGroups(bin)
	bareEntry := func(name string) *entry {
		if e := registry[name]; e != nil {
			return e
		}
		return registry[bin+"_"+strings.ReplaceAll(name, "-", "_")]
	}

	if jsonOut {
		type cmd struct {
			Command     string   `json:"command"`
			Kind        string   `json:"kind"`
			Subcommands []string `json:"subcommands,omitempty"`
		}
		var out []cmd
		for _, fam := range sortedStrings(keysOf(families)) {
			var subs []string
			for _, n := range families[fam] {
				subs = append(subs, strings.ReplaceAll(strings.TrimPrefix(n, fam+"_"), "_", "-"))
			}
			sort.Strings(subs)
			out = append(out, cmd{Command: fam, Kind: "family", Subcommands: subs})
		}
		for _, n := range bare {
			out = append(out, cmd{Command: n, Kind: "tool"})
		}
		writeJSON(w, map[string]any{"binary": bin, "commands": out})
		return
	}

	fmt.Fprintf(w, "usage: %s [--json] [ACCOUNT] COMMAND [SUBCOMMAND] [--flags] [ARGS]\n", bin)
	fmt.Fprintf(w, "       %s serve            speak MCP over stdio (default when run by an MCP client)\n\n", bin)
	fmt.Fprintln(w, "command families (run the family name alone to list its subcommands):")
	for _, fam := range sortedStrings(keysOf(families)) {
		fmt.Fprintf(w, "  %-14s %d subcommands\n", fam, len(families[fam]))
	}
	if len(bare) > 0 {
		fmt.Fprintln(w, "\ncommands:")
		for _, n := range bare {
			if e := bareEntry(n); e != nil {
				fmt.Fprintf(w, "  %-14s %s\n", n, firstLine(e.desc))
			}
		}
	}
	fmt.Fprintf(w, "\n'%s help [COMMAND [SUBCOMMAND]]' or --help at any level; --json for a machine-readable manifest.\n", bin)
}

// printFamily lists the subcommands of one family.
func printFamily(bin, fam string, w io.Writer, wErr io.Writer, jsonOut bool) {
	tools := family(fam)
	if len(tools) == 0 {
		fmt.Fprintf(wErr, "%s: no command %q\n", bin, fam)
		return
	}
	if jsonOut {
		type sub struct {
			Subcommand  string `json:"subcommand"`
			Tool        string `json:"tool"`
			Description string `json:"description"`
		}
		var out []sub
		for verb, e := range tools {
			out = append(out, sub{strings.ReplaceAll(verb, "_", "-"), e.name, e.desc})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Subcommand < out[j].Subcommand })
		writeJSON(w, map[string]any{"command": fam, "subcommands": out})
		return
	}
	fmt.Fprintf(w, "%s %s <subcommand> [--flags]\n\n", bin, fam)
	verbs := keysOf(tools)
	sort.Strings(verbs)
	for _, v := range verbs {
		fmt.Fprintf(w, "  %-24s %s\n", strings.ReplaceAll(v, "_", "-"), firstLine(tools[v].desc))
	}
}

// printToolHelp prints one tool's description and generated flags.
func printToolHelp(bin string, e *entry, w io.Writer, jsonOut bool) {
	specs := specsFor(e.argsType)

	// flagName and flagType render a spec's CLI spelling and type label.
	flagName := func(s fieldSpec) string {
		n := "--" + strings.ReplaceAll(s.jsonName, "_", "-")
		if s.isJSON {
			n += "-json"
		}
		return n
	}
	flagType := func(s fieldSpec) string {
		switch {
		case s.isJSON:
			return "json"
		case s.kind == reflect.Slice:
			return "list"
		case s.kind >= reflect.Int && s.kind <= reflect.Uint64:
			return "int"
		case s.kind == reflect.Float32 || s.kind == reflect.Float64:
			return "number"
		default:
			return s.kind.String()
		}
	}

	if jsonOut {
		type flag struct {
			Flag        string `json:"flag"`
			Type        string `json:"type"`
			Required    bool   `json:"required"`
			Positional  bool   `json:"positional,omitempty"`
			Description string `json:"description,omitempty"`
		}
		var flags []flag
		for _, s := range specs {
			if s.jsonName == "account" {
				continue
			}
			flags = append(flags, flag{
				Flag: flagName(s), Type: flagType(s),
				Required: s.required, Positional: s.primary, Description: s.help,
			})
		}
		writeJSON(w, map[string]any{
			"tool": e.name, "command": displayName(e.name),
			"description": e.desc, "flags": flags,
			"accepts_account": hasField(e.argsType, "Account"),
		})
		return
	}

	fmt.Fprintf(w, "%s %s\n\n%s\n", bin, displayName(e.name), wrap(e.desc, 76))
	if hasField(e.argsType, "Account") {
		fmt.Fprintf(w, "\nA leading %s positional (a configured account name) selects the\ncredential; omitted, the default account is used.\n", "ACCOUNT")
	}

	// Required flags first, then optional; a positional field is noted.
	var req, opt []fieldSpec
	for _, s := range specs {
		if s.jsonName == "account" {
			continue
		}
		if s.required {
			req = append(req, s)
		} else {
			opt = append(opt, s)
		}
	}
	printFlagGroup := func(title string, group []fieldSpec) {
		if len(group) == 0 {
			return
		}
		fmt.Fprintf(w, "\n%s:\n", title)
		for _, s := range group {
			head := "  " + flagName(s) + "  " + flagType(s)
			if s.primary {
				head += "  (also a bare positional)"
			}
			fmt.Fprintln(w, head)
			if h := strings.TrimSpace(s.help); h != "" {
				for _, ln := range strings.Split(wrap(h, 68), "\n") {
					fmt.Fprintf(w, "      %s\n", ln)
				}
			}
		}
	}
	printFlagGroup("required", req)
	printFlagGroup("optional", opt)
	if len(req)+len(opt) == 0 {
		fmt.Fprintln(w, "\n(no flags)")
	}
}

// cliHelp implements "<binary> help [COMMAND [SUBCOMMAND]]".
func cliHelp(bin string, args []string, w, wErr io.Writer, jsonOut bool) int {
	switch len(args) {
	case 0:
		printCommands(bin, w, jsonOut)
	case 1:
		if e := registry[args[0]]; e != nil {
			printToolHelp(bin, e, w, jsonOut)
		} else if e := registry[bin+"_"+strings.ReplaceAll(args[0], "-", "_")]; e != nil {
			printToolHelp(bin, e, w, jsonOut)
		} else {
			printFamily(bin, args[0], w, wErr, jsonOut)
		}
	default:
		name := args[0] + "_" + strings.ReplaceAll(args[1], "-", "_")
		e := registry[name]
		if e == nil {
			fmt.Fprintf(wErr, "%s: no command %q %q\n", bin, args[0], args[1])
			return 6
		}
		printToolHelp(bin, e, w, jsonOut)
	}
	return 0
}

// --- small helpers ---

func hasField(t reflect.Type, name string) bool {
	for _, f := range reflect.VisibleFields(t) {
		if f.Name == name {
			return true
		}
	}
	return false
}

func keysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func sortedStrings(s []string) []string { sort.Strings(s); return s }

func wrap(s string, width int) string {
	var b strings.Builder
	col := 0
	for _, word := range strings.Fields(s) {
		if col > 0 && col+1+len(word) > width {
			b.WriteByte('\n')
			col = 0
		} else if col > 0 {
			b.WriteByte(' ')
			col++
		}
		b.WriteString(word)
		col += len(word)
	}
	return b.String()
}
