package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// confBases returns the config directories caravelamcp reads, in
// ASCENDING precedence order: /etc/caravelamcp first (a shareable
// system-wide base), then the user's XDG dir
// ($XDG_CONFIG_HOME/caravelamcp, or ~/.config/caravelamcp when
// XDG_CONFIG_HOME is unset) which overrides it. CARAVELAMCP_CONFIG_DIR,
// if set, replaces the whole list with that single directory.
//
// The user dir is where secrets live in practice: every MCP client
// spawns this binary over stdio AS THE INVOKING USER (there is no
// service user / root), so a 0600 root-owned file under /etc would not
// be readable. /etc is useful for non-secret settings, or for secrets
// only if you also run the server as root (see loadChaves for the
// permission rules that make a shared /etc/caravelamcp/chaves possible).
func confBases() []string {
	if d := os.Getenv("CARAVELAMCP_CONFIG_DIR"); d != "" {
		return []string{d}
	}
	bases := []string{"/etc/caravelamcp"}
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		if home, err := os.UserHomeDir(); err == nil {
			xdg = filepath.Join(home, ".config")
		}
	}
	if xdg != "" {
		bases = append(bases, filepath.Join(xdg, "caravelamcp"))
	}
	return bases
}

// UserConfigDir is the highest-precedence base (confBases()[last]) — the
// default home for the accounts/ directory.
func UserConfigDir() string {
	b := confBases()
	return b[len(b)-1]
}

// The configuration file is flat, in the style of FreeBSD's
// /etc/rc.conf: one "Name=value" per line, no section headers. The
// namespace is carried in the name.
//
//   - A GLOBAL directive: DefaultAccount, Accounts, AllowDestructive.
//   - A SERVICE flag: "<Service>_<Flag>", e.g.
//     GoogleBusinessProfile_MockMode. The '_' separates service from flag.
//   - A PER-ACCOUNT setting: "<account>@<Setting>", e.g.
//     conta-a@GoogleApiKey. Split on the first '@'. The same
//     setting name with no "<account>@" prefix is a default for every
//     account.
//
// Every directive name is case-insensitive. Values may be double-quoted
// to keep a literal '#' or surrounding spaces.

// globalDirectives maps a global directive name (lower-case) to the
// canonical environment-variable name pick()/resolveBool() key on.
var globalDirectives = map[string]string{
	"defaultaccount":                 "DEFAULT_ACCOUNT",
	"accounts":                       "ACCOUNTS",
	"allowdestructive":               "ALLOW_DESTRUCTIVE",
	"googlebusinessprofile_mockmode": "GBP_MOCK_MODE",
}

// accountSettings maps a per-account setting name (the right-hand side of
// "<account>@<Setting>", lower-case) to its canonical env-var name. The
// same names, used without a "<account>@" prefix, are a global default.
var accountSettings = map[string]string{
	"googleapikey":             "GOOGLE_API_KEY",
	"geminiapikey":             "GEMINI_API_KEY",
	"pagespeedapikey":          "PAGESPEED_API_KEY",
	"mapsapikey":               "MAPS_API_KEY",
	"bingwebmasterapikey":      "BING_WEBMASTER_API_KEY",
	"googleadsdevelopertoken":  "GOOGLE_ADS_DEVELOPER_TOKEN",
	"googleadslogincustomerid": "GOOGLE_ADS_LOGIN_CUSTOMER_ID",
	"clientsecretsfile":        "GOOGLE_CLIENT_SECRETS_FILE",
	"tokensfile":               "CARAVELAMCP_TOKENS_FILE",
}

// canonGlobal resolves an un-prefixed name — a global directive, a
// service flag, an env-var name, or a bare account-setting used as a
// global default — to its canonical env-var name. "" if unrecognised.
func canonGlobal(name string) string {
	low := strings.ToLower(name)
	if env, ok := globalDirectives[low]; ok {
		return env
	}
	if env, ok := accountSettings[low]; ok {
		return env
	}
	up := strings.ToUpper(name)
	for _, env := range globalDirectives {
		if env == up {
			return env
		}
	}
	for _, env := range accountSettings {
		if env == up {
			return env
		}
	}
	return ""
}

// canonAccountSetting resolves the right-hand side of "<account>@<Setting>"
// to its canonical env-var name. "" if it is not a per-account setting.
func canonAccountSetting(name string) string {
	low := strings.ToLower(name)
	if env, ok := accountSettings[low]; ok {
		return env
	}
	up := strings.ToUpper(name)
	for _, env := range accountSettings {
		if env == up {
			return env
		}
	}
	return ""
}

// canonKey keeps the old name for chaves.go: a chaves/ scalar file names
// a global setting.
func canonKey(name string) string { return canonGlobal(name) }

// confLine is one non-Include line of a config file, with its source.
type confLine struct{ file, text string }

// readConf returns every effective line of every caravelamcp.conf under
// the bases, /etc first and ~/.config last, with each file's
// "Include <glob>" expanded IN PLACE (glob relative to that file's
// directory, sorted, cycles broken). Comments and blank lines are kept
// so the two parse passes can skip them identically.
func readConf(bases []string) []confLine {
	var out []confLine
	seen := map[string]bool{}
	var rd func(path string)
	rd = func(path string) {
		if seen[path] {
			return
		}
		seen[path] = true
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		dir := filepath.Dir(path)
		for _, raw := range strings.Split(string(data), "\n") {
			if glob, ok := includeGlob(raw); ok {
				if !filepath.IsAbs(glob) {
					glob = filepath.Join(dir, glob)
				}
				m, _ := filepath.Glob(glob)
				sort.Strings(m)
				for _, mm := range m {
					rd(mm)
				}
				continue
			}
			out = append(out, confLine{path, raw})
		}
	}
	for _, b := range bases {
		rd(filepath.Join(b, "caravelamcp.conf"))
	}
	return out
}

// includeGlob recognises an "Include <glob>" or 'Include="<glob>"' line
// (the one directive that takes a space OR an '=' separator, since it is
// a file operation, not a setting).
func includeGlob(raw string) (string, bool) {
	line := strings.TrimSpace(raw)
	if len(line) <= 7 || !strings.EqualFold(line[:7], "include") {
		return "", false
	}
	switch line[7] {
	case ' ', '\t', '=':
		return parseConfValue(line[7:]), true
	default:
		return "", false
	}
}

// splitKV parses one "Name=value" line. Returns ok=false for a blank
// line, a comment, or a line with no '='. The value goes through
// parseConfValue (quote and trailing-'#' handling).
func splitKV(raw string) (key, val string, ok bool) {
	line := strings.TrimSpace(raw)
	if line == "" || line[0] == '#' || line[0] == ';' {
		return "", "", false
	}
	i := strings.IndexByte(line, '=')
	if i < 0 {
		return "", "", false
	}
	key = strings.TrimSpace(line[:i])
	val = parseConfValue(line[i:])
	return key, val, key != ""
}

// parsedConf is the merged result of every config file.
type parsedConf struct {
	global map[string]string            // canonical key -> value
	acct   map[string]map[string]string // account -> canonical key -> value
	known  map[string]bool              // declared account names (Accounts= + DefaultAccount=)
}

// parseConf reads all config files under the bases into a parsedConf. Two
// passes: the first learns which account names are declared (Accounts=,
// DefaultAccount=), the second parses everything and validates each
// "<account>@..." against that set.
func parseConf(bases []string) parsedConf {
	lines := readConf(bases)
	pc := parsedConf{
		global: map[string]string{},
		acct:   map[string]map[string]string{},
		known:  map[string]bool{"default": true},
	}

	// pass 1 — declared accounts
	for _, cl := range lines {
		k, v, ok := splitKV(cl.text)
		if !ok {
			continue
		}
		switch strings.ToLower(k) {
		case "defaultaccount":
			if v != "" {
				pc.known[v] = true
			}
		case "accounts":
			for _, a := range strings.Fields(v) {
				pc.known[a] = true
			}
		}
	}

	// pass 2 — everything
	for _, cl := range lines {
		line := strings.TrimSpace(cl.text)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			warnConf("[...] section headers are not used in this format; write Name=value (%s)", cl.file)
			continue
		}
		k, v, ok := splitKV(cl.text)
		if !ok {
			warnConf("ignoring line without '=' : %q (%s)", line, cl.file)
			continue
		}

		if at := strings.IndexByte(k, '@'); at >= 0 {
			acct := strings.TrimSpace(k[:at])
			setting := strings.TrimSpace(k[at+1:])
			canon := canonAccountSetting(setting)
			if canon == "" {
				warnConf("unknown per-account setting %q (%s)", setting, cl.file)
				continue
			}
			if !pc.known[acct] {
				warnConf("unknown account %q — declare it in Accounts= (%s)", acct, cl.file)
				continue
			}
			if pc.acct[acct] == nil {
				pc.acct[acct] = map[string]string{}
			}
			pc.acct[acct][canon] = v
			continue
		}

		canon := canonGlobal(k)
		if canon == "" {
			warnConf("unknown directive %q (%s)", k, cl.file)
			continue
		}
		pc.global[canon] = v
	}

	return pc
}

func warnConf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "caravelamcp: warning: "+format+"\n", a...)
}

// parseConfValue takes the text after a directive name (starting at the
// '=' or already past it) and returns the value: an optional leading '='
// is dropped, then either a double-quoted string is taken verbatim
// (quotes removed) or an unquoted run is taken with a whitespace-preceded
// '#' trailing comment stripped.
func parseConfValue(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "="))
	if strings.HasPrefix(s, `"`) {
		if end := strings.IndexByte(s[1:], '"'); end >= 0 {
			return s[1 : 1+end]
		}
		return s[1:] // unterminated quote: take the rest
	}
	for i := 1; i < len(s); i++ {
		if s[i] == '#' && (s[i-1] == ' ' || s[i-1] == '\t') {
			s = s[:i]
			break
		}
	}
	return strings.TrimSpace(s)
}
