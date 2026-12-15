// Command mailmcp is an MCP server for Gmail: read, search, send, reply,
// forward, drafts, labels, filters, message modification and vacation
// settings. Part of the binary family split out of caravelamcp
// .
//
// It shares internal/config and internal/auth with caravelamcp — same
// ~/.config/caravelamcp/ tree, same OAuth token. The token must carry
// the "https://mail.google.com/" and "gmail.settings.basic" scopes; run
// caravelamcp-authenticate once after that change.
//
// gmail_delete_permanently and gmail_delete_label go through
// config.Destructive: refused unless AllowDestructive is on AND the call
// passes "confirm": true. See caravelamcp.conf(5).
package main

import (
	"context"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"caravelamcp/internal/cliutil"
	"caravelamcp/internal/docs"
	"caravelamcp/internal/mcputil"
	"caravelamcp/internal/services/gmail"
)

const version = "0.1.0"

const usage = `usage: mailmcp [--man [5|7]]                   (documentation)
       mailmcp [serve]                        (MCP server over stdio)
       mailmcp [--json] gmail SUBCOMMAND [--flags]   (CLI)

Gmail as an MCP server for an agent, or as a navigable CLI (31 tools,
gmail_ prefix). With no arguments (or "serve") it speaks MCP over stdio.
Otherwise run one tool directly:

  mailmcp gmail                      list the gmail subcommands
  mailmcp gmail search --help
  mailmcp --json gmail search "is:unread newer_than:1d"

Shares config and the OAuth token with caravelamcp under
~/.config/caravelamcp/. Needs the full Gmail scopes on the token — run
caravelamcp-authenticate after they are added. gmail_delete_permanently
and gmail_delete_label need 'AllowDestructive yes' and --confirm.

  -h, --help     this message, or SUBCOMMAND help after a command
  --version      print version and exit
  --man [5|7]    print the manual page (mdoc); pipe to: mandoc | less
`

func main() {
	if handled, code := cliutil.HandleStandardFlags(os.Args[1:], "mailmcp", version, usage,
		cliutil.Man{Section: "1", Content: docs.MailManPage},
		cliutil.Man{Section: "5", Aliases: []string{"conf", "caravelamcp.conf"}, Content: docs.ConfManPage},
		cliutil.Man{Section: "7", Content: docs.OverviewManPage},
	); handled {
		os.Exit(code)
	}

	s := mcp.NewServer(&mcp.Implementation{Name: "mailmcp", Version: version}, nil)

	// read
	register(s, "gmail_search", "Search messages with Gmail query syntax, e.g. 'from:x@y.com is:unread newer_than:7d'.", gmail.SearchMessages)
	register(s, "gmail_get_message", "One message: headers, snippet and decoded body.", gmail.GetMessage)
	register(s, "gmail_get_thread", "Every message in a thread.", gmail.GetThread)
	register(s, "gmail_list_attachments", "The attachment parts of a message.", gmail.ListAttachments)
	register(s, "gmail_download_attachment", "One attachment's bytes, base64-encoded (message_id, attachment_id).", gmail.DownloadAttachment)
	register(s, "gmail_list_history", "Mailbox changes since a historyId (incremental sync).", gmail.ListHistory)

	// send
	register(s, "gmail_send", "Send a message: to/cc/bcc, subject, body (plain), optional html and attachments.", gmail.SendMessage)
	register(s, "gmail_reply", "Reply in the same thread as message_id (reply_all optional).", gmail.Reply)
	register(s, "gmail_forward", "Forward a message to a new recipient, quoting the original.", gmail.Forward)

	// drafts
	register(s, "gmail_create_draft", "Save a new draft (same fields as gmail_send).", gmail.CreateDraft)
	register(s, "gmail_update_draft", "Replace a draft's content (draft_id + the send fields).", gmail.UpdateDraft)
	register(s, "gmail_list_drafts", "Saved drafts.", gmail.ListDrafts)
	register(s, "gmail_send_draft", "Send an existing draft (draft_id).", gmail.SendDraft)
	register(s, "gmail_delete_draft", "Discard a draft (draft_id) — it was never sent.", gmail.DeleteDraft)

	// modify
	register(s, "gmail_modify_labels", "Add and/or remove label IDs on one or more messages (message_ids, add, remove).", gmail.ModifyLabels)
	register(s, "gmail_mark_read", "Remove the UNREAD label.", gmail.MarkRead)
	register(s, "gmail_mark_unread", "Add the UNREAD label.", gmail.MarkUnread)
	register(s, "gmail_star", "Add the STARRED label.", gmail.Star)
	register(s, "gmail_unstar", "Remove the STARRED label.", gmail.Unstar)
	register(s, "gmail_archive", "Remove the INBOX label.", gmail.Archive)
	register(s, "gmail_trash", "Move a message to the trash (reversible with gmail_untrash).", gmail.Trash)
	register(s, "gmail_untrash", "Restore a message from the trash.", gmail.Untrash)
	register(s, "gmail_delete_permanently", `Delete a message forever, bypassing the trash. Irreversible — needs AllowDestructive + "confirm": true.`, gmail.DeletePermanently)

	// labels
	register(s, "gmail_list_labels", "All labels, system and user.", gmail.ListLabels)
	register(s, "gmail_create_label", "Create a user label (name, e.g. \"Clients/Acme\").", gmail.CreateLabel)
	register(s, "gmail_delete_label", `Delete a user label and remove it from every message. Irreversible — needs AllowDestructive + "confirm": true.`, gmail.DeleteLabel)

	// filters
	register(s, "gmail_list_filters", "Mail filters.", gmail.ListFilters)
	register(s, "gmail_create_filter", "Create a filter (from/to/subject or raw query; add_label_ids / remove_label_ids).", gmail.CreateFilter)
	register(s, "gmail_delete_filter", "Remove a mail filter (filter_id).", gmail.DeleteFilter)

	// settings
	register(s, "gmail_get_vacation", "The vacation responder settings.", gmail.GetVacation)
	register(s, "gmail_set_vacation", "Turn the vacation responder on or off (enabled, subject, body, restrict_to_contacts).", gmail.SetVacation)

	mcputil.RunOrServe("mailmcp", s)
}

// register is a thin alias for mcputil.Register kept so the ~31 call
// sites below stay unqualified. mailmcp's argument structs do not embed
// config.AccountArg yet — multi-account for Workspace binaries is
// deferred (see the spec).
func register[Args any](s *mcp.Server, name, desc string, fn func(context.Context, Args) (any, error)) {
	mcputil.Register(s, name, desc, fn)
}
