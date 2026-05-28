package probe

import (
	"os"
	"testing"
)

func TestParseAMDGPUOutput(t *testing.T) {
	data, err := os.ReadFile("../../testdata/amdgpu.txt")
	if err != nil {
		t.Fatal(err)
	}
	gpus, processes, err := ParseAMDGPUOutput(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(gpus) != 1 {
		t.Fatalf("len(gpus) = %d", len(gpus))
	}
	if gpus[0].Vendor != "amd" || gpus[0].MemoryUsedMiB != 4096 || gpus[0].UtilPercent != 12 {
		t.Fatalf("unexpected GPU: %+v", gpus[0])
	}
	if len(processes) != 1 {
		t.Fatalf("len(processes) = %d", len(processes))
	}
	if processes[0].PID != 45678 || processes[0].Type != "DRM" {
		t.Fatalf("unexpected process: %+v", processes[0])
	}
}
