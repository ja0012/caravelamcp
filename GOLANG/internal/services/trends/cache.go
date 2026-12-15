package trends

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A Trends result for a given (keyword, timeframe, geo) is the same for
// everyone and changes at most daily, so it is cached on disk under
// os.UserCacheDir()/caravelamcp/trends/ keyed by the request plus the
// UTC date. This cuts the number of calls to Google's undocumented
// endpoints — the thing most likely to draw a rate-limit block — which
// matters for the research_* tools, each of which fans out to several
// Trends queries.
//
// The cache is best-effort: any error reading or writing it is ignored
// and the live path is taken. To force a refresh, delete the directory.

func cacheDir() string {
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "caravelamcp", "trends")
}

// cacheKey hashes the parts that identify a request, plus today's UTC
// date, into a filename.
func cacheKey(parts ...string) string {
	parts = append(parts, time.Now().UTC().Format("2006-01-02"))
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:]) + ".json"
}

// cacheLoad unmarshals a cached value into v, reporting whether a fresh
// entry was found. Entries older than 24h are ignored (belt-and-braces
// on top of the date in the key). Set CARAVELAMCP_TRENDS_NO_CACHE to
// bypass the read (caravelamcp-smoketest does this so it always hits the
// live endpoint).
func cacheLoad(key string, v any) bool {
	if os.Getenv("CARAVELAMCP_TRENDS_NO_CACHE") != "" {
		return false
	}
	dir := cacheDir()
	if dir == "" || key == "" {
		return false
	}
	p := filepath.Join(dir, key)
	fi, err := os.Stat(p)
	if err != nil || time.Since(fi.ModTime()) > 24*time.Hour {
		return false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	return json.Unmarshal(data, v) == nil
}

// cacheStore writes v as JSON. Errors are swallowed — the caller already
// has the live result.
func cacheStore(key string, v any) {
	dir := cacheDir()
	if dir == "" || key == "" {
		return
	}
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, key), data, 0o600)
}

// classifyHTTPError turns a raw transport/status error from a Trends call
// into a message that names the likely cause, so an operator is not left
// guessing whether Google changed the protocol or is just throttling.
func classifyHTTPError(status int, body string) error {
	switch {
	case status == 429:
		return fmt.Errorf("HTTP 429 from Google Trends: rate-limited. "+
			"The undocumented endpoint throttles by IP; wait a few minutes. "+
			"Body: %s", truncate(body, 200))
	case status >= 500:
		return fmt.Errorf("HTTP %d from Google Trends (server-side); retried and still failing. Body: %s",
			status, truncate(body, 200))
	case status == 400 || status == 404:
		return fmt.Errorf("HTTP %d from Google Trends: the request shape was rejected — "+
			"Google may have changed the protocol (compare against pytrends). Body: %s",
			status, truncate(body, 200))
	default:
		return fmt.Errorf("HTTP %d from Google Trends: %s", status, truncate(body, 200))
	}
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
