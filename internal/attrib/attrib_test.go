package attrib

import (
	"testing"

	"vramhound/internal/config"
	"vramhound/internal/probe"
)

func TestBuildClaimsClassifiesUnknowinglyHolding(t *testing.T) {
	cfg := config.Default()
	cfg.StaleDetection.UnknownUsageScoreThreshold = 0.7
	snapshot := probe.Snapshot{
		Nodes: []probe.NodeSnapshot{{
			Name:         "local",
			Capabilities: map[string]probe.Capability{},
			GPUs: []probe.GPU{{
				Index:          0,
				UUID:           "GPU-1",
				Name:           "A40",
				MemoryTotalMiB: 45634,
				UtilPercent:    0,
				Processes:      []probe.GPUProcess{{PID: 123, GPUUUID: "GPU-1", UsedVRAMMiB: 20000}},
			}},
			Processes: []probe.Process{{
				PID:             123,
				PPID:            1,
				User:            "alice",
				AgeSeconds:      8 * 3600,
				CPUPercent:      0.1,
				TTY:             "?",
				Command:         "python",
				CommandShown:    "python",
				OrphanCandidate: true,
			}},
		}},
	}
	claims := BuildClaims(snapshot, cfg, nil)
	if len(claims) != 1 {
		t.Fatalf("claims = %d", len(claims))
	}
	if claims[0].Status != StatusProbablyUsingGPUUnknowingly {
		t.Fatalf("status = %s, reasons = %#v", claims[0].Status, claims[0].Reasons)
	}
}
