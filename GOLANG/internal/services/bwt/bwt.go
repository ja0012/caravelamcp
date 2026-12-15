// Package bwt provides Bing Webmaster Tools tools — the Bing counterpart
// to internal/services/gsc (Google Search Console): site verification
// status, query/keyword traffic, per-URL traffic, and crawl stats. Plain
// API key, no OAuth.
//
// NOTE: this package was written from Microsoft's reference docs alone
// (learn.microsoft.com, the
// Microsoft.Bing.Webmaster.Api.Interfaces.IWebmasterApi pages), with no
// live key. As of 2026-09 ListSites and GetQueryStats have been verified
// against a real account by caravelamcp-smoketest(1); GetURLTrafficInfo
// and GetCrawlStats have not. "Matches the docs" and "works against the
// real API" are not the same claim — verify a call before trusting it.
//
// Protocol: GET https://ssl.bing.com/webmaster/api.svc/json/<Method>,
// all parameters (including apikey) in the query string, response body
// wrapped as {"d": ...} — an array for list-returning methods, a bare
// object for single-item methods (GetUrlTrafficInfo). One documented
// quirk: GetUrlTrafficInfo's `url` parameter is shown in Microsoft's own
// example with literal embedded double quotes before URL-encoding
// (`url=%22example.com%22`, i.e. the wire value is the JSON-quoted string
// `"example.com"`, not a bare string) while `siteUrl` on every other
// method is not quoted — kept exactly as documented rather than
// "simplified", since this asymmetry is almost certainly a real protocol
// requirement (WCF's WebGet WrappedRequest body style serializing string
// parameters as JSON), not a typo in Microsoft's docs.
package bwt

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"caravelamcp/internal/config"
)

const base = "https://ssl.bing.com/webmaster/api.svc/json"

func call(ctx context.Context, method string, params url.Values) (json.RawMessage, error) {
	if config.BingWebmasterAPIKeyFor(config.AccountFromContext(ctx)) == "" {
		return nil, fmt.Errorf(
			"BING_WEBMASTER_API_KEY not set. Create one at " +
				"https://www.bing.com/webmasters under Settings > API Access")
	}
	if params == nil {
		params = url.Values{}
	}
	params.Set("apikey", config.BingWebmasterAPIKeyFor(config.AccountFromContext(ctx)))

	reqURL := base + "/" + method + "?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %s from the Bing Webmaster Tools API: %s", resp.Status, string(data))
	}

	var wrapper struct {
		D json.RawMessage `json:"d"`
	}
	if err := json.Unmarshal(data, &wrapper); err != nil {
		return nil, fmt.Errorf("parsing response: %w (body: %s)", err, string(data))
	}
	return wrapper.D, nil
}

// ListSitesArgs is empty: ListSites takes only the API key. It exists so
// the tool registers through the same generic helper as the rest (Bing
// uses a single global API key, so there is no per-account variant).
type ListSitesArgs struct{ config.AccountArg }

// noiseFields are per-site verification tokens GetUserSites returns —
// semi-secrets that are useless to a reader and add ~200 chars of noise
// per site.
var noiseFields = []string{"AuthenticationCode", "DnsVerificationCode", "VerificationCode", "__type"}

// ListSites lists every site verified in this Bing Webmaster Tools account
// (GetUserSites — no parameters besides the API key). Per-site
// verification tokens are stripped; everything else Bing returns is kept.
func ListSites(ctx context.Context, _ ListSitesArgs) (any, error) {
	d, err := call(ctx, "GetUserSites", nil)
	if err != nil {
		return nil, fmt.Errorf("bwt list_sites: %w", err)
	}
	return cleanSites(d), nil
}

// cleanSites parses Bing's GetUserSites payload and drops the per-site
// verification tokens (noiseFields). An unrecognised shape is passed
// through untouched rather than lost.
func cleanSites(raw json.RawMessage) map[string]any {
	var sites []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &sites); err != nil {
		return map[string]any{"sites": raw}
	}
	for _, s := range sites {
		for _, f := range noiseFields {
			delete(s, f)
		}
	}
	return map[string]any{"sites": sites}
}

type SiteArgs struct {
	config.AccountArg
	SiteURL string `json:"site_url" jsonschema:"the verified site URL, e.g. https://example.com"`
}

// GetQueryStats returns detailed traffic statistics (clicks, impressions,
// average position) for top queries, updated weekly by Bing.
func GetQueryStats(ctx context.Context, args SiteArgs) (any, error) {
	params := url.Values{"siteUrl": {args.SiteURL}}
	d, err := call(ctx, "GetQueryStats", params)
	if err != nil {
		return nil, fmt.Errorf("bwt get_query_stats: %w", err)
	}
	// Wrapped, not a bare array — see AGENT NOTE in ListSites above.
	return map[string]any{"query_stats": d}, nil
}

// GetCrawlStats returns crawl statistics (pages crawled, HTTP status code
// breakdown, index/inlink counts) for the last 6 months, updated daily.
func GetCrawlStats(ctx context.Context, args SiteArgs) (any, error) {
	params := url.Values{"siteUrl": {args.SiteURL}}
	d, err := call(ctx, "GetCrawlStats", params)
	if err != nil {
		return nil, fmt.Errorf("bwt get_crawl_stats: %w", err)
	}
	// Wrapped, not a bare array — see AGENT NOTE in ListSites above.
	return map[string]any{"crawl_stats": d}, nil
}

type URLTrafficArgs struct {
	config.AccountArg
	SiteURL string `json:"site_url" jsonschema:"the verified site URL, e.g. https://example.com"`
	URL     string `json:"url" jsonschema:"the specific page URL (or a path under the site) to get traffic for; a \"domain:\" prefix (e.g. domain:example.com) gets whole-domain traffic instead of one page"`
}

// GetURLTrafficInfo returns index traffic details (clicks, impressions)
// for a single page or, with a "domain:" prefix, for the whole domain.
func GetURLTrafficInfo(ctx context.Context, args URLTrafficArgs) (any, error) {
	params := url.Values{
		"siteUrl": {args.SiteURL},
		// See package doc: Microsoft's own example encodes this parameter
		// as a JSON-quoted string, not a bare one — replicated here.
		"url": {`"` + args.URL + `"`},
	}
	d, err := call(ctx, "GetUrlTrafficInfo", params)
	if err != nil {
		return nil, fmt.Errorf("bwt get_url_traffic_info: %w", err)
	}
	return d, nil
}
