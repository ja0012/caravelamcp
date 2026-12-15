// Package support provides Google Cloud Support (Customer Care) tools:
// list and read support cases, search case classifications, and create
// or comment on a case.
//
// It needs the "Cloud Support API" enabled on the project and, beyond
// read access (cloudsupport.techSupportViewer), the
// cloudsupport.techSupportEditor IAM role. Opening or escalating a case
// also needs an active Standard, Enhanced or Premium support
// subscription on the billing account — Basic (free) support cannot
// open a case through this API, only browse the docs.
//
// NOTE: this package calls the REST API directly
// (https://cloud.google.com/support/docs/reference/rest). The version of
// google-api-go-client in go.mod has no generated Cloud Support client,
// and there is no stable discovery document to generate one from.
package support

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"caravelamcp/internal/auth"
	"caravelamcp/internal/config"
)

const base = "https://cloudsupport.googleapis.com/v2"

func do(ctx context.Context, method, path string, query url.Values, body any) (map[string]any, error) {
	transport, err := auth.HTTPClient(ctx)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Transport: transport}

	reqURL := base + path
	if len(query) > 0 {
		reqURL += "?" + query.Encode()
	}

	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, reqURL, reqBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %s from the Cloud Support API: %s", resp.Status, string(data))
	}

	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

type ListCasesArgs struct {
	config.AccountArg
	Parent   string `json:"parent" jsonschema:"like \"projects/PROJECT_NUMBER\" (numeric project number, not the project ID string) or \"organizations/ORG_ID\""`
	PageSize int    `json:"page_size,omitempty" jsonschema:"defaults to 20"`
}

// ListCases lists support cases.
func ListCases(ctx context.Context, args ListCasesArgs) (any, error) {
	pageSize := args.PageSize
	if pageSize == 0 {
		pageSize = 20
	}
	q := url.Values{"pageSize": {fmt.Sprintf("%d", pageSize)}}
	out, err := do(ctx, http.MethodGet, "/"+args.Parent+"/cases", q, nil)
	if err != nil {
		return nil, fmt.Errorf("support list_cases: %w", err)
	}
	return out, nil
}

type CaseNameArgs struct {
	config.AccountArg
	Name string `json:"name" jsonschema:"like \"projects/PROJECT_NUMBER/cases/CASE_ID\""`
}

// GetCase fetches one case.
func GetCase(ctx context.Context, args CaseNameArgs) (any, error) {
	out, err := do(ctx, http.MethodGet, "/"+args.Name, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("support get_case: %w", err)
	}
	return out, nil
}

type SearchClassificationsArgs struct {
	config.AccountArg
	Query string `json:"query" jsonschema:"free text, e.g. \"billing\" or \"compute engine\""`
}

// SearchCaseClassifications finds valid classification IDs for CreateCase
// (required field).
func SearchCaseClassifications(ctx context.Context, args SearchClassificationsArgs) (any, error) {
	q := url.Values{"query": {args.Query}}
	out, err := do(ctx, http.MethodGet, "/caseClassifications:search", q, nil)
	if err != nil {
		return nil, fmt.Errorf("support search_case_classifications: %w", err)
	}
	return out, nil
}

type CreateCaseArgs struct {
	config.AccountArg
	Parent           string `json:"parent" jsonschema:"\"projects/PROJECT_NUMBER\" or \"organizations/ORG_ID\""`
	DisplayName      string `json:"display_name" jsonschema:"a one-line summary of the issue (the case title)"`
	Description      string `json:"description" jsonschema:"the full problem description"`
	ClassificationID string `json:"classification_id" jsonschema:"get one from search_case_classifications first"`
	Priority         string `json:"priority,omitempty" jsonschema:"P0 (critical, prod down) to P4 (low); defaults to P3"`
}

// CreateCase opens a new support case.
func CreateCase(ctx context.Context, args CreateCaseArgs) (any, error) {
	priority := args.Priority
	if priority == "" {
		priority = "P3"
	}
	body := map[string]any{
		"displayName":    args.DisplayName,
		"description":    args.Description,
		"classification": map[string]any{"id": args.ClassificationID},
		"priority":       priority,
	}
	out, err := do(ctx, http.MethodPost, "/"+args.Parent+"/cases", nil, body)
	if err != nil {
		return nil, fmt.Errorf("support create_case: %w", err)
	}
	return out, nil
}

// ListCaseComments lists the comment/reply thread on a case.
func ListCaseComments(ctx context.Context, args CaseNameArgs) (any, error) {
	out, err := do(ctx, http.MethodGet, "/"+args.Name+"/comments", nil, nil)
	if err != nil {
		return nil, fmt.Errorf("support list_case_comments: %w", err)
	}
	return out, nil
}

type AddCaseCommentArgs struct {
	config.AccountArg
	CaseName string `json:"case_name" jsonschema:"the case resource name 'projects/.../cases/<id>' (from support_list_cases)"`
	Body     string `json:"body" jsonschema:"the comment text to post"`
}

// AddCaseComment posts a comment/reply on an existing case.
func AddCaseComment(ctx context.Context, args AddCaseCommentArgs) (any, error) {
	out, err := do(ctx, http.MethodPost, "/"+args.CaseName+"/comments", nil, map[string]any{"body": args.Body})
	if err != nil {
		return nil, fmt.Errorf("support add_case_comment: %w", err)
	}
	return out, nil
}
