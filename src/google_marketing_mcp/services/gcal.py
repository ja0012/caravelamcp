"""Google Calendar tools."""

from googleapiclient.discovery import build

from ..auth import get_credentials


def _calendar():
    return build("calendar", "v3", credentials=get_credentials(), cache_discovery=False)


def list_calendars() -> list[dict]:
    """List every calendar this account can access."""
    resp = _calendar().calendarList().list().execute()
    return resp.get("items", [])


def list_events(
    calendar_id: str = "primary",
    time_min: str | None = None,
    time_max: str | None = None,
    max_results: int = 20,
) -> list[dict]:
    """List upcoming events. time_min/time_max are RFC3339, e.g. '2026-08-01T00:00:00Z'."""
    resp = (
        _calendar()
        .events()
        .list(
            calendarId=calendar_id,
            timeMin=time_min,
            timeMax=time_max,
            maxResults=max_results,
            singleEvents=True,
            orderBy="startTime",
        )
        .execute()
    )
    return resp.get("items", [])


def create_event(
    summary: str,
    start: str,
    end: str,
    calendar_id: str = "primary",
    description: str = "",
    location: str = "",
) -> dict:
    """Create an event. start/end are RFC3339 datetimes, e.g. '2026-08-05T15:00:00-03:00'."""
    body = {
        "summary": summary,
        "description": description,
        "location": location,
        "start": {"dateTime": start},
        "end": {"dateTime": end},
    }
    return _calendar().events().insert(calendarId=calendar_id, body=body).execute()
