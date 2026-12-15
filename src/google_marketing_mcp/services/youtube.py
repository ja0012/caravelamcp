"""YouTube Data API v3 tools (read-only: search, channel/video stats, comments)."""

from googleapiclient.discovery import build

from ..auth import get_credentials


def _youtube():
    return build("youtube", "v3", credentials=get_credentials(), cache_discovery=False)


def search_videos(query: str, max_results: int = 10, order: str = "relevance") -> dict:
    """Search YouTube videos.

    order: "relevance", "date", "viewCount", "rating", "title".
    """
    return (
        _youtube()
        .search()
        .list(part="snippet", q=query, type="video", maxResults=max_results, order=order)
        .execute()
    )


def get_channel_stats(channel_id: str) -> dict:
    """Subscriber count, view count, video count and snippet for a channel.

    channel_id looks like "UCxxxxxxxxxxxxxxxxxxxxxx". Use search_videos or
    list_channel_videos first if you only have a handle/name.
    """
    return (
        _youtube()
        .channels()
        .list(part="snippet,statistics,contentDetails", id=channel_id)
        .execute()
    )


def list_channel_videos(channel_id: str, max_results: int = 25) -> dict:
    """List a channel's uploaded videos, most recent first."""
    channel = (
        _youtube().channels().list(part="contentDetails", id=channel_id).execute()
    )
    items = channel.get("items", [])
    if not items:
        return {"items": []}
    uploads_playlist = items[0]["contentDetails"]["relatedPlaylists"]["uploads"]
    return (
        _youtube()
        .playlistItems()
        .list(part="snippet,contentDetails", playlistId=uploads_playlist, maxResults=max_results)
        .execute()
    )


def get_video_stats(video_id: str) -> dict:
    """View/like/comment counts, duration and snippet for one video."""
    return (
        _youtube()
        .videos()
        .list(part="snippet,statistics,contentDetails", id=video_id)
        .execute()
    )


def list_video_comments(video_id: str, max_results: int = 20) -> dict:
    """Top-level comment threads on a video, most relevant first."""
    return (
        _youtube()
        .commentThreads()
        .list(part="snippet", videoId=video_id, maxResults=max_results, order="relevance")
        .execute()
    )
