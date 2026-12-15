# CaravelaMCP

[Model Context Protocol](https://modelcontextprotocol.io) servers for
Google and Bing SEO/marketing APIs.

- **`caravelamcp`** — 59 tools across 15 services: Search Console, Bing
  Webmaster Tools, Analytics 4, Tag Manager, Ads, Business Profile,
  Trends, Calendar, PageSpeed Insights, Gemini, YouTube, Cloud Support,
  plus `research_` and `content_` families that compose Search Console,
  Trends and Gemini for editorial work. One shared OAuth credential.
- **`mailmcp`** — 31 tools for Gmail: read, send, reply, forward, drafts,
  labels, filters, message modification, vacation. Shares the OAuth
  token; permanent delete is gated.
- **`drivemcp`** — 26 tools for Google Drive, full read-write (search,
  edit, move, share, revisions, comments). Also gated.
- **`mapsmcp`** — 4 tools for Google Maps Platform (Places, Geocoding).
  Plain API key, no OAuth.
- **`caravelamcp-authenticate`** — the one-time OAuth consent flow.

`mailmcp`, `drivemcp` and `mapsmcp` are the first of a planned split into
small single-purpose binaries.
The gated binaries refuse
irreversible actions unless `AllowDestructive` (or `ALLOW_DESTRUCTIVE=yes`
in that binary's MCP-client entry) is set and the call passes
`"confirm": true`.

Statically linked — no virtualenv, no runtime dependency resolution.
Began as a 1:1 Go port of a Python server
(`../src/google_marketing_mcp/`, retired 2026-09-05); renamed from
`google-marketing-mcp` when Bing support was added.

## Build and install

Requires Go 1.26 or newer.

```sh
make build                       # -> bin/{caravelamcp,mailmcp,drivemcp,mapsmcp,caravelamcp-authenticate,caravelamcp-smoketest}
sudo make install PREFIX=/usr    # binaries, man pages (1, 5 and 7), config example
```

`make` is optional: `go build ./cmd/server` and copying the binary works
the same. `PREFIX` defaults to `/usr/local`.

## First run

```sh
caravelamcp-authenticate
```

Run once from a machine with a web browser. It grants OAuth consent for
every scope and writes `~/.config/caravelamcp/tokens.json`, which the
server then refreshes on its own. The `psi_*`, `gemini_*` and `bwt_*`
tools use plain API keys instead and do not need this step; `trends_*`
needs no credentials at all.

Register the servers with your MCP client:

```sh
claude mcp add caravelamcp --scope user -- /usr/bin/caravelamcp
claude mcp add mailmcp      --scope user -- /usr/bin/mailmcp
claude mcp add drivemcp     --scope user -- /usr/bin/drivemcp
claude mcp add mapsmcp      --scope user -- /usr/bin/mapsmcp        # needs billing
```

`mailmcp` and `drivemcp` need the OAuth token widened (see Caveats);
add `--env ALLOW_DESTRUCTIVE=yes` to enable their destructive tools.
`mapsmcp` is only useful once the Google Cloud project has billing
enabled.

## Configuration

Settings come from environment variables, an optional
`~/.config/caravelamcp/caravelamcp.conf`, and a permission-checked
`~/.config/caravelamcp/chaves/` directory for secrets, resolved in that
order. Everything is optional. See **`caravelamcp.conf(5)`** for the file
syntax, the full directive list, and the `chaves/` rules — or, before
installing:

```sh
caravelamcp --man 5 | mandoc | less
```

Every `caravelamcp` OAuth tool takes an optional `account` argument to
pick between multiple configured Google accounts; without it, the
`DefaultAccount` (or the account named `default`, i.e. the flat
`tokens.json`) is used. Add one with
`caravelamcp-authenticate --account <name>` plus an `[account "<name>"]`
block in the config file. A single-account setup needs none of this.

## Documentation

| Page | Contents |
|---|---|
| `caravelamcp(7)` | the family overview: transport, shared config, auth, the destructive-op model, how to extend |
| `caravelamcp(1)` | the SEO server, the complete tool list, environment, files, examples |
| `mailmcp(1)` | the Gmail server, its 31 tools |
| `drivemcp(1)` | the Drive server, its 26 tools, the destructive-op gate |
| `mapsmcp(1)` | the Maps Platform server |
| `caravelamcp-authenticate(1)` | the OAuth consent flow |
| `caravelamcp-smoketest(1)` | the live read-only health check |
| `caravelamcp.conf(5)` | configuration file and `chaves/` secret store (shared by all binaries) |

All are embedded in the binaries (`<binary> --man`, `--man 5`, `--man 7`).


## Caveats

- **`bwt_*`** (Bing Webmaster Tools) has never been run against a live
  account — written from Microsoft's reference only.
- **`gbp_*`** returns placeholder data until `GbpMockMode no` *and* Google
  approves real Business Profile API access.
- **`ads_*`** needs a `GoogleAdsDeveloperToken` (Google issues it after
  review).
- **`gemini_*`** / **`psi_*`** need an API key whose Google Cloud project
  has, respectively, the Generative Language API and the PageSpeed
  Insights API enabled.
- **`mailmcp` / `drivemcp`** write tools need the OAuth token widened —
  `mail.google.com` + `gmail.settings.basic` for Gmail, full `drive` for
  Drive. Run `caravelamcp-authenticate` after the scope list changes.
  Read tools work on the old token; the write/manage tools are untested
  against the live API until the re-auth.
- **`mapsmcp`** needs a Cloud project with an **active billing account**
  and the Places API (New) + Geocoding API enabled; it is billed per
  call, and reports what Google's Places index knows, not local-pack rank
  (there is no API for that). Untested — the project has no billing yet.
- **`trends_*`** relies on undocumented endpoints and can break without
  notice.

See the `BUGS` section of each manual page for the authoritative list.
