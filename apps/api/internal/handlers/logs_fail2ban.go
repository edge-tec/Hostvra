package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hostvra/api/internal/audit"
	"hostvra/api/internal/config"
	"hostvra/api/internal/response"
)

var validJailNameRegex = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)

// LogSourceDescriptor describes a strictly allowlisted system log source.
type LogSourceDescriptor struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Path        string `json:"path"`
	IsJournal   bool   `json:"is_journal,omitempty"`
	Available   bool   `json:"available"`
	SizeBytes   int64  `json:"size_bytes"`
	SizeHuman   string `json:"size_human"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

// Fail2banJailStatus describes one active Fail2ban jail and its banned IPs.
type Fail2banJailStatus struct {
	Name            string   `json:"name"`
	CurrentlyFailed int      `json:"currently_failed"`
	TotalFailed     int      `json:"total_failed"`
	CurrentlyBanned int      `json:"currently_banned"`
	TotalBanned     int      `json:"total_banned"`
	BannedIPs       []string `json:"banned_ips"`
}

// LogCenterHandler serves centralized server logs and Fail2ban IP management.
type LogCenterHandler struct {
	cfg   *config.Config
	audit *audit.Logger
}

// NewLogCenterHandler creates a new LogCenterHandler.
func NewLogCenterHandler(cfg *config.Config, auditLogger *audit.Logger) *LogCenterHandler {
	return &LogCenterHandler{
		cfg:   cfg,
		audit: auditLogger,
	}
}

func resolvePHPFPMlogPath() string {
	matches, _ := filepath.Glob("/var/log/php*-fpm.log")
	if len(matches) > 0 {
		return matches[len(matches)-1]
	}
	return "/var/log/php8.5-fpm.log"
}

func allowlistedLogSources() []LogSourceDescriptor {
	return []LogSourceDescriptor{
		{ID: "nginx-error", Name: "Nginx Error Log", Category: "Web", Path: "/var/log/nginx/error.log"},
		{ID: "nginx-access", Name: "Nginx Access Log", Category: "Web", Path: "/var/log/nginx/access.log"},
		{ID: "php-fpm", Name: "PHP-FPM Log", Category: "Web", Path: resolvePHPFPMlogPath()},
		{ID: "mariadb-slow", Name: "MariaDB Slow Queries", Category: "Database", Path: "/var/log/mysql/mariadb-slow.log"},
		{ID: "mail", Name: "Mail Server (Postfix/Dovecot)", Category: "Email", Path: "/var/log/mail.log"},
		{ID: "rspamd", Name: "Rspamd DKIM & Spam", Category: "Email", Path: "/var/log/rspamd/rspamd.log"},
		{ID: "fail2ban", Name: "Fail2ban Security Log", Category: "Security", Path: "/var/log/fail2ban.log"},
		{ID: "hostvra-monitor", Name: "Hostvra Watchdog & RBL", Category: "System", Path: "/var/log/hostvra-monitor.log"},
		{ID: "hostvra-backup", Name: "Hostvra Daily Backups", Category: "System", Path: "/var/log/hostvra-backup.log"},
		{ID: "hostvra-malware", Name: "ClamAV Malware Scans", Category: "Security", Path: "/var/log/hostvra-malware.log"},
		{ID: "hostvra-api", Name: "Hostvra API Service", Category: "System", Path: "journalctl:hostvra-api", IsJournal: true},
	}
}

// ListSources returns all allowlisted log sources and their live availability/sizes.
func (h *LogCenterHandler) ListSources(w http.ResponseWriter, r *http.Request) {
	sources := allowlistedLogSources()
	for i := range sources {
		if sources[i].IsJournal {
			_, err := exec.LookPath("journalctl")
			sources[i].Available = err == nil
			sources[i].SizeHuman = "Journal"
			continue
		}
		if info, err := os.Stat(sources[i].Path); err == nil && !info.IsDir() {
			sources[i].Available = true
			sources[i].SizeBytes = info.Size()
			sources[i].SizeHuman = formatLogSize(info.Size())
			sources[i].UpdatedAt = info.ModTime().UTC().Format(time.RFC3339)
		} else {
			sources[i].Available = false
			sources[i].SizeHuman = "N/A"
		}
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"sources": sources,
	}, nil)
}

// TailLog reads the last N lines of an allowlisted log source with optional search & level filter.
func (h *LogCenterHandler) TailLog(w http.ResponseWriter, r *http.Request) {
	sourceID := strings.TrimSpace(r.URL.Query().Get("source"))
	if sourceID == "" {
		sourceID = "nginx-error"
	}
	linesLimit := 200
	if lStr := r.URL.Query().Get("lines"); lStr != "" {
		if parsed, err := strconv.Atoi(lStr); err == nil && parsed > 0 {
			if parsed > 1000 {
				parsed = 1000
			}
			linesLimit = parsed
		}
	}
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	level := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("level"))) // "", "error", "warn"

	var target *LogSourceDescriptor
	for _, s := range allowlistedLogSources() {
		if s.ID == sourceID {
			sc := s
			target = &sc
			break
		}
	}
	if target == nil {
		response.Error(w, http.StatusBadRequest, "INVALID_LOG_SOURCE", "Requested log source is not allowlisted", nil, "")
		return
	}

	var rawLines []string
	var err error
	if target.IsJournal {
		rawLines, err = readJournalLines("hostvra-api", linesLimit)
	} else {
		rawLines, err = readLastLinesFromFile(target.Path, linesLimit, 512*1024)
	}

	if err != nil {
		response.JSON(w, http.StatusOK, map[string]interface{}{
			"source":      target.ID,
			"name":        target.Name,
			"path":        target.Path,
			"available":   false,
			"total_lines": 0,
			"lines":       []string{},
			"note":        err.Error(),
		}, nil)
		return
	}

	filtered := filterLogLines(rawLines, search, level)
	response.JSON(w, http.StatusOK, map[string]interface{}{
		"source":      target.ID,
		"name":        target.Name,
		"path":        target.Path,
		"available":   true,
		"total_lines": len(filtered),
		"lines":       filtered,
	}, nil)
}

// GetFail2banStatus returns live Fail2ban jails and banned IPs.
func (h *LogCenterHandler) GetFail2banStatus(w http.ResponseWriter, r *http.Request) {
	if _, err := exec.LookPath("fail2ban-client"); err != nil {
		response.JSON(w, http.StatusOK, map[string]interface{}{
			"installed":    false,
			"active":       false,
			"total_banned": 0,
			"jails":        []Fail2banJailStatus{},
		}, nil)
		return
	}

	out, err := exec.Command("fail2ban-client", "status").CombinedOutput()
	if err != nil {
		response.JSON(w, http.StatusOK, map[string]interface{}{
			"installed":    true,
			"active":       false,
			"total_banned": 0,
			"jails":        []Fail2banJailStatus{},
			"error":        strings.TrimSpace(string(out)),
		}, nil)
		return
	}

	jailNames := parseFail2banJailList(string(out))
	jails := make([]Fail2banJailStatus, 0, len(jailNames))
	totalBanned := 0

	for _, name := range jailNames {
		if !validJailNameRegex.MatchString(name) {
			continue
		}
		jOut, jErr := exec.Command("fail2ban-client", "status", name).Output()
		if jErr != nil {
			continue
		}
		st := parseFail2banJailDetail(name, string(jOut))
		totalBanned += st.CurrentlyBanned
		jails = append(jails, st)
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"installed":    true,
		"active":       true,
		"total_banned": totalBanned,
		"jails":        jails,
	}, nil)
}

// Fail2banAction bans or unbans a validated IP address in a specific Fail2ban jail.
func (h *LogCenterHandler) Fail2banAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Jail string `json:"jail"`
			IP   string `json:"ip"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
			return
		}
		req.Jail = strings.TrimSpace(req.Jail)
		req.IP = strings.TrimSpace(req.IP)

		if !validJailNameRegex.MatchString(req.Jail) {
			response.Error(w, http.StatusBadRequest, "INVALID_JAIL", "Invalid Fail2ban jail name", nil, "")
			return
		}
		if net.ParseIP(req.IP) == nil {
			response.Error(w, http.StatusBadRequest, "INVALID_IP", "Invalid IPv4 or IPv6 address", nil, "")
			return
		}

		subCmd := "unbanip"
		if action == "ban" {
			subCmd = "banip"
		}

		out, err := exec.Command("fail2ban-client", "set", req.Jail, subCmd, req.IP).CombinedOutput()
		if err != nil {
			response.Error(w, http.StatusInternalServerError, "FAIL2BAN_ACTION_FAILED",
				fmt.Sprintf("fail2ban-client %s failed: %s", subCmd, strings.TrimSpace(string(out))), nil, "")
			return
		}

		if h.audit != nil {
			h.audit.Log(r.Context(), r, "security.fail2ban."+action, "fail2ban", req.Jail, "success", "", map[string]interface{}{
				"jail": req.Jail,
				"ip":   req.IP,
			})
		}

		response.JSON(w, http.StatusOK, map[string]interface{}{
			"success": true,
			"jail":    req.Jail,
			"ip":      req.IP,
			"action":  action,
			"message": fmt.Sprintf("IP %s %sned in jail '%s'", req.IP, action, req.Jail),
		}, nil)
	}
}

func readJournalLines(unit string, maxLines int) ([]string, error) {
	out, err := exec.Command("journalctl", "-u", unit, "-n", strconv.Itoa(maxLines), "--no-pager").Output()
	if err != nil {
		return nil, err
	}
	raw := strings.TrimRight(string(out), "\n")
	if raw == "" {
		return []string{}, nil
	}
	return strings.Split(raw, "\n"), nil
}

func readLastLinesFromFile(path string, maxLines int, maxBytes int64) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if size == 0 {
		return []string{}, nil
	}

	offset := int64(0)
	if size > maxBytes {
		offset = size - maxBytes
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	// If we started mid-file, drop the partial first line
	if offset > 0 {
		if idx := bytes.IndexByte(buf, '\n'); idx >= 0 {
			buf = buf[idx+1:]
		}
	}

	text := strings.TrimRight(string(buf), "\r\n")
	if text == "" {
		return []string{}, nil
	}
	lines := strings.Split(text, "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines, nil
}

func filterLogLines(lines []string, search, level string) []string {
	if search == "" && level == "" {
		return lines
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		low := strings.ToLower(line)
		if search != "" && !strings.Contains(low, search) {
			continue
		}
		if level == "error" {
			if !strings.Contains(low, "error") && !strings.Contains(low, "fatal") &&
				!strings.Contains(low, "crit") && !strings.Contains(low, "fail") &&
				!strings.Contains(low, "denied") && !strings.Contains(low, "421-") {
				continue
			}
		} else if level == "warn" {
			if !strings.Contains(low, "warn") && !strings.Contains(low, "notice") && !strings.Contains(low, "defer") {
				continue
			}
		}
		out = append(out, line)
	}
	return out
}

func parseFail2banJailList(output string) []string {
	for _, line := range strings.Split(output, "\n") {
		if idx := strings.Index(line, "Jail list:"); idx >= 0 {
			raw := strings.TrimSpace(line[idx+len("Jail list:"):])
			if raw == "" {
				return []string{}
			}
			parts := strings.Split(raw, ",")
			out := make([]string, 0, len(parts))
			for _, p := range parts {
				if trimmed := strings.TrimSpace(p); trimmed != "" {
					out = append(out, trimmed)
				}
			}
			return out
		}
	}
	return []string{}
}

func parseFail2banJailDetail(name, output string) Fail2banJailStatus {
	st := Fail2banJailStatus{
		Name:      name,
		BannedIPs: []string{},
	}
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		switch {
		case strings.Contains(line, "Currently failed:"):
			st.CurrentlyFailed = extractLastInt(line)
		case strings.Contains(line, "Total failed:"):
			st.TotalFailed = extractLastInt(line)
		case strings.Contains(line, "Currently banned:"):
			st.CurrentlyBanned = extractLastInt(line)
		case strings.Contains(line, "Total banned:"):
			st.TotalBanned = extractLastInt(line)
		case strings.Contains(line, "Banned IP list:"):
			idx := strings.Index(line, "Banned IP list:")
			ipStr := strings.TrimSpace(line[idx+len("Banned IP list:"):])
			if ipStr != "" {
				for _, ip := range strings.Fields(ipStr) {
					if net.ParseIP(ip) != nil {
						st.BannedIPs = append(st.BannedIPs, ip)
					}
				}
			}
		}
	}
	return st
}

func extractLastInt(s string) int {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(fields[len(fields)-1])
	return n
}

func formatLogSize(bytes int64) string {
	switch {
	case bytes >= 1024*1024*1024:
		return fmt.Sprintf("%.1f GB", float64(bytes)/(1024*1024*1024))
	case bytes >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
	case bytes >= 1024:
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
