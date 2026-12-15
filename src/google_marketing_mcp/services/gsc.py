"""Google Search Console tools (Search Analytics + site/sitemap management)."""

from googleapiclient.discovery import build

from ..auth import get_credentials


def _webmasters():
    return build("webmasters", "v3", credentials=get_credentials(), cache_discovery=False)


def _searchconsole():
    return build("searchconsole", "v1", credentials=get_credentials(), cache_discovery=False)


def list_sites() -> dict:
    """List every Search Console property this account can access."""
    return _webmasters().sites().list().execute()


def search_analytics(
    site_url: str,
    start_date: str,
    end_date: str,
    dimensions: list[str] | None = None,
    row_limit: int = 1000,
) -> dict:
    """Query Search Analytics (clicks, impressions, ctr, position).

    dimensions: any of "query", "page", "country", "device", "date", "searchAppearance".
    """
    body = {
        "startDate": start_date,
        "endDate": end_date,
        "dimensions": dimensions or ["query"],
        "rowLimit": row_limit,
    }
    return _webmasters().searchanalytics().query(siteUrl=site_url, body=body).execute()


def list_sitemaps(site_url: str) -> dict:
    """List submitted sitemaps for a property."""
    return _webmasters().sitemaps().list(siteUrl=site_url).execute()


def inspect_url(site_url: str, inspection_url: str) -> dict:
    """Run the URL Inspection API (indexing status, mobile usability, etc.)."""
    body = {"inspectionUrl": inspection_url, "siteUrl": site_url}
    return _searchconsole().urlInspection().index().inspect(body=body).execute()
