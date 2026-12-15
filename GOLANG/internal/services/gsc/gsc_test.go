package gsc

import (
	"context"
	"encoding/json"
	"testing"

	"google.golang.org/api/webmasters/v3"

	"caravelamcp/internal/apierr"
	"caravelamcp/internal/daterange"
)

func TestNormalizeAnalytics(t *testing.T) {
	resp := &webmasters.SearchAnalyticsQueryResponse{
		ResponseAggregationType: "byProperty",
		Rows: []*webmasters.ApiDataRow{
			{Keys: []string{"buy shoes"}, Clicks: 12, Impressions: 340,
				Ctr: 0.21839080459770116, Position: 4.229885},
		},
	}
	got := NormalizeAnalytics(resp)
	if got.RowCount != 1 || got.ResponseAggregationType != "byProperty" {
		t.Fatalf("meta wrong: %+v", got)
	}
	r := got.Rows[0]
	if r.Clicks != 12 || r.Impressions != 340 {
		t.Errorf("counts not integral: %+v", r)
	}
	if r.CTR != 0.2184 || r.CTRPct != 21.84 || r.Position != 4.23 {
		t.Errorf("rounding wrong: ctr=%v ctr_pct=%v pos=%v", r.CTR, r.CTRPct, r.Position)
	}
}

func TestNormalizeAnalyticsEmpty(t *testing.T) {
	got := NormalizeAnalytics(&webmasters.SearchAnalyticsQueryResponse{})
	if got.RowCount != 0 || got.Rows == nil {
		t.Errorf("empty response should give an empty (non-nil) row slice: %+v", got)
	}
}

func TestPctChange(t *testing.T) {
	if got := pctChange(0, 5); got != nil {
		t.Errorf("division by zero base must be nil, got %v", got)
	}
	if got := pctChange(100, 150); got != 50.0 {
		t.Errorf("100->150 = %v, want 50", got)
	}
	if got := pctChange(200, 150); got != -25.0 {
		t.Errorf("200->150 = %v, want -25", got)
	}
}

func TestJoinComparison(t *testing.T) {
	cur := AnalyticsResult{RowCount: 2, Rows: []AnalyticsRow{
		{Keys: []string{"a"}, Clicks: 30, Impressions: 100, CTR: 0.3, Position: 2},
		{Keys: []string{"new"}, Clicks: 5, Impressions: 10, CTR: 0.5, Position: 1},
	}}
	prev := AnalyticsResult{RowCount: 1, Rows: []AnalyticsRow{
		{Keys: []string{"a"}, Clicks: 20, Impressions: 80, CTR: 0.25, Position: 3},
	}}
	out := joinComparison(cur, prev,
		daterange.Range{Start: "2026-01-01", End: "2026-01-07"},
		daterange.Range{Start: "2025-12-25", End: "2025-12-31"})

	b, _ := json.Marshal(out)
	var decoded struct {
		Rows []struct {
			Keys     []string       `json:"keys"`
			Previous *AnalyticsRow  `json:"previous"`
			Delta    map[string]any `json:"delta"`
		} `json:"rows"`
		CurrentWindow  map[string]string `json:"current_window"`
		PreviousWindow map[string]string `json:"previous_window"`
	}
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Rows[0].Previous == nil || decoded.Rows[0].Delta["clicks"].(float64) != 10 {
		t.Errorf("matched row: %+v", decoded.Rows[0])
	}
	if decoded.Rows[1].Previous != nil {
		t.Errorf("unmatched row should have no previous: %+v", decoded.Rows[1])
	}
	if decoded.Rows[1].Delta["note"] == nil {
		t.Errorf("unmatched row should carry a note: %+v", decoded.Rows[1].Delta)
	}
	if decoded.CurrentWindow["start"] != "2026-01-01" || decoded.PreviousWindow["end"] != "2025-12-31" {
		t.Errorf("windows not echoed: cur=%v prev=%v", decoded.CurrentWindow, decoded.PreviousWindow)
	}
}

func TestMatchSite(t *testing.T) {
	props := []string{
		"sc-domain:cliente-a.example.com",
		"https://cliente-b.example.com/",
		"sc-domain:cliente-b.example.com",
	}
	t.Run("unique substring", func(t *testing.T) {
		got, err := matchSite(props, "cliente-a")
		if err != nil || got != "sc-domain:cliente-a.example.com" {
			t.Errorf("got %q, %v", got, err)
		}
	})
	t.Run("case-insensitive", func(t *testing.T) {
		if got, err := matchSite(props, "CLIENTE-A"); err != nil || got == "" {
			t.Errorf("got %q, %v", got, err)
		}
	})
	t.Run("no match -> NOT_FOUND", func(t *testing.T) {
		_, err := matchSite(props, "zzz")
		var ae *apierr.Error
		if !asAPIErr(err, &ae) || ae.Code != apierr.CodeNotFound {
			t.Errorf("want NOT_FOUND, got %v", err)
		}
	})
	t.Run("ambiguous -> BAD_REQUEST", func(t *testing.T) {
		_, err := matchSite(props, "cliente-b")
		var ae *apierr.Error
		if !asAPIErr(err, &ae) || ae.Code != apierr.CodeBadRequest {
			t.Errorf("want BAD_REQUEST, got %v", err)
		}
	})
}

func TestSiteArgResolveShortCircuits(t *testing.T) {
	// site_url set: returned verbatim, no network.
	got, err := SiteArg{SiteURL: "sc-domain:x.com"}.Resolve(context.Background())
	if err != nil || got != "sc-domain:x.com" {
		t.Errorf("verbatim path: %q %v", got, err)
	}
	// neither set: BAD_REQUEST, no network.
	_, err = SiteArg{}.Resolve(context.Background())
	var ae *apierr.Error
	if !asAPIErr(err, &ae) || ae.Code != apierr.CodeBadRequest {
		t.Errorf("want BAD_REQUEST for missing site, got %v", err)
	}
}

// helpers

func asAPIErr(err error, target **apierr.Error) bool {
	if e, ok := err.(*apierr.Error); ok {
		*target = e
		return true
	}
	return false
}
