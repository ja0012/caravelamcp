"""Gmail tools (read, search, send)."""

import base64
from email.mime.text import MIMEText

from googleapiclient.discovery import build

from ..auth import get_credentials


def _gmail():
    return build("gmail", "v1", credentials=get_credentials(), cache_discovery=False)


def search_messages(query: str, max_results: int = 20) -> list[dict]:
    """Search messages with Gmail search syntax, e.g. 'from:x@y.com is:unread'."""
    service = _gmail()
    resp = service.users().messages().list(userId="me", q=query, maxResults=max_results).execute()
    return resp.get("messages", [])


def get_message(message_id: str) -> dict:
    """Fetch one message (headers + snippet) by id."""
    service = _gmail()
    msg = service.users().messages().get(userId="me", id=message_id, format="metadata").execute()
    headers = {h["name"]: h["value"] for h in msg.get("payload", {}).get("headers", [])}
    return {"id": msg["id"], "snippet": msg.get("snippet"), "headers": headers}


def send_message(to: str, subject: str, body: str) -> dict:
    """Send a plain-text email."""
    service = _gmail()
    mime = MIMEText(body)
    mime["to"] = to
    mime["subject"] = subject
    raw = base64.urlsafe_b64encode(mime.as_bytes()).decode()
    return service.users().messages().send(userId="me", body={"raw": raw}).execute()
