package products

import (
	"os"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseSearch(t *testing.T) {
	res, err := ParseSearch(fixture(t, "search.html"), "webmethods", 1, 30)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 9 || res.Range != "1-9" {
		t.Errorf("total/range = %d/%q, want 9/1-9", res.Total, res.Range)
	}
	if res.ResultsCount != 3 || len(res.Results) != 3 {
		t.Fatalf("results = %d, want 3 (fixture is trimmed to 3 cards)", res.ResultsCount)
	}
	first := res.Results[0]
	if first.Title != "webMethods B2B" || first.Slug != "webmethods-b2b" ||
		first.URL != "https://www.ibm.com/products/webmethods-b2b" {
		t.Errorf("first card = %+v", first)
	}
	if !strings.HasPrefix(first.Description, "IBM webMethods B2B is B2B integration software") {
		t.Errorf("description = %q", first.Description)
	}
	if first.Tags == nil {
		t.Error("Tags must be a non-nil slice for stable JSON")
	}
}

func TestParseSearch_Empty(t *testing.T) {
	res, err := ParseSearch(`<div data-region="results"></div>`, "zzz", 2, 10)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 0 || res.Range != "0-0" || res.Results == nil || len(res.Results) != 0 {
		t.Errorf("empty result = %+v", res)
	}
}

func TestSlugFromURL(t *testing.T) {
	cases := map[string]string{
		"https://www.ibm.com/products/mq":                           "mq",
		"https://www.ibm.com/products/integration/flow-pilot/?x=1":  "integration/flow-pilot",
		"https://www.ibm.com/products/webmethods-integration#intro": "webmethods-integration",
	}
	for in, want := range cases {
		if got := SlugFromURL(in); got != want {
			t.Errorf("SlugFromURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseSuggestions(t *testing.T) {
	got, err := ParseSuggestions([]byte(fixture(t, "suggest.json")))
	if err != nil || len(got) != 5 || got[0] != "webmethods api management basic" {
		t.Errorf("got %v, %v", got, err)
	}
	got, err = ParseSuggestions([]byte(`{"suggestions":["IBM &amp; Co"]}`))
	if err != nil || got[0] != "IBM & Co" {
		t.Errorf("entity not unescaped: %v, %v", got, err)
	}
	if _, err := ParseSuggestions([]byte("<html>")); err == nil {
		t.Error("expected error on non-JSON payload")
	}
}

func TestParseAIOverview(t *testing.T) {
	res, err := ParseAIOverview(fixture(t, "ai.html"), "webmethods")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Available {
		t.Fatal("overview should be available")
	}
	for _, want := range []string{"How They Compare", "[webMethods Integration](https://www.ibm.com/products/webmethods-integration)"} {
		if !strings.Contains(res.Markdown, want) {
			t.Errorf("markdown lacks %q:\n%s", want, res.Markdown)
		}
	}
	if len(res.RecommendedProducts) != 3 {
		t.Errorf("recommended = %+v, want 3 unique products", res.RecommendedProducts)
	}
}

func TestParseAIOverview_Unavailable(t *testing.T) {
	res, err := ParseAIOverview(`<div data-ajax-response="ai-overview"></div>`, "q")
	if err != nil || res.Available {
		t.Errorf("got %+v, %v; want unavailable", res, err)
	}
}

func TestParseCatalog(t *testing.T) {
	cat, err := ParseCatalog([]byte(fixture(t, "model.json")))
	if err != nil {
		t.Fatal(err)
	}
	if cat.TotalProducts < 100 || cat.TotalPages < 2 || cat.DefaultPageSize != 30 {
		t.Errorf("catalog = %+v", cat)
	}
	if len(cat.SortOptions) == 0 || len(cat.Facets) == 0 {
		t.Errorf("sort/facets missing: %+v", cat)
	}
	if _, err := ParseCatalog([]byte("nope")); err == nil {
		t.Error("expected error on invalid JSON")
	}
}

func TestParseProduct(t *testing.T) {
	p, err := ParseProduct(fixture(t, "product.html"), "https://www.ibm.com/products/webmethods-integration")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "IBM webMethods Integration" {
		t.Errorf("name = %q", p.Name)
	}
	if p.Published == "" || p.Modified == "" {
		t.Errorf("dates missing: %q / %q", p.Published, p.Modified)
	}
	if len(p.Keywords) != 2 {
		t.Errorf("keywords = %v", p.Keywords)
	}
	if len(p.Sections) < 4 {
		t.Fatalf("sections = %d, want >= 4", len(p.Sections))
	}
	if len(p.DocLinks) == 0 || !strings.HasPrefix(p.DocLinks[0].URL, "https://www.ibm.com/docs/") {
		t.Errorf("docLinks = %+v", p.DocLinks)
	}
	if p.DocLinks[0].Title == "" {
		t.Error("doc link title must not be empty")
	}

	md := p.Markdown
	for _, want := range []string{
		"# IBM webMethods Integration", "## Overview", "## Features & Capabilities",
		"### Build and deploy integrations faster", "Flow Pilot", "## Related Documentation",
		"https://www.ibm.com/docs/en/wm-integration-ipaas?topic=overview",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q", want)
		}
	}
	// §10.5 noise stripping
	for _, bad := range []string{"adaptiveservlet", "\"widths\"", "data-footer-json", "footerMenu", "<svg", "cookie"} {
		if strings.Contains(strings.ToLower(md), strings.ToLower(bad)) {
			t.Errorf("noise %q leaked into markdown", bad)
		}
	}
}

func TestParseProduct_FallbackName(t *testing.T) {
	p, err := ParseProduct(`<html><head><title>Foo Product | IBM</title></head><body><h2>Hi</h2><p>A long enough paragraph to be kept as content.</p></body></html>`, "u")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Foo Product" {
		t.Errorf("name = %q, want title without IBM suffix", p.Name)
	}
	if len(p.Sections) != 1 || len(p.Sections[0].Content) != 1 {
		t.Errorf("sections = %+v", p.Sections)
	}
	if !strings.Contains(p.Markdown, "**Published:** N/A | **Modified:** N/A") {
		t.Errorf("missing N/A dates:\n%s", p.Markdown)
	}
}

func TestExtractSections_DropsIgnoredHeadingsAndShortText(t *testing.T) {
	doc, _ := parseDoc(`<body><h2>Cookie preferences</h2><p>This paragraph is long enough to count.</p>
<h2>Real</h2><p>short</p><p>This one is also long enough to count as copy.</p><p>This one is also long enough to count as copy.</p></body>`)
	secs := extractSections(doc)
	if len(secs) != 1 || secs[0].Heading != "Real" || len(secs[0].Content) != 1 {
		t.Errorf("sections = %+v", secs)
	}
}
