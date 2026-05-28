package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"vramhound/internal/attrib"
	"vramhound/internal/model"
	"vramhound/internal/privacy"
	"vramhound/internal/probe"
)

type Store struct {
	Dir string
}

type ActivityRecord struct {
	Timestamp    time.Time `json:"timestamp"`
	User         string    `json:"user"`
	Node         string    `json:"node"`
	GPUIndex     int       `json:"gpu_index"`
	GPUUUID      string    `json:"gpu_uuid"`
	UsedVRAMMiB  int       `json:"used_vram_mib"`
	Status       string    `json:"status"`
	ProcessClass string    `json:"process_class"`
}

func Open(dir string) (*Store, error) {
	if dir == "" {
		dir = DefaultDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create state dir %s: %w", dir, err)
	}
	return &Store{Dir: dir}, nil
}

func DefaultDir() string {
	if runtime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, "Library", "Application Support", "vramhound")
		}
	}
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "vramhound")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".local", "state", "vramhound")
	}
	return ".vramhound"
}

func (s *Store) ActivityPath() string {
	return filepath.Join(s.Dir, "activity.jsonl")
}

func (s *Store) ModelsPath() string {
	return filepath.Join(s.Dir, "models.json")
}

func (s *Store) LastSnapshotPath() string {
	return filepath.Join(s.Dir, "last_snapshot.json")
}

func (s *Store) AppendActivity(records []ActivityRecord) error {
	if len(records) == 0 {
		return nil
	}
	file, err := os.OpenFile(s.ActivityPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open activity log: %w", err)
	}
	defer file.Close()
	writer := bufio.NewWriter(file)
	for _, record := range records {
		data, err := json.Marshal(record)
		if err != nil {
			return fmt.Errorf("encode activity record: %w", err)
		}
		if _, err := writer.Write(append(data, '\n')); err != nil {
			return fmt.Errorf("write activity record: %w", err)
		}
	}
	if err := writer.Flush(); err != nil {
		return fmt.Errorf("flush activity log: %w", err)
	}
	return nil
}

func (s *Store) PruneActivity(retentionDays int, now time.Time) error {
	if retentionDays <= 0 {
		return nil
	}
	file, err := os.Open(s.ActivityPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open activity log for pruning: %w", err)
	}
	defer file.Close()
	tmp, err := os.CreateTemp(s.Dir, ".activity-prune-*")
	if err != nil {
		return fmt.Errorf("create pruned activity log: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	writer := bufio.NewWriter(tmp)
	cutoff := now.Add(-time.Duration(retentionDays) * 24 * time.Hour)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Bytes()
		var record ActivityRecord
		if err := json.Unmarshal(line, &record); err != nil || record.Timestamp.IsZero() || !record.Timestamp.Before(cutoff) {
			if _, err := writer.Write(append(append([]byte(nil), line...), '\n')); err != nil {
				tmp.Close()
				return fmt.Errorf("write pruned activity log: %w", err)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		tmp.Close()
		return fmt.Errorf("scan activity log: %w", err)
	}
	if err := writer.Flush(); err != nil {
		tmp.Close()
		return fmt.Errorf("flush pruned activity log: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close pruned activity log: %w", err)
	}
	if err := os.Rename(tmpPath, s.ActivityPath()); err != nil {
		return fmt.Errorf("replace activity log after pruning: %w", err)
	}
	return nil
}

func RecordsFromClaims(timestamp time.Time, claims []attrib.ResourceClaim) []ActivityRecord {
	records := make([]ActivityRecord, 0, len(claims))
	for _, claim := range claims {
		records = append(records, ActivityRecord{
			Timestamp:    timestamp,
			User:         claim.User,
			Node:         claim.Node,
			GPUIndex:     claim.GPUIndex,
			GPUUUID:      claim.GPUUUID,
			UsedVRAMMiB:  claim.UsedVRAMMiB,
			Status:       claim.Status,
			ProcessClass: privacy.ProcessClass(claim.ProcessCommand),
		})
	}
	return records
}

func (s *Store) SaveModels(models map[string]*model.UserModel) error {
	if models == nil {
		models = map[string]*model.UserModel{}
	}
	return atomicWriteJSON(s.ModelsPath(), models)
}

func (s *Store) LoadModels() (map[string]*model.UserModel, error) {
	data, err := os.ReadFile(s.ModelsPath())
	if errors.Is(err, os.ErrNotExist) {
		return map[string]*model.UserModel{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read models: %w", err)
	}
	models := map[string]*model.UserModel{}
	if err := json.Unmarshal(data, &models); err != nil {
		return nil, fmt.Errorf("parse models: %w", err)
	}
	for user, userModel := range models {
		if userModel == nil {
			models[user] = model.NewUserModel(user)
			continue
		}
		if userModel.TransitionCounts == nil {
			userModel.TransitionCounts = map[string]map[string]int{}
		}
	}
	return models, nil
}

func (s *Store) SaveSnapshot(snapshot probe.Snapshot) error {
	return atomicWriteJSON(s.LastSnapshotPath(), snapshot)
}

func (s *Store) LoadSnapshot() (probe.Snapshot, error) {
	var snapshot probe.Snapshot
	data, err := os.ReadFile(s.LastSnapshotPath())
	if errors.Is(err, os.ErrNotExist) {
		return snapshot, nil
	}
	if err != nil {
		return snapshot, fmt.Errorf("read last snapshot: %w", err)
	}
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return snapshot, fmt.Errorf("parse last snapshot: %w", err)
	}
	return snapshot, nil
}

func (s *Store) DeleteModel(user string) error {
	models, err := s.LoadModels()
	if err != nil {
		return err
	}
	delete(models, user)
	return s.SaveModels(models)
}

func atomicWriteJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode json for %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create dir for %s: %w", path, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-vramhound-*")
	if err != nil {
		return fmt.Errorf("create temp file for %s: %w", path, err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp file for %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file for %s: %w", path, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
