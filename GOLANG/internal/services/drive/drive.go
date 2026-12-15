// Package drive provides Google Drive tools: search, read, create,
// upload, edit, move, copy, trash, delete, share, revisions and
// comments. Full read-write — the
// "https://www.googleapis.com/auth/drive" scope (see internal/config).
//
// NOTE: irreversible operations (DeletePermanently, EmptyTrash,
// DeleteRevision, Unshare, and Share with type "anyone") route through
// config.Destructive, which refuses them unless AllowDestructive is set
// and the call passes confirm=true. Trash and Untrash are reversible and
// do not.
//
// Every Files call sets SupportsAllDrives(true) so the tools also work
// on shared drives, not just My Drive.
package drive

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"strings"

	"google.golang.org/api/drive/v3"
	"google.golang.org/api/option"

	"caravelamcp/internal/auth"
	"caravelamcp/internal/config"
	"caravelamcp/internal/mcputil"
)

// fileFields is the metadata field mask returned for a single file.
const fileFields = "id,name,mimeType,description,starred,trashed,parents," +
	"owners(displayName,emailAddress),modifiedTime,createdTime,size,version," +
	"webViewLink,iconLink,shared,capabilities(canEdit,canShare,canDelete)"

// exportableMIME: Google-native formats have no raw bytes and must be
// exported to a plain format first.
var exportableMIME = map[string]string{
	"application/vnd.google-apps.document":     "text/plain",
	"application/vnd.google-apps.spreadsheet":  "text/csv",
	"application/vnd.google-apps.presentation": "text/plain",
}

func service(ctx context.Context) (*drive.Service, error) {
	ts, err := auth.TokenSource(ctx)
	if err != nil {
		return nil, err
	}
	return drive.NewService(ctx, option.WithTokenSource(ts))
}

// contentReader turns the text/base64 pair of an upload argument into a
// reader. Exactly one must be set.
func contentReader(text, b64 string) (io.Reader, error) {
	switch {
	case text != "" && b64 != "":
		return nil, fmt.Errorf("give content_text or content_base64, not both")
	case text != "":
		return strings.NewReader(text), nil
	case b64 != "":
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, fmt.Errorf("content_base64 is not valid base64: %w", err)
		}
		return bytes.NewReader(raw), nil
	default:
		return nil, fmt.Errorf("content_text or content_base64 is required")
	}
}

// --- read ---

type SearchFilesArgs struct {
	config.ViewArg
	Query    string `json:"query" cli:"positional" jsonschema:"Drive query syntax, e.g. \"name contains 'briefing' and trashed=false\""`
	PageSize int64  `json:"page_size,omitempty" jsonschema:"defaults to 20, max 100"`
}

// SearchFiles searches files with Drive query syntax.
func SearchFiles(ctx context.Context, args SearchFilesArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	pageSize := args.PageSize
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	resp, err := svc.Files.List().
		Q(args.Query).
		PageSize(pageSize).
		Fields("nextPageToken,files(id,name,mimeType,modifiedTime,trashed,webViewLink)").
		IncludeItemsFromAllDrives(true).SupportsAllDrives(true).
		Do()
	if err != nil {
		return nil, fmt.Errorf("drive search_files: %w", err)
	}
	return mcputil.Page("files", nz(resp.Files), resp.NextPageToken), nil
}

type ListFolderArgs struct {
	config.ViewArg
	FolderID string `json:"folder_id" jsonschema:"id of the folder, or 'root'"`
	PageSize int64  `json:"page_size,omitempty" jsonschema:"defaults to 50"`
}

// ListFolder lists the direct children of a folder.
func ListFolder(ctx context.Context, args ListFolderArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	id := args.FolderID
	if id == "" {
		id = "root"
	}
	pageSize := args.PageSize
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 50
	}
	resp, err := svc.Files.List().
		Q(fmt.Sprintf("'%s' in parents and trashed=false", id)).
		PageSize(pageSize).
		Fields("nextPageToken,files(id,name,mimeType,modifiedTime,size,webViewLink)").
		IncludeItemsFromAllDrives(true).SupportsAllDrives(true).
		Do()
	if err != nil {
		return nil, fmt.Errorf("drive list_folder: %w", err)
	}
	return mcputil.Page("files", nz(resp.Files), resp.NextPageToken), nil
}

type FileIDArgs struct {
	FileID string `json:"file_id" jsonschema:"the file's Drive id (from drive_search or the /d/<id>/ segment of a Drive URL)"`
}

// GetFileMetadata gets metadata for one file.
func GetFileMetadata(ctx context.Context, args FileIDArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Files.Get(args.FileID).Fields(fileFields).SupportsAllDrives(true).Do()
	if err != nil {
		return nil, fmt.Errorf("drive get_file_metadata: %w", err)
	}
	return resp, nil
}

// ReadFileContent reads a file's text content. Google Docs/Sheets/Slides
// are exported as text/csv.
func ReadFileContent(ctx context.Context, args FileIDArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	meta, err := svc.Files.Get(args.FileID).Fields("mimeType").SupportsAllDrives(true).Do()
	if err != nil {
		return nil, fmt.Errorf("drive read_file_content: %w", err)
	}

	var body io.ReadCloser
	if exportMime, ok := exportableMIME[meta.MimeType]; ok {
		r, err := svc.Files.Export(args.FileID, exportMime).Download()
		if err != nil {
			return nil, fmt.Errorf("drive read_file_content: exporting: %w", err)
		}
		body = r.Body
	} else {
		r, err := svc.Files.Get(args.FileID).SupportsAllDrives(true).Download()
		if err != nil {
			return nil, fmt.Errorf("drive read_file_content: downloading: %w", err)
		}
		body = r.Body
	}
	defer body.Close()

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, body); err != nil {
		return nil, fmt.Errorf("drive read_file_content: reading body: %w", err)
	}
	return map[string]any{"content": buf.String(), "mime_type": meta.MimeType}, nil
}

// --- create / upload / edit ---

type CreateFolderArgs struct {
	config.DryRunArg
	Name     string `json:"name" jsonschema:"the new folder's name"`
	ParentID string `json:"parent_id,omitempty" jsonschema:"parent folder id; defaults to My Drive root"`
}

// CreateFolder creates a folder.
func CreateFolder(ctx context.Context, args CreateFolderArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	f := &drive.File{Name: args.Name, MimeType: "application/vnd.google-apps.folder"}
	if args.ParentID != "" {
		f.Parents = []string{args.ParentID}
	}
	resp, err := svc.Files.Create(f).Fields(fileFields).SupportsAllDrives(true).Do()
	if err != nil {
		return nil, fmt.Errorf("drive create_folder: %w", err)
	}
	return resp, nil
}

type UploadArgs struct {
	config.DryRunArg
	Name          string `json:"name" jsonschema:"the new file's name"`
	ParentID      string `json:"parent_id,omitempty" jsonschema:"parent folder id; defaults to My Drive root"`
	MimeType      string `json:"mime_type,omitempty" jsonschema:"e.g. text/plain, text/markdown, application/pdf; defaults to text/plain"`
	ContentText   string `json:"content_text,omitempty" jsonschema:"the file body as text; use this or content_base64"`
	ContentBase64 string `json:"content_base64,omitempty" jsonschema:"the file body as base64, for binary content; use this or content_text"`
}

// Upload creates a new file with content.
func Upload(ctx context.Context, args UploadArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	rdr, err := contentReader(args.ContentText, args.ContentBase64)
	if err != nil {
		return nil, fmt.Errorf("drive upload: %w", err)
	}
	mime := args.MimeType
	if mime == "" {
		mime = "text/plain"
	}
	f := &drive.File{Name: args.Name, MimeType: mime}
	if args.ParentID != "" {
		f.Parents = []string{args.ParentID}
	}
	resp, err := svc.Files.Create(f).Media(rdr).Fields(fileFields).SupportsAllDrives(true).Do()
	if err != nil {
		return nil, fmt.Errorf("drive upload: %w", err)
	}
	return resp, nil
}

type UpdateContentArgs struct {
	config.DryRunArg
	FileID        string `json:"file_id" jsonschema:"the file to overwrite (a new revision is stored)"`
	ContentText   string `json:"content_text,omitempty" jsonschema:"the replacement body as text; use this or content_base64"`
	ContentBase64 string `json:"content_base64,omitempty" jsonschema:"the replacement body as base64; use this or content_text"`
}

// UpdateContent replaces a file's content (a new revision).
func UpdateContent(ctx context.Context, args UpdateContentArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	rdr, err := contentReader(args.ContentText, args.ContentBase64)
	if err != nil {
		return nil, fmt.Errorf("drive update_content: %w", err)
	}
	resp, err := svc.Files.Update(args.FileID, &drive.File{}).Media(rdr).Fields(fileFields).SupportsAllDrives(true).Do()
	if err != nil {
		return nil, fmt.Errorf("drive update_content: %w", err)
	}
	return resp, nil
}

type UpdateMetadataArgs struct {
	config.DryRunArg
	FileID       string `json:"file_id" jsonschema:"the file to modify"`
	Name         string `json:"name,omitempty" jsonschema:"new name"`
	Description  string `json:"description,omitempty" jsonschema:"new description text"`
	Starred      *bool  `json:"starred,omitempty" jsonschema:"set or clear the star"`
	AddParent    string `json:"add_parent,omitempty" jsonschema:"folder id to move the file into"`
	RemoveParent string `json:"remove_parent,omitempty" jsonschema:"current folder id to move the file out of"`
}

// UpdateMetadata renames, restarts, moves, or re-describes a file.
func UpdateMetadata(ctx context.Context, args UpdateMetadataArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	f := &drive.File{}
	if args.Name != "" {
		f.Name = args.Name
	}
	if args.Description != "" {
		f.Description = args.Description
	}
	if args.Starred != nil {
		f.Starred = *args.Starred
		f.ForceSendFields = append(f.ForceSendFields, "Starred")
	}
	call := svc.Files.Update(args.FileID, f).Fields(fileFields).SupportsAllDrives(true)
	if args.AddParent != "" {
		call = call.AddParents(args.AddParent)
	}
	if args.RemoveParent != "" {
		call = call.RemoveParents(args.RemoveParent)
	}
	resp, err := call.Do()
	if err != nil {
		return nil, fmt.Errorf("drive update_metadata: %w", err)
	}
	return resp, nil
}

type CopyArgs struct {
	config.DryRunArg
	FileID   string `json:"file_id" jsonschema:"the file to duplicate"`
	Name     string `json:"name,omitempty" jsonschema:"name for the copy; defaults to \"Copy of ...\""`
	ParentID string `json:"parent_id,omitempty" jsonschema:"folder id for the copy; defaults to the same folder as the original"`
}

// Copy duplicates a file.
func Copy(ctx context.Context, args CopyArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	f := &drive.File{}
	if args.Name != "" {
		f.Name = args.Name
	}
	if args.ParentID != "" {
		f.Parents = []string{args.ParentID}
	}
	resp, err := svc.Files.Copy(args.FileID, f).Fields(fileFields).SupportsAllDrives(true).Do()
	if err != nil {
		return nil, fmt.Errorf("drive copy: %w", err)
	}
	return resp, nil
}

// --- trash / delete ---

func setTrashed(ctx context.Context, fileID string, trashed bool) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	f := &drive.File{Trashed: trashed, ForceSendFields: []string{"Trashed"}}
	resp, err := svc.Files.Update(fileID, f).Fields("id,name,trashed").SupportsAllDrives(true).Do()
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// Trash moves a file to the trash (reversible with Untrash).
func Trash(ctx context.Context, args FileIDArgs) (any, error) {
	out, err := setTrashed(ctx, args.FileID, true)
	if err != nil {
		return nil, fmt.Errorf("drive trash: %w", err)
	}
	return out, nil
}

// Untrash restores a file from the trash.
func Untrash(ctx context.Context, args FileIDArgs) (any, error) {
	out, err := setTrashed(ctx, args.FileID, false)
	if err != nil {
		return nil, fmt.Errorf("drive untrash: %w", err)
	}
	return out, nil
}

type ConfirmFileArgs struct {
	config.DryRunArg
	FileID  string `json:"file_id" jsonschema:"the file to delete forever"`
	Confirm bool   `json:"confirm,omitempty" jsonschema:"must be true; the operation is irreversible"`
}

// DeletePermanently deletes a file forever (bypasses the trash).
func DeletePermanently(ctx context.Context, args ConfirmFileArgs) (any, error) {
	if err := config.Destructive(args.Confirm, "drive delete_permanently"); err != nil {
		return nil, err
	}
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	if err := svc.Files.Delete(args.FileID).SupportsAllDrives(true).Do(); err != nil {
		return nil, fmt.Errorf("drive delete_permanently: %w", err)
	}
	return map[string]any{"deleted": args.FileID}, nil
}

type ConfirmArgs struct {
	config.DryRunArg
	Confirm bool `json:"confirm" jsonschema:"must be true — this is irreversible"`
}

// EmptyTrash permanently deletes everything in the trash.
func EmptyTrash(ctx context.Context, args ConfirmArgs) (any, error) {
	if err := config.Destructive(args.Confirm, "drive empty_trash"); err != nil {
		return nil, err
	}
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	if err := svc.Files.EmptyTrash().Do(); err != nil {
		return nil, fmt.Errorf("drive empty_trash: %w", err)
	}
	return map[string]any{"emptied": true}, nil
}

// --- permissions / sharing ---

type ListPermissionsArgs struct {
	FileID string `json:"file_id" jsonschema:"the file whose sharing to list"`
}

// ListPermissions lists who a file is shared with.
func ListPermissions(ctx context.Context, args ListPermissionsArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Permissions.List(args.FileID).
		Fields("permissions(id,type,role,emailAddress,domain,displayName,deleted)").
		SupportsAllDrives(true).
		Do()
	if err != nil {
		return nil, fmt.Errorf("drive list_permissions: %w", err)
	}
	return map[string]any{"permissions": resp.Permissions}, nil
}

type ShareArgs struct {
	config.DryRunArg
	FileID       string `json:"file_id" jsonschema:"the file to share"`
	Type         string `json:"type" jsonschema:"user, group, domain or anyone"`
	Role         string `json:"role" jsonschema:"reader, commenter or writer"`
	EmailAddress string `json:"email_address,omitempty" jsonschema:"required for type user or group"`
	Domain       string `json:"domain,omitempty" jsonschema:"required for type domain"`
	Confirm      bool   `json:"confirm,omitempty" jsonschema:"required when type is \"anyone\" (public link)"`
}

// Share grants access to a file.
func Share(ctx context.Context, args ShareArgs) (any, error) {
	if args.Type == "anyone" {
		if err := config.Destructive(args.Confirm, "drive share (type anyone — public link)"); err != nil {
			return nil, err
		}
	}
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	p := &drive.Permission{Type: args.Type, Role: args.Role, EmailAddress: args.EmailAddress, Domain: args.Domain}
	resp, err := svc.Permissions.Create(args.FileID, p).
		SendNotificationEmail(args.Type == "user" || args.Type == "group").
		Fields("id,type,role,emailAddress,domain").
		SupportsAllDrives(true).
		Do()
	if err != nil {
		return nil, fmt.Errorf("drive share: %w", err)
	}
	return resp, nil
}

type UpdatePermissionArgs struct {
	config.DryRunArg
	FileID       string `json:"file_id" jsonschema:"the shared file"`
	PermissionID string `json:"permission_id" jsonschema:"the grant to change (from drive_list_permissions)"`
	Role         string `json:"role" jsonschema:"reader, commenter or writer"`
}

// UpdatePermission changes an existing grant's role.
func UpdatePermission(ctx context.Context, args UpdatePermissionArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Permissions.Update(args.FileID, args.PermissionID, &drive.Permission{Role: args.Role}).
		Fields("id,type,role,emailAddress,domain").
		SupportsAllDrives(true).
		Do()
	if err != nil {
		return nil, fmt.Errorf("drive update_permission: %w", err)
	}
	return resp, nil
}

type UnshareArgs struct {
	config.DryRunArg
	FileID       string `json:"file_id" jsonschema:"the shared file"`
	PermissionID string `json:"permission_id" jsonschema:"the grant to revoke (from drive_list_permissions)"`
	Confirm      bool   `json:"confirm" jsonschema:"must be true — revokes someone's access"`
}

// Unshare revokes a grant.
func Unshare(ctx context.Context, args UnshareArgs) (any, error) {
	if err := config.Destructive(args.Confirm, "drive unshare"); err != nil {
		return nil, err
	}
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	if err := svc.Permissions.Delete(args.FileID, args.PermissionID).SupportsAllDrives(true).Do(); err != nil {
		return nil, fmt.Errorf("drive unshare: %w", err)
	}
	return map[string]any{"revoked": args.PermissionID}, nil
}

// --- revisions ---

type ListRevisionsArgs struct {
	FileID string `json:"file_id" jsonschema:"the file whose revision history to list"`
}

// ListRevisions lists a file's stored revisions.
func ListRevisions(ctx context.Context, args ListRevisionsArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Revisions.List(args.FileID).
		Fields("revisions(id,modifiedTime,size,lastModifyingUser(displayName),keepForever)").
		Do()
	if err != nil {
		return nil, fmt.Errorf("drive list_revisions: %w", err)
	}
	return map[string]any{"revisions": resp.Revisions}, nil
}

type RevisionArgs struct {
	FileID     string `json:"file_id" jsonschema:"the file"`
	RevisionID string `json:"revision_id" jsonschema:"the revision (from drive_list_revisions)"`
}

// GetRevision fetches one revision's metadata.
func GetRevision(ctx context.Context, args RevisionArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Revisions.Get(args.FileID, args.RevisionID).
		Fields("id,modifiedTime,size,mimeType,lastModifyingUser(displayName),keepForever").
		Do()
	if err != nil {
		return nil, fmt.Errorf("drive get_revision: %w", err)
	}
	return resp, nil
}

type DeleteRevisionArgs struct {
	config.DryRunArg
	FileID     string `json:"file_id" jsonschema:"the file"`
	RevisionID string `json:"revision_id" jsonschema:"the stored revision to remove (from drive_list_revisions)"`
	Confirm    bool   `json:"confirm" jsonschema:"must be true — this is irreversible"`
}

// DeleteRevision permanently removes one stored revision.
func DeleteRevision(ctx context.Context, args DeleteRevisionArgs) (any, error) {
	if err := config.Destructive(args.Confirm, "drive delete_revision"); err != nil {
		return nil, err
	}
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	if err := svc.Revisions.Delete(args.FileID, args.RevisionID).Do(); err != nil {
		return nil, fmt.Errorf("drive delete_revision: %w", err)
	}
	return map[string]any{"deleted": args.RevisionID}, nil
}

// --- comments ---

const commentFields = "comments(id,content,author(displayName),createdTime,resolved," +
	"anchor,quotedFileContent(value),replies(id,content,author(displayName),createdTime,action))"

type ListCommentsArgs struct {
	FileID string `json:"file_id" jsonschema:"the file whose comment threads to list"`
}

// ListComments lists the comment threads on a file.
func ListComments(ctx context.Context, args ListCommentsArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Comments.List(args.FileID).Fields(commentFields).Do()
	if err != nil {
		return nil, fmt.Errorf("drive list_comments: %w", err)
	}
	return map[string]any{"comments": resp.Comments}, nil
}

type CreateCommentArgs struct {
	config.DryRunArg
	FileID  string `json:"file_id" jsonschema:"the file to comment on"`
	Content string `json:"content" jsonschema:"the comment text"`
}

// CreateComment adds a new comment thread to a file.
func CreateComment(ctx context.Context, args CreateCommentArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Comments.Create(args.FileID, &drive.Comment{Content: args.Content}).
		Fields("id,content,createdTime").Do()
	if err != nil {
		return nil, fmt.Errorf("drive create_comment: %w", err)
	}
	return resp, nil
}

type ReplyCommentArgs struct {
	config.DryRunArg
	FileID    string `json:"file_id" jsonschema:"the file"`
	CommentID string `json:"comment_id" jsonschema:"the thread to reply on (from drive_list_comments)"`
	Content   string `json:"content" jsonschema:"the reply text"`
}

// ReplyComment posts a reply on an existing comment thread.
func ReplyComment(ctx context.Context, args ReplyCommentArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Replies.Create(args.FileID, args.CommentID, &drive.Reply{Content: args.Content}).
		Fields("id,content,createdTime").Do()
	if err != nil {
		return nil, fmt.Errorf("drive reply_comment: %w", err)
	}
	return resp, nil
}

type ResolveCommentArgs struct {
	config.DryRunArg
	FileID    string `json:"file_id" jsonschema:"the file"`
	CommentID string `json:"comment_id" jsonschema:"the thread to mark resolved (from drive_list_comments)"`
}

// ResolveComment marks a comment thread resolved.
func ResolveComment(ctx context.Context, args ResolveCommentArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	// Resolving is a reply with action "resolve".
	resp, err := svc.Replies.Create(args.FileID, args.CommentID, &drive.Reply{Action: "resolve"}).
		Fields("id,action,createdTime").Do()
	if err != nil {
		return nil, fmt.Errorf("drive resolve_comment: %w", err)
	}
	return resp, nil
}

// --- context ---

// About returns the signed-in user and their storage quota.
func About(ctx context.Context, _ struct{}) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.About.Get().Fields("user,storageQuota").Do()
	if err != nil {
		return nil, fmt.Errorf("drive about: %w", err)
	}
	return resp, nil
}

// ListSharedDrives lists the shared drives the user can access.
func ListSharedDrives(ctx context.Context, _ struct{}) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Drives.List().Fields("drives(id,name,createdTime,capabilities(canManageMembers))").Do()
	if err != nil {
		return nil, fmt.Errorf("drive list_shared_drives: %w", err)
	}
	return map[string]any{"drives": resp.Drives}, nil
}

func nz(f []*drive.File) []*drive.File {
	if f == nil {
		return []*drive.File{}
	}
	return f
}
