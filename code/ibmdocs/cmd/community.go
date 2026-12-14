package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/cache"
	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/community"
	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/config"
	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/kb"
)

var communityFlags struct {
	baseURL string

	page    int
	pages   int
	sort    string
	typ     string
	require []string
	group   string
	urlOnly bool
	limit   int

	jsonOutput bool
	stdout     bool
	refresh    bool
	download   bool
}

var communityCmd = &cobra.Command{
	Use:     "community",
	Aliases: []string{"c", "comm"},
	Short:   "Search and read IBM Community discussions, Q&A, blogs and library entries (community.ibm.com)",
	Long: `Direct access to peer troubleshooting threads, questions and answers, blogs and library
documents on https://community.ibm.com, bypassing the browser and its tracking scripts.

  community search <query>        full-text search
  community get <slug-or-url>     discussion or question + all replies -> <data>/kb/community/discussions/
  community blog <url-or-path>    blog post -> <data>/kb/community/blogs/
  community library <slug-or-url> library entry + attachment list -> <data>/kb/community/library/
  community group <slug>          recent threads and blogs of a topic group (e.g. aspera, informix)

Community content is user generated: cite author, date and link, and prefer
official documentation (ibmdocs fetch) where the two disagree.`,
}

func init() {
	communityCmd.PersistentFlags().StringVar(&communityFlags.baseURL, "community-base-url",
		envOr(config.EnvCommunityBaseURL, community.DefaultBaseURL),
		"IBM Community base URL (env: "+config.EnvCommunityBaseURL+")")

	searchC := &cobra.Command{
		Use:   "search <query>",
		Short: "Search community discussions, Q&A, blogs and library entries",
		Args:  cobra.ExactArgs(1),
		RunE:  func(_ *cobra.Command, args []string) error { return runCommunitySearch(args[0]) },
	}
	sf := searchC.Flags()
	sf.StringVarP(&communityFlags.typ, "type", "t", "all",
		"Keep only one content type of the returned pages: all, discussion, question, blog, library")
	sf.StringArrayVar(&communityFlags.require, "require", nil,
		"Keep only hits whose title or snippet contains this text, case-insensitive (repeatable: all must match)")
	sf.StringVar(&communityFlags.group, "group", "", "Keep only hits of groups whose name contains this text, case-insensitive (e.g. integration)")
	sf.IntVarP(&communityFlags.page, "page", "p", 1, "First page number (IBM serves 10 hits per page, before filtering)")
	sf.IntVar(&communityFlags.pages, "pages", 1,
		fmt.Sprintf("Number of pages to walk from --page, merged and de-duplicated by URL (1-%d)", community.MaxSearchPages))
	sf.StringVar(&communityFlags.sort, "sort", "relevance", "Sort order: relevance or date (most recent first)")
	sf.BoolVar(&communityFlags.jsonOutput, "json", false, "Output structured JSON")
	sf.BoolVar(&communityFlags.urlOnly, "url-only", false, "Print only the result URLs")

	getC := &cobra.Command{
		Use:   "get <slug-or-url>",
		Short: "Fetch a discussion or question thread with all replies",
		Args:  cobra.ExactArgs(1),
		RunE:  func(_ *cobra.Command, args []string) error { return runCommunityGet(args[0]) },
	}
	gf := getC.Flags()
	gf.BoolVar(&communityFlags.stdout, "stdout", false, "Print Markdown to stdout instead of only writing to <data>/kb/community/discussions/")
	gf.BoolVar(&communityFlags.jsonOutput, "json", false, "Output structured JSON (metadata, original post, replies)")
	gf.BoolVar(&communityFlags.refresh, "refresh", false, "Force re-fetching even if cached within TTL")

	blogC := &cobra.Command{
		Use:   "blog <url-or-path>",
		Short: "Fetch a community blog post",
		Long: `Fetch a community blog post. IBM addresses blogs by author and date, so pass the blog URL
or its path author/yyyy/mm/dd/slug (both are printed by 'community search --type blog'
and 'community group').`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error { return runCommunityBlog(args[0]) },
	}
	bf := blogC.Flags()
	bf.BoolVar(&communityFlags.stdout, "stdout", false, "Print Markdown to stdout instead of only writing to <data>/kb/community/blogs/")
	bf.BoolVar(&communityFlags.jsonOutput, "json", false, "Output structured JSON")
	bf.BoolVar(&communityFlags.refresh, "refresh", false, "Force re-fetching even if cached within TTL")

	libraryC := &cobra.Command{
		Use:   "library <slug-or-url>",
		Short: "Fetch a library entry (document) and list its attachments",
		Long: `Fetch a library entry: a document of a group's Library tab (URL path /viewdocument/<slug>,
printed by 'community search --type library'). The description and tags go to the Markdown file;
attachments (PDF, slides, archives) are listed with name, size, upload date and link. With
--download they are also saved to <data>/kb/community/files/<slug>/ (not converted to text).`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error { return runCommunityLibrary(args[0]) },
	}
	lf := libraryC.Flags()
	lf.BoolVar(&communityFlags.download, "download", false, "Also download the attachments to <data>/kb/community/files/<slug>/")
	lf.BoolVar(&communityFlags.stdout, "stdout", false, "Print Markdown to stdout instead of only writing to <data>/kb/community/library/")
	lf.BoolVar(&communityFlags.jsonOutput, "json", false, "Output structured JSON (metadata, description, attachments)")
	lf.BoolVar(&communityFlags.refresh, "refresh", false, "Force re-fetching even if cached within TTL")

	groupC := &cobra.Command{
		Use:   "group <group-slug-or-key>",
		Short: "List recent threads and blogs of a topic group",
		Args:  cobra.ExactArgs(1),
		RunE:  func(_ *cobra.Command, args []string) error { return runCommunityGroup(args[0]) },
	}
	grf := groupC.Flags()
	grf.IntVarP(&communityFlags.limit, "limit", "n", 15,
		fmt.Sprintf("Maximum number of recent threads, and of recent blogs, to list (1-%d)", community.MaxGroupLimit))
	grf.BoolVar(&communityFlags.jsonOutput, "json", false, "Output structured JSON")

	communityCmd.AddCommand(searchC, getC, blogC, libraryC, groupC)
	rootCmd.AddCommand(communityCmd)
}

// newCommunityClient builds the community client plus the [RATE LIMIT]
// reporter every community subcommand must call (deferred) before returning.
func newCommunityClient() (*community.Client, func(), error) {
	hc, report, err := newHTTPClient()
	if err != nil {
		return nil, nil, err
	}
	return community.New(hc, communityFlags.baseURL), report, nil
}

func runCommunitySearch(query string) error {
	if communityFlags.page < 1 {
		return fmt.Errorf("--page must be >= 1")
	}
	c, report, err := newCommunityClient()
	if err != nil {
		return err
	}
	defer report()

	res, err := c.Search(community.SearchOptions{
		Query: query, Page: communityFlags.page, Pages: communityFlags.pages, Sort: communityFlags.sort,
		Type: communityFlags.typ, Require: communityFlags.require, Group: communityFlags.group,
	})
	if err != nil {
		return err
	}
	switch {
	case communityFlags.jsonOutput:
		return jsonEncode(res)
	case communityFlags.urlOnly:
		for _, r := range res.Results {
			fmt.Println(r.URL)
		}
	default:
		fmt.Printf("=== IBM Community Search: %q (Total: %d matches, page %d, %d page(s) read, showing %d of type %s) ===\n",
			res.Query, res.Total, res.Page, res.Pages, len(res.Results), communityFlags.typ)
		for _, r := range res.Results {
			meta := strings.Join(nonEmpty(r.Type, r.Author, addedLabel(r), r.Group), " · ")
			fmt.Printf("\n• %s\n  %s\n  URL:  %s\n", r.Title, meta, r.URL)
			if r.Snippet != "" {
				fmt.Printf("  Desc: %s\n", r.Snippet)
			}
		}
	}
	return nil
}

// addedLabel shows the absolute date of a hit; "~" marks a date derived from
// IBM's relative text ("16 days ago"), which keeps that text in brackets.
func addedLabel(h community.SearchHit) string {
	switch {
	case h.AddedDate == "":
		return h.Added
	case h.AddedApprox:
		return "~" + h.AddedDate + " (" + h.Added + ")"
	}
	return h.AddedDate
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// communityPage returns the parsed page for a cache path: from the cache when
// fresh (and !refresh), otherwise fetched, parsed and — only when it parsed —
// cached, so wrong-kind and error pages never poison the cache.
func communityPage[T any](path string, refresh bool, fetch func() ([]byte, error), parse func(string) (*T, error)) (v *T, fromCache bool, err error) {
	if !refresh && cache.Valid(path, cfg.CacheTTL) {
		if raw, lerr := cache.LoadRaw(path); lerr == nil {
			if v, err = parse(string(raw)); err == nil {
				return v, true, nil
			}
		}
	}
	raw, err := fetch()
	if err != nil {
		return nil, false, err
	}
	if v, err = parse(string(raw)); err != nil {
		return nil, false, err
	}
	if sErr := cache.SaveRaw(path, raw); sErr != nil {
		buildLogger(cfg.Verbose).Warn("community cache write failed", "path", path, "err", sErr)
	}
	return v, false, nil
}

// finishCommunityPage reports the written file, refreshes the indexes and
// prints the requested output form.
func finishCommunityPage(label, path string, fromCache bool, md string, v any) error {
	if err := rebuildIndexes(cfg.DataDir); err != nil {
		buildLogger(cfg.Verbose).Warn("index rebuild failed", "err", err)
	}
	tag := ""
	if fromCache {
		tag = " (cached)"
	}
	fmt.Fprintf(os.Stderr, "  ✓ %s -> %s%s\n", label, path, tag)
	switch {
	case communityFlags.jsonOutput:
		return jsonEncode(v)
	case communityFlags.stdout:
		fmt.Print(md)
	}
	return nil
}

func runCommunityGet(target string) error {
	c, report, err := newCommunityClient()
	if err != nil {
		return err
	}
	defer report()

	slug, kinds, err := c.ResolveThread(target)
	if err != nil {
		return err
	}
	var t *community.Thread
	var fromCache bool
	for _, kind := range kinds {
		t, fromCache, err = communityPage(
			cache.KeyCommunity(cfg.DataDir, "threads/"+kind+"/"+slug+".html"), communityFlags.refresh,
			func() ([]byte, error) { return c.ThreadRaw(kind, slug) },
			func(src string) (*community.Thread, error) {
				return community.ParseThread(src, kind, c.ThreadURL(kind, slug))
			})
		if !errors.Is(err, community.ErrNotFound) {
			break // found, or a real (network/HTTP) failure
		}
	}
	if err != nil {
		if errors.Is(err, community.ErrNotFound) {
			return fmt.Errorf("no discussion or question %q on IBM Community", slug)
		}
		return err
	}
	path, err := kb.WriteCommunityFile(cfg.DataDir, kb.CommunityDiscussions, community.ThreadFileName(t.Kind, slug), t.Markdown)
	if err != nil {
		return fmt.Errorf("write community markdown: %w", err)
	}
	return finishCommunityPage(t.Kind+"/"+slug, path, fromCache, t.Markdown, t)
}

func runCommunityBlog(target string) error {
	c, report, err := newCommunityClient()
	if err != nil {
		return err
	}
	defer report()

	bp, err := c.ResolveBlog(target)
	if err != nil {
		return err
	}
	b, fromCache, err := communityPage(
		cache.KeyCommunity(cfg.DataDir, "blogs/"+bp+".html"), communityFlags.refresh,
		func() ([]byte, error) { return c.BlogRaw(bp) },
		func(src string) (*community.Blog, error) { return community.ParseBlog(src, c.BlogURL(bp)) })
	if err != nil {
		if errors.Is(err, community.ErrNotFound) {
			return fmt.Errorf("no blog post %q on IBM Community", bp)
		}
		return err
	}
	path, err := kb.WriteCommunityFile(cfg.DataDir, kb.CommunityBlogs, community.BlogFileName(bp), b.Markdown)
	if err != nil {
		return fmt.Errorf("write community markdown: %w", err)
	}
	return finishCommunityPage(bp, path, fromCache, b.Markdown, b)
}

func runCommunityLibrary(target string) error {
	c, report, err := newCommunityClient()
	if err != nil {
		return err
	}
	defer report()

	slug, err := c.ResolveLibrary(target)
	if err != nil {
		return err
	}
	e, fromCache, err := communityPage(
		cache.KeyCommunity(cfg.DataDir, "library/"+slug+".html"), communityFlags.refresh,
		func() ([]byte, error) { return c.LibraryRaw(slug) },
		func(src string) (*community.LibraryEntry, error) {
			return community.ParseLibraryEntry(src, c.LibraryURL(slug))
		})
	if err != nil {
		if errors.Is(err, community.ErrNotFound) {
			return fmt.Errorf("no library entry %q on IBM Community", slug)
		}
		return err
	}
	if err := resolveAttachments(c, slug, e, communityFlags.download); err != nil {
		return err
	}
	e.Markdown = community.RenderLibraryEntry(e)
	path, err := kb.WriteCommunityFile(cfg.DataDir, kb.CommunityLibrary, community.LibraryFileName(slug), e.Markdown)
	if err != nil {
		return fmt.Errorf("write community markdown: %w", err)
	}
	return finishCommunityPage("library/"+slug, path, fromCache, e.Markdown, e)
}

// resolveAttachments records the local copy of every attachment that exists in
// kb/community/files/<slug>/ and, with download, fetches the missing ones.
// The first failed download aborts: a partial set must not look complete.
func resolveAttachments(c *community.Client, slug string, e *community.LibraryEntry, download bool) error {
	for i := range e.Attachments {
		a := &e.Attachments[i]
		name, ok := community.SafeFileName(a.Name)
		if !ok {
			return fmt.Errorf("attachment %q of %s has no usable file name", a.Name, slug)
		}
		local := kb.CommunityFilePath(cfg.DataDir, slug, name)
		if _, err := os.Stat(local); err == nil && !communityFlags.refresh {
			a.Local = local
			continue
		}
		if !download {
			continue
		}
		data, err := c.DownloadFile(a.URL)
		if err != nil {
			return fmt.Errorf("download %s: %w", a.Name, err)
		}
		if a.Local, err = kb.WriteCommunityAsset(cfg.DataDir, slug, name, data); err != nil {
			return fmt.Errorf("write attachment %s: %w", a.Name, err)
		}
		fmt.Fprintf(os.Stderr, "  ✓ attachment %s (%d bytes) -> %s\n", a.Name, len(data), a.Local)
	}
	return nil
}

// groupListing is the JSON shape of `community group`.
type groupListing struct {
	Group   string                `json:"group"`
	Key     string                `json:"key"`
	Threads []community.GroupItem `json:"threads"`
	Blogs   []community.GroupItem `json:"blogs"`
}

func runCommunityGroup(target string) error {
	if communityFlags.limit < 1 || communityFlags.limit > community.MaxGroupLimit {
		return fmt.Errorf("--limit must be between 1 and %d", community.MaxGroupLimit)
	}
	c, report, err := newCommunityClient()
	if err != nil {
		return err
	}
	defer report()

	key, name, err := c.ResolveGroup(target)
	if err != nil {
		if errors.Is(err, community.ErrNotFound) {
			return fmt.Errorf("no IBM Community group %q (use a group slug such as aspera, or a community key)", target)
		}
		return err
	}
	threadsRaw, err := c.GroupThreadsRaw(key, communityFlags.limit)
	if err != nil {
		return err
	}
	threads, err := community.ParseGroupThreads(string(threadsRaw))
	if err != nil {
		return err
	}
	blogsRaw, err := c.GroupBlogsRaw(key)
	if err != nil {
		return err
	}
	blogs, err := community.ParseGroupBlogs(string(blogsRaw))
	if err != nil {
		return err
	}
	threads, blogs = firstN(threads, communityFlags.limit), firstN(blogs, communityFlags.limit)

	if communityFlags.jsonOutput {
		return jsonEncode(groupListing{Group: name, Key: key, Threads: threads, Blogs: blogs})
	}
	title := name
	if title == "" {
		title = target
	}
	fmt.Printf("=== IBM Community group %q (key %s) ===\n", title, key)
	printGroupItems("Recent threads", threads)
	printGroupItems("Recent blogs", blogs)
	return nil
}

func firstN[T any](s []T, n int) []T {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func printGroupItems(heading string, items []community.GroupItem) {
	fmt.Printf("\n%s (%d):\n", heading, len(items))
	for _, it := range items {
		meta := strings.Join(nonEmpty(it.Kind, it.Author, it.LastPost), " · ")
		if it.Kind != "blog" {
			meta += fmt.Sprintf(" · %d replies", it.Replies)
		}
		fmt.Printf("\n• %s\n  %s\n  URL:  %s\n", it.Title, meta, it.URL)
	}
}
