package predict

import (
	"testing"
	"time"

	"vramhound/internal/model"
)

func TestForecastSmoothing(t *testing.T) {
	m := model.NewUserModel("alice")
	start := time.Date(2026, 5, 28, 14, 0, 0, 0, time.UTC)
	m.Update(model.UserSample{User: "alice", Timestamp: start, UsedVRAMMiB: 1000, TotalVRAMMiB: 2000, Status: "active"})
	forecast := ForUser(*m, start, 1)
	if len(forecast.Hours) != 1 {
		t.Fatalf("hours = %d", len(forecast.Hours))
	}
	if forecast.Hours[0].PActive <= 0 || forecast.Hours[0].PActive >= 1 {
		t.Fatalf("p_active = %f", forecast.Hours[0].PActive)
	}
	if forecast.Hours[0].ExpectedVRAMMiB == 0 {
		t.Fatal("expected VRAM should be non-zero")
	}
}
