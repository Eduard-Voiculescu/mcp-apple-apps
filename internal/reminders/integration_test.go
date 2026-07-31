//go:build integration

// These tests drive the real Reminders store through the real helper, which is
// the only way to prove the Swift side and this package agree on the wire. They
// work inside a scratch list they create and delete, so no existing list is
// touched. Run them with `make test-integration`.
package reminders

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/eduardvoiculescu/mcp-apple/internal/eventkit"
)

const integrationTimeout = 30 * time.Second

func newIntegrationService(t *testing.T) *Service {
	t.Helper()

	helper, err := eventkit.Locate()
	if err != nil {
		t.Fatalf("locating the helper: %v (run make test-integration)", err)
	}

	return NewService(eventkit.New(helper, integrationTimeout), time.Local)
}

// scratchList creates an empty list for one test and deletes it afterwards.
func scratchList(t *testing.T, svc *Service) List {
	t.Helper()

	name := fmt.Sprintf("MCP Test %d %s", os.Getpid(), t.Name())
	list, err := svc.CreateList(context.Background(), name)
	if err != nil {
		t.Fatalf("CreateList(%q): %v", name, err)
	}
	if list.ID == "" || list.Name != name {
		t.Fatalf("CreateList returned %+v, want an id and the name %q", list, name)
	}

	t.Cleanup(func() {
		if err := svc.DeleteList(context.Background(), list.ID); err != nil {
			t.Errorf("cleanup: DeleteList(%q): %v; a scratch list may be left behind", list.ID, err)
		}
	})

	return list
}

func TestIntegrationReminderLifecycle(t *testing.T) {
	svc := newIntegrationService(t)
	ctx := context.Background()
	list := scratchList(t, svc)

	created, err := svc.CreateReminder(ctx, CreateReminderInput{
		Name:     "Call the doctor",
		ListName: list.Name,
		Notes:    "ring twice",
		DueDate:  "2026-08-15T09:30:00",
		Priority: "high",
	})
	if err != nil {
		t.Fatalf("CreateReminder: %v", err)
	}
	if created.ID == "" {
		t.Fatal("CreateReminder returned no id")
	}

	want := Reminder{
		ID:       created.ID,
		Name:     "Call the doctor",
		Notes:    "ring twice",
		ListName: list.Name,
		DueDate:  "2026-08-15T09:30:00-04:00",
		Priority: PriorityHigh,
	}
	if created != want {
		t.Errorf("created = %+v, want %+v", created, want)
	}

	found, err := svc.ListReminders(ctx, ListRemindersInput{ListName: list.Name})
	if err != nil {
		t.Fatalf("ListReminders: %v", err)
	}
	if len(found) != 1 || found[0] != created {
		t.Errorf("ListReminders = %+v, want exactly the created reminder", found)
	}

	// No list name here: an id is enough, which the AppleScript version could
	// not manage.
	updated, err := svc.UpdateReminder(ctx, UpdateReminderInput{
		ID:        created.ID,
		Name:      ptr("Call the dentist"),
		Notes:     ptr(""),
		Priority:  ptr("low"),
		DueDate:   ptr("2026-09-01T14:00:00"),
		Completed: ptr(true),
	})
	if err != nil {
		t.Fatalf("UpdateReminder: %v", err)
	}

	wantUpdated := Reminder{
		ID:        created.ID,
		Name:      "Call the dentist",
		ListName:  list.Name,
		DueDate:   "2026-09-01T14:00:00-04:00",
		Priority:  PriorityLow,
		Completed: true,
	}
	if updated != wantUpdated {
		t.Errorf("updated = %+v, want %+v", updated, wantUpdated)
	}

	remaining, err := svc.ListReminders(ctx, ListRemindersInput{ListName: list.Name})
	if err != nil {
		t.Fatalf("ListReminders after completing: %v", err)
	}
	if len(remaining) != 0 {
		t.Errorf("ListReminders = %+v, want none: a completed reminder is excluded by default", remaining)
	}

	withCompleted, err := svc.ListReminders(ctx, ListRemindersInput{ListName: list.Name, IncludeCompleted: true})
	if err != nil {
		t.Fatalf("ListReminders with completed: %v", err)
	}
	if len(withCompleted) != 1 || withCompleted[0].ID != created.ID {
		t.Errorf("ListReminders with completed = %+v, want the completed reminder", withCompleted)
	}

	if err := svc.DeleteReminder(ctx, created.ID); err != nil {
		t.Fatalf("DeleteReminder: %v", err)
	}

	afterDelete, err := svc.ListReminders(ctx, ListRemindersInput{ListName: list.Name, IncludeCompleted: true})
	if err != nil {
		t.Fatalf("ListReminders after delete: %v", err)
	}
	if len(afterDelete) != 0 {
		t.Errorf("ListReminders = %+v, want none after the delete", afterDelete)
	}
}

// Recurrence is the reason this server uses EventKit at all: AppleScript exposes
// no property for it.
func TestIntegrationRecurrenceRoundTrips(t *testing.T) {
	svc := newIntegrationService(t)
	ctx := context.Background()
	list := scratchList(t, svc)

	tests := []struct {
		name string
		rule Recurrence
	}{
		{"every day", Recurrence{Frequency: FrequencyDaily}},
		{"every third day", Recurrence{Frequency: FrequencyDaily, Interval: 3}},
		{
			name: "every other monday, ten times",
			rule: Recurrence{
				Frequency:  FrequencyWeekly,
				Interval:   2,
				DaysOfWeek: []Weekday{"monday"},
				End:        &RecurrenceEnd{AfterOccurrences: 10},
			},
		},
		{
			name: "weekdays until a date",
			rule: Recurrence{
				Frequency:  FrequencyWeekly,
				DaysOfWeek: []Weekday{"monday", "tuesday", "wednesday", "thursday", "friday"},
				End:        &RecurrenceEnd{Until: "2026-12-31"},
			},
		},
		{"monthly", Recurrence{Frequency: FrequencyMonthly}},
		{"yearly", Recurrence{Frequency: FrequencyYearly}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			created, err := svc.CreateReminder(ctx, CreateReminderInput{
				Name:       tt.name,
				ListName:   list.Name,
				DueDate:    "2026-08-17T09:30:00",
				Recurrence: &tt.rule,
			})
			if err != nil {
				t.Fatalf("CreateReminder: %v", err)
			}

			got := created.Recurrence
			if got == nil {
				t.Fatal("created reminder came back with no recurrence")
			}
			if got.Frequency != tt.rule.Frequency {
				t.Errorf("frequency = %q, want %q", got.Frequency, tt.rule.Frequency)
			}
			wantInterval := max(tt.rule.Interval, 1)
			if got.Interval != wantInterval {
				t.Errorf("interval = %d, want %d", got.Interval, wantInterval)
			}
			if len(tt.rule.DaysOfWeek) > 0 {
				for _, day := range tt.rule.DaysOfWeek {
					if !slices.Contains(got.DaysOfWeek, day) {
						t.Errorf("days = %v, want it to include %q", got.DaysOfWeek, day)
					}
				}
			}
			if tt.rule.End != nil && tt.rule.End.AfterOccurrences > 0 {
				if got.End == nil || got.End.AfterOccurrences != tt.rule.End.AfterOccurrences {
					t.Errorf("end = %+v, want %d occurrences", got.End, tt.rule.End.AfterOccurrences)
				}
			}
			if tt.rule.End != nil && tt.rule.End.Until != "" {
				if got.End == nil || got.End.Until == "" {
					t.Errorf("end = %+v, want an until date", got.End)
				}
			}

			// Reading it back through a list must agree with what create said.
			read, err := svc.ListReminders(ctx, ListRemindersInput{ListName: list.Name, Limit: 500})
			if err != nil {
				t.Fatalf("ListReminders: %v", err)
			}
			index := slices.IndexFunc(read, func(r Reminder) bool { return r.ID == created.ID })
			if index < 0 {
				t.Fatalf("the created reminder is missing from %+v", read)
			}
			if reread := read[index].Recurrence; reread == nil || reread.Frequency != got.Frequency {
				t.Errorf("re-read recurrence = %+v, want %+v", reread, got)
			}
		})
	}
}

func TestIntegrationRecurrenceCanBeReplacedAndCleared(t *testing.T) {
	svc := newIntegrationService(t)
	ctx := context.Background()
	list := scratchList(t, svc)

	created, err := svc.CreateReminder(ctx, CreateReminderInput{
		Name:       "was weekly",
		ListName:   list.Name,
		DueDate:    "2026-08-17T09:30:00",
		Recurrence: &Recurrence{Frequency: FrequencyWeekly, DaysOfWeek: []Weekday{"monday"}},
	})
	if err != nil {
		t.Fatalf("CreateReminder: %v", err)
	}

	replaced, err := svc.UpdateReminder(ctx, UpdateReminderInput{
		ID:         created.ID,
		Recurrence: &Recurrence{Frequency: FrequencyMonthly, Interval: 2},
	})
	if err != nil {
		t.Fatalf("UpdateReminder replacing the rule: %v", err)
	}
	if replaced.Recurrence == nil || replaced.Recurrence.Frequency != FrequencyMonthly || replaced.Recurrence.Interval != 2 {
		t.Errorf("recurrence = %+v, want monthly every 2", replaced.Recurrence)
	}

	// An untouched rule must survive an unrelated edit.
	renamed, err := svc.UpdateReminder(ctx, UpdateReminderInput{ID: created.ID, Name: ptr("still monthly")})
	if err != nil {
		t.Fatalf("UpdateReminder renaming: %v", err)
	}
	if renamed.Recurrence == nil || renamed.Recurrence.Frequency != FrequencyMonthly {
		t.Errorf("recurrence = %+v, want the monthly rule left alone by a rename", renamed.Recurrence)
	}

	cleared, err := svc.UpdateReminder(ctx, UpdateReminderInput{ID: created.ID, ClearRecurrence: true})
	if err != nil {
		t.Fatalf("UpdateReminder clearing the rule: %v", err)
	}
	if cleared.Recurrence != nil {
		t.Errorf("recurrence = %+v, want it gone", cleared.Recurrence)
	}
}

func TestIntegrationTextRoundTrips(t *testing.T) {
	svc := newIntegrationService(t)
	ctx := context.Background()
	list := scratchList(t, svc)

	name := `He said "hi" \ back\slash & {name:"injected"} 100%`
	notes := "line one\nline two\ttabbed \"quoted\"\némoji 🚀 accents éàü"

	created, err := svc.CreateReminder(ctx, CreateReminderInput{
		Name:     name,
		ListName: list.Name,
		Notes:    notes,
	})
	if err != nil {
		t.Fatalf("CreateReminder: %v", err)
	}
	if created.Name != name {
		t.Errorf("name = %q, want %q", created.Name, name)
	}
	if created.Notes != notes {
		t.Errorf("notes = %q, want %q", created.Notes, notes)
	}
}

func TestIntegrationEndOfMonthDueDates(t *testing.T) {
	svc := newIntegrationService(t)
	ctx := context.Background()
	list := scratchList(t, svc)

	for _, due := range []string{
		"2026-01-31T09:00:00",
		"2026-02-28T23:59:00",
		"2026-04-30T00:00:00",
		"2028-02-29T12:00:00",
	} {
		t.Run(due, func(t *testing.T) {
			created, err := svc.CreateReminder(ctx, CreateReminderInput{
				Name:     "due " + due,
				ListName: list.Name,
				DueDate:  due,
			})
			if err != nil {
				t.Fatalf("CreateReminder(%s): %v", due, err)
			}
			if len(created.DueDate) < len(due) || created.DueDate[:len(due)] != due {
				t.Errorf("due date = %q, want it to start with %q", created.DueDate, due)
			}
		})
	}
}

func TestIntegrationListLifecycle(t *testing.T) {
	svc := newIntegrationService(t)
	ctx := context.Background()
	list := scratchList(t, svc)

	lists, err := svc.Lists(ctx)
	if err != nil {
		t.Fatalf("Lists: %v", err)
	}
	if !slices.Contains(lists, list) {
		t.Errorf("Lists did not include the scratch list %+v", list)
	}

	renamed, err := svc.UpdateList(ctx, list.ID, list.Name+" renamed")
	if err != nil {
		t.Fatalf("UpdateList: %v", err)
	}
	if renamed.ID != list.ID || renamed.Name != list.Name+" renamed" {
		t.Errorf("renamed = %+v, want the same id with the new name", renamed)
	}
}

func TestIntegrationLimitCapsResults(t *testing.T) {
	svc := newIntegrationService(t)
	ctx := context.Background()
	list := scratchList(t, svc)

	for i := range 3 {
		if _, err := svc.CreateReminder(ctx, CreateReminderInput{
			Name:     fmt.Sprintf("reminder %d", i),
			ListName: list.Name,
		}); err != nil {
			t.Fatalf("CreateReminder %d: %v", i, err)
		}
	}

	limited, err := svc.ListReminders(ctx, ListRemindersInput{ListName: list.Name, Limit: 2})
	if err != nil {
		t.Fatalf("ListReminders: %v", err)
	}
	if len(limited) != 2 {
		t.Errorf("ListReminders with limit 2 returned %d reminders, want 2", len(limited))
	}
}

func TestIntegrationMissingTargetsAreReported(t *testing.T) {
	svc := newIntegrationService(t)
	ctx := context.Background()

	_, err := svc.CreateReminder(ctx, CreateReminderInput{
		Name:     "orphan",
		ListName: fmt.Sprintf("MCP Test no such list %d", os.Getpid()),
	})
	if err == nil {
		t.Error("CreateReminder into a nonexistent list returned no error")
	} else {
		t.Logf("missing list: %v", err)
	}

	if _, err := svc.UpdateReminder(ctx, UpdateReminderInput{
		ID:   "00000000-0000-0000-0000-000000000000",
		Name: ptr("nope"),
	}); err == nil {
		t.Error("UpdateReminder against an unknown id returned no error")
	} else {
		t.Logf("missing reminder: %v", err)
	}
}
