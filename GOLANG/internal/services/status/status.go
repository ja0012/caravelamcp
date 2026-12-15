// Package status backs two introspection tools an agent can call before
// starting a task, instead of shelling out to caravelamcp-smoketest.
// whoami reports which account is in effect, which API keys are loaded,
// and the OAuth token's scopes and expiry. caravelamcp_status reports,
// per tool family, whether the credential is present and whether the
// token covers that family's scope — statically, or with a live probe.
// Neither ever returns a secret value, only the names of the settings
// that are set.
package status

import (
	"context"
	"sort"
	"strings"

	"caravelamcp/internal/auth"
	"caravelamcp/internal/config"
	"caravelamcp/internal/probe"
)

// --- whoami ---

type WhoAmIArgs struct {
	config.AccountArg
}

// WhoAmI reports the resolved configuration: the default account, every
// configured account, the API keys that are loaded (by name), and the
// selected account's OAuth token metadata.
func WhoAmI(_ context.Context, args WhoAmIArgs) (any, error) {
	acct := args.Account
	if acct == "" {
		acct = config.DefaultAccount()
	}
	return map[string]any{
		"config_dir":       config.UserConfigDir(),
		"default_account":  config.DefaultAccount(),
		"accounts":         config.Accounts(),
		"keys_loaded":      loadedKeys(acct),
		"scopes_requested": config.Scopes,
		"token":            auth.InspectToken(acct),
	}, nil
}

// loadedKeys lists the names of the non-OAuth credentials that resolve to
// a non-empty value for the given account, never the values.
func loadedKeys(acct string) []string {
	var out []string
	for name, val := range map[string]string{
		"GoogleApiKey":            config.GoogleAPIKeyFor(acct),
		"PagespeedApiKey":         config.PagespeedAPIKeyFor(acct),
		"GeminiApiKey":            config.GeminiAPIKeyFor(acct),
		"MapsApiKey":              config.MapsAPIKeyFor(acct),
		"BingWebmasterApiKey":     config.BingWebmasterAPIKeyFor(acct),
		"GoogleAdsDeveloperToken": config.GoogleAdsDeveloperTokenFor(acct),
	} {
		if val != "" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// --- caravelamcp_status ---

type StatusArgs struct {
	config.AccountArg
	Probe bool `json:"probe,omitempty" jsonschema:"also run one live read per family (slower); default false"`
}

type familyStatus struct {
	Family            string `json:"family"`
	Auth              string `json:"auth"` // oauth | api_key | oauth+token | none | composed
	CredentialPresent bool   `json:"credential_present"`
	Ready             bool   `json:"ready"`
	Detail            string `json:"detail"`
}

// scopeNeedle maps an OAuth family to a substring that must appear in one
// of the token's granted scopes.
var scopeNeedle = map[string]string{
	"gsc": "webmasters", "ga4": "analytics", "gtm": "tagmanager",
	"ads": "adwords", "gbp": "business.manage", "gcal": "calendar",
	"yt": "youtube", "support": "cloud-platform",
}

// Status reports, per family, whether its credential is present and (for
// OAuth families) whether the token covers its scope. It makes no API
// call unless probe is true.
func Status(ctx context.Context, args StatusArgs) (any, error) {
	acct := args.Account
	if acct == "" {
		acct = config.DefaultAccount()
	}
	tok := auth.InspectToken(acct)
	hasScope := func(needle string) bool {
		for _, s := range tok.Scopes {
			if needle != "" && strings.Contains(s, needle) {
				return true
			}
		}
		return false
	}

	var out []familyStatus
	addOAuth := func(fam string) {
		needle := scopeNeedle[fam]
		fs := familyStatus{Family: fam, Auth: "oauth", CredentialPresent: tok.Present}
		switch {
		case !tok.Present:
			fs.Detail = "no OAuth token for account " + acct + "; run caravelamcp-authenticate"
		case tok.Expired:
			fs.Detail = "token expired; it will refresh on first use if the refresh token is still valid"
			fs.Ready = hasScope(needle)
		case !hasScope(needle):
			fs.Detail = "token does not carry the " + needle + " scope; re-run caravelamcp-authenticate"
		default:
			fs.Ready = true
			fs.Detail = "ok"
		}
		out = append(out, fs)
	}
	addKey := func(fam, keyName, val, note string) {
		fs := familyStatus{Family: fam, Auth: "api_key", CredentialPresent: val != "", Ready: val != ""}
		if val == "" {
			fs.Detail = keyName + " not set"
		} else {
			fs.Detail = note
		}
		out = append(out, fs)
	}

	addOAuth("gsc")
	addOAuth("ga4")
	addOAuth("gtm")
	addOAuth("gbp")
	addOAuth("gcal")
	addOAuth("yt")
	addOAuth("support")

	// Ads needs both the OAuth token and a developer token.
	ads := familyStatus{Family: "ads", Auth: "oauth+token",
		CredentialPresent: tok.Present && config.GoogleAdsDeveloperTokenFor(acct) != ""}
	switch {
	case !tok.Present:
		ads.Detail = "no OAuth token"
	case config.GoogleAdsDeveloperTokenFor(acct) == "":
		ads.Detail = "GoogleAdsDeveloperToken not set (Google issues it after review)"
	case !hasScope("adwords"):
		ads.Detail = "token does not carry the adwords scope"
	default:
		ads.Ready, ads.Detail = true, "ok"
	}
	out = append(out, ads)

	addKey("bwt", "BingWebmasterApiKey", config.BingWebmasterAPIKeyFor(acct), "ok")
	addKey("psi", "PagespeedApiKey", config.PagespeedAPIKeyFor(acct), "ok (the key's project must have the PageSpeed Insights API enabled)")
	addKey("gemini", "GeminiApiKey", config.GeminiAPIKeyFor(acct), "ok (the key's project must have the Generative Language API enabled)")
	addKey("maps", "MapsApiKey", config.MapsAPIKeyFor(acct), "key set, but Maps also needs an active billing account and the Places/Geocoding APIs enabled — not checkable here")

	out = append(out, familyStatus{Family: "trends", Auth: "none", CredentialPresent: true, Ready: true,
		Detail: "no credential; undocumented endpoint, can break without notice"})

	gscReady := tok.Present && hasScope("webmasters")
	for _, fam := range []string{"research", "content"} {
		fs := familyStatus{Family: fam, Auth: "composed", CredentialPresent: gscReady, Ready: gscReady}
		if gscReady {
			fs.Detail = "ok (uses Search Console + Trends; Gemini optional — see gemini above)"
		} else {
			fs.Detail = "needs the Search Console (webmasters) scope"
		}
		out = append(out, fs)
	}

	result := map[string]any{"account": acct, "families": out}
	if args.Probe {
		result["probe"] = probe.Run(probe.Checks(), "")
	}
	return result, nil
}
