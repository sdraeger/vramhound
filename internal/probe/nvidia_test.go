package probe

import (
	"os"
	"testing"
)

func TestParseNvidiaGPUCSV(t *testing.T) {
	data, err := os.ReadFile("../../testdata/nvidia_gpus.csv")
	if err != nil {
		t.Fatal(err)
	}
	gpus, err := ParseNvidiaGPUCSV(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(gpus) != 2 {
		t.Fatalf("len(gpus) = %d", len(gpus))
	}
	if gpus[0].UUID != "GPU-aaaa" || gpus[0].MemoryUsedMiB != 43123 || gpus[0].UtilPercent != 2 {
		t.Fatalf("unexpected first GPU: %+v", gpus[0])
	}
}

func TestParseNvidiaComputeCSV(t *testing.T) {
	data, err := os.ReadFile("../../testdata/nvidia_processes.csv")
	if err != nil {
		t.Fatal(err)
	}
	processes, err := ParseNvidiaComputeCSV(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(processes) != 2 {
		t.Fatalf("len(processes) = %d", len(processes))
	}
	if processes[0].PID != 12345 || processes[0].UsedVRAMMiB != 36600 {
		t.Fatalf("unexpected process: %+v", processes[0])
	}
	if processes[0].Type != "C" {
		t.Fatalf("process type = %q", processes[0].Type)
	}
}

func TestParseNvidiaXMLProcessesIncludesGraphics(t *testing.T) {
	data, err := os.ReadFile("../../testdata/nvidia_xml_processes.xml")
	if err != nil {
		t.Fatal(err)
	}
	processes, err := ParseNvidiaXMLProcesses(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(processes) != 2 {
		t.Fatalf("len(processes) = %d", len(processes))
	}
	if processes[0].PID != 34567 || processes[0].Type != "G" || processes[0].UsedVRAMMiB != 117 {
		t.Fatalf("unexpected graphics process: %+v", processes[0])
	}
	if processes[0].ProcessName != "Xorg" {
		t.Fatalf("process name was not sanitized: %q", processes[0].ProcessName)
	}
}

func TestMergeGPUProcessesPrefersXMLType(t *testing.T) {
	merged := MergeGPUProcesses(
		[]GPUProcess{{PID: 34567, GPUUUID: "GPU-aaaa", UsedVRAMMiB: 117, Type: "G"}},
		[]GPUProcess{{PID: 34567, GPUUUID: "GPU-aaaa", UsedVRAMMiB: 0, Type: "C"}},
	)
	if len(merged) != 1 {
		t.Fatalf("len(merged) = %d", len(merged))
	}
	if merged[0].Type != "G" {
		t.Fatalf("merged type = %q", merged[0].Type)
	}
}
