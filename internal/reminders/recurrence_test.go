package reminders

import (
	"slices"
	"strings"
	"testing"
)

func TestRecurrenceNormalizeFillsDefaults(t *testing.T) {
	got, err := Recurrence{Frequency: "weekly", DaysOfWeek: []Weekday{"monday"}}.normalized()
	if err != nil {
		t.Fatalf("normalized returned error: %v", err)
	}
	if got.Interval != 1 {
		t.Errorf("interval = %d, want 1 when the caller omits it", got.Interval)
	}
}

func TestRecurrenceNormalizeAcceptsEveryFrequency(t *testing.T) {
	for _, frequency := range []Frequency{"daily", "weekly", "monthly", "yearly"} {
		t.Run(string(frequency), func(t *testing.T) {
			if _, err := (Recurrence{Frequency: frequency, Interval: 3}).normalized(); err != nil {
				t.Errorf("normalized returned error: %v", err)
			}
		})
	}
}

func TestRecurrenceNormalizeDeduplicatesDays(t *testing.T) {
	got, err := Recurrence{
		Frequency:  "weekly",
		DaysOfWeek: []Weekday{"monday", "friday", "monday"},
	}.normalized()
	if err != nil {
		t.Fatalf("normalized returned error: %v", err)
	}
	if want := []Weekday{"monday", "friday"}; !slices.Equal(got.DaysOfWeek, want) {
		t.Errorf("days = %v, want %v with the duplicate dropped", got.DaysOfWeek, want)
	}
}

func TestRecurrenceNormalizeRejectsBadRules(t *testing.T) {
	tests := []struct {
		name       string
		recurrence Recurrence
		wantErr    string
	}{
		{
			name:       "no frequency",
			recurrence: Recurrence{Interval: 2},
			wantErr:    "frequency",
		},
		{
			name:       "unknown frequency",
			recurrence: Recurrence{Frequency: "fortnightly"},
			wantErr:    "frequency",
		},
		{
			name:       "zero interval is not the same as omitted",
			recurrence: Recurrence{Frequency: "daily", Interval: -1},
			wantErr:    "interval",
		},
		{
			name:       "unknown weekday",
			recurrence: Recurrence{Frequency: "weekly", DaysOfWeek: []Weekday{"funday"}},
			wantErr:    "funday",
		},
		{
			name:       "abbreviated weekday",
			recurrence: Recurrence{Frequency: "weekly", DaysOfWeek: []Weekday{"mon"}},
			wantErr:    "mon",
		},
		{
			name:       "days of week on a daily rule",
			recurrence: Recurrence{Frequency: "daily", DaysOfWeek: []Weekday{"monday"}},
			wantErr:    "days_of_week",
		},
		{
			name: "both end forms",
			recurrence: Recurrence{
				Frequency: "weekly",
				End:       &RecurrenceEnd{AfterOccurrences: 5, Until: "2026-12-31"},
			},
			wantErr: "only one",
		},
		{
			name: "zero occurrences",
			recurrence: Recurrence{
				Frequency: "weekly",
				End:       &RecurrenceEnd{AfterOccurrences: 0},
			},
			wantErr: "end",
		},
		{
			name: "unparseable until",
			recurrence: Recurrence{
				Frequency: "weekly",
				End:       &RecurrenceEnd{Until: "next year"},
			},
			wantErr: "until",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.recurrence.normalized()
			if err == nil {
				t.Fatalf("normalized accepted %+v", tt.recurrence)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}

func TestRecurrenceNormalizeAcceptsBothEndForms(t *testing.T) {
	tests := []struct {
		name string
		end  *RecurrenceEnd
	}{
		{"after occurrences", &RecurrenceEnd{AfterOccurrences: 10}},
		{"until a date", &RecurrenceEnd{Until: "2026-12-31"}},
		{"until a timestamp", &RecurrenceEnd{Until: "2026-12-31T17:00:00"}},
		{"never", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := (Recurrence{Frequency: "weekly", End: tt.end}).normalized(); err != nil {
				t.Errorf("normalized returned error: %v", err)
			}
		})
	}
}

func TestRecurrenceDescribesItselfForErrors(t *testing.T) {
	got := Recurrence{
		Frequency:  "weekly",
		Interval:   2,
		DaysOfWeek: []Weekday{"monday"},
		End:        &RecurrenceEnd{AfterOccurrences: 10},
	}.String()

	for _, want := range []string{"weekly", "2", "monday", "10"} {
		if !strings.Contains(got, want) {
			t.Errorf("String() = %q, want it to mention %q", got, want)
		}
	}
}
