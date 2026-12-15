// Package trends provides Google Trends tools. Google publishes no
// Trends API in any language; there is no OAuth and no key.
//
// NOTE: this is the most fragile package in the project. It speaks two
// undocumented protocols that Google can change without notice — the
// trending_now feed has already been rewritten once, after Google
// retired the old dailytrends JSON endpoint (commit cbb0ed8).
//
//  1. trending_now reads the public trends.google.com/trending RSS
//     feed. No auth, no cookies, a stable-ish XML shape. Low risk.
//  2. interest_over_time and related_queries drive the private
//     trends.google.com/trends/api/* endpoints, the same ones the
//     Python `pytrends` library scrapes — this package reimplements
//     that protocol by hand because pytrends has no Go port. The
//     sequence is: GET trends.google.com for an NID cookie; POST
//     /api/explore for per-widget tokens (it MUST be POST — a GET here
//     draws a persistent HTTP 429 that looks like an IP block but is
//     not); then a GET per widget (multiline, relatedsearches) with the
//     token. Every response body is prefixed with XSSI-protection
//     garbage before the JSON — the observed prefix is `)]}'` WITHOUT a
//     trailing comma, so stripXSSIPrefix scans for the first '{' or '['
//     rather than matching a fixed string. When debugging, compare
//     against pytrends/request.py before assuming a bug here.
//
// Hardening (see cache.go): transient failures (429, 5xx) are retried
// with a short backoff, HTTP errors are reported with a guess at the
// cause, and FetchRelated / FetchTimeline cache their result on disk per
// UTC day so the research_* tools do not hammer the endpoint.
package trends

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	trendsHL = "pt-BR"
	trendsTZ = 180 // minutes offset; the value pytrends sends for hl=pt-BR
)

// stripXSSIPrefix removes the anti-JSON-hijacking garbage Google prepends
// to every trends.google.com/trends/api/* response body before the actual
// JSON. The exact prefix is NOT the commonly-cited ")]}'," (observed in
// practice: ")]}'" with no trailing comma, followed by a newline, on the
// /explore endpoint at least) — trimming a fixed string is fragile, so
// instead find the first '{' or '[' and slice from there.
func stripXSSIPrefix(body string) string {
	idx := strings.IndexAny(body, "{[")
	if idx < 0 {
		return body
	}
	return body[idx:]
}

func newClient() (*http.Client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &http.Client{Jar: jar}, nil
}

func primeCookies(ctx context.Context, client *http.Client, geo string) error {
	// URL shape (trailing slash before the query string) matches pytrends'
	// GetGoogleCookie exactly, on the theory that Google's abuse detection
	// may fingerprint on request shape, not just rate — see doJSON's doc
	// comment for the sibling finding on the /api/explore verb.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://trends.google.com/trends/explore/?geo="+url.QueryEscape(geo), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return nil
}

func getJSON(ctx context.Context, client *http.Client, rawURL string, out any) error {
	return doJSON(ctx, client, http.MethodGet, rawURL, out)
}

// doJSON matches pytrends' _get_data: the /api/explore ("tokens") call is
// sent as a POST (still with all parameters in the URL query string, empty
// body — that's what pytrends' TrendReq.POST_METHOD does via the requests
// library), while every widgetdata call (multiline, relatedsearches) is a
// GET. Getting this verb wrong was the proximate cause of a 429 that GET
// alone didn't reproduce during manual pytrends comparison testing on
// 2026-08-14.
func doJSON(ctx context.Context, client *http.Client, method, rawURL string, out any) error {
	// Retry a transient failure (429 or 5xx) a couple of times with a
	// growing pause. The request body is always nil here, so re-issuing is
	// safe. A 4xx other than 429 is not retried — it means the protocol
	// shape was rejected, which will not fix itself.
	var lastStatus int
	var lastBody string
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 2 * time.Second):
			}
		}

		req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0")

		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		data, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return readErr
		}

		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			lastStatus, lastBody = resp.StatusCode, string(data)
			continue
		}
		if resp.StatusCode >= 300 {
			return classifyHTTPError(resp.StatusCode, string(data))
		}
		return json.Unmarshal([]byte(stripXSSIPrefix(string(data))), out)
	}
	return classifyHTTPError(lastStatus, lastBody)
}

type comparisonItem struct {
	Keyword string `json:"keyword"`
	Geo     string `json:"geo"`
	Time    string `json:"time"`
}

type exploreRequest struct {
	ComparisonItem []comparisonItem `json:"comparisonItem"`
	Category       int              `json:"category"`
	Property       string           `json:"property"`
}

type exploreWidget struct {
	ID      string          `json:"id"`
	Token   string          `json:"token"`
	Request json.RawMessage `json:"request"`
}

type exploreResponse struct {
	Widgets []exploreWidget `json:"widgets"`
}

// explore calls the /explore endpoint and returns the per-widget tokens
// needed for follow-up calls, keyed by widget id (e.g. "TIMESERIES",
// "RELATED_QUERIES").
func explore(ctx context.Context, client *http.Client, keywords []string, timeframe, geo string) (map[string]exploreWidget, error) {
	items := make([]comparisonItem, len(keywords))
	for i, kw := range keywords {
		items[i] = comparisonItem{Keyword: kw, Geo: geo, Time: timeframe}
	}
	reqBody, err := json.Marshal(exploreRequest{ComparisonItem: items, Category: 0, Property: ""})
	if err != nil {
		return nil, err
	}

	q := url.Values{}
	q.Set("hl", trendsHL)
	q.Set("tz", strconv.Itoa(trendsTZ))
	q.Set("req", string(reqBody))
	explURL := "https://trends.google.com/trends/api/explore?" + q.Encode()

	var resp exploreResponse
	if err := doJSON(ctx, client, http.MethodPost, explURL, &resp); err != nil {
		return nil, fmt.Errorf("explore: %w", err)
	}

	byID := make(map[string]exploreWidget, len(resp.Widgets))
	for _, w := range resp.Widgets {
		byID[w.ID] = w
	}
	return byID, nil
}

func widgetDataURL(base string, widget exploreWidget) string {
	q := url.Values{}
	q.Set("req", string(widget.Request))
	q.Set("token", widget.Token)
	q.Set("tz", strconv.Itoa(trendsTZ))
	return base + "?" + q.Encode()
}

type InterestOverTimeArgs struct {
	Keywords  []string `json:"keywords" jsonschema:"up to 5 keywords"`
	Timeframe string   `json:"timeframe,omitempty" jsonschema:"defaults to 'today 12-m'"`
	Geo       string   `json:"geo,omitempty" jsonschema:"defaults to 'BR'"`
}

type timelinePoint struct {
	FormattedTime     string `json:"formattedTime"`
	Value             []int  `json:"value"`
	FormattedAxisTime string `json:"formattedAxisTime,omitempty"`
}

type multilineResponse struct {
	Default struct {
		TimelineData []timelinePoint `json:"timelineData"`
	} `json:"default"`
}

// TimelineRow is one time bucket: its label and the interest value
// (0-100) for each requested keyword, keyed by the keyword.
type TimelineRow struct {
	Date   string         `json:"date"`
	Values map[string]int `json:"values"`
}

// FetchTimeline is the typed core behind InterestOverTime, also used by
// the research_* tools. Up to 5 keywords; results cached per (keywords,
// timeframe, geo, UTC day). Empty timeframe/geo default to
// "today 12-m"/"BR".
func FetchTimeline(ctx context.Context, keywords []string, timeframe, geo string) ([]TimelineRow, error) {
	if timeframe == "" {
		timeframe = "today 12-m"
	}
	if geo == "" {
		geo = "BR"
	}
	if len(keywords) > 5 {
		keywords = keywords[:5]
	}

	key := cacheKey(append([]string{"timeline", timeframe, geo}, keywords...)...)
	var cached []TimelineRow
	if cacheLoad(key, &cached) {
		return cached, nil
	}

	client, err := newClient()
	if err != nil {
		return nil, err
	}
	if err := primeCookies(ctx, client, geo); err != nil {
		return nil, fmt.Errorf("trends interest_over_time: priming cookies: %w", err)
	}

	widgets, err := explore(ctx, client, keywords, timeframe, geo)
	if err != nil {
		return nil, fmt.Errorf("trends interest_over_time: %w", err)
	}
	widget, ok := widgets["TIMESERIES"]
	if !ok {
		return []TimelineRow{}, nil
	}

	var data multilineResponse
	if err := getJSON(ctx, client, widgetDataURL("https://trends.google.com/trends/api/widgetdata/multiline", widget), &data); err != nil {
		return nil, fmt.Errorf("trends interest_over_time: fetching timeline: %w", err)
	}

	rows := make([]TimelineRow, 0, len(data.Default.TimelineData))
	for _, point := range data.Default.TimelineData {
		row := TimelineRow{Date: point.FormattedTime, Values: map[string]int{}}
		for i, kw := range keywords {
			if i < len(point.Value) {
				row.Values[kw] = point.Value[i]
			}
		}
		rows = append(rows, row)
	}
	cacheStore(key, rows)
	return rows, nil
}

// InterestOverTime returns interest scores (0-100) over time for up to 5 keywords.
func InterestOverTime(ctx context.Context, args InterestOverTimeArgs) (any, error) {
	rows, err := FetchTimeline(ctx, args.Keywords, args.Timeframe, args.Geo)
	if err != nil {
		return nil, err
	}
	// Keep the historical wire shape: one flat object per row, keyword
	// values inlined next to "date".
	out := make([]map[string]any, len(rows))
	for i, r := range rows {
		m := map[string]any{"date": r.Date}
		for kw, v := range r.Values {
			m[kw] = v
		}
		out[i] = m
	}
	return map[string]any{"rows": out}, nil
}

type RelatedQueriesArgs struct {
	Keyword   string `json:"keyword" jsonschema:"the seed search term to find related queries for"`
	Timeframe string `json:"timeframe,omitempty" jsonschema:"defaults to 'today 12-m'"`
	Geo       string `json:"geo,omitempty" jsonschema:"defaults to 'BR'"`
}

// RankedKeyword is one related-search entry: the query text and its
// relative score (0-100 for the "top" list; a growth percentage, or the
// sentinel for "breakout", for the "rising" list).
type RankedKeyword struct {
	Query string `json:"query"`
	Value int    `json:"value"`
}

// Related holds the two lists related_queries returns.
type Related struct {
	Top    []RankedKeyword `json:"top"`
	Rising []RankedKeyword `json:"rising"`
}

type relatedSearchesResponse struct {
	Default struct {
		RankedList []struct {
			RankedKeyword []RankedKeyword `json:"rankedKeyword"`
		} `json:"rankedList"`
	} `json:"default"`
}

// FetchRelated is the typed core behind RelatedQueries, also used by the
// research_* tools. Results are cached per (keyword, timeframe, geo, UTC
// day); see cache.go. Empty timeframe/geo default to "today 12-m"/"BR".
func FetchRelated(ctx context.Context, keyword, timeframe, geo string) (*Related, error) {
	if timeframe == "" {
		timeframe = "today 12-m"
	}
	if geo == "" {
		geo = "BR"
	}

	key := cacheKey("related", keyword, timeframe, geo)
	var cached Related
	if cacheLoad(key, &cached) {
		return &cached, nil
	}

	client, err := newClient()
	if err != nil {
		return nil, err
	}
	if err := primeCookies(ctx, client, geo); err != nil {
		return nil, fmt.Errorf("trends related_queries: priming cookies: %w", err)
	}

	widgets, err := explore(ctx, client, []string{keyword}, timeframe, geo)
	if err != nil {
		return nil, fmt.Errorf("trends related_queries: %w", err)
	}
	widget, ok := widgets["RELATED_QUERIES"]
	if !ok {
		return &Related{Top: []RankedKeyword{}, Rising: []RankedKeyword{}}, nil
	}

	var data relatedSearchesResponse
	if err := getJSON(ctx, client, widgetDataURL("https://trends.google.com/trends/api/widgetdata/relatedsearches", widget), &data); err != nil {
		return nil, fmt.Errorf("trends related_queries: fetching related searches: %w", err)
	}

	// rankedList[0] is "top", rankedList[1] is "rising" — same order pytrends relies on.
	out := &Related{Top: []RankedKeyword{}, Rising: []RankedKeyword{}}
	if len(data.Default.RankedList) > 0 {
		out.Top = data.Default.RankedList[0].RankedKeyword
	}
	if len(data.Default.RankedList) > 1 {
		out.Rising = data.Default.RankedList[1].RankedKeyword
	}
	cacheStore(key, out)
	return out, nil
}

// RelatedQueries returns rising and top related search queries for a keyword.
func RelatedQueries(ctx context.Context, args RelatedQueriesArgs) (any, error) {
	r, err := FetchRelated(ctx, args.Keyword, args.Timeframe, args.Geo)
	if err != nil {
		return nil, err
	}
	return map[string]any{"top": r.Top, "rising": r.Rising}, nil
}

// --- trending_now: public RSS feed, no cookies/tokens needed ---

type rssFeed struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Title         string        `xml:"title"`
	ApproxTraffic string        `xml:"approx_traffic"`
	NewsItems     []rssNewsItem `xml:"news_item"`
}

type rssNewsItem struct {
	Title string `xml:"news_item_title"`
}

type TrendingNowArgs struct {
	Geo string `json:"geo,omitempty" jsonschema:"defaults to 'BR'"`
	HL  string `json:"hl,omitempty" jsonschema:"defaults to 'pt-BR'"`
}

type TrendingEntry struct {
	Query         string   `json:"query"`
	ApproxTraffic string   `json:"approx_traffic"`
	RelatedNews   []string `json:"related_news"`
}

// TrendingNow returns today's trending searches for a country, via the
// trends.google.com/trending RSS feed.
func TrendingNow(ctx context.Context, args TrendingNowArgs) (any, error) {
	geo := args.Geo
	if geo == "" {
		geo = "BR"
	}
	hl := args.HL
	if hl == "" {
		hl = "pt-BR"
	}

	q := url.Values{}
	q.Set("geo", strings.ToUpper(geo))
	q.Set("hl", hl)
	reqURL := "https://trends.google.com/trending/rss?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("trends trending_now: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("trends trending_now: API error %s: %s", resp.Status, string(data))
	}

	var feed rssFeed
	if err := xml.Unmarshal(data, &feed); err != nil {
		return nil, fmt.Errorf("trends trending_now: parsing RSS: %w", err)
	}

	trending := make([]TrendingEntry, 0, len(feed.Channel.Items))
	for _, item := range feed.Channel.Items {
		news := make([]string, 0, len(item.NewsItems))
		for _, n := range item.NewsItems {
			if n.Title != "" {
				news = append(news, n.Title)
			}
		}
		trending = append(trending, TrendingEntry{
			Query:         item.Title,
			ApproxTraffic: item.ApproxTraffic,
			RelatedNews:   news,
		})
	}
	return map[string]any{"trending": trending}, nil
}
