"""Configuration and OAuth scopes for the unified Google marketing MCP server."""

import os
from pathlib import Path

PROJECT_DIR = Path(__file__).resolve().parents[2]

CLIENT_SECRETS_FILE = os.environ.get(
    "GOOGLE_CLIENT_SECRETS_FILE",
    "/home/jaugusto/Documents/client_secrets.json",
)

TOKENS_FILE = Path(
    os.environ.get("GOOGLE_MARKETING_MCP_TOKENS_FILE", str(PROJECT_DIR / ".tokens.json"))
)

# One consent screen, one refresh token, all scopes below.
SCOPES = [
    # Search Console (read + manage sites/sitemaps)
    "https://www.googleapis.com/auth/webmasters",
    # GA4 (read)
    "https://www.googleapis.com/auth/analytics.readonly",
    # Tag Manager (read + edit containers)
    "https://www.googleapis.com/auth/tagmanager.readonly",
    "https://www.googleapis.com/auth/tagmanager.edit.containers",
    # Google Ads
    "https://www.googleapis.com/auth/adwords",
    # Business Profile
    "https://www.googleapis.com/auth/business.manage",
    # Gmail (read, send, label/archive — not permanent delete)
    "https://www.googleapis.com/auth/gmail.modify",
    "https://www.googleapis.com/auth/gmail.send",
    # Drive (read-only by default; widen if write access is needed later)
    "https://www.googleapis.com/auth/drive.readonly",
    # Calendar
    "https://www.googleapis.com/auth/calendar",
    # YouTube Data API (read-only: search, stats, comments)
    "https://www.googleapis.com/auth/youtube.readonly",
    # Cloud Support API (case management)
    "https://www.googleapis.com/auth/cloud-platform",
]

GOOGLE_ADS_DEVELOPER_TOKEN = os.environ.get("GOOGLE_ADS_DEVELOPER_TOKEN", "")
GOOGLE_ADS_LOGIN_CUSTOMER_ID = os.environ.get("GOOGLE_ADS_LOGIN_CUSTOMER_ID", "")

MOCK_GBP = os.environ.get("GBP_MOCK_MODE", "true").lower() in ("1", "true", "yes")

# Plain API-key auth (no OAuth) — both fall back to a shared GOOGLE_API_KEY
# if the service-specific var isn't set, since it's common to enable both
# APIs on the same GCP API key.
GOOGLE_API_KEY = os.environ.get("GOOGLE_API_KEY", "")
PAGESPEED_API_KEY = os.environ.get("PAGESPEED_API_KEY", GOOGLE_API_KEY)
GEMINI_API_KEY = os.environ.get("GEMINI_API_KEY", GOOGLE_API_KEY)
