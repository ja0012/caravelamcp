"""Google Ads tools.

Requires a developer token from https://ads.google.com/aw/apicenter
(GOOGLE_ADS_DEVELOPER_TOKEN env var). A brand-new token works instantly in
TEST access level against a test manager account; PRODUCTION access to real
accounts requires Google's review (usually a few days, separate from — and
generally faster than — the Business Profile API approval).
"""

import json

from google.ads.googleads.client import GoogleAdsClient
from google.ads.googleads.errors import GoogleAdsException

from ..auth import get_credentials
from ..config import CLIENT_SECRETS_FILE, GOOGLE_ADS_DEVELOPER_TOKEN, GOOGLE_ADS_LOGIN_CUSTOMER_ID


def _client() -> GoogleAdsClient:
    if not GOOGLE_ADS_DEVELOPER_TOKEN:
        raise RuntimeError(
            "GOOGLE_ADS_DEVELOPER_TOKEN not set. Get one at "
            "https://ads.google.com/aw/apicenter (Test access works "
            "immediately for a test manager account)."
        )
    secrets = json.loads(open(CLIENT_SECRETS_FILE).read())["installed"]
    creds = get_credentials()
    config = {
        "developer_token": GOOGLE_ADS_DEVELOPER_TOKEN,
        "client_id": secrets["client_id"],
        "client_secret": secrets["client_secret"],
        "refresh_token": creds.refresh_token,
        "use_proto_plus": True,
    }
    if GOOGLE_ADS_LOGIN_CUSTOMER_ID:
        config["login_customer_id"] = GOOGLE_ADS_LOGIN_CUSTOMER_ID
    return GoogleAdsClient.load_from_dict(config)


def list_accessible_customers() -> list[str]:
    """List every Ads customer ID (account) this refresh token can access."""
    client = _client()
    service = client.get_service("CustomerService")
    return list(service.list_accessible_customers().resource_names)


def run_gaql(customer_id: str, query: str) -> list[dict]:
    """Run a raw GAQL query against one customer account.

    Example query: "SELECT campaign.name, metrics.clicks, metrics.impressions
    FROM campaign WHERE segments.date DURING LAST_7_DAYS"
    """
    client = _client()
    service = client.get_service("GoogleAdsService")
    try:
        stream = service.search_stream(customer_id=customer_id, query=query)
        rows = []
        for batch in stream:
            for row in batch.results:
                rows.append(json.loads(type(row).to_json(row)))
        return rows
    except GoogleAdsException as ex:
        raise RuntimeError(
            f"Google Ads API error: {ex.error.code().name} — "
            f"{[e.message for e in ex.failure.errors]}"
        ) from ex
