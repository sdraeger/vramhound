package probe

import (
	"os"
	"testing"
)

func TestParsePSOutputSanitizesCommand(t *testing.T) {
	data, err := os.ReadFile("../../testdata/ps.txt")
	if err != nil {
		t.Fatal(err)
	}
	processes, err := ParsePSOutput(string(data), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(processes) != 2 {
		t.Fatalf("len(processes) = %d", len(processes))
	}
	if processes[0].Command != "python" {
		t.Fatalf("command = %q", processes[0].Command)
	}
	if processes[0].CommandShown != "python" {
		t.Fatalf("shown command = %q", processes[0].CommandShown)
	}
	if processes[0].RSSMiB != 1024 {
		t.Fatalf("rss = %d", processes[0].RSSMiB)
	}
}

func TestProcessAncestryEnrichment(t *testing.T) {
	psData, err := os.ReadFile("../../testdata/ps.txt")
	if err != nil {
		t.Fatal(err)
	}
	rowData, err := os.ReadFile("../../testdata/process_rows.txt")
	if err != nil {
		t.Fatal(err)
	}
	processes, err := ParsePSOutput(string(psData), false)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := ParseProcessRows(string(rowData))
	if err != nil {
		t.Fatal(err)
	}
	panes := []Session{{Type: "tmux", Name: "sess:win", PID: 2000}}
	enriched, sessions := EnrichProcesses(processes, rows, panes, nil)
	if enriched[0].OrphanCandidate != true {
		t.Fatalf("expected first process to be orphan candidate: %+v", enriched[0])
	}
	if enriched[1].SessionType != "tmux" {
		t.Fatalf("expected tmux attribution: %+v", enriched[1])
	}
	if len(sessions) != 1 {
		t.Fatalf("sessions = %d", len(sessions))
	}
}
