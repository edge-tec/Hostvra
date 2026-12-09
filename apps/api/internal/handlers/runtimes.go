package handlers

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"hostvra/api/internal/audit"
	"hostvra/api/internal/config"
	"hostvra/api/internal/response"
)

var validRuntimeDomainRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{1,120}[a-zA-Z0-9]$`)

// RuntimeBinaryStatus reports whether a runtime toolchain is installed on the host.
type RuntimeBinaryStatus struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Version   string `json:"version"`
}

// RuntimeApp represents a deployed Node.js, Python, Go, Java, or Reverse Proxy application.
type RuntimeApp struct {
	ID                string `json:"id"`
	Domain            string `json:"domain"`
	Runtime           string `json:"runtime"` // nodejs, python, go, java, proxy
	Port              int    `json:"port"`
	UpstreamURL       string `json:"upstream_url"`
	Directory         string `json:"directory,omitempty"`
	StartCommand      string `json:"start_command,omitempty"`
	WebSocketEnabled  bool   `json:"websocket_enabled"`
	SupervisorManaged bool   `json:"supervisor_managed"`
	SupervisorName    string `json:"supervisor_name,omitempty"`
	NginxConfigPath   string `json:"nginx_config_path"`
	Online            bool   `json:"online"`
	CreatedAt         string `json:"created_at"`
}

// RuntimeDeployHandler manages Node.js, Python, Go, Java, and Reverse Proxy apps.
type RuntimeDeployHandler struct {
	cfg            *config.Config
	audit          *audit.Logger
	mu             sync.RWMutex
	apps           []RuntimeApp
	storePath      string
	nginxAvailDir  string
	nginxEnableDir string
	supervisorDir  string
}

// NewRuntimeDeployHandler initializes RuntimeDeployHandler and loads persisted apps.
func NewRuntimeDeployHandler(cfg *config.Config, auditLogger *audit.Logger) *RuntimeDeployHandler {
	storePath := "/var/lib/hostvra/runtime_apps.json"
	if err := os.MkdirAll(filepath.Dir(storePath), 0755); err != nil {
		storePath = filepath.Join(os.TempDir(), "hostvra_runtime_apps.json")
	}
	h := &RuntimeDeployHandler{
		cfg:            cfg,
		audit:          auditLogger,
		apps:           make([]RuntimeApp, 0),
		storePath:      storePath,
		nginxAvailDir:  "/etc/nginx/sites-available",
		nginxEnableDir: "/etc/nginx/sites-enabled",
		supervisorDir:  "/etc/supervisor/conf.d",
	}
	h.loadApps()
	return h
}

// GetOverview returns installed runtimes and all deployed runtime/reverse-proxy apps with live port status.
func (h *RuntimeDeployHandler) GetOverview(w http.ResponseWriter, r *http.Request) {
	runtimes := detectInstalledRuntimes()

	h.mu.RLock()
	list := make([]RuntimeApp, len(h.apps))
	copy(list, h.apps)
	h.mu.RUnlock()

	for i := range list {
		list[i].Online = probeUpstreamPort(list[i].UpstreamURL, list[i].Port)
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"runtimes": runtimes,
		"total":    len(list),
		"apps":     list,
	}, nil)
}

// DeployApp creates an Nginx reverse proxy vhost (and optional Supervisor daemon) for a runtime app.
func (h *RuntimeDeployHandler) DeployApp(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain           string `json:"domain"`
		Runtime          string `json:"runtime"` // nodejs, python, go, java, proxy
		Port             int    `json:"port"`
		UpstreamURL      string `json:"upstream_url"`
		Directory        string `json:"directory"`
		StartCommand     string `json:"start_command"`
		WebSocketEnabled bool   `json:"websocket_enabled"`
		CreateSupervisor bool   `json:"create_supervisor"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
		return
	}

	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
	req.Runtime = strings.ToLower(strings.TrimSpace(req.Runtime))
	if !validRuntimeDomainRegex.MatchString(req.Domain) || strings.Contains(req.Domain, "..") {
		response.Error(w, http.StatusBadRequest, "INVALID_DOMAIN", "Invalid domain name", nil, "")
		return
	}
	allowedRuntimes := map[string]bool{"nodejs": true, "python": true, "go": true, "java": true, "proxy": true}
	if !allowedRuntimes[req.Runtime] {
		response.Error(w, http.StatusBadRequest, "INVALID_RUNTIME", "Runtime must be nodejs, python, go, java, or proxy", nil, "")
		return
	}

	upstream := strings.TrimSpace(req.UpstreamURL)
	if upstream == "" {
		if req.Port < 1024 || req.Port > 65535 {
			response.Error(w, http.StatusBadRequest, "INVALID_PORT", "Local app port must be between 1024 and 65535", nil, "")
			return
		}
		upstream = fmt.Sprintf("http://127.0.0.1:%d", req.Port)
	} else if (!strings.HasPrefix(upstream, "http://") && !strings.HasPrefix(upstream, "https://")) ||
		strings.ContainsAny(upstream, " \t\r\n;{}'\"`\\") {
		response.Error(w, http.StatusBadRequest, "INVALID_UPSTREAM", "Upstream URL must be a clean http:// or https:// URL without spaces or control characters", nil, "")
		return
	}

	// Write Nginx reverse proxy vhost with nginx -t validation and rollback
	vhostName := fmt.Sprintf("hostvra-rt-%s.conf", req.Domain)
	availPath := filepath.Join(h.nginxAvailDir, vhostName)
	enablePath := filepath.Join(h.nginxEnableDir, vhostName)
	nginxConf := renderRuntimeNginxConf(req.Domain, upstream, req.WebSocketEnabled)

	if err := os.MkdirAll(h.nginxAvailDir, 0755); err == nil {
		_ = os.MkdirAll(h.nginxEnableDir, 0755)
		if err := os.WriteFile(availPath, []byte(nginxConf), 0644); err != nil {
			response.Error(w, http.StatusInternalServerError, "NGINX_WRITE_FAILED", err.Error(), nil, "")
			return
		}
		_ = os.Symlink(availPath, enablePath)

		if _, err := exec.LookPath("nginx"); err == nil {
			if out, err := exec.Command("nginx", "-t").CombinedOutput(); err != nil {
				_ = os.Remove(enablePath)
				_ = os.Remove(availPath)
				response.Error(w, http.StatusBadRequest, "NGINX_TEST_FAILED",
					fmt.Sprintf("nginx -t failed (rolled back): %s", strings.TrimSpace(string(out))), nil, "")
				return
			}
			_ = exec.Command("systemctl", "reload", "nginx").Run()
		}
	}

	supName := ""
	if req.CreateSupervisor && strings.TrimSpace(req.StartCommand) != "" {
		slug := strings.ReplaceAll(req.Domain, ".", "-")
		supName = "rt-" + slug
		if len(supName) > 44 {
			supName = supName[:44]
		}
		dir := strings.TrimSpace(req.Directory)
		if dir == "" {
			dir = filepath.Join("/var/www", req.Domain)
		}
		_ = os.MkdirAll(h.supervisorDir, 0755)
		_ = os.MkdirAll("/var/log/supervisor", 0755)
		supConf := renderSupervisorConf(supName, strings.TrimSpace(req.StartCommand), dir, "www-data", 1, true, true, filepath.Join("/var/log/supervisor", supName+".log"))
		_ = os.WriteFile(filepath.Join(h.supervisorDir, supName+".conf"), []byte(supConf), 0644)
		_ = exec.Command("supervisorctl", "reread").Run()
		_ = exec.Command("supervisorctl", "update").Run()
	}

	app := RuntimeApp{
		ID:                uuid.New().String(),
		Domain:            req.Domain,
		Runtime:           req.Runtime,
		Port:              req.Port,
		UpstreamURL:       upstream,
		Directory:         strings.TrimSpace(req.Directory),
		StartCommand:      strings.TrimSpace(req.StartCommand),
		WebSocketEnabled:  req.WebSocketEnabled,
		SupervisorManaged: supName != "",
		SupervisorName:    supName,
		NginxConfigPath:   availPath,
		Online:            probeUpstreamPort(upstream, req.Port),
		CreatedAt:         time.Now().UTC().Format(time.RFC3339),
	}

	h.mu.Lock()
	h.apps = append(h.apps, app)
	h.mu.Unlock()
	h.saveApps()

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "runtime.app.deploy", "runtime", req.Domain, "success", "", map[string]interface{}{
			"runtime":  req.Runtime,
			"upstream": upstream,
		})
	}

	response.JSON(w, http.StatusCreated, map[string]interface{}{
		"success": true,
		"app":     app,
		"message": fmt.Sprintf("Deployed %s app on %s -> %s", strings.ToUpper(req.Runtime), req.Domain, upstream),
	}, nil)
}

// RestartApp restarts the Supervisor worker associated with a runtime app.
func (h *RuntimeDeployHandler) RestartApp(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	h.mu.RLock()
	var target *RuntimeApp
	for i := range h.apps {
		if h.apps[i].ID == id {
			cp := h.apps[i]
			target = &cp
			break
		}
	}
	h.mu.RUnlock()

	if target == nil {
		response.Error(w, http.StatusNotFound, "APP_NOT_FOUND", "Runtime app not found", nil, "")
		return
	}
	if !target.SupervisorManaged || target.SupervisorName == "" {
		response.Error(w, http.StatusBadRequest, "NO_SUPERVISOR", "This reverse-proxy app is not managed by Supervisor", nil, "")
		return
	}

	out, err := exec.Command("supervisorctl", "restart", target.SupervisorName).CombinedOutput()
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "RESTART_FAILED", strings.TrimSpace(string(out)), nil, "")
		return
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Restarted %s (%s)", target.Domain, target.SupervisorName),
	}, nil)
}

// DeleteApp removes a deployed runtime app's Nginx vhost and optional Supervisor worker.
func (h *RuntimeDeployHandler) DeleteApp(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))

	h.mu.Lock()
	idx := -1
	var target RuntimeApp
	for i, a := range h.apps {
		if a.ID == id {
			idx = i
			target = a
			break
		}
	}
	if idx == -1 {
		h.mu.Unlock()
		response.Error(w, http.StatusNotFound, "APP_NOT_FOUND", "Runtime app not found", nil, "")
		return
	}
	h.apps = append(h.apps[:idx], h.apps[idx+1:]...)
	h.mu.Unlock()
	h.saveApps()

	// Remove Nginx vhost and reload cleanly
	vhostName := fmt.Sprintf("hostvra-rt-%s.conf", target.Domain)
	_ = os.Remove(filepath.Join(h.nginxEnableDir, vhostName))
	_ = os.Remove(filepath.Join(h.nginxAvailDir, vhostName))
	if _, err := exec.LookPath("nginx"); err == nil {
		if exec.Command("nginx", "-t").Run() == nil {
			_ = exec.Command("systemctl", "reload", "nginx").Run()
		}
	}

	// Remove Supervisor worker if managed
	if target.SupervisorManaged && target.SupervisorName != "" {
		_ = exec.Command("supervisorctl", "stop", target.SupervisorName).Run()
		_ = os.Remove(filepath.Join(h.supervisorDir, target.SupervisorName+".conf"))
		_ = exec.Command("supervisorctl", "reread").Run()
		_ = exec.Command("supervisorctl", "update").Run()
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "runtime.app.delete", "runtime", target.Domain, "success", "", nil)
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Removed %s runtime configuration", target.Domain),
	}, nil)
}

func renderRuntimeNginxConf(domain, upstream string, websocket bool) string {
	wsBlock := ""
	if websocket {
		wsBlock = "        proxy_http_version 1.1;\n        proxy_set_header Upgrade $http_upgrade;\n        proxy_set_header Connection \"upgrade\";\n"
	}
	return fmt.Sprintf(`# Managed by Hostvra Multi-Runtime Deployer
server {
    listen 80;
    server_name %s;

    client_max_body_size 128M;

    location / {
        proxy_pass %s;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
%s        proxy_read_timeout 120s;
    }
}
`, domain, upstream, wsBlock)
}

func detectInstalledRuntimes() []RuntimeBinaryStatus {
	checks := []struct {
		name string
		bin  string
		args []string
	}{
		{"Node.js", "node", []string{"-v"}},
		{"Python 3", "python3", []string{"--version"}},
		{"Go", "go", []string{"version"}},
		{"Java", "java", []string{"-version"}},
		{"Nginx", "nginx", []string{"-v"}},
		{"Supervisor", "supervisorctl", []string{"version"}},
	}
	out := make([]RuntimeBinaryStatus, 0, len(checks))
	for _, c := range checks {
		st := RuntimeBinaryStatus{Name: c.name}
		if _, err := exec.LookPath(c.bin); err == nil {
			st.Installed = true
			if raw, err := exec.Command(c.bin, c.args...).CombinedOutput(); err == nil {
				line := strings.Split(strings.TrimSpace(string(raw)), "\n")[0]
				st.Version = strings.TrimSpace(line)
			}
		}
		out = append(out, st)
	}
	return out
}

func probeUpstreamPort(upstream string, port int) bool {
	target := ""
	if port > 0 {
		target = fmt.Sprintf("127.0.0.1:%d", port)
	} else {
		trimmed := strings.TrimPrefix(strings.TrimPrefix(upstream, "http://"), "https://")
		trimmed = strings.Split(trimmed, "/")[0]
		if !strings.Contains(trimmed, ":") {
			if strings.HasPrefix(upstream, "https://") {
				trimmed += ":443"
			} else {
				trimmed += ":80"
			}
		}
		target = trimmed
	}
	conn, err := net.DialTimeout("tcp", target, 400*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func (h *RuntimeDeployHandler) loadApps() {
	raw, err := os.ReadFile(h.storePath)
	if err != nil || len(raw) == 0 {
		return
	}
	var list []RuntimeApp
	if err := json.Unmarshal(raw, &list); err == nil {
		h.mu.Lock()
		h.apps = list
		h.mu.Unlock()
	}
}

func (h *RuntimeDeployHandler) saveApps() {
	h.mu.RLock()
	cp := make([]RuntimeApp, len(h.apps))
	copy(cp, h.apps)
	h.mu.RUnlock()
	if raw, err := json.MarshalIndent(cp, "", "  "); err == nil {
		_ = os.WriteFile(h.storePath, raw, 0600)
	}
}
