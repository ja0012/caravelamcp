// Package config holds configuration and OAuth scopes for the
// caravelamcp binary family (caravelamcp, mailmcp, drivemcp, mapsmcp).
//
// Resolution order, highest priority first:
//
//  1. a real environment variable
//  2. ~/.config/caravelamcp/chaves/<name>   (locked-down secret files)
//  3. /etc/caravelamcp/chaves/<name>
//  4. ~/.config/caravelamcp/caravelamcp.conf   (+ its Include fragments)
//  5. /etc/caravelamcp/caravelamcp.conf
//  6. a built-in default (paths default under ~/.config/caravelamcp/)
//
// Environment variables win on purpose: they're what an MCP client's
// env block already sets, so adding config files never silently
// overrides a value someone has working. See conf.go (sshd_config-style
// parser, layering, CARAVELAMCP_CONFIG_DIR) and chaves.go (one secret
// per file, ssh-style permission enforcement).
package config

import (
	"fmt"
	"os"
	"strings"
)

// confVals is the merge of every caravelamcp.conf's GLOBAL directives
// (/etc first, ~/.config last — last assignment wins), keyed by canonical
// env-var name. chavesVals is the same for the chaves/ directories.
// acctVals holds the per-account settings ("<account>@<Setting>"):
// account name -> canonical env key -> value. knownAccounts is the set of
// declared account names (Accounts= plus DefaultAccount=). All populated
// once in init().
var (
	confVals      map[string]string
	chavesVals    map[string]string
	acctVals      map[string]map[string]string
	knownAccounts map[string]bool
)

// pick resolves one GLOBAL string setting: real env var, then a chaves/
// secret, then the .conf files, then the built-in default.
func pick(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	if v := chavesVals[key]; v != "" {
		return v
	}
	if v := confVals[key]; v != "" {
		return v
	}
	return def
}

// pickAccount resolves one PER-ACCOUNT string setting for account X.
// Priority: an env var (only when X is the default account — the
// environment cannot express a per-account value), then a chaves/ secret
// (global), then "<X>@<Setting>" in the .conf, then the un-prefixed
// "<Setting>" default, then def.
func pickAccount(account, key, def string) string {
	if account == "" {
		account = DefaultAccount()
	}
	if account == DefaultAccount() || account == "default" {
		if v := os.Getenv(key); v != "" {
			return v
		}
	}
	if v := chavesVals[key]; v != "" {
		return v
	}
	if m := acctVals[account]; m != nil {
		if v := m[key]; v != "" {
			return v
		}
	}
	if v := confVals[key]; v != "" {
		return v
	}
	return def
}

// GoogleAPIKeyFor and friends resolve a per-account credential.
// account "" means the default account. GeminiApiKey / PagespeedApiKey /
// MapsApiKey fall back to that account's GoogleApiKey.
func GoogleAPIKeyFor(account string) string {
	return pickAccount(account, "GOOGLE_API_KEY", "")
}
func GeminiAPIKeyFor(account string) string {
	return pickAccount(account, "GEMINI_API_KEY", GoogleAPIKeyFor(account))
}
func PagespeedAPIKeyFor(account string) string {
	return pickAccount(account, "PAGESPEED_API_KEY", GoogleAPIKeyFor(account))
}
func MapsAPIKeyFor(account string) string {
	return pickAccount(account, "MAPS_API_KEY", GoogleAPIKeyFor(account))
}
func BingWebmasterAPIKeyFor(account string) string {
	return pickAccount(account, "BING_WEBMASTER_API_KEY", "")
}
func GoogleAdsDeveloperTokenFor(account string) string {
	return pickAccount(account, "GOOGLE_ADS_DEVELOPER_TOKEN", "")
}
func GoogleAdsLoginCustomerIDFor(account string) string {
	return pickAccount(account, "GOOGLE_ADS_LOGIN_CUSTOMER_ID", "")
}

// resolveBool handles a yes/no setting through the same layers as pick
// (env > chaves > conf > default). "false", "0", "no" and "off" (any
// case) are false; any other present value is true; absent everywhere
// yields def. A dedicated function rather than pick because the default
// isn't always false, so "absent" and "explicitly false" must differ.
func resolveBool(key string, def bool) bool {
	srcs := []func() (string, bool){
		func() (string, bool) { return os.LookupEnv(key) },
		func() (string, bool) { v, ok := chavesVals[key]; return v, ok },
		func() (string, bool) { v, ok := confVals[key]; return v, ok },
	}
	for _, src := range srcs {
		if v, ok := src(); ok {
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "false", "0", "no", "off":
				return false
			default:
				return true
			}
		}
	}
	return def
}

var (
	// MockGBP: while true, gbp_* returns placeholder data. Global (not
	// per-account). Directive GoogleBusinessProfile_MockMode.
	MockGBP bool

	// AllowDestructive gates irreversible operations in the write-capable
	// binaries (drivemcp, mailmcp): permanent delete, empty trash, share
	// with "anyone", and the like. Default false. Global. See Destructive.
	AllowDestructive bool
)

func init() {
	bases := confBases()

	pc := parseConf(bases)
	confVals = pc.global
	acctVals = pc.acct
	knownAccounts = pc.known

	chavesVals = map[string]string{}
	for _, b := range bases {
		loadChaves(b, chavesVals)
	}

	MockGBP = resolveBool("GBP_MOCK_MODE", true)
	AllowDestructive = resolveBool("ALLOW_DESTRUCTIVE", false)
}

// One consent screen, one refresh token, all scopes below — shared by
// every binary in the family. Adding or removing a scope invalidates the
// cached token for the tools that need the change until
// caravelamcp-authenticate is run again; the other tools keep working
// on the old token in the meantime.
var Scopes = []string{
	"https://www.googleapis.com/auth/webmasters",
	"https://www.googleapis.com/auth/analytics.readonly",
	"https://www.googleapis.com/auth/tagmanager.readonly",
	"https://www.googleapis.com/auth/tagmanager.edit.containers",
	"https://www.googleapis.com/auth/adwords",
	"https://www.googleapis.com/auth/business.manage",
	"https://mail.google.com/",                             // full Gmail, for mailmcp
	"https://www.googleapis.com/auth/gmail.settings.basic", // filters, vacation
	"https://www.googleapis.com/auth/drive",                // full read-write, for drivemcp
	"https://www.googleapis.com/auth/calendar",
	"https://www.googleapis.com/auth/youtube.readonly",
	"https://www.googleapis.com/auth/cloud-platform",
}

// Destructive returns an error unless the caller may run an irreversible
// operation: AllowDestructive must be on AND the caller must have passed
// an explicit confirm flag. op names the operation for the message
// (e.g. "drive delete_permanently").
func Destructive(confirm bool, op string) error {
	if !AllowDestructive {
		return fmt.Errorf(
			"%s is irreversible and disabled by default; set 'AllowDestructive yes' "+
				"in caravelamcp.conf (or ALLOW_DESTRUCTIVE=yes) to allow it", op)
	}
	if !confirm {
		return fmt.Errorf("%s is irreversible; pass \"confirm\": true to proceed", op)
	}
	return nil
}
