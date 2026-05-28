package model

import (
	"time"

	"vramhound/internal/util"
)

type UserModel struct {
	UserHashOrName   string                    `json:"user_hash_or_name"`
	UpdatedAt        time.Time                 `json:"updated_at"`
	Samples          int                       `json:"samples"`
	HourBuckets      [168]HourBucket           `json:"hour_buckets"`
	SessionStats     OnlineStats               `json:"session_stats"`
	IntensityStats   OnlineStats               `json:"intensity_stats"`
	VRAMStats        OnlineStats               `json:"vram_stats"`
	TransitionCounts map[string]map[string]int `json:"transition_counts"`
	LastState        string                    `json:"last_state"`
	LastSeen         time.Time                 `json:"last_seen"`
}

type HourBucket struct {
	Samples       int     `json:"samples"`
	ActiveSamples int     `json:"active_samples"`
	AvgVRAMMiB    float64 `json:"avg_vram_mib"`
	AvgIntensity  float64 `json:"avg_intensity"`
}

type OnlineStats struct {
	Count int     `json:"count"`
	Mean  float64 `json:"mean"`
}

type UserSample struct {
	User         string
	Timestamp    time.Time
	UsedVRAMMiB  int
	TotalVRAMMiB int
	Status       string
}

type Summary struct {
	User         string    `json:"user"`
	UpdatedAt    time.Time `json:"updated_at"`
	Samples      int       `json:"samples"`
	LastState    string    `json:"last_state"`
	LastSeen     time.Time `json:"last_seen"`
	AvgVRAMMiB   float64   `json:"avg_vram_mib"`
	AvgIntensity float64   `json:"avg_intensity"`
}

func NewUserModel(user string) *UserModel {
	return &UserModel{
		UserHashOrName:   user,
		TransitionCounts: map[string]map[string]int{},
		LastState:        "idle",
	}
}

func (m *UserModel) Update(sample UserSample) {
	if m.UserHashOrName == "" {
		m.UserHashOrName = sample.User
	}
	if m.TransitionCounts == nil {
		m.TransitionCounts = map[string]map[string]int{}
	}
	active := sample.UsedVRAMMiB > 0
	intensity := 0.0
	if sample.TotalVRAMMiB > 0 {
		intensity = float64(sample.UsedVRAMMiB) / float64(sample.TotalVRAMMiB)
	}
	bucketIndex := util.HourOfWeek(sample.Timestamp)
	bucket := &m.HourBuckets[bucketIndex]
	bucket.Samples++
	if active {
		bucket.ActiveSamples++
	}
	bucket.AvgVRAMMiB = onlineMean(bucket.AvgVRAMMiB, bucket.Samples, float64(sample.UsedVRAMMiB))
	bucket.AvgIntensity = onlineMean(bucket.AvgIntensity, bucket.Samples, intensity)
	m.Samples++
	m.VRAMStats.Add(float64(sample.UsedVRAMMiB))
	m.IntensityStats.Add(intensity)
	state := StateFor(sample.Status, sample.UsedVRAMMiB, intensity)
	if m.LastState != "" {
		if m.TransitionCounts[m.LastState] == nil {
			m.TransitionCounts[m.LastState] = map[string]int{}
		}
		m.TransitionCounts[m.LastState][state]++
	}
	m.LastState = state
	m.LastSeen = sample.Timestamp
	m.UpdatedAt = sample.Timestamp
}

func (s *OnlineStats) Add(value float64) {
	s.Count++
	s.Mean = onlineMean(s.Mean, s.Count, value)
}

func StateFor(status string, usedVRAMMiB int, intensity float64) string {
	switch status {
	case "probably_stale":
		return "probably_stale"
	case "probably_using_gpu_unknowingly":
		return "unknowingly_holding"
	}
	if usedVRAMMiB <= 0 {
		return "idle"
	}
	switch {
	case intensity < 0.25:
		return "active_low"
	case intensity < 0.65:
		return "active_medium"
	default:
		return "active_high"
	}
}

func (m UserModel) ActiveProbabilityAt(t time.Time) (float64, bool) {
	bucket := m.HourBuckets[util.HourOfWeek(t)]
	if bucket.Samples == 0 {
		return 0, false
	}
	return float64(bucket.ActiveSamples+1) / float64(bucket.Samples+2), true
}

func (m UserModel) TransitionActiveProbability() (float64, bool) {
	if m.LastState == "" || m.TransitionCounts == nil {
		return 0, false
	}
	next := m.TransitionCounts[m.LastState]
	if len(next) == 0 {
		return 0, false
	}
	total := 0
	active := 0
	for state, count := range next {
		total += count
		if state != "idle" {
			active += count
		}
	}
	if total == 0 {
		return 0, false
	}
	return float64(active) / float64(total), true
}

func (m UserModel) Summary() Summary {
	return Summary{
		User:         m.UserHashOrName,
		UpdatedAt:    m.UpdatedAt,
		Samples:      m.Samples,
		LastState:    m.LastState,
		LastSeen:     m.LastSeen,
		AvgVRAMMiB:   m.VRAMStats.Mean,
		AvgIntensity: m.IntensityStats.Mean,
	}
}

func onlineMean(current float64, count int, value float64) float64 {
	if count <= 1 {
		return value
	}
	return current + (value-current)/float64(count)
}
