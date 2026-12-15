// Package content composes Search Console, Gemini and a web-page fetcher
// into tools for improving pages that already exist: a content brief from
// competitor pages, a keyword-cannibalization report, and internal-link
// suggestions. Like package research it adds no new API scope — every
// call underneath is one the server already makes, plus plain outbound
// HTTP to fetch competitor HTML (see internal/webpage).
package content

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"caravelamcp/internal/config"
	"caravelamcp/internal/services/gemini"
	"caravelamcp/internal/services/gsc"
	"caravelamcp/internal/webpage"
)

// --- content_brief ---

type BriefArgs struct {
	TargetKeyword  string   `json:"target_keyword" jsonschema:"the keyword the new article should target"`
	CompetitorURLs []string `json:"competitor_urls,omitempty" jsonschema:"up to 5 competing article URLs to analyse; omit to brief from the keyword alone"`
	Model          string   `json:"model,omitempty" jsonschema:"Gemini model; default gemini-2.0-flash"`
}

type competitorSummary struct {
	URL       string   `json:"url"`
	Title     string   `json:"title,omitempty"`
	WordCount int      `json:"word_count,omitempty"`
	H2        []string `json:"h2,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// Brief builds a content brief for a target keyword. It fetches the
// competitor URLs, summarises each (title, length, H2 outline) and asks
// Gemini for a title, meta description, target length, outline, entities
// to cover and questions to answer. Without a Gemini key it returns the
// competitor analysis alone.
func Brief(ctx context.Context, args BriefArgs) (any, error) {
	if strings.TrimSpace(args.TargetKeyword) == "" {
		return nil, fmt.Errorf("content brief: target_keyword is required")
	}

	var comps []competitorSummary
	var totalWords, counted int
	var promptParts []string
	for _, u := range clip(args.CompetitorURLs, 5) {
		page, err := webpage.Fetch(ctx, u)
		if err != nil {
			comps = append(comps, competitorSummary{URL: u, Error: err.Error()})
			continue
		}
		cs := competitorSummary{URL: u, Title: page.Title, WordCount: page.WordCount, H2: clip(page.H2, 30)}
		comps = append(comps, cs)
		totalWords += page.WordCount
		counted++

		body := page.Text
		if len(body) > 2000 {
			body = body[:2000]
		}
		promptParts = append(promptParts, fmt.Sprintf(
			"URL: %s\nTITLE: %s\nWORDS: %d\nH2: %s\nEXCERPT: %s",
			u, page.Title, page.WordCount, strings.Join(cs.H2, " | "), body))
	}

	avgWords := 0
	if counted > 0 {
		avgWords = totalWords / counted
	}

	result := map[string]any{
		"target_keyword": args.TargetKeyword,
		"competitors":    comps,
		"avg_word_count": avgWords,
	}

	prompt := fmt.Sprintf(
		"You are an SEO content strategist. Produce a content brief for an article "+
			"targeting the keyword %q. Match the language of the keyword. Include: "+
			"3 title options; a meta description (<=155 chars); a target word count; "+
			"a recommended H2/H3 outline; key entities and subtopics to cover; and "+
			"questions the article should answer. Base it on the competing articles "+
			"below.\n\nKEYWORD: %s\n\nCOMPETITORS:\n%s",
		args.TargetKeyword, args.TargetKeyword, strings.Join(promptParts, "\n\n---\n\n"))

	text, err := gemini.Generate(ctx, prompt, args.Model)
	if err != nil {
		result["brief"] = ""
		result["note"] = "Gemini unavailable (" + err.Error() + "); returning the competitor analysis only"
		return result, nil
	}
	result["brief"] = text
	return result, nil
}

// --- content_cannibalization ---

type CannibalizationArgs struct {
	config.AccountArg
	SiteURL        string `json:"site_url" jsonschema:"the Search Console property URL"`
	Days           int    `json:"days,omitempty" jsonschema:"lookback window in days; default 90"`
	MinImpressions int64  `json:"min_impressions,omitempty" jsonschema:"minimum impressions for a (query,page) pair to count; default 10"`
}

type cannibalPage struct {
	Page        string  `json:"page"`
	Clicks      int64   `json:"clicks"`
	Impressions int64   `json:"impressions"`
	Position    float64 `json:"position"`
}

type cannibalGroup struct {
	Query            string         `json:"query"`
	TotalClicks      int64          `json:"total_clicks"`
	TotalImpressions int64          `json:"total_impressions"`
	Pages            []cannibalPage `json:"pages"`
	Severity         string         `json:"severity"`
	Recommendation   string         `json:"recommendation"`
}

// Cannibalization finds queries for which more than one page of the site
// earns meaningful Search Console impressions — a sign the pages compete
// with each other. Rows come from a single (query, page) report.
func Cannibalization(ctx context.Context, args CannibalizationArgs) (any, error) {
	if args.SiteURL == "" {
		return nil, fmt.Errorf("content cannibalization: site_url is required")
	}
	days := orDefault(args.Days, 90)
	minImpr := int64OrDefault(args.MinImpressions, 10)

	start, end := window(days)
	resp, err := gsc.QueryAnalytics(ctx, gsc.SearchAnalyticsArgs{
		AccountArg: args.AccountArg,
		SiteArg:    gsc.SiteArg{SiteURL: args.SiteURL},
		StartDate:  start,
		EndDate:    end,
		Dimensions: []string{"query", "page"},
		RowLimit:   25000,
	})
	if err != nil {
		return nil, fmt.Errorf("content cannibalization: %w", err)
	}

	byQuery := map[string][]cannibalPage{}
	for _, row := range resp.Rows {
		if len(row.Keys) < 2 || int64(row.Impressions) < minImpr {
			continue
		}
		byQuery[row.Keys[0]] = append(byQuery[row.Keys[0]], cannibalPage{
			Page:        row.Keys[1],
			Clicks:      int64(row.Clicks),
			Impressions: int64(row.Impressions),
			Position:    round2(row.Position),
		})
	}

	var groups []cannibalGroup
	for query, pages := range byQuery {
		if len(pages) < 2 {
			continue
		}
		sort.Slice(pages, func(i, j int) bool {
			if pages[i].Clicks != pages[j].Clicks {
				return pages[i].Clicks > pages[j].Clicks
			}
			return pages[i].Impressions > pages[j].Impressions
		})
		g := cannibalGroup{Query: query, Pages: pages}
		for _, p := range pages {
			g.TotalClicks += p.Clicks
			g.TotalImpressions += p.Impressions
		}
		// "high" when the runner-up is within striking distance of the
		// leader — the split is real, not a long tail.
		lead := pages[0]
		second := pages[1]
		if g.TotalClicks > 0 && float64(lead.Clicks) < 0.6*float64(g.TotalClicks) {
			g.Severity = "high"
		} else if second.Impressions*3 >= lead.Impressions {
			g.Severity = "high"
		} else {
			g.Severity = "low"
		}
		g.Recommendation = fmt.Sprintf(
			"the strongest page is %s (#%.1f); consolidate the others into it, "+
				"or de-optimise them for this query", lead.Page, lead.Position)
		groups = append(groups, g)
	}

	sort.Slice(groups, func(i, j int) bool {
		return groups[i].TotalImpressions > groups[j].TotalImpressions
	})
	if groups == nil {
		groups = []cannibalGroup{}
	}
	return map[string]any{
		"cannibalization": groups,
		"window":          map[string]string{"start": start, "end": end},
	}, nil
}

// --- content_internal_links ---

type InternalLinksArgs struct {
	config.AccountArg
	SiteURL       string `json:"site_url" jsonschema:"the Search Console property URL"`
	TargetPageURL string `json:"target_page_url" jsonschema:"the page you want more internal links pointing to"`
	Days          int    `json:"days,omitempty" jsonschema:"lookback window in days; default 90"`
	Model         string `json:"model,omitempty" jsonschema:"Gemini model for the relevance pass; default gemini-2.0-flash"`
}

type linkSuggestion struct {
	SourcePage     string   `json:"source_page"`
	SharedTerms    []string `json:"shared_terms"`
	SourceTopQuery string   `json:"source_top_query"`
	Score          int      `json:"score"`
}

// InternalLinks suggests pages of the site that should link to a target
// page, based on Search Console query overlap: a page ranking for queries
// that share vocabulary with the target's queries is topically adjacent
// and a natural internal-link source. When a Gemini key is present it is
// asked to filter the shortlist for genuine relevance.
func InternalLinks(ctx context.Context, args InternalLinksArgs) (any, error) {
	if args.SiteURL == "" || args.TargetPageURL == "" {
		return nil, fmt.Errorf("content internal_links: site_url and target_page_url are required")
	}
	days := orDefault(args.Days, 90)
	start, end := window(days)

	resp, err := gsc.QueryAnalytics(ctx, gsc.SearchAnalyticsArgs{
		AccountArg: args.AccountArg,
		SiteArg:    gsc.SiteArg{SiteURL: args.SiteURL},
		StartDate:  start,
		EndDate:    end,
		Dimensions: []string{"query", "page"},
		RowLimit:   25000,
	})
	if err != nil {
		return nil, fmt.Errorf("content internal_links: %w", err)
	}

	type pq struct {
		query string
		impr  int64
	}
	pageQueries := map[string][]pq{}
	for _, row := range resp.Rows {
		if len(row.Keys) < 2 || row.Impressions < 1 {
			continue
		}
		page := row.Keys[1]
		pageQueries[page] = append(pageQueries[page], pq{row.Keys[0], int64(row.Impressions)})
	}

	targetQ := pageQueries[args.TargetPageURL]
	if len(targetQ) == 0 {
		return nil, fmt.Errorf(
			"content internal_links: %s has no Search Console query data in the last %d days",
			args.TargetPageURL, days)
	}
	sort.Slice(targetQ, func(i, j int) bool { return targetQ[i].impr > targetQ[j].impr })

	targetTerms := map[string]bool{}
	targetQueryList := []string{}
	for _, q := range clip(targetQ, 25) {
		targetQueryList = append(targetQueryList, q.query)
		for _, t := range terms(q.query) {
			targetTerms[t] = true
		}
	}

	var suggestions []linkSuggestion
	for page, qs := range pageQueries {
		if page == args.TargetPageURL {
			continue
		}
		sort.Slice(qs, func(i, j int) bool { return qs[i].impr > qs[j].impr })
		shared := map[string]bool{}
		for _, q := range qs {
			for _, t := range terms(q.query) {
				if targetTerms[t] {
					shared[t] = true
				}
			}
		}
		if len(shared) < 2 {
			continue
		}
		suggestions = append(suggestions, linkSuggestion{
			SourcePage:     page,
			SharedTerms:    keys(shared),
			SourceTopQuery: qs[0].query,
			Score:          len(shared),
		})
	}
	sort.Slice(suggestions, func(i, j int) bool { return suggestions[i].Score > suggestions[j].Score })
	if len(suggestions) > 20 {
		suggestions = suggestions[:20]
	}
	if suggestions == nil {
		suggestions = []linkSuggestion{}
	}

	result := map[string]any{
		"target_page":    args.TargetPageURL,
		"target_queries": targetQueryList,
		"suggestions":    suggestions,
		"window":         map[string]string{"start": start, "end": end},
	}

	// Optional Gemini relevance pass — keep it advisory, never fatal.
	if len(suggestions) > 0 {
		var lines []string
		for i, s := range suggestions {
			lines = append(lines, fmt.Sprintf("%d. %s — ranks for %q (shared: %s)",
				i+1, s.SourcePage, s.SourceTopQuery, strings.Join(s.SharedTerms, ", ")))
		}
		prompt := fmt.Sprintf(
			"A target page ranks for these search queries:\n%s\n\n"+
				"Candidate pages to link FROM (into the target) are listed below. "+
				"For each, say in one short line whether an internal link to the target "+
				"would make editorial sense and why. Keep the numbering.\n\n%s",
			strings.Join(targetQueryList, "\n"), strings.Join(lines, "\n"))
		if text, err := gemini.Generate(ctx, prompt, args.Model); err == nil {
			result["relevance_notes"] = text
		}
	}
	return result, nil
}

// --- helpers ---

var stopwords = map[string]bool{
	"a": true, "o": true, "os": true, "as": true, "de": true, "do": true, "da": true,
	"dos": true, "das": true, "e": true, "em": true, "no": true, "na": true, "para": true,
	"com": true, "que": true, "por": true, "um": true, "uma": true, "the": true, "of": true,
	"and": true, "to": true, "in": true, "for": true, "on": true, "is": true, "how": true,
	"what": true, "com.br": true, "www": true, "https": true, "http": true,
}

// terms splits a query into lowercased words longer than two characters,
// minus stopwords — the unit of topical overlap.
func terms(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r == '-' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' ||
			r >= 'à' && r <= 'ÿ')
	}) {
		if len(w) > 2 && !stopwords[w] {
			out = append(out, w)
		}
	}
	return out
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func window(days int) (start, end string) {
	e := time.Now().AddDate(0, 0, -3) // Search Console data lags ~2 days
	s := e.AddDate(0, 0, -days)
	return s.Format("2006-01-02"), e.Format("2006-01-02")
}

func clip[T any](s []T, n int) []T {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func orDefault(v, def int) int {
	if v == 0 {
		return def
	}
	return v
}

func int64OrDefault(v, def int64) int64 {
	if v == 0 {
		return def
	}
	return v
}

func round2(f float64) float64 { return float64(int(f*100+0.5)) / 100 }
