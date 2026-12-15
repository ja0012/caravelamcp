// Package gmail provides Gmail tools: read, search, send, reply,
// forward, drafts, labels, filters, message modification and the
// vacation responder. Full access — the "https://mail.google.com/" and
// "gmail.settings.basic" scopes (see internal/config).
//
// NOTE: DeletePermanently (bypasses the trash) and DeleteLabel (removes
// the label from every message) route through config.Destructive; Trash,
// Untrash, Archive and DeleteDraft do not — a discarded draft was never
// sent. Outgoing messages are built by outgoing.build below; see its
// comment for the MIME shape.
package gmail

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"mime"
	"mime/multipart"
	"net/mail"
	"net/textproto"
	"strings"

	"google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"

	"caravelamcp/internal/auth"
	"caravelamcp/internal/config"
	"caravelamcp/internal/mcputil"
)

func service(ctx context.Context) (*gmail.Service, error) {
	ts, err := auth.TokenSource(ctx)
	if err != nil {
		return nil, err
	}
	return gmail.NewService(ctx, option.WithTokenSource(ts))
}

func b64url(b []byte) string { return base64.URLEncoding.EncodeToString(b) }

// --- MIME building ---

// Attachment is one file to attach to an outgoing message.
type Attachment struct {
	Filename      string `json:"filename" jsonschema:"the attachment's file name"`
	MimeType      string `json:"mime_type,omitempty" jsonschema:"defaults to application/octet-stream"`
	ContentBase64 string `json:"content_base64" jsonschema:"the file bytes, base64-encoded"`
}

type outgoing struct {
	To, Cc, Bcc string
	Subject     string
	Body        string // plain text
	HTML        string // optional html alternative
	Attachments []Attachment
	// threading (reply/forward)
	InReplyTo  string
	References string
}

// build renders an RFC 5322 message, base64url-encoded for the Gmail API.
// The body is text/plain unless html is set (then text/html). Attachments
// wrap the body in multipart/mixed.
func (o outgoing) build() (string, error) {
	if o.To == "" {
		return "", fmt.Errorf("a recipient (to) is required")
	}
	for _, addr := range strings.Split(o.To+","+o.Cc, ",") {
		if a := strings.TrimSpace(addr); a != "" {
			if _, err := mail.ParseAddress(a); err != nil {
				return "", fmt.Errorf("invalid address %q: %w", a, err)
			}
		}
	}

	var b bytes.Buffer
	h := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%s: %s\r\n", k, v)
		}
	}
	h("To", o.To)
	h("Cc", o.Cc)
	h("Bcc", o.Bcc)
	h("Subject", mime.QEncoding.Encode("utf-8", o.Subject))
	h("In-Reply-To", o.InReplyTo)
	h("References", o.References)
	b.WriteString("MIME-Version: 1.0\r\n")

	bodyCT := "text/plain; charset=\"UTF-8\""
	bodyText := o.Body
	if o.HTML != "" {
		bodyCT = "text/html; charset=\"UTF-8\""
		bodyText = o.HTML
	}

	if len(o.Attachments) == 0 {
		fmt.Fprintf(&b, "Content-Type: %s\r\n\r\n%s", bodyCT, bodyText)
		return b64url(b.Bytes()), nil
	}

	mw := multipart.NewWriter(&b)
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=%s\r\n\r\n", mw.Boundary())

	bp, _ := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {bodyCT}})
	bp.Write([]byte(bodyText))

	for _, at := range o.Attachments {
		raw, err := base64.StdEncoding.DecodeString(at.ContentBase64)
		if err != nil {
			return "", fmt.Errorf("attachment %q: bad base64: %w", at.Filename, err)
		}
		ct := at.MimeType
		if ct == "" {
			ct = "application/octet-stream"
		}
		pw, _ := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {fmt.Sprintf("%s; name=%q", ct, at.Filename)},
			"Content-Disposition":       {fmt.Sprintf("attachment; filename=%q", at.Filename)},
			"Content-Transfer-Encoding": {"base64"},
		})
		enc := base64.StdEncoding.EncodeToString(raw)
		for i := 0; i < len(enc); i += 76 {
			end := i + 76
			if end > len(enc) {
				end = len(enc)
			}
			pw.Write([]byte(enc[i:end] + "\r\n"))
		}
	}
	mw.Close()
	return b64url(b.Bytes()), nil
}

// header pulls one header value from a fetched message.
func header(m *gmail.Message, name string) string {
	if m.Payload == nil {
		return ""
	}
	for _, h := range m.Payload.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

// decodeBody walks a message payload and returns the text/plain body
// (falling back to text/html).
func decodeBody(p *gmail.MessagePart) string {
	if p == nil {
		return ""
	}
	if p.Body != nil && p.Body.Data != "" && strings.HasPrefix(p.MimeType, "text/") {
		if raw, err := base64.URLEncoding.DecodeString(p.Body.Data); err == nil {
			return string(raw)
		}
	}
	var html string
	for _, part := range p.Parts {
		if part.MimeType == "text/plain" {
			if s := decodeBody(part); s != "" {
				return s
			}
		}
		if part.MimeType == "text/html" && html == "" {
			html = decodeBody(part)
		}
		if strings.HasPrefix(part.MimeType, "multipart/") {
			if s := decodeBody(part); s != "" {
				return s
			}
		}
	}
	return html
}

// --- read ---

type SearchMessagesArgs struct {
	config.ViewArg
	Query      string `json:"query" cli:"positional" jsonschema:"Gmail search syntax, e.g. 'from:x@y.com is:unread newer_than:7d'"`
	MaxResults int64  `json:"max_results,omitempty" jsonschema:"defaults to 20, max 100"`
	PageToken  string `json:"page_token,omitempty" jsonschema:"next_page_token from a previous call, to fetch the following page"`
}

// SearchMessages searches messages with Gmail search syntax.
func SearchMessages(ctx context.Context, args SearchMessagesArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	n := args.MaxResults
	if n <= 0 || n > 100 {
		n = 20
	}
	call := svc.Users.Messages.List("me").Q(args.Query).MaxResults(n)
	if args.PageToken != "" {
		call = call.PageToken(args.PageToken)
	}
	resp, err := call.Do()
	if err != nil {
		return nil, fmt.Errorf("gmail search_messages: %w", err)
	}
	msgs := resp.Messages
	if msgs == nil {
		msgs = []*gmail.Message{}
	}
	out := mcputil.Page("messages", msgs, resp.NextPageToken)
	out["result_size_estimate"] = resp.ResultSizeEstimate
	return out, nil
}

type MessageIDArgs struct {
	MessageID string `json:"message_id" jsonschema:"the message id (from gmail_search)"`
}

// GetMessage fetches one message: headers, snippet and decoded body.
func GetMessage(ctx context.Context, args MessageIDArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := svc.Users.Messages.Get("me", args.MessageID).Format("full").Do()
	if err != nil {
		return nil, fmt.Errorf("gmail get_message: %w", err)
	}
	headers := map[string]string{}
	if msg.Payload != nil {
		for _, h := range msg.Payload.Headers {
			switch strings.ToLower(h.Name) {
			case "from", "to", "cc", "subject", "date", "message-id", "reply-to":
				headers[h.Name] = h.Value
			}
		}
	}
	return map[string]any{
		"id": msg.Id, "thread_id": msg.ThreadId, "label_ids": msg.LabelIds,
		"snippet": msg.Snippet, "headers": headers, "body": decodeBody(msg.Payload),
	}, nil
}

type ThreadIDArgs struct {
	ThreadID string `json:"thread_id" jsonschema:"the thread id (the thread_id field of a gmail_search result)"`
}

// GetThread fetches every message in a thread.
func GetThread(ctx context.Context, args ThreadIDArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	th, err := svc.Users.Threads.Get("me", args.ThreadID).Format("full").Do()
	if err != nil {
		return nil, fmt.Errorf("gmail get_thread: %w", err)
	}
	var out []map[string]any
	for _, m := range th.Messages {
		out = append(out, map[string]any{
			"id": m.Id, "from": header(m, "From"), "date": header(m, "Date"),
			"subject": header(m, "Subject"), "snippet": m.Snippet,
			"label_ids": m.LabelIds, "body": decodeBody(m.Payload),
		})
	}
	return map[string]any{"thread_id": th.Id, "messages": out}, nil
}

// ListAttachments lists the attachment parts of a message.
func ListAttachments(ctx context.Context, args MessageIDArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	msg, err := svc.Users.Messages.Get("me", args.MessageID).Format("full").Do()
	if err != nil {
		return nil, fmt.Errorf("gmail list_attachments: %w", err)
	}
	var atts []map[string]any
	var walk func(*gmail.MessagePart)
	walk = func(p *gmail.MessagePart) {
		if p == nil {
			return
		}
		if p.Filename != "" && p.Body != nil && p.Body.AttachmentId != "" {
			atts = append(atts, map[string]any{
				"attachment_id": p.Body.AttachmentId, "filename": p.Filename,
				"mime_type": p.MimeType, "size": p.Body.Size,
			})
		}
		for _, c := range p.Parts {
			walk(c)
		}
	}
	walk(msg.Payload)
	return map[string]any{"attachments": atts}, nil
}

type DownloadAttachmentArgs struct {
	MessageID    string `json:"message_id" jsonschema:"the message the attachment is on"`
	AttachmentID string `json:"attachment_id" jsonschema:"from gmail_list_attachments"`
}

// DownloadAttachment returns one attachment's bytes, base64-encoded.
func DownloadAttachment(ctx context.Context, args DownloadAttachmentArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	att, err := svc.Users.Messages.Attachments.Get("me", args.MessageID, args.AttachmentID).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail download_attachment: %w", err)
	}
	// Gmail returns base64url; re-encode as standard base64 for the caller.
	raw, err := base64.URLEncoding.DecodeString(att.Data)
	if err != nil {
		return nil, fmt.Errorf("gmail download_attachment: decoding: %w", err)
	}
	return map[string]any{"size": att.Size, "content_base64": base64.StdEncoding.EncodeToString(raw)}, nil
}

type ListHistoryArgs struct {
	StartHistoryID uint64 `json:"start_history_id" jsonschema:"a historyId from a previous message or profile"`
}

// ListHistory returns mailbox changes since a historyId (incremental sync).
func ListHistory(ctx context.Context, args ListHistoryArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Users.History.List("me").StartHistoryId(args.StartHistoryID).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail list_history: %w", err)
	}
	return map[string]any{"history": resp.History, "history_id": resp.HistoryId}, nil
}

// --- send ---

type SendMessageArgs struct {
	config.DryRunArg
	To          string       `json:"to" jsonschema:"recipient address; comma-separate several"`
	Cc          string       `json:"cc,omitempty" jsonschema:"CC address(es), comma-separated"`
	Bcc         string       `json:"bcc,omitempty" jsonschema:"BCC address(es), comma-separated"`
	Subject     string       `json:"subject" jsonschema:"the subject line"`
	Body        string       `json:"body" jsonschema:"plain-text body"`
	HTML        string       `json:"html,omitempty" jsonschema:"optional HTML alternative to body"`
	Attachments []Attachment `json:"attachments,omitempty" jsonschema:"files to attach: [{filename, mime_type, content_base64}]"`
}

// SendMessage sends a message.
func SendMessage(ctx context.Context, args SendMessageArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := outgoing{
		To: args.To, Cc: args.Cc, Bcc: args.Bcc, Subject: args.Subject,
		Body: args.Body, HTML: args.HTML, Attachments: args.Attachments,
	}.build()
	if err != nil {
		return nil, fmt.Errorf("gmail send_message: %w", err)
	}
	resp, err := svc.Users.Messages.Send("me", &gmail.Message{Raw: raw}).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail send_message: %w", err)
	}
	return resp, nil
}

type ReplyArgs struct {
	config.DryRunArg
	MessageID   string       `json:"message_id" jsonschema:"the message to reply to"`
	Body        string       `json:"body" jsonschema:"plain-text reply body"`
	HTML        string       `json:"html,omitempty" jsonschema:"optional HTML alternative to body"`
	ReplyAll    bool         `json:"reply_all,omitempty" jsonschema:"also reply to everyone on the original Cc line"`
	Attachments []Attachment `json:"attachments,omitempty" jsonschema:"files to attach: [{filename, mime_type, content_base64}]"`
}

// Reply replies in the same thread as message_id.
func Reply(ctx context.Context, args ReplyArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	orig, err := svc.Users.Messages.Get("me", args.MessageID).Format("metadata").Do()
	if err != nil {
		return nil, fmt.Errorf("gmail reply: fetching original: %w", err)
	}
	to := header(orig, "Reply-To")
	if to == "" {
		to = header(orig, "From")
	}
	cc := ""
	if args.ReplyAll {
		cc = header(orig, "Cc")
	}
	subj := header(orig, "Subject")
	if !strings.HasPrefix(strings.ToLower(subj), "re:") {
		subj = "Re: " + subj
	}
	msgID := header(orig, "Message-ID")
	refs := strings.TrimSpace(header(orig, "References") + " " + msgID)

	raw, err := outgoing{
		To: to, Cc: cc, Subject: subj, Body: args.Body, HTML: args.HTML,
		Attachments: args.Attachments, InReplyTo: msgID, References: refs,
	}.build()
	if err != nil {
		return nil, fmt.Errorf("gmail reply: %w", err)
	}
	resp, err := svc.Users.Messages.Send("me", &gmail.Message{Raw: raw, ThreadId: orig.ThreadId}).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail reply: %w", err)
	}
	return resp, nil
}

type ForwardArgs struct {
	config.DryRunArg
	MessageID string `json:"message_id" jsonschema:"the message to forward"`
	To        string `json:"to" jsonschema:"recipient address; comma-separate several"`
	Note      string `json:"note,omitempty" jsonschema:"optional text prepended above the forwarded message"`
}

// Forward forwards a message, quoting the original body.
func Forward(ctx context.Context, args ForwardArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	orig, err := svc.Users.Messages.Get("me", args.MessageID).Format("full").Do()
	if err != nil {
		return nil, fmt.Errorf("gmail forward: fetching original: %w", err)
	}
	subj := header(orig, "Subject")
	if !strings.HasPrefix(strings.ToLower(subj), "fwd:") {
		subj = "Fwd: " + subj
	}
	quoted := fmt.Sprintf("%s\n\n---------- Forwarded message ----------\nFrom: %s\nDate: %s\nSubject: %s\nTo: %s\n\n%s",
		args.Note, header(orig, "From"), header(orig, "Date"), header(orig, "Subject"),
		header(orig, "To"), decodeBody(orig.Payload))

	raw, err := outgoing{To: args.To, Subject: subj, Body: quoted}.build()
	if err != nil {
		return nil, fmt.Errorf("gmail forward: %w", err)
	}
	resp, err := svc.Users.Messages.Send("me", &gmail.Message{Raw: raw}).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail forward: %w", err)
	}
	return resp, nil
}

// --- drafts ---

type CreateDraftArgs struct {
	config.DryRunArg
	To          string       `json:"to" jsonschema:"recipient address; comma-separate several"`
	Cc          string       `json:"cc,omitempty" jsonschema:"CC address(es), comma-separated"`
	Bcc         string       `json:"bcc,omitempty" jsonschema:"BCC address(es), comma-separated"`
	Subject     string       `json:"subject" jsonschema:"the subject line"`
	Body        string       `json:"body" jsonschema:"plain-text body"`
	HTML        string       `json:"html,omitempty" jsonschema:"optional HTML alternative to body"`
	Attachments []Attachment `json:"attachments,omitempty" jsonschema:"files to attach: [{filename, mime_type, content_base64}]"`
}

func (a CreateDraftArgs) outgoing() outgoing {
	return outgoing{To: a.To, Cc: a.Cc, Bcc: a.Bcc, Subject: a.Subject, Body: a.Body, HTML: a.HTML, Attachments: a.Attachments}
}

// CreateDraft saves a new draft.
func CreateDraft(ctx context.Context, args CreateDraftArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := args.outgoing().build()
	if err != nil {
		return nil, fmt.Errorf("gmail create_draft: %w", err)
	}
	resp, err := svc.Users.Drafts.Create("me", &gmail.Draft{Message: &gmail.Message{Raw: raw}}).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail create_draft: %w", err)
	}
	return resp, nil
}

type UpdateDraftArgs struct {
	DraftID string `json:"draft_id" jsonschema:"the draft to replace (from gmail_list_drafts)"`
	CreateDraftArgs
}

// UpdateDraft replaces a draft's content.
func UpdateDraft(ctx context.Context, args UpdateDraftArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := args.CreateDraftArgs.outgoing().build()
	if err != nil {
		return nil, fmt.Errorf("gmail update_draft: %w", err)
	}
	resp, err := svc.Users.Drafts.Update("me", args.DraftID, &gmail.Draft{Message: &gmail.Message{Raw: raw}}).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail update_draft: %w", err)
	}
	return resp, nil
}

// ListDrafts lists saved drafts.
func ListDrafts(ctx context.Context, _ struct{}) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Users.Drafts.List("me").Do()
	if err != nil {
		return nil, fmt.Errorf("gmail list_drafts: %w", err)
	}
	return map[string]any{"drafts": resp.Drafts}, nil
}

type DraftIDArgs struct {
	config.DryRunArg
	DraftID string `json:"draft_id" jsonschema:"the draft id (from gmail_list_drafts)"`
}

// SendDraft sends an existing draft.
func SendDraft(ctx context.Context, args DraftIDArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Users.Drafts.Send("me", &gmail.Draft{Id: args.DraftID}).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail send_draft: %w", err)
	}
	return resp, nil
}

// DeleteDraft discards a draft (not a destructive-gate operation — a
// draft was never sent).
func DeleteDraft(ctx context.Context, args DraftIDArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	if err := svc.Users.Drafts.Delete("me", args.DraftID).Do(); err != nil {
		return nil, fmt.Errorf("gmail delete_draft: %w", err)
	}
	return map[string]any{"deleted": args.DraftID}, nil
}

// --- modify ---

type ModifyLabelsArgs struct {
	config.DryRunArg
	MessageIDs []string `json:"message_ids" jsonschema:"one or more message ids (from gmail_search); batched if more than one"`
	Add        []string `json:"add,omitempty" jsonschema:"label IDs to add"`
	Remove     []string `json:"remove,omitempty" jsonschema:"label IDs to remove"`
}

// ModifyLabels adds and/or removes labels on one or more messages.
func ModifyLabels(ctx context.Context, args ModifyLabelsArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	if len(args.MessageIDs) == 0 {
		return nil, fmt.Errorf("gmail modify_labels: message_ids is required")
	}
	if len(args.MessageIDs) == 1 {
		resp, err := svc.Users.Messages.Modify("me", args.MessageIDs[0], &gmail.ModifyMessageRequest{
			AddLabelIds: args.Add, RemoveLabelIds: args.Remove,
		}).Do()
		if err != nil {
			return nil, fmt.Errorf("gmail modify_labels: %w", err)
		}
		return map[string]any{"id": resp.Id, "label_ids": resp.LabelIds}, nil
	}
	err = svc.Users.Messages.BatchModify("me", &gmail.BatchModifyMessagesRequest{
		Ids: args.MessageIDs, AddLabelIds: args.Add, RemoveLabelIds: args.Remove,
	}).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail modify_labels: %w", err)
	}
	return map[string]any{"modified": len(args.MessageIDs)}, nil
}

func modOne(ctx context.Context, id string, add, remove []string, op string) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Users.Messages.Modify("me", id, &gmail.ModifyMessageRequest{
		AddLabelIds: add, RemoveLabelIds: remove,
	}).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail %s: %w", op, err)
	}
	return map[string]any{"id": resp.Id, "label_ids": resp.LabelIds}, nil
}

// MarkRead removes the UNREAD label.
func MarkRead(ctx context.Context, args MessageIDArgs) (any, error) {
	return modOne(ctx, args.MessageID, nil, []string{"UNREAD"}, "mark_read")
}

// MarkUnread adds the UNREAD label.
func MarkUnread(ctx context.Context, args MessageIDArgs) (any, error) {
	return modOne(ctx, args.MessageID, []string{"UNREAD"}, nil, "mark_unread")
}

// Star adds the STARRED label.
func Star(ctx context.Context, args MessageIDArgs) (any, error) {
	return modOne(ctx, args.MessageID, []string{"STARRED"}, nil, "star")
}

// Unstar removes the STARRED label.
func Unstar(ctx context.Context, args MessageIDArgs) (any, error) {
	return modOne(ctx, args.MessageID, nil, []string{"STARRED"}, "unstar")
}

// Archive removes the INBOX label.
func Archive(ctx context.Context, args MessageIDArgs) (any, error) {
	return modOne(ctx, args.MessageID, nil, []string{"INBOX"}, "archive")
}

// Trash moves a message to the trash (reversible).
func Trash(ctx context.Context, args MessageIDArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Users.Messages.Trash("me", args.MessageID).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail trash: %w", err)
	}
	return map[string]any{"id": resp.Id, "label_ids": resp.LabelIds}, nil
}

// Untrash restores a message from the trash.
func Untrash(ctx context.Context, args MessageIDArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Users.Messages.Untrash("me", args.MessageID).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail untrash: %w", err)
	}
	return map[string]any{"id": resp.Id, "label_ids": resp.LabelIds}, nil
}

type ConfirmMessageArgs struct {
	config.DryRunArg
	MessageID string `json:"message_id" jsonschema:"the message to delete forever"`
	Confirm   bool   `json:"confirm,omitempty" jsonschema:"must be true; the message is deleted forever"`
}

// DeletePermanently deletes a message forever, bypassing the trash.
func DeletePermanently(ctx context.Context, args ConfirmMessageArgs) (any, error) {
	if err := config.Destructive(args.Confirm, "gmail delete_permanently"); err != nil {
		return nil, err
	}
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	if err := svc.Users.Messages.Delete("me", args.MessageID).Do(); err != nil {
		return nil, fmt.Errorf("gmail delete_permanently: %w", err)
	}
	return map[string]any{"deleted": args.MessageID}, nil
}

// --- labels ---

// ListLabels lists all labels.
func ListLabels(ctx context.Context, _ struct{}) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Users.Labels.List("me").Do()
	if err != nil {
		return nil, fmt.Errorf("gmail list_labels: %w", err)
	}
	return map[string]any{"labels": resp.Labels}, nil
}

type CreateLabelArgs struct {
	config.DryRunArg
	Name string `json:"name" jsonschema:"e.g. \"Clients/Acme\""`
}

// CreateLabel creates a user label.
func CreateLabel(ctx context.Context, args CreateLabelArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Users.Labels.Create("me", &gmail.Label{
		Name: args.Name, LabelListVisibility: "labelShow", MessageListVisibility: "show",
	}).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail create_label: %w", err)
	}
	return resp, nil
}

type DeleteLabelArgs struct {
	config.DryRunArg
	LabelID string `json:"label_id" jsonschema:"the user label to delete (from gmail_list_labels)"`
	Confirm bool   `json:"confirm,omitempty" jsonschema:"must be true; removes the label from every message"`
}

// DeleteLabel deletes a user label (and removes it from all messages).
func DeleteLabel(ctx context.Context, args DeleteLabelArgs) (any, error) {
	if err := config.Destructive(args.Confirm, "gmail delete_label"); err != nil {
		return nil, err
	}
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	if err := svc.Users.Labels.Delete("me", args.LabelID).Do(); err != nil {
		return nil, fmt.Errorf("gmail delete_label: %w", err)
	}
	return map[string]any{"deleted": args.LabelID}, nil
}

// --- filters (gmail.settings.basic) ---

// ListFilters lists mail filters.
func ListFilters(ctx context.Context, _ struct{}) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Users.Settings.Filters.List("me").Do()
	if err != nil {
		return nil, fmt.Errorf("gmail list_filters: %w", err)
	}
	return map[string]any{"filters": resp.Filter}, nil
}

type CreateFilterArgs struct {
	config.DryRunArg
	From           string   `json:"from,omitempty" jsonschema:"match messages from this sender"`
	To             string   `json:"to,omitempty" jsonschema:"match messages to this recipient"`
	Subject        string   `json:"subject,omitempty" jsonschema:"match this subject substring"`
	Query          string   `json:"query,omitempty" jsonschema:"raw Gmail search, alternative to the fields above"`
	AddLabelIDs    []string `json:"add_label_ids,omitempty" jsonschema:"label IDs to apply to matching mail"`
	RemoveLabelIDs []string `json:"remove_label_ids,omitempty" jsonschema:"e.g. [\"INBOX\"] to skip the inbox"`
}

// CreateFilter creates a mail filter.
func CreateFilter(ctx context.Context, args CreateFilterArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	f := &gmail.Filter{
		Criteria: &gmail.FilterCriteria{
			From: args.From, To: args.To, Subject: args.Subject, Query: args.Query,
		},
		Action: &gmail.FilterAction{
			AddLabelIds: args.AddLabelIDs, RemoveLabelIds: args.RemoveLabelIDs,
		},
	}
	resp, err := svc.Users.Settings.Filters.Create("me", f).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail create_filter: %w", err)
	}
	return resp, nil
}

type FilterIDArgs struct {
	config.DryRunArg
	FilterID string `json:"filter_id" jsonschema:"the filter id (from gmail_list_filters)"`
}

// DeleteFilter removes a mail filter.
func DeleteFilter(ctx context.Context, args FilterIDArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	if err := svc.Users.Settings.Filters.Delete("me", args.FilterID).Do(); err != nil {
		return nil, fmt.Errorf("gmail delete_filter: %w", err)
	}
	return map[string]any{"deleted": args.FilterID}, nil
}

// --- settings (gmail.settings.basic) ---

// GetVacation returns the vacation responder settings.
func GetVacation(ctx context.Context, _ struct{}) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Users.Settings.GetVacation("me").Do()
	if err != nil {
		return nil, fmt.Errorf("gmail get_vacation: %w", err)
	}
	return resp, nil
}

type SetVacationArgs struct {
	config.DryRunArg
	Enabled            bool   `json:"enabled" jsonschema:"true turns the responder on, false turns it off"`
	Subject            string `json:"subject,omitempty" jsonschema:"the auto-reply subject"`
	Body               string `json:"body,omitempty" jsonschema:"plain-text auto-reply"`
	RestrictToContacts bool   `json:"restrict_to_contacts,omitempty" jsonschema:"only auto-reply to people in Contacts"`
}

// SetVacation turns the vacation responder on or off.
func SetVacation(ctx context.Context, args SetVacationArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Users.Settings.UpdateVacation("me", &gmail.VacationSettings{
		EnableAutoReply:       args.Enabled,
		ResponseSubject:       args.Subject,
		ResponseBodyPlainText: args.Body,
		RestrictToContacts:    args.RestrictToContacts,
		ForceSendFields:       []string{"EnableAutoReply", "RestrictToContacts"},
	}).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail set_vacation: %w", err)
	}
	return resp, nil
}
