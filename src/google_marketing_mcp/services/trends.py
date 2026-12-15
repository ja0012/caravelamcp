"""Google Trends tools — no official API, no OAuth. Uses pytrends for
interest-over-time/related-queries, and the trends.google.com/trending RSS
feed for daily trending searches (the old dailytrends JSON endpoint that
pytrends.trending_searches() relies on was discontinued by Google — it
404s now)."""

import re
from xml.etree import ElementTree

import requests
from pytrends.request import TrendReq


def _client() -> TrendReq:
    return TrendReq(hl="pt-BR", tz=180)


def interest_over_time(keywords: list[str], timeframe: str = "today 12-m", geo: str = "BR") -> dict:
    """Interest scores (0-100) over time for up to 5 keywords."""
    pytrends = _client()
    pytrends.build_payload(keywords[:5], timeframe=timeframe, geo=geo)
    df = pytrends.interest_over_time()
    if df.empty:
        return {"rows": []}
    df = df.drop(columns=["isPartial"], errors="ignore")
    return {"rows": [{"date": str(idx), **row.to_dict()} for idx, row in df.iterrows()]}


def related_queries(keyword: str, timeframe: str = "today 12-m", geo: str = "BR") -> dict:
    """Rising and top related search queries for a keyword."""
    pytrends = _client()
    pytrends.build_payload([keyword], timeframe=timeframe, geo=geo)
    result = pytrends.related_queries().get(keyword, {})
    return {
        "top": result.get("top").to_dict("records") if result.get("top") is not None else [],
        "rising": result.get("rising").to_dict("records") if result.get("rising") is not None else [],
    }


_NS = {"ht": "https://trends.google.com/trending/rss"}


def trending_now(geo: str = "BR", hl: str = "pt-BR") -> dict:
    """Today's trending searches for a country, via the trends.google.com/trending RSS feed."""
    resp = requests.get(
        "https://trends.google.com/trending/rss",
        params={"geo": geo.upper(), "hl": hl},
        headers={"User-Agent": "Mozilla/5.0"},
        timeout=10,
    )
    resp.raise_for_status()
    root = ElementTree.fromstring(resp.text)

    trending = []
    for item in root.iter("item"):
        title = item.findtext("title", default="")
        traffic = item.findtext("ht:approx_traffic", default="", namespaces=_NS)
        news_titles = [
            n.findtext("ht:news_item_title", default="", namespaces=_NS)
            for n in item.findall("ht:news_item", namespaces=_NS)
        ]
        trending.append(
            {
                "query": title,
                "approx_traffic": traffic,
                "related_news": [t for t in news_titles if t],
            }
        )
    return {"trending": trending}
