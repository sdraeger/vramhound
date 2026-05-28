package util

import "time"

func HourOfWeek(t time.Time) int {
	weekday := int(t.Weekday())
	return weekday*24 + t.Hour()
}

func Clamp(value, lo, hi float64) float64 {
	if value < lo {
		return lo
	}
	if value > hi {
		return hi
	}
	return value
}
