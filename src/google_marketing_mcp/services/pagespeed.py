"""PageSpeed Insights API — Core Web Vitals (real-user CrUX field data) plus
Lighthouse lab scores. Plain API key, no OAuth."""

import requests

from ..config import PAGESPEED_API_KEY

_ENDPOINT = "https://www.googleapis.com/pagespeedonline/v5/runPagespeed"

_LAB_METRICS = [
    "largest-contentful-paint",
    "cumulative-layout-shift",
    "interaction-to-next-paint",
    "first-contentful-paint",
    "total-blocking-time",
    "speed-index",
]


def _run(url: str, strategy: str, categories: list[str]) -> dict:
    if not PAGESPEED_API_KEY:
        raise RuntimeError(
            "PAGESPEED_API_KEY (or GOOGLE_API_KEY) not set. Create one at "
            "https://console.cloud.google.com/apis/credentials with the "
            "PageSpeed Insights API enabled."
        )
    params = {"url": url, "key": PAGESPEED_API_KEY, "strategy": strategy}
    if categories:
        params["category"] = categories
    response = requests.get(_ENDPOINT, params=params, timeout=30)
    response.raise_for_status()
    return response.json()


def core_web_vitals(url: str, strategy: str = "mobile") -> dict:
    """Real-user Core Web Vitals (CrUX field data) for a URL: LCP, INP, CLS,
    FCP, TTFB — both for the exact page and the whole origin.

    strategy: "mobile" or "desktop".
    """
    data = _run(url, strategy, categories=[])

    def _metrics(experience: dict) -> dict:
        return {
            name: {"percentile": m.get("percentile"), "category": m.get("category")}
            for name, m in experience.get("metrics", {}).items()
        }

    page_experience = data.get("loadingExperience", {})
    origin_experience = data.get("originLoadingExperience", {})
    return {
        "url": data.get("id", url),
        "page_overall_category": page_experience.get("overall_category"),
        "page_metrics": _metrics(page_experience),
        "origin_overall_category": origin_experience.get("overall_category"),
        "origin_metrics": _metrics(origin_experience),
    }


def lighthouse_report(url: str, strategy: str = "mobile", categories: list[str] | None = None) -> dict:
    """Lab-data Lighthouse scores (performance, seo, accessibility,
    best-practices) plus the lab-measured Core Web Vitals audits."""
    cats = categories or ["performance", "seo", "accessibility", "best-practices"]
    data = _run(url, strategy, categories=cats)
    lighthouse = data.get("lighthouseResult", {})
    audits = lighthouse.get("audits", {})
    return {
        "url": url,
        "categories": {
            key: {"score": val.get("score"), "title": val.get("title")}
            for key, val in lighthouse.get("categories", {}).items()
        },
        "core_web_vitals_lab": {
            key: {"value": audits[key].get("displayValue"), "score": audits[key].get("score")}
            for key in _LAB_METRICS
            if key in audits
        },
    }
