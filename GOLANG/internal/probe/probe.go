// Package probe runs one or two read-only operations against each Google
// and Bing service caravelamcp uses, against the live APIs, with the
// real configuration. It is the shared core behind
// caravelamcp-smoketest(1) (which adds Gmail checks and prints a table)
// and the caravelamcp_status tool's probe=true mode.
//
// Checks() covers only the families the caravelamcp binary itself
// carries — Gmail and Drive live in their own binaries, so their checks
// stay in cmd/smoketest to keep those packages out of caravelamcp.
package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"caravelamcp/internal/services/bwt"
	"caravelamcp/internal/services/ga4"
	"caravelamcp/internal/services/gbp"
	"caravelamcp/internal/services/gcal"
	"caravelamcp/internal/services/gsc"
	"caravelamcp/internal/services/gtm"
	"caravelamcp/internal/services/pagespeed"
	"caravelamcp/internal/services/trends"
	"caravelamcp/internal/services/youtube"
)

// Check is one probe: a service+name label, an optional timeout override
// (0 = the 45s default), and the read-only call to make.
type Check struct {
	Service string
	Name    string
	Timeout time.Duration
	Fn      func(context.Context) (any, error)
}

// Result is the outcome of running a Check.
type Result struct {
	Service  string        `json:"service"`
	Name     string        `json:"name"`
	Status   string        `json:"status"` // OK | FAIL | SKIP
	Detail   string        `json:"detail"`
	Duration time.Duration `json:"-"`
}

// Skip is returned by a Check.Fn to report the check could not run
// because a prerequisite was missing (e.g. no property to query).
func Skip(why string) error { return fmt.Errorf("probe: skip: %s", why) }

// transient matches errors worth one retry: network flakiness and
// server-side 5xx / rate limiting, none of which mean a config or code
// fault.
var transient = regexp.MustCompile(`(?i)TLS handshake timeout|timeout awaiting|connection reset|EOF|no such host|deadline exceeded|error 429|error 50[0234]|RATE_LIMIT|UPSTREAM`)

// Run executes checks whose "<service> <name>" contains filter (empty
// filter runs all), retrying a transient failure once, and returns the
// results in order.
func Run(checks []Check, filter string) []Result {
	var out []Result
	for _, c := range checks {
		if filter != "" && !strings.Contains(c.Service+" "+c.Name, filter) {
			continue
		}
		out = append(out, run1(c))
	}
	return out
}

func run1(c Check) Result {
	timeout := c.Timeout
	if timeout == 0 {
		timeout = 45 * time.Second
	}
	var (
		v   any
		err error
		dur time.Duration
	)
	for attempt := 1; attempt <= 2; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		start := time.Now()
		v, err = c.Fn(ctx)
		dur = time.Since(start)
		cancel()
		if err == nil || !transient.MatchString(err.Error()) {
			break
		}
		if attempt == 1 {
			time.Sleep(2 * time.Second)
		}
	}

	r := Result{Service: c.Service, Name: c.Name, Duration: dur}
	switch {
	case err == nil:
		r.Status, r.Detail = "OK", Summarize(v)
	case strings.Contains(err.Error(), "probe: skip"):
		r.Status = "SKIP"
		r.Detail = strings.TrimPrefix(err.Error(), "probe: skip: ")
	default:
		r.Status, r.Detail = "FAIL", oneline(err.Error(), 140)
	}
	return r
}

// Checks lists the caravelamcp-family probes. Chained checks (GSC, GA4)
// reuse an id from an earlier list call, so order matters within a
// service.
func Checks() []Check {
	var firstSite, firstProperty, firstBingSite string

	return []Check{
		{"gsc", "list_sites", 0, func(ctx context.Context) (any, error) {
			out, err := gsc.ListSites(ctx, gsc.ListSitesArgs{})
			if err == nil {
				firstSite = DigString(out, "siteEntry", "0", "siteUrl")
			}
			return out, err
		}},
		{"gsc", "search_analytics", 0, func(ctx context.Context) (any, error) {
			if firstSite == "" {
				return nil, Skip("no Search Console property to query")
			}
			end := time.Now().AddDate(0, 0, -3).Format("2006-01-02")
			start := time.Now().AddDate(0, 0, -10).Format("2006-01-02")
			return gsc.SearchAnalytics(ctx, gsc.SearchAnalyticsArgs{
				SiteArg:    gsc.SiteArg{SiteURL: firstSite},
				StartDate:  start,
				EndDate:    end,
				Dimensions: []string{"query"}, RowLimit: 5,
			})
		}},

		{"ga4", "list_account_summaries", 0, func(ctx context.Context) (any, error) {
			out, err := ga4.ListAccountSummaries(ctx, ga4.ListAccountSummariesArgs{})
			if err == nil {
				firstProperty = FindProperty(out)
			}
			return out, err
		}},
		{"ga4", "run_report", 0, func(ctx context.Context) (any, error) {
			if firstProperty == "" {
				return nil, Skip("no GA4 property to query")
			}
			id := strings.TrimPrefix(firstProperty, "properties/")
			return ga4.RunReport(ctx, ga4.RunReportArgs{
				PropertyID: id,
				Dimensions: []string{"date"}, Metrics: []string{"activeUsers"},
				StartDate: "7daysAgo", EndDate: "yesterday", RowLimit: 5,
			})
		}},
		{"ga4", "run_realtime_report", 0, func(ctx context.Context) (any, error) {
			if firstProperty == "" {
				return nil, Skip("no GA4 property to query")
			}
			id := strings.TrimPrefix(firstProperty, "properties/")
			return ga4.RunRealtimeReport(ctx, ga4.RunRealtimeReportArgs{
				PropertyID: id, Metrics: []string{"activeUsers"},
			})
		}},

		{"gtm", "list_accounts", 0, func(ctx context.Context) (any, error) {
			return gtm.ListAccounts(ctx, gtm.ListAccountsArgs{})
		}},

		{"gbp", "list_accounts", 0, func(ctx context.Context) (any, error) {
			return gbp.ListAccounts(ctx, gbp.ListAccountsArgs{})
		}},

		{"gcal", "list_calendars", 0, func(ctx context.Context) (any, error) {
			return gcal.ListCalendars(ctx, gcal.ListCalendarsArgs{})
		}},
		{"gcal", "list_events", 0, func(ctx context.Context) (any, error) {
			now := time.Now()
			return gcal.ListEvents(ctx, gcal.ListEventsArgs{
				CalendarID: "primary",
				TimeMin:    now.Format(time.RFC3339),
				TimeMax:    now.AddDate(0, 1, 0).Format(time.RFC3339),
				MaxResults: 5,
			})
		}},

		{"psi", "core_web_vitals", 90 * time.Second, func(ctx context.Context) (any, error) {
			return pagespeed.CoreWebVitals(ctx, pagespeed.CoreWebVitalsArgs{
				URL: "https://example.com/", Strategy: "mobile",
			})
		}},

		{"yt", "search_videos", 0, func(ctx context.Context) (any, error) {
			return youtube.SearchVideos(ctx, youtube.SearchVideosArgs{Query: "seo", MaxResults: 3})
		}},

		{"bwt", "list_sites", 0, func(ctx context.Context) (any, error) {
			out, err := bwt.ListSites(ctx, bwt.ListSitesArgs{})
			if err == nil {
				firstBingSite = FirstBingURL(out)
			}
			return out, err
		}},
		{"bwt", "get_query_stats", 0, func(ctx context.Context) (any, error) {
			if firstBingSite == "" {
				return nil, Skip("no verified Bing site to query")
			}
			return bwt.GetQueryStats(ctx, bwt.SiteArgs{SiteURL: firstBingSite})
		}},

		{"trends", "trending_now", 0, func(ctx context.Context) (any, error) {
			return trends.TrendingNow(ctx, trends.TrendingNowArgs{Geo: "BR"})
		}},
		{"trends", "interest_over_time", 0, func(ctx context.Context) (any, error) {
			return trends.InterestOverTime(ctx, trends.InterestOverTimeArgs{
				Keywords:  []string{"inteligência artificial", "marketing de conteúdo"},
				Timeframe: "today 3-m", Geo: "BR",
			})
		}},
		{"trends", "related_queries", 0, func(ctx context.Context) (any, error) {
			return trends.RelatedQueries(ctx, trends.RelatedQueriesArgs{
				Keyword: "seo", Timeframe: "today 3-m", Geo: "BR",
			})
		}},
	}
}

// --- result shaping / JSON walking helpers (shared with cmd/smoketest) ---

// Summarize renders a one-line description of a successful result: the
// top-level keys and the length of the first array found.
func Summarize(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "(ok)"
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		if len(b) > 60 {
			return string(b[:60]) + "…"
		}
		return string(b)
	}
	var parts []string
	for k, raw := range m {
		if s := strings.TrimSpace(string(raw)); strings.HasPrefix(s, "[") {
			var arr []json.RawMessage
			_ = json.Unmarshal(raw, &arr)
			parts = append(parts, fmt.Sprintf("%s[%d]", k, len(arr)))
		} else {
			parts = append(parts, k)
		}
	}
	return strings.Join(parts, " ")
}

var redactKey = regexp.MustCompile(`(?i)(key=)[A-Za-z0-9_\-]{10,}`)

func oneline(s string, max int) string {
	s = redactKey.ReplaceAllString(s, "${1}REDACTED")
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}

// DigString walks a JSON-ish value by keys and numeric indices, "" if
// the path does not resolve to a string.
func DigString(v any, path ...string) string {
	b, _ := json.Marshal(v)
	var cur any
	_ = json.Unmarshal(b, &cur)
	for _, p := range path {
		switch node := cur.(type) {
		case map[string]any:
			cur = node[p]
		case []any:
			var i int
			if _, err := fmt.Sscan(p, &i); err != nil || i < 0 || i >= len(node) {
				return ""
			}
			cur = node[i]
		default:
			return ""
		}
	}
	s, _ := cur.(string)
	return s
}

// FindProperty digs a "properties/NNN" name out of a GA4 account-summary
// response regardless of its exact shape.
func FindProperty(v any) string {
	b, _ := json.Marshal(v)
	var cur any
	_ = json.Unmarshal(b, &cur)
	var walk func(any) string
	walk = func(n any) string {
		switch node := n.(type) {
		case map[string]any:
			for k, child := range node {
				if s, ok := child.(string); ok && k == "property" && strings.HasPrefix(s, "properties/") {
					return s
				}
				if got := walk(child); got != "" {
					return got
				}
			}
		case []any:
			for _, child := range node {
				if got := walk(child); got != "" {
					return got
				}
			}
		case string:
			if strings.HasPrefix(node, "properties/") {
				return node
			}
		}
		return ""
	}
	return walk(cur)
}

// FirstBingURL pulls the first site URL out of a bwt.ListSites result.
func FirstBingURL(v any) string {
	for _, key := range []string{"Url", "url"} {
		if s := DigString(v, "sites", "0", key); s != "" {
			return s
		}
		if s := DigString(v, "d", "0", key); s != "" {
			return s
		}
	}
	return ""
}
