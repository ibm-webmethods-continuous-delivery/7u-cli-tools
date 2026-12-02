package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/cache"
	"github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs/internal/kb"
)

func writeKB(t *testing.T, dataDir, rel, content string) string {
	t.Helper()
	p := filepath.Join(dataDir, "kb", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// setupProductCmd points the product commands at srv and a temp data dir.
func setupProductCmd(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	dir := t.TempDir()
	oldCfg, oldFlags := cfg, productFlags
	t.Cleanup(func() { cfg, productFlags = oldCfg, oldFlags })
	cfg.DataDir = dir
	cfg.CacheTTL = time.Hour
	cfg.Delay = 0
	cfg.Lang = "en"
	productFlags.baseURL = srv.URL
	productFlags.refresh = false
	productFlags.stdout = false
	productFlags.jsonOutput = false
	return dir
}

func productServer(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	html, err := os.ReadFile("../internal/products/testdata/product.html")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write(html)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRunProductGet_WritesKBCachesAndIndexes(t *testing.T) {
	var hits atomic.Int32
	dir := setupProductCmd(t, productServer(t, &hits))

	if err := runProductGet("webmethods-integration"); err != nil {
		t.Fatal(err)
	}
	md, err := os.ReadFile(filepath.Join(dir, "kb", "products", "webmethods-integration.md"))
	if err != nil || !strings.HasPrefix(string(md), "# IBM webMethods Integration") {
		t.Fatalf("kb file: %v\n%s", err, md)
	}
	if _, err := os.Stat(cache.KeyProduct(dir, "pages/webmethods-integration.html")); err != nil {
		t.Errorf("raw page not cached: %v", err)
	}
	top, _ := os.ReadFile(filepath.Join(dir, "kb", "INDEX.md"))
	if !strings.Contains(string(top), "IBM Product Overviews") || !strings.Contains(string(top), "products/webmethods-integration.md") {
		t.Errorf("top-level index does not list the product page:\n%s", top)
	}

	// Second call within TTL must not hit the network.
	if err := runProductGet("https://www.ibm.com/products/webmethods-integration"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Errorf("network hits = %d, want 1 (second get served from cache)", hits.Load())
	}

	// --refresh forces a re-fetch.
	productFlags.refresh = true
	if err := runProductGet("webmethods-integration"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Errorf("network hits = %d, want 2 after --refresh", hits.Load())
	}
}

func TestRunProductGet_SlashSlugAndInvalidSlug(t *testing.T) {
	var hits atomic.Int32
	dir := setupProductCmd(t, productServer(t, &hits))

	if err := runProductGet("integration/webmethods-integration-flow-pilot"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "kb", "products", "integration", "webmethods-integration-flow-pilot.md")); err != nil {
		t.Errorf("nested slug file missing: %v", err)
	}
	// Must not be misread as a documentation product by the index rebuild.
	top, _ := os.ReadFile(filepath.Join(dir, "kb", "INDEX.md"))
	if strings.Contains(string(top), "| `products` |") || strings.Contains(string(top), "| `products/integration` |") {
		t.Errorf("products/ treated as a documentation product:\n%s", top)
	}

	before := hits.Load()
	if err := runProductGet("../../etc/passwd"); err == nil {
		t.Error("path traversal slug must be rejected")
	}
	if hits.Load() != before {
		t.Error("invalid slug must be rejected before any network call")
	}
}

func TestRunProductCatalog_CachesRaw(t *testing.T) {
	var hits atomic.Int32
	model, err := os.ReadFile("../internal/products/testdata/model.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write(model)
	}))
	defer srv.Close()
	dir := setupProductCmd(t, srv)

	for i := 0; i < 2; i++ {
		if err := runProductCatalog(); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("network hits = %d, want 1", hits.Load())
	}
	if _, err := os.Stat(cache.KeyProduct(dir, "catalog.json")); err != nil {
		t.Errorf("catalog not cached: %v", err)
	}
}

func TestRebuildIndexes_IgnoresProductOverviews(t *testing.T) {
	dir := t.TempDir()
	writeKB(t, dir, "demo/overview/en.md", "# Overview\n\ndoc content\n")
	writeKB(t, dir, "products/mq.md", "# MQ\n")
	writeKB(t, dir, "products/integration/flow-pilot.md", "# Flow Pilot\n")

	if err := rebuildIndexes(dir); err != nil {
		t.Fatal(err)
	}
	top, _ := os.ReadFile(filepath.Join(dir, "kb", "INDEX.md"))
	s := string(top)
	if !strings.Contains(s, "| `demo` | 1 |") {
		t.Errorf("doc product missing:\n%s", s)
	}
	if strings.Contains(s, "| `products") {
		// the overview table uses | `mq` | — only a doc-product row would start with `products
		t.Errorf("product overviews counted as documentation products:\n%s", s)
	}
	for _, want := range []string{"products/mq.md", "products/integration/flow-pilot.md"} {
		if !strings.Contains(s, want) {
			t.Errorf("index lacks %s:\n%s", want, s)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "kb", "products", "INDEX.md")); !os.IsNotExist(err) {
		t.Errorf("must not write kb/products/INDEX.md, stat err = %v", err)
	}
}

func TestTrim_LeavesProductOverviewsAlone(t *testing.T) {
	dir := t.TempDir()
	oldCfg, oldFlags := cfg, trimFlags
	t.Cleanup(func() { cfg, trimFlags = oldCfg, oldFlags })
	cfg.DataDir = dir
	trimFlags.stubsOnly = true

	stub := writeKB(t, dir, "demo/thin/en.md", "---\nstub: true\n---\n\n# Thin\n")
	prod := writeKB(t, dir, "products/mq.md", "stub: true\n# MQ\n")
	nested := writeKB(t, dir, "products/integration/flow-pilot.md", "stub: true\n# FP\n")

	if err := trimCmd.RunE(trimCmd, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stub); !os.IsNotExist(err) {
		t.Errorf("doc stub should be removed, stat err = %v", err)
	}
	for _, p := range []string{prod, nested} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("product overview %s must survive trim: %v", p, err)
		}
	}
}

func TestIsProductsPath(t *testing.T) {
	for in, want := range map[string]bool{
		"products/mq.md":      true,
		"products/a/b.md":     true,
		"products":            false,
		"demo/products/x.md":  false,
		"productsx/mq.md":     false,
		"demo/overview/en.md": false,
	} {
		if got := kb.IsProductsPath(in); got != want {
			t.Errorf("IsProductsPath(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestBuildKB_WithoutContentCacheStillIndexesProducts(t *testing.T) {
	dir := t.TempDir()
	oldCfg := cfg
	t.Cleanup(func() { cfg = oldCfg })
	cfg.DataDir = dir
	writeKB(t, dir, "products/mq.md", "# MQ\n")

	if err := buildKBCmd.RunE(buildKBCmd, nil); err != nil {
		t.Fatalf("build-kb must not fail when cache/content is absent: %v", err)
	}
	top, _ := os.ReadFile(filepath.Join(dir, "kb", "INDEX.md"))
	if !strings.Contains(string(top), "products/mq.md") {
		t.Errorf("index lacks product page:\n%s", top)
	}
}
