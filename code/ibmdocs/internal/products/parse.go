// Package products fetches and parses the IBM product catalog and product
// detail pages served by https://www.ibm.com/products (an AEM site).
//
// Parsing is DOM based (golang.org/x/net/html): Go's RE2 has no lookahead or
// backreferences, and the Carbon/AEM markup is too irregular for regexes.
package products

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"

	htmlmd "github.com/JohannesKaufmann/html-to-markdown/v2"
	xhtml "golang.org/x/net/html"
)

const productsPrefix = "https://www.ibm.com/products/"

// Link is a titled URL.
type Link struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Card is one product card of a catalog search result.
type Card struct {
	Title       string   `json:"title"`
	Slug        string   `json:"slug"`
	URL         string   `json:"url"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
}

// SearchResult is a parsed `.search-full.html` page.
type SearchResult struct {
	Query        string `json:"query"`
	Page         int    `json:"page"`
	PageSize     int    `json:"pageSize"`
	Range        string `json:"range"`
	Total        int    `json:"total"`
	ResultsCount int    `json:"resultsCount"`
	Results      []Card `json:"results"`
}

// AIOverview is a parsed `.ai-overview.html` fragment.
type AIOverview struct {
	Query               string `json:"query"`
	Available           bool   `json:"available"`
	Markdown            string `json:"markdown,omitempty"`
	RecommendedProducts []Link `json:"recommendedProducts,omitempty"`
}

// Section is a heading and its descriptive copy on a product page.
type Section struct {
	Heading string   `json:"heading"`
	Level   int      `json:"level"`
	Content []string `json:"content"`
}

// Product is a parsed product detail page.
type Product struct {
	Name        string         `json:"name"`
	URL         string         `json:"url"`
	Description string         `json:"description"`
	Keywords    []string       `json:"keywords"`
	Published   string         `json:"published,omitempty"`
	Modified    string         `json:"modified,omitempty"`
	Metadata    map[string]any `json:"metadata"`
	Sections    []Section      `json:"sections"`
	DocLinks    []Link         `json:"docLinks"`
	Markdown    string         `json:"markdown"`
}

// Catalog is the condensed `.model.json` catalog description.
type Catalog struct {
	SearchType      string           `json:"searchType"`
	DefaultPageSize int              `json:"defaultPageSize"`
	TotalProducts   int              `json:"totalProducts"`
	TotalPages      int              `json:"totalPages"`
	SortOptions     []SortOption     `json:"sortOptions"`
	Facets          map[string]Facet `json:"facets"`
}

// SortOption is one sort definition of the catalog.
type SortOption struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Order string `json:"order"`
}

// Facet is one facet definition of the catalog.
type Facet struct {
	Title   string `json:"title"`
	Type    string `json:"type"`
	TagPath string `json:"tagPath"`
}

var (
	summaryRE   = regexp.MustCompile(`(\d+)\s*–\s*(\d+)\s*of\s*(\d+)\s*items`)
	spaceRE     = regexp.MustCompile(`\s+`)
	emptyLinkRE = regexp.MustCompile(`\[\s*\]\([^)]*\)`)
	titleSufRE  = regexp.MustCompile(`(?i)\s*\|\s*IBM\s*$`)

	ignoredHeadings = []string{"footer", "navigation", "cookie", "support", "about ibm", "explore ibm", "privacy"}
	noisyText       = []string{"cookie", "all rights reserved", "javascript", "loading"}
)

// ---------------------------------------------------------------------------
// DOM helpers
// ---------------------------------------------------------------------------

func parseDoc(src string) (*xhtml.Node, error) {
	doc, err := xhtml.Parse(strings.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("parse html: %w", err)
	}
	return doc, nil
}

func attr(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *xhtml.Node, class string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

func collapse(s string) string { return strings.TrimSpace(spaceRE.ReplaceAllString(s, " ")) }

// skipTag reports elements that never carry readable product copy.
func skipTag(n *xhtml.Node) bool {
	switch n.Data {
	case "script", "style", "svg", "noscript", "template", "nav", "header", "footer", "img", "iframe", "head":
		return true
	}
	return strings.HasPrefix(n.Data, "c4d-footer") || strings.HasPrefix(n.Data, "c4d-masthead")
}

func findAll(n *xhtml.Node, pred func(*xhtml.Node) bool) []*xhtml.Node {
	var out []*xhtml.Node
	var walk func(*xhtml.Node)
	walk = func(c *xhtml.Node) {
		if c.Type == xhtml.ElementNode && pred(c) {
			out = append(out, c)
		}
		for ch := c.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return out
}

func findFirst(n *xhtml.Node, pred func(*xhtml.Node) bool) *xhtml.Node {
	if r := findAll(n, pred); len(r) > 0 {
		return r[0]
	}
	return nil
}

// plainText returns the collapsed text of n, ignoring skipped subtrees.
func plainText(n *xhtml.Node) string {
	var sb strings.Builder
	var walk func(*xhtml.Node)
	walk = func(c *xhtml.Node) {
		if c.Type == xhtml.TextNode {
			sb.WriteString(c.Data)
			sb.WriteByte(' ')
			return
		}
		if c.Type == xhtml.ElementNode && c != n && skipTag(c) {
			return
		}
		for ch := c.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return collapse(sb.String())
}

func absURL(href string) string {
	if strings.HasPrefix(href, "/") && !strings.HasPrefix(href, "//") {
		return "https://www.ibm.com" + href
	}
	return href
}

// inlineMD renders n's content as text with links as [text](url).
func inlineMD(n *xhtml.Node) string {
	var sb strings.Builder
	var walk func(*xhtml.Node)
	walk = func(c *xhtml.Node) {
		switch {
		case c.Type == xhtml.TextNode:
			sb.WriteString(c.Data)
		case c.Type == xhtml.ElementNode && skipTag(c):
			// dropped
		case c.Type == xhtml.ElementNode && c.Data == "a" && attr(c, "href") != "":
			sb.WriteString(" [" + collapse(inlineMD(c)) + "](" + absURL(attr(c, "href")) + ") ")
		default:
			for ch := c.FirstChild; ch != nil; ch = ch.NextSibling {
				walk(ch)
			}
		}
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		walk(ch)
	}
	return collapse(emptyLinkRE.ReplaceAllString(sb.String(), ""))
}

// ---------------------------------------------------------------------------
// Catalog search / suggest / ai-overview / model
// ---------------------------------------------------------------------------

// ParseSearch parses a `.search-full.html` fragment.
func ParseSearch(src, query string, page, size int) (*SearchResult, error) {
	doc, err := parseDoc(src)
	if err != nil {
		return nil, err
	}
	res := &SearchResult{Query: query, Page: page, PageSize: size, Range: "0-0", Results: []Card{}}
	start, end, total := 1, 0, 0
	if m := summaryRE.FindStringSubmatch(src); m != nil {
		start, _ = strconv.Atoi(m[1])
		end, _ = strconv.Atoi(m[2])
		total, _ = strconv.Atoi(m[3])
	}

	for _, card := range findAll(doc, func(n *xhtml.Node) bool { return hasClass(n, "ibm-search__results__card") }) {
		link := findFirst(card, func(n *xhtml.Node) bool {
			return n.Data == "a" && strings.HasPrefix(attr(n, "href"), productsPrefix)
		})
		head := findFirst(card, func(n *xhtml.Node) bool { return hasClass(n, "bx--card__heading") })
		if link == nil || head == nil {
			continue
		}
		c := Card{Title: plainText(head), URL: attr(link, "href"), Tags: []string{}}
		c.Slug = SlugFromURL(c.URL)
		if copyN := findFirst(card, func(n *xhtml.Node) bool { return hasClass(n, "bx--card__copy") }); copyN != nil {
			c.Description = plainText(copyN)
		}
		if tagsN := findFirst(card, func(n *xhtml.Node) bool { return hasClass(n, "ibm--card-tags") }); tagsN != nil {
			for _, s := range findAll(tagsN, func(n *xhtml.Node) bool { return n.Data == "span" }) {
				if t := plainText(s); t != "" {
					c.Tags = append(c.Tags, t)
				}
			}
		}
		if c.Title != "" && c.Slug != "" {
			res.Results = append(res.Results, c)
		}
	}
	res.Total = total
	res.ResultsCount = len(res.Results)
	if total > 0 {
		res.Range = fmt.Sprintf("%d-%d", start, end)
	}
	return res, nil
}

// SlugFromURL returns the product slug of an ibm.com/products URL.
func SlugFromURL(u string) string {
	s := strings.TrimPrefix(u, productsPrefix)
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	return strings.Trim(s, "/")
}

// ParseSuggestions parses the `.search-autocomplete.html` JSON payload.
func ParseSuggestions(body []byte) ([]string, error) {
	var d struct {
		Suggestions []string `json:"suggestions"`
	}
	if err := json.Unmarshal(body, &d); err != nil {
		return nil, fmt.Errorf("parse suggestions: %w", err)
	}
	out := make([]string, 0, len(d.Suggestions))
	for _, s := range d.Suggestions {
		out = append(out, html.UnescapeString(s))
	}
	return out, nil
}

// ParseAIOverview parses a `.ai-overview.html` fragment. Available is false
// when IBM returned no overview for the query.
func ParseAIOverview(src, query string) (*AIOverview, error) {
	doc, err := parseDoc(src)
	if err != nil {
		return nil, err
	}
	body := findFirst(doc, func(n *xhtml.Node) bool { return hasClass(n, "ibm-search__ai-overview__content") })
	if body == nil {
		return &AIOverview{Query: query}, nil
	}
	var sb strings.Builder
	for ch := body.FirstChild; ch != nil; ch = ch.NextSibling {
		if err := xhtml.Render(&sb, ch); err != nil {
			return nil, fmt.Errorf("render ai overview: %w", err)
		}
	}
	md, err := htmlmd.ConvertString(sb.String())
	if err != nil {
		return nil, fmt.Errorf("ai overview to markdown: %w", err)
	}
	out := &AIOverview{Query: query, Available: true, Markdown: strings.TrimSpace(md)}
	seen := map[string]bool{}
	for _, a := range findAll(body, func(n *xhtml.Node) bool {
		return n.Data == "a" && strings.HasPrefix(attr(n, "href"), productsPrefix)
	}) {
		u := attr(a, "href")
		if !seen[u] {
			seen[u] = true
			out.RecommendedProducts = append(out.RecommendedProducts, Link{Title: plainText(a), URL: u})
		}
	}
	return out, nil
}

// ParseCatalog parses `.model.json`.
func ParseCatalog(body []byte) (*Catalog, error) {
	var m struct {
		SearchType      string `json:"searchType"`
		DefaultPageSize int    `json:"defaultPageSize"`
		Definitions     struct {
			FacetDefinitions map[string]struct {
				Title     string `json:"title"`
				FacetType string `json:"facetType"`
				TagPath   string `json:"tagPath"`
			} `json:"facetDefinitions"`
			SortDefinitions []SortOption `json:"sortDefinitions"`
		} `json:"definitions"`
		SearchResponse struct {
			Pagination struct {
				Total      int `json:"total"`
				TotalPages int `json:"totalPages"`
			} `json:"pagination"`
		} `json:"searchResponse"`
	}
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("parse catalog: %w", err)
	}
	c := &Catalog{
		SearchType:      m.SearchType,
		DefaultPageSize: m.DefaultPageSize,
		TotalProducts:   m.SearchResponse.Pagination.Total,
		TotalPages:      m.SearchResponse.Pagination.TotalPages,
		SortOptions:     m.Definitions.SortDefinitions,
		Facets:          map[string]Facet{},
	}
	if c.SortOptions == nil {
		c.SortOptions = []SortOption{}
	}
	for id, f := range m.Definitions.FacetDefinitions {
		c.Facets[id] = Facet{Title: f.Title, Type: f.FacetType, TagPath: f.TagPath}
	}
	return c, nil
}

// ---------------------------------------------------------------------------
// Product detail page
// ---------------------------------------------------------------------------

// ParseProduct parses a product detail page into structured data and clean
// Markdown. pageURL is only used for display.
func ParseProduct(src, pageURL string) (*Product, error) {
	doc, err := parseDoc(src)
	if err != nil {
		return nil, err
	}

	ld := jsonLD(doc)
	meta := metaTags(doc)

	ldProduct, _ := ld["product"].(map[string]any)
	ldPage, _ := ld["webpage"].(map[string]any)

	p := &Product{URL: pageURL, Metadata: ld, Sections: []Section{}, DocLinks: []Link{}, Keywords: []string{}}
	p.Name = firstNonEmpty(str(ldProduct["name"]), meta["productName"], meta["og:title"], docTitle(doc), "IBM Product")
	p.Description = strings.TrimSpace(firstNonEmpty(str(ldProduct["description"]), meta["description"], meta["og:description"]))
	for _, k := range strings.Split(meta["keywords"], ",") {
		if k = strings.TrimSpace(k); k != "" {
			p.Keywords = append(p.Keywords, k)
		}
	}
	p.Published = str(ldPage["datePublished"])
	p.Modified = str(ldPage["dateModified"])

	body := findFirst(doc, func(n *xhtml.Node) bool { return n.Data == "body" })
	if body == nil {
		body = doc
	}
	p.Sections = extractSections(body)
	p.DocLinks = extractDocLinks(body)
	p.Markdown = RenderMarkdown(p)
	return p, nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func docTitle(doc *xhtml.Node) string {
	if t := findFirst(doc, func(n *xhtml.Node) bool { return n.Data == "title" }); t != nil {
		return titleSufRE.ReplaceAllString(plainText(t), "")
	}
	return ""
}

// jsonLD collects the Schema.org Product and WebPage objects.
func jsonLD(doc *xhtml.Node) map[string]any {
	out := map[string]any{}
	pick := func(item map[string]any) {
		switch item["@type"] {
		case "Product":
			out["product"] = item
		case "WebPage":
			out["webpage"] = item
		}
	}
	for _, s := range findAll(doc, func(n *xhtml.Node) bool {
		return n.Data == "script" && attr(n, "type") == "application/ld+json"
	}) {
		var sb strings.Builder
		for c := s.FirstChild; c != nil; c = c.NextSibling {
			sb.WriteString(c.Data)
		}
		var parsed map[string]any
		if json.Unmarshal([]byte(sb.String()), &parsed) != nil {
			continue
		}
		if graph, ok := parsed["@graph"].([]any); ok {
			for _, g := range graph {
				if item, ok := g.(map[string]any); ok {
					pick(item)
				}
			}
		} else {
			pick(parsed)
		}
	}
	return out
}

func metaTags(doc *xhtml.Node) map[string]string {
	out := map[string]string{}
	for _, m := range findAll(doc, func(n *xhtml.Node) bool { return n.Data == "meta" }) {
		key := firstNonEmpty(attr(m, "name"), attr(m, "property"))
		if key != "" {
			out[key] = attr(m, "content")
		}
	}
	return out
}

func isHeading(n *xhtml.Node) (int, bool) {
	if len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '4' {
		return int(n.Data[1] - '0'), true
	}
	return 0, false
}

func isItem(n *xhtml.Node) bool { return n.Data == "p" || n.Data == "li" }

// extractSections walks the page in document order: every h1-h4 opens a
// section, every innermost p/li below it becomes one content item.
func extractSections(root *xhtml.Node) []Section {
	var secs []Section
	cur := -1
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode {
			if skipTag(n) {
				return
			}
			if lvl, ok := isHeading(n); ok {
				title := plainText(n)
				lower := strings.ToLower(title)
				cur = -1
				if title != "" && !containsAny(lower, ignoredHeadings) {
					secs = append(secs, Section{Heading: title, Level: lvl})
					cur = len(secs) - 1
				}
				return
			}
			if isItem(n) && findFirst(n, func(c *xhtml.Node) bool { return c != n && isItem(c) }) == nil {
				if cur >= 0 {
					if t := inlineMD(n); len(t) > 20 && !containsAny(strings.ToLower(t), noisyText) &&
						!contains(secs[cur].Content, t) {
						secs[cur].Content = append(secs[cur].Content, t)
					}
				}
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)

	out := secs[:0]
	for _, s := range secs {
		if len(s.Content) > 0 {
			out = append(out, s)
		}
	}
	return out
}

func containsAny(s string, subs []string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// extractDocLinks lists every outbound https://www.ibm.com/docs/ link.
func extractDocLinks(root *xhtml.Node) []Link {
	const defaultTitle = "IBM Documentation"
	links := []Link{}
	idx := map[string]int{}
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode {
			if skipTag(n) {
				return
			}
			if href := attr(n, "href"); strings.HasPrefix(href, "https://www.ibm.com/docs/") {
				title := plainText(n)
				if i, ok := idx[href]; ok {
					if links[i].Title == defaultTitle && title != "" {
						links[i].Title = title
					}
				} else {
					if title == "" {
						title = defaultTitle
					}
					idx[href] = len(links)
					links = append(links, Link{Title: title, URL: href})
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return links
}

// RenderMarkdown builds the agent-ready Markdown document of a product.
func RenderMarkdown(p *Product) string {
	na := func(s string) string {
		if s == "" {
			return "N/A"
		}
		return s
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n\n**URL:** %s\n**Published:** %s | **Modified:** %s\n\n## Overview\n%s\n\n",
		p.Name, p.URL, na(p.Published), na(p.Modified), p.Description)
	if len(p.Keywords) > 0 {
		fmt.Fprintf(&sb, "**Keywords:** %s\n\n", strings.Join(p.Keywords, ", "))
	}
	if len(p.Sections) > 0 {
		sb.WriteString("## Features & Capabilities\n\n")
		for _, s := range p.Sections {
			fmt.Fprintf(&sb, "### %s\n", s.Heading)
			for _, c := range s.Content {
				fmt.Fprintf(&sb, "- %s\n", c)
			}
			sb.WriteString("\n")
		}
	}
	if len(p.DocLinks) > 0 {
		sb.WriteString("## Related Documentation\n")
		for _, d := range p.DocLinks {
			fmt.Fprintf(&sb, "- [%s](%s)\n", d.Title, d.URL)
		}
		sb.WriteString("\n")
	}
	return strings.TrimSpace(sb.String()) + "\n"
}
