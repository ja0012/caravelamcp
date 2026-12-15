package ga4

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestNormalizeProperty(t *testing.T) {
	if got := normalizeProperty("123456789"); got != "properties/123456789" {
		t.Errorf("bare id: %q", got)
	}
	if got := normalizeProperty("properties/123456789"); got != "properties/123456789" {
		t.Errorf("already-qualified id should be unchanged: %q", got)
	}
}

func TestResolveDateRanges(t *testing.T) {
	t.Run("defaults when nothing given", func(t *testing.T) {
		got := resolveDateRanges(nil, "", "")
		want := []dateRange{{StartDate: "28daysAgo", EndDate: "today"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v", got)
		}
	})
	t.Run("partial start fills end", func(t *testing.T) {
		got := resolveDateRanges(nil, "2026-01-01", "")
		if got[0].StartDate != "2026-01-01" || got[0].EndDate != "today" {
			t.Errorf("got %v", got)
		}
	})
	t.Run("explicit list wins", func(t *testing.T) {
		got := resolveDateRanges([]GA4DateRange{
			{StartDate: "2026-01-01", EndDate: "2026-01-31", Name: "jan"},
			{StartDate: "2025-12-01", EndDate: "2025-12-31", Name: "dec"},
		}, "ignored", "ignored")
		if len(got) != 2 || got[0].Name != "jan" || got[1].StartDate != "2025-12-01" {
			t.Errorf("got %v", got)
		}
	})
}

func TestReportDateRangesPrecedence(t *testing.T) {
	t.Run("date_ranges beats range and start/end", func(t *testing.T) {
		got, err := reportDateRanges(RunReportArgs{
			DateRanges: []GA4DateRange{{StartDate: "2026-01-01", EndDate: "2026-01-31"}},
			Range:      "last_7_days",
			StartDate:  "2020-01-01",
		})
		if err != nil || len(got) != 1 || got[0].StartDate != "2026-01-01" {
			t.Errorf("got %v err %v", got, err)
		}
	})
	t.Run("start/end used when no range", func(t *testing.T) {
		got, err := reportDateRanges(RunReportArgs{StartDate: "2026-02-01", EndDate: "2026-02-05"})
		if err != nil || got[0].StartDate != "2026-02-01" || got[0].EndDate != "2026-02-05" {
			t.Errorf("got %v err %v", got, err)
		}
	})
	t.Run("range + compare_to yields two distinct windows", func(t *testing.T) {
		got, err := reportDateRanges(RunReportArgs{Range: "last_7_days", CompareTo: "previous"})
		if err != nil || len(got) != 2 {
			t.Fatalf("got %v err %v", got, err)
		}
		if got[0] == got[1] {
			t.Errorf("comparison windows should differ: %v", got)
		}
	})
	t.Run("bad range spec is an error", func(t *testing.T) {
		if _, err := reportDateRanges(RunReportArgs{Range: "not_a_window"}); err == nil {
			t.Error("want error for an unknown range")
		}
	})
}

func TestToReportResult(t *testing.T) {
	raw := `{
		"dimensionHeaders":[{"name":"country"}],
		"metricHeaders":[{"name":"activeUsers"}],
		"rows":[
			{"dimensionValues":[{"value":"Brazil"}],"metricValues":[{"value":"1097"}]},
			{"dimensionValues":[{"value":"Portugal"}],"metricValues":[{"value":"221"}]}
		],
		"rowCount":2
	}`
	var body runReportResponseBody
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}

	withCount := toReportResult(body, true)
	if withCount.RowCount != 2 {
		t.Errorf("row count = %d", withCount.RowCount)
	}
	if !reflect.DeepEqual(withCount.DimensionHeaders, []string{"country"}) ||
		!reflect.DeepEqual(withCount.MetricHeaders, []string{"activeUsers"}) {
		t.Errorf("headers flattened wrong: %+v", withCount)
	}
	if withCount.Rows[0].Dimensions[0] != "Brazil" || withCount.Rows[0].Metrics[0] != "1097" {
		t.Errorf("row 0 = %+v", withCount.Rows[0])
	}

	noCount := toReportResult(body, false)
	if noCount.RowCount != 0 {
		t.Errorf("realtime path must omit row count, got %d", noCount.RowCount)
	}
}

func TestToSpecs(t *testing.T) {
	if got := toDimensionSpecs([]string{"a", "b"}); got[0].Name != "a" || got[1].Name != "b" {
		t.Errorf("dims: %v", got)
	}
	if got := toMetricSpecs(nil); len(got) != 0 {
		t.Errorf("nil metrics -> empty slice, got %v", got)
	}
}
