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
