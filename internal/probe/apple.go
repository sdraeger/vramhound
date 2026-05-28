package probe

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func AppleSiliconCommand() []string {
	return []string{"sh", "-lc", `if [ "$(uname -s 2>/dev/null)" = "Darwin" ] && command -v system_profiler >/dev/null 2>&1; then system_profiler SPDisplaysDataType -json; fi`}
}

func ParseAppleSiliconOutput(output string) ([]GPU, error) {
	output = strings.TrimSpace(output)
	if output == "" {
		return nil, nil
	}
	var payload appleProfilerPayload
	if err := json.Unmarshal([]byte(output), &payload); err != nil {
		return nil, fmt.Errorf("parse system_profiler displays json: %w", err)
	}
	gpus := make([]GPU, 0, len(payload.Displays))
	for index, display := range payload.Displays {
		name := firstNonEmpty(display.Model, display.Name, "Apple GPU")
		total := parseAppleMemoryMiB(firstNonEmpty(display.VRAM, display.SharedVRAM))
		gpus = append(gpus, GPU{
			Index:          index,
			UUID:           fmt.Sprintf("APPLE-%d", index),
			Name:           name,
			Vendor:         "apple",
			MemoryTotalMiB: total,
			MemoryUsedMiB:  0,
			UtilPercent:    0,
		})
	}
	return gpus, nil
}

type appleProfilerPayload struct {
	Displays []appleDisplay `json:"SPDisplaysDataType"`
}

type appleDisplay struct {
	Name       string `json:"_name"`
	Model      string `json:"sppci_model"`
	VRAM       string `json:"spdisplays_vram"`
	SharedVRAM string `json:"spdisplays_vram_shared"`
}

func parseAppleMemoryMiB(value string) int {
	fields := strings.Fields(strings.ReplaceAll(value, ",", ""))
	if len(fields) == 0 {
		return 0
	}
	amount, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	unit := "mb"
	if len(fields) > 1 {
		unit = strings.ToLower(fields[1])
	}
	switch {
	case strings.HasPrefix(unit, "gb"):
		return int(amount*1024 + 0.5)
	case strings.HasPrefix(unit, "kb"):
		return int(amount/1024 + 0.5)
	default:
		return int(amount + 0.5)
	}
}
