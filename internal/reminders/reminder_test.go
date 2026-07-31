package reminders

import "testing"

func TestParsePriority(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    Priority
		wantErr bool
	}{
		{"none", "none", PriorityNone, false},
		{"low", "low", PriorityLow, false},
		{"medium", "medium", PriorityMedium, false},
		{"high", "high", PriorityHigh, false},
		{"empty is none", "", PriorityNone, false},
		{"unknown word", "urgent", "", true},
		{"numeric is not accepted", "1", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParsePriority(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParsePriority(%q) = %q, want error", tt.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParsePriority(%q) returned error: %v", tt.input, err)
			}
			if got != tt.want {
				t.Errorf("ParsePriority(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestPriorityEventKitValue(t *testing.T) {
	tests := []struct {
		priority Priority
		want     int
	}{
		{PriorityNone, 0},
		{PriorityHigh, 1},
		{PriorityMedium, 5},
		{PriorityLow, 9},
	}

	for _, tt := range tests {
		t.Run(string(tt.priority), func(t *testing.T) {
			if got := tt.priority.eventKitValue(); got != tt.want {
				t.Errorf("%q.eventKitValue() = %d, want %d", tt.priority, got, tt.want)
			}
		})
	}
}

func TestPriorityFromEventKitValue(t *testing.T) {
	tests := []struct {
		name  string
		input int
		want  Priority
	}{
		{"zero is none", 0, PriorityNone},
		{"one is high", 1, PriorityHigh},
		{"five is medium", 5, PriorityMedium},
		{"nine is low", 9, PriorityLow},
		{"two is high", 2, PriorityHigh},
		{"four is high", 4, PriorityHigh},
		{"six is low", 6, PriorityLow},
		{"eight is low", 8, PriorityLow},
		{"out of range is none", 42, PriorityNone},
		{"negative is none", -1, PriorityNone},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := priorityFromEventKitValue(tt.input); got != tt.want {
				t.Errorf("priorityFromEventKitValue(%d) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
