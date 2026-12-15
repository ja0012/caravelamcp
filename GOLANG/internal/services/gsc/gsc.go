// Package gsc provides Google Search Console tools: Search Analytics and
// site and sitemap management.
//
// It uses the official google.golang.org/api generated clients
// (webmasters/v3 for sites, sitemaps and Search Analytics;
// searchconsole/v1 for URL inspection) — statically generated from the
// published discovery documents at build time, so there is no runtime
// discovery step.
package gsc

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/api/option"
	"google.golang.org/api/searchconsole/v1"
	"google.golang.org/api/webmasters/v3"

	"caravelamcp/internal/apierr"
	"caravelamcp/internal/auth"
	"caravelamcp/internal/config"
	"caravelamcp/internal/daterange"
	"caravelamcp/internal/numfmt"
)

func webmastersService(ctx context.Context) (*webmasters.Service, error) {
	ts, err := auth.TokenSource(ctx)
	if err != nil {
		return nil, err
	}
	return webmasters.NewService(ctx, option.WithTokenSource(ts))
}

func searchConsoleService(ctx context.Context) (*searchconsole.Service, error) {
	ts, err := auth.TokenSource(ctx)
	if err != nil {
		return nil, err
	}
	return searchconsole.NewService(ctx, option.WithTokenSource(ts))
}

// SiteArg is embedded by every gsc tool that targets one property. The
// caller supplies either an exact site_url or a distinctive substring in
// `site`, which Resolve matches (case-insensitive) against the account's
// verified properties — a NOT_FOUND if it matches none, a BAD_REQUEST if
// it matches more than one.
type SiteArg struct {
	SiteURL string `json:"site_url,omitempty" cli:"positional" jsonschema:"exact property URL: sc-domain:example.com or https://example.com/ — give this OR site"`
	Site    string `json:"site,omitempty" jsonschema:"a distinctive substring of the property URL, matched against your verified properties (error if it matches none or several) — give this OR site_url"`
}

// Resolve returns the property URL to operate on. site_url wins if set;
// otherwise `site` is looked up against gsc_list_sites. One network call,
// and only when `site` is used without site_url.
func (a SiteArg) Resolve(ctx context.Context) (string, error) {
	if a.SiteURL != "" {
		return a.SiteURL, nil
	}
	if a.Site == "" {
		return "", &apierr.Error{Code: apierr.CodeBadRequest, Message: "site_url or site is required"}
	}
	svc, err := webmastersService(ctx)
	if err != nil {
		return "", err
	}
	resp, err := svc.Sites.List().Do()
	if err != nil {
		return "", fmt.Errorf("gsc resolve site %q: %w", a.Site, err)
	}
	urls := make([]string, 0, len(resp.SiteEntry))
	for _, s := range resp.SiteEntry {
		urls = append(urls, s.SiteUrl)
	}
	return matchSite(urls, a.Site)
}

// matchSite picks the one property URL containing needle
// (case-insensitive). It is the pure core of SiteArg.Resolve.
func matchSite(urls []string, needle string) (string, error) {
	low := strings.ToLower(needle)
	var hits []string
	for _, u := range urls {
		if strings.Contains(strings.ToLower(u), low) {
			hits = append(hits, u)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return "", &apierr.Error{Code: apierr.CodeNotFound,
			Message: fmt.Sprintf("no verified property matches %q", needle)}
	default:
		return "", &apierr.Error{Code: apierr.CodeBadRequest,
			Message: fmt.Sprintf("%q matches %d properties (%s) — narrow it or use site_url",
				needle, len(hits), strings.Join(hits, ", "))}
	}
}

// ListSitesArgs carries only the optional account selector — ListSites
// takes no other input.
type ListSitesArgs struct {
	config.AccountArg
}

// ListSites lists every Search Console property this account can access.
func ListSites(ctx context.Context, _ ListSitesArgs) (any, error) {
	svc, err := webmastersService(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Sites.List().Do()
	if err != nil {
		return nil, fmt.Errorf("gsc list_sites: %w", err)
	}
	return resp, nil
}

type SiteArgs struct {
	config.AccountArg
	SiteArg
}

// ListSitemaps lists submitted sitemaps for a property.
func ListSitemaps(ctx context.Context, args SiteArgs) (any, error) {
	svc, err := webmastersService(ctx)
	if err != nil {
		return nil, err
	}
	site, err := args.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Sitemaps.List(site).Do()
	if err != nil {
		return nil, fmt.Errorf("gsc list_sitemaps: %w", err)
	}
	return resp, nil
}

// SearchAnalyticsFilter is one condition on a dimension, e.g.
// {dimension: "query", operator: "contains", expression: "buy"}. All
// filters given are ANDed together into a single filter group.
type SearchAnalyticsFilter struct {
	Dimension  string `json:"dimension" jsonschema:"query, page, country, device or searchAppearance"`
	Operator   string `json:"operator,omitempty" jsonschema:"equals (default), notEquals, contains, notContains, includingRegex or excludingRegex"`
	Expression string `json:"expression" jsonschema:"the value to match"`
}

type SearchAnalyticsArgs struct {
	config.AccountArg
	config.ViewArg
	SiteArg
	StartDate  string   `json:"start_date,omitempty" jsonschema:"YYYY-MM-DD; ignored if 'range' is set. Search Console data lags ~2-3 days and only 16 months are available."`
	EndDate    string   `json:"end_date,omitempty" jsonschema:"YYYY-MM-DD; ignored if 'range' is set"`
	Range      string   `json:"range,omitempty" jsonschema:"a friendly window instead of start/end: last_7_days, last_28_days, last_30_days, last_90_days, last_month, this_month, last_quarter, ytd, yesterday, or YYYY-MM-DD..YYYY-MM-DD"`
	CompareTo  string   `json:"compare_to,omitempty" jsonschema:"add a comparison period: 'previous' for the equally-long window just before, or another range spec. Each row then also carries previous/delta/delta_pct."`
	Dimensions []string `json:"dimensions,omitempty" jsonschema:"any of query, page, country, device, date, searchAppearance; defaults to [query]"`
	RowLimit   int64    `json:"row_limit,omitempty" jsonschema:"1-25000; defaults to 1000. Page past 25000 with start_row."`

	Filters         []SearchAnalyticsFilter `json:"filters,omitempty" jsonschema:"dimension filters, ANDed together (e.g. one {dimension:'page', operator:'contains', expression:'/blog/'})"`
	SearchType      string                  `json:"search_type,omitempty" jsonschema:"web (default), image, video, news, discover or googleNews"`
	DataState       string                  `json:"data_state,omitempty" jsonschema:"'all' to include fresh (not yet finalized) data; default 'final'"`
	AggregationType string                  `json:"aggregation_type,omitempty" jsonschema:"auto (default), byProperty or byPage"`
	StartRow        int64                   `json:"start_row,omitempty" jsonschema:"zero-based offset of the first row; for paging"`
}

// AnalyticsRow is one Search Analytics row, cleaned for tool output:
// clicks/impressions as integers, ctr and position rounded, and ctr_pct
// (0-100) alongside the fractional ctr.
type AnalyticsRow struct {
	Keys        []string `json:"keys"`
	Clicks      int64    `json:"clicks"`
	Impressions int64    `json:"impressions"`
	CTR         float64  `json:"ctr"`
	CTRPct      float64  `json:"ctr_pct"`
	Position    float64  `json:"position"`
}

// AnalyticsResult is the normalized shape SearchAnalytics returns.
type AnalyticsResult struct {
	Rows                    []AnalyticsRow `json:"rows"`
	ResponseAggregationType string         `json:"response_aggregation_type,omitempty"`
	RowCount                int            `json:"row_count"`
}

// NormalizeAnalytics turns a raw Search Analytics response into
// AnalyticsResult. Exported so gsc_search_analytics_batch and the
// compare_to path share it.
func NormalizeAnalytics(resp *webmasters.SearchAnalyticsQueryResponse) AnalyticsResult {
	rows := make([]AnalyticsRow, len(resp.Rows))
	for i, r := range resp.Rows {
		rows[i] = AnalyticsRow{
			Keys:        r.Keys,
			Clicks:      int64(r.Clicks),
			Impressions: int64(r.Impressions),
			CTR:         numfmt.Round(r.Ctr, 4),
			CTRPct:      numfmt.Round(r.Ctr*100, 2),
			Position:    numfmt.Round(r.Position, 2),
		}
	}
	return AnalyticsResult{
		Rows:                    rows,
		ResponseAggregationType: resp.ResponseAggregationType,
		RowCount:                len(rows),
	}
}

// SearchAnalytics queries Search Analytics (clicks, impressions, ctr,
// ctr_pct, position). Returns {rows: [...], response_aggregation_type,
// row_count}. With compare_to, each row also carries previous / delta /
// delta_pct and the two windows are echoed.
func SearchAnalytics(ctx context.Context, args SearchAnalyticsArgs) (any, error) {
	site, err := args.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	args.SiteURL, args.Site = site, ""

	cur, err := resolveWindow(args)
	if err != nil {
		return nil, err
	}
	args.StartDate, args.EndDate, args.Range = cur.Start, cur.End, ""

	resp, err := QueryAnalytics(ctx, args)
	if err != nil {
		return nil, err
	}
	base := NormalizeAnalytics(resp)

	if args.CompareTo == "" {
		return base, nil
	}

	prev, err := comparisonWindow(args.CompareTo, cur)
	if err != nil {
		return nil, err
	}
	prevArgs := args
	prevArgs.StartDate, prevArgs.EndDate, prevArgs.CompareTo = prev.Start, prev.End, ""
	prevResp, err := QueryAnalytics(ctx, prevArgs)
	if err != nil {
		return nil, fmt.Errorf("gsc search_analytics: comparison period: %w", err)
	}

	return joinComparison(base, NormalizeAnalytics(prevResp), cur, prev), nil
}

// resolveWindow turns args' range or start/end into an explicit window.
func resolveWindow(args SearchAnalyticsArgs) (daterange.Range, error) {
	if args.Range != "" {
		return daterange.Resolve(args.Range)
	}
	if args.StartDate == "" || args.EndDate == "" {
		return daterange.Range{}, fmt.Errorf("gsc search_analytics: give start_date and end_date, or range")
	}
	return daterange.Range{Start: args.StartDate, End: args.EndDate}, nil
}

func comparisonWindow(spec string, cur daterange.Range) (daterange.Range, error) {
	if spec == "previous" || spec == "prev" {
		return cur.Previous(), nil
	}
	return daterange.Resolve(spec)
}

// joinComparison matches current and previous rows by dimension key and
// attaches previous/delta/delta_pct to each current row.
func joinComparison(cur, prev AnalyticsResult, curWin, prevWin daterange.Range) map[string]any {
	prevByKey := make(map[string]AnalyticsRow, len(prev.Rows))
	for _, r := range prev.Rows {
		prevByKey[strings.Join(r.Keys, "\x00")] = r
	}

	type comparedRow struct {
		AnalyticsRow
		Previous *AnalyticsRow  `json:"previous,omitempty"`
		Delta    map[string]any `json:"delta"`
		DeltaPct map[string]any `json:"delta_pct"`
	}
	out := make([]comparedRow, len(cur.Rows))
	for i, c := range cur.Rows {
		cr := comparedRow{AnalyticsRow: c}
		if p, ok := prevByKey[strings.Join(c.Keys, "\x00")]; ok {
			pp := p
			cr.Previous = &pp
			cr.Delta = map[string]any{
				"clicks":      c.Clicks - p.Clicks,
				"impressions": c.Impressions - p.Impressions,
				"ctr":         numfmt.Round(c.CTR-p.CTR, 4),
				"position":    numfmt.Round(c.Position-p.Position, 2),
			}
			cr.DeltaPct = map[string]any{
				"clicks":      pctChange(float64(p.Clicks), float64(c.Clicks)),
				"impressions": pctChange(float64(p.Impressions), float64(c.Impressions)),
				"ctr":         pctChange(p.CTR, c.CTR),
				"position":    pctChange(p.Position, c.Position),
			}
		} else {
			cr.Delta = map[string]any{"note": "no data in the comparison period"}
			cr.DeltaPct = cr.Delta
		}
		out[i] = cr
	}
	return map[string]any{
		"rows":                      out,
		"response_aggregation_type": cur.ResponseAggregationType,
		"row_count":                 cur.RowCount,
		"current_window":            curWin,
		"previous_window":           prevWin,
	}
}

// pctChange is the percentage change from a to b, rounded to one place;
// nil when a is zero (undefined).
func pctChange(a, b float64) any {
	if a == 0 {
		return nil
	}
	return numfmt.Round((b-a)/a*100, 1)
}

// BatchQuerySpec is one query in a gsc_search_analytics_batch call — the
// gsc_search_analytics arguments minus site_url and account, which come
// from the batch.
type BatchQuerySpec struct {
	StartDate       string                  `json:"start_date,omitempty" jsonschema:"YYYY-MM-DD; ignored if range is set"`
	EndDate         string                  `json:"end_date,omitempty" jsonschema:"YYYY-MM-DD; ignored if range is set"`
	Range           string                  `json:"range,omitempty" jsonschema:"a friendly window (last_28_days, ...) or YYYY-MM-DD..YYYY-MM-DD"`
	CompareTo       string                  `json:"compare_to,omitempty" jsonschema:"'previous' or another range spec"`
	Dimensions      []string                `json:"dimensions,omitempty"`
	RowLimit        int64                   `json:"row_limit,omitempty"`
	Filters         []SearchAnalyticsFilter `json:"filters,omitempty"`
	SearchType      string                  `json:"search_type,omitempty"`
	DataState       string                  `json:"data_state,omitempty"`
	AggregationType string                  `json:"aggregation_type,omitempty"`
	StartRow        int64                   `json:"start_row,omitempty"`
}

type SearchAnalyticsBatchArgs struct {
	config.AccountArg
	SiteArg
	Queries []BatchQuerySpec `json:"queries" jsonschema:"the queries to run against the one property"`
}

// SearchAnalyticsMulti runs several Search Analytics queries against one
// property in a single call — one report per (dimensions, filters,
// range, ...) spec — to save round trips. A query that fails is recorded
// as {spec, error} and the rest still run.
func SearchAnalyticsMulti(ctx context.Context, args SearchAnalyticsBatchArgs) (any, error) {
	site, err := args.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	if len(args.Queries) == 0 {
		return nil, fmt.Errorf("gsc search_analytics_batch: queries is empty")
	}

	type entry struct {
		Spec   BatchQuerySpec `json:"spec"`
		Result any            `json:"result,omitempty"`
		Error  string         `json:"error,omitempty"`
	}
	results := make([]entry, 0, len(args.Queries))
	for _, spec := range args.Queries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		q := SearchAnalyticsArgs{
			AccountArg: args.AccountArg, SiteArg: SiteArg{SiteURL: site},
			StartDate: spec.StartDate, EndDate: spec.EndDate, Range: spec.Range,
			CompareTo: spec.CompareTo, Dimensions: spec.Dimensions, RowLimit: spec.RowLimit,
			Filters: spec.Filters, SearchType: spec.SearchType, DataState: spec.DataState,
			AggregationType: spec.AggregationType, StartRow: spec.StartRow,
		}
		out, err := SearchAnalytics(ctx, q)
		if err != nil {
			results = append(results, entry{Spec: spec, Error: err.Error()})
			continue
		}
		results = append(results, entry{Spec: spec, Result: out})
	}
	return map[string]any{"results": results}, nil
}

// QueryAnalytics is the raw typed core behind SearchAnalytics, also
// called by the research_* / content_* tools that do their own math on
// the unrounded rows.
func QueryAnalytics(ctx context.Context, args SearchAnalyticsArgs) (*webmasters.SearchAnalyticsQueryResponse, error) {
	svc, err := webmastersService(ctx)
	if err != nil {
		return nil, err
	}
	dims := args.Dimensions
	if len(dims) == 0 {
		dims = []string{"query"}
	}
	rowLimit := args.RowLimit
	if rowLimit == 0 {
		rowLimit = 1000
	}
	body := &webmasters.SearchAnalyticsQueryRequest{
		StartDate:       args.StartDate,
		EndDate:         args.EndDate,
		Dimensions:      dims,
		RowLimit:        rowLimit,
		SearchType:      args.SearchType,
		DataState:       args.DataState,
		AggregationType: args.AggregationType,
		StartRow:        args.StartRow,
	}
	if len(args.Filters) > 0 {
		group := &webmasters.ApiDimensionFilterGroup{GroupType: "and"}
		for _, f := range args.Filters {
			group.Filters = append(group.Filters, &webmasters.ApiDimensionFilter{
				Dimension:  f.Dimension,
				Operator:   f.Operator,
				Expression: f.Expression,
			})
		}
		body.DimensionFilterGroups = []*webmasters.ApiDimensionFilterGroup{group}
	}
	resp, err := svc.Searchanalytics.Query(args.SiteURL, body).Do()
	if err != nil {
		return nil, fmt.Errorf("gsc search_analytics: %w", err)
	}
	return resp, nil
}

type InspectURLArgs struct {
	config.AccountArg
	SiteArg
	InspectionURL string `json:"inspection_url" jsonschema:"the exact URL to inspect"`
}

// InspectURL runs the URL Inspection API (indexing status, mobile usability, etc.).
func InspectURL(ctx context.Context, args InspectURLArgs) (any, error) {
	site, err := args.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	svc, err := searchConsoleService(ctx)
	if err != nil {
		return nil, err
	}
	body := &searchconsole.InspectUrlIndexRequest{
		InspectionUrl: args.InspectionURL,
		SiteUrl:       site,
	}
	resp, err := svc.UrlInspection.Index.Inspect(body).Do()
	if err != nil {
		return nil, fmt.Errorf("gsc inspect_url: %w", err)
	}
	return resp, nil
}

type InspectURLBatchArgs struct {
	config.AccountArg
	SiteArg
	InspectionURLs []string `json:"inspection_urls" jsonschema:"the exact URLs to inspect; at most 50"`
}

// InspectURLBatch runs the URL Inspection API for several URLs. The API
// has no batch endpoint, so the calls are made in sequence; the result
// keeps one entry per input URL, with either its inspection result or an
// error string, so one failure does not lose the rest.
func InspectURLBatch(ctx context.Context, args InspectURLBatchArgs) (any, error) {
	if len(args.InspectionURLs) == 0 {
		return nil, fmt.Errorf("gsc inspect_url_batch: inspection_urls is empty")
	}
	if len(args.InspectionURLs) > 50 {
		return nil, fmt.Errorf("gsc inspect_url_batch: at most 50 URLs per call, got %d", len(args.InspectionURLs))
	}
	site, err := args.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	svc, err := searchConsoleService(ctx)
	if err != nil {
		return nil, err
	}

	type entry struct {
		URL    string `json:"url"`
		Result any    `json:"result,omitempty"`
		Error  string `json:"error,omitempty"`
	}
	results := make([]entry, 0, len(args.InspectionURLs))
	for _, u := range args.InspectionURLs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		body := &searchconsole.InspectUrlIndexRequest{InspectionUrl: u, SiteUrl: site}
		resp, err := svc.UrlInspection.Index.Inspect(body).Context(ctx).Do()
		if err != nil {
			results = append(results, entry{URL: u, Error: err.Error()})
			continue
		}
		results = append(results, entry{URL: u, Result: resp})
	}
	return map[string]any{"results": results}, nil
}

// confirmed guards the account-state-changing tools below. These are not
// irreversible (a sitemap can be resubmitted, a property re-added and
// re-verified), so they do not use config.Destructive / AllowDestructive
// — a plain explicit confirm is enough to stop an agent doing it by
// accident.
func confirmed(confirm bool, op string) error {
	if !confirm {
		return fmt.Errorf("gsc %s changes Search Console account state; pass \"confirm\": true to proceed", op)
	}
	return nil
}

type SitemapArgs struct {
	config.AccountArg
	config.DryRunArg
	SiteArg
	FeedPath string `json:"feedpath" jsonschema:"the full sitemap URL, e.g. https://example.com/sitemap.xml"`
	Confirm  bool   `json:"confirm" jsonschema:"must be true to proceed"`
}

// SubmitSitemap submits (or resubmits) a sitemap for a property.
func SubmitSitemap(ctx context.Context, args SitemapArgs) (any, error) {
	if err := confirmed(args.Confirm, "submit_sitemap"); err != nil {
		return nil, err
	}
	site, err := args.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	svc, err := webmastersService(ctx)
	if err != nil {
		return nil, err
	}
	if err := svc.Sitemaps.Submit(site, args.FeedPath).Context(ctx).Do(); err != nil {
		return nil, fmt.Errorf("gsc submit_sitemap: %w", err)
	}
	return map[string]any{"submitted": args.FeedPath, "site_url": site}, nil
}

// DeleteSitemap removes a sitemap from a property (it can be resubmitted).
func DeleteSitemap(ctx context.Context, args SitemapArgs) (any, error) {
	if err := confirmed(args.Confirm, "delete_sitemap"); err != nil {
		return nil, err
	}
	site, err := args.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	svc, err := webmastersService(ctx)
	if err != nil {
		return nil, err
	}
	if err := svc.Sitemaps.Delete(site, args.FeedPath).Context(ctx).Do(); err != nil {
		return nil, fmt.Errorf("gsc delete_sitemap: %w", err)
	}
	return map[string]any{"deleted": args.FeedPath, "site_url": site}, nil
}

type SiteMutateArgs struct {
	config.AccountArg
	config.DryRunArg
	SiteURL string `json:"site_url" jsonschema:"the exact property URL, e.g. sc-domain:example.com or https://example.com/ (no fuzzy 'site' here — add_site takes a new property, delete_site must be unambiguous)"`
	Confirm bool   `json:"confirm" jsonschema:"must be true to proceed"`
}

// AddSite adds a property to the Search Console account. The property is
// unverified until you verify ownership by another means (DNS record,
// HTML file, etc.); an unverified property returns no data.
func AddSite(ctx context.Context, args SiteMutateArgs) (any, error) {
	if err := confirmed(args.Confirm, "add_site"); err != nil {
		return nil, err
	}
	svc, err := webmastersService(ctx)
	if err != nil {
		return nil, err
	}
	if err := svc.Sites.Add(args.SiteURL).Context(ctx).Do(); err != nil {
		return nil, fmt.Errorf("gsc add_site: %w", err)
	}
	return map[string]any{"added": args.SiteURL, "note": "unverified until ownership is verified separately"}, nil
}

// DeleteSite removes a property from the Search Console account. Its
// historical data is retained by Google, but this account loses access
// to it until the property is re-added and re-verified.
func DeleteSite(ctx context.Context, args SiteMutateArgs) (any, error) {
	if err := confirmed(args.Confirm, "delete_site"); err != nil {
		return nil, err
	}
	svc, err := webmastersService(ctx)
	if err != nil {
		return nil, err
	}
	if err := svc.Sites.Delete(args.SiteURL).Context(ctx).Do(); err != nil {
		return nil, fmt.Errorf("gsc delete_site: %w", err)
	}
	return map[string]any{"deleted": args.SiteURL}, nil
}
