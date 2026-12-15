"""Google Drive tools (read-only: search, metadata, content)."""

import io

from googleapiclient.discovery import build
from googleapiclient.http import MediaIoBaseDownload

from ..auth import get_credentials

_EXPORTABLE_MIME = {
    "application/vnd.google-apps.document": "text/plain",
    "application/vnd.google-apps.spreadsheet": "text/csv",
    "application/vnd.google-apps.presentation": "text/plain",
}


def _drive():
    return build("drive", "v3", credentials=get_credentials(), cache_discovery=False)


def search_files(query: str, page_size: int = 20) -> list[dict]:
    """Search files with Drive query syntax, e.g. "name contains 'briefing'"."""
    service = _drive()
    resp = (
        service.files()
        .list(q=query, pageSize=page_size, fields="files(id,name,mimeType,modifiedTime,webViewLink)")
        .execute()
    )
    return resp.get("files", [])


def get_file_metadata(file_id: str) -> dict:
    """Get metadata for one file."""
    return (
        _drive()
        .files()
        .get(fileId=file_id, fields="id,name,mimeType,modifiedTime,size,webViewLink")
        .execute()
    )


def read_file_content(file_id: str) -> str:
    """Read a file's text content. Google Docs/Sheets/Slides are exported as text/csv."""
    service = _drive()
    meta = service.files().get(fileId=file_id, fields="mimeType").execute()
    mime_type = meta["mimeType"]

    buf = io.BytesIO()
    if mime_type in _EXPORTABLE_MIME:
        request = service.files().export_media(fileId=file_id, mimeType=_EXPORTABLE_MIME[mime_type])
    else:
        request = service.files().get_media(fileId=file_id)

    downloader = MediaIoBaseDownload(buf, request)
    done = False
    while not done:
        _, done = downloader.next_chunk()
    return buf.getvalue().decode("utf-8", errors="replace")
