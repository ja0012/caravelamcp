// Run once, interactively, from a machine with a browser, to grant OAuth
// consent for all scopes:
//
//	go run ./cmd/authenticate                  # the "default" account
//	go run ./cmd/authenticate --account foo    # a second account
//
// Writes config.TokensFileFor(account), the token the family's binaries
// load when a tool call selects that account (see internal/auth). See
// caravelamcp-authenticate(1).
package main

import (
	"context"
	"fmt"
	"os"

	"caravelamcp/internal/auth"
	"caravelamcp/internal/cliutil"
	"caravelamcp/internal/config"
	"caravelamcp/internal/docs"
)

const version = "0.1.0"

const usage = `usage: caravelamcp-authenticate [--account NAME] [-h|--help] [--version] [--man [5|7]]

One-time interactive OAuth consent flow for the caravelamcp binary
family. Requires a browser: opens a loopback server, prints a consent
URL, and waits up to five minutes for the redirect. Writes the token to
~/.config/caravelamcp/tokens.json (or accounts/NAME/tokens.json with
--account).

  --account NAME  grant consent for the account NAME (default: "default")
  -h, --help     show this message and exit
  --version      print version and exit
  --man          print the caravelamcp-authenticate(1) manual page (mdoc)
  --man 5        print caravelamcp.conf(5) instead
  --man 7        print the caravelamcp(7) family overview instead
`

func main() {
	args, account := extractAccount(os.Args[1:])

	if handled, code := cliutil.HandleStandardFlags(args, "caravelamcp-authenticate", version, usage,
		cliutil.Man{Section: "1", Content: docs.AuthenticateManPage},
		cliutil.Man{Section: "5", Aliases: []string{"conf", "caravelamcp.conf"}, Content: docs.ConfManPage},
		cliutil.Man{Section: "7", Content: docs.OverviewManPage},
	); handled {
		os.Exit(code)
	}

	if account == "" {
		account = config.DefaultAccount()
	}
	if err := auth.RunInteractiveAuth(context.Background(), account); err != nil {
		fmt.Fprintln(os.Stderr, "authenticate:", err)
		os.Exit(1)
	}
}

// extractAccount pulls "--account NAME" or "--account=NAME" out of args
// and returns the remaining args plus the name ("" if the flag was
// absent). The rest of the flag handling stays in cliutil.
func extractAccount(in []string) (rest []string, account string) {
	for i := 0; i < len(in); i++ {
		switch {
		case in[i] == "--account" && i+1 < len(in):
			account = in[i+1]
			i++
		case len(in[i]) > 10 && in[i][:10] == "--account=":
			account = in[i][10:]
		default:
			rest = append(rest, in[i])
		}
	}
	return rest, account
}
