"""Google Business Profile tools.

Real access requires Google's GBP API approval (verified profile 60+ days
old, application review — see https://developers.google.com/my-business/content/prereqs).
Until GBP_MOCK_MODE=false is set (after approval), every tool returns
realistic placeholder data so the rest of the workflow can be built/tested now.
"""

from googleapiclient.discovery import build

from ..auth import get_credentials
from ..config import MOCK_GBP

_MOCK_ACCOUNTS = {
    "accounts": [
        {"name": "accounts/000000000", "accountName": "[MOCK] Minha Empresa", "type": "PERSONAL"}
    ]
}

_MOCK_LOCATIONS = {
    "locations": [
        {
            "name": "locations/111111111",
            "title": "[MOCK] Unidade Centro",
            "storefrontAddress": {"addressLines": ["Rua Exemplo, 123"]},
        }
    ]
}

_MOCK_REVIEWS = {
    "reviews": [
        {
            "reviewId": "mock-review-1",
            "starRating": "FIVE",
            "comment": "[MOCK] Ótimo atendimento!",
            "reviewer": {"displayName": "Cliente Exemplo"},
        }
    ]
}


def _account_mgmt():
    return build(
        "mybusinessaccountmanagement", "v1", credentials=get_credentials(), cache_discovery=False
    )


def _business_info():
    return build(
        "mybusinessbusinessinformation", "v1", credentials=get_credentials(), cache_discovery=False
    )


def list_accounts() -> dict:
    """List Business Profile accounts this user manages."""
    if MOCK_GBP:
        return _MOCK_ACCOUNTS
    return _account_mgmt().accounts().list().execute()


def list_locations(account_name: str) -> dict:
    """List locations under an account. account_name like 'accounts/123'."""
    if MOCK_GBP:
        return _MOCK_LOCATIONS
    return (
        _business_info()
        .accounts()
        .locations()
        .list(parent=account_name, readMask="name,title,storefrontAddress")
        .execute()
    )


def get_unreplied_reviews(location_name: str) -> dict:
    """List reviews for a location that have no owner reply yet.

    Note: reviews live on the legacy My Business API (v4), which is what
    real GBP API access unlocks — this stays mocked until then.
    """
    if MOCK_GBP:
        return _MOCK_REVIEWS
    raise NotImplementedError(
        "Legacy My Business v4 reviews endpoint — wire up once GBP API access is approved."
    )
