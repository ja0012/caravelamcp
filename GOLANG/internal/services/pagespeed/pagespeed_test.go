package pagespeed

import "testing"

func TestRateCategory(t *testing.T) {
	cases := map[string]string{
		"FAST":    "good",
		"AVERAGE": "needs-improvement",
		"SLOW":    "poor",
		"":        "",
	}
	for in, want := range cases {
		if got := rateCategory(in); got != want {
			t.Errorf("rateCategory(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExtractMetrics(t *testing.T) {
	experience := map[string]any{
		"metrics": map[string]any{
			"LARGEST_CONTENTFUL_PAINT_MS": map[string]any{
				"percentile": 2400.0, "category": "AVERAGE",
			},
			"CUMULATIVE_LAYOUT_SHIFT_SCORE": map[string]any{
				// CrUX reports CLS as the score x100.
				"percentile": 8.0, "category": "FAST",
			},
			"EXPERIMENTAL_TIME_TO_FIRST_BYTE": map[string]any{
				"percentile": 1347.0, "category": "SLOW",
			},
		},
	}
	got := extractMetrics(experience)

	lcp := got["lcp"].(map[string]any)
	if lcp["p75"] != 2400.0 || lcp["unit"] != "ms" || lcp["rating"] != "needs-improvement" {
		t.Errorf("lcp = %#v", lcp)
	}
	cls := got["cls"].(map[string]any)
	if cls["p75"] != 0.08 || cls["unit"] != "score" || cls["rating"] != "good" {
		t.Errorf("cls = %#v (want p75 0.08, unit score, rating good)", cls)
	}
	ttfb := got["ttfb"].(map[string]any)
	if ttfb["p75"] != 1347.0 || ttfb["unit"] != "ms" || ttfb["rating"] != "poor" {
		t.Errorf("ttfb = %#v", ttfb)
	}
	if _, ok := got["inp"]; ok {
		t.Error("a metric absent from the response must not appear in the output")
	}
}
