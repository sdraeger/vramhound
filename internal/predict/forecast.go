package predict

import (
	"time"

	"vramhound/internal/model"
	"vramhound/internal/util"
)

type Forecast struct {
	User  string         `json:"user"`
	Hours []ForecastHour `json:"hours"`
}

type ForecastHour struct {
	Start             time.Time `json:"start"`
	PActive           float64   `json:"p_active"`
	ExpectedVRAMMiB   int       `json:"expected_vram_mib"`
	ExpectedIntensity float64   `json:"expected_intensity"`
	Confidence        float64   `json:"confidence"`
}

func ForUser(m model.UserModel, start time.Time, hours int) Forecast {
	if hours <= 0 {
		hours = 24
	}
	out := Forecast{User: m.UserHashOrName, Hours: make([]ForecastHour, 0, hours)}
	markovP, hasMarkov := m.TransitionActiveProbability()
	for i := 0; i < hours; i++ {
		t := start.Add(time.Duration(i) * time.Hour).Truncate(time.Hour)
		bucket := m.HourBuckets[util.HourOfWeek(t)]
		pActive := float64(bucket.ActiveSamples+1) / float64(bucket.Samples+2)
		if bucket.Samples == 0 && m.Samples == 0 {
			pActive = 0.5
		}
		if hasMarkov && i < 2 {
			weight := 0.35
			if i == 1 {
				weight = 0.2
			}
			pActive = pActive*(1-weight) + markovP*weight
		}
		expectedVRAM := bucket.AvgVRAMMiB
		if bucket.Samples == 0 {
			expectedVRAM = m.VRAMStats.Mean
		}
		expectedIntensity := bucket.AvgIntensity
		if bucket.Samples == 0 {
			expectedIntensity = m.IntensityStats.Mean
		}
		confidence := util.Clamp(float64(bucket.Samples)/24.0, 0, 1)
		if bucket.Samples == 0 && m.Samples > 0 {
			confidence = util.Clamp(float64(m.Samples)/100.0, 0, 0.35)
		}
		out.Hours = append(out.Hours, ForecastHour{
			Start:             t,
			PActive:           round3(pActive),
			ExpectedVRAMMiB:   int(expectedVRAM + 0.5),
			ExpectedIntensity: round3(expectedIntensity),
			Confidence:        round3(confidence),
		})
	}
	return out
}

func round3(value float64) float64 {
	return float64(int(value*1000+0.5)) / 1000
}
