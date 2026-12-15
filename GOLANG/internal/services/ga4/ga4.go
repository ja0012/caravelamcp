// Package ga4 provides Google Analytics 4 tools: the Data API for
// reports and the Admin API for account and property discovery.
//
// NOTE: unlike gsc, gtm, gmail, drive, gcal, youtube and gbp, this
// package calls REST directly instead of using a generated client. The
// official Go module, cloud.google.com/go/analytics, ships only
// admin/apiv1alpha — not the v1beta surface these tools need — and no
// Data API client at all. Both APIs expose the same v1beta REST
// endpoints their gRPC clients call underneath
// (analyticsdata.googleapis.com/v1beta, analyticsadmin.googleapis.com/v1beta),
// so hand-rolling the handful of calls this server makes is simpler and
// smaller than vendoring a version-mismatched gRPC/protobuf client. The
// filter, order-by and pivot arguments of runReport/runPivotReport are
// passed through as map[string]any rather than modelled — the Data API's
// FilterExpression is deeply nested and a caller that needs it already
// knows its shape.
package ga4

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"caravelamcp/internal/auth"
	"caravelamcp/internal/config"
	"caravelamcp/internal/daterange"
)

const (
	dataEndpoint  = "https://analyticsdata.googleapis.com/v1beta"
	adminEndpoint = "https://analyticsadmin.googleapis.com/v1beta"
)

func doJSON(ctx context.Context, method, url string, body any, out any) error {
	transport, err := auth.HTTPClient(ctx)
	if err != nil {
		return err
	}
	client := &http.Client{Transport: transport}

	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reqBody = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reqBody)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("GA4 API error %s: %s", resp.Status, string(data))
	}
	return json.Unmarshal(data, out)
}

type accountSummariesResponse struct {
	AccountSummaries []struct {
		Account           string `json:"account"`
		DisplayName       string `json:"displayName"`
		PropertySummaries []struct {
			Property    string `json:"property"`
			DisplayName string `json:"displayName"`
		} `json:"propertySummaries"`
	} `json:"accountSummaries"`
	NextPageToken string `json:"nextPageToken,omitempty"`
}

type AccountSummary struct {
	Account           string            `json:"account"`
	DisplayName       string            `json:"display_name"`
	PropertySummaries []PropertySummary `json:"property_summaries"`
}

type PropertySummary struct {
	Property    string `json:"property"`
	DisplayName string `json:"display_name"`
}

type ListAccountSummariesArgs struct {
	config.AccountArg
	NameContains string `json:"name_contains,omitempty" jsonschema:"case-insensitive: keep only accounts or properties whose display name contains this"`
}

// ListAccountSummaries lists every GA4 account + property this account
// can access. name_contains filters by display name (an account is kept
// if it or any of its properties matches).
func ListAccountSummaries(ctx context.Context, args ListAccountSummariesArgs) (any, error) {
	var resp accountSummariesResponse
	if err := doJSON(ctx, http.MethodGet, adminEndpoint+"/accountSummaries", nil, &resp); err != nil {
		return nil, fmt.Errorf("ga4 list_account_summaries: %w", err)
	}
	needle := strings.ToLower(strings.TrimSpace(args.NameContains))
	out := make([]AccountSummary, 0, len(resp.AccountSummaries))
	for _, s := range resp.AccountSummaries {
		props := make([]PropertySummary, 0, len(s.PropertySummaries))
		for _, p := range s.PropertySummaries {
			if needle != "" && !strings.Contains(strings.ToLower(p.DisplayName), needle) &&
				!strings.Contains(strings.ToLower(s.DisplayName), needle) {
				continue
			}
			props = append(props, PropertySummary{Property: p.Property, DisplayName: p.DisplayName})
		}
		if needle != "" && len(props) == 0 && !strings.Contains(strings.ToLower(s.DisplayName), needle) {
			continue
		}
		out = append(out, AccountSummary{Account: s.Account, DisplayName: s.DisplayName, PropertySummaries: props})
	}
	// Wrapped in an object, not returned as a bare array: some MCP clients
	// validate CallToolResult.structuredContent against the wire-level
	// expectation that it's a JSON object ("record"), not an array — a
	// bare-array Out here produced "expected record, received array" on a
	// real client (Claude Code) even though this SDK's own docs say an
	// unset output schema (Out=any) should skip validation. Confirmed via
	// live testing 2026-08-14.
	return map[string]any{"accounts": out}, nil
}

func normalizeProperty(propertyID string) string {
	if strings.HasPrefix(propertyID, "properties/") {
		return propertyID
	}
	return "properties/" + propertyID
}

type dateRange struct {
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
	Name      string `json:"name,omitempty"`
}

type dimensionSpec struct {
	Name string `json:"name"`
}

type metricSpec struct {
	Name string `json:"name"`
}

type runReportRequestBody struct {
	Dimensions         []dimensionSpec  `json:"dimensions"`
	Metrics            []metricSpec     `json:"metrics"`
	DateRanges         []dateRange      `json:"dateRanges,omitempty"`
	DimensionFilter    map[string]any   `json:"dimensionFilter,omitempty"`
	MetricFilter       map[string]any   `json:"metricFilter,omitempty"`
	OrderBys           []map[string]any `json:"orderBys,omitempty"`
	MetricAggregations []string         `json:"metricAggregations,omitempty"`
	Offset             string           `json:"offset,omitempty"`
	Limit              string           `json:"limit,omitempty"`
	KeepEmptyRows      bool             `json:"keepEmptyRows,omitempty"`
}

type reportValue struct {
	Value string `json:"value"`
}

type reportRow struct {
	DimensionValues []reportValue `json:"dimensionValues"`
	MetricValues    []reportValue `json:"metricValues"`
}

type runReportResponseBody struct {
	DimensionHeaders []struct {
		Name string `json:"name"`
	} `json:"dimensionHeaders"`
	MetricHeaders []struct {
		Name string `json:"name"`
	} `json:"metricHeaders"`
	Rows     []reportRow `json:"rows"`
	RowCount int         `json:"rowCount"`
}

type ReportRow struct {
	Dimensions []string `json:"dimensions"`
	Metrics    []string `json:"metrics"`
}

type ReportResult struct {
	DimensionHeaders []string    `json:"dimension_headers"`
	MetricHeaders    []string    `json:"metric_headers"`
	Rows             []ReportRow `json:"rows"`
	RowCount         int         `json:"row_count,omitempty"`
}

func toReportResult(resp runReportResponseBody, includeRowCount bool) ReportResult {
	dimHeaders := make([]string, len(resp.DimensionHeaders))
	for i, h := range resp.DimensionHeaders {
		dimHeaders[i] = h.Name
	}
	metricHeaders := make([]string, len(resp.MetricHeaders))
	for i, h := range resp.MetricHeaders {
		metricHeaders[i] = h.Name
	}
	rows := make([]ReportRow, len(resp.Rows))
	for i, r := range resp.Rows {
		dims := make([]string, len(r.DimensionValues))
		for j, v := range r.DimensionValues {
			dims[j] = v.Value
		}
		metrics := make([]string, len(r.MetricValues))
		for j, v := range r.MetricValues {
			metrics[j] = v.Value
		}
		rows[i] = ReportRow{Dimensions: dims, Metrics: metrics}
	}
	result := ReportResult{DimensionHeaders: dimHeaders, MetricHeaders: metricHeaders, Rows: rows}
	if includeRowCount {
		result.RowCount = resp.RowCount
	}
	return result
}

// GA4DateRange is one named date range. Supplying two or more in
// RunReportArgs.DateRanges produces a comparison report (GA4 adds a
// "dateRange" dimension to every row).
type GA4DateRange struct {
	StartDate string `json:"start_date" jsonschema:"YYYY-MM-DD or a relative form like 28daysAgo"`
	EndDate   string `json:"end_date" jsonschema:"YYYY-MM-DD or 'today' / 'yesterday'"`
	Name      string `json:"name,omitempty"`
}

type RunReportArgs struct {
	config.AccountArg
	config.ViewArg
	PropertyID string   `json:"property_id" jsonschema:"like \"123456789\" (no \"properties/\" prefix needed)"`
	Dimensions []string `json:"dimensions" jsonschema:"GA4 dimension API names, e.g. [\"date\", \"country\", \"pagePath\"]; ga4_get_metadata lists the valid names"`
	Metrics    []string `json:"metrics" jsonschema:"GA4 metric API names, e.g. [\"activeUsers\", \"sessions\", \"screenPageViews\"]"`
	StartDate  string   `json:"start_date,omitempty" jsonschema:"defaults to 28daysAgo; ignored when range or date_ranges is set"`
	EndDate    string   `json:"end_date,omitempty" jsonschema:"defaults to today; ignored when range or date_ranges is set"`
	Range      string   `json:"range,omitempty" jsonschema:"a friendly window instead of start/end: last_7_days, last_28_days, last_30_days, last_90_days, last_month, this_month, last_quarter, ytd, yesterday, or YYYY-MM-DD..YYYY-MM-DD"`
	CompareTo  string   `json:"compare_to,omitempty" jsonschema:"add a second period ('previous', or another range spec); GA4 tags each row with a 'dateRange' dimension ('date_range_0' current, 'date_range_1' previous)"`
	RowLimit   int      `json:"row_limit,omitempty" jsonschema:"defaults to 100"`

	DateRanges         []GA4DateRange   `json:"date_ranges,omitempty" jsonschema:"two or more explicit ranges for a comparison report (alternative to range + compare_to)"`
	DimensionFilter    map[string]any   `json:"dimension_filter,omitempty" jsonschema:"a GA4 FilterExpression on dimensions, e.g. {\"filter\":{\"fieldName\":\"country\",\"stringFilter\":{\"value\":\"Brazil\"}}} or {\"andGroup\":{\"expressions\":[...]}}"`
	MetricFilter       map[string]any   `json:"metric_filter,omitempty" jsonschema:"a GA4 FilterExpression on metrics (numeric/betweenFilter)"`
	OrderBys           []map[string]any `json:"order_bys,omitempty" jsonschema:"GA4 OrderBy objects, e.g. [{\"metric\":{\"metricName\":\"sessions\"},\"desc\":true}]"`
	MetricAggregations []string         `json:"metric_aggregations,omitempty" jsonschema:"any of TOTAL, MINIMUM, MAXIMUM, COUNT"`
	Offset             int64            `json:"offset,omitempty" jsonschema:"zero-based row offset for paging"`
	KeepEmptyRows      bool             `json:"keep_empty_rows,omitempty" jsonschema:"include rows whose every metric is zero (default: drop them)"`
}

// RunReport runs a GA4 report. Beyond the basic dimensions/metrics/dates
// it passes GA4's FilterExpression, OrderBy and aggregation objects
// straight through, so a caller that knows the Data API can use its full
// power; see
// https://developers.google.com/analytics/devguides/reporting/data/v1/rest/v1beta/properties/runReport
func RunReport(ctx context.Context, args RunReportArgs) (any, error) {
	ranges, err := reportDateRanges(args)
	if err != nil {
		return nil, fmt.Errorf("ga4 run_report: %w", err)
	}
	body := runReportRequestBody{
		Dimensions:         toDimensionSpecs(args.Dimensions),
		Metrics:            toMetricSpecs(args.Metrics),
		DateRanges:         ranges,
		DimensionFilter:    args.DimensionFilter,
		MetricFilter:       args.MetricFilter,
		OrderBys:           args.OrderBys,
		MetricAggregations: args.MetricAggregations,
		KeepEmptyRows:      args.KeepEmptyRows,
	}
	rowLimit := args.RowLimit
	if rowLimit == 0 {
		rowLimit = 100
	}
	body.Limit = fmt.Sprintf("%d", rowLimit)
	if args.Offset > 0 {
		body.Offset = fmt.Sprintf("%d", args.Offset)
	}

	var resp runReportResponseBody
	url := fmt.Sprintf("%s/%s:runReport", dataEndpoint, normalizeProperty(args.PropertyID))
	if err := doJSON(ctx, http.MethodPost, url, body, &resp); err != nil {
		return nil, fmt.Errorf("ga4 run_report: %w", err)
	}
	return toReportResult(resp, true), nil
}

// reportDateRanges builds the request's dateRanges from the tool
// arguments, in precedence order: explicit date_ranges; range (+
// compare_to); start/end; the defaults.
func reportDateRanges(args RunReportArgs) ([]dateRange, error) {
	if len(args.DateRanges) > 0 {
		return resolveDateRanges(args.DateRanges, "", ""), nil
	}
	if args.Range != "" {
		cur, err := daterange.Resolve(args.Range)
		if err != nil {
			return nil, err
		}
		ranges := []dateRange{{StartDate: cur.Start, EndDate: cur.End}}
		if args.CompareTo != "" {
			var prev daterange.Range
			if args.CompareTo == "previous" || args.CompareTo == "prev" {
				prev = cur.Previous()
			} else if prev, err = daterange.Resolve(args.CompareTo); err != nil {
				return nil, err
			}
			ranges = append(ranges, dateRange{StartDate: prev.Start, EndDate: prev.End})
		}
		return ranges, nil
	}
	return resolveDateRanges(nil, args.StartDate, args.EndDate), nil
}

// resolveDateRanges turns the tool arguments into the request's
// dateRanges: the explicit list if given, otherwise a single range from
// start/end with the documented defaults.
func resolveDateRanges(ranges []GA4DateRange, start, end string) []dateRange {
	if len(ranges) > 0 {
		out := make([]dateRange, len(ranges))
		for i, r := range ranges {
			out[i] = dateRange(r) // same fields; struct tags differ but are irrelevant to a conversion
		}
		return out
	}
	if start == "" {
		start = "28daysAgo"
	}
	if end == "" {
		end = "today"
	}
	return []dateRange{{StartDate: start, EndDate: end}}
}

type GetMetadataArgs struct {
	config.AccountArg
	PropertyID string `json:"property_id" jsonschema:"like \"123456789\"; the metadata is property-specific (it includes that property's custom dimensions and metrics)"`
}

// GetMetadata returns the dimensions and metrics that are valid for a
// property — their API names, UI names, descriptions and categories,
// including any custom definitions. Use it to discover exact field names
// before calling run_report.
func GetMetadata(ctx context.Context, args GetMetadataArgs) (any, error) {
	var resp map[string]any
	url := fmt.Sprintf("%s/%s/metadata", dataEndpoint, normalizeProperty(args.PropertyID))
	if err := doJSON(ctx, http.MethodGet, url, nil, &resp); err != nil {
		return nil, fmt.Errorf("ga4 get_metadata: %w", err)
	}
	return resp, nil
}

type RunPivotReportArgs struct {
	config.AccountArg
	PropertyID      string           `json:"property_id" jsonschema:"like \"123456789\""`
	Dimensions      []string         `json:"dimensions" jsonschema:"GA4 dimension API names to break the pivot down by"`
	Metrics         []string         `json:"metrics" jsonschema:"GA4 metric API names to aggregate"`
	Pivots          []map[string]any `json:"pivots" jsonschema:"GA4 Pivot objects, e.g. [{\"fieldNames\":[\"country\"],\"limit\":10},{\"fieldNames\":[\"deviceCategory\"],\"limit\":3}]"`
	StartDate       string           `json:"start_date,omitempty" jsonschema:"defaults to 28daysAgo"`
	EndDate         string           `json:"end_date,omitempty" jsonschema:"defaults to today"`
	DimensionFilter map[string]any   `json:"dimension_filter,omitempty" jsonschema:"a GA4 FilterExpression"`
}

type runPivotReportRequestBody struct {
	Dimensions      []dimensionSpec  `json:"dimensions"`
	Metrics         []metricSpec     `json:"metrics"`
	DateRanges      []dateRange      `json:"dateRanges"`
	Pivots          []map[string]any `json:"pivots"`
	DimensionFilter map[string]any   `json:"dimensionFilter,omitempty"`
}

// RunPivotReport runs a GA4 pivot report (crosstab-style output, e.g.
// device category across the top, country down the side). The response
// is returned as-is; its shape (pivotHeaders, rows, aggregates) differs
// from run_report's.
func RunPivotReport(ctx context.Context, args RunPivotReportArgs) (any, error) {
	if len(args.Pivots) == 0 {
		return nil, fmt.Errorf("ga4 run_pivot_report: at least one pivot is required")
	}
	body := runPivotReportRequestBody{
		Dimensions:      toDimensionSpecs(args.Dimensions),
		Metrics:         toMetricSpecs(args.Metrics),
		DateRanges:      resolveDateRanges(nil, args.StartDate, args.EndDate),
		Pivots:          args.Pivots,
		DimensionFilter: args.DimensionFilter,
	}
	var resp map[string]any
	url := fmt.Sprintf("%s/%s:runPivotReport", dataEndpoint, normalizeProperty(args.PropertyID))
	if err := doJSON(ctx, http.MethodPost, url, body, &resp); err != nil {
		return nil, fmt.Errorf("ga4 run_pivot_report: %w", err)
	}
	return resp, nil
}

type RunRealtimeReportArgs struct {
	config.AccountArg
	PropertyID string   `json:"property_id" jsonschema:"like \"123456789\""`
	Dimensions []string `json:"dimensions" jsonschema:"realtime dimension API names, e.g. [\"country\", \"unifiedScreenName\"]"`
	Metrics    []string `json:"metrics" jsonschema:"realtime metric API names, e.g. [\"activeUsers\"]"`
}

// RunRealtimeReport runs a GA4 realtime report (active users right now).
func RunRealtimeReport(ctx context.Context, args RunRealtimeReportArgs) (any, error) {
	body := runReportRequestBody{
		Dimensions: toDimensionSpecs(args.Dimensions),
		Metrics:    toMetricSpecs(args.Metrics),
	}

	var resp runReportResponseBody
	url := fmt.Sprintf("%s/%s:runRealtimeReport", dataEndpoint, normalizeProperty(args.PropertyID))
	if err := doJSON(ctx, http.MethodPost, url, body, &resp); err != nil {
		return nil, fmt.Errorf("ga4 run_realtime_report: %w", err)
	}
	return toReportResult(resp, false), nil
}

func toDimensionSpecs(names []string) []dimensionSpec {
	out := make([]dimensionSpec, len(names))
	for i, n := range names {
		out[i] = dimensionSpec{Name: n}
	}
	return out
}

func toMetricSpecs(names []string) []metricSpec {
	out := make([]metricSpec, len(names))
	for i, n := range names {
		out[i] = metricSpec{Name: n}
	}
	return out
}
