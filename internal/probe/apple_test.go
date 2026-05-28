package probe

import (
	"os"
	"testing"
)

func TestParseAppleSiliconOutput(t *testing.T) {
	data, err := os.ReadFile("../../testdata/apple_displays.json")
	if err != nil {
		t.Fatal(err)
	}
	gpus, err := ParseAppleSiliconOutput(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(gpus) != 1 {
		t.Fatalf("len(gpus) = %d", len(gpus))
	}
	if gpus[0].Vendor != "apple" || gpus[0].Name != "Apple M2 Max" || gpus[0].MemoryTotalMiB != 65536 {
		t.Fatalf("unexpected GPU: %+v", gpus[0])
	}
}
