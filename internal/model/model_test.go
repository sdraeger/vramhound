package model

import (
	"testing"
	"time"
)

func TestUserModelUpdate(t *testing.T) {
	m := NewUserModel("alice")
	now := time.Date(2026, 5, 28, 14, 0, 0, 0, time.UTC)
	m.Update(UserSample{User: "alice", Timestamp: now, UsedVRAMMiB: 24000, TotalVRAMMiB: 48000, Status: "active"})
	if m.Samples != 1 {
		t.Fatalf("samples = %d", m.Samples)
	}
	if m.IntensityStats.Mean != 0.5 {
		t.Fatalf("intensity mean = %f", m.IntensityStats.Mean)
	}
	if p, ok := m.ActiveProbabilityAt(now); !ok || p <= 0.5 {
		t.Fatalf("p_active = %f ok=%v", p, ok)
	}
}
