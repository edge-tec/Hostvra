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
	"runtime"
	"strings"
	"time"

	"hostvra/api/internal/audit"
	"hostvra/api/internal/config"
	"hostvra/api/internal/response"
)

var validStackNameRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,38}$`)

// DockerAppTemplate represents a 1-click Docker Compose application template.
type DockerAppTemplate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Image       string `json:"image"`
	DefaultPort int    `json:"default_port"`
	ContainerPort int  `json:"container_port"`
	ComposeYAML string `json:"-"`
}

// DiagnosticFinding represents one automated server health diagnostic item.
type DiagnosticFinding struct {
	ID          string `json:"id"`
	Severity    string `json:"severity"` // critical, warning, ok
	Category    string `json:"category"`
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	Remediation string `json:"remediation,omitempty"`
}

// AITroubleshooterHandler powers the 1-Click Docker App Templates and Built-in AI Server Doctor.
type AITroubleshooterHandler struct {
	cfg        *config.Config
	dashboard  *DashboardHandler
	audit      *audit.Logger
	stacksRoot string
}

// NewAITroubleshooterHandler creates an AITroubleshooterHandler.
func NewAITroubleshooterHandler(cfg *config.Config, dashboard *DashboardHandler, auditLogger *audit.Logger) *AITroubleshooterHandler {
	return &AITroubleshooterHandler{
		cfg:        cfg,
		dashboard:  dashboard,
		audit:      auditLogger,
		stacksRoot: "/opt/hostvra-stacks",
	}
}

func curatedDockerTemplates() []DockerAppTemplate {
	return []DockerAppTemplate{
		{
			ID: "n8n", Name: "n8n Workflow Automation", Category: "Automation",
			Description: "Self-hosted workflow automation & AI agent builder (Zapier alternative)",
			Image: "n8nio/n8n:latest", DefaultPort: 5678, ContainerPort: 5678,
		},
		{
			ID: "uptime-kuma", Name: "Uptime Kuma", Category: "Monitoring",
			Description: "Self-hosted uptime monitoring tool with Telegram, Discord, and Email alerts",
			Image: "louislam/uptime-kuma:1", DefaultPort: 3001, ContainerPort: 3001,
		},
		{
			ID: "portainer", Name: "Portainer CE", Category: "DevOps",
			Description: "Visual Docker container, stack, and volume management dashboard",
			Image: "portainer/portainer-ce:latest", DefaultPort: 9443, ContainerPort: 9443,
		},
		{
			ID: "ghost", Name: "Ghost CMS", Category: "Publishing",
			Description: "Modern Node.js publishing & newsletter platform",
			Image: "ghost:5-alpine", DefaultPort: 2368, ContainerPort: 2368,
		},
		{
			ID: "minio", Name: "MinIO S3 Storage", Category: "Storage",
			Description: "High-performance S3-compatible object storage server",
			Image: "minio/minio:latest", DefaultPort: 9000, ContainerPort: 9000,
		},
		{
			ID: "umami", Name: "Umami Analytics", Category: "Analytics",
			Description: "Privacy-first, lightweight Google Analytics alternative",
			Image: "ghcr.io/umami-software/umami:postgresql-latest", DefaultPort: 3005, ContainerPort: 3000,
		},
		{
			ID: "nextcloud", Name: "Nextcloud Cloud Drive", Category: "Productivity",
			Description: "Private Google Drive & file collaboration suite",
			Image: "nextcloud:stable", DefaultPort: 8088, ContainerPort: 80,
		},
		{
			ID: "meilisearch", Name: "Meilisearch", Category: "Search",
			Description: "Lightning-fast typo-tolerant search engine API",
			Image: "getmeili/meilisearch:latest", DefaultPort: 7700, ContainerPort: 7700,
		},
	}
}

// ListDockerTemplates returns all curated 1-click Docker Compose app templates.
func (h *AITroubleshooterHandler) ListDockerTemplates(w http.ResponseWriter, r *http.Request) {
	_, err := exec.LookPath("docker")
	response.JSON(w, http.StatusOK, map[string]interface{}{
		"docker_installed": err == nil,
		"templates":        curatedDockerTemplates(),
	}, nil)
}

// DeployDockerTemplate generates a docker-compose.yml and runs `docker compose up -d`.
func (h *AITroubleshooterHandler) DeployDockerTemplate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TemplateID string `json:"template_id"`
		StackName  string `json:"stack_name"`
		HostPort   int    `json:"host_port"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
		return
	}

	req.StackName = strings.ToLower(strings.TrimSpace(req.StackName))
	if !validStackNameRegex.MatchString(req.StackName) {
		response.Error(w, http.StatusBadRequest, "INVALID_STACK_NAME", "Stack name must be 2-39 lowercase alphanumeric, dash, or underscore characters", nil, "")
		return
	}

	var tpl *DockerAppTemplate
	for _, t := range curatedDockerTemplates() {
		if t.ID == req.TemplateID {
			cp := t
			tpl = &cp
			break
		}
	}
	if tpl == nil {
		response.Error(w, http.StatusBadRequest, "INVALID_TEMPLATE", "Unknown Docker app template", nil, "")
		return
	}

	port := req.HostPort
	if port == 0 {
		port = tpl.DefaultPort
	}
	if port < 1024 || port > 65535 {
		response.Error(w, http.StatusBadRequest, "INVALID_PORT", "Host port must be between 1024 and 65535", nil, "")
		return
	}

	if _, err := exec.LookPath("docker"); err != nil {
		response.Error(w, http.StatusBadRequest, "DOCKER_NOT_INSTALLED", "Docker is not installed on this server. Install Docker from App Store first.", nil, "")
		return
	}

	stackDir := filepath.Join(h.stacksRoot, req.StackName)
	if err := os.MkdirAll(stackDir, 0755); err != nil {
		response.Error(w, http.StatusInternalServerError, "STACK_DIR_ERROR", err.Error(), nil, "")
		return
	}

	composeContent := renderDockerComposeYAML(req.StackName, *tpl, port)
	composePath := filepath.Join(stackDir, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte(composeContent), 0644); err != nil {
		response.Error(w, http.StatusInternalServerError, "COMPOSE_WRITE_FAILED", err.Error(), nil, "")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "compose", "-f", composePath, "up", "-d")
	out, err := cmd.CombinedOutput()
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "DOCKER_DEPLOY_FAILED",
			fmt.Sprintf("docker compose up failed: %s", strings.TrimSpace(string(out))), nil, "")
		return
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "docker.template.deploy", "docker", req.StackName, "success", "", map[string]interface{}{
			"template": tpl.ID,
			"port":     port,
		})
	}

	response.JSON(w, http.StatusCreated, map[string]interface{}{
		"success":      true,
		"stack_name":   req.StackName,
		"compose_path": composePath,
		"host_port":    port,
		"message":      fmt.Sprintf("%s deployed on port %d (%s)", tpl.Name, port, composePath),
	}, nil)
}

// RunDiagnosis performs an instant full-stack server diagnostic audit with health score and fixes.
func (h *AITroubleshooterHandler) RunDiagnosis(w http.ResponseWriter, r *http.Request) {
	findings := make([]DiagnosticFinding, 0, 8)
	score := 100

	// 1. Telemetry checks (Load, CPU, RAM, Swap, Disk)
	if h.dashboard != nil {
		t := h.dashboard.gatherTelemetry()
		cores := float64(maxInt(1, t.CPU.Cores))

		if t.Load.Load1m > cores*1.2 {
			score -= 25
			findings = append(findings, DiagnosticFinding{
				ID: "high-load", Severity: "critical", Category: "Compute",
				Title:       fmt.Sprintf("High System Load (%.2f on %.0f cores)", t.Load.Load1m, cores),
				Detail:      "Processes are queued waiting for CPU. Common causes: unindexed MariaDB queries, PHP-FPM storm, or runaway cron jobs.",
				Remediation: "Open System Monitor (/monitor) -> Live Process Manager to inspect top CPU processes, and check mariadb-slow.log in Log Center (/logs).",
			})
		} else {
			findings = append(findings, DiagnosticFinding{
				ID: "load-ok", Severity: "ok", Category: "Compute",
				Title:  fmt.Sprintf("System Load Healthy (%.2f / %.0f cores)", t.Load.Load1m, cores),
				Detail: "CPU scheduling and load average are well within safe capacity.",
			})
		}

		if t.Disk.Percent >= 85 {
			score -= 20
			findings = append(findings, DiagnosticFinding{
				ID: "disk-high", Severity: "critical", Category: "Storage",
				Title:       fmt.Sprintf("Root Disk Usage Critical (%.1f%%)", t.Disk.Percent),
				Detail:      "Running out of disk space can crash MariaDB and Postfix.",
				Remediation: "journalctl --vacuum-size=200M && apt-get autoremove -y",
			})
		} else {
			findings = append(findings, DiagnosticFinding{
				ID: "disk-ok", Severity: "ok", Category: "Storage",
				Title:  fmt.Sprintf("Storage Healthy (%.1f%% used)", t.Disk.Percent),
				Detail: fmt.Sprintf("Root partition has ample free space (%s / %s).", t.Disk.UsedStr, t.Disk.TotalStr),
			})
		}

		_, swapTotalMB, _ := readSwapMetrics()
		if runtime.GOOS == "linux" && swapTotalMB == 0 {
			score -= 10
			findings = append(findings, DiagnosticFinding{
				ID: "no-swap", Severity: "warning", Category: "Memory",
				Title:       "No Swap Space Configured (0 MB)",
				Detail:      "Without swap, sudden RAM spikes can trigger the Linux OOM-Killer against MariaDB.",
				Remediation: "fallocate -l 2G /swapfile && chmod 600 /swapfile && mkswap /swapfile && swapon /swapfile",
			})
		}
	}

	// 2. Postfix Mail Queue & DKIM Milter check
	if _, err := exec.LookPath("postconf"); err == nil {
		milterOut, _ := exec.Command("postconf", "-h", "smtpd_milters").Output()
		if strings.TrimSpace(string(milterOut)) == "" {
			score -= 15
			findings = append(findings, DiagnosticFinding{
				ID: "dkim-milter-missing", Severity: "warning", Category: "Email",
				Title:       "Postfix smtpd_milters is Empty (DKIM Not Signing)",
				Detail:      "Outgoing emails will not be DKIM-signed by Rspamd, causing Gmail 421-4.7.30 deferrals.",
				Remediation: "postconf -e 'smtpd_milters = inet:127.0.0.1:11332' 'non_smtpd_milters = inet:127.0.0.1:11332' && postfix reload",
			})
		} else {
			findings = append(findings, DiagnosticFinding{
				ID: "dkim-milter-ok", Severity: "ok", Category: "Email",
				Title:  "Postfix DKIM Milter Connected",
				Detail: "Outgoing email signing is wired to " + strings.TrimSpace(string(milterOut)),
			})
		}
	}

	// 3. Fail2ban protection check
	if _, err := exec.LookPath("fail2ban-client"); err == nil {
		if err := exec.Command("fail2ban-client", "ping").Run(); err == nil {
			findings = append(findings, DiagnosticFinding{
				ID: "fail2ban-ok", Severity: "ok", Category: "Security",
				Title:  "Fail2ban Intrusion Prevention Active",
				Detail: "Automated IP banning is actively defending SSH, Mail, and Web services.",
			})
		} else {
			score -= 15
			findings = append(findings, DiagnosticFinding{
				ID: "fail2ban-down", Severity: "warning", Category: "Security",
				Title:       "Fail2ban Service is Not Running",
				Detail:      "Brute-force attackers against SSH and Dovecot are not being automatically banned.",
				Remediation: "systemctl enable --now fail2ban",
			})
		}
	}

	if score < 0 {
		score = 0
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"health_score": score,
		"scanned_at":   time.Now().UTC().Format(time.RFC3339),
		"findings":     findings,
	}, nil)
}

// AnalyzeLogSnippet diagnoses a pasted server/application error log and returns root cause + fix.
func (h *AITroubleshooterHandler) AnalyzeLogSnippet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LogText string `json:"log_text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
		return
	}
	text := strings.TrimSpace(req.LogText)
	if text == "" {
		response.Error(w, http.StatusBadRequest, "EMPTY_LOG", "Please paste an error or log snippet to analyze", nil, "")
		return
	}

	matches := diagnoseLogPatterns(text)
	response.JSON(w, http.StatusOK, map[string]interface{}{
		"matches": matches,
	}, nil)
}

func renderDockerComposeYAML(stackName string, tpl DockerAppTemplate, hostPort int) string {
	extraCmd := ""
	if tpl.ID == "minio" {
		extraCmd = "    command: server /data --console-address \":9001\"\n"
	}
	return fmt.Sprintf(`services:
  %s:
    image: %s
    container_name: hostvra-%s
    restart: unless-stopped
%s    ports:
      - "%d:%d"
    volumes:
      - ./data:/data
`, stackName, tpl.Image, stackName, extraCmd, hostPort, tpl.ContainerPort)
}

func diagnoseLogPatterns(logText string) []DiagnosticFinding {
	low := strings.ToLower(logText)
	out := make([]DiagnosticFinding, 0)

	if strings.Contains(low, "421-4.7.30") || strings.Contains(low, "dkim = did not pass") {
		out = append(out, DiagnosticFinding{
			ID: "gmail-dkim", Severity: "critical", Category: "Email / DKIM",
			Title:       "Gmail Rejected Mail: DKIM Authentication Failed (421-4.7.30)",
			Detail:      "Either Postfix smtpd_milters is not wired to Rspamd (127.0.0.1:11332) OR the DNS TXT key at default._domainkey.<domain> does not match /var/lib/rspamd/dkim/<domain>.default.key.",
			Remediation: "postconf -e 'smtpd_milters = inet:127.0.0.1:11332' 'non_smtpd_milters = inet:127.0.0.1:11332' && postfix reload",
		})
	}
	if strings.Contains(low, "421-4.7.28") || strings.Contains(low, "unsolicitedratelimiterror") {
		out = append(out, DiagnosticFinding{
			ID: "gmail-rate", Severity: "warning", Category: "Email / Rate Limit",
			Title:       "Gmail Temporary Outbound Rate Limit (421-4.7.28)",
			Detail:      "Too many concurrent connections or high burst volume sent to Gmail from your domain/IP.",
			Remediation: "postconf -e 'gmail_destination_concurrency_limit = 1' 'gmail_destination_rate_delay = 3s' && postfix reload",
		})
	}
	if strings.Contains(low, "permission denied") && strings.Contains(low, "/var/mail/vhosts") {
		out = append(out, DiagnosticFinding{
			ID: "vmail-perm", Severity: "critical", Category: "Dovecot / Maildir",
			Title:       "Dovecot Maildir Ownership Mismatch",
			Detail:      "A domain directory under /var/mail/vhosts is owned by root:root instead of vmail:vmail (5000:5000).",
			Remediation: "chown -R vmail:vmail /var/mail/vhosts && chmod -R u=rwX,g=rX,o= /var/mail/vhosts",
		})
	}
	if strings.Contains(low, "111: connection refused") || strings.Contains(low, "502 bad gateway") {
		out = append(out, DiagnosticFinding{
			ID: "nginx-502", Severity: "critical", Category: "Nginx / Upstream",
			Title:       "Upstream Connection Refused (502 Bad Gateway)",
			Detail:      "Nginx cannot reach the backend PHP-FPM socket or local app port (e.g. 127.0.0.1:8080 / 3000).",
			Remediation: "systemctl status php8.5-fpm hostvra-api && systemctl restart php8.5-fpm",
		})
	}
	if strings.Contains(low, "sending data") || strings.Contains(low, "handler_read_rnd_next") || strings.Contains(low, "slow_queries") {
		out = append(out, DiagnosticFinding{
			ID: "mariadb-slow", Severity: "critical", Category: "MariaDB",
			Title:       "Unindexed MariaDB Query Causing High CPU",
			Detail:      "Queries stuck in 'Sending data' with huge full-table scans indicate missing composite indexes on WHERE/JOIN columns.",
			Remediation: "Run EXPLAIN on the slow query in /var/log/mysql/mariadb-slow.log and add composite indexes with CREATE INDEX IF NOT EXISTS.",
		})
	}
	if strings.Contains(low, "out of memory") || strings.Contains(low, "oom-killer") {
		out = append(out, DiagnosticFinding{
			ID: "oom", Severity: "critical", Category: "Memory",
			Title:       "Linux OOM-Killer Terminated a Process",
			Detail:      "Server ran out of RAM + Swap during a traffic or build spike.",
			Remediation: "Add 2GB Swap (fallocate -l 2G /swapfile) and cap PHP-FPM pm.max_children.",
		})
	}

	if len(out) == 0 {
		out = append(out, DiagnosticFinding{
			ID: "generic-advice", Severity: "ok", Category: "General Analysis",
			Title:       "No Known Critical Incident Signature Matched",
			Detail:      "The pasted log does not match a known outage signature (502, OOM, DKIM failure, Maildir permission, or MariaDB lock).",
			Remediation: "Check /logs (Centralized Log Center) with 'Error' filter and /monitor (Process Manager) for live CPU/RAM spikes.",
		})
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
