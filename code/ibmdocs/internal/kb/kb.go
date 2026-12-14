// Package kb converts cached HTML content to agent-ready Markdown and
// manages the kb/ directory structure.
package kb

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	htmlmd "github.com/JohannesKaufmann/html-to-markdown/v2"

	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/config"
)

// MinContentChars is the threshold below which a topic is considered a stub.
// Re-exported from config so there is a single source of truth; config does
// not depend on kb, so this does not introduce an import cycle.
const MinContentChars = config.MinContentChars

// --------------------------------------------------------------------------
// Regex patterns for frontmatter extraction (ported from spike)
// --------------------------------------------------------------------------

var (
	methodRE = regexp.MustCompile(`\b(GET|POST|PUT|DELETE|PATCH)\b`)
	urlRE    = regexp.MustCompile(`(?:/apis/v\d/rest/[^\s"'` + "`" + `\n]+)`)
	authRE   = regexp.MustCompile(`(?i)x-instance-api-key|Authorization.*Bearer|mcsp_or_isv_token|instance_api_key`)
	adminRE  = regexp.MustCompile(`(?i)admin access|Only admin|need an admin`)
	dateRE   = regexp.MustCompile(`Last Updated:\s*([\d-]{8,10})`)

	// Strips the lastModifiedDate line from Markdown output.
	lastUpdatedLineRE = regexp.MustCompile(`\n?Last Updated:.*\n?`)

	// stripNoise patterns (hoisted to avoid per-call recompilation).
	noiseLastModRE    = regexp.MustCompile(`(?s)<div[^>]*id="lastModifiedDate"[^>]*>.*?</div>`)
	noiseRelatedNavRE = regexp.MustCompile(`(?s)<nav[^>]*class="[^"]*(?:related-links|bottom-section-parent)[^"]*"[^>]*>.*?</nav>`)
	noiseImgRE        = regexp.MustCompile(`(?i)<img[^>]*/?>|<img[^>]*>.*?</img>`)
	noiseSpanPhRE     = regexp.MustCompile(`(?i)<span[^>]*class="ph"[^>]*>(.*?)</span>`)
	noiseSpanInnerRE  = regexp.MustCompile(`(?i)<span[^>]*>(.*?)</span>`)

	// lastModDateExtractRE extracts the date from the lastModifiedDate div before it is stripped.
	lastModDateExtractRE = regexp.MustCompile(`id="lastModifiedDate"[^>]*>.*?Last Updated.*?([\d]{4}-[\d]{2}-[\d]{2})`)

	// decodeIBMLinks patterns (hoisted to avoid per-call recompilation).
	ibmLinkRE    = regexp.MustCompile(`href="https?://(?:www\.)?ibm\.com/links\?url=([^"]+)"`)
	ibmLinkURLRE = regexp.MustCompile(`url=([^"]+)`)
)

// Topic holds the Markdown and metadata for one cached content entry.
type Topic struct {
	ProductKey  string
	TopicID     string // cache filename without extension, e.g. "wmint_public_apis"
	Lang        string
	Markdown    string // after HTML→MD conversion
	Frontmatter map[string]any
	IsStub      bool
}

// ConvertHTML converts a raw IBM Docs HTML fragment to Markdown.
// It strips noise elements (lastModifiedDate div, related-links nav) and
// decodes IBM redirect links before conversion.
func ConvertHTML(html string) (string, string, error) {
	// Pre-process: strip noise elements before conversion.
	cleaned := stripNoise(html)

	// Extract last-updated date from original HTML before stripping.
	lastUpdated := ""
	if m := lastModDateExtractRE.FindStringSubmatch(html); len(m) > 1 {
		lastUpdated = m[1]
	}

	// Decode IBM redirect links: ibm.com/links?url=<encoded-real-url>
	cleaned = decodeIBMLinks(cleaned)

	md, err := htmlmd.ConvertString(cleaned)
	if err != nil {
		return "", lastUpdated, fmt.Errorf("html-to-markdown: %w", err)
	}

	// Strip the "Last Updated: YYYY-MM-DD" line that trafilatura/the converter
	// may have preserved as plain text.
	md = lastUpdatedLineRE.ReplaceAllString(md, "\n")
	md = strings.TrimSpace(md)

	return md, lastUpdated, nil
}

// ExtractFrontmatter derives YAML frontmatter fields from Markdown content.
func ExtractFrontmatter(md, productKey, topicID, lastUpdated string) map[string]any {
	fm := map[string]any{
		"product": productKey,
		"topic":   topicID,
	}
	if lastUpdated != "" {
		fm["last_updated"] = lastUpdated
	} else if m := dateRE.FindStringSubmatch(md); len(m) > 1 {
		fm["last_updated"] = m[1]
	}

	methods := uniqueStrings(methodRE.FindAllString(md, -1))
	if len(methods) > 0 {
		fm["http_methods"] = methods
	}

	var paths []string
	for _, p := range urlRE.FindAllString(md, -1) {
		if len(p) > 5 && !strings.HasSuffix(p, "=") {
			paths = append(paths, p)
		}
	}
	paths = uniqueStrings(paths)
	if len(paths) > 5 {
		paths = paths[:5]
	}
	if len(paths) > 0 {
		fm["api_paths"] = paths
	}

	if authRE.MatchString(md) {
		fm["auth"] = []string{"x-instance-api-key", "Bearer"}
	}
	if adminRE.MatchString(md) {
		fm["requires_admin"] = true
	}

	return fm
}

// RenderFrontmatter serialises a frontmatter map to a YAML block.
// No external YAML dependency — simple hand-rolled serialisation matching
// the spike's output format exactly.
func RenderFrontmatter(fm map[string]any) string {
	// Canonical key order.
	order := []string{"product", "topic", "source_url", "last_updated", "http_methods", "api_paths", "auth", "requires_admin", "stub", "note"}
	var sb strings.Builder
	sb.WriteString("---\n")
	for _, k := range order {
		v, ok := fm[k]
		if !ok {
			continue
		}
		switch val := v.(type) {
		case []string:
			sb.WriteString(k + ":\n")
			for _, item := range val {
				fmt.Fprintf(&sb, "  - %q\n", item)
			}
		case bool:
			if val {
				fmt.Fprintf(&sb, "%s: true\n", k)
			}
		default:
			fmt.Fprintf(&sb, "%s: %q\n", k, fmt.Sprint(val))
		}
	}
	sb.WriteString("---\n\n")
	return sb.String()
}

// EffectiveLen returns the length of md after stripping the Last Updated line.
func EffectiveLen(md string) int {
	clean := lastUpdatedLineRE.ReplaceAllString(md, "\n")
	return len(strings.TrimSpace(clean))
}

// WriteTopicFile writes a Markdown file with frontmatter to the kb/ tree.
//
//	<dataDir>/kb/<productKey>/<topicID>/<lang>.md
func WriteTopicFile(dataDir, productKey, topicID, lang, content string) error {
	dir := filepath.Join(dataDir, "kb", filepath.FromSlash(productKey), topicID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, lang+".md")
	return os.WriteFile(path, []byte(content), 0o644)
}

// WriteIndexMD writes kb/<productKey>/INDEX.md for one product.
func WriteIndexMD(dataDir, productKey string, topics []Topic) error {
	now := time.Now().UTC().Format("2006-01-02 15:04 UTC")

	var api, doc, stub []Topic
	for _, t := range topics {
		if t.IsStub {
			stub = append(stub, t)
		} else if _, ok := t.Frontmatter["http_methods"]; ok {
			api = append(api, t)
		} else {
			doc = append(doc, t)
		}
	}

	sortTopics := func(ts []Topic) {
		sort.Slice(ts, func(i, j int) bool {
			return strings.ToLower(firstHeading(ts[i].Markdown)) <
				strings.ToLower(firstHeading(ts[j].Markdown))
		})
	}
	sortTopics(api)
	sortTopics(doc)
	sortTopics(stub)

	var sb strings.Builder
	fmt.Fprintf(&sb, "# Index — %s\n\n", productKey)
	fmt.Fprintf(&sb, "_Generated: %s · %d topics (%d API reference, %d documentation, %d stubs)_\n\n",
		now, len(topics), len(api), len(doc), len(stub))

	writeTable := func(heading string, ts []Topic) {
		if len(ts) == 0 {
			return
		}
		fmt.Fprintf(&sb, "## %s\n\n| Topic | Summary |\n|---|---|\n", heading)
		for _, t := range ts {
			h := firstHeading(t.Markdown)
			if h == "" {
				h = t.TopicID
			}
			sum := truncate(oneLiner(t.Markdown), 90)
			fmt.Fprintf(&sb, "| `%s` | %s — %s |\n", t.TopicID, h, sum)
		}
		sb.WriteString("\n")
	}

	writeTable("API Reference Topics", api)
	writeTable("Documentation Topics", doc)

	if len(stub) > 0 {
		sb.WriteString("## Navigation Stubs\n_These are short section-title pages merged into `_stubs_merged.md`._\n\n")
		names := make([]string, len(stub))
		for i, t := range stub {
			names[i] = "`" + t.TopicID + "`"
		}
		sort.Strings(names)
		sb.WriteString(strings.Join(names, ", ") + "\n\n")
	}

	dir := filepath.Join(dataDir, "kb", filepath.FromSlash(productKey))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "INDEX.md"), []byte(sb.String()), 0o644)
}

// ProductsDir is the kb/ sub-folder that holds product overview pages
// (`ibmdocs product get`). It is not a documentation product key: index and
// trim walkers must skip it.
const ProductsDir = "products"

// IsProductsPath reports whether a kb-relative, slash-separated path lies
// inside kb/products/.
func IsProductsPath(rel string) bool {
	return strings.HasPrefix(filepath.ToSlash(rel), ProductsDir+"/")
}

// WriteProductFile writes kb/products/<slug>.md. slug may contain "/" and must
// already be validated (see products.Client.NormalizeSlug).
func WriteProductFile(dataDir, slug, markdown string) (string, error) {
	path := filepath.Join(dataDir, "kb", ProductsDir, filepath.FromSlash(slug)+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, []byte(markdown), 0o644)
}

// listProductSlugs returns the slugs of all kb/products/**.md files, sorted.
func listProductSlugs(dataDir string) []string {
	root := filepath.Join(dataDir, "kb", ProductsDir)
	var slugs []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr == nil {
			slugs = append(slugs, strings.TrimSuffix(filepath.ToSlash(rel), ".md"))
		}
		return nil
	})
	sort.Strings(slugs)
	return slugs
}

// CommunityDir is the kb/ sub-folder that holds IBM Community content
// (`ibmdocs community get|blog|library`). Like ProductsDir it is not a
// documentation product key: index and trim walkers must skip it.
const CommunityDir = "community"

// Community sections below kb/community/. CommunityFiles holds downloaded
// library attachments (kb/community/files/<entry-slug>/<file>); it is not
// indexed because it holds no Markdown.
const (
	CommunityDiscussions = "discussions"
	CommunityBlogs       = "blogs"
	CommunityLibrary     = "library"
	CommunityFiles       = "files"
)

// IsCommunityPath reports whether a kb-relative, slash-separated path lies
// inside kb/community/.
func IsCommunityPath(rel string) bool {
	return strings.HasPrefix(filepath.ToSlash(rel), CommunityDir+"/")
}

// WriteCommunityFile writes kb/community/<section>/<name>.md. name must
// already be validated (see community.Client).
func WriteCommunityFile(dataDir, section, name, markdown string) (string, error) {
	path := filepath.Join(dataDir, "kb", CommunityDir, section, name+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, []byte(markdown), 0o644)
}

// CommunityFilePath returns kb/community/files/<entrySlug>/<fileName>. Both
// parts must already be validated (see community.Client and
// community.SafeFileName).
func CommunityFilePath(dataDir, entrySlug, fileName string) string {
	return filepath.Join(dataDir, "kb", CommunityDir, CommunityFiles, entrySlug, fileName)
}

// WriteCommunityAsset writes a downloaded library attachment to
// CommunityFilePath and returns the path.
func WriteCommunityAsset(dataDir, entrySlug, fileName string, data []byte) (string, error) {
	path := CommunityFilePath(dataDir, entrySlug, fileName)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0o644)
}

type communityItem struct {
	rel   string // path relative to kb/community/, slash-separated
	title string
}

// listCommunity returns every kb/community/{discussions,blogs,library}/*.md
// file with the title taken from its first "# " heading, sorted by path.
func listCommunity(dataDir string) []communityItem {
	root := filepath.Join(dataDir, "kb", CommunityDir)
	var items []communityItem
	for _, section := range []string{CommunityDiscussions, CommunityBlogs, CommunityLibrary} {
		entries, err := os.ReadDir(filepath.Join(root, section))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			text, _ := os.ReadFile(filepath.Join(root, section, e.Name()))
			title := firstHeading(string(text))
			if title == "" {
				title = strings.TrimSuffix(e.Name(), ".md")
			}
			items = append(items, communityItem{section + "/" + e.Name(), title})
		}
	}
	return items
}

// writeCommunityTable renders items as a Markdown table with links prefixed by linkPrefix.
func writeCommunityTable(sb *strings.Builder, items []communityItem, linkPrefix string) {
	sb.WriteString("| Title | Section | File |\n|---|---|---|\n")
	for _, it := range items {
		section := it.rel[:strings.Index(it.rel, "/")]
		fmt.Fprintf(sb, "| %s | %s | [%s](%s%s) |\n", it.title, section, it.rel, linkPrefix, it.rel)
	}
	sb.WriteString("\n")
}

// WriteTopLevelIndex writes kb/INDEX.md across all products, plus a Products
// section listing every kb/products/*.md overview page found on disk and an
// IBM Community section for kb/community/ (which also gets its own INDEX.md).
func WriteTopLevelIndex(dataDir string, productTopicCounts map[string]int) error {
	now := time.Now().UTC().Format("2006-01-02 15:04 UTC")
	var sb strings.Builder
	sb.WriteString("# IBM Documentation — Knowledge Base Index\n\n")
	fmt.Fprintf(&sb, "_Generated: %s_\n\n## Products\n\n| Product key | Topics | Index |\n|---|---|---|\n", now)

	keys := make([]string, 0, len(productTopicCounts))
	for k := range productTopicCounts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, pk := range keys {
		n := productTopicCounts[pk]
		fmt.Fprintf(&sb, "| `%s` | %d | [INDEX.md](%s/INDEX.md) |\n", pk, n, pk)
	}
	sb.WriteString("\n")

	if slugs := listProductSlugs(dataDir); len(slugs) > 0 {
		sb.WriteString("## IBM Product Overviews\n\n| Product | Page |\n|---|---|\n")
		for _, s := range slugs {
			fmt.Fprintf(&sb, "| `%s` | [%s.md](%s/%s.md) |\n", s, s, ProductsDir, s)
		}
		sb.WriteString("\n")
	}

	if items := listCommunity(dataDir); len(items) > 0 {
		sb.WriteString("## IBM Community\n\n")
		writeCommunityTable(&sb, items, CommunityDir+"/")

		var csb strings.Builder
		fmt.Fprintf(&csb, "# IBM Community — Index\n\n_Generated: %s · %d items_\n\n", now, len(items))
		writeCommunityTable(&csb, items, "")
		if err := os.WriteFile(filepath.Join(dataDir, "kb", CommunityDir, "INDEX.md"), []byte(csb.String()), 0o644); err != nil {
			return err
		}
	}

	if err := os.MkdirAll(filepath.Join(dataDir, "kb"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dataDir, "kb", "INDEX.md"), []byte(sb.String()), 0o644)
}

// --------------------------------------------------------------------------
// Internal helpers
// --------------------------------------------------------------------------

// stripNoise removes IBM Docs boilerplate HTML before conversion.
func stripNoise(html string) string {
	// Strip lastModifiedDate div.
	html = noiseLastModRE.ReplaceAllString(html, "")
	// Strip related-links / bottom-section-parent nav blocks.
	html = noiseRelatedNavRE.ReplaceAllString(html, "")
	// Strip img tags entirely.
	html = noiseImgRE.ReplaceAllString(html, "")
	// Unwrap <span class="ph"> product name placeholders — keep text.
	html = noiseSpanPhRE.ReplaceAllStringFunc(html, func(m string) string {
		inner := noiseSpanInnerRE.FindStringSubmatch(m)
		if len(inner) > 1 {
			return inner[1]
		}
		return ""
	})
	return html
}

// decodeIBMLinks replaces ibm.com/links?url=<encoded> with the decoded target URL.
func decodeIBMLinks(html string) string {
	return ibmLinkRE.ReplaceAllStringFunc(html, func(m string) string {
		sub := ibmLinkURLRE.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		decoded := strings.ReplaceAll(sub[1], "%3A", ":") // minimal decode for common case
		decoded = strings.ReplaceAll(decoded, "%2F", "/")
		decoded = strings.ReplaceAll(decoded, "%3F", "?")
		decoded = strings.ReplaceAll(decoded, "%3D", "=")
		decoded = strings.ReplaceAll(decoded, "%26", "&")
		return `href="` + decoded + `"`
	})
}

func uniqueStrings(ss []string) []string {
	seen := make(map[string]bool, len(ss))
	out := ss[:0]
	for _, s := range ss {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func firstHeading(md string) string {
	for _, line := range strings.SplitN(md, "\n", 20) {
		if strings.HasPrefix(line, "# ") {
			return strings.TrimPrefix(line, "# ")
		}
	}
	return ""
}

func oneLiner(md string) string {
	for _, line := range strings.Split(md, "\n") {
		s := strings.TrimSpace(line)
		if s != "" && !strings.HasPrefix(s, "#") && !strings.HasPrefix(s, "Last Updated") {
			return s
		}
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// BrowserURL constructs a GUESSED IBM Docs browser URL for a topic.
//
// Deprecated: the real ?topic= slug is NOT derivable from the topic ID (it is
// built by IBM from the parent section and the title, e.g. topic ID
// "configuring_sni" is really "cli-configuring-server-name-indication-sni").
// URLs produced here usually redirect to the product root. Use the
// "source_url" frontmatter field, which is resolved via the Search API and
// memoized in the cache. Kept only for backward compatibility.
func BrowserURL(productKey, topicID, lang string) string {
	topicSlug := strings.ReplaceAll(topicID, "_", "-")
	return fmt.Sprintf("https://www.ibm.com/docs/%s/%s?topic=%s", lang, productKey, topicSlug)
}

// BrowserURLFromFrontmatter returns the IBM Docs browser URL from frontmatter data.
//
// It prefers the memoized, search-verified "source_url" field. Only when that is
// absent does it fall back to the deprecated guessed BrowserURL (which may be wrong).
func BrowserURLFromFrontmatter(fm map[string]any, lang string) string {
	if u, _ := fm["source_url"].(string); u != "" {
		return u
	}
	productKey, _ := fm["product"].(string)
	topicID, _ := fm["topic"].(string)
	if productKey == "" || topicID == "" {
		return ""
	}
	return BrowserURL(productKey, topicID, lang)
}
