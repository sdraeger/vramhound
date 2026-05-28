package attrib

import (
	"fmt"
	"strings"
	"time"

	"vramhound/internal/config"
	"vramhound/internal/model"
	"vramhound/internal/privacy"
	"vramhound/internal/probe"
	"vramhound/internal/util"
)

const (
	StatusActive                      = "active"
	StatusIdle                        = "idle"
	StatusProbablyStale               = "probably_stale"
	StatusOrphanCandidate             = "orphan_candidate"
	StatusProbablyUsingGPUUnknowingly = "probably_using_gpu_unknowingly"
	StatusUnknown                     = "unknown"
)

type ResourceClaim struct {
	Node             string        `json:"node"`
	GPUIndex         int           `json:"gpu_index"`
	GPUName          string        `json:"gpu_name"`
	GPUVendor        string        `json:"gpu_vendor,omitempty"`
	GPUUUID          string        `json:"gpu_uuid"`
	GPUTotalMiB      int           `json:"gpu_total_mib"`
	PID              int           `json:"pid"`
	User             string        `json:"user"`
	UsedVRAMMiB      int           `json:"used_vram_mib"`
	GPUProcessType   string        `json:"gpu_process_type,omitempty"`
	ProcessCommand   string        `json:"process_command"`
	ProcessAge       time.Duration `json:"process_age"`
	CPUPercent       float64       `json:"cpu_percent"`
	SessionType      string        `json:"session_type"`
	SessionName      string        `json:"session_name"`
	Status           string        `json:"status"`
	StatusConfidence float64       `json:"status_confidence"`
	Reasons          []string      `json:"reasons"`
	Warnings         []string      `json:"warnings,omitempty"`
}

func BuildClaims(snapshot probe.Snapshot, cfg config.Config, models map[string]*model.UserModel) []ResourceClaim {
	claims := []ResourceClaim{}
	for _, node := range snapshot.Nodes {
		processByPID := map[int]probe.Process{}
		for _, process := range node.Processes {
			processByPID[process.PID] = process
		}
		for _, gpu := range node.GPUs {
			for _, gpuProcess := range gpu.Processes {
				process, ok := processByPID[gpuProcess.PID]
				if ok && !cfg.TrackingAllowed(process.User) {
					continue
				}
				claim := ResourceClaim{
					Node:           node.Name,
					GPUIndex:       gpu.Index,
					GPUName:        gpu.Name,
					GPUVendor:      gpu.Vendor,
					GPUUUID:        gpu.UUID,
					GPUTotalMiB:    gpu.MemoryTotalMiB,
					PID:            gpuProcess.PID,
					UsedVRAMMiB:    gpuProcess.UsedVRAMMiB,
					GPUProcessType: gpuProcess.Type,
				}
				if !ok {
					claim.User = "unknown"
					claim.ProcessCommand = firstNonEmpty(gpuProcess.ProcessName, "unknown")
					claim.Status = StatusUnknown
					claim.StatusConfidence = 0.35
					claim.Reasons = []string{"GPU process was reported by nvidia-smi, but ps did not return process metadata"}
					claim.Warnings = unavailableWarnings(node)
					claims = append(claims, claim)
					continue
				}
				claim.User = privacy.ReportUser(process.User, cfg.Privacy.AnonymizeInReports)
				claim.ProcessCommand = process.CommandShown
				claim.ProcessAge = time.Duration(process.AgeSeconds) * time.Second
				claim.CPUPercent = process.CPUPercent
				claim.SessionType = process.SessionType
				claim.SessionName = process.SessionName
				claim.Warnings = unavailableWarnings(node)
				status, confidence, reasons := classify(process, gpu, gpuProcess, cfg, models)
				claim.Status = status
				claim.StatusConfidence = confidence
				claim.Reasons = reasons
				claims = append(claims, claim)
			}
		}
	}
	return claims
}

func classify(process probe.Process, gpu probe.GPU, gpuProcess probe.GPUProcess, cfg config.Config, models map[string]*model.UserModel) (string, float64, []string) {
	reasons := []string{
		fmt.Sprintf("process user=%s pid=%d command=%s", process.User, process.PID, process.CommandShown),
		fmt.Sprintf("uses %d MiB VRAM on GPU %d", gpuProcess.UsedVRAMMiB, gpu.Index),
	}
	if gpuProcess.Type != "" {
		reasons = append(reasons, fmt.Sprintf("nvidia-smi process type=%s", gpuProcess.Type))
	}
	lowCPU := process.CPUPercent <= cfg.StaleDetection.LowCPUPercent
	lowGPU := gpu.UtilPercent <= cfg.StaleDetection.LowGPUUtilPercent
	oldEnough := time.Duration(process.AgeSeconds)*time.Second >= cfg.StaleDetection.MinAge.Duration
	largeVRAM := gpuProcess.UsedVRAMMiB >= cfg.StaleDetection.MinVRAMMiB
	if process.SessionType != "" {
		reasons = append(reasons, fmt.Sprintf("attributed to %s session %q", process.SessionType, process.SessionName))
	}
	if !lowCPU || !lowGPU {
		if !lowCPU {
			reasons = append(reasons, fmt.Sprintf("CPU %.1f%% is above idle threshold %.1f%%", process.CPUPercent, cfg.StaleDetection.LowCPUPercent))
		}
		if !lowGPU {
			reasons = append(reasons, fmt.Sprintf("GPU utilization %.1f%% is above idle threshold %.1f%%", gpu.UtilPercent, cfg.StaleDetection.LowGPUUtilPercent))
		}
		return StatusActive, 0.82, reasons
	}
	score := 0.0
	if largeVRAM && oldEnough {
		score += 0.2
		reasons = append(reasons, fmt.Sprintf("VRAM is above %d MiB for at least %s", cfg.StaleDetection.MinVRAMMiB, cfg.StaleDetection.MinAge.Duration))
	}
	if lowCPU {
		score += 0.14
		reasons = append(reasons, fmt.Sprintf("CPU %.1f%% is at or below idle threshold", process.CPUPercent))
	}
	if lowGPU {
		score += 0.14
		reasons = append(reasons, fmt.Sprintf("GPU utilization %.1f%% is at or below idle threshold", gpu.UtilPercent))
	}
	if process.TTY == "?" || process.TTY == "" {
		score += 0.1
		reasons = append(reasons, "process has no controlling TTY")
	}
	if process.OrphanCandidate {
		score += 0.12
		reasons = append(reasons, "parent process appears missing, init-owned, or detached")
	}
	if process.SessionType == "" {
		score += 0.15
		reasons = append(reasons, "no tmux, Jupyter, job, or container attribution was found")
	}
	if genericCommand(process.CommandShown) {
		score += 0.1
		reasons = append(reasons, "process command is generic")
	}
	if m := models[process.User]; m != nil {
		if p, ok := m.ActiveProbabilityAt(time.Now()); ok && p < 0.15 {
			score += 0.1
			reasons = append(reasons, fmt.Sprintf("current hour is unusual for this user's local model (p_active=%.2f)", p))
		}
	}
	score = util.Clamp(score, 0, 1)
	if score >= cfg.StaleDetection.UnknownUsageScoreThreshold {
		return StatusProbablyUsingGPUUnknowingly, round2(score), reasons
	}
	if process.OrphanCandidate && largeVRAM {
		return StatusOrphanCandidate, 0.68, reasons
	}
	if largeVRAM && oldEnough {
		return StatusProbablyStale, 0.62, reasons
	}
	if largeVRAM {
		return StatusIdle, 0.55, reasons
	}
	return StatusUnknown, 0.45, reasons
}

func Suspicious(status string) bool {
	switch status {
	case StatusProbablyStale, StatusOrphanCandidate, StatusProbablyUsingGPUUnknowingly, StatusUnknown:
		return true
	default:
		return false
	}
}

func genericCommand(command string) bool {
	command = strings.ToLower(strings.TrimSpace(command))
	switch command {
	case "python", "python3", "ipykernel", "jupyter", "jupyter-lab", "jupyter-notebook":
		return true
	default:
		return strings.Contains(command, "ipykernel")
	}
}

func unavailableWarnings(node probe.NodeSnapshot) []string {
	var warnings []string
	for _, warning := range node.Warnings {
		warnings = append(warnings, warning.Message)
	}
	return warnings
}

func round2(value float64) float64 {
	return float64(int(value*100+0.5)) / 100
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
