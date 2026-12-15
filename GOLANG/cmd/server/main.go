// Command caravelamcp is the MCP server: Search Console, Bing Webmaster
// Tools, GA4, Tag Manager, Ads, Business Profile, Trends, Calendar,
// PageSpeed, Gemini, YouTube, Cloud Support — one OAuth
// credential (see internal/auth) shared across all. See caravelamcp(1)
// and caravelamcp.conf(5) (internal/docs) for the user-facing manual.
//
// Google Maps (cmd/mapsmcp), Drive (cmd/drivemcp) and Gmail (cmd/mailmcp)
// live in their own binaries — split-offs of the planned
// binary family.
//
// Every OAuth tool takes an optional "account" argument (see
// config.AccountArg / mcputil.Register): it selects which configured
// Google account's token to use, defaulting to the config file's
// DefaultAccount. The API-key tools (psi_, gemini_, bwt_, trends_) do
// not — their keys are global.
//
// NOTE: there is no SDK-version fallback and no per-client build
// variant. go.mod pins one exact version of every dependency and the
// binary is statically linked, so every MCP client runs byte-identical
// code. That property is the whole reason this project exists; do not
// reintroduce build-time or runtime branching on the client.
package main

import (
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"caravelamcp/internal/cliutil"
	"caravelamcp/internal/docs"
	"caravelamcp/internal/mcputil"
	"caravelamcp/internal/services/ads"
	"caravelamcp/internal/services/bwt"
	"caravelamcp/internal/services/content"
	"caravelamcp/internal/services/ga4"
	"caravelamcp/internal/services/gbp"
	"caravelamcp/internal/services/gcal"
	"caravelamcp/internal/services/gemini"
	"caravelamcp/internal/services/gsc"
	"caravelamcp/internal/services/gtm"
	"caravelamcp/internal/services/pagespeed"
	"caravelamcp/internal/services/research"
	"caravelamcp/internal/services/status"
	"caravelamcp/internal/services/support"
	"caravelamcp/internal/services/trends"
	"caravelamcp/internal/services/youtube"
)

const version = "0.1.0"

const usage = `usage: caravelamcp [--man [5|7]]                        (documentation)
       caravelamcp                                      (MCP server over stdio)
       caravelamcp [--json] [ACCOUNT] COMMAND [SUBCOMMAND] [--flags]   (CLI)

Google + Bing marketing/SEO tools (59), as an MCP server for an agent or
as a navigable CLI. With no arguments (or "serve") it speaks MCP over
stdio. Otherwise run a tool directly:

  caravelamcp                       list the command families
  caravelamcp gsc                   list the gsc subcommands
  caravelamcp gsc search-analytics --help
  caravelamcp gsc list-sites
  caravelamcp --json whoami
  caravelamcp cliente-b gsc search-analytics --site-url sc-domain:x.com --range last-28-days

  -h, --help     this message
  --version      print version and exit
  --man [5|7]    print the manual page (mdoc); pipe to: mandoc | less
`

func main() {
	// Documentation flags take precedence; everything else is CLI or server.
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-h", "--help", "--version", "--man":
			if handled, code := cliutil.HandleStandardFlags(os.Args[1:], "caravelamcp", version, usage,
				cliutil.Man{Section: "1", Content: docs.ServerManPage},
				cliutil.Man{Section: "5", Aliases: []string{"conf", "caravelamcp.conf"}, Content: docs.ConfManPage},
				cliutil.Man{Section: "7", Content: docs.OverviewManPage},
			); handled {
				os.Exit(code)
			}
		}
	}

	s := mcp.NewServer(&mcp.Implementation{Name: "caravelamcp", Version: version}, nil)

	registerGSC(s)
	registerBWT(s)
	registerGA4(s)
	registerGTM(s)
	registerAds(s)
	registerGBP(s)
	registerTrends(s)
	registerGCal(s)
	registerPageSpeed(s)
	registerGemini(s)
	registerYouTube(s)
	registerSupport(s)
	registerResearch(s)
	registerContent(s)
	registerStatus(s)

	mcputil.RunOrServe("caravelamcp", s)
}

// --- gsc ---

func registerGSC(s *mcp.Server) {
	mcputil.Register(s, "gsc_list_sites",
		"Every Search Console property this account can access. Returns the raw {siteEntry: [{siteUrl, permissionLevel}]}. siteUrl is either 'sc-domain:example.com' or 'https://example.com/'.", gsc.ListSites)
	mcputil.Register(s, "gsc_search_analytics",
		`Query Search Analytics. Returns {rows: [{keys, clicks, impressions, ctr, ctr_pct, position}], row_count}. Use 'range' (e.g. last_28_days) instead of start/end dates; 'compare_to' adds previous/delta/delta_pct per row.`, gsc.SearchAnalytics)
	mcputil.Register(s, "gsc_search_analytics_batch",
		"Run several Search Analytics queries against one property in one call. queries is a list of gsc_search_analytics arg objects (site_url/account taken from the batch). One failing query is recorded, the rest run.", gsc.SearchAnalyticsMulti)
	mcputil.Register(s, "gsc_list_sitemaps",
		"List submitted sitemaps for a property.", gsc.ListSitemaps)
	mcputil.Register(s, "gsc_inspect_url",
		"Run the URL Inspection API (indexing status, mobile usability, etc.).", gsc.InspectURL)
	mcputil.Register(s, "gsc_inspect_url_batch",
		"Run the URL Inspection API for up to 50 URLs (sequential; one entry per URL, failures isolated).", gsc.InspectURLBatch)
	mcputil.Register(s, "gsc_submit_sitemap",
		`Submit or resubmit a sitemap for a property. Needs "confirm": true.`, gsc.SubmitSitemap)
	mcputil.Register(s, "gsc_delete_sitemap",
		`Remove a sitemap from a property (it can be resubmitted). Needs "confirm": true.`, gsc.DeleteSitemap)
	mcputil.Register(s, "gsc_add_site",
		`Add a property to the Search Console account (unverified until ownership is verified separately). Needs "confirm": true.`, gsc.AddSite)
	mcputil.Register(s, "gsc_delete_site",
		`Remove a property from the account; loses access to its data until re-added and re-verified. Needs "confirm": true.`, gsc.DeleteSite)
}

// --- bwt (Bing Webmaster Tools) --- (API key, no account arg)

func registerBWT(s *mcp.Server) {
	mcputil.Register(s, "bwt_list_sites",
		"Sites verified in this Bing Webmaster Tools account. Returns {sites: [{Url, IsVerified, ...}]} (verification tokens stripped). Needs BingWebmasterApiKey.", bwt.ListSites)
	mcputil.Register(s, "bwt_get_query_stats",
		"Bing traffic (clicks, impressions, avg position) for a site's top queries, updated weekly. The Date field comes back in .NET /Date(ms-offset)/ format, unparsed. Returns {query_stats: [...]}.", bwt.GetQueryStats)
	mcputil.Register(s, "bwt_get_url_traffic_info",
		`Index traffic details (clicks, impressions) for a single page. Use a "domain:" prefix on url (e.g. domain:example.com) for whole-domain traffic instead.`, bwt.GetURLTrafficInfo)
	mcputil.Register(s, "bwt_get_crawl_stats",
		"Crawl statistics (pages crawled, HTTP status code breakdown, index/inlink counts) for the last 6 months, updated daily.", bwt.GetCrawlStats)
}

// --- ga4 ---

func registerGA4(s *mcp.Server) {
	mcputil.Register(s, "ga4_list_account_summaries",
		"Every GA4 account + property this login can access. name_contains filters by display name. Returns {accounts: [{account, display_name, property_summaries: [{property: \"properties/NNN\", display_name}]}]}.", ga4.ListAccountSummaries)
	mcputil.Register(s, "ga4_get_metadata",
		"The dimensions and metrics valid for a property_id — API names, UI names, descriptions, categories, and that property's custom definitions. Call this before ga4_run_report to get exact field names instead of guessing.", ga4.GetMetadata)
	mcputil.Register(s, "ga4_run_report",
		`Run a GA4 report. property_id like "123456789". Use 'range' (e.g. last_28_days) instead of start/end; 'compare_to' adds a second period. Also: dimension_filter / metric_filter (FilterExpression), order_bys, metric_aggregations, offset.`, ga4.RunReport)
	mcputil.Register(s, "ga4_run_pivot_report",
		"GA4 pivot (crosstab) report. pivots is one or more GA4 Pivot objects, e.g. [{\"fieldNames\":[\"country\"],\"limit\":10}]. Returns the raw runPivotReport response (pivotHeaders, rows, aggregates).", ga4.RunPivotReport)
	mcputil.Register(s, "ga4_run_realtime_report",
		"GA4 realtime report — active users in the last 30 minutes. dimensions/metrics like run_report; no date range. Returns {rows, dimension_headers, metric_headers}.", ga4.RunRealtimeReport)
}

// --- gtm ---

func registerGTM(s *mcp.Server) {
	mcputil.Register(s, "gtm_list_accounts",
		"Every Tag Manager account this user can access. Returns the raw GTM API {account: [{accountId, name, ...}]}.", gtm.ListAccounts)
	mcputil.Register(s, "gtm_list_containers",
		"Containers in an account. parent like 'accounts/123'. Returns {container: [...]}.", gtm.ListContainers)
	mcputil.Register(s, "gtm_list_workspaces",
		"Workspaces in a container. parent like 'accounts/123/containers/456'. Returns {workspace: [...]}.", gtm.ListWorkspaces)
	mcputil.Register(s, "gtm_list_tags",
		"Tags in a workspace. parent is the workspace path. Returns {tag: [...]}.", gtm.ListTags)
	mcputil.Register(s, "gtm_list_triggers",
		"Triggers in a workspace. parent is the workspace path. Returns {trigger: [...]}.", gtm.ListTriggers)
	mcputil.Register(s, "gtm_list_versions",
		"Published/saved container versions. parent is the container path. Returns {containerVersionHeader: [...]}.", gtm.ListVersions)
}

// --- ads ---

func registerAds(s *mcp.Server) {
	mcputil.Register(s, "ads_list_accessible_customers",
		"Every Google Ads customer ID this token can access. Returns {customers: [\"customers/1234567890\", ...]}. Needs GoogleAdsDeveloperToken — check caravelamcp_status.", ads.ListAccessibleCustomers)
	mcputil.Register(s, "ads_run_gaql",
		`Run a raw GAQL query against one customer_id. Returns {results: [<row objects>]}. Example query: "SELECT campaign.name, metrics.clicks, metrics.impressions FROM campaign WHERE segments.date DURING LAST_7_DAYS". Needs GoogleAdsDeveloperToken.`, ads.RunGAQL)
}

// --- gbp ---

func registerGBP(s *mcp.Server) {
	mcputil.Register(s, "gbp_list_accounts",
		"Business Profile accounts this user manages. Returns {accounts: [{name, accountName, type}]}. NOTE: mock data until GbpMockMode is off and Google approves real API access — check caravelamcp_status.", gbp.ListAccounts)
	mcputil.Register(s, "gbp_list_locations",
		"Locations under an account (account_name like 'accounts/123'). Returns {locations: [...]}. Mock until GBP API access — see gbp_list_accounts.", gbp.ListLocations)
	mcputil.Register(s, "gbp_get_unreplied_reviews",
		"Reviews for a location with no owner reply. Mock until GBP API access.", gbp.GetUnrepliedReviews)
}

// --- trends --- (no auth)

func registerTrends(s *mcp.Server) {
	mcputil.Register(s, "trends_interest_over_time",
		"Google Trends interest scores (0-100, relative) over time for up to 5 keywords. timeframe like 'today 12-m' or 'today 5-y'; geo like 'BR'. Cached per UTC day. Returns {rows: [{date, <keyword>: score, ...}]}.", trends.InterestOverTime)
	mcputil.Register(s, "trends_related_queries",
		"Google Trends 'top' and 'rising' related searches for one keyword. Cached per UTC day. Returns {top: [{query, value}], rising: [{query, value}]} (rising value is a growth %, or a large sentinel for a breakout).", trends.RelatedQueries)
	mcputil.Register(s, "trends_trending_now",
		"Today's trending searches for a country (geo), from the trends.google.com/trending RSS feed. Returns {trending: [{title, traffic, ...}]}.", trends.TrendingNow)
}

// --- gcal ---

func registerGCal(s *mcp.Server) {
	mcputil.Register(s, "gcal_list_calendars",
		"Every calendar this account can access. Returns {calendars: [{id, summary, ...}]}.", gcal.ListCalendars)
	mcputil.Register(s, "gcal_list_events",
		"Upcoming events. calendar_id (default 'primary'), time_min/time_max RFC3339 (e.g. '2026-08-01T00:00:00Z'), max_results. Returns {events: [...]}.", gcal.ListEvents)
	mcputil.Register(s, "gcal_create_event",
		"Create an event: summary, start/end RFC3339 datetimes (e.g. '2026-08-05T15:00:00-03:00'), optional description/location, calendar_id. Returns the created event object.", gcal.CreateEvent)
}

// --- psi (pagespeed) --- (API key, no account arg)

func registerPageSpeed(s *mcp.Server) {
	mcputil.Register(s, "psi_core_web_vitals",
		`Real-user Core Web Vitals (CrUX field data) for a url, for the page and the whole origin. strategy "mobile" (default) or "desktop". Returns {url, page_metrics, origin_metrics} where each of lcp/inp/cls/fcp/ttfb is {p75, unit: "ms"|"score", rating: "good"|"needs-improvement"|"poor"}. A low-traffic page has no field data.`, pagespeed.CoreWebVitals)
	mcputil.Register(s, "psi_lighthouse_report",
		"Lab-data Lighthouse audit of a url (slow: runs a full audit server-side). Returns {url, categories: {performance, seo, accessibility, best-practices -> {score 0-1, title}}, core_web_vitals_lab}.", pagespeed.LighthouseReport)
}

// --- gemini --- (API key, no account arg)

func registerGemini(s *mcp.Server) {
	mcputil.Register(s, "gemini_generate_content",
		`Generate text with Gemini from a prompt. model: "gemini-2.0-flash" (default, fast/cheap) or "gemini-1.5-pro". Returns {content: "..."}. Needs GeminiApiKey.`, gemini.GenerateContent)
	mcputil.Register(s, "gemini_analyze_seo_content",
		"Gemini review of content for on-page SEO against target_keyword: strengths, weaknesses, concrete suggestions. Pass content, OR a url to fetch (identifying UA, 15s, 2 MiB) and review. Returns {content: \"<review text>\"}.", gemini.AnalyzeSEOContent)
}

// --- yt (youtube) ---

func registerYouTube(s *mcp.Server) {
	mcputil.Register(s, "yt_search_videos",
		`Search YouTube videos by query. order: relevance (default), date, viewCount, rating, title. Returns the raw Data API search response {items: [{id: {videoId}, snippet}]}.`, youtube.SearchVideos)
	mcputil.Register(s, "yt_get_channel_stats",
		`Subscriber/view/video counts and snippet for a channel_id (UCxxxx...). Returns the raw channels.list response.`, youtube.GetChannelStats)
	mcputil.Register(s, "yt_list_channel_videos",
		"A channel's uploads, newest first. channel_id like UCxxxx. Returns the raw playlistItems.list response.", youtube.ListChannelVideos)
	mcputil.Register(s, "yt_get_video_stats",
		"View/like/comment counts, duration and snippet for one video_id. Returns the raw videos.list response.", youtube.GetVideoStats)
	mcputil.Register(s, "yt_list_video_comments",
		"Top-level comment threads on a video_id, most relevant first. Returns the raw commentThreads.list response. Needs the youtube.force-ssl scope for some videos.", youtube.ListVideoComments)
}

// --- research (composes gsc + trends + gemini; no new scope) ---

func registerResearch(s *mcp.Server) {
	mcputil.Register(s, "research_topic_gaps",
		"Editorial opportunities for one property. Fed by YOUR Search Console data (last 90d, dimension=query) plus, for seed_keywords, Google Trends rising queries — no SERP scraping. Returns {gaps: [{query, impressions, clicks, position, ctr, opportunity: page_two|low_ctr, trending, why}], trends_rising_sample, window}.", research.TopicGaps)
	mcputil.Register(s, "research_seasonality",
		"When interest in each keyword peaks in the year, from a 5-year Google Trends series (no other source). Returns {seasonality: [{keyword, monthly_index: {Jan..Dec}, peak_months, publish_by}]}.", research.Seasonality)
	mcputil.Register(s, "research_question_harvest",
		"Question phrasings around a keyword: Google Trends related searches (top+rising) expanded into natural questions by Gemini. NOT verified 'People also ask' data — there is no API for that. Without a Gemini key, returns the related searches alone. Returns {keyword, related_top, related_rising, questions, note}.", research.QuestionHarvest)
}

// --- status / whoami (introspection; no API call unless probe:true) ---

func registerStatus(s *mcp.Server) {
	mcputil.Register(s, "whoami",
		"Resolved config: default account, configured accounts, API keys loaded (by name, never value), and the OAuth token's scopes and expiry. No API call.", status.WhoAmI)
	mcputil.Register(s, "caravelamcp_status",
		"Per tool family: is the credential present, does the OAuth token cover its scope, is it ready. Static by default; pass probe:true for one live read per family.", status.Status)
}

// --- content (composes gsc + gemini + a page fetcher; no new scope) ---

func registerContent(s *mcp.Server) {
	mcputil.Register(s, "content_brief",
		"A content brief for target_keyword. Fetches competitor_urls over plain HTTP (identifying UA, 15s, 2 MiB), summarises each (title, word count, H2 outline), then asks Gemini for title options, a meta description, a target length, an H2/H3 outline, entities and questions. Without a Gemini key, returns the competitor analysis alone. Returns {target_keyword, competitors, avg_word_count, brief, note}.", content.Brief)
	mcputil.Register(s, "content_cannibalization",
		"Queries for which more than one page of site_url earns Search Console impressions — the pages compete. Fed by YOUR Search Console data (dimension=[query,page]). Returns {cannibalization: [{query, total_clicks, total_impressions, pages, severity, recommendation}], window}.", content.Cannibalization)
	mcputil.Register(s, "content_internal_links",
		"Pages of site_url that should link to target_page_url, found by Search Console query-vocabulary overlap between the target's queries and each other page's. Optional Gemini relevance pass. Returns {target_page, target_queries, suggestions: [{source_page, shared_terms, source_top_query, score}], relevance_notes}.", content.InternalLinks)
}

// --- support ---

func registerSupport(s *mcp.Server) {
	mcputil.Register(s, "support_list_cases",
		`Google Cloud support cases. parent like "projects/PROJECT_NUMBER" (the numeric project number, not the ID string) or "organizations/ORG_ID". Needs the Cloud Support API enabled and the techSupportViewer role.`, support.ListCases)
	mcputil.Register(s, "support_get_case",
		`One case. name like "projects/PROJECT_NUMBER/cases/CASE_ID".`, support.GetCase)
	mcputil.Register(s, "support_search_case_classifications",
		`Valid classification IDs for support_create_case. query is free text ("billing", "compute engine"). Without create_case this is only useful to browse the taxonomy.`, support.SearchCaseClassifications)
	mcputil.Register(s, "support_create_case",
		`Open a support case. parent + display_name + description + classification_id (from support_search_case_classifications) + priority P0 (prod down) to P4. REQUIRES a paid support subscription (Standard+) on the billing account.`, support.CreateCase)
	mcputil.Register(s, "support_list_case_comments",
		"The comment/reply thread on a case (name).", support.ListCaseComments)
	mcputil.Register(s, "support_add_case_comment",
		"Post a comment on a case. REQUIRES a paid support subscription.", support.AddCaseComment)
}
