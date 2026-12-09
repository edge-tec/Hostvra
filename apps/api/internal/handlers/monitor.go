package handlers

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"

	"hostvra/api/internal/audit"
	"hostvra/api/internal/config"
	"hostvra/api/internal/response"
)

const (
	maxMonitorHistoryPoints = 10080 // 7 days at 1-minute resolution
)

// MonitorSample represents a single point-in-time server resource snapshot.
type MonitorSample struct {
	Timestamp     int64   `json:"ts"`
	TimeLabel     string  `json:"time"`
	CPUPercent    float64 `json:"cpu_percent"`
	Load1m        float64 `json:"load_1m"`
	Load5m        float64 `json:"load_5m"`
	Load15m       float64 `json:"load_15m"`
	RAMPercent    float64 `json:"ram_percent"`
	RAMUsedMB     int64   `json:"ram_used_mb"`
	RAMTotalMB    int64   `json:"ram_total_mb"`
	SwapPercent   float64 `json:"swap_percent"`
	SwapUsedMB    int64   `json:"swap_used_mb"`
	SwapTotalMB   int64   `json:"swap_total_mb"`
	DiskPercent   float64 `json:"disk_percent"`
	NetUpKbps     float64 `json:"net_up_kbps"`
	NetDownKbps   float64 `json:"net_down_kbps"`
	DiskReadKbps  float64 `json:"disk_read_kbps"`
	DiskWriteKbps float64 `json:"disk_write_kbps"`
}

// MonitorSummary provides aggregate statistics over the selected window.
type MonitorSummary struct {
	AvgCPU        float64 `json:"avg_cpu"`
	PeakCPU       float64 `json:"peak_cpu"`
	CurrentCPU    float64 `json:"current_cpu"`
	PeakLoad1m    float64 `json:"peak_load_1m"`
	CurrentLoad1m float64 `json:"current_load_1m"`
	AvgRAM        float64 `json:"avg_ram"`
	PeakRAM       float64 `json:"peak_ram"`
	CurrentRAM    float64 `json:"current_ram"`
	CurrentSwap   float64 `json:"current_swap"`
	CurrentDisk   float64 `json:"current_disk"`
	PeakNetUp     float64 `json:"peak_net_up_kbps"`
	PeakNetDown   float64 `json:"peak_net_down_kbps"`
	PeakDiskRead  float64 `json:"peak_disk_read_kbps"`
	PeakDiskWrite float64 `json:"peak_disk_write_kbps"`
	Cores         int     `json:"cores"`
}

// ProcessInfo represents a live OS process entry.
type ProcessInfo struct {
	PID        int     `json:"pid"`
	User       string  `json:"user"`
	CPUPercent float64 `json:"cpu_percent"`
	MemPercent float64 `json:"mem_percent"`
	RSSMB      float64 `json:"rss_mb"`
	State      string  `json:"state"`
	Elapsed    string  `json:"elapsed"`
	Name       string  `json:"name"`
	Command    string  `json:"command"`
	Protected  bool    `json:"protected"`
}

// ListeningSocket represents an active listening network port.
type ListeningSocket struct {
	Proto     string `json:"proto"`
	LocalAddr string `json:"local_addr"`
	Port      string `json:"port"`
	State     string `json:"state"`
	Process   string `json:"process"`
}

// MonitorHandler serves historical metrics, live process management, and port telemetry.
type MonitorHandler struct {
	cfg         *config.Config
	dashboard   *DashboardHandler
	audit       *audit.Logger
	mu          sync.RWMutex
	history     []MonitorSample
	storagePath string
}

// NewMonitorHandler creates a MonitorHandler and loads persisted history if available.
func NewMonitorHandler(cfg *config.Config, dashboard *DashboardHandler, auditLogger *audit.Logger) *MonitorHandler {
	storagePath := "/var/lib/hostvra/monitor_history.json"
	if err := os.MkdirAll(filepath.Dir(storagePath), 0755); err != nil {
		storagePath = filepath.Join(os.TempDir(), "hostvra_monitor_history.json")
	}

	h := &MonitorHandler{
		cfg:         cfg,
		dashboard:   dashboard,
		audit:       auditLogger,
		history:     make([]MonitorSample, 0, 256),
		storagePath: storagePath,
	}
	h.loadHistory()
	return h
}

// StartCollector starts a background ticker that records resource snapshots every interval.
func (h *MonitorHandler) StartCollector(ctx context.Context, interval time.Duration) {
	if interval < 5*time.Second {
		interval = 60 * time.Second
	}

	// Capture an initial sample right away so charts are never empty
	h.recordSample()

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		ticks := 0
		for {
			select {
			case <-ctx.Done():
				h.saveHistory()
				return
			case <-ticker.C:
				h.recordSample()
				ticks++
				if ticks%5 == 0 {
					h.saveHistory()
				}
			}
		}
	}()
}

func (h *MonitorHandler) recordSample() {
	if h.dashboard == nil {
		return
	}
	t := h.dashboard.gatherTelemetry()
	swapUsedMB, swapTotalMB, swapPct := readSwapMetrics()
	now := time.Now()

	sample := MonitorSample{
		Timestamp:     now.Unix(),
		TimeLabel:     now.Format("15:04"),
		CPUPercent:    t.CPU.Percent,
		Load1m:        t.Load.Load1m,
		Load5m:        t.Load.Load5m,
		Load15m:       t.Load.Load15m,
		RAMPercent:    t.RAM.Percent,
		RAMUsedMB:     t.RAM.UsedMB,
		RAMTotalMB:    t.RAM.TotalMB,
		SwapPercent:   swapPct,
		SwapUsedMB:    swapUsedMB,
		SwapTotalMB:   swapTotalMB,
		DiskPercent:   t.Disk.Percent,
		NetUpKbps:     round1(t.Network.UpstreamKbps),
		NetDownKbps:   round1(t.Network.DownstreamKbps),
		DiskReadKbps:  round1(t.DiskIO.ReadKbps),
		DiskWriteKbps: round1(t.DiskIO.WriteKbps),
	}

	h.appendSample(sample)
}

func (h *MonitorHandler) appendSample(s MonitorSample) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.history = append(h.history, s)
	if len(h.history) > maxMonitorHistoryPoints {
		h.history = h.history[len(h.history)-maxMonitorHistoryPoints:]
	}
}

func (h *MonitorHandler) loadHistory() {
	raw, err := os.ReadFile(h.storagePath)
	if err != nil || len(raw) == 0 {
		return
	}
	var samples []MonitorSample
	if err := json.Unmarshal(raw, &samples); err != nil {
		return
	}
	if len(samples) > maxMonitorHistoryPoints {
		samples = samples[len(samples)-maxMonitorHistoryPoints:]
	}
	h.mu.Lock()
	h.history = samples
	h.mu.Unlock()
}

func (h *MonitorHandler) saveHistory() {
	h.mu.RLock()
	copyBuf := make([]MonitorSample, len(h.history))
	copy(copyBuf, h.history)
	h.mu.RUnlock()

	raw, err := json.Marshal(copyBuf)
	if err != nil {
		return
	}
	tmpPath := h.storagePath + ".tmp"
	if err := os.WriteFile(tmpPath, raw, 0600); err == nil {
		_ = os.Rename(tmpPath, h.storagePath)
	}
}

// GetHistory returns historical resource telemetry for 1h, 6h, 24h, or 7d windows.
func (h *MonitorHandler) GetHistory(w http.ResponseWriter, r *http.Request) {
	rng := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("range")))
	var window time.Duration
	switch rng {
	case "6h":
		window = 6 * time.Hour
	case "24h":
		window = 24 * time.Hour
	case "7d":
		window = 7 * 24 * time.Hour
	default:
		rng = "1h"
		window = 1 * time.Hour
	}

	cutoff := time.Now().Add(-window).Unix()

	h.mu.RLock()
	filtered := make([]MonitorSample, 0, len(h.history))
	for _, s := range h.history {
		if s.Timestamp >= cutoff {
			filtered = append(filtered, s)
		}
	}
	h.mu.RUnlock()

	// Ensure at least 1 live point is returned even right after startup
	if len(filtered) == 0 && h.dashboard != nil {
		h.recordSample()
		h.mu.RLock()
		if len(h.history) > 0 {
			filtered = append(filtered, h.history[len(h.history)-1])
		}
		h.mu.RUnlock()
	}

	summary := computeMonitorSummary(filtered)
	downsampled := downsampleMonitorSamples(filtered, 120)

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"range":        rng,
		"total_points": len(filtered),
		"samples":      downsampled,
		"summary":      summary,
	}, nil)
}

// ListProcesses returns live top OS processes sorted by CPU or Memory.
func (h *MonitorHandler) ListProcesses(w http.ResponseWriter, r *http.Request) {
	sortBy := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("sort")))
	if sortBy != "mem" {
		sortBy = "cpu"
	}
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	limit := 50
	if lStr := r.URL.Query().Get("limit"); lStr != "" {
		if parsed, err := strconv.Atoi(lStr); err == nil && parsed > 0 && parsed <= 200 {
			limit = parsed
		}
	}

	procs, err := listOSProcesses()
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "PROCESS_LIST_FAILED", err.Error(), nil, "")
		return
	}

	filtered := make([]ProcessInfo, 0, len(procs))
	for _, p := range procs {
		if search != "" {
			if !strings.Contains(strings.ToLower(p.Command), search) &&
				!strings.Contains(strings.ToLower(p.User), search) &&
				!strings.Contains(strconv.Itoa(p.PID), search) {
				continue
			}
		}
		filtered = append(filtered, p)
	}

	sort.Slice(filtered, func(i, j int) bool {
		if sortBy == "mem" {
			if filtered[i].MemPercent == filtered[j].MemPercent {
				return filtered[i].RSSMB > filtered[j].RSSMB
			}
			return filtered[i].MemPercent > filtered[j].MemPercent
		}
		if filtered[i].CPUPercent == filtered[j].CPUPercent {
			return filtered[i].MemPercent > filtered[j].MemPercent
		}
		return filtered[i].CPUPercent > filtered[j].CPUPercent
	})

	if len(filtered) > limit {
		filtered = filtered[:limit]
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"sort":      sortBy,
		"total":     len(procs),
		"processes": filtered,
	}, nil)
}

// KillProcess safely terminates a non-protected OS process by PID.
func (h *MonitorHandler) KillProcess(w http.ResponseWriter, r *http.Request) {
	pidStr := chi.URLParam(r, "pid")
	pid, err := strconv.Atoi(strings.TrimSpace(pidStr))
	if err != nil || pid <= 1 {
		response.Error(w, http.StatusBadRequest, "INVALID_PID", "Invalid or protected PID", nil, "")
		return
	}
	if pid == os.Getpid() {
		response.Error(w, http.StatusForbidden, "PROTECTED_PROCESS", "Cannot kill the active Hostvra API process", nil, "")
		return
	}

	var req struct {
		Signal string `json:"signal"` // "TERM" or "KILL"
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	sigName := strings.ToUpper(strings.TrimSpace(req.Signal))
	sig := syscall.SIGTERM
	if sigName == "KILL" || sigName == "SIGKILL" || sigName == "9" {
		sig = syscall.SIGKILL
		sigName = "SIGKILL"
	} else {
		sigName = "SIGTERM"
	}

	// Verify process exists and is not protected
	procs, _ := listOSProcesses()
	for _, p := range procs {
		if p.PID == pid {
			if p.Protected {
				response.Error(w, http.StatusForbidden, "PROTECTED_PROCESS",
					fmt.Sprintf("Process '%s' (PID %d) is a critical system service and cannot be killed from the process manager", p.Name, pid), nil, "")
				return
			}
			break
		}
	}

	if err := syscall.Kill(pid, sig); err != nil {
		response.Error(w, http.StatusInternalServerError, "KILL_FAILED",
			fmt.Sprintf("Failed to send %s to PID %d: %v", sigName, pid, err), nil, "")
		return
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), r, "monitor.process.kill", "process", strconv.Itoa(pid), "success", "", map[string]interface{}{
			"pid":    pid,
			"signal": sigName,
		})
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"pid":     pid,
		"signal":  sigName,
		"message": fmt.Sprintf("Sent %s to PID %d successfully", sigName, pid),
	}, nil)
}

// ListConnections returns active listening sockets and connection summary.
func (h *MonitorHandler) ListConnections(w http.ResponseWriter, r *http.Request) {
	sockets := listListeningSockets()
	response.JSON(w, http.StatusOK, map[string]interface{}{
		"total":   len(sockets),
		"sockets": sockets,
	}, nil)
}

func isProtectedProcess(pid int, name, cmd string) bool {
	if pid <= 1 || pid == os.Getpid() {
		return true
	}
	lowerName := strings.ToLower(strings.TrimSpace(name))
	lowerCmd := strings.ToLower(strings.TrimSpace(cmd))
	protectedNames := []string{
		"systemd", "init", "sshd", "sshd-session",
		"hostvra-api", "hostvra-agent", "hostvra-web",
		"systemd-journald", "systemd-udevd", "dbus-daemon",
	}
	for _, p := range protectedNames {
		if lowerName == p || strings.Contains(lowerCmd, "/"+p) {
			return true
		}
	}
	return false
}

func listOSProcesses() ([]ProcessInfo, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "linux" {
		cmd = exec.Command("ps", "-eo", "pid=,user:20=,%cpu=,%mem=,rss=,stat=,etime=,comm=,args=")
	} else {
		cmd = exec.Command("ps", "-axo", "pid=,user=,%cpu=,%mem=,rss=,stat=,etime=,comm=,args=")
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parsePSOutput(string(out)), nil
}

func parsePSOutput(output string) []ProcessInfo {
	lines := strings.Split(output, "\n")
	procs := make([]ProcessInfo, 0, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 9 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid <= 0 {
			continue
		}
		cpuPct, _ := strconv.ParseFloat(fields[2], 64)
		memPct, _ := strconv.ParseFloat(fields[3], 64)
		rssKB, _ := strconv.ParseFloat(fields[4], 64)
		name := filepath.Base(fields[7])
		cmdLine := strings.Join(fields[8:], " ")
		if len(cmdLine) > 220 {
			cmdLine = cmdLine[:220] + "..."
		}

		procs = append(procs, ProcessInfo{
			PID:        pid,
			User:       fields[1],
			CPUPercent: round1(cpuPct),
			MemPercent: round1(memPct),
			RSSMB:      round1(rssKB / 1024.0),
			State:      fields[5],
			Elapsed:    fields[6],
			Name:       name,
			Command:    cmdLine,
			Protected:  isProtectedProcess(pid, name, cmdLine),
		})
	}
	return procs
}

func listListeningSockets() []ListeningSocket {
	sockets := make([]ListeningSocket, 0)
	if _, err := exec.LookPath("ss"); err == nil {
		out, err := exec.Command("ss", "-tulnpH").Output()
		if err == nil {
			scanner := bufio.NewScanner(strings.NewReader(string(out)))
			for scanner.Scan() {
				fields := strings.Fields(scanner.Text())
				if len(fields) < 5 {
					continue
				}
				proto := strings.ToUpper(fields[0])
				state := fields[1]
				local := fields[4]
				port := ""
				if idx := strings.LastIndex(local, ":"); idx >= 0 && idx+1 < len(local) {
					port = local[idx+1:]
				}
				proc := ""
				if len(fields) >= 7 {
					proc = strings.Join(fields[6:], " ")
					if start := strings.Index(proc, "\""); start >= 0 {
						if end := strings.Index(proc[start+1:], "\""); end >= 0 {
							proc = proc[start+1 : start+1+end]
						}
					}
				}
				sockets = append(sockets, ListeningSocket{
					Proto:     proto,
					LocalAddr: local,
					Port:      port,
					State:     state,
					Process:   proc,
				})
			}
		}
	}
	return sockets
}

func readSwapMetrics() (usedMB int64, totalMB int64, pct float64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, 0
	}
	defer f.Close()
	var swapTotalKB, swapFreeKB int64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		val, _ := strconv.ParseInt(fields[1], 10, 64)
		switch fields[0] {
		case "SwapTotal:":
			swapTotalKB = val
		case "SwapFree:":
			swapFreeKB = val
		}
	}
	if swapTotalKB <= 0 {
		return 0, 0, 0
	}
	totalMB = swapTotalKB / 1024
	usedMB = (swapTotalKB - swapFreeKB) / 1024
	if usedMB < 0 {
		usedMB = 0
	}
	pct = round1((float64(usedMB) / float64(totalMB)) * 100.0)
	return usedMB, totalMB, pct
}

func computeMonitorSummary(samples []MonitorSample) MonitorSummary {
	summary := MonitorSummary{Cores: runtime.NumCPU()}
	if len(samples) == 0 {
		return summary
	}
	var sumCPU, sumRAM float64
	for _, s := range samples {
		sumCPU += s.CPUPercent
		sumRAM += s.RAMPercent
		if s.CPUPercent > summary.PeakCPU {
			summary.PeakCPU = s.CPUPercent
		}
		if s.Load1m > summary.PeakLoad1m {
			summary.PeakLoad1m = s.Load1m
		}
		if s.RAMPercent > summary.PeakRAM {
			summary.PeakRAM = s.RAMPercent
		}
		if s.NetUpKbps > summary.PeakNetUp {
			summary.PeakNetUp = s.NetUpKbps
		}
		if s.NetDownKbps > summary.PeakNetDown {
			summary.PeakNetDown = s.NetDownKbps
		}
		if s.DiskReadKbps > summary.PeakDiskRead {
			summary.PeakDiskRead = s.DiskReadKbps
		}
		if s.DiskWriteKbps > summary.PeakDiskWrite {
			summary.PeakDiskWrite = s.DiskWriteKbps
		}
	}
	n := float64(len(samples))
	last := samples[len(samples)-1]
	summary.AvgCPU = round1(sumCPU / n)
	summary.AvgRAM = round1(sumRAM / n)
	summary.CurrentCPU = last.CPUPercent
	summary.CurrentLoad1m = last.Load1m
	summary.CurrentRAM = last.RAMPercent
	summary.CurrentSwap = last.SwapPercent
	summary.CurrentDisk = last.DiskPercent
	return summary
}

func downsampleMonitorSamples(samples []MonitorSample, maxPoints int) []MonitorSample {
	if len(samples) <= maxPoints || maxPoints <= 2 {
		return samples
	}
	step := float64(len(samples)-1) / float64(maxPoints-1)
	out := make([]MonitorSample, 0, maxPoints)
	for i := 0; i < maxPoints; i++ {
		idx := int(float64(i)*step + 0.5)
		if idx >= len(samples) {
			idx = len(samples) - 1
		}
		out = append(out, samples[idx])
	}
	return out
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10.0
}
