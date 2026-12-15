"""Google Cloud Support API (Customer Care) — list/create support cases.

Docs: https://docs.cloud.google.com/support/docs/reference/rest
Requires the "Cloud Support API" enabled on the project and, for anything
beyond viewing (`cloudsupport.techSupportViewer`), the
`cloudsupport.techSupportEditor` IAM role. Case creation/escalation also
requires an active Standard/Enhanced/Premium support subscription on the
billing account — Basic (free) support can only browse public docs, not
open cases via this API.

Unlike the other services here (which use googleapiclient's discovery
client), this one calls the REST API directly with `requests` — there's no
stable discovery document for Cloud Support API in the installed
`google-api-python-client` version.
"""

import requests

from ..auth import get_credentials

_BASE = "https://cloudsupport.googleapis.com/v2"


def _headers() -> dict:
    creds = get_credentials()
    return {"Authorization": f"Bearer {creds.token}", "Content-Type": "application/json"}


def list_cases(parent: str, page_size: int = 20) -> dict:
    """List support cases. parent like "projects/PROJECT_NUMBER" (numeric
    project number, not the project ID string) or "organizations/ORG_ID"."""
    response = requests.get(
        f"{_BASE}/{parent}/cases",
        headers=_headers(),
        params={"pageSize": page_size},
        timeout=30,
    )
    response.raise_for_status()
    return response.json()


def get_case(name: str) -> dict:
    """Fetch one case. name like "projects/PROJECT_NUMBER/cases/CASE_ID"."""
    response = requests.get(f"{_BASE}/{name}", headers=_headers(), timeout=30)
    response.raise_for_status()
    return response.json()


def search_case_classifications(query: str) -> dict:
    """Find valid classification IDs for create_case (required field).

    query is free text, e.g. "billing" or "compute engine".
    """
    response = requests.get(
        f"{_BASE}/caseClassifications:search",
        headers=_headers(),
        params={"query": query},
        timeout=30,
    )
    response.raise_for_status()
    return response.json()


def create_case(
    parent: str,
    display_name: str,
    description: str,
    classification_id: str,
    priority: str = "P3",
) -> dict:
    """Open a new support case.

    parent: "projects/PROJECT_NUMBER" or "organizations/ORG_ID".
    classification_id: get one from search_case_classifications first.
    priority: "P0" (critical, prod down) to "P4" (low).
    """
    body = {
        "displayName": display_name,
        "description": description,
        "classification": {"id": classification_id},
        "priority": priority,
    }
    response = requests.post(f"{_BASE}/{parent}/cases", headers=_headers(), json=body, timeout=30)
    response.raise_for_status()
    return response.json()


def list_case_comments(case_name: str) -> dict:
    """List the comment/reply thread on a case."""
    response = requests.get(f"{_BASE}/{case_name}/comments", headers=_headers(), timeout=30)
    response.raise_for_status()
    return response.json()


def add_case_comment(case_name: str, body: str) -> dict:
    """Post a comment/reply on an existing case."""
    response = requests.post(
        f"{_BASE}/{case_name}/comments",
        headers=_headers(),
        json={"body": body},
        timeout=30,
    )
    response.raise_for_status()
    return response.json()
