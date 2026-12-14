package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestKeyTOC(t *testing.T) {
	cases := []struct {
		productKey, lang, want string
	}{
		{"wm-integration-ipaas", "en", "data/cache/toc/wm-integration-ipaas/en.json"},
		{"kubecost/self-hosted/3.x", "fr", "data/cache/toc/kubecost/self-hosted/3.x/fr.json"},
		{"integration-saas-lib/integration-saas/saas", "en", "data/cache/toc/integration-saas-lib/integration-saas/saas/en.json"},
	}
	for _, c := range cases {
		got := KeyTOC("data", c.productKey, c.lang)
		// normalise to forward slashes for comparison
		got = filepath.ToSlash(got)
		if got != c.want {
			t.Errorf("KeyTOC(%q,%q) = %q, want %q", c.productKey, c.lang, got, c.want)
		}
	}
}

func TestKeyContent(t *testing.T) {
	cases := []struct {
		productKey, href, lang, want string
	}{
		{
			// flat href — single path segment after product ID
			"wm-integration-ipaas",
			"SSGOVO/wmint_public_apis.html",
			"en",
			"data/cache/content/wm-integration-ipaas/wmint_public_apis/en.json",
		},
		{
			// deep path — index.html under nested dir; uniqueness preserved
			"instana-observability/standard/1.0.325",
			"SSZMH3N_1.0.325/src/pages/ecosystem/action-ansible/index.html",
			"en",
			"data/cache/content/instana-observability/standard/1.0.325/src/pages/ecosystem/action-ansible/index/en.json",
		},
		{
			// ?cp= must be stripped from cache key; path preserved
			"kubecost/self-hosted/3.x",
			"SSW0JQG_2.x/architecture/user-metrics.html?cp=SSW0JQG_3.0.x",
			"en",
			"data/cache/content/kubecost/self-hosted/3.x/architecture/user-metrics/en.json",
		},
		{
			// ?cp= with trailing params
			"kubecost/self-hosted/3.x",
			"SSW0JQG_2.x/arch/metrics.html?cp=SSW0JQG_3.0.x&foo=bar",
			"en",
			"data/cache/content/kubecost/self-hosted/3.x/arch/metrics/en.json",
		},
	}
	for _, c := range cases {
		got := KeyContent("data", c.productKey, c.href, c.lang)
		got = filepath.ToSlash(got)
		if got != c.want {
			t.Errorf("KeyContent(%q,%q,%q) = %q, want %q", c.productKey, c.href, c.lang, got, c.want)
		}
	}
}

func TestValid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "entry.json")
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	if !Valid(path, time.Hour) {
		t.Error("freshly written file should be valid within a 1h TTL")
	}
	if Valid(path, 0) {
		t.Error("a ttl of 0 must always report the entry as stale")
	}
	if Valid(filepath.Join(dir, "missing.json"), time.Hour) {
		t.Error("a non-existent file must never be valid")
	}

	// Backdate the file beyond the TTL window.
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if Valid(path, time.Hour) {
		t.Error("an entry older than the ttl should be reported as stale")
	}
}

func TestKeyProductAndRawRoundTrip(t *testing.T) {
	dir := t.TempDir()
	got := filepath.ToSlash(KeyProduct("data", "pages/integration/flow-pilot.html"))
	if got != "data/cache/products/pages/integration/flow-pilot.html" {
		t.Errorf("KeyProduct = %q", got)
	}

	path := KeyProduct(dir, "pages/mq.html")
	if err := SaveRaw(path, []byte("<html/>")); err != nil {
		t.Fatal(err)
	}
	b, err := LoadRaw(path)
	if err != nil || string(b) != "<html/>" {
		t.Errorf("LoadRaw = %q, %v", b, err)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("temp file left behind: %v", err)
	}
}

func TestKeyCommunity(t *testing.T) {
	got := filepath.ToSlash(KeyCommunity("data", "threads/question/x.html"))
	if got != "data/cache/community/threads/question/x.html" {
		t.Errorf("KeyCommunity = %q", got)
	}
	path := KeyCommunity(t.TempDir(), "blogs/a/2025/08/12/p.html")
	if err := SaveRaw(path, []byte("<html/>")); err != nil {
		t.Fatal(err)
	}
	if b, err := LoadRaw(path); err != nil || string(b) != "<html/>" {
		t.Errorf("LoadRaw = %q, %v", b, err)
	}
}
