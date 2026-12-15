// Package webpage fetches a public web page and reduces it to the parts
// that matter for an SEO content brief: title, meta description,
// headings and the visible body text. It is deliberately small — no
// readability heuristics, no boilerplate stripping beyond dropping
// obvious non-content elements (script, style, nav, header, footer).
//
// Fetching third-party HTML is a normal operation for an SEO tool
// (analysing what competitors published), but it is still an outbound
// request to an arbitrary host: the client sends an identifying
// User-Agent, times out at 15s, caps the body at 2 MiB and follows only
// http/https. Some sites block automated requests; that surfaces as a
// plain error the caller can report.
package webpage

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	userAgent = "Mozilla/5.0 (compatible; caravelamcp/0.1; +https://github.com/ja0012/caravelamcp)"
	maxBody   = 2 << 20 // 2 MiB
)

// Page is the extracted content of one URL.
type Page struct {
	URL             string   `json:"url"`
	Title           string   `json:"title"`
	MetaDescription string   `json:"meta_description,omitempty"`
	H1              []string `json:"h1,omitempty"`
	H2              []string `json:"h2,omitempty"`
	H3              []string `json:"h3,omitempty"`
	Text            string   `json:"text"`
	WordCount       int      `json:"word_count"`
}

// Fetch retrieves rawURL and extracts its Page. A non-2xx response, a
// timeout or a body that is not HTML is returned as an error.
func Fetch(ctx context.Context, rawURL string) (*Page, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("not an http(s) URL: %q", rawURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")

	client := &http.Client{Timeout: 15e9} // 15s
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", u.Host, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fetching %s: HTTP %s", u.String(), resp.Status)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "html") {
		return nil, fmt.Errorf("fetching %s: not HTML (Content-Type %q)", u.String(), ct)
	}

	root, err := html.Parse(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", u.String(), err)
	}
	return extract(root, u.String()), nil
}

// extract reduces a parsed HTML tree to a Page. Split from Fetch so the
// content extraction can be tested without a network round trip.
func extract(root *html.Node, urlStr string) *Page {
	p := &Page{URL: urlStr}
	var text strings.Builder
	walk(root, p, &text)

	p.Text = collapse(text.String())
	p.WordCount = len(strings.Fields(p.Text))
	p.Title = strings.TrimSpace(p.Title)
	return p
}

// skip lists elements whose subtree is not body content.
var skip = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Noscript: true,
	atom.Nav: true, atom.Header: true, atom.Footer: true,
	atom.Template: true, atom.Svg: true,
}

func walk(n *html.Node, p *Page, text *strings.Builder) {
	if n.Type == html.ElementNode && skip[n.DataAtom] {
		return
	}

	if n.Type == html.ElementNode {
		switch n.DataAtom {
		case atom.Title:
			if p.Title == "" {
				p.Title = nodeText(n)
			}
			return
		case atom.Meta:
			var name, content string
			for _, a := range n.Attr {
				switch strings.ToLower(a.Key) {
				case "name", "property":
					name = strings.ToLower(a.Val)
				case "content":
					content = a.Val
				}
			}
			if (name == "description" || name == "og:description") && p.MetaDescription == "" {
				p.MetaDescription = strings.TrimSpace(content)
			}
			return
		case atom.H1:
			p.H1 = appendHeading(p.H1, nodeText(n))
		case atom.H2:
			p.H2 = appendHeading(p.H2, nodeText(n))
		case atom.H3:
			p.H3 = appendHeading(p.H3, nodeText(n))
		}
	}

	if n.Type == html.TextNode {
		text.WriteString(n.Data)
		text.WriteByte(' ')
	}

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, p, text)
	}
}

// nodeText returns the concatenated, whitespace-collapsed text of a
// node's subtree.
func nodeText(n *html.Node) string {
	var b strings.Builder
	var rec func(*html.Node)
	rec = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(n)
	return collapse(b.String())
}

// collapse trims and folds every run of whitespace to a single space.
func collapse(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// appendHeading adds h to the list unless it is empty (decorative empty
// <h2></h2> tags are common) or a duplicate of the previous entry.
func appendHeading(list []string, h string) []string {
	if h == "" || (len(list) > 0 && list[len(list)-1] == h) {
		return list
	}
	return append(list, h)
}
