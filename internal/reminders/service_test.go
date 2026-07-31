package reminders

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

type fakeCall struct {
	op   string
	args map[string]any
}

type fakeCaller struct {
	calls []fakeCall
	data  string
	err   error
}

// Call records the request as the JSON the helper would actually receive, so a
// test asserting on args is asserting on the wire form.
func (f *fakeCaller) Call(_ context.Context, op string, args any, out any) error {
	recorded := fakeCall{op: op}
	if args != nil {
		encoded, err := json.Marshal(args)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(encoded, &recorded.args); err != nil {
			return err
		}
	}
	f.calls = append(f.calls, recorded)

	if f.err != nil {
		return f.err
	}
	if out == nil || f.data == "" {
		return nil
	}

	return json.Unmarshal([]byte(f.data), out)
}

func (f *fakeCaller) onlyCall(t *testing.T) fakeCall {
	t.Helper()
	if len(f.calls) != 1 {
		t.Fatalf("caller saw %d calls, want exactly 1: %+v", len(f.calls), f.calls)
	}
	return f.calls[0]
}

func newTestService(data string) (*Service, *fakeCaller) {
	caller := &fakeCaller{data: data}
	return NewService(caller, montreal), caller
}

const oneReminderJSON = `{
	"id": "ABC",
	"name": "Call the doctor",
	"notes": "ring twice",
	"list_name": "Work",
	"due_date": "2026-08-15T09:30:00-04:00",
	"priority": 1,
	"completed": false
}`

func TestCreateReminderSendsEveryField(t *testing.T) {
	svc, caller := newTestService(oneReminderJSON)

	got, err := svc.CreateReminder(context.Background(), CreateReminderInput{
		Name:     "Call the doctor",
		ListName: "Work",
		Notes:    "ring twice",
		DueDate:  "2026-08-15T09:30:00",
		Priority: "high",
	})
	if err != nil {
		t.Fatalf("CreateReminder returned error: %v", err)
	}

	call := caller.onlyCall(t)
	if call.op != opCreateReminder {
		t.Errorf("op = %q, want %q", call.op, opCreateReminder)
	}
	want := map[string]any{
		"name":      "Call the doctor",
		"list_name": "Work",
		"notes":     "ring twice",
		"due_date":  "2026-08-15T09:30:00-04:00",
		"priority":  float64(1),
	}
	for key, wanted := range want {
		if call.args[key] != wanted {
			t.Errorf("args[%q] = %#v, want %#v", key, call.args[key], wanted)
		}
	}

	wantReminder := Reminder{
		ID:       "ABC",
		Name:     "Call the doctor",
		Notes:    "ring twice",
		ListName: "Work",
		DueDate:  "2026-08-15T09:30:00-04:00",
		Priority: PriorityHigh,
	}
	if got != wantReminder {
		t.Errorf("reminder = %+v, want %+v", got, wantReminder)
	}
}

func TestCreateReminderOmitsWhatTheCallerLeftOut(t *testing.T) {
	svc, caller := newTestService(oneReminderJSON)

	if _, err := svc.CreateReminder(context.Background(), CreateReminderInput{Name: "Bare"}); err != nil {
		t.Fatalf("CreateReminder returned error: %v", err)
	}

	args := caller.onlyCall(t).args
	for _, key := range []string{"list_name", "notes", "due_date", "recurrence"} {
		if _, present := args[key]; present {
			t.Errorf("args carried %q = %#v, want it omitted", key, args[key])
		}
	}
	if args["name"] != "Bare" {
		t.Errorf("args[name] = %#v, want %q", args["name"], "Bare")
	}
	if args["priority"] != float64(0) {
		t.Errorf("args[priority] = %#v, want 0", args["priority"])
	}
}

func TestCreateReminderSendsRecurrence(t *testing.T) {
	svc, caller := newTestService(oneReminderJSON)

	_, err := svc.CreateReminder(context.Background(), CreateReminderInput{
		Name: "standup",
		Recurrence: &Recurrence{
			Frequency:  "weekly",
			DaysOfWeek: []Weekday{"monday"},
			End:        &RecurrenceEnd{AfterOccurrences: 10},
		},
	})
	if err != nil {
		t.Fatalf("CreateReminder returned error: %v", err)
	}

	rule, ok := caller.onlyCall(t).args["recurrence"].(map[string]any)
	if !ok {
		t.Fatalf("args[recurrence] = %#v, want an object", caller.calls[0].args["recurrence"])
	}
	if rule["frequency"] != "weekly" {
		t.Errorf("frequency = %#v, want weekly", rule["frequency"])
	}
	if rule["interval"] != float64(1) {
		t.Errorf("interval = %#v, want the default 1 filled in", rule["interval"])
	}
}

func TestCreateReminderValidatesBeforeSpawning(t *testing.T) {
	tests := []struct {
		name  string
		input CreateReminderInput
	}{
		{"no name", CreateReminderInput{ListName: "Work"}},
		{"blank name", CreateReminderInput{Name: "   "}},
		{"bad priority", CreateReminderInput{Name: "x", Priority: "urgent"}},
		{"bad due date", CreateReminderInput{Name: "x", DueDate: "tomorrow"}},
		{"bad recurrence", CreateReminderInput{Name: "x", Recurrence: &Recurrence{Frequency: "fortnightly"}}},
		{"recurrence end conflict", CreateReminderInput{Name: "x", Recurrence: &Recurrence{
			Frequency: "weekly",
			End:       &RecurrenceEnd{AfterOccurrences: 3, Until: "2026-12-31"},
		}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, caller := newTestService(oneReminderJSON)
			if _, err := svc.CreateReminder(context.Background(), tt.input); err == nil {
				t.Fatal("expected an error")
			}
			if len(caller.calls) != 0 {
				t.Errorf("caller was used %d times, want 0: invalid input must not reach the helper", len(caller.calls))
			}
		})
	}
}

func TestUpdateReminderSendsOnlyWhatChanged(t *testing.T) {
	svc, caller := newTestService(oneReminderJSON)

	_, err := svc.UpdateReminder(context.Background(), UpdateReminderInput{
		ID:        "ABC",
		Notes:     ptr(""),
		Completed: ptr(true),
	})
	if err != nil {
		t.Fatalf("UpdateReminder returned error: %v", err)
	}

	call := caller.onlyCall(t)
	if call.op != opUpdateReminder {
		t.Errorf("op = %q, want %q", call.op, opUpdateReminder)
	}
	if call.args["id"] != "ABC" {
		t.Errorf("args[id] = %#v, want ABC", call.args["id"])
	}
	if notes, present := call.args["notes"]; !present || notes != "" {
		t.Errorf("args[notes] = %#v present=%v, want an explicit empty string to clear it", notes, present)
	}
	if call.args["completed"] != true {
		t.Errorf("args[completed] = %#v, want true", call.args["completed"])
	}
	for _, key := range []string{"name", "due_date", "priority", "recurrence"} {
		if _, present := call.args[key]; present {
			t.Errorf("args carried %q, want it omitted so the helper leaves the field alone", key)
		}
	}
}

func TestUpdateReminderNeedsOnlyAnID(t *testing.T) {
	svc, _ := newTestService(oneReminderJSON)

	// EventKit resolves an identifier directly, so unlike the AppleScript
	// version this takes no list name.
	if _, err := svc.UpdateReminder(context.Background(), UpdateReminderInput{ID: "ABC", Name: ptr("x")}); err != nil {
		t.Fatalf("UpdateReminder returned error: %v", err)
	}
}

func TestUpdateReminderRequiresAnID(t *testing.T) {
	svc, caller := newTestService(oneReminderJSON)

	if _, err := svc.UpdateReminder(context.Background(), UpdateReminderInput{Name: ptr("x")}); err == nil {
		t.Fatal("UpdateReminder accepted a call with no id")
	}
	if len(caller.calls) != 0 {
		t.Errorf("caller was used %d times, want 0", len(caller.calls))
	}
}

func TestUpdateReminderClearsRecurrenceWithNull(t *testing.T) {
	svc, caller := newTestService(oneReminderJSON)

	_, err := svc.UpdateReminder(context.Background(), UpdateReminderInput{
		ID:              "ABC",
		ClearRecurrence: true,
	})
	if err != nil {
		t.Fatalf("UpdateReminder returned error: %v", err)
	}

	args := caller.onlyCall(t).args
	value, present := args["recurrence"]
	if !present {
		t.Fatal("args omitted recurrence, want an explicit null to clear the rule")
	}
	if value != nil {
		t.Errorf("args[recurrence] = %#v, want null", value)
	}
}

func TestUpdateReminderSetsRecurrence(t *testing.T) {
	svc, caller := newTestService(oneReminderJSON)

	_, err := svc.UpdateReminder(context.Background(), UpdateReminderInput{
		ID:         "ABC",
		Recurrence: &Recurrence{Frequency: "daily", Interval: 3},
	})
	if err != nil {
		t.Fatalf("UpdateReminder returned error: %v", err)
	}

	rule, ok := caller.onlyCall(t).args["recurrence"].(map[string]any)
	if !ok {
		t.Fatalf("args[recurrence] = %#v, want an object", caller.calls[0].args["recurrence"])
	}
	if rule["frequency"] != "daily" || rule["interval"] != float64(3) {
		t.Errorf("recurrence = %#v, want daily every 3", rule)
	}
}

func TestDeleteReminder(t *testing.T) {
	svc, caller := newTestService("")

	if err := svc.DeleteReminder(context.Background(), "ABC"); err != nil {
		t.Fatalf("DeleteReminder returned error: %v", err)
	}

	call := caller.onlyCall(t)
	if call.op != opDeleteReminder {
		t.Errorf("op = %q, want %q", call.op, opDeleteReminder)
	}
	if call.args["id"] != "ABC" {
		t.Errorf("args[id] = %#v, want ABC", call.args["id"])
	}
}

func TestDeleteReminderRequiresAnID(t *testing.T) {
	svc, caller := newTestService("")

	if err := svc.DeleteReminder(context.Background(), "  "); err == nil {
		t.Fatal("DeleteReminder accepted a blank id")
	}
	if len(caller.calls) != 0 {
		t.Errorf("caller was used %d times, want 0", len(caller.calls))
	}
}

func TestServiceSurfacesHelperFailures(t *testing.T) {
	caller := &fakeCaller{err: errors.New("no reminders list named Nope")}
	svc := NewService(caller, montreal)

	_, err := svc.CreateReminder(context.Background(), CreateReminderInput{Name: "x", ListName: "Nope"})
	if err == nil {
		t.Fatal("CreateReminder swallowed the helper failure")
	}
	if !strings.Contains(err.Error(), "Nope") {
		t.Errorf("error = %q, want it to carry the helper's message", err)
	}
}

func TestReminderDecodesRecurrence(t *testing.T) {
	svc, _ := newTestService(`{
		"id": "ABC",
		"name": "standup",
		"notes": "",
		"list_name": "Work",
		"due_date": "",
		"priority": 0,
		"completed": false,
		"recurrence": {
			"frequency": "weekly",
			"interval": 2,
			"days_of_week": ["monday", "friday"],
			"end": {"after_occurrences": 10}
		}
	}`)

	got, err := svc.CreateReminder(context.Background(), CreateReminderInput{Name: "standup"})
	if err != nil {
		t.Fatalf("CreateReminder returned error: %v", err)
	}
	if got.Recurrence == nil {
		t.Fatal("reminder came back with no recurrence")
	}
	if got.Recurrence.Frequency != "weekly" || got.Recurrence.Interval != 2 {
		t.Errorf("recurrence = %+v, want weekly every 2", got.Recurrence)
	}
	if want := []Weekday{"monday", "friday"}; !slices.Equal(got.Recurrence.DaysOfWeek, want) {
		t.Errorf("days = %v, want %v", got.Recurrence.DaysOfWeek, want)
	}
}

func TestReminderReportsAnUnsupportedRule(t *testing.T) {
	svc, _ := newTestService(`{
		"id": "ABC", "name": "odd", "notes": "", "list_name": "Work",
		"due_date": "", "priority": 0, "completed": false,
		"recurrence": {"frequency": "monthly", "interval": 1, "unsupported": "FREQ=MONTHLY;BYMONTHDAY=1,15"}
	}`)

	got, err := svc.CreateReminder(context.Background(), CreateReminderInput{Name: "odd"})
	if err != nil {
		t.Fatalf("CreateReminder returned error: %v", err)
	}
	if got.Recurrence == nil || got.Recurrence.Unsupported == "" {
		t.Fatalf("recurrence = %+v, want the raw rule reported as unsupported", got.Recurrence)
	}
}
