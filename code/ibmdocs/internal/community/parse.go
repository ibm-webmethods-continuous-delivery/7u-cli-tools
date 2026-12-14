// Package community fetches and parses IBM Community (community.ibm.com, a
// Higher Logic site): search, discussion/question threads, blog posts and the
// thread/blog lists of a topic group.
//
// Parsing is DOM based (golang.org/x/net/html); the pages are server-side
// rendered ASP.NET output with hundreds of kilobytes of scripts around a small
// amount of content.
package community

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	htmlmd "github.com/JohannesKaufmann/html-to-markdown/v2"
	xhtml "golang.org/x/net/html"
)

// ErrNotFound is returned (wrapped) when a page parses but holds no thread,
// blog post or group of the expected kind. IBM Community answers unknown slugs
// and wrong thread kinds with HTTP 200 (an empty page or an error page).
var ErrNotFound = errors.New("not found on IBM Community")

// Link is a titled URL.
type Link struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// SearchHit is one result of a community search.
type SearchHit struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Kind    string `json:"kind"` // question, discussion, blog, library, group, other
	Type    string `json:"type"` // IBM's label, e.g. "Answer", "Blog Entry"
	Snippet string `json:"snippet,omitempty"`
	Author  string `json:"author,omitempty"`
	Added   string `json:"added,omitempty"` // as IBM shows it: "16 days ago" or "10/09/26"
	// AddedDate is Added as yyyy-mm-dd. IBM shows recent hits relative to today;
	// AddedApprox is true when AddedDate was derived from such a relative text.
	AddedDate   string `json:"addedDate,omitempty"`
	AddedApprox bool   `json:"addedApprox,omitempty"`
	Group       string `json:"group,omitempty"`
}

// SearchResult is a parsed search page, or the merged pages of one search.
type SearchResult struct {
	Query   string      `json:"query"`
	Page    int         `json:"page"`            // first page
	Pages   int         `json:"pages,omitempty"` // pages fetched (set by Client.Search)
	Total   int         `json:"total"`           // matches for the query, all types
	Results []SearchHit `json:"results"`
}

// Reply is one answer or reply of a thread.
type Reply struct {
	Author   string `json:"author"`
	Posted   string `json:"posted"`
	Depth    int    `json:"depth,omitempty"` // discussions only: 1 = direct reply to the post
	Markdown string `json:"markdown"`
}

// Thread is a parsed discussion or question page.
type Thread struct {
	Kind           string  `json:"kind"`
	Title          string  `json:"title"`
	URL            string  `json:"url"`
	Group          string  `json:"group,omitempty"`
	Author         string  `json:"author"`
	Posted         string  `json:"posted"`
	Body           string  `json:"body"`
	Attachments    []Link  `json:"attachments,omitempty"`
	AcceptedAnswer bool    `json:"acceptedAnswer,omitempty"`
	Replies        []Reply `json:"replies"`
	Markdown       string  `json:"markdown"`
}

// Blog is a parsed blog post page.
type Blog struct {
	Title     string `json:"title"`
	URL       string `json:"url"`
	Author    string `json:"author"`
	Published string `json:"published,omitempty"`
	Modified  string `json:"modified,omitempty"`
	Body      string `json:"body"`
	Markdown  string `json:"markdown"`
}

// GroupItem is one entry of a group's thread or blog list.
type GroupItem struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	Kind     string `json:"kind"`
	Author   string `json:"author,omitempty"`
	Replies  int    `json:"replies,omitempty"`
	LastPost string `json:"lastPost,omitempty"`
}

var (
	spaceRE   = regexp.MustCompile(`\s+`)
	totalRE   = regexp.MustCompile(`([\d,]+)\s+results?\s+found`)
	acceptRE  = regexp.MustCompile(`"acceptedAnswer"\s*:\s*\{`)
	depthRE   = regexp.MustCompile(`\bdepth(\d+)\b`)
	postedRE  = regexp.MustCompile(`(?i)^posted\s*`)
	addedRE   = regexp.MustCompile(`(?i)^added\s*`)
	blankRE   = regexp.MustCompile(`\n{3,}`)
	zeroKeyRE = regexp.MustCompile(`^0{8}-0{4}-0{4}-0{4}-0{12}$`)
	relDateRE = regexp.MustCompile(`(?i)^(\d+|an?)\s+(minute|hour|day|week|month|year)s?\s+ago$`)
	usDateRE  = regexp.MustCompile(`^(\d{2})/(\d{2})/(\d{2})$`)
)

// now is replaced by tests.
var now = time.Now

// addedDate converts the "Added" text of a search hit to yyyy-mm-dd. approx is
// true for relative texts ("16 days ago", "yesterday"), which only locate the
// day relative to today. Unknown formats yield "".
func addedDate(s string, today time.Time) (date string, approx bool) {
	s = strings.TrimSpace(s)
	if m := usDateRE.FindStringSubmatch(s); m != nil { // mm/dd/yy
		if t, err := time.Parse("01/02/06", s); err == nil {
			return t.Format("2006-01-02"), false
		}
		return "", false
	}
	switch strings.ToLower(s) {
	case "today":
		return today.Format("2006-01-02"), true
	case "yesterday":
		return today.AddDate(0, 0, -1).Format("2006-01-02"), true
	}
	m := relDateRE.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	n := 1
	if m[1][0] >= '0' && m[1][0] <= '9' {
		n, _ = strconv.Atoi(m[1])
	}
	t := today
	switch strings.ToLower(m[2]) {
	case "minute":
		t = today.Add(-time.Duration(n) * time.Minute)
	case "hour":
		t = today.Add(-time.Duration(n) * time.Hour)
	case "day":
		t = today.AddDate(0, 0, -n)
	case "week":
		t = today.AddDate(0, 0, -7*n)
	case "month":
		t = today.AddDate(0, -n, 0)
	case "year":
		t = today.AddDate(-n, 0, 0)
	}
	return t.Format("2006-01-02"), true
}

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
	if n == nil {
		return nil
	}
	if r := findAll(n, pred); len(r) > 0 {
		return r[0]
	}
	return nil
}

func tag(name string) func(*xhtml.Node) bool {
	return func(n *xhtml.Node) bool { return n.Data == name }
}

func tagClass(name, class string) func(*xhtml.Node) bool {
	return func(n *xhtml.Node) bool { return n.Data == name && hasClass(n, class) }
}

// plainText returns the collapsed text of n, ignoring scripts and styles.
func plainText(n *xhtml.Node) string {
	if n == nil {
		return ""
	}
	var sb strings.Builder
	var walk func(*xhtml.Node)
	walk = func(c *xhtml.Node) {
		if c.Type == xhtml.TextNode {
			sb.WriteString(c.Data)
			sb.WriteByte(' ')
			return
		}
		if c.Type == xhtml.ElementNode && (c.Data == "script" || c.Data == "style") {
			return
		}
		for ch := c.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return collapse(strings.ReplaceAll(sb.String(), "\u00a0", " "))
}

// ownText returns the first non-empty direct text child of n.
func ownText(n *xhtml.Node) string {
	if n == nil {
		return ""
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == xhtml.TextNode {
			if t := collapse(ch.Data); t != "" {
				return t
			}
		}
	}
	return ""
}

func docTitle(doc *xhtml.Node) string { return plainText(findFirst(doc, tag("title"))) }

// groupFromTitle extracts "Aspera" from "<thread title> | Aspera".
func groupFromTitle(title string) string {
	if i := strings.LastIndex(title, " | "); i >= 0 {
		return strings.TrimSpace(title[i+3:])
	}
	return ""
}

func metaContent(doc *xhtml.Node, property string) string {
	m := findFirst(doc, func(n *xhtml.Node) bool { return n.Data == "meta" && attr(n, "property") == property })
	if m == nil {
		return ""
	}
	return strings.TrimSpace(attr(m, "content"))
}

// cleanURL drops the fragment and the explicit :443 port IBM puts in some links.
func cleanURL(u string) string {
	if i := strings.Index(u, "#"); i >= 0 {
		u = u[:i]
	}
	return strings.Replace(u, "community.ibm.com:443", "community.ibm.com", 1)
}

func kindOf(u string) string {
	switch {
	case strings.Contains(u, userPath+"question/"):
		return KindQuestion
	case strings.Contains(u, userPath+"discussion/"):
		return KindDiscussion
	case strings.Contains(u, userPath+"blogs/"):
		return "blog"
	case strings.Contains(u, userPath+libraryPath):
		return KindLibrary
	case strings.Contains(u, userPath+"groups/"):
		return "group"
	}
	return "other"
}

// ---------------------------------------------------------------------------
// Body -> Markdown
// ---------------------------------------------------------------------------

// bodyMarkdown converts the children of n to Markdown. Headings are demoted by
// shift levels so they nest below the document structure around them.
// The tree under n is modified.
func bodyMarkdown(n *xhtml.Node, shift int) string {
	if n == nil {
		return ""
	}
	var drop []*xhtml.Node
	findAll(n, func(c *xhtml.Node) bool {
		switch c.Data {
		case "script", "style", "img", "iframe", "svg", "button", "noscript", "form", "input", "video":
			drop = append(drop, c)
		case "div":
			if hasClass(c, "lightbox-wrapper") { // image preview: only a link with the picture's file name
				drop = append(drop, c)
			}
		case "h1", "h2", "h3", "h4", "h5", "h6":
			if lvl := int(c.Data[1] - '0'); shift > 0 {
				c.Data = "h" + strconv.Itoa(min(6, lvl+shift))
			}
		case "a":
			if hasClass(c, "anchor") && plainText(c) == "" { // empty heading permalink
				drop = append(drop, c)
				return false
			}
			for i, a := range c.Attr {
				if a.Key == "href" {
					if strings.HasPrefix(a.Val, "/") && !strings.HasPrefix(a.Val, "//") {
						c.Attr[i].Val = DefaultBaseURL + a.Val
					}
					c.Attr[i].Val = strings.Replace(c.Attr[i].Val, "community.ibm.com:443", "community.ibm.com", 1)
				}
			}
		}
		return false
	})
	for _, d := range drop {
		if d.Parent != nil {
			d.Parent.RemoveChild(d)
		}
	}
	var buf bytes.Buffer
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if err := xhtml.Render(&buf, ch); err != nil {
			return plainText(n)
		}
	}
	md, err := htmlmd.ConvertString(buf.String())
	if err != nil {
		return plainText(n)
	}
	md = strings.ReplaceAll(md, "\u00a0", " ")
	return strings.TrimSpace(blankRE.ReplaceAllString(md, "\n\n"))
}

// ---------------------------------------------------------------------------
// Search
// ---------------------------------------------------------------------------

// ParseSearch parses a faceted-search result page. typ filters the hits by
// Kind ("" or "all" keeps everything).
func ParseSearch(src, query string, page int, typ string) (*SearchResult, error) {
	doc, err := parseDoc(src)
	if err != nil {
		return nil, err
	}
	res := &SearchResult{Query: query, Page: page, Results: []SearchHit{}}
	if m := totalRE.FindStringSubmatch(src); m != nil {
		res.Total, _ = strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
	}
	rows := findAll(doc, func(n *xhtml.Node) bool {
		return n.Data == "div" && strings.HasPrefix(attr(n, "id"), "FacetedSearchResult-")
	})
	for _, row := range rows {
		a := findFirst(findFirst(row, tag("h3")), tag("a"))
		if a == nil || attr(a, "href") == "" {
			continue
		}
		h := SearchHit{
			Title: collapse(plainText(a)),
			URL:   cleanURL(attr(a, "href")),
			Type:  ownText(findFirst(row, tagClass("span", "label"))),
		}
		h.Kind = kindOf(h.URL)
		if typ != "" && typ != "all" && h.Kind != typ {
			continue
		}
		h.Snippet = plainText(findFirst(row, tagClass("p", "match-block")))
		h.Author = plainText(findFirst(findFirst(row, tagClass("div", "owner-name")), tag("a")))
		h.Added = addedRE.ReplaceAllString(plainText(findFirst(row, tagClass("div", "meta-content-date"))), "")
		h.AddedDate, h.AddedApprox = addedDate(h.Added, now())
		for _, g := range findAll(row, func(n *xhtml.Node) bool {
			return n.Data == "a" && plainText(n) == "View Group" && attr(n, "title") != ""
		}) {
			h.Group = attr(g, "title")
			break
		}
		res.Results = append(res.Results, h)
	}
	return res, nil
}

// ---------------------------------------------------------------------------
// Threads
// ---------------------------------------------------------------------------

// ParseThread parses a discussion or question page (kind = KindDiscussion or
// KindQuestion). A page that holds no such thread yields ErrNotFound.
func ParseThread(src, kind, pageURL string) (*Thread, error) {
	doc, err := parseDoc(src)
	if err != nil {
		return nil, err
	}
	var t *Thread
	switch kind {
	case KindQuestion:
		t = parseQuestion(doc, src)
	case KindDiscussion:
		t = parseDiscussion(doc)
	default:
		return nil, fmt.Errorf("unknown thread kind %q", kind)
	}
	if t == nil || t.Title == "" {
		return nil, fmt.Errorf("%s %s: %w", kind, pageURL, ErrNotFound)
	}
	t.Kind, t.URL = kind, pageURL
	t.Group = groupFromTitle(docTitle(doc))
	t.Markdown = RenderThread(t)
	return t, nil
}

func parseQuestion(doc *xhtml.Node, src string) *Thread {
	q := findFirst(doc, func(n *xhtml.Node) bool { return attr(n, "qa-id") == "view-question-container" })
	if q == nil {
		return nil
	}
	author := func(root *xhtml.Node) string {
		for _, a := range findAll(root, tagClass("a", "author")) {
			if t := plainText(a); t != "" {
				return t
			}
		}
		return ""
	}
	t := &Thread{
		Title:          plainText(findFirst(q, tag("h3"))),
		Author:         author(q),
		AcceptedAnswer: acceptRE.MatchString(src),
		Replies:        []Reply{},
	}
	if p := findFirst(q, func(n *xhtml.Node) bool {
		return n.Data == "span" && hasClass(n, "text-muted") && postedRE.MatchString(plainText(n))
	}); p != nil {
		t.Posted = postedRE.ReplaceAllString(plainText(p), "")
	}
	t.Body = bodyMarkdown(findFirst(q, func(n *xhtml.Node) bool { return attr(n, "qa-id") == "question-contents" }), 1)
	for _, a := range findAll(q, func(n *xhtml.Node) bool { return attr(n, "qa-id") == "content-attachment-item-link" }) {
		t.Attachments = append(t.Attachments, Link{Title: plainText(a), URL: cleanURL(attr(a, "href"))})
	}
	for _, item := range findAll(doc, tagClass("div", "answer-item")) {
		r := Reply{Author: author(item)}
		if p := findFirst(item, tagClass("span", "view-content-by-line-text-muted")); p != nil {
			r.Posted = postedRE.ReplaceAllString(plainText(p), "")
		}
		r.Markdown = bodyMarkdown(findFirst(item, func(n *xhtml.Node) bool {
			return n.Data == "div" && strings.HasSuffix(attr(n, "id"), "-answer-content")
		}), 3)
		t.Replies = append(t.Replies, r)
	}
	return t
}

func parseDiscussion(doc *xhtml.Node) *Thread {
	items := findAll(doc, func(n *xhtml.Node) bool {
		return n.Data == "li" && strings.Contains(attr(n, "id"), "DiscussionMessageListItem_")
	})
	if len(items) == 0 {
		return nil
	}
	t := &Thread{Replies: []Reply{}}
	for i, li := range items {
		author := plainText(findFirst(li, func(n *xhtml.Node) bool {
			return n.Data == "a" && strings.Contains(attr(n, "id"), "NameLink")
		}))
		posted := postedRE.ReplaceAllString(plainText(findFirst(li, tagClass("span", "timeAgoFormat"))), "")
		if i == 0 {
			t.Title = plainText(findFirst(li, tagClass("span", "messagetitle")))
			t.Author, t.Posted = author, posted
			t.Body = bodyMarkdown(findFirst(li, tagClass("div", "messageContentColumn")), 1)
			continue
		}
		depth := 1
		if m := depthRE.FindStringSubmatch(attr(li, "class")); m != nil {
			depth, _ = strconv.Atoi(m[1])
		}
		t.Replies = append(t.Replies, Reply{
			Author: author, Posted: posted, Depth: depth,
			Markdown: bodyMarkdown(findFirst(li, tagClass("div", "messageContentColumn")), 3),
		})
	}
	return t
}

func orNA(s string) string {
	if s == "" {
		return "N/A"
	}
	return s
}

// RenderThread builds the agent-ready Markdown document of a thread.
func RenderThread(t *Thread) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n\n**URL:** %s\n**Type:** %s | **Group:** %s\n**Author:** %s | **Posted:** %s | **Replies:** %d",
		t.Title, t.URL, t.Kind, orNA(t.Group), orNA(t.Author), orNA(t.Posted), len(t.Replies))
	if t.AcceptedAnswer {
		sb.WriteString(" | **Accepted answer:** yes")
	}
	sb.WriteString("\n\n")
	if t.Body != "" {
		sb.WriteString(t.Body + "\n\n")
	}
	if len(t.Attachments) > 0 {
		sb.WriteString("**Attachments:**\n")
		for _, a := range t.Attachments {
			fmt.Fprintf(&sb, "- [%s](%s)\n", a.Title, a.URL)
		}
		sb.WriteString("\n")
	}
	if len(t.Replies) > 0 {
		sb.WriteString("## Replies\n\n")
		for i, r := range t.Replies {
			fmt.Fprintf(&sb, "### Reply %d by %s (%s)", i+1, orNA(r.Author), orNA(r.Posted))
			if r.Depth > 1 {
				fmt.Fprintf(&sb, " — nested reply, depth %d", r.Depth)
			}
			sb.WriteString("\n\n")
			if r.Markdown != "" {
				sb.WriteString(r.Markdown + "\n\n")
			}
		}
	}
	return strings.TrimSpace(sb.String()) + "\n"
}

// ---------------------------------------------------------------------------
// Blogs
// ---------------------------------------------------------------------------

// ParseBlog parses a blog post page. A page that holds no post yields ErrNotFound.
func ParseBlog(src, pageURL string) (*Blog, error) {
	doc, err := parseDoc(src)
	if err != nil {
		return nil, err
	}
	b := &Blog{
		URL:       pageURL,
		Title:     metaContent(doc, "og:title"),
		Published: dateOnly(metaContent(doc, "article:published_time")),
		Modified:  dateOnly(metaContent(doc, "article:modified_time")),
	}
	if b.Title == "" {
		b.Title = plainText(findFirst(doc, tagClass("h2", "blogTitle")))
	}
	b.Author = plainText(findFirst(doc, func(n *xhtml.Node) bool {
		return n.Data == "a" && strings.HasSuffix(attr(n, "id"), "UserName_lnkProfile")
	}))

	// The post body is the first "row margin-top-large" after the title block.
	var body *xhtml.Node
	if tc := findFirst(doc, func(n *xhtml.Node) bool { return attr(n, "id") == "TitleContainer" }); tc != nil {
		for s := tc.NextSibling; s != nil && body == nil; s = s.NextSibling {
			if s.Type == xhtml.ElementNode && hasClass(s, "margin-top-large") {
				body = findFirst(s, tagClass("div", "col-md-12"))
			}
		}
	}
	if b.Title == "" || body == nil {
		return nil, fmt.Errorf("blog %s: %w", pageURL, ErrNotFound)
	}
	b.Body = bodyMarkdown(body, 1)
	b.Markdown = RenderBlog(b)
	return b, nil
}

func dateOnly(iso string) string {
	if len(iso) >= 10 {
		return iso[:10]
	}
	return iso
}

// RenderBlog builds the agent-ready Markdown document of a blog post.
func RenderBlog(b *Blog) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n\n**URL:** %s\n**Author:** %s | **Published:** %s | **Modified:** %s\n\n%s\n",
		b.Title, b.URL, orNA(b.Author), orNA(b.Published), orNA(b.Modified), b.Body)
	return strings.TrimSpace(sb.String()) + "\n"
}

// ---------------------------------------------------------------------------
// Groups
// ---------------------------------------------------------------------------

// ParseGroupHome extracts the community key and display name of a group home
// page. Unknown group slugs serve a generic page with an all-zero key.
func ParseGroupHome(src, slug string) (key, name string, err error) {
	doc, perr := parseDoc(src)
	if perr != nil {
		return "", "", perr
	}
	in := findFirst(doc, func(n *xhtml.Node) bool { return attr(n, "id") == "DefaultMasterHdnCommunityKey" })
	if in == nil || attr(in, "value") == "" || zeroKeyRE.MatchString(attr(in, "value")) {
		return "", "", fmt.Errorf("group %q: %w", slug, ErrNotFound)
	}
	name = strings.TrimSuffix(docTitle(doc), " - IBM Community")
	return strings.ToLower(attr(in, "value")), name, nil
}

// ParseGroupThreads parses the thread list (discussions and questions) of a group.
func ParseGroupThreads(src string) ([]GroupItem, error) {
	doc, err := parseDoc(src)
	if err != nil {
		return nil, err
	}
	items := []GroupItem{}
	for _, row := range findAll(doc, tagClass("tr", "ListRow")) {
		a := findFirst(row, func(n *xhtml.Node) bool {
			return n.Data == "a" && strings.HasPrefix(attr(n, "aria-label"), "Thread Subject")
		})
		if a == nil {
			continue
		}
		it := GroupItem{Title: attr(a, "title"), URL: cleanURL(attr(a, "href"))}
		it.Kind = kindOf(it.URL)
		if s := findFirst(row, func(n *xhtml.Node) bool { return strings.HasPrefix(attr(n, "aria-label"), "Replies, ") }); s != nil {
			it.Replies, _ = strconv.Atoi(strings.TrimPrefix(attr(s, "aria-label"), "Replies, "))
		}
		for _, a := range findAll(row, tagClass("a", "author")) {
			if it.Author = plainText(a); it.Author != "" {
				break
			}
		}
		if ab := findFirst(row, tagClass("abbr", "timeago")); ab != nil {
			it.LastPost = attr(ab, "title")
		}
		items = append(items, it)
	}
	return items, nil
}

// ParseGroupBlogs parses the recent-blogs list of a group.
func ParseGroupBlogs(src string) ([]GroupItem, error) {
	doc, err := parseDoc(src)
	if err != nil {
		return nil, err
	}
	items := []GroupItem{}
	for _, a := range findAll(doc, tagClass("a", "LinkDocumentTitle")) {
		it := GroupItem{Title: attr(a, "title"), URL: cleanURL(attr(a, "href")), Kind: "blog"}
		if a.Parent != nil {
			for s := a.Parent.NextSibling; s != nil; s = s.NextSibling {
				if s.Type == xhtml.ElementNode && hasClass(s, "ByLine") {
					it.Author = plainText(findFirst(s, tag("a")))
					if _, after, ok := strings.Cut(plainText(s), ", "); ok {
						it.LastPost = after
					}
					break
				}
			}
		}
		items = append(items, it)
	}
	return items, nil
}
