package probe

import "time"

type Warning struct {
	Node    string `json:"node,omitempty"`
	Probe   string `json:"probe,omitempty"`
	Message string `json:"message"`
}

type Capability struct {
	Available bool   `json:"available"`
	Message   string `json:"message,omitempty"`
}

type Snapshot struct {
	Timestamp time.Time      `json:"timestamp"`
	Nodes     []NodeSnapshot `json:"nodes"`
	Warnings  []Warning      `json:"warnings,omitempty"`
}

type NodeSnapshot struct {
	Name         string                `json:"name"`
	Host         string                `json:"host,omitempty"`
	Capabilities map[string]Capability `json:"capabilities"`
	GPUs         []GPU                 `json:"gpus"`
	Processes    []Process             `json:"processes"`
	Sessions     []Session             `json:"sessions,omitempty"`
	Warnings     []Warning             `json:"warnings,omitempty"`
}

type GPU struct {
	Index          int          `json:"index"`
	UUID           string       `json:"uuid"`
	Name           string       `json:"name"`
	Vendor         string       `json:"vendor,omitempty"`
	MemoryTotalMiB int          `json:"memory_total_mib"`
	MemoryUsedMiB  int          `json:"memory_used_mib"`
	UtilPercent    float64      `json:"util_percent"`
	Processes      []GPUProcess `json:"processes,omitempty"`
}

type GPUProcess struct {
	PID         int    `json:"pid"`
	GPUUUID     string `json:"gpu_uuid"`
	UsedVRAMMiB int    `json:"used_vram_mib"`
	Type        string `json:"type,omitempty"`
	ProcessName string `json:"process_name,omitempty"`
}

type Process struct {
	PID             int     `json:"pid"`
	PPID            int     `json:"ppid"`
	User            string  `json:"user"`
	State           string  `json:"state"`
	AgeSeconds      int64   `json:"age_seconds"`
	CPUPercent      float64 `json:"cpu_percent"`
	RSSMiB          int     `json:"rss_mib"`
	TTY             string  `json:"tty"`
	Command         string  `json:"command"`
	CommandShown    string  `json:"command_shown"`
	ParentCommand   string  `json:"parent_command,omitempty"`
	SessionType     string  `json:"session_type,omitempty"`
	SessionName     string  `json:"session_name,omitempty"`
	OrphanCandidate bool    `json:"orphan_candidate,omitempty"`
	AncestryPIDs    []int   `json:"ancestry_pids,omitempty"`
}

type Session struct {
	Type       string `json:"type"`
	Name       string `json:"name"`
	User       string `json:"user,omitempty"`
	PID        int    `json:"pid,omitempty"`
	RelatedPID int    `json:"related_pid,omitempty"`
	Command    string `json:"command,omitempty"`
	KernelID   string `json:"kernel_id,omitempty"`
	Path       string `json:"path,omitempty"`
}
