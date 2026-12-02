package products

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/ibmdocs"
)

const (
	// DefaultBaseURL is the IBM web site that serves the product catalog.
	DefaultBaseURL = "https://www.ibm.com"

	// resourcePath is the AEM search component backing https://www.ibm.com/products.
	resourcePath = "/content/adobe-cms/us/en/products/jcr:content/root/table_of_contents/product_search_1183165654"

	// browserUA is required: the AEM selectors answer generic clients with errors.
	browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

	command = "product"
)

// Client talks to the IBM product catalog through the shared ibmdocs HTTP core
// (pacing, 429 retry, requests.log, --http-debug, proxy/TLS).
type Client struct {
	http    *ibmdocs.Client
	baseURL string
}

// New creates a Client. baseURL is DefaultBaseURL unless overridden.
func New(httpClient *ibmdocs.Client, baseURL string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{http: httpClient, baseURL: strings.TrimRight(baseURL, "/")}
}

func (c *Client) ajax(rawURL string) ([]byte, error) {
	return c.http.Get(rawURL, map[string]string{
		"User-Agent":       browserUA,
		"X-Requested-With": "XMLHttpRequest",
		"Accept":           "*/*",
		"Referer":          c.baseURL + "/products",
	}, command, "")
}

func (c *Client) selector(sel string, q url.Values) string {
	u := c.baseURL + resourcePath + "." + sel
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

// SearchOptions are the parameters of a catalog search.
type SearchOptions struct {
	Query     string
	Page      int
	Size      int
	Sort      string
	SortOrder string
}

// Search runs a catalog search (`.search-full.html`).
func (c *Client) Search(o SearchOptions) (*SearchResult, error) {
	q := url.Values{}
	q.Set("page", strconv.Itoa(o.Page))
	q.Set("size", strconv.Itoa(o.Size))
	if o.Query != "" {
		q.Set("query", o.Query)
	}
	if o.Sort != "" {
		q.Set("sort", o.Sort)
		q.Set("sortOrder", o.SortOrder)
	}
	body, err := c.ajax(c.selector("search-full.html", q))
	if err != nil {
		return nil, fmt.Errorf("product search: %w", err)
	}
	return ParseSearch(string(body), o.Query, o.Page, o.Size)
}

// Suggest returns autocomplete suggestions (`.search-autocomplete.html`).
func (c *Client) Suggest(prefix, lang string) ([]string, error) {
	q := url.Values{}
	q.Set("query", prefix)
	q.Set("language", lang)
	q.Set("country", "us")
	body, err := c.ajax(c.selector("search-autocomplete.html", q))
	if err != nil {
		return nil, fmt.Errorf("product suggest: %w", err)
	}
	return ParseSuggestions(body)
}

// AISummary fetches the watsonx product overview (`.ai-overview.html`).
func (c *Client) AISummary(query string) (*AIOverview, error) {
	q := url.Values{}
	q.Set("query", query)
	body, err := c.ajax(c.selector("ai-overview.html", q))
	if err != nil {
		return nil, fmt.Errorf("product ai-summary: %w", err)
	}
	return ParseAIOverview(string(body), query)
}

// CatalogRaw fetches the raw `.model.json` body.
func (c *Client) CatalogRaw() ([]byte, error) {
	body, err := c.http.Get(c.selector("model.json", nil), map[string]string{
		"User-Agent": browserUA,
		"Accept":     "application/json",
		"Referer":    c.baseURL + "/products",
	}, command, "")
	if err != nil {
		return nil, fmt.Errorf("product catalog: %w", err)
	}
	return body, nil
}

// PageURL returns the browser URL of a product slug.
func (c *Client) PageURL(slug string) string { return c.baseURL + "/products/" + slug }

// PageRaw fetches the raw product detail HTML.
func (c *Client) PageRaw(slug string) ([]byte, error) {
	body, err := c.http.Get(c.PageURL(slug), map[string]string{
		"User-Agent": browserUA,
		"Accept":     "text/html,application/xhtml+xml",
		"Referer":    c.baseURL + "/products",
	}, command, slug)
	if err != nil {
		return nil, fmt.Errorf("product get %s: %w", slug, err)
	}
	return body, nil
}

// NormalizeSlug accepts a slug or an https://www.ibm.com/products/<slug> URL
// and returns the validated slug. The slug becomes part of a file path, so
// anything but [A-Za-z0-9._-] segments (and ".." / empty ones) is rejected.
func (c *Client) NormalizeSlug(target string) (string, error) {
	s := strings.TrimSpace(target)
	if strings.Contains(s, "://") {
		prefix := c.baseURL + "/products/"
		if !strings.HasPrefix(s, prefix) && !strings.HasPrefix(s, productsPrefix) {
			return "", fmt.Errorf("not an IBM product URL: %q (expected %s<slug>)", target, productsPrefix)
		}
		s = strings.TrimPrefix(strings.TrimPrefix(s, prefix), productsPrefix)
		if i := strings.IndexAny(s, "?#"); i >= 0 {
			s = s[:i]
		}
	}
	s = strings.Trim(s, "/")
	if s == "" {
		return "", fmt.Errorf("empty product slug")
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("invalid product slug %q", target)
		}
		for _, r := range seg {
			ok := r == '.' || r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
			if !ok {
				return "", fmt.Errorf("invalid character %q in product slug %q", r, target)
			}
		}
	}
	return s, nil
}
