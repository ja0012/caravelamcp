// Package ads provides Google Ads tools: list the accessible customer
// accounts and run a raw GAQL query against one.
//
// Every tool needs a developer token from
// https://ads.google.com/aw/apicenter (the GoogleAdsDeveloperToken
// directive / GOOGLE_ADS_DEVELOPER_TOKEN). A new token works immediately
// at TEST access level against a test manager account; PRODUCTION access
// to real accounts is granted only after Google's review.
//
// NOTE: there is no Go SDK for Google Ads, so this package calls the
// documented REST interface
// (https://developers.google.com/google-ads/api/rest/overview) directly.
// It uses the paginated "search" endpoint rather than the "searchStream"
// gRPC-Web stream — simpler to parse over plain HTTP, and this server
// only touches two of the API's endpoints.
package ads

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"caravelamcp/internal/auth"
	"caravelamcp/internal/config"
)

const apiVersion = "v19"

func request(ctx context.Context, method, url string, body any) ([]byte, error) {
	if config.GoogleAdsDeveloperTokenFor(config.AccountFromContext(ctx)) == "" {
		return nil, fmt.Errorf(
			"GOOGLE_ADS_DEVELOPER_TOKEN not set. Get one at " +
				"https://ads.google.com/aw/apicenter (Test access works " +
				"immediately for a test manager account)")
	}
	transport, err := auth.HTTPClient(ctx)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Transport: transport}

	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, reqBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("developer-token", config.GoogleAdsDeveloperTokenFor(config.AccountFromContext(ctx)))
	if config.GoogleAdsLoginCustomerIDFor(config.AccountFromContext(ctx)) != "" {
		req.Header.Set("login-customer-id", config.GoogleAdsLoginCustomerIDFor(config.AccountFromContext(ctx)))
	}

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
		return nil, fmt.Errorf("HTTP %s from the Google Ads API: %s", resp.Status, string(data))
	}
	return data, nil
}

// ListAccessibleCustomersArgs carries only the optional account selector.
type ListAccessibleCustomersArgs struct {
	config.AccountArg
}

// ListAccessibleCustomers lists every Ads customer ID (account) this
// refresh token can access.
func ListAccessibleCustomers(ctx context.Context, _ ListAccessibleCustomersArgs) (any, error) {
	url := fmt.Sprintf("https://googleads.googleapis.com/%s/customers:listAccessibleCustomers", apiVersion)
	data, err := request(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("ads list_accessible_customers: %w", err)
	}
	var out struct {
		ResourceNames []string `json:"resourceNames"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("ads list_accessible_customers: parsing response: %w", err)
	}
	names := out.ResourceNames
	if names == nil {
		names = []string{}
	}
	// Wrapped, not a bare array — see AGENT NOTE in
	// internal/services/ga4/ga4.go's ListAccountSummaries.
	return map[string]any{"customers": names}, nil
}

type RunGAQLArgs struct {
	config.AccountArg
	CustomerID string `json:"customer_id" jsonschema:"the Ads customer id, digits only, no dashes (from ads_list_accessible_customers)"`
	Query      string `json:"query" jsonschema:"raw GAQL, e.g. \"SELECT campaign.name, metrics.clicks, metrics.impressions FROM campaign WHERE segments.date DURING LAST_7_DAYS\""`
}

type searchPage struct {
	Results       []json.RawMessage `json:"results"`
	NextPageToken string            `json:"nextPageToken"`
}

// RunGAQL runs a raw GAQL query against one customer account, paginating
// through all result pages via the Ads REST `search` method (the
// non-streaming counterpart of the searchStream RPC —
// simpler to paginate over plain HTTP than to parse a chunked gRPC-Web
// stream by hand).
func RunGAQL(ctx context.Context, args RunGAQLArgs) (any, error) {
	url := fmt.Sprintf("https://googleads.googleapis.com/%s/customers/%s/googleAds:search", apiVersion, args.CustomerID)

	var allRows []map[string]any
	pageToken := ""
	for {
		body := map[string]any{"query": args.Query}
		if pageToken != "" {
			body["pageToken"] = pageToken
		}
		data, err := request(ctx, http.MethodPost, url, body)
		if err != nil {
			return nil, fmt.Errorf("ads run_gaql: %w", err)
		}
		var page searchPage
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, fmt.Errorf("ads run_gaql: parsing response: %w", err)
		}
		for _, raw := range page.Results {
			var row map[string]any
			if err := json.Unmarshal(raw, &row); err != nil {
				return nil, fmt.Errorf("ads run_gaql: parsing result row: %w", err)
			}
			allRows = append(allRows, row)
		}
		if page.NextPageToken == "" {
			break
		}
		pageToken = page.NextPageToken
	}
	if allRows == nil {
		allRows = []map[string]any{}
	}
	// Wrapped, not a bare array — see AGENT NOTE in
	// internal/services/ga4/ga4.go's ListAccountSummaries.
	return map[string]any{"rows": allRows}, nil
}
