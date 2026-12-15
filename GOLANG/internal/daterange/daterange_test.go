package daterange

import (
	"testing"
	"time"
)

func TestResolve(t *testing.T) {
	now = func() time.Time { return time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC) }
	defer func() { now = time.Now }()

	cases := map[string]Range{
		"today":                  {"2026-09-06", "2026-09-06"},
		"yesterday":              {"2026-09-05", "2026-09-05"},
		"last_7_days":            {"2026-08-28", "2026-09-03"}, // end = today-3
		"last_28_days":           {"2026-08-07", "2026-09-03"},
		"this_month":             {"2026-09-01", "2026-09-03"},
		"last_month":             {"2026-08-01", "2026-08-31"},
		"last_quarter":           {"2026-04-01", "2026-06-30"},
		"last_year":              {"2025-01-01", "2025-12-31"},
		"ytd":                    {"2026-01-01", "2026-09-03"},
		"2026-01-15":             {"2026-01-15", "2026-01-15"},
		"2026-01-01..2026-01-31": {"2026-01-01", "2026-01-31"},
	}
	for spec, want := range cases {
		got, err := Resolve(spec)
		if err != nil {
			t.Errorf("Resolve(%q): %v", spec, err)
			continue
		}
		if got != want {
			t.Errorf("Resolve(%q) = %v, want %v", spec, got, want)
		}
	}

	if _, err := Resolve("nonsense"); err == nil {
		t.Error("Resolve(nonsense) should error")
	}
	if _, err := Resolve(""); err == nil {
		t.Error("Resolve(empty) should error")
	}
}

func TestPrevious(t *testing.T) {
	r := Range{"2026-08-07", "2026-09-03"} // 28 days
	prev := r.Previous()
	want := Range{"2026-07-10", "2026-08-06"}
	if prev != want {
		t.Errorf("Previous of %v = %v, want %v", r, prev, want)
	}
}
