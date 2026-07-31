package reminders

import (
	"strings"
	"testing"
	"time"
)

var montreal = mustLoadLocation("America/Montreal")

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

func TestNormalizeDueDate(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"naive timestamp becomes local", "2026-08-15T09:30:00", "2026-08-15T09:30:00-04:00"},
		{"winter uses standard offset", "2026-01-15T09:30:00", "2026-01-15T09:30:00-05:00"},
		{"an offset is kept as the same instant", "2026-08-15T13:30:00Z", "2026-08-15T09:30:00-04:00"},
		{"a far offset shifts the calendar day", "2026-08-16T01:30:00+09:00", "2026-08-15T12:30:00-04:00"},
		{"a bare date means midnight", "2026-08-15", "2026-08-15T00:00:00-04:00"},
		{"seconds survive", "2026-12-31T23:59:07", "2026-12-31T23:59:07-05:00"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeDueDate(tt.input, montreal)
			if err != nil {
				t.Fatalf("normalizeDueDate(%q) returned error: %v", tt.input, err)
			}
			if got != tt.want {
				t.Errorf("normalizeDueDate(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestNormalizeDueDateRejectsGarbage(t *testing.T) {
	for _, input := range []string{"tomorrow", "15/08/2026", "2026-13-01", "2026-08-15T25:00:00", ""} {
		t.Run(input, func(t *testing.T) {
			got, err := normalizeDueDate(input, montreal)
			if err == nil {
				t.Fatalf("normalizeDueDate(%q) = %q, want error", input, got)
			}
			if !strings.Contains(err.Error(), "RFC 3339") {
				t.Errorf("error = %q, want it to name the format it wants", err)
			}
		})
	}
}
