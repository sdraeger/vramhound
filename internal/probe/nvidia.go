package probe

import (
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)

func ParseNvidiaGPUCSV(output string) ([]GPU, error) {
	reader := csv.NewReader(strings.NewReader(output))
	reader.TrimLeadingSpace = true
	var gpus []GPU
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse nvidia-smi gpu csv: %w", err)
		}
		if len(record) == 1 && strings.TrimSpace(record[0]) == "" {
			continue
		}
		if len(record) < 6 {
			return nil, fmt.Errorf("parse nvidia-smi gpu csv: expected 6 fields, got %d", len(record))
		}
		index, err := atoiField(record[0])
		if err != nil {
			return nil, err
		}
		total, err := atoiField(record[3])
		if err != nil {
			return nil, err
		}
		used, err := atoiField(record[4])
		if err != nil {
			return nil, err
		}
		util, err := atofField(record[5])
		if err != nil {
			return nil, err
		}
		gpus = append(gpus, GPU{
			Index:          index,
			UUID:           strings.TrimSpace(record[1]),
			Name:           strings.TrimSpace(record[2]),
			Vendor:         "nvidia",
			MemoryTotalMiB: total,
			MemoryUsedMiB:  used,
			UtilPercent:    util,
		})
	}
	return gpus, nil
}

func ParseNvidiaComputeCSV(output string) ([]GPUProcess, error) {
	reader := csv.NewReader(strings.NewReader(output))
	reader.TrimLeadingSpace = true
	var processes []GPUProcess
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse nvidia-smi process csv: %w", err)
		}
		if len(record) == 1 && strings.TrimSpace(record[0]) == "" {
			continue
		}
		if len(record) < 3 {
			return nil, fmt.Errorf("parse nvidia-smi process csv: expected 3 fields, got %d", len(record))
		}
		pid, err := atoiField(record[0])
		if err != nil {
			return nil, err
		}
		used, err := atoiField(record[2])
		if err != nil {
			return nil, err
		}
		processes = append(processes, GPUProcess{
			PID:         pid,
			GPUUUID:     strings.TrimSpace(record[1]),
			UsedVRAMMiB: used,
			Type:        "C",
		})
	}
	return processes, nil
}

func ParseNvidiaXMLProcesses(output string) ([]GPUProcess, error) {
	var parsed nvidiaSMILog
	if err := xml.Unmarshal([]byte(output), &parsed); err != nil {
		return nil, fmt.Errorf("parse nvidia-smi xml: %w", err)
	}
	var processes []GPUProcess
	for _, gpu := range parsed.GPUs {
		uuid := strings.TrimSpace(gpu.UUID)
		if uuid == "" {
			continue
		}
		for _, process := range gpu.Processes {
			pid, err := atoiField(process.PID)
			if err != nil {
				return nil, err
			}
			if pid <= 0 {
				continue
			}
			used, err := atoiField(process.UsedMemory)
			if err != nil {
				return nil, err
			}
			processes = append(processes, GPUProcess{
				PID:         pid,
				GPUUUID:     uuid,
				UsedVRAMMiB: used,
				Type:        normalizeProcessType(process.Type),
				ProcessName: sanitizeProcessName(process.ProcessName),
			})
		}
	}
	return processes, nil
}

func MergeGPUProcesses(primary, fallback []GPUProcess) []GPUProcess {
	merged := make([]GPUProcess, 0, len(primary)+len(fallback))
	index := map[string]int{}
	add := func(process GPUProcess) {
		key := fmt.Sprintf("%s/%d", process.GPUUUID, process.PID)
		if existingIndex, ok := index[key]; ok {
			existing := &merged[existingIndex]
			if existing.UsedVRAMMiB == 0 {
				existing.UsedVRAMMiB = process.UsedVRAMMiB
			}
			if existing.Type == "" {
				existing.Type = process.Type
			}
			if existing.ProcessName == "" {
				existing.ProcessName = process.ProcessName
			}
			return
		}
		index[key] = len(merged)
		merged = append(merged, process)
	}
	for _, process := range primary {
		add(process)
	}
	for _, process := range fallback {
		add(process)
	}
	return merged
}

func attachGPUProcesses(gpus []GPU, processes []GPUProcess) []GPU {
	for i := range gpus {
		for _, process := range processes {
			if process.GPUUUID == gpus[i].UUID {
				gpus[i].Processes = append(gpus[i].Processes, process)
			}
		}
	}
	return gpus
}

type nvidiaSMILog struct {
	GPUs []nvidiaXMLGPU `xml:"gpu"`
}

type nvidiaXMLGPU struct {
	UUID      string             `xml:"uuid"`
	Processes []nvidiaXMLProcess `xml:"processes>process_info"`
}

type nvidiaXMLProcess struct {
	PID         string `xml:"pid"`
	Type        string `xml:"type"`
	ProcessName string `xml:"process_name"`
	UsedMemory  string `xml:"used_memory"`
}

func normalizeProcessType(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	switch value {
	case "C", "G", "C+G", "M":
		return value
	case "COMPUTE":
		return "C"
	case "GRAPHICS":
		return "G"
	default:
		return value
	}
}

func sanitizeProcessName(value string) string {
	fields := strings.Fields(strings.TrimSpace(value))
	if len(fields) == 0 {
		return ""
	}
	return filepath.Base(fields[0])
}

func atoiField(value string) (int, error) {
	value = strings.TrimSpace(strings.TrimSuffix(value, " MiB"))
	if value == "" || strings.EqualFold(value, "[Not Supported]") || strings.EqualFold(value, "N/A") {
		return 0, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("parse integer field %q: %w", value, err)
	}
	return parsed, nil
}

func atofField(value string) (float64, error) {
	value = strings.TrimSpace(strings.TrimSuffix(value, " %"))
	if value == "" || strings.EqualFold(value, "[Not Supported]") {
		return 0, nil
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, fmt.Errorf("parse float field %q: %w", value, err)
	}
	return parsed, nil
}
