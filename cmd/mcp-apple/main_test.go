package main

import (
	"io"
	"log"
	"testing"
	"time"
)

func TestHelperTimeout(t *testing.T) {
	tests := []struct {
		name string
		env  string
		want time.Duration
	}{
		{"unset falls back to the default", "", defaultTimeout},
		{"a duration is honoured", "20s", 20 * time.Second},
		{"minutes are honoured", "2m", 2 * time.Minute},
		{"garbage falls back", "soon", defaultTimeout},
		{"a bare number falls back", "30", defaultTimeout},
		{"zero falls back", "0s", defaultTimeout},
		{"negative falls back", "-5s", defaultTimeout},
	}

	logger := log.New(io.Discard, "", 0)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(timeoutEnvVar, tt.env)
			if got := helperTimeout(logger); got != tt.want {
				t.Errorf("helperTimeout() with %s=%q = %s, want %s", timeoutEnvVar, tt.env, got, tt.want)
			}
		})
	}
}
