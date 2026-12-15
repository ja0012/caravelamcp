package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// confDir sets CARAVELAMCP_CONFIG_DIR to a temp dir with the given
// caravelamcp.conf and returns the dir.
func confDir(t *testing.T, main string) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "caravelamcp.conf"), main)
	t.Setenv("CARAVELAMCP_CONFIG_DIR", dir)
	return dir
}

func TestParseConfFlat(t *testing.T) {
	dir := confDir(t, `
# a full-line comment
DefaultAccount = conta-a
Accounts = "conta-a julio"

GoogleApiKey = plain-value                       # global default for every account

# service flag: '_' separates service from flag
GoogleBusinessProfile_MockMode = "no"

# per-account overrides
conta-a@GeminiApiKey = acct-gemini
julio@GoogleApiKey = julio-key
julio@GoogleAdsLoginCustomerId = 123#456          # '#' flush against a char stays

# case-insensitive
BINGWEBMASTERAPIKEY = bing-key

UnknownDirective = whatever
notanaccount@GoogleApiKey = should-be-dropped
conta-a@Nonsense = should-be-dropped
[core]

Include extra.conf
`)
	writeFile(t, filepath.Join(dir, "extra.conf"), "julio@MapsApiKey = maps-from-fragment\n")

	pc := parseConf(confBases())

	if pc.global["GOOGLE_API_KEY"] != "plain-value" {
		t.Errorf("global GoogleApiKey: %q", pc.global["GOOGLE_API_KEY"])
	}
	if pc.global["GBP_MOCK_MODE"] != "no" {
		t.Errorf("service flag: %q", pc.global["GBP_MOCK_MODE"])
	}
	if pc.global["BING_WEBMASTER_API_KEY"] != "bing-key" {
		t.Errorf("case-insensitive: %q", pc.global["BING_WEBMASTER_API_KEY"])
	}
	if pc.acct["conta-a"]["GEMINI_API_KEY"] != "acct-gemini" {
		t.Errorf("per-account: %v", pc.acct["conta-a"])
	}
	if pc.acct["julio"]["GOOGLE_API_KEY"] != "julio-key" ||
		pc.acct["julio"]["GOOGLE_ADS_LOGIN_CUSTOMER_ID"] != "123#456" ||
		pc.acct["julio"]["MAPS_API_KEY"] != "maps-from-fragment" {
		t.Errorf("julio account: %v", pc.acct["julio"])
	}
	if _, ok := pc.acct["notanaccount"]; ok {
		t.Error("an undeclared account must be rejected")
	}
	if _, ok := pc.global["whatever"]; ok {
		t.Error("unknown directive must not be stored")
	}
	if !pc.known["julio"] || !pc.known["conta-a"] {
		t.Errorf("declared accounts: %v", pc.known)
	}
}

func TestParseConfValue(t *testing.T) {
	cases := map[string]string{
		`plain`:                  "plain",
		`= plain`:                "plain",
		`=plain`:                 "plain",
		`"quoted value"`:         "quoted value",
		`plain   # trailing`:     "plain",
		`= "keep # and spaces "`: "keep # and spaces ",
		`a#b`:                    "a#b",
		`= AIzaSy-With#Hash`:     "AIzaSy-With#Hash",
	}
	for in, want := range cases {
		if got := parseConfValue(in); got != want {
			t.Errorf("parseConfValue(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSplitKV(t *testing.T) {
	cases := []struct {
		line, k, v string
		ok         bool
	}{
		{"GoogleApiKey=abc", "GoogleApiKey", "abc", true},
		{"  GoogleApiKey = abc  ", "GoogleApiKey", "abc", true},
		{`julio@GoogleApiKey = "x y"`, "julio@GoogleApiKey", "x y", true},
		{"# comment", "", "", false},
		{"", "", "", false},
		{"bareword", "", "", false}, // no '=' -> not a setting
	}
	for _, c := range cases {
		k, v, ok := splitKV(c.line)
		if k != c.k || v != c.v || ok != c.ok {
			t.Errorf("splitKV(%q) = %q,%q,%v; want %q,%q,%v", c.line, k, v, ok, c.k, c.v, c.ok)
		}
	}
}

func TestParseConfIncludeCycle(t *testing.T) {
	dir := confDir(t, "GoogleApiKey = from-main\nInclude a.conf\n")
	writeFile(t, filepath.Join(dir, "a.conf"), "GeminiApiKey = from-a\nInclude caravelamcp.conf\n")

	pc := parseConf(confBases()) // must terminate
	if pc.global["GOOGLE_API_KEY"] != "from-main" || pc.global["GEMINI_API_KEY"] != "from-a" {
		t.Errorf("include cycle: %v", pc.global)
	}
}

func TestParseConfMissingFileIsNotAnError(t *testing.T) {
	t.Setenv("CARAVELAMCP_CONFIG_DIR", t.TempDir())
	pc := parseConf(confBases())
	if len(pc.global) != 0 || len(pc.acct) != 0 {
		t.Errorf("expected empty, got %v / %v", pc.global, pc.acct)
	}
}

// TestExampleFileDirectivesAreKnown scans the shipped
// caravelamcp.conf.example for commented-out directive lines
// (#Name=value) and checks each name resolves.
func TestExampleFileDirectivesAreKnown(t *testing.T) {
	raw, err := os.ReadFile("../../caravelamcp.conf.example")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, ln := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(ln, "#") || len(ln) < 2 {
			continue
		}
		body := ln[1:]
		if body[0] == ' ' || body[0] == '\t' || body[0] == '#' {
			continue // prose comment
		}
		eq := strings.IndexByte(body, '=')
		if eq <= 0 {
			continue
		}
		name := strings.TrimSpace(body[:eq])
		if strings.EqualFold(name, "Include") {
			continue
		}
		seen++
		var ok bool
		if at := strings.IndexByte(name, '@'); at >= 0 {
			ok = canonAccountSetting(name[at+1:]) != ""
		} else {
			ok = canonGlobal(name) != ""
		}
		if !ok {
			t.Errorf("example file has an unrecognised directive: %q", name)
		}
	}
	if seen == 0 {
		t.Fatal("no commented directive lines found in the example file")
	}
}

func TestSecretFromBytes(t *testing.T) {
	cases := []struct{ in, want string }{
		{"  the-secret  \n", "the-secret"},
		{"# comment\nthe-secret\n", "the-secret"},
		{"\n\n", ""},
		{"line-one\nline-two\n", ""},
		{"# only a comment\n", ""},
		{"AIza-with-#-inside", "AIza-with-#-inside"},
	}
	for _, c := range cases {
		if got := secretFromBytes([]byte(c.in)); got != c.want {
			t.Errorf("secretFromBytes(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCanonKeys(t *testing.T) {
	for in, want := range map[string]string{
		"GoogleApiKey":                   "GOOGLE_API_KEY",
		"googleapikey":                   "GOOGLE_API_KEY",
		"GOOGLE_API_KEY":                 "GOOGLE_API_KEY",
		"DefaultAccount":                 "DEFAULT_ACCOUNT",
		"Accounts":                       "ACCOUNTS",
		"GoogleBusinessProfile_MockMode": "GBP_MOCK_MODE",
		"nonsense":                       "",
		"":                               "",
	} {
		if got := canonGlobal(in); got != want {
			t.Errorf("canonGlobal(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"GoogleApiKey":   "GOOGLE_API_KEY",
		"TokensFile":     "CARAVELAMCP_TOKENS_FILE",
		"DefaultAccount": "", // a global directive, not a per-account setting
		"nonsense":       "",
	} {
		if got := canonAccountSetting(in); got != want {
			t.Errorf("canonAccountSetting(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLoadChavesPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission semantics")
	}
	base := t.TempDir()
	chaves := filepath.Join(base, "chaves")
	mkdir(t, chaves, 0o700)

	writeFile(t, filepath.Join(chaves, "GoogleApiKey"), "good-key\n")
	chmod(t, filepath.Join(chaves, "GoogleApiKey"), 0o600)
	writeFile(t, filepath.Join(chaves, "GeminiApiKey"), "leaky-key\n")
	chmod(t, filepath.Join(chaves, "GeminiApiKey"), 0o644)
	writeFile(t, filepath.Join(chaves, "PagespeedApiKey"), "shared-key\n")
	chmod(t, filepath.Join(chaves, "PagespeedApiKey"), 0o640)
	writeFile(t, filepath.Join(chaves, "30-extra.conf"), "BingWebmasterApiKey = bing-from-frag\n")
	chmod(t, filepath.Join(chaves, "30-extra.conf"), 0o600)

	got := map[string]string{}
	loadChaves(base, got)

	if got["GOOGLE_API_KEY"] != "good-key" {
		t.Errorf("0600 scalar should load: %v", got)
	}
	if _, ok := got["GEMINI_API_KEY"]; ok {
		t.Errorf("0644 file must be skipped")
	}
	if got["PAGESPEED_API_KEY"] != "shared-key" {
		t.Errorf("0640 file should load: %v", got)
	}
	if got["BING_WEBMASTER_API_KEY"] != "bing-from-frag" {
		t.Errorf(".conf fragment should load: %v", got)
	}
}

func TestResolveOrder(t *testing.T) {
	dir := t.TempDir()
	chaves := filepath.Join(dir, "chaves")
	mkdir(t, chaves, 0o700)
	writeFile(t, filepath.Join(dir, "caravelamcp.conf"), "GoogleApiKey = from-conf\n")
	writeFile(t, filepath.Join(chaves, "GoogleApiKey"), "from-chaves\n")
	chmod(t, filepath.Join(chaves, "GoogleApiKey"), 0o600)

	t.Setenv("CARAVELAMCP_CONFIG_DIR", dir)
	t.Setenv("GOOGLE_API_KEY", "")

	pc := parseConf(confBases())
	confVals, acctVals, knownAccounts = pc.global, pc.acct, pc.known
	chavesVals = map[string]string{}
	for _, b := range confBases() {
		loadChaves(b, chavesVals)
	}

	if got := pick("GOOGLE_API_KEY", ""); got != "from-chaves" {
		t.Errorf("chaves/ must outrank .conf: %q", got)
	}
	t.Setenv("GOOGLE_API_KEY", "from-env")
	if got := pick("GOOGLE_API_KEY", ""); got != "from-env" {
		t.Errorf("env var must win: %q", got)
	}
}

func TestPickAccount(t *testing.T) {
	t.Setenv("CARAVELAMCP_CONFIG_DIR", t.TempDir())
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	confVals = map[string]string{"GOOGLE_API_KEY": "global-google"}
	chavesVals = map[string]string{}
	acctVals = map[string]map[string]string{
		"acme": {"GOOGLE_API_KEY": "acme-google"},
	}
	knownAccounts = map[string]bool{"default": true, "acme": true}
	t.Setenv("DEFAULT_ACCOUNT", "")

	if got := GoogleAPIKeyFor("acme"); got != "acme-google" {
		t.Errorf("per-account override: %q", got)
	}
	if got := GoogleAPIKeyFor("other"); got != "global-google" {
		t.Errorf("un-prefixed default: %q", got)
	}
	// GeminiApiKey falls back to that account's GoogleApiKey
	if got := GeminiAPIKeyFor("acme"); got != "acme-google" {
		t.Errorf("gemini fallback to account google key: %q", got)
	}
	// env applies only to the default account
	t.Setenv("GOOGLE_API_KEY", "env-google")
	if got := GoogleAPIKeyFor("default"); got != "env-google" {
		t.Errorf("env for default: %q", got)
	}
	if got := GoogleAPIKeyFor("acme"); got != "acme-google" {
		t.Errorf("env must not touch a named account: %q", got)
	}
}

func TestCredentialPathFor(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CARAVELAMCP_CONFIG_DIR", dir)
	t.Setenv("CARAVELAMCP_TOKENS_FILE", "")
	t.Setenv("DEFAULT_ACCOUNT", "")

	confVals = map[string]string{}
	chavesVals = map[string]string{}
	knownAccounts = map[string]bool{"default": true, "cliente-x": true}
	acctVals = map[string]map[string]string{
		"cliente-x": {"CARAVELAMCP_TOKENS_FILE": "accounts/cliente-x/tokens.json"},
	}

	if got := TokensFileFor("default"); got != filepath.Join(dir, "accounts", "default", "tokens.json") {
		t.Errorf("default token path: %q", got)
	}
	flat := filepath.Join(dir, "tokens.json")
	writeFile(t, flat, "{}")
	if got := TokensFileFor("default"); got != flat {
		t.Errorf("flat fallback: %q", got)
	}
	if got := TokensFileFor("cliente-x"); got != filepath.Join(dir, "accounts/cliente-x/tokens.json") {
		t.Errorf("named account: %q", got)
	}
	t.Setenv("CARAVELAMCP_TOKENS_FILE", "/from/env.json")
	if got := TokensFileFor("default"); got != "/from/env.json" {
		t.Errorf("env for default: %q", got)
	}
	if got := TokensFileFor("cliente-x"); got == "/from/env.json" {
		t.Error("env must not apply to a named account")
	}
}

func TestDefaultAccount(t *testing.T) {
	t.Setenv("DEFAULT_ACCOUNT", "")
	confVals = map[string]string{}
	chavesVals = map[string]string{}
	if got := DefaultAccount(); got != "default" {
		t.Errorf("no config -> %q", got)
	}
	confVals["DEFAULT_ACCOUNT"] = "primary"
	if got := DefaultAccount(); got != "primary" {
		t.Errorf("DefaultAccount directive -> %q", got)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, path string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(path, perm); err != nil {
		t.Fatal(err)
	}
}

func chmod(t *testing.T, path string, perm os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
}
