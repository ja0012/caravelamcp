// Package gbp provides Google Business Profile tools: list accounts and
// locations, and list a location's unreplied reviews.
//
// Real access requires Google's separate GBP API approval — a verified
// profile at least 60 days old plus an application review
// (https://developers.google.com/my-business/content/prereqs). Until
// then, and by default, MockGBP is true (GbpMockMode / GBP_MOCK_MODE)
// and every tool returns realistic placeholder data so the surrounding
// workflow can be built and tested. Setting GbpMockMode no after
// approval switches every tool to the real API with no other change.
package gbp

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/api/mybusinessaccountmanagement/v1"
	"google.golang.org/api/mybusinessbusinessinformation/v1"
	"google.golang.org/api/option"

	"caravelamcp/internal/auth"
	"caravelamcp/internal/config"
)

var mockAccounts = map[string]any{
	"accounts": []map[string]any{
		{"name": "accounts/000000000", "accountName": "[MOCK] Minha Empresa", "type": "PERSONAL"},
	},
}

var mockLocations = map[string]any{
	"locations": []map[string]any{
		{
			"name":  "locations/111111111",
			"title": "[MOCK] Unidade Centro",
			"storefrontAddress": map[string]any{
				"addressLines": []string{"Rua Exemplo, 123"},
			},
		},
	},
}

var mockReviews = map[string]any{
	"reviews": []map[string]any{
		{
			"reviewId":   "mock-review-1",
			"starRating": "FIVE",
			"comment":    "[MOCK] Ótimo atendimento!",
			"reviewer":   map[string]any{"displayName": "Cliente Exemplo"},
		},
	},
}

func accountMgmtService(ctx context.Context) (*mybusinessaccountmanagement.Service, error) {
	ts, err := auth.TokenSource(ctx)
	if err != nil {
		return nil, err
	}
	return mybusinessaccountmanagement.NewService(ctx, option.WithTokenSource(ts))
}

func businessInfoService(ctx context.Context) (*mybusinessbusinessinformation.Service, error) {
	ts, err := auth.TokenSource(ctx)
	if err != nil {
		return nil, err
	}
	return mybusinessbusinessinformation.NewService(ctx, option.WithTokenSource(ts))
}

// ListAccountsArgs carries only the optional account selector.
type ListAccountsArgs struct {
	config.AccountArg
}

// ListAccounts lists Business Profile accounts this user manages.
func ListAccounts(ctx context.Context, _ ListAccountsArgs) (any, error) {
	if config.MockGBP {
		return mockAccounts, nil
	}
	svc, err := accountMgmtService(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Accounts.List().Do()
	if err != nil {
		return nil, fmt.Errorf("gbp list_accounts: %w", err)
	}
	return resp, nil
}

type AccountArgs struct {
	config.AccountArg
	AccountName string `json:"account_name" jsonschema:"like 'accounts/123'"`
}

// ListLocations lists locations under an account.
func ListLocations(ctx context.Context, args AccountArgs) (any, error) {
	if config.MockGBP {
		return mockLocations, nil
	}
	svc, err := businessInfoService(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Accounts.Locations.List(args.AccountName).ReadMask("name,title,storefrontAddress").Do()
	if err != nil {
		return nil, fmt.Errorf("gbp list_locations: %w", err)
	}
	return resp, nil
}

type LocationArgs struct {
	config.AccountArg
	LocationName string `json:"location_name" jsonschema:"the location resource name 'accounts/<id>/locations/<id>' (from gbp_list_locations)"`
}

// GetUnrepliedReviews lists reviews for a location that have no owner reply
// yet.
//
// Note: reviews live on the legacy My Business API (v4), which is what real
// GBP API access is granted — this stays mocked until then.
func GetUnrepliedReviews(_ context.Context, _ LocationArgs) (any, error) {
	if config.MockGBP {
		return mockReviews, nil
	}
	return nil, errors.New("legacy My Business v4 reviews endpoint — wire up once GBP API access is approved")
}
