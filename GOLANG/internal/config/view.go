package config

// ViewArg is embedded in the argument struct of a tool that can return a
// large list or report, so the caller can trim the response without a
// second call. mcputil applies it after the service function returns.
//
//   - fields: keep only these dot paths. A bare name keeps that top-level
//     key; "rows.clicks" keeps only "clicks" inside each element of the
//     "rows" array (or inside the "rows" object). Unlisted top-level keys
//     are dropped.
//   - view "summary": cap every array in the result at 10 elements and
//     add "truncated" listing the keys that were shortened. "full" (the
//     default) returns everything.
//
// The two combine: fields first, then the summary cap.
type ViewArg struct {
	Fields []string `json:"fields,omitempty" jsonschema:"return only these dot-path fields, e.g. [\"rows.keys\", \"rows.clicks\", \"row_count\"]"`
	View   string   `json:"view,omitempty" jsonschema:"'summary' caps every array at 10 items; 'full' (default) returns everything"`
}

// ViewSelection reports the requested projection. The unusual method
// name keeps it from colliding with a plain "Fields"/"View" field on an
// argument struct.
func (v ViewArg) ViewSelection() (fields []string, summary bool) {
	return v.Fields, v.View == "summary"
}
