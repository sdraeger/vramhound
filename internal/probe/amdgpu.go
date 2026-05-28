package probe

import (
	"fmt"
	"strconv"
	"strings"
)

func AMDGPUCommand() []string {
	return []string{"sh", "-lc", amdGPUScript}
}

func ParseAMDGPUOutput(output string) ([]GPU, []GPUProcess, error) {
	var gpus []GPU
	var processes []GPUProcess
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		switch fields[0] {
		case "GPU":
			if len(fields) < 8 {
				return nil, nil, fmt.Errorf("parse amdgpu gpu line %q: expected 8 fields", line)
			}
			index, err := strconv.Atoi(fields[1])
			if err != nil {
				return nil, nil, fmt.Errorf("parse amdgpu index %q: %w", fields[1], err)
			}
			total, err := strconv.Atoi(fields[4])
			if err != nil {
				return nil, nil, fmt.Errorf("parse amdgpu total memory %q: %w", fields[4], err)
			}
			used, err := strconv.Atoi(fields[5])
			if err != nil {
				return nil, nil, fmt.Errorf("parse amdgpu used memory %q: %w", fields[5], err)
			}
			util, err := strconv.ParseFloat(fields[6], 64)
			if err != nil {
				return nil, nil, fmt.Errorf("parse amdgpu utilization %q: %w", fields[6], err)
			}
			name := strings.TrimSpace(fields[3])
			if name == "" {
				name = "AMD GPU"
			}
			gpus = append(gpus, GPU{
				Index:          index,
				UUID:           strings.TrimSpace(fields[2]),
				Name:           name,
				Vendor:         "amd",
				MemoryTotalMiB: total,
				MemoryUsedMiB:  used,
				UtilPercent:    util,
			})
		case "PROCESS":
			if len(fields) < 6 {
				return nil, nil, fmt.Errorf("parse amdgpu process line %q: expected 6 fields", line)
			}
			pid, err := strconv.Atoi(fields[2])
			if err != nil {
				return nil, nil, fmt.Errorf("parse amdgpu pid %q: %w", fields[2], err)
			}
			used, err := strconv.Atoi(fields[3])
			if err != nil {
				return nil, nil, fmt.Errorf("parse amdgpu process memory %q: %w", fields[3], err)
			}
			processes = append(processes, GPUProcess{
				GPUUUID:     strings.TrimSpace(fields[1]),
				PID:         pid,
				UsedVRAMMiB: used,
				Type:        firstNonEmpty(strings.TrimSpace(fields[4]), "DRM"),
				ProcessName: strings.TrimSpace(fields[5]),
			})
		default:
			return nil, nil, fmt.Errorf("parse amdgpu line %q: unknown record type %q", line, fields[0])
		}
	}
	return gpus, dedupeGPUProcesses(processes), nil
}

func dedupeGPUProcesses(processes []GPUProcess) []GPUProcess {
	merged := make([]GPUProcess, 0, len(processes))
	seen := map[string]int{}
	for _, process := range processes {
		key := fmt.Sprintf("%s/%d", process.GPUUUID, process.PID)
		if index, ok := seen[key]; ok {
			if merged[index].UsedVRAMMiB == 0 {
				merged[index].UsedVRAMMiB = process.UsedVRAMMiB
			}
			continue
		}
		seen[key] = len(merged)
		merged = append(merged, process)
	}
	return merged
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

const amdGPUScript = `
idx=0
for card in /sys/class/drm/card[0-9]*; do
  [ -e "$card/device/vendor" ] || continue
  vendor=$(cat "$card/device/vendor" 2>/dev/null || true)
  [ "$vendor" = "0x1002" ] || continue
  dev=$(basename "$card")
  pci=$(basename "$(readlink -f "$card/device" 2>/dev/null || echo "$dev")")
  uuid="AMDGPU-${pci:-$dev}"
  name=$(cat "$card/device/product_name" 2>/dev/null || true)
  if [ -z "$name" ] && [ -r "$card/device/uevent" ]; then
    name=$(sed -n 's/^DRIVER=//p' "$card/device/uevent" | head -n 1)
  fi
  [ -n "$name" ] || name="AMD GPU"
  total=$(cat "$card/device/mem_info_vram_total" 2>/dev/null || echo 0)
  used=$(cat "$card/device/mem_info_vram_used" 2>/dev/null || echo 0)
  util=$(cat "$card/device/gpu_busy_percent" 2>/dev/null || echo 0)
  total_mib=$(( (total + 1048575) / 1048576 ))
  used_mib=$(( (used + 1048575) / 1048576 ))
  render=""
  for render_path in "$card/device/drm"/renderD*; do
    [ -e "$render_path" ] || continue
    render="/dev/dri/$(basename "$render_path")"
    break
  done
  printf 'GPU\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$idx" "$uuid" "$name" "$total_mib" "$used_mib" "$util" "$render"
  if [ -n "$render" ] && command -v fuser >/dev/null 2>&1; then
    for pid in $(fuser "$render" 2>/dev/null || true); do
      case "$pid" in
        ''|*[!0-9]*) continue ;;
      esac
      printf 'PROCESS\t%s\t%s\t0\tDRM\t%s\n' "$uuid" "$pid" "$render"
    done
  fi
  idx=$((idx + 1))
done
`
