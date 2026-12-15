// Package gtm provides Google Tag Manager tools: list accounts,
// containers, workspaces, tags, triggers and container versions.
//
// Resource paths follow the GTM API convention, e.g.:
//
//	account:   "accounts/123"
//	container: "accounts/123/containers/456"
//	workspace: "accounts/123/containers/456/workspaces/789"
package gtm

import (
	"context"
	"fmt"

	"google.golang.org/api/option"
	"google.golang.org/api/tagmanager/v2"

	"caravelamcp/internal/auth"
	"caravelamcp/internal/config"
)

func service(ctx context.Context) (*tagmanager.Service, error) {
	ts, err := auth.TokenSource(ctx)
	if err != nil {
		return nil, err
	}
	return tagmanager.NewService(ctx, option.WithTokenSource(ts))
}

// ListAccountsArgs carries only the optional account selector.
type ListAccountsArgs struct {
	config.AccountArg
}

// ListAccounts lists every GTM account this user can access.
func ListAccounts(ctx context.Context, _ ListAccountsArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Accounts.List().Do()
	if err != nil {
		return nil, fmt.Errorf("gtm list_accounts: %w", err)
	}
	return resp, nil
}

type ParentArgs struct {
	config.AccountArg
	config.ViewArg
	Parent string `json:"parent" jsonschema:"resource path, e.g. accounts/123 or accounts/123/containers/456/workspaces/789"`
}

// ListContainers lists containers in an account. Parent like "accounts/123".
func ListContainers(ctx context.Context, args ParentArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Accounts.Containers.List(args.Parent).Do()
	if err != nil {
		return nil, fmt.Errorf("gtm list_containers: %w", err)
	}
	return resp, nil
}

// ListWorkspaces lists workspaces in a container. Parent like "accounts/123/containers/456".
func ListWorkspaces(ctx context.Context, args ParentArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Accounts.Containers.Workspaces.List(args.Parent).Do()
	if err != nil {
		return nil, fmt.Errorf("gtm list_workspaces: %w", err)
	}
	return resp, nil
}

// ListTags lists tags in a workspace.
func ListTags(ctx context.Context, args ParentArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Accounts.Containers.Workspaces.Tags.List(args.Parent).Do()
	if err != nil {
		return nil, fmt.Errorf("gtm list_tags: %w", err)
	}
	return resp, nil
}

// ListTriggers lists triggers in a workspace.
func ListTriggers(ctx context.Context, args ParentArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Accounts.Containers.Workspaces.Triggers.List(args.Parent).Do()
	if err != nil {
		return nil, fmt.Errorf("gtm list_triggers: %w", err)
	}
	return resp, nil
}

// ListVersions lists published/saved versions of a container.
func ListVersions(ctx context.Context, args ParentArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Accounts.Containers.VersionHeaders.List(args.Parent).Do()
	if err != nil {
		return nil, fmt.Errorf("gtm list_versions: %w", err)
	}
	return resp, nil
}
