package main

import (
	"testing"
	"time"
)

func TestParseAge(t *testing.T) {
	for in, want := range map[string]time.Duration{"30m": 30 * time.Minute, "12h": 12 * time.Hour, "7d": 168 * time.Hour, "7j": 168 * time.Hour,
		"": 0, "d": 0, "7": 0, "0d": 0, "-2d": 0, "7dd": 0, "999999999d": 0, "demain": 0} {
		if got, err := parseAge(in); got != want || (err == nil) != (want > 0) {
			t.Errorf("parseAge(%q) = %v, %v", in, got, err)
		}
	}
}
