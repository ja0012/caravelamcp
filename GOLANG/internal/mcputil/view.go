package mcputil

import (
	"encoding/json"
	"strings"
)

type viewSelector interface {
	ViewSelection() (fields []string, summary bool)
}

const summaryCap = 10

// shapeOutput applies a tool's ViewArg (fields projection, then the
// summary array cap) to its result. It works on the JSON form so it does
// not care whether the service returned a map or a struct. On any
// marshal/unmarshal error it returns the value untouched.
func shapeOutput(v any, fields []string, summary bool) any {
	if len(fields) == 0 && !summary {
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var root any
	if err := json.Unmarshal(b, &root); err != nil {
		return v
	}

	if len(fields) > 0 {
		root = project(root, fields)
	}
	if summary {
		if m, ok := root.(map[string]any); ok {
			var truncated []string
			for k, val := range m {
				if arr, ok := val.([]any); ok && len(arr) > summaryCap {
					m[k] = arr[:summaryCap]
					truncated = append(truncated, k)
				}
			}
			if len(truncated) > 0 {
				m["truncated"] = truncated
				m["note"] = "view=summary: arrays capped at 10; call again with view=full or fields=[...] for more"
			}
		}
	}
	return root
}

// project keeps only the requested dot paths. "a" keeps top-level key a;
// "a.b" keeps key b inside a (or inside each element of a, if a is an
// array).
func project(root any, fields []string) any {
	m, ok := root.(map[string]any)
	if !ok {
		return root
	}
	// Group requested sub-fields by their top-level key.
	sub := map[string][]string{}
	var order []string
	for _, f := range fields {
		head, tail, nested := strings.Cut(f, ".")
		if _, seen := sub[head]; !seen {
			order = append(order, head)
		}
		if nested {
			sub[head] = append(sub[head], tail)
		} else if sub[head] == nil {
			sub[head] = []string{}
		}
	}

	out := map[string]any{}
	for _, head := range order {
		val, present := m[head]
		if !present {
			continue
		}
		subFields := sub[head]
		if len(subFields) == 0 {
			out[head] = val
			continue
		}
		switch node := val.(type) {
		case []any:
			trimmed := make([]any, len(node))
			for i, el := range node {
				trimmed[i] = project(el, subFields)
			}
			out[head] = trimmed
		default:
			out[head] = project(node, subFields)
		}
	}
	return out
}
