package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Duration struct {
	time.Duration
}

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	if value == nil || value.Value == "" {
		d.Duration = 0
		return nil
	}
	parsed, err := time.ParseDuration(value.Value)
	if err != nil {
		return fmt.Errorf("parse duration %q: %w", value.Value, err)
	}
	d.Duration = parsed
	return nil
}

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.String())
}

func (d Duration) String() string {
	return d.Duration.String()
}

type Config struct {
	Cluster        ClusterConfig        `yaml:"cluster" json:"cluster"`
	Privacy        PrivacyConfig        `yaml:"privacy" json:"privacy"`
	Polling        PollingConfig        `yaml:"polling" json:"polling"`
	Web            WebConfig            `yaml:"web" json:"web"`
	Nodes          []Node               `yaml:"nodes" json:"nodes"`
	Probes         ProbeConfig          `yaml:"probes" json:"probes"`
	StaleDetection StaleDetectionConfig `yaml:"stale_detection" json:"stale_detection"`
}

type ClusterConfig struct {
	Name string `yaml:"name" json:"name"`
}

type PrivacyConfig struct {
	LogFullCommands    bool              `yaml:"log_full_commands" json:"log_full_commands"`
	RetentionDays      int               `yaml:"retention_days" json:"retention_days"`
	TrackedUsers       TrackedUserConfig `yaml:"tracked_users" json:"tracked_users"`
	AnonymizeInReports bool              `yaml:"anonymize_in_reports" json:"anonymize_in_reports"`
}

type TrackedUserConfig struct {
	Mode  string   `yaml:"mode" json:"mode"`
	Allow []string `yaml:"allow" json:"allow"`
	Deny  []string `yaml:"deny" json:"deny"`
}

type PollingConfig struct {
	Interval         Duration `yaml:"interval" json:"interval"`
	Timeout          Duration `yaml:"timeout" json:"timeout"`
	MaxParallelNodes int      `yaml:"max_parallel_nodes" json:"max_parallel_nodes"`
}

type WebConfig struct {
	Addr string `yaml:"addr" json:"addr"`
}

type Node struct {
	Name      string `yaml:"name" json:"name"`
	Host      string `yaml:"host" json:"host,omitempty"`
	Transport string `yaml:"transport" json:"transport"`
	User      string `yaml:"user" json:"user,omitempty"`
	Port      int    `yaml:"port" json:"port,omitempty"`
	JumpHost  string `yaml:"jump_host" json:"jump_host,omitempty"`
}

type ProbeConfig struct {
	NvidiaSMI    bool `yaml:"nvidia_smi" json:"nvidia_smi"`
	AMDGPU       bool `yaml:"amdgpu" json:"amdgpu"`
	AppleSilicon bool `yaml:"apple_silicon" json:"apple_silicon"`
	Procfs       bool `yaml:"procfs" json:"procfs"`
	PS           bool `yaml:"ps" json:"ps"`
	Tmux         bool `yaml:"tmux" json:"tmux"`
	Jupyter      bool `yaml:"jupyter" json:"jupyter"`
	Docker       bool `yaml:"docker" json:"docker"`
	Slurm        bool `yaml:"slurm" json:"slurm"`
}

type StaleDetectionConfig struct {
	MinVRAMMiB                 int      `yaml:"min_vram_mib" json:"min_vram_mib"`
	MinAge                     Duration `yaml:"min_age" json:"min_age"`
	LowCPUPercent              float64  `yaml:"low_cpu_percent" json:"low_cpu_percent"`
	LowGPUUtilPercent          float64  `yaml:"low_gpu_util_percent" json:"low_gpu_util_percent"`
	UnknownUsageScoreThreshold float64  `yaml:"unknown_usage_score_threshold" json:"unknown_usage_score_threshold"`
}

func Default() Config {
	return Config{
		Cluster: ClusterConfig{Name: "local"},
		Privacy: PrivacyConfig{
			LogFullCommands:    false,
			RetentionDays:      30,
			TrackedUsers:       TrackedUserConfig{Mode: "allow_all"},
			AnonymizeInReports: false,
		},
		Polling: PollingConfig{
			Interval:         Duration{Duration: 30 * time.Second},
			Timeout:          Duration{Duration: 10 * time.Second},
			MaxParallelNodes: 16,
		},
		Web: WebConfig{Addr: "127.0.0.1:8765"},
		Nodes: []Node{{
			Name:      "local",
			Transport: "local",
		}},
		Probes: ProbeConfig{
			NvidiaSMI:    true,
			AMDGPU:       true,
			AppleSilicon: true,
			Procfs:       true,
			PS:           true,
			Tmux:         true,
			Jupyter:      true,
			Docker:       false,
			Slurm:        false,
		},
		StaleDetection: StaleDetectionConfig{
			MinVRAMMiB:                 1024,
			MinAge:                     Duration{Duration: 2 * time.Hour},
			LowCPUPercent:              1.0,
			LowGPUUtilPercent:          5,
			UnknownUsageScoreThreshold: 0.7,
		},
	}
}

func Load(path string) (Config, error) {
	cfg := Default()
	if strings.TrimSpace(path) == "" {
		return cfg, cfg.Validate()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, fmt.Errorf("read config %s: %w", path, err)
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, fmt.Errorf("validate config %s: %w", path, err)
	}
	return cfg, nil
}

func Parse(data []byte) (Config, error) {
	cfg := Default()
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	return cfg, cfg.Validate()
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.Cluster.Name) == "" {
		return errors.New("cluster.name is required")
	}
	if c.Polling.Interval.Duration <= 0 {
		return errors.New("polling.interval must be positive")
	}
	if c.Polling.Timeout.Duration <= 0 {
		return errors.New("polling.timeout must be positive")
	}
	if c.Polling.MaxParallelNodes <= 0 {
		return errors.New("polling.max_parallel_nodes must be positive")
	}
	if len(c.Nodes) == 0 {
		return errors.New("at least one node is required")
	}
	seen := map[string]bool{}
	for i, node := range c.Nodes {
		if strings.TrimSpace(node.Name) == "" {
			return fmt.Errorf("nodes[%d].name is required", i)
		}
		if seen[node.Name] {
			return fmt.Errorf("duplicate node name %q", node.Name)
		}
		seen[node.Name] = true
		switch node.Transport {
		case "local":
		case "ssh":
			if strings.TrimSpace(node.Host) == "" {
				return fmt.Errorf("node %q uses ssh but host is empty", node.Name)
			}
		default:
			return fmt.Errorf("node %q has unsupported transport %q", node.Name, node.Transport)
		}
	}
	mode := c.Privacy.TrackedUsers.Mode
	if mode == "" {
		mode = "allow_all"
	}
	switch mode {
	case "allow_all", "allow", "deny":
	default:
		return fmt.Errorf("privacy.tracked_users.mode must be allow_all, allow, or deny")
	}
	if c.Privacy.RetentionDays <= 0 {
		return errors.New("privacy.retention_days must be positive")
	}
	if c.StaleDetection.MinVRAMMiB < 0 {
		return errors.New("stale_detection.min_vram_mib must be non-negative")
	}
	if c.StaleDetection.UnknownUsageScoreThreshold <= 0 || c.StaleDetection.UnknownUsageScoreThreshold > 1 {
		return errors.New("stale_detection.unknown_usage_score_threshold must be in (0, 1]")
	}
	return nil
}

func (c Config) TrackingAllowed(user string) bool {
	user = strings.TrimSpace(user)
	if user == "" {
		return true
	}
	mode := c.Privacy.TrackedUsers.Mode
	if mode == "" {
		mode = "allow_all"
	}
	switch mode {
	case "allow":
		return contains(c.Privacy.TrackedUsers.Allow, user)
	case "deny":
		return !contains(c.Privacy.TrackedUsers.Deny, user)
	default:
		return !contains(c.Privacy.TrackedUsers.Deny, user)
	}
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

const ExampleYAML = `cluster:
  name: example-lab

privacy:
  log_full_commands: false
  retention_days: 30
  tracked_users:
    mode: allow_all
    allow: []
    deny: []
  anonymize_in_reports: false

polling:
  interval: 30s
  timeout: 10s
  max_parallel_nodes: 16

web:
  addr: 127.0.0.1:8765

nodes:
  - name: local
    transport: local
  - name: a40-01
    host: a40-01.example.edu
    transport: ssh
    user: simon
    port: 22
  - name: a40-02
    host: a40-02.example.edu
    transport: ssh
    user: simon
    jump_host: login.example.edu

probes:
  nvidia_smi: true
  amdgpu: true
  apple_silicon: true
  procfs: true
  ps: true
  tmux: true
  jupyter: true
  docker: false
  slurm: false

stale_detection:
  min_vram_mib: 1024
  min_age: 2h
  low_cpu_percent: 1.0
  low_gpu_util_percent: 5
  unknown_usage_score_threshold: 0.7
`
