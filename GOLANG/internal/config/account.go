package config

import (
	"context"
	"os"
	"path/filepath"
	"sort"
)

// Multi-account support. One OAuth consent and one tokens.json per Google
// account; a tool call selects an account with an optional "account"
// argument (see AccountArg), and when none is given the DefaultAccount is
// used. The overwhelming common case is a single account named "default",
// and that case needs zero configuration: a flat
// ~/.config/caravelamcp/tokens.json (the pre-multi-account layout) is
// still found as the "default" account.
//
// Both the OAuth credential and the API keys are per-account: a
// "<account>@<Setting>" line in caravelamcp.conf overrides the
// un-prefixed default for that account (see config.go, pickAccount and
// the XxxFor functions).

type accountCtxKey struct{}

// WithAccount returns ctx carrying the account name a tool call selected.
// mcputil.Register sets this from a tool's "account" argument; auth reads
// it back in TokenSource.
func WithAccount(ctx context.Context, name string) context.Context {
	if name == "" {
		return ctx
	}
	return context.WithValue(ctx, accountCtxKey{}, name)
}

// AccountFromContext returns the account name for this call, or
// DefaultAccount() when the call did not name one.
func AccountFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(accountCtxKey{}).(string); ok && v != "" {
		return v
	}
	return DefaultAccount()
}

// AccountArg is embedded in every OAuth tool's argument struct so the
// "account" parameter appears in the tool's input schema. It also
// satisfies the interface mcputil.Register uses to move the selected
// account into the context (a value-receiver method, promoted through
// the embed).
type AccountArg struct {
	Account string `json:"account,omitempty" jsonschema:"which configured Google account to use; defaults to the config file's DefaultAccount, or \"default\""`
}

// SelectedAccount reports the account this call named ("" when unset).
// The unusual name avoids colliding with the plain "AccountName" field
// some argument structs already carry (e.g. gbp.AccountArgs).
func (a AccountArg) SelectedAccount() string { return a.Account }

// DefaultAccount is the account used when a tool call names none: the
// [core] DefaultAccount directive, or the literal "default".
func DefaultAccount() string {
	if v := pick("DEFAULT_ACCOUNT", ""); v != "" {
		return v
	}
	return "default"
}

// Accounts lists every account the config declares: the Accounts=
// directive plus DefaultAccount= plus the literal "default", plus any
// account that a "<name>@..." line actually set. Sorted, deduplicated.
func Accounts() []string {
	set := map[string]bool{"default": true, DefaultAccount(): true}
	for name := range knownAccounts {
		set[name] = true
	}
	for name := range acctVals {
		set[name] = true
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// TokensFileFor returns the token-cache path for one account.
//
// Resolution: the CARAVELAMCP_TOKENS_FILE environment variable
// and a [core]/top-level TokensFile directive apply to the DEFAULT
// account only (the environment has no way to express a per-account
// value); an [account "<name>"] TokensFile applies to that account. A
// relative path is taken relative to the user config dir. Absent all of
// those, the built-in default is <userdir>/accounts/<name>/tokens.json —
// except that the DEFAULT account falls back to the flat
// <userdir>/tokens.json when that file exists and the per-account one
// does not (the pre-multi-account layout, kept working untouched).
func TokensFileFor(account string) string {
	return credentialPathFor(account, "CARAVELAMCP_TOKENS_FILE", "tokens.json")
}

// ClientSecretsFileFor returns the OAuth client-secrets path for one
// account, resolved exactly as TokensFileFor.
func ClientSecretsFileFor(account string) string {
	return credentialPathFor(account, "GOOGLE_CLIENT_SECRETS_FILE", "client_secrets.json")
}

func credentialPathFor(account, envKey, base string) string {
	if account == "" {
		account = DefaultAccount()
	}
	isDefault := account == DefaultAccount() || account == "default"

	if isDefault {
		if v := os.Getenv(envKey); v != "" {
			return v
		}
	}
	if m := acctVals[account]; m != nil {
		if v := m[envKey]; v != "" {
			return resolveUnderConfigDir(v)
		}
	}
	if isDefault {
		if v := chavesVals[envKey]; v != "" {
			return resolveUnderConfigDir(v)
		}
		if v := confVals[envKey]; v != "" {
			return resolveUnderConfigDir(v)
		}
	}

	dir := UserConfigDir()
	perAccount := filepath.Join(dir, "accounts", account, base)
	if isDefault {
		flat := filepath.Join(dir, base)
		if !fileExists(perAccount) && fileExists(flat) {
			return flat
		}
	}
	return perAccount
}

func resolveUnderConfigDir(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(UserConfigDir(), p)
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}
