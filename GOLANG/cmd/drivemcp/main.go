// Command drivemcp is an MCP server for Google Drive: search, read,
// create, upload, edit, move, copy, trash, delete, share, revisions and
// comments. Part of the binary family split out of caravelamcp
// .
//
// It shares internal/config and internal/auth with caravelamcp — same
// ~/.config/caravelamcp/ tree, same OAuth token. The token must carry
// the full "https://www.googleapis.com/auth/drive" scope; run
// caravelamcp-authenticate once after that scope is added.
//
// Irreversible operations (permanent delete, empty trash, unshare,
// public "anyone" links) are refused unless AllowDestructive is on AND
// the call passes "confirm": true. See caravelamcp.conf(5).
package main

import (
	"context"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"caravelamcp/internal/cliutil"
	"caravelamcp/internal/docs"
	"caravelamcp/internal/mcputil"
	"caravelamcp/internal/services/drive"
)

const version = "0.1.0"

const usage = `usage: drivemcp [--man [5|7]]                  (documentation)
       drivemcp [serve]                       (MCP server over stdio)
       drivemcp [--json] drive SUBCOMMAND [--flags]   (CLI)

Google Drive as an MCP server for an agent, or as a navigable CLI (26
tools, drive_ prefix). With no arguments (or "serve") it speaks MCP over
stdio. Otherwise run one tool directly:

  drivemcp drive                    list the drive subcommands
  drivemcp drive search --help
  drivemcp --json drive search "name contains 'briefing'"

Shares config and the OAuth token with caravelamcp under
~/.config/caravelamcp/. Needs the full drive scope on the token — run
caravelamcp-authenticate after adding it. Irreversible tools need
'AllowDestructive yes' in caravelamcp.conf and --confirm.

  -h, --help     this message, or SUBCOMMAND help after a command
  --version      print version and exit
  --man [5|7]    print the manual page (mdoc); pipe to: mandoc | less
`

func main() {
	if handled, code := cliutil.HandleStandardFlags(os.Args[1:], "drivemcp", version, usage,
		cliutil.Man{Section: "1", Content: docs.DriveManPage},
		cliutil.Man{Section: "5", Aliases: []string{"conf", "caravelamcp.conf"}, Content: docs.ConfManPage},
		cliutil.Man{Section: "7", Content: docs.OverviewManPage},
	); handled {
		os.Exit(code)
	}

	s := mcp.NewServer(&mcp.Implementation{Name: "drivemcp", Version: version}, nil)

	// read
	register(s, "drive_search", `Search files with Drive query syntax, e.g. "name contains 'briefing' and trashed=false".`, drive.SearchFiles)
	register(s, "drive_list_folder", "List the direct children of a folder (folder_id, or 'root').", drive.ListFolder)
	register(s, "drive_get_metadata", "Metadata for one file: name, type, parents, owners, size, links, capabilities.", drive.GetFileMetadata)
	register(s, "drive_read_content", "A file's text content. Google Docs/Sheets/Slides are exported to text/csv.", drive.ReadFileContent)

	// create / edit
	register(s, "drive_create_folder", "Create a folder (name, optional parent_id).", drive.CreateFolder)
	register(s, "drive_upload", "Create a new file with content (content_text or content_base64; optional mime_type, parent_id).", drive.Upload)
	register(s, "drive_update_content", "Replace a file's content with a new revision (content_text or content_base64).", drive.UpdateContent)
	register(s, "drive_update_metadata", "Rename, re-describe, star/unstar, or move a file (add_parent / remove_parent).", drive.UpdateMetadata)
	register(s, "drive_copy", "Duplicate a file (optional name, parent_id).", drive.Copy)

	// trash / delete
	register(s, "drive_trash", "Move a file to the trash (reversible with drive_untrash).", drive.Trash)
	register(s, "drive_untrash", "Restore a file from the trash.", drive.Untrash)
	register(s, "drive_delete_permanently", `Delete a file forever, bypassing the trash. Irreversible — needs AllowDestructive + "confirm": true.`, drive.DeletePermanently)
	register(s, "drive_empty_trash", `Permanently delete everything in the trash. Irreversible — needs AllowDestructive + "confirm": true.`, drive.EmptyTrash)

	// sharing
	register(s, "drive_list_permissions", "Who a file is shared with.", drive.ListPermissions)
	register(s, "drive_share", `Grant access: type (user/group/domain/anyone), role (reader/commenter/writer), email_address or domain. type "anyone" (public link) needs AllowDestructive + confirm.`, drive.Share)
	register(s, "drive_update_permission", "Change an existing grant's role (permission_id, role).", drive.UpdatePermission)
	register(s, "drive_unshare", `Revoke a grant (permission_id). Needs AllowDestructive + "confirm": true.`, drive.Unshare)

	// revisions
	register(s, "drive_list_revisions", "A file's stored revisions.", drive.ListRevisions)
	register(s, "drive_get_revision", "One revision's metadata (file_id, revision_id).", drive.GetRevision)
	register(s, "drive_delete_revision", `Permanently remove one stored revision. Irreversible — needs AllowDestructive + "confirm": true.`, drive.DeleteRevision)

	// comments
	register(s, "drive_list_comments", "The comment threads on a file, with replies.", drive.ListComments)
	register(s, "drive_create_comment", "Add a new comment thread to a file.", drive.CreateComment)
	register(s, "drive_reply_comment", "Post a reply on an existing comment thread (comment_id).", drive.ReplyComment)
	register(s, "drive_resolve_comment", "Mark a comment thread resolved.", drive.ResolveComment)

	// context
	register(s, "drive_about", "The signed-in user and their storage quota.", drive.About)
	register(s, "drive_list_shared_drives", "The shared drives the user can access.", drive.ListSharedDrives)

	mcputil.RunOrServe("drivemcp", s)
}

// register adapts a plain service function (func(ctx, Args) (any, error))
// into an mcp tool handler. fn must have that shape.
// register is a thin alias for mcputil.Register kept so the ~26 call
// sites below stay unqualified. drivemcp's argument structs do not embed
// config.AccountArg yet — multi-account for Workspace binaries is
// deferred (see the spec) — so the account threading in mcputil.Register
// is a no-op here for now, and adding it later is a one-line change per
// struct.
func register[Args any](s *mcp.Server, name, desc string, fn func(context.Context, Args) (any, error)) {
	mcputil.Register(s, name, desc, fn)
}
