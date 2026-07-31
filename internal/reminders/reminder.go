// Package reminders manages Apple Reminders through EventKit.
package reminders

import "fmt"

// Priority is the caller-facing priority of a reminder.
type Priority string

// The priorities a reminder can hold.
const (
	PriorityNone   Priority = "none"
	PriorityLow    Priority = "low"
	PriorityMedium Priority = "medium"
	PriorityHigh   Priority = "high"
)

// Reminder is a single reminder in a list.
type Reminder struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Notes     string   `json:"notes"`
	ListName  string   `json:"list_name"`
	DueDate   string   `json:"due_date"`
	Priority  Priority `json:"priority"`
	Completed bool     `json:"completed"`

	// Recurrence is nil for a reminder that does not repeat.
	Recurrence *Recurrence `json:"recurrence,omitempty"`
}

// List is a Reminders list.
type List struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ParsePriority converts a caller-supplied priority into a Priority. An empty
// string means the caller did not choose one, which is PriorityNone.
func ParsePriority(s string) (Priority, error) {
	switch p := Priority(s); p {
	case PriorityNone, PriorityLow, PriorityMedium, PriorityHigh:
		return p, nil
	case "":
		return PriorityNone, nil
	default:
		return "", fmt.Errorf("unknown priority %q: want none, low, medium or high", s)
	}
}

func (p Priority) eventKitValue() int {
	switch p {
	case PriorityHigh:
		return 1
	case PriorityMedium:
		return 5
	case PriorityLow:
		return 9
	default:
		return 0
	}
}

// priorityFromEventKitValue maps EventKit's priority scale. The Reminders UI
// only ever writes 1, 5 and 9, but the field is 0-9 and other clients use the
// full range: 1-4 is high, 5 is medium, 6-9 is low. Anything outside the scale
// reads as no priority.
func priorityFromEventKitValue(n int) Priority {
	switch {
	case n >= 1 && n <= 4:
		return PriorityHigh
	case n == 5:
		return PriorityMedium
	case n >= 6 && n <= 9:
		return PriorityLow
	default:
		return PriorityNone
	}
}
