// Package docs embeds this module's manual pages into the compiled
// binaries, so `--man` works with no files installed anywhere on the
// system. The pages are mdoc(7) source; the canonical copy for packaging
// (`make install`) is this same directory. See ../../Makefile.
package docs

import _ "embed"

//go:embed caravelamcp.1
var ServerManPage string

//go:embed caravelamcp.7
var OverviewManPage string

//go:embed caravelamcp-authenticate.1
var AuthenticateManPage string

//go:embed mapsmcp.1
var MapsManPage string

//go:embed drivemcp.1
var DriveManPage string

//go:embed mailmcp.1
var MailManPage string

//go:embed caravelamcp-smoketest.1
var SmoketestManPage string

//go:embed caravelamcp.conf.5
var ConfManPage string
