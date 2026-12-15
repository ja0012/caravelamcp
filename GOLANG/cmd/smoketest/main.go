// Command caravelamcp-smoketest exercises every read-only Google and
// Bing service against the live APIs and prints a pass/fail table. It
// calls only "list" and "get" style operations — never send, create,
// upload or delete — so it is safe to run against a real account.
//
// It resolves credentials and configuration exactly as caravelamcp(1)
// does (see internal/config), so a smoke test that passes means the real
// servers will authenticate. A missing credential shows as FAIL with the
// explanatory error, not a crash. Transient network and 5xx errors are
// retried once.
//
// The checks themselves live in internal/probe (shared with the
// caravelamcp_status tool); this command adds the Gmail checks — which
// belong to mailmcp, not caravelamcp — and prints the table.
//
// See caravelamcp-smoketest(1).
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"caravelamcp/internal/cliutil"
	"caravelamcp/internal/docs"
	"caravelamcp/internal/probe"
	"caravelamcp/internal/services/gmail"
)

const version = "0.1.0"

const usage = `usage: caravelamcp-smoketest [-h|--help] [--version] [--man] [filter]

Calls one or two read-only operations per Google/Bing service against the
live APIs, with the same config caravelamcp(1) uses, and prints a
pass/fail table. No side effects. Exits non-zero if any check failed.

  filter   run only checks whose "<service> <name>" contains this string
           (e.g. "trends", "gmail get")

  -h, --help     show this message and exit
  --version      print version and exit
  --man          print the caravelamcp-smoketest(1) manual page
`

func main() {
	if handled, code := cliutil.HandleStandardFlags(os.Args[1:], "caravelamcp-smoketest", version, usage,
		cliutil.Man{Section: "1", Content: docs.SmoketestManPage},
	); handled {
		os.Exit(code)
	}

	filter := ""
	if len(os.Args) > 1 {
		filter = os.Args[1]
	}

	// The point of the smoke test is to catch a broken API, so the Trends
	// checks must hit the live endpoint even if today's result is cached.
	os.Setenv("CARAVELAMCP_TRENDS_NO_CACHE", "1")

	checks := append(probe.Checks(), gmailChecks()...)
	results := probe.Run(checks, filter)

	pass, fail, skip := 0, 0, 0
	for _, r := range results {
		switch r.Status {
		case "OK":
			pass++
		case "FAIL":
			fail++
		default:
			skip++
		}
		fmt.Printf("%-4s  %-9s %-24s %7s  %s\n",
			r.Status, r.Service, r.Name, r.Duration.Round(time.Millisecond), r.Detail)
	}

	fmt.Printf("\n%d ok, %d fail, %d skip\n", pass, fail, skip)
	if fail > 0 {
		os.Exit(1)
	}
}

// gmailChecks are kept here, not in internal/probe, so importing probe
// (from cmd/server, for caravelamcp_status) does not pull the gmail
// package into the caravelamcp binary.
func gmailChecks() []probe.Check {
	var firstMsgID string
	return []probe.Check{
		{Service: "gmail", Name: "search_messages", Fn: func(ctx context.Context) (any, error) {
			out, err := gmail.SearchMessages(ctx, gmail.SearchMessagesArgs{Query: "newer_than:60d", MaxResults: 3})
			if err == nil {
				firstMsgID = probe.DigString(out, "messages", "0", "id")
			}
			return out, err
		}},
		{Service: "gmail", Name: "get_message", Fn: func(ctx context.Context) (any, error) {
			if firstMsgID == "" {
				return nil, probe.Skip("no message id from search")
			}
			return gmail.GetMessage(ctx, gmail.MessageIDArgs{MessageID: firstMsgID})
		}},
	}
}
