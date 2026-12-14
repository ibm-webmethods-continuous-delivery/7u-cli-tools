package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/cache"
	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/community"
)

const testGroupKey = "6f5c7fb2-9873-40ee-8d3e-b0f02f50d0e9"

// communityServer serves the captured fixtures by URL path and records the
// requested paths.
func communityServer(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	read := func(name string) []byte {
		b, err := os.ReadFile("../internal/community/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	question, discussion := read("question.html"), read("discussion.html")
	blog, threads, blogs := read("blog.html"), read("threads.html"), read("blogs.html")
	library, libraryFile := read("library.html"), read("library-file.html")

	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		p := r.URL.Path
		switch {
		case p == "/community/user/question/the-question":
			_, _ = w.Write(question)
		case p == "/community/user/discussion/the-discussion":
			_, _ = w.Write(discussion)
		case p == "/community/user/discussion/the-question": // wrong kind: HTTP 200 with a page that is not a thread
			_, _ = w.Write([]byte("<html><title>- IBM Community</title></html>"))
		case strings.HasPrefix(p, "/community/user/blogs/"):
			if strings.HasSuffix(p, "/new-ascli-release") {
				_, _ = w.Write(blog)
				return
			}
			_, _ = w.Write([]byte("<html><title>- IBM Community</title></html>"))
		case p == "/community/user/viewdocument/the-article":
			_, _ = w.Write(library)
		case p == "/community/user/viewdocument/the-file":
			_, _ = w.Write(libraryFile)
		case p == "/HigherLogic/System/DownloadDocumentFile.ashx":
			_, _ = w.Write([]byte("%PDF-1.7 fake"))
		case p == "/community/user/groups/aspera":
			_, _ = w.Write([]byte(`<title>IBM Aspera - IBM Community</title><input id="DefaultMasterHdnCommunityKey" value="` + testGroupKey + `" />`))
		case p == "/community/user/groups/community-home/digestviewer":
			_, _ = w.Write(threads)
		case p == "/community/user/groups/community-home/recent-community-blogs":
			_, _ = w.Write(blogs)
		default:
			_, _ = w.Write([]byte("<html><title>- IBM Community</title></html>"))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), paths...)
	}
}

func setupCommunityCmd(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	dir := t.TempDir()
	oldCfg, oldFlags := cfg, communityFlags
	t.Cleanup(func() { cfg, communityFlags = oldCfg, oldFlags })
	cfg.DataDir = dir
	cfg.CacheTTL = time.Hour
	cfg.Delay = 0
	cfg.Lang = "en"
	communityFlags.baseURL = srv.URL
	communityFlags.refresh = false
	communityFlags.stdout = false
	communityFlags.jsonOutput = false
	communityFlags.limit = 15
	communityFlags.download = false
	communityFlags.pages = 1
	communityFlags.require = nil
	communityFlags.group = ""
	return dir
}

// captureStdout returns what fn printed to os.Stdout.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	fn()
	_ = w.Close()
	os.Stdout = old
	return <-done
}

func TestRunCommunityGet_QuestionWritesKBCachesAndIndexes(t *testing.T) {
	srv, paths := communityServer(t)
	dir := setupCommunityCmd(t, srv)

	if err := runCommunityGet(srv.URL + "/community/user/question/the-question"); err != nil {
		t.Fatal(err)
	}
	md, err := os.ReadFile(filepath.Join(dir, "kb", "community", "discussions", "question-the-question.md"))
	if err != nil || !strings.HasPrefix(string(md), "# Running into a transferd failure") {
		t.Fatalf("kb file: %v\n%s", err, md)
	}
	if _, err := os.Stat(cache.KeyCommunity(dir, "threads/question/the-question.html")); err != nil {
		t.Errorf("raw page not cached: %v", err)
	}
	top, _ := os.ReadFile(filepath.Join(dir, "kb", "INDEX.md"))
	if !strings.Contains(string(top), "community/discussions/question-the-question.md") {
		t.Errorf("top index lacks the thread:\n%s", top)
	}
	if _, err := os.Stat(filepath.Join(dir, "kb", "community", "INDEX.md")); err != nil {
		t.Errorf("community index missing: %v", err)
	}

	// Second call within TTL is served from the cache.
	before := len(paths())
	if err := runCommunityGet(srv.URL + "/community/user/question/the-question"); err != nil {
		t.Fatal(err)
	}
	if len(paths()) != before {
		t.Errorf("cached get hit the network: %v", paths())
	}
	// --refresh forces a re-fetch.
	communityFlags.refresh = true
	if err := runCommunityGet(srv.URL + "/community/user/question/the-question"); err != nil {
		t.Fatal(err)
	}
	if len(paths()) != before+1 {
		t.Errorf("refresh did not re-fetch: %v", paths())
	}
}

func TestRunCommunityGet_BareSlugFallsBackToQuestion(t *testing.T) {
	srv, paths := communityServer(t)
	dir := setupCommunityCmd(t, srv)

	if err := runCommunityGet("the-question"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "kb", "community", "discussions", "question-the-question.md")); err != nil {
		t.Errorf("question file missing: %v", err)
	}
	got := strings.Join(paths(), " ")
	if !strings.Contains(got, "/discussion/the-question") || !strings.Contains(got, "/question/the-question") {
		t.Errorf("expected discussion then question lookups, got %v", paths())
	}
	// The failed discussion lookup must not poison the cache.
	if _, err := os.Stat(cache.KeyCommunity(dir, "threads/discussion/the-question.html")); !os.IsNotExist(err) {
		t.Errorf("wrong-kind page was cached: %v", err)
	}
}

func TestRunCommunityGet_Discussion(t *testing.T) {
	srv, _ := communityServer(t)
	dir := setupCommunityCmd(t, srv)
	if err := runCommunityGet("the-discussion"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "kb", "community", "discussions", "the-discussion.md")); err != nil {
		t.Errorf("discussion file missing: %v", err)
	}
}

func TestRunCommunityGet_NotFoundWritesNothing(t *testing.T) {
	srv, _ := communityServer(t)
	dir := setupCommunityCmd(t, srv)

	err := runCommunityGet("no-such-thread")
	if err == nil || !strings.Contains(err.Error(), "no discussion or question") {
		t.Fatalf("err = %v", err)
	}
	for _, p := range []string{filepath.Join(dir, "kb"), filepath.Join(dir, "cache")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s must not exist after a failed get: %v", p, err)
		}
	}
	if err := runCommunityGet("../../etc/passwd"); err == nil {
		t.Error("path traversal slug must be rejected")
	}
}

func TestRunCommunityBlog(t *testing.T) {
	srv, paths := communityServer(t)
	dir := setupCommunityCmd(t, srv)

	const bp = "laurent-martin/2025/08/12/new-ascli-release"
	if err := runCommunityBlog(bp); err != nil {
		t.Fatal(err)
	}
	md, err := os.ReadFile(filepath.Join(dir, "kb", "community", "blogs", "2025-08-12-new-ascli-release.md"))
	if err != nil || !strings.HasPrefix(string(md), "# New ascli release: 4.23.0") {
		t.Fatalf("blog file: %v\n%s", err, md)
	}
	before := len(paths())
	if err := runCommunityBlog(srv.URL + "/community/user/blogs/" + bp); err != nil {
		t.Fatal(err)
	}
	if len(paths()) != before {
		t.Errorf("cached blog hit the network: %v", paths())
	}

	if err := runCommunityBlog("someone/2025/01/02/missing"); err == nil || !strings.Contains(err.Error(), "no blog post") {
		t.Errorf("missing blog: err = %v", err)
	}
	if err := runCommunityBlog("just-a-slug"); err == nil {
		t.Error("bare slug must be rejected")
	}
}

func TestRunCommunityGroup(t *testing.T) {
	srv, paths := communityServer(t)
	setupCommunityCmd(t, srv)
	communityFlags.limit = 2
	communityFlags.jsonOutput = true

	var err error
	out := captureStdout(t, func() { err = runCommunityGroup("aspera") })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"key": "` + testGroupKey + `"`, `"group": "IBM Aspera"`, `"threads"`, `"blogs"`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %s:\n%s", want, out)
		}
	}
	if got := strings.Join(paths(), " "); !strings.Contains(got, "digestviewer") || !strings.Contains(got, "recent-community-blogs") {
		t.Errorf("paths = %v", paths())
	}

	// Text output and unknown group.
	communityFlags.jsonOutput = false
	out = captureStdout(t, func() { err = runCommunityGroup(testGroupKey) })
	if err != nil || !strings.Contains(out, "Recent threads (2)") {
		t.Errorf("text output: err=%v\n%s", err, out)
	}
	if err := runCommunityGroup("no-such-group"); err == nil || !strings.Contains(err.Error(), "no IBM Community group") {
		t.Errorf("unknown group: err = %v", err)
	}
	communityFlags.limit = 0
	if err := runCommunityGroup("aspera"); err == nil {
		t.Error("--limit 0 accepted")
	}
}

func TestAddedLabel(t *testing.T) {
	for _, tc := range []struct {
		h    community.SearchHit
		want string
	}{
		{community.SearchHit{Added: "08/12/25", AddedDate: "2025-08-12"}, "2025-08-12"},
		{community.SearchHit{Added: "16 days ago", AddedDate: "2026-11-28", AddedApprox: true}, "~2026-11-28 (16 days ago)"},
		{community.SearchHit{Added: "sometime"}, "sometime"},
	} {
		if got := addedLabel(tc.h); got != tc.want {
			t.Errorf("addedLabel(%+v) = %q, want %q", tc.h, got, tc.want)
		}
	}
}

func TestRunCommunitySearch_ValidatesPage(t *testing.T) {
	srv, _ := communityServer(t)
	setupCommunityCmd(t, srv)
	communityFlags.page = 0
	if err := runCommunitySearch("q"); err == nil {
		t.Error("--page 0 accepted")
	}
}

func TestBuildKBAndTrim_LeaveCommunityAlone(t *testing.T) {
	dir := t.TempDir()
	oldCfg, oldTrim := cfg, trimFlags
	t.Cleanup(func() { cfg, trimFlags = oldCfg, oldTrim })
	cfg.DataDir = dir
	trimFlags.stubsOnly = true

	thread := writeKB(t, dir, "community/discussions/x.md", "stub: true\n# Thread X\n")
	writeKB(t, dir, "demo/overview/en.md", "# Overview\n\ndoc content\n")

	if err := rebuildIndexes(dir); err != nil {
		t.Fatal(err)
	}
	top, _ := os.ReadFile(filepath.Join(dir, "kb", "INDEX.md"))
	s := string(top)
	if strings.Contains(s, "| `community` |") {
		t.Errorf("community/ treated as a documentation product:\n%s", s)
	}
	if !strings.Contains(s, "community/discussions/x.md") || !strings.Contains(s, "Thread X") {
		t.Errorf("index lacks the community thread:\n%s", s)
	}

	if err := trimCmd.RunE(trimCmd, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(thread); err != nil {
		t.Errorf("community page must survive trim: %v", err)
	}
}

func TestRunCommunityLibrary_ArticleWritesKBAndIndex(t *testing.T) {
	srv, paths := communityServer(t)
	dir := setupCommunityCmd(t, srv)

	if err := runCommunityLibrary(srv.URL + "/community/user/viewdocument/the-article?CommunityKey=k&tab=librarydocuments"); err != nil {
		t.Fatal(err)
	}
	md, err := os.ReadFile(filepath.Join(dir, "kb", "community", "library", "the-article.md"))
	if err != nil || !strings.HasPrefix(string(md), "# Helm Charts: Deploying webMethods Components in Kubernetes") {
		t.Fatalf("kb file: %v\n%.200s", err, md)
	}
	if _, err := os.Stat(cache.KeyCommunity(dir, "library/the-article.html")); err != nil {
		t.Errorf("raw page not cached: %v", err)
	}
	idx, _ := os.ReadFile(filepath.Join(dir, "kb", "community", "INDEX.md"))
	if !strings.Contains(string(idx), "library/the-article.md") {
		t.Errorf("community index lacks the entry:\n%s", idx)
	}
	before := len(paths())
	if err := runCommunityLibrary("the-article"); err != nil || len(paths()) != before {
		t.Errorf("second call must be served from the cache: err=%v paths=%v", err, paths())
	}
}

func TestRunCommunityLibrary_ListsAttachmentsAndDownloadsOnRequest(t *testing.T) {
	srv, paths := communityServer(t)
	dir := setupCommunityCmd(t, srv)
	asset := filepath.Join(dir, "kb", "community", "files", "the-file", "webMethodsMFT_InstallGuide.pdf")
	entry := filepath.Join(dir, "kb", "community", "library", "the-file.md")
	downloads := func() int {
		n := 0
		for _, p := range paths() {
			if strings.HasSuffix(p, "DownloadDocumentFile.ashx") {
				n++
			}
		}
		return n
	}

	// Default: the attachment is listed, not downloaded.
	if err := runCommunityLibrary("the-file"); err != nil {
		t.Fatal(err)
	}
	md, _ := os.ReadFile(entry)
	if !strings.Contains(string(md), "## Attachments") || !strings.Contains(string(md), "webMethodsMFT_InstallGuide.pdf") || strings.Contains(string(md), "downloaded:") {
		t.Errorf("listing:\n%s", md)
	}
	if _, err := os.Stat(asset); !os.IsNotExist(err) || downloads() != 0 {
		t.Fatalf("attachment fetched without --download: err=%v downloads=%d", err, downloads())
	}

	// --download saves it and the entry points to the local copy.
	communityFlags.download = true
	if err := runCommunityLibrary("the-file"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(asset); err != nil || string(b) != "%PDF-1.7 fake" || downloads() != 1 {
		t.Fatalf("download: %q err=%v downloads=%d", b, err, downloads())
	}
	md, _ = os.ReadFile(entry)
	if !strings.Contains(string(md), "downloaded: `"+asset+"`") {
		t.Errorf("entry lacks the local path:\n%s", md)
	}

	// A later plain call keeps pointing to the local copy and does not re-download.
	communityFlags.download = false
	if err := runCommunityLibrary("the-file"); err != nil || downloads() != 1 {
		t.Fatalf("err=%v downloads=%d", err, downloads())
	}
	if md, _ = os.ReadFile(entry); !strings.Contains(string(md), "downloaded:") {
		t.Errorf("local copy forgotten:\n%s", md)
	}
}

func TestRunCommunityLibrary_NotFoundAndWrongCommand(t *testing.T) {
	srv, _ := communityServer(t)
	dir := setupCommunityCmd(t, srv)

	if err := runCommunityLibrary("no-such-entry"); err == nil || !strings.Contains(err.Error(), "no library entry") {
		t.Errorf("missing entry: err = %v", err)
	}
	if err := runCommunityGet(srv.URL + "/community/user/viewdocument/the-article"); err == nil || !strings.Contains(err.Error(), "community library") {
		t.Errorf("get on a library URL: err = %v", err)
	}
	for _, p := range []string{filepath.Join(dir, "kb"), filepath.Join(dir, "cache")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s must not exist after failures: %v", p, err)
		}
	}
}
