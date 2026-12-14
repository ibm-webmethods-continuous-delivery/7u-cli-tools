package community

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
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
	res, err := ParseSearch(fixture(t, "search.html"), "transferd", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 13 || len(res.Results) != 10 {
		t.Fatalf("total=%d results=%d", res.Total, len(res.Results))
	}
	first := res.Results[0]
	if first.Kind != KindQuestion || first.Type != "Answer" || first.Author != "Laurent Martin" ||
		first.Group != "IBM Aspera" || first.Added != "16 days ago" ||
		strings.Contains(first.URL, "#") || !strings.Contains(first.Snippet, "transferd starts fine") {
		t.Errorf("first hit = %+v", first)
	}
	kinds := map[string]int{}
	for _, r := range res.Results {
		kinds[r.Kind]++
	}
	if kinds["blog"] != 4 || kinds["library"] != 1 || kinds[KindQuestion] != 5 {
		t.Errorf("kinds = %v", kinds)
	}
}

func TestParseSearch_TypeFilter(t *testing.T) {
	res, err := ParseSearch(fixture(t, "search.html"), "transferd", 1, "blog")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Results) != 4 || res.Total != 13 {
		t.Fatalf("results=%d total=%d", len(res.Results), res.Total)
	}
	for _, r := range res.Results {
		if r.Kind != "blog" {
			t.Errorf("non-blog hit %+v", r)
		}
	}
}

func TestParseSearch_NoResults(t *testing.T) {
	res, err := ParseSearch(`<div id="FacetedSearch_x"></div>`, "q", 3, "")
	if err != nil || res.Results == nil || len(res.Results) != 0 || res.Page != 3 {
		t.Errorf("res=%+v err=%v", res, err)
	}
}

func TestParseThread_Question(t *testing.T) {
	th, err := ParseThread(fixture(t, "question.html"), KindQuestion, "https://x/q")
	if err != nil {
		t.Fatal(err)
	}
	if th.Title != "Running into a transferd failure on a particular system with the new 1.1.1 client" ||
		th.Author != "Michael Adams" || th.Posted != "11/18/26 09:20 PM" || th.Group != "Aspera" {
		t.Errorf("header = %q / %q / %q / %q", th.Title, th.Author, th.Posted, th.Group)
	}
	if len(th.Replies) != 4 || th.Replies[0].Author != "Laurent Martin" || th.Replies[0].Posted != "11/24/26 07:01 PM" {
		t.Fatalf("replies = %d, first %+v", len(th.Replies), th.Replies[0])
	}
	if len(th.Attachments) != 2 || th.Attachments[0].Title != "transferd.log" ||
		strings.Contains(th.Attachments[0].URL, ":443") {
		t.Errorf("attachments = %+v", th.Attachments)
	}
	if th.AcceptedAnswer {
		t.Error("no answer is accepted in the fixture")
	}
	md := th.Markdown
	for _, want := range []string{
		"# Running into a transferd failure",
		"**Type:** question | **Group:** Aspera",
		"## Replies",
		"### Reply 1 by Laurent Martin (11/24/26 07:01 PM)",
		"`API Server: Listening on 127.0.0.1:64706`",
		"[transferd.log](https://community.ibm.com/HigherLogic/System/DownloadDocumentFile.ashx?DocumentFileKey=",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q", want)
		}
	}
	// Reply content must not carry the page chrome, scripts or form fields.
	for _, noise := range []string{"__VIEWSTATE", "SendTelemetry", "doPostBack", "<script", "TrustArc", "profile image"} {
		if strings.Contains(md, noise) {
			t.Errorf("markdown contains noise %q", noise)
		}
	}
}

func TestParseThread_Discussion(t *testing.T) {
	th, err := ParseThread(fixture(t, "discussion.html"), KindDiscussion, "https://x/d")
	if err != nil {
		t.Fatal(err)
	}
	if th.Title != "Migrate Massive data in one transfer session" || th.Author != "Ayman Fathy" ||
		th.Posted != "08/03/26 11:10 AM" || th.Group != "Aspera" {
		t.Errorf("header = %q / %q / %q / %q", th.Title, th.Author, th.Posted, th.Group)
	}
	if len(th.Replies) != 3 {
		t.Fatalf("replies = %d", len(th.Replies))
	}
	for i, r := range th.Replies {
		if r.Depth != i+1 || r.Author == "" || r.Posted == "" || r.Markdown == "" {
			t.Errorf("reply %d = %+v", i, r)
		}
	}
	if !strings.Contains(th.Markdown, "nested reply, depth 2") || !strings.Contains(th.Markdown, "### Reply 1 by BEN FORSYTH (08/03/26 05:49 PM)\n") {
		t.Errorf("markdown:\n%s", th.Markdown)
	}
}

func TestParseThread_WrongKindOrEmpty(t *testing.T) {
	// A question page has no discussion message list, and vice versa.
	if _, err := ParseThread(fixture(t, "question.html"), KindDiscussion, "u"); !errors.Is(err, ErrNotFound) {
		t.Errorf("question parsed as discussion: %v", err)
	}
	if _, err := ParseThread(fixture(t, "discussion.html"), KindQuestion, "u"); !errors.Is(err, ErrNotFound) {
		t.Errorf("discussion parsed as question: %v", err)
	}
	if _, err := ParseThread("<html><title>- IBM Community</title></html>", KindQuestion, "u"); !errors.Is(err, ErrNotFound) {
		t.Errorf("empty page: %v", err)
	}
	if _, err := ParseThread("<html></html>", "blog", "u"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("unknown kind must be a plain error: %v", err)
	}
}

func TestParseBlog(t *testing.T) {
	b, err := ParseBlog(fixture(t, "blog.html"), "https://x/b")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "New ascli release: 4.23.0" || b.Author != "Laurent Martin" ||
		b.Published != "2025-08-12" || b.Modified != "2025-08-12" {
		t.Errorf("blog = %q / %q / %q / %q", b.Title, b.Author, b.Published, b.Modified)
	}
	for _, want := range []string{
		"# New ascli release: 4.23.0",
		"**Author:** Laurent Martin | **Published:** 2025-08-12",
		"### ✨ New Features", // body h2 is demoted below the document title
		"`package_folder`",
	} {
		if !strings.Contains(b.Markdown, want) {
			t.Errorf("markdown lacks %q", want)
		}
	}
	for _, noise := range []string{"Back to Blog List", "0 comments", "Permalink", "Share on", "doPostBack"} {
		if strings.Contains(b.Markdown, noise) {
			t.Errorf("markdown contains noise %q", noise)
		}
	}
}

func TestParseBlog_NotFound(t *testing.T) {
	if _, err := ParseBlog("<html><title>- IBM Community</title></html>", "u"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestParseGroupThreads(t *testing.T) {
	items, err := ParseGroupThreads(fixture(t, "threads.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 10 {
		t.Fatalf("items = %d", len(items))
	}
	if it := items[0]; it.Kind != KindQuestion || it.Replies != 4 || it.Author != "Michael Adams" || it.LastPost != "11/24/26 11:07 PM" {
		t.Errorf("first = %+v", it)
	}
	if it := items[1]; it.Kind != KindDiscussion || it.Replies != 0 {
		t.Errorf("second = %+v", it)
	}
	// Row whose first author link is empty falls back to the next non-empty one.
	if it := items[3]; it.Author != "zhilin wang" {
		t.Errorf("author fallback = %+v", it)
	}
}

func TestParseGroupBlogs(t *testing.T) {
	items, err := ParseGroupBlogs(fixture(t, "blogs.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 8 {
		t.Fatalf("items = %d", len(items))
	}
	if it := items[0]; it.Kind != "blog" || it.Author != "Jose Gomez" || it.LastPost != "6 days ago" ||
		!strings.Contains(it.URL, "/blogs/jose-gomez/2026/12/04/") ||
		strings.HasSuffix(it.Title, "...") { // the full title comes from the title attribute
		t.Errorf("first = %+v", it)
	}
}

func TestParseGroupHome(t *testing.T) {
	home := func(key string) string {
		return `<html><title>IBM Aspera - IBM Community</title><input type="hidden" id="DefaultMasterHdnCommunityKey" value="` + key + `" /></html>`
	}
	key, name, err := ParseGroupHome(home("6F5C7FB2-9873-40EE-8D3E-B0F02F50D0E9"), "aspera")
	if err != nil || key != "6f5c7fb2-9873-40ee-8d3e-b0f02f50d0e9" || name != "IBM Aspera" {
		t.Errorf("key=%q name=%q err=%v", key, name, err)
	}
	// Unknown slugs serve a generic page with an all-zero key.
	if _, _, err := ParseGroupHome(home("00000000-0000-0000-0000-000000000000"), "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("zero key: %v", err)
	}
	if _, _, err := ParseGroupHome("<html></html>", "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no key: %v", err)
	}
}

func TestParseLibraryEntry_Article(t *testing.T) {
	e, err := ParseLibraryEntry(fixture(t, "library.html"), "https://x/l")
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "Helm Charts: Deploying webMethods Components in Kubernetes" || e.Author != "webMethods Community Member" ||
		e.Posted != "11/07/23 03:03 AM" || e.Group != "IBM Integration" {
		t.Errorf("header = %q / %q / %q / %q", e.Title, e.Author, e.Posted, e.Group)
	}
	if len(e.Attachments) != 0 {
		t.Errorf("attachments = %+v", e.Attachments)
	}
	if len(e.Tags) < 3 || e.Tags[0] != "Integration-Server-and-ESB" {
		t.Errorf("tags = %v", e.Tags)
	}
	for _, want := range []string{
		"# Helm Charts: Deploying webMethods Components in Kubernetes",
		"**Type:** library | **Group:** IBM Integration",
		"**Tags:** Integration-Server-and-ESB",
		"## Introduction", // body h2 is demoted below the document title
		"https://github.com/SoftwareAG/webmethods-helm-charts",
	} {
		if !strings.Contains(e.Markdown, want) {
			t.Errorf("markdown lacks %q", want)
		}
	}
	for _, noise := range []string{"lightbox", "pirate", "doPostBack", "<script", "Share on", "Back to Library", "[](#"} {
		if strings.Contains(e.Markdown, noise) {
			t.Errorf("markdown contains noise %q", noise)
		}
	}
}

func TestParseLibraryEntry_FileAttachments(t *testing.T) {
	e, err := ParseLibraryEntry(fixture(t, "library-file.html"), "https://community.ibm.com/community/user/viewdocument/x")
	if err != nil {
		t.Fatal(err)
	}
	if e.Author != "SUNGYUN MOON" || e.Posted != "07/06/26 09:35 PM" || !strings.Contains(e.Body, "V12.1.0") {
		t.Errorf("entry = %q / %q / %q", e.Author, e.Posted, e.Body)
	}
	if len(e.Attachments) != 1 {
		t.Fatalf("attachments = %+v", e.Attachments)
	}
	a := e.Attachments[0]
	if a.Name != "webMethodsMFT_InstallGuide.pdf" || a.Size != "2.09 MB" || a.Versions != "1 version" || a.Uploaded != "07/06/26" ||
		a.URL != "https://community.ibm.com/HigherLogic/System/DownloadDocumentFile.ashx?DocumentFileKey=d35de033-075e-c4b1-bfbf-729326e419e3&forceDialog=0" {
		t.Errorf("attachment = %+v", a)
	}
	if !strings.Contains(e.Markdown, "## Attachments\n\n- [webMethodsMFT_InstallGuide.pdf](https://community.ibm.com/HigherLogic/") ||
		!strings.Contains(e.Markdown, "(2.09 MB, 1 version, 07/06/26)") {
		t.Errorf("markdown:\n%s", e.Markdown)
	}
}

func TestParseLibraryEntry_NotFound(t *testing.T) {
	if _, err := ParseLibraryEntry("<html><title>- IBM Community</title></html>", "u"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestSafeFileName(t *testing.T) {
	for in, want := range map[string]string{
		"a.pdf":                  "a.pdf",
		"../../etc/passwd":       "_.._etc_passwd",
		`..\win\x.zip`:           "_win_x.zip",
		".hidden":                "hidden",
		"a:b\x00c.txt":           "a_b_c.txt",
		" spaced name.pptx ":     "spaced name.pptx",
		"導入ガイド.pdf":              "導入ガイド.pdf",
		strings.Repeat("x", 300): strings.Repeat("x", maxFileNameLen),
	} {
		if got, ok := SafeFileName(in); !ok || got != want {
			t.Errorf("SafeFileName(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "   ", "...", ". ."} {
		if got, ok := SafeFileName(bad); ok {
			t.Errorf("SafeFileName(%q) = %q, want rejection", bad, got)
		}
	}
}

func TestAddedDate(t *testing.T) {
	today := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]struct {
		date   string
		approx bool
	}{
		"08/12/25":     {"2025-08-12", false},
		"16 days ago":  {"2026-11-28", true},
		"1 day ago":    {"2026-12-13", true},
		"a day ago":    {"2026-12-13", true},
		"2 weeks ago":  {"2026-11-30", true},
		"3 months ago": {"2026-09-14", true},
		"an hour ago":  {"2026-12-14", true},
		"yesterday":    {"2026-12-13", true},
		"today":        {"2026-12-14", true},
		"13/45/25":     {"", false},
		"":             {"", false},
		"sometime":     {"", false},
	} {
		if d, a := addedDate(in, today); d != want.date || a != want.approx {
			t.Errorf("addedDate(%q) = %q, %v; want %q, %v", in, d, a, want.date, want.approx)
		}
	}
}

func TestParseSearch_AbsoluteDates(t *testing.T) {
	old := now
	now = func() time.Time { return time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { now = old })
	res, err := ParseSearch(fixture(t, "search.html"), "transferd", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if h := res.Results[0]; h.Added != "16 days ago" || h.AddedDate != "2026-11-28" || !h.AddedApprox {
		t.Errorf("relative hit = %+v", h)
	}
	if h := res.Results[7]; h.Added != "08/12/25" || h.AddedDate != "2025-08-12" || h.AddedApprox {
		t.Errorf("absolute hit = %+v", h)
	}
}

// An entry that is only attached files has no description block (found on the
// live site: a slide deck upload). Parsing must not panic and must keep the files.
func TestParseLibraryEntry_NoDescription(t *testing.T) {
	e, err := ParseLibraryEntry(fixture(t, "library-nodescription.html"), "https://community.ibm.com/community/user/viewdocument/x")
	if err != nil {
		t.Fatal(err)
	}
	if e.Title == "" || e.Author != "Magnus Wettemark" || e.Posted != "02/20/26 02:27 AM" || e.Body != "" {
		t.Errorf("entry = %q / %q / %q / body %q", e.Title, e.Author, e.Posted, e.Body)
	}
	if len(e.Attachments) != 2 || e.Attachments[0].Name != "7. ACE_AI.pdf" {
		t.Errorf("attachments = %+v", e.Attachments)
	}
	if !strings.Contains(e.Markdown, "## Attachments") || strings.Contains(e.Markdown, "\n\n\n") {
		t.Errorf("markdown:\n%s", e.Markdown)
	}
}
