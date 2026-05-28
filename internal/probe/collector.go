package probe

import (
	"context"
	"fmt"
	"sync"
	"time"

	"vramhound/internal/config"
	"vramhound/internal/transport"
)

func Scan(ctx context.Context, cfg config.Config) Snapshot {
	snapshot := Snapshot{Timestamp: time.Now()}
	parallel := cfg.Polling.MaxParallelNodes
	if parallel <= 0 {
		parallel = 1
	}
	sem := make(chan struct{}, parallel)
	type result struct {
		node NodeSnapshot
	}
	out := make(chan result, len(cfg.Nodes))
	var wg sync.WaitGroup
	for _, node := range cfg.Nodes {
		node := node
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			nodeCtx, cancel := context.WithTimeout(ctx, cfg.Polling.Timeout.Duration)
			defer cancel()
			tr, err := transport.New(node.Transport)
			if err != nil {
				out <- result{node: NodeSnapshot{
					Name: node.Name,
					Host: node.Host,
					Capabilities: map[string]Capability{
						"transport": {Available: false, Message: err.Error()},
					},
					Warnings: []Warning{{Node: node.Name, Probe: "transport", Message: err.Error()}},
				}}
				return
			}
			out <- result{node: CollectNode(nodeCtx, cfg, node, tr)}
		}()
	}
	wg.Wait()
	close(out)
	for item := range out {
		snapshot.Nodes = append(snapshot.Nodes, item.node)
		snapshot.Warnings = append(snapshot.Warnings, item.node.Warnings...)
	}
	return snapshot
}

func CollectNode(ctx context.Context, cfg config.Config, node config.Node, tr transport.Transport) NodeSnapshot {
	ns := NodeSnapshot{
		Name:         node.Name,
		Host:         node.Host,
		Capabilities: map[string]Capability{},
	}
	var gpuProcesses []GPUProcess
	if cfg.Probes.NvidiaSMI {
		gpus, processes, warnings := collectNvidia(ctx, node, tr)
		ns.GPUs = append(ns.GPUs, gpus...)
		gpuProcesses = append(gpuProcesses, processes...)
		ns.Warnings = append(ns.Warnings, warnings...)
		ns.Capabilities["nvidia_smi"] = Capability{Available: len(gpus) > 0, Message: capabilityMessage(warnings)}
	}
	if cfg.Probes.AMDGPU {
		gpus, processes, warnings := collectAMDGPU(ctx, node, tr)
		ns.GPUs = append(ns.GPUs, gpus...)
		gpuProcesses = append(gpuProcesses, processes...)
		ns.Warnings = append(ns.Warnings, warnings...)
		if len(gpus) > 0 || len(warnings) > 0 {
			ns.Capabilities["amdgpu"] = Capability{Available: len(gpus) > 0, Message: capabilityMessage(warnings)}
		}
	}
	if cfg.Probes.AppleSilicon {
		gpus, warnings := collectAppleSilicon(ctx, node, tr)
		ns.GPUs = append(ns.GPUs, gpus...)
		ns.Warnings = append(ns.Warnings, warnings...)
		if len(gpus) > 0 || len(warnings) > 0 {
			ns.Capabilities["apple_silicon"] = Capability{Available: len(gpus) > 0, Message: capabilityMessage(warnings)}
		}
	}
	pids := gpuPIDs(gpuProcesses)
	var rows map[int]ProcessRow
	if (cfg.Probes.Procfs || cfg.Probes.PS || cfg.Probes.Tmux || cfg.Probes.Jupyter) && len(pids) > 0 {
		result, err := tr.Run(ctx, node, PSAllCommand())
		if err != nil {
			ns.Warnings = append(ns.Warnings, Warning{Node: node.Name, Probe: "ps", Message: fmt.Sprintf("process ancestry unavailable: %v", err)})
			ns.Capabilities["process_ancestry"] = Capability{Available: false, Message: result.Stderr}
		} else {
			parsed, err := ParseProcessRows(result.Stdout)
			if err != nil {
				ns.Warnings = append(ns.Warnings, Warning{Node: node.Name, Probe: "ps", Message: err.Error()})
				ns.Capabilities["process_ancestry"] = Capability{Available: false, Message: err.Error()}
			} else {
				rows = parsed
				ns.Capabilities["process_ancestry"] = Capability{Available: true}
			}
		}
	}
	if cfg.Probes.PS && len(pids) > 0 {
		result, err := tr.Run(ctx, node, PSCommandForPIDs(pids))
		if err != nil {
			ns.Warnings = append(ns.Warnings, Warning{Node: node.Name, Probe: "ps", Message: fmt.Sprintf("process details unavailable: %v", err)})
			ns.Capabilities["ps"] = Capability{Available: false, Message: result.Stderr}
		} else {
			processes, err := ParsePSOutput(result.Stdout, cfg.Privacy.LogFullCommands)
			if err != nil {
				ns.Warnings = append(ns.Warnings, Warning{Node: node.Name, Probe: "ps", Message: err.Error()})
				ns.Capabilities["ps"] = Capability{Available: false, Message: err.Error()}
			} else {
				ns.Processes = processes
				ns.Capabilities["ps"] = Capability{Available: true}
			}
		}
	}
	var tmuxPanes []Session
	if cfg.Probes.Tmux {
		result, err := tr.Run(ctx, node, TmuxCommand())
		if err != nil {
			if TmuxNoServer(result.Stderr) {
				ns.Capabilities["tmux"] = Capability{Available: true, Message: "no tmux sessions"}
			} else {
				ns.Warnings = append(ns.Warnings, Warning{Node: node.Name, Probe: "tmux", Message: "tmux unavailable or inaccessible"})
				ns.Capabilities["tmux"] = Capability{Available: false, Message: result.Stderr}
			}
		} else {
			panes, err := ParseTmuxPanes(result.Stdout, cfg.Privacy.LogFullCommands)
			if err != nil {
				ns.Warnings = append(ns.Warnings, Warning{Node: node.Name, Probe: "tmux", Message: err.Error()})
				ns.Capabilities["tmux"] = Capability{Available: false, Message: err.Error()}
			} else {
				tmuxPanes = panes
				ns.Capabilities["tmux"] = Capability{Available: true}
			}
		}
	}
	var kernels []string
	if cfg.Probes.Jupyter {
		result, err := tr.Run(ctx, node, JupyterRuntimeCommand())
		if err != nil {
			ns.Warnings = append(ns.Warnings, Warning{Node: node.Name, Probe: "jupyter", Message: "jupyter runtime scan unavailable"})
			ns.Capabilities["jupyter"] = Capability{Available: false, Message: result.Stderr}
		} else {
			kernels = ParseJupyterKernels(result.Stdout)
			ns.Capabilities["jupyter"] = Capability{Available: true}
		}
	}
	if len(ns.Processes) > 0 && rows != nil {
		var sessions []Session
		ns.Processes, sessions = EnrichProcesses(ns.Processes, rows, tmuxPanes, kernels)
		ns.Sessions = append(ns.Sessions, sessions...)
	}
	if cfg.Probes.Docker {
		ns.Capabilities["docker"] = Capability{Available: false, Message: "docker probe is capability-gated and limited in v1"}
	}
	if cfg.Probes.Slurm {
		ns.Capabilities["slurm"] = Capability{Available: false, Message: "slurm probe is capability-gated and limited in v1"}
	}
	return ns
}

func collectNvidia(ctx context.Context, node config.Node, tr transport.Transport) ([]GPU, []GPUProcess, []Warning) {
	var warnings []Warning
	if _, err := tr.Run(ctx, node, []string{"sh", "-lc", "command -v nvidia-smi >/dev/null 2>&1"}); err != nil {
		return nil, nil, nil
	}
	gpuResult, err := tr.Run(ctx, node, []string{"nvidia-smi", "--query-gpu=index,uuid,name,memory.total,memory.used,utilization.gpu", "--format=csv,noheader,nounits"})
	if err != nil {
		return nil, nil, []Warning{{Node: node.Name, Probe: "nvidia_smi", Message: fmt.Sprintf("gpu query unavailable: %v", err)}}
	}
	gpus, err := ParseNvidiaGPUCSV(gpuResult.Stdout)
	if err != nil {
		warnings = append(warnings, Warning{Node: node.Name, Probe: "nvidia_smi", Message: err.Error()})
	}
	processResult, err := tr.Run(ctx, node, []string{"nvidia-smi", "--query-compute-apps=pid,gpu_uuid,used_memory", "--format=csv,noheader,nounits"})
	var computeProcesses []GPUProcess
	if err != nil {
		warnings = append(warnings, Warning{Node: node.Name, Probe: "nvidia_smi", Message: "compute process query unavailable"})
	} else if processes, err := ParseNvidiaComputeCSV(processResult.Stdout); err != nil {
		warnings = append(warnings, Warning{Node: node.Name, Probe: "nvidia_smi", Message: err.Error()})
	} else {
		computeProcesses = processes
	}
	xmlResult, err := tr.Run(ctx, node, []string{"nvidia-smi", "-q", "-x"})
	var xmlProcesses []GPUProcess
	if err != nil {
		warnings = append(warnings, Warning{Node: node.Name, Probe: "nvidia_smi", Message: "xml process query unavailable; graphics processes may be missed"})
	} else if processes, err := ParseNvidiaXMLProcesses(xmlResult.Stdout); err != nil {
		warnings = append(warnings, Warning{Node: node.Name, Probe: "nvidia_smi", Message: err.Error()})
	} else {
		xmlProcesses = processes
	}
	processes := MergeGPUProcesses(xmlProcesses, computeProcesses)
	gpus = attachGPUProcesses(gpus, processes)
	return gpus, processes, warnings
}

func collectAMDGPU(ctx context.Context, node config.Node, tr transport.Transport) ([]GPU, []GPUProcess, []Warning) {
	result, err := tr.Run(ctx, node, AMDGPUCommand())
	if err != nil {
		return nil, nil, []Warning{{Node: node.Name, Probe: "amdgpu", Message: fmt.Sprintf("amdgpu probe unavailable: %v", err)}}
	}
	gpus, processes, err := ParseAMDGPUOutput(result.Stdout)
	if err != nil {
		return nil, nil, []Warning{{Node: node.Name, Probe: "amdgpu", Message: err.Error()}}
	}
	gpus = attachGPUProcesses(gpus, processes)
	return gpus, processes, nil
}

func collectAppleSilicon(ctx context.Context, node config.Node, tr transport.Transport) ([]GPU, []Warning) {
	result, err := tr.Run(ctx, node, AppleSiliconCommand())
	if err != nil {
		return nil, []Warning{{Node: node.Name, Probe: "apple_silicon", Message: fmt.Sprintf("apple silicon probe unavailable: %v", err)}}
	}
	gpus, err := ParseAppleSiliconOutput(result.Stdout)
	if err != nil {
		return nil, []Warning{{Node: node.Name, Probe: "apple_silicon", Message: err.Error()}}
	}
	return gpus, nil
}

func gpuPIDs(processes []GPUProcess) []int {
	pids := make([]int, 0, len(processes))
	for _, process := range processes {
		pids = append(pids, process.PID)
	}
	return pids
}

func capabilityMessage(warnings []Warning) string {
	if len(warnings) == 0 {
		return ""
	}
	return warnings[0].Message
}
