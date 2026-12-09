package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"hostvra/api/internal/audit"
	"hostvra/api/internal/config"
	"hostvra/api/internal/response"
)

// SSHConfigState represents effective sshd security settings.
type SSHConfigState struct {
	Port                   int             `json:"port"`
	PermitRootLogin        string          `json:"permit_root_login"`
	PasswordAuthentication bool            `json:"password_authentication"`
	PubkeyAuthentication   bool            `json:"pubkey_authentication"`
	MaxAuthTries           int             `json:"max_auth_tries"`
	AuthorizedKeysCount    int             `json:"authorized_keys_count"`
	RecentLogins           []SSHLoginEntry `json:"recent_logins"`
}

// SSHLoginEntry represents one line from `last`.
type SSHLoginEntry struct {
	User   string `json:"user"`
	TTY    string `json:"tty"`
	IP     string `json:"ip"`
	Detail string `json:"detail"`
}

// SSHKeyEntry represents a parsed authorized_keys entry.
type SSHKeyEntry struct {
	Index   int    `json:"index"`
	Type    string `json:"type"`
	Preview string `json:"preview"`
	Comment string `json:"comment"`
}

// TamperTarget represents a website/file tamper-proof lock status.
type TamperTarget struct {
	Site      string `json:"site"`
	Path      string `json:"path"`
	Exists    bool   `json:"exists"`
	Immutable bool   `json:"immutable"`
}

// SSHTamperHandler manages SSH hardening, authorized keys, and chattr +i tamper-proof locks.
type SSHTamperHandler struct {
	cfg            *config.Config
	audit          *audit.Logger
	sshdDropInPath string
	authKeysPath   string
	webRoot        string
}

// NewSSHTamperHandler creates a new SSHTamperHandler.
func NewSSHTamperHandler(cfg *config.Config, auditLogger *audit.Logger) *SSHTamperHandler {
	return &SSHTamperHandler{
		cfg:            cfg,
		audit:          auditLogger,
		sshdDropInPath: "/etc/ssh/sshd_config.d/99-hostvra-hardening.conf",
		authKeysPath:   "/root/.ssh/authorized_keys",
		webRoot:        "/var/www",
	}
}

// GetSSHConfig returns current sshd hardening settings and recent logins.
func (h *SSHTamperHandler) GetSSHConfig(w http.ResponseWriter, r *http.Request) {
	state := h.readEffectiveSSHConfig()
	state.AuthorizedKeysCount = len(readAuthorizedKeys(h.authKeysPath))
	state.RecentLogins = readRecentSSHLogins()

	response.JSON(w, http.StatusOK, state, nil)
}

// UpdateSSHConfig safely updates sshd hardening settings with lockout protection & sshd -t rollback.
func (h *SSHTamperHandler) UpdateSSHConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Port                   int    `json:"port"`
		PermitRootLogin        string `json:"permit_root_login"`
		PasswordAuthentication bool   `json:"password_authentication"`
		PubkeyAuthentication   bool   `json:"pubkey_authentication"`
		MaxAuthTries           int    `json:"max_auth_tries"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
		return
	}

	if req.Port != 22 && (req.Port < 1024 || req.Port > 65535) {
		response.Error(w, http.StatusBadRequest, "INVALID_PORT", "SSH port must be 22 or between 1024 and 65535", nil, "")
		return
	}
	req.PermitRootLogin = strings.ToLower(strings.TrimSpace(req.PermitRootLogin))
	if req.PermitRootLogin != "yes" && req.PermitRootLogin != "prohibit-password" && req.PermitRootLogin != "no" {
		response.Error(w, http.StatusBadRequest, "INVALID_ROOT_POLICY", "permit_root_login must be yes, prohibit-password, or no", nil, "")
		return
	}
	if req.MaxAuthTries < 2 || req.MaxAuthTries > 10 {
		req.MaxAuthTries = 4
	}

	// Lockout protection: never disable password login when 0 SSH keys exist
	keys := readAuthorizedKeys(h.authKeysPath)
	if !req.PasswordAuthentication && len(keys) == 0 {
		response.Error(w, http.StatusConflict, "LOCKOUT_PREVENTED",
			"Cannot disable SSH password authentication until at least one SSH public key is added in Authorized Keys", nil, "")
		return
	}

	if err := os.MkdirAll(filepath.Dir(h.sshdDropInPath), 0755); err != nil {
		response.Error(w, http.StatusInternalServerError, "SSH_DIR_ERROR", err.Error(), nil, "")
		return
	}

	prevContent, hadPrev := readFileOptional(h.sshdDropInPath)
	newConf := renderSSHDHardeningConf(req.Port, req.PermitRootLogin, req.PasswordAuthentication, req.PubkeyAuthentication, req.MaxAuthTries)

	if err := os.WriteFile(h.sshdDropInPath, []byte(newConf), 0644); err != nil {
		response.Error(w, http.StatusInternalServerError, "WRITE_FAILED", err.Error(), nil, "")
		return
	}

	// Validate sshd syntax before reloading; rollback immediately on any error
	if _, err := exec.LookPath("sshd"); err == nil {
		if out, err := exec.Command("sshd", "-t").CombinedOutput(); err != nil {
			if hadPrev {
				_ = os.WriteFile(h.sshdDropInPath, prevContent, 0644)
			} else {
				_ = os.Remove(h.sshdDropInPath)
			}
			response.Error(w, http.StatusBadRequest, "SSHD_TEST_FAILED",
				fmt.Sprintf("sshd -t validation failed (rolled back): %s", strings.TrimSpace(string(out))), nil, "")
			return
		}
	}

	// If port changed, ensure UFW allows the new port before reloading sshd
	if req.Port != 22 {
		if _, err := exec.LookPath("ufw"); err == nil {
			_ = exec.Command("ufw", "allow", fmt.Sprintf("%d/tcp", req.Port)).Run()
		}
	}

	// Reload ssh service (Ubuntu uses 'ssh', RHEL uses 'sshd')
	if err := exec.Command("systemctl", "reload", "ssh").Run(); err != nil {
		_ = exec.Command("systemctl", "reload", "sshd").Run()
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "security.ssh.update", "ssh", "sshd_config", "success", "", map[string]interface{}{
			"port":            req.Port,
			"root_login":      req.PermitRootLogin,
			"password_auth":   req.PasswordAuthentication,
			"max_auth_tries":  req.MaxAuthTries,
		})
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("SSH hardening applied cleanly (Port %d)", req.Port),
	}, nil)
}

// ListSSHKeys returns all installed public keys from authorized_keys.
func (h *SSHTamperHandler) ListSSHKeys(w http.ResponseWriter, r *http.Request) {
	keys := readAuthorizedKeys(h.authKeysPath)
	response.JSON(w, http.StatusOK, map[string]interface{}{
		"total": len(keys),
		"keys":  keys,
	}, nil)
}

// AddSSHKey validates and appends a public key to authorized_keys.
func (h *SSHTamperHandler) AddSSHKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PublicKey string `json:"public_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
		return
	}

	keyLine := strings.TrimSpace(req.PublicKey)
	if !isValidSSHPublicKey(keyLine) {
		response.Error(w, http.StatusBadRequest, "INVALID_SSH_KEY",
			"Invalid SSH public key format (must start with ssh-ed25519, ssh-rsa, or ecdsa-sha2-*)", nil, "")
		return
	}

	if err := os.MkdirAll(filepath.Dir(h.authKeysPath), 0700); err != nil {
		response.Error(w, http.StatusInternalServerError, "SSH_DIR_ERROR", err.Error(), nil, "")
		return
	}

	existingRaw, _ := os.ReadFile(h.authKeysPath)
	existingLines := splitNonEmptyLines(string(existingRaw))
	for _, line := range existingLines {
		if strings.TrimSpace(line) == keyLine {
			response.Error(w, http.StatusConflict, "DUPLICATE_KEY", "This SSH public key is already installed", nil, "")
			return
		}
	}

	existingLines = append(existingLines, keyLine)
	content := strings.Join(existingLines, "\n") + "\n"
	if err := os.WriteFile(h.authKeysPath, []byte(content), 0600); err != nil {
		response.Error(w, http.StatusInternalServerError, "WRITE_KEY_FAILED", err.Error(), nil, "")
		return
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "security.ssh.key_add", "ssh", "authorized_keys", "success", "", nil)
	}

	response.JSON(w, http.StatusCreated, map[string]interface{}{
		"success": true,
		"message": "SSH public key added successfully",
	}, nil)
}

// DeleteSSHKey removes an SSH public key by 0-based index, preventing lockout.
func (h *SSHTamperHandler) DeleteSSHKey(w http.ResponseWriter, r *http.Request) {
	idxStr := chi.URLParam(r, "index")
	idx, err := strconv.Atoi(strings.TrimSpace(idxStr))
	if err != nil || idx < 0 {
		response.Error(w, http.StatusBadRequest, "INVALID_INDEX", "Invalid key index", nil, "")
		return
	}

	existingRaw, err := os.ReadFile(h.authKeysPath)
	if err != nil {
		response.Error(w, http.StatusNotFound, "KEYS_NOT_FOUND", "authorized_keys file not found", nil, "")
		return
	}

	lines := splitNonEmptyLines(string(existingRaw))
	if idx >= len(lines) {
		response.Error(w, http.StatusNotFound, "KEY_NOT_FOUND", "SSH key index out of range", nil, "")
		return
	}

	// Prevent lockout if deleting last key while PasswordAuthentication is disabled
	state := h.readEffectiveSSHConfig()
	if len(lines) == 1 && !state.PasswordAuthentication {
		response.Error(w, http.StatusConflict, "LOCKOUT_PREVENTED",
			"Cannot delete the last SSH key while PasswordAuthentication is disabled", nil, "")
		return
	}

	updated := append(lines[:idx], lines[idx+1:]...)
	content := ""
	if len(updated) > 0 {
		content = strings.Join(updated, "\n") + "\n"
	}
	if err := os.WriteFile(h.authKeysPath, []byte(content), 0600); err != nil {
		response.Error(w, http.StatusInternalServerError, "WRITE_KEY_FAILED", err.Error(), nil, "")
		return
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "security.ssh.key_delete", "ssh", "authorized_keys", "success", "", map[string]interface{}{
			"index": idx,
		})
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "SSH public key removed",
	}, nil)
}

// GetTamperStatus scans websites under /var/www and reports chattr +i immutable lock status on key files.
func (h *SSHTamperHandler) GetTamperStatus(w http.ResponseWriter, r *http.Request) {
	entries, err := os.ReadDir(h.webRoot)
	targets := make([]TamperTarget, 0)
	if err == nil {
		candidates := []string{"public_html/wp-config.php", "public_html/index.php", "public_html/.htaccess", "wp-config.php", "index.php", ".htaccess"}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || entry.Name() == "html" {
				continue
			}
			siteName := entry.Name()
			siteDir := filepath.Join(h.webRoot, siteName)
			for _, rel := range candidates {
				full := filepath.Join(siteDir, rel)
				if info, statErr := os.Stat(full); statErr == nil && !info.IsDir() {
					targets = append(targets, TamperTarget{
						Site:      siteName,
						Path:      full,
						Exists:    true,
						Immutable: isFileImmutable(full),
					})
				}
			}
		}
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"web_root": h.webRoot,
		"total":    len(targets),
		"targets":  targets,
	}, nil)
}

// ToggleTamperLock applies or removes Linux chattr +i immutable protection on a /var/www file.
func (h *SSHTamperHandler) ToggleTamperLock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
		Lock bool   `json:"lock"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
		return
	}

	cleanPath := filepath.Clean(strings.TrimSpace(req.Path))
	if !isSafeWebRootFile(h.webRoot, cleanPath) {
		response.Error(w, http.StatusBadRequest, "INVALID_PATH", "Target path must be a valid file inside "+h.webRoot, nil, "")
		return
	}

	info, err := os.Stat(cleanPath)
	if err != nil || info.IsDir() {
		response.Error(w, http.StatusNotFound, "FILE_NOT_FOUND", "Target file does not exist", nil, "")
		return
	}

	flag := "-i"
	verb := "unlocked"
	if req.Lock {
		flag = "+i"
		verb = "locked (immutable)"
	}

	out, err := exec.Command("chattr", flag, cleanPath).CombinedOutput()
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "CHATTR_FAILED",
			fmt.Sprintf("chattr %s failed: %s", flag, strings.TrimSpace(string(out))), nil, "")
		return
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "security.tamper."+verb, "tamper_proof", cleanPath, "success", "", map[string]interface{}{
			"lock": req.Lock,
		})
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success":   true,
		"path":      cleanPath,
		"immutable": req.Lock,
		"message":   fmt.Sprintf("File %s %s successfully", cleanPath, verb),
	}, nil)
}

func (h *SSHTamperHandler) readEffectiveSSHConfig() SSHConfigState {
	state := SSHConfigState{
		Port:                   22,
		PermitRootLogin:        "yes",
		PasswordAuthentication: true,
		PubkeyAuthentication:   true,
		MaxAuthTries:           6,
		RecentLogins:           []SSHLoginEntry{},
	}

	// Read main sshd_config first, then override with drop-in if present
	files := []string{"/etc/ssh/sshd_config", h.sshdDropInPath}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		applySSHDConfigLines(&state, string(raw))
	}
	return state
}

func applySSHDConfigLines(state *SSHConfigState, content string) {
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.ToLower(fields[0])
		val := strings.ToLower(fields[1])
		switch key {
		case "port":
			if p, err := strconv.Atoi(val); err == nil && p > 0 {
				state.Port = p
			}
		case "permitrootlogin":
			state.PermitRootLogin = val
		case "passwordauthentication":
			state.PasswordAuthentication = (val == "yes")
		case "pubkeyauthentication":
			state.PubkeyAuthentication = (val == "yes")
		case "maxauthtries":
			if m, err := strconv.Atoi(val); err == nil && m > 0 {
				state.MaxAuthTries = m
			}
		}
	}
}

func renderSSHDHardeningConf(port int, rootLogin string, passwordAuth, pubkeyAuth bool, maxTries int) string {
	yn := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	return fmt.Sprintf(
		"# Managed by Hostvra Security Hardening\nPort %d\nPermitRootLogin %s\nPasswordAuthentication %s\nPubkeyAuthentication %s\nMaxAuthTries %d\n",
		port, rootLogin, yn(passwordAuth), yn(pubkeyAuth), maxTries,
	)
}

func isValidSSHPublicKey(line string) bool {
	if line == "" || strings.ContainsAny(line, "\r\n") {
		return false
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return false
	}
	prefix := fields[0]
	allowed := []string{"ssh-ed25519", "ssh-rsa", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521", "sk-ssh-ed25519@openssh.com"}
	for _, a := range allowed {
		if prefix == a && len(fields[1]) >= 24 {
			return true
		}
	}
	return false
}

func readAuthorizedKeys(path string) []SSHKeyEntry {
	raw, err := os.ReadFile(path)
	if err != nil {
		return []SSHKeyEntry{}
	}
	lines := splitNonEmptyLines(string(raw))
	out := make([]SSHKeyEntry, 0, len(lines))
	for i, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		keyBody := fields[1]
		preview := keyBody
		if len(keyBody) > 28 {
			preview = keyBody[:16] + "..." + keyBody[len(keyBody)-10:]
		}
		comment := ""
		if len(fields) >= 3 {
			comment = strings.Join(fields[2:], " ")
		}
		out = append(out, SSHKeyEntry{
			Index:   i,
			Type:    fields[0],
			Preview: preview,
			Comment: comment,
		})
	}
	return out
}

func readRecentSSHLogins() []SSHLoginEntry {
	out, err := exec.Command("last", "-n", "12", "-i").Output()
	if err != nil {
		return []SSHLoginEntry{}
	}
	entries := make([]SSHLoginEntry, 0)
	for _, rawLine := range strings.Split(string(out), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "wtmp ") || strings.HasPrefix(line, "reboot ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		entries = append(entries, SSHLoginEntry{
			User:   fields[0],
			TTY:    fields[1],
			IP:     fields[2],
			Detail: strings.Join(fields[3:], " "),
		})
	}
	return entries
}

func isFileImmutable(path string) bool {
	out, err := exec.Command("lsattr", "-d", path).Output()
	if err != nil {
		return false
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return false
	}
	return strings.Contains(fields[0], "i")
}

func isSafeWebRootFile(webRoot, cleanPath string) bool {
	if cleanPath == "" || !filepath.IsAbs(cleanPath) || strings.Contains(cleanPath, "..") {
		return false
	}
	cleanRoot := filepath.Clean(webRoot)
	prefix := cleanRoot + string(os.PathSeparator)
	if !strings.HasPrefix(cleanPath, prefix) {
		return false
	}
	// Resolve symlinks when the file exists to prevent symlink escape outside webRoot
	if resolved, err := filepath.EvalSymlinks(cleanPath); err == nil {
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

func splitNonEmptyLines(s string) []string {
	out := make([]string, 0)
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			out = append(out, trimmed)
		}
	}
	return out
}

func readFileOptional(path string) ([]byte, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return b, true
}
