package probe

import (
	"strings"
	"testing"
)

func TestTmuxCommandIsBestEffort(t *testing.T) {
	cmd := TmuxCommand()
	if len(cmd) != 3 || cmd[0] != "sh" || cmd[1] != "-lc" {
		t.Fatalf("unexpected tmux command: %#v", cmd)
	}
	if !strings.Contains(cmd[2], "command -v tmux") || !strings.Contains(cmd[2], "|| true") {
		t.Fatalf("tmux command should be optional and non-fatal: %q", cmd[2])
	}
}
