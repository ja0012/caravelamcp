// Package auth provides the OAuth 2.0 credential shared by every binary
// in the family and every Google API they touch — Search Console, GA4,
// Tag Manager, Ads, Business Profile, Gmail, Drive, Calendar, YouTube
// and Cloud Support. One consent screen (config.Scopes) and one refresh
// token PER ACCOUNT: TokenSource reads the account name from the context
// (config.AccountFromContext — set by mcputil.Register from a tool's
// "account" argument) and loads that account's token file. The common
// single-account case resolves to config.TokensFileFor("default").
//
// NOTE: the token file uses the field names and layout that
// google-auth-oauthlib writes via Credentials.to_json()
// (token, refresh_token, token_uri, client_id, client_secret, scopes,
// expiry). This is a de-facto interchange format — a token file written
// by any Google OAuth helper library is read here unchanged, and vice
// versa. Keep the json tags on storedToken as they are.
package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"caravelamcp/internal/config"
)

// storedToken is the on-disk token. It matches the JSON shape
// google-auth-oauthlib writes; the json tags are load-bearing (see the
// package comment).
type storedToken struct {
	Token          string   `json:"token"`
	RefreshToken   string   `json:"refresh_token"`
	TokenURI       string   `json:"token_uri"`
	ClientID       string   `json:"client_id"`
	ClientSecret   string   `json:"client_secret"`
	Scopes         []string `json:"scopes"`
	Expiry         string   `json:"expiry,omitempty"`
	UniverseDomain string   `json:"universe_domain,omitempty"`
	Account        string   `json:"account,omitempty"`
}

func loadStoredToken(path string) (*storedToken, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var st storedToken
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return &st, nil
}

// TokenInfo is the non-secret metadata of an account's cached token, for
// introspection tools (whoami, caravelamcp_status). It never contains
// the access or refresh token itself.
type TokenInfo struct {
	Account string    `json:"account"`
	Path    string    `json:"path"`
	Present bool      `json:"present"`
	Scopes  []string  `json:"scopes,omitempty"`
	Expiry  time.Time `json:"expiry,omitempty"`
	Expired bool      `json:"expired"`
}

// InspectToken reports on the cached OAuth token for one account without
// touching the network. A missing file yields Present=false and no
// error.
func InspectToken(account string) TokenInfo {
	path := config.TokensFileFor(account)
	info := TokenInfo{Account: account, Path: path}
	st, err := loadStoredToken(path)
	if err != nil {
		return info
	}
	info.Present = true
	info.Scopes = st.Scopes
	if exp := parseExpiry(st.Expiry); !exp.IsZero() {
		info.Expiry = exp
		info.Expired = time.Now().After(exp)
	}
	return info
}

// expiryLayouts covers the timestamp formats seen in the wild: RFC 3339
// with and without nanoseconds, and a plain "seconds" form.
var expiryLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05.999999",
	"2006-01-02T15:04:05",
}

func parseExpiry(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range expiryLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func saveStoredToken(st *storedToken, path string) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	// The token file lives under ~/.config/caravelamcp/ (or an
	// accounts/<name>/ subdir), which may not exist yet on a first run.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// persistingTokenSource wraps an oauth2.TokenSource and writes every
// refreshed token back to the token file, so a refresh made by one
// binary is immediately visible to the others (they each read the file
// on start and re-read nothing after, but a restart picks up the newer
// token). Writes are skipped when the access token is unchanged.
type persistingTokenSource struct {
	mu       sync.Mutex
	inner    oauth2.TokenSource
	base     storedToken // client_id/secret/scopes/token_uri to preserve on save
	path     string      // token file for the account this source serves
	lastSave string      // last AccessToken written, to avoid redundant writes
}

func (p *persistingTokenSource) Token() (*oauth2.Token, error) {
	tok, err := p.inner.Token()
	if err != nil {
		return nil, fmt.Errorf("refreshing Google OAuth token: %w", err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if tok.AccessToken != p.lastSave {
		st := p.base
		st.Token = tok.AccessToken
		if tok.RefreshToken != "" {
			st.RefreshToken = tok.RefreshToken
		}
		st.Expiry = tok.Expiry.UTC().Format(time.RFC3339Nano)
		if err := saveStoredToken(&st, p.path); err != nil {
			// Non-fatal: we still have a valid in-memory token for this call.
			fmt.Fprintf(os.Stderr, "auth: warning: failed to persist refreshed token: %v\n", err)
		} else {
			p.lastSave = tok.AccessToken
		}
	}
	return tok, nil
}

// TokenSource returns a self-refreshing, self-persisting
// oauth2.TokenSource for the account named in ctx
// (config.AccountFromContext — "default" when the caller named none). It
// returns an error if that account has no cached token: the consent flow
// is interactive and cannot be scripted (run caravelamcp-authenticate
// once, on a machine with a browser).
func TokenSource(ctx context.Context) (oauth2.TokenSource, error) {
	account := config.AccountFromContext(ctx)
	path := config.TokensFileFor(account)

	st, err := loadStoredToken(path)
	if err != nil {
		hint := "run caravelamcp-authenticate once, on a machine with a browser"
		if account != config.DefaultAccount() {
			hint = fmt.Sprintf(
				"run 'caravelamcp-authenticate --account %s' once, on a machine with a browser", account)
		}
		return nil, fmt.Errorf("no OAuth token for account %q at %s: %w\n%s", account, path, err, hint)
	}

	oauthCfg := &oauth2.Config{
		ClientID:     st.ClientID,
		ClientSecret: st.ClientSecret,
		Endpoint:     google.Endpoint,
		Scopes:       st.Scopes,
	}
	tok := &oauth2.Token{
		AccessToken:  st.Token,
		RefreshToken: st.RefreshToken,
		Expiry:       parseExpiry(st.Expiry),
		TokenType:    "Bearer",
	}

	inner := oauthCfg.TokenSource(ctx, tok)
	return &persistingTokenSource{inner: inner, base: *st, path: path, lastSave: st.Token}, nil
}

// HTTPClient returns an *http.Client that attaches a valid, auto-refreshing
// Bearer token to every request — used by services that call REST APIs
// directly with net/http instead of a generated client (support, pagespeed,
// gemini, ads).
func HTTPClient(ctx context.Context) (*oauth2.Transport, error) {
	ts, err := TokenSource(ctx)
	if err != nil {
		return nil, err
	}
	return &oauth2.Transport{Source: ts}, nil
}
