// Package research composes the read-only Search Console, Trends and
// Gemini services into a few higher-level tools aimed at one job:
// deciding what to write about next. It adds no new API surface and no
// new OAuth scope — every call underneath is one the server already
// makes.
//
// research_topic_gaps finds Search Console queries close to ranking, or
// ranking well but under-clicked, and flags those that also appear as
// Trends rising terms. research_seasonality reports the month interest in
// a keyword peaks, from a 5-year Trends series. research_question_harvest
// expands a keyword into question phrasings via Trends related searches
// and Gemini — Google's "People also ask" has no API, so these are
// suggestions, not verified SERP data.
package research

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"caravelamcp/internal/config"
	"caravelamcp/internal/services/gemini"
	"caravelamcp/internal/services/gsc"
	"caravelamcp/internal/services/trends"
)

// --- research_topic_gaps ---

type TopicGapsArgs struct {
	config.AccountArg
	SiteURL        string   `json:"site_url" jsonschema:"the Search Console property URL"`
	SeedKeywords   []string `json:"seed_keywords,omitempty" jsonschema:"up to 5 seed terms; their Google Trends rising queries are used to flag trending gaps"`
	MinImpressions int64    `json:"min_impressions,omitempty" jsonschema:"ignore queries with fewer impressions in the window; default 30"`
	Days           int      `json:"days,omitempty" jsonschema:"Search Console lookback window in days; default 90"`
	Geo            string   `json:"geo,omitempty" jsonschema:"Trends geo for the seed cross-reference; default BR"`
}

type topicGap struct {
	Query       string  `json:"query"`
	Impressions int64   `json:"impressions"`
	Clicks      int64   `json:"clicks"`
	Position    float64 `json:"position"`
	CTR         float64 `json:"ctr"`
	Opportunity string  `json:"opportunity"`
	Trending    bool    `json:"trending"`
	Why         string  `json:"why"`
	score       float64
}

// expectedCTR is a rough aggregate organic click-through rate by integer
// position. Used only to spot queries ranking well but under-clicked
// (a title/meta-description problem, not a ranking one).
var expectedCTR = map[int]float64{
	1: 0.27, 2: 0.15, 3: 0.11, 4: 0.08, 5: 0.06,
	6: 0.045, 7: 0.035, 8: 0.03, 9: 0.025, 10: 0.022,
}

// TopicGaps finds article opportunities in a property's Search Console
// data: queries sitting on page two (a ranking push could reach page
// one) and queries ranking near the top but under-clicked (a snippet
// rewrite could win the clicks). Seed keywords, if given, mark gaps that
// also show up as Trends rising queries.
func TopicGaps(ctx context.Context, args TopicGapsArgs) (any, error) {
	if args.SiteURL == "" {
		return nil, fmt.Errorf("research topic_gaps: site_url is required")
	}
	minImpr := args.MinImpressions
	if minImpr == 0 {
		minImpr = 30
	}
	days := args.Days
	if days == 0 {
		days = 90
	}

	// Search Console data lags ~2 days; end the window before the gap.
	end := time.Now().AddDate(0, 0, -3)
	start := end.AddDate(0, 0, -days)
	resp, err := gsc.QueryAnalytics(ctx, gsc.SearchAnalyticsArgs{
		AccountArg: args.AccountArg,
		SiteArg:    gsc.SiteArg{SiteURL: args.SiteURL},
		StartDate:  start.Format("2006-01-02"),
		EndDate:    end.Format("2006-01-02"),
		Dimensions: []string{"query"},
		RowLimit:   25000,
	})
	if err != nil {
		return nil, fmt.Errorf("research topic_gaps: %w", err)
	}

	// Collect Trends rising terms for the seeds (best-effort — a Trends
	// failure must not sink the whole tool).
	rising := map[string]bool{}
	risingSample := []string{}
	for _, seed := range clip(args.SeedKeywords, 5) {
		r, err := trends.FetchRelated(ctx, seed, "today 12-m", firstNonEmpty(args.Geo, "BR"))
		if err != nil {
			continue
		}
		for _, rk := range r.Rising {
			q := strings.ToLower(strings.TrimSpace(rk.Query))
			if q != "" && !rising[q] {
				rising[q] = true
				risingSample = append(risingSample, rk.Query)
			}
		}
	}

	var gaps []topicGap
	for _, row := range resp.Rows {
		if len(row.Keys) == 0 || int64(row.Impressions) < minImpr {
			continue
		}
		query := row.Keys[0]
		pos := row.Position
		g := topicGap{
			Query:       query,
			Impressions: int64(row.Impressions),
			Clicks:      int64(row.Clicks),
			Position:    round2(pos),
			CTR:         round4(row.Ctr),
		}

		switch {
		case pos >= 8 && pos <= 30:
			g.Opportunity = "page_two"
			// Closer to the page-one break is a better bet.
			weight := 1.0 - (pos-8)/22.0
			g.score = float64(g.Impressions) * weight
			g.Why = fmt.Sprintf("ranks #%.1f with %d impressions — a push could reach page one", pos, g.Impressions)
		case pos <= 7:
			exp := expectedCTR[int(pos+0.5)]
			if exp > 0 && row.Ctr < 0.5*exp {
				g.Opportunity = "low_ctr"
				g.score = float64(g.Impressions) * 0.5
				g.Why = fmt.Sprintf("ranks #%.1f but CTR %.1f%% is well below the ~%.0f%% typical for that position — rewrite the title/description",
					pos, row.Ctr*100, exp*100)
			}
		}
		if g.Opportunity == "" {
			continue
		}

		lq := strings.ToLower(query)
		for term := range rising {
			if strings.Contains(lq, term) || strings.Contains(term, lq) {
				g.Trending = true
				g.score *= 1.5
				g.Why += "; also a Google Trends rising query"
				break
			}
		}
		gaps = append(gaps, g)
	}

	sort.Slice(gaps, func(i, j int) bool { return gaps[i].score > gaps[j].score })
	if len(gaps) > 40 {
		gaps = gaps[:40]
	}
	if gaps == nil {
		gaps = []topicGap{}
	}

	return map[string]any{
		"gaps":                 gaps,
		"window":               map[string]string{"start": start.Format("2006-01-02"), "end": end.Format("2006-01-02")},
		"trends_rising_sample": clip(risingSample, 25),
	}, nil
}

// --- research_seasonality ---

type SeasonalityArgs struct {
	Keywords []string `json:"keywords" jsonschema:"1-5 keywords"`
	Geo      string   `json:"geo,omitempty" jsonschema:"Trends geo; default BR"`
}

type seasonality struct {
	Keyword      string         `json:"keyword"`
	MonthlyIndex map[string]int `json:"monthly_index"`
	PeakMonths   []string       `json:"peak_months"`
	PublishBy    string         `json:"publish_by"`
	Note         string         `json:"note,omitempty"`
}

var monthNames = []string{"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December"}

// Seasonality reads a 5-year weekly Trends series for each keyword and
// reports which month(s) interest peaks in, plus the month to publish or
// refresh by (one month ahead of the peak).
func Seasonality(ctx context.Context, args SeasonalityArgs) (any, error) {
	kws := clip(args.Keywords, 5)
	if len(kws) == 0 {
		return nil, fmt.Errorf("research seasonality: at least one keyword is required")
	}
	rows, err := trends.FetchTimeline(ctx, kws, "today 5-y", firstNonEmpty(args.Geo, "BR"))
	if err != nil {
		return nil, fmt.Errorf("research seasonality: %w", err)
	}

	out := make([]seasonality, 0, len(kws))
	for _, kw := range kws {
		sum := [12]float64{}
		cnt := [12]int{}
		for _, r := range rows {
			m := monthOf(r.Date)
			if m < 0 {
				continue
			}
			sum[m] += float64(r.Values[kw])
			cnt[m]++
		}

		avg := [12]float64{}
		maxAvg := 0.0
		for i := 0; i < 12; i++ {
			if cnt[i] > 0 {
				avg[i] = sum[i] / float64(cnt[i])
			}
			if avg[i] > maxAvg {
				maxAvg = avg[i]
			}
		}

		s := seasonality{Keyword: kw, MonthlyIndex: map[string]int{}}
		if maxAvg == 0 {
			s.Note = "no interest data returned for this keyword/geo"
			out = append(out, s)
			continue
		}
		var peaks []int
		for i := 0; i < 12; i++ {
			idx := int(avg[i]/maxAvg*100 + 0.5)
			s.MonthlyIndex[monthNames[i][:3]] = idx
			if idx >= 90 {
				peaks = append(peaks, i)
			}
		}
		for _, p := range peaks {
			s.PeakMonths = append(s.PeakMonths, monthNames[p])
		}
		if len(peaks) > 0 {
			s.PublishBy = monthNames[(peaks[0]+11)%12] // the month before the first peak
		}
		out = append(out, s)
	}
	return map[string]any{"seasonality": out}, nil
}

// monthOf pulls a 0-based month index out of a Trends time label such as
// "Sep 1 – 7, 2024" or "Sep 2024" by scanning for a month name.
func monthOf(label string) int {
	l := strings.ToLower(label)
	for i, name := range monthNames {
		if strings.Contains(l, strings.ToLower(name[:3])) {
			return i
		}
	}
	return -1
}

// --- research_question_harvest ---

type QuestionHarvestArgs struct {
	Keyword string `json:"keyword" jsonschema:"the seed topic to harvest question phrasings around"`
	Geo     string `json:"geo,omitempty" jsonschema:"Trends geo; default BR"`
	Model   string `json:"model,omitempty" jsonschema:"Gemini model; default gemini-2.0-flash"`
}

// QuestionHarvest expands a keyword into question phrasings people might
// search. It pulls Trends related searches (top and rising) and asks
// Gemini to turn them into natural questions. There is no API for Google's
// "People also ask" box — the questions are model-generated suggestions.
func QuestionHarvest(ctx context.Context, args QuestionHarvestArgs) (any, error) {
	if strings.TrimSpace(args.Keyword) == "" {
		return nil, fmt.Errorf("research question_harvest: keyword is required")
	}
	rel, err := trends.FetchRelated(ctx, args.Keyword, "today 12-m", firstNonEmpty(args.Geo, "BR"))
	if err != nil {
		return nil, fmt.Errorf("research question_harvest: %w", err)
	}

	result := map[string]any{
		"keyword":        args.Keyword,
		"related_top":    rel.Top,
		"related_rising": rel.Rising,
	}

	terms := make([]string, 0, len(rel.Top)+len(rel.Rising))
	for _, k := range rel.Top {
		terms = append(terms, k.Query)
	}
	for _, k := range rel.Rising {
		terms = append(terms, k.Query)
	}

	prompt := fmt.Sprintf(
		"A keyword and a list of related Google searches are given below. "+
			"Write 15 to 25 natural-language questions a person might type into a "+
			"search engine around this topic. Match the language of the keyword. "+
			"Output one question per line, no numbering, no extra text.\n\n"+
			"KEYWORD: %s\nRELATED SEARCHES:\n%s",
		args.Keyword, strings.Join(terms, "\n"))

	text, err := gemini.Generate(ctx, prompt, args.Model)
	if err != nil {
		result["questions"] = []string{}
		result["note"] = "Gemini unavailable (" + err.Error() + "); returning Trends related searches only"
		return result, nil
	}

	var questions []string
	for _, ln := range strings.Split(text, "\n") {
		q := strings.TrimSpace(strings.TrimLeft(ln, "-*•0123456789. )"))
		if len(q) > 3 {
			questions = append(questions, q)
		}
	}
	result["questions"] = questions
	result["note"] = "questions are model-generated from Trends related searches — not verified SERP 'People also ask' data"
	return result, nil
}

// --- helpers ---

func clip[T any](s []T, n int) []T {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func round2(f float64) float64 { return float64(int(f*100+0.5)) / 100 }
func round4(f float64) float64 { return float64(int(f*10000+0.5)) / 10000 }
