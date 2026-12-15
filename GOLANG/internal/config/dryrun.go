package config

// DryRunArg is embedded in the argument struct of a tool that changes
// remote state (sends mail, creates or deletes a file, submits a sitemap,
// ...). With dry_run true the tool makes no API call: mcputil short-
// circuits before the service function runs and returns a preview
// {dry_run: true, would: <summary>, args_echo: <the arguments>}.
//
// It is deliberately not offered on read tools or on trivially reversible
// toggles (mark read, star, move to trash).
type DryRunArg struct {
	DryRun bool `json:"dry_run,omitempty" jsonschema:"preview only: validate and echo what would change without making the change"`
}

// DryRunRequested reports whether the caller asked for a preview. The
// unusual method name keeps it from colliding with a plain "DryRun" field
// promoted from another embedded struct.
func (a DryRunArg) DryRunRequested() bool { return a.DryRun }
