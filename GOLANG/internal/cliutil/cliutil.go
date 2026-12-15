// Package cliutil gives every command in this module the same three
// flags — -h/--help, --version, --man — so no cmd/* has to parse
// arguments itself.
//
// Conventions, all deliberate:
//
//   - --help writes a short usage summary to standard error, never
//     standard output: a server's standard output is the MCP JSON-RPC
//     channel and must stay uncontaminated even when a flag is misused.
//   - --version writes "<name> <version>" to standard output and is
//     meant to be script-readable.
//   - --man writes embedded mdoc(7) source to standard output, for
//     `prog --man | mandoc | less`. An optional section argument
//     (`--man 5`, `--man 7`) selects a companion page; see Man.
package cliutil

import (
	"fmt"
	"os"
)

// Man is one embedded manual page. Section is "1", "5", "7"; Aliases are
// extra tokens that also select it (e.g. "conf" for caravelamcp.conf).
type Man struct {
	Section string
	Aliases []string
	Content string
}

// HandleStandardFlags inspects args (typically os.Args[1:]) for -h/--help,
// --version and --man and handles them. It reports whether it did; if true
// the caller must exit immediately with the returned code.
//
// Only a *leading* standard flag is honoured: "prog --help", "prog --man 5".
// Once a non-flag token appears it is a CLI subcommand ("prog gsc
// list-sites --help"), and --help/--version there belong to the CLI
// front-end, which renders per-command help — so this returns false and
// lets the caller fall through to it.
//
// pages must be non-empty. pages[0] is this command's own page and the
// target of a bare --man; a later "--man <section>" or "--man <alias>"
// selects another entry.
func HandleStandardFlags(args []string, progName, version, usage string, pages ...Man) (handled bool, exitCode int) {
	if len(args) == 0 || !isFlag(args[0]) {
		return false, 0
	}
	switch args[0] {
	case "-h", "--help":
		fmt.Fprint(os.Stderr, usage)
		return true, 0
	case "--version":
		fmt.Printf("%s %s\n", progName, version)
		return true, 0
	case "--man":
		if len(args) > 1 {
			if m, ok := lookup(pages, args[1]); ok {
				fmt.Print(m)
				return true, 0
			}
		}
		fmt.Print(pages[0].Content)
		return true, 0
	}
	return false, 0
}

func isFlag(s string) bool { return len(s) > 0 && s[0] == '-' }

func lookup(pages []Man, want string) (string, bool) {
	for _, p := range pages {
		if p.Section == want {
			return p.Content, true
		}
		for _, a := range p.Aliases {
			if a == want {
				return p.Content, true
			}
		}
	}
	return "", false
}
