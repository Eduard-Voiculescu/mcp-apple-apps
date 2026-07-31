package reminders

import (
	"fmt"
	"time"
)

// wallClockLayout is a timestamp with no offset, which callers use to mean local
// time.
const wallClockLayout = "2006-01-02T15:04:05"

// normalizeDueDate turns what a caller supplied into RFC 3339 with an explicit
// offset. The helper accepts several shapes, but pinning the offset here means
// the reminder lands at the instant the caller meant no matter where the helper
// thinks it is, and rejects an unreadable date before a process is spawned.
func normalizeDueDate(due string, loc *time.Location) (string, error) {
	parsed, err := parseDueDate(due, loc)
	if err != nil {
		return "", err
	}

	return parsed.Format(time.RFC3339), nil
}

func parseDueDate(due string, loc *time.Location) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, wallClockLayout, time.DateOnly} {
		parsed, err := time.ParseInLocation(layout, due, loc)
		if err == nil {
			return parsed.In(loc), nil
		}
	}

	return time.Time{}, fmt.Errorf("due date %q is not RFC 3339 (want 2006-01-02T15:04:05Z07:00, 2006-01-02T15:04:05 or 2006-01-02)", due)
}
