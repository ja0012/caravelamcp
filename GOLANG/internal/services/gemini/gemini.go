// Package gemini provides Gemini text-generation tools: free-form
// generation, and an on-page-SEO review of a piece of content against a
// target keyword. Plain API key (GeminiApiKey, falling back to
// GoogleApiKey); no OAuth. The key's Cloud project must have the
// Generative Language API enabled.
package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"caravelamcp/internal/config"
	"caravelamcp/internal/webpage"
)

const endpointTemplate = "https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent"

type generateContentRequest struct {
	Contents []content `json:"contents"`
}

type content struct {
	Parts []part `json:"parts"`
}

type part struct {
	Text string `json:"text"`
}

type generateContentResponse struct {
	Candidates []struct {
		Content struct {
			Parts []part `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

type GenerateContentArgs struct {
	config.AccountArg
	Prompt string `json:"prompt" jsonschema:"the instruction or question to send to the model"`
	Model  string `json:"model,omitempty" jsonschema:"e.g. gemini-2.0-flash (fast, cheap) or gemini-1.5-pro (higher quality); defaults to gemini-2.0-flash"`
}

// GenerateContent generates text with Gemini.
func GenerateContent(ctx context.Context, args GenerateContentArgs) (any, error) {
	text, err := Generate(ctx, args.Prompt, args.Model)
	if err != nil {
		return nil, err
	}
	// Wrapped, not a bare string — see AGENT NOTE in
	// internal/services/ga4/ga4.go's ListAccountSummaries (primitive
	// top-level Out values hit the same client-side validation issue as
	// bare arrays).
	return map[string]any{"content": text}, nil
}

// Generate is the typed core behind GenerateContent, also used by the
// research_* and content_* tools. An empty model defaults to
// gemini-2.0-flash.
func Generate(ctx context.Context, prompt, model string) (string, error) {
	if config.GeminiAPIKeyFor(config.AccountFromContext(ctx)) == "" {
		return "", fmt.Errorf(
			"GEMINI_API_KEY (or GOOGLE_API_KEY) not set. Create one at https://aistudio.google.com/apikey")
	}
	if model == "" {
		model = "gemini-2.0-flash"
	}

	reqBody := generateContentRequest{Contents: []content{{Parts: []part{{Text: prompt}}}}}
	b, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}

	endpoint := fmt.Sprintf(endpointTemplate, model)
	q := url.Values{"key": {config.GeminiAPIKeyFor(config.AccountFromContext(ctx))}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"?"+q.Encode(), bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("gemini generate_content: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("gemini generate_content: API error %s: %s", resp.Status, string(data))
	}

	var out generateContentResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("gemini generate_content: parsing response: %w", err)
	}
	if len(out.Candidates) == 0 {
		return "", fmt.Errorf("gemini generate_content: Gemini returned no candidates: %s", string(data))
	}

	var text bytes.Buffer
	for _, p := range out.Candidates[0].Content.Parts {
		text.WriteString(p.Text)
	}
	return text.String(), nil
}

type AnalyzeSEOContentArgs struct {
	config.AccountArg
	Content       string `json:"content,omitempty" jsonschema:"the content to review; give this OR url"`
	URL           string `json:"url,omitempty" jsonschema:"a page to fetch and review instead of pasting content"`
	TargetKeyword string `json:"target_keyword" jsonschema:"the keyword the content should rank for"`
	Model         string `json:"model,omitempty" jsonschema:"defaults to gemini-2.0-flash"`
}

// AnalyzeSEOContent asks Gemini to review a piece of content for on-page
// SEO against a target keyword: strengths, weaknesses, and concrete
// suggestions. The content is taken from Content, or fetched from URL
// when Content is empty.
func AnalyzeSEOContent(ctx context.Context, args AnalyzeSEOContentArgs) (any, error) {
	text := args.Content
	var pageContext string
	if strings.TrimSpace(text) == "" {
		if strings.TrimSpace(args.URL) == "" {
			return nil, fmt.Errorf("gemini analyze_seo_content: give content or url")
		}
		page, err := webpage.Fetch(ctx, args.URL)
		if err != nil {
			return nil, fmt.Errorf("gemini analyze_seo_content: %w", err)
		}
		text = page.Text
		pageContext = fmt.Sprintf("URL: %s\nTITLE: %s\nMETA: %s\nH1: %s\nH2: %s\n\n",
			page.URL, page.Title, page.MetaDescription,
			strings.Join(page.H1, " | "), strings.Join(page.H2, " | "))
	}

	prompt := fmt.Sprintf(
		"Você é um analista de SEO. Avalie o conteúdo abaixo para a palavra-"+
			"chave alvo \"%s\". Aponte pontos fortes, pontos fracos "+
			"e sugestões de melhoria objetivas (títulos, headings, densidade de "+
			"palavra-chave, intenção de busca, estrutura).\n\n%sCONTEÚDO:\n%s",
		args.TargetKeyword, pageContext, text,
	)
	return GenerateContent(ctx, GenerateContentArgs{Prompt: prompt, Model: args.Model})
}
