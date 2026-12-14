package community

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/ibmdocs"
)

const (
	// DefaultBaseURL is the IBM Community (Higher Logic) site.
	DefaultBaseURL = "https://community.ibm.com"

	command = "community"

	// MaxGroupLimit is the largest page size the thread list accepts.
	MaxGroupLimit = 100

	userPath = "/community/user/"

	// Thread kinds, as they appear in the URL path.
	KindQuestion   = "question"
	KindDiscussion = "discussion"
)

var (
	segmentRE = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	digitsRE  = regexp.MustCompile(`^\d+$`)
	uuidRE    = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// Client talks to IBM Community through the shared ibmdocs HTTP core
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

func (c *Client) get(rawURL, key, referer string, ajax bool) ([]byte, error) {
	h := map[string]string{
		"Accept":  "text/html,application/xhtml+xml",
		"Referer": c.baseURL + referer,
	}
	if ajax {
		h["X-Requested-With"] = "XMLHttpRequest"
	}
	return c.http.Get(rawURL, h, command, key)
}

const (
	// MaxSearchPages caps how many result pages one search walks.
	MaxSearchPages = 10

	searchPageSize = 10 // hits IBM serves per page
)

// SearchOptions are the parameters of a community search.
type SearchOptions struct {
	Query   string
	Page    int
	Pages   int      // pages to walk starting at Page (0 = 1, max MaxSearchPages)
	Sort    string   // "relevance" (default) or "date"
	Type    string   // "all" (default), discussion, question, blog, library
	Require []string // every term must occur in a hit's title or snippet (case-insensitive)
	Group   string   // keep hits whose group name contains this text (case-insensitive)
}

// matches reports whether h passes the client-side Require and Group filters.
func (o SearchOptions) matches(h SearchHit) bool {
	if o.Group != "" && !strings.Contains(strings.ToLower(h.Group), strings.ToLower(o.Group)) {
		return false
	}
	text := strings.ToLower(h.Title + " " + h.Snippet)
	for _, term := range o.Require {
		if !strings.Contains(text, strings.ToLower(term)) {
			return false
		}
	}
	return true
}

// Search runs a full-text search. IBM Community serves 10 hits per page and
// ignores any server-side type filter, so Type, Require and Group are applied
// to the returned pages. Several hits of one thread (its replies) collapse into
// the first hit that passes the filters.
func (c *Client) Search(o SearchOptions) (*SearchResult, error) {
	pages := o.Pages
	if pages == 0 {
		pages = 1
	}
	if pages < 1 || pages > MaxSearchPages {
		return nil, fmt.Errorf("invalid --pages %d (want 1-%d)", o.Pages, MaxSearchPages)
	}
	st := ""
	switch o.Sort {
	case "", "relevance":
		st = "Relevance"
	case "date":
		st = "MostRecent"
	default:
		return nil, fmt.Errorf("invalid --sort %q (want relevance or date)", o.Sort)
	}
	if !validType(o.Type) {
		return nil, fmt.Errorf("invalid --type %q (want all, discussion, question, blog or library)", o.Type)
	}
	out := &SearchResult{Query: o.Query, Page: o.Page, Results: []SearchHit{}}
	seen := map[string]bool{}
	for i := 0; i < pages; i++ {
		page := o.Page + i
		q := url.Values{}
		q.Set("executesearch", "True")
		q.Set("SearchTerm", o.Query)
		q.Set("p", strconv.Itoa(page))
		q.Set("st", st)
		// The search partial answers an empty result list unless the Referer is the
		// search page itself (the site root, or a missing Referer on some paths, is
		// not enough).
		body, err := c.get(c.baseURL+"/higherlogic/ui/mvc/common/facetedsearch/searchpartial?"+q.Encode(), "", userPath+"search", true)
		if err != nil {
			return nil, fmt.Errorf("community search: %w", err)
		}
		res, err := ParseSearch(string(body), o.Query, page, o.Type)
		if err != nil {
			return nil, err
		}
		out.Total, out.Pages = res.Total, i+1
		for _, h := range res.Results {
			if !o.matches(h) || seen[h.URL] {
				continue
			}
			seen[h.URL] = true
			out.Results = append(out.Results, h)
		}
		if page*searchPageSize >= res.Total {
			break
		}
	}
	return out, nil
}

func validType(t string) bool {
	switch t {
	case "", "all", "discussion", "question", "blog", "library":
		return true
	}
	return false
}

// ThreadURL returns the browser URL of a thread.
func (c *Client) ThreadURL(kind, slug string) string {
	return c.baseURL + userPath + kind + "/" + slug
}

// BlogURL returns the browser URL of a blog path (author/yyyy/mm/dd/slug).
func (c *Client) BlogURL(path string) string { return c.baseURL + userPath + "blogs/" + path }

// LibraryURL returns the browser URL of a library entry.
func (c *Client) LibraryURL(slug string) string { return c.baseURL + userPath + libraryPath + slug }

// LibraryRaw fetches the raw HTML of a library entry page.
func (c *Client) LibraryRaw(slug string) ([]byte, error) {
	b, err := c.get(c.LibraryURL(slug), slug, "/", false)
	if err != nil {
		return nil, fmt.Errorf("community library %s: %w", slug, err)
	}
	return b, nil
}

// DownloadFile fetches a library attachment. Only download links of the
// configured community site are accepted.
func (c *Client) DownloadFile(fileURL string) ([]byte, error) {
	if !strings.HasPrefix(fileURL, c.baseURL+downloadPath+"?") {
		return nil, fmt.Errorf("not an IBM Community attachment URL: %q", fileURL)
	}
	b, err := c.http.Get(fileURL, map[string]string{"Accept": "*/*", "Referer": c.baseURL + "/"}, command, "download")
	if err != nil {
		return nil, fmt.Errorf("community download: %w", err)
	}
	return b, nil
}

// ThreadRaw fetches the raw HTML of a discussion or question page.
func (c *Client) ThreadRaw(kind, slug string) ([]byte, error) {
	b, err := c.get(c.ThreadURL(kind, slug), slug, "/", false)
	if err != nil {
		return nil, fmt.Errorf("community get %s/%s: %w", kind, slug, err)
	}
	return b, nil
}

// BlogRaw fetches the raw HTML of a blog post.
func (c *Client) BlogRaw(path string) ([]byte, error) {
	b, err := c.get(c.BlogURL(path), path, "/", false)
	if err != nil {
		return nil, fmt.Errorf("community blog %s: %w", path, err)
	}
	return b, nil
}

// afterUserPath returns the part of target below <base>/community/user/ and
// whether target was a URL at all. Query and fragment are dropped.
func (c *Client) afterUserPath(target string) (rest string, isURL bool, err error) {
	s := strings.TrimSpace(target)
	if !strings.Contains(s, "://") {
		return strings.Trim(s, "/"), false, nil
	}
	prefix := c.baseURL + userPath
	if !strings.HasPrefix(s, prefix) {
		return "", true, fmt.Errorf("not an IBM Community URL: %q (expected %s...)", target, prefix)
	}
	s = strings.TrimPrefix(s, prefix)
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	return strings.Trim(s, "/"), true, nil
}

func validSegments(s string, n int) bool {
	parts := strings.Split(s, "/")
	if n > 0 && len(parts) != n {
		return false
	}
	for _, p := range parts {
		if p == "." || p == ".." || !segmentRE.MatchString(p) {
			return false
		}
	}
	return true
}

// ResolveThread accepts a thread slug or an IBM Community discussion/question
// URL and returns the validated slug plus the thread kinds to try, most likely
// first. IBM serves a question only under /question/ and a discussion only
// under /discussion/ (the other path yields an error page), and the same slug
// can exist as both, so a bare slug tries both.
func (c *Client) ResolveThread(target string) (slug string, kinds []string, err error) {
	rest, isURL, err := c.afterUserPath(target)
	if err != nil {
		return "", nil, err
	}
	kinds = []string{KindDiscussion, KindQuestion}
	if isURL {
		kind, s, ok := strings.Cut(rest, "/")
		if !ok || (kind != KindQuestion && kind != KindDiscussion) {
			return "", nil, fmt.Errorf("not an IBM Community discussion or question URL: %q%s", target, otherKindHint(rest))
		}
		rest = s
		if kind == KindQuestion {
			kinds = []string{KindQuestion, KindDiscussion}
		}
	}
	if rest == "" || !validSegments(rest, 1) {
		return "", nil, fmt.Errorf("invalid thread slug %q", target)
	}
	return rest, kinds, nil
}

// ResolveBlog accepts an IBM Community blog URL or a blog path
// (author/yyyy/mm/dd/slug) and returns the validated path. A bare slug is not
// enough: IBM addresses blogs by author and date.
func (c *Client) ResolveBlog(target string) (string, error) {
	rest, isURL, err := c.afterUserPath(target)
	if err != nil {
		return "", err
	}
	if isURL {
		var ok bool
		if rest, ok = strings.CutPrefix(rest, "blogs/"); !ok {
			return "", fmt.Errorf("not an IBM Community blog URL: %q%s", target, otherKindHint(rest))
		}
	}
	rest = strings.TrimPrefix(rest, "blogs/")
	parts := strings.Split(rest, "/")
	if !validSegments(rest, 5) || !digitsRE.MatchString(parts[1]) || !digitsRE.MatchString(parts[2]) || !digitsRE.MatchString(parts[3]) {
		return "", fmt.Errorf("invalid blog %q: use the blog URL or author/yyyy/mm/dd/slug (find it with `community search --type blog`)", target)
	}
	return rest, nil
}

// ResolveLibrary accepts a library entry slug or an IBM Community
// viewdocument URL (query and fragment, such as CommunityKey, are ignored) and
// returns the validated slug.
func (c *Client) ResolveLibrary(target string) (string, error) {
	rest, isURL, err := c.afterUserPath(target)
	if err != nil {
		return "", err
	}
	if isURL {
		var ok bool
		if rest, ok = strings.CutPrefix(rest, libraryPath); !ok {
			return "", fmt.Errorf("not an IBM Community library entry URL: %q%s", target, otherKindHint(rest))
		}
	}
	rest = strings.TrimPrefix(rest, libraryPath)
	if rest == "" || !validSegments(rest, 1) {
		return "", fmt.Errorf("invalid library entry %q (use the viewdocument URL or its slug; find it with `community search --type library`)", target)
	}
	return rest, nil
}

// otherKindHint names the command that handles the URL path below
// /community/user/ given in rest, or "" when none does.
func otherKindHint(rest string) string {
	switch kindOf(userPath + rest) {
	case KindQuestion, KindDiscussion:
		return " (this is a discussion or question: use `community get`)"
	case "blog":
		return " (this is a blog post: use `community blog`)"
	case KindLibrary:
		return " (this is a library entry: use `community library`)"
	}
	return ""
}

// LibraryFileName is the kb file name (without .md) of a library entry.
func LibraryFileName(slug string) string { return slug }

// BlogSlug returns the final path segment of a validated blog path.
func BlogSlug(path string) string { return path[strings.LastIndex(path, "/")+1:] }

// BlogFileName is the kb file name (without .md) of a validated blog path:
// yyyy-mm-dd-<slug>. The date keeps equal slugs of different posts apart.
func BlogFileName(path string) string {
	p := strings.Split(path, "/")
	return p[1] + "-" + p[2] + "-" + p[3] + "-" + p[4]
}

// ThreadFileName is the kb file name (without .md) of a thread. A question and
// a discussion can share a slug, so questions are prefixed.
func ThreadFileName(kind, slug string) string {
	if kind == KindQuestion {
		return "question-" + slug
	}
	return slug
}

// ResolveGroup accepts a group slug (e.g. "aspera"), a community key (UUID) or
// a group URL and returns the community key and the group name.
func (c *Client) ResolveGroup(target string) (key, name string, err error) {
	s := strings.TrimSpace(target)
	if uuidRE.MatchString(s) {
		return strings.ToLower(s), "", nil
	}
	if strings.Contains(s, "://") {
		u, perr := url.Parse(s)
		if perr != nil || !strings.HasPrefix(s, c.baseURL+userPath+"groups/") {
			return "", "", fmt.Errorf("not an IBM Community group URL: %q", target)
		}
		for name, vals := range u.Query() {
			if strings.EqualFold(name, "communitykey") && len(vals) > 0 && uuidRE.MatchString(vals[0]) {
				return strings.ToLower(vals[0]), "", nil
			}
		}
		s = strings.TrimPrefix(u.Path, userPath+"groups/")
	}
	s = strings.Trim(s, "/")
	if s == "" || !validSegments(s, 1) {
		return "", "", fmt.Errorf("invalid group %q (use a group slug such as aspera, or a community key)", target)
	}
	body, err := c.get(c.baseURL+userPath+"groups/"+s, s, "/", false)
	if err != nil {
		return "", "", fmt.Errorf("community group %s: %w", s, err)
	}
	return ParseGroupHome(string(body), s)
}

// GroupThreadsRaw fetches the thread list (discussions and questions) of a group.
func (c *Client) GroupThreadsRaw(key string, limit int) ([]byte, error) {
	u := fmt.Sprintf("%s%sgroups/community-home/digestviewer?communitykey=%s&ResultsPerPage=%d", c.baseURL, userPath, key, limit)
	b, err := c.get(u, key, "/", false)
	if err != nil {
		return nil, fmt.Errorf("community group threads: %w", err)
	}
	return b, nil
}

// GroupBlogsRaw fetches the recent blogs list of a group.
func (c *Client) GroupBlogsRaw(key string) ([]byte, error) {
	u := fmt.Sprintf("%s%sgroups/community-home/recent-community-blogs?communitykey=%s", c.baseURL, userPath, key)
	b, err := c.get(u, key, "/", false)
	if err != nil {
		return nil, fmt.Errorf("community group blogs: %w", err)
	}
	return b, nil
}
