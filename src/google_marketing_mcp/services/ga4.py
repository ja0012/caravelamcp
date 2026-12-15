"""GA4 tools (Analytics Data API for reports, Admin API for account/property info).

Both client libraries are imported lazily inside the functions below —
importing them at module load time adds ~7s to server startup (mostly
`google.analytics.admin_v1beta`), which is slow enough that MCP clients can
time out the handshake before the process ever gets to respond.
"""

from ..auth import get_credentials


def _data_client():
    from google.analytics.data_v1beta import BetaAnalyticsDataClient

    return BetaAnalyticsDataClient(credentials=get_credentials())


def _admin_client():
    from google.analytics.admin_v1beta import AnalyticsAdminServiceClient

    return AnalyticsAdminServiceClient(credentials=get_credentials())


def list_account_summaries() -> list[dict]:
    """List every GA4 account + property this account can access."""
    client = _admin_client()
    return [
        {
            "account": s.account,
            "display_name": s.display_name,
            "property_summaries": [
                {"property": p.property, "display_name": p.display_name}
                for p in s.property_summaries
            ],
        }
        for s in client.list_account_summaries()
    ]


def run_report(
    property_id: str,
    dimensions: list[str],
    metrics: list[str],
    start_date: str = "28daysAgo",
    end_date: str = "today",
    row_limit: int = 100,
) -> dict:
    """Run a GA4 report. property_id like "123456789" (no "properties/" prefix needed)."""
    from google.analytics.data_v1beta.types import DateRange, Dimension, Metric, RunReportRequest

    if not property_id.startswith("properties/"):
        property_id = f"properties/{property_id}"

    request = RunReportRequest(
        property=property_id,
        dimensions=[Dimension(name=d) for d in dimensions],
        metrics=[Metric(name=m) for m in metrics],
        date_ranges=[DateRange(start_date=start_date, end_date=end_date)],
        limit=row_limit,
    )
    response = _data_client().run_report(request)
    return {
        "dimension_headers": [h.name for h in response.dimension_headers],
        "metric_headers": [h.name for h in response.metric_headers],
        "rows": [
            {
                "dimensions": [v.value for v in row.dimension_values],
                "metrics": [v.value for v in row.metric_values],
            }
            for row in response.rows
        ],
        "row_count": response.row_count,
    }


def run_realtime_report(
    property_id: str,
    dimensions: list[str],
    metrics: list[str],
) -> dict:
    """Run a GA4 realtime report (active users right now)."""
    from google.analytics.data_v1beta.types import Dimension, Metric, RunRealtimeReportRequest

    if not property_id.startswith("properties/"):
        property_id = f"properties/{property_id}"

    request = RunRealtimeReportRequest(
        property=property_id,
        dimensions=[Dimension(name=d) for d in dimensions],
        metrics=[Metric(name=m) for m in metrics],
    )
    response = _data_client().run_realtime_report(request)
    return {
        "dimension_headers": [h.name for h in response.dimension_headers],
        "metric_headers": [h.name for h in response.metric_headers],
        "rows": [
            {
                "dimensions": [v.value for v in row.dimension_values],
                "metrics": [v.value for v in row.metric_values],
            }
            for row in response.rows
        ],
    }
