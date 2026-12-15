// Package mcputil is the glue between the service packages and the two
// front-ends that expose them: the MCP server (mcp.AddTool) and the CLI
// (RunCLI). Register does both from one call; the service function stays
// a plain func(context.Context, Args) (any, error).
package mcputil

import (
	"context"
	"encoding/json"
	"reflect"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"caravelamcp/internal/apierr"
	"caravelamcp/internal/config"
)

// accountSelector is satisfied by any argument struct that embeds
// config.AccountArg. Register uses it to move a tool call's chosen
// account into the context before the service function runs.
type accountSelector interface {
	SelectedAccount() string
}

// withAccount threads a tool call's chosen account (from an embedded
// config.AccountArg) into the context.
func withAccount[Args any](ctx context.Context, args Args) context.Context {
	if sel, ok := any(args).(accountSelector); ok {
		if name := sel.SelectedAccount(); name != "" {
			return config.WithAccount(ctx, name)
		}
	}
	return ctx
}

// dryRunner is satisfied by an argument struct that embeds
// config.DryRunArg.
type dryRunner interface {
	DryRunRequested() bool
}

// invoke runs the service function with account threading and, if the
// argument struct asks for it, output shaping (fields / view). If the
// struct embeds config.DryRunArg and dry_run is set, it short-circuits
// with a preview and makes no call. The error is left unclassified —
// each front-end classifies it its own way.
func invoke[Args any](ctx context.Context, fn func(context.Context, Args) (any, error), args Args, desc string) (any, error) {
	if dr, ok := any(args).(dryRunner); ok && dr.DryRunRequested() {
		return map[string]any{
			"dry_run":   true,
			"would":     firstLine(desc),
			"args_echo": args,
		}, nil
	}
	out, err := fn(withAccount(ctx, args), args)
	if err != nil {
		return nil, err
	}
	if vs, ok := any(args).(viewSelector); ok {
		if fields, summary := vs.ViewSelection(); len(fields) > 0 || summary {
			out = shapeOutput(out, fields, summary)
		}
	}
	return out, nil
}

// entry is one tool as the CLI sees it.
type entry struct {
	name, desc string
	argsType   reflect.Type
	run        func(ctx context.Context, argsJSON []byte) (any, error)
}

// registry holds every registered tool, for the CLI. It fills as a side
// effect of Register, which cmd/<binary>/main.go always calls with a
// real server, so a binary that then dispatches to RunCLI has the full
// list.
var registry = map[string]*entry{}

// Register adds one tool to the MCP server AND to the CLI registry. The
// service function is a plain func(context.Context, Args) (any, error).
// A non-nil error is classified (apierr.Classify) and returned to the
// MCP client as an IsError result whose structuredContent is
// {"error": {code, message, retryable, hint}} — never a protocol error.
func Register[Args any](s *mcp.Server, name, desc string, fn func(context.Context, Args) (any, error)) {
	mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc},
		func(ctx context.Context, _ *mcp.CallToolRequest, args Args) (*mcp.CallToolResult, any, error) {
			out, err := invoke(ctx, fn, args, desc)
			if err != nil {
				e := apierr.Classify(err)
				return &mcp.CallToolResult{
					IsError:           true,
					StructuredContent: map[string]any{"error": e},
					Content:           []mcp.Content{&mcp.TextContent{Text: e.Error()}},
				}, nil, nil
			}
			return nil, out, nil
		})

	registry[name] = &entry{
		name: name, desc: desc,
		argsType: reflect.TypeOf(new(Args)).Elem(),
		run: func(ctx context.Context, argsJSON []byte) (any, error) {
			var a Args
			if len(argsJSON) > 0 {
				if err := json.Unmarshal(argsJSON, &a); err != nil {
					return nil, &apierr.Error{Code: apierr.CodeBadRequest, Message: err.Error()}
				}
			}
			return invoke(ctx, fn, a, desc)
		},
	}
}

// Object wraps a value in a single-key map. A tool's Out is placed in
// CallToolResult.structuredContent, which at least one real MCP client
// validates as a JSON object — a bare array or scalar there is rejected
// as a malformed result. Service functions that
// return a slice or a primitive must wrap it:
//
//	return mcputil.Object("messages", msgs), nil
func Object(key string, v any) map[string]any {
	return map[string]any{key: v}
}

// Page is the standard shape for a paginated list result. It always sets
// "has_more", and includes "next_page_token" ONLY when there is a next
// page — a caller that is not paginating never gets a long opaque token.
//
//	return mcputil.Page("files", files, resp.NextPageToken), nil
func Page(itemsKey string, items any, nextToken string) map[string]any {
	out := map[string]any{itemsKey: items, "has_more": nextToken != ""}
	if nextToken != "" {
		out["next_page_token"] = nextToken
	}
	return out
}
