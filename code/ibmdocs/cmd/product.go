package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/cache"
	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/config"
	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/ibmdocs"
	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/kb"
	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/products"
)

var productFlags struct {
	baseURL string

	page      int
	size      int
	sort      string
	sortOrder string
	urlOnly   bool

	jsonOutput bool
	stdout     bool
	refresh    bool
}

var productCmd = &cobra.Command{
	Use:     "product",
	Aliases: []string{"p"},
	Short:   "Discover IBM products and read product overviews (ibm.com/products)",
	Long: `Direct access to the public IBM product catalog on https://www.ibm.com/products,
bypassing the browser SPA, tracking scripts and chat widgets.

  product suggest <prefix>    autocomplete keywords
  product search <query>      catalog search
  product ai-summary <query>  watsonx product comparison
  product get <slug-or-url>   product page -> <data>/kb/products/<slug>.md
  product catalog             catalog size, facets and sort options`,
}

func init() {
	productCmd.PersistentFlags().StringVar(&productFlags.baseURL, "products-base-url",
		envOr(config.EnvProductsBaseURL, products.DefaultBaseURL),
		"IBM web site base URL for the product catalog (env: "+config.EnvProductsBaseURL+")")

	searchP := &cobra.Command{
		Use:   "search <query>",
		Short: "Search the IBM product catalog",
		Args:  cobra.ExactArgs(1),
		RunE:  func(_ *cobra.Command, args []string) error { return runProductSearch(args[0]) },
	}
	sf := searchP.Flags()
	sf.IntVarP(&productFlags.page, "page", "p", 1, "Page number")
	sf.IntVarP(&productFlags.size, "size", "s", 30,
		"Items per page. IBM only honours 10, 20 or 30; any other value is served as 30 "+
			"(the range in the output always shows what was actually returned)")
	sf.StringVar(&productFlags.sort, "sort", "", "Sort key (e.g. pageviews, title.keyword)")
	sf.StringVar(&productFlags.sortOrder, "sort-order", "asc", "Sort order (asc or desc)")
	sf.BoolVar(&productFlags.jsonOutput, "json", false, "Output as structured JSON")
	sf.BoolVar(&productFlags.urlOnly, "url-only", false, "Print only the product URLs")

	suggestP := &cobra.Command{
		Use:   "suggest <prefix>",
		Short: "Autocomplete search suggestions",
		Args:  cobra.ExactArgs(1),
		RunE:  func(_ *cobra.Command, args []string) error { return runProductSuggest(args[0]) },
	}
	suggestP.Flags().BoolVar(&productFlags.jsonOutput, "json", false, "Output as JSON string array")

	aiP := &cobra.Command{
		Use:   "ai-summary <query>",
		Short: "watsonx AI synthesis and product comparison",
		Args:  cobra.ExactArgs(1),
		RunE:  func(_ *cobra.Command, args []string) error { return runProductAISummary(args[0]) },
	}
	aiP.Flags().BoolVar(&productFlags.jsonOutput, "json", false, "Output structured JSON")

	getP := &cobra.Command{
		Use:   "get <slug-or-url>",
		Short: "Fetch a product page and export clean Markdown",
		Args:  cobra.ExactArgs(1),
		RunE:  func(_ *cobra.Command, args []string) error { return runProductGet(args[0]) },
	}
	gf := getP.Flags()
	gf.BoolVar(&productFlags.stdout, "stdout", false, "Print Markdown to stdout instead of only writing to <data>/kb/products/")
	gf.BoolVar(&productFlags.jsonOutput, "json", false, "Output structured JSON (metadata, sections, docLinks)")
	gf.BoolVar(&productFlags.refresh, "refresh", false, "Force re-fetching even if cached within TTL")

	catalogP := &cobra.Command{
		Use:   "catalog",
		Short: "Catalog size, facet taxonomy and sort options",
		Args:  cobra.NoArgs,
		RunE:  func(_ *cobra.Command, _ []string) error { return runProductCatalog() },
	}
	catalogP.Flags().BoolVar(&productFlags.refresh, "refresh", false, "Force re-fetching even if cached within TTL")

	productCmd.AddCommand(searchP, suggestP, aiP, getP, catalogP)
	rootCmd.AddCommand(productCmd)
}

// newHTTPClient builds the shared HTTP core plus the [RATE LIMIT] reporter
// every command that uses it must call (deferred) before returning.
func newHTTPClient() (*ibmdocs.Client, func(), error) {
	logger := buildLogger(cfg.Verbose)
	ibmdocs.ToolVersion = version

	debugDir := ""
	if cfg.HTTPDebug {
		debugDir = filepath.Join(cfg.DataDir, "debug")
	}
	transport, err := ibmdocs.BuildTransport(cfg.ProxyURL, cfg.TLSCABundle)
	if err != nil {
		return nil, nil, err
	}
	hc := ibmdocs.New(cfg.CDNBaseURL, config.DefaultRequestTimeout, cfg.Delay, transport,
		debugDir, filepath.Join(cfg.DataDir, "requests.log"), logger)

	report := func() {
		retried, failed := hc.RateLimitStats()
		if retried == 0 && failed == 0 {
			return
		}
		fmt.Fprintf(os.Stderr,
			"[RATE LIMIT] ibm.com answered HTTP 429: %d request(s) retried with backoff, %d still throttled — results may be incomplete.\n",
			retried, failed)
		if failed > 0 {
			fmt.Fprintln(os.Stderr,
				"[RATE LIMIT] Wait a few minutes, then re-run the same command, optionally with a larger --delay (e.g. --delay 1s).")
		}
	}
	return hc, report, nil
}

// newProductClient builds the catalog client plus the [RATE LIMIT] reporter
// every product subcommand must call (deferred) before returning.
func newProductClient() (*products.Client, func(), error) {
	hc, report, err := newHTTPClient()
	if err != nil {
		return nil, nil, err
	}
	return products.New(hc, productFlags.baseURL), report, nil
}

func runProductSearch(query string) error {
	if productFlags.page < 1 || productFlags.size < 1 {
		return fmt.Errorf("--page and --size must be >= 1")
	}
	c, report, err := newProductClient()
	if err != nil {
		return err
	}
	defer report()

	res, err := c.Search(products.SearchOptions{
		Query: query, Page: productFlags.page, Size: productFlags.size,
		Sort: productFlags.sort, SortOrder: productFlags.sortOrder,
	})
	if err != nil {
		return err
	}
	switch {
	case productFlags.jsonOutput:
		return jsonEncode(res)
	case productFlags.urlOnly:
		for _, r := range res.Results {
			fmt.Println(r.URL)
		}
	default:
		fmt.Printf("=== IBM Product Search: %q (Total: %d items, showing %s) ===\n", res.Query, res.Total, res.Range)
		for _, r := range res.Results {
			tags := ""
			if len(r.Tags) > 0 {
				tags = " [" + strings.Join(r.Tags, ", ") + "]"
			}
			fmt.Printf("\n• %s%s\n  Slug: %s\n  URL:  %s\n  Desc: %s\n", r.Title, tags, r.Slug, r.URL, r.Description)
		}
	}
	return nil
}

func runProductSuggest(prefix string) error {
	c, report, err := newProductClient()
	if err != nil {
		return err
	}
	defer report()

	s, err := c.Suggest(prefix, cfg.Lang)
	if err != nil {
		return err
	}
	if productFlags.jsonOutput {
		return jsonEncode(s)
	}
	for _, x := range s {
		fmt.Println(x)
	}
	return nil
}

func runProductAISummary(query string) error {
	c, report, err := newProductClient()
	if err != nil {
		return err
	}
	defer report()

	res, err := c.AISummary(query)
	if err != nil {
		return err
	}
	if productFlags.jsonOutput {
		return jsonEncode(res)
	}
	if !res.Available {
		fmt.Printf("No AI summary available for query: %q\n", query)
		return nil
	}
	fmt.Printf("=== IBM watsonx AI Product Summary: %q ===\n\n%s\n", query, res.Markdown)
	if len(res.RecommendedProducts) > 0 {
		fmt.Println("\nRecommended Products:")
		for _, p := range res.RecommendedProducts {
			fmt.Printf("  - %s: %s\n", p.Title, p.URL)
		}
	}
	return nil
}

// cachedRaw returns the cached bytes at path when fresh (and !refresh);
// otherwise it calls fetch and stores the result.
func cachedRaw(path string, refresh bool, fetch func() ([]byte, error)) (data []byte, fromCache bool, err error) {
	if !refresh && cache.Valid(path, cfg.CacheTTL) {
		if data, err = cache.LoadRaw(path); err == nil {
			return data, true, nil
		}
	}
	if data, err = fetch(); err != nil {
		return nil, false, err
	}
	if sErr := cache.SaveRaw(path, data); sErr != nil {
		buildLogger(cfg.Verbose).Warn("product cache write failed", "path", path, "err", sErr)
	}
	return data, false, nil
}

func runProductGet(target string) error {
	c, report, err := newProductClient()
	if err != nil {
		return err
	}
	defer report()

	slug, err := c.NormalizeSlug(target)
	if err != nil {
		return err
	}
	raw, fromCache, err := cachedRaw(cache.KeyProduct(cfg.DataDir, "pages/"+slug+".html"), productFlags.refresh,
		func() ([]byte, error) { return c.PageRaw(slug) })
	if err != nil {
		return err
	}
	p, err := products.ParseProduct(string(raw), c.PageURL(slug))
	if err != nil {
		return err
	}
	path, err := kb.WriteProductFile(cfg.DataDir, slug, p.Markdown)
	if err != nil {
		return fmt.Errorf("write product markdown: %w", err)
	}
	// Refresh the top-level index so the new page is listed.
	if err := rebuildIndexes(cfg.DataDir); err != nil {
		buildLogger(cfg.Verbose).Warn("index rebuild failed", "err", err)
	}

	tag := ""
	if fromCache {
		tag = " (cached)"
	}
	fmt.Fprintf(os.Stderr, "  ✓ %s -> %s%s\n", slug, path, tag)

	switch {
	case productFlags.jsonOutput:
		return jsonEncode(p)
	case productFlags.stdout:
		fmt.Print(p.Markdown)
	}
	return nil
}

func runProductCatalog() error {
	c, report, err := newProductClient()
	if err != nil {
		return err
	}
	defer report()

	raw, _, err := cachedRaw(cache.KeyProduct(cfg.DataDir, "catalog.json"), productFlags.refresh, c.CatalogRaw)
	if err != nil {
		return err
	}
	cat, err := products.ParseCatalog(raw)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(cat)
}
