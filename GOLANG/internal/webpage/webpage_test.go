package webpage

import (
	"reflect"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func parse(t *testing.T, s string) *Page {
	t.Helper()
	root, err := html.Parse(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return extract(root, "https://example.com/")
}

func TestExtractBasics(t *testing.T) {
	p := parse(t, `<!doctype html><html><head>
		<title>  Best Running Shoes  </title>
		<meta name="description" content="  A guide to trail shoes.  ">
	</head><body>
		<nav>skip me nav</nav>
		<h1>Trail Running Shoes</h1>
		<h2>Cushioning</h2>
		<h2></h2>
		<h2>Cushioning</h2>
		<h3>Stack height</h3>
		<p>Choose a shoe with grip for <b>wet rock</b>.</p>
		<script>var junk = 1;</script>
		<footer>skip me footer</footer>
	</body></html>`)

	if p.Title != "Best Running Shoes" {
		t.Errorf("title = %q", p.Title)
	}
	if p.MetaDescription != "A guide to trail shoes." {
		t.Errorf("meta = %q", p.MetaDescription)
	}
	if !reflect.DeepEqual(p.H1, []string{"Trail Running Shoes"}) {
		t.Errorf("h1 = %v", p.H1)
	}
	// empty <h2> dropped, consecutive duplicate collapsed
	if !reflect.DeepEqual(p.H2, []string{"Cushioning"}) {
		t.Errorf("h2 = %v", p.H2)
	}
	if !reflect.DeepEqual(p.H3, []string{"Stack height"}) {
		t.Errorf("h3 = %v", p.H3)
	}
	if strings.Contains(p.Text, "junk") || strings.Contains(p.Text, "skip me") {
		t.Errorf("skipped elements leaked into text: %q", p.Text)
	}
	if !strings.Contains(p.Text, "Choose a shoe with grip for wet rock") {
		t.Errorf("body text = %q", p.Text)
	}
	if p.WordCount == 0 {
		t.Error("word count not computed")
	}
}

func TestExtractOgDescriptionFallback(t *testing.T) {
	p := parse(t, `<html><head>
		<meta property="og:description" content="from open graph">
	</head><body>x</body></html>`)
	if p.MetaDescription != "from open graph" {
		t.Errorf("meta = %q", p.MetaDescription)
	}
}

func TestExtractFirstTitleWins(t *testing.T) {
	p := parse(t, `<html><head><title>First</title><title>Second</title></head><body>x</body></html>`)
	if p.Title != "First" {
		t.Errorf("title = %q", p.Title)
	}
}

func TestCollapse(t *testing.T) {
	if got := collapse("  a\n\t b   c \n"); got != "a b c" {
		t.Errorf("collapse = %q", got)
	}
}

func TestAppendHeading(t *testing.T) {
	got := appendHeading(appendHeading(appendHeading(nil, "A"), "A"), "")
	if !reflect.DeepEqual(got, []string{"A"}) {
		t.Errorf("got %v", got)
	}
	got = appendHeading(got, "B")
	if !reflect.DeepEqual(got, []string{"A", "B"}) {
		t.Errorf("got %v", got)
	}
}
