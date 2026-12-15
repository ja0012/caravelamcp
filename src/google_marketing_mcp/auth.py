"""Shared OAuth2 credentials for every Google API used by this server.

One consent flow, one refresh token, reused across Search Console, GA4,
Tag Manager, Ads, Business Profile, Gmail, and Drive.
"""

import json

from google.auth.transport.requests import Request
from google.oauth2.credentials import Credentials
from google_auth_oauthlib.flow import InstalledAppFlow

from .config import CLIENT_SECRETS_FILE, SCOPES, TOKENS_FILE


def _load_cached_credentials() -> Credentials | None:
    if not TOKENS_FILE.exists():
        return None
    data = json.loads(TOKENS_FILE.read_text())
    return Credentials.from_authorized_user_info(data, SCOPES)


def _save_credentials(creds: Credentials) -> None:
    TOKENS_FILE.write_text(creds.to_json())
    TOKENS_FILE.chmod(0o600)


def get_credentials() -> Credentials:
    """Return valid credentials, refreshing silently if possible.

    Raises RuntimeError if no cached token exists — run `python -m
    google_marketing_mcp.authenticate` once first to do the interactive
    consent flow.
    """
    creds = _load_cached_credentials()

    if creds and creds.valid:
        return creds

    if creds and creds.expired and creds.refresh_token:
        creds.refresh(Request())
        _save_credentials(creds)
        return creds

    raise RuntimeError(
        "No valid Google credentials found. Run once from a machine with a "
        "browser: `python -m google_marketing_mcp.authenticate`"
    )


def run_interactive_auth() -> None:
    """One-time interactive consent flow. Opens a browser, saves the refresh token."""
    flow = InstalledAppFlow.from_client_secrets_file(CLIENT_SECRETS_FILE, SCOPES)
    creds = flow.run_local_server(port=0)
    _save_credentials(creds)
    print(f"Saved credentials to {TOKENS_FILE}")
