package community

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"

	xhtml "golang.org/x/net/html"
)

// Library entries (/community/user/viewdocument/<slug>) are the documents of a
// group's Library tab: a description, optional hashtags and optional file
// attachments (PDF, slides, archives). The page is server-side rendered and
// readable without login; the attachments download from
// /HigherLogic/System/DownloadDocumentFile.ashx without login as well.

const (
	// KindLibrary is the kind of a library entry in search hits and URLs.
	KindLibrary = "library"

	libraryPath  = "viewdocument/"
	downloadPath = "/HigherLogic/System/DownloadDocumentFile.ashx"

	maxFileNameLen = 120
)

// LibraryFile is one attachment of a library entry.
type LibraryFile struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Size        string `json:"size,omitempty"`
	Versions    string `json:"versions,omitempty"`
	Uploaded    string `json:"uploaded,omitempty"`
	Description string `json:"description,omitempty"`
	Local       string `json:"local,omitempty"` // path of the downloaded copy, set by the command
}

// LibraryEntry is a parsed library entry page.
type LibraryEntry struct {
	Title       string        `json:"title"`
	URL         string        `json:"url"`
	Group       string        `json:"group,omitempty"`
	Author      string        `json:"author,omitempty"`
	Posted      string        `json:"posted,omitempty"`
	Tags        []string      `json:"tags,omitempty"`
	Body        string        `json:"body"`
	Attachments []LibraryFile `json:"attachments,omitempty"`
	Markdown    string        `json:"markdown"`
}

func idHasSuffix(suffix string) func(*xhtml.Node) bool {
	return func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && strings.HasSuffix(attr(n, "id"), suffix)
	}
}

// ParseLibraryEntry parses a library entry page. A page that holds no entry
// (IBM answers unknown slugs with a short HTTP 200 page) yields ErrNotFound.
func ParseLibraryEntry(src, pageURL string) (*LibraryEntry, error) {
	doc, err := parseDoc(src)
	if err != nil {
		return nil, err
	}
	e := &LibraryEntry{
		URL:   pageURL,
		Title: plainText(findFirst(findFirst(doc, idHasSuffix("_EntryTitlePanel")), tag("h2"))),
		Group: strings.TrimSpace(strings.TrimSuffix(docTitle(doc), "- IBM Community")),
	}
	if e.Title == "" {
		return nil, fmt.Errorf("library entry %s: %w", pageURL, ErrNotFound)
	}

	if detail := findFirst(doc, idHasSuffix("_DetailPanel")); detail != nil {
		e.Posted = plainText(findFirst(detail, tagClass("div", "timeAgoFormat")))
		e.Author = plainText(findFirst(detail, idHasSuffix("ProfileImage_NameLink")))
		// An entry that is only a file has no description: body is nil then.
		if body := findFirst(findFirst(detail, tagClass("div", "col-md-10")), tagClass("div", "col-md-12")); body != nil {
			// Hashtags trail the description; report them as tags instead of links.
			for _, a := range findAll(body, tagClass("a", "user-content-hashtag")) {
				if t := attr(a, "data-tag-text"); t != "" {
					e.Tags = append(e.Tags, t)
				}
				if a.Parent != nil {
					a.Parent.RemoveChild(a)
				}
			}
			e.Body = bodyMarkdown(body, 1)
		}
	}

	base := baseOf(pageURL)
	for _, f := range findAll(doc, tagClass("div", "file-container")) {
		a := findFirst(f, tagClass("a", "DocumentTitle"))
		if a == nil || attr(a, "href") == "" {
			continue
		}
		lf := LibraryFile{Name: attr(a, "title"), URL: absURL(base, attr(a, "href"))}
		if lf.Name == "" {
			lf.Name = plainText(a)
		}
		var labels []string
		for _, l := range findAll(f, tagClass("span", "label")) {
			labels = append(labels, plainText(l))
		}
		if len(labels) > 0 {
			lf.Size = labels[0]
		}
		if len(labels) > 1 {
			lf.Versions = labels[1]
		}
		if u := findFirst(f, func(n *xhtml.Node) bool {
			return n.Data == "span" && hasClass(n, "text-muted") && strings.HasPrefix(plainText(n), "Uploaded")
		}); u != nil {
			lf.Uploaded = strings.TrimSpace(strings.TrimPrefix(plainText(u), "Uploaded -"))
		}
		lf.Description = plainText(findFirst(f, func(n *xhtml.Node) bool { return strings.Contains(attr(n, "id"), "DocDescription") }))
		e.Attachments = append(e.Attachments, lf)
	}
	e.Markdown = RenderLibraryEntry(e)
	return e, nil
}

// baseOf returns scheme://host of pageURL, or DefaultBaseURL when it has none.
func baseOf(pageURL string) string {
	if u, err := url.Parse(pageURL); err == nil && u.Scheme != "" && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	return DefaultBaseURL
}

func absURL(base, href string) string {
	if strings.HasPrefix(href, "/") && !strings.HasPrefix(href, "//") {
		href = base + href
	}
	return cleanURL(href)
}

// RenderLibraryEntry builds the agent-ready Markdown document of a library entry.
func RenderLibraryEntry(e *LibraryEntry) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n\n**URL:** %s\n**Type:** library | **Group:** %s\n**Author:** %s | **Posted:** %s\n",
		e.Title, e.URL, orNA(e.Group), orNA(e.Author), orNA(e.Posted))
	if len(e.Tags) > 0 {
		fmt.Fprintf(&sb, "**Tags:** %s\n", strings.Join(e.Tags, ", "))
	}
	sb.WriteString("\n")
	if e.Body != "" {
		sb.WriteString(e.Body + "\n\n")
	}
	if len(e.Attachments) > 0 {
		sb.WriteString("## Attachments\n\n")
		for _, a := range e.Attachments {
			meta := strings.Join(nonEmptyStrings(a.Size, a.Versions, a.Uploaded), ", ")
			fmt.Fprintf(&sb, "- [%s](%s)", a.Name, a.URL)
			if meta != "" {
				fmt.Fprintf(&sb, " (%s)", meta)
			}
			if a.Local != "" {
				fmt.Fprintf(&sb, " — downloaded: `%s`", a.Local)
			}
			if a.Description != "" {
				fmt.Fprintf(&sb, " — %s", a.Description)
			}
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}
	return strings.TrimSpace(sb.String()) + "\n"
}

func nonEmptyStrings(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// SafeFileName turns an attachment name into a single, harmless path element
// (no separators, no leading dot, no control characters). It reports false when
// nothing usable is left.
func SafeFileName(name string) (string, bool) {
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || unicode.IsControl(r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	name = strings.TrimLeft(name, ". ")
	if r := []rune(name); len(r) > maxFileNameLen {
		name = string(r[:maxFileNameLen])
	}
	return name, name != ""
}
