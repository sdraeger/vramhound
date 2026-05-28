package probe

import "testing"

func TestTmuxNoServer(t *testing.T) {
	cases := []string{
		"no server running on /tmp/tmux-1000/default",
		"failed to connect to server",
		"no sessions",
	}
	for _, stderr := range cases {
		if !TmuxNoServer(stderr) {
			t.Fatalf("expected tmux no-server detection for %q", stderr)
		}
	}
	if TmuxNoServer("command not found") {
		t.Fatal("command-not-found should remain unavailable")
	}
}
