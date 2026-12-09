package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"hostvra/api/internal/audit"
	"hostvra/api/internal/config"
	"hostvra/api/internal/response"
)

var (
	wpVersionRegex      = regexp.MustCompile(`\$wp_version\s*=\s*['"]([^'"]+)['"]`)
	validStagingDomReg  = regexp.MustCompile(`^[a-zA-Z0-9.-]{3,120}$`)
)

// WPSiteOverview represents one discovered WordPress site under /var/www.
type WPSiteOverview struct {
	Domain             string `json:"domain"`
	Path               string `json:"path"`
	WPVersion          string `json:"wp_version"`
	SecurityScore      int    `json:"security_score"`
	FileEditDisabled   bool   `json:"file_edit_disabled"`
	DebugDisabled      bool   `json:"debug_disabled"`
	XMLRPCBlocked      bool   `json:"xmlrpc_blocked"`
	ConfigPermHardened bool   `json:"config_perm_hardened"`
	ReadmeRemoved      bool   `json:"readme_removed"`
	PluginCount        int    `json:"plugin_count"`
}

// WPToolkitHandler provides aaPanel-style WP Toolkit Pro discovery, SSO, hardening & staging clone.
type WPToolkitHandler struct {
	cfg     *config.Config
	audit   *audit.Logger
	webRoot string
}

// NewWPToolkitHandler creates a WPToolkitHandler.
func NewWPToolkitHandler(cfg *config.Config, auditLogger *audit.Logger) *WPToolkitHandler {
	return &WPToolkitHandler{
		cfg:     cfg,
		audit:   auditLogger,
		webRoot: "/var/www",
	}
}

// ListSites scans /var/www for WordPress installations and computes live security scores.
func (h *WPToolkitHandler) ListSites(w http.ResponseWriter, r *http.Request) {
	sites := discoverWordPressSites(h.webRoot)
	response.JSON(w, http.StatusOK, map[string]interface{}{
		"total": len(sites),
		"sites": sites,
	}, nil)
}

// HardenSite applies 1-click WordPress security hardening on a discovered WP site.
func (h *WPToolkitHandler) HardenSite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
		return
	}

	sitePath := filepath.Clean(strings.TrimSpace(req.Path))
	if !isSafeWPDir(h.webRoot, sitePath) {
		response.Error(w, http.StatusBadRequest, "INVALID_WP_PATH", "Path must be a valid WordPress installation inside "+h.webRoot, nil, "")
		return
	}

	actions, err := applyWordPressHardening(sitePath)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "HARDEN_FAILED", err.Error(), nil, "")
		return
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "wordpress.toolkit.harden", "wordpress", sitePath, "success", "", map[string]interface{}{
			"actions": actions,
		})
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"path":    sitePath,
		"actions": actions,
		"message": fmt.Sprintf("WordPress security hardening applied (%d checks hardened)", len(actions)),
	}, nil)
}

// GenerateMagicLogin creates a 60-second single-use WP-Admin SSO login URL.
func (h *WPToolkitHandler) GenerateMagicLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain string `json:"domain"`
		Path   string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
		return
	}

	sitePath := filepath.Clean(strings.TrimSpace(req.Path))
	domain := strings.TrimSpace(req.Domain)
	if !isSafeWPDir(h.webRoot, sitePath) || !validStagingDomReg.MatchString(domain) {
		response.Error(w, http.StatusBadRequest, "INVALID_WP_SITE", "Valid WordPress site path and domain required", nil, "")
		return
	}

	tokenBytes := make([]byte, 24)
	if _, err := rand.Read(tokenBytes); err != nil {
		response.Error(w, http.StatusInternalServerError, "TOKEN_ERROR", "Failed to generate secure token", nil, "")
		return
	}
	token := hex.EncodeToString(tokenBytes)
	expiresAt := time.Now().Add(60 * time.Second).Unix()
	fileName := fmt.Sprintf("hostvra-sso-%s.php", token[:10])
	helperPath := filepath.Join(sitePath, fileName)

	phpHelper := fmt.Sprintf(`<?php
// Hostvra 1-Click WP-Admin Magic Login (Auto-Expires & Self-Deletes)
if (time() > %d || !isset($_GET['t']) || !hash_equals('%s', (string)$_GET['t'])) {
    @unlink(__FILE__);
    http_response_code(403);
    exit('Magic login link expired or invalid.');
}
@unlink(__FILE__);
require_once __DIR__ . '/wp-load.php';
$admins = get_users(['role' => 'administrator', 'number' => 1, 'orderby' => 'ID', 'order' => 'ASC']);
if (empty($admins)) {
    exit('No WordPress administrator user found.');
}
$user = $admins[0];
wp_set_current_user($user->ID);
wp_set_auth_cookie($user->ID, true);
do_action('wp_login', $user->user_login, $user);
wp_safe_redirect(admin_url());
exit;
`, expiresAt, token)

	if err := os.WriteFile(helperPath, []byte(phpHelper), 0644); err != nil {
		response.Error(w, http.StatusInternalServerError, "SSO_WRITE_FAILED", err.Error(), nil, "")
		return
	}

	// Auto-cleanup after 75s even if user never clicks the link
	go func(p string) {
		time.Sleep(75 * time.Second)
		_ = os.Remove(p)
	}(helperPath)

	loginURL := fmt.Sprintf("https://%s/%s?t=%s", domain, fileName, token)
	if h.audit != nil {
		h.audit.Log(r.Context(), r, "wordpress.toolkit.sso", "wordpress", domain, "success", "", nil)
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success":    true,
		"login_url":  loginURL,
		"expires_in": 60,
	}, nil)
}

// CloneToStaging copies a WordPress site's files to a clean staging directory under /var/www.
func (h *WPToolkitHandler) CloneToStaging(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SourcePath    string `json:"source_path"`
		StagingDomain string `json:"staging_domain"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
		return
	}

	srcPath := filepath.Clean(strings.TrimSpace(req.SourcePath))
	stagingDom := strings.ToLower(strings.TrimSpace(req.StagingDomain))
	if !isSafeWPDir(h.webRoot, srcPath) {
		response.Error(w, http.StatusBadRequest, "INVALID_SOURCE", "Invalid WordPress source path", nil, "")
		return
	}
	if !validStagingDomReg.MatchString(stagingDom) || strings.Contains(stagingDom, "..") {
		response.Error(w, http.StatusBadRequest, "INVALID_STAGING_DOMAIN", "Invalid staging domain name (e.g. staging.example.com)", nil, "")
		return
	}

	destPath := filepath.Join(h.webRoot, stagingDom, "public_html")
	if _, err := os.Stat(destPath); err == nil {
		response.Error(w, http.StatusConflict, "STAGING_EXISTS", "Staging directory already exists at "+destPath, nil, "")
		return
	}
	if err := os.MkdirAll(destPath, 0755); err != nil {
		response.Error(w, http.StatusInternalServerError, "MKDIR_FAILED", err.Error(), nil, "")
		return
	}

	// Copy site files excluding caches and logs
	var cmd *exec.Cmd
	if _, err := exec.LookPath("rsync"); err == nil {
		cmd = exec.Command("rsync", "-a", "--exclude=wp-content/cache/*", "--exclude=*.log", srcPath+"/", destPath+"/")
	} else {
		cmd = exec.Command("cp", "-a", srcPath+"/.", destPath+"/")
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		response.Error(w, http.StatusInternalServerError, "CLONE_FAILED",
			fmt.Sprintf("Failed to clone WordPress files: %s", strings.TrimSpace(string(out))), nil, "")
		return
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "wordpress.toolkit.clone", "wordpress", stagingDom, "success", "", map[string]interface{}{
			"source": srcPath,
			"dest":   destPath,
		})
	}

	response.JSON(w, http.StatusCreated, map[string]interface{}{
		"success":        true,
		"staging_domain": stagingDom,
		"staging_path":   destPath,
		"message":        fmt.Sprintf("Cloned WordPress files to %s. Bind '%s' in Websites to access staging.", destPath, stagingDom),
	}, nil)
}

func discoverWordPressSites(webRoot string) []WPSiteOverview {
	entries, err := os.ReadDir(webRoot)
	if err != nil {
		return []WPSiteOverview{}
	}
	sites := make([]WPSiteOverview, 0)
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || entry.Name() == "html" {
			continue
		}
		domain := entry.Name()
		candidates := []string{
			filepath.Join(webRoot, domain, "public_html"),
			filepath.Join(webRoot, domain),
		}
		for _, dir := range candidates {
			wpCfgPath := filepath.Join(dir, "wp-config.php")
			wpVerPath := filepath.Join(dir, "wp-includes", "version.php")
			info, statErr := os.Stat(wpCfgPath)
			if statErr != nil || info.IsDir() {
				continue
			}
			if _, verErr := os.Stat(wpVerPath); verErr != nil {
				continue
			}
			sites = append(sites, inspectWordPressSite(domain, dir, info))
			break
		}
	}
	return sites
}

func inspectWordPressSite(domain, dir string, cfgInfo os.FileInfo) WPSiteOverview {
	site := WPSiteOverview{
		Domain:    domain,
		Path:      dir,
		WPVersion: "Unknown",
	}

	// Read WP version
	if verBytes, err := os.ReadFile(filepath.Join(dir, "wp-includes", "version.php")); err == nil {
		if m := wpVersionRegex.FindSubmatch(verBytes); len(m) >= 2 {
			site.WPVersion = string(m[1])
		}
	}

	// Inspect wp-config.php flags
	if cfgBytes, err := os.ReadFile(filepath.Join(dir, "wp-config.php")); err == nil {
		cfgStr := string(cfgBytes)
		site.FileEditDisabled = strings.Contains(cfgStr, "DISALLOW_FILE_EDIT") && strings.Contains(cfgStr, "true")
		site.DebugDisabled = !strings.Contains(cfgStr, "define( 'WP_DEBUG', true )") && !strings.Contains(cfgStr, "define('WP_DEBUG', true)")
	}

	// Check wp-config.php permissions (no world-readable bit)
	site.ConfigPermHardened = (cfgInfo.Mode().Perm() & 0007) == 0

	// Check .htaccess XML-RPC block
	if htBytes, err := os.ReadFile(filepath.Join(dir, ".htaccess")); err == nil {
		site.XMLRPCBlocked = strings.Contains(strings.ToLower(string(htBytes)), "xmlrpc.php")
	}

	// Check readme.html removed
	_, readmeErr := os.Stat(filepath.Join(dir, "readme.html"))
	site.ReadmeRemoved = os.IsNotExist(readmeErr)

	// Count plugins
	if plugs, err := os.ReadDir(filepath.Join(dir, "wp-content", "plugins")); err == nil {
		for _, p := range plugs {
			if p.IsDir() && !strings.HasPrefix(p.Name(), ".") {
				site.PluginCount++
			}
		}
	}

	score := 0
	if site.FileEditDisabled {
		score += 25
	}
	if site.DebugDisabled {
		score += 20
	}
	if site.XMLRPCBlocked {
		score += 25
	}
	if site.ConfigPermHardened {
		score += 20
	}
	if site.ReadmeRemoved {
		score += 10
	}
	site.SecurityScore = score
	return site
}

func applyWordPressHardening(sitePath string) ([]string, error) {
	actions := make([]string, 0, 5)
	cfgPath := filepath.Join(sitePath, "wp-config.php")

	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("cannot read wp-config.php: %w", err)
	}
	cfgStr := string(rawCfg)
	modified := false

	if !strings.Contains(cfgStr, "DISALLOW_FILE_EDIT") {
		marker := "/* That's all, stop editing!"
		snippet := "define( 'DISALLOW_FILE_EDIT', true );\n"
		if strings.Contains(cfgStr, marker) {
			cfgStr = strings.Replace(cfgStr, marker, snippet+marker, 1)
		} else {
			cfgStr += "\n" + snippet
		}
		modified = true
		actions = append(actions, "Enabled DISALLOW_FILE_EDIT in wp-config.php")
	}
	if modified {
		if err := os.WriteFile(cfgPath, []byte(cfgStr), 0640); err != nil {
			return nil, fmt.Errorf("failed to update wp-config.php: %w", err)
		}
	}
	if err := os.Chmod(cfgPath, 0640); err == nil {
		actions = append(actions, "Locked wp-config.php permissions to 0640 (group-readable for PHP-FPM, blocked for world)")
	}

	// Block XML-RPC & wp-config.php in .htaccess
	htPath := filepath.Join(sitePath, ".htaccess")
	htRaw, _ := os.ReadFile(htPath)
	htStr := string(htRaw)
	if !strings.Contains(strings.ToLower(htStr), "xmlrpc.php") {
		block := "\n# Hostvra WP Toolkit Security Hardening\n<Files xmlrpc.php>\n  Order Deny,Allow\n  Deny from all\n</Files>\n<Files wp-config.php>\n  Order Deny,Allow\n  Deny from all\n</Files>\n"
		_ = os.WriteFile(htPath, []byte(htStr+block), 0644)
		actions = append(actions, "Blocked xmlrpc.php and wp-config.php in .htaccess")
	}

	// Remove readme.html & license.txt version disclosure
	for _, f := range []string{"readme.html", "license.txt"} {
		full := filepath.Join(sitePath, f)
		if err := os.Remove(full); err == nil {
			actions = append(actions, "Removed "+f)
		}
	}
	return actions, nil
}

func isSafeWPDir(webRoot, cleanPath string) bool {
	if cleanPath == "" || !filepath.IsAbs(cleanPath) || strings.Contains(cleanPath, "..") {
		return false
	}
	cleanRoot := filepath.Clean(webRoot)
	prefix := cleanRoot + string(os.PathSeparator)
	if !strings.HasPrefix(cleanPath, prefix) {
		return false
	}
	cfgPath := filepath.Join(cleanPath, "wp-config.php")
	if _, err := os.Stat(cfgPath); err != nil {
		return false
	}
	// Prevent symlink escape outside webRoot
	if resolved, err := filepath.EvalSymlinks(cfgPath); err == nil {
		resolvedRoot, rootErr := filepath.EvalSymlinks(cleanRoot)
		if rootErr != nil {
			resolvedRoot = cleanRoot
		}
		if !strings.HasPrefix(resolved, resolvedRoot+string(os.PathSeparator)) {
			return false
		}
	}
	return true
}
