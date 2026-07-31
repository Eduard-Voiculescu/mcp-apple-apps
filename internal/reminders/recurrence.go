package reminders

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Frequency is how often a recurring reminder repeats.
type Frequency string

// The frequencies EventKit supports.
const (
	FrequencyDaily   Frequency = "daily"
	FrequencyWeekly  Frequency = "weekly"
	FrequencyMonthly Frequency = "monthly"
	FrequencyYearly  Frequency = "yearly"
)

// Weekday names a day for a weekly rule, spelled out in lowercase.
type Weekday string

var weekdays = []Weekday{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// RecurrenceEnd stops a rule, either after a number of occurrences or on a date.
// EventKit accepts one or the other, never both.
type RecurrenceEnd struct {
	AfterOccurrences int    `json:"after_occurrences,omitempty" jsonschema:"stop after this many occurrences"`
	Until            string `json:"until,omitempty" jsonschema:"stop after this date, RFC 3339 or a bare date"`
}

// Recurrence is how a reminder repeats.
type Recurrence struct {
	Frequency  Frequency      `json:"frequency" jsonschema:"one of daily, weekly, monthly, yearly"`
	Interval   int            `json:"interval,omitempty" jsonschema:"repeat every N periods; defaults to 1, so 2 with weekly means every other week"`
	DaysOfWeek []Weekday      `json:"days_of_week,omitempty" jsonschema:"which days a weekly rule falls on, spelled out in lowercase such as monday"`
	End        *RecurrenceEnd `json:"end,omitempty" jsonschema:"when to stop; omit for a rule that never ends"`

	// Unsupported carries the raw RRULE of a rule this schema cannot describe,
	// set only when reading a reminder back. Reporting it beats claiming a
	// reminder does not repeat when it does.
	Unsupported string `json:"unsupported,omitempty" jsonschema:"set when the stored rule uses features this schema cannot express"`
}

// normalized validates a rule and fills in the defaults EventKit expects.
func (r Recurrence) normalized() (Recurrence, error) {
	switch r.Frequency {
	case FrequencyDaily, FrequencyWeekly, FrequencyMonthly, FrequencyYearly:
	case "":
		return Recurrence{}, errors.New("recurrence needs a frequency: daily, weekly, monthly or yearly")
	default:
		return Recurrence{}, fmt.Errorf("unknown recurrence frequency %q: want daily, weekly, monthly or yearly", r.Frequency)
	}

	if r.Interval < 0 {
		return Recurrence{}, fmt.Errorf("recurrence interval %d must be positive", r.Interval)
	}
	if r.Interval == 0 {
		r.Interval = 1
	}

	if len(r.DaysOfWeek) > 0 && r.Frequency != FrequencyWeekly {
		return Recurrence{}, fmt.Errorf("days_of_week applies to a weekly rule, not a %s one", r.Frequency)
	}

	days := make([]Weekday, 0, len(r.DaysOfWeek))
	for _, day := range r.DaysOfWeek {
		if !slices.Contains(weekdays, day) {
			return Recurrence{}, fmt.Errorf("unknown weekday %q: spell it out in lowercase, such as monday", day)
		}
		if !slices.Contains(days, day) {
			days = append(days, day)
		}
	}
	r.DaysOfWeek = days

	if r.End != nil {
		if err := r.End.validate(); err != nil {
			return Recurrence{}, err
		}
	}

	return r, nil
}

func (e RecurrenceEnd) validate() error {
	switch {
	case e.AfterOccurrences > 0 && e.Until != "":
		return errors.New("recurrence end takes only one of after_occurrences or until")
	case e.AfterOccurrences < 0:
		return fmt.Errorf("recurrence end after_occurrences %d must be positive", e.AfterOccurrences)
	case e.AfterOccurrences == 0 && e.Until == "":
		return errors.New("recurrence end needs after_occurrences or until; omit end for a rule that never ends")
	case e.Until != "":
		if _, err := parseDueDate(e.Until, time.UTC); err != nil {
			return fmt.Errorf("recurrence end until is unreadable: %w", err)
		}
	}

	return nil
}

// String renders a rule for an error message.
func (r Recurrence) String() string {
	if r.Unsupported != "" {
		return r.Unsupported
	}

	var b strings.Builder
	fmt.Fprintf(&b, "every %d %s", r.Interval, r.Frequency)
	if len(r.DaysOfWeek) > 0 {
		b.WriteString(" on ")
		for i, day := range r.DaysOfWeek {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(string(day))
		}
	}
	switch {
	case r.End == nil:
	case r.End.AfterOccurrences > 0:
		fmt.Fprintf(&b, ", %d times", r.End.AfterOccurrences)
	case r.End.Until != "":
		fmt.Fprintf(&b, ", until %s", r.End.Until)
	}

	return b.String()
}
