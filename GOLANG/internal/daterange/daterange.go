// Package daterange resolves the friendly range spellings the Search
// Console and Analytics tools accept — "last_28_days", "last_quarter",
// "ytd" — into the explicit YYYY-MM-DD start and end those APIs want. An
// exact "YYYY-MM-DD..YYYY-MM-DD" or a lone "YYYY-MM-DD" passes through.
//
// All ranges end at today minus lagDays (Search Console data is
// incomplete for the last two to three days; Analytics is fresher but
// the same cutoff does no harm). "Previous" ranges — for a compare_to —
// are the equally long window immediately before.
package daterange

import (
	"fmt"
	"strings"
	"time"

	"caravelamcp/internal/apierr"
)

// lagDays is how far back the "recent edge" of every range sits, to skip
// Search Console's incomplete tail.
const lagDays = 3

// Range is a resolved [Start, End] window, both inclusive, YYYY-MM-DD.
type Range struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

func (r Range) days() int {
	s, _ := time.Parse("2006-01-02", r.Start)
	e, _ := time.Parse("2006-01-02", r.End)
	return int(e.Sub(s).Hours()/24) + 1
}

// Previous returns the window of the same length ending the day before
// this one starts — the natural "period B" for a comparison.
func (r Range) Previous() Range {
	s, _ := time.Parse("2006-01-02", r.Start)
	n := r.days()
	prevEnd := s.AddDate(0, 0, -1)
	prevStart := prevEnd.AddDate(0, 0, -(n - 1))
	return Range{prevStart.Format("2006-01-02"), prevEnd.Format("2006-01-02")}
}

var now = time.Now // overridable in tests

// Resolve turns a spec into a Range. Accepted specs:
//
//	last_7_days last_14_days last_28_days last_30_days last_90_days
//	last_month this_month last_quarter last_year ytd
//	yesterday today
//	2026-01-31                (that single day)
//	2026-01-01..2026-01-31    (an explicit range)
//
// The special spec "" is an error — a caller with no range should not
// call Resolve.
func Resolve(spec string) (Range, error) {
	spec = strings.TrimSpace(strings.ToLower(spec))
	if spec == "" {
		return Range{}, &apierr.Error{Code: apierr.CodeBadRequest, Message: "empty date range"}
	}

	if s, e, ok := strings.Cut(spec, ".."); ok {
		return Range{strings.TrimSpace(s), strings.TrimSpace(e)}, validate(strings.TrimSpace(s), strings.TrimSpace(e))
	}
	if isISODate(spec) {
		return Range{spec, spec}, nil
	}
	// Past the ISO-date and ".." cases, the spec is a keyword; the CLI
	// hyphenates flag values, so accept last-7-days for last_7_days.
	spec = strings.ReplaceAll(spec, "-", "_")

	today := now().UTC()
	end := today.AddDate(0, 0, -lagDays)
	iso := func(t time.Time) string { return t.Format("2006-01-02") }

	switch spec {
	case "today":
		return Range{iso(today), iso(today)}, nil
	case "yesterday":
		y := today.AddDate(0, 0, -1)
		return Range{iso(y), iso(y)}, nil
	case "last_7_days":
		return Range{iso(end.AddDate(0, 0, -6)), iso(end)}, nil
	case "last_14_days":
		return Range{iso(end.AddDate(0, 0, -13)), iso(end)}, nil
	case "last_28_days":
		return Range{iso(end.AddDate(0, 0, -27)), iso(end)}, nil
	case "last_30_days":
		return Range{iso(end.AddDate(0, 0, -29)), iso(end)}, nil
	case "last_90_days":
		return Range{iso(end.AddDate(0, 0, -89)), iso(end)}, nil
	case "this_month":
		start := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		return Range{iso(start), iso(end)}, nil
	case "last_month":
		firstThis := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		lastPrev := firstThis.AddDate(0, 0, -1)
		firstPrev := time.Date(lastPrev.Year(), lastPrev.Month(), 1, 0, 0, 0, 0, time.UTC)
		return Range{iso(firstPrev), iso(lastPrev)}, nil
	case "last_quarter":
		q := (int(today.Month()) - 1) / 3 // 0..3, current quarter
		firstThisQ := time.Date(today.Year(), time.Month(q*3+1), 1, 0, 0, 0, 0, time.UTC)
		lastPrevQ := firstThisQ.AddDate(0, 0, -1)
		firstPrevQ := lastPrevQ.AddDate(0, -2, 0)
		firstPrevQ = time.Date(firstPrevQ.Year(), firstPrevQ.Month(), 1, 0, 0, 0, 0, time.UTC)
		return Range{iso(firstPrevQ), iso(lastPrevQ)}, nil
	case "last_year":
		start := time.Date(today.Year()-1, 1, 1, 0, 0, 0, 0, time.UTC)
		e := time.Date(today.Year()-1, 12, 31, 0, 0, 0, 0, time.UTC)
		return Range{iso(start), iso(e)}, nil
	case "ytd":
		start := time.Date(today.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
		return Range{iso(start), iso(end)}, nil
	default:
		return Range{}, &apierr.Error{Code: apierr.CodeBadRequest,
			Message: fmt.Sprintf("unknown date range %q", spec)}
	}
}

func isISODate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func validate(s, e string) error {
	if !isISODate(s) || !isISODate(e) {
		return &apierr.Error{Code: apierr.CodeBadRequest,
			Message: fmt.Sprintf("range %q..%q is not YYYY-MM-DD..YYYY-MM-DD", s, e)}
	}
	return nil
}
