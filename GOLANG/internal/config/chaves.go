package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// loadChaves scans <base>/chaves/ for secrets and merges them into
// `into`. A file there is either:
//
//   - a scalar: its name is the setting (directive or env-var form, same
//     canonKey table as the .conf parser) and its content — minus '#'
//     comment lines and blank lines, trimmed — is the value, VERBATIM
//     (no quote stripping: a secret is used exactly as written). If 0 or
//     more than 1 non-empty line remains, the file is skipped.
//   - a *.conf fragment: flat "Name=value" lines (same names as the main
//     config's global directives), so one file can carry a multi-field
//     credential. Account-scoped "<name>@..." lines are not read here —
//     use an Include fragment from the main config for those.
//
// Permissions are enforced the way ssh guards a private key: a file that
// is world-readable, world-writable or group-writable is SKIPPED with a
// stderr warning, never read. Group-readable IS allowed, so a shared
// /etc/caravelamcp/chaves/* can be root:<group> mode 0640 (the server
// runs as the invoking user, not root — see confBases). Recommended:
// chmod 600 (chmod 640 for a shared /etc copy), directory chmod 700.
//
// A missing chaves/ directory is not an error.
func loadChaves(base string, into map[string]string) {
	dir := filepath.Join(base, "chaves")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	if di, err := os.Stat(dir); err == nil && di.Mode().Perm()&0o022 != 0 {
		fmt.Fprintf(os.Stderr, "caravelamcp: warning: %s is group/world-writable\n", dir)
	}

	for _, ent := range entries {
		p := filepath.Join(dir, ent.Name())

		// os.Stat follows symlinks, so a link is checked by its target's
		// mode and type.
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if perm := fi.Mode().Perm(); perm&0o026 != 0 { // g+w, o+w or o+r
			fmt.Fprintf(os.Stderr,
				"caravelamcp: warning: ignoring %s (permissions %#o too open; want 600)\n", p, perm)
			continue
		}

		if strings.HasSuffix(ent.Name(), ".conf") {
			loadChavesFragment(p, into)
			continue
		}

		canon := canonKey(ent.Name())
		if canon == "" {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if v := secretFromBytes(b); v != "" {
			into[canon] = v
		}
	}
}

// loadChavesFragment reads a chaves/*.conf fragment: flat "Name=value"
// lines naming global settings, merged into `into` (keyed by canonical
// env-var name). An unknown name warns and is skipped.
func loadChavesFragment(path string, into map[string]string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, raw := range strings.Split(string(data), "\n") {
		k, v, ok := splitKV(raw)
		if !ok {
			continue
		}
		if canon := canonGlobal(k); canon != "" {
			into[canon] = v
		} else {
			fmt.Fprintf(os.Stderr, "caravelamcp: warning: unknown key %q in %s\n", k, path)
		}
	}
}

// secretFromBytes returns the single non-comment, non-blank line of a
// scalar chaves/ file, trimmed. Zero such lines, or more than one,
// returns "" (the caller skips the file).
func secretFromBytes(b []byte) string {
	var lines []string
	for _, ln := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(ln)
		if t != "" && !strings.HasPrefix(t, "#") {
			lines = append(lines, t)
		}
	}
	if len(lines) != 1 {
		return ""
	}
	return lines[0]
}
