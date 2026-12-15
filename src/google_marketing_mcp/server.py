"""Unified MCP server: Search Console, GA4, Tag Manager, Ads, Business
Profile, Trends, Gmail, Drive — one OAuth credential shared across all."""

try:
    # mcp < 2.0
    from mcp.server.fastmcp import FastMCP as MCPServer
except ImportError:
    # mcp >= 2.0 renamed/restructured FastMCP into mcp.server.MCPServer;
    # both expose the same `.tool(name=...)` decorator and `.run()` used below.
    from mcp.server import MCPServer

from .services import ads, drive, ga4, gbp, gcal, gemini, gmail, gsc, gtm, pagespeed, support, trends, youtube

mcp = MCPServer("google-marketing-mcp")


def _register(prefix: str, module, fn_names: list[str]) -> None:
    for fn_name in fn_names:
        fn = getattr(module, fn_name)
        mcp.tool(name=f"{prefix}_{fn_name}")(fn)


_register("gsc", gsc, ["list_sites", "search_analytics", "list_sitemaps", "inspect_url"])
_register("ga4", ga4, ["list_account_summaries", "run_report", "run_realtime_report"])
_register(
    "gtm",
    gtm,
    [
        "list_accounts",
        "list_containers",
        "list_workspaces",
        "list_tags",
        "list_triggers",
        "list_versions",
    ],
)
_register("ads", ads, ["list_accessible_customers", "run_gaql"])
_register("gbp", gbp, ["list_accounts", "list_locations", "get_unreplied_reviews"])
_register("trends", trends, ["interest_over_time", "related_queries", "trending_now"])
_register("gmail", gmail, ["search_messages", "get_message", "send_message"])
_register("drive", drive, ["search_files", "get_file_metadata", "read_file_content"])
_register("gcal", gcal, ["list_calendars", "list_events", "create_event"])
_register("psi", pagespeed, ["core_web_vitals", "lighthouse_report"])
_register("gemini", gemini, ["generate_content", "analyze_seo_content"])
_register(
    "yt",
    youtube,
    [
        "search_videos",
        "get_channel_stats",
        "list_channel_videos",
        "get_video_stats",
        "list_video_comments",
    ],
)
_register(
    "support",
    support,
    [
        "list_cases",
        "get_case",
        "search_case_classifications",
        "create_case",
        "list_case_comments",
        "add_case_comment",
    ],
)


def main() -> None:
    mcp.run()


if __name__ == "__main__":
    main()
