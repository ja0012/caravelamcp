// Command mapsmcp is an MCP server for Google Maps Platform: Places API
// (New) and the Geocoding API. It is the first of the planned family of
// small single-purpose binaries split out of caravelamcp (see
//
// It shares internal/config with caravelamcp — same
// ~/.config/caravelamcp/ tree, same MapsApiKey / MAPS_API_KEY directive
// — but needs no OAuth (Maps is plain API key), so it does not import
// internal/auth.
//
// Every call requires a Google Cloud project with an ACTIVE BILLING
// ACCOUNT and the Places API (New) + Geocoding API enabled. See
// mapsmcp(1) and caravelamcp.conf(5).
package main

import (
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"caravelamcp/internal/cliutil"
	"caravelamcp/internal/docs"
	"caravelamcp/internal/mcputil"
	"caravelamcp/internal/services/maps"
)

const version = "0.1.0"

const usage = `usage: mapsmcp [--man [5|7]]                   (documentation)
       mapsmcp [serve]                        (MCP server over stdio)
       mapsmcp [--json] maps SUBCOMMAND [--flags]   (CLI)

Google Maps Platform (Places API New + Geocoding) as an MCP server for an
agent, or as a navigable CLI (4 tools, maps_ prefix). With no arguments
(or "serve") it speaks MCP over stdio. Otherwise run one tool directly:

  mapsmcp maps                       list the maps subcommands
  mapsmcp maps geocode --help
  mapsmcp --json maps geocode "1600 Amphitheatre Parkway"

Needs a Google Cloud project with an ACTIVE BILLING ACCOUNT and the
"Places API (New)" + "Geocoding API" enabled. Key: MapsApiKey directive
(or MAPS_API_KEY), falls back to GoogleApiKey. Config is shared with
caravelamcp under ~/.config/caravelamcp/.

  -h, --help     this message, or SUBCOMMAND help after a command
  --version      print version and exit
  --man [5|7]    print the manual page (mdoc); pipe to: mandoc | less
`

func main() {
	if handled, code := cliutil.HandleStandardFlags(os.Args[1:], "mapsmcp", version, usage,
		cliutil.Man{Section: "1", Content: docs.MapsManPage},
		cliutil.Man{Section: "5", Aliases: []string{"conf", "caravelamcp.conf"}, Content: docs.ConfManPage},
		cliutil.Man{Section: "7", Content: docs.OverviewManPage},
	); handled {
		os.Exit(code)
	}

	s := mcp.NewServer(&mcp.Implementation{Name: "mapsmcp", Version: version}, nil)

	mcputil.Register(s, "maps_find_place",
		`Places text search: the businesses Google knows for a query, ranked as Google ranks them. query is free text; region_code biases by country (e.g. "BR"). Needs a Maps Platform key on a billed project.`, maps.FindPlace)
	mcputil.Register(s, "maps_place_details",
		"Full public profile Google holds for one business by place_id: name, address, phone, website, hours, rating, review count, categories, coordinates.", maps.PlaceDetails)
	mcputil.Register(s, "maps_nearby_search",
		"Businesses Google ranks around a point (latitude, longitude, radius_m; optional included_type like \"bakery\") — the local competitive set. Not a local-pack rank tracker.", maps.NearbySearch)
	mcputil.Register(s, "maps_geocode",
		"Resolve an address to coordinates and a canonical formatted address (Geocoding API) — for NAP / citation consistency checks.", maps.Geocode)

	mcputil.RunOrServe("mapsmcp", s)
}
