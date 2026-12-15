"""Google Tag Manager tools.

Resource paths follow the GTM API convention, e.g.:
  account:      "accounts/123"
  container:    "accounts/123/containers/456"
  workspace:    "accounts/123/containers/456/workspaces/789"
"""

from googleapiclient.discovery import build

from ..auth import get_credentials


def _gtm():
    return build("tagmanager", "v2", credentials=get_credentials(), cache_discovery=False)


def list_accounts() -> dict:
    """List every GTM account this user can access."""
    return _gtm().accounts().list().execute()


def list_containers(account_path: str) -> dict:
    """List containers in an account. account_path like 'accounts/123'."""
    return _gtm().accounts().containers().list(parent=account_path).execute()


def list_workspaces(container_path: str) -> dict:
    """List workspaces in a container. container_path like 'accounts/123/containers/456'."""
    return _gtm().accounts().containers().workspaces().list(parent=container_path).execute()


def list_tags(workspace_path: str) -> dict:
    """List tags in a workspace."""
    return _gtm().accounts().containers().workspaces().tags().list(parent=workspace_path).execute()


def list_triggers(workspace_path: str) -> dict:
    """List triggers in a workspace."""
    return (
        _gtm().accounts().containers().workspaces().triggers().list(parent=workspace_path).execute()
    )


def list_versions(container_path: str) -> dict:
    """List published/saved versions of a container."""
    return _gtm().accounts().containers().version_headers().list(parent=container_path).execute()
