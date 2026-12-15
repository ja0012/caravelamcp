// Package apierr turns the assorted errors the service packages return —
// *googleapi.Error from the generated clients, "HTTP <status>: <body>"
// strings from the hand-rolled REST callers, oauth2 failures — into one
// small typed shape a consumer can branch on:
//
//	{"code": "API_NOT_ENABLED", "message": "...", "retryable": false, "hint": "..."}
//
// mcputil wraps every tool with it, so an MCP client gets the classified
// error in CallToolResult.structuredContent (under "error", with IsError
// set) and the CLI maps Code to an exit status. The service packages
// themselves are unchanged — Classify digests whatever they already
// return.
package apierr

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/oauth2"
	"google.golang.org/api/googleapi"
)

// Code is the coarse error class. It is deliberately short: a consumer
// deciding whether to retry, re-authenticate, or give up does not need
// the provider's full taxonomy.
type Code string

const (
	CodeAuth          Code = "AUTH"            // bad/expired/insufficient credentials — re-authenticate
	CodeQuota         Code = "QUOTA"           // daily/project quota exhausted — not retryable soon
	CodeRateLimit     Code = "RATE_LIMIT"      // per-minute throttle — retry after a short backoff
	CodeAPINotEnabled Code = "API_NOT_ENABLED" // the API/billing is off for the project — operator action
	CodeNotFound      Code = "NOT_FOUND"       // the named resource does not exist
	CodeBadRequest    Code = "BAD_REQUEST"     // the arguments were rejected — do not retry unchanged
	CodeUpstream      Code = "UPSTREAM"        // provider 5xx / transport / anything unclassified
)

// Error is the classified error. It implements error, so it can flow
// through the normal (any, error) return without special handling.
type Error struct {
	Code      Code   `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
	Hint      string `json:"hint,omitempty"`
}

func (e *Error) Error() string {
	if e.Hint != "" {
		return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, e.Hint)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Classify maps any error to an *Error. It never returns nil for a
// non-nil input. An error that is already an *Error passes through.
func Classify(err error) *Error {
	if err == nil {
		return nil
	}
	var already *Error
	if errors.As(err, &already) {
		return already
	}

	var gerr *googleapi.Error
	if errors.As(err, &gerr) {
		return fromGoogleAPI(gerr)
	}

	var rerr *oauth2.RetrieveError
	if errors.As(err, &rerr) {
		msg := rerr.ErrorCode
		if rerr.ErrorDescription != "" {
			msg = rerr.ErrorCode + ": " + rerr.ErrorDescription
		}
		if msg == "" {
			msg = strings.TrimSpace(string(rerr.Body))
		}
		return &Error{Code: CodeAuth, Retryable: false, Message: msg,
			Hint: "run caravelamcp-authenticate for this account"}
	}

	return fromString(err.Error())
}

// jsonMsgRe finds the first `"message": "..."` in an error string — the
// hand-rolled REST callers embed the whole provider JSON body, and only
// that field is worth showing.
var jsonMsgRe = regexp.MustCompile(`"message"\s*:\s*"((?:[^"\\]|\\.)*)"`)

// cleanMessage reduces a noisy error string to something a consumer can
// read: the provider's own "message" field if the string carries a JSON
// body, otherwise the string trimmed to a sane length.
func cleanMessage(s string) string {
	if m := jsonMsgRe.FindStringSubmatch(s); m != nil {
		prefix := strings.TrimSpace(strings.SplitN(s, ":", 2)[0])
		msg := strings.ReplaceAll(m[1], `\"`, `"`)
		if prefix != "" && !strings.Contains(prefix, "{") && len(prefix) < 60 {
			return prefix + ": " + msg
		}
		return msg
	}
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 300 {
		return s[:300] + "…"
	}
	return s
}

func fromGoogleAPI(e *googleapi.Error) *Error {
	reason := ""
	if len(e.Errors) > 0 {
		reason = e.Errors[0].Reason
	}
	msg := e.Message
	if msg == "" && len(e.Errors) > 0 {
		msg = e.Errors[0].Message
	}
	if msg == "" {
		msg = e.Error()
	}
	msg = cleanMessage(msg)

	switch {
	case reason == "rateLimitExceeded" || reason == "userRateLimitExceeded" || e.Code == 429:
		return &Error{Code: CodeRateLimit, Message: msg, Retryable: true,
			Hint: "back off a few seconds and retry"}
	case reason == "dailyLimitExceeded" || reason == "quotaExceeded":
		return &Error{Code: CodeQuota, Message: msg, Retryable: false,
			Hint: "the project's quota for this API is exhausted for the day"}
	case reason == "accessNotConfigured" || strings.Contains(msg, "has not been used") || strings.Contains(msg, "is disabled"):
		return &Error{Code: CodeAPINotEnabled, Message: msg, Retryable: false,
			Hint: "enable the API (and billing, if it needs it) for the Cloud project"}
	case reason == "authError" || reason == "unauthorized" || e.Code == 401:
		return &Error{Code: CodeAuth, Message: msg, Retryable: false,
			Hint: "run caravelamcp-authenticate"}
	case reason == "insufficientPermissions" || reason == "forbidden" || reason == "PERMISSION_DENIED" || e.Code == 403:
		// 403 without a billing/enablement hint is usually a scope or ACL problem.
		return &Error{Code: CodeAuth, Message: msg, Retryable: false,
			Hint: "the credential lacks the scope or the account lacks access to this resource"}
	case reason == "notFound" || e.Code == 404:
		return &Error{Code: CodeNotFound, Message: msg, Retryable: false}
	case e.Code >= 500:
		return &Error{Code: CodeUpstream, Message: msg, Retryable: true}
	case e.Code >= 400:
		return &Error{Code: CodeBadRequest, Message: msg, Retryable: false}
	default:
		return &Error{Code: CodeUpstream, Message: msg, Retryable: false}
	}
}

// statusRe pulls an HTTP status out of the hand-rolled callers' error
// text, e.g. `HTTP 403 Forbidden from the PageSpeed Insights API: ...`
// or `GA4 API error 429 Too Many Requests: ...`.
var statusRe = regexp.MustCompile(`\b(4\d\d|5\d\d)\b`)

func fromString(s string) *Error {
	low := strings.ToLower(s)
	status := 0
	if m := statusRe.FindString(s); m != "" {
		status = int(m[0]-'0')*100 + int(m[1]-'0')*10 + int(m[2]-'0')
	}
	msg := cleanMessage(s)

	switch {
	case status == 429 || strings.Contains(low, "resource_exhausted") || strings.Contains(low, "rate limit") || strings.Contains(low, "rate-limited"):
		return &Error{Code: CodeRateLimit, Message: msg, Retryable: true,
			Hint: "back off a few seconds and retry"}
	case strings.Contains(low, "quota") && !strings.Contains(low, "quota project"):
		return &Error{Code: CodeQuota, Message: msg, Retryable: false}
	case strings.Contains(low, "has not been used") || strings.Contains(low, "api_not_enabled") ||
		strings.Contains(low, "is not enabled") || strings.Contains(low, "billing") ||
		strings.Contains(low, "request_denied") || strings.Contains(low, "billingnotenabled"):
		return &Error{Code: CodeAPINotEnabled, Message: msg, Retryable: false,
			Hint: "enable the API and its billing for the Cloud project"}
	case strings.Contains(low, "invalid_grant") || strings.Contains(low, "invalid authentication") ||
		strings.Contains(low, "insufficient authentication scopes") || strings.Contains(low, "unauthenticated") ||
		strings.Contains(low, "api key not valid") || strings.Contains(low, "api_key_invalid"):
		return &Error{Code: CodeAuth, Message: msg, Retryable: false,
			Hint: "the credential is missing, invalid, or lacks the required scope"}
	case (strings.Contains(low, "not set") || strings.Contains(low, "not configured")) &&
		(strings.Contains(low, "key") || strings.Contains(low, "token") || strings.Contains(low, "credential")):
		// A hand-rolled precondition check in a service package: the API
		// key or developer token this tool needs is not configured.
		return &Error{Code: CodeAuth, Message: msg, Retryable: false,
			Hint: "set the required API key or token — see caravelamcp.conf(5)"}
	case strings.Contains(low, "permission_denied") || status == 403:
		return &Error{Code: CodeAuth, Message: msg, Retryable: false,
			Hint: "the credential lacks the scope or access for this resource"}
	case status == 404 || strings.Contains(low, "not found") || strings.Contains(low, "notfound"):
		return &Error{Code: CodeNotFound, Message: msg, Retryable: false}
	case status >= 500:
		return &Error{Code: CodeUpstream, Message: msg, Retryable: true}
	case status >= 400 || strings.Contains(low, "invalid_argument") || strings.Contains(low, "bad request"):
		return &Error{Code: CodeBadRequest, Message: msg, Retryable: false}
	default:
		return &Error{Code: CodeUpstream, Message: msg, Retryable: false}
	}
}

// ExitCode maps a Code to the CLI's process exit status. 0 is success
// (never produced here); 1 is the catch-all.
func ExitCode(c Code) int {
	switch c {
	case CodeAuth:
		return 2
	case CodeQuota, CodeRateLimit:
		return 3
	case CodeAPINotEnabled:
		return 4
	case CodeNotFound:
		return 5
	case CodeBadRequest:
		return 6
	default:
		return 1
	}
}
