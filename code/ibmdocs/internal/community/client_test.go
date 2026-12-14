package community

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/ibmdocs"
)

type seen struct{ path, query, xrw, referer string }

func newTestClient(t *testing.T, handler http.HandlerFunc) (*Client, *seen) {
	t.Helper()
	var s seen
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s = seen{r.URL.Path, r.URL.RawQuery, r.Header.Get("X-Requested-With"), r.Header.Get("Referer")}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	hc := ibmdocs.New("http://unused", 5*time.Second, 0, nil, "", "", nil)
	return New(hc, srv.URL), &s
}

func serve(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		b, _ := os.ReadFile("testdata/" + name)
		_, _ = w.Write(b)
	}
}

func TestSearch_RequestShape(t *testing.T) {
	c, s := newTestClient(t, serve("search.html"))
	res, err := c.Search(SearchOptions{Query: "ascp failed", Page: 2, Sort: "date", Type: "blog"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Results) != 4 {
		t.Errorf("type filter: %d results", len(res.Results))
	}
	if s.path != "/higherlogic/ui/mvc/common/facetedsearch/searchpartial" {
		t.Errorf("path = %q", s.path)
	}
	for _, want := range []string{"SearchTerm=ascp+failed", "p=2", "st=MostRecent", "executesearch=True"} {
		if !strings.Contains(s.query, want) {
			t.Errorf("query %q lacks %q", s.query, want)
		}
	}
	// IBM answers an empty list unless the Referer is the search page.
	if !strings.HasSuffix(s.referer, "/community/user/search") || s.xrw != "XMLHttpRequest" {
		t.Errorf("referer=%q xrw=%q", s.referer, s.xrw)
	}
}

func TestSearch_DefaultsAndValidation(t *testing.T) {
	c, s := newTestClient(t, serve("search.html"))
	if _, err := c.Search(SearchOptions{Query: "q", Page: 1}); err != nil || !strings.Contains(s.query, "st=Relevance") {
		t.Errorf("default sort: err=%v query=%q", err, s.query)
	}
	if _, err := c.Search(SearchOptions{Query: "q", Page: 1, Sort: "x"}); err == nil {
		t.Error("invalid sort accepted")
	}
	if _, err := c.Search(SearchOptions{Query: "q", Page: 1, Type: "x"}); err == nil {
		t.Error("invalid type accepted")
	}
}

func TestThreadRaw_And_BlogRaw_URLs(t *testing.T) {
	c, s := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) })
	if _, err := c.ThreadRaw(KindQuestion, "my-slug"); err != nil || s.path != "/community/user/question/my-slug" || s.xrw != "" {
		t.Errorf("thread: err=%v seen=%+v", err, s)
	}
	if _, err := c.BlogRaw("a/2025/08/12/p"); err != nil || s.path != "/community/user/blogs/a/2025/08/12/p" {
		t.Errorf("blog: err=%v seen=%+v", err, s)
	}
}

func TestHTTPError_IsReported(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	if _, err := c.ThreadRaw(KindQuestion, "s"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("err = %v", err)
	}
}

func TestResolveThread(t *testing.T) {
	c := New(nil, "https://community.ibm.com")
	ok := []struct {
		in, slug string
		kinds    []string
	}{
		{"my-slug", "my-slug", []string{KindDiscussion, KindQuestion}},
		{"https://community.ibm.com/community/user/question/my-slug", "my-slug", []string{KindQuestion, KindDiscussion}},
		{"https://community.ibm.com/community/user/discussion/my-slug#frag?x=1", "my-slug", []string{KindDiscussion, KindQuestion}},
		{"https://community.ibm.com/community/user/question/my-slug?a=b", "my-slug", []string{KindQuestion, KindDiscussion}},
		{" /my-slug/ ", "my-slug", []string{KindDiscussion, KindQuestion}},
	}
	for _, tc := range ok {
		slug, kinds, err := c.ResolveThread(tc.in)
		if err != nil || slug != tc.slug || strings.Join(kinds, ",") != strings.Join(tc.kinds, ",") {
			t.Errorf("ResolveThread(%q) = %q %v %v", tc.in, slug, kinds, err)
		}
	}
	for _, bad := range []string{
		"", "a/b", "..", "a b", "a?b", "../x",
		"https://example.com/community/user/question/x",
		"https://community.ibm.com/community/user/blogs/a/2025/08/12/x",
		"https://community.ibm.com/community/user/question/",
		"https://community.ibm.com/community/user/question/a/b",
	} {
		if _, _, err := c.ResolveThread(bad); err == nil {
			t.Errorf("ResolveThread(%q) accepted", bad)
		}
	}
}

func TestResolveBlog(t *testing.T) {
	c := New(nil, "https://community.ibm.com")
	const p = "laurent-martin/2025/08/12/new-ascli-release"
	for _, in := range []string{
		p, "/" + p, "blogs/" + p,
		"https://community.ibm.com/community/user/blogs/" + p,
		"https://community.ibm.com/community/user/blogs/" + p + "?x=1#top",
	} {
		if got, err := c.ResolveBlog(in); err != nil || got != p {
			t.Errorf("ResolveBlog(%q) = %q %v", in, got, err)
		}
	}
	for _, bad := range []string{
		"", "just-a-slug", "a/2025/08/12", "a/yyyy/08/12/s", "a/2025/08/12/s/extra", "a/2025/08/../s", "a/2025/08/12/s p",
		"https://community.ibm.com/community/user/question/x",
		"https://example.com/community/user/blogs/" + p,
	} {
		if got, err := c.ResolveBlog(bad); err == nil {
			t.Errorf("ResolveBlog(%q) accepted as %q", bad, got)
		}
	}
}

func TestFileNames(t *testing.T) {
	if got := BlogFileName("laurent-martin/2025/08/12/new-ascli-release"); got != "2025-08-12-new-ascli-release" {
		t.Errorf("BlogFileName = %q", got)
	}
	if ThreadFileName(KindQuestion, "x") != "question-x" || ThreadFileName(KindDiscussion, "x") != "x" {
		t.Error("ThreadFileName")
	}
	if BlogSlug("a/2025/08/12/s") != "s" {
		t.Error("BlogSlug")
	}
}

func TestResolveGroup(t *testing.T) {
	const key = "6f5c7fb2-9873-40ee-8d3e-b0f02f50d0e9"
	var path string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`<title>IBM Aspera - IBM Community</title><input id="DefaultMasterHdnCommunityKey" value="` + key + `" />`))
	})
	// Keys and key URLs need no request.
	for _, in := range []string{strings.ToUpper(key), c.baseURL + "/community/user/groups/community-home?CommunityKey=" + key} {
		path = ""
		if k, _, err := c.ResolveGroup(in); err != nil || k != key || path != "" {
			t.Errorf("ResolveGroup(%q) = %q %v (requested %q)", in, k, err, path)
		}
	}
	// A slug (or slug URL) is resolved through the group home page.
	for _, in := range []string{"aspera", c.baseURL + "/community/user/groups/aspera"} {
		path = ""
		if k, n, err := c.ResolveGroup(in); err != nil || k != key || n != "IBM Aspera" || path != "/community/user/groups/aspera" {
			t.Errorf("ResolveGroup(%q) = %q %q %v (requested %q)", in, k, n, err, path)
		}
	}
	for _, bad := range []string{"", "a/b", "..", "a b", "https://example.com/community/user/groups/x"} {
		if _, _, err := c.ResolveGroup(bad); err == nil {
			t.Errorf("ResolveGroup(%q) accepted", bad)
		}
	}
}

func TestGroupRaw_URLs(t *testing.T) {
	c, s := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) })
	if _, err := c.GroupThreadsRaw("k", 25); err != nil ||
		s.path != "/community/user/groups/community-home/digestviewer" ||
		!strings.Contains(s.query, "communitykey=k") || !strings.Contains(s.query, "ResultsPerPage=25") {
		t.Errorf("threads: err=%v seen=%+v", err, s)
	}
	if _, err := c.GroupBlogsRaw("k"); err != nil || s.path != "/community/user/groups/community-home/recent-community-blogs" {
		t.Errorf("blogs: err=%v seen=%+v", err, s)
	}
}

func TestResolveLibrary(t *testing.T) {
	c := New(nil, "https://community.ibm.com")
	for in, want := range map[string]string{
		"my-doc": "my-doc",
		"https://community.ibm.com/community/user/viewdocument/my-doc":                                                   "my-doc",
		"https://community.ibm.com/community/user/viewdocument/my-doc?CommunityKey=82b75916-ed06&tab=librarydocuments#x": "my-doc",
	} {
		if got, err := c.ResolveLibrary(in); err != nil || got != want {
			t.Errorf("ResolveLibrary(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{
		"", "a/b", "..", "a b",
		"https://example.com/community/user/viewdocument/x",
		"https://community.ibm.com/community/user/viewdocument/",
	} {
		if _, err := c.ResolveLibrary(bad); err == nil {
			t.Errorf("ResolveLibrary(%q) accepted", bad)
		}
	}
}

func TestResolve_WrongKindHintsTheRightCommand(t *testing.T) {
	c := New(nil, "https://community.ibm.com")
	const lib = "https://community.ibm.com/community/user/viewdocument/my-doc?CommunityKey=k"
	if _, _, err := c.ResolveThread(lib); err == nil || !strings.Contains(err.Error(), "use `community library`") {
		t.Errorf("get on library URL: %v", err)
	}
	if _, err := c.ResolveBlog(lib); err == nil || !strings.Contains(err.Error(), "use `community library`") {
		t.Errorf("blog on library URL: %v", err)
	}
	if _, err := c.ResolveLibrary("https://community.ibm.com/community/user/question/q"); err == nil || !strings.Contains(err.Error(), "use `community get`") {
		t.Errorf("library on question URL: %v", err)
	}
	if _, err := c.ResolveLibrary("https://community.ibm.com/community/user/blogs/a/2025/08/12/p"); err == nil || !strings.Contains(err.Error(), "use `community blog`") {
		t.Errorf("library on blog URL: %v", err)
	}
}

func TestLibraryRaw_And_DownloadFile(t *testing.T) {
	c, s := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("%PDF")) })
	if _, err := c.LibraryRaw("my-doc"); err != nil || s.path != "/community/user/viewdocument/my-doc" {
		t.Errorf("library: err=%v seen=%+v", err, s)
	}
	b, err := c.DownloadFile(c.baseURL + "/HigherLogic/System/DownloadDocumentFile.ashx?DocumentFileKey=k&forceDialog=0")
	if err != nil || string(b) != "%PDF" || s.path != "/HigherLogic/System/DownloadDocumentFile.ashx" || s.referer != c.baseURL+"/" {
		t.Errorf("download: %q err=%v seen=%+v", b, err, s)
	}
	for _, bad := range []string{"https://evil.example/HigherLogic/System/DownloadDocumentFile.ashx?x=1", c.baseURL + "/other?x=1", c.baseURL + "/HigherLogic/System/DownloadDocumentFile.ashx"} {
		if _, err := c.DownloadFile(bad); err == nil {
			t.Errorf("DownloadFile(%q) accepted", bad)
		}
	}
}

// searchPages serves the search fixture, reporting 25 matches so that three
// pages exist, and records the requested page numbers.
func searchPages(pages *[]string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		*pages = append(*pages, r.URL.Query().Get("p"))
		b, _ := os.ReadFile("testdata/search.html")
		_, _ = w.Write([]byte(strings.Replace(string(b), "13 results found", "25 results found", 1)))
	}
}

func TestSearch_DeduplicatesRepliesOfOneThread(t *testing.T) {
	c, _ := newTestClient(t, serve("search.html"))
	res, err := c.Search(SearchOptions{Query: "transferd", Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	// 10 hits: the question and four of its replies share one URL.
	urls := map[string]int{}
	for _, h := range res.Results {
		urls[h.URL]++
	}
	if len(res.Results) != 6 || len(urls) != 6 {
		t.Errorf("results=%d unique=%d", len(res.Results), len(urls))
	}
	if res.Results[0].Kind != KindQuestion || res.Results[0].Type != "Answer" {
		t.Errorf("first occurrence must win: %+v", res.Results[0])
	}
}

func TestSearch_RequireAndGroup(t *testing.T) {
	c, _ := newTestClient(t, serve("search.html"))
	res, err := c.Search(SearchOptions{Query: "transferd", Page: 1, Require: []string{"ASCLI", "release"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Results) == 0 {
		t.Fatal("no hit contains both terms")
	}
	for _, h := range res.Results {
		text := strings.ToLower(h.Title + " " + h.Snippet)
		if !strings.Contains(text, "ascli") || !strings.Contains(text, "release") {
			t.Errorf("hit does not contain both terms: %+v", h)
		}
	}
	if res, _ := c.Search(SearchOptions{Query: "transferd", Page: 1, Require: []string{"no-such-term-xyz"}}); len(res.Results) != 0 || res.Total != 13 {
		t.Errorf("unmatched term: results=%d total=%d", len(res.Results), res.Total)
	}
	if res, _ := c.Search(SearchOptions{Query: "transferd", Page: 1, Group: "aspera"}); len(res.Results) != 6 {
		t.Errorf("group filter must be case-insensitive: %d", len(res.Results))
	}
	if res, _ := c.Search(SearchOptions{Query: "transferd", Page: 1, Group: "integration"}); len(res.Results) != 0 {
		t.Errorf("other group kept: %d", len(res.Results))
	}
}

func TestSearch_MultiplePages(t *testing.T) {
	var pages []string
	c, _ := newTestClient(t, searchPages(&pages))
	res, err := c.Search(SearchOptions{Query: "q", Page: 2, Pages: 5})
	if err != nil {
		t.Fatal(err)
	}
	// 25 matches = 3 pages: from page 2 only pages 2 and 3 exist.
	if strings.Join(pages, ",") != "2,3" || res.Pages != 2 || res.Page != 2 || res.Total != 25 {
		t.Errorf("pages requested %v, result %+v", pages, res)
	}
	// The same fixture is served twice, so the second page adds no new URL.
	if len(res.Results) != 6 {
		t.Errorf("merged results = %d, want 6 unique", len(res.Results))
	}
	for _, bad := range []int{-1, MaxSearchPages + 1} {
		if _, err := c.Search(SearchOptions{Query: "q", Page: 1, Pages: bad}); err == nil {
			t.Errorf("Pages=%d accepted", bad)
		}
	}
}
