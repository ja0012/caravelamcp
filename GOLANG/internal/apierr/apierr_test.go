package apierr

import (
	"errors"
	"fmt"
	"testing"

	"google.golang.org/api/googleapi"
)

func TestClassifyString(t *testing.T) {
	cases := []struct {
		in        string
		wantCode  Code
		retryable bool
	}{
		{"GA4 API error 429 Too Many Requests: RESOURCE_EXHAUSTED", CodeRateLimit, true},
		{"HTTP 403 Forbidden from the Places API: REQUEST_DENIED billing not enabled", CodeAPINotEnabled, false},
		{`gemini generate_content: API error 400 Bad Request: {"error":{"message":"API key not valid"}}`, CodeAuth, false},
		{"psi core_web_vitals: HTTP 500 Internal Server Error", CodeUpstream, true},
		{"support get_case: HTTP 404 Not Found", CodeNotFound, false},
		{"ads run_gaql: HTTP 400 Bad Request: invalid GAQL", CodeBadRequest, false},
		{"ads list_accessible_customers: GOOGLE_ADS_DEVELOPER_TOKEN not set. Get one at ...", CodeAuth, false},
		{"GEMINI_API_KEY (or GOOGLE_API_KEY) not set. Create one at ...", CodeAuth, false},
		{"trends: the protocol changed", CodeUpstream, false},
	}
	for _, c := range cases {
		got := Classify(errors.New(c.in))
		if got.Code != c.wantCode || got.Retryable != c.retryable {
			t.Errorf("Classify(%q) = {%s, retryable=%v}, want {%s, %v}",
				c.in, got.Code, got.Retryable, c.wantCode, c.retryable)
		}
	}
}

func TestClassifyGoogleAPI(t *testing.T) {
	cases := []struct {
		err      *googleapi.Error
		wantCode Code
	}{
		{&googleapi.Error{Code: 429, Errors: []googleapi.ErrorItem{{Reason: "rateLimitExceeded"}}}, CodeRateLimit},
		{&googleapi.Error{Code: 403, Message: "Search Console API has not been used in project 123"}, CodeAPINotEnabled},
		{&googleapi.Error{Code: 401, Errors: []googleapi.ErrorItem{{Reason: "authError"}}}, CodeAuth},
		{&googleapi.Error{Code: 404, Errors: []googleapi.ErrorItem{{Reason: "notFound"}}}, CodeNotFound},
		{&googleapi.Error{Code: 503}, CodeUpstream},
	}
	for _, c := range cases {
		got := Classify(c.err)
		if got.Code != c.wantCode {
			t.Errorf("Classify(%v) = %s, want %s", c.err, got.Code, c.wantCode)
		}
	}
}

func TestClassifyPassthroughAndWrap(t *testing.T) {
	orig := &Error{Code: CodeQuota, Message: "x"}
	if Classify(orig) != orig {
		t.Error("an *Error should pass through unchanged")
	}
	if Classify(fmt.Errorf("wrapped: %w", orig)).Code != CodeQuota {
		t.Error("a wrapped *Error should be unwrapped")
	}
	if Classify(nil) != nil {
		t.Error("Classify(nil) must be nil")
	}
}

func TestExitCode(t *testing.T) {
	for code, want := range map[Code]int{
		CodeAuth: 2, CodeQuota: 3, CodeRateLimit: 3, CodeAPINotEnabled: 4,
		CodeNotFound: 5, CodeBadRequest: 6, CodeUpstream: 1,
	} {
		if got := ExitCode(code); got != want {
			t.Errorf("ExitCode(%s) = %d, want %d", code, got, want)
		}
	}
}
