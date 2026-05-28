package store

import (
	"os"
	"strings"
	"testing"
	"time"

	"vramhound/internal/model"
	"vramhound/internal/probe"
)

func TestSaveLoadModelsAndSnapshot(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	models := map[string]*model.UserModel{"alice": model.NewUserModel("alice")}
	models["alice"].Update(model.UserSample{User: "alice", Timestamp: time.Now(), UsedVRAMMiB: 1, TotalVRAMMiB: 2})
	if err := st.SaveModels(models); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.LoadModels()
	if err != nil {
		t.Fatal(err)
	}
	if loaded["alice"] == nil || loaded["alice"].Samples != 1 {
		t.Fatalf("loaded model = %+v", loaded["alice"])
	}
	snapshot := probe.Snapshot{Timestamp: time.Now(), Nodes: []probe.NodeSnapshot{{Name: "local"}}}
	if err := st.SaveSnapshot(snapshot); err != nil {
		t.Fatal(err)
	}
	loadedSnapshot, err := st.LoadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(loadedSnapshot.Nodes) != 1 {
		t.Fatalf("loaded snapshot nodes = %d", len(loadedSnapshot.Nodes))
	}
}

func TestPruneActivity(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 5, 28, 0, 0, 0, 0, time.UTC)
	records := []ActivityRecord{
		{Timestamp: now.Add(-48 * time.Hour), User: "old"},
		{Timestamp: now.Add(-1 * time.Hour), User: "new"},
	}
	if err := st.AppendActivity(records); err != nil {
		t.Fatal(err)
	}
	if err := st.PruneActivity(1, now); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(st.ActivityPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"user":"old"`) || !strings.Contains(string(data), `"user":"new"`) {
		t.Fatalf("unexpected pruned log: %s", data)
	}
}
