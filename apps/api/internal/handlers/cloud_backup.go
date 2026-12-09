package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"hostvra/api/internal/audit"
	"hostvra/api/internal/config"
	"hostvra/api/internal/response"
)

var validRcloneNameRegex = regexp.MustCompile(`^[a-zA-Z0-9_-]{2,32}$`)

// LocalBackupSnapshot represents one dated folder under /var/backups/hostvra.
type LocalBackupSnapshot struct {
	Date        string `json:"date"`
	Path        string `json:"path"`
	SizeHuman   string `json:"size_human"`
	DBCount     int    `json:"db_count"`
	HasConfigs  bool   `json:"has_configs"`
	HasWebsites bool   `json:"has_websites"`
}

// CloudBackupHandler manages live Rclone offsite connectors and daily backup runs.
type CloudBackupHandler struct {
	cfg        *config.Config
	audit      *audit.Logger
	envPath    string
	backupDir  string
	scriptPath string
	logPath    string
	mu         sync.Mutex
	running    bool
}

// NewCloudBackupHandler creates a CloudBackupHandler.
func NewCloudBackupHandler(cfg *config.Config, auditLogger *audit.Logger) *CloudBackupHandler {
	return &CloudBackupHandler{
		cfg:        cfg,
		audit:      auditLogger,
		envPath:    "/etc/hostvra/backup.env",
		backupDir:  "/var/backups/hostvra",
		scriptPath: "/usr/local/bin/hostvra-backup.sh",
		logPath:    "/var/log/hostvra-backup.log",
	}
}

// GetStatus returns rclone status, remotes, policy, local snapshots, and recent backup logs.
func (h *CloudBackupHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	rcloneInstalled := false
	rcloneVersion := ""
	remotes := []string{}

	if _, err := exec.LookPath("rclone"); err == nil {
		rcloneInstalled = true
		if out, err := exec.Command("rclone", "version").Output(); err == nil {
			lines := strings.Split(strings.TrimSpace(string(out)), "\n")
			if len(lines) > 0 {
				rcloneVersion = strings.TrimSpace(lines[0])
			}
		}
		if out, err := exec.Command("rclone", "listremotes").Output(); err == nil {
			remotes = parseRcloneRemotes(string(out))
		}
	}

	activeRemote, retentionDays := readBackupEnv(h.envPath)
	snapshots := scanLocalBackupSnapshots(h.backupDir)
	recentLogs, _ := readLastLinesFromFile(h.logPath, 40, 64*1024)
	if recentLogs == nil {
		recentLogs = []string{}
	}

	h.mu.Lock()
	isRunning := h.running
	h.mu.Unlock()

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"rclone_installed": rcloneInstalled,
		"rclone_version":   rcloneVersion,
		"remotes":          remotes,
		"active_remote":    activeRemote,
		"retention_days":   retentionDays,
		"backup_running":   isRunning,
		"snapshots":        snapshots,
		"recent_logs":      recentLogs,
	}, nil)
}

// CreateRemote configures a new Rclone cloud remote (Cloudflare R2, AWS S3, Backblaze B2, or SFTP).
func (h *CloudBackupHandler) CreateRemote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string `json:"name"`
		Provider  string `json:"provider"` // r2, s3, b2, sftp
		AccessKey string `json:"access_key"`
		SecretKey string `json:"secret_key"`
		Endpoint  string `json:"endpoint"`
		Region    string `json:"region"`
		Host      string `json:"host"`
		User      string `json:"user"`
		Password  string `json:"password"`
		Port      string `json:"port"`
		Bucket    string `json:"bucket"`
		Activate  bool   `json:"activate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	req.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	if !validRcloneNameRegex.MatchString(req.Name) {
		response.Error(w, http.StatusBadRequest, "INVALID_NAME", "Remote name must be 2-32 alphanumeric, dash, or underscore characters", nil, "")
		return
	}

	args, err := buildRcloneCreateArgs(req.Name, req.Provider, req.AccessKey, req.SecretKey, req.Endpoint, req.Region, req.Host, req.User, req.Password, req.Port)
	if err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PROVIDER_CONFIG", err.Error(), nil, "")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	out, runErr := exec.CommandContext(ctx, "rclone", args...).CombinedOutput()
	if runErr != nil {
		response.Error(w, http.StatusInternalServerError, "RCLONE_CREATE_FAILED",
			fmt.Sprintf("rclone config create failed: %s", strings.TrimSpace(string(out))), nil, "")
		return
	}

	if req.Activate {
		target := req.Name + ":" + strings.TrimPrefix(strings.TrimSpace(req.Bucket), "/")
		_, retention := readBackupEnv(h.envPath)
		_ = writeBackupEnv(h.envPath, target, retention)
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "backup.cloud.remote_create", "rclone", req.Name, "success", "", map[string]interface{}{
			"provider": req.Provider,
			"activate": req.Activate,
		})
	}

	response.JSON(w, http.StatusCreated, map[string]interface{}{
		"success": true,
		"name":    req.Name,
		"message": fmt.Sprintf("Cloud backup remote '%s' (%s) configured successfully", req.Name, strings.ToUpper(req.Provider)),
	}, nil)
}

// TestRemote tests live connectivity to a configured rclone remote.
func (h *CloudBackupHandler) TestRemote(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(chi.URLParam(r, "name"))
	if !validRcloneNameRegex.MatchString(name) {
		response.Error(w, http.StatusBadRequest, "INVALID_NAME", "Invalid remote name", nil, "")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "rclone", "lsd", name+":", "--max-depth", "1").CombinedOutput()
	if err != nil {
		response.Error(w, http.StatusBadGateway, "REMOTE_TEST_FAILED",
			fmt.Sprintf("Connection test failed: %s", strings.TrimSpace(string(out))), nil, "")
		return
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"name":    name,
		"message": fmt.Sprintf("Connection to '%s:' verified successfully", name),
		"output":  strings.TrimSpace(string(out)),
	}, nil)
}

// DeleteRemote deletes a configured rclone remote.
func (h *CloudBackupHandler) DeleteRemote(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(chi.URLParam(r, "name"))
	if !validRcloneNameRegex.MatchString(name) {
		response.Error(w, http.StatusBadRequest, "INVALID_NAME", "Invalid remote name", nil, "")
		return
	}

	out, err := exec.Command("rclone", "config", "delete", name).CombinedOutput()
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "REMOTE_DELETE_FAILED",
			fmt.Sprintf("Failed to delete remote: %s", strings.TrimSpace(string(out))), nil, "")
		return
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "backup.cloud.remote_delete", "rclone", name, "success", "", nil)
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"name":    name,
		"message": fmt.Sprintf("Cloud remote '%s' removed", name),
	}, nil)
}

// UpdatePolicy updates RCLONE_REMOTE and RETENTION_DAYS in /etc/hostvra/backup.env.
func (h *CloudBackupHandler) UpdatePolicy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ActiveRemote  string `json:"active_remote"`
		RetentionDays int    `json:"retention_days"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
		return
	}

	req.ActiveRemote = strings.TrimSpace(req.ActiveRemote)
	if strings.ContainsAny(req.ActiveRemote, "\r\n\"'`$;|&") {
		response.Error(w, http.StatusBadRequest, "INVALID_REMOTE_PATH", "Invalid characters in offsite remote path", nil, "")
		return
	}
	if req.RetentionDays < 1 || req.RetentionDays > 90 {
		req.RetentionDays = 7
	}

	if err := writeBackupEnv(h.envPath, req.ActiveRemote, req.RetentionDays); err != nil {
		response.Error(w, http.StatusInternalServerError, "POLICY_WRITE_FAILED", err.Error(), nil, "")
		return
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "backup.cloud.policy_update", "backup", "backup.env", "success", "", map[string]interface{}{
			"active_remote":  req.ActiveRemote,
			"retention_days": req.RetentionDays,
		})
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success":        true,
		"active_remote":  req.ActiveRemote,
		"retention_days": req.RetentionDays,
		"message":        "Backup policy updated successfully",
	}, nil)
}

// RunBackupNow triggers /usr/local/bin/hostvra-backup.sh asynchronously with overlap protection.
func (h *CloudBackupHandler) RunBackupNow(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	if h.running {
		h.mu.Unlock()
		response.Error(w, http.StatusConflict, "BACKUP_ALREADY_RUNNING", "A server backup is already in progress", nil, "")
		return
	}
	h.running = true
	h.mu.Unlock()

	if _, err := os.Stat(h.scriptPath); err != nil {
		h.mu.Lock()
		h.running = false
		h.mu.Unlock()
		response.Error(w, http.StatusNotFound, "BACKUP_SCRIPT_MISSING", "Backup script not found at "+h.scriptPath, nil, "")
		return
	}

	go func() {
		defer func() {
			h.mu.Lock()
			h.running = false
			h.mu.Unlock()
		}()
		_ = exec.Command("nice", "-n", "19", h.scriptPath).Run()
	}()

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "backup.cloud.run_now", "backup", "hostvra-backup", "success", "", nil)
	}

	response.JSON(w, http.StatusAccepted, map[string]interface{}{
		"success": true,
		"message": "Full server backup started in background. Refresh in a moment to view progress in logs.",
	}, nil)
}

func buildRcloneCreateArgs(name, provider, accessKey, secretKey, endpoint, region, host, user, password, port string) ([]string, error) {
	switch provider {
	case "r2":
		if accessKey == "" || secretKey == "" || endpoint == "" {
			return nil, fmt.Errorf("Cloudflare R2 requires access_key, secret_key, and endpoint")
		}
		return []string{
			"config", "create", name, "s3",
			"provider", "Cloudflare",
			"access_key_id", accessKey,
			"secret_access_key", secretKey,
			"endpoint", endpoint,
			"acl", "private",
			"--non-interactive",
		}, nil
	case "s3":
		if accessKey == "" || secretKey == "" {
			return nil, fmt.Errorf("AWS S3 requires access_key and secret_key")
		}
		if region == "" {
			region = "us-east-1"
		}
		args := []string{
			"config", "create", name, "s3",
			"provider", "AWS",
			"access_key_id", accessKey,
			"secret_access_key", secretKey,
			"region", region,
			"acl", "private",
		}
		if endpoint != "" {
			args = append(args, "endpoint", endpoint)
		}
		args = append(args, "--non-interactive")
		return args, nil
	case "b2":
		if accessKey == "" || secretKey == "" {
			return nil, fmt.Errorf("Backblaze B2 requires account ID (access_key) and application key (secret_key)")
		}
		return []string{
			"config", "create", name, "b2",
			"account", accessKey,
			"key", secretKey,
			"--non-interactive",
		}, nil
	case "sftp":
		if host == "" || user == "" {
			return nil, fmt.Errorf("SFTP requires host and user")
		}
		if port == "" {
			port = "22"
		}
		args := []string{
			"config", "create", name, "sftp",
			"host", host,
			"user", user,
			"port", port,
		}
		if password != "" {
			args = append(args, "pass", password)
		}
		args = append(args, "--non-interactive")
		return args, nil
	default:
		return nil, fmt.Errorf("unsupported provider '%s' (supported: r2, s3, b2, sftp)", provider)
	}
}

func parseRcloneRemotes(output string) []string {
	out := make([]string, 0)
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSuffix(strings.TrimSpace(line), ":")
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func readBackupEnv(path string) (string, int) {
	activeRemote := ""
	retention := 7
	raw, err := os.ReadFile(path)
	if err != nil {
		return activeRemote, retention
	}
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) != 2 {
			continue
		}
		k := strings.TrimSpace(parts[0])
		v := strings.Trim(strings.TrimSpace(parts[1]), "\"'")
		if k == "RCLONE_REMOTE" {
			activeRemote = v
		} else if k == "RETENTION_DAYS" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				retention = n
			}
		}
	}
	return activeRemote, retention
}

func writeBackupEnv(path, activeRemote string, retention int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	content := fmt.Sprintf("# Managed by Hostvra Cloud Offsite Sync\nRCLONE_REMOTE=\"%s\"\nRETENTION_DAYS=%d\n", activeRemote, retention)
	return os.WriteFile(path, []byte(content), 0600)
}

func scanLocalBackupSnapshots(backupDir string) []LocalBackupSnapshot {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return []LocalBackupSnapshot{}
	}
	snaps := make([]LocalBackupSnapshot, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		full := filepath.Join(backupDir, e.Name())
		dbFiles, _ := filepath.Glob(filepath.Join(full, "db", "*.sql.gz"))
		_, errCfg := os.Stat(filepath.Join(full, "configs.tar.gz"))
		_, errWeb := os.Stat(filepath.Join(full, "websites.tar.gz"))

		var totalBytes int64
		_ = filepath.Walk(full, func(_ string, info os.FileInfo, walkErr error) error {
			if walkErr == nil && !info.IsDir() {
				totalBytes += info.Size()
			}
			return nil
		})

		snaps = append(snaps, LocalBackupSnapshot{
			Date:        e.Name(),
			Path:        full,
			SizeHuman:   formatLogSize(totalBytes),
			DBCount:     len(dbFiles),
			HasConfigs:  errCfg == nil,
			HasWebsites: errWeb == nil,
		})
	}
	sort.Slice(snaps, func(i, j int) bool {
		return snaps[i].Date > snaps[j].Date
	})
	return snaps
}
