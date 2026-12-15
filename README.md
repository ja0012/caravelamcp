# CaravelaMCP

A suite of [Model Context Protocol](https://modelcontextprotocol.io) servers, written in Go, that let AI agents work with Google and Bing SEO and marketing APIs. Each server is a single static binary: no virtualenv and no runtime dependency resolution.

All code, documentation and setup instructions are in **[`GOLANG/`](GOLANG/)**. Start with [`GOLANG/README.md`](GOLANG/README.md).

## What is in the suite

| Binary | Tools | Purpose |
|---|---|---|
| `caravelamcp` | 59 | SEO and analytics, read-only: Search Console, Bing Webmaster Tools, Analytics 4, Tag Manager, Ads, Business Profile, Trends, Calendar, PageSpeed Insights, Gemini, YouTube, Cloud Support |
| `mailmcp` | 31 | Gmail: read, send, reply, forward, drafts, labels, filters |
| `drivemcp` | 26 | Google Drive: search, edit, move, share, revisions, comments |
| `mapsmcp` | 4 | Google Maps Platform: Places and Geocoding |
| `caravelamcp-authenticate` | | One-time OAuth consent flow |
| `caravelamcp-smoketest` | | Read-only health check against the live APIs |

## Design choices

- **Irreversible actions are gated.** `mailmcp` and `drivemcp` refuse destructive operations unless the operator enables them and the call carries an explicit `"confirm": true`.
- **Several Google accounts.** Tools accept an optional `account` argument, so one server can work with more than one configured account.
- **Editorial tools.** The `research_` and `content_` families combine Search Console, Trends and Gemini data for content planning.
- **Documented like a Unix tool.** The binaries ship man pages (sections 1, 5 and 7), also available through `<binary> --man`.

## Build

Requires Go 1.26 or newer.

```sh
cd GOLANG
make build
make test
```

## Status

Written and tested by one developer working with AI coding agents. Unit tests cover the configuration, date ranges, number formatting, error mapping and the Search Console, Analytics and PageSpeed helpers. The Bing Webmaster Tools tools have not been run against a live account. The Maps tools need a Google Cloud project with billing enabled.

`src/google_marketing_mcp/` holds the original Python implementation. It was retired when the Go port replaced it and is kept for reference only.

## License

MIT. See [`LICENSE`](LICENSE).
