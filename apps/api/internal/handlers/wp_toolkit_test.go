package handlers

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverAndHardenWordPressSite(t *testing.T) {
	webRoot := t.TempDir()
	siteDir := filepath.Join(webRoot, "blog.example.com", "public_html")
	if err := os.MkdirAll(filepath.Join(siteDir, "wp-includes"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(siteDir, "wp-content", "plugins", "akismet"), 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(siteDir, "wp-includes", "version.php"), []byte("<?php $wp_version = '6.7.2';"), 0644)
	_ = os.WriteFile(filepath.Join(siteDir, "wp-config.php"), []byte("<?php\ndefine('WP_DEBUG', false);\n/* That's all, stop editing! */\n"), 0644)
	_ = os.WriteFile(filepath.Join(siteDir, "readme.html"), []byte("readme"), 0644)

	sites := discoverWordPressSites(webRoot)
	if len(sites) != 1 {
		t.Fatalf("expected 1 discovered WP site, got %d", len(sites))
	}
	if sites[0].WPVersion != "6.7.2" || sites[0].PluginCount != 1 {
		t.Fatalf("unexpected site metadata: %+v", sites[0])
	}
	if sites[0].SecurityScore >= 100 {
		t.Fatalf("expected unhardened site score < 100, got %d", sites[0].SecurityScore)
	}

	actions, err := applyWordPressHardening(siteDir)
	if err != nil {
		t.Fatalf("hardening failed: %v", err)
	}
	if len(actions) < 3 {
		t.Fatalf("expected at least 3 hardening actions, got %v", actions)
	}

	after := discoverWordPressSites(webRoot)
	if after[0].SecurityScore != 100 {
		t.Fatalf("expected hardened WP site score 100, got %d (%+v)", after[0].SecurityScore, after[0])
	}
}
