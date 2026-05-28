package probe

import (
	"strings"
)

func JupyterRuntimeCommand() []string {
	return []string{"sh", "-lc", `for d in "$JUPYTER_RUNTIME_DIR" "$HOME/.local/share/jupyter/runtime"; do [ -n "$d" ] && [ -d "$d" ] && find "$d" -maxdepth 1 -name 'kernel-*.json' -exec basename {} \; 2>/dev/null; done; true`}
}

func ParseJupyterKernels(output string) []string {
	var kernels []string
	seen := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		id := strings.TrimPrefix(line, "kernel-")
		id = strings.TrimSuffix(id, ".json")
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		kernels = append(kernels, id)
	}
	return kernels
}
