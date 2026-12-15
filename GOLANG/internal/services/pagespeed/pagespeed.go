// Package pagespeed provides PageSpeed Insights tools: real-user Core
// Web Vitals from CrUX field data, and Lighthouse lab scores. Plain API
// key (PagespeedApiKey, falling back to GoogleApiKey); no OAuth.
//
// NOTE: the v5 runPagespeed endpoint runs a full Lighthouse audit
// server-side even when only the CrUX field data is wanted, so a call
// can take 10 to 30 seconds on a heavy page.
package pagespeed

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"caravelamcp/internal/config"
)

const endpoint = "https://www.googleapis.com/pagespeedonline/v5/runPagespeed"

var labMetrics = []string{
	"largest-contentful-paint",
	"cumulative-layout-shift",
	"interaction-to-next-paint",
	"first-contentful-paint",
	"total-blocking-time",
	"speed-index",
}

func run(ctx context.Context, targetURL, strategy string, categories []string) (map[string]any, error) {
	if config.PagespeedAPIKeyFor(config.AccountFromContext(ctx)) == "" {
		return nil, fmt.Errorf(
			"PAGESPEED_API_KEY (or GOOGLE_API_KEY) not set. Create one at " +
				"https://console.cloud.google.com/apis/credentials with the " +
				"PageSpeed Insights API enabled")
	}
	q := url.Values{}
	q.Set("url", targetURL)
	q.Set("key", config.PagespeedAPIKeyFor(config.AccountFromContext(ctx)))
	q.Set("strategy", strategy)
	for _, c := range categories {
		q.Add("category", c)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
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
		return nil, fmt.Errorf("HTTP %s from the PageSpeed Insights API: %s", resp.Status, string(data))
	}

	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

type CoreWebVitalsArgs struct {
	config.AccountArg
	URL      string `json:"url" jsonschema:"the full page URL to look up (https://...)"`
	Strategy string `json:"strategy,omitempty" jsonschema:"mobile or desktop; defaults to mobile"`
}

// CoreWebVitals returns real-user Core Web Vitals (CrUX field data) for a
// URL: LCP, INP, CLS, FCP, TTFB — both for the exact page and the whole
// origin.
func CoreWebVitals(ctx context.Context, args CoreWebVitalsArgs) (any, error) {
	strategy := args.Strategy
	if strategy == "" {
		strategy = "mobile"
	}
	data, err := run(ctx, args.URL, strategy, nil)
	if err != nil {
		return nil, fmt.Errorf("psi core_web_vitals: %w", err)
	}

	pageExperience, _ := data["loadingExperience"].(map[string]any)
	originExperience, _ := data["originLoadingExperience"].(map[string]any)
	id, _ := data["id"].(string)
	if id == "" {
		id = args.URL
	}

	return map[string]any{
		"url":                     id,
		"page_overall_category":   mapGet(pageExperience, "overall_category"),
		"page_metrics":            extractMetrics(pageExperience),
		"origin_overall_category": mapGet(originExperience, "overall_category"),
		"origin_metrics":          extractMetrics(originExperience),
	}, nil
}

// extractMetrics turns a CrUX loadingExperience block into readable,
// correctly scaled values. The CrUX API reports every field as
// "percentile", but it is the 75th-percentile value in different units:
// milliseconds for LCP/INP/FCP/TTFB, and CLS score x100 for layout shift.
// Rename the keys, divide CLS by 100, label the unit, and map the
// category to a plain rating.
func extractMetrics(experience map[string]any) map[string]any {
	metrics, _ := experience["metrics"].(map[string]any)
	out := map[string]any{}
	for cruxName, spec := range cwvMetrics {
		raw, ok := metrics[cruxName].(map[string]any)
		if !ok {
			continue
		}
		p75, _ := raw["percentile"].(float64)
		out[spec.key] = map[string]any{
			"p75":    p75 / spec.divisor,
			"unit":   spec.unit,
			"rating": rateCategory(raw["category"]),
		}
	}
	return out
}

func mapGet(m map[string]any, key string) any {
	if m == nil {
		return nil
	}
	return m[key]
}

// cwvMetrics maps a CrUX metric name to its output key, unit, and the
// divisor that converts its "percentile" field to the real p75 value.
var cwvMetrics = map[string]struct {
	key, unit string
	divisor   float64
}{
	"LARGEST_CONTENTFUL_PAINT_MS":     {"lcp", "ms", 1},
	"INTERACTION_TO_NEXT_PAINT":       {"inp", "ms", 1},
	"FIRST_CONTENTFUL_PAINT_MS":       {"fcp", "ms", 1},
	"EXPERIMENTAL_TIME_TO_FIRST_BYTE": {"ttfb", "ms", 1},
	"CUMULATIVE_LAYOUT_SHIFT_SCORE":   {"cls", "score", 100},
}

// rateCategory maps CrUX's FAST/AVERAGE/SLOW to the web.dev wording.
func rateCategory(v any) string {
	switch s, _ := v.(string); s {
	case "FAST":
		return "good"
	case "AVERAGE":
		return "needs-improvement"
	case "SLOW":
		return "poor"
	default:
		return strings.ToLower(fmt.Sprint(v))
	}
}

type LighthouseReportArgs struct {
	config.AccountArg
	URL        string   `json:"url" jsonschema:"the full page URL to audit (https://...)"`
	Strategy   string   `json:"strategy,omitempty" jsonschema:"mobile or desktop; defaults to mobile"`
	Categories []string `json:"categories,omitempty" jsonschema:"defaults to [performance, seo, accessibility, best-practices]"`
}

// LighthouseReport returns lab-data Lighthouse scores (performance, seo,
// accessibility, best-practices) plus the lab-measured Core Web Vitals
// audits.
func LighthouseReport(ctx context.Context, args LighthouseReportArgs) (any, error) {
	strategy := args.Strategy
	if strategy == "" {
		strategy = "mobile"
	}
	cats := args.Categories
	if len(cats) == 0 {
		cats = []string{"performance", "seo", "accessibility", "best-practices"}
	}
	data, err := run(ctx, args.URL, strategy, cats)
	if err != nil {
		return nil, fmt.Errorf("psi lighthouse_report: %w", err)
	}

	lighthouse, _ := data["lighthouseResult"].(map[string]any)
	audits, _ := lighthouse["audits"].(map[string]any)
	categoriesRaw, _ := lighthouse["categories"].(map[string]any)

	outCategories := map[string]any{}
	for key, raw := range categoriesRaw {
		v, _ := raw.(map[string]any)
		outCategories[key] = map[string]any{"score": v["score"], "title": v["title"]}
	}

	labVitals := map[string]any{}
	for _, key := range labMetrics {
		if raw, ok := audits[key]; ok {
			v, _ := raw.(map[string]any)
			labVitals[key] = map[string]any{"value": v["displayValue"], "score": v["score"]}
		}
	}

	return map[string]any{
		"url":                 args.URL,
		"categories":          outCategories,
		"core_web_vitals_lab": labVitals,
	}, nil
}
