package probe

import (
	"fmt"
	"strconv"
	"strings"

	"vramhound/internal/privacy"
)

func TmuxCommand() []string {
	return []string{"sh", "-lc", `command -v tmux >/dev/null 2>&1 || exit 0
tmux list-panes -a -F '#{session_name}	#{window_name}	#{pane_pid}	#{pane_current_command}	#{pane_current_path}' 2>/dev/null || true`}
}

func ParseTmuxPanes(output string, logFull bool) ([]Session, error) {
	var sessions []Session
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 4 {
			return nil, fmt.Errorf("parse tmux line %q: expected at least 4 tab-separated fields", line)
		}
		pid, err := strconv.Atoi(fields[2])
		if err != nil {
			return nil, fmt.Errorf("parse tmux pane pid in %q: %w", line, err)
		}
		path := ""
		if logFull && len(fields) > 4 {
			path = fields[4]
		}
		name := fields[0]
		if fields[1] != "" {
			name = fields[0] + ":" + fields[1]
		}
		sessions = append(sessions, Session{
			Type:    "tmux",
			Name:    name,
			PID:     pid,
			Command: privacy.CommandShown(fields[3], logFull),
			Path:    path,
		})
	}
	return sessions, nil
}

func TmuxNoServer(stderr string) bool {
	text := strings.ToLower(stderr)
	return strings.Contains(text, "no server running") ||
		strings.Contains(text, "failed to connect to server") ||
		strings.Contains(text, "no sessions")
}
