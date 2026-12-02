package products

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/ibmdocs"
)

type seen struct {
	path, query, xrw, ua, referer string
}

func newTestClient(t *testing.T, handler func(w http.ResponseWriter, r *http.Request), logPath string) (*Client, *seen) {
	t.Helper()
	var s seen
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s = seen{r.URL.Path, r.URL.RawQuery, r.Header.Get("X-Requested-With"), r.Header.Get("User-Agent"), r.Header.Get("Referer")}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	hc := ibmdocs.New("http://unused", 5*time.Second, 0, nil, "", logPath, nil)
	return New(hc, srv.URL), &s
}

func serveFile(name string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		b, _ := os.ReadFile("testdata/" + name)
		_, _ = w.Write(b)
	}
}

func TestSearch_RequestShape(t *testing.T) {
	c, s := newTestClient(t, serveFile("search.html"), "")
	res, err := c.Search(SearchOptions{Query: "webmethods", Page: 2, Size: 10, Sort: "title.keyword", SortOrder: "desc"})
	if err != nil {
		t.Fatal(err)
	}
	if res.ResultsCount != 3 {
		t.Errorf("results = %d", res.ResultsCount)
	}
	if !strings.HasSuffix(s.path, resourcePath+".search-full.html") {
		t.Errorf("path = %q", s.path)
	}
	for _, want := range []string{"query=webmethods", "page=2", "size=10", "sort=title.keyword", "sortOrder=desc"} {
		if !strings.Contains(s.query, want) {
			t.Errorf("query %q lacks %q", s.query, want)
		}
	}
	if s.xrw != "XMLHttpRequest" {
		t.Errorf("X-Requested-With = %q", s.xrw)
	}
	if !strings.Contains(s.ua, "Chrome") || strings.HasSuffix(s.referer, "/docs/") {
		t.Errorf("docs-specific headers leaked: ua=%q referer=%q", s.ua, s.referer)
	}
}

func TestSuggest_AIAndCatalog(t *testing.T) {
	c, s := newTestClient(t, serveFile("suggest.json"), "")
	got, err := c.Suggest("webm", "fr")
	if err != nil || len(got) != 5 {
		t.Fatalf("got %v, %v", got, err)
	}
	if !strings.Contains(s.query, "language=fr") || !strings.Contains(s.query, "country=us") {
		t.Errorf("query = %q", s.query)
	}

	c, _ = newTestClient(t, serveFile("ai.html"), "")
	ai, err := c.AISummary("webmethods")
	if err != nil || !ai.Available {
		t.Fatalf("ai = %+v, %v", ai, err)
	}

	c, s = newTestClient(t, serveFile("model.json"), "")
	raw, err := c.CatalogRaw()
	if err != nil || len(raw) == 0 || !strings.HasSuffix(s.path, ".model.json") {
		t.Errorf("catalog: %d bytes, path %q, %v", len(raw), s.path, err)
	}
}

func TestPageRaw_NoAjaxHeaderAndHTTPError(t *testing.T) {
	c, s := newTestClient(t, serveFile("product.html"), "")
	if _, err := c.PageRaw("webmethods-integration"); err != nil {
		t.Fatal(err)
	}
	if s.path != "/products/webmethods-integration" || s.xrw != "" {
		t.Errorf("path=%q xrw=%q", s.path, s.xrw)
	}

	c, _ = newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }, "")
	_, err := c.PageRaw("nope")
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("err = %v, want a 404", err)
	}
}

func TestRequestLogRecordsProductCommand(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "requests.log")
	c, _ := newTestClient(t, serveFile("suggest.json"), logPath)
	if _, err := c.Suggest("x", "en"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(logPath)
	if err != nil || !strings.Contains(string(b), `"command":"product"`) {
		t.Errorf("request log = %q, %v", b, err)
	}
}

func TestNormalizeSlug(t *testing.T) {
	c, _ := newTestClient(t, nil, "")
	ok := map[string]string{
		"webmethods-integration": "webmethods-integration",
		"/mq/":                   "mq",
		"https://www.ibm.com/products/integration/flow-pilot": "integration/flow-pilot",
		"https://www.ibm.com/products/mq?lnk=x#top":           "mq",
		c.baseURL + "/products/mq":                            "mq",
	}
	for in, want := range ok {
		got, err := c.NormalizeSlug(in)
		if err != nil || got != want {
			t.Errorf("NormalizeSlug(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "/", "..", "a/../b", "a//b", "../../etc/passwd", "a b", "a;b", `a\b`, "https://evil.example/products/x", "https://www.ibm.com/docs/en/x"} {
		if got, err := c.NormalizeSlug(in); err == nil {
			t.Errorf("NormalizeSlug(%q) = %q, want error", in, got)
		}
	}
}

func TestNew_DefaultBaseURL(t *testing.T) {
	if c := New(nil, ""); c.baseURL != DefaultBaseURL {
		t.Errorf("baseURL = %q", c.baseURL)
	}
}
