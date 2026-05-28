package tui

import (
	"strings"
	"testing"
	"time"

	"vramhound/internal/attrib"
	"vramhound/internal/probe"
)

func TestClaimTableUsesCompactLayoutForNarrowTerminals(t *testing.T) {
	m := model{
		width: 80,
		claims: []attrib.ResourceClaim{
			{
				Node:           "local",
				GPUIndex:       0,
				GPUTotalMiB:    46068,
				PID:            2451901,
				User:           "sfdraeger",
				UsedVRAMMiB:    380,
				GPUProcessType: "C",
				ProcessCommand: "python3",
				SessionType:    "ssh",
				SessionName:    "sshd",
				Status:         attrib.StatusActive,
			},
			{
				Node:           "local",
				GPUIndex:       1,
				GPUTotalMiB:    46068,
				PID:            2085473,
				User:           "falgham+",
				UsedVRAMMiB:    104,
				GPUProcessType: "G",
				ProcessCommand: "matlabwindowhelper",
				SessionType:    "shell",
				SessionName:    "pts/2",
				Status:         attrib.StatusActive,
			},
		},
	}
	output := m.claimTable()
	if strings.Contains(output, "NODE") {
		t.Fatalf("expected compact layout, got table:\n%s", output)
	}
	assertVisibleLineWidth(t, output, 80)
}

func TestFooterHidesFastScanStatusBeforeReveal(t *testing.T) {
	m := model{
		interval:       time.Second,
		scanning:       true,
		showScanStatus: false,
	}
	footer := stripANSI(m.footer())
	if strings.Contains(footer, "scanning") || strings.Contains(footer, "updating") {
		t.Fatalf("fast scan status should stay quiet before reveal: %q", footer)
	}
}

func TestFooterShowsAnimatedScanStatusAfterReveal(t *testing.T) {
	m := model{
		interval:       time.Second,
		scanning:       true,
		showScanStatus: true,
		scanStarted:    time.Now().Add(-time.Second),
		spinnerIndex:   2,
	}
	footer := stripANSI(m.footer())
	if !strings.Contains(footer, "| scanning") {
		t.Fatalf("expected animated scan status, got %q", footer)
	}
}

func TestClaimTableRespectsWideTerminalWidth(t *testing.T) {
	m := model{
		width: 120,
		claims: []attrib.ResourceClaim{{
			Node:           "local",
			GPUIndex:       1,
			GPUTotalMiB:    46068,
			PID:            2085473,
			User:           "falgham+",
			UsedVRAMMiB:    104,
			GPUProcessType: "G",
			ProcessCommand: "matlabwindowhelper",
			SessionType:    "shell",
			SessionName:    "pts/2",
			Status:         attrib.StatusActive,
		}},
	}
	output := m.claimTable()
	if !strings.Contains(output, "NODE") {
		t.Fatalf("expected wide table, got:\n%s", output)
	}
	assertVisibleLineWidth(t, output, 120)
}

func TestNodeInventoryShowsIdleNodes(t *testing.T) {
	m := model{
		width: 100,
		snapshot: probe.Snapshot{Nodes: []probe.NodeSnapshot{
			{
				Name: "duckee",
				GPUs: []probe.GPU{{
					Index:          0,
					MemoryTotalMiB: 46068,
					MemoryUsedMiB:  0,
				}},
			},
			{
				Name: "node34",
				GPUs: []probe.GPU{{
					Index:          0,
					MemoryTotalMiB: 46068,
					MemoryUsedMiB:  22000,
				}},
			},
			{
				Name:     "bluth",
				Warnings: []probe.Warning{{Probe: "nvidia_smi", Message: "missing"}},
			},
		}},
		claims: []attrib.ResourceClaim{{Node: "node34"}},
	}
	output := m.nodeInventory()
	for _, name := range []string{"bluth", "duckee", "node34"} {
		if !strings.Contains(output, name) {
			t.Fatalf("node inventory missing %s:\n%s", name, output)
		}
	}
	if !strings.Contains(output, "warn") {
		t.Fatalf("expected warning status:\n%s", output)
	}
	assertVisibleLineWidth(t, output, 100)
}

func TestNodeInventoryUsesCompactLayoutForNarrowTerminals(t *testing.T) {
	m := model{
		width: 50,
		snapshot: probe.Snapshot{Nodes: []probe.NodeSnapshot{{
			Name: "duckee",
			GPUs: []probe.GPU{{MemoryTotalMiB: 46068}},
		}}},
	}
	output := m.nodeInventory()
	if strings.Contains(output, "NODE") {
		t.Fatalf("expected compact node inventory, got table:\n%s", output)
	}
	assertVisibleLineWidth(t, output, 50)
}

func assertVisibleLineWidth(t *testing.T, output string, maxWidth int) {
	t.Helper()
	for _, line := range strings.Split(strings.TrimRight(output, "\n"), "\n") {
		width := len([]rune(stripANSI(line)))
		if width > maxWidth {
			t.Fatalf("line width %d exceeds %d:\n%s", width, maxWidth, line)
		}
	}
}
