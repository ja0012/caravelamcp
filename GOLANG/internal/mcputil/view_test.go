package mcputil

import (
	"encoding/json"
	"testing"
)

func mkRows(n int) []any {
	rows := make([]any, n)
	for i := range rows {
		rows[i] = map[string]any{"q": "k", "clicks": i, "impr": i * 10, "extra": "noise"}
	}
	return rows
}

func TestShapeFieldsProjection(t *testing.T) {
	in := map[string]any{
		"rows":      mkRows(3),
		"row_count": 3,
		"agg":       "byProperty",
	}
	got := shapeOutput(in, []string{"rows.q", "rows.clicks", "row_count"}, false)
	b, _ := json.Marshal(got)
	want := `{"row_count":3,"rows":[{"clicks":0,"q":"k"},{"clicks":1,"q":"k"},{"clicks":2,"q":"k"}]}`
	if string(b) != want {
		t.Errorf("projection:\n got %s\nwant %s", b, want)
	}
}

func TestShapeSummaryCap(t *testing.T) {
	in := map[string]any{"rows": mkRows(25), "row_count": 25}
	got := shapeOutput(in, nil, true).(map[string]any)
	if len(got["rows"].([]any)) != summaryCap {
		t.Errorf("rows not capped: %d", len(got["rows"].([]any)))
	}
	tr, _ := got["truncated"].([]string)
	if len(tr) != 1 || tr[0] != "rows" {
		t.Errorf("truncated = %v", got["truncated"])
	}
}

func TestShapeNoop(t *testing.T) {
	in := map[string]any{"a": 1}
	if got := shapeOutput(in, nil, false); !jsonEqual(got, in) {
		t.Errorf("no selection should be a no-op, got %v", got)
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
