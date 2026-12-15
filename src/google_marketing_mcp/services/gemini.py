"""Gemini API — text generation via a plain API key, no OAuth."""

import requests

from ..config import GEMINI_API_KEY

_ENDPOINT = "https://generativelanguage.googleapis.com/v1beta/models/{model}:generateContent"


def generate_content(prompt: str, model: str = "gemini-2.0-flash") -> str:
    """Generate text with Gemini. model examples: "gemini-2.0-flash" (fast,
    cheap), "gemini-1.5-pro" (higher quality)."""
    if not GEMINI_API_KEY:
        raise RuntimeError(
            "GEMINI_API_KEY (or GOOGLE_API_KEY) not set. Create one at "
            "https://aistudio.google.com/apikey"
        )
    url = _ENDPOINT.format(model=model)
    response = requests.post(
        url,
        params={"key": GEMINI_API_KEY},
        json={"contents": [{"parts": [{"text": prompt}]}]},
        timeout=60,
    )
    response.raise_for_status()
    data = response.json()
    candidates = data.get("candidates", [])
    if not candidates:
        raise RuntimeError(f"Gemini returned no candidates: {data}")
    parts = candidates[0].get("content", {}).get("parts", [])
    return "".join(part.get("text", "") for part in parts)


def analyze_seo_content(content: str, target_keyword: str, model: str = "gemini-2.0-flash") -> str:
    """Ask Gemini to review a piece of content for on-page SEO against a
    target keyword: strengths, weaknesses, and concrete suggestions."""
    prompt = (
        "Você é um analista de SEO. Avalie o conteúdo abaixo para a palavra-"
        f'chave alvo "{target_keyword}". Aponte pontos fortes, pontos fracos '
        "e sugestões de melhoria objetivas (títulos, headings, densidade de "
        "palavra-chave, intenção de busca, estrutura).\n\nCONTEÚDO:\n" + content
    )
    return generate_content(prompt, model=model)
