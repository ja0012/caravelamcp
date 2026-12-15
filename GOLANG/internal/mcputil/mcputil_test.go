package mcputil

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestObject(t *testing.T) {
	got := Object("messages", []int{1, 2})
	if len(got) != 1 {
		t.Fatalf("want single-key map, got %v", got)
	}
	b, _ := json.Marshal(got)
	if string(b) != `{"messages":[1,2]}` {
		t.Errorf("got %s", b)
	}
}

func TestPage(t *testing.T) {
	t.Run("with a next page", func(t *testing.T) {
		got := Page("files", []string{"a"}, "TOKEN")
		if got["has_more"] != true || got["next_page_token"] != "TOKEN" {
			t.Errorf("got %#v", got)
		}
	})
	t.Run("last page omits the token", func(t *testing.T) {
		got := Page("files", []string{"a"}, "")
		if got["has_more"] != false {
			t.Errorf("has_more should be false: %#v", got)
		}
		if _, ok := got["next_page_token"]; ok {
			t.Error("next_page_token must be absent on the last page")
		}
	})
}

func TestInvokeErrorPassthroughUnclassified(t *testing.T) {
	sentinel := errors.New("raw upstream text")
	_, err := invoke(context.Background(),
		func(context.Context, struct{}) (any, error) { return nil, sentinel },
		struct{}{}, "desc")
	if !errors.Is(err, sentinel) {
		t.Errorf("invoke should return the service error verbatim, got %v", err)
	}
}

type viewableArgs struct {
	Fields []string `json:"fields,omitempty"`
	View   string   `json:"view,omitempty"`
}

func (v viewableArgs) ViewSelection() (fields []string, summary bool) {
	return v.Fields, v.View == "summary"
}

func TestInvokeAppliesView(t *testing.T) {
	out, err := invoke(context.Background(),
		func(context.Context, viewableArgs) (any, error) {
			return map[string]any{"rows": []any{1, 2, 3}, "drop_me": "x"}, nil
		},
		viewableArgs{Fields: []string{"rows"}}, "desc")
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	if _, ok := m["drop_me"]; ok {
		t.Errorf("fields projection should have dropped unlisted keys: %#v", m)
	}
}
