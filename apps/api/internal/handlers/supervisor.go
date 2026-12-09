package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"hostvra/api/internal/audit"
	"hostvra/api/internal/config"
	"hostvra/api/internal/response"
)

var (
	validSupervisorNameRegex     = regexp.MustCompile(`^[a-zA-Z0-9_-]{2,48}$`)
	validSupervisorFullNameRegex = regexp.MustCompile(`^[a-zA-Z0-9_-]{2,48}(:[a-zA-Z0-9_.-]{1,48})?$`)
	validUnixUserRegex           = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
)

// SupervisorProgram represents a single Supervisor-managed background worker.
type SupervisorProgram struct {
	Name        string `json:"name"`
	State       string `json:"state"`
	PID         int    `json:"pid"`
	Uptime      string `json:"uptime"`
	Description string `json:"description"`
	Command     string `json:"command,omitempty"`
	Directory   string `json:"directory,omitempty"`
	User        string `json:"user,omitempty"`
	NumProcs    int    `json:"numprocs,omitempty"`
	LogFile     string `json:"log_file,omitempty"`
	ConfigFile  string `json:"config_file,omitempty"`
}

// SupervisorHandler manages Supervisord background daemons (Laravel queues, Node, Python, PHP loops).
type SupervisorHandler struct {
	cfg     *config.Config
	audit   *audit.Logger
	confDir string
	logDir  string
}

// NewSupervisorHandler creates a SupervisorHandler.
func NewSupervisorHandler(cfg *config.Config, auditLogger *audit.Logger) *SupervisorHandler {
	return &SupervisorHandler{
		cfg:     cfg,
		audit:   auditLogger,
		confDir: "/etc/supervisor/conf.d",
		logDir:  "/var/log/supervisor",
	}
}

// ListPrograms returns Supervisor status and all configured daemon programs.
func (h *SupervisorHandler) ListPrograms(w http.ResponseWriter, r *http.Request) {
	if _, err := exec.LookPath("supervisorctl"); err != nil {
		response.JSON(w, http.StatusOK, map[string]interface{}{
			"installed": false,
			"running":   false,
			"programs":  []SupervisorProgram{},
		}, nil)
		return
	}

	out, err := exec.Command("supervisorctl", "status").CombinedOutput()
	outStr := string(out)
	// Note: supervisorctl returns exit code 3 if any process is STOPPED/FATAL, which still has valid output
	running := err == nil || !strings.Contains(strings.ToLower(outStr), "refused connection") && !strings.Contains(strings.ToLower(outStr), "no such file")

	programs := parseSupervisorStatus(outStr)
	for i := range programs {
		h.enrichProgramConfig(&programs[i])
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"installed": true,
		"running":   running,
		"programs":  programs,
	}, nil)
}

// CreateProgram writes a validated Supervisor program config and reloads supervisord.
func (h *SupervisorHandler) CreateProgram(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Command     string `json:"command"`
		Directory   string `json:"directory"`
		User        string `json:"user"`
		NumProcs    int    `json:"numprocs"`
		Autostart   *bool  `json:"autostart"`
		Autorestart *bool  `json:"autorestart"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid JSON payload", nil, "")
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	req.Command = strings.TrimSpace(req.Command)
	req.Directory = strings.TrimSpace(req.Directory)
	req.User = strings.TrimSpace(req.User)

	if !validSupervisorNameRegex.MatchString(req.Name) {
		response.Error(w, http.StatusBadRequest, "INVALID_NAME", "Program name must be 2-48 alphanumeric, dash, or underscore characters", nil, "")
		return
	}
	if req.Command == "" || strings.ContainsAny(req.Command, "\r\n") {
		response.Error(w, http.StatusBadRequest, "INVALID_COMMAND", "Command is required and must be a single line", nil, "")
		return
	}
	if req.Directory == "" {
		req.Directory = "/var/www"
	}
	if !filepath.IsAbs(req.Directory) || strings.Contains(req.Directory, "..") || strings.ContainsAny(req.Directory, "\r\n") {
		response.Error(w, http.StatusBadRequest, "INVALID_DIRECTORY", "Working directory must be a clean absolute path", nil, "")
		return
	}
	if req.User == "" {
		req.User = "www-data"
	}
	if !validUnixUserRegex.MatchString(req.User) {
		response.Error(w, http.StatusBadRequest, "INVALID_USER", "Invalid Linux user name", nil, "")
		return
	}
	if req.NumProcs <= 0 {
		req.NumProcs = 1
	}
	if req.NumProcs > 16 {
		req.NumProcs = 16
	}
	autostart := true
	if req.Autostart != nil {
		autostart = *req.Autostart
	}
	autorestart := true
	if req.Autorestart != nil {
		autorestart = *req.Autorestart
	}

	if err := os.MkdirAll(h.confDir, 0755); err != nil {
		response.Error(w, http.StatusInternalServerError, "CONF_DIR_ERROR", err.Error(), nil, "")
		return
	}
	_ = os.MkdirAll(h.logDir, 0755)

	logPath := filepath.Join(h.logDir, req.Name+".log")
	confContent := renderSupervisorConf(req.Name, req.Command, req.Directory, req.User, req.NumProcs, autostart, autorestart, logPath)
	confPath := filepath.Join(h.confDir, req.Name+".conf")

	if err := os.WriteFile(confPath, []byte(confContent), 0644); err != nil {
		response.Error(w, http.StatusInternalServerError, "WRITE_CONF_FAILED", err.Error(), nil, "")
		return
	}

	// Reload supervisord so the new worker starts immediately
	rereadOut, _ := exec.Command("supervisorctl", "reread").CombinedOutput()
	updateOut, updateErr := exec.Command("supervisorctl", "update").CombinedOutput()
	if updateErr != nil {
		response.Error(w, http.StatusInternalServerError, "SUPERVISOR_RELOAD_FAILED",
			fmt.Sprintf("Config saved but supervisorctl update failed: %s %s", strings.TrimSpace(string(rereadOut)), strings.TrimSpace(string(updateOut))), nil, "")
		return
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "supervisor.program.create", "supervisor", req.Name, "success", "", map[string]interface{}{
			"command":   req.Command,
			"directory": req.Directory,
			"user":      req.User,
			"numprocs":  req.NumProcs,
		})
	}

	response.JSON(w, http.StatusCreated, map[string]interface{}{
		"success":     true,
		"name":        req.Name,
		"config_file": confPath,
		"log_file":    logPath,
		"message":     fmt.Sprintf("Supervisor worker '%s' created and started", req.Name),
	}, nil)
}

// ControlProgram executes start, stop, or restart on a Supervisor worker.
func (h *SupervisorHandler) ControlProgram(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(chi.URLParam(r, "name"))
	action := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "action")))

	if !validSupervisorFullNameRegex.MatchString(name) {
		response.Error(w, http.StatusBadRequest, "INVALID_NAME", "Invalid supervisor program name", nil, "")
		return
	}
	if action != "start" && action != "stop" && action != "restart" {
		response.Error(w, http.StatusBadRequest, "INVALID_ACTION", "Allowed actions: start, stop, restart", nil, "")
		return
	}

	out, err := exec.Command("supervisorctl", action, name).CombinedOutput()
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "SUPERVISOR_ACTION_FAILED",
			fmt.Sprintf("supervisorctl %s %s failed: %s", action, name, strings.TrimSpace(string(out))), nil, "")
		return
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "supervisor.program."+action, "supervisor", name, "success", "", nil)
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"name":    name,
		"action":  action,
		"output":  strings.TrimSpace(string(out)),
	}, nil)
}

// DeleteProgram stops a worker, deletes its config file, and updates supervisord.
func (h *SupervisorHandler) DeleteProgram(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(chi.URLParam(r, "name"))
	baseName := strings.Split(name, ":")[0]
	if !validSupervisorNameRegex.MatchString(baseName) {
		response.Error(w, http.StatusBadRequest, "INVALID_NAME", "Invalid supervisor program name", nil, "")
		return
	}

	_ = exec.Command("supervisorctl", "stop", name).Run()
	confPath := filepath.Join(h.confDir, baseName+".conf")
	if err := os.Remove(confPath); err != nil && !os.IsNotExist(err) {
		response.Error(w, http.StatusInternalServerError, "DELETE_CONF_FAILED", err.Error(), nil, "")
		return
	}
	_ = exec.Command("supervisorctl", "reread").Run()
	_ = exec.Command("supervisorctl", "update").Run()

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "supervisor.program.delete", "supervisor", baseName, "success", "", nil)
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"name":    baseName,
		"message": fmt.Sprintf("Supervisor worker '%s' removed", baseName),
	}, nil)
}

// GetProgramLogs returns the tail of a Supervisor worker's stdout/stderr log.
func (h *SupervisorHandler) GetProgramLogs(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(chi.URLParam(r, "name"))
	baseName := strings.Split(name, ":")[0]
	if !validSupervisorNameRegex.MatchString(baseName) {
		response.Error(w, http.StatusBadRequest, "INVALID_NAME", "Invalid supervisor program name", nil, "")
		return
	}

	linesLimit := 150
	if lStr := r.URL.Query().Get("lines"); lStr != "" {
		if n, err := strconv.Atoi(lStr); err == nil && n > 0 && n <= 1000 {
			linesLimit = n
		}
	}

	prog := SupervisorProgram{Name: name}
	h.enrichProgramConfig(&prog)
	logPath := prog.LogFile
	if logPath == "" {
		logPath = filepath.Join(h.logDir, baseName+".log")
	}

	lines, err := readLastLinesFromFile(logPath, linesLimit, 256*1024)
	if err != nil {
		// Fallback to supervisorctl tail
		out, tailErr := exec.Command("supervisorctl", "tail", "-16000", name, "stdout").CombinedOutput()
		if tailErr == nil && len(out) > 0 {
			lines = strings.Split(strings.TrimRight(string(out), "\n"), "\n")
		} else {
			lines = []string{}
		}
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"name":     name,
		"log_file": logPath,
		"lines":    lines,
	}, nil)
}

func (h *SupervisorHandler) enrichProgramConfig(p *SupervisorProgram) {
	baseName := strings.Split(p.Name, ":")[0]
	confPath := filepath.Join(h.confDir, baseName+".conf")
	raw, err := os.ReadFile(confPath)
	if err != nil {
		return
	}
	p.ConfigFile = confPath
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(parts[0]))
		v := strings.TrimSpace(parts[1])
		switch k {
		case "command":
			p.Command = v
		case "directory":
			p.Directory = v
		case "user":
			p.User = v
		case "numprocs":
			p.NumProcs, _ = strconv.Atoi(v)
		case "stdout_logfile":
			p.LogFile = v
		}
	}
}

func renderSupervisorConf(name, command, directory, user string, numProcs int, autostart, autorestart bool, logPath string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[program:%s]\n", name))
	sb.WriteString(fmt.Sprintf("command=%s\n", command))
	sb.WriteString(fmt.Sprintf("directory=%s\n", directory))
	sb.WriteString(fmt.Sprintf("user=%s\n", user))
	if numProcs > 1 {
		sb.WriteString("process_name=%(program_name)s_%(process_num)02d\n")
		sb.WriteString(fmt.Sprintf("numprocs=%d\n", numProcs))
	}
	sb.WriteString(fmt.Sprintf("autostart=%t\n", autostart))
	sb.WriteString(fmt.Sprintf("autorestart=%t\n", autorestart))
	sb.WriteString("stopasgroup=true\n")
	sb.WriteString("killasgroup=true\n")
	sb.WriteString("redirect_stderr=true\n")
	sb.WriteString(fmt.Sprintf("stdout_logfile=%s\n", logPath))
	sb.WriteString("stdout_logfile_maxbytes=20MB\n")
	sb.WriteString("stdout_logfile_backups=3\n")
	return sb.String()
}

func parseSupervisorStatus(output string) []SupervisorProgram {
	programs := make([]SupervisorProgram, 0)
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		state := strings.ToUpper(fields[1])
		validStates := map[string]bool{
			"RUNNING": true, "STOPPED": true, "STARTING": true, "BACKOFF": true,
			"STOPPING": true, "EXITED": true, "FATAL": true, "UNKNOWN": true,
		}
		if !validStates[state] {
			continue
		}
		desc := strings.Join(fields[2:], " ")
		pid := 0
		uptime := ""
		if strings.HasPrefix(desc, "pid ") {
			parts := strings.SplitN(desc, ",", 2)
			pidStr := strings.TrimSpace(strings.TrimPrefix(parts[0], "pid "))
			pid, _ = strconv.Atoi(pidStr)
			if len(parts) == 2 {
				uptime = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(parts[1]), "uptime "))
			}
		}
		programs = append(programs, SupervisorProgram{
			Name:        fields[0],
			State:       state,
			PID:         pid,
			Uptime:      uptime,
			Description: desc,
		})
	}
	return programs
}
